/*
 * ha_conn.c — 三端共用客户端连接核：缓冲、哈希、事件、生命周期与定时器
 */
#include "ha_conn_internal.h"

#include <stdlib.h>
#include <string.h>

int habuf_reserve(ha_buf *b, size_t need) {
    size_t cap;
    unsigned char *np;
    if (need <= b->cap) return 0;
    cap = b->cap ? b->cap : 64;
    while (cap < need) {
        if (cap > ((size_t)-1) / 2) { cap = need; break; }
        cap *= 2;
    }
    np = (unsigned char *)realloc(b->p, cap);
    if (!np) return -1;
    b->p = np;
    b->cap = cap;
    return 0;
}

int habuf_append(ha_buf *b, const void *data, size_t len) {
    if (len == 0) return 0;
    if (len > (size_t)-1 - b->len) return -1;
    if (habuf_reserve(b, b->len + len) != 0) return -1;
    memcpy(b->p + b->len, data, len);
    b->len += len;
    return 0;
}

int habuf_append_byte(ha_buf *b, unsigned char c) {
    return habuf_append(b, &c, 1);
}

int habuf_append_str(ha_buf *b, const char *s) {
    return habuf_append(b, s, strlen(s));
}

void habuf_free(ha_buf *b) {
    free(b->p);
    b->p = NULL;
    b->len = 0;
    b->cap = 0;
}

void habuf_consume(ha_buf *b, size_t n) {
    if (n >= b->len) { b->len = 0; return; }
    memmove(b->p, b->p + n, b->len - n);
    b->len -= n;
}

/* ==================== SHA-1 / Base64 ==================== */

typedef struct ha_sha1 {
    uint32_t h[5];
    uint64_t total;
    unsigned char block[64];
    size_t blen;
} ha_sha1;

static uint32_t ha_rotl32(uint32_t v, unsigned n) {
    return (v << n) | (v >> (32u - n));
}

