// 對應 core/personal.Store。JSON 編解碼只操作宿主提供的位元組。
#include "store.h"
#include "third_party/yyjson/yyjson.h"
#include <math.h>

typedef yyjson_val json;
typedef yyjson_mut_val val;
typedef yyjson_mut_doc doc;

static const char *const names[] = {
    [UNI]="Uni", [BI]="Bi", [CTX]="Ctx", [USES]="Uses", [TOTAL]="Total",
    [UNI_RD]="UniReadings", [BI_RD]="BiReadings", [WORD_EV]="EvidenceByWord",
    [PAIR_EV]="EvidenceByContext", [CONFIRMED]="Confirmed", [PICKED]="Picked",
    [SEEN]="PhraseSeen", [PHRASES]="Phrases", [ORDER]="PhraseOrder",
    [TOMBS]="Tombstones", [READINGS]="Readings", [REJECTS]="Rejects",
    [CORRECTIONS]="Corrections", [ENGLISH]="English", [PRONOUNS]="Pronouns",
    [ZHUYIN_KEYS]="ZhuyinKeys"
};

static const char *string_of(json *v) {
    const char *s = yyjson_get_str(v);
    return s && strlen(s) == yyjson_get_len(v) ? s : NULL;
}

static bool timestamp(json *v, int64_t *out) {
    if (v && (!yyjson_is_uint(v) || yyjson_get_uint(v) > INT64_MAX)) return false;
    *out = (int64_t)yyjson_get_uint(v);
    return true;
}

static bool read_ev(json *v, evidence *e) {
    if (!v) return true;
    json *recent = yyjson_obj_get(v,"Short"), *lasting = yyjson_obj_get(v,"Long");
    json *today = yyjson_obj_get(v,"DayWeight");
    if (!yyjson_is_obj(v) || (recent && !yyjson_is_num(recent)) ||
        (lasting && !yyjson_is_num(lasting)) || (today && !yyjson_is_num(today))) return false;
    e->recent = yyjson_get_num(recent);
    e->lasting = yyjson_get_num(lasting);
    e->today = yyjson_get_num(today);
    return timestamp(yyjson_obj_get(v,"Updated"),&e->updated) &&
           timestamp(yyjson_obj_get(v,"Day"),&e->day);
}

static bool read_correction(zc_personal *p, const char *key, json *v) {
    if (!yyjson_is_obj(v)) return false;
    const char *parts[6];
    const char *fields[] = {"Reading","Left","Right","Word","LeftWord","RightWord"};
    for (int i = 0; i < 6; ++i) {
        json *item = yyjson_obj_get(v,fields[i]);
        parts[i] = item ? string_of(item) : "";
        if (!parts[i]) return false;
    }
    const char *a = strchr(key,'\t'), *b = a ? strchr(a+1,'\t') : NULL;
    if (!b || strlen(parts[0]) != (size_t)(a-key) || memcmp(parts[0],key,a-key) ||
        strlen(parts[1]) != (size_t)(b-a-1) || memcmp(parts[1],a+1,b-a-1) ||
        strcmp(parts[2],b+1) || strlen(parts[3]) > 4*MAX_CORRECTION) return false;
    size_t bytes = sizeof(correction)+strlen(key)+strlen(parts[4])+strlen(parts[5])+3;
    correction *c = calloc(1,bytes);
    if (!c) { p->failed = true; return false; }
    char *tail = (char *)(c+1);
    strcpy(tail,key);
    tail += strlen(key)+1;
    strcpy(tail,parts[4]);
    strcpy(tail+strlen(parts[4])+1,parts[5]);
    strcpy(c->word,parts[3]);
    json *serial = yyjson_obj_get(v,"Serial");
    c->serial = yyjson_get_uint(serial);
    bool ok = (!serial || yyjson_is_uint(serial)) &&
              timestamp(yyjson_obj_get(v,"Updated"),&c->updated) &&
              read_ev(yyjson_obj_get(v,"Usage"),&c->usage) && putval(p,CORRECTIONS,key,c,bytes);
    free(c);
    return ok;
}

