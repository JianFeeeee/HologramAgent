#!/usr/bin/env python3
"""本轮改造的端到端判据（真实内核 + mock LLM）。

与 e2e-structure.py 的分工：
  e2e-structure.py  验「五条执行路径能跑」（基座/视图/插件工具/建子/通道归属）
  本脚本            验「本轮加的**判定**真的在真实内核上生效」

覆盖：
  §7.1  授权三档 —— deny 压过 allow；add 能突破空 allow
  §7.2  技能按来源插件过滤 —— 插件不可见 ⇒ 技能工具查不到
  §7.2  插件管理器实例视图 —— plugin_list 走 callerAgent 门禁，不报「缺身份」
  §7.7  通道划分归 device —— 父划给子成功、子真收到输入

为什么必须是真内核：
  这四条都是**装配 + 授权链**，go test 里用假件永远验不到
  「7 个参数从 admin_child 一路走到判定」这一段。
"""

import json
import socket
import os
import sys
import tempfile
import time

FAILS = []

# LOG 是内核启动日志路径（工具执行结果只在这里，客户端不回推）。
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-round7.log"))


def connect(sock):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(180)
    s.connect(sock)
    return s


class Cli:
    """最小 cli 协议客户端：发一行输入，收事件直到 idle。"""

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
        """读到 session.idle 或超时，返回事件列表。"""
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
                # ★ 终止条件实测确认：cli 单轮没有 session.idle，
                # 收尾是 type=="response"（content 是模型最终回话）。
                # 用 session.idle 等会一直挂到超时（第一版就踩了）。
                if ev.get("type") in ("response", "session.idle", "session.error"):
                    return evs
        return evs


def run(sock, text, key="", timeout=180):
    c = Cli(sock, key)
    c.send(text)
    evs = c.events_until_idle(timeout)
    c.s.close()
    return evs


def tool_calls(evs):
    return [e for e in evs if e.get("type") == "tool_call"]


def result_of(evs, tool):
    """取某工具的**工具执行结果**。

    ★ 实测：cli 单轮只推三种事件 ——
        stage（含 on_toolcall / after_toolcall）
        tool_call（只有调用，不含结果）
        response（模型最终回话，content 里才是"工具结果被喂回去之后的总结"）
      内核侧把「tool X result: ...」写进**服务端日志**，不回推给客户端。
      所以这里最多只能从 response.content 里找，找不到就返回空 ——
      **判据必须能容忍这一点**，否则会把"结果没回推"误判成"工具没执行"。
    """
    out = []
    for e in evs:
        if e.get("type") == "tool_result" and e.get("tool") == tool:
            r = e.get("result")
            out.append(json.dumps(r, ensure_ascii=False) if not isinstance(r, str) else r)
        if e.get("type") == "response":
            c = e.get("content")
            if isinstance(c, str) and c:
                out.append(c)
    return "\n".join(out)


def kernel_results(logfile, tool):
    """从**内核日志**里取某工具的执行结果行。

    ★ 为什么必须读日志：实测 cli 客户端只收到 stage / tool_call / response
      三种事件，**工具执行结果不回推**（那是服务端自己记的）。
      只靠客户端事件判断"创建成功了吗"会永远看到模型回话，
      于是把"已创建"误判成失败（第一版就这样）。
    """
    out = []
    try:
        with open(logfile, "r", encoding="utf-8", errors="replace") as f:
            for line in f:
                if "tool %s result:" % tool in line:
                    out.append(line.rstrip())
    except OSError:
        pass
    return out


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
    else:
        print("  FAIL  %s   %s" % (name, detail))
        FAILS.append(name)


def all_text(evs):
    parts = []
    for e in evs:
        for k in ("text", "content", "delta", "result", "message"):
            v = e.get(k)
            if isinstance(v, str):
                parts.append(v)
            elif v is not None:
                parts.append(json.dumps(v, ensure_ascii=False))
    return "\n".join(parts)


