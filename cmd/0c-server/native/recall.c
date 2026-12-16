// 離線工具的搜尋端點。只有跨提交評測會讀取輸入框的當次學習。
#include "recall.h"
#include "transport.h"
#include <stdlib.h>
#include <math.h>
#include <string.h>

typedef struct { doc *d; value *items; } details;

static bool candidate(void *ctx, zc_path path, bool capped, bool weak) {
    (void)capped;
    (void)weak;
    details *list=ctx;
    doc *d=list->d;
    value *item=yyjson_mut_arr_add_obj(d,list->items);
    if (!item || !yyjson_mut_obj_add_real(d,item,"log_score",path.score)) return false;
    value *segments=yyjson_mut_obj_add_arr(d,item,"segments");
    if (!segments) return false;
    for (size_t i=0; i<path.count; ++i)
        if (!zc_eval_segment(d,segments,path.segments[i])) return false;
    return true;
}

value *zc_eval_segment(doc *d, value *segments, zc_segment g) {
    value *entry=yyjson_mut_arr_add_obj(d,segments);
    if (!entry || !yyjson_mut_obj_add_strncpy(d,entry,"Word",g.entry.surface,g.entry.bytes) ||
        !yyjson_mut_obj_add_uint(d,entry,"Start",g.start) ||
        !yyjson_mut_obj_add_uint(d,entry,"End",g.end) ||
        !yyjson_mut_obj_add_bool(d,entry,"Partial",g.partial) ||
        !yyjson_mut_obj_add_bool(d,entry,"Correction",g.entry.correction)) return NULL;
    return entry;
}

// 每一鍵保留最後一次實際送評的請求，借用的詞條和讀音在回呼內複製。
void zc_capture_request(void *host, const zc_seq_request *q) {
    zc_capture *capture=host;
    if (capture->failed) return;
    capture->failed=true;
    doc *d=capture->d;
    value *v=yyjson_mut_obj(d);
    if (!v || !yyjson_mut_obj_add_bool(d,v,"allow_partial",q->allow_partial)) return;
    value *reading=yyjson_mut_obj_add_arr(d,v,"reading");
    if (!reading) return;
    for (size_t i=0; i<q->length; ++i)
        if (!yyjson_mut_arr_add_strcpy(d,reading,q->reading[i].text)) return;
    details list={d,yyjson_mut_obj_add_arr(d,v,"candidates")};
    if (!list.items) return;
    for (size_t i=0; i<q->count; ++i)
        if (!candidate(&list,q->candidates[i].path,false,false)) return;
    capture->request=v;
    capture->failed=false;
}

void zc_recall_free(zc_recall *r) {
    zc_decoder_free(r->production);
    zc_decoder_free(r->rank);
    zc_decoder_free(r->bench);
    zc_personal_free(r->empty);
}

static zc_decoder *decoder(const zc_data *data, zc_personal *model) {
    zc_decoder *d=zc_decoder_new(zc_data_lexicon(data),zc_data_lm(data));
    if (d && zc_decoder_set_personal(d,model)) return d;
    zc_decoder_free(d);
    return NULL;
}

static bool production(zc_decoder *dec, const zc_reading_row *rows, size_t n, doc *d, value *reply) {
    zc_path best;
    int64_t start=zc_monotonic_ns();
    zc_decode_status status=zc_decode_lattice(dec,rows,n,NULL,8,0,true,&best);
    int64_t elapsed=zc_monotonic_ns()-start;
    details list={d,yyjson_mut_obj_add_arr(d,reply,"production")};
    return list.items && yyjson_mut_obj_add_sint(d,reply,"best_ns",elapsed) &&
           (status==ZC_NO_PATH || (status==ZC_DECODE_OK && candidate(&list,best,false,false)));
}

// 主搜尋只計入路徑交付，不計 JSON 序列化和管道往返。
typedef struct {
    zc_path paths[32];
    zc_segment *next;
    size_t count;
} results;

static bool save(void *ctx, zc_path path, bool capped, bool weak) {
    (void)capped;
    (void)weak;
    results *out=ctx;
    memcpy(out->next,path.segments,path.count*sizeof(zc_segment));
    path.segments=out->next;
    out->next+=path.count;
    out->paths[out->count++]=path;
    return true;
}

static bool search(zc_decoder *dec, const zc_reading_row *rows, size_t n, size_t k,
                   bool unpruned, details *list, value *reply) {
    if (n>SIZE_MAX/k/sizeof(zc_segment)) return false;
    zc_segment *buf=malloc(n*k*sizeof(*buf));
    if (!buf) return false;
    results out={.next=buf};
    zc_search_stats stats;
    int64_t start=zc_monotonic_ns();
    zc_decode_status status=zc_recall_nbest(dec,rows,n,k,unpruned,&stats,save,&out);
    int64_t elapsed=zc_monotonic_ns()-start;
    doc *d=list->d;
    value *v=yyjson_mut_obj_add_obj(d,reply,"stats");
    bool ok=status==ZC_DECODE_OK && v &&
            yyjson_mut_obj_add_uint(d,v,"scored_extensions",stats.scored_extensions) &&
            yyjson_mut_obj_add_uint(d,v,"retained_prefixes",stats.retained_prefixes) &&
            yyjson_mut_obj_add_uint(d,v,"pruned_contexts",stats.pruned_contexts) &&
            yyjson_mut_obj_add_uint(d,reply,"allocated_bytes",stats.allocated_bytes) &&
            yyjson_mut_obj_add_sint(d,reply,"search_ns",elapsed);
    for (size_t i=0; ok && i<out.count; ++i) ok=candidate(list,out.paths[i],false,false);
    free(buf);
    return ok;
}

