// ha_conn_napi.cpp — 鸿蒙 NAPI 绑定：把 csrc/ 的共享 C 连接核暴露给 ArkTS。
//
// 本文件只做句柄与字节/事件搬运转换；WS 握手/分片/心跳、SSE 解析都在 C 核里。
// 传输层（TCP/TLS）仍由 ArkTS 的 socket API 负责，与 GUI 的 Node 传输层同构。

#include "napi/native_api.h"
#include "node_api.h"

#include "ha_conn.h"

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

namespace {

struct HaConnHandle {
    void *conn;
    bool destroyed;
};

static void finalizeHandle(napi_env env, void *data, void *) {
    (void)env;
    HaConnHandle *h = static_cast<HaConnHandle *>(data);
    if (!h) {
        return;
    }
    if (h->conn && !h->destroyed) {
        ha_conn_destroy(h->conn);
    }
    free(h);
}

static bool unwrapHandle(napi_env env, napi_value value, HaConnHandle **out) {
    void *ptr = nullptr;
    if (napi_get_value_external(env, value, &ptr) != napi_ok || !ptr) {
        return false;
    }
    *out = static_cast<HaConnHandle *>(ptr);
    return true;
}

static bool getUint32(napi_env env, napi_value value, uint32_t *out) {
    return napi_get_value_uint32(env, value, out) == napi_ok;
}

static bool getU64Number(napi_env env, napi_value value, uint64_t *out) {
    double v = 0;
    if (napi_get_value_double(env, value, &v) != napi_ok || v < 0) {
        return false;
    }
    *out = static_cast<uint64_t>(v);
    return true;
}

static bool getString(napi_env env, napi_value value, char **out) {
    size_t len = 0;
    if (napi_get_value_string_utf8(env, value, nullptr, 0, &len) != napi_ok) {
        return false;
    }
    char *buf = static_cast<char *>(malloc(len + 1));
    if (!buf) {
        return false;
    }
    size_t copied = 0;
    if (napi_get_value_string_utf8(env, value, buf, len + 1, &copied) != napi_ok) {
        free(buf);
        return false;
    }
    buf[copied] = '\0';
    *out = buf;
    return true;
}

static bool isNullOrUndefined(napi_env env, napi_value value) {
    napi_valuetype t = napi_undefined;
    if (napi_typeof(env, value, &t) != napi_ok) {
        return true;
    }
    return t == napi_undefined || t == napi_null;
}

static bool getBytes(napi_env env, napi_value value, const void **data, size_t *len) {
    bool isAb = false;
    if (napi_is_arraybuffer(env, value, &isAb) == napi_ok && isAb) {
        void *ptr = nullptr;
        size_t byteLen = 0;
        if (napi_get_arraybuffer_info(env, value, &ptr, &byteLen) != napi_ok) {
            return false;
        }
        *data = ptr;
        *len = byteLen;
        return true;
    }
    bool isTa = false;
    if (napi_is_typedarray(env, value, &isTa) == napi_ok && isTa) {
        napi_typedarray_type type = napi_uint8_array;
        size_t length = 0;
        void *ptr = nullptr;
        napi_value ab = nullptr;
        size_t offset = 0;
        if (napi_get_typedarray_info(env, value, &type, &length, &ptr, &ab, &offset) != napi_ok) {
            return false;
        }
        if (type != napi_uint8_array) {
            return false;
        }
        *data = ptr;
        *len = length;
        return true;
    }
    return false;
}

static napi_value makeInt(napi_env env, int32_t v) {
    napi_value out = nullptr;
    napi_create_int32(env, v, &out);
    return out;
}

static napi_value makeUint(napi_env env, uint32_t v) {
    napi_value out = nullptr;
    napi_create_uint32(env, v, &out);
    return out;
}

static napi_value makeDouble(napi_env env, double v) {
    napi_value out = nullptr;
    napi_create_double(env, v, &out);
    return out;
}

static napi_value makeEmptyBuffer(napi_env env) {
    napi_value ab = nullptr;
    void *ptr = nullptr;
    napi_create_arraybuffer(env, 0, &ptr, &ab);
    return ab;
}

static napi_value makeArrayBufferCopy(napi_env env, const void *src, size_t len) {
    if (len == 0) {
        return makeEmptyBuffer(env);
    }
    napi_value ab = nullptr;
    void *dst = nullptr;
    if (napi_create_arraybuffer(env, len, &dst, &ab) != napi_ok) {
        napi_value nullVal = nullptr;
        napi_get_null(env, &nullVal);
        return nullVal;
    }
    if (src && dst) {
        memcpy(dst, src, len);
    }
    return ab;
}

static bool hasProp(napi_env env, napi_value obj, const char *name, napi_value *out) {
    bool has = false;
    if (napi_has_named_property(env, obj, name, &has) != napi_ok || !has) {
        return false;
    }
    if (napi_get_named_property(env, obj, name, out) != napi_ok) {
        return false;
    }
    return true;
}

static napi_value Create(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 1) {
        napi_throw_error(env, nullptr, "ha_conn.create: mode is required");
        return nullptr;
    }
    uint32_t mode = 0;
    if (!getUint32(env, argv[0], &mode)) {
        napi_throw_error(env, nullptr, "ha_conn.create: invalid mode");
        return nullptr;
    }
    ha_conn_config cfg;
    ha_conn_config_init(&cfg, mode);

