#ifndef ZC_API_CONFIG_H
#define ZC_API_CONFIG_H
#include "ipc.h"
char *zc_api_parent(const char *file);
bool zc_api_config(const char *dir, zc_api_status *status);
#endif
