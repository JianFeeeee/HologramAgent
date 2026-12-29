/*
 * test_ha_conn.c — 客户端连接核：WebSocket / SSE 行为回归
 */
#include "../src/ha_conn_internal.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int fails = 0;
static int checks = 0;
#define CHECK(x) do { checks++; if (!(x)) { \
    fprintf(stderr, "FAIL %s:%d: %s\n", __FILE__, __LINE__, #x); fails++; } } while (0)

typedef struct {
    ha_conn_event evs[64];
    unsigned char payloads[64][512];
    size_t lens[64];
    size_t n;
} collected;

static void drain_events(void *c, collected *out) {
    for (;;) {
        ha_conn_event ev;
        unsigned char buf[512];
        size_t len = 0;
        int rc = ha_conn_next_event(c, &ev, buf, sizeof(buf), &len);
        if (rc != HA_CONN_POLL_EVENT) break;
        if (out->n < 64u) {
            out->evs[out->n] = ev;
            out->lens[out->n] = len;
            if (len > 0 && len <= sizeof(out->payloads[0])) {
                memcpy(out->payloads[out->n], buf, len);
            }
            out->n++;
        }
    }
}

static int count_events(const collected *co, uint32_t type) {
    size_t i;
    int n = 0;
    for (i = 0; i < co->n; i++) if (co->evs[i].type == type) n++;
    return n;
}

static long find_event_index(const collected *co, uint32_t type) {
    size_t i;
    for (i = 0; i < co->n; i++) if (co->evs[i].type == type) return (long)i;
    return -1;
}

static const ha_conn_event *find_event(const collected *co, uint32_t type) {
    long idx = find_event_index(co, type);
    return idx < 0 ? NULL : &co->evs[idx];
}

static void fill_cfg(ha_conn_config *cfg, uint32_t mode) {
    int i;
    ha_conn_config_init(cfg, mode);
    cfg->reconnect_enabled = 1;
    for (i = 0; i < 16; i++) cfg->random_seed[i] = (uint8_t)(i + 1);
}

static void test_config_and_args(void) {
    ha_conn_config cfg;
    void *c;
    fill_cfg(&cfg, 99);
    CHECK(ha_conn_create(&cfg) == NULL);
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    c = ha_conn_create(NULL);
    CHECK(c == NULL);
    c = ha_conn_create(&cfg);
    CHECK(c != NULL);
    CHECK(ha_conn_mode(c) == HA_CONN_MODE_WS);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_IDLE);
    CHECK(ha_conn_tick(NULL, 0) < 0);
    CHECK(ha_conn_feed(c, 0, NULL, 0) == 0);
    ha_conn_destroy(c);
}

static void extract_header_value(const unsigned char *req, size_t len,
                                 const char *name, char *dst, size_t cap) {
    size_t nl = strlen(name);
    size_t i;
    dst[0] = '\0';
    for (i = 0; i + nl + 2 <= len; i++) {
        if (memcmp(req + i, name, nl) == 0 &&
            req[i + nl] == ':' && req[i + nl + 1] == ' ') {
            size_t j = i + nl + 2;
            size_t o = 0;
            while (j < len && req[j] != '\r' && o + 1 < cap) dst[o++] = (char)req[j++];
            dst[o] = '\0';
            return;
        }
    }
}

static void build_ws_accept(const char *key, char out[29]) {
    ha_conn_ws_accept(key, out);
}

