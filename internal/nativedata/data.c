#include "data.h"
#include "digest.h"
#include "files.h"
#include "prototype.h"
#include "scalar.h"
#include "switches.h"
#include "unseal.h"

#include <math.h>
#include <stdlib.h>
#include <string.h>

typedef struct { zc_dictionary bytes; zc_lexicon *lex; bool tried; } root_words;

struct zc_data {
    zc_dictionary lex_bytes, lm_bytes, english_bytes;
    root_words quick, cangjie;
    char *roots; // 字根詞庫的子目錄
    zc_lexicon *lex;
    zc_lm *lm;
    zc_english *english;
    char *version;
    double weight;
    bool paired_weight;
    uint8_t digest[32];
};

const zc_lexicon *zc_data_lexicon(const zc_data *p) { return p->lex; }
const zc_lm *zc_data_lm(const zc_data *p) { return p->lm; }
const zc_english *zc_data_english(const zc_data *p) { return p->english; }
const char *zc_data_english_version(const zc_data *p) { return p->version ? p->version : ""; }
bool zc_data_has_document_weight(const zc_data *p) { return p->paired_weight; }
double zc_data_document_weight(const zc_data *p) { return p->weight; }
const uint8_t *zc_data_digest(const zc_data *p) { return p->digest; }

void zc_data_close(zc_data *p) {
    if (!p) return;
    zc_english_free(p->english);
    zc_lm_close(p->lm);
    zc_lex_close(p->lex);
    zc_lex_close(p->quick.lex);
    zc_lex_close(p->cangjie.lex);
    free(p->roots);
    zc_dictionary_close(&p->english_bytes);
    zc_dictionary_close(&p->lm_bytes);
    zc_dictionary_close(&p->lex_bytes);
    zc_dictionary_close(&p->quick.bytes);
    zc_dictionary_close(&p->cangjie.bytes);
    free(p->version);
    free(p);
}

typedef yyjson_val json;
static bool runtime_config(zc_data *p, json *m) {
    json *format=yyjson_obj_get(m,"format"), *runtime=yyjson_obj_get(m,"runtime");
    if (!yyjson_is_uint(format)) return false;
    if (yyjson_get_uint(format)==1) {
        p->weight=0.1;
        return !runtime || yyjson_is_null(runtime);
    }
    json *version=yyjson_obj_get(runtime,"version"), *weight=yyjson_obj_get(runtime,"document_context_weight");
    if (yyjson_get_uint(format)!=2 || !yyjson_is_uint(version) || yyjson_get_uint(version)!=1 ||
        !yyjson_is_num(weight)) return false;
    p->paired_weight=true;
    p->weight=yyjson_get_num(weight);
    return isfinite(p->weight) && p->weight>=0 && p->weight<=1;
}

// 兩種格式都對明文取雜湊；英文套件另要求長度符合。保留配置起點供 close 釋放。
static const uint8_t *read_binary(const char *dir, const char *name, json *files, bool english,
                                  zc_dictionary *storage, size_t *size) {
    json *entry=yyjson_obj_get(files,name);
    if (!yyjson_is_obj(entry)) return NULL;
    if (!zc_dictionary_open(storage,dir,name,english ? (16u<<20)+64 : SIZE_MAX,english)) return NULL;
    *size=storage->bytes;
    const uint8_t *data=storage->mapping ? storage->mapping : zc_unseal(storage->heap,size);
    if (!data || !*size || (english && yyjson_get_uint(yyjson_obj_get(entry,"size"))!=*size)) return NULL;
    uint8_t digest[32];
    zc_sha256(data,*size,digest);
    return zc_pack_matches(yyjson_obj_get(entry,"sha256"),digest) ? data : NULL;
}

static bool chinese_files(json *files) {
    if (!yyjson_is_obj(files)) return false;
    size_t i,max;
    json *key,*entry;
    yyjson_obj_foreach(files,i,max,key,entry) {
        if (yyjson_is_null(entry)) continue;
        json *hash=yyjson_obj_get(entry,"sha256");
        if (!yyjson_is_obj(entry) || (hash && !yyjson_is_null(hash) && !yyjson_is_str(hash))) return false;
    }
    return true;
}

