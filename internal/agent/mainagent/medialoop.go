package mainagent

import (
	"errors"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"log"
	"sync"
	"sync/atomic"

	safeclose "github.com/JianFeeeee/HologramAgent/internal/safeclose"
	"github.com/JianFeeeee/HologramAgent/internal/vector"
)

// 媒体与记忆块的生命周期辅助。
//
// 因此那三个函数被整体删除，只保留向量迁移（它仍需要，因为换模型/换维度
// 会让历史块的向量落在另一个空间里）。

// reembedStaleMedia 在启动时批量把历史媒体块的向量迁移到当前向量空间。
//
// 触发场景（任一变化都会导致旧向量无法参与查询）：
//   - 切换模型（模型 A→模型 B，fp 变了）
//   - 切换向量维度（ONNX→HTTP dim 512→1024）
//   - 首次部署嵌入服务（历史无向量的媒体补算）
//   - 嵌入服务离线后重新上线（失败条目 fingerprint 仍为空）
//
// 并发策略：启动时用 worker pool 并行迁移，避免上千张图片串行耗时过长。
// 并发数在 ONNX 内嵌路径下不超 CPU 核心数（避免 ONNX 并发限流），
// 外部 API 路径下不超 8（避免打爆外部服务）。
func (m *Module) ReembedStaleMedia() {
	if m.DenseCall() == nil || !m.DenseCall().Loaded() || m.graphDB() == nil {
		return
	}
	fp := m.DenseCall().Fingerprint()
	stale, err := m.graphDB().StaleBlockVectors(fp)
	if err != nil {
		log.Printf("[media] querying blocks needing re-embedding failed: %v", err)
		return
	}
	// 只迁图像：多模态空间当前覆盖 text+image，音频/视频不在其内
	// （不拿别的模态的向量顶替——那是静默错配）。
	// StaleBlockVectors 只给元数据（lean 列），字节由 reembedOneBlock 按需取。
	var targets []model.MemoryBlock
	for _, b := range stale {
		if b.Modality == model.BlockImage {
			targets = append(targets, b)
		}
	}
	if len(targets) == 0 {
		log.Printf("[media] no vector migration needed (all image blocks aligned with current space fp=%s)", shortFP(fp))
		return
	}

	workers := 4
	if len(fp) >= 5 && fp[:5] == "http:" {
		workers = 8
	}
	log.Printf("[media] starting vector migration: %d image blocks -> fp=%s dim=%d workers=%d",
		len(targets), shortFP(fp), m.DenseCall().Dim(), workers)

	var jobsOnce sync.Once
	jobs := make(chan model.MemoryBlock, workers*2)
	var done, failed, unsupported int64
	var wg sync.WaitGroup

	// 失败原因按错误文本聚合 —— 不逐条打日志（上千张图会刷屏），
	// 但**必须留下"为什么失败"**。
	var failMu sync.Mutex
	failReasons := map[string]int{}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range jobs {
				err := m.reembedOneBlock(b, fp)
				if err == nil {
					atomic.AddInt64(&done, 1)
					continue
				}
				// 模态不受支持是**永久**状态（不是本次网络/服务抖动）：
				// 这类块永远不会有向量，语义检索也永远搜不到它。
				// 单独计数，避免它混在"失败"里让人以为重试就能好。
				if errors.Is(err, vector.ErrModalityUnsupported) {
					atomic.AddInt64(&unsupported, 1)
				} else {
					atomic.AddInt64(&failed, 1)
				}
				key := b.MIME + " | " + err.Error()
				failMu.Lock()
				failReasons[key]++
				failMu.Unlock()
			}
		}()
	}

	for i, b := range targets {
		jobs <- b
		if (i+1)%20 == 0 {
			log.Printf("[media] vector migration progress: %d/%d (done=%d failed=%d)",
				i+1, len(targets), atomic.LoadInt64(&done), failed)
		}
	}
	safeclose.Safe(&jobsOnce, jobs)
	wg.Wait()
	log.Printf("[media] vector migration complete: ok=%d failed=%d unsupported=%d total=%d fp=%s",
		done, failed, unsupported, len(targets), shortFP(fp))
	// 逐类打印失败原因（聚合后通常只有 1~2 类）。
	// 没有这段，运维只能看到"失败=N"而不知为何 —— 本次 webp 问题的排查成本
	// 全花在这里。
	if len(failReasons) > 0 {
		log.Printf("[media] failure reasons grouped by mime | error:")
		for reason, n := range failReasons {
			log.Printf("[media]   %d x: %s", n, reason)
		}
	}
}

// reembedOneBlock 为一个图像块重算向量并写回。负载就在块里，无需外部取字节。
//
// 模态不在本空间覆盖范围时返回 ErrModalityUnsupported，调用方据此区分
// 「永久无向量」与「本次失败重试」。
func (m *Module) reembedOneBlock(b model.MemoryBlock, fp string) error {
	mime := b.MIME
	if mime == "" {
		mime = "image/png"
	}
	// 负载不在 lean 列里：按块 ID 单取字节（块即 union）。
	data := b.Data
	if len(data) == 0 {
		var err error
		data, err = m.graphDB().BlockData(b.ID)
		if err != nil {
			return err
		}
	}
	if len(data) == 0 {
		return fmt.Errorf("block %s has no payload", b.ID)
	}
	vec, err := m.DenseCall().EmbedImageDense(data, mime)
	if err != nil {
		return err
	}
	if err := m.graphDB().SetBlockVector(b.ID, vec, fp); err != nil {
		return err
	}
	return nil
}

// shortFP 截断 fingerprint 为可读日志格式。
func shortFP(fp string) string {
	if len(fp) > 12 {
		return fp[:12]
	}
	return fp
}
