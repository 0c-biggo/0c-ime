#include "system_lex.h"

#include "binfmt.h"
#include "roots.h"

#include <stdlib.h>

typedef struct {
    zc_entry entry;
    zc_syllable reading;
    unsigned rank, tone;
} particle;

struct zc_lexicon {
    column syllables, rd, rd_off, sf_off, sf_len, rd_len, flags, prw, strings, by_text, lm_id, lm_crc;
    bool paired; // v2 且配對的語言模型 CRC 相符：lm_id 可用
    size_t lm_words;
    size_t longest, nsyl;
    zc_syllable *syl;
    particle *particles;
    size_t count;
    bool roots; // 讀音是字根碼
};

static bool columns(zc_lexicon *l, const uint8_t *p, size_t n) {
    const zc_field schema[] = {
        {&l->syllables, 1}, {&l->rd, 2}, {&l->rd_off, 4}, {&l->sf_off, 4},
        {&l->sf_len, 2}, {&l->rd_len, 1}, {&l->flags, 1}, {&l->prw, 4},
        {&l->strings, 1}, {&l->by_text, 4}
    };
    // v1：到 by_text 為止；v2：後面多 lm_id（每列一個 uint32）與配對的語言模型 CRC32（一個 uint32）。
    uint32_t ver = n >= 12 ? u32(p + 8) : 0;
    if (ver == 2) {
        const zc_field v2[] = {
            {&l->syllables, 1}, {&l->rd, 2}, {&l->rd_off, 4}, {&l->sf_off, 4},
            {&l->sf_len, 2}, {&l->rd_len, 1}, {&l->flags, 1}, {&l->prw, 4},
            {&l->strings, 1}, {&l->by_text, 4}, {&l->lm_id, 4}, {&l->lm_crc, 4}
        };
        if (!zc_columns(p, n, "ZUINLEX", 2, v2, sizeof(v2)/sizeof(*v2)) ||
            l->lm_crc.count != 1 || l->lm_id.count != l->rd_len.count) return false;
    } else if (!zc_columns(p, n, "ZUINLEX", 1, schema, sizeof(schema)/sizeof(*schema))) return false;
    size_t rows = l->rd_len.count;
    return l->rd_off.count == rows && l->sf_off.count == rows &&
           l->sf_len.count == rows && l->flags.count == rows &&
           l->prw.count == rows && l->by_text.count == rows;
}

// 編譯器依 UTF-8 排序，每個音節後面都有一個空格。只有音節表需要建索引。
static bool index_syllables(zc_lexicon *l) {
    const uint8_t *p = l->syllables.data;
    size_t n = l->syllables.count;
    if (!n) return true;
    for (size_t i = 0; i < n; ++i)
        if (p[i] == ' ' && ++l->nsyl > 65536) return false;
    if (p[n-1] != ' ') return false;
    l->syl = calloc(l->nsyl, sizeof(*l->syl));
    if (!l->syl) return false;
    for (size_t i = 0; i < l->nsyl; ++i) {
        const uint8_t *end = memchr(p, ' ', n);
        size_t len = (size_t)(end - p);
        if (!len || len >= sizeof(l->syl[i].text) || memchr(p, 0, len)) return false;
        memcpy(l->syl[i].text, p, len);
        if (!i) l->roots = zc_root_code(&l->syl[i]);
        if (!(l->roots ? zc_root_code(&l->syl[i]) : zc_valid(&l->syl[i]))) return false;
        if (i && strcmp(l->syl[i-1].text, l->syl[i].text) >= 0) return false;
        n -= len + 1;
        p = end + 1;
    }
    return true;
}