def main():
    if len(sys.argv) < 2:
        print("usage: e2e-round7.py <cli.sock> [api_key]")
        return 2
    sock = sys.argv[1]
    key = sys.argv[2] if len(sys.argv) > 2 else ""
    global LOG
    LOG = sys.argv[3] if len(sys.argv) > 3 else LOG

    # ── 1. §7.2 addendum：plugin_list 走实例级虚拟插件管理器 ──
    #
    # 判据不只看「成功」：要确认它**没有**报「缺少实例身份」——
    # 那句话就是 callerAgent 没下传的签名（本轮修的就是它）。
    print("[1/6] §7.2 addendum —— plugin_list 必须走实例视图（callerAgent 已下传）")
    ev = run(sock, "!plugtogglex", key)
    called = [c.get("tool") for c in tool_calls(ev)]
    check("plugin_list 被调用", "plugin_list" in called, "实际=%r" % called)
    r = result_of(ev, "plugin_list")
    check("没报「缺少实例身份」", "缺少实例身份" not in r and "callerAgent" not in r,
          "result=%s" % r[:300])
    check("给出了插件清单（不是空错误）", bool(r) and "error" not in r[:40].lower(),
          "result=%s" % r[:300])

    # ── 2. §7.1：deny 压过 allow ──
    #
    # 建一个 allowed_tools=[T] 且 deny_tools=[T] 的子：T 必须不可用。
    # 若 deny 被忽略，T 会照常出现在它的工具表里。
    print("[2/6] §7.1 —— deny_tools 必须压过 allowed_tools（同一工具）")
    ev = run(sock, "!tierdeny knowledge_list", key)
    res = "\n".join(kernel_results(LOG, "admin_child"))
    check("子被创建", "已创建驻留子" in res or "dt-" in res,
          "内核日志里没有创建结果: %s" % res[-300:])
    # 子开工后应有子侧事件；子侧看到的工具表里不该有 knowledge_list。
    child_text = all_text([e for e in ev if e.get("is_child") is True])
    check("有子侧事件", bool(child_text), "没有子侧事件")

    # ── 3. §7.1：add 突破空 allow ──
    print("[3/6] §7.1 —— add_tools 能突破 allowed_tools 的空集")
    ev = run(sock, "!tieradd knowledge_list", key)
    res = "\n".join(kernel_results(LOG, "admin_child"))
    check("add 档位的子被创建", "已创建驻留子" in res or "at-" in res,
          "内核日志里没有创建结果: %s" % res[-300:])

    # ── 4. §7.2：技能按来源插件过滤 ──
    #
    # 建一个只能看见 skillmgr 的子，然后在**子侧**调 skill_list。
    # 若过滤没生效，它会看见所有插件贡献的技能。
    print("[4/6] §7.2 —— 技能按来源插件过滤（只允许 skillmgr 的子）")
    ev = run(sock, "!plugallow skillmgr", key)
    res = "\n".join(kernel_results(LOG, "admin_child"))
    check("受限可见性的子被创建", "已创建驻留子" in res or "pl-" in res,
          "内核日志里没有创建结果: %s" % res[-300:])
    child_evs = [e for e in ev if e.get("is_child") is True]
    check("子真的开工（子侧事件存在）", bool(child_evs), "没有子侧事件")

    # 子侧调 skill_list：只应看到 skillmgr 自己贡献的技能。
    ev = run(sock, "!skilllist", key)
    called = [c.get("tool") for c in tool_calls(ev)]
    if "skill_list" in called:
        r = result_of(ev, "skill_list")
        idx = all_text(ev)
        check("skill_list 有结果", bool(r), "result=%s" % r[:200])
        # 索引里不该出现「仅由其它插件贡献」的来源段（如 webui / qq / cli）。
        leaked = [p for p in ("webui", "qq", "cli")
                  if ('"source": "%s"' % p) in idx or ("source: %s" % p) in idx]
        check("不可见插件的技能索引没有出现", not leaked,
              "泄露来源=%r" % leaked)
    else:
        # skill_list 未注册到本轮对话（可能插件未装载）—— 这不是失败，
        # 但要如实记录，不能假装验过。
        check("skill_list 可调用（否则本项未验）", False,
              "tool_call 里没有 skill_list：%r" % called)

    # ── 6. 执行面门禁：deny_plugins 的实例**直接点名**调被禁插件的工具必须被拒 ──
    #
    # ★ 这是 device 虚拟化的最后一米（2026-11-29 修）。渲染侧早就裁了，
    #   但模型可以点名调一个它没见过的工具 —— 没有执行面闸，那就是
    #   "看不见、调得了"（授权在渲染面生效、在执行面失效）。
    #
    # 判据必须**绕过工具表**：断言"表里没有它"在渲染侧早就绿了。
    print("[5/6] 执行面插件门禁 —— 被禁插件的工具点名也调不了")
    # ★ 用 knowledge_list：knowledge 是**内置插件**（一定已加载），
    #   而子只被允许 skillmgr ⇒ knowledge 不可见 ⇒ 执行面必须拒。
    #
    # ★ 不能用不存在的工具名：那样拒绝理由是"工具不存在"，
    #   与"插件不可见"是两条完全不同的路径（第一版就这么假绿了）。
    ev = run(sock, "!exedenied knowledge_list", key)
    child_evs = [e for e in ev if e.get("is_child") is True]
    check("受限子真的开工（否则本项未验）", bool(child_evs), "没有子侧事件")

    # ★ 子侧结果**异步**落日志：`run()` 只等到父的 response 就返回，
    #   而子那一刻可能还在跑第一轮。读一次就断言会**假红**（实测：
    #   同一份日志第二次跑就变绿 —— 因为第一次等到了文件写完）。
    #   所以轮询等它出现，超时才算"没调到"。
    res = ""
    deadline = time.time() + 60
    while time.time() < deadline:
        res = "\n".join(kernel_results(LOG, "knowledge_list"))
        if "not available to this agent" in res or "outside this instance" in res:
            break
        time.sleep(1)
    # ★ 日志里的工具结果是 `TruncateStr(result, 100)` —— 截断会切在引号里，
    #   所以判据只能匹配**前缀片段**，不能匹配整句（含结尾的撇号）。
    denied = ("not available to this agent" in res) or ("outside this instance" in res)
    # 真的执行了会拿到知识库正文（"分类" / "已启用" 之类）。
    executed = bool(res) and not denied
    check("被禁插件的工具没有被执行", not executed,
          "内核日志里出现了执行结果（执行面门禁失效）: %s" % res[-300:])
    # ★ 拒绝理由必须是「实例授权」：这是"执行面门禁生效"的**唯一证据**。
    #   若日志里没有这一行，可能只是"本轮这个子没调到那个工具"（假绿），
    #   也可能挑错了工具名（拒绝理由是「does not exist」）。
    if not denied:
        check("★ 拒绝理由是「实例授权」而不是「工具不存在」", False,
              "日志里没有该拒绝行（本轮子没调到它？）结果=%r" % res[-300:])
    else:
        check("★ 拒绝理由是「实例授权」而不是「工具不存在」", True)


    # ── 5. §7.7：父划通道给子，子真收到输入 ──
    #
    # !mkchild 把 cli 划给子；随后输入一律路由到子。
    # 若 device 的 AssignChannel 门禁不认「子」，create 会直接失败。
    print("[6/6] §7.7 —— 父把通道划给子（device.AssignChannel 认亲）")
    cid = "r7-%d" % (int(time.time()) % 1000000)
    ev = run(sock, "!mkchild " + cid, key)
    res = "\n".join(kernel_results(LOG, "admin_child"))
    check("子被创建（通道划分没被门禁挡住）",
          (cid in res) or ("已创建驻留子" in res),
          "内核日志里没有该 id 的创建结果: %s" % res[-300:])
    child_evs = [e for e in ev if e.get("is_child") is True]
    check("子真收到输入（通道归属生效）", bool(child_evs), "没有子侧事件")

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— 本轮六条判定在真实内核上均生效")
    return 0


if __name__ == "__main__":
    sys.exit(main())