#ifndef ZC_TEST_TOUCH_PROBE_H
#define ZC_TEST_TOUCH_PROBE_H

// codec.h 與 store.h 使用不同的 field 型別。只借用 IPC 的請求與快照轉換。
bool zc_ipc_request(yyjson_val *, zc_request *, bool *);

// 讀序列模型真正收到的 base、tone 和每列的首字。大幅偏好「米」，
// 讓錯誤放行不同拼法時的候選足以超過「你好」。
typedef struct {
    zc_vocab *vocab;
    bool preferred_mi, reading_ok;
} touch_ranker;

static size_t touch_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    touch_ranker *r=host;
    size_t l=field64(packed,0), p=field64(packed,1), n=field64(packed,3);
    assert(rows==field64(packed,2) && bytes==8*(4+5*l+p+2*rows*n)+l*l);
    assert(l>=4 && n==2 && field64(packed,5)==SEP);
    r->reading_ok=field64(packed,4+l+2)==(size_t)zc_base_id(r->vocab,"ㄋㄧ") &&
                  field64(packed,4+l+3)==(size_t)zc_base_id(r->vocab,"ㄏㄠ") &&
                  !field64(packed,4+2*l+2) && !field64(packed,4+2*l+3);
    size_t mi=(size_t)zc_char_id(r->vocab,0x7c73)-TARGET_OFFSET;
    for (size_t i=0, at=4+5*l+p+rows*n; i<rows; ++i,at+=n) {
        bool preferred=field64(packed,at)==mi;
        r->preferred_mi|=preferred;
        scores[i]=preferred ? 100.0f : 0.0f;
    }
    return rows;
}

static void touch_rank_setup(touch_ranker *r, zc_rerank_options *options) {
    const char *json="{\"characters\":[\"你\",\"泥\",\"米\",\"買\",\"咪\",\"妮\",\"奶\",\"好\"],"
                     "\"bases\":[\"ㄋㄧ\",\"ㄇㄧ\",\"ㄇㄞ\",\"ㄋㄞ\",\"ㄏㄠ\"]}";
    if (!r->vocab) r->vocab=zc_vocab_new(json,strlen(json));
    assert(r->vocab);
    r->preferred_mi=r->reading_ok=false;
    *options=(zc_rerank_options){.weight=100,
        .model={.host=r,.vocab=r->vocab,.unknown_tones=true,.score=touch_score}};
}

// 額外觀察組字內的讀音、鎖定與合併前的鍵。正式 IPC 不需要傳這些欄位。
static void touch_state(yyjson_mut_doc *d, yyjson_mut_val *root, const zc_session *s) {
    assert(yyjson_mut_obj_add_strcpy(d,root,"pending",zc_pending(&s->comp).text));
    assert(yyjson_mut_obj_add_bool(d,root,"pendingNear",s->pending_keys!=NULL));
    assert(yyjson_mut_obj_add_bool(d,root,"ninePending",zc_nine_pending(s->nine)));
    yyjson_mut_val *cells=yyjson_mut_obj_add_arr(d,root,"cells");
    assert(cells);
    for (size_t i=0; i<s->n; ++i) {
        const cell *c=s->cells+i;
        yyjson_mut_val *o=yyjson_mut_arr_add_obj(d,cells);
        assert(o && yyjson_mut_obj_add_strcpy(d,o,"reading",zc_reading_at(s,i).text));
        assert(yyjson_mut_obj_add_bool(d,o,"untoned",c->untoned));
        assert(yyjson_mut_obj_add_bool(d,o,"abbreviated",c->abbreviated));
        assert(yyjson_mut_obj_add_bool(d,o,"near",c->touch!=NULL));
        assert(yyjson_mut_obj_add_str(d,o,"fixed",c->fixed));
        if (c->near_lock) assert(yyjson_mut_obj_add_str(d,o,"matched",c->locked_reading.text));
        assert(yyjson_mut_obj_add_uint(d,o,"span",c->span));
        assert(yyjson_mut_obj_add_uint(d,o,"rejected",c->rejected_len));
        if (c->rejected_len) assert(yyjson_mut_obj_add_uint(d,o,"reject",c->reject));
        zc_syllable parts[3];
        size_t count=zc_typed_at(s,i,parts);
        yyjson_mut_val *typed=yyjson_mut_obj_add_arr(d,o,"typed");
        assert(typed);
        for (size_t j=0; j<count; ++j) assert(yyjson_mut_arr_add_strcpy(d,typed,parts[j].text));
        if (c->nine.count) {
            zc_nine_readings r=zc_nine_at(s,i);
            yyjson_mut_val *readings=yyjson_mut_obj_add_arr(d,o,"nine");
            assert(readings && yyjson_mut_obj_add_str(d,o,"resolved",s->input[i].text));
            for (size_t j=0; j<r.count; ++j)
                assert(yyjson_mut_arr_add_strcpy(d,readings,r.readings[j].text));
        }
    }
    yyjson_mut_val *path=yyjson_mut_obj_add_arr(d,root,"path");
    assert(path);
    for (size_t i=0; i<s->count; ++i) {
        const segment *g=s->path+i;
        yyjson_mut_val *o=yyjson_mut_arr_add_obj(d,path);
        assert(o && yyjson_mut_obj_add_uint(d,o,"start",g->start));
        assert(yyjson_mut_obj_add_uint(d,o,"end",g->end));
        assert(yyjson_mut_obj_add_strn(d,o,"word",g->word,g->e.bytes));
        assert(yyjson_mut_obj_add_bool(d,o,"partial",g->partial));
    }
    assert(!*zc_reading_at(s,SIZE_MAX).text && !*zc_reading_at(s,s->n).text);
}

