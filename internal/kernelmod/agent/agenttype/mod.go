// Package agenttype 把**插件声明的类型**组装成内核可用的注册项。
//
// ## 用户裁定（2026-11-19）
//
// > 「sdk 暴露出去的是抽象接口即插件只是把对应的回调与每个事件对应的处理函数
// >    注册进去作为一个参数结构体传给 sdk 接口，由 plghost 通过 eventbus
// >    推到内核，内核再按照契约组装，而不是直接引用 agent 包」
//
// ## 它做什么
//
//	插件：填 sdk.AgentTypeDef（中立类型 + 三个回调）
//	  ↓ EventBus "agent.type.register"（由 plghost 发布，见 registry.agentTypeRegistrarFor）
//	本包：按 Def.Spec 组装 → registry.Descriptor
//	  ├─ Construct   内核造实例（插件不碰 IO/GraphOpener/Security）
//	  ├─ Initialize  挂 RuntimeHooks + 把 def.Loop 适配到 Hooks.Loop
//	  ├─ Admin       适配中立签名
//	  └─ Help        适配中立签名
//	  ↓
//	registry.Register（唯一那张表）
//
// ★ 它是**内核侧唯一的适配点**：中立面（sdk.*）↔ 内核实类型（agent.*）
//
//	只在这里转换一次。插件永远看不到 `*agent.Agent`。
//
// # 2026-12-04：这个模块曾整块丢失
//
// `45ddf02f` 把 `kernelmod/agenttype/` 搬到 `kernelmod/agent/agenttype/` 时
// **mod.go 没跟着搬**（它被 diff-filter=D 删了）。后果：
//
//	FacAgentTypeHost 零 Provide、零 Require；SubscribeTypeEvents 零调用
//	⇒ 发布端（plghost）与处理端（registry.HandleRegisterEvent）都在，
//	  中间那根线断着 ⇒ 内置插件调 `s.AgentTypes().Register()` 会拿到
//	  "无法注册"的失败，或者事件发出去石沉大海。
//
// 这正是本仓头号缺陷形态「机制存在 ≠ 接线生效」。现在补回。
package agenttype

// ★ 本包原先是一个独立模块（`agent-type`，Provides FacAgentTypeHost）。
//   用户裁定「agent / agent-type / agent-registry 合入一个 agent 模块」⇒
//   2026-12-05 模块壳删除，Host 与 SubscribeTypeEvents 由 agent 模块的 Init
//   直接调用（见 kernelmod/agent/mod.go）。本包只剩**适配逻辑**，不再自注册。
