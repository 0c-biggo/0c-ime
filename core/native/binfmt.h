#ifndef ZC_BINFMT_H
#define ZC_BINFMT_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <string.h>

// core/binfmt 的小端序欄位不保證對齊。count 是元素數，不是位元組數。
typedef struct {
    const uint8_t *data;
    size_t count;
} column;

typedef struct { column *col; size_t width; } zc_field;
bool zc_columns(const uint8_t *data, size_t size, const char magic[8], uint32_t version,
                const zc_field *schema, size_t fields);

static inline uint16_t u16(const uint8_t *p) {
    return (uint16_t)(p[0] | (p[1] << 8));
}

static inline uint32_t u32(const uint8_t *p) {
    return u16(p) | ((uint32_t)u16(p + 2) << 16);
}

static inline float f32(const uint8_t *p) {
    _Static_assert(sizeof(float) == 4, "model requires binary32");
    uint32_t bits = u32(p);
    float value;
    memcpy(&value, &bits, sizeof(bits));
    return value;
}

// IEEE 754 正數依位元排序，排除 0、負數、NaN、無限大和 >1。
static inline bool valid_probability(const uint8_t *p) {
    uint32_t bits = u32(p);
    return bits && bits <= UINT32_C(0x3f800000);
}

#endif
