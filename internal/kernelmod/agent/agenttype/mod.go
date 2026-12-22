// Package agenttype 把**插件声明的类型**组装成内核可用的注册项。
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
//	registry.Register（唯一那张表）
//
// ★ 它是**内核侧唯一的适配点**：中立面（sdk.*）↔ 内核实类型（agent.*）
//
//	只在这里转换一次。插件永远看不到 `*agent.Agent`。
//
// `45ddf02f` 把 `kernelmod/agenttype/` 搬到 `kernelmod/agent/agenttype/` 时
// **mod.go 没跟着搬**（它被 diff-filter=D 删了）。后果：
//
//	FacAgentTypeHost 零 Provide、零 Require；SubscribeTypeEvents 零调用
//	⇒ 发布端（plghost）与处理端（registry.HandleRegisterEvent）都在，
//	  中间那根线断着 ⇒ 内置插件调 `s.AgentTypes().Register()` 会拿到
//	  "无法注册"的失败，或者事件发出去石沉大海。
//
// 现在补回。
package agenttype
