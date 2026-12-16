#include "binfmt.h"

static uint32_t crc32_ieee(const uint8_t *p, size_t n) {
    uint32_t table[256];
    for (unsigned i = 0; i < 256; ++i) {
        uint32_t v = i;
        for (int j = 0; j < 8; ++j)
            v = (v >> 1) ^ ((v & 1) ? UINT32_C(0xedb88320) : 0);
        table[i] = v;
    }
    uint32_t crc = UINT32_MAX;
    for (size_t i = 0; i < n; ++i)
        crc = (crc >> 8) ^ table[(crc ^ p[i]) & 255];
    return ~crc;
}

bool zc_columns(const uint8_t *p, size_t n, const char magic[8], uint32_t version,
                const zc_field *schema, size_t fields) {
    if (!p || n < 16 || memcmp(p, magic, 8) || u32(p + 8) != version) return false;
    if (crc32_ieee(p, n - 4) != u32(p + n - 4)) return false;
    p += 12;
    n -= 16;
    for (size_t i = 0; i < fields; ++i) {
        if (!schema[i].width || n < 4) return false;
        size_t count = u32(p);
        n -= 4;
        p += 4;
        if (count > n / schema[i].width) return false;
        *schema[i].col = (column){p, count};
        p += count * schema[i].width;
        n -= count * schema[i].width;
    }
    return n == 0;
}
