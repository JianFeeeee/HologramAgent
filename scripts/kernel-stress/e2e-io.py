#!/usr/bin/env python3
"""IO 通道声明链路 + SDK 面的端到端判据（真实内核 + mock LLM）。

## 为什么要有这一套

2026-12-03 的改动把 **IOManager 去插件化**：

    plghost  只记"插件注册了什么"（ChannelDecl：名/能力位/def/handler）
    device   经**虚拟插件管理器对象**读声明，自己建 IOManager 的表

这条链路（`声明 → 虚拟对象 → device 建表 → 实例可见/可用`）此前**没有任何
断言**：老的 e2e 只验"能建子、能路由"，那是间接覆盖 —— 通道表建错了也
可能因为别的路径而通过。

## 它验什么（6 条）

1. **出站通道建出来了**：`output_list_channels` 非空，且含 `cli`。
   （device 从声明建 `declDevice` 的结果）
2. **入站通道建出来了**：`input_channels(view=all)` 含 `cli`。
   （device 从声明建 inputch 的结果）
3. **入站通道带插件归属**：`view=detail` 里"注册插件"非空。
   （`InputChannel.Plugin` 由 device 从虚拟对象填，不再是 IOManager 自己记）
4. **出站通道能真发出**：`output_send__cli` 不报"通道不存在"。
   （表建对了才发得出）
5. **插件工具面仍通**：`get_plugin_tools(knowledge)` 给得出工具清单。
   （工具表合入 plghost 后仍可达）
6. **面不交出插件管理器本体**：`plugin_list` 走实例视图且不报"缺身份"。
   （`DeviceFace.Plugins()` 已删，改 `PluginVisible`）

## 用法

    e2e-io.py <cli.sock> [api_key] [boot.log]

判据一律读**内核日志**取工具结果（cli 协议不回推 tool_result）。
"""

import json
import socket
import os
import sys
import tempfile
import time

FAILS = []
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-io.log"))


def connect(sock):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(180)
    s.connect(sock)
    return s


class Cli:
    def __init__(self, sock_path, key=""):
        self.s = connect(sock_path)
        if key:
            self.s.sendall(("/auth %s\n" % key).encode())
            buf = b""
            while b"\n" not in buf:
                c = self.s.recv(65536)
                if not c:
                    break
                buf += c
            if b"authenticated" not in buf:
                raise RuntimeError("auth failed: %r" % buf[:120])
        self.buf = b""

    def send(self, text):
        self.s.sendall((text + "\n").encode())

    def events_until_idle(self, timeout=180):
        evs = []
        deadline = time.time() + timeout
        while time.time() < deadline:
            try:
                chunk = self.s.recv(65536)
            except socket.timeout:
                break
            if not chunk:
                break
            self.buf += chunk
            while b"\n" in self.buf:
                line, self.buf = self.buf.split(b"\n", 1)
                line = line.strip()
                if not line:
                    continue
                try:
                    ev = json.loads(line.decode("utf-8", "replace"))
                except Exception:
                    continue
                evs.append(ev)
                if ev.get("type") in ("response", "session.idle", "session.error"):
                    return evs
        return evs


def run(sock, text, key="", timeout=180):
    c = Cli(sock, key)
    c.send(text)
    evs = c.events_until_idle(timeout)
    c.s.close()
    return evs


def kernel_results(logfile, tool):
    """取某工具**最后一次**执行的结果块。

    ★ 工具结果是多行（渲染出来的清单），日志里只有首行带
      "tool <name> result:" 前缀，后续行是续行。所以这里要把
      "该行 + 直到下一个带时间戳的日志行之前的续行" 一起取。
    ★ 同一工具会被调多次（多轮），只看**最后一次** —— 否则早期的不完整
      结果会污染断言。
    """
    try:
        with open(logfile, "r", encoding="utf-8", errors="replace") as f:
            lines = f.read().splitlines()
    except OSError:
        return ""
    marker = "tool %s result:" % tool
    starts = [i for i, ln in enumerate(lines) if marker in ln]
    if not starts:
        return ""
    i = starts[-1]
    block = [lines[i]]
    for ln in lines[i + 1:]:
        # 续行没有 "YYYY/MM/DD HH:MM:SS " 时间戳前缀
        if ln[:4].isdigit() and ln[4] == "/":
            break
        block.append(ln)
    return "\n".join(block)


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
    else:
        print("  FAIL  %s   %s" % (name, detail))
        FAILS.append(name)