static void test_ws_open_and_frames(void) {
    ha_conn_config cfg;
    void *c;
    unsigned char req[1024];
    size_t n;
    char key[64], accept[64], resp[512];
    collected co;
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    cfg.ping_interval_ms = 0;
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_ws_begin_client(c, 1000, "example.com:443", "/ws?token=t", "Authorization: Bearer x\r\n") == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_HANDSHAKING);
    CHECK(ha_conn_ws_send_text(c, "x", 1) < 0);
    CHECK(ha_conn_out_size(c) > 0);
    n = ha_conn_out_read(c, req, sizeof(req));
    CHECK(n > 80 && n < sizeof(req));
    req[n] = 0;
    CHECK(strstr((char *)req, "GET /ws?token=t HTTP/1.1\r\n") != NULL);
    CHECK(strstr((char *)req, "Host: example.com:443\r\n") != NULL);
    CHECK(strstr((char *)req, "Upgrade: websocket\r\n") != NULL);
    CHECK(strstr((char *)req, "Sec-WebSocket-Version: 13\r\n") != NULL);
    CHECK(strstr((char *)req, "Authorization: Bearer x\r\n") != NULL);
    extract_header_value(req, n, "Sec-WebSocket-Key", key, sizeof(key));
    CHECK(strlen(key) == 24);
    build_ws_accept(key, accept);
    snprintf(resp, sizeof(resp),
             "HTTP/1.1 101 Switching Protocols\r\n"
             "Upgrade: websocket\r\nConnection: Upgrade\r\n"
             "Sec-WebSocket-Accept: %s\r\n\r\n", accept);
    /* 拆分喂入握手响应 */
    CHECK(ha_conn_feed(c, 1100, resp, 20) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_HANDSHAKING);
    CHECK(ha_conn_feed(c, 1200, resp + 20, strlen(resp) - 20) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_OPEN);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_OPEN) == 1);

    /* 发送文本：校验客户端掩码帧 */
    CHECK(ha_conn_ws_send_text(c, "hello", 5) == 0);
    n = ha_conn_out_read(c, req, sizeof(req));
    CHECK(n == 11);
    CHECK(req[0] == 0x81 && req[1] == (0x80 | 5));
    {
        unsigned char mask[4];
        unsigned char plain[5];
        int i;
        memcpy(mask, req + 2, 4);
        for (i = 0; i < 5; i++) plain[i] = (unsigned char)(req[6 + i] ^ mask[i & 3]);
        CHECK(memcmp(plain, "hello", 5) == 0);
    }

    /* 服务端发文本 + ping：应回 pong 并产生事件 */
    {
        unsigned char pingframe[7] = {0x89, 0x05, 'p', 'i', 'n', 'g', '?'};
        CHECK(ha_conn_feed(c, 1300, pingframe, sizeof(pingframe)) == 0);
        n = ha_conn_out_read(c, req, sizeof(req));
        CHECK(n == 11 && req[0] == 0x8A && req[1] == (0x80 | 5));
        memset(&co, 0, sizeof(co));
        drain_events(c, &co);
        CHECK(count_events(&co, HA_CONN_EV_PING) == 1);
        CHECK(find_event(&co, HA_CONN_EV_PING)->payload_len == 5);
    }
    drain_events(c, &co);
    /* 分片文本 */
    {
        unsigned char frag1[5] = {0x01, 0x03, 'a', 'b', 'c'};
        unsigned char frag2[4] = {0x80, 0x02, 'd', 'e'};
        memset(&co, 0, sizeof(co));
        CHECK(ha_conn_feed(c, 1400, frag1, sizeof(frag1)) == 0);
        CHECK(count_events(&co, HA_CONN_EV_TEXT) == 0);
        CHECK(ha_conn_feed(c, 1410, frag2, sizeof(frag2)) == 0);
        drain_events(c, &co);
        {
            long ti = find_event_index(&co, HA_CONN_EV_TEXT);
            CHECK(ti >= 0);
            if (ti >= 0) {
                CHECK(co.evs[ti].payload_len == 5);
                CHECK(memcmp(co.payloads[ti], "abcde", 5) == 0);
            }
        }
    }
    /* 对端 close：回显 close 并进入重连 */
    {
        unsigned char closeframe[2] = {0x88, 0x00};
        memset(&co, 0, sizeof(co));
        CHECK(ha_conn_feed(c, 1500, closeframe, sizeof(closeframe)) == 0);
        CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
        n = ha_conn_out_read(c, req, sizeof(req));
        CHECK(n == 6 && req[0] == 0x88 && req[1] == 0x80);
        drain_events(c, &co);
        CHECK(count_events(&co, HA_CONN_EV_CLOSE) == 1);
        CHECK(count_events(&co, HA_CONN_EV_STATE) >= 1);
        /* 到期产生 RECONNECT_DUE */
        memset(&co, 0, sizeof(co));
        CHECK(ha_conn_tick(c, 1500 + cfg.reconnect_base_ms + 1) == 0);
        drain_events(c, &co);
        CHECK(count_events(&co, HA_CONN_EV_RECONNECT_DUE) == 1);
        /* 再次 begin 可重连 */
        CHECK(ha_conn_ws_begin_client(c, 2600, "example.com:443", "/ws", NULL) == 0);
        CHECK(ha_conn_state(c) == HA_CONN_STATE_HANDSHAKING);
    }
    ha_conn_destroy(c);
}

