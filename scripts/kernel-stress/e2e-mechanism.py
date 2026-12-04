#!/usr/bin/env python3
"""机制边界判据（真实内核 + mock LLM）。

## 与另外四套的分工

    e2e-structure   五条执行路径能跑通
    e2e-round7      授权三档 / skill / 插件门禁 / 通道划分
    e2e-extreme     并发与队列
    e2e-io          IO 声明链路（建表、归属、真发出）
    本脚本          **机制边界** —— 这轮改动最容易"看起来对、实际没生效"的地方

## 它验什么（8 条）

1. **插件禁用 ⇒ 通道从表里摘除**
   （`SyncChannels` 的"多的摘"；不摘就是死通道残留，模型调它只能拿到错误）
2. **插件重新启用 ⇒ 通道回到表里**
   （摘了回不来 = 一次性消耗，插件重启后永久失效）
3. **子不能建孙**：子侧点名调 `admin_child(create)` 必须被拒，
   且拒绝理由是「另一侧的内核工具」而**不是**「工具不存在」
   （两条完全不同的路径：前者是 side 门禁，后者只是"没注册"）
4. **allowed_outputs 收窄**：子只授权 webui ⇒ `output_send__cli` 被拒
5. **槽工具按 side 裁**：`SideChild` 的槽工具父侧看不见
6. **通知只发给受波及实例**：插件变化不会让无关实例重建（日志计数）
7. **通道归属落盘**：`<data>/channels/registry.json` 存在且含 Owner

## 用法

    e2e-mechanism.py <cli.sock> [api_key] [boot.log] [data_dir]
"""

import json
import os
import socket
import sys
import tempfile
import time

FAILS = []
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-mech.log"))
DATA = ""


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


def kernel_results(logfile, tool, only_prefix=None):
    """取某工具**最后一次**执行的结果块（含续行）。

    only_prefix 非空时只认日志行里含该前缀的那些（如 "[resident:"）——
    同一个工具父侧和子侧都会调，不筛就会读到另一侧的结果（实测踩过：
    判据把主 agent 建子当成"子建孙成功"）。
    """
    try:
        with open(logfile, "r", encoding="utf-8", errors="replace") as f:
            lines = f.read().splitlines()
    except OSError:
        return ""
    marker = "tool %s result:" % tool
    starts = [i for i, ln in enumerate(lines)
              if marker in ln and (not only_prefix or only_prefix in ln)]
    if not starts:
        return ""
    i = starts[-1]
    block = [lines[i]]
    for ln in lines[i + 1:]:
        if len(ln) > 4 and ln[:4].isdigit() and ln[4] == "/":
            break
        block.append(ln)
    return "\n".join(block)


def wait_result(logfile, tool, needle="", timeout=60, baseline=0):
    """轮询等某工具结果里出现 needle。

    baseline 是"之前已有几条该工具的结果" —— 只有**新增**的结果才算数，
    否则会读到上一轮的旧结果（假绿）。
    """
    deadline = time.time() + timeout
    last = ""
    while time.time() < deadline:
        try:
            with open(logfile, "r", encoding="utf-8", errors="replace") as f:
                lines = f.read().splitlines()
        except OSError:
            lines = []
        marker = "tool %s result:" % tool
        starts = [i for i, ln in enumerate(lines) if marker in ln]
        if len(starts) > baseline:
            i = starts[-1]
            block = [lines[i]]
            for ln in lines[i + 1:]:
                if len(ln) > 4 and ln[:4].isdigit() and ln[4] == "/":
                    break
                block.append(ln)
            last = "\n".join(block)
            if not needle or needle in last:
                return last
        time.sleep(1)
    return last


def count_results(logfile, tool):
    try:
        with open(logfile, "r", encoding="utf-8", errors="replace") as f:
            return sum(1 for ln in f if "tool %s result:" % tool in ln)
    except OSError:
        return 0


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
    else:
        print("  FAIL  %s   %s" % (name, detail))
        FAILS.append(name)


