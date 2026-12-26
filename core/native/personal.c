#include "store.h"
#include "search.h"
#include <math.h>

char *join(const char *a, const char *sep, const char *b) {
    size_t x = strlen(a), y = strlen(sep), z = strlen(b);
    if (x > SIZE_MAX-y || x+y >= SIZE_MAX-z) return NULL;
    char *s = malloc(x+y+z+1);
    if (s) {
        memcpy(s,a,x);
        memcpy(s+x,sep,y);
        memcpy(s+x+y,b,z+1);
    }
    return s;
}

size_t parse_key(const char *key, zc_syllable *input, size_t cap) {
    size_t n = 0;
    while (*key) {
        size_t len = strcspn(key," ");
        if (n >= cap || !len || len >= sizeof(input->text)) return 0;
        input[n] = (zc_syllable){0};
        memcpy(input[n].text,key,len);
        if (!zc_valid(input+n)) return 0;
        ++n;
        key += len;
        if (*key && !*++key) return 0;
    }
    return n;
}

bool rebuild_phrases(zc_personal *p) {
    const blob *order = get(p,ORDER,"");
    size_t n = 0;
    for (size_t i = 0; order && i < order->n; i += strlen(order->data+i)+1) ++n;
    phrase *items = n ? calloc(n,sizeof(*items)) : NULL;
    if (n && !items) return false;
    n = 0;
    for (size_t i = 0; order && i < order->n; i += strlen(order->data+i)+1) {
        const char *word = order->data+i;
        const blob *v = get(p,PHRASES,word);
        if (!v) continue;
        size_t len = parse_key(str(v),items[n].input,MAX_PHRASE);
        if (!len) continue; // 無法用目前音節表查詢的舊資料仍照原樣存回
        items[n].entry = (zc_entry){.surface=word,.bytes=strlen(word),.prw=1,
            .index=zc_system_count(p->lex)+n,.length=(uint8_t)len};
        ++n;
    }
    free(p->phrases);
    p->phrases = items;
    p->nphrases = n;
    return true;
}

bool entry_at(const zc_personal *p, size_t i, zc_entry *e) {
    size_t sys = zc_system_count(p->lex);
    if (i < sys) return zc_system_entry(p->lex,i,e);
    if (i-sys >= p->nphrases) {
        if (!zc_custom_entry(p->custom,i-sys-p->nphrases,e,NULL)) return false;
        e->index=i;
        return true;
    }
    *e = p->phrases[i-sys].entry;
    return true;
}

bool zc_personal_reading(const zc_personal *p, size_t i, size_t pos, zc_syllable *out) {
    if (!p || !out) return false;
    size_t sys = zc_system_count(p->lex);
    if (i < sys) return zc_system_reading(p->lex,i,pos,out);
    if (i-sys >= p->nphrases) {
        const zc_syllable *s;
        zc_entry e;
        if (!zc_custom_entry(p->custom,i-sys-p->nphrases,&e,&s) || pos>=e.length) return false;
        *out=s[pos];
        return true;
    }
    if (pos >= p->phrases[i-sys].entry.length) return false;
    *out = p->phrases[i-sys].input[pos];
    return true;
}

bool reading_key(const zc_personal *p, size_t index, char *key) {
    zc_entry e;
    if (!entry_at(p,index,&e)) return false;
    for (size_t i = 0; i < e.length; ++i) {
        zc_syllable y;
        if (!zc_personal_reading(p,index,i,&y)) return false;
        if (i) *key++ = ' ';
        strcpy(key,y.text);
        key += strlen(y.text);
    }
    return true;
}

size_t entry_index(const zc_personal *p, const char *word, const char *rk) {
    zc_syllable s[UINT8_MAX];
    size_t len = parse_key(rk,s,UINT8_MAX);
    if (!len) return SIZE_MAX;
    zc_range r = zc_system_find(p->lex,s,len,false);
    for (size_t i = r.begin; i < r.end; ++i) {
        zc_entry e;
        zc_system_entry(p->lex,i,&e);
        if (strlen(word) == e.bytes && !memcmp(e.surface,word,e.bytes)) return i;
    }
    return SIZE_MAX;
}

int64_t zc_personal_time(const zc_personal *p, int64_t fallback) {
    return p && p->time_set ? p->now : fallback;
}

bool zc_personal_set_habit_lift(zc_personal *p, double limit) {
    if (!p || !isfinite(limit) || limit<0) return false;
    if (p->habit_lift!=limit) {
        p->habit_lift=limit;
        ++p->revision;
    }
    return true;
}

