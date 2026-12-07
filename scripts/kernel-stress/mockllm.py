#!/usr/bin/env python3
"""最小 OpenAI 兼容 mock：可控延迟 + SSE 分块 + 可选工具调用。

用途：给压力测试一个**快且可控**的 LLM —— 没有它，无外网的 netns 里每条输入
都要走 provider 重试（≈2 分钟/条），既慢又压不出调度器行为。

## 批内并发（本文件最主要的能力）

内核的并发判据是「同一批**全部**工具都声明 ParallelSafe 才并发，一个不声明
就整批退回串行」，且 `len(PendingTools) <= 1` 时恒不并发。

所以要压批内并发，**必须让一次响应带多个 tool_call**，否则压的全是串行路径。
本 mock 用 `!batchN` 标记发 N 个全部只读的工具调用：

    !batch8   → 一轮里发 8 个 knowledge_search/knowledge_list/…

为什么这 8 个工具是"安全"的：它们都标了 ParallelSafe（已核实执行体无共享
写），而 knowledge_search 走的是 TF-IDF 关键词检索，**不触发 ONNX 推理**。
用 !mixed 混入一个未声明并发安全的工具（knowledge_create），验证**整批降级
为串行**这条规则在真实内核里也成立。

## ONNX / 多模态路径

生产有 3.4G 的 chinese-clip 与 qwen3-vl ONNX 模型，但推理跑在**独立
provider 进程**里（providers/chineseclip），内核只走 IPC。所以压测不需要
加载模型，用 `!img` / `!ocr` 触发内核侧的工具路径即可 —— 验的是内核的
IPC 接线、错误处理与超时，不是推理精度。

## 故障注入

`!slowN`  让响应慢 N 毫秒（压超时/中断窗口）
`!err`    返回 500（压 provider 重试与降级）
`!hang`   只回一半就不结束（压客户端超时与断连清理）
"""
import json
import os
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

DELAY_MS = int(os.environ.get("MOCK_DELAY_MS", "300"))
CHUNKS = int(os.environ.get("MOCK_CHUNKS", "8"))   # SSE 分块数：越多，流式段越长（可被中断的窗口越大）

# 正则预编译：每条输入都要匹配，模块级编一次。
_RE_BATCH = re.compile(r"!batch(\d+)")
_RE_HELP = re.compile(r"!help\s+([a-z]+)")
_RE_RESN = re.compile(r"!resn\s*(\d+)")
_RE_MIXN = re.compile(r"!mixn\s*(\d+)")
_RE_MIXED = re.compile(r"!mixed(\d+)")
# ★ 定量对比用的批次：工具**慢且可控**。
#
# 为什么必须让工具慢：并发的收益 = 单工具耗时 × (N-1)。工具若只跑几微秒，
# 串行与并发的总耗时差淹没在 LLM 延迟（DELAY_MS，默认 200ms）里，
# 测出来的差异全是噪声。
#
# cmd_run 已声明 ParallelSafe（执行体只依赖入参，共享的 p.history 由
# recordCmd 加锁保护），且 sleep 是纯计算、不碰磁盘 —— 延迟可精确预期。
_RE_SLOW = re.compile(r"!slowbatch(\d+)")
# ★ 强制串行对照：混入一个未声明 ParallelSafe 的工具（knowledge_create）
#   ⇒ 内核 batchRunnable 必须整批退回串行（"一个不安全就整批降级"）。
#   有了它才能在**同一套内核**上量出并发 vs 串行的差异 —— 跨版本做不到，
#   因为旧版的适配器缺 stream_index，多个分片并到槽 0、参数混拼，
#   工具一个都没真跑（耗时更短但没干活）。
_RE_SERIALBATCH = re.compile(r"!serialbatch(\d+)")

# 批内并发的工具集。全部是**只读且已核实无共享写**的内置工具，
# 且都不触发 ONNX（TF-IDF 关键词路）。
PARALLEL_TOOLS = ["knowledge_search", "knowledge_list", "doc_query",
                  "person_query", "person_network", "input_channels"]

# 混在批里的"不安全"工具：一旦出现，整批必须退回串行。
SERIAL_TOOL = "knowledge_create"


