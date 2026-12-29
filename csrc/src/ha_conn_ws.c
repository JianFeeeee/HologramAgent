/*
 * ha_conn_ws.c — WebSocket 客户端握手、帧编解码与分片重组
 */
#include "ha_conn_internal.h"

#include <stdlib.h>
#include <string.h>

/* ==================== 出站帧 ==================== */

int ha_conn_queue_frame(struct ha_conn *c, unsigned char opcode,
                        const void *payload, size_t len, int masked) {
    unsigned char hdr[14];
    size_t hlen = 2;
    unsigned char mask[4];
    size_t i;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (len > 0 && !payload) return -HA_CONN_ERR_INVALID_ARG;
    if (len > c->max_message_size) return -HA_CONN_ERR_TOO_LARGE;
    if (opcode >= 0x8 && len > 125u) return -HA_CONN_ERR_TOO_LARGE;
    hdr[0] = (unsigned char)(0x80u | opcode);
    if (len < 126u) {
        hdr[1] = (unsigned char)(len | (masked ? 0x80u : 0u));
    } else if (len <= 0xffffu) {
        hdr[1] = (unsigned char)(126 | (masked ? 0x80u : 0u));
        hdr[2] = (unsigned char)((len >> 8) & 0xffu);
        hdr[3] = (unsigned char)(len & 0xffu);
        hlen = 4;
    } else {
        uint64_t l64 = (uint64_t)len;
        int j;
        hdr[1] = (unsigned char)(127 | (masked ? 0x80u : 0u));
        for (j = 0; j < 8; j++) {
            hdr[2 + j] = (unsigned char)((l64 >> (unsigned)((7 - j) * 8)) & 0xffu);
        }
        hlen = 10;
    }
    if (masked) {
        ha_conn_random_bytes(c, mask, 4);
        memcpy(hdr + hlen, mask, 4);
        hlen += 4;
    }
    if (hlen > (size_t)-1 - len ||
        c->out.len > (size_t)-1 - hlen - len) {
        return -HA_CONN_ERR_TOO_LARGE;
    }
    if (habuf_reserve(&c->out, c->out.len + hlen + len) != 0) {
        return -HA_CONN_ERR_NOMEM;
    }
    memcpy(c->out.p + c->out.len, hdr, hlen);
    c->out.len += hlen;
    if (len > 0) {
        const unsigned char *p = (const unsigned char *)payload;
        unsigned char *dst = c->out.p + c->out.len;
        if (masked) {
            for (i = 0; i < len; i++) dst[i] = (unsigned char)(p[i] ^ mask[i & 3u]);
        } else {
            memcpy(dst, p, len);
        }
        c->out.len += len;
    }
    return 0;
}

/* ==================== 握手请求 ==================== */

static int has_crlf_injection(const char *s) {
    size_t i;
    if (!s) return 0;
    for (i = 0; s[i]; i++) {
        if (s[i] == '\r' || s[i] == '\n') return 1;
    }
    return 0;
}