bool zc_personal_set_type_prior(zc_personal *p, double weight) {
    if (!p || !isfinite(weight) || weight<0) return false;
    if (p->type_prior!=weight) {
        p->type_prior=weight;
        ++p->revision;
    }
    return true;
}

bool zc_personal_set_mu(zc_personal *p, double mu) {
    if (!p || !(mu>=0 && mu<=1)) return false;
    if (p->mu!=mu) {
        p->mu=mu;
        ++p->revision;
    }
    return true;
}

double zc_kappa(const zc_personal *p, zc_entry left) {
    return fmax(1,p->type_prior*(integer(wordval(p,DIVERSITY,left))/1e9));
}

void zc_personal_advance(zc_personal *p, int64_t now) {
    if (!p || now < 0) return;
    p->wall_time=now;
    now = now/HOUR*HOUR;
    if (p->time_set && now <= p->now) return;
    if (p->time_set) {
        double factor = exp2(-(double)(now-p->now)/(30*DAY));
        scale_counts(p,factor);
        for (field f = UNI_RD; f <= BI_RD; ++f) {
            for (node *x = p->fields[f].head; x; x = x->next) {
                for (size_t i = 0; i < x->v->n;) {
                    rd_count c;
                    memcpy(&c,x->v->data+i,sizeof c);
                    c.count *= factor;
                    memcpy(x->v->data+i,&c,sizeof c);
                    i += c.offset;
                }
            }
        }
    }
    ++p->revision;
    p->now = now;
    p->time_set = true;
}

evidence usage(const blob *v) {
    evidence e = {0};
    if (v) memcpy(&e,v->data,sizeof e);
    return e;
}

evidence decayed(evidence e, int64_t now) {
    double elapsed = now > e.updated ? (double)(now-e.updated) : 0;
    e.recent *= exp2(-elapsed/(2*DAY));
    e.lasting *= exp2(-elapsed/(30*DAY));
    if (now/DAY > e.day) {
        e.today = 0;
        e.day = now/DAY;
    }
    if (now > e.updated) e.updated = now;
    return e;
}

evidence accumulated(evidence e, int64_t now, double weight) {
    e = decayed(e,now);
    e.recent = fmin(8,e.recent+weight);
    double extra = fmin(weight,fmax(0,1-e.today));
    e.lasting = fmin(16,e.lasting+extra);
    e.today += extra;
    return e;
}

static bool add_evidence(zc_personal *p, field f, const char *key, double weight) {
    evidence e = accumulated(usage(get(p,f,key)),p->now,weight);
    return putval(p,f,key,&e,sizeof e);
}

bool observe(zc_personal *p, const char *left, const char *w, double weight, bool counts) {
    char *k = join(left,"\t",w);
    if (!k) return false;
    bool ok = add_evidence(p,WORD_EV,w,weight) && add_evidence(p,PAIR_EV,k,weight);
    if (ok && counts)
        ok = addnum(p,UNI,w,weight) && addnum(p,BI,k,weight) && addnum(p,CTX,left,weight) &&
             addnum(p,TOTAL,"",weight) && addnum(p,USES,w,1);
    free(k);
    return ok;
}

bool zc_personal_follow_undo(zc_personal *p, const char *left, const char *w, zc_undo **out) {
    if (out) *out = NULL;
    if (!p || !left || !*left || !w || !*w || strchr(left,'\t') || strchr(w,'\t')) return false;
    if (zc_personal_forgotten(p,w)) return true;
    p->writing = true;
    if (!observe(p,left,w,0.25,true)) p->failed = true;
    return finish(p,p->serial,out);
}

bool zc_personal_follow(zc_personal *p, const char *left, const char *w) {
    return zc_personal_follow_undo(p,left,w,NULL);
}

// 一筆讀音紀錄由 rd_count 與 NUL 結尾的讀音鍵構成，offset 是下一筆的相對位置。
// 詞庫換版後依詞面與讀音重查 index，未收錄的讀音仍參與總量計算。
bool add_reading(zc_personal *p, field f, const char *k, const char *rk, double weight) {
    const blob *v = get(p,f,k);
    size_t n = v ? v->n : 0, i = 0;
    rd_count c = {0};
    bool found = false;
    while (i < n) {
        memcpy(&c,v->data+i,sizeof c);
        int cmp = strcmp(v->data+i+sizeof c,rk);
        if (cmp >= 0) { found = !cmp; break; }
        i += c.offset;
    }
    size_t extra = found ? 0 : sizeof c+strlen(rk)+1;
    char *buf = malloc(n+extra);
    if (!buf) return false;
    if (i) memcpy(buf,v->data,i);
    if (n > i) memcpy(buf+i+extra,v->data+i,n-i);
    if (!found) {
        const char *word = f == BI_RD ? strchr(k,'\t')+1 : k;
        c = (rd_count){0,entry_index(p,word,rk),extra};
        strcpy(buf+i+sizeof c,rk);
    }
    c.count += weight;
    memcpy(buf+i,&c,sizeof c);
    bool ok = putval(p,f,k,buf,n+extra);
    free(buf);
    return ok;
}

