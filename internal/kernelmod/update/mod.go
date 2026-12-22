// Package update 是 update 模块的适配层：把 internal/update 的能力接进内核模块体系。
// ## 为什么分两层（与仓库其他模块同一惯例）
//
//	internal/update/          业务实现（版本比较、解包、替换、回滚、Release 查询）
//	internal/kernelmod/update/ 适配层（读 ks → 调业务包 → 写回 ks）
//
// 参照 supervisor 模块：实现在 internal/supervisor，这里只做装配。
// 分开的理由：internal/update 要被 CLI / WebAPI / agent 工具三端调用，
// 它们都没有 KernelState；而模块体系只有内核启动一条路径。
// ## 它为什么必须尽早（紧跟 config，当前第 2 层）
// 肩负「启动失败回滚上一次升级」的职责（详见 internal/update/rollback.go）。
// 该职责必须早于 memory/llm/agent 等重模块：若排在后面，升级后新内核在memory/llm 阶段崩了，而回滚还没跑 ⇒ 机器进崩溃循环，只能靠 guard 的failback 兜底。
// ★ 但它**不能在 config 之前**：回滚/pending 标记都在 `--data` 目录下，
// 而 dataDir 由 config 模块（第 1 层）写入 FacDataDir。
package update

import (
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	"log"
	"path/filepath"

	"github.com/JianFeeeee/HologramAgent/internal/kernelboot"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	upd "github.com/JianFeeeee/HologramAgent/internal/update"
)

// Module 实现 kernelboot.Module。
type Module struct{}

func (Module) Name() string { return "update" }
func (Module) Requires() []string {
	// dataDir 是回滚/pending 标记的根，由 config 模块 Provide。
	// 这里必须显式声明：裸读 ks.DataDir 在 config 之前恒为空（见文件头）。
	return []string{kernelmod.FacDataDir}
}

func (Module) Provides() []string {
	return []string{kernelapi.FacUpdate, kernelapi.FacUpdateCapabilities}
}

// Init 执行版本自检，必要时回滚上一次升级。
func (Module) Init(ks *kstate.State) error {
	// ⓪ 把内核**真实**的 --data 注入 update 包。
	// 进程内调用方（pluginmgr / webui）用 upd.KernelDataDir() 取值，
	// 而不是自己推导路径。推导必错：生产是
	//	ExecStart=/usr/bin/homed --role=guard --data /var/lib/hologram
	// 而“exe 同级 data”这种推导会得出 /usr/bin/data（只读目录，建备份必 EROFS；
	// 且 pending 标记落到内核读不到的地方 ⇒ 静默不回滚）。
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
	if dataDir == "" {
		// 不阻断启动（职责是回滚判定，不是参数校验），但必须响亮：
		// 此时任何升级都会被 Apply 的守卫拒绝。
		log.Printf("[update] FacDataDir is empty: kernel upgrades will be rejected (no rollback capability)")
	}
	upd.SetKernelDataDir(dataDir)

	st := &upd.State{}
	ks.Provide(kernelapi.FacUpdate, st)

	bin := upd.KernelBinaryPath()
	st.BinaryPath = bin

	// ① 自报版本（升级是否真换成功，只有二进制自己能答）
	v, err := upd.ReadBinVersion(bin)
	if err != nil {
		// 读不出来不等于致命：可能是极老版本（无 --version）。
		log.Printf("[update] kernel version probe failed: %v", err)
		st.ProbeErr = err
	} else {
		st.Version, st.Commit, st.SDKVersion = v.Version, v.Commit, v.SDKVersion
		log.Printf("[update] kernel %s (commit %s, sdk %s)", v.Version, upd.ShortCommit(v.Commit), v.SDKVersion)
	}

	// ② 上一次升级的回滚判定
	// ★ rerr != nil 必须中止启动：继续装配等于用一个**已知**回滚失败的
	// 二进制（RollbackIfUnconfirmed 已保证只在"回滚成功且回读校验通过"时
	// 返回 nil，其余失败均不清 marker）。
	// ★ 但 marker **损坏**（掉电截断）不算失败：RollbackIfUnconfirmed
	// 已经把坏 marker 改名留存并返回 (false,nil)，它自己就吞掉了那种情形。
	// 早前版本在这里 `if rerr != nil { return rerr }` 之前把解析错误原样
	// 上抛 ⇒ 内核拒启动、且走不到回滚分支 ⇒ 既起不来也回滚不了。
	rolled, from, to, rerr := upd.RollbackIfUnconfirmed(dataDir, bin)
	if rerr != nil {
		// 回滚失败必须响亮：继续装配等于用一个已知起不来的版本
		return rerr
	}
	if rolled {
		log.Printf("[update] ROLLED BACK kernel %s → %s (previous upgrade was not confirmed)", to, from)
		st.RolledBack = true
		st.RolledFrom, st.RolledTo = from, to
		// 回滚后重读版本：后续模块要看到**回滚后**的版本
		if v2, err2 := upd.ReadBinVersion(bin); err2 == nil {
			st.Version, st.Commit, st.SDKVersion = v2.Version, v2.Commit, v2.SDKVersion
		}
	} else {
		// ③ 版本已确认能启动 ⇒ 清除待确认标记
		// 只依赖"进程活着且执行到 update 模块"，不依赖其他模块 ⇒ 不会误判。
		if err := upd.ClearPendingUpgrade(dataDir); err != nil {
			// 清不掉不阻断启动：后果只是下次启动再判一次（幂等）
			log.Printf("[update] clear pending marker: %v", err)
		}
	}

	// ④ 依赖图路径（真正的 digest 校验在 kernelboot 装载期，那里失败会拒绝启动）
	if dg := filepath.Join(filepath.Dir(bin), "depgraph.bin"); upd.FileExists(dg) {
		st.DepGraphPath = dg
	}

	// ⑤ 安装形态与升级能力**探测**（不改任何状态，只产出可读快照）。
	// 为何放在本模块 Init：它就是本模块自己的事实——“我能怎么升”。
	// 而且它要读 dpkg/rpm 数据库与目录权限，这些在启动时只跑一次。
	// ★ 探测失败不能阻断启动：它只是诊断信息。拿不到就报 Unknown，
	//   Apply 会因 Unknown 拒绝自替换（失败方向是收紧）。
	capab := upd.Detect(bin, dataDir)
	ks.Provide(kernelapi.FacUpdateCapabilities, &capab)
	log.Printf("[update] install kind=%s variant=%s channel=%s can_replace=%v",
		capab.Kind, capab.Variant, capab.Channel(), capab.CanWriteBin)
	if !capab.CanWriteBin {
		// 不阻断启动，但必须响亮：否则用户以为“点一下就能升级”。
		log.Printf("[update] self-replace upgrade unsupported on this machine: %s", capab.Reason)
	}

	log.Printf("[update] subsystem ready (version=%s rolled_back=%v)", st.Version, st.RolledBack)
	return nil
}

func init() { kernelmod.Register(Module{}) }

var _ kernelboot.Module = Module{}
