package worker

// tools.go —— 工作式子**没有自己的工具**（父侧与子侧的入口都由协议提供）。
// 父子通信只有两条协议：
//	父 → 子   admin_child(type, action, meta, arg) + admin_child_help + admin_child_list
//	子 → 父   CallParent(level, kind, text, meta)
// 现在：创建工作式子走 `admin_child(type="worker", action="create", arg=...)`
// （由 `Descriptor.Construct` 落地 → 进实例表 → 可持久化/可 StopAll/可列）。
// 子 → 父 走 CallParent（askparent/reportparent）；完成通知由内核注入父队列。
// 父要取结果走 `admin_child(type="worker", action="result", arg={id})`。
// 判定标准：源码不得再出现已删除的旧工具名（spawn_child / child_result）。
