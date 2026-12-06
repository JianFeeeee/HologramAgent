#!/usr/bin/env python3
"""output_send__<ch> 真内核 e2e —— ①~⑦。

前置：私有 netns 里已起 mockllm + homed。
驱动：cli.sock 发文本 → mock LLM 回 tool_call → 真内核执行 → 从 boot.log 取结果。
"""

import os
import socket
import sys
import time

DATA = os.environ.get("KSTRESS_DATA", "/var/tmp/kstress-fresh")
SOCK = os.path.join(DATA, "cli.sock")
LOG = os.path.join(DATA, "boot.log")
KEY = os.environ.get("KCLI_KEY", "618e73dc2968966b94beab4f7fc799e9")

results = []


def check(name, ok, detail=""):
    results.append((name, ok, detail))
    print(("PASS  " if ok else "FAIL  ") + name + (("  :: " + detail[:160]) if detail else ""))


def send(text, wait=1.5):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(30)
    s.connect(SOCK)
    s.sendall(f"/auth {KEY}\n".encode())
    time.sleep(0.1)
    s.sendall((text + "\n").encode())
    time.sleep(wait)
    s.close()


def log_offset():
    """返回日志当前末尾字节偏移。"""
    try:
        with open(LOG, "rb") as f:
            f.seek(0, 2)
            return f.tell()
    except OSError as exc:
        print(f"读取日志失败: {exc}")
        return 0


def read_from(off):
    try:
        with open(LOG, "rb") as f:
            f.seek(off)
            return f.read().decode("utf-8", "replace")
    except OSError:
        return ""


def wait_for(off, needle, timeout=25):
    end = time.time() + timeout
    buf = ""
    while time.time() < end:
        buf = read_from(off)
        if needle in buf:
            return buf
        time.sleep(0.3)
    return buf


def line_with(off, needle, timeout=25):
    buf = wait_for(off, needle, timeout)
    for line in buf.splitlines():
        if needle in line:
            return line.strip()
    return ""


def send_and_get(text, needle, timeout=25):
    """发一条输入，等日志里出现 needle 的行。"""
    off = log_offset()
    send(text)
    return line_with(off, needle, timeout)


# ① 主 agent 调 output_send__cli → 成功
r = send_and_get("!outsend cli", "output_send__cli result:")
check("① output_send__cli 主实例", bool(r) and "does not exist" not in r, r)

# ② 主 agent 调 output_send__webui（存在且已授权的通道）→ 必须成功；
#    qq 在本隔离实例未安装，调它报 does-not-exist 是**正确**行为（见②b）。
r = send_and_get("!outsend webui", "output_send__webui result:")
check("② output_send__webui 已授权通道成功", bool(r) and "does not exist" not in r, r)

# ②b 不存在通道必须如实报"不存在"（不能伪装成授权/成功）
r = send_and_get("!outsend nope", "output_send__nope result:")
check("②b 不存在通道如实报不存在", bool(r) and "does not exist" in r, r)

# ③ _help → 用法正文
r = send_and_get("!outsendhelp cli", "output_send__cli_help result:", timeout=30)
check("③ output_send__cli_help 用法正文", bool(r) and "does not exist" not in r, r)

# ④ 内核层 self-lock：webui 是禁停插件（refuseSelfLock），
#    plugin_disable 必须被拒（这是本项真正要验的：不能靠"工具不存在"兜底）。
r = send_and_get("!disable webui", "plugin_disable result:", timeout=30)
check("④ webui self-lock 拒绝禁用", bool(r) and "拒绝禁用 webui" in r, r)

# ⑤ 子实例（allowed_outputs 收窄）调未授权通道 → 未授权，非不存在
off = log_offset()
send("!narrowout", wait=4.0)
buf = wait_for(off, "未授权", 30)
line = next((ln.strip() for ln in buf.splitlines() if "output_send__cli result:" in ln), "")
check("⑤ 子实例收窄 → 未授权非不存在", "未授权" in line and "does not exist" not in line, line)

# ⑥ devicectl 回归
r = send_and_get("!devprobe", "devicedetect result:", timeout=30)
check("⑥ devicectl/devicedetect 回归", bool(r) and "does not exist" not in r, r)

# ⑦ 数组多发 payload → 逐条
r = send_and_get("!outmulti cli", "output_send__cli result:", timeout=30)
check("⑦ 数组多发逐条", bool(r) and "does not exist" not in r, r)

print("\n==== SUMMARY ====")
passed = sum(1 for _, ok, _ in results if ok)
print(f"{passed}/{len(results)} PASS")
sys.exit(0 if passed == len(results) else 1)
