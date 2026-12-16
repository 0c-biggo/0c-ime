#include "store.h"
#include <math.h>

bool english(const char *w, char normalized[49]) {
    size_t n = strlen(w);
    if (n < 3 || n > 48) return false;
    for (size_t i = 0; i < n; ++i) {
        char c = w[i];
        if (c >= 'A' && c <= 'Z') c += 'a'-'A';
        if (!(c >= 'a' && c <= 'z') && !(i && (c == '_' || (c >= '0' && c <= '9')))) return false;
        normalized[i] = c;
    }
    normalized[n] = 0;
    return true;
}

static english_record english_at(const blob *v, int64_t now) {
    english_record e;
    memcpy(&e,v->data,sizeof e);
    if (now > e.updated) {
        double elapsed = (double)(now-e.updated);
        e.confirmed *= exp2(-elapsed/(90*DAY));
        e.days *= exp2(-elapsed/(180*DAY));
        e.usage *= exp2(-elapsed/(30*DAY));
        e.updated = now;
        if (now/DAY > e.day) { e.day = now/DAY; e.daily = 0; }
    }
    return e;
}

bool zc_english_lookup(const zc_personal *p, const char *word, zc_english_info *out) {
    char key[49];
    if (!out) return false;
    *out = (zc_english_info){0};
    if (!p || !word || !english(word,key) || zc_personal_forgotten(p,key)) return false;
    const blob *v = get(p,ENGLISH,key);
    if (!v) return false;
    english_record e = english_at(v,p->now);
    strcpy(out->text,e.text);
    out->confirmed = e.confirmed;
    out->days = e.days;
    out->usage = e.usage;
    out->suspicious = e.suspicious;
    out->known = e.suspicious ? e.confirmed >= 7.5 && e.days >= 3.5 :
                                e.confirmed >= 2.5 && e.days >= 1.5;
    return true;
}

typedef struct { const char *key; double strength; } observation;

static int weakest(const void *a, const void *b) {
    const observation *x = a, *y = b;
    if (x->strength != y->strength) return x->strength > y->strength ? 1 : -1;
    return strcmp(x->key,y->key);
}

bool bound_english(zc_personal *p) {
    table *t = p->fields+ENGLISH;
    observation *xs = t->used > 1024 ? calloc(t->used,sizeof(*xs)) : NULL;
    if (t->used > 1024 && !xs) return false;
    size_t n = 0;
    for (node *x = t->head, *next; x; x = next) {
        next = x->next;
        if (!x->v) continue;
        if (zc_personal_forgotten(p,x->key)) {
            drop(p,ENGLISH,x->key);
        } else if (xs) {
            english_record e = english_at(x->v,p->now);
            xs[n++] = (observation){x->key,e.confirmed+e.days+0.1*e.usage};
        }
    }
    if (n > 1024) {
        qsort(xs,n,sizeof(*xs),weakest);
        for (size_t i = 0; i < n-1024; ++i) drop(p,ENGLISH,xs[i].key);
    }
    free(xs);
    return !p->failed;
}

bool zc_personal_english(zc_personal *p, const zc_english_commit *events, size_t count) {
    if (!p || (!events && count) || count > SIZE_MAX/sizeof(*events)) return false;
    char seen[64][49];
    size_t n = 0;
    p->writing = true;
    for (size_t i = 0; i < count && n < 64 && !p->failed; ++i) {
        zc_english_commit event = events[i];
        char key[49];
        if (!event.text || !english(event.text,key)) continue;
        size_t j = 0;
        while (j < n && strcmp(key,seen[j])) ++j;
        if (j < n) continue;
        strcpy(seen[n++],key);
        if (zc_personal_forgotten(p,key)) {
            if (!event.explicit_pick || event.assisted) continue;
            drop(p,TOMBS,key);
        }
        const blob *v = get(p,ENGLISH,key);
        if (!v && event.assisted) continue;
        english_record e = v ? english_at(v,p->now) :
                            (english_record){.updated=p->now,.day=p->now/DAY};
        if (!event.assisted) {
            strcpy(e.text,event.text);
            e.suspicious |= event.suspicious;
            if (e.daily < 2) {
                if (!e.daily) e.days = fmin(16,e.days+1);
                e.confirmed = fmin(32,e.confirmed+1);
                ++e.daily;
            }
        }
        e.usage = fmin(16,e.usage+(event.assisted ? 0.25 : 1));
        putval(p,ENGLISH,key,&e,sizeof e);
    }
    if (p->fields[ENGLISH].used > 1024 && !bound_english(p)) p->failed = true;
    return finish(p,p->serial,NULL);
}

