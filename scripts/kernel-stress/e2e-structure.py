#!/usr/bin/env python3
"""内核结构回归 e2e —— 用 mock LLM 在**真实二进制**上验五条执行路径。

对应 `mockllm.py` 里的 `!admin / !mkchild / !listchild / !chlist / !plugtool`。

## 它验什么（与 `go test` 的分工）

`go test` 证明的是**依赖边为零**与**契约能编译**：

    device 的依赖闭包里没有 internal/agent/agent
    基座的依赖闭包里没有 kernelmod/device
    internal/agent/api 是叶子（无本仓内部依赖）

但"取用链真不真通"证明不了。反例是具体的：基座把 `Require(FacDevice)`
断言成 `*device.Device`（而不是窄契约 `VirtualDeviceDeriver`）时 ——
编译绿、单测绿，运行时断言失败返回 nil，表现是"工具少一批"。

本脚本补的就是这一段：真二进制 + 真插件加载 + 真 LLM 往返。

## 用法

    # 1) 先按 README 起 mock + 实例（私有 netns）
    ./launch.sh /tmp/homed-stress

    # 2) 取认证 key（cli 回落用 webui 的）
    export KCLI_KEY=...

    # 3) 跑
    python3 ./e2e-structure.py /var/tmp/gotmp/kstress/cli.sock

退出码：0 = 五条全过；1 = 有任一失败（会打印失败项与原始事件）。
"""
import json
import os
import socket
import sys
import time


def connect(sock):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(90)
    s.connect(sock)
    key = os.environ.get("KCLI_KEY", "")
    if key:
        s.sendall(("/auth %s\n" % key).encode())
        buf = b""
        while b"\n" not in buf:
            chunk = s.recv(65536)
            if not chunk:
                raise RuntimeError("auth: 连接被关闭")
            buf += chunk
        if b"authenticated" not in buf:
            raise RuntimeError("auth failed: %r" % buf[:160])
    return s


def run(sock, text, wait=90):
    """发一条输入，收集到本轮 response 为止的**全部**事件（按行解析）。"""
    s = connect(sock)
    try:
        s.sendall((text + "\n").encode())
        buf = b""
        deadline = time.time() + wait
        while time.time() < deadline:
            try:
                chunk = s.recv(65536)
            except socket.timeout:
                break
            if not chunk:
                break
            buf += chunk
            if b'"type":"response"' in buf:
                time.sleep(0.5)  # 让 response 之后的事件也落进来
                break
    finally:
        s.close()
    events = []
    for line in buf.decode("utf-8", "replace").split("\n"):
        line = line.strip()
        if not line:
            continue
        try:
            events.append(json.loads(line))
        except Exception:
            continue
    return events


def stages(events, phase, tool=None):
    out = []
    for e in events:
        if e.get("type") != "stage" or e.get("phase") != phase:
            continue
        if tool is not None and e.get("tool") != tool:
            continue
        out.append(e)
    return out


def tool_calls(events):
    return [e for e in events if e.get("type") == "tool_call"]


def result_of(events, tool):
    """取某个工具 after_toolcall 的 result 文本。"""
    for e in stages(events, "after_toolcall", tool):
        r = e.get("result")
        if isinstance(r, str) and r.strip():
            return r
    return ""


FAILS = []


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
        return
    print("  FAIL  %s%s" % (name, ("  —— " + detail) if detail else ""))
    FAILS.append(name)


