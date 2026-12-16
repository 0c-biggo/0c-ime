#ifndef ZC_API_UNIX_H
#define ZC_API_UNIX_H
#include "unix.h"
#include <sys/types.h>

typedef struct {
    pid_t pid;
    zc_api_status status;
} zc_api_process;

void zc_api_start(zc_api_process *p, zc_unix *u, const char *user, const char *executable, const char *version);
void zc_api_reap(zc_api_process *p);
void zc_api_stop(zc_api_process *p);
#endif
