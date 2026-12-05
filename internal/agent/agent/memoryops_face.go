package agent

// memoryops_face.go —— 基座对记忆**纯函数能力**的转发。
//
// ## 归属（2026-12-05 用户裁定）
//
// 「内核提供的是存算子，是纯计算能力，通过基座暴露给类型，任何类型都可以使用」。
//
// 所以这些方法**直接转调 `kernelapi/semantic`**（内核纯计算包），不再经
// `AgentConfig.MemoryOps` 注入：
//
//  1. 注入会逼出"谁 Provide / 什么时候 Mount"的装配顺序问题 —— 而
//     `Instantiate`（类型 Initialize）早于装配点的 `MountSemantic`，主 agent
//     在 Initialize 期读到的 memOps 恒为 nil（本轮实测）。
//  2. 注入还逼出"每个实例都要挂一份"的问题 —— 孙 agent 由子实例造，
//     装配点根本不在场。
//  3. 而这些是**零状态纯函数**：没有理由让每个实例持一份副本。
//
// 删掉注入后：所有类型、所有层级天然可用同一份实现，零 nil 分支。

import (
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/semantic"
)

func (a *Agent) CleanText(text string) string { return semantic.CleanText(text) }

func (a *Agent) ExtractKeywords(text string) []string { return semantic.ExtractKeywords(text) }

func (a *Agent) MediaBlockID(mime string, data []byte) string {
	return semantic.MediaBlockID(mime, data)
}

func (a *Agent) sentenceBlockID(text string) string { return semantic.SentenceBlockID(text) }

// ParseSortMode 解析排序模式（记忆族工具用）。
func (a *Agent) ParseSortMode(s string) string { return semantic.ParseSortMode(s) }

func (a *Agent) sortRecent() string { return string(model.SortRecent) }

func (a *Agent) SituationKeys(s model.Situation) []string { return semantic.SituationKeys(s) }

func (a *Agent) NewSituation(features ...model.SituationFeature) model.Situation {
	return semantic.NewSituation(features...)
}