static void ha_sha1_block(ha_sha1 *ctx, const unsigned char *p) {
    uint32_t w[80];
    uint32_t a, b, c, d, e;
    int i;
    for (i = 0; i < 16; i++) {
        w[i] = ((uint32_t)p[i * 4] << 24) |
               ((uint32_t)p[i * 4 + 1] << 16) |
               ((uint32_t)p[i * 4 + 2] << 8) |
               (uint32_t)p[i * 4 + 3];
    }
    for (i = 16; i < 80; i++) {
        w[i] = ha_rotl32(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
    }
    a = ctx->h[0]; b = ctx->h[1]; c = ctx->h[2]; d = ctx->h[3]; e = ctx->h[4];
    for (i = 0; i < 80; i++) {
        uint32_t f, k, t;
        if (i < 20) { f = (b & c) | ((~b) & d); k = 0x5A827999u; }
        else if (i < 40) { f = b ^ c ^ d; k = 0x6ED9EBA1u; }
        else if (i < 60) { f = (b & c) | (b & d) | (c & d); k = 0x8F1BBCDCu; }
        else { f = b ^ c ^ d; k = 0xCA62C1D6u; }
        t = ha_rotl32(a, 5) + f + e + k + w[i];
        e = d; d = c; c = ha_rotl32(b, 30); b = a; a = t;
    }
    ctx->h[0] += a; ctx->h[1] += b; ctx->h[2] += c; ctx->h[3] += d; ctx->h[4] += e;
}

static void ha_sha1_update(ha_sha1 *ctx, const unsigned char *data, size_t len) {
    size_t i = 0;
    ctx->total += (uint64_t)len;
    while (i < len) {
        size_t take = 64 - ctx->blen;
        if (take > len - i) take = len - i;
        memcpy(ctx->block + ctx->blen, data + i, take);
        ctx->blen += take;
        i += take;
        if (ctx->blen == 64) {
            ha_sha1_block(ctx, ctx->block);
            ctx->blen = 0;
        }
    }
}

void ha_conn_sha1(const unsigned char *data, size_t len, unsigned char out[20]) {
    ha_sha1 ctx;
    unsigned char pad[72];
    unsigned char lenbuf[8];
    uint64_t bits;
    size_t padlen;
    int i;
    ctx.h[0] = 0x67452301u;
    ctx.h[1] = 0xEFCDAB89u;
    ctx.h[2] = 0x98BADCFEu;
    ctx.h[3] = 0x10325476u;
    ctx.h[4] = 0xC3D2E1F0u;
    ctx.total = 0;
    ctx.blen = 0;
    ha_sha1_update(&ctx, data, len);
    bits = ctx.total * 8u;
    for (i = 0; i < 8; i++) {
        lenbuf[7 - i] = (unsigned char)((bits >> ((unsigned)i * 8u)) & 0xffu);
    }
    memset(pad, 0, sizeof(pad));
    pad[0] = 0x80u;
    padlen = (ctx.blen < 56) ? (56 - ctx.blen) : (120 - ctx.blen);
    ha_sha1_update(&ctx, pad, padlen);
    ha_sha1_update(&ctx, lenbuf, 8);
    for (i = 0; i < 5; i++) {
        out[i * 4] = (unsigned char)((ctx.h[i] >> 24) & 0xffu);
        out[i * 4 + 1] = (unsigned char)((ctx.h[i] >> 16) & 0xffu);
        out[i * 4 + 2] = (unsigned char)((ctx.h[i] >> 8) & 0xffu);
        out[i * 4 + 3] = (unsigned char)(ctx.h[i] & 0xffu);
    }
}

size_t ha_conn_base64(const unsigned char *src, size_t len, char *dst, size_t cap) {
    static const char tbl[] =
        "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    size_t i = 0;
    size_t o = 0;
    while (i + 3 <= len) {
        uint32_t v = ((uint32_t)src[i] << 16) |
                     ((uint32_t)src[i + 1] << 8) |
                     (uint32_t)src[i + 2];
        if (o + 4 > cap) return o;
        dst[o++] = tbl[(v >> 18) & 63u];
        dst[o++] = tbl[(v >> 12) & 63u];
        dst[o++] = tbl[(v >> 6) & 63u];
        dst[o++] = tbl[v & 63u];
        i += 3;
    }
    if (i < len) {
        size_t rem = len - i;
        uint32_t v = (uint32_t)src[i] << 16;
        if (rem == 2) v |= (uint32_t)src[i + 1] << 8;
        if (o + 4 > cap) return o;
        dst[o++] = tbl[(v >> 18) & 63u];
        dst[o++] = tbl[(v >> 12) & 63u];
        dst[o++] = (rem == 2) ? tbl[(v >> 6) & 63u] : '=';
        dst[o++] = '=';
    }
    if (o < cap) dst[o] = '\0';
    return o;
}

void ha_conn_ws_accept(const char *key, char out[29]) {
    unsigned char raw[20];
    unsigned char in[64];
    size_t klen = strlen(key);
    static const char guid[] = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";
    if (klen > 40u) klen = 40u;
    memcpy(in, key, klen);
    memcpy(in + klen, guid, 36u);
    ha_conn_sha1(in, klen + 36u, raw);
    (void)ha_conn_base64(raw, 20, out, 29);
}

void ha_conn_random_bytes(struct ha_conn *c, unsigned char *dst, size_t n) {
    size_t i;
    for (i = 0; i < n; i++) {
        c->rng ^= c->rng >> 12;
        c->rng ^= c->rng << 25;
        c->rng ^= c->rng >> 27;
        dst[i] = (unsigned char)((c->rng * 2685821657736338717ull) >> 56);
    }
}

/* ==================== 事件队列 ==================== */

int ha_conn_emit_event(struct ha_conn *c, uint32_t type, uint32_t sub_type,
                       uint32_t opcode, uint32_t flags, uint64_t value,
                       const void *payload, size_t payload_len) {
    unsigned char *copy = NULL;
    ha_pending_event *pe;
    ha_conn_event ev;
    if (payload_len > 0 && payload != NULL) {
        copy = (unsigned char *)malloc(payload_len);
        if (!copy) return -HA_CONN_ERR_NOMEM;
        memcpy(copy, payload, payload_len);
    } else if (payload_len > 0) {
        return -HA_CONN_ERR_INVALID_ARG;
    }
    memset(&ev, 0, sizeof(ev));
    ev.type = type;
    ev.sub_type = sub_type;
    ev.opcode = opcode;
    ev.flags = flags;
    ev.value = value;
    ev.payload_len = payload_len;
    if (c->ev_len == c->ev_cap && c->ev_head > 0) {
        size_t active = c->ev_len - c->ev_head;
        if (active > 0) {
            memmove(c->events, c->events + c->ev_head,
                    active * sizeof(ha_pending_event));
        }
        c->ev_len = active;
        c->ev_head = 0;
    }
    if (c->ev_len == c->ev_cap) {
        size_t ncap = c->ev_cap ? c->ev_cap * 2 : 16;
        ha_pending_event *np = (ha_pending_event *)realloc(
            c->events, ncap * sizeof(ha_pending_event));
        if (!np) { free(copy); return -HA_CONN_ERR_NOMEM; }
        c->events = np;
        c->ev_cap = ncap;
    }
    pe = &c->events[c->ev_len++];
    pe->ev = ev;
    pe->payload = copy;
    return 0;
}

int ha_conn_emit_error(struct ha_conn *c, uint32_t code) {
    return ha_conn_emit_event(c, HA_CONN_EV_ERROR, code, 0, 0, code, NULL, 0);
}

int ha_conn_emit_state(struct ha_conn *c, uint32_t state) {
    return ha_conn_emit_event(c, HA_CONN_EV_STATE, state, 0, 0, state, NULL, 0);
}

/* ==================== 状态机 / 定时器 ==================== */

void ha_conn_arm_reconnect(struct ha_conn *c, uint64_t now) {
    uint64_t base = c->cfg.reconnect_base_ms;
    uint64_t maxd = c->cfg.reconnect_max_ms;
    uint64_t delay;
    if (!c->reconnect_wanted || !c->cfg.reconnect_enabled) {
        c->state = HA_CONN_STATE_CLOSED;
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        return;
    }
    if (c->reconnect_attempt < 1000000u) c->reconnect_attempt++;
    if (c->reconnect_attempt == 0) c->reconnect_attempt = 1;
    if (base == 0) base = 1000;
    if (maxd == 0 || maxd < base) maxd = base;
    delay = base * (uint64_t)c->reconnect_attempt;
    if (delay / base != (uint64_t)c->reconnect_attempt) delay = maxd;
    if (delay > maxd) delay = maxd;
    c->reconnect_delay_ms = delay;
    c->reconnect_at_ms = now + delay;
    c->reconnect_armed = 1;
    c->reconnect_due = 0;
    c->state = HA_CONN_STATE_RECONNECTING;
    if (ha_conn_emit_state(c, HA_CONN_STATE_RECONNECTING) != 0) {
        /* 内存不足只影响通知，不改变定时行为 */
    }
}

int ha_conn_protocol_fail(struct ha_conn *c, uint64_t now, uint32_t err) {
    c->in.len = 0;
    c->frag.len = 0;
    c->in_frag = 0;
    c->pong_deadline_ms = 0;
    c->next_ping_ms = 0;
    c->state = HA_CONN_STATE_CLOSED;
    (void)ha_conn_emit_error(c, err);
    (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
    ha_conn_arm_reconnect(c, now);
    return -(int)err;
}

int ha_conn_tick(void *conn, uint64_t now_ms) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state == HA_CONN_STATE_HANDSHAKING &&
        c->cfg.handshake_timeout_ms > 0 &&
        now_ms >= c->hs_deadline_ms) {
        (void)ha_conn_emit_error(c, HA_CONN_ERR_HANDSHAKE_TIMEOUT);
        (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
        c->state = HA_CONN_STATE_CLOSED;
        c->in.len = 0;
        c->frag.len = 0;
        c->in_frag = 0;
        c->frag_opcode = 0;
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        ha_conn_arm_reconnect(c, now_ms);
    }
    if (c->state == HA_CONN_STATE_OPEN) {
        /* 先判 pong 超时再发下一次 ping：两者相等时若先发 ping，
           新 deadline 会覆盖旧 deadline，超时永远触发不了。 */
        if (c->cfg.pong_timeout_ms > 0 && c->pong_deadline_ms > 0 &&
            now_ms >= c->pong_deadline_ms) {
            (void)ha_conn_emit_error(c, HA_CONN_ERR_PONG_TIMEOUT);
            (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
            c->state = HA_CONN_STATE_CLOSED;
            c->in.len = 0;
            c->frag.len = 0;
            c->in_frag = 0;
            c->frag_opcode = 0;
            c->pong_deadline_ms = 0;
            c->next_ping_ms = 0;
            c->reconnect_armed = 0;
            c->reconnect_due = 0;
            ha_conn_arm_reconnect(c, now_ms);
        }
        if (c->state == HA_CONN_STATE_OPEN && c->cfg.ping_interval_ms > 0) {
            if (c->next_ping_ms == 0) c->next_ping_ms = now_ms + c->cfg.ping_interval_ms;
            if (now_ms >= c->next_ping_ms) {
                (void)ha_conn_queue_frame(c, 0x9, NULL, 0, 1);
                c->next_ping_ms = now_ms + c->cfg.ping_interval_ms;
                if (c->cfg.pong_timeout_ms > 0) {
                    c->pong_deadline_ms = now_ms + c->cfg.pong_timeout_ms;
                }
            }
        }
    }
    if (c->reconnect_armed && !c->reconnect_due &&
        now_ms >= c->reconnect_at_ms) {
        c->reconnect_due = 1;
        (void)ha_conn_emit_event(c, HA_CONN_EV_RECONNECT_DUE, 0, 0, 0,
                                 c->reconnect_delay_ms, NULL, 0);
    }
    return 0;
}

uint64_t ha_conn_next_deadline(const void *conn, uint64_t now_ms) {
    const struct ha_conn *c = (const struct ha_conn *)conn;
    uint64_t best = 0;
    if (!c) return 0;
    if (c->state == HA_CONN_STATE_HANDSHAKING && c->cfg.handshake_timeout_ms > 0) {
        best = (c->hs_deadline_ms > now_ms) ? (c->hs_deadline_ms - now_ms) : 1;
    }
    if (c->state == HA_CONN_STATE_OPEN) {
        if (c->cfg.ping_interval_ms > 0 && c->next_ping_ms > 0) {
            uint64_t d = (c->next_ping_ms > now_ms) ? (c->next_ping_ms - now_ms) : 1;
            if (best == 0 || d < best) best = d;
        }
        if (c->cfg.pong_timeout_ms > 0 && c->pong_deadline_ms > 0) {
            uint64_t d = (c->pong_deadline_ms > now_ms) ? (c->pong_deadline_ms - now_ms) : 1;
            if (best == 0 || d < best) best = d;
        }
    }
    if (c->reconnect_armed && !c->reconnect_due) {
        uint64_t d = (c->reconnect_at_ms > now_ms) ? (c->reconnect_at_ms - now_ms) : 1;
        if (best == 0 || d < best) best = d;
    }
    return best;
}

/* ==================== 出站队列 / 公共 API ==================== */

size_t ha_conn_out_size(const void *conn) {
    const struct ha_conn *c = (const struct ha_conn *)conn;
    return c ? c->out.len : 0;
}

size_t ha_conn_out_read(void *conn, void *dst, size_t cap) {
    struct ha_conn *c = (struct ha_conn *)conn;
    size_t n;
    if (!c || !dst || cap == 0 || c->out.len == 0) return 0;
    n = (cap < c->out.len) ? cap : c->out.len;
    memcpy(dst, c->out.p, n);
    habuf_consume(&c->out, n);
    return n;
}

int ha_conn_next_event(void *conn, ha_conn_event *ev, void *payload,
                       size_t payload_cap, size_t *payload_len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    ha_pending_event *pe;
    if (!c || !ev || !payload_len) return HA_CONN_POLL_BAD;
    *payload_len = 0;
    if (c->ev_head >= c->ev_len) return HA_CONN_POLL_NONE;
    pe = &c->events[c->ev_head];
    *ev = pe->ev;
    *payload_len = pe->ev.payload_len;
    if (pe->ev.payload_len > 0 && payload_cap < pe->ev.payload_len) {
        return HA_CONN_POLL_MORE;
    }
    if (pe->ev.payload_len > 0 && payload) {
        memcpy(payload, pe->payload, pe->ev.payload_len);
    } else if (pe->ev.payload_len > 0 && !payload) {
        return HA_CONN_POLL_BAD;
    }
    free(pe->payload);
    pe->payload = NULL;
    c->ev_head++;
    if (c->ev_head >= c->ev_len) { c->ev_head = 0; c->ev_len = 0; }
    return HA_CONN_POLL_EVENT;
}

size_t ha_conn_last_event_id(const void *conn, char *dst, size_t cap) {
    const struct ha_conn *c = (const struct ha_conn *)conn;
    if (!c) return 0;
    if (dst && cap > 0) {
        size_t n = c->last_event_id.len;
        if (n >= cap) n = cap - 1;
        if (n > 0) memcpy(dst, c->last_event_id.p, n);
        dst[n] = '\0';
    }
    return c->last_event_id.len;
}

void ha_conn_config_init(ha_conn_config *cfg, uint32_t mode) {
    if (!cfg) return;
    memset(cfg, 0, sizeof(*cfg));
    cfg->struct_size = (uint32_t)sizeof(ha_conn_config);
    cfg->mode = mode;
    cfg->ping_interval_ms = 30000;
    cfg->pong_timeout_ms = 0;
    cfg->handshake_timeout_ms = 10000;
    cfg->reconnect_base_ms = 1000;
    cfg->reconnect_max_ms = 60000;
    cfg->max_message_size = 8u * 1024u * 1024u;
}

int ha_conn_abi_version(void) { return HA_CONN_ABI_VERSION; }
size_t ha_conn_config_size(void) { return sizeof(ha_conn_config); }

void *ha_conn_create(const ha_conn_config *cfg) {
    struct ha_conn *c;
    uint64_t seed = 0;
    int i;
    if (!cfg || cfg->struct_size != sizeof(ha_conn_config)) return NULL;
    if (cfg->mode != HA_CONN_MODE_WS && cfg->mode != HA_CONN_MODE_SSE) return NULL;
    c = (struct ha_conn *)calloc(1, sizeof(*c));
    if (!c) return NULL;
    c->cfg = *cfg;
    if (c->cfg.ping_interval_ms == 0 && cfg->mode == HA_CONN_MODE_WS) {
        c->cfg.ping_interval_ms = 30000;
    }
    if (c->cfg.handshake_timeout_ms == 0) c->cfg.handshake_timeout_ms = 10000;
    if (c->cfg.reconnect_base_ms == 0) c->cfg.reconnect_base_ms = 1000;
    if (c->cfg.reconnect_max_ms == 0) c->cfg.reconnect_max_ms = 60000;
    if (c->cfg.max_message_size == 0) {
        c->cfg.max_message_size = 8u * 1024u * 1024u;
    }
    c->max_message_size = (size_t)c->cfg.max_message_size;
    for (i = 0; i < 16; i++) {
        unsigned shift = ((unsigned)i % 8u) * 8u;
        seed ^= ((uint64_t)cfg->random_seed[i]) << shift;
    }
    if (seed == 0) seed = 0x9E3779B97F4A7C15ull;
    c->rng = seed;
    c->state = HA_CONN_STATE_IDLE;
    c->reconnect_wanted = 1;
    return c;
}

void ha_conn_destroy(void *conn) {
    struct ha_conn *c = (struct ha_conn *)conn;
    size_t i;
    if (!c) return;
    for (i = c->ev_head; i < c->ev_len; i++) {
        free(c->events[i].payload);
    }
    free(c->events);
    habuf_free(&c->in);
    habuf_free(&c->line);
    habuf_free(&c->sse_data);
    habuf_free(&c->sse_event);
    habuf_free(&c->last_event_id);
    habuf_free(&c->out);
    habuf_free(&c->frag);
    free(c);
}

uint32_t ha_conn_state(const void *conn) {
    const struct ha_conn *c = (const struct ha_conn *)conn;
    return c ? c->state : HA_CONN_STATE_IDLE;
}

uint32_t ha_conn_mode(const void *conn) {
    const struct ha_conn *c = (const struct ha_conn *)conn;
    return c ? c->cfg.mode : 0;
}

int ha_conn_set_reconnect_wanted(void *conn, int wanted) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    c->reconnect_wanted = wanted ? 1u : 0u;
    if (!c->reconnect_wanted) {
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        if (c->state == HA_CONN_STATE_RECONNECTING) {
            c->state = HA_CONN_STATE_CLOSED;
        }
    }
    return 0;
}

int ha_conn_mark_closed(void *conn, uint64_t now_ms, uint32_t reason) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state == HA_CONN_STATE_HANDSHAKING || c->state == HA_CONN_STATE_OPEN) {
        c->in.len = 0;
        c->frag.len = 0;
        c->in_frag = 0;
        c->pong_deadline_ms = 0;
        c->next_ping_ms = 0;
        c->state = HA_CONN_STATE_CLOSED;
        if (reason != 0) (void)ha_conn_emit_error(c, reason);
        (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        ha_conn_arm_reconnect(c, now_ms);
        return 0;
    }
    if (c->state == HA_CONN_STATE_RECONNECTING && c->reconnect_due) {
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        ha_conn_arm_reconnect(c, now_ms);
    }
    return 0;
}

