#include "zhuyin.h"

#include <stdlib.h>
#include <string.h>

zc_class zc_class_of(uint32_t r) {
    if (r >= U'ㄅ' && r <= U'ㄙ') return ZC_INITIAL;
    if (r >= U'ㄧ' && r <= U'ㄩ') return ZC_MEDIAL;
    if (r >= U'ㄚ' && r <= U'ㄦ') return ZC_FINAL;
    switch (r) {
    case U'ˉ': case U'ˊ': case U'ˇ': case U'ˋ': case U'˙': return ZC_TONE;
    default: return ZC_NONE;
    }
}

bool zc_valid(const zc_syllable *s) {
    // ㄅ 到 ㄩ 的 UTF-8 都以 E3 84 開頭，四個可寫入的聲調都以 CB 開頭。
    const unsigned char *p = (const unsigned char *)s->text;
    size_t i = 0;
    zc_class last = ZC_NONE;
    while (i + 3 < sizeof(s->text) && p[i] == 0xe3 && p[i+1] == 0x84) {
        if (p[i+2] < 0x85 || p[i+2] > 0xa9) return false;
        zc_class cl = zc_class_of(0x3100 + (p[i+2] & 63));
        if (cl <= last) return false;
        last = cl;
        i += 3;
    }
    if (last == ZC_NONE) return false;
    if (!p[i]) return true;
    if (p[i] != 0xcb || (p[i+1] & 0xc0) != 0x80 || p[i+2]) return false;
    uint32_t tone = 0x2c0 + (p[i+1] & 63);
    return tone != U'ˉ' && zc_class_of(tone) == ZC_TONE;
}

bool zc_readings(zc_layout layout, const zc_syllable *s, zc_syllable out[2]) {
    if (layout != ZC_HSU || !zc_valid(s) || strlen(s->text) > 5) return false;
    static const char pairs[][2][4] = {{"ㄘ", "ㄟ"}, {"ㄧ", "ㄝ"}, {"ㄦ", "ㄥ"}};
    for (size_t i = 0; i < sizeof(pairs)/sizeof(*pairs); ++i) {
        if (memcmp(s->text, pairs[i][0], 3) && memcmp(s->text, pairs[i][1], 3)) continue;
        out[0] = out[1] = *s;
        memcpy(out[0].text, pairs[i][0], 3);
        memcpy(out[1].text, pairs[i][1], 3);
        return true;
    }
    return false;
}

static size_t append_near(zc_hypothesis *out, size_t n, zc_syllable s, double cost) {
    if (!zc_legal(&s)) return n;
    for (size_t i=0; i<n; ++i)
        if (!strcmp(out[i].reading.text,s.text)) return n;
    out[n++]=(zc_hypothesis){s,cost};
    return n;
}

size_t zc_expand(zc_layout layout, zc_syllable s, bool untoned, unsigned fuzzy,
                 zc_hypothesis out[ZC_MAX_READINGS]) {
    if (!out || !zc_valid(&s) || (unsigned)layout>ZC_XIAOHE || fuzzy>15) return 0;
    zc_syllable pair[2];
    size_t n=0;
    if (untoned) {
        static const char tones[][3]={"","ˊ","ˇ","ˋ","˙"};
        size_t base=strlen(s.text)/3*3;
        for (size_t i=0; i<5; ++i) {
            strcpy(s.text+base,tones[i]);
            out[n++]=(zc_hypothesis){s,0};
        }
    } else if (zc_readings(layout,&s,pair)) {
        out[n++]=(zc_hypothesis){pair[0],0};
        out[n++]=(zc_hypothesis){pair[1],0.7};
    } else out[n++]=(zc_hypothesis){s,0};
    if (!fuzzy) return n;

    static const char swaps[][2][4]={{"ㄗ","ㄓ"},{"ㄘ","ㄔ"},{"ㄙ","ㄕ"},{"ㄣ","ㄥ"}};
    size_t tones=untoned ? 5 : 1;
    for (size_t i=0; i<tones; ++i) {
        zc_syllable y=untoned ? out[i].reading : s;
        const char *initial=NULL, *final=NULL;
        size_t last=strlen(y.text)/3*3-3;
        for (unsigned j=0; j<4; ++j) {
            if (!(fuzzy & (1u<<j))) continue;
            const char *from=y.text+(j==3 ? last : 0);
            for (unsigned k=0; k<2; ++k) {
                if (memcmp(from,swaps[j][k],3)) continue;
                if (j==3) final=swaps[j][1-k];
                else initial=swaps[j][1-k];
            }
        }
        zc_syllable a=y,b=y;
        if (initial) {
            memcpy(a.text,initial,3);
            n=append_near(out,n,a,1.2);
        }
        if (final) {
            memcpy(b.text+last,final,3);
            n=append_near(out,n,b,1.2);
            if (initial) {
                memcpy(a.text+last,final,3);
                n=append_near(out,n,a,2.4);
            }
        }
    }
    return n;
}

