#ifndef HA_CONN_INTERNAL_H
#define HA_CONN_INTERNAL_H

#include "../include/ha_conn.h"

typedef struct ha_buf {
    unsigned char *p;
    size_t len;
    size_t cap;
} ha_buf;

typedef struct ha_pending_event {
    ha_conn_event ev;
    unsigned char *payload;
} ha_pending_event;

struct ha_conn {
    ha_conn_config cfg;
    uint32_t state;
    uint64_t rng;

    ha_buf in;
    ha_buf line;
    ha_buf sse_data;
    ha_buf sse_event;
    ha_buf last_event_id;
    unsigned char sse_bom[3];
    unsigned sse_bom_len;
    unsigned sse_started;
    unsigned sse_skip_lf;

    ha_buf out;
    ha_pending_event *events;
    size_t ev_head;
    size_t ev_len;
    size_t ev_cap;

    char ws_key[32];
    char ws_accept[32];
    ha_buf frag;
    unsigned char frag_opcode;
    unsigned in_frag;
    unsigned close_sent;

    uint64_t hs_deadline_ms;
    uint64_t opened_ms;
    uint64_t last_rx_ms;
    uint64_t next_ping_ms;
    uint64_t pong_deadline_ms;
    uint64_t reconnect_at_ms;
    uint64_t reconnect_delay_ms;
    uint32_t reconnect_attempt;
    unsigned reconnect_wanted;
    unsigned reconnect_armed;
    unsigned reconnect_due;

    size_t max_message_size;
};

int  habuf_reserve(ha_buf *b, size_t need);
int  habuf_append(ha_buf *b, const void *data, size_t len);
int  habuf_append_byte(ha_buf *b, unsigned char c);
int  habuf_append_str(ha_buf *b, const char *s);
void habuf_free(ha_buf *b);
void habuf_consume(ha_buf *b, size_t n);

size_t ha_conn_base64(const unsigned char *src, size_t len, char *dst, size_t cap);
void   ha_conn_sha1(const unsigned char *data, size_t len, unsigned char out[20]);
void   ha_conn_ws_accept(const char *key, char out[29]);
void   ha_conn_random_bytes(struct ha_conn *c, unsigned char *dst, size_t n);

int  ha_conn_emit_event(struct ha_conn *c, uint32_t type, uint32_t sub_type,
                        uint32_t opcode, uint32_t flags, uint64_t value,
                        const void *payload, size_t payload_len);
int  ha_conn_emit_error(struct ha_conn *c, uint32_t code);
int  ha_conn_emit_state(struct ha_conn *c, uint32_t state);
void ha_conn_arm_reconnect(struct ha_conn *c, uint64_t now);
int  ha_conn_protocol_fail(struct ha_conn *c, uint64_t now, uint32_t err);
int  ha_conn_queue_frame(struct ha_conn *c, unsigned char opcode,
                         const void *payload, size_t len, int masked);

int  ha_conn_ws_process(struct ha_conn *c, uint64_t now);
int  ha_conn_sse_process(struct ha_conn *c, uint64_t now,
                         const unsigned char *data, size_t len);

#endif
