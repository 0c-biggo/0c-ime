// 0c-context-eval 固定讀音、空白個人模型的離線診斷。搜尋和詞池取捨由核心決定。
#include "recall.h"
#include "transport.h"
#include <stdlib.h>
#include <string.h>

typedef struct { doc *d; value *items; const zc_personal *model; } contributions;

static bool contribution(void *ctx, zc_entry w, double p, double continuation, double mass) {
    contributions *list=ctx;
    doc *d=list->d;
    value *v=yyjson_mut_arr_add_obj(d,list->items);
    if (!v || !yyjson_mut_obj_add_strncpy(d,v,"word",w.surface,w.bytes)) return false;
    value *reading=yyjson_mut_obj_add_arr(d,v,"reading");
    if (!reading) return false;
    for (size_t i=0; i<w.length; ++i) {
        zc_syllable y;
        if (!zc_personal_reading(list->model,w.index,i,&y) ||
            !yyjson_mut_arr_add_strcpy(d,reading,y.text)) return false;
    }
    // 此工具不載入個人資料，亦未對讀音加入近音成本。
    return yyjson_mut_obj_add_real(d,v,"language_probability",p) &&
           yyjson_mut_obj_add_real(d,v,"system_probability",p) &&
           yyjson_mut_obj_add_real(d,v,"reading_weight",w.prw) &&
           yyjson_mut_obj_add_real(d,v,"input_cost",0) &&
           yyjson_mut_obj_add_real(d,v,"continuation",continuation) &&
           yyjson_mut_obj_add_real(d,v,"frequency_scale",1) &&
           yyjson_mut_obj_add_real(d,v,"mass",mass);
}

static bool explain(zc_recall *r, doc *d, value *reply, const char *key,
                    const zc_syllable *input, zc_path path) {
    value *v=yyjson_mut_obj_add_obj(d,reply,key);
    if (!v || !yyjson_mut_obj_add_bool(d,v,"reachable",path.count!=0) ||
        !yyjson_mut_obj_add_real(d,v,"log_score",path.count ? path.score : 0)) return false;
    if (!path.count) return yyjson_mut_obj_add_null(d,v,"segments");
    value *segments=yyjson_mut_obj_add_arr(d,v,"segments");
    if (!segments) return false;
    zc_entry left={.surface="<s>",.bytes=3};
    for (size_t i=0; i<path.count; ++i) {
        zc_segment g=path.segments[i];
        value *part=zc_eval_segment(d,segments,g);
        if (!part) return false;
        contributions list={d,yyjson_mut_arr(d),r->empty};
        double score;
        if (!list.items || !zc_explain_segment(r->rank,input,left,g,contribution,&list,&score) ||
            !yyjson_mut_obj_add_str(d,part,"Matched","") ||
            !yyjson_mut_obj_add_strncpy(d,part,"left",left.surface,left.bytes) ||
            !yyjson_mut_obj_add_real(d,part,"log_score",score) ||
            !yyjson_mut_obj_add_real(d,part,"local_bonus",0) ||
            !yyjson_mut_obj_add_real(d,part,"correction_penalty",0) ||
            !yyjson_mut_obj_add_val(d,part,"contributions",list.items)) return false;
        left=g.entry;
    }
    return true;
}

static bool path_text(doc *d, value *reply, const char *key, zc_path path) {
    value *parts=yyjson_mut_obj_add_arr(d,reply,key);
    if (!parts) return false;
    for (size_t i=0; i<path.count; ++i) {
        zc_entry w=path.segments[i].entry;
        if (!yyjson_mut_arr_add_strncpy(d,parts,w.surface,w.bytes)) return false;
    }
    return true;
}

static size_t rank_of(zc_candidates list, const char *target) {
    size_t bytes=strlen(target);
    for (size_t i=0; i<list.count; ++i) {
        zc_entry w=list.items[i].entry;
        if (w.bytes==bytes && !memcmp(w.surface,target,bytes)) return i+1;
    }
    return 0;
}