static zc_syllable render(zc_base b, uint16_t tone) {
    zc_syllable s = {0};
    unsigned char *p = (unsigned char *)s.text;
    const uint16_t slots[] = {b.initial, b.medial, b.final};
    for (size_t i = 0; i < 3; ++i) {
        uint16_t r = slots[i];
        if (!r) continue;
        *p++ = 0xe0 | (r >> 12);
        *p++ = 0x80 | ((r >> 6) & 63);
        *p++ = 0x80 | (r & 63);
    }
    if (tone && tone != U'ˉ') {
        *p++ = 0xc0 | (tone >> 6);
        *p = 0x80 | (tone & 63);
    }
    return s;
}

zc_syllable zc_pending(const zc_composer *c) { return render(c->base, 0); }

void zc_reset(zc_composer *c) {
    c->base = (zc_base){0};
    c->depth = 0;
}

void zc_destroy(zc_composer *c) {
    free(c->undo);
    *c = (zc_composer){0};
}

bool zc_backspace(zc_composer *c) {
    // 許氏一鍵可連帶改掉聲母，還原整個狀態。其他排列按畫面順序刪除（#309）。
    if (c->depth) c->base = c->undo[--c->depth];
    else if (c->base.final) c->base.final = 0;
    else if (c->base.medial) c->base.medial = 0;
    else if (c->base.initial) c->base.initial = 0;
    else return false;
    return true;
}

static bool remember(zc_composer *c) {
    if (c->depth == c->capacity) {
        if (c->capacity > SIZE_MAX / sizeof(zc_base) / 2) return false;
        size_t n = c->capacity ? 2 * c->capacity : 8;
        zc_base *p = realloc(c->undo, n * sizeof(*p));
        if (!p) return false;
        c->undo = p;
        c->capacity = n;
    }
    c->undo[c->depth++] = c->base;
    return true;
}

// 與 core/layout 相同的順序。大千、倚天每個符號各一鍵。
static uint16_t fixed_symbol(zc_layout layout, uint32_t key) {
    static const char standard[] = "1qaz2wsxedcrfv5tgbyhn" "ujm" "8ik,9ol.0p;/-" " 6347";
    static const char eten[] = "bpmfdtnlvkhg7c,./j;'s" "exu" "aorwiqzy890-=" " 2341";
    static const uint32_t symbols[] = U"ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙㄧㄨㄩㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦˉˊˇˋ˙";
    _Static_assert(sizeof(standard) == sizeof(eten) &&
                   sizeof(eten) == sizeof(symbols) / sizeof(*symbols), "layout mismatch");
    const char *keys = layout == ZC_STANDARD ? standard : eten;
    const char *p = strchr(keys, (int)key);
    return p ? (uint16_t)symbols[p - keys] : 0;
}

static uint16_t hsu_symbol(zc_base b, uint32_t key) {
    if (key == ' ') return U'ˉ';
    if (b.initial || b.medial || b.final) {
        switch (key) {
        case 'd': return U'ˊ';
        case 'f': return U'ˇ';
        case 'j': return U'ˋ';
        case 's': return U'˙';
        }
    }
    if (b.initial || b.medial) {
        switch (key) {
        case 'a': return U'ㄟ';
        case 'g': return U'ㄜ';
        case 'h': return U'ㄛ';
        case 'k': return U'ㄤ';
        case 'l': return U'ㄥ';
        case 'm': return U'ㄢ';
        case 'n': return U'ㄣ';
        }
    }
    if (key == 'e' && b.medial) return U'ㄝ';
    static const uint32_t letters[] = U"ㄘㄅㄕㄉㄧㄈㄍㄏㄞㄓㄎㄌㄇㄋㄡㄆ\0ㄖㄙㄊㄩㄔㄠㄨㄚㄗ";
    return key >= 'a' && key <= 'z' ? (uint16_t)letters[key - 'a'] : 0;
}