static int oldest(const void *a, const void *b) {
    const cue *x = a, *y = b;
    if (x->count.updated != y->count.updated) return x->count.updated > y->count.updated ? 1 : -1;
    return strcmp(x->key,y->key);
}

bool save_habit(zc_personal *p, const char *key, const habit *h, cue *items, size_t n) {
    if (n > 256) {
        qsort(items,n,sizeof(*items),oldest);
        items += n-256;
        n = 256;
    }
    size_t bytes = sizeof(habit)+n*sizeof(saved_cue);
    for (size_t i = 0; i < n; ++i) bytes += strlen(items[i].key)+1;
    habit *out = calloc(1,bytes);
    if (!out) return false;
    out->all = h->all;
    out->serial = h->serial;
    out->has_cues = h->has_cues;
    out->n = n;
    size_t offset = sizeof(habit)+n*sizeof(saved_cue);
    for (size_t i = 0; i < n; ++i) {
        out->cues[i] = (saved_cue){items[i].count,offset};
        strcpy((char *)out+offset,items[i].key);
        offset += strlen(items[i].key)+1;
    }
    bool ok = putval(p,PRONOUNS,key,out,bytes);
    free(out);
    return ok;
}

static const habit *habit_for(const zc_personal *p, const char *key) {
    const blob *v = get(p,PRONOUNS,key);
    return v ? (const habit *)v->data : NULL;
}

static double share(pronoun_count c) {
    return c.variant+c.neutral ? c.variant/(c.variant+c.neutral) : 0;
}

bool zc_pronoun_variant(const zc_personal *p, const char *key, const char *const *cues, size_t n) {
    if (!key || (!cues && n)) return false;
    const habit *h = habit_for(p,key);
    if (!h) return false;
    bool variant = h->all.manual_variant >= 5 && share(h->all) >= 0.8;
    for (size_t i = 0; i < h->n; ++i) {
        const char *s = (const char *)h+h->cues[i].offset;
        for (size_t j = 0; j < n; ++j) {
            if (!cues[j] || strcmp(s,cues[j])) continue;
            pronoun_count c = h->cues[i].count;
            if (c.last < 0) return false;
            if (c.manual_variant >= 2 && share(c) >= 2.0/3) variant = true;
            break;
        }
    }
    return variant;
}

static void count_use(pronoun_count *c, bool variant, bool manual) {
    double w = manual ? 1 : 0.25;
    if (variant) c->variant += w;
    else c->neutral += w;
    if (manual) {
        c->last = variant ? 1 : -1;
        if (variant) ++c->manual_variant;
        else ++c->manual_neutral;
    }
    if (c->variant+c->neutral > 40) {
        c->variant /= 2;
        c->neutral /= 2;
        c->manual_variant /= 2;
        c->manual_neutral /= 2;
    }
}