    if (argc >= 2 && !isNullOrUndefined(env, argv[1])) {
        napi_valuetype t = napi_undefined;
        napi_typeof(env, argv[1], &t);
        if (t != napi_object) {
            napi_throw_error(env, nullptr, "ha_conn.create: options must be an object");
            return nullptr;
        }
        napi_value v = nullptr;
        if (hasProp(env, argv[1], "pingIntervalMs", &v)) {
            (void)getUint32(env, v, &cfg.ping_interval_ms);
        }
        if (hasProp(env, argv[1], "pongTimeoutMs", &v)) {
            (void)getUint32(env, v, &cfg.pong_timeout_ms);
        }
        if (hasProp(env, argv[1], "handshakeTimeoutMs", &v)) {
            (void)getUint32(env, v, &cfg.handshake_timeout_ms);
        }
        if (hasProp(env, argv[1], "reconnectEnabled", &v)) {
            bool b = false;
            if (napi_get_value_bool(env, v, &b) == napi_ok) {
                cfg.reconnect_enabled = b ? 1u : 0u;
            }
        }
        if (hasProp(env, argv[1], "reconnectBaseMs", &v)) {
            (void)getUint32(env, v, &cfg.reconnect_base_ms);
        }
        if (hasProp(env, argv[1], "reconnectMaxMs", &v)) {
            (void)getUint32(env, v, &cfg.reconnect_max_ms);
        }
        if (hasProp(env, argv[1], "maxMessageSize", &v)) {
            (void)getUint32(env, v, &cfg.max_message_size);
        }
    }

    void *conn = ha_conn_create(&cfg);
    if (!conn) {
        napi_throw_error(env, nullptr, "ha_conn.create: ha_conn_create failed");
        return nullptr;
    }
    HaConnHandle *h = static_cast<HaConnHandle *>(malloc(sizeof(HaConnHandle)));
    if (!h) {
        ha_conn_destroy(conn);
        napi_throw_error(env, nullptr, "ha_conn.create: out of memory");
        return nullptr;
    }
    h->conn = conn;
    h->destroyed = false;
    napi_value ext = nullptr;
    if (napi_create_external(env, h, finalizeHandle, nullptr, &ext) != napi_ok) {
        ha_conn_destroy(conn);
        free(h);
        napi_throw_error(env, nullptr, "ha_conn.create: napi_create_external failed");
        return nullptr;
    }
    return ext;
}

static napi_value Destroy(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc >= 1 && unwrapHandle(env, argv[0], &h) && h && !h->destroyed) {
        if (h->conn) {
            ha_conn_destroy(h->conn);
        }
        h->conn = nullptr;
        h->destroyed = true;
    }
    napi_value undef = nullptr;
    napi_get_undefined(env, &undef);
    return undef;
}

static napi_value State(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc < 1 || !unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        return makeUint(env, HA_CONN_STATE_IDLE);
    }
    return makeUint(env, ha_conn_state(h->conn));
}