static bool real_field(json *obj, const char *key, double *out) {
    json *v = yyjson_obj_get(obj,key);
    if (v && !yyjson_is_num(v)) return false;
    *out = yyjson_get_num(v);
    return true;
}

static bool read_english(zc_personal *p, const char *key, json *obj) {
    english_record e = {0};
    char normalized[49];
    json *day = yyjson_obj_get(obj,"DayConfirmed"), *flag = yyjson_obj_get(obj,"Suspicious");
    json *word = yyjson_obj_get(obj,"Text");
    const char *s = string_of(word);
    if (!yyjson_is_obj(obj) || (word && !s) || (day && !yyjson_is_int(day)) ||
        (flag && !yyjson_is_bool(flag)) || !real_field(obj,"Confirmed",&e.confirmed) ||
        !real_field(obj,"Days",&e.days) || !real_field(obj,"Usage",&e.usage) ||
        !timestamp(yyjson_obj_get(obj,"Updated"),&e.updated) ||
        !timestamp(yyjson_obj_get(obj,"Day"),&e.day)) return false;
    if (!s || !english(s,normalized) || strcmp(normalized,key) || yyjson_get_uint(day) > 2 ||
        e.confirmed < 0 || e.confirmed > 32 || e.days < 0 || e.days > 16 ||
        e.usage < 0 || e.usage > 16) return true;
    e.daily = (unsigned)yyjson_get_uint(day);
    e.suspicious = yyjson_get_bool(flag);
    strcpy(e.text,s);
    return putval(p,ENGLISH,key,&e,sizeof e);
}

static bool read_count(json *v, pronoun_count *c) {
    if (!v) return true;
    json *last = yyjson_obj_get(v,"LastManual"), *id = yyjson_obj_get(v,"Updated");
    if (!yyjson_is_obj(v) || (last && !yyjson_is_int(last)) || (id && !yyjson_is_uint(id)) ||
        yyjson_get_sint(last) < -1 || yyjson_get_sint(last) > 1) return false;
    c->last = (int)yyjson_get_sint(last);
    c->updated = yyjson_get_uint(id);
    return real_field(v,"Variant",&c->variant) && real_field(v,"Neutral",&c->neutral) &&
           real_field(v,"ManualVariant",&c->manual_variant) && real_field(v,"ManualNeutral",&c->manual_neutral);
}

static bool read_habit(zc_personal *p, const char *key, json *obj) {
    json *id = yyjson_obj_get(obj,"Serial"), *cues = yyjson_obj_get(obj,"Cues");
    habit h = {.serial=yyjson_get_uint(id),.has_cues=yyjson_is_obj(cues)};
    if (!yyjson_is_obj(obj) || (id && !yyjson_is_uint(id)) ||
        (cues && !h.has_cues && !yyjson_is_null(cues)) ||
        !read_count(yyjson_obj_get(obj,"All"),&h.all)) return false;
    size_t i,n = yyjson_obj_size(cues);
    cue *items = n ? calloc(n,sizeof(*items)) : NULL;
    if (n && !items) { p->failed = true; return false; }
    json *k,*v;
    yyjson_obj_foreach(cues,i,n,k,v) {
        items[i].key = string_of(k);
        if (!items[i].key || !read_count(v,&items[i].count)) { free(items); return false; }
    }
    bool ok = save_habit(p,key,&h,items,n);
    free(items);
    return ok;
}

static val *write_count(doc *d, pronoun_count c) {
    val *v = yyjson_mut_obj(d);
    if (!yyjson_mut_obj_add_real(d,v,"Variant",c.variant) ||
        !yyjson_mut_obj_add_real(d,v,"Neutral",c.neutral) ||
        !yyjson_mut_obj_add_real(d,v,"ManualVariant",c.manual_variant) ||
        !yyjson_mut_obj_add_real(d,v,"ManualNeutral",c.manual_neutral) ||
        !yyjson_mut_obj_add_sint(d,v,"LastManual",c.last) ||
        !yyjson_mut_obj_add_uint(d,v,"Updated",c.updated)) return NULL;
    return v;
}