bool note_reading(zc_personal *p, const char *left, const char *word, zc_entry e,
                  const char *rk, double weight) {
    bool lower;
    float top = zc_lex_tiers(p->lex,e,&lower);
    char actual[UINT8_MAX*sizeof(zc_syllable)];
    bool same=e.index<zc_lex_count(p->lex) && reading_key(p,e.index,actual) && !strcmp(actual,rk);
    if (lookup(p,READINGS,e,text(rk)) || zc_custom_has_reading(p->custom,e,rk) ||
        e.index>=zc_system_count(p->lex) ||
        (same && !e.correction && e.prw>=top)) {
        if (!lower) return true;
        rk = "=";
    }
    char *key = join(left,"\t",word);
    if (!key) return false;
    bool ok = add_reading(p,UNI_RD,word,rk,weight) && add_reading(p,BI_RD,key,rk,weight);
    free(key);
    return ok;
}

bool manual_pick(zc_personal *p, const char *word, const char *rk, size_t len) {
    char *k = join(word,"\t",rk);
    if (!k) return false;
    bool ok = drop(p,TOMBS,word) && setint(p,READINGS,k,1) &&
              (len != 1 || append_unique(p,PICKED,rk,word));
    free(k);
    return ok;
}

bool confirm_pick(zc_personal *p, const char *w, const char *rk,
                  const zc_syllable *s, size_t len, bool manual) {
    if (len < 2 || (!manual && !p->fields[CONFIRMED].used)) return true;
    char *k = join(w,"\t",rk);
    if (!k) return false;
    const blob *v = get(p,CONFIRMED,k);
    evidence e = usage(v);
    bool ok = true;
    if (manual) e = accumulated(e,p->now,0.75);
    else if (v && p->now > e.updated) e.updated = p->now;
    if (v || manual) ok = putval(p,CONFIRMED,k,&e,sizeof e);
    free(k);
    if (!manual || !ok) return ok;
    zc_range range = zc_system_find(p->lex,s,len,false);
    for (size_t i = range.begin; i < range.end; ++i) {
        zc_entry other;
        zc_system_entry(p->lex,i,&other);
        if (other.bytes == strlen(w) && !memcmp(w,other.surface,other.bytes)) continue;
        if (!lookup(p,CONFIRMED,other,text(rk))) continue;
        k = malloc(other.bytes+strlen(rk)+2);
        if (!k) return false;
        memcpy(k,other.surface,other.bytes);
        k[other.bytes] = '\t';
        strcpy(k+other.bytes+1,rk);
        e = decayed(usage(get(p,CONFIRMED,k)),p->now);
        e.lasting = fmax(0,e.lasting-0.75);
        ok = putval(p,CONFIRMED,k,&e,sizeof e);
        free(k);
        if (!ok) return false;
    }
    return true;
}

bool zc_adapted(const zc_personal *p) {
    return p && (p->fields[UNI].used || p->fields[BI].used);
}

static uint64_t reading_value(const zc_personal *p, field f, zc_entry e) {
    if (!p || !p->fields[f].used) return 0;
    char rk[UINT8_MAX*sizeof(zc_syllable)];
    return reading_key(p,e.index,rk) ? integer(lookup(p,f,e,text(rk))) : 0;
}

bool is_manual(const zc_personal *p, zc_entry e) { return reading_value(p,READINGS,e) != 0; }
bool is_rejected(const zc_personal *p, zc_entry e) {
    return e.correction && reading_value(p,REJECTS,e) >= 2;
}

void zc_adjust(const zc_personal *p, zc_entry *e) {
    if (!p || e->prw==1) return;
    if (is_manual(p,*e)) { e->prw=1; return; }
    if (!e->correction && e->length<=ZC_CUSTOM_LENGTH && zc_custom_has(p->custom,*e)) {
        char rk[ZC_CUSTOM_LENGTH*sizeof(zc_syllable)];
        if (reading_key(p,e->index,rk) && zc_custom_has_reading(p->custom,*e,rk)) e->prw=1;
    }
}

bool zc_has_context(const zc_personal *p, zc_entry left) {
    return number(wordval(p,CTX,left)) > 0;
}

bool zc_observed(const zc_personal *p, zc_entry left, zc_entry w) {
    return number(lookup(p,BI,left,w)) > 0;
}

