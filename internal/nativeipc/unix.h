#ifndef ZC_IPC_UNIX_H
#define ZC_IPC_UNIX_H

#include "service.h"

// 路徑由宿主提供，父目錄須已存在。新舊端點共用一個事件迴圈。
typedef struct zc_unix zc_unix;
bool zc_unix_serving(const char *path);
zc_unix *zc_unix_open(zc_service *service, const char *path, const char *legacy);
// 新舊端點開始接收外部連線前接上 0c-update 的本機 API。成功後 fd 由事件迴圈持有。
bool zc_unix_attach_api(zc_unix *u, int fd, zc_api_status *status);
typedef enum { ZC_UNIX_RUNNING, ZC_UNIX_DRAINED, ZC_UNIX_LOST, ZC_UNIX_ERROR } zc_unix_state;
// 每輪處理就緒連線與存檔。交接寫入失敗時繼續服務，端點遺失或 I/O 失敗時先嘗試最後存檔。
// 宿主在 RUNNING 以外的狀態關閉端點，釋放服務前可依 saved 再重試存檔。
zc_unix_state zc_unix_step(zc_unix *u, int timeout_ms, int64_t unix_seconds, zc_store_status *saved);
// 僅在沒有其他交接、組字或待送回覆時嘗試系統安裝交接，失敗沿用目前服務。
bool zc_unix_handover(zc_unix *u, int64_t unix_seconds);
void zc_unix_close(zc_unix *u);
#endif