static void test_ws_errors(void) {
    ha_conn_config cfg;
    void *c;
    unsigned char req[1024];
    size_t n;
    char key[64], accept[64], resp[512];
    collected co;
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_ws_begin_client(c, 0, "bad\r\nHost: x", "/ws", NULL) < 0);
    CHECK(ha_conn_ws_begin_client(c, 0, "h", "/w s", NULL) == 0);
    n = ha_conn_out_read(c, req, sizeof(req));
    CHECK(n > 0);
    extract_header_value(req, n, "Sec-WebSocket-Key", key, sizeof(key));
    build_ws_accept(key, accept);
    snprintf(resp, sizeof(resp), "HTTP/1.1 200 OK\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept);
    CHECK(ha_conn_feed(c, 100, resp, strlen(resp)) < 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_ERROR) == 1);
    CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_BAD_HANDSHAKE);
    ha_conn_destroy(c);

    /* 握手超时 */
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_ws_begin_client(c, 0, "h", "/ws", NULL) == 0);
    CHECK(ha_conn_next_deadline(c, 0) > 0);
    CHECK(ha_conn_tick(c, 20000) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_ERROR) == 1);
    CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_HANDSHAKE_TIMEOUT);
    ha_conn_destroy(c);
}

static void open_ws(void *c, uint64_t now) {
    unsigned char req[1024];
    size_t n;
    char key[64], accept[64], resp[512];
    ha_conn_config cfg;
    ha_conn_config_init(&cfg, HA_CONN_MODE_WS);
    (void)cfg;
    (void)ha_conn_ws_begin_client(c, now, "h", "/ws", NULL);
    n = ha_conn_out_read(c, req, sizeof(req));
    extract_header_value(req, n, "Sec-WebSocket-Key", key, sizeof(key));
    build_ws_accept(key, accept);
    snprintf(resp, sizeof(resp), "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept);
    (void)ha_conn_feed(c, now + 10, resp, strlen(resp));
}

static void test_ws_protocol_errors_and_ping(void) {
    ha_conn_config cfg;
    void *c;
    collected co;
    unsigned char req[1024];
    size_t n;
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    cfg.ping_interval_ms = 1000;
    cfg.pong_timeout_ms = 500;
    c = ha_conn_create(&cfg);
    open_ws(c, 0);
    /* 非法 RSV 位 */
    {
        unsigned char bad[2] = {0xC1, 0x00};
        CHECK(ha_conn_feed(c, 20, bad, sizeof(bad)) < 0);
        CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
        memset(&co, 0, sizeof(co)); drain_events(c, &co);
        CHECK(count_events(&co, HA_CONN_EV_ERROR) == 1);
    }
    ha_conn_destroy(c);

    c = ha_conn_create(&cfg);
    open_ws(c, 0);
    /* ping 定时器：到点发 ping，之后 pong 超时断连 */
    CHECK(ha_conn_tick(c, 1100) == 0);
    n = ha_conn_out_read(c, req, sizeof(req));
    CHECK(n == 6 && req[0] == 0x89 && req[1] == 0x80);
    CHECK(ha_conn_tick(c, 1700) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    memset(&co, 0, sizeof(co)); drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_ERROR) == 1);
    CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_PONG_TIMEOUT);
    ha_conn_destroy(c);
}

