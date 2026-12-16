#ifndef ZC_UNSEAL_H
#define ZC_UNSEAL_H
#include <stddef.h>
#include <stdint.h>

// 就地解開 0cDATA v1，回傳有效資料的起點並更新長度。呼叫者仍須釋放原始配置。
const uint8_t *zc_unseal(uint8_t *data, size_t *size);
#endif