static napi_value Mode(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc < 1 || !unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        return makeUint(env, 0);
    }
    return makeUint(env, ha_conn_mode(h->conn));
}

static napi_value WsBegin(napi_env env, napi_callback_info info) {
    size_t argc = 5;
    napi_value argv[5] = {nullptr, nullptr, nullptr, nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 4) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    char *host = nullptr;
    char *path = nullptr;
    char *extra = nullptr;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now) ||
        !getString(env, argv[2], &host) ||
        !getString(env, argv[3], &path)) {
        free(host);
        free(path);
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    if (argc >= 5 && !isNullOrUndefined(env, argv[4])) {
        if (!getString(env, argv[4], &extra)) {
            free(host);
            free(path);
            return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
        }
    }
    int rc = ha_conn_ws_begin_client(h->conn, now, host, path, extra);
    free(host);
    free(path);
    free(extra);
    return makeInt(env, rc);
}

static napi_value SseBegin(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_sse_begin(h->conn, now));
}

static napi_value Feed(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3] = {nullptr, nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 3) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    const void *data = nullptr;
    size_t len = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now) ||
        !getBytes(env, argv[2], &data, &len)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_feed(h->conn, now, data, len));
}

static napi_value Tick(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_tick(h->conn, now));
}

static napi_value MarkClosed(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3] = {nullptr, nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 3) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    uint32_t reason = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now) ||
        !getUint32(env, argv[2], &reason)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_mark_closed(h->conn, now, reason));
}

static napi_value SetReconnectWanted(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    uint32_t wanted = 0;
    if (!getUint32(env, argv[1], &wanted)) {
        bool b = false;
        if (napi_get_value_bool(env, argv[1], &b) != napi_ok) {
            return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
        }
        wanted = b ? 1u : 0u;
    }
    return makeInt(env, ha_conn_set_reconnect_wanted(h->conn, wanted ? 1 : 0));
}

static napi_value NextDeadline(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeDouble(env, 0);
    }
    HaConnHandle *h = nullptr;
    uint64_t now = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getU64Number(env, argv[1], &now)) {
        return makeDouble(env, 0);
    }
    return makeDouble(env, static_cast<double>(ha_conn_next_deadline(h->conn, now)));
}

static napi_value OutSize(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc < 1 || !unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        return makeDouble(env, 0);
    }
    return makeDouble(env, static_cast<double>(ha_conn_out_size(h->conn)));
}

static napi_value OutRead(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeEmptyBuffer(env);
    }
    HaConnHandle *h = nullptr;
    uint32_t cap = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getUint32(env, argv[1], &cap) || cap == 0) {
        return makeEmptyBuffer(env);
    }
    void *tmp = malloc(cap);
    if (!tmp) {
        return makeEmptyBuffer(env);
    }
    size_t got = ha_conn_out_read(h->conn, tmp, cap);
    napi_value out = makeArrayBufferCopy(env, tmp, got);
    free(tmp);
    return out;
}

static napi_value SendText(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    char *text = nullptr;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getString(env, argv[1], &text)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    int rc = ha_conn_ws_send_text(h->conn, text, strlen(text));
    free(text);
    return makeInt(env, rc);
}

static napi_value SendBinary(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    const void *data = nullptr;
    size_t len = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getBytes(env, argv[1], &data, &len)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_ws_send_binary(h->conn, data, len));
}

static napi_value SendPing(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    const void *data = nullptr;
    size_t len = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getBytes(env, argv[1], &data, &len)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_ws_send_ping(h->conn, data, len));
}

static napi_value SendPong(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2] = {nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    const void *data = nullptr;
    size_t len = 0;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getBytes(env, argv[1], &data, &len)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    return makeInt(env, ha_conn_ws_send_pong(h->conn, data, len));
}

static napi_value SendClose(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3] = {nullptr, nullptr, nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    if (argc < 2) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    HaConnHandle *h = nullptr;
    uint32_t code = 1000;
    char *reason = nullptr;
    if (!unwrapHandle(env, argv[0], &h) || !h || h->destroyed ||
        !getUint32(env, argv[1], &code)) {
        return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
    }
    if (argc >= 3 && !isNullOrUndefined(env, argv[2])) {
        if (!getString(env, argv[2], &reason)) {
            return makeInt(env, -HA_CONN_ERR_INVALID_ARG);
        }
    }
    int rc = ha_conn_ws_send_close(h->conn, static_cast<uint16_t>(code),
                                   reason ? reason : "");
    free(reason);
    return makeInt(env, rc);
}

