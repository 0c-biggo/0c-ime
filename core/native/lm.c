#include "lm.h"
#include "lm_prob.h"
#include "binfmt.h"
#include "custom.h"

#include <math.h>
#include <stdlib.h>

struct zc_lm {
    column words, off, uni, left, right, q;
    bool packed;
    uint32_t crc;   // 檔尾 CRC32，詞庫檔 v2 用它確認配對
    double floor[ZC_CUSTOM_LENGTH+1];
};

static uint32_t right_at(const zc_lm *l, size_t i) {
    if (l->packed) {
        // v3 每四筆九個位元組。最後一筆仍只讀三個位元組，不越過欄尾。
        const uint8_t *p = l->right.data + (2*i + i/4);
        uint32_t bits = u16(p) | ((uint32_t)p[2] << 16);
        return (bits >> (2*(i%4))) & 0x3ffffu;
    }
    const uint8_t *p = l->right.data + 3*i;
    return u16(p) | ((uint32_t)p[2] << 16);
}

static int compare(const zc_lm *l, size_t i, const char *w, size_t bytes) {
    size_t off = u32(l->off.data + 4*i);
    size_t len = u32(l->off.data + 4*(i+1)) - off;
    int cmp = memcmp(l->words.data + off, w, len < bytes ? len : bytes);
    if (cmp) return cmp;
    return (len > bytes) - (len < bytes);
}

static bool validate(const zc_lm *l) {
    size_t n = l->uni.count;
    uint64_t count = l->q.count;
    uint64_t bytes = l->packed ? (18*count+7)/8 : 3*count;
    if (n >= (1u << 24) || (l->packed && n > (1u << 18)) || l->off.count != n+1 || l->left.count != n+1 ||
        l->right.count != bytes ||
        (l->packed && count%4 && (l->right.data[bytes-1] >> (2*(count%4)))) ||
        u32(l->left.data) || u32(l->off.data) ||
        u32(l->left.data + 4*n) != l->q.count ||
        u32(l->off.data + 4*n) != l->words.count) return false;

    size_t start = 0, off = 0;
    for (size_t i = 0; i < n; ++i) {
        size_t end = u32(l->left.data + 4*(i+1));
        size_t next = u32(l->off.data + 4*(i+1));
        if (next < off || next > l->words.count || end < start || end > l->q.count ||
            !valid_probability(l->uni.data + 4*i)) return false;
        if (i && compare(l, i-1, (const char *)l->words.data + off, next-off) >= 0) return false;
        uint32_t last = 0;
        for (size_t j = start; j < end; ++j) {
            uint32_t id = right_at(l, j);
            if (id >= n || (j != start && id <= last)) return false;
            last = id;
        }
        start = end;
        off = next;
    }
    return true;
}

// core/lm.UniQuantileByLen。正的 binary32 的位元順序就是數值順序，
// 逐位元組找第 90 百分位，免排序整包詞頻。建表期間每個詞只另存一個字數。
static bool word_floors(zc_lm *l) {
    enum { N=ZC_CUSTOM_LENGTH+1 };
    size_t n=l->uni.count;
    uint8_t *lengths=malloc(n ? n : 1);
    if (!lengths) return false;
    uint32_t count[N]={0}, rank[N]={0}, bits[N]={0};
    for (size_t i=0; i<n; ++i) {
        size_t a=u32(l->off.data+4*i), b=u32(l->off.data+4*(i+1)), len=0;
        // 數字搭配的條件不是詞，排除於自訂詞的字數分位。
        if (b-a>=2 && !memcmp(l->words.data+a,"<#",2)) { lengths[i]=0; continue; }
        for (; a<b && len<N; ++a) len+=(l->words.data[a]&0xc0)!=0x80;
        lengths[i]=len<N ? (uint8_t)len : 0;
        ++count[lengths[i]];
    }
    for (size_t k=1; k<N; ++k) if (count[k]) rank[k]=(count[k]-1)*9/10;
    uint32_t mask=0;
    for (int shift=24; shift>=0; shift-=8) {
        uint32_t buckets[N][256]={0};
        for (size_t i=0; i<n; ++i) {
            unsigned k=lengths[i];
            uint32_t x=u32(l->uni.data+4*i);
            if (k && (x&mask)==bits[k]) ++buckets[k][(x>>shift)&255];
        }
        for (size_t k=1; k<N; ++k) {
            if (!count[k]) continue;
            for (uint32_t b=0; b<256; ++b) {
                if (rank[k]<buckets[k][b]) { bits[k]|=b<<shift; break; }
                rank[k]-=buckets[k][b];
            }
        }
        mask|=UINT32_C(255)<<shift;
    }
    free(lengths);
    l->floor[0]=1e-6;
    for (size_t k=1; k<N; ++k) {
        float p;
        memcpy(&p,bits+k,sizeof p);
        l->floor[k]=p>1e-8 ? p : l->floor[k-1];
    }
    return true;
}