static bool validate(zc_lexicon *l) {
    size_t at = 0, rows = l->rd_len.count;
    for (size_t i = 0; i < rows; ++i) {
        size_t len = l->rd_len.data[i], off = u32(l->sf_off.data + 4*i);
        if (!valid_probability(l->prw.data + 4*i)) return false;
        if (!len || u32(l->rd_off.data + 4*i) != at || len > l->rd.count - at ||
            off > l->strings.count || u16(l->sf_len.data + 2*i) > l->strings.count - off ||
            u32(l->by_text.data + 4*i) >= rows) return false;
        if (len > l->longest) l->longest = len;
        at += len;
    }
    if (at != l->rd.count) return false;
    for (size_t i = 0; i < at; ++i)
        if (u16(l->rd.data + 2*i) >= l->nsyl) return false;
    return true;
}

static bool build_particles(zc_lexicon *l);

const zc_lexicon *zc_lex_empty(void) {
    static const zc_lexicon empty={0};
    return &empty;
}

zc_lexicon *zc_lex_open(const void *data, size_t size) {
    if (!data) return NULL;
    zc_lexicon *l = calloc(1, sizeof(*l));
    if (!l) return NULL;
    if (!columns(l, data, size) || !index_syllables(l) || !validate(l) || !build_particles(l)) {
        zc_lex_close(l);
        return NULL;
    }
    return l;
}

void zc_lex_close(zc_lexicon *l) {
    if (l) { free(l->syl); free(l->particles); }
    free(l);
}

size_t zc_lex_count(const zc_lexicon *l) { return l->rd_len.count; }
size_t zc_lex_longest(const zc_lexicon *l) { return l->longest; }
uint32_t zc_lex_lm_crc(const zc_lexicon *l) { return l->lm_crc.count ? u32(l->lm_crc.data) : 0; }
void zc_lex_pair(zc_lexicon *l, uint32_t lm_crc, size_t lm_words) {
    l->paired = l->lm_crc.count && u32(l->lm_crc.data) == lm_crc;
    l->lm_words = lm_words;
}
bool zc_lex_roots(const zc_lexicon *l) { return l->roots; }

bool zc_lex_entry(const zc_lexicon *l, size_t i, zc_entry *out) {
    if (i >= zc_lex_count(l) || !out) return false;
    out->index = i;
    out->surface = (const char *)l->strings.data + u32(l->sf_off.data + 4*i);
    out->bytes = u16(l->sf_len.data + 2*i);
    out->prw = f32(l->prw.data + 4*i);
    out->length = l->rd_len.data[i];
    out->correction = (l->flags.data[i] & 1) != 0;
    out->rare = (l->flags.data[i] & 2) != 0;
    out->lm_hint = 0;
    if (l->paired) {
        uint32_t id = u32(l->lm_id.data + 4*i);
        if (id < l->lm_words) { // UINT32_MAX＝語言模型沒有這個詞
            out->lm_hint = id + 1;
            out->hint_surface = out->surface;
            out->hint_bytes = (uint16_t)out->bytes;
        }
    }
    return true;
}

static const uint8_t *reading(const zc_lexicon *l, size_t i) {
    size_t off = u32(l->rd_off.data + 4*i);
    return l->rd.data + 2*off;
}

bool zc_lex_reading(const zc_lexicon *l, size_t i, size_t pos, zc_syllable *out) {
    if (i >= zc_lex_count(l) || pos >= l->rd_len.data[i] || !out) return false;
    *out = l->syl[u16(reading(l, i) + 2*pos)];
    return true;
}

static bool lookup_id(const zc_lexicon *l, const zc_syllable *s, uint16_t *id) {
    size_t lo = 0, hi = l->nsyl;
    while (lo < hi) {
        size_t mid = lo + (hi - lo)/2;
        int cmp = strncmp(l->syl[mid].text, s->text, sizeof(s->text));
        if (!cmp) {
            *id = (uint16_t)mid;
            return true;
        }
        if (cmp < 0) lo = mid + 1;
        else hi = mid;
    }
    return false;
}

// 記錄短於查詢時排在前面。前綴查詢把所有以 q 起頭的詞條視為相等。
static int compare(const zc_lexicon *l, size_t i, const uint16_t *q, size_t n, bool prefix) {
    const uint8_t *rd = reading(l, i);
    size_t len = l->rd_len.data[i];
    for (size_t j = 0; j < n && j < len; ++j) {
        uint16_t id = u16(rd + 2*j);
        if (id != q[j]) return id < q[j] ? -1 : 1;
    }
    if (len < n) return -1;
    return prefix || len == n ? 0 : 1;
}

