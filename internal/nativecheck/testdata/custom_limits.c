// 固定 vocab.json 的容量與遞補規則，不依賴 Go 參考實作。
#include "custom.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static zc_custom_result edit(const zc_custom *v, zc_custom_op op, const char *word, zc_custom **next) {
    zc_custom_item item = {.word = word};
    zc_custom_request req = {.op = op, .items = &item, .count = 1, .source = "manual"};
    return zc_custom_edit(v, &req, next);
}

int main(void) {
    // 前 10,000 筆含一個中文詞。第 10,001 筆在刪除前不能用於混打，但存檔不能丟掉。
    size_t cap = 256 + 10000 * 32;
    char *json = malloc(cap);
    assert(json);
    size_t used = snprintf(json, cap, "{\"format\":1,\"words\":[{\"word\":\"你\",\"readings\":[\"ㄋㄧˇ\"]}");
    for (int i = 1; i <= 10000; i++) {
        int n = snprintf(json + used, cap - used, ",{\"word\":\"name%d\"}", i);
        assert(n > 0 && (size_t)n < cap - used);
        used += (size_t)n;
    }
    assert(used + 2 < cap);
    memcpy(json + used, "]}", 3);
    zc_custom *v = NULL, *next = NULL;
    assert(zc_custom_load(json, used + 2, &v) == ZC_STORE_OK);
    free(json);
    assert(zc_custom_count(v) == 10000 && zc_custom_stored(v) == 10001);
    assert(zc_custom_english(v, "name9999", false));
    assert(!zc_custom_english(v, "name10000", false));
    zc_custom_result r = edit(v, ZC_CUSTOM_ADD, "extra", &next);
    assert(r.error && !strcmp(r.error, "over_limit") && r.limit == 10000 && !next);

    char *saved = NULL;
    size_t size;
    assert(zc_custom_save(v, &saved, &size) == ZC_STORE_OK);
    zc_custom_free(v);
    assert(zc_custom_load(saved, size, &v) == ZC_STORE_OK);
    free(saved);
    assert(edit(v, ZC_CUSTOM_REMOVE, "name1", &next).changed);
    zc_custom_free(v);
    v = next;
    assert(zc_custom_count(v) == 10000 && zc_custom_stored(v) == 10000);
    assert(zc_custom_english(v, "name10000", false));
    r = edit(v, ZC_CUSTOM_ADD, "extra", &next);
    assert(r.error && !strcmp(r.error, "limit_words") && !r.left && r.attempted == 1 && !next);

    assert(edit(v, ZC_CUSTOM_REMOVE, "name2", &next).changed);
    zc_custom_free(v);
    v = next;
    assert(zc_custom_stored(v) == 9999);
    assert(edit(v, ZC_CUSTOM_ADD, "extra", &next).changed);
    zc_custom_free(v);
    assert(zc_custom_count(next) == 10000 && zc_custom_english(next, "extra", false));
    zc_custom_free(next);
    return 0;
}