// 只有明確要求才重建音節格，避免在一般按鍵之間覆寫搜尋暫存。
static void touch_rows(yyjson_mut_doc *d, yyjson_mut_val *root, zc_session *s, const char *args) {
    size_t lo,hi;
    assert(sscanf(args,"%zu,%zu",&lo,&hi)==2 && lo<=hi && hi<=s->n && s->rows);
    zc_layout_rows(s,0,s->n,lo,hi,0,false);
    yyjson_mut_val *rows=yyjson_mut_obj_add_arr(d,root,"rows");
    assert(rows);
    for (size_t i=0; i<s->n; ++i) {
        const zc_reading_row *r=s->rows+i;
        yyjson_mut_val *o=yyjson_mut_arr_add_obj(d,rows);
        assert(o && yyjson_mut_obj_add_uint(d,o,"count",r->count));
        yyjson_mut_val *corrected=yyjson_mut_obj_add_arr(d,o,"corrected");
        assert(corrected && r->corrected.end<=r->count);
        for (size_t j=r->corrected.begin; j<r->corrected.end; ++j)
            assert(yyjson_mut_arr_add_str(d,corrected,r->items[j].reading.text));
    }
}

// 重現外殼還原組字、切換選項和另一個輸入框改動個人資料的時機。
// 這些狀態不能再送一顆鍵建立，否則會先關閉選單或清掉聯想詞。
static void touch_fixture(zc_session *s, const char *name, const char *arg) {
    if (!strcmp(name,"literal") || !strcmp(name,"reading")) {
        zc_snapshot v;
        assert(zc_handle(s,(zc_request){.action=ZC_VIEW,.key=""},&v));
        if (!strcmp(name,"reading")) {
            cell c={0};
            assert(s->n<s->capacity && strlen(arg)<sizeof(c.reading.text));
            strcpy(c.reading.text,arg);
            assert(zc_valid(&c.reading));
            zc_insert_cell(s,c);
        } else {
            const char *end=arg+strlen(arg);
            while (arg<end) {
                const char *start=arg;
                uint32_t ch;
                cell c={0};
                assert(s->n<s->capacity && zc_next_scalar(&arg,end,&ch));
                memcpy(c.literal,start,arg-start);
                zc_insert_cell(s,c);
            }
        }
        assert(zc_handle(s,(zc_request){.action=ZC_VIEW,.key=""},&v));
    } else if (!strcmp(name,"short_page")) {
        assert(s->menu_kind==PALETTE_MENU && s->options>2 && !s->highlight);
        while (s->options>2) {
            option o=s->menu[--s->options];
            free(o.word);
            free(o.readings);
            free(o.note);
            free(o.display);
        }
    } else if (!strcmp(name,"remember")) {
        assert(zc_palette_find(arg,false,NULL,NULL));
        zc_remember_palette(s,arg);
    } else if (!strcmp(name,"pause_prediction")) {
        assert(s->prediction_count);
        s->paused=true;
    } else if (!strcmp(name,"completion")) {
        assert(s->n && s->cells[0].span && s->cells[0].source==ZC_MANUAL);
        s->cells[0].source=ZC_COMPLETION;
        s->dirty=true;
    } else if (!strcmp(name,"legacy_uses")) {
        assert(setnum(s->model,USES,arg,1000));
    } else if (!strcmp(name,"manual")) {
        zc_syllable y={"ㄐㄧㄥˇ"};
        zc_range range=zc_lex_find(s->model->lex,&y,1,false);
        bool found=false;
        for (size_t i=range.begin; i<range.end; ++i) {
            zc_entry e;
            assert(zc_lex_entry(s->model->lex,i,&e));
            if (!zc_same(e,text(arg))) continue;
            assert(zc_personal_learn(s->model,&(zc_observation){e.index,ZC_MANUAL},1));
            found=true;
            break;
        }
        assert(found);
    } else if (!strcmp(name,"disable_suggestions")) s->d->tuning.min_conf=2;
    else if (!strcmp(name,"vocab_keys")) s->opt.vocab_keys=atoi(arg)!=0;
    else if (!strcmp(name,"composing")) {
        printf("%d\n",zc_session_composing(s));
        return;
    } else if (!strcmp(name,"symbol_group_missing")) {
        const char *const *group=zc_symbol_group(arg);
        assert(group);
        while (*group && zc_palette_find(*group,true,NULL,NULL)) ++group;
        puts(*group ? *group : "");
        return;
    } else assert(false);
    puts("0");
}

static void touch_probe(zc_session *s, const char *op, const char *arg) {
    if (strcmp(op,"send") && strcmp(op,"state") && strcmp(op,"rows")) {
        touch_fixture(s,op,arg);
        return;
    }
    yyjson_mut_doc *d=yyjson_mut_doc_new(NULL);
    assert(s && d);
    yyjson_mut_val *root=yyjson_mut_obj(d);
    assert(root);
    yyjson_mut_doc_set_root(d,root);
    yyjson_doc *input=NULL;
    zc_request req={0};
    zc_snapshot v={0};
    if (!strcmp(op,"rows")) {
        touch_rows(d,root,s,arg);
    } else {
        if (!strcmp(op,"send")) {
            bool simplified=false;
            input=yyjson_read(arg,strlen(arg),0);
            assert(input && zc_ipc_request(yyjson_doc_get_root(input),&req,&simplified));
            assert(zc_handle(s,req,&v) && zc_ipc_snapshot(d,root,&v));
        } else assert(!strcmp(op,"state"));
        touch_state(d,root,s);
    }
    char *json=yyjson_mut_write(d,0,NULL);
    assert(json);
    puts(json);
    free(json);
    yyjson_mut_doc_free(d);
    free((void *)req.neighbors);
    if (input) yyjson_doc_free(input);
}

#endif
