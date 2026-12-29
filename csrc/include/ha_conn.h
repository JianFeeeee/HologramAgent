/*
 * ha_conn.h — HologramAgent 三端共用的客户端连接核（C99，零外部依赖）
 *
 * 职责边界（只做客户端连接协议，服务端内核不在这里）：
 *   1. WebSocket 客户端握手（HTTP Upgrade + RFC6455 Accept 校验）
 *   2. WebSocket 掩码发送 / 分片重组 / 控制帧 / 消息大小上限
 *   3. 心跳状态机：ping 调度、pong 超时、握手超时、断线重连退避
 *   4. SSE（text/event-stream）增量解析：BOM、CR/LF/CRLF、多行 data、
 *      event/id/retry 字段与 Last-Event-ID 记忆
 *
 * 三端（GUI / 鸿蒙 / waiter CLI）都通过绑定调用本库；传输层（TCP/TLS）
 * 仍由宿主负责，宿主喂字节、取发送字节与事件，不重复实现协议。
 *
 * 线程模型：ha_conn 本身**不加锁**。每个实例同一时刻只能被一个线程使用；
 * 多线程宿主由绑定层自行加锁（Go 绑定用 mutex，JS 绑定单线程）。
 */
#ifndef HA_CONN_H
#define HA_CONN_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define HA_CONN_ABI_VERSION 1000

/* 连接模式 */
enum ha_conn_mode {
    HA_CONN_MODE_WS  = 1,
    HA_CONN_MODE_SSE = 2
};

/* 状态机状态 */
enum ha_conn_state {
    HA_CONN_STATE_IDLE         = 0,
    HA_CONN_STATE_HANDSHAKING  = 1,
    HA_CONN_STATE_OPEN         = 2,
    HA_CONN_STATE_CLOSED       = 3,
    HA_CONN_STATE_RECONNECTING = 4
};

/* 宿主可见事件类型 */
enum ha_conn_event_type {
    HA_CONN_EV_NONE           = 0,
    HA_CONN_EV_STATE          = 1,
    HA_CONN_EV_OPEN           = 2,
    HA_CONN_EV_TEXT           = 3,
    HA_CONN_EV_BINARY         = 4,
    HA_CONN_EV_PING           = 5,
    HA_CONN_EV_PONG           = 6,
    HA_CONN_EV_CLOSE          = 7,
    HA_CONN_EV_ERROR          = 8,
    HA_CONN_EV_RECONNECT_DUE  = 9,
    HA_CONN_EV_SSE            = 10,
    HA_CONN_EV_SSE_RETRY      = 11
};

/* 错误码 / 事件 sub_type */
enum ha_conn_error {
    HA_CONN_ERR_NONE                = 0,
    HA_CONN_ERR_INVALID_ARG         = 1,
    HA_CONN_ERR_NOMEM               = 2,
    HA_CONN_ERR_STATE               = 3,
    HA_CONN_ERR_TOO_LARGE           = 4,
    HA_CONN_ERR_BAD_HANDSHAKE       = 5,
    HA_CONN_ERR_BAD_FRAME           = 6,
    HA_CONN_ERR_HANDSHAKE_TIMEOUT   = 7,
    HA_CONN_ERR_PONG_TIMEOUT        = 8,
    HA_CONN_ERR_SSE_SYNTAX          = 9
};

/* 事件拉取返回值 */
#define HA_CONN_POLL_EVENT 1
#define HA_CONN_POLL_NONE  0
#define HA_CONN_POLL_MORE  (-1)  /* payload 缓冲区不够，ev.payload_len 给出所需长度 */
#define HA_CONN_POLL_BAD   (-2)

/* 配置：struct_size 必须等于 sizeof(ha_conn_config)。
 * 零值字段使用默认值（mode 必填）：
 *   ping_interval_ms=30000, pong_timeout_ms=0(关闭), handshake_timeout_ms=10000,
 *   reconnect_base_ms=1000, reconnect_max_ms=60000, max_message_size=8MB */