static bool ranks(zc_decoder *dec, const zc_syllable *ys, size_t n, size_t start,
                  size_t length, const char *word, zc_entry left, doc *d, value *reply) {
    zc_completion homophone={0};
    bool found=zc_complete_at(dec,ys,n,start,left.bytes ? &left : NULL,NULL,&homophone);
    if (!yyjson_mut_obj_add_bool(d,reply,"has_homophone",found) ||
        !yyjson_mut_obj_add_real(d,reply,"homophone_conf",homophone.confidence) ||
        !yyjson_mut_obj_add_strncpy(d,reply,"homophone_best",found ? homophone.entry.surface : "",
                                     found ? homophone.entry.bytes : 0)) return false;

    // 左文基準只解目標長度，固定前詞，不讓前後較長的詞跨過候選範圍。
    char previous[4*UINT8_MAX+1]={0};
    if (left.bytes>=sizeof(previous)) return false;
    if (left.bytes) memcpy(previous,left.surface,left.bytes);
    zc_candidates list;
    if (zc_candidates_in_context(dec,ys+start,length,previous,8,0,length,&list)!=ZC_DECODE_OK ||
        !yyjson_mut_obj_add_uint(d,reply,"left_only_rank",rank_of(list,word))) return false;

    value *times=yyjson_mut_obj_add_arr(d,reply,"times_us");
    if (!times) return false;
    for (size_t i=0; i<=30; ++i) {
        int64_t begin=zc_monotonic_ns();
        zc_decode_status status=zc_candidates_in_context(dec,ys,n,NULL,8,start,start+length,&list);
        int64_t us=(zc_monotonic_ns()-begin)/1000;
        if (status!=ZC_DECODE_OK || !yyjson_mut_arr_add_sint(d,times,us)) return false;
        if (i) continue;
        if (!yyjson_mut_obj_add_uint(d,reply,"context_rank",rank_of(list,word))) return false;
        value *top=yyjson_mut_obj_add_arr(d,reply,"context_top5");
        if (!top) return false;
        for (size_t j=0; j<5 && j<list.count; ++j) {
            zc_entry e=list.items[j].entry;
            if (!yyjson_mut_arr_add_strncpy(d,top,e.surface,e.bytes)) return false;
        }
    }
    return true;
}

static bool decoded(zc_decode_status status) {
    return status==ZC_DECODE_OK || status==ZC_NO_PATH;
}

static bool diagnose(zc_recall *r, field *obj, const zc_syllable *ys, size_t n, doc *d, value *reply) {
    int64_t at,len;
    const char *word=zc_ipc_string(obj,"target");
    if (!word || !zc_ipc_number(obj,"start",&at) || !zc_ipc_number(obj,"length",&len) ||
        at<0 || len<1 || (uint64_t)at>=n || (uint64_t)len>n-(size_t)at) return false;
    size_t start=(size_t)at, length=(size_t)len;
    bool verbose=yyjson_is_true(yyjson_obj_get(obj,"explain"));
    zc_decoder *dec=r->rank;
    zc_path path;
    if (!decoded(zc_decode_prefix(dec,ys,n,NULL,8,&path))) return false;
    if (verbose && !explain(r,d,reply,"best_path",ys,path)) return false;
    zc_entry left={0};
    for (size_t i=0; i<path.count; ++i)
        if (path.segments[i].end==start) left=path.segments[i].entry;
    if (!ranks(dec,ys,n,start,length,word,left,d,reply)) return false;
    if (!decoded(zc_decode_exact(dec,ys,n,NULL,8,&path))) return false;
    if (verbose && !explain(r,d,reply,"without_prefix",ys,path)) return false;
    bool reachable=path.count!=0;
    double best=path.score;
    if (!decoded(zc_decode_exact(dec,ys,n,NULL,0,&path)) ||
        !path_text(d,reply,"unbounded",path) ||
        !decoded(zc_decode_constrained(dec,ys,n,start,length,word,false,&path)) ||
        !path_text(d,reply,"forced",path)) return false;
    if (reachable && path.count && !yyjson_mut_obj_add_real(d,reply,"target_score_delta",path.score-best))
        return false;
    return !verbose || (decoded(zc_decode_constrained(dec,ys,n,start,length,word,true,&path)) &&
                        explain(r,d,reply,"target_path",ys,path));
}

bool zc_eval_diagnose(zc_recall *r, field *obj, const zc_reading_row *rows, size_t n,
                      doc *d, value *reply) {
    zc_syllable *ys=calloc(n,sizeof(*ys));
    if (!ys) return false;
    for (size_t i=0; i<n; ++i) ys[i]=rows[i].items[0].reading;
    bool ok=diagnose(r,obj,ys,n,d,reply);
    free(ys);
    return ok;
}