static uint16_t retroflex(uint16_t r) {
    return r >= U'ㄐ' && r <= U'ㄒ' ? r + (U'ㄓ' - U'ㄐ') : r;
}

static uint16_t palatal(uint16_t r) {
    return r >= U'ㄓ' && r <= U'ㄕ' ? r - (U'ㄓ' - U'ㄐ') : r;
}

static uint16_t hsu_adjust(zc_base *b, uint16_t sym) {
    if (zc_class_of(sym) == ZC_TONE && !b->medial && !b->final) {
        switch (b->initial) {
        case U'ㄏ': b->final = U'ㄛ'; break;
        case U'ㄍ': b->final = U'ㄜ'; break;
        case U'ㄇ': b->final = U'ㄢ'; break;
        case U'ㄋ': b->final = U'ㄣ'; break;
        case U'ㄎ': b->final = U'ㄤ'; break;
        case U'ㄌ': b->final = U'ㄦ'; break;
        }
        b->initial = b->final ? 0 : retroflex(b->initial);
    }
    // ㄍㄧ、ㄍㄩ 到下一個有效鍵（含聲調）才改成 ㄐ。
    bool front = b->medial == U'ㄧ' || b->medial == U'ㄩ';
    if (b->initial == U'ㄍ' && front) b->initial = U'ㄐ';
    if (sym == U'ㄨ' || (zc_class_of(sym) == ZC_FINAL && !b->medial))
        b->initial = retroflex(b->initial);
    if (sym == U'ㄧ' || sym == U'ㄩ') b->initial = palatal(b->initial);
    return front ? palatal(sym) : sym;
}

static zc_step apply(zc_composer *c, zc_base b, uint16_t sym, bool hsu) {
    zc_step step = {0};
    step.symbol = sym;
    switch (zc_class_of(sym)) {
    case ZC_INITIAL: b.initial = sym; break;
    case ZC_MEDIAL: b.medial = sym; break;
    case ZC_FINAL: b.final = sym; break;
    case ZC_TONE:
        if (b.initial || b.medial || b.final) {
            step.done = render(b, sym);
            step.status = ZC_COMPLETE;
        }
        return step;
    default: return step;
    }
    if (hsu && !remember(c)) {
        step.status = ZC_NO_MEMORY;
        return step;
    }
    c->base = b;
    step.status = ZC_PENDING;
    return step;
}

zc_step zc_symbol(zc_composer *c, uint32_t symbol) {
    if (!zc_class_of(symbol)) return (zc_step){0};
    return apply(c,c->base,(uint16_t)symbol,false);
}

zc_step zc_press(zc_composer *c, zc_layout layout, uint32_t key) {
    if (!key || key > 127 || (unsigned)layout > ZC_HSU) return (zc_step){0};
    zc_base b=c->base;
    uint16_t sym=layout==ZC_HSU ? hsu_symbol(b,key) : fixed_symbol(layout,key);
    if (!sym) return (zc_step){0};
    if (layout==ZC_HSU) sym=hsu_adjust(&b,sym);
    return apply(c,b,sym,layout==ZC_HSU);
}

bool zc_phonetic_key(zc_layout layout, uint32_t key) {
    if (!key || key>127 || (unsigned)layout>ZC_HSU) return false;
    return layout==ZC_HSU ? hsu_symbol((zc_base){0},key)!=0 : fixed_symbol(layout,key)!=0;
}

const char *zc_punct(zc_layout layout, uint32_t key) {
    if ((unsigned)layout > ZC_XIAOHE) return NULL;
    switch (key) {
    case ',': return layout >= ZC_HSU ? "，" : NULL;
    case '.': return layout >= ZC_HSU ? "。" : NULL;
    case ';': return layout >= ZC_HSU ? "；" : NULL;
    case '\'': return layout == ZC_ETEN ? NULL : "、";
    case '\\': return "、";
    case '<': return "，";
    case '>': return "。";
    case '?': return "？";
    case ':': return "：";
    case '"': return "；";
    case '!': return "！";
    case '~': return "～";
    case '[': return "「";
    case ']': return "」";
    case '{': return "『";
    case '}': return "』";
    case '(': return "（";
    case ')': return "）";
    case '&': return "＆";
    case '^': return "……";
    case '_': return "——";
    default: return NULL;
    }
}

