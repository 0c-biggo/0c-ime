// 0c-update 在沒有常駐服務時透過匿名管道交付一個詞彙指令。
// 檔案鎖由真正寫入的行程持有。即使呼叫端中途離開，也不會出現兩個寫入者。
#include "host.h"
#include "codec.h"
#include "data.h"
#include "user_file.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

static int offline(const zc_writer *writer, field *req, const char *dir) {
    int status=1;
    const char *op=zc_ipc_string(req,"op");
    if (!op || !*op) return 1;
    // 不讀 user.json、設定檔、模型或 API。只有標音與排名才需要系統詞庫。
    zc_data *data=dir && (!strcmp(op,"annotate") || !strcmp(op,"rank")) ? zc_data_open(dir,NULL) : NULL;
    zc_personal *model=zc_personal_new(data ? zc_data_lexicon(data) : zc_lex_empty());
    zc_engine *engine=NULL;
    zc_user_file *file=NULL;
    doc *d=yyjson_mut_doc_new(NULL);
    char *json=NULL;
    if (!model || !d) goto done;
    zc_store_status loaded=zc_user_open_vocab(model,writer,&file);
    if (loaded!=ZC_STORE_OK) {
        fputs(loaded==ZC_STORE_NEWER ? "自訂詞彙檔由較新版本寫成，請更新到最新版再修改\n" :
              "無法讀取自訂詞彙檔 vocab.json\n",stderr);
        goto done;
    }
    zc_personal_advance(model,time(NULL));
    engine=zc_engine_new(model,data ? zc_data_lm(data) : zc_lm_empty(),(zc_engine_options){0});
    value *reply=yyjson_mut_obj(d);
    zc_ipc_edit changed=ZC_NO_EDIT;
    if (!engine || !reply || !zc_ipc_vocab(d,reply,engine,req,&changed) || changed==ZC_LEARNING_EDIT) goto done;
    yyjson_mut_doc_set_root(d,reply);
    size_t len;
    json=yyjson_mut_write(d,0,&len);
    if (!json) goto done;
    if (changed==ZC_VOCAB_EDIT && zc_user_save(file)!=ZC_STORE_OK) {
        fputs("無法儲存自訂詞彙檔 vocab.json\n",stderr);
        goto done;
    }
    if (fwrite(json,1,len,stdout)==len && !fflush(stdout)) status=0;
done:
    free(json);
    yyjson_mut_doc_free(d);
    zc_engine_free(engine);
    zc_user_close(file);
    zc_personal_free(model);
    zc_data_close(data);
    return status;
}

int zc_host_vocab(int argc, char **argv) {
    if (argc!=3 && argc!=4) return 2;
    yyjson_doc *input=yyjson_read_fp(stdin,0,NULL,NULL);
    if (!input) return 1;
    zc_writer *writer=NULL;
    zc_writer_state state=zc_writer_claim(argv[2],0,NULL,NULL,&writer);
    // 只有尚未執行指令的鎖競爭才能請更新器改送常駐引擎。
    int status=1;
    if (state==ZC_WRITER_BUSY) status=20;
    else if (zc_writer_writable(writer))
        status=offline(writer,yyjson_doc_get_root(input),argc==4 ? argv[3] : NULL);
    zc_writer_release(&writer);
    yyjson_doc_free(input);
    return status;
}