static void test_sse(void) {
    ha_conn_config cfg;
    void *c;
    collected co;
    char id[64];
    fill_cfg(&cfg, HA_CONN_MODE_SSE);
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_mode(c) == HA_CONN_MODE_SSE);
    CHECK(ha_conn_feed(c, 0, "x", 1) < 0);
    CHECK(ha_conn_sse_begin(c, 0) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_OPEN);
    memset(&co, 0, sizeof(co)); drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_OPEN) == 1);

    /* BOM + 注释 + 多行 data + event + id，chunk 跨行边界 */
    {
        const char *s = "\xEF\xBB\xBF: comment\r\nid: 7\r\nevent: custom\r\ndata: line1\ndata:line2\r\n\r\n";
        unsigned char bytes[512];
        size_t len = 0;
        const char *p = s;
        while (*p) {
            if (p[0] == '\\' && p[1] == 'x') {
                unsigned v = 0;
                sscanf(p + 2, "%2x", &v);
                bytes[len++] = (unsigned char)v;
                p += 4;
            } else {
                bytes[len++] = (unsigned char)*p++;
            }
        }
        /* 逐字节喂入 */
        {
            size_t i;
            for (i = 0; i < len; i++) CHECK(ha_conn_feed(c, 10 + (uint64_t)i, bytes + i, 1) == 0);
        }
    }
    memset(&co, 0, sizeof(co)); drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_SSE) == 1);
    {
        long si = find_event_index(&co, HA_CONN_EV_SSE);
        CHECK(si >= 0);
        if (si >= 0) {
            size_t i = 0;
            const unsigned char *pl = co.payloads[si];
            CHECK(co.evs[si].payload_len == 1 + 1 + 6 + 1 + 11 + 1);
            CHECK(strcmp((const char *)pl, "7") == 0);
            i = strlen("7") + 1;
            CHECK(strcmp((const char *)(pl + i), "custom") == 0);
            i += strlen("custom") + 1;
            CHECK(strcmp((const char *)(pl + i), "line1\nline2") == 0);
        }
    }
    CHECK(ha_conn_last_event_id(c, id, sizeof(id)) == 1);
    CHECK(strcmp(id, "7") == 0);

    /* retry 与 Last-Event-ID 保留 */
    {
        const char *s = "retry: 1500\r\nretry: abc\r\n\r\n";
        CHECK(ha_conn_feed(c, 100, s, strlen(s)) == 0);
        memset(&co, 0, sizeof(co)); drain_events(c, &co);
        CHECK(count_events(&co, HA_CONN_EV_SSE_RETRY) == 1);
        CHECK(find_event(&co, HA_CONN_EV_SSE_RETRY)->value == 1500);
    }
    CHECK(ha_conn_mark_closed(c, 200, 999) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    CHECK(ha_conn_sse_begin(c, 300) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_OPEN);
    CHECK(ha_conn_feed(c, 400, "data: next\n\n", 12) == 0);
    memset(&co, 0, sizeof(co)); drain_events(c, &co);
    {
        long si = find_event_index(&co, HA_CONN_EV_SSE);
        CHECK(si >= 0);
        if (si >= 0) CHECK(strcmp((const char *)co.payloads[si], "7") == 0);
    }
    /* SSE 超长行触发错误 */
    ha_conn_destroy(c);
}

static void test_ws_fragment_and_pong_equal(void) {
    ha_conn_config cfg;
    void *c;
    collected co;
    unsigned char req[1024];
    size_t n;
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    cfg.ping_interval_ms = 1000;
    cfg.pong_timeout_ms = 1000;
    c = ha_conn_create(&cfg);
    open_ws(c, 0);
    {
        unsigned char f1[3] = {0x01, 0x01, 'a'};
        unsigned char f2[3] = {0x81, 0x01, 'b'};
        CHECK(ha_conn_feed(c, 20, f1, sizeof(f1)) == 0);
        CHECK(ha_conn_feed(c, 21, f2, sizeof(f2)) < 0);
        CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
        memset(&co, 0, sizeof(co));
        drain_events(c, &co);
        CHECK(find_event(&co, HA_CONN_EV_ERROR) != NULL);
        if (find_event(&co, HA_CONN_EV_ERROR) != NULL) {
            CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_BAD_FRAME);
        }
    }
    ha_conn_destroy(c);

    c = ha_conn_create(&cfg);
    open_ws(c, 0);
    CHECK(ha_conn_tick(c, 1100) == 0);
    n = ha_conn_out_read(c, req, sizeof(req));
    CHECK(n == 6 && req[0] == 0x89);
    CHECK(ha_conn_tick(c, 2100) == 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(find_event(&co, HA_CONN_EV_ERROR) != NULL);
    if (find_event(&co, HA_CONN_EV_ERROR) != NULL) {
        CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_PONG_TIMEOUT);
    }
    ha_conn_destroy(c);
}

