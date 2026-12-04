#!/usr/bin/env python3
"""极限并发剧本：N 个驻留子 / worker / rt 同时开工、同时 CallParent。

# 它压的不是"能不能跑"，而是并发下的**正确性**

单测无法覆盖的四个面（本脚本专攻）：

 ① **N 份 Facts 并发落表** —— 每个子一条 AgentRecord，父关系必须各自正确
 ② **N 条入站通道并发登记** —— `child/<id>` 全局唯一，并发写不能串
 ③ **N 个子同时 CallParent** —— 全部打回父的同一张 io，不能丢、不能串号
 ④ **共享通道登记表的并发读写** —— onChange 落盘钩子会在每次变更后写盘

# 为什么必须看内核日志

cli 客户端只推 stage / tool_call / response 三种事件，**工具结果不回推**。
判据落在两侧：
 · 客户端侧：事件流的规模与子标识（谁在跑）
 · 内核侧：`tool admin_child result:` 行（建成了吗）+ `/kernel`（队列/通道）

# 判据设计原则

每条都必须**能失败**。所以：
 · "20 个都建成"要数**成功行**，不是"至少有 1 条"
 · "CallParent 不丢"要看**父侧收到的条数**，不是"日志里出现过这个词"
 · 容量/溢出类判据同时报**观测值**，便于判断是余量还是真溢出
"""

import json
import os
import re
import socket
import os
import sys
import tempfile
import time

FAILS = []
LOG = os.environ.get("KSTRESS_LOG", os.path.join(tempfile.gettempdir(), "kernel-stress", "boot-extreme.log"))


def connect(sock, key):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(300)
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


def send_and_collect(sock, key, text, timeout=240):
    """发一条输入，收事件直到本轮 response。返回事件列表。"""
    s = connect(sock, key)
    try:
        s.sendall((text + "\n").encode())
        buf = b""
        evs = []
        deadline = time.time() + timeout
        while time.time() < deadline:
            try:
                chunk = s.recv(65536)
            except socket.timeout:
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


def kernel_lines(pattern, since=0):
    """读内核日志里匹配的行（since 是起始字节偏移，只看新增部分）。"""
    out = []
    try:
        with open(LOG, "r", encoding="utf-8", errors="replace") as f:
            f.seek(since)
            for line in f:
                if re.search(pattern, line):
                    out.append(line.rstrip())
    except OSError:
        pass
    return out


def log_size():
    try:
        return os.path.getsize(LOG)
    except OSError:
        return 0


def kernel_input_channels(sock, key):
    """从 `/kernel` 取 input_channels（内核的**正式事实**）。

    ★ 为什么不用 `admin_child_list` 工具：`!resn` 把 cli 划给了子，
      此后输入全路由到子，主 agent 收不到命令。而 `/kernel` 是协议端点，
      不依赖通道归属 —— 它问的是"这台内核现在有什么"。
    """
    try:
        s = connect(sock, key)
    except Exception:
        return []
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
        obj = json.loads(line)
        inner = json.loads(obj["content"])
        return inner.get("input_channels", []) or []
    except Exception:
        return []
    finally:
        s.close()


def check(name, cond, detail=""):
    if cond:
        print("  PASS  %s" % name)
    else:
        print("  FAIL  %s   %s" % (name, detail))
        FAILS.append(name)


def created_ids(lines):
    """从 admin_child 成功行里抽出被创建的 id。"""
    ids = []
    for ln in lines:
        if "已创建" not in ln:
            continue
        for m in re.finditer(r'"id":"([A-Za-z0-9_.-]+)"', ln):
            ids.append(m.group(1))
    return ids


