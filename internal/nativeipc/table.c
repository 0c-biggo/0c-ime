#include "table.h"
#include "binfmt.h"
#include "digest.h"
#include "files.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

struct zc_table_file { void *data; zc_lexicon *lex; zc_table table; };

const zc_table *zc_table_get(const zc_table_file *t) { return &t->table; }

void zc_table_free(zc_table_file *t) {
    if (!t) return;
    zc_lex_close(t->lex);
    free(t->data);
    free(t);
}

// 按鍵清單：各鍵只出現一次。選字鍵可以是大寫以外的任何可見字元，字根鍵也一樣。
static bool key_list(yyjson_val *v, size_t skip, char *out, size_t size) {
    const char *s=yyjson_get_str(v);
    size_t n=s ? strlen(s) : 0;
    if (n<=skip || n-skip>=size || n!=yyjson_get_len(v)) return false;
    s+=skip;
    n-=skip;
    for (size_t i=0; i<n; ++i) if (!zc_root_key_valid(s[i]) || strchr(s+i+1,s[i])) return false;
    memcpy(out,s,n+1);
    return true;
}

// 只有內建碼表寫的欄位（docs/zigen-tables.md）。匯入的碼表一律照原本的打法。
static bool behavior(zc_table *t, yyjson_val *root) {
    yyjson_val *space=yyjson_obj_get(root,"space"), *symbols=yyjson_obj_get(root,"symbols"), *direct=yyjson_obj_get(root,"direct");
    const char *quick=yyjson_get_str(yyjson_obj_get(root,"quick"));
    if (yyjson_equals_str(space,"list")) t->space=ZC_SPACE_LIST;
    else if (yyjson_equals_str(space,"page")) t->space=ZC_SPACE_PAGE;
    else return false;
    if (quick) {
        if (!zc_root_key_valid(*quick) || quick[1] || strchr(t->keys,*quick)) return false;
        t->quick=*quick;
    }
    return (!symbols || key_list(symbols,0,t->symbols,sizeof(t->symbols))) &&
        (!direct || key_list(direct,0,t->direct,sizeof(t->direct)));
}

static bool describe(zc_table *t, column json, bool builtin) {
    yyjson_doc *doc=yyjson_read((const char *)json.data,json.count,0);
    yyjson_val *root=yyjson_doc_get_root(doc), *names=yyjson_obj_get(root,"names"), *longest=yyjson_obj_get(root,"longest"), *selection=yyjson_obj_get(root,"selection_keys");
    size_t blank=builtin && yyjson_get_str(selection) && *yyjson_get_str(selection)==' '; // 第一格是空白鍵
    if (blank) *t->select=' ';
    bool ok=key_list(yyjson_obj_get(root,"keys"),0,t->keys,sizeof(t->keys)) &&
        key_list(selection,blank,t->select+blank,sizeof(t->select)-blank) && (!builtin || behavior(t,root)) &&
        yyjson_is_uint(longest) && yyjson_get_uint(longest)==zc_lex_longest(t->lex) && yyjson_get_uint(longest)<=ZC_ROOT_KEYS;
    size_t i,max;
    yyjson_val *key,*name;
    if (ok && yyjson_is_obj(names)) yyjson_obj_foreach(names,i,max,key,name) {
        const char *k=yyjson_get_str(key), *s=yyjson_get_str(name);
        // 放不下的名稱當成沒有名稱，照樣能打字。
        if (yyjson_get_len(key)==1 && s && strchr(t->keys,*k) && strlen(s)<=ZC_ROOT_NAME) strcpy(t->names[*k-'!'],s);
    }
    if (ok) t->longest=(unsigned)yyjson_get_uint(longest);
    yyjson_doc_free(doc);
    return ok;
}

// 系統資料包列出可另行下載的碼表雜湊時，才接受個人目錄中的大易。
static bool downloaded_dayi(const char *data_dir, const void *table, size_t bytes) {
    size_t size;
    char *raw=zc_pack_read(data_dir,"zigen/manifest.json",64u<<10,true,&size);
    yyjson_doc *doc=raw ? yyjson_read(raw,size,0) : NULL;
    free(raw);
    if (!doc) return false;
    uint8_t digest[32];
    zc_sha256(table,bytes,digest);
    yyjson_val *root=yyjson_doc_get_root(doc);
    bool ok=yyjson_get_uint(yyjson_obj_get(root,"format"))==1 &&
            zc_pack_matches(yyjson_obj_get(root,"dayi_download_sha256"),digest);
    yyjson_doc_free(doc);
    return ok;
}

// 讀 dir/sub/<kind>.bin。
static zc_table_file *open_table(const char *dir, const char *sub, const char *kind, bool builtin, const char *verify_dir) {
    size_t bytes;
    char name[32];
    zc_table_file *t=dir ? calloc(1,sizeof(*t)) : NULL;
    if (!t) return NULL;
    snprintf(name,sizeof(name),"%s/%s.bin",sub,kind);
    t->data=zc_pack_read(dir,name,64u<<20,false,&bytes);
    column json, lex;
    if (t->data && (!verify_dir || downloaded_dayi(verify_dir,t->data,bytes)) &&
        zc_columns(t->data,bytes,"ZCTABLE",1,(const zc_field[]){{&json,1},{&lex,1}},2) &&
        (t->table.lex=t->lex=zc_lex_open(lex.data,lex.count)) && zc_lex_count(t->lex) && zc_lex_roots(t->lex) &&
        describe(&t->table,json,builtin)) return t;
    zc_table_free(t);
    return NULL;
}

zc_table_file *zc_table_builtin(const char *data_dir, const char *kind) { return open_table(data_dir,"zigen",kind,true,NULL); }

zc_table_file *zc_table_open(const char *user_file, const char *kind, const char *data_dir) {
    const char *sep=user_file ? strrchr(user_file,'/') : NULL;
#ifdef _WIN32
    const char *win=user_file ? strrchr(user_file,'\\') : NULL;
    if (win && (!sep || win>sep)) sep=win;
#endif
    size_t n=sep ? (size_t)(sep-user_file) : 0;
    char *dir=sep ? malloc(n+1) : NULL;
    if (!dir) return NULL;
    memcpy(dir,user_file,n);
    dir[n]=0;
    bool dayi=!strcmp(kind,"dayi");
    zc_table_file *t=open_table(dir,"tables",kind,dayi,dayi ? data_dir : NULL);
    free(dir);
    return t;
}