int ha_conn_ws_begin_client(void *conn, uint64_t now_ms, const char *host,
                            const char *path, const char *extra_headers) {
    struct ha_conn *c = (struct ha_conn *)conn;
    unsigned char raw[16];
    char key[32];
    char accept[32];
    ha_buf req;
    int rc;
    if (!c || !host || !path) return -HA_CONN_ERR_INVALID_ARG;
    if (c->cfg.mode != HA_CONN_MODE_WS) return -HA_CONN_ERR_STATE;
    if (host[0] == '\0' || path[0] == '\0') return -HA_CONN_ERR_INVALID_ARG;
    if (has_crlf_injection(host) || has_crlf_injection(path)) {
        return -HA_CONN_ERR_INVALID_ARG;
    }
    if (extra_headers) {
        size_t hl = strlen(extra_headers);
        size_t i;
        if (hl > 0) {
            for (i = 0; i < hl; i++) {
                if (extra_headers[i] == '\n' &&
                    (i == 0 || extra_headers[i - 1] != '\r')) {
                    return -HA_CONN_ERR_INVALID_ARG;
                }
                if (extra_headers[i] == '\r' &&
                    (i + 1 >= hl || extra_headers[i + 1] != '\n')) {
                    return -HA_CONN_ERR_INVALID_ARG;
                }
            }
            if (hl >= 4 &&
                memcmp(extra_headers + hl - 4, "\r\n\r\n", 4) == 0) {
                return -HA_CONN_ERR_INVALID_ARG;
            }
            if (hl < 2 || memcmp(extra_headers + hl - 2, "\r\n", 2) != 0) {
                return -HA_CONN_ERR_INVALID_ARG;
            }
        }
    }
    if (c->state == HA_CONN_STATE_OPEN || c->state == HA_CONN_STATE_HANDSHAKING) {
        return -HA_CONN_ERR_STATE;
    }
    c->in.len = 0;
    c->frag.len = 0;
    c->in_frag = 0;
    c->close_sent = 0;
    c->pong_deadline_ms = 0;
    c->next_ping_ms = 0;
    c->reconnect_armed = 0;
    c->reconnect_due = 0;
    ha_conn_random_bytes(c, raw, 16);
    (void)ha_conn_base64(raw, 16, key, sizeof(key));
    memcpy(c->ws_key, key, sizeof(c->ws_key));
    ha_conn_ws_accept(c->ws_key, accept);
    memcpy(c->ws_accept, accept, sizeof(c->ws_accept));

    memset(&req, 0, sizeof(req));
    rc = 0;
    if (rc == 0) rc = habuf_append_str(&req, "GET ");
    if (rc == 0) rc = habuf_append_str(&req, path);
    if (rc == 0) rc = habuf_append_str(&req, " HTTP/1.1\r\nHost: ");
    if (rc == 0) rc = habuf_append_str(&req, host);
    if (rc == 0) rc = habuf_append_str(&req, "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: ");
    if (rc == 0) rc = habuf_append_str(&req, c->ws_key);
    if (rc == 0) rc = habuf_append_str(&req, "\r\nSec-WebSocket-Version: 13\r\n");
    if (rc == 0 && extra_headers) rc = habuf_append_str(&req, extra_headers);
    if (rc == 0) rc = habuf_append_str(&req, "\r\n");
    if (rc != 0) {
        habuf_free(&req);
        return -HA_CONN_ERR_NOMEM;
    }
    if (habuf_append(&c->out, req.p, req.len) != 0) {
        habuf_free(&req);
        return -HA_CONN_ERR_NOMEM;
    }
    habuf_free(&req);
    c->state = HA_CONN_STATE_HANDSHAKING;
    c->hs_deadline_ms = now_ms + c->cfg.handshake_timeout_ms;
    c->opened_ms = 0;
    c->last_rx_ms = now_ms;
    return 0;
}

/* ==================== 握手响应校验 ==================== */

static char lower_ch(char c) {
    return (c >= 'A' && c <= 'Z') ? (char)(c + 32) : c;
}

static int ci_eq(const char *a, size_t alen, const char *b) {
    size_t blen = strlen(b);
    size_t i;
    if (alen != blen) return 0;
    for (i = 0; i < alen; i++) {
        if (lower_ch(a[i]) != lower_ch(b[i])) return 0;
    }
    return 1;
}

static int ci_contains(const char *a, size_t alen, const char *needle) {
    size_t nlen = strlen(needle);
    size_t i, j;
    if (nlen == 0 || nlen > alen) return 0;
    for (i = 0; i + nlen <= alen; i++) {
        for (j = 0; j < nlen; j++) {
            if (lower_ch(a[i + j]) != lower_ch(needle[j])) break;
        }
        if (j == nlen) return 1;
    }
    return 0;
}

