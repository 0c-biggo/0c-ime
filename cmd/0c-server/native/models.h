#ifndef ZC_SERVER_MODELS_H
#define ZC_SERVER_MODELS_H

#include "settings.h"
#include "package.h"
#include "supervisor.h"

typedef struct {
    const char *path, *source, *startup;
    unsigned threads, timeout_ms;
    zc_package *package;
    zc_supervisor *supervisor;
    zc_worker *current;
} zc_host_model;

typedef struct {
    const char *worker, *worker_source;
    char dictionary[65];
    bool bundled_selection;
    zc_host_model selection, punctuation;
    zc_rerank_options rank;
    zc_punctuator punct;
} zc_models;

void zc_models_open(zc_models *m, const char *data, const char *user, const char *executable,
                    const uint8_t digest[32], const zc_settings *settings, zc_options *options);
bool zc_models_info(zc_models *m, zc_ipc_info *out);
void zc_models_close(zc_models *m);
#endif
