#ifndef ZC_NEURAL_PACKAGE_H
#define ZC_NEURAL_PACKAGE_H

#include "worker.h"

typedef struct zc_package zc_package;

// 選字傳入使用中字典的 manifest.json 路徑，補標點傳 NULL。失敗時不啟動程序。
// 讀取及雜湊整個模型資料段，在輸入執行緒以外執行。
zc_package *zc_package_open(const char *dir, const char *dictionary_manifest);
// 常駐服務使用已載入資料包的 SHA-256，避免載入模型時重新讀到已被更換的字典。
zc_package *zc_package_open_digest(const char *dir, const uint8_t dictionary[32]);
void zc_package_free(zc_package *p);

// 常駐程序先驗證 manifest 和字表，模型資料段由 zc_launch 在背景驗證。
zc_package *zc_package_prepare(const char *dir, const uint8_t dictionary[32]);
bool zc_package_verify(zc_worker_config *cfg);

// 回傳值借用套件的模型路徑與字表，最後一個使用者結束後才釋放套件。
// score 和 host 由宿主依同步或背景啟動方式填入。類型不符回傳 NULL。
zc_worker_config zc_package_worker(const zc_package *p, const char *exe, unsigned threads);
const zc_rerank_options *zc_package_select(const zc_package *p);
const zc_punctuator *zc_package_punct(const zc_package *p);
#endif