static int parse_ws_response(struct ha_conn *c, const unsigned char *buf,
                             size_t len) {
    char *tmp;
    char *line;
    int status_ok = 0;
    int upgrade_ok = 0;
    int conn_ok = 0;
    int accept_ok = 0;
    if (len == 0 || len > 16384u) return 0;
    tmp = (char *)malloc(len + 1);
    if (!tmp) return 0;
    memcpy(tmp, buf, len);
    tmp[len] = '\0';
    line = tmp;
    /* 第一行：HTTP/1.1 101 ... */
    {
        char *eol = strstr(line, "\r\n");
        const char *sp;
        size_t ll = eol ? (size_t)(eol - line) : strlen(line);
        if (ll < 12u || strncmp(line, "HTTP/", 5) != 0) {
            free(tmp);
            return 0;
        }
        sp = (const char *)memchr(line, ' ', ll);
        if (sp) {
            const char *st = sp + 1;
            size_t rem = ll - (size_t)(st - line);
            if (rem >= 3u && st[0] == '1' && st[1] == '0' && st[2] == '1' &&
                (rem == 3u || st[3] == ' ')) {
                status_ok = 1;
            }
        }
        if (!eol) { free(tmp); return 0; }
        line = eol + 2;
    }
    while (line < tmp + len) {
        char *eol = strstr(line, "\r\n");
        const char *colon;
        size_t ll;
        if (!eol || eol == line) break;
        ll = (size_t)(eol - line);
        colon = (const char *)memchr(line, ':', ll);
        if (colon) {
            size_t nlen = (size_t)(colon - line);
            const char *val = colon + 1;
            size_t vlen = ll - nlen - 1u;
            while (vlen > 0 && (*val == ' ' || *val == '\t')) { val++; vlen--; }
            while (vlen > 0 && (val[vlen - 1] == ' ' || val[vlen - 1] == '\t')) vlen--;
            if (ci_eq(line, nlen, "Upgrade")) {
                upgrade_ok = ci_contains(val, vlen, "websocket");
            } else if (ci_eq(line, nlen, "Connection")) {
                conn_ok = ci_contains(val, vlen, "upgrade");
            } else if (ci_eq(line, nlen, "Sec-WebSocket-Accept")) {
                accept_ok = (vlen == 28u &&
                             memcmp(val, c->ws_accept, 28) == 0);
            }
        }
        line = eol + 2;
        if (line >= tmp + len) break;
    }
    free(tmp);
    return status_ok && upgrade_ok && conn_ok && accept_ok;
}

/* ==================== 帧解析 ==================== */

static int ws_frame_error(struct ha_conn *c, uint64_t now, uint32_t code) {
    return ha_conn_protocol_fail(c, now, code);
}