static bool chinese(zc_data *p, const char *dir, const char **failed) {
    *failed="manifest.json";
    size_t size;
    char *raw=zc_pack_read(dir,*failed,SIZE_MAX,false,&size);
    if (!raw) return false;
    zc_sha256(raw,size,p->digest);
    yyjson_doc *doc=yyjson_read(raw,size,0);
    free(raw);
    if (!doc) return false;
    json *m=yyjson_doc_get_root(doc), *files=yyjson_obj_get(m,"files");
    if (runtime_config(p,m) && chinese_files(files)) {
        *failed="lexicon.bin";
        const uint8_t *lex=read_binary(dir,*failed,files,false,&p->lex_bytes,&size);
        if (lex && (p->lex=zc_lex_open(lex,size))) {
            *failed="lm.bin";
            const uint8_t *lm=read_binary(dir,*failed,files,false,&p->lm_bytes,&size);
            // ZC_DATA_LMID=0：不配對，詞庫裡的預建詞 ID 不會被用到，照舊用字串查語言模型的詞。
            if (lm && (p->lm=zc_lm_open(lm,size)) && zc_switch("ZC_DATA_LMID",ZC_LMID_DEFAULT_ON))
                zc_lex_pair(p->lex,zc_lm_crc(p->lm),zc_lm_words(p->lm));
        }
    }
    yyjson_doc_free(doc);
    return p->lm!=NULL;
}

// 只試一次，之後每個輸入框共用結果。
static const zc_lexicon *root_lexicon(const zc_data *p, root_words *w, const char *name) {
    if (w->tried) return w->lex;
    w->tried=true;
    if (zc_pack_optional_dir(p->roots)!=ZC_DIR_PRESENT) return NULL;
    size_t size;
    char *text=zc_pack_read(p->roots,"manifest.json",64u<<10,true,&size);
    yyjson_doc *doc=text ? yyjson_read(text,size,0) : NULL;
    free(text);
    if (!doc) return NULL;
    json *m=yyjson_doc_get_root(doc), *format=yyjson_obj_get(m,"format");
    const uint8_t *raw=yyjson_is_uint(format) && yyjson_get_uint(format)==1 ?
        read_binary(p->roots,name,yyjson_obj_get(m,"files"),false,&w->bytes,&size) : NULL;
    yyjson_doc_free(doc);
    if (raw) w->lex=zc_lex_open(raw,size);
    if (w->lex && !zc_lex_roots(w->lex)) {
        zc_lex_close(w->lex);
        w->lex=NULL;
    }
    if (w->lex) zc_dictionary_ready(&w->bytes);
    else zc_dictionary_close(&w->bytes);
    return w->lex;
}

const zc_lexicon *zc_data_quick(zc_data *p) { return root_lexicon(p,&p->quick,"quick.bin"); }
const zc_lexicon *zc_data_cangjie(zc_data *p) { return root_lexicon(p,&p->cangjie,"cangjie.bin"); }

bool zc_data_roots_ok(zc_data *p) {
    return zc_pack_optional_dir(p->roots)==ZC_DIR_ABSENT || (zc_data_quick(p) && zc_data_cangjie(p));
}

static bool nonempty(json *field) {
    const char *s=yyjson_get_str(field);
    return s && *s && strlen(s)==yyjson_get_len(field);
}

static bool hash_field(json *obj) {
    json *field=yyjson_obj_get(obj,"sha256");
    const char *s=yyjson_get_str(field);
    return s && yyjson_get_len(field)==64 && strspn(s,"0123456789abcdef")==64;
}

static bool english_manifest(json *m) {
    json *format=yyjson_obj_get(m,"format"), *words=yyjson_obj_get(m,"words");
    json *files=yyjson_obj_get(m,"files"), *sources=yyjson_obj_get(m,"sources");
    if (!yyjson_is_uint(format) || !yyjson_is_uint(words) || !yyjson_get_uint(words) ||
        yyjson_get_uint(words)>200000 || !nonempty(yyjson_obj_get(m,"ranking")) || !yyjson_arr_size(sources))
        return false;
    // 桌面使用 words.bin。格式 2 另列的 bigram.bin 由使用詞對的宿主讀取。
    const char *names[]={"words.bin","NOTICE.txt","bigram.bin"};
    size_t count=yyjson_get_uint(format)==1 ? 2 : 3;
    if (yyjson_get_uint(format)<1 || yyjson_get_uint(format)>2 || yyjson_obj_size(files)!=count) return false;
    for (size_t i=0; i<count; ++i) {
        json *info=yyjson_obj_get(files,names[i]), *size=yyjson_obj_get(info,"size");
        if (!yyjson_is_uint(size) || !yyjson_get_uint(size) || yyjson_get_uint(size)>INT64_MAX || !hash_field(info))
            return false;
    }
    const char *fields[]={"name","version","url","license","attribution"};
    size_t i,max;
    json *inputs=yyjson_obj_get(m,"inputs"), *key,*value;
    if (inputs && !yyjson_is_null(inputs)) {
        if (!yyjson_is_obj(inputs)) return false;
        yyjson_obj_foreach(inputs,i,max,key,value)
            if (!yyjson_is_str(value) && !yyjson_is_null(value)) return false;
    }
    json *source;
    yyjson_arr_foreach(sources,i,max,source) {
        if (!hash_field(source)) return false;
        for (size_t j=0; j<sizeof(fields)/sizeof(*fields); ++j)
            if (!nonempty(yyjson_obj_get(source,fields[j]))) return false;
    }
    return true;
}

