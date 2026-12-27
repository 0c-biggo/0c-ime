#ifndef ZC_CUSTOM_INTERNAL_H
#define ZC_CUSTOM_INTERNAL_H

#include "custom.h"
#include "third_party/yyjson/yyjson.h"

typedef yyjson_val json;
typedef struct {
    const char *word;
    size_t pos;
    zc_syllable *s;
    size_t length;
} match;

enum { ZC_INDEXED, ZC_INVALID_WORD, ZC_DUPLICATE_WORD, ZC_OVER_LIMIT };
struct zc_custom {
    unsigned char *issues; // 各筆未索引的原因，遇到上限後停止
    yyjson_doc *doc;
    json **slots;
    size_t capacity, count;
    match *chinese, *english;
    size_t nc, ne, longest;
    // 字根的自訂詞不需要讀音，沿用片語清單的順序。字串由 doc 持有。
    const char *root_phrases[ZC_CUSTOM_PHRASES];
    size_t root_count;
    zc_range lengths[ZC_CUSTOM_LENGTH+1];
};

bool zc_custom_is_english(const char *s);
size_t zc_custom_han_length(const char *s);
bool zc_custom_parse(const char *s, zc_syllable *out, size_t n);
json *zc_custom_lookup(const zc_custom *v, const char *word);
zc_store_status zc_custom_from_doc(yyjson_doc *doc, zc_custom **out);
#endif
