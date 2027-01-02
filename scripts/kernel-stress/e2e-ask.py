#!/usr/bin/env python3
# ruff: noqa
"""ask 栈端到端判据（真实内核 + mock LLM）。

覆盖：
  1. askuser：工具调用压入 ask 栈 → webui provider 推送 pending → POST
     /api/v1/ask/resolve 提交回答 → askuser 工具把答案返回给模型。
  2. askparent：子 agent 调 askparent 压自己的 ask 栈 → 父收到带 ask_id 的
     [ask-child-request] 消息 → 父调 answer_child 回答 → 子拿到答案。

用法：
    e2e-ask.py <cli.sock> [api_key] [boot.log]
（webui api_key 与 api_key 同值；实例私有 netns 内 webui 地址 127.0.0.1:18080）
"""

import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import time
from typing import Callable

FAILS = []
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-ask.log"))
SOCK = ""
KEY = ""


def connect(sock, key):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(180)
    s.connect(sock)
    if key:
        s.sendall(("/auth %s\n" % key).encode())
        buf = b""
        while b"\n" not in buf:
            c = s.recv(65536)
            if not c:
                raise RuntimeError("auth: 连接被关闭")
            buf += c
        if b"authenticated" not in buf:
            raise RuntimeError("auth failed: %r" % buf[:160])
    return s


def send_and_collect(text, timeout=180):
    s = connect(SOCK, KEY)
    try:
        s.sendall((text + "\n").encode())
        buf = b""
        evs = []
        deadline = time.time() + timeout
        while time.time() < deadline:
            try:
                chunk = s.recv(65536)
            except TimeoutError:
                break
            if not chunk:
                break
            buf += chunk
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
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
    finally:
        s.close()


def kernel_ask_status():
    s = connect(SOCK, KEY)
    try:
        s.sendall(b"/kernel\n")
        buf = b""
        deadline = time.time() + 20
        while time.time() < deadline:
            chunk = s.recv(65536)
            if not chunk:
                break
            buf += chunk
            if b"\n" in buf:
                break
        line = buf.split(b"\n")[0]
        obj = json.loads(line.decode("utf-8", "replace"))
        inner = json.loads(obj["content"])
        sec = (inner.get("sections") or {}).get("ask") or {}
        if isinstance(sec, str):
            sec = json.loads(sec)
        return sec
    finally:
        s.close()


def webui_request(method, path, body=None, timeout=15):
    pidfile = os.path.join(os.path.dirname(SOCK), "pid")
    try:
        with open(pidfile, "r", encoding="utf-8") as f:
            pid = f.read().strip()
    except OSError as e:
        return 0, {"error": str(e)}
    url = "http://127.0.0.1:18080" + path
    args = [
        "nsenter", "-t", pid, "-n", "curl", "-sS", "-m", str(timeout),
        "-w", "\n%{http_code}", "-X", method,
        "-H", "X-API-Key: " + KEY, "-H", "Content-Type: application/json", url,
    ]
    if body is not None:
        args += ["-d", json.dumps(body)]
    try:
        p = subprocess.run(args, capture_output=True, text=True, timeout=timeout + 5)
    except Exception as e:
        return 0, {"error": str(e)}
    out = (p.stdout or "").strip()
    if "\n" not in out:
        return 0, {"error": out or (p.stderr or "").strip()}
    payload, code = out.rsplit("\n", 1)
    try:
        code_i = int(code)
        obj = json.loads(payload) if payload else {}
    except Exception:
        return 0, {"error": payload}
    return code_i, obj


def ask_pending():
    code, obj = webui_request("GET", "/api/v1/ask/pending")
    if code != 200:
        return []
    reqs = obj.get("requests") or []
    return reqs if isinstance(reqs, list) else []


def ask_resolve(rid, answer="", canceled=False, reason=""):
    code, obj = webui_request("POST", "/api/v1/ask/resolve", {
        "request_id": rid, "answer": answer, "canceled": canceled, "reason": reason,
    })
    return code == 200 and bool(obj.get("ok")), code, obj


def wait_pending(pred: Callable[[list], bool], timeout=30):
    deadline = time.time() + timeout
    last = []
    while time.time() < deadline:
        last = ask_pending()
        if pred(last):
            return last
        time.sleep(0.2)
    return last


