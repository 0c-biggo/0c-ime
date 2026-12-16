#include "tokens.h"
#include <math.h>
#include <stdlib.h>
#include <string.h>

static bool space(uint32_t r) {
    return zc_is_space(r) || (r>=0x1c && r<=0x1f);
}

static bool contains(const char *set, uint32_t r) {
    const char *end = set+strlen(set);
    uint32_t c;
    while (zc_next_scalar(&set,end,&c)) if (r==c) return true;
    return false;
}

static size_t url_prefix(const uint32_t *text, size_t n) {
    static const char *const prefixes[] = {"https://","http://","www."};
    for (size_t i=0; i<3; ++i) {
        const char *p=prefixes[i];
        size_t j=0;
        for (; p[j] && j<n; ++j) {
            uint32_t c=text[j];
            if (c>='A' && c<='Z') c += 'a'-'A';
            if (c==0x17f) c='s'; // EqualFold 也接受長 s
            if (c!=(uint32_t)p[j]) break;
        }
        if (!p[j]) return j;
    }
    return 0;
}

// 模型先用較寬的漢字區段篩選，套用時再按 core/punct.Apply 檢查兩側都是 Unicode Han。
static bool han(uint32_t r) {
    return (r>=0x3400 && r<=0x9fff) || (r>=0x20000 && r<=0x323af);
}

static bool boundaries(const uint32_t *text, size_t n, bool *allowed) {
    bool any=false;
    for (size_t i=0; i+1<n; ++i) {
        size_t prefix=url_prefix(text+i,n-i);
        if (prefix) {
            size_t end=i+prefix;
            while (end<n && !space(text[end]) && !contains("，。！？、；「」『』（）【】",text[end])) ++end;
            if (end>i+prefix) {
                i=end-1;
                continue;
            }
        }
        if (!han(text[i]) || !(han(text[i+1]) || space(text[i+1]))) continue;
        size_t j=i+1;
        while (j<n && space(text[j])) ++j;
        uint32_t c=j<n ? text[j] : 0;
        if (!c || han(c) || (c>='a' && c<='z') || (c>='A' && c<='Z') || (c>='0' && c<='9'))
            allowed[i]=any=true;
    }
    return any;
}

// 重疊時採用離窗口邊界最遠的預測，等距保留較早的一窗。全部成功後才組裝輸出。
char *zc_punctuate(const zc_punctuator *p, const char *text) {
    if (!p || !p->score || !p->vocab || !text || !*text || p->window<8 ||
        p->window>ZC_PUNCT_WINDOW || !p->stride || p->stride>p->window ||
        !(p->threshold>0 && p->threshold<1)) return NULL;
    uint32_t chars[ZC_PUNCT_MAX];
    const char *at[ZC_PUNCT_MAX+1]={text}, *end=text+strlen(text);
    size_t n=0;
    while (at[n]<end) {
        if (n==ZC_PUNCT_MAX) return NULL;
        at[n+1]=at[n];
        if (!zc_next_scalar(&at[n+1],end,&chars[n])) return NULL;
        ++n;
    }
    bool allowed[ZC_PUNCT_MAX]={0};
    if (!boundaries(chars,n,allowed) || (p->begin && !p->begin(p->host))) return NULL;

    unsigned best[ZC_PUNCT_MAX]={0}, marks[ZC_PUNCT_MAX]={0};
    size_t width=n<p->window ? n : p->window;
    int64_t ids[ZC_PUNCT_WINDOW+2]={BOS,TASK};
    float probs[(ZC_PUNCT_WINDOW+2)*ZC_PUNCT_CLASSES];
    for (size_t s=0;;) {
        for (size_t j=0; j<width; ++j) ids[j+2]=zc_char_id(p->vocab,chars[s+j]);
        if (!p->score(p->host,ids,width+2,probs)) return NULL;
        for (size_t j=0; j<width; ++j) {
            unsigned margin=(unsigned)(j+1<width-j ? j+1 : width-j);
            if (margin<=best[s+j]) continue;
            best[s+j]=margin;
            const float *row=probs+(j+2)*ZC_PUNCT_CLASSES;
            unsigned k=1;
            for (unsigned i=0; i<ZC_PUNCT_CLASSES; ++i) {
                if (!isfinite(row[i])) return NULL;
                if (i>1 && row[i]>row[k]) k=i;
            }
            marks[s+j]=allowed[s+j] && row[k]>=p->threshold ? k : 0;
        }
        if (s==n-width) break;
        s+=p->stride;
        if (s>n-width) s=n-width;
    }
    if (marks[0]==5 && contains("一二三四五六七八九十壹貳參肆伍陸柒捌玖拾甲乙丙丁戊己庚辛壬癸",chars[0]))
        marks[0]=0;
    size_t count=0;
    for (size_t i=0; i+1<n; ++i) {
        if (!marks[i]) continue;
        if (!zc_is_han(chars[i]) || !zc_is_han(chars[i+1])) return NULL;
        ++count;
    }
    if (!count) return NULL;
    static const char *const labels[]={"","，","。","？","！","、","；"};
    char *out=malloc((size_t)(end-text)+count*3+1);
    if (!out) return NULL;
    char *dst=out;
    for (size_t i=0; i<n; ++i) {
        size_t bytes=(size_t)(at[i+1]-at[i]);
        memcpy(dst,at[i],bytes);
        dst+=bytes;
        if (marks[i]) {
            memcpy(dst,labels[marks[i]],3);
            dst+=3;
        }
    }
    *dst=0;
    return out;
}
