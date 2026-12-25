#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _XOPEN_SOURCE 700
#endif
#include "redirect.h"
#include "files.h"
#include "product.h"
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

static bool regular(const char *file) {
    struct stat st;
    return file && !lstat(file,&st) && S_ISREG(st.st_mode);
}

// 和 internal/enginedir.Resolve 共用目錄格式，僅接受 versions/ 下的單層名稱。
static char *target(const char *base) {
    size_t n;
    void *raw=zc_pack_read(base,"engine.json",SIZE_MAX,false,&n);
    if (!raw) return NULL;
    yyjson_doc *doc=yyjson_read(raw,n,0);
    free(raw);
    yyjson_val *root=yyjson_doc_get_root(doc);
    yyjson_val *schema=yyjson_obj_get(root,"schema"), *dir=yyjson_obj_get(root,"directory");
    const char *path=yyjson_get_str(dir);
    bool valid=yyjson_is_uint(schema) && yyjson_get_uint(schema)==1 && path &&
        strlen(path)==yyjson_get_len(dir) && !strncmp(path,"versions/",9) && path[9] &&
        !strpbrk(path+9,"/\\") && strcmp(path+9,".") && strcmp(path+9,"..");
    size_t i,count;
    yyjson_val *key,*val;
    yyjson_obj_foreach(root,i,count,key,val) {
        if ((yyjson_equals_str(key,"schema") && val!=schema) ||
            (yyjson_equals_str(key,"directory") && val!=dir) ||
            (yyjson_equals_str(key,"version") && !yyjson_is_str(val) && !yyjson_is_null(val))) valid=false;
    }
    char *result=valid ? zc_pack_path(base,path) : NULL;
    yyjson_doc_free(doc);
    return result;
}

void zc_redirect_engine(const char *home, const char *self, int argc, char **argv) {
    const char *redirected=getenv("ZC_ENGINE_REDIRECTED");
    if (!self || (redirected && *redirected)) return;
    for (int i=1; i<argc; ++i) {
        const char *a=argv[i];
        if (!strncmp(a,"--",2)) ++a;
        if (!strcmp(a,"-data") || !strncmp(a,"-data=",6)) return;
    }
    char *base=zc_pack_path(home,ZC_PRODUCT_LINUX_DATA);
    char *dir=base ? target(base) : NULL;
    free(base);
    if (!dir) return;
    char *exe=zc_pack_path(dir,ZC_PRODUCT_ID "-server"), *data=zc_pack_path(dir,"data");
    char *manifest=zc_pack_path(data,"manifest.json");
    if (regular(exe) && regular(manifest)) {
        char *resolved=realpath(exe,NULL);
        char **args=calloc((size_t)argc+3,sizeof(*args));
        if (resolved && strcmp(resolved,self) && args && !setenv("ZC_ENGINE_REDIRECTED","1",1)) {
            args[0]=exe;
            args[1]="-data";
            args[2]=data;
            for (int i=1; i<argc; ++i) args[i+2]=argv[i];
            execv(exe,args);
            unsetenv("ZC_ENGINE_REDIRECTED");
        }
        free(args);
        free(resolved);
    }
    free(manifest);
    free(data);
    free(exe);
    free(dir);
}
