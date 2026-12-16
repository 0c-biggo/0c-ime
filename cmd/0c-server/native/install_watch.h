#ifndef ZC_INSTALL_WATCH_H
#define ZC_INSTALL_WATCH_H
#include "ipc.h"

typedef struct zc_install_watch zc_install_watch;

// 路徑由宿主保留到 close。核對程序由事件迴圈輪詢，交接前須再次確認檔案未變。
zc_install_watch *zc_watch_open(const char *mode, const char *exe, const char *data,
                                uint64_t interval, uint64_t quiet, uint64_t now);
bool zc_watch_step(zc_install_watch *w, zc_ipc_server *server, uint64_t now);
bool zc_watch_verified(const zc_install_watch *w);
void zc_watch_close(zc_install_watch *w);
#endif
