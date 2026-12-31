#include "lm.h"
#include "lm_prob.h"
#include "binfmt.h"
#include "custom.h"
#include "scalar.h"

#include <math.h>
#include <stdlib.h>
#include <string.h>

// 組字條只拿基本漢字區的字頻打破詞頭與單字之間的分歧。每份模型共用 82 KiB。
enum { HAN_FIRST=0x4e00, HAN_END=0xa000 };

struct zc_lm {
    column words, off, uni, left, right, q;
    bool packed;
    uint32_t crc;   // 檔尾 CRC32，詞庫檔 v2 用它確認配對
    double floor[ZC_CUSTOM_LENGTH+1];
    float char_mass[];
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
        // 同一次走訪把詞頻加給每個位置的字。模型每個詞面只有一筆，不重算多音詞。
        const char *p=(const char *)l->words.data+a, *end=p+(b-a);
        uint32_t ch;
        while (p<end && zc_next_scalar(&p,end,&ch)) {
            if (ch>=HAN_FIRST && ch<HAN_END) l->char_mass[ch-HAN_FIRST]+=f32(l->uni.data+4*i);
            ++len;
        }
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

double zc_lm_char_mass(const zc_lm *l, const char *word, size_t bytes) {
    if (!l->uni.count || !word) return 0;
    const char *end=word+bytes;
    uint32_t ch;
    if (!zc_next_scalar(&word,end,&ch) || word!=end || ch<HAN_FIRST || ch>=HAN_END) return 0;
    return l->char_mass[ch-HAN_FIRST];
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
    zc_lm *l = calloc(1, sizeof(*l)+(HAN_END-HAN_FIRST)*sizeof(float));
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

// 把 left 斷成詞的所有方式加總，最後一個詞可以還沒打完，與 0c-zigen 的 decode.Context 相同。
// 字根一次打一個字，沒有讀音可以交給整句解碼，所以直接由字面算。
enum { NEXT_LEFT=8, NEXT_WORD=4 };
static const double next_bigram=.9;

// 從 lo 起第一個不小於 word 的詞。
static size_t from(const zc_lm *l, size_t lo, const char *word, size_t bytes) {
    size_t hi=l->uni.count;
    while (lo<hi) {
        size_t mid=lo+(hi-lo)/2;
        if (compare(l,mid,word,bytes)<0) lo=mid+1;
        else hi=mid;
    }
    return lo;
}

static bool begins(const zc_lm *l, size_t i, const char *head, size_t bytes) {
    size_t off=u32(l->off.data+4*i);
    return u32(l->off.data+4*(i+1))-off>=bytes && !memcmp(l->words.data+off,head,bytes);
}

static bool completion_word(const char *word, size_t len, size_t size, size_t chars) {
    if (size<=len || size>4*NEXT_WORD) return false;
    const char *q=word+len;
    while (q<word+size) {
        uint32_t c;
        if (!zc_next_scalar(&q,word+size,&c) || !zc_is_han(c) || ++chars>NEXT_WORD) return false;
    }
    return true;
}

void zc_lm_completions(const zc_lm *l, const char *head, size_t len, size_t chars, zc_successor visit, void *host) {
    if (!len || chars>=NEXT_WORD) return;
    for (size_t i=from(l,0,head,len); i<l->uni.count && begins(l,i,head,len); ++i) {
        size_t off=u32(l->off.data+4*i), size=u32(l->off.data+4*(i+1))-off;
        const char *word=(const char *)l->words.data+off;
        if (completion_word(word,len,size,chars)) visit(host,word,size,zc_lm_uni(l,(uint32_t)i));
    }
}

typedef struct {
    zc_lm_next *items;
    size_t count, longest;
    const char *open; // 最後一個詞已經打出來的部分
    size_t bytes;
    double weight;
} next_words;

static void next_word(void *host, const char *word, size_t bytes, double p) {
    next_words *x=host;
    if (bytes<=x->bytes || memcmp(word,x->open,x->bytes)) return;
    word+=x->bytes;
    bytes-=x->bytes;
    for (size_t n=1; n<=bytes && n<=x->longest; ++n) {
        if (n<bytes && ((unsigned char)word[n]&0xc0)==0x80) continue;
        size_t lo=0, hi=x->count;
        while (lo<hi) {
            size_t mid=lo+(hi-lo)/2, m=x->items[mid].bytes;
            int order=memcmp(x->items[mid].text,word,m<n ? m : n);
            if (!order) order=(m>n)-(m<n);
            if (!order) { x->items[mid].weight+=p*x->weight; break; }
            if (order<0) lo=mid+1;
            else hi=mid;
        }
    }
}

static double extend(const zc_lm *l, const double *p, const uint32_t *id, uint32_t w) {
    double mass=0;
    for (size_t j=0; j<=NEXT_WORD; ++j) if (p[j]>0)
        mass+=p[j]*(next_bigram*zc_lm_bi(l,id[j],w)+(1-next_bigram)*zc_lm_uni(l,w));
    return mass;
}

static size_t left_paths(const zc_lm *l, const char *left, size_t bytes, size_t *at,
                         double p[][NEXT_WORD+1], uint32_t id[][NEXT_WORD+1]) {
    size_t n=0;
    at[NEXT_LEFT]=bytes;
    for (size_t i=bytes; i && n<NEXT_LEFT; ) {
        do --i; while (i && ((unsigned char)left[i]&0xc0)==0x80);
        at[NEXT_LEFT-++n]=i;
    }
    memmove(at,at+NEXT_LEFT-n,(n+1)*sizeof(*at));
    // 前 end 個字斷完詞、最後一個詞有 k 個字的機率。
    p[0][0]=1;
    id[0][0]=zc_lm_find(l,"<s>",3);
    for (size_t end=1; end<=n; ++end) for (size_t k=1; k<=NEXT_WORD && k<=end; ++k) {
        size_t start=end-k;
        uint32_t w=id[end][k]=zc_lm_find(l,left+at[start],at[end]-at[start]);
        if (w==ZC_UNSEEN_ID && k>1) continue; // 沒有的單字也算一個詞，前文才不會斷在這裡
        p[end][k]=extend(l,p[start],id[start],w);
    }
    return n;
}

// 逐字送出的字根沒有多字詞的讀音索引。用猜字的斷詞機率，從詞面索引找出能接完最後一個詞的建議。
// 與「到這裡就打完了」一起比較，避免每個字都跳提示。current 是還在候選窗的字，不能截掉它的開頭。
zc_lm_next zc_lm_complete(const zc_lm *l, const char *left, size_t bytes, size_t current) {
    size_t at[NEXT_LEFT+1];
    double p[NEXT_LEFT+1][NEXT_WORD+1]={{0}};
    uint32_t id[NEXT_LEFT+1][NEXT_WORD+1];
    size_t n=left_paths(l,left,bytes,at,p,id);
    zc_lm_next best={0};
    double total=0;
    for (size_t k=1; k<=NEXT_WORD; ++k) total+=p[n][k];
    for (size_t start=n>=NEXT_WORD ? n-NEXT_WORD+1 : 0; start<n; ++start) {
        size_t len=bytes-at[start];
        if (len<current) break;
        const char *head=left+at[start];
        for (size_t i=from(l,0,head,len); i<l->uni.count && begins(l,i,head,len); ++i) {
            size_t off=u32(l->off.data+4*i), size=u32(l->off.data+4*(i+1))-off;
            const char *word=(const char *)l->words.data+off;
            if (!completion_word(word,len,size,n-start)) continue;
            double mass=extend(l,p[start],id[start],(uint32_t)i);
            total+=mass;
            if (mass>best.weight) best=(zc_lm_next){word+len-current,size-len+current,mass};
        }
    }
    if (total>0) best.weight/=total;
    return best;
}

void zc_lm_weigh(const zc_lm *l, const char *left, size_t bytes, zc_lm_next *items, size_t count) {
    size_t at[NEXT_LEFT+1];
    double p[NEXT_LEFT+1][NEXT_WORD+1]={{0}};
    uint32_t id[NEXT_LEFT+1][NEXT_WORD+1];
    size_t n=left_paths(l,left,bytes,at,p,id);
    next_words x={.items=items,.count=count};
    for (size_t i=0; i<count; ++i) {
        items[i].weight=0;
        if (items[i].bytes>x.longest) x.longest=items[i].bytes;
    }
    char head[128];
    for (size_t start=n>=NEXT_WORD ? n-NEXT_WORD+1 : 0; start<=n; ++start) {
        x.open=left+at[start];
        x.bytes=bytes-at[start];
        double total=0;
        for (size_t j=0; j<=NEXT_WORD; ++j) if (p[start][j]>0) {
            total+=p[start][j];
            x.weight=next_bigram*p[start][j];
            zc_lm_successors(l,id[start][j],next_word,&x);
        }
        if (total<=0) continue;
        size_t w=0;
        for (size_t i=0; i<count; ++i) {
            size_t len=x.bytes+items[i].bytes;
            if (len>sizeof(head)) continue;
            memcpy(head,x.open,x.bytes);
            memcpy(head+x.bytes,items[i].text,items[i].bytes);
            double sum=0;
            w=from(l,w,head,len);
            for (size_t j=w; j<l->uni.count && begins(l,j,head,len); ++j) sum+=zc_lm_uni(l,(uint32_t)j);
            items[i].weight+=(1-next_bigram)*total*sum;
        }
    }
}
