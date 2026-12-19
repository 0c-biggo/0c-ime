#define _POSIX_C_SOURCE 200809L
#include "package.h"

#include "digest.h"
#include "tokens.h"
#include "third_party/yyjson/yyjson.h"
#include "files.h"
#include <math.h>
#include <stdlib.h>
#include <string.h>

struct zc_package {
    zc_vocab *vocab;
    zc_syllable *neutral;
    zc_rerank_options select;
    zc_punctuator punct;
    zc_worker_config config;
};

void zc_package_free(zc_package *p) {
    if (!p) return;
    zc_vocab_free(p->vocab);
    free(p->neutral);
    free((char *)p->config.model);
    free(p);
}

const zc_rerank_options *zc_package_select(const zc_package *p) {
    return p && !p->config.punctuation ? &p->select : NULL;
}

const zc_punctuator *zc_package_punct(const zc_package *p) {
    return p && p->config.punctuation ? &p->punct : NULL;
}

zc_worker_config zc_package_worker(const zc_package *p, const char *exe, unsigned threads) {
    if (!p || !exe || !*exe || threads<1 || threads>8) return (zc_worker_config){0};
    zc_worker_config cfg=p->config;
    cfg.exe=exe;
    cfg.threads=threads;
    return cfg;
}

static uint64_t little(const uint8_t *p, size_t n) {
    uint64_t v=0;
    while (n) v=(v<<8)|p[--n];
    return v;
}

static bool seek_data(FILE *f, uint64_t offset) {
#ifdef _WIN32
    return _fseeki64(f,(int64_t)offset,SEEK_SET)==0;
#else
    return fseeko(f,(off_t)offset,SEEK_SET)==0;
#endif
}

// qsel v2、v3（v3＝精簡檔，標頭欄位與資料段配置同 v2；dtype 與旗標由 worker 開檔時再驗）。模型種類與轉檔來源必須符合套件，資料段逐塊核對。張量表與 CRC 由 worker 開檔時檢查。
bool zc_package_verify(zc_worker_config *cfg) {
    uint64_t size;
    FILE *f=zc_pack_regular(cfg->model,&size,false);
    if (!f) return false;
    uint8_t h[104];
    bool ok=fread(h,1,sizeof(h),f)==sizeof(h) && !memcmp(h,"0CQSEL1",8) &&
            (little(h+8,4)==2 || little(h+8,4)==3) && little(h+20,4)==cfg->punctuation && !memcmp(cfg->source_sha,h+72,32);
    if (ok) {
        uint64_t offset=little(h+24,8);
        ok=offset>=sizeof(h) && offset<size && little(h+32,8)==size-offset &&
            seek_data(f,offset) && zc_sha256_file(f,size-offset,cfg->data_sha) &&
            !memcmp(cfg->data_sha,h+40,32) && fgetc(f)==EOF && !ferror(f);
        if (ok) cfg->verify_model=false;
    }
    fclose(f);
    return ok;
}

static bool syllable(yyjson_val *v, zc_syllable *y) {
    const char *s=yyjson_get_str(v);
    if (!s || yyjson_get_len(v)>=sizeof(y->text) || strlen(s)!=yyjson_get_len(v)) return false;
    strcpy(y->text,s);
    return zc_valid(y);
}

// 選字字表必須由配對字典產生，且每個索引都能對回單一字元或不含聲調的音節。
static bool paired_vocab(const uint8_t digest[32], yyjson_val *manifest, const char *raw, size_t bytes) {
    if (!zc_pack_matches(yyjson_obj_get(manifest,"dictionary_sha256"),digest)) return false;
    yyjson_doc *doc=yyjson_read(raw,bytes,0);
    if (!doc) return false;
    yyjson_val *v=yyjson_doc_get_root(doc), *item;
    yyjson_val *bases=yyjson_obj_get(v,"bases"), *chars=yyjson_obj_get(v,"characters");
    bool ok=zc_pack_matches(yyjson_obj_get(v,"dictionary_sha256"),digest) && yyjson_arr_size(bases) && yyjson_arr_size(chars);
    size_t i,max;
    yyjson_arr_foreach(bases,i,max,item) {
        zc_syllable y;
        if (!syllable(item,&y) || zc_strip_tone(&y)!=1) { ok=false; break; }
    }
    yyjson_arr_foreach(chars,i,max,item) {
        const char *s=yyjson_get_str(item);
        if (!s) { ok=false; break; }
        const char *end=s+yyjson_get_len(item);
        uint32_t ch;
        if (!zc_next_scalar(&s,end,&ch) || s!=end) { ok=false; break; }
    }
    yyjson_doc_free(doc);
    return ok;
}

static bool number(yyjson_val *m, const char *key, double *value) {
    yyjson_val *v=yyjson_obj_get(m,key);
    if (!v || yyjson_is_null(v)) return true;
    *value=yyjson_get_num(v);
    return yyjson_is_num(v) && isfinite(*value) && *value>=0;
}

