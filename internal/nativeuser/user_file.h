#ifndef ZC_USER_FILE_H
#define ZC_USER_FILE_H

#include "personal.h"
#include "save_schedule.h"
#include "writer.h"

// 宿主負責序列化讀寫，目錄須已存在。writer 和 model 須存活到 close。
// 鎖被占用時仍能讀入，存檔回傳 ZC_STORE_IO。載入失敗不給寫入用的 handle。
// 載入時檔案不存在視為空白模型。
typedef struct zc_user_file zc_user_file;
// 離線重播只載入指定個人檔，不建立鎖或可寫入的 handle。
zc_store_status zc_user_read(zc_personal *model, const char *path);
zc_store_status zc_user_open(zc_personal *model, const zc_writer *writer, zc_user_file **out);
// 同一把鎖下另開同目錄的 vocab.json。成功後連結到 model，關檔時解除尚未修改的借用。
// 用 zc_user_save 寫回目前詞庫，沒有詞庫時不建立檔案。
zc_store_status zc_user_open_vocab(zc_personal *model, const zc_writer *writer, zc_user_file **out);
// 例行存檔使用 flush，僅適用 user.json，依個人資料時間每日清理。save 只寫入目前狀態。
zc_store_status zc_user_flush(zc_user_file *file, const zc_lm *lm, zc_prune_stats *stats);
// 宿主在到期、交接或結束時呼叫。沒有變更則不寫，失敗保留未存標記。
zc_store_status zc_user_flush_pending(zc_user_file *file, const zc_lm *lm, zc_save_schedule *schedule, zc_prune_stats *stats);
zc_store_status zc_user_save(zc_user_file *file);
// 僅在使用者要求清除學習且已寫回空白個人資料後，清除舊版 Go 的固定暫存檔。
bool zc_user_remove_legacy_temp(zc_user_file *file);
void zc_user_close(zc_user_file *file);
#endif