def log_lines():
    try:
        with open(LOG, "r", encoding="utf-8", errors="replace") as f:
            return f.read().splitlines()
    except OSError:
        return []


def count_results(tool):
    return sum(1 for ln in log_lines() if ("tool %s result:" % tool) in ln)


def result_blocks(tool, baseline=0):
    lines = log_lines()
    marker = "tool %s result:" % tool
    starts = [i for i, ln in enumerate(lines) if marker in ln]
    out = []
    for i in starts[baseline:]:
        block = [lines[i]]
        for ln in lines[i + 1:]:
            if len(ln) > 4 and ln[:4].isdigit() and ln[4] == "/":
                break
            block.append(ln)
        out.append("\n".join(block))
    return out


def wait_results(tool, want, baseline=0, timeout=60):
    deadline = time.time() + timeout
    last = []
    while time.time() < deadline:
        last = result_blocks(tool, baseline)
        if len(last) >= want:
            return last
        time.sleep(0.5)
    return last


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
    else:
        print("  FAIL  %s   %s" % (name, detail))
        FAILS.append(name)


def main():
    global SOCK, KEY, LOG
    if len(sys.argv) < 2:
        print("usage: e2e-ask.py <cli.sock> [api_key] [boot.log]")
        return 2
    SOCK = sys.argv[1]
    if len(sys.argv) > 2:
        KEY = sys.argv[2]
    if len(sys.argv) > 3:
        LOG = sys.argv[3]

    print("[ask] 1/2 askuser：压栈 → webui pending → resolve → 答案回填")
    base = count_results("askuser")
    box = {}

    def call_askuser():
        try:
            box["events"] = send_and_collect("!askuser", timeout=60)
        except Exception as e:
            box["err"] = repr(e)

    th = threading.Thread(target=call_askuser, daemon=True)
    th.start()
    reqs = wait_pending(lambda rs: len(rs) >= 1, timeout=20)
    check("webui pending 表收到 askuser 提问", len(reqs) >= 1, "reqs=%r" % reqs)
    if reqs:
        r0 = reqs[0]
        check("pending 请求字段完整（kind/question/request_id）",
              r0.get("kind") == "user" and "请回答测试问题" in (r0.get("question") or "")
              and bool(r0.get("request_id")),
              "req=%r" % r0)
        ok, code, obj = ask_resolve(r0.get("request_id", ""), answer="用户回答99")
        check("POST /api/v1/ask/resolve 返回 ok", ok, "code=%s obj=%r" % (code, obj))
    th.join(timeout=30)
    check("askuser 调用线程已结束", not th.is_alive(), "thread still alive")
    blocks = wait_results("askuser", 1, base, timeout=30)
    res = blocks[-1] if blocks else ""
    check("askuser 把用户答案返回给模型", "用户回答99" in res, "res=%r" % res[-300:])
    st = kernel_ask_status()
    check("askuser 完成后 ask 栈清空", st.get("stack_len", 0) == 0, "status=%r" % st)
    check("webui ask pending 表已清空", len(ask_pending()) == 0, "pending=%r" % ask_pending())

    print("[ask] 2/2 askparent：子提问 → 父 answer_child → 子拿到答案")
    cid = "ask-child-1"
    base_ap = count_results("askparent")
    base_ac = count_results("answer_child")
    send_and_collect("!askparentspawn " + cid)
    blocks = wait_results("askparent", 1, base_ap, timeout=40)
    res = blocks[-1] if blocks else ""
    check("子 agent 的 askparent 拿到父回答", "父回答42" in res, "res=%r" % res[-300:])
    parent_blocks = wait_results("answer_child", 1, base_ac, timeout=20)
    pres = parent_blocks[-1] if parent_blocks else ""
    check("父 agent 经 answer_child 回答成功", "已回复子 agent 的提问" in pres, "res=%r" % pres[-300:])
    st = kernel_ask_status()
    check("askparent 完成后 ask 栈清空", st.get("stack_len", 0) == 0, "status=%r" % st)

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— askuser / askparent 在真实内核上均通")
    return 0


if __name__ == "__main__":
    sys.exit(main())
