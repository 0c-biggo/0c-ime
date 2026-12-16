#ifndef ZC_IPC_VOCAB_H
#define ZC_IPC_VOCAB_H

#include "codec.h"

const char *zc_vocab_format(doc *d, const char *format, ...);
char *zc_vocab_trim(doc *d, const char *raw, bool join, size_t *count);
const char *zc_vocab_problem(doc *d, field *word, field *readings, size_t index, size_t merged);
bool zc_vocab_entry(doc *d, value *o, field *item, bool phrase);
bool zc_vocab_command(doc *d, value *o, zc_engine *engine, const char *op, field *req, zc_ipc_edit *changed);
bool zc_vocab_error(doc *d, value *o, zc_custom_result r, const char *text, const char *msg);
bool zc_vocab_apply(doc *d, value *o, zc_engine *engine, field *req, zc_custom_request q, zc_ipc_edit *changed);
bool zc_vocab_learning(doc *d, value *o, zc_engine *engine, const char *op, field *req, zc_ipc_edit *changed);
bool zc_vocab_query(doc *d, value *o, zc_engine *engine, bool rank, field *req);
#endif
