#ifndef ZC_HOST_RECALL_H
#define ZC_HOST_RECALL_H

#include "codec.h"
#include "data.h"
#include "neural.h"

typedef struct {
    zc_personal *empty;
    zc_decoder *production, *rank, *bench;
} zc_recall;

typedef struct {
    doc *d;
    value *request;
    bool failed;
} zc_capture;

void zc_capture_request(void *host, const zc_seq_request *q);
bool zc_eval_search(zc_recall *r, const zc_data *data, zc_session *session, field *obj,
                    doc *d, value *reply);
value *zc_eval_segment(doc *d, value *segments, zc_segment g);
bool zc_eval_diagnose(zc_recall *r, field *obj, const zc_reading_row *rows, size_t n,
                      doc *d, value *reply);
void zc_recall_free(zc_recall *r);
#endif