static bool read_item(zc_personal *p, field f, const char *k, json *v) {
    size_t i, count;
    json *key, *value;
    const char *s;
    if ((f == BI || f == BI_RD || f == PAIR_EV || f == READINGS || f == REJECTS || f == CONFIRMED)
        && !strchr(k,'\t')) return false;
    switch (f) {
    case UNI: case BI: case CTX: case USES: case TOTAL:
        return yyjson_is_num(v) && setnum(p,f,k,yyjson_get_num(v));
    case UNI_RD: case BI_RD:
        if (!yyjson_is_obj(v)) return false;
        yyjson_obj_foreach(v,i,count,key,value) {
            s = string_of(key);
            if (!s || !yyjson_is_num(value)) return false;
            double x = yyjson_get_num(value);
            if (*s && x > 0 && !add_reading(p,f,k,s,x)) return false;
        }
        return true;
    case ENGLISH: return read_english(p,k,v);
    case PRONOUNS: return read_habit(p,k,v);
    case PAIR_EV: case WORD_EV: case CONFIRMED: case ZHUYIN_KEYS: {
        evidence e = {0};
        return read_ev(v,&e) && putval(p,f,k,&e,sizeof e);
    }
    case READINGS: case TOMBS:
        return yyjson_is_bool(v) && setint(p,f,k,yyjson_get_bool(v));
    case SEEN: case REJECTS:
        return yyjson_is_uint(v) && yyjson_get_uint(v) <= INT64_MAX && setint(p,f,k,yyjson_get_uint(v));
    case CORRECTIONS: return read_correction(p,k,v);
    case PHRASES:
        s = string_of(v);
        return s && putval(p,f,k,s,strlen(s)+1);
    case ORDER: case PICKED: {
        if (yyjson_is_null(v)) return true;
        if (!yyjson_is_arr(v)) return false;
        size_t n = 0;
        yyjson_arr_foreach(v,i,count,value) {
            if (!string_of(value)) return false;
            n += yyjson_get_len(value)+1;
        }
        if (!n) return putval(p,f,k,"",0);
        char *buf = malloc(n);
        if (!buf) { p->failed = true; return false; }
        char *pos = buf;
        yyjson_arr_foreach(v,i,count,value) {
            strcpy(pos,string_of(value));
            pos += yyjson_get_len(value)+1;
        }
        bool ok = putval(p,f,k,buf,n);
        free(buf);
        return ok;
    }
    default: {
        // 其他模組的設定、最近使用項目及未移植的證據，保存完整 JSON 值。
        char *raw = yyjson_val_write(v,0,NULL);
        if (!raw) { p->failed = true; return false; }
        bool ok = putval(p,f,k,raw,strlen(raw)+1);
        free(raw);
        return ok;
    }
    }
}

static int by_serial(const void *a, const void *b) {
    const node *x = *(const node *const *)a, *y = *(const node *const *)b;
    uint64_t i = ((const correction *)x->v->data)->serial;
    uint64_t j = ((const correction *)y->v->data)->serial;
    return i != j ? (i > j ? 1 : -1) : strcmp(x->key,y->key);
}

static bool seed_confirmed(zc_personal *p) {
    size_t n = p->fields[CORRECTIONS].used;
    if (!n) return true;
    node **order = calloc(n,sizeof(*order));
    if (!order) return false;
    size_t i = 0;
    for (node *x = p->fields[CORRECTIONS].head; x; x = x->next) order[i++] = x;
    qsort(order,n,sizeof(*order),by_serial);
    bool ok = true;
    for (i = 0; i < n && ok; ++i) {
        const correction *c = (const correction *)order[i]->v->data;
        const char *rk = order[i]->key, *tab = strchr(rk,'\t');
        if (!memchr(rk,' ',tab-rk)) continue;
        char *k = join(c->word,"\t",rk);
        if (!k) { ok = false; break; }
        k[strlen(c->word)+1+(tab-rk)] = 0;
        evidence e = accumulated(usage(get(p,CONFIRMED,k)),c->updated,0.75);
        ok = putval(p,CONFIRMED,k,&e,sizeof e);
        free(k);
    }
    free(order);
    return ok;
}