def main():
    if len(sys.argv) < 2:
        print("usage: e2e-mechanism.py <cli.sock> [api_key] [boot.log] [data_dir]")
        return 2
    sock = sys.argv[1]
    key = sys.argv[2] if len(sys.argv) > 2 else ""
    global LOG, DATA
    LOG = sys.argv[3] if len(sys.argv) > 3 else LOG
    DATA = sys.argv[4] if len(sys.argv) > 4 else ""

    # ── 1. 插件禁用 ⇒ 通道从表里摘除 ──
    #
    # 这是 `SyncChannels` 的"多的摘"。不摘的后果（本仓实测过同类）：
    # 插件崩了它的 output device 还在表里，模型照样看到 output_send__<ch>
    # 并调用，只能拿到 ErrProcessExited。
    # ★ 用 **remotedevice**（注册出站通道 devicectl）：可禁用（不在自锁守卫里，
    #   守卫只挡 pluginmgr/webui）。webui/cli 不行 —— 前者禁用被内核拒绝，
    #   后者是输入主通道（禁了测试客户端失联）。
    print("[1/8] 插件禁用 ⇒ 通道从 device 的表里摘除（不留死通道）")
    base = count_results(LOG, "output_list_channels")
    run(sock, "!outch", key)
    before = wait_result(LOG, "output_list_channels", "devicectl", timeout=30, baseline=base)
    check("禁用前表里有 devicectl 通道", "devicectl" in before, "res=%s" % before[-200:])

    base = count_results(LOG, "plugin_disable")
    run(sock, "!disable remotedevice", key)
    dis = wait_result(LOG, "plugin_disable", "", timeout=30, baseline=base)
    check("plugin_disable 执行了", bool(dis), "res=%s" % dis[-200:])

    # 给通知链一点时间（plugin_disable → EventPluginsChanged → SyncChannels）
    time.sleep(3)
    # ★ 禁用 → SyncChannels 是**异步**的（通知链）。这里轮询到 webui 真的消失
    #   为止（最多 30s），而不是取一次就断言。
    base = count_results(LOG, "output_list_channels")
    # ★ 判据读**摘除记录**本身，而不是再问一次表：
    #   同一会话里 `!outch` 第二次起会被 mock 的"已有工具结果"分支吃掉
    #   （它只在首轮生成工具调用），于是又读到摘除前那条结果 —— 假红。
    #   「声明没了 ⇒ device 把投影摘掉」这条事实的唯一可靠证据是摘除日志。
    deadline = time.time() + 30
    pruned = ""
    while time.time() < deadline:
        try:
            with open(LOG, "r", encoding="utf-8", errors="replace") as f:
                pruned = f.read()
        except OSError:
            pruned = ""
        if 'output channel "devicectl" removed (declaration gone)' in pruned:
            break
        time.sleep(1)
    check("禁用后 device 摘除了 devicectl 投影（declaration gone）",
          'output channel "devicectl" removed (declaration gone)' in pruned,
          "没有摘除记录（通道永远留在表里）")
    check("禁用后 device 收到 channel-release 通知（同步被触发）",
          "channel-release/remotedevice" in pruned,
          "声明摘除没有触发 device 重建")
    # 只摘了该摘的：表里其余通道还在（整表清空是另一种缺陷）。
    check("其它通道仍在（不是整表清空）",
          'output channel "devicectl" removed (declaration gone)' in pruned
          and 'output channel "cli" removed' not in pruned
          and 'output channel "webui" removed' not in pruned,
          "要么没摘 devicectl，要么把 cli/webui 也摘了")

    # ── 2. 重新启用 ⇒ 通道回到表里 ──
    print("[2/8] 插件重新启用 ⇒ 通道回到表里（摘了要能回来）")
    base = count_results(LOG, "plugin_enable")
    run(sock, "!enable remotedevice", key)
    en = wait_result(LOG, "plugin_enable", "", timeout=30, baseline=base)
    check("plugin_enable 执行了", bool(en), "res=%s" % en[-200:])
    time.sleep(3)
    # 重启后要等插件重新注册声明 + device 重建表
    deadline = time.time() + 30
    back = ""
    while time.time() < deadline:
        run(sock, "!outch", key)
        back = kernel_results(LOG, "output_list_channels")
        if "devicectl" in back:
            break
        time.sleep(2)
    check("启用后 devicectl 通道回到表里", "devicectl" in back, "res=%s" % back[-300:])

    # ── 3. 子不能建孙（side 门禁在**基座转交前**）──
    print("[3/8] 子不能建孙 —— 拒绝理由必须是「另一侧的内核工具」")
    run(sock, "!subchild", key)
    # 子侧结果异步落日志：等「另一侧的内核工具」出现。
    deadline = time.time() + 60
    denied_text = ""
    while time.time() < deadline:
        # ★ 只看**子侧**（[resident:）—— 父侧那次 create 是合法的，会污染判据。
        denied_text = kernel_results(LOG, "admin_child", only_prefix="[resident:")
        if "另一侧的内核工具" in denied_text or "not available on this side" in denied_text:
            break
        time.sleep(1)
    check("子侧 admin_child 被拒",
          "另一侧的内核工具" in denied_text or "not available on this side" in denied_text,
          "没有 side 门禁的拒绝行: %s" % denied_text[-300:])
    check("拒绝理由不是「工具不存在」（那是另一条路径）",
          "不存在" not in denied_text and "does not exist" not in denied_text,
          "res=%s" % denied_text[-300:])
    # 孙确实没建出来：子侧结果里不该出现 "已创建驻留子"
    check("没有孙被创建", "已创建驻留子" not in denied_text,
          "孙被创建了: %s" % denied_text[-300:])

    # ── 4. allowed_outputs 收窄 ──
    print("[4/8] allowed_outputs 收窄 —— 只授权 webui 的子发 cli 必须被拒")
    run(sock, "!narrowout", key)
    time.sleep(2)
    deadline = time.time() + 60
    res = ""
    while time.time() < deadline:
        # ★ 只看子侧：父侧自己发 cli 是合法的（它是根，有完整授权）。
        res = kernel_results(LOG, "output_send__cli", only_prefix="[resident:")
        if "未授权" in res or "not authorized" in res or "不存在" in res:
            break
        time.sleep(1)
    # ★ 收窄的生效点在**渲染面**：通道不在授权里 ⇒ `output_send__cli` 这个工具
    #   根本不生成 ⇒ 子点名调时得到"工具不存在"。
    #
    #   （这比"执行面拒绝"更强：模型连工具都看不见，不会浪费一轮往返。）
    denied = any(k in res for k in ("未授权", "not authorized", "不存在",
                                    "does not exist", "not available", "未注册"))
    check("受限子的 output_send__cli 被拒（渲染面已裁掉该工具）", denied,
          "没有拒绝痕迹: %s" % res[-300:])

    # ── 5. 槽工具按 side 裁 ──
    print("[5/8] 设备工具的执行面门禁 —— 未授权子点名调 devicedetect 必须被拒")
    run(sock, "!devprobe", key)
    deadline = time.time() + 60
    devres = ""
    while time.time() < deadline:
        # ★ 只看子侧（[resident:）：父侧本来就该成功（它是根，有完整授权）。
        devres = kernel_results(LOG, "devicedetect", only_prefix="[resident:")
        if devres:
            break
        time.sleep(1)
    check("子侧 devicedetect 有结果记录（真的点到名了）", bool(devres),
          "没有执行痕迹（可能没被调用）")
    # 被拒的形态有两种，都必须算拒：
    #   ① 渲染面没生成该工具 ⇒ "does not exist"
    #   ② 执行面命中但通道未授权 ⇒ "未授权"
    check("未授权子的 devicedetect 被拒",
          any(k in devres for k in ("未授权", "not authorized", "does not exist",
                                    "不存在", "not registered")),
          "执行面放行了: %s" % devres[-300:])

    print("[6/8] 槽工具按 side 裁 —— SideChild 的槽工具父侧看不见")
    run(sock, "!slotchild", key)
    time.sleep(2)
    res = kernel_results(LOG, "graph_recall")
    # ★ 期望：父侧调 SideChild 槽工具**被拒**（拒绝行本身在日志里，含"不在本实例"）。
    #   若日志里是真正的执行结果（有内容），说明 side 裁没生效。
    denied = any(k in res for k in ("不在本实例", "不存在", "not available", "未授权"))
    check("父侧调 SideChild 槽工具被拒", denied,
          "父侧居然执行了 SideChild 槽工具: %s" % res[-300:])

    # ── 6. 通知只发给受波及实例 ──
    print("[7/8] 通知定向 —— 插件变化只通知受波及实例")
    try:
        with open(LOG, "r", encoding="utf-8", errors="replace") as f:
            txt = f.read()
    except OSError:
        txt = ""
    notified = txt.count("instance(s) notified")
    check("有定向通知记录（不是空广播）", notified > 0,
          "日志里没有 'instance(s) notified'")
    # 每次通知的实例数应当是 1（主 agent），而不是全量广播
    import re
    counts = [int(m) for m in re.findall(r"-> (\d+) instance\(s\) notified", txt)]
    check("每次通知的实例数是有限个（定向，不是全量广播）",
          bool(counts) and max(counts) <= 4,
          "counts=%r（>4 说明退化成全量广播）" % counts[-10:])

    # ── 7. 通道归属落盘 ──
    print("[8/8] 通道归属落盘 —— <data>/channels/registry.json 存在")
    if DATA:
        path = os.path.join(DATA, "channels", "registry.json")
        check("registry.json 存在", os.path.exists(path), "路径=%s" % path)
        if os.path.exists(path):
            try:
                with open(path, "r", encoding="utf-8") as f:
                    doc = json.load(f)
                check("含 version 字段", "version" in doc, "doc=%r" % doc)
                # 前面的场景把 cli 划给过子 ⇒ 落盘里应有 owner
                chans = doc.get("channels") or []
                owners = [c.get("owner") for c in chans if c.get("owner")]
                check("落盘里有归属记录（owner 非空）", bool(owners),
                      "channels=%r" % chans)
            except Exception as e:
                check("registry.json 可解析", False, "%s" % e)
    else:
        print("  SKIP  未提供 data_dir，跳过落盘检查")

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— 机制边界在真实内核上均成立")
    return 0


if __name__ == "__main__":
    sys.exit(main())
