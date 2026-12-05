//go:build linux

// L1 failback 恢复 worker（Linux 专属）：受限 boot 下的安全模式常驻恢复。
//
// ## 与旧实现的区别（关键）
//
// 旧实现：`runFailbackRecovery` 跑**一轮**确定性梯子就 `os.Exit(43/44)` ——
// worker 从不进入 agent 运行期 ⇒ 安全模式下 webui 根本没机会服务
// （进程已死等 guard 重拉），"恢复 agent 常驻 + 蓝屏页"无从承载。
//
// 现在：安全模式是**常驻**的 —— 根 agent 是 `safemode` 类型（由
// `core.agent.main_type` 在 failback 下切过去），运行期 + webui 正常起来；
// 恢复由 worker 侧的**轮次循环**（`runFailbackResident`）推进：
//
//	第 N 轮：跑确定性梯子（probe→还原网络→还原配置→probe）
//	  成功 → 写结果 + 以 exitRecovered 退出，交回 guard（下一轮 normal boot）
//	  失败 → 轮次+1，写 rounds.json（Recovering=true）
//	  预算耗尽 → 写 rounds.json（Exhausted=true）后**继续常驻**，
//	            webui 蓝屏页显示「轮次预算已耗尽，请选择（继续尝试 / 重启）」
//
// 轮次预算是 worker 侧权威（guard 在常驻期间只看心跳，不推进轮次）。
// "继续尝试" 由 webui 写 `recovery/continue.request` 哨兵，本循环检测到即
// 重置预算再跑；"重启" 复用内核重启通道（`/api/v1/kernel/restart`）。
//
// 依赖 DNS/代理网络基线、LLM 配置快照与 reload 等 Linux 语义。
// 非 Linux 平台不编译，由 guard_windows.go 提供桩。
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	agentProvider "github.com/JianFeeeee/HologramAgent/internal/agent/provider"
	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	luaVM "github.com/JianFeeeee/HologramAgent/internal/lua"
	"github.com/JianFeeeee/HologramAgent/internal/recovery"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"github.com/JianFeeeee/HologramAgent/internal/security"
)

// continueRequestPath 是 "继续尝试" 的哨兵文件：webui 写入后，恢复循环
// 检测到即删除并重置轮次预算。与 rounds.json 同一目录。
func continueRequestPath(dataDir string) string {
	return filepath.Join(dataDir, "recovery", "continue.request")
}

// runFailbackResident 在 failback worker 内**常驻**推进恢复轮次（替代旧的一轮即退）。
//
// 它是一个随进程存活的 goroutine：运行期（safemode agent + webui）已启动之后
// 才被拉起，因此恢复期间 webui 一直可服务（显示蓝屏页）。
func runFailbackResident(dataDir string, cfgReg *internalConfig.ConfigRegistry, lua *luaVM.VM,
	providerMgr *agentProvider.ProviderManager, baseAPIKey string) {
	applySystemConfig(loadGuardConfig(dataDir)) // 发行版/部署路径适配：guard.yaml system.*

	task, err := recovery.LoadTask(recovery.TaskPath(dataDir))
	if err != nil {
		log.Printf("[failback] no recovery task, safemode stays resident (no auto-recovery): %v", err)
		markBootError(dataDir, "no recovery task")
		return
	}
	if task.RescueSource.Name == "" || task.RescueSource.BaseURL == "" {
		log.Printf("[failback] rescue source missing, safemode stays resident (no auto-recovery)")
		markBootError(dataDir, "rescue source missing")
		return
	}

	// 注册 rescue 源并设为默认（锚定 IP 直连，绕开被破坏的 DNS/代理）。一次注册。
	key := task.RescueSource.APIKey
	if key == "" {
		key = baseAPIKey
	}
	rescueProvider := agentProvider.NewLuaAdaptedProvider(agentProvider.BaseConfig{
		Model:         task.RescueSource.Model,
		BaseURL:       task.RescueSource.BaseURL,
		APIKey:        key,
		Temperature:   0.7,
		MaxTokens:     512,
		ContextWindow: 8192,
	}, lua, task.RescueSource.Name, task.RescueSource.Adapter)
	providerMgr.Register("rescue", rescueProvider)
	if err := providerMgr.SetDefault("rescue"); err != nil {
		log.Printf("[failback] set rescue default: %v", err)
	}

	max := task.MaxAttempts
	if max < 1 {
		max = 3
	}
	// 起点轮次：沿用 rounds.json 里 guard 写入的 attempt（通常 1）。
	round := recovery.LoadRounds(recovery.RoundsPath(dataDir)).Attempt
	if round < 1 {
		round = 1
	}

	timeout := 120 * time.Second
	if d, err := time.ParseDuration(task.AttemptTimeout); err == nil && d > 0 {
		timeout = d
	}

	// 轮间隔：两轮之间给网络/配置恢复一点沉淀时间，也给 webui 展示进度。
	const roundInterval = 20 * time.Second

	for {
		log.Printf("[failback] resident recovery round %d/%d", round, max)
		// ★ 每轮都重新注册 rescue 并设为默认：上轮的 restoreCfg→ReloadFromConfig
		//   内部会 mgr.Reset() 清掉全部 provider（包括 rescue），只按 config 源重建。
		//   因此只在循环外注册一次是不够的：从第 2 轮起 rescue 就丢了，initial/
		//   post-network probe 会退化成打真实配置源（deepseek），废掉 rescue 本意。
		//   在轮首重注册 + 重设默认：本轮 initial/post-network probe 用 rescue（锚定
		//   IP、绕开坏 DNS）；post-config probe 仍用还原后的真实配置源（有意）。
		providerMgr.Register("rescue", rescueProvider)
		if err := providerMgr.SetDefault("rescue"); err != nil {
			log.Printf("[failback] re-set rescue default: %v", err)
		}
		writeRounds(dataDir, round, max, false, "", false)

		res := runFailbackRoundOnce(dataDir, task, round, timeout, cfgReg, providerMgr, lua, baseAPIKey)

		if res.Success {
			// 写结果并以 exitRecovered 退出：交回 guard，下一轮走 normal boot。
			res.Attempt = round
			if err := recovery.SaveResult(recovery.ResultPath(dataDir), res); err != nil {
				log.Printf("[failback] save result: %v", err)
			}
			writeRounds(dataDir, round, max, false, res.Cause, true)
			log.Printf("[failback] round %d succeeded (%s), handing back to main agent", round, res.Quote())
			// 让 webui 有机会展示"恢复成功、正在交回"（best-effort）。
			time.Sleep(2 * time.Second)
			os.Exit(exitRecovered)
			return
		}

		// 本轮失败。
		cause := res.Cause
		if round >= max {
			// 预算耗尽：写 Exhausted，常驻等用户选择（继续/重启）。
			writeRounds(dataDir, round, max, true, cause, false)
			// 持久化最近一次结果，供诊断。
			res.Attempt = round
			_ = recovery.SaveResult(recovery.ResultPath(dataDir), res)
			log.Printf("[failback] round %d exhausted (cause=%s); budget %d/%d used, waiting for user choice (continue/restart)",
				round, cause, round, max)

			// 常驻等待：直到用户点"继续尝试"（continue.request 哨兵）→ 重置预算，
			// 或进程被重启/关闭（restart/关机走别的路径，进程退出生效）。
			waitContinue(dataDir)
			log.Printf("[failback] continue requested: resetting recovery budget")
			round = 1
			continue
		}

		round++
		time.Sleep(roundInterval)
	}
}