static bool selection(zc_package *p, yyjson_val *m) {
    yyjson_val *schema=yyjson_obj_get(m,"schema"), *policy=yyjson_obj_get(m,"tone_policy");
    if (yyjson_equals_str(schema,"zuin-sequence-runtime-v2")) {
        yyjson_val *id=yyjson_obj_get(policy,"unknown_tone_id");
        if (!yyjson_equals_str(yyjson_obj_get(policy,"schema"),"zuin-tone-mask-v1") ||
            !yyjson_is_int(id) || yyjson_get_uint(id)!=0) return false;
    } else if (!yyjson_equals_str(schema,"zuin-sequence-runtime-v1") || (policy && !yyjson_is_null(policy))) return false;
    zc_rerank_options *o=&p->select;
    yyjson_val *partial=yyjson_obj_get(m,"allow_partial"), *list=yyjson_obj_get(m,"neutral_tolerant_last");
    if (!yyjson_equals_str(yyjson_obj_get(m,"context_policy"),"confirmed_left_64") ||
        (partial && !yyjson_is_bool(partial) && !yyjson_is_null(partial)) ||
        (list && !yyjson_is_arr(list) && !yyjson_is_null(list)) ||
        !number(m,"weight",&o->weight) || o->weight<=0 || !number(m,"margin",&o->margin) ||
        !number(m,"text_weight",&o->text_weight) || !number(m,"text_margin",&o->text_margin) ||
        !number(m,"hint_gap",&o->hint_gap) || !number(m,"neutral_expand_penalty",&o->neutral_penalty)) return false;
    size_t count=yyjson_arr_size(list);
    if (o->neutral_penalty>0 && !count) return false;
    if (count) {
        p->neutral=calloc(count,sizeof(*p->neutral));
        if (!p->neutral) return false;
        size_t i,max;
        yyjson_val *item;
        yyjson_arr_foreach(list,i,max,item) if (!syllable(item,p->neutral+i)) return false;
    }
    o->context_runes=ZC_SEQ_CONTEXT;
    o->digit_context=true;
    o->model=(zc_sequence){.vocab=p->vocab,.allow_partial=yyjson_get_bool(partial),
        .text_mode=o->text_weight>0,.neutral_expand=o->neutral_penalty>0,
        .neutral=p->neutral,.neutral_count=count};
    return true;
}

static bool punctuation(zc_package *p, yyjson_val *m) {
    static const char *const labels[]={"","，","。","？","！","、","；"};
    yyjson_val *array=yyjson_obj_get(m,"labels"), *w=yyjson_obj_get(m,"window"), *s=yyjson_obj_get(m,"stride");
    if (!yyjson_equals_str(yyjson_obj_get(m,"schema"),"zuin-punct-runtime-v1") ||
        !yyjson_equals_str(yyjson_obj_get(m,"input"),"bidirectional") ||
        !yyjson_is_uint(w) || yyjson_get_uint(w)<8 || yyjson_get_uint(w)>ZC_PUNCT_WINDOW ||
        !yyjson_is_uint(s) || !yyjson_get_uint(s) || yyjson_get_uint(s)>yyjson_get_uint(w) ||
        !number(m,"threshold",&p->punct.threshold) || p->punct.threshold<=0 || p->punct.threshold>=1 ||
        yyjson_arr_size(array)!=ZC_PUNCT_CLASSES) return false;
    for (size_t i=0; i<ZC_PUNCT_CLASSES; ++i)
        if (!yyjson_equals_str(yyjson_arr_get(array,i),labels[i])) return false;
    p->punct.vocab=p->vocab;
    p->punct.window=(unsigned)yyjson_get_uint(w);
    p->punct.stride=(unsigned)yyjson_get_uint(s);
    return true;
}

static bool read_source(zc_worker_config *cfg, yyjson_val *source) {
    static const char hex[]="0123456789abcdef";
    const char *s=yyjson_get_str(source);
    if (!s || yyjson_get_len(source)!=64) return false;
    for (size_t i=0; i<32; ++i) {
        const char *hi=memchr(hex,s[2*i],16), *lo=memchr(hex,s[2*i+1],16);
        if (!hi || !lo) return false;
        cfg->source_sha[i]=(uint8_t)((hi-hex)*16+(lo-hex));
    }
    cfg->verify_model=true;
    return true;
}

zc_package *zc_package_prepare(const char *dir, const uint8_t dictionary[32]) {
    size_t bytes;
    char *json=zc_pack_read(dir,"manifest.json",SIZE_MAX,false,&bytes);
    if (!json) return NULL;
    yyjson_doc *doc=yyjson_read(json,bytes,0);
    free(json);
    if (!doc) return NULL;
    zc_package *p=calloc(1,sizeof(*p));
    yyjson_val *m=yyjson_doc_get_root(doc), *files=yyjson_obj_get(m,"files");
    char *raw=zc_pack_read(dir,"vocab.json",SIZE_MAX,false,&bytes);
    uint8_t digest[32];
    bool ok=false;
    if (p && raw) {
        zc_sha256(raw,bytes,digest);
        p->config.punctuation=!dictionary;
        p->config.model=zc_pack_path(dir,"model.qsel");
        ok=zc_pack_matches(yyjson_obj_get(files,"vocab.json"),digest) &&
            (!dictionary || paired_vocab(dictionary,m,raw,bytes)) &&
            (p->vocab=zc_vocab_new(raw,bytes)) && (dictionary ? selection(p,m) : punctuation(p,m)) &&
            p->config.model && read_source(&p->config,yyjson_obj_get(files,"model.onnx"));
    }
    free(raw);
    yyjson_doc_free(doc);
    if (!ok) { zc_package_free(p); return NULL; }
    return p;
}

zc_package *zc_package_open_digest(const char *dir, const uint8_t dictionary[32]) {
    zc_package *p=zc_package_prepare(dir,dictionary);
    if (p && !zc_package_verify(&p->config)) { zc_package_free(p); return NULL; }
    return p;
}

zc_package *zc_package_open(const char *dir, const char *dictionary) {
    if (!dictionary) return zc_package_open_digest(dir,NULL);
    uint64_t size;
    FILE *f=zc_pack_regular(dictionary,&size,false);
    if (!f) return NULL;
    uint8_t digest[32];
    bool ok=zc_sha256_file(f,size,digest) && fgetc(f)==EOF && !ferror(f);
    fclose(f);
    return ok ? zc_package_open_digest(dir,digest) : NULL;
}