static bool read_recent(recent_list *list, json *order, json *stats, bool symbols) {
    bool missing=!stats || yyjson_is_null(stats);
    if ((order && !yyjson_is_null(order) && !yyjson_is_arr(order)) ||
        (!missing && !yyjson_is_obj(stats))) return false;
    size_t limit=symbols ? SYMBOL_LIMIT : EMOJI_LIMIT;
    size_t i,n;
    json *v,*k;
    yyjson_arr_foreach(order,i,n,v) {
        if (yyjson_is_null(v)) continue;
        const char *word=string_of(v);
        if (!word) return false;
        if (list->count==limit) continue;
        const char *fixed=zc_palette_find(word,symbols,NULL,NULL);
        if (!fixed) continue;
        size_t j=0;
        while (j<list->count && list->items[j].word!=fixed) ++j;
        if (j==list->count) list->items[list->count++].word=fixed;
    }
    bool scored=false;
    yyjson_obj_foreach(stats,i,n,k,v) {
        if (yyjson_is_null(v)) continue;
        json *score=yyjson_obj_get(v,"s"), *at=yyjson_obj_get(v,"t");
        if (!yyjson_is_obj(v) || (score && !yyjson_is_num(score)) ||
            (at && !yyjson_is_sint(at) && (!yyjson_is_uint(at) || yyjson_get_uint(at)>INT64_MAX))) return false;
        if (yyjson_get_num(score)<=0) continue;
        for (size_t j=0; j<list->count; ++j) {
            if (!yyjson_equals_str(k,list->items[j].word)) continue;
            list->items[j].score=yyjson_get_num(score);
            list->items[j].at=yyjson_get_sint(at);
            scored=true;
            break;
        }
    }
    // 舊版只有順序。符號在清理掉所有無效分數後也要重建初始分數。
    if (missing || (symbols && !scored))
        for (size_t j=0; j<list->count; ++j)
            list->items[j].score=1+(double)(list->count-j)/(list->count+1);
    return true;
}

static bool write_recent(doc *d, val *root, const recent_list *list, const char *order, const char *stats) {
    if (!list->count) return true;
    val *a=yyjson_mut_obj_add_arr(d,root,order);
    val *m=yyjson_mut_obj_add_obj(d,root,stats);
    if (!a || !m) return false;
    for (size_t i=0; i<list->count; ++i) {
        recent_item x=list->items[i];
        if (!yyjson_mut_arr_add_str(d,a,x.word)) return false;
        if (!x.score) continue;
        val *st=yyjson_mut_obj_add_obj(d,m,x.word);
        if (!st || !yyjson_mut_obj_add_real(d,st,"s",x.score) ||
            (x.at && !yyjson_mut_obj_add_sint(d,st,"t",x.at))) return false;
    }
    return true;
}