// 由 zhuyin.Inventory 取得。每列依序為無介音、ㄧ、ㄨ、ㄩ，
// 位元 0 代表沒有韻母，位元 1 到 13 為 ㄚ 到 ㄦ。TestLegal 核對所有組合。
static bool inventory(const zc_syllable *s, bool prefix) {
    static const uint16_t finals[22][4] = {
        {0x3ffe, 0x1fb7, 0x1e67, 0x1611}, // 無
        {0x1ee6, 0x1e91, 0x0001, 0x0000}, // ㄅ
        {0x1fe6, 0x1693, 0x0001, 0x0000}, // ㄆ
        {0x1fee, 0x1791, 0x0001, 0x0000}, // ㄇ
        {0x1f46, 0x0080, 0x0001, 0x0000}, // ㄈ
        {0x1fea, 0x1393, 0x1645, 0x0000}, // ㄉ
        {0x1bea, 0x1291, 0x1645, 0x0000}, // ㄊ
        {0x1fea, 0x1f91, 0x1605, 0x0011}, // ㄋ
        {0x1bee, 0x1f93, 0x1605, 0x0211}, // ㄌ
        {0x1fea, 0x0000, 0x1e67, 0x0000}, // ㄍ
        {0x1fea, 0x0000, 0x1e67, 0x0000}, // ㄎ
        {0x1fea, 0x0000, 0x1e67, 0x0000}, // ㄏ
        {0x0000, 0x1f93, 0x0000, 0x1611}, // ㄐ
        {0x0000, 0x1f93, 0x0000, 0x1611}, // ㄑ
        {0x0000, 0x1f93, 0x0000, 0x1611}, // ㄒ
        {0x1feb, 0x0000, 0x1e67, 0x0000}, // ㄓ
        {0x1fab, 0x0000, 0x1e67, 0x0000}, // ㄔ
        {0x1feb, 0x0000, 0x0e67, 0x0000}, // ㄕ
        {0x1f89, 0x0000, 0x1647, 0x0000}, // ㄖ
        {0x1feb, 0x0000, 0x1645, 0x0000}, // ㄗ
        {0x1fab, 0x0000, 0x1645, 0x0000}, // ㄘ
        {0x1feb, 0x0000, 0x1645, 0x0000}, // ㄙ
    };
    if (!s || !zc_valid(s)) return false;
    const unsigned char *p = (const unsigned char *)s->text;
    unsigned initial = 0, medial = 0, final = 0;
    for (; *p == 0xe3; p += 3) {
        unsigned r = 0x3100 + (p[2] & 63);
        if (r <= U'ㄙ') initial = r-U'ㄅ'+1;
        else if (r >= U'ㄧ') medial = r-U'ㄧ'+1;
        else final = r-U'ㄚ'+1;
    }
    if (prefix && !final) {
        if (medial) return finals[initial][medial]!=0;
        return true;
    }
    return (finals[initial][medial] & (1u << final)) != 0;
}

static int compare_readings(const void *a, const void *b) {
    return strcmp(((const zc_hypothesis *)a)->reading.text,((const zc_hypothesis *)b)->reading.text);
}

size_t zc_symbol_readings(zc_syllable y, zc_hypothesis out[ZC_SYMBOL_READINGS]) {
    if (!zc_legal(&y)) return 0;
    out[0]=(zc_hypothesis){y,0};
    size_t n=1, end=0;
    while ((unsigned char)y.text[end]==0xe3) end+=3;
    // 每類符號至多一個，通過合法性檢查的不同編輯不會產生重複讀音。
    for (size_t i=0; i<=end; i+=3) {
        zc_syllable v={0};
        memcpy(v.text,y.text,i);
        if (i<end) {
            strcpy(v.text+i,y.text+i+3);
            if (zc_legal(&v)) out[n++]=(zc_hypothesis){v,1};
        }
        for (size_t skip=0; skip<=3; skip+=3) {
            if (skip ? i==end : end==9) continue;
            strcpy(v.text+i+3,y.text+i+skip);
            memcpy(v.text+i,"ㄅ",3);
            for (unsigned c=0x85; c<=0xa9; ++c) {
                if (skip && c==(unsigned char)y.text[i+2]) continue;
                v.text[i+2]=(char)c;
                if (zc_legal(&v)) out[n++]=(zc_hypothesis){v,1};
            }
        }
    }
    qsort(out+1,n-1,sizeof(*out),compare_readings);
    return n;
}

bool zc_legal_prefix(const zc_syllable *s) { return inventory(s,true); }
bool zc_legal(const zc_syllable *s) { return inventory(s,false); }

uint16_t zc_standard_symbol(char key) {
    return fixed_symbol(ZC_STANDARD,(unsigned char)key);
}
