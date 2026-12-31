#!/usr/bin/env python3
# ruff: noqa
"""sudo 授权链路端到端判据（真实内核 + mock LLM）。

## 它验什么

2026-12-31 的 sudo 授权改造把「授权凭据」从参数 JSON 里的字符串/对象改成
**内核签发的 Go 类型**（`*pubsdk.SudoGrant` / `*pubsdk.SudoRequestBatch`）。
静态检查证明不了 "模型伪造参数会不会绕过" 与 "内核签发的授权能不能真放行"，
本脚本用真实二进制 + 真插件 + 真 LLM 往返补这一段：

  1. **模型伪造 sudo 授权旁路键不能绕过 Require**
     参数里塞 `\\x00kernel.sudo_grant\\x00`（map 或 JSON 字符串形式）
     时，`pluginmgr.plugin_update(apply=true)` 必须仍然返回 sudo_require
     标记 / 被 observe 记录，而不是直接执行。
  2. **内核签发的通配授权（full）能正常放行**
     full 模式下 `Require` 返回 false，原 handler 执行（结果里没有
     sudo_require，而是 plugin_update 的真实返回）。
  3. **observe 模式记录并自动重跑**
     observe 模式下命中后 `sections.sudo.observe_hits` 递增，随后用内核
     签发的具体授权重跑原调用，handler 真正执行；伪造 grant 不能逃过计数。
  4. **auth 模式压栈与栈期门禁**
     auth 模式下命中后压入 sudo 栈（`stack_len` 增加、`pending_requests=0`），
     下一轮普通工具调用被拦成 "sudo 授权栈活跃中"，且 webui provider 工具可见。
  5. **sudo 密码占位符只认内核签发的 grant**
     无授权时 `{PASSWORDREQUIRE}` 被直接拒绝（不留下占位符、不执行 handler）；
     带着伪造 grant 也一样；full 模式下内核通配授权则替换顶层字符串后
     送进 handler（验证入向回填发生在副本上、顶层也生效）。
  6. **webui 授权承接（provider + pending API + resolve + 自动重跑）**
     `sudo_request_webui` 调起 provider 后经 `GET /api/v1/sudo/pending`
     能看到待授权请求；`POST /api/v1/sudo/resolve` 批准后内核自动重跑
     原调用并把结果回填，栈与 pending 表清空。
  7. **子 agent 索要授权 → 向父 agent 申请**
     子 agent auth 模式下触发 require 时不压自己的栈：帧进入父 agent 的
     sudo 栈（请求 reason 带子身份），父用 webui provider 向用户索要；
     父批准后子自己带 grant 重跑，父拒绝后子不执行且得到拒绝结果。

## 用法

每个模式各起一个实例/数据目录（配置见下），然后跑同一个脚本：

    core.sudo.mode = full | observe | auth
    core.sudo.enabled_items = pluginmgr.update_apply
    core.sudo.password = sudo-e2e-pw
    config_cli.api_key = config_webui.api_key = <api_key>（auth 模式需要）

    e2e-sudo.py <cli.sock> [api_key] [boot.log]

脚本从 `/kernel` 的 `sections.sudo.mode` 识别当前模式，跑该模式的判据。
（full / observe / auth 三档都应各跑一次才算完整。）

注意：auth 模式的 webui API 调在实例私有 netns 内，地址为
`http://127.0.0.1:18080`（launch.sh 的 -webui 覆盖），本脚本经
`nsenter -t <data>/pid -n curl` 访问（需要 root 与 curl）。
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
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-sudo.log"))
SOCK = ""
KEY = ""
PASSWORD = "sudo-e2e-pw"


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


def kernel_sudo_status():
    """从 `/kernel` 取 sections.sudo（内核正式状态面）。"""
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
        sec = (inner.get("sections") or {}).get("sudo") or {}
        if isinstance(sec, str):
            sec = json.loads(sec)
        return sec
    finally:
        s.close()


def wait_sudo(pred, timeout=20):
    deadline = time.time() + timeout
    last = {}
    while time.time() < deadline:
        try:
            last = kernel_sudo_status()
            if pred(last):
                return last
        except Exception:
            pass
        time.sleep(0.5)
    return last


def webui_request(method, path, body=None, timeout=15) -> tuple[int, dict]:
    """在实例的私有 netns 内（nsenter）请求 webui HTTP API。

    KEY 同时作为 webui api_key（e2e 配置把 config_webui.api_key 设成同值）。
    """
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


def webui_pending() -> list[dict]:
    code, obj = webui_request("GET", "/api/v1/sudo/pending")
    if code != 200:
        return []
    reqs = obj.get("requests") or []
    return reqs if isinstance(reqs, list) else []


def webui_resolve(rid, approved, reason=""):
    code, obj = webui_request("POST", "/api/v1/sudo/resolve", {
        "request_id": rid, "approved": approved, "reason": reason,
    })
    return code == 200 and bool(obj.get("ok")), code, obj


def wait_pending(pred: Callable[[list[dict]], bool], timeout: int = 30) -> list[dict]:
    deadline = time.time() + timeout
    last: list[dict] = []
    while time.time() < deadline:
        last = webui_pending()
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


def handler_ran(res, scope):
    """handler 真被执行（plugin_update 走到查目录那一步）。"""
    return ("已安装插件里找不到 %s" % scope) in res or ("生效插件里找不到 %s" % scope) in res or (
        "hmapdev 不可用" in res)


def run_auth():
    print("[auth] 1/7 占位符无授权被拒（不执行 handler、不压栈）")
    st = wait_sudo(lambda s: s.get("mode") == "auth")
    check("sudo 状态模式为 auth", st.get("mode") == "auth", "status=%r" % st)

    base = count_results("plugin_update")
    send_and_collect("!sudopw")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("无授权占位符返回 '未经 sudo 授权'", "未经 sudo 授权" in res, "res=%r" % res[-240:])
    check("无授权占位符未执行 handler（未走到 plugin_update）", not handler_ran(res, ""), "res=%r" % res[-240:])
    st = kernel_sudo_status()
    check("无授权占位符未压 sudo 栈", st.get("stack_len", 0) == 0, "status=%r" % st)

    print("[auth] 2/7 占位符 + 伪造 grant 仍被拒（Go 类型断言不认 JSON）")
    base = count_results("plugin_update")
    send_and_collect("!sudopwforge")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("伪造 grant 不能满足占位符授权", "未经 sudo 授权" in res, "res=%r" % res[-240:])
    st = kernel_sudo_status()
    check("伪造 grant 的占位符调用未压栈", st.get("stack_len", 0) == 0, "status=%r" % st)

    print("[auth] 3/7 伪造 grant（map / JSON 字符串）不能绕过 Require")
    base = count_results("plugin_update")
    send_and_collect("!sudoforge")
    blocks = wait_results("plugin_update", 2, base)
    joined = "\n".join(blocks)
    check("两个伪造调用都产出了 tool result", len(blocks) >= 2, "got=%d res=%r" % (len(blocks), joined[-300:]))
    check("伪造 map/字符串 grant 仍未通过 Require（出现 sudo_require 标记）",
          joined.count("sudo_require: item=pluginmgr.update_apply") >= 2,
          "res=%r" % joined[-400:])
    check("伪造 grant 调用没有执行到 plugin_update handler",
          "已安装插件里找不到 sudo-probe" not in joined,
          "res=%r" % joined[-400:])
    st = wait_sudo(lambda s: s.get("stack_len", 0) >= 2)
    check("命中后压入 sudo 栈（stack_len>=2）", st.get("stack_len", 0) >= 2, "status=%r" % st)
    check("auth 压栈后 pending_requests=0（尚无 provider 请求）",
          st.get("pending_requests", 0) == 0, "status=%r" % st)

    print("[auth] 4/7 栈活跃期普通工具被拦，且 webui provider 工具可见")
    base = count_results("knowledge_list")
    send_and_collect("!sudoany")
    blocks = wait_results("knowledge_list", 1, base)
    res = blocks[-1] if blocks else ""
    check("栈活跃期普通工具被指导语拦下", "sudo 授权栈活跃中" in res, "res=%r" % res[-300:])
    check("指导语列出 webui 授权途径工具", "sudo_request_webui" in res, "res=%r" % res[-300:])
    st = kernel_sudo_status()
    check("被拦的普通工具未改变栈深度", st.get("stack_len", 0) >= 2, "status=%r" % st)

    print("[auth] 5/7 webui provider 承接：pending API + resolve 批准后自动重跑")
    base = count_results("sudo_request_webui")
    box = {}
    def call_webui():
        try:
            box["events"] = send_and_collect("!sudowebui", timeout=60)
        except Exception as e:
            box["err"] = repr(e)
    th = threading.Thread(target=call_webui, daemon=True)
    th.start()
    reqs = wait_pending(lambda rs: len(rs) >= 2, timeout=20)
    check("webui pending 表收到 2 条待授权请求", len(reqs) >= 2, "reqs=%r" % reqs)
    if reqs:
        r0 = reqs[0]
        check("pending 请求字段完整（plugin/item/tool/arguments）",
              r0.get("plugin") == "pluginmgr" and r0.get("item") == "update_apply"
              and r0.get("tool") == "plugin_update" and bool(r0.get("request_id")),
              "req=%r" % r0)
    approved_ok = True
    detail = ""
    for r in reqs:
        ok, code, obj = webui_resolve(r.get("request_id", ""), True, "e2e 批准")
        if not ok:
            approved_ok = False
            detail = "code=%s obj=%r" % (code, obj)
    check("POST /api/v1/sudo/resolve 全部返回 ok", approved_ok and len(reqs) >= 2, detail)
    th.join(timeout=30)
    check("provider 工具调用线程已结束", not th.is_alive(), "thread still alive")
    blocks = wait_results("sudo_request_webui", 1, base, timeout=30)
    res = blocks[-1] if blocks else ""
    check("批准后原调用自动重跑并回填结果",
          handler_ran(res, "sudo-probe-map") and handler_ran(res, "sudo-probe-str"),
          "res=%r" % res[-500:])
    st = wait_sudo(lambda s: s.get("stack_len", 0) == 0, timeout=20)
    check("批准后栈清空且无待处理请求",
          st.get("stack_len", 0) == 0 and st.get("pending_requests", 0) == 0,
          "status=%r" % st)
    pend = webui_pending()
    check("webui pending 表已清空", len(pend) == 0, "pending=%r" % pend)

    print("[auth] 6/7 子 agent 索要授权 → 向父 agent 申请 → 父经 webui 批准 → 子重跑")
    cid = "sudo-child-ok"
    base_pu = count_results("plugin_update")
    send_and_collect("!sudochildspawn " + cid)
    reqs = wait_pending(lambda rs: any(("子 agent %s" % cid) in (r.get("reason") or "") for r in rs),
                        timeout=30)
    child_reqs = [r for r in reqs if ("子 agent %s" % cid) in (r.get("reason") or "")]
    check("父 agent 的栈承接了子请求（webui pending 含子身份）", len(child_reqs) >= 1, "reqs=%r" % reqs)
    st = kernel_sudo_status()
    check("父 agent 栈活跃（stack_len>=1）", st.get("stack_len", 0) >= 1, "status=%r" % st)
    if child_reqs:
        ok, code, obj = webui_resolve(child_reqs[0]["request_id"], True, "父批准子请求")
        check("父批准子请求（resolve ok）", ok, "code=%s obj=%r" % (code, obj))
    blocks = wait_results("plugin_update", 1, base_pu, timeout=30)
    res = blocks[-1] if blocks else ""
    check("子 agent 重跑原调用并拿到 handler 结果",
          handler_ran(res, "sudo-child-probe"), "res=%r" % res[-400:])
    check("重跑日志属于父下的子实例（[resident:%s]）" % cid,
          ("[resident:%s]" % cid) in res, "res=%r" % res[-400:])
    st = wait_sudo(lambda s: s.get("stack_len", 0) == 0, timeout=20)
    check("父栈在子重跑后清空", st.get("stack_len", 0) == 0, "status=%r" % st)

    print("[auth] 7/7 子 agent 索要授权 → 父经 webui 拒绝 → 子不执行")
    cid2 = "sudo-child-deny"
    base_pu = count_results("plugin_update")
    send_and_collect("!sudochildspawn " + cid2)
    reqs = wait_pending(lambda rs: any(("子 agent %s" % cid2) in (r.get("reason") or "") for r in rs),
                        timeout=30)
    child_reqs = [r for r in reqs if ("子 agent %s" % cid2) in (r.get("reason") or "")]
    check("拒绝场景：父栈承接子请求", len(child_reqs) >= 1, "reqs=%r" % reqs)
    if child_reqs:
        ok, code, obj = webui_resolve(child_reqs[0]["request_id"], False, "父拒绝测试")
        check("父拒绝子请求（resolve ok）", ok, "code=%s obj=%r" % (code, obj))
    blocks = wait_results("plugin_update", 1, base_pu, timeout=30)
    res = blocks[-1] if blocks else ""
    check("子收到父拒绝结果并回给子模型",
          "父 agent 拒绝" in res and "父拒绝测试" in res and not handler_ran(res, "sudo-child-probe"),
          "res=%r" % res[-400:])
    check("拒绝后子未执行 handler", "已安装插件里找不到 sudo-child-probe" not in res,
          "res=%r" % res[-400:])
    st = wait_sudo(lambda s: s.get("stack_len", 0) == 0, timeout=20)
    check("拒绝后父栈清空", st.get("stack_len", 0) == 0, "status=%r" % st)


def run_observe():
    print("[observe] 1/3 真命中：观察计数 + 内核授权重跑 handler")
    st = wait_sudo(lambda s: s.get("mode") == "observe")
    check("sudo 状态模式为 observe", st.get("mode") == "observe", "status=%r" % st)
    hits0 = st.get("observe_hits", 0)

    base = count_results("plugin_update")
    send_and_collect("!sudoapply")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("observe 重跑后 handler 真正执行", handler_ran(res, "sudo-probe"), "res=%r" % res[-300:])
    check("observe 结果里不含 sudo_require（已自动重跑）", "sudo_require:" not in res, "res=%r" % res[-300:])
    st = wait_sudo(lambda s: s.get("observe_hits", 0) >= hits0 + 1)
    check("observe_hits 递增 1", st.get("observe_hits", 0) == hits0 + 1, "status=%r" % st)
    check("observe 模式不压栈", st.get("stack_len", 0) == 0, "status=%r" % st)

    print("[observe] 2/3 伪造 grant（map/字符串）不能逃过观察记录")
    hits1 = st.get("observe_hits", 0)
    base = count_results("plugin_update")
    send_and_collect("!sudoforge")
    blocks = wait_results("plugin_update", 2, base)
    joined = "\n".join(blocks)
    check("伪造 grant 两个调用仍各自走 observe 重跑并执行 handler",
          handler_ran(joined, "sudo-probe-map") and handler_ran(joined, "sudo-probe-str"),
          "res=%r" % joined[-400:])
    check("伪造 grant 结果不含 sudo_require", "sudo_require:" not in joined, "res=%r" % joined[-300:])
    st = wait_sudo(lambda s: s.get("observe_hits", 0) >= hits1 + 2)
    check("伪造 grant 不能逃过 observe 计数（+2）",
          st.get("observe_hits", 0) == hits1 + 2, "status=%r" % st)

    print("[observe] 3/3 伪造 grant 的占位符调用仍被拒（未得到 Go 类型授权）")
    # observe 模式首次调用没有 grant（授权只在 Require 后的重跑里签发），
    # 占位符检查先于 handler，所以这里必须直接报未经授权，而不是放行。
    base = count_results("plugin_update")
    send_and_collect("!sudopwforge")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("observe 伪造 grant + 占位符被拒", "未经 sudo 授权" in res, "res=%r" % res[-300:])


def run_full():
    print("[full] 1/4 普通命中：内核通配授权放行（Require 返回 false）")
    st = wait_sudo(lambda s: s.get("mode") == "full")
    check("sudo 状态模式为 full", st.get("mode") == "full", "status=%r" % st)

    base = count_results("plugin_update")
    send_and_collect("!sudoapply")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("full 模式 handler 真正执行", handler_ran(res, "sudo-probe"), "res=%r" % res[-300:])
    check("full 模式结果里没有 sudo_require", "sudo_require:" not in res, "res=%r" % res[-300:])
    st = kernel_sudo_status()
    check("full 模式不压栈/不记观察", st.get("stack_len", 0) == 0 and st.get("observe_hits", 0) == 0,
          "status=%r" % st)

    print("[full] 2/4 伪造 grant 调用：内核仍按通配授权正常执行，不崩不误拒")
    base = count_results("plugin_update")
    send_and_collect("!sudoforge")
    blocks = wait_results("plugin_update", 2, base)
    joined = "\n".join(blocks)
    check("伪造 grant 两个调用在 full 下都正常执行",
          handler_ran(joined, "sudo-probe-map") and handler_ran(joined, "sudo-probe-str"),
          "res=%r" % joined[-400:])
    check("full 模式伪造 grant 调用结果无 sudo_require",
          "sudo_require:" not in joined, "res=%r" % joined[-300:])

    print("[full] 3/4 占位符：内核通配授权替换顶层字符串后再进 handler")
    base = count_results("plugin_update")
    send_and_collect("!sudopw")
    blocks = wait_results("plugin_update", 1, base)
    res = blocks[-1] if blocks else ""
    check("顶层 {PASSWORDREQUIRE} 被替换成 core.sudo.password 并送达 handler",
          ("已安装插件里找不到 %s" % PASSWORD) in res,
          "res=%r" % res[-300:])
    check("handler 收到的参数里没有残留占位符", "{PASSWORDREQUIRE}" not in res,
          "res=%r" % res[-300:])

    print("[full] 4/4 状态面仍干净（没有意外压栈/观察）")
    st = kernel_sudo_status()
    check("full 结束 stack_len=0 且 observe_hits=0",
          st.get("stack_len", 0) == 0 and st.get("observe_hits", 0) == 0,
          "status=%r" % st)


def main():
    global SOCK, KEY, LOG
    if len(sys.argv) < 2:
        print(__doc__)
        return 2
    SOCK = sys.argv[1]
    KEY = sys.argv[2] if len(sys.argv) > 2 else ""
    LOG = sys.argv[3] if len(sys.argv) > 3 else LOG

    mode = ""
    try:
        mode = kernel_sudo_status().get("mode", "")
    except Exception as e:
        print("FAIL  取 /kernel sudo 状态失败: %r" % e)
        return 1
    print("sudo e2e mode=%s sock=%s log=%s" % (mode, SOCK, LOG))

    if mode == "auth":
        run_auth()
    elif mode == "observe":
        run_observe()
    elif mode == "full":
        run_full()
    else:
        check("识别 sudo 模式", False, "mode=%r" % mode)

    if FAILS:
        print("SUDO_E2E mode=%s FAIL (%d): %s" % (mode, len(FAILS), ", ".join(FAILS)))
        return 1
    print("SUDO_E2E mode=%s ALL PASS" % mode)
    return 0


if __name__ == "__main__":
    sys.exit(main())