static bool evaluate(zc_recall *r, const zc_data *data, field *obj, details *list,
                     value *reply, const zc_reading_row *rows, size_t n, size_t k) {
    doc *d=list->d;
    if (!r->empty) {
        r->empty=zc_personal_new(zc_data_lexicon(data));
        if (!r->empty) return false;
        r->production=decoder(data,r->empty);
        r->rank=decoder(data,r->empty);
        if (!r->production || !r->rank) return false;
    }
    if (yyjson_equals_str(yyjson_obj_get(obj,"op"),"diagnose"))
        return zc_eval_diagnose(r,obj,rows,n,d,reply);
    // 目標診斷獨立執行，不會修改一般搜尋結果。
    if (yyjson_equals_str(yyjson_obj_get(obj,"op"),"audit")) {
        const char *text=zc_ipc_string(obj,"target");
        zc_reachability audit;
        return text && zc_audit_target(r->rank,rows,n,text,&audit,candidate,list)==ZC_DECODE_OK &&
               yyjson_mut_obj_add_bool(d,reply,"surface",audit.surface_segmentable) &&
               yyjson_mut_obj_add_bool(d,reply,"reading",audit.reading_reachable);
    }
    field *mode=yyjson_obj_get(obj,"mode");
    if (yyjson_equals_str(mode,"normal"))
        return production(r->production,rows,n,d,reply) && search(r->rank,rows,n,k,false,list,reply);
    bool full=yyjson_equals_str(mode,"unpruned");
    if (full || yyjson_equals_str(mode,"cold")) {
        zc_decoder_free(r->bench);
        r->bench=decoder(data,r->empty);
    } else if (!yyjson_equals_str(mode,"warm")) return false;
    return r->bench && search(r->bench,rows,n,k,full,list,reply);
}

static bool score(doc *d, value *reply, const char *key, double x) {
    return x==-INFINITY ? yyjson_mut_obj_add_null(d,reply,key) : yyjson_mut_obj_add_real(d,reply,key,x);
}

static bool compare(zc_session *session, field *words, doc *d, value *reply,
                    const zc_reading_row *rows, size_t n) {
    size_t count=yyjson_arr_size(words);
    if (!count || count>n) return false;
    const char **text=calloc(count,sizeof(*text));
    if (!text) return false;
    size_t i,max;
    field *word;
    bool ok=false;
    double out,ref;
    yyjson_arr_foreach(words,i,max,word) {
        text[i]=yyjson_get_str(word);
        if (!text[i] || strlen(text[i])!=yyjson_get_len(word)) goto done;
    }
    ok=zc_session_compare(session,rows,n,text,count,&out,&ref) &&
       score(d,reply,"output",out) && score(d,reply,"reference",ref);
done:
    free(text);
    return ok;
}

bool zc_eval_search(zc_recall *r, const zc_data *data, zc_session *session, field *obj,
                    doc *d, value *reply) {
    field *reading=yyjson_obj_get(obj,"reading");
    size_t n=yyjson_arr_size(reading);
    bool comparing=yyjson_equals_str(yyjson_obj_get(obj,"op"),"compare");
    bool single=comparing || yyjson_equals_str(yyjson_obj_get(obj,"op"),"diagnose") ||
                yyjson_equals_str(yyjson_obj_get(obj,"op"),"audit");
    uint64_t k=single ? 1 : yyjson_get_uint(yyjson_obj_get(obj,"k"));
    if (!n || !k || k>32) return false;
    zc_reading_row *rows=calloc(n,sizeof(*rows));
    zc_hypothesis *items=calloc(n,sizeof(*items));
    details list={d,yyjson_mut_obj_add_arr(d,reply,"candidates")};
    bool ok=false;
    if (!rows || !items || !list.items) goto done;
    size_t i,max;
    field *y;
    yyjson_arr_foreach(reading,i,max,y) {
        const char *text=yyjson_get_str(y);
        if (!text || yyjson_get_len(y)>=sizeof(items[i].reading.text) ||
            strlen(text)!=yyjson_get_len(y)) goto done;
        strcpy(items[i].reading.text,text);
        rows[i].items=items+i;
        rows[i].count=1;
    }
    if (comparing) ok=compare(session,yyjson_obj_get(obj,"words"),d,reply,rows,n);
    else if (yyjson_equals_str(yyjson_obj_get(obj,"op"),"nbest"))
        ok=zc_session_nbest(session,rows,n,(size_t)k,candidate,&list)==ZC_DECODE_OK;
    else ok=evaluate(r,data,obj,&list,reply,rows,n,(size_t)k);
done:
    free(rows);
    free(items);
    return ok;
}
