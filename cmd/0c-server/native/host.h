#ifndef ZC_HOST_H
#define ZC_HOST_H
#include "models.h"
#include "product.h"
#include "service.h"
#include "settings_file.h"
#ifndef _WIN32
#include "api_unix.h"
#include "install_watch.h"
#include "remind.h"
#endif

#ifndef ZC_BUILD_VERSION
#define ZC_BUILD_VERSION "dev"
#endif

typedef struct {
    const char *socket, *legacy, *data, *user;
    char digest[65];
    char *executable;
    zc_models models;
#ifdef _WIN32
    struct { zc_api_status status; void *process; } api;
#else
    zc_api_process api;
    zc_install_watch *watch;
    bool restart;
#ifdef __linux__
    const char *remind_home;
    zc_reminder reminder;
#endif
#endif
    uint64_t idle_ns, wait_ms;
    const char *watch_mode;
    uint64_t interval, quiet;
    bool check, help;
} host;

bool zc_host_parse(host *h, int argc, char **argv, unsigned cpus);
int zc_host_stdio(int argc, char **argv);
int zc_host_vocab(int argc, char **argv);
int zc_host_check(const host *h);
zc_service *zc_host_open(host *h, uint64_t pid, uint64_t (*now)(void *), bool (*serving)(void *), const char **error);
#endif