// runFailbackRoundOnce 跑**一轮**确定性恢复梯子，返回结果（不改退出码）。
//
// 内容与旧 `runFailbackRecovery` 的梯子部分逐字一致：probe(rescue) →
// 还原 DNS/proxy → probe → 还原 LLM 配置快照 + ReloadFromConfig → probe。
func runFailbackRoundOnce(dataDir string, task *recovery.Task, attempt int, timeout time.Duration,
	cfgReg *internalConfig.ConfigRegistry, providerMgr *agentProvider.ProviderManager,
	lua *luaVM.VM, baseAPIKey string) *recovery.Result {

	probe := func(ctx context.Context, label string) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		resp, err := providerMgr.QuickChat(ctx, "回复 OK")
		if err != nil {
			log.Printf("[failback] probe(%s): %v", label, err)
			return false, nil
		}
		log.Printf("[failback] probe(%s): reachable, reply=%q", label, truncateStr(resp.Content, 60))
		return true, nil
	}

	restoreNet := func() ([]string, error) {
		base, err := security.LoadNetworkBaseline(dataDir)
		if err != nil {
			return nil, fmt.Errorf("load network baseline: %w", err)
		}
		changed, err := base.RestoreFiles()
		if err != nil {
			return nil, err
		}
		if len(changed) > 0 {
			log.Printf("[failback] restored network files: %v", changed)
		}
		return changed, nil
	}

	restoreCfg := func() (int, error) {
		snapPath := filepath.Join(dataDir, "llm_snapshot.json")
		snap, err := internalConfig.LoadLLMSnapshot(snapPath)
		if err != nil {
			return 0, fmt.Errorf("load llm snapshot: %w", err)
		}
		if err := cfgReg.RestoreCoreLLM(snap); err != nil {
			return 0, err
		}
		if err := sdk.NewLLM(providerMgr, cfgReg, lua, baseAPIKey).ReloadFromConfig(); err != nil {
			return 0, err
		}
		log.Printf("[failback] restored %d llm keys and reloaded from config", len(snap))
		return len(snap), nil
	}

	ladder := &recovery.Ladder{
		ResultFile:     recovery.ResultPath(dataDir),
		Attempt:        attempt,
		Probe:          probe,
		RestoreNetwork: restoreNet,
		RestoreConfig:  restoreCfg,
		Log:            log.Printf,
	}
	res := ladder.Run(context.Background())
	log.Printf("[failback] recovery round result: %s", res.Quote())
	return res
}

// waitContinue 阻塞直到 continue.request 哨兵出现（每 2s 轮询一次），
// 出现后删除它并返回。进程被重启/关闭时随进程退出，无需额外取消。
func waitContinue(dataDir string) {
	p := continueRequestPath(dataDir)
	for {
		if _, err := os.Stat(p); err == nil {
			_ = os.Remove(p)
			return
		}
		time.Sleep(2 * time.Second)
	}
}

// markBootError 在无法自动恢复时留下原因（rounds.json），供 webui 蓝屏页显示。
func markBootError(dataDir, cause string) {
	r := recovery.LoadRounds(recovery.RoundsPath(dataDir))
	if r.MaxAttempts < 1 {
		r.MaxAttempts = 1
	}
	r.LastCause = cause
	r.Exhausted = true // 无恢复任务/无 rescue 源 = 无法自动恢复，等同"需人工选择"
	_ = recovery.SaveRounds(recovery.RoundsPath(dataDir), r)
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// lastDiagSummary 读取最近一次 recovery_result 生成一行自诊断摘要（worker IPC ACK 上报）。
func lastDiagSummary(dataDir string) string {
	res, err := recovery.LoadResult(recovery.ResultPath(dataDir))
	if err != nil {
		return ""
	}
	return res.Quote()
}