zc_range zc_lex_find(const zc_lexicon *l, const zc_syllable *s, size_t n, bool prefix) {
    uint16_t q[UINT8_MAX]; // 詞條長度欄位是 uint8
    if (n > l->longest || (!s && n)) return (zc_range){0};
    for (size_t i = 0; i < n; ++i)
        if (!lookup_id(l, &s[i], &q[i])) return (zc_range){0};
    size_t lo = 0, hi = zc_lex_count(l);
    while (lo < hi) {
        size_t mid = lo + (hi - lo)/2;
        if (compare(l, mid, q, n, prefix) < 0) lo = mid + 1;
        else hi = mid;
    }
    size_t first = lo;
    hi = zc_lex_count(l);
    while (lo < hi) {
        size_t mid = lo + (hi - lo)/2;
        if (compare(l, mid, q, n, prefix) <= 0) lo = mid + 1;
        else hi = mid;
    }
    return (zc_range){first, lo};
}

// by_text 依 UTF-8 詞面排序。只在首次學到這個詞時查一次。
size_t zc_lex_first_surface(const zc_lexicon *l, zc_entry word) {
    size_t lo = 0, hi = zc_lex_count(l);
    zc_entry e;
    while (lo < hi) {
        size_t mid = lo + (hi-lo)/2;
        zc_lex_entry(l, u32(l->by_text.data + 4*mid), &e);
        int cmp = memcmp(e.surface, word.surface, e.bytes < word.bytes ? e.bytes : word.bytes);
        if (cmp < 0 || (!cmp && e.bytes < word.bytes)) lo = mid+1;
        else hi = mid;
    }
    return lo;
}

bool zc_lex_by_surface(const zc_lexicon *l, size_t pos, zc_entry *e) {
    return pos < zc_lex_count(l) && zc_lex_entry(l,u32(l->by_text.data+4*pos),e);
}

static float tiers(const zc_lexicon *l, zc_entry word, bool *lower, bool *found) {
    if (!lower) return 0;
    *lower = false;
    if (!l || !word.surface || !word.bytes) return 0;
    size_t lo = zc_lex_first_surface(l,word);
    zc_entry e;
    float top = 0, lowest = 1;
    for (; lo < zc_lex_count(l); ++lo) {
        zc_lex_entry(l, u32(l->by_text.data + 4*lo), &e);
        if (word.bytes != e.bytes || memcmp(e.surface, word.surface, word.bytes)) break;
        if (found) *found = true;
        if (e.correction) continue;
        if (e.prw > top) top = e.prw;
        if ((e.length != 1 || e.prw > 0.1f) && e.prw < lowest) lowest = e.prw;
    }
    *lower = lowest < top;
    return top;
}

float zc_lex_tiers(const zc_lexicon *l, zc_entry word, bool *lower) {
    return tiers(l,word,lower,NULL);
}

bool zc_lex_has(const zc_lexicon *l, zc_entry word) {
    bool lower, found = false;
    tiers(l,word,&lower,&found);
    return found;
}

static int particle_order(const void *a, const void *b) {
    const particle *x=a, *y=b;
    int cmp=strcmp(x->reading.text,y->reading.text);
    if (cmp) return cmp;
    if (x->rank!=y->rank) return x->rank<y->rank ? -1 : 1;
    if (x->tone!=y->tone) return x->tone<y->tone ? -1 : 1;
    return (x->entry.index>y->entry.index)-(x->entry.index<y->entry.index);
}

