// 選過的注音文。依提交時的前字記錄，標點、英數和字面注音之後不記。
#include "session_internal.h"

static bool part_of_token(const char *w) {
    return *w && !w[1] && ((*w>='0' && *w<='9') || ((*w|32)>='a' && (*w|32)<='z') || strchr(".,:/-",*w));
}

zc_syllable zc_lone_key(const zc_session *s, size_t at) {
    const char *w=s->cells[at].literal;
    if (!*w || w[1] || (at && part_of_token(s->cells[at-1].literal)) ||
        (at+1<s->n && part_of_token(s->cells[at+1].literal))) return (zc_syllable){0};
    if (*w>='0' && *w<='9') {
        zc_composer c={0};
        uint32_t tone=zc_press(&c,s->opt.layout,*w).symbol;
        zc_destroy(&c);
        if (zc_class_of(tone)==ZC_TONE && tone!=0x2c9)
            return (zc_syllable){.text={(char)0xcb,(char)(0x80|(tone&63))}};
    }
    return s->opt.mixed_input ? mixed_spelling(s->opt.layout,w,' ') : (zc_syllable){0};
}

static bool left_char(const zc_session *s, size_t at, char left[5]) {
    if (!at) { *left=0; return true; }
    if (*s->cells[at-1].literal) return false;
    for (size_t i=s->count; i; --i) {
        segment g=s->path[i-1];
        if (g.start>=at || g.end<at) continue;
        zc_entry w=zc_slice(g.e,at-1-g.start,at-g.start);
        if (!w.bytes || w.bytes>4) return false;
        memcpy(left,w.surface,w.bytes);
        left[w.bytes]=0;
        return true;
    }
    return false;
}

// 句首原本就出字的鍵（5 空白 → 之）不能因為一次手選便改寫每一句的開頭。
static bool starts_character(zc_session *s, char k, zc_syllable y) {
    char raw[]={k,0};
    if (zc_custom_english(s->model->custom,raw,false)) return false;
    if (!((k|32)>='a' && (k|32)<='z') && !strchr("0123456789.,",k)) return false;
    if ((k|32)=='a' && zc_english_has((zc_english_view){s->opt.dictionary,s->model,true},raw)) return false;
    matches it=zc_matches(s->d,&y,1);
    zc_entry entry;
    return zc_next(s->d,&it,&entry);
}

static void make_key(char key[18], const char *left, const char *symbol) {
    strcpy(key,left);
    strcat(key,"\t");
    strcat(key,symbol);
}

bool zc_prefer_key(zc_session *s, zc_syllable *y) {
    zc_personal *p=s->model;
    if (!p->fields[ZHUYIN_KEYS].used || s->choice!=AUTO || s->privacy || s->paused ||
        s->local_blocked || s->english || *s->accepted || !*s->latin || s->latin[1]) return false;
    *y=mixed_spelling(s->opt.layout,s->latin,' ');
    char left[5], key[18];
    if (!*y->text || !left_char(s,s->cursor,left)) return false;
    make_key(key,left,y->text);
    evidence e=decayed(usage(get(p,ZHUYIN_KEYS,key)),p->now);
    return e.recent+e.lasting>=0.05 && (*left || !starts_character(s,*s->latin,*y));
}

bool zc_learn_keys(zc_session *s) {
    zc_personal *p=s->model;
    p->writing=true;
    for (size_t i=0; i<s->n && !p->failed; ++i) {
        const cell *c=s->cells+i;
        char left[5], key[18], raw[2]={0};
        bool decline=c->zhuyin_key==KEY_DECLINED;
        if (c->zhuyin_key) {
            if (!c->keys[0] || c->keys[1]!=' ' || c->keys[2]) continue;
            raw[0]=c->keys[0];
        } else {
            if (!c->explicit_pick || !*c->literal || c->literal[1] ||
                i+1>=s->n || strcmp(s->cells[i+1].literal," ")) continue;
            raw[0]=*c->literal;
            decline=true;
        }
        zc_syllable y=mixed_spelling(s->opt.layout,raw,' ');
        if (!*y.text || !left_char(s,i,left)) continue;
        if (c->zhuyin_key && strcmp(decline ? c->reading.text : c->literal,y.text)) continue;
        make_key(key,left,y.text);
        if (decline) {
            drop(p,ZHUYIN_KEYS,key);
            continue;
        }
        if (!*left && starts_character(s,raw[0],y)) continue;
        const blob *v=get(p,ZHUYIN_KEYS,key);
        evidence e=usage(v);
        if (c->zhuyin_key==KEY_PICKED) {
            char word[17];
            strcpy(word,left);
            strcat(word,y.text);
            if (get(p,TOMBS,word)) continue;
            e=accumulated(e,p->now,0.75);
        } else {
            if (!v || p->now<=e.updated) continue;
            e.updated=p->now;
        }
        putval(p,ZHUYIN_KEYS,key,&e,sizeof e);
    }
    return finish(p,p->serial,NULL);
}