static bool read_fields(zc_personal *p, json *root, uint64_t format) {
    size_t i,n,j,m;
    json *key,*obj,*k,*v;
    json *recent[4]={0};
    const char *const fields[]={"EmojiRecent","EmojiStats","SymbolRecent","SymbolStats"};
    bool seen[EXTRA] = {false};
    yyjson_obj_foreach(root,i,n,key,obj) {
        const char *name = string_of(key);
        if (!name) return false;
        if (!strcmp(name,"Format")) continue;
        size_t slot=0;
        while (slot<4 && strcmp(name,fields[slot])) ++slot;
        if (slot<4) {
            if (recent[slot]) return false;
            recent[slot]=obj;
            continue;
        }
        if (!strcmp(name,"PaletteTab") && !yyjson_is_null(obj)) {
            const char *tab=string_of(obj);
            if (!tab) return false;
            if (!strcmp(tab,"emoji")) p->palette_tab="emoji";
            if (!strcmp(tab,"kaomoji")) p->palette_tab="kaomoji";
            if (!strcmp(tab,"phrases")) p->palette_tab="phrases";
            if (p->palette_tab) continue;
        }
        if (!strcmp(name,"Time")) {
            if (!timestamp(obj,&p->now)) return false;
        } else if (!strcmp(name,"TimeSet")) {
            if (!yyjson_is_bool(obj)) return false;
            p->time_set = yyjson_get_bool(obj);
        } else if (!strcmp(name,"CorrectionSerial")) {
            if (!yyjson_is_uint(obj)) return false;
            p->serial = yyjson_get_uint(obj);
        } else {
            field f = UNI;
            while (f < EXTRA && strcmp(name,names[f])) ++f;
            if (f == EXTRA) {
                if (get(p,EXTRA,name) || !read_item(p,EXTRA,name,obj)) return false;
                continue;
            }
            if (seen[f]) return false;
            seen[f] = true;
            if (yyjson_is_null(obj)) continue;
            if (f == ORDER || f == TOTAL) {
                if (!read_item(p,f,"",obj)) return false;
                continue;
            }
            if (!yyjson_is_obj(obj)) return false;
            yyjson_obj_foreach(obj,j,m,k,v) {
                const char *s = string_of(k);
                if (!s || get(p,f,s) || !read_item(p,f,s,v)) return false;
            }
        }
    }
    for (field f = UNI_RD; f <= BI_RD; ++f) {
        for (node *x = p->fields[f].head, *next; x; x = next) {
            next = x->next;
            if (!get(p,f == UNI_RD ? UNI : BI,x->key)) drop(p,f,x->key);
        }
    }
    if (!read_recent(&p->emoji,recent[0],recent[1],false) ||
        !read_recent(&p->symbols,recent[2],recent[3],true)) return false;
    if (!bound_english(p) || !rebuild_phrases(p) || (format < 6 && !seed_confirmed(p))) p->failed = true;
    return !p->failed;
}

zc_store_status zc_personal_load(zc_personal *p, const char *data, size_t size) {
    if (!p) return ZC_STORE_INVALID;
    p->blocked = ZC_STORE_INVALID;
    if (!data || !size) return p->blocked;
    yyjson_doc *d = yyjson_read(data,size,0);
    if (!d) return p->blocked;
    json *root = yyjson_doc_get_root(d);
    uint64_t format = 0;
    bool seen = false;
    if (!yyjson_is_obj(root)) goto done;
    size_t i,n;
    json *key,*v;
    yyjson_obj_foreach(root,i,n,key,v) {
        const char *s = string_of(key);
        if (!s) goto done;
        // Go encoding/json 也接受欄位名的大小寫變形，不能藉此繞過新版保護。
        if (strlen(s) != 6 || strspn(s,"FfOoRrMmAaTt") != 6) continue;
        size_t j = 0;
        while (j < 6 && (s[j] | 32) == "format"[j]) ++j;
        if (j != 6) continue;
        if (!yyjson_is_uint(v)) goto done;
        format = yyjson_get_uint(v);
        if (format > ZC_STORE_FORMAT) { p->blocked = ZC_STORE_NEWER; goto done; }
        if (seen || strcmp(s,"Format")) goto done;
        seen = true;
    }
    zc_personal *next = zc_personal_new(p->lex);
    if (!next) { p->blocked = ZC_STORE_NOMEM; goto done; }
    next->custom=p->custom;
    if (read_fields(next,root,format)) {
        next->owned_custom=p->owned_custom;
        next->wall_time=p->wall_time;
        next->habit_lift=p->habit_lift;
        next->type_prior=p->type_prior;
        next->mu=p->mu;
        clear_personal(p);
        *p = *next;
        free(next);
    } else {
        if (next->failed) p->blocked = ZC_STORE_NOMEM;
        zc_personal_free(next);
    }
done:
    yyjson_doc_free(d);
    return p->blocked;
}

