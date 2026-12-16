// 直接測 IPC 請求解析的數值欄位：正常值、負值、size_t 上界與超出上界的值。
// 32 位元平台的 size_t 只有 32 位元，超出的正值不能轉型成另一個有效的索引或長度。
#include "codec.h"
#include <assert.h>
#include <inttypes.h>
#include <stdio.h>
#include <string.h>

// parse 解析 {"type":type,"key":"a","word":"字",field:value}，回傳是否接受。
static bool parse(const char *type, const char *field, const char *value, zc_request *out) {
    char json[256];
    int n=snprintf(json,sizeof json,"{\"type\":\"%s\",\"key\":\"a\",\"word\":\"字\",\"%s\":%s}",type,field,value);
    assert(n>0 && (size_t)n<sizeof json);
    yyjson_doc *d=yyjson_read(json,(size_t)n,0);
    assert(d);
    bool simplified=false;
    zc_request r={0};
    bool ok=zc_ipc_request(yyjson_doc_get_root(d),&r,&simplified);
    yyjson_doc_free(d);
    *out=r;
    return ok;
}

static void expect_index(const char *type, const char *field, const char *value, size_t want) {
    zc_request r;
    if (!parse(type,field,value,&r) || r.index!=want) {
        fprintf(stderr,"%s %s=%s：index %zu，應為 %zu\n",type,field,value,r.index,want);
        assert(false);
    }
}

static void expect_length(const char *type, const char *value, size_t want) {
    zc_request r;
    if (!parse(type,"length",value,&r) || r.length!=want) {
        fprintf(stderr,"%s length=%s：length %zu，應為 %zu\n",type,value,r.length,want);
        assert(false);
    }
}

static void expect_rejected(const char *type, const char *field, const char *value) {
    zc_request r;
    if (parse(type,field,value,&r)) {
        fprintf(stderr,"%s %s=%s 被接受：index %zu、length %zu\n",type,field,value,r.index,r.length);
        assert(false);
    }
}

int main(void) {
    char size_max[32], size_over[32], u32_over[32];
    snprintf(size_max,sizeof size_max,"%" PRIu64,(uint64_t)SIZE_MAX);
    snprintf(size_over,sizeof size_over,"%" PRIu64,(uint64_t)SIZE_MAX+1); // 64 位元時會繞回 0，下面分開處理
    snprintf(u32_over,sizeof u32_over,"%" PRIu64,(uint64_t)UINT32_MAX+2);

    // 正常值與既有的負值語意
    expect_index("select","index","3",3);
    expect_index("select","index","-1",SIZE_MAX);
    expect_index("page","index","0",0);
    expect_index("cursor","to","2",2);
    expect_index("cursor","to","-5",0);
    expect_index("fix","to","-1",SIZE_MAX);
    expect_index("display","columns","4",4);
    expect_index("display","columns","-1",0);
    expect_index("candidates","length","2",2);
    expect_length("fix","3",3);
    expect_length("fix","-2",0);
    expect_length("literal","-1",SIZE_MAX);
    expect_length("literal","1",1);

    // 上界：剛好是 SIZE_MAX 的值在 32 位元平台放得下，照原值傳入（64 位元的 SIZE_MAX 超出 int64，被拒絕）
    if ((uint64_t)SIZE_MAX<=(uint64_t)INT64_MAX) {
        expect_index("select","index",size_max,SIZE_MAX);
        expect_index("cursor","to",size_max,SIZE_MAX);
        expect_length("fix",size_max,SIZE_MAX);
        const char *fields[][2]={{"select","index"},{"page","index"},{"cursor","to"},{"fix","to"},
            {"nine_reading","to"},{"display","columns"},{"candidates","length"},{"fix","length"},{"literal","length"}};
        for (size_t i=0; i<sizeof fields/sizeof *fields; ++i) {
            expect_rejected(fields[i][0],fields[i][1],size_over); // SIZE_MAX+1 轉型後是 0
            expect_rejected(fields[i][0],fields[i][1],u32_over);  // 2^32+1 轉型後是 1，會選到別的候選
            expect_rejected(fields[i][0],fields[i][1],"9223372036854775807");
        }
    } else {
        expect_rejected("select","index",size_max);
        expect_index("select","index",u32_over,(size_t)UINT32_MAX+2);
        expect_length("fix",u32_over,(size_t)UINT32_MAX+2);
        expect_index("cursor","to","9223372036854775807",(size_t)INT64_MAX);
    }
    expect_rejected("select","index","18446744073709551615");
    puts("ipc_request ok");
    return 0;
}