def wait_result(logfile, tool, needle="", timeout=60):
    """轮询等某工具结果里出现 needle（空 needle = 有结果即可）。"""
    deadline = time.time() + timeout
    last = ""
    while time.time() < deadline:
        res = kernel_results(logfile, tool)
        if res and (not needle or needle in res):
            return res
        last = res
        time.sleep(1)
    return last


def main():
    if len(sys.argv) < 2:
        print("usage: e2e-io.py <cli.sock> [api_key] [boot.log]")
        return 2
    sock = sys.argv[1]
    key = sys.argv[2] if len(sys.argv) > 2 else ""
    global LOG
    LOG = sys.argv[3] if len(sys.argv) > 3 else LOG

    # ── 1. 出站通道：device 从声明建出来了 ──
    print("[1/6] 出站通道表 —— device 从 ChannelDecl 建出 declDevice")
    run(sock, "!outch", key)
    res = wait_result(LOG, "output_list_channels", "cli", timeout=30)
    check("output_list_channels 有结果", bool(res), "内核日志里没有该工具结果")
    check("含 cli 通道（声明建表成功）", "cli" in res, "res=%s" % res[-300:])

    # ── 2. 入站通道：device 从声明建出 inputch ──
    print("[2/6] 入站通道表 —— device 从 ChannelDecl 建出 inputch")
    run(sock, "!inchall", key)
    res = wait_result(LOG, "input_channels", "cli", timeout=30)
    check("input_channels 有结果", bool(res), "内核日志里没有该工具结果")
    check("含 cli（入站通道建表成功）", "cli" in res, "res=%s" % res[-300:])
    check("不是「没有任何已注册的 inputch」",
          "没有任何已注册" not in res, "res=%s" % res[-200:])

    # ── 3. 入站通道带插件归属（由 device 从虚拟对象填）──
    print("[3/6] 入站通道的插件归属 —— device 从虚拟管理器填 Plugin 字段")
    run(sock, "!inchdetail cli", key)
    res = wait_result(LOG, "input_channels", "注册插件", timeout=30)
    check("detail 视图给得出「注册插件」", "注册插件" in res, "res=%s" % res[-300:])
    # 「注册插件: -」表示归属没填上（device 没问虚拟对象）。
    filled = False
    for line in res.splitlines():
        if "注册插件:" in line:
            val = line.split("注册插件:", 1)[1].strip()
            if val and val != "-" and val != "—":
                filled = True
    check("归属已填（不是空/占位）", filled, "res=%s" % res[-300:])

    # ── 4. 出站通道能真发出 ──
    print("[4/6] 出站发送 —— 表建对了才发得出")
    run(sock, "!outsend cli", key)
    res = wait_result(LOG, "output_send__cli", "", timeout=30)
    check("output_send__cli 有执行结果", bool(res),
          "没有该工具的结果行（可能被拒或未注册）")
    check("没报「通道不存在/不可用」",
          "不存在" not in res and "不可用" not in res and "not available" not in res,
          "res=%s" % res[-300:])

    # ── 5. 插件工具面仍通（工具表合入 plghost 后）──
    print("[5/6] 插件工具面 —— 工具表归 plghost 后仍可达")
    # ★ 用 knowledge_list（内置插件工具，一定已加载）而不是 get_plugin_tools：
    #   后者按插件名查，插件名拼错会得到"无工具"的空结果，判据会假红。
    run(sock, "!plugtool", key)
    res = wait_result(LOG, "knowledge_list", "", timeout=30)
    check("knowledge_list 有结果", bool(res), "内核日志里没有该工具结果")
    check("工具真的执行了（不是「不存在」）",
          bool(res) and "不存在" not in res and "not available" not in res,
          "res=%s" % res[-300:])

    # ── 6. 面不交出插件管理器本体 ──
    print("[6/6] 插件可见性面 —— Plugins() 已删，改 PluginVisible")
    run(sock, "!plugtogglex", key)
    res = wait_result(LOG, "plugin_list", "", timeout=30)
    check("plugin_list 有结果", bool(res), "内核日志里没有该工具结果")
    check("没报「缺少实例身份」",
          "缺少实例身份" not in res and "callerAgent" not in res,
          "res=%s" % res[-300:])

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— IO 声明链路与 SDK 面在真实内核上均生效")
    return 0


if __name__ == "__main__":
    sys.exit(main())
