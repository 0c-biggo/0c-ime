#ifndef ZC_UNSEAL_H
#define ZC_UNSEAL_H
#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>
#include <string.h>

enum { ZC_SEAL_MAGIC_SIZE = 8 };
static inline bool zc_is_sealed(const uint8_t *data, size_t size) {
    return size >= ZC_SEAL_MAGIC_SIZE && !memcmp(data,"0cDATA\0\1",ZC_SEAL_MAGIC_SIZE);
}

// 就地解開 0cDATA v1，回傳有效資料的起點並更新長度。呼叫者仍須釋放原始配置。
const uint8_t *zc_unseal(uint8_t *data, size_t *size);
#endif