static int handle_frame(struct ha_conn *c, uint64_t now, unsigned char opcode,
                        unsigned char *payload, size_t len) {
    c->last_rx_ms = now;
    if (opcode == 0x9) {
        (void)ha_conn_emit_event(c, HA_CONN_EV_PING, 0, opcode, 0, 0,
                                 payload, len);
        return ha_conn_queue_frame(c, 0xA, payload, len, 1);
    }
    if (opcode == 0xA) {
        c->pong_deadline_ms = 0;
        (void)ha_conn_emit_event(c, HA_CONN_EV_PONG, 0, opcode, 0, 0,
                                 payload, len);
        return 0;
    }
    if (opcode == 0x8) {
        uint64_t code = 0;
        if (len >= 2) code = ((uint64_t)payload[0] << 8) | payload[1];
        (void)ha_conn_emit_event(c, HA_CONN_EV_CLOSE, 0, opcode, 0, code,
                                 payload, len);
        if (!c->close_sent) {
            c->close_sent = 1;
            (void)ha_conn_queue_frame(c, 0x8, payload, len, 1);
        }
        c->in.len = 0;
        c->frag.len = 0;
        c->in_frag = 0;
        c->pong_deadline_ms = 0;
        c->next_ping_ms = 0;
        c->state = HA_CONN_STATE_CLOSED;
        (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        ha_conn_arm_reconnect(c, now);
        return 0;
    }
    if (opcode == 0x1 || opcode == 0x2) {
        if (c->in_frag) return -HA_CONN_ERR_BAD_FRAME;
        if (len > c->max_message_size) return -HA_CONN_ERR_TOO_LARGE;
        (void)ha_conn_emit_event(c,
            opcode == 0x1 ? HA_CONN_EV_TEXT : HA_CONN_EV_BINARY,
            0, opcode, 0, 0, payload, len);
        return 1; /* 1 = 继续处理后续帧 */
    }
    if (opcode == 0x0) {
        if (len > c->max_message_size ||
            c->frag.len > c->max_message_size - len) {
            return -HA_CONN_ERR_TOO_LARGE;
        }
        if (habuf_append(&c->frag, payload, len) != 0) return -HA_CONN_ERR_NOMEM;
        return 2; /* 2 = continuation 已追加，尚无 FIN */
    }
    return -HA_CONN_ERR_BAD_FRAME;
}

int ha_conn_ws_process(struct ha_conn *c, uint64_t now) {
    size_t off = 0;
    if (c->state == HA_CONN_STATE_HANDSHAKING) {
        size_t i;
        int found = -1;
        for (i = 0; i + 4 <= c->in.len; i++) {
            if (c->in.p[i] == '\r' && c->in.p[i + 1] == '\n' &&
                c->in.p[i + 2] == '\r' && c->in.p[i + 3] == '\n') {
                found = (int)i;
                break;
            }
        }
        if (found < 0) {
            if (c->in.len > 16384u) {
                return ha_conn_protocol_fail(c, now, HA_CONN_ERR_BAD_HANDSHAKE);
            }
            return 0;
        }
        if (!parse_ws_response(c, c->in.p, (size_t)found + 4u)) {
            c->in.len = 0;
            return ha_conn_protocol_fail(c, now, HA_CONN_ERR_BAD_HANDSHAKE);
        }
        habuf_consume(&c->in, (size_t)found + 4u);
        c->state = HA_CONN_STATE_OPEN;
        c->opened_ms = now;
        c->last_rx_ms = now;
        c->reconnect_attempt = 0;
        c->reconnect_armed = 0;
        c->reconnect_due = 0;
        c->reconnect_delay_ms = 0;
        c->pong_deadline_ms = 0;
        c->next_ping_ms = c->cfg.ping_interval_ms > 0
            ? now + c->cfg.ping_interval_ms : 0;
        (void)ha_conn_emit_event(c, HA_CONN_EV_OPEN, 0, 0, 0, 0, NULL, 0);
    }
    if (c->state != HA_CONN_STATE_OPEN) {
        if (off > 0) habuf_consume(&c->in, off);
        return 0;
    }
    while (c->state == HA_CONN_STATE_OPEN) {
        unsigned char b0, b1;
        unsigned char fin, opcode, masked;
        uint64_t plen64;
        size_t hlen = 2;
        size_t plen;
        size_t avail;
        unsigned char *p;
        int rc;
        if (c->in.len - off < 2u) break;
        b0 = c->in.p[off];
        b1 = c->in.p[off + 1];
        fin = (unsigned char)((b0 & 0x80u) ? 1u : 0u);
        opcode = (unsigned char)(b0 & 0x0fu);
        masked = (unsigned char)((b1 & 0x80u) ? 1u : 0u);
        if ((b0 & 0x70u) != 0u || masked) {
            habuf_consume(&c->in, off);
            return ws_frame_error(c, now, HA_CONN_ERR_BAD_FRAME);
        }
        plen64 = (uint64_t)(b1 & 0x7fu);
        if (plen64 == 126u) {
            if (c->in.len - off < 4u) break;
            plen64 = ((uint64_t)c->in.p[off + 2] << 8) | c->in.p[off + 3];
            hlen = 4;
        } else if (plen64 == 127u) {
            int j;
            if (c->in.len - off < 10u) break;
            plen64 = 0;
            for (j = 0; j < 8; j++) {
                plen64 = (plen64 << 8) | (uint64_t)c->in.p[off + 2u + (size_t)j];
            }
            hlen = 10;
        }
        if (opcode >= 0x8u) {
            if (!fin || plen64 > 125u) {
                habuf_consume(&c->in, off);
                return ws_frame_error(c, now, HA_CONN_ERR_BAD_FRAME);
            }
            if (opcode == 0x8u && plen64 == 1u) {
                habuf_consume(&c->in, off);
                return ws_frame_error(c, now, HA_CONN_ERR_BAD_FRAME);
            }
        } else if (plen64 > (uint64_t)c->max_message_size) {
            habuf_consume(&c->in, off);
            return ws_frame_error(c, now, HA_CONN_ERR_TOO_LARGE);
        } else if (opcode == 0x0u && !c->in_frag) {
            habuf_consume(&c->in, off);
            return ws_frame_error(c, now, HA_CONN_ERR_BAD_FRAME);
        }
        if (plen64 > (uint64_t)((size_t)-1)) {
            habuf_consume(&c->in, off);
            return ws_frame_error(c, now, HA_CONN_ERR_TOO_LARGE);
        }
        plen = (size_t)plen64;
        if (c->in.len - off < hlen || c->in.len - off - hlen < plen) break;
        p = c->in.p + off + hlen;
        if (opcode == 0x0u) {
            rc = handle_frame(c, now, opcode, p, plen);
            if (rc < 0) {
                habuf_consume(&c->in, off);
                return ws_frame_error(c, now, (uint32_t)(-rc));
            }
            if (fin) {
                unsigned char kind = c->frag_opcode;
                (void)ha_conn_emit_event(c,
                    kind == 0x1 ? HA_CONN_EV_TEXT : HA_CONN_EV_BINARY,
                    0, kind, 0, 0, c->frag.p, c->frag.len);
                c->frag.len = 0;
                c->in_frag = 0;
                c->frag_opcode = 0;
            }
            off += hlen + plen;
            continue;
        }
        if (opcode == 0x1u || opcode == 0x2u) {
            if (c->in_frag) {
                habuf_consume(&c->in, off);
                return ws_frame_error(c, now, HA_CONN_ERR_BAD_FRAME);
            }
            if (!fin) {
                if (habuf_append(&c->frag, p, plen) != 0) {
                    habuf_consume(&c->in, off);
                    return ha_conn_protocol_fail(c, now, HA_CONN_ERR_NOMEM);
                }
                c->in_frag = 1;
                c->frag_opcode = opcode;
                off += hlen + plen;
                continue;
            }
            rc = handle_frame(c, now, opcode, p, plen);
            if (rc < 0) {
                habuf_consume(&c->in, off);
                return ws_frame_error(c, now, (uint32_t)(-rc));
            }
            off += hlen + plen;
            continue;
        }
        rc = handle_frame(c, now, opcode, p, plen);
        if (rc < 0) {
            habuf_consume(&c->in, off);
            return ws_frame_error(c, now, (uint32_t)(-rc));
        }
        off += hlen + plen;
        if (opcode == 0x8u) {
            habuf_consume(&c->in, off);
            return 0;
        }
        avail = c->in.len;
        (void)avail;
    }
    if (c->state == HA_CONN_STATE_OPEN && off > 0) habuf_consume(&c->in, off);
    return 0;
}

int ha_conn_sse_begin(void *conn, uint64_t now_ms) {
    struct ha_conn *c = (struct ha_conn *)conn;
    if (!c) return -HA_CONN_ERR_INVALID_ARG;
    if (c->cfg.mode != HA_CONN_MODE_SSE) return -HA_CONN_ERR_STATE;
    c->in.len = 0;
    c->line.len = 0;
    c->sse_data.len = 0;
    c->sse_event.len = 0;
    c->sse_bom_len = 0;
    c->sse_started = 0;
    c->sse_skip_lf = 0;
    c->state = HA_CONN_STATE_OPEN;
    c->opened_ms = now_ms;
    c->last_rx_ms = now_ms;
    c->next_ping_ms = 0;
    c->pong_deadline_ms = 0;
    c->reconnect_attempt = 0;
    c->reconnect_armed = 0;
    c->reconnect_due = 0;
    (void)ha_conn_emit_event(c, HA_CONN_EV_OPEN, 0, 0, 0, 0, NULL, 0);
    return 0;
}
