#include "session_internal.h"
#include "scalar.h"
#include "zhconv.h"

void zc_set_output_simplified(zc_session *s, bool enabled) {
    s->opt.output_simplified=enabled;
}

static uint32_t pin(uint32_t r, const char *y) {
    switch (r) {
    case U'著':
        if (!strcmp(y,"ㄓㄨˋ")) return U'著';
        break;
    case U'乾':
        if (!strcmp(y,"ㄑㄧㄢˊ")) return U'乾';
        if (!strcmp(y,"ㄍㄢ")) return U'干';
        break;
    case U'瞭':
        if (!strcmp(y,"ㄌㄧㄠˋ")) return U'瞭';
        if (!strcmp(y,"ㄌㄧㄠˇ")) return U'了';
        break;
    case U'沈':
        if (!strcmp(y,"ㄔㄣˊ")) return U'沉';
        if (!strcmp(y,"ㄕㄣˇ")) return U'沈';
        break;
    }
    return 0;
}

// 畫面夾有未完成的組音時，詞與文字無法一一對上，整句交給字典。
// 補標點只會插入字元，沿送出文字找回每個原字的位置。
static size_t reading_pins(zc_session *s, const char *text, uint32_t *pins) {
    const char *shown=s->preedit;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (strncmp(shown,g.word,g.e.bytes)) return 0;
        shown+=g.e.bytes;
    }
    if (*shown) return 0;
    const char *end=text+strlen(text);
    size_t at=0;
    zc_syllable reading[UINT8_MAX]={0};
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        const char *p=g.word, *stop=p+g.e.bytes;
        size_t first=at, j=g.start;
        bool literal=*s->cells[j].literal || g.end-g.start>UINT8_MAX;
        if (!literal) zc_resolve_segment(s,g,true,reading);
        while (p<stop) {
            uint32_t r,next;
            if (!zc_next_scalar(&p,stop,&r)) return 0;
            do {
                if (!zc_next_scalar(&text,end,&next)) return 0;
                ++at;
            } while (r!=next);
            if (!literal && j<g.end) pins[at-1]=pin(r,reading[j-g.start].text);
            ++j;
        }
        if (j!=g.end) memset(pins+first,0,(at-first)*sizeof(*pins));
    }
    return at;
}

bool zc_output(zc_session *s, bool punctuate, zc_document *next) {
    char *punct=punctuate ? zc_punctuate(s->opt.punct,s->preedit) : NULL;
    char *text=punct ? punct : s->preedit;
    if (next) zc_document_text(s,text,next);
    if (s->opt.output_simplified && *text) {
        uint32_t *pins=calloc(strlen(text),sizeof(*pins));
        if (!pins) { free(punct); return false; }
        size_t n=reading_pins(s,text,pins);
        char *converted=zc_tw2s(text,pins,n);
        free(pins);
        free(punct);
        if (!converted) return false;
        text=converted;
    }
    if (text!=s->preedit) free(s->preedit);
    s->commit=text;
    s->preedit=NULL;
    s->byte_cap=0;
    return true;
}

void zc_clear_verbatim(zc_session *s) {
    while (s->verbatim_count) free(s->verbatim[--s->verbatim_count]);
}

static bool digit(uint32_t r) { return r>='0' && r<='9'; }

static bool space_next_to(const zc_options *opt, uint32_t r) {
    return (opt->cjk_latin_space && ((r>='a' && r<='z') || (r>='A' && r<='Z'))) ||
           (opt->cjk_digit_space && digit(r));
}

// 等組字、標點和學習都完成，再對這次送出的文字補空格。選過的片語在同次
// 送出中每次出現都保留內文，首字和前文的交界仍可補空格。
bool zc_space_commit(zc_session *s) {
    if (!s->opt.cjk_latin_space && !s->opt.cjk_digit_space) return true;
    const char *text=s->commit;
    size_t n=strlen(text);
    if (!n) return true;
    char *inside=NULL;
    for (size_t i=0; i<s->verbatim_count; ++i) {
        const char *original=s->verbatim[i];
        char *converted=s->opt.output_simplified ? zc_tw2s(original,NULL,0) : NULL;
        if (s->opt.output_simplified && !converted) { free(inside); return false; }
        const char *forms[]={original,converted};
        for (size_t j=0; j<2 && forms[j]; ++j) {
            const char *v=forms[j];
            size_t len=strlen(v);
            if (!len) continue;
            for (const char *p=strstr(text,v); p; p=strstr(p+len,v)) {
                if (!inside && !(inside=calloc(n,1))) { free(converted); return false; }
                memset(inside+(p-text)+1,1,len-1);
            }
        }
        free(converted);
    }

    const char *p=text, *last=text, *end=text+n;
    char *out=NULL;
    size_t used=0;
    uint32_t prev=0, prev2=0;
    while (p<end) {
        const char *start=p;
        uint32_t r;
        if (!zc_next_scalar(&p,end,&r)) { free(inside); free(out); return false; }
        bool percent=s->opt.cjk_digit_space && prev=='%' && digit(prev2);
        if ((!inside || !inside[start-text]) &&
            ((zc_is_han(prev) && space_next_to(&s->opt,r)) ||
             (zc_is_han(r) && (space_next_to(&s->opt,prev) || percent)))) {
            // 最多在每個位元組之間加一個空格。無須修改時不複製。
            if (!out && (n>SIZE_MAX/2 || !(out=malloc(2*n)))) { free(inside); return false; }
            memcpy(out+used,last,start-last);
            used+=start-last;
            out[used++]=' ';
            last=start;
        }
        prev2=prev;
        prev=r;
    }
    free(inside);
    if (out) {
        memcpy(out+used,last,end-last+1);
        free(s->commit);
        s->commit=out;
    }
    return true;
}
