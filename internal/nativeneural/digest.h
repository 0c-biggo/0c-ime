#ifndef ZC_DIGEST_H
#define ZC_DIGEST_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>

// 對照資料包使用的 SHA-256，檔案從目前位置開始，精確讀完 size 個位元組。
void zc_sha256(const void *data, size_t size, uint8_t out[32]);
bool zc_sha256_file(FILE *f, uint64_t size, uint8_t out[32]);
#endif