def main():
    if len(sys.argv) < 2:
        print("usage: e2e-structure.py <cli.sock>")
        return 2
    sock = sys.argv[1]

    # ── 1. 基座工具：admin_child（分层路由的基座分支）──
    print("[1/5] !admin —— 基座登记的工具（admin_child）")
    ev = run(sock, "!admin")
    called = [c.get("tool") for c in tool_calls(ev)]
    check("admin_child 被调用", "admin_child" in called, "实际 tool_call=%r" % called)
    r = result_of(ev, "admin_child")
    check("admin_child 有结果（没被判 工具不存在）", bool(r), "result=%r" % r[:120])
    check("结果不是 未执行/不存在 类错误",
          "未执行" not in r and "not found" not in r.lower(), "result=%r" % r[:200])

    # ── 2. 实例视图：input_channels（IOView → DeviceFace）──
    print("[2/5] !chlist —— 读本实例视图（input_channels）")
    ev = run(sock, "!chlist")
    called = [c.get("tool") for c in tool_calls(ev)]
    check("input_channels 被调用", "input_channels" in called, "实际=%r" % called)
    r = result_of(ev, "input_channels")
    check("视图给得出通道清单", "inputch" in r or "归属" in r, "result=%r" % r[:160])

    # ── 3. 插件工具：knowledge_list（device 执行链）──
    print("[3/5] !plugtool —— 插件工具（device 执行链 dispatch ②）")
    ev = run(sock, "!plugtool")
    called = [c.get("tool") for c in tool_calls(ev)]
    check("knowledge_list 被调用", "knowledge_list" in called, "实际=%r" % called)
    after = stages(ev, "after_toolcall", "knowledge_list")
    check("走过完整三阶段（有 after_toolcall）", bool(after), "stage 缺失")

    # ── 4. 建子：admin_child(create) ──
    #
    # ★ 必须用**唯一 id**：实例登记表跨重启持久化（<data>/agents/instances.json），
    #   固定 id 在第二次跑时会被判重跳过（Construct 幂等）⇒ create 报"已创建"
    #   但**没有新建**，子侧事件不会出现。那不是缺陷，是判重的正确行为；
    #   用固定 id 会让 e2e 把"判重正确"误读成"子没开工"（实测踩过）。
    child_id = "e2e-%d" % (int(time.time()) % 1000000)
    print("[4/5] !mkchild %s —— 建驻留子（跨实例视图的起点）" % child_id)
    ev = run(sock, "!mkchild " + child_id)
    r = result_of(ev, "admin_child")
    check("子被创建", (child_id in r) or ("已创建" in r), "result=%r" % r[:200])
    # 子应该自己开工：出现 is_child:true 的事件
    child_events = [e for e in ev if e.get("is_child") is True]
    check("子真的开工了（出现 is_child:true 事件）", bool(child_events),
          "没有子侧事件")

    # ── 5. 子自己的视图 ──
    #
    # ★ 这一步故意在**子侧**验，而不是"主 agent 列子"。
    #
    #   原因：`!mkchild` 把 cli 通道划给了子（`input_chs: "cli"` ⇒ Assign），
    #   所以此后 cli 输入一律路由给**子**。于是 `!listchild` 由子执行，
    #   它列出的是"子自己的下级"（没有）—— 语义完全正确，不是缺陷。
    #
    #   而"通道划给谁就归谁"正是本轮改造要验的东西（每实例按 Owner 过滤）。
    #   所以这一步改成：确认后续输入确实**由子处理**（is_child:true），
    #   即"通道归属生效、视图隔离生效"。
    print("[5/5] !listchild —— 确认通道归属生效（输入转到子侧）")
    ev = run(sock, "!listchild")
    handlers = {e.get("agent_id") for e in tool_calls(ev) if e.get("tool") == "admin_child"}
    child_events = [e for e in ev if e.get("is_child") is True]
    check("输入已路由到子（出现子侧事件）", bool(child_events),
          "没有子侧事件 —— 通道归属没生效")
    check("执行者是子而非主 agent", child_id in handlers,
          "handler agent_id=%r（期望 %r）" % (handlers, child_id))
    # 子查自己的下级 ⇒ 空是对的（语义正确，不是失败）。
    #
    # ★ 判据看"每个类型都是 0 个实例"，而不是某句固定文案：
    #   `admin_child(action=list)` 会先列**类型摘要**再列实例，
    #   所以"没有下级"的表现是"全部类型 0 个实例"，不是"返回空串"。
    r = result_of(ev, "admin_child")
    empty = ("当前没有" in r) or (r.strip() == "") or (
        "0 个实例" in r and "1 个实例" not in r and "2 个实例" not in r)
    check("子自己的视图里没有下级（语义正确）", empty,
          "result=%r" % r[:200])

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— 五条执行路径在真实内核上均通")
    return 0


if __name__ == "__main__":
    sys.exit(main())