int ha_conn_ws_send_text(void *conn, const void *data, size_t len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
    if (len > c->max_message_size) return -HA_CONN_ERR_TOO_LARGE;
    return ha_conn_queue_frame(c, 0x1, data, len, 1);
}

int ha_conn_ws_send_binary(void *conn, const void *data, size_t len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
    if (len > c->max_message_size) return -HA_CONN_ERR_TOO_LARGE;
    return ha_conn_queue_frame(c, 0x2, data, len, 1);
}

int ha_conn_ws_send_ping(void *conn, const void *data, size_t len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
    if (len > 125u) return -HA_CONN_ERR_TOO_LARGE;
    return ha_conn_queue_frame(c, 0x9, data, len, 1);
}

int ha_conn_ws_send_pong(void *conn, const void *data, size_t len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
    if (len > 125u) return -HA_CONN_ERR_TOO_LARGE;
    return ha_conn_queue_frame(c, 0xA, data, len, 1);
}

int ha_conn_ws_send_close(void *conn, uint16_t code, const char *reason) {
    struct ha_conn *c = (struct ha_conn *)conn;
    unsigned char payload[125];
    size_t plen = 0;
    size_t rlen = reason ? strlen(reason) : 0;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
    if (code != 0) {
        if (rlen > 123u) return -HA_CONN_ERR_TOO_LARGE;
        payload[0] = (unsigned char)((code >> 8) & 0xffu);
        payload[1] = (unsigned char)(code & 0xffu);
        plen = 2;
        if (rlen > 0) {
            memcpy(payload + 2, reason, rlen);
            plen += rlen;
        }
    }
    {
        int rc = ha_conn_queue_frame(c, 0x8, payload, plen, 1);
        if (rc == 0) c->close_sent = 1;
        return rc;
    }
}

int ha_conn_feed(void *conn, uint64_t now_ms, const void *data, size_t len) {
    struct ha_conn *c = (struct ha_conn *)conn;
    const unsigned char *p = (const unsigned char *)data;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (len > 0 && !data) return -HA_CONN_ERR_INVALID_ARG;
    if (c->cfg.mode == HA_CONN_MODE_SSE) {
        if (c->state != HA_CONN_STATE_OPEN) return -HA_CONN_ERR_STATE;
        /* SSE 直接按流解析，不经 in 缓冲，避免重复拷贝与停止后无限堆积。 */
        if (len == 0) return 0;
        return ha_conn_sse_process(c, now_ms, p, len);
    }
    /* 非握手/打开状态不再缓存输入：关闭后残留字节不能把内存撑大。 */
    if (c->state != HA_CONN_STATE_HANDSHAKING &&
        c->state != HA_CONN_STATE_OPEN) {
        return 0;
    }
    if (len > 0 && habuf_append(&c->in, data, len) != 0) {
        return -HA_CONN_ERR_NOMEM;
    }
    return ha_conn_ws_process(c, now_ms);
}
