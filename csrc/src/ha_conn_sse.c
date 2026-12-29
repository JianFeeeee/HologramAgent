/*
 * ha_conn_sse.c — SSE（text/event-stream）增量解析
 */
#include "ha_conn_internal.h"

#include <stdlib.h>
#include <string.h>

static int sse_fail(struct ha_conn *c, uint64_t now, uint32_t err) {
    c->line.len = 0;
    c->sse_data.len = 0;
    c->sse_event.len = 0;
    c->state = HA_CONN_STATE_CLOSED;
    (void)ha_conn_emit_error(c, err);
    (void)ha_conn_emit_state(c, HA_CONN_STATE_CLOSED);
    c->reconnect_armed = 0;
    c->reconnect_due = 0;
    ha_conn_arm_reconnect(c, now);
    return -(int)err;
}

static int buf_set(ha_buf *b, const unsigned char *data, size_t len) {
    b->len = 0;
    if (len == 0) return 0;
    return habuf_append(b, data, len);
}

static int field_is(const unsigned char *p, size_t len, const char *name) {
    size_t nl = strlen(name);
    return len == nl && memcmp(p, name, nl) == 0;
}

static int sse_dispatch(struct ha_conn *c) {
    unsigned char *pl;
    size_t idlen = c->last_event_id.len;
    size_t evlen;
    size_t dlen = c->sse_data.len;
    size_t total;
    const char *evname;
    if (dlen == 0) return 0;
    /* 每个 data 字段都追加了一个结尾 LF，事件数据要去掉最后一个。 */
    dlen -= 1u;
    if (c->sse_event.len > 0) {
        evname = (const char *)c->sse_event.p;
        evlen = c->sse_event.len;
    } else {
        evname = "message";
        evlen = 7;
    }
    total = idlen + 1u + evlen + 1u + dlen + 1u;
    pl = (unsigned char *)malloc(total);
    if (!pl) return -HA_CONN_ERR_NOMEM;
    if (idlen > 0) memcpy(pl, c->last_event_id.p, idlen);
    pl[idlen] = 0;
    memcpy(pl + idlen + 1u, evname, evlen);
    pl[idlen + 1u + evlen] = 0;
    if (dlen > 0) memcpy(pl + idlen + 1u + evlen + 1u, c->sse_data.p, dlen);
    pl[total - 1u] = 0;
    {
        int rc = ha_conn_emit_event(c, HA_CONN_EV_SSE, 0, 0, 0, 0, pl, total);
        free(pl);
        if (rc != 0) return rc;
    }
    c->sse_data.len = 0;
    c->sse_event.len = 0;
    return 0;
}

static int sse_data_append(struct ha_conn *c, const unsigned char *val,
                           size_t vlen, uint64_t now) {
    if (vlen >= c->max_message_size ||
        c->sse_data.len > c->max_message_size - vlen - 1u) {
        return sse_fail(c, now, HA_CONN_ERR_TOO_LARGE);
    }
    if (vlen > 0 && habuf_append(&c->sse_data, val, vlen) != 0) {
        return -HA_CONN_ERR_NOMEM;
    }
    if (habuf_append_byte(&c->sse_data, '\n') != 0) {
        return -HA_CONN_ERR_NOMEM;
    }
    return 0;
}

static int sse_line_done(struct ha_conn *c, uint64_t now) {
    int rc;
    unsigned char *line = c->line.p;
    size_t len = c->line.len;
    c->line.len = 0;
    (void)now;
    if (len == 0) return sse_dispatch(c);
    if (line[0] == ':') return 0;
    {
        size_t colon = 0;
        while (colon < len && line[colon] != ':') colon++;
        if (colon == len) {
            /* 只有字段名没有冒号：值为空 */
            if (field_is(line, len, "event")) {
                c->sse_event.len = 0;
            } else if (field_is(line, len, "data")) {
                rc = sse_data_append(c, NULL, 0, now);
                if (rc != 0) return rc;
            }
            return 0;
        }
        {
            const unsigned char *field = line;
            size_t flen = colon;
            const unsigned char *val = line + colon + 1u;
            size_t vlen = len - colon - 1u;
            if (vlen > 0 && val[0] == ' ') { val++; vlen--; }
            if (field_is(field, flen, "event")) {
                rc = buf_set(&c->sse_event, val, vlen);
                if (rc != 0) return rc;
            } else if (field_is(field, flen, "data")) {
                rc = sse_data_append(c, val, vlen, now);
                if (rc != 0) return rc;
            } else if (field_is(field, flen, "id")) {
                size_t i;
                int has_nul = 0;
                for (i = 0; i < vlen; i++) {
                    if (val[i] == 0) { has_nul = 1; break; }
                }
                if (!has_nul) {
                    rc = buf_set(&c->last_event_id, val, vlen);
                    if (rc != 0) return rc;
                }
            } else if (field_is(field, flen, "retry")) {
                size_t i;
                uint64_t v = 0;
                int ok = vlen > 0 && vlen <= 12u;
                for (i = 0; i < vlen && ok; i++) {
                    if (val[i] < '0' || val[i] > '9') { ok = 0; break; }
                    v = v * 10u + (uint64_t)(val[i] - '0');
                }
                if (ok) {
                    (void)ha_conn_emit_event(c, HA_CONN_EV_SSE_RETRY, 0, 0, 0,
                                             v, NULL, 0);
                }
            }
        }
    }
    return 0;
}

int ha_conn_sse_process(struct ha_conn *c, uint64_t now,
                        const unsigned char *data, size_t len) {
    size_t i;
    static const unsigned char bom[3] = {0xEFu, 0xBBu, 0xBFu};
    for (i = 0; i < len; i++) {
        unsigned char b = data[i];
        int rc = 0;
        if (!c->sse_started) {
            if (c->sse_bom_len == 0 && b != bom[0]) {
                c->sse_started = 1;
            } else {
                if (c->sse_bom_len < 3u && b == bom[c->sse_bom_len]) {
                    c->sse_bom[c->sse_bom_len++] = b;
                    if (c->sse_bom_len == 3u) {
                        c->sse_started = 1;
                        c->sse_bom_len = 0;
                    }
                    continue;
                }
                /* BOM 前缀不完整就遇到非 BOM 字节：把已缓存前缀当正文 */
                c->sse_started = 1;
                {
                    unsigned j;
                    for (j = 0; j < c->sse_bom_len; j++) {
                        rc = habuf_append_byte(&c->line, c->sse_bom[j]);
                        if (rc != 0) return -HA_CONN_ERR_NOMEM;
                    }
                    c->sse_bom_len = 0;
                }
            }
        }
        if (c->sse_skip_lf && b == '\n') {
            c->sse_skip_lf = 0;
            continue;
        }
        c->sse_skip_lf = 0;
        if (b == '\n' || b == '\r') {
            rc = sse_line_done(c, now);
            if (rc != 0) return rc;
            if (b == '\r') c->sse_skip_lf = 1;
            continue;
        }
        if (c->line.len >= c->max_message_size) {
            return sse_fail(c, now, HA_CONN_ERR_TOO_LARGE);
        }
        if (habuf_append_byte(&c->line, b) != 0) {
            return -HA_CONN_ERR_NOMEM;
        }
    }
    return 0;
}