// 對應 lexicon.NeutralParticles。只在該輕聲沒有任何詞或詞頭時補讀音。
static bool build_particles(zc_lexicon *l) {
    static const char list[]="喔呃唉欸啊呀哇嗯哈嘿吼齁喲唷耶啦囉嘍嗎呢吧嘛哪哦噢誒哎嗷呦咦咧嘞吶咩哩哼噯唄呵嗚喂";
    if (l->roots) return true;
    size_t capacity=0;
    for (const char *w=list; *w; w+=3) {
        zc_entry word={.surface=w,.bytes=3}, e;
        for (size_t i=zc_lex_first_surface(l,word); zc_lex_by_surface(l,i,&e); ++i) {
            if (e.bytes!=3 || memcmp(w,e.surface,3)) break;
            if (e.length!=1) continue;
            zc_syllable y;
            if (!zc_lex_reading(l,e.index,0,&y)) return false;
            size_t n=strlen(y.text);
            unsigned tone=1;
            if (n%3==2) {
                n-=2;
                tone=!strcmp(y.text+n,"ˊ") ? 2 : !strcmp(y.text+n,"ˇ") ? 3 : 4;
                y.text[n]=0;
            }
            if ((!memcmp(w,"哦",3) && strcmp(y.text,"ㄛ")) ||
                (!memcmp(w,"欸",3) && strcmp(y.text,"ㄟ")) ||
                (!memcmp(w,"啊",3) && strcmp(y.text,"ㄚ"))) continue;
            if (n+3>sizeof(y.text)) return false;
            memcpy(y.text+n,"˙",3);
            zc_range r=zc_lex_find(l,&y,1,true);
            if (r.begin!=r.end) continue;
            if (l->count==capacity) {
                capacity=capacity ? 2*capacity : 16;
                if (capacity>SIZE_MAX/sizeof(particle)) return false;
                particle *p=realloc(l->particles,capacity*sizeof(*p));
                if (!p) return false;
                l->particles=p;
            }
            l->particles[l->count++]=(particle){e,y,(unsigned)(w-list)/3,tone};
        }
    }
    if (!l->count) return true;
    qsort(l->particles,l->count,sizeof(particle),particle_order);
    size_t used=0;
    double factor=1;
    for (size_t i=0; i<l->count; ++i) {
        particle p=l->particles[i];
        if (used && !strcmp(l->particles[used-1].reading.text,p.reading.text)) {
            if (p.rank==l->particles[used-1].rank) continue;
            factor/=10;
        } else factor=1;
        p.entry.index=zc_lex_count(l)+used;
        p.entry.prw=(float)(p.entry.prw*factor);
        l->particles[used++]=p;
    }
    l->count=used;
    return true;
}

size_t zc_system_count(const zc_lexicon *l) { return zc_lex_count(l)+l->count; }

zc_range zc_system_find(const zc_lexicon *l, const zc_syllable *s, size_t n, bool prefix) {
    zc_range r=zc_lex_find(l,s,n,prefix);
    if (n!=1 || !s || r.begin!=r.end) return r;
    const char *end=memchr(s->text,0,sizeof(s->text));
    if (!end) return r;
    size_t len=(size_t)(end-s->text);
    if (len<2 || strcmp(s->text+len-2,"˙")) return r;
    for (size_t i=0; i<l->count; ++i) {
        if (strcmp(l->particles[i].reading.text,s->text)) continue;
        size_t j=i+1;
        while (j<l->count && !strcmp(l->particles[j].reading.text,s->text)) ++j;
        return (zc_range){zc_lex_count(l)+i,zc_lex_count(l)+j};
    }
    return r;
}

bool zc_system_entry(const zc_lexicon *l, size_t i, zc_entry *out) {
    if (i<zc_lex_count(l)) return zc_lex_entry(l,i,out);
    if (i>=zc_system_count(l) || !out) return false;
    *out=l->particles[i-zc_lex_count(l)].entry;
    return true;
}

bool zc_system_reading(const zc_lexicon *l, size_t i, size_t pos, zc_syllable *out) {
    if (i<zc_lex_count(l)) return zc_lex_reading(l,i,pos,out);
    if (i>=zc_system_count(l) || pos || !out) return false;
    *out=l->particles[i-zc_lex_count(l)].reading;
    return true;
}