double zc_evidence(const zc_personal *p, zc_entry left, zc_entry w) {
    if (!p) return 0;
    evidence local = decayed(usage(lookup(p,PAIR_EV,left,w)),p->now);
    evidence global = decayed(usage(wordval(p,WORD_EV,w)),p->now);
    return local.recent + local.lasting + fmin(2,0.25*fmax(0,global.lasting-local.lasting));
}

double zc_personal_total(const zc_personal *p) {
    return number(get(p,TOTAL,""));
}

zc_usage zc_personal_usage(const zc_personal *p, const char *left, const char *word) {
    if (!p || !word || !*word) return (zc_usage){0};
    zc_entry l = left && *left ? text(left) : zc_bos(), w = text(word);
    evidence e = decayed(usage(get(p,WORD_EV,word)),p->now);
    return (zc_usage){number(get(p,UNI,word)),number(lookup(p,BI,l,w)),number(wordval(p,CTX,l)),
                      zc_personal_total(p),zc_evidence(p,l,w),e.recent+e.lasting};
}

static double portion(const zc_personal *p, const blob *v, double total, zc_entry e) {
    bool minor = e.length == 1 && !e.correction && e.prw <= 0.1f;
    if (!v || !total) return minor ? 0 : total;
    bool lower;
    bool top = !minor && !e.correction && e.prw >= zc_lex_tiers(p->lex,e,&lower);
    double sum = 0, mine = 0;
    for (size_t i = 0; i < v->n;) {
        rd_count c;
        memcpy(&c,v->data+i,sizeof c);
        const char *rk = v->data+i+sizeof c;
        sum += c.count;
        if (c.index == e.index || (top && !strcmp(rk,"="))) mine += c.count;
        i += c.offset;
    }
    if (sum > total) return mine*total/sum;
    return minor ? mine : mine+(total-sum);
}

double zc_probability(const zc_personal *p, zc_entry left, zc_entry w,
                      double uni, double bi, bool specific, double *prior) {
    if (p && p->start_mu && left.bytes==3 && !memcmp(left.surface,"<s>",3)) {
        double start=p->start_mu*bi+(1-p->start_mu)*uni;
        if (prior) *prior = start;
        return start;
    }
    if (prior) *prior = zc_model_prob(p,uni,bi);
    if (!zc_adapted(p)) return zc_model_prob(p,uni,bi);
    double cu = number(wordval(p,UNI,w));
    if (specific && cu) cu = portion(p,wordval(p,UNI_RD,w),cu,w);
    double base = zc_model_prob(p,(cu+10000*uni)/(number(get(p,TOTAL,""))+10000),bi);
    double ctx = number(wordval(p,CTX,left));
    if (!ctx) return base;
    double k = zc_kappa(p,left);
    if (prior) *prior = *prior*k/(ctx+k);
    double cb = number(lookup(p,BI,left,w));
    if (specific && cb) cb = portion(p,lookup(p,BI_RD,left,w),cb,w);
    return (cb+k*base)/(ctx+k);
}

double zc_reading_lift(const zc_personal *p, const zc_lm *lm, const zc_syllable *input,
                       zc_entry e) {
    if (!p || !p->habit_lift || !p->fields[CONFIRMED].used || e.length < 2 || e.length > 8) return 0;
    char rk[8*sizeof(zc_syllable)];
    if (!reading_key(p,e.index,rk)) return 0;
    const blob *v = lookup(p,CONFIRMED,e,text(rk));
    if (!v) return 0;
    double used = decayed(usage(wordval(p,WORD_EV,e)),p->now).lasting;
    double strength = decayed(usage(v),p->now).lasting+0.6*used;
    if (strength < 2.4 || used <= 0) return 0;
    double rival = 0, strongest = 0;
    zc_range range = zc_system_find(p->lex,input,e.length,false);
    for (size_t i = range.begin; i < range.end; ++i) {
        zc_entry other;
        zc_system_entry(p->lex,i,&other);
        if (other.correction || i == e.index) continue;
        rival += decayed(usage(wordval(p,WORD_EV,other)),p->now).lasting;
        strongest = fmax(strongest,zc_lm_uni(lm,zc_lm_entry_id(lm,other)));
    }
    // 習慣只看原始詞頻，與自訂詞的機率下限無關。
    if (zc_lm_uni(lm,zc_lm_entry_id(lm,e)) > 3*strongest) return 0;
    double share = (used/(used+rival)-0.5)/(0.8-0.5);
    return p->habit_lift*fmin(1,strength/2.6)*fmin(1,fmax(0,share));
}