typedef struct ha_conn_config {
    uint32_t struct_size;
    uint32_t mode;
    uint32_t ping_interval_ms;
    uint32_t pong_timeout_ms;
    uint32_t handshake_timeout_ms;
    uint32_t reconnect_enabled;
    uint32_t reconnect_base_ms;
    uint32_t reconnect_max_ms;
    uint32_t max_message_size;
    uint8_t  random_seed[16];
} ha_conn_config;

/* 事件结构。payload 由调用方提供缓冲区；HA_CONN_EV_SSE 的 payload 布局为
 *   id '\0' event '\0' data '\0'
 * （payload_len 包含三段各自的结尾 NUL）。
 * value：RECONNECT_DUE=本次等待毫秒；SSE_RETRY=retry 毫秒；
 *        ERROR=错误码；CLOSE=对端 close code。 */
typedef struct ha_conn_event {
    uint32_t type;
    uint32_t sub_type;
    uint32_t opcode;
    uint32_t flags;
    uint64_t value;
    size_t   payload_len;
} ha_conn_event;

/* 生命周期 */
int      ha_conn_abi_version(void);
size_t   ha_conn_config_size(void);
void     ha_conn_config_init(ha_conn_config *cfg, uint32_t mode);
void     ha_conn_destroy(void *conn);

/* 创建返回不透明句柄（void* 以兼容 FFI 直接持有指针） */
void    *ha_conn_create(const ha_conn_config *cfg);
uint32_t ha_conn_state(const void *conn);
uint32_t ha_conn_mode(const void *conn);

/* 开始一次 WebSocket 客户端握手。host 形如 example.com:443；
 * path 含查询串（token=…）；extra_headers 可为 NULL，须是完整 "Name: v\r\n" 序列。
 * 返回 0 成功，负值为 -ha_conn_error。 */
int ha_conn_ws_begin_client(void *conn, uint64_t now_ms, const char *host,
                            const char *path, const char *extra_headers);

/* 开始（或重连开始）一次 SSE 流；清空行/事件缓冲但保留 Last-Event-ID。 */
int ha_conn_sse_begin(void *conn, uint64_t now_ms);

/* 喂入从传输层读到的原始字节。now_ms 为宿主单调毫秒时间。
 * 返回 0 或负的 -ha_conn_error；协议错误同时排入 ERROR 事件并按配置重连。 */
int ha_conn_feed(void *conn, uint64_t now_ms, const void *data, size_t len);

/* 推进定时器（握手超时 / ping 调度 / pong 超时 / 重连到期）。返回 0。 */
int ha_conn_tick(void *conn, uint64_t now_ms);

/* 通知传输层已断开（对端关闭/网络错误）。reason 为 ha_conn_error 或自定义值。 */
int ha_conn_mark_closed(void *conn, uint64_t now_ms, uint32_t reason);

/* 控制是否允许自动重连（stop 时置 0，start 时置 1）。 */
int ha_conn_set_reconnect_wanted(void *conn, int wanted);

/* 距离下一次需要 tick 的毫秒数；无定时任务返回 0。 */
uint64_t ha_conn_next_deadline(const void *conn, uint64_t now_ms);

/* 出站字节队列：发送前先取完。out_read 返回拷出的字节数。 */
size_t ha_conn_out_size(const void *conn);
size_t ha_conn_out_read(void *conn, void *dst, size_t cap);

/* 发送消息（WS 模式；客户端自动加掩码）。返回 0 或负的 -ha_conn_error。 */
int ha_conn_ws_send_text(void *conn, const void *data, size_t len);
int ha_conn_ws_send_binary(void *conn, const void *data, size_t len);
int ha_conn_ws_send_ping(void *conn, const void *data, size_t len);
int ha_conn_ws_send_pong(void *conn, const void *data, size_t len);
int ha_conn_ws_send_close(void *conn, uint16_t code, const char *reason);

/* 事件队列 */
int ha_conn_next_event(void *conn, ha_conn_event *ev, void *payload,
                       size_t payload_cap, size_t *payload_len);

/* 最近一次 SSE id 字段值；返回长度，无则 0。dst 可为 NULL。 */
size_t ha_conn_last_event_id(const void *conn, char *dst, size_t cap);

/* 仅用于错误码常量占位，避免空声明 */
#define HA_CONN_HAVE_CORE 1

#ifdef __cplusplus
}
#endif

#endif /* HA_CONN_H */