static napi_value NextEvent(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc < 1 || !unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        napi_value nullVal = nullptr;
        napi_get_null(env, &nullVal);
        return nullVal;
    }

    ha_conn_event ev;
    memset(&ev, 0, sizeof(ev));
    size_t plen = 0;
    size_t cap = 4096;
    unsigned char *payload = static_cast<unsigned char *>(malloc(cap));
    if (!payload) {
        napi_value nullVal = nullptr;
        napi_get_null(env, &nullVal);
        return nullVal;
    }
    int rc = ha_conn_next_event(h->conn, &ev, payload, cap, &plen);
    if (rc == HA_CONN_POLL_MORE) {
        size_t need = ev.payload_len;
        if (need > 0 && need <= 64u * 1024u * 1024u) {
            unsigned char *bigger = static_cast<unsigned char *>(realloc(payload, need));
            if (bigger) {
                payload = bigger;
                cap = need;
                rc = ha_conn_next_event(h->conn, &ev, payload, cap, &plen);
            }
        }
    }
    if (rc == HA_CONN_POLL_NONE) {
        free(payload);
        napi_value nullVal = nullptr;
        napi_get_null(env, &nullVal);
        return nullVal;
    }
    if (rc != HA_CONN_POLL_EVENT) {
        free(payload);
        napi_value nullVal = nullptr;
        napi_get_null(env, &nullVal);
        return nullVal;
    }

    napi_value obj = nullptr;
    napi_create_object(env, &obj);
    napi_set_named_property(env, obj, "type", makeUint(env, ev.type));
    napi_set_named_property(env, obj, "subType", makeUint(env, ev.sub_type));
    napi_set_named_property(env, obj, "opcode", makeUint(env, ev.opcode));
    napi_set_named_property(env, obj, "flags", makeUint(env, ev.flags));
    napi_set_named_property(env, obj, "value",
                            makeDouble(env, static_cast<double>(ev.value)));
    napi_set_named_property(env, obj, "payload",
                            makeArrayBufferCopy(env, payload, plen));
    free(payload);
    return obj;
}

static napi_value LastEventId(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1] = {nullptr};
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    HaConnHandle *h = nullptr;
    if (argc < 1 || !unwrapHandle(env, argv[0], &h) || !h || h->destroyed) {
        napi_value out = nullptr;
        napi_create_string_utf8(env, "", 0, &out);
        return out;
    }
    size_t len = ha_conn_last_event_id(h->conn, nullptr, 0);
    char *buf = static_cast<char *>(malloc(len + 1));
    if (!buf) {
        napi_value out = nullptr;
        napi_create_string_utf8(env, "", 0, &out);
        return out;
    }
    size_t copied = ha_conn_last_event_id(h->conn, buf, len + 1);
    buf[copied] = '\0';
    napi_value out = nullptr;
    napi_create_string_utf8(env, buf, copied, &out);
    free(buf);
    return out;
}