// 一個位置前後六個音節，分段不重疊，最多十二個鄰詞。
static bool note_site(zc_personal *p, const char *key, bool variant, bool manual,
                      const char *const *cues, size_t n) {
    const habit *old = habit_for(p,key);
    habit h = {.has_cues=true};
    cue items[256+12];
    size_t used = 0;
    if (old) {
        h.serial = old->serial;
        h.all = old->all;
        for (; used < old->n; ++used)
            items[used] = (cue){(const char *)old+old->cues[used].offset,old->cues[used].count};
    }
    bool create = manual && (variant || zc_pronoun_variant(p,key,NULL,0));
    ++h.serial;
    count_use(&h.all,variant,manual);
    for (size_t i = 0; i < n; ++i) {
        size_t j = 0;
        while (j < used && strcmp(items[j].key,cues[i])) ++j;
        if (j == used) {
            if (!create) continue;
            items[used++] = (cue){.key=cues[i]};
        }
        count_use(&items[j].count,variant,manual);
        items[j].count.updated = h.serial;
    }
    return save_habit(p,key,&h,items,used);
}

static const char *const neutral[] = {"他","你"}, *const variant[] = {"她","妳"};

static bool sites(zc_personal *learn, const zc_personal *p, const segment *path, size_t n, const zc_entry *locks,
                  const segment *probe) {
    for (size_t i=probe ? n : 0; i<n+(probe!=NULL); ++i) {
        segment g=probe ? *probe : path[i];
        if (g.source == ZC_SKIP || (!learn && g.source != ZC_PASSIVE)) continue;
        size_t pos = g.start;
        for (char *at = g.word; *at; ++at) {
            if ((*at & 0xc0) == 0x80) continue;
            size_t index = pos++;
            if (locks && index < g.end && locks[index].bytes) continue;
            for (size_t k = 0; k < 2; ++k) {
                bool v = !strncmp(at,variant[k],3);
                if (!v && strncmp(at,neutral[k],3)) continue;
                const char *swap = v ? neutral[k] : variant[k];
                if (g.e.bytes > 3) {
                    char *other = join(g.word,"","");
                    if (!other) return false;
                    memcpy(other+(at-g.word),swap,3);
                    bool valid = zc_lex_has(p->lex,text(other));
                    free(other);
                    if (!valid) continue;
                }
                const char *cues[12];
                size_t count = 0;
                bool ok = true;
                for (size_t j = 0; j < n && count < 12; ++j) {
                    segment x = path[j];
                    if (probe && g.start<x.end && x.start<g.end) continue;
                    if (j == i || x.source == ZC_SKIP || x.end+6 <= index || x.start > index+6) continue;
                    char *word = join(x.word,"","");
                    if (!word) { ok = false; break; }
                    size_t chars = 0;
                    for (char *s = word; *s; ++s) {
                        if ((*s & 0xc0) == 0x80) continue;
                        ++chars;
                        for (size_t r = 0; r < 2; ++r)
                            if (!strncmp(s,variant[r],3)) memcpy(s,neutral[r],3);
                    }
                    size_t a = 0;
                    while (a < count && strcmp(word,cues[a])) ++a;
                    if (chars < 2 || a < count) free(word);
                    else cues[count++] = word;
                }
                if (ok && learn) ok = note_site(learn,neutral[k],v,g.source == ZC_MANUAL && !g.suggested,cues,count);
                else if (ok && zc_pronoun_variant(p,neutral[k],cues,count) != v) memcpy(at,swap,3);
                for (size_t j = 0; j < count; ++j) free((void *)cues[j]);
                if (!ok || probe) return ok;
            }
        }
    }
    return true;
}

bool probe_pronoun(const zc_personal *p, const segment *path, size_t n, size_t at, size_t len, char *word) {
    segment probe={.start=at,.end=at+len,.word=word,.e=text(word),.source=ZC_PASSIVE};
    return sites(NULL,p,path,n,NULL,&probe);
}

bool learn_pronouns(zc_personal *p, const segment *path, size_t n) { return sites(p,p,path,n,NULL,NULL); }
bool show_pronouns(const zc_personal *p, segment *path, size_t n, const zc_entry *locks) {
    return sites(NULL,p,path,n,locks,NULL);
}
