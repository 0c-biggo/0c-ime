#include "roots.h"

#include <string.h>

bool zc_root_key_valid(char c) { return c>='!' && c<='~' && !(c>='A' && c<='Z'); }

bool zc_root_code(const zc_syllable *s) {
    size_t n=0;
    while (n<sizeof(s->text) && zc_root_key_valid(s->text[n])) ++n;
    return n && n<=ZC_ROOT_KEYS && !s->text[n];
}

bool zc_reading_token(const zc_syllable *s) {
    return zc_valid(s) || zc_root_code(s);
}

const char *zc_root_preview(const zc_table *t, const char *keys, char out[ZC_ROOT_TEXT]) {
    static const char roots[]="日月金木水火土竹戈十大中一弓人心手口尸廿山女田難卜重";
    char *p=out;
    bool symbol=t && strchr(t->symbols,*keys); // 大易的 = 後面是符號鍵，不是字根
    for (size_t n=0; keys[n] && n<ZC_ROOT_KEYS; ++n) {
        bool letter=keys[n]>='a' && keys[n]<='z';
        const char *name=!t ? letter ? roots+3*(keys[n]-'a') : "" : symbol ? "" : t->names[keys[n]-'!'];
        size_t bytes=t || !letter ? strlen(name) : 3;
        if (bytes) memcpy(p,name,bytes);
        else p[bytes++]=(char)(keys[n]>='a' && keys[n]<='z' ? keys[n]-'a'+'A' : keys[n]);
        p+=bytes;
    }
    *p=0;
    return out;
}

bool zc_table_begins(const zc_table *t, const char *code, size_t n) {
    zc_syllable y[ZC_ROOT_KEYS]={0};
    if (n>ZC_ROOT_KEYS) return false;
    for (size_t i=0; i<n; ++i) *y[i].text=code[i];
    zc_range r=zc_lex_find(t->lex,y,n,true);
    return r.begin<r.end;
}

bool zc_table_root(const zc_table *t, char key) {
    return strchr(t->keys,key) && (t->space==ZC_SPACE_SEND || zc_table_begins(t,&key,1));
}