static napi_value Init(napi_env env, napi_value exports) {
    napi_property_descriptor desc[] = {
        {"create", nullptr, Create, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"destroy", nullptr, Destroy, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"state", nullptr, State, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"mode", nullptr, Mode, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"wsBegin", nullptr, WsBegin, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sseBegin", nullptr, SseBegin, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"feed", nullptr, Feed, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"tick", nullptr, Tick, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"markClosed", nullptr, MarkClosed, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"setReconnectWanted", nullptr, SetReconnectWanted, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"nextDeadline", nullptr, NextDeadline, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"outSize", nullptr, OutSize, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"outRead", nullptr, OutRead, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sendText", nullptr, SendText, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sendBinary", nullptr, SendBinary, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sendPing", nullptr, SendPing, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sendPong", nullptr, SendPong, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"sendClose", nullptr, SendClose, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"nextEvent", nullptr, NextEvent, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"lastEventId", nullptr, LastEventId, nullptr, nullptr, nullptr, napi_default, nullptr},
    };
    napi_define_properties(env, exports, sizeof(desc) / sizeof(desc[0]), desc);

    napi_set_named_property(env, exports, "ABI_VERSION", makeUint(env, HA_CONN_ABI_VERSION));
    napi_set_named_property(env, exports, "MODE_WS", makeUint(env, HA_CONN_MODE_WS));
    napi_set_named_property(env, exports, "MODE_SSE", makeUint(env, HA_CONN_MODE_SSE));
    napi_set_named_property(env, exports, "STATE_IDLE", makeUint(env, HA_CONN_STATE_IDLE));
    napi_set_named_property(env, exports, "STATE_HANDSHAKING", makeUint(env, HA_CONN_STATE_HANDSHAKING));
    napi_set_named_property(env, exports, "STATE_OPEN", makeUint(env, HA_CONN_STATE_OPEN));
    napi_set_named_property(env, exports, "STATE_CLOSED", makeUint(env, HA_CONN_STATE_CLOSED));
    napi_set_named_property(env, exports, "STATE_RECONNECTING", makeUint(env, HA_CONN_STATE_RECONNECTING));
    napi_set_named_property(env, exports, "EV_STATE", makeUint(env, HA_CONN_EV_STATE));
    napi_set_named_property(env, exports, "EV_OPEN", makeUint(env, HA_CONN_EV_OPEN));
    napi_set_named_property(env, exports, "EV_TEXT", makeUint(env, HA_CONN_EV_TEXT));
    napi_set_named_property(env, exports, "EV_BINARY", makeUint(env, HA_CONN_EV_BINARY));
    napi_set_named_property(env, exports, "EV_PING", makeUint(env, HA_CONN_EV_PING));
    napi_set_named_property(env, exports, "EV_PONG", makeUint(env, HA_CONN_EV_PONG));
    napi_set_named_property(env, exports, "EV_CLOSE", makeUint(env, HA_CONN_EV_CLOSE));
    napi_set_named_property(env, exports, "EV_ERROR", makeUint(env, HA_CONN_EV_ERROR));
    napi_set_named_property(env, exports, "EV_RECONNECT_DUE", makeUint(env, HA_CONN_EV_RECONNECT_DUE));
    napi_set_named_property(env, exports, "EV_SSE", makeUint(env, HA_CONN_EV_SSE));
    napi_set_named_property(env, exports, "EV_SSE_RETRY", makeUint(env, HA_CONN_EV_SSE_RETRY));
    napi_set_named_property(env, exports, "ERR_NONE", makeUint(env, HA_CONN_ERR_NONE));
    napi_set_named_property(env, exports, "ERR_INVALID_ARG", makeUint(env, HA_CONN_ERR_INVALID_ARG));
    napi_set_named_property(env, exports, "ERR_NOMEM", makeUint(env, HA_CONN_ERR_NOMEM));
    napi_set_named_property(env, exports, "ERR_STATE", makeUint(env, HA_CONN_ERR_STATE));
    napi_set_named_property(env, exports, "ERR_TOO_LARGE", makeUint(env, HA_CONN_ERR_TOO_LARGE));
    napi_set_named_property(env, exports, "ERR_BAD_HANDSHAKE", makeUint(env, HA_CONN_ERR_BAD_HANDSHAKE));
    napi_set_named_property(env, exports, "ERR_BAD_FRAME", makeUint(env, HA_CONN_ERR_BAD_FRAME));
    napi_set_named_property(env, exports, "ERR_HANDSHAKE_TIMEOUT", makeUint(env, HA_CONN_ERR_HANDSHAKE_TIMEOUT));
    napi_set_named_property(env, exports, "ERR_PONG_TIMEOUT", makeUint(env, HA_CONN_ERR_PONG_TIMEOUT));
    napi_set_named_property(env, exports, "ERR_SSE_SYNTAX", makeUint(env, HA_CONN_ERR_SSE_SYNTAX));
    return exports;
}

} // namespace

static napi_module haConnModule = {
    NAPI_MODULE_VERSION,
    0,
    nullptr,
    Init,
    "ha_conn",
    nullptr,
    {0},
};

extern "C" __attribute__((constructor)) void RegisterHaConnModule(void) {
    napi_module_register(&haConnModule);
}