static void test_event_queue_compaction(void) {
    ha_conn_config cfg;
    void *c;
    struct ha_conn *cc;
    ha_conn_event ev;
    size_t plen;
    int i;
    fill_cfg(&cfg, HA_CONN_MODE_WS);
    c = ha_conn_create(&cfg);
    CHECK(c != NULL);
    if (c == NULL) return;
    cc = (struct ha_conn *)c;
    for (i = 0; i < 32; i++) {
        CHECK(ha_conn_emit_error(cc, (uint32_t)i) == 0);
    }
    for (i = 0; i < 15; i++) {
        CHECK(ha_conn_next_event(c, &ev, NULL, 0, &plen) == HA_CONN_POLL_EVENT);
        CHECK(ev.type == HA_CONN_EV_ERROR);
        CHECK(ev.value == (uint64_t)i);
    }
    for (i = 32; i < 56; i++) {
        CHECK(ha_conn_emit_error(cc, (uint32_t)i) == 0);
    }
    for (i = 15; i < 56; i++) {
        CHECK(ha_conn_next_event(c, &ev, NULL, 0, &plen) == HA_CONN_POLL_EVENT);
        CHECK(ev.type == HA_CONN_EV_ERROR);
        CHECK(ev.value == (uint64_t)i);
    }
    CHECK(ha_conn_next_event(c, &ev, NULL, 0, &plen) == HA_CONN_POLL_NONE);
    ha_conn_destroy(c);
}

static void test_sse_empty_data(void) {
    ha_conn_config cfg;
    void *c;
    collected co;
    long si;
    fill_cfg(&cfg, HA_CONN_MODE_SSE);
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_sse_begin(c, 0) == 0);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(ha_conn_feed(c, 10, "data:\n\n", 7) == 0);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_SSE) == 1);
    si = find_event_index(&co, HA_CONN_EV_SSE);
    CHECK(si >= 0);
    if (si >= 0) {
        const unsigned char *pl = co.payloads[si];
        CHECK(co.evs[si].payload_len == 10);
        CHECK(pl[0] == 0);
        CHECK(strcmp((const char *)(pl + 1), "message") == 0);
        CHECK(pl[8] == 0);
        CHECK(pl[9] == 0);
    }
    CHECK(ha_conn_feed(c, 20, "data:\ndata: x\n\n", 15) == 0);
    memset(&co, 0, sizeof(co));
    drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_SSE) == 1);
    si = find_event_index(&co, HA_CONN_EV_SSE);
    CHECK(si >= 0);
    if (si >= 0) {
        const unsigned char *pl = co.payloads[si];
        CHECK(co.evs[si].payload_len == 12);
        CHECK(pl[9] == '\n');
        CHECK(pl[10] == 'x');
        CHECK(pl[11] == 0);
    }
    ha_conn_destroy(c);
}

static void test_sse_errors_and_limits(void) {
    ha_conn_config cfg;
    void *c;
    collected co;
    char *big;
    fill_cfg(&cfg, HA_CONN_MODE_SSE);
    cfg.max_message_size = 16;
    c = ha_conn_create(&cfg);
    CHECK(ha_conn_sse_begin(c, 0) == 0);
    big = (char *)malloc(64);
    memset(big, 'a', 63);
    big[63] = 0;
    CHECK(ha_conn_feed(c, 10, big, 63) < 0);
    CHECK(ha_conn_state(c) == HA_CONN_STATE_RECONNECTING);
    memset(&co, 0, sizeof(co)); drain_events(c, &co);
    CHECK(count_events(&co, HA_CONN_EV_ERROR) == 1);
    CHECK(find_event(&co, HA_CONN_EV_ERROR)->value == HA_CONN_ERR_TOO_LARGE);
    free(big);
    ha_conn_destroy(c);
}

int main(void) {
    test_config_and_args();
    test_ws_open_and_frames();
    test_ws_errors();
    test_ws_protocol_errors_and_ping();
    test_ws_fragment_and_pong_equal();
    test_event_queue_compaction();
    test_sse();
    test_sse_empty_data();
    test_sse_errors_and_limits();
    printf("ha_conn_test: %d checks, %d failures\n", checks, fails);
    return fails ? 1 : 0;
}
