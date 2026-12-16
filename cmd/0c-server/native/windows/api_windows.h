#ifndef ZC_API_WINDOWS_H
#define ZC_API_WINDOWS_H
#include "host.h"
#include "pipes.h"

void zc_windows_api_start(host *h, zc_pipes *p);
void zc_windows_api_stop(host *h);
#endif