double zc_lm_custom_floor(const zc_lm *l, size_t length) {
    if (!l->uni.count) return 1e-6;
    return l->floor[length>ZC_CUSTOM_LENGTH ? ZC_CUSTOM_LENGTH : length];
}

const zc_lm *zc_lm_empty(void) {
    static const zc_lm empty={0};
    return &empty;
}

zc_lm *zc_lm_open(const void *data, size_t size) {
    zc_lm *l = calloc(1, sizeof(*l));
    if (!l) return NULL;
    const zc_field fields[] = {
        {&l->words, 1}, {&l->off, 4}, {&l->uni, 4},
        {&l->left, 4}, {&l->right, 1}, {&l->q, 1}
    };
    l->packed = data && size >= 12 && u32((const uint8_t *)data+8) == 3;
    if (!zc_columns(data, size, "ZUINLM\0", l->packed ? 3 : 2, fields, sizeof(fields)/sizeof(*fields)) ||
        !validate(l) || !word_floors(l)) {
        free(l);
        return NULL;
    }
    l->crc = u32((const uint8_t *)data + size - 4);
    return l;
}

void zc_lm_close(zc_lm *l) { free(l); }
size_t zc_lm_words(const zc_lm *l) { return l->uni.count; }
size_t zc_lm_bigrams(const zc_lm *l) { return l->q.count; }
uint32_t zc_lm_crc(const zc_lm *l) { return l->crc; }

uint32_t zc_lm_find(const zc_lm *l, const char *word, size_t bytes) {
    if (!word) return ZC_UNSEEN_ID;
    size_t lo = 0, hi = l->uni.count;
    while (lo < hi) {
        size_t mid = lo + (hi - lo)/2;
        int cmp = compare(l, mid, word, bytes);
        if (!cmp) return (uint32_t)mid;
        if (cmp < 0) lo = mid+1;
        else hi = mid;
    }
    return ZC_UNSEEN_ID;
}

uint32_t zc_lm_entry_id(const zc_lm *l, zc_entry e) {
    if (e.lm_hint && e.surface == e.hint_surface && e.bytes == e.hint_bytes && e.lm_hint - 1 < l->uni.count)
        return e.lm_hint - 1;
    return zc_lm_find(l, e.surface, e.bytes);
}

double zc_lm_uni(const zc_lm *l, uint32_t id) {
    return id < l->uni.count ? f32(l->uni.data + 4*id) : 1e-8;
}

bool zc_lm_has_left(const zc_lm *l, uint32_t left) {
    return left < l->uni.count && u32(l->left.data + 4*left) < u32(l->left.data + 4*(left+1));
}

void zc_lm_successors(const zc_lm *l, uint32_t left, zc_successor visit, void *host) {
    if (!visit || !zc_lm_has_left(l,left)) return;
    size_t end=u32(l->left.data+4*(left+1));
    for (size_t i=u32(l->left.data+4*left); i<end; ++i) {
        uint32_t id=right_at(l,i);
        size_t start=u32(l->off.data+4*id);
        size_t len=u32(l->off.data+4*(id+1))-start;
        visit(host,(const char *)l->words.data+start,len,bigram_prob[l->q.data[i]]);
    }
}

double zc_lm_bi(const zc_lm *l, uint32_t left, uint32_t right) {
    if (left >= l->uni.count || right >= l->uni.count) return 0;
    size_t lo = u32(l->left.data + 4*left), hi = u32(l->left.data + 4*(left+1));
    while (lo < hi) {
        size_t mid = lo + (hi - lo)/2;
        uint32_t id = right_at(l, mid);
        if (id == right) return bigram_prob[l->q.data[mid]];
        if (id < right) lo = mid+1;
        else hi = mid;
    }
    return 0;
}
