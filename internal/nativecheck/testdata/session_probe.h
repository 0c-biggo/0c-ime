// 只給 decode 測試程序使用。候選預覽沿用正式的快照序列化，保留 ID、鍵位、標籤與註記。
bool zc_ipc_snapshot(yyjson_mut_doc *, yyjson_mut_val *, const zc_snapshot *);

static void observe_session(zc_session *s, const char *name, const char *arg) {
    if (!strcmp(name,"preview") || !strcmp(name,"view")) {
        zc_snapshot v;
        if (!strcmp(name,"view")) {
            assert(zc_handle(s,(zc_request){.action=ZC_VIEW,.key=""},&v));
        } else {
            assert(zc_preview_pending(s,&v));
            if (!v.count) {
                puts("{}");
                return;
            }
        }
        yyjson_mut_doc *d=yyjson_mut_doc_new(NULL);
        assert(d);
        yyjson_mut_val *root=yyjson_mut_obj(d);
        assert(root && zc_ipc_snapshot(d,root,&v));
        yyjson_mut_doc_set_root(d,root);
        char *json=yyjson_mut_write(d,0,NULL);
        assert(json);
        puts(json);
        free(json);
        yyjson_mut_doc_free(d);
    } else if (!strcmp(name,"preview_completion")) {
        zc_session *t=s->touch_preview;
        zc_snapshot v;
        assert(t && zc_handle(t,(zc_request){.action=ZC_CLOSE,.key=""},&v));
        printf("%s\t%s\n",t->suggestion ? t->suggestion : "",v.suggestion);
    } else if (!strcmp(name,"spacing")) {
        yyjson_doc *d=yyjson_read(arg,strlen(arg),0);
        assert(d);
        yyjson_val *args=yyjson_doc_get_root(d);
        const char *input=yyjson_get_str(yyjson_arr_get(args,0));
        yyjson_val *words=yyjson_arr_get(args,1);
        zc_session tmp={.opt=s->opt,.verbatim_count=yyjson_arr_size(words)};
        tmp.commit=malloc(strlen(input)+1);
        assert(tmp.commit);
        strcpy(tmp.commit,input);
        if (tmp.verbatim_count) {
            tmp.verbatim=calloc(tmp.verbatim_count,sizeof(*tmp.verbatim));
            assert(tmp.verbatim);
            for (size_t i=0; i<tmp.verbatim_count; ++i)
                tmp.verbatim[i]=(char *)yyjson_get_str(yyjson_arr_get(words,i));
        }
        assert(zc_space_commit(&tmp));
        yyjson_mut_doc *out=yyjson_mut_doc_new(NULL);
        assert(out);
        yyjson_mut_doc_set_root(out,yyjson_mut_str(out,tmp.commit));
        char *json=yyjson_mut_write(out,0,NULL);
        assert(json);
        puts(json);
        free(json);
        yyjson_mut_doc_free(out);
        free(tmp.commit);
        free(tmp.verbatim);
        yyjson_doc_free(d);
    } else if (!strcmp(name,"english_left")) {
        const char *word=zc_english_left(s,s->n);
        puts(word ? word : "");
    } else if (!strcmp(name,"mixed")) printf("%d\n",s->opt.mixed_input);
    else if (!strcmp(name,"latin")) puts(s->latin);
    else if (!strcmp(name,"quiet")) {
        s->opt.error_hint=false;
        puts("0");
    } else if (!strcmp(name,"blocked")) printf("%d\n",s->blocked);
    else if (!strcmp(name,"origins")) {
        for (size_t i=0; i<s->n; ++i)
            putchar(!s->cells[i].tracked ? '-' : s->cells[i].assisted ? 'a' : 't');
        puts("");
    }
    else if (!strcmp(name,"literals")) {
        size_t count=0;
        for (size_t i=0; i<s->n; ++i) count += *s->cells[i].literal!=0;
        printf("%zu\n",count);
    }
    else if (!strcmp(name,"nine")) printf("%u\n",s->nine ? (unsigned)s->nine->count : 0);
    else if (!strcmp(name,"tone")) printf("%d\n",s->tone!=0);
    else if (!strcmp(name,"cycle")) printf("%d\n",s->cycle.count!=0);
    else if (!strcmp(name,"suggestion")) puts(s->suggestion ? s->suggestion : "");
    else if (!strcmp(name,"suggested")) {
        bool found=false;
        for (size_t i=0; i<s->n; ++i) found |= s->cells[i].suggested;
        printf("%d\n",found);
    } else if (!strcmp(name,"style")) {
        // 僅設定要觀察的按鍵規則，完整預設組合另走 IPC 的樣式測試。
        zc_input_style style={.version=1};
        if (!strcmp(arg,"microsoft")) style.shift_space=ZC_SHIFT_WIDTH;
        else if (!strcmp(arg,"chewing")) style.tab=ZC_TAB_SEGMENT;
        else if (!strcmp(arg,"mcbopomofo")) style.tab=ZC_TAB_CYCLE;
        else if (!strcmp(arg,"macos")) style.reopen_tone=true;
        else assert(false);
        s->opt.style=style;
        puts("0");
    } else assert(false);
}