def mk_tool_call(idx, name, args):
    """造一个 tool_call。

    ★ `index` 字段**必须给**，且要与它在数组里的位置一致。

    内核靠分片自带的 StreamIndex（即上游 JSON 里的 "index"）分槽累积
    arguments（process.go:347 `idx := tc.StreamIndex`）。缺 index 时所有
    分片都落到槽 0，几个 tool_call 的 arguments 被**混拼**在一起 ——
    症状是每个工具都报「参数不是合法 JSON」，而工具一次都没真跑过。

    ★ 这个坑很隐蔽：单 tool_call 时不设 index 也正常（只有一个槽），
    所以老 mock 一直没暴露问题；一旦发多个就全崩。
    """
    return {"index": idx, "id": "call_batch_%d" % idx, "type": "function",
            "function": {"name": name, "arguments": json.dumps(args, ensure_ascii=False)}}


def slow_tool_calls(n, sleep_ms):
    """造 n 个 sleep 型 cmd_run —— 用于量化串行 vs 并发的差异。

    为什么用 sleep 而不是真跑命令：
      · 延迟可精确预期（不用去猜命令要多久）；
      · 不产生外部副作用（不写文件、不动网络）；
      · 不会因机器负载而失真。
    每个工具的 sleep 时长**故意错开**（递增），这样能验证落消息顺序
    按声明序而非完成序 —— 完成的顺序是反的（大的先完成）。
    """
    tcs = []
    for i in range(n):
        # 时长随索引递增 ⇒ 完成顺序与声明顺序**相反**
        ms = sleep_ms + i * 5
        tcs.append(mk_tool_call(i, "cmd_run", {
            "command": f"sleep {ms / 1000:.3f}; echo done-{i}",
            "timeout": "30s",
        }))
    return tcs