static val *write_ev(doc *d, evidence e) {
    val *v = yyjson_mut_obj(d);
    if (!yyjson_mut_obj_add_real(d,v,"Short",e.recent) ||
        !yyjson_mut_obj_add_real(d,v,"Long",e.lasting) ||
        !yyjson_mut_obj_add_real(d,v,"DayWeight",e.today) ||
        !yyjson_mut_obj_add_sint(d,v,"Updated",e.updated) ||
        !yyjson_mut_obj_add_sint(d,v,"Day",e.day)) return NULL;
    return v;
}

static val *write_item(doc *d, field f, const blob *v) {
    switch (f) {
    case UNI: case BI: case CTX: case USES: case TOTAL: return yyjson_mut_real(d,number(v));
    case READINGS: case TOMBS: return yyjson_mut_bool(d,integer(v) != 0);
    case REJECTS: case SEEN: return yyjson_mut_uint(d,integer(v));
    case ENGLISH: {
        const english_record *e = (const english_record *)v->data;
        val *obj = yyjson_mut_obj(d);
        if (!yyjson_mut_obj_add_str(d,obj,"Text",e->text) ||
            !yyjson_mut_obj_add_real(d,obj,"Confirmed",e->confirmed) ||
            !yyjson_mut_obj_add_real(d,obj,"Days",e->days) ||
            !yyjson_mut_obj_add_real(d,obj,"Usage",e->usage) ||
            !yyjson_mut_obj_add_sint(d,obj,"Updated",e->updated) ||
            !yyjson_mut_obj_add_sint(d,obj,"Day",e->day) ||
            !yyjson_mut_obj_add_uint(d,obj,"DayConfirmed",e->daily) ||
            !yyjson_mut_obj_add_bool(d,obj,"Suspicious",e->suspicious)) return NULL;
        return obj;
    }
    case PRONOUNS: {
        const habit *h = (const habit *)v->data;
        val *obj = yyjson_mut_obj(d);
        if (!yyjson_mut_obj_add_uint(d,obj,"Serial",h->serial) ||
            !yyjson_mut_obj_add_val(d,obj,"All",write_count(d,h->all))) return NULL;
        if (h->has_cues) {
            val *cues = yyjson_mut_obj_add_obj(d,obj,"Cues");
            if (!cues) return NULL;
            for (size_t i = 0; i < h->n; ++i)
                if (!yyjson_mut_obj_add_val(d,cues,v->data+h->cues[i].offset,
                                            write_count(d,h->cues[i].count))) return NULL;
        }
        return obj;
    }
    case WORD_EV: case PAIR_EV: case CONFIRMED: case ZHUYIN_KEYS: return write_ev(d,usage(v));
    case PHRASES: return yyjson_mut_str(d,str(v));
    case ORDER: case PICKED: {
        val *a = yyjson_mut_arr(d);
        for (size_t i = 0; i < v->n; i += strlen(v->data+i)+1)
            if (!yyjson_mut_arr_add_str(d,a,v->data+i)) return NULL;
        return a;
    }
    case UNI_RD: case BI_RD: {
        val *obj = yyjson_mut_obj(d);
        for (size_t i = 0; i < v->n;) {
            rd_count c;
            memcpy(&c,v->data+i,sizeof c);
            if (!yyjson_mut_obj_add_real(d,obj,v->data+i+sizeof c,c.count)) return NULL;
            i += c.offset;
        }
        return obj;
    }
    case CORRECTIONS: {
        const correction *c = (const correction *)v->data;
        const char *rk = v->data+sizeof(*c), *a = strchr(rk,'\t'), *b = strchr(a+1,'\t');
        const char *left = rk+strlen(rk)+1, *right = left+strlen(left)+1;
        val *obj = yyjson_mut_obj(d);
        if (!yyjson_mut_obj_add_strn(d,obj,"Reading",rk,a-rk) ||
            !yyjson_mut_obj_add_strn(d,obj,"Left",a+1,b-a-1) ||
            !yyjson_mut_obj_add_str(d,obj,"Right",b+1) ||
            !yyjson_mut_obj_add_str(d,obj,"LeftWord",left) ||
            !yyjson_mut_obj_add_str(d,obj,"RightWord",right) ||
            !yyjson_mut_obj_add_str(d,obj,"Word",c->word) ||
            !yyjson_mut_obj_add_sint(d,obj,"Updated",c->updated) ||
            !yyjson_mut_obj_add_uint(d,obj,"Serial",c->serial) ||
            !yyjson_mut_obj_add_val(d,obj,"Usage",write_ev(d,c->usage))) return NULL;
        return obj;
    }
    default: return yyjson_mut_rawn(d,v->data,v->n-1);
    }
}