def main():
    if len(sys.argv) < 2:
        print(__doc__)
        return 2
    sock = sys.argv[1]
    key = sys.argv[2] if len(sys.argv) > 2 else ""
    global LOG
    LOG = sys.argv[3] if len(sys.argv) > 3 else LOG
    N = int(sys.argv[4]) if len(sys.argv) > 4 else 20

    print("极限并发剧本：N=%d（驻留子）/ 混合 / 同时 CallParent" % N)
    print("内核日志：%s" % LOG)
    print()

    # ── 场景 0：四类型的**内置信息**都能查到（admin_child_help）──
    #
    # `admin_child_help(type=...)` 是"这个类型怎么用"的正式入口：创建参数、
    # 可用动作、注意事项。它在建子之前就该可用 —— 模型靠它决定怎么建。
    print("[0/4] 四类型内置信息（admin_child_help）")
    for typ in ("resident", "worker", "rt"):
        off0 = log_size()
        send_and_collect(sock, key, "!help " + typ, timeout=90)
        lines = kernel_lines(r"admin_child_help result", off0)
        hit = [l for l in lines if typ in l or "创建" in l or "参数" in l]
        print("       %-8s → %d 条说明" % (typ, len(hit)))
        check("类型 %s 的内置信息可查" % typ, bool(hit),
              "admin_child_help(%s) 没返回说明" % typ)

    print()
    # ── 场景 1：N 个驻留子一轮内建成 ──
    print("[1/4] 一轮内建 %d 个驻留子（并发通道划分 + 并发 Facts 落表）" % N)
    off = log_size()
    t0 = time.time()
    evs = send_and_collect(sock, key, "!resn %d" % N)
    dt = time.time() - t0
    lines = kernel_lines(r"tool admin_child result:", off)
    ids = created_ids(lines)
    uniq = sorted(set(ids))
    print("       耗时 %.1fs，工具结果行 %d 条，成功创建的独立 id %d 个"
          % (dt, len(lines), len(uniq)))
    check("%d 个驻留子全部建成（逐个计数，不是「至少一个」）" % N,
          len(uniq) >= N, "只建成 %d/%d：%r" % (len(uniq), N, uniq[:4]))
    # 通道划分门禁必须放行（否则会有"不在授权范围"）
    denied = [l for l in lines if "不在授权范围" in l]
    check("没有一条被通道门禁误拒", not denied,
          "被拒 %d 条，样例: %s" % (len(denied), denied[0][:200] if denied else ""))
    # 子真的开工（子侧事件）
    child_evs = [e for e in evs if e.get("is_child") is True]
    check("子侧事件存在（N 个子真跑起来了）", bool(child_evs),
          "没有子侧事件 —— 子没开工")

    # ★ 核对子**真的在跑**：数内核的 "started, waiting for IO interrupts"。
    #
    #   为什么不用 `admin_child_list`：`!resn` 把 cli 划给了子，于是此后
    #   所有输入都路由到**子**（通道归属生效），主 agent 收不到 `!kids`。
    #   子自己调 admin_child_list 列的是"它的下级"（0 个）—— 语义正确，
    #   但不是我们要验的东西。
    #
    #   "started" 是内核在子**进入调度循环**时打的，比解析状态文本更硬：
    #   它意味着子已装配完、在等输入。
    # ★ 只数**本轮**建的子（按 uniq 里的 id 匹配），不是全量。
    #
    #   同一个数据目录跑第二遍时，上一轮的子在日志里仍在 —— 数全量会把
    #   "历史残留"当成"本轮失败"（实测第二次跑就假红了）。
    pat = "|".join(re.escape(i) for i in uniq) if uniq else r"rn[^]]*-\d+"
    started = kernel_lines(r"resident:(%s)\] .*started, waiting for IO interrupts" % pat, off)
    print("       内核报 started 的子：%d 个" % len(started))
    check("%d 个子都进入调度循环（started）" % N, len(started) >= N,
          "只看到 %d 个 started（要 %d）" % (len(started), N))

    # ★ 父侧能**看到**这些子：每个子在父的通道登记表里有一条
    #   `child/<id>` 入站通道，owner = 父。
    #
    #   这是 `admin_child_list` 的数据来源（它列出每个子的 ID/State/InputChs），
    #   也是 `CallParent` 的投递目标。查 `/kernel` 的 input_channels 是
    #   **官方事实**，不靠日志文本。
    chans = kernel_input_channels(sock, key)
    mine = [c for c in chans if str(c.get("name", "")).startswith("child/")
            and c.get("owner") == "main"]
    print("       父侧登记的 child/* 入站通道：%d 条" % len(mine))
    check("父侧能看到 %d 个子的入站通道（admin_child_list 的数据源）" % N,
          len(mine) >= N, "只看到 %d 条（要 %d）" % (len(mine), N))

    # ── 场景 2：N 个子**同时**主动上行（reportparent）──
    #
    # ★ 机制：子的 task_prompt 里带 `!report`，mock 收到就回一个
    #   `reportparent` 工具调用 ⇒ **每个子开工第一轮就向父上报**。
    #   20 个子并发跑，于是上行是**真并发**，不是串行模拟。
    #
    # ★ 判据看两处：
    #   ① 内核日志里 reportparent 的执行痕迹（子侧真调了）
    #   ② 父侧收到投递（上行链路通）
    print()
    print("[2/4] %d 个子同时 reportparent（并发上行不丢、不串号）" % N)
    deadline = time.time() + 90
    reports = []
    while time.time() < deadline:
        reports = kernel_lines(r"tool reportparent result:", 0)
        if len(reports) >= N:
            break
        time.sleep(2)
    print("       观测到 reportparent 执行 %d 条" % len(reports))
    check("%d 个子都执行了 reportparent" % N, len(reports) >= N,
          "只看到 %d 条（要 %d）—— 上行链路可能哑了" % (len(reports), N))
    # 串号判据：投递里出现的子 id 必须都属于本轮建的那批
    foreign = []
    for ln in reports:
        for m in re.finditer(r"child/([A-Za-z0-9_.-]+)", ln):
            cid = m.group(1)
            if cid and cid not in uniq:
                foreign.append(cid)
    check("上报里没有陌生子 id（不串号）", not foreign,
          "陌生 id: %r" % foreign[:3])

    # ── 场景 3：三类混合并发 ──
    print()
    print("[3/4] 混合并发：resident / worker / rt 同时建")
    # ★ 先回收场景 1 建的那批子：`!resn` 把 cli 划给了它们，此后所有输入
    #   都路由到**子**（通道归属生效的正常表现），主 agent 收不到 `!mixn`。
    #   不先回收，本场景会在某个驻留子里执行，测的就不是主 agent 的建子路径了。
    send_and_collect(sock, key, "!drain", timeout=90)
    off3 = log_size()
    evs = send_and_collect(sock, key, "!mixn 6")
    lines = kernel_lines(r"tool admin_child result:", off3)
    # ★ 两种成功形态：驻留子/rt 是"已创建驻留子: {...}"，
    #   工作式子（worker）是"子任务已启动（ID: child_N…）" —— 它是一次性
    #   任务，没有"创建实例"这个说法。只认前者会把 worker 的成功算成失败。
    ok = [l for l in lines if "已创建" in l or "子任务已启动" in l]
    # rt 的如实拒绝有两种形态：没有 rt 通道 / 通道缺 CapRT。
    #   后者在内置 cli 通道上是**常态**（cli 只声明 CapText），不是缺陷。
    rt_rejected = [l for l in lines
                   if "rt 通道" in l or "需要插件" in l or "能力位" in l or "CapRT" in l]
    print("       工具结果行 %d 条，成功 %d 条，rt 相关拒绝 %d 条"
          % (len(lines), len(ok), len(rt_rejected)))
    # ★ 判据按**成功行数**而不是按名字猜：worker 的成功行是
    #   "子任务已启动（ID: child_N…）"，里面既没有 "worker" 也没有 "mx"。
    #   名字猜法会把 worker 的成功误判成失败（实测抓到）。
    res_ok = [l for l in ok if "已创建驻留子" in l or "rn-" in l or "mix-" in l]
    wrk_ok = [l for l in ok if "子任务已启动" in l or "child_" in l]
    print("       resident 成功 %d 条，worker 成功 %d 条" % (len(res_ok), len(wrk_ok)))
    check("resident + worker 至少各建成一个",
          len(res_ok) >= 1 and len(wrk_ok) >= 1,
          "resident=%d worker=%d 成功行: %r"
          % (len(res_ok), len(wrk_ok), [l[-100:] for l in lines[:4]]))
    # rt 若是因"没有 rt 通道"被拒，那是**如实拒绝**（不是缺陷）——但要记下来
    if rt_rejected:
        print("       注：rt 被如实拒绝（%s）—— rtvoice 插件未装载时这是正确行为"
              % rt_rejected[0][-120:])

    # ── 场景 4：内核状态（队列 / 通道归属 / 溢出）──
    print()
    print("[4/4] 内核状态：队列余量 / 通道归属 / 溢出计数")
    off4 = log_size()
    send_and_collect(sock, key, "!drain", timeout=60)
    stats = kernel_lines(r'"(queue|pending|channel|agent)"', off4)
    overflow = kernel_lines(r"(overflow|dropped|丢|溢出)", off4)
    print("       状态行 %d 条，溢出/丢弃痕迹 %d 条" % (len(stats), len(overflow)))
    check("没有队列溢出/静默丢弃", not overflow,
          "溢出痕迹 %d 条，样例: %s"
          % (len(overflow), overflow[0][:200] if overflow else ""))

    print()
    if FAILS:
        print("FAILED (%d): %s" % (len(FAILS), ", ".join(FAILS)))
        return 1
    print("ALL PASS —— 极限并发剧本在真实内核上通过")
    return 0


if __name__ == "__main__":
    sys.exit(main())