def batch_tool_calls(n, mixed=False):
    """造 n 个 tool_call；mixed=True 时夹一个未声明并发安全的工具。"""
    tcs = []
    for i in range(n):
        name = PARALLEL_TOOLS[i % len(PARALLEL_TOOLS)]
        if name == "knowledge_search":
            args = {"query": "并发压测 q%d" % i, "top_k": 3}
        elif name == "doc_query":
            args = {"query": "并发压测 q%d" % i, "mode": "auto"}
        elif name in ("person_query", "person_network"):
            args = {"name": "压测人物%d" % i}
        else:
            args = {}
        tcs.append(mk_tool_call(i, name, args))
    if mixed:
        # 放在**中间**：确保降级判据不能靠"最后一个工具"侥幸通过
        tcs.insert(len(tcs) // 2, mk_tool_call(999, SERIAL_TOOL,
                                              {"name": "压测/批内", "content": "mixed"}))
    return tcs


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def _json(self, obj, code=200):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_HEAD(self):
        # 内核会拿 HEAD 探活。必须实现它 —— 不实现则 BaseHTTPRequestHandler
        # 回 501 → 判为不可达 → agent degraded/rollback。
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        self._json({"object": "list", "data": [{"id": "mock", "object": "model"}]})

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(n) or b"{}")
        msgs = body.get("messages") or []
        text = ""
        last_user = -1
        for i, m in enumerate(msgs):
            if m.get("role") == "user":
                c = m.get("content")
                text = c if isinstance(c, str) else json.dumps(c, ensure_ascii=False)
                last_user = i

        # ★ `has_tool_msg` 判的是「**本轮**是否已经调过工具」，不是「整个历史里
        #   有没有工具消息」。
        #
        # 原来的写法（全历史扫描）在**同一会话第二轮**就永久为 true ⇒ 之后所有
        # marker 都退化成 `mock-ok:`，e2e 判据全部假红（实测：第一条过后全挂）。
        has_tool_msg = any(m.get("role") == "tool" for m in msgs[last_user + 1:])

        # ---- 故障注入 ----
        if "!err" in text and not has_tool_msg:
            self._json({"error": {"message": "mock injected failure", "type": "server_error"}}, 500)
            return
        if "!hang" in text and not has_tool_msg:
            # 只回一半就断开：压客户端超时与连接清理
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", "999999")
            self.end_headers()
            self.wfile.write(b'{"id":"mock"')
            self.wfile.flush()
            time.sleep(30)
            return

        # ---- 多模态 / ONNX 路径（不加载模型，只验内核接线与错误处理）----
        if ("!img" in text or "!ocr" in text) and not has_tool_msg:
            name = "describe_image" if "!img" in text else "ocr_image"
            return self._respond(body, content=None,
                                 tool_calls=[mk_tool_call(1, name, {"path": "/nonexistent.png"})])

        # ---- 批内并发：!batchN / !mixedN ----
        if not has_tool_msg:
            msb = _RE_SERIALBATCH.search(text)
            if msb:
                cnt = max(2, min(int(msb.group(1)), 32))
                sm = int(os.environ.get("MOCK_TOOL_SLEEP_MS", "200"))
                tcs = slow_tool_calls(cnt, sm)
                # 插在中间：确保降级判据不能靠"最后一个工具"侥幸通过
                tcs.insert(cnt // 2, mk_tool_call(900, SERIAL_TOOL,
                                                  {"name": "对照/强制串行", "content": "x"}))
                return self._respond(body, content=None, tool_calls=tcs)

            ms = _RE_SLOW.search(text)
            if ms:
                cnt = max(2, min(int(ms.group(1)), 32))
                sm = int(os.environ.get("MOCK_TOOL_SLEEP_MS", "200"))
                return self._respond(body, content=None,
                                     tool_calls=slow_tool_calls(cnt, sm))

            mb = _RE_BATCH.search(text)
            mm = _RE_MIXED.search(text)
            if mb or mm:
                cnt = int((mb or mm).group(1))
                cnt = max(2, min(cnt, 32))   # 下限 2（1 个不会并发），上限 32 防止把 mock 压成瓶颈
                return self._respond(body, content=None,
                                     tool_calls=batch_tool_calls(cnt, mixed=mm is not None))

        # 标记 !resident ⇒ 回一个工具调用，用于在**真实内核**里驱动驻留子工具链。
        if "!resident" in text and not has_tool_msg:
            tc = {"index": 0, "id": "call_mock_1", "type": "function",
                  "function": {"name": "resident_agents",
                               "arguments": json.dumps({"action": "create", "id": "r1",
                                                        "task_prompt": "驻留子任务：统计一下 !notify",
                                                        "input_chs": "cli"}, ensure_ascii=False)}}
            return self._respond(body, content=None, tool_calls=[tc])
        if "!notify" in text and not has_tool_msg:
            tc = {"index": 0, "id": "call_mock_2", "type": "function",
                  "function": {"name": "notify_parent",
                               "arguments": json.dumps({"text": "mock 汇报：子已完成统计"}, ensure_ascii=False)}}
            return self._respond(body, content=None, tool_calls=[tc])
        # ── 本轮改造的 e2e 判据 marker（§7.1 / §7.2 / §7.7）──
        #
        # ★ 为什么这些 marker 必须是**真工具调用**而不是直接回文本：
        #   判据验的是"参数从 admin_child 一路走到判定"这一段装配链，
        #   回文本等于跳过整条链，什么都验不到。
        if not has_tool_msg and _RE_HELP.search(text):
            typ = _RE_HELP.search(text).group(1)
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child_help", {"type": typ})])

        if "!resn" in text and not has_tool_msg:
            # 一轮内建 N 个驻留子：判据数"独立 id 个数"与内核 started 行。
            cnt = max(2, min(int(_RE_RESN.search(text).group(1)), 32))
            tcs = []
            for i in range(cnt):
                tcs.append(mk_tool_call(100 + i, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "rn-%d-%02d" % (int(time.time()) % 10000, i),
                            # 子的 task_prompt 带 !report ⇒ 子开工第一轮就上行
                            "task_prompt": "统计一下 !report",
                            # ★ 划 `agentcli` 而不是 `cli`：cli 一旦划给子，
                            #   之后所有输入都路由到**子**（通道归属生效的正常
                            #   表现），主 agent 就再也收不到 `!drain` / `!mixn`
                            #   —— 清场与后续场景全部失效（实测：剧本自锁）。
                            "input_chs": "agentcli"}}))
            return self._respond(body, content=None, tool_calls=tcs)

        if "!mixn" in text and not has_tool_msg:
            cnt = max(2, min(int(_RE_MIXN.search(text).group(1)), 16))
            tcs = []
            for i in range(cnt):
                typ = ("resident", "worker", "rt")[i % 3]
                arg = {"id": "mix-%d-%02d" % (int(time.time()) % 10000, i)}
                if typ == "worker":
                    # ★ worker 的创建参数是 `task`（不是 task_prompt）：
                    #   它是**一次性任务**，参数语义与其他两型不同。
                    arg["task"] = "混合并发探针"
                elif typ == "rt":
                    # ★ rt 的键名是 `inputch` / `outputch`（无下划线，且必须成对）。
                    #   实测三种写法都试过：input_chs 是 resident 的、output_ch 不存在。
                    arg["task_prompt"] = "混合并发探针"
                    arg["inputch"] = "cli"
                    arg["outputch"] = "cli"
                else:
                    arg["task_prompt"] = "混合并发探针"
                    arg["input_chs"] = "cli"
                tcs.append(mk_tool_call(200 + i, "admin_child",
                                        {"type": typ, "action": "create", "arg": arg}))
            return self._respond(body, content=None, tool_calls=tcs)

        if "!drain" in text and not has_tool_msg:
            # ★ `type` 必须**留空**才是"全部类型"（schema 的 enum 含 ""）；
            #   传具体类型名只销毁那一型。这里要的是清场。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {"action": "destroy_all",
                                                "arg": {}})])

        if "!kids" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {"action": "list"})])

        if "建孙探针" in text and not has_tool_msg:
            # 子侧：点名调 admin_child(create) —— 必须被 side 门禁拒掉。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "grand-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "孙探针",
                            "input_chs": "agentcli"}})])

        if "点名调 output_send__" in text and not has_tool_msg:
            # 子侧：点名调一个**出站通道**（用来验 allowed_outputs 收窄）。
            ch = text.split("点名调 output_send__", 1)[1].strip().split()[0]
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "output_send__" + ch,
                             {"payload": "narrow-probe", "type": "text"})])

        if "点名调" in text and not has_tool_msg:
            tool = text.split("点名调", 1)[1].strip().split()[0]
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, tool, {"name": "probe", "content": "x"})])

        if "!report" in text and not has_tool_msg:
            # 子侧：开工第一轮就向父上行（判据数并发上行不丢、不串号）。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "reportparent", {"text": "子已完成统计"})])

        if "!ask" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "askparent", {"text": "子请示一个问题"})])

        if "!tierdeny" in text and not has_tool_msg:
            # §7.1：allowed 与 deny **同时**列同一工具 ⇒ deny 必须压过 allow。
            tool = text.split("!tierdeny", 1)[1].strip() or "knowledge_list"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "dt-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "探针：调用 " + tool,
                            "input_chs": "agentcli",
                            "allowed_tools": tool,
                            "deny_tools": tool}})])

        if "!tieradd" in text and not has_tool_msg:
            # §7.1：allowed 为空（= 不限制）+ add ⇒ add 档必须真的进判定。
            tool = text.split("!tieradd", 1)[1].strip() or "knowledge_list"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "at-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "探针：调用 " + tool,
                            "input_chs": "agentcli",
                            "add_tools": tool}})])

        if "!plugallow" in text and not has_tool_msg:
            # §7.2：只允许一个插件可见 ⇒ 它贡献的 skill 才该出现。
            pl = text.split("!plugallow", 1)[1].strip() or "skillmgr"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "pl-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "探针：调用 skill_list",
                            "input_chs": "agentcli",
                            "allowed_plugins": pl}})])

        if "!plugtogglex" in text and not has_tool_msg:
            # §7.2 补：插件管理面必须走**实例级**虚拟管理器（带 callerAgent）。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "plugin_list", {})])

        if "!skilllist" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "skill_list", {})])

        if "!exedenied" in text and not has_tool_msg:
            # ★ 建一个**只允许 skillmgr** 的子（knowledge 被禁），然后
            #   **在子侧**点名调 knowledge 的工具。
            #
            # ★ 必须选一个**确实已加载**的插件工具：判定"工具不存在"与
            #   判定"插件不可见"是两条不同的拒绝路径，用不存在的工具名
            #   会让判据假绿（实测踩过：cmd_run 属外部 cmd 插件，未装载）。
            tool = text.split("!exedenied", 1)[1].strip() or "knowledge_list"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "ex-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "点名调 " + tool,
                            "input_chs": "agentcli",
                            "allowed_plugins": "skillmgr"}})])

        if "!admin" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {"action": "list"})])

        if "!chlist" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "input_channels", {})])

        if "!plugtool" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "knowledge_list", {})])

        if "!mkchild" in text and not has_tool_msg:
            cid = text.split("!mkchild", 1)[1].strip() or ("c-%d" % (int(time.time()) % 1000000))
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": cid, "task_prompt": "驻留子探针",
                            "input_chs": "cli"}})])

        if "!listchild" in text and not has_tool_msg:
            # 与判据一致：它数的是 tool=="admin_child" 的 agent_id，
            # 用来确认这次执行者是**子**而不是主 agent。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {"action": "list"})])

        if "!slot" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "graph_recall", {"query": "probe"})])

        if "!rtable" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "input_channels", {})])

        # ---- IO 通道声明链路（2026-12-03 IOManager 去插件化）----
        #
        # 这组指令验的是：plghost 只记**声明**，device 经虚拟插件管理器建表。
        # 表建对了 ⇒ 通道能被列举、能被划给子、能被发出去。
        if "!wkdeny" in text and not has_tool_msg:
            # 建一个 worker（channel=cli，不给 allowed_outputs / allowed_tools），
            # task 让它点名调 output_send__cli —— 验"类型固有禁用 + 未声明授权"。
            cid = "wkq-%d" % (int(time.time()) % 1000000)
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "worker", "action": "create",
                    "arg": {"id": cid, "channel": "cli",
                            "task": "点名调 output_send__cli"}})])

        if "!outch" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "output_list_channels", {})])

        if "!inchall" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "input_channels", {"view": "all"})])

        if "!inchdetail" in text and not has_tool_msg:
            ch = text.split("!inchdetail", 1)[1].strip() or "cli"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "input_channels", {"view": "detail", "name": ch})])

        if "!plugtoolsof" in text and not has_tool_msg:
            pl = text.split("!plugtoolsof", 1)[1].strip() or "knowledge"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "get_plugin_tools", {"plugin_name": pl})])

        if "!outsendhelp" in text and not has_tool_msg:
            # output_send__<ch>_help 必须返回用法正文（此前也断链）。
            ch = text.split("!outsendhelp", 1)[1].strip().split()[0] or "cli"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "output_send__" + ch + "_help", {})])

        if "!outmulti" in text and not has_tool_msg:
            # 数组多发：payload/type 逐条对齐，逐条报结果。
            ch = text.split("!outmulti", 1)[1].strip().split()[0] or "cli"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "output_send__" + ch,
                             {"payload": ["multi-a", "multi-b", "multi-c"],
                              "type": ["text", "text", "text"]})])

        if "!outsend" in text and not has_tool_msg:
            # 走**出站设备**（device 从声明建出来的那个）：能发出 ⇒ 表建对了。
            ch = text.split("!outsend", 1)[1].strip().split()[0] or "cli"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "output_send__" + ch,
                             {"payload": "e2e-io-probe", "type": "text"})])

        # ---- 机制边界（2026-12-04 补：这轮改动缺的判据场景）----

        if "!disable" in text and not has_tool_msg:
            # 插件禁用 ⇒ 它注册的通道必须从 device 的表里**摘除**（不留死通道）。
            pl = text.split("!disable", 1)[1].strip() or "remotedevice"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "plugin_disable", {"name": pl})])

        if "!enable" in text and not has_tool_msg:
            pl = text.split("!enable", 1)[1].strip() or "remotedevice"
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "plugin_enable", {"name": pl})])

        if "!subchild" in text and not has_tool_msg:
            # 子**不能建孙**：先由主 agent 建一个子，子开工后自己调
            # admin_child(create) —— 那次必须被基座转交前拒掉。
            #
            # ★ 判据要点：拒绝理由必须是「父侧的管理动作」/「另一侧」，
            #   不是「工具不存在」（后者说明渲染面裁了、执行面靠"找不到"兜底，
            #   是两条完全不同的路径）。孙更不能被真建出来。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "sc-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "建孙探针：调用 admin_child 创建 grand-x",
                            "input_chs": "agentcli"}})])

        if "!narrowout" in text and not has_tool_msg:
            # allowed_outputs 收窄：子只被授权 webui ⇒ 它的 output_send__cli 必须被拒。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "no-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "点名调 output_send__cli",
                            "input_chs": "agentcli",
                            "allowed_outputs": "webui"}})])

        if "!devprobe" in text and not has_tool_msg:
            # ★ 设备工具的执行面门禁（2026-12-04）：子只授权 webui ⇒
            #   `devicedetect`（属 devicectl 通道）必须在**执行面**被拒。
            #   渲染面早就裁掉了它；此前执行链拿全局设备表照样命中（遗留口子）。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "admin_child", {
                    "type": "resident", "action": "create",
                    "arg": {"id": "dev-%d" % (int(time.time()) % 1000000),
                            "task_prompt": "点名调 devicedetect",
                            "input_chs": "agentcli",
                            "allowed_outputs": "webui"}})])
        if "!slotchild" in text and not has_tool_msg:
            # 槽工具按 side 裁：SideChild 的槽工具**父侧看不见**（注册者自己也看不见）。
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "graph_recall", {"query": "probe"})])

        if "!ota" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "kernel_update", {"apply": False})])

        if "!plota" in text and not has_tool_msg:
            return self._respond(body, content=None, tool_calls=[
                mk_tool_call(1, "plugin_update", {"name": "knowledge", "apply": False})])
        return self._respond(body, content="mock-ok:" + text[:40])

    def _chunk(self, b):
        """写一个 HTTP/1.1 chunked 块。

        ★ 我重写本文件时把原有的 _chunk 漏掉了 —— 而流式路径每一帧都要调它，
        漏掉的表现是 AttributeError，**只在 stream=true 时才炸**。
        非流式路径照跑，所以粗看"能用"，一开流式就崩。
        """
        self.wfile.write(("%x\r\n" % len(b)).encode() + b + b"\r\n")

    def _respond(self, body, content=None, tool_calls=None):
        if body.get("stream"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Cache-Control", "no-cache")
            self.send_header("Transfer-Encoding", "chunked")
            self.end_headers()
            def emit(delta):
                data = json.dumps({"id": "mock", "object": "chat.completion.chunk",
                                   "model": "mock", "choices": [{"index": 0, "delta": delta}]})
                self._chunk(("data: " + data + "\n\n").encode())
            if tool_calls:
                # ★ 必须按 OpenAI 流式协议**分片**发：一个 chunk 一个 tool_call，
                #   各自带 index；后续 chunk 只续 arguments。
                #
                #   我第一版把整个数组塞进**一个** chunk，内核按"续传"语义累积
                #   arguments（process.go:364 acc.argsRaw.WriteString）——
                #   结果 4 个 tool_call 的参数被**混拼**到槽 0，
                #   每个工具都报"参数不是合法 JSON"，而工具一次都没真跑过。
                #
                #   症状离原因很远：看起来像"内核不支持多工具调用"，
                #   实际是我没按协议发。
                # OpenAI 真实语义：**每个** tool_call 都先发一片带
                # name 的首片，再发续传片。
                #
                # 我第一版只给第 0 个发首片、其余直接发续传片，看起来省事，
                # 但内核 flush 时按「无 name 即丢弃」处理（process.go:253
                # `flushed with EMPTY name`），于是 idx=1/2/3 三个分片
                # 全部被丢 ⇒ 只跑 1 个工具。
                #
                # 症状：内核日志里 idx 分对了，却只有一个 tool_call 活下来 ——
                # 看起来像"index 透传修好了但还有别的问题"。
                for tc in tool_calls:
                    emit({"tool_calls": [{
                        "index": tc["index"],
                        "id": tc["id"],
                        "type": "function",
                        "function": {"name": tc["function"]["name"],
                                      "arguments": ""},
                    }]})
                    emit({"tool_calls": [{
                        "index": tc["index"],
                        "function": {"arguments": tc["function"]["arguments"]},
                    }]})
                time.sleep(DELAY_MS / 1000.0)
            if content:
                emit({"role": "assistant", "content": content[: max(1, len(content) // CHUNKS)]})
                per = max(1, len(content) // CHUNKS)
                for i in range(per, len(content), per):
                    time.sleep(DELAY_MS / 1000.0 / CHUNKS)
                    emit({"content": content[i:i + per]})
            self._chunk(b"data: [DONE]\n\n")
            self._chunk(b"")
            return
        msg = {"role": "assistant", "content": content}
        if tool_calls:
            msg["tool_calls"] = tool_calls
            msg["content"] = None
        time.sleep(DELAY_MS / 1000.0)
        self._json({"id": "mock", "object": "chat.completion", "model": "mock",
                    "choices": [{"index": 0, "message": msg, "finish_reason": "tool_calls" if tool_calls else "stop"}]})


if __name__ == "__main__":
    import sys
    # 端口：先位置参数（原 mockllm.py 单独跑时用法），再 MOCK_PORT（launch.sh 用它），
    # 最后默认 9099。★ 三个来源都要留 —— 只认一个会破坏另外两个调用方。
    if len(sys.argv) > 1:
        port = int(sys.argv[1])
    else:
        port = int(os.environ.get("MOCK_PORT", "9099"))
    ThreadingHTTPServer(("127.0.0.1", port), H).serve_forever()