static bool notice(const char *dir, json *files) {
    json *entry=yyjson_obj_get(files,"NOTICE.txt");
    size_t size;
    char *raw=zc_pack_read(dir,"NOTICE.txt",64u<<10,true,&size);
    if (!raw) return false;
    uint8_t digest[32];
    zc_sha256(raw,size,digest);
    bool ok=false;
    if (size==yyjson_get_uint(yyjson_obj_get(entry,"size")) &&
        zc_pack_matches(yyjson_obj_get(entry,"sha256"),digest)) {
        const char *at=raw,*end=at+size;
        uint32_t r;
        while (zc_next_scalar(&at,end,&r)) if (!zc_is_space(r)) { ok=true; break; }
    }
    free(raw);
    return ok;
}

static bool english(zc_data *p, const char *dir, const char **failed) {
    *failed="english";
    switch (zc_pack_optional_dir(dir)) {
    case ZC_DIR_ERROR: return false;
    case ZC_DIR_ABSENT:
        p->english=zc_english_open(prototype,sizeof(prototype));
        return p->english!=NULL;
    case ZC_DIR_PRESENT: break;
    }
    *failed="english/manifest.json";
    size_t size;
    char *raw=zc_pack_read(dir,"manifest.json",64u<<10,true,&size);
    if (!raw) return false;
    yyjson_doc *doc=yyjson_read(raw,size,0);
    free(raw);
    if (!doc) return false;
    bool ok=false;
    json *m=yyjson_doc_get_root(doc);
    if (!english_manifest(m)) goto done;
    json *files=yyjson_obj_get(m,"files");
    *failed="english/words.bin";
    const uint8_t *words=read_binary(dir,"words.bin",files,true,&p->english_bytes,&size);
    if (!words || !(p->english=zc_english_open(words,size)) ||
        zc_english_count(p->english)!=yyjson_get_uint(yyjson_obj_get(m,"words"))) goto done;
    *failed="english/NOTICE.txt";
    if (!notice(dir,files)) goto done;
    const char *v=yyjson_get_str(yyjson_obj_get(yyjson_arr_get(yyjson_obj_get(m,"sources"),0),"version"));
    p->version=malloc(strlen(v)+1);
    if (p->version) { strcpy(p->version,v); ok=true; }
done:
    yyjson_doc_free(doc);
    return ok;
}

#ifdef _WIN32
void zc_data_trim(zc_data *p) {
    if (!p || !zc_data_trim_enabled()) return;
    zc_dictionary_trim(&p->lex_bytes);
    zc_dictionary_trim(&p->lm_bytes);
    zc_dictionary_trim(&p->english_bytes);
}
#endif

zc_data *zc_data_open(const char *dir, const char **failed) {
    const char *error="manifest.json";
    zc_data *p=calloc(1,sizeof(*p));
    if (p && chinese(p,dir,&error)) {
        char *path=zc_pack_path(dir,"english");
        bool ok=english(p,path,&error);
        free(path);
        p->roots=zc_pack_path(dir,"zigen");
        if (ok && p->roots) {
            zc_dictionary_ready(&p->lex_bytes);
            zc_dictionary_ready(&p->lm_bytes);
            zc_dictionary_ready(&p->english_bytes);
            if (failed) *failed=NULL;
            return p;
        }
    }
    if (failed) *failed=error;
    zc_data_close(p);
    return NULL;
}
