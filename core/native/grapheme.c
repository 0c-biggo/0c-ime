// 字面文字仍逐碼位存放，移動或刪除時依 UAX #29 取出完整字素。
#include "session_internal.h"
#include "grapheme_table.h"
#include "scalar.h"

static uint32_t flags(const cell *c) {
    const char *w=c->literal;
    uint32_t r;
    if (!zc_next_scalar(&w,w+strlen(w),&r)) return 0;
    if (r>=0xac00 && r<=0xd7a3) return (r-0xac00)%28 ? GB_LVT : GB_LV;
    size_t lo=0, hi=sizeof properties/sizeof *properties;
    while (lo<hi) {
        size_t i=lo+(hi-lo)/2;
        if (r<properties[i].first) hi=i;
        else if (r>properties[i].last) lo=i+1;
        else return properties[i].flags;
    }
    return 0;
}

static bool connects(uint32_t a, uint32_t b, bool pictograph, bool linked, bool odd) {
    if ((a&GB_CR) && (b&GB_LF)) return true;
    if ((a|b)&(GB_CR|GB_LF|GB_Control)) return false;
    if ((a&GB_L) && (b&(GB_L|GB_V|GB_LV|GB_LVT))) return true;
    if ((a&(GB_LV|GB_V)) && (b&(GB_V|GB_T))) return true;
    if ((a&(GB_LVT|GB_T)) && (b&GB_T)) return true;
    if ((b&(GB_Extend|GB_ZWJ|GB_SpacingMark)) || (a&GB_Prepend)) return true;
    if (linked && (b&GB_InCBConsonant)) return true;
    if (pictograph && (a&GB_ZWJ) && (b&GB_ExtendedPictographic)) return true;
    return odd && (b&GB_RegionalIndicator);
}

size_t zc_literal_end(const cell *cells, size_t n, size_t pos) {
    if (pos>=n) return n;
    const char *w=cells[pos].literal;
    if (!*w || pos+1==n) return pos+1;
    // 與符號選單一致，成串的刪節號與破折號由左向右兩兩一組。
    if ((!strcmp(w,"…") || !strcmp(w,"⋯") || !strcmp(w,"—")) &&
        !strcmp(w,cells[pos+1].literal)) return pos+2;
    bool pictograph=false, consonant=false, linked=false, odd=false;
    uint32_t a=flags(cells+pos);
    while (++pos<n && *cells[pos].literal) {
        uint32_t b=flags(cells+pos);
        odd=(a&GB_RegionalIndicator) && !odd;
        if (a&GB_InCBConsonant) { consonant=true; linked=false; }
        else if (a&GB_InCBLinker) linked=consonant;
        else if (!(a&GB_InCBExtend)) consonant=linked=false;
        if (!connects(a,b,pictograph,linked,odd)) break;
        if (!(a&GB_Extend)) pictograph=(a&GB_ExtendedPictographic)!=0;
        a=b;
    }
    return pos;
}

size_t zc_literal_start(const cell *cells, size_t n, size_t pos) {
    if (pos>=n) return n;
    if (!*cells[pos].literal) return pos;
    size_t at=pos;
    while (at && *cells[at-1].literal) --at;
    while (at<pos) {
        size_t end=zc_literal_end(cells,n,at);
        if (end>pos) break;
        at=end;
    }
    return at;
}