static int by_key(const void *a, const void *b) {
    const node *x = *(const node *const *)a, *y = *(const node *const *)b;
    return strcmp(x->key,y->key);
}

// 詞表從表頭插入，直接走訪會讓每次讀回再存時的鍵順序反轉。
// 只排序輸出用的指標，不更動詞表或使用者的片語、選字順序。
static bool write_table(doc *d, val *obj, const zc_personal *p, field f) {
    const table *t = &p->fields[f];
    if (!t->used) return true;
    const node **items = malloc(t->used*sizeof(*items));
    if (!items) return false;
    size_t n = 0;
    for (const node *x = t->head; x; x = x->next) {
        if (f==EXTRA && p->palette_tab && !strcmp(x->key,"PaletteTab")) continue;
        items[n++] = x;
    }
    qsort(items,n,sizeof(*items),by_key);
    bool ok = true;
    for (size_t i = 0; ok && i < n; ++i)
        ok = yyjson_mut_obj_add_val(d,obj,items[i]->key,write_item(d,f,items[i]->v));
    free(items);
    return ok;
}

zc_store_status zc_personal_save(const zc_personal *p, char **data, size_t *size) {
    if (!data || !size) return ZC_STORE_INVALID;
    *data = NULL;
    *size = 0;
    if (!p || p->writing) return ZC_STORE_INVALID;
    if (p->blocked) return p->blocked;
    doc *d = yyjson_mut_doc_new(NULL);
    if (!d) return ZC_STORE_NOMEM;
    val *root = yyjson_mut_obj(d);
    yyjson_mut_doc_set_root(d,root);
    if (!yyjson_mut_obj_add_uint(d,root,"Format",ZC_STORE_FORMAT) ||
        !yyjson_mut_obj_add_uint(d,root,"CorrectionSerial",p->serial) ||
        !yyjson_mut_obj_add_sint(d,root,"Time",p->now) ||
        !yyjson_mut_obj_add_bool(d,root,"TimeSet",p->time_set) ||
        !yyjson_mut_obj_add_real(d,root,"Total",number(get(p,TOTAL,"")))) goto done;
    if (!write_recent(d,root,&p->emoji,"EmojiRecent","EmojiStats") ||
        !write_recent(d,root,&p->symbols,"SymbolRecent","SymbolStats") ||
        (p->palette_tab && !yyjson_mut_obj_add_str(d,root,"PaletteTab",p->palette_tab))) goto done;
    for (field f = UNI; f <= EXTRA; ++f) {
        if (f == TOTAL) continue;
        if (f == ORDER) {
            const blob *v = get(p,f,"");
            if (v && !yyjson_mut_obj_add_val(d,root,names[f],write_item(d,f,v))) goto done;
            continue;
        }
        val *obj = f == EXTRA ? root : yyjson_mut_obj_add_obj(d,root,names[f]);
        if (!obj || !write_table(d,obj,p,f)) goto done;
    }
    *data = yyjson_mut_write(d,YYJSON_WRITE_NEWLINE_AT_END,size);
done:
    yyjson_mut_doc_free(d);
    return *data ? ZC_STORE_OK : ZC_STORE_NOMEM;
}
