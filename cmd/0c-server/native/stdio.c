// 0c-cli 與評測工具的獨立輸入框。只讀取呼叫端明確指定的資料，不開桌面端點。
// 第一行是 internal/nativeinput.Options，之後每行一個 JSON 請求及回覆。
#include "host.h"
#include "adapt.h"
#include "custom.h"
#include "supervisor.h"
#include "package.h"
#include "transport.h"
#include "recall.h"
#include "codec.h"
#include "data.h"
#include "user_file.h"
#include "table.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

typedef struct {
    zc_data *data;
    const char *data_dir;
    zc_table_file *table; // 行列、大易
    zc_personal *model;
    zc_custom *vocab;
    zc_session *session;
    zc_charfreq *chars;
    zc_writer *writer;
    zc_user_file *file;
    zc_symbols_file symbols; // symbols.txt，與個人檔同層（同桌面引擎）
    zc_recall recall;
    zc_capture capture;
    zc_rerank_options rank;
    bool replay, evaluation, fuzzy_eval, timed;
    zc_auto_policy policy;
    zc_package *package;
    zc_supervisor *supervisor;
    int64_t timeout_ns;
    uint64_t calls, scored, timeouts, errors, unavailable, total_us;
} console;

static bool enabled(field *obj, const char *key) {
    return yyjson_get_bool(yyjson_obj_get(obj,key));
}

static zc_symbol_menu_key symbol_menu_key(field *obj) {
    const char *value=zc_ipc_string(obj,"SymbolMenuKey");
    if (value && !strcmp(value,"shift_apostrophe")) return ZC_SYMBOL_MENU_SHIFT_APOSTROPHE;
    if (value && !strcmp(value,"backtick")) return ZC_SYMBOL_MENU_BACKTICK;
    return ZC_SYMBOL_MENU_BOTH;
}

static size_t eval_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    console *c=host;
    int64_t start=zc_monotonic_ns();
    ++c->calls;
    zc_worker *w=zc_supervisor_begin_ns(c->supervisor,c->timeout_ns);
    size_t count=w ? zc_worker_score(w,packed,bytes,scores,rows) : 0;
    if (!w) ++c->unavailable;
    else if (count) ++c->scored;
    else if (zc_worker_timed_out(w)) ++c->timeouts;
    else ++c->errors;
    c->total_us+=(uint64_t)(zc_monotonic_ns()-start)/1000;
    return count;
}

static bool fuzzy_eval(console *c, field *eval, zc_options *options) {
    field *policy=yyjson_obj_get(eval,"Policy");
    field *margin=yyjson_obj_get(policy,"Margin"), *single=yyjson_obj_get(policy,"Short");
    field *extra=yyjson_obj_get(policy,"PerExtra"), *neural=yyjson_obj_get(policy,"NeuralExtra");
    if (!yyjson_is_num(margin) || !yyjson_is_num(single) || !yyjson_is_num(extra) || !yyjson_is_num(neural))
        return false;
    c->policy=(zc_auto_policy){yyjson_get_num(margin),yyjson_get_num(single),
                               yyjson_get_num(extra),yyjson_get_num(neural)};
    options->auto_policy=&c->policy;
    c->fuzzy_eval=true;
    field *model=yyjson_obj_get(eval,"Model");
    if (!model || yyjson_is_null(model)) return true;
    const char *path=zc_ipc_string(model,"Package"), *exe=zc_ipc_string(model,"Worker");
    uint64_t threads=yyjson_get_uint(yyjson_obj_get(model,"Threads"));
    uint64_t timeout=yyjson_get_uint(yyjson_obj_get(model,"Timeout"));
    if (!path || !exe || !timeout || timeout>100000000 || !threads || threads>8) return false;
    c->timeout_ns=(int64_t)timeout;
    c->package=zc_package_prepare(path,zc_data_digest(c->data));
    if (!c->package) {
        fputs("無法載入配對的神經選字套件\n",stderr);
        return false;
    }
    zc_worker_config cfg=zc_package_worker(c->package,exe,(unsigned)threads);
    c->supervisor=zc_supervisor_new(&cfg,NULL);
    if (!zc_supervisor_wait(c->supervisor)) {
        fputs("神經選字評測啟動失敗\n",stderr);
        return false;
    }
    c->rank=*zc_package_select(c->package);
    c->rank.model.host=c;
    c->rank.model.score=eval_score;
    options->rerank=&c->rank;
    return true;
}

static bool input_options(console *c, field *obj, zc_options *out) {
    static const char *const layouts[]={"standard","eten","hsu","pinyin","xiaohe"};
    const char *keyboard=zc_ipc_string(obj,"Layout");
    if (!keyboard) return false;
    size_t i=0;
    while (i<sizeof(layouts)/sizeof(*layouts) && strcmp(keyboard,layouts[i])) ++i;
    if (i==sizeof(layouts)/sizeof(*layouts)) return false;
    static const struct { const char *name; zc_input_kind kind; } kinds[]={
        {"cangjie",ZC_KIND_CANGJIE},{"quick",ZC_KIND_QUICK},{"array",ZC_KIND_ARRAY},{"dayi",ZC_KIND_DAYI}};
    const char *name=yyjson_get_str(yyjson_obj_get(obj,"Kind"));
    zc_input_kind kind=ZC_KIND_ZHUYIN;
    for (size_t k=0; name && k<sizeof(kinds)/sizeof(*kinds); ++k) if (!strcmp(name,kinds[k].name)) kind=kinds[k].kind;
    if (name && kind==ZC_KIND_ZHUYIN) return false;
    *out=(zc_options){
        .kind=kind,
        .layout=(zc_layout)i,
        .dictionary=zc_data_english(c->data),
        .document_weight=zc_data_document_weight(c->data),
        .selection_keys=zc_ipc_string(obj,"SelectionKeys"),
        .candidate_columns=(unsigned)yyjson_get_uint(yyjson_obj_get(obj,"CandidateColumns")),
        .candidate_before_cursor=enabled(obj,"CandidateBeforeCursor"),
        .fuzzy_select=(unsigned)yyjson_get_uint(yyjson_obj_get(obj,"FuzzySelect")),
        .fuzzy_auto=(unsigned)yyjson_get_uint(yyjson_obj_get(obj,"FuzzyAuto")),
        .mixed_input=enabled(obj,"MixedInput"),
        .english_autocomplete=enabled(obj,"EnglishAutocomplete"),
        .toneless=enabled(obj,"Toneless"),
        .nine_segment=enabled(obj,"NineSegment"),
        .mixed_with_toneless=enabled(obj,"MixedWithToneless"),
        .abbreviation=enabled(obj,"Abbreviation"),
        .disable_emoji=enabled(obj,"DisableEmoji"),
        .hide_equals=enabled(obj,"HideEquals"),
        .esc_keep_composition=enabled(obj,"EscKeepComposition"),
        .space_inserts_space=enabled(obj,"SpaceInsertsSpace"),
        .advance_after_select=enabled(obj,"AdvanceAfterSelect"),
        .chinese_completion_off=enabled(obj,"ChineseCompletionOff"),
        .auto_candidates=enabled(obj,"AutoCandidates"),
        .right_accepts_rewrite=enabled(obj,"RightAcceptsRewrite"),
        .ctrl_punct=enabled(obj,"CtrlPunct"),
        .symbol_menu_key=symbol_menu_key(obj),
        .shift_symbol_halfwidth=enabled(obj,"ShiftSymbolHalfwidth"),
        .all_symbols_halfwidth=enabled(obj,"AllSymbolsHalfwidth"),
        .cjk_latin_space=enabled(obj,"CJKLatinSpace"),
        .cjk_digit_space=enabled(obj,"CJKDigitSpace"),
        .error_hint=enabled(obj,"ZhuyinErrorHint"),
        .no_learning=enabled(obj,"NoLearning"),
        .caps_lock_english=enabled(obj,"CapsLockEnglish"),
        .output_simplified=enabled(obj,"OutputSimplified")
    };
    return true;
}

static bool configure(console *c, field *obj, const char *path) {
    zc_options options;
    if (!input_options(c,obj,&options)) return false;
    if (options.kind!=ZC_KIND_ZHUYIN) {
        // 字根不讀寫個人資料。
        const zc_lexicon *lex=NULL;
        if (path) return false;
        if (options.kind==ZC_KIND_QUICK) lex=zc_data_quick(c->data);
        else if (options.kind==ZC_KIND_CANGJIE) lex=zc_data_cangjie(c->data);
        else {
            zc_table_free(c->table);
            c->table=zc_table_builtin(c->data_dir,yyjson_get_str(yyjson_obj_get(obj,"Kind")));
            if (!c->table) return false;
            options.table=zc_table_get(c->table);
            options.char_frequency=zc_data_cangjie(c->data);
            options.selection_keys=options.table->select;
            lex=options.table->lex;
        }
        zc_personal_free(c->model);
        c->model=lex ? zc_root_personal(lex) : NULL;
        if (!c->model) return false;
    }
    c->replay=enabled(obj,"Replay");
    c->evaluation=enabled(obj,"Evaluation");
    if (c->evaluation && (path || !c->replay)) return false;
    field *eval=yyjson_obj_get(obj,"FuzzyEval");
    if (eval && !yyjson_is_null(eval) && (!c->evaluation || !fuzzy_eval(c,eval,&options))) return false;
    if (path) {
        zc_store_status status;
        if (c->replay) status=zc_user_read(c->model,path);
        else {
            zc_writer_claim(path,0,NULL,NULL,&c->writer);
            if (!zc_writer_writable(c->writer)) {
                fputs("無法取得個人資料寫入鎖\n",stderr);
                return false;
            }
            status=zc_user_open(c->model,c->writer,&c->file);
        }
        if (status==ZC_STORE_NEWER) fputs("個人資料由較新版本寫成，本次不讀入也不存檔\n",stderr);
        else if (status!=ZC_STORE_OK) {
            fputs("無法讀取個人資料\n",stderr);
            return false;
        }
    }
    zc_symbols_file_free(&c->symbols);
    if (path) zc_symbols_file_init(&c->symbols,path);
    options.symbol_file=zc_symbols_file_read;
    options.symbol_host=&c->symbols;
    c->session=zc_session_new(c->model,zc_data_lm(c->data),options);
    return c->session!=NULL;
}

typedef struct { doc *d; value *items; } details;

static bool explain(void *ctx, size_t at, const char *word, const char *typed,
                    const char *matched, bool selected, double gain, double threshold) {
    details *list=ctx;
    doc *d=list->d;
    value *row=yyjson_mut_arr_add_obj(d,list->items);
    return row && yyjson_mut_obj_add_uint(d,row,"At",at) &&
        yyjson_mut_obj_add_str(d,row,"Word",word) &&
        yyjson_mut_obj_add_str(d,row,"Typed",typed) &&
        yyjson_mut_obj_add_str(d,row,"Matched",matched) &&
        yyjson_mut_obj_add_bool(d,row,"Selected",selected) &&
        yyjson_mut_obj_add_real(d,row,"Gain",gain) &&
        yyjson_mut_obj_add_real(d,row,"Threshold",threshold);
}

static bool learned(console *c, doc *d, value *reply) {
    value *list=yyjson_mut_obj_add_arr(d,reply,"learned");
    zc_learned *rows=NULL;
    size_t count=0;
    if (!list || !zc_learned_list(c->model,&rows,&count)) return false;
    bool ok=true;
    for (size_t i=0; ok && i<count; ++i)
        if (rows[i].phrase) ok=yyjson_mut_arr_add_strn(d,list,rows[i].word.surface,rows[i].word.bytes);
    free(rows);
    return ok;
}

// 只重用不可變的資料包。每個權重、每個案例都從空白個人模型開始。
static bool fresh(console *c, field *obj) {
    field *weight=yyjson_obj_get(obj,"weight");
    double w=yyjson_get_num(weight);
    if (!yyjson_is_num(weight) || !(w>=0 && w<=1)) return false;
    zc_session_free(c->session);
    c->session=NULL;
    zc_personal_free(c->model);
    zc_custom_free(c->vocab);
    c->vocab=NULL;
    c->model=zc_personal_new(zc_data_lexicon(c->data));
    zc_options options={.document_weight=w,.dictionary=zc_data_english(c->data)};
    field *keyboard=yyjson_obj_get(obj,"keyboard");
    c->timed=keyboard!=NULL;
    if (keyboard) {
        if (!input_options(c,keyboard,&options)) return false;
        // 字頻表只讀取同一份系統詞庫和語言模型。逐句重建輸入框時可重用。
        if (options.toneless || options.layout>=ZC_PINYIN) {
            if (!c->chars) c->chars=zc_charfreq_new(zc_data_lexicon(c->data),zc_data_lm(c->data));
            if (!c->chars) return false;
            options.chars=c->chars;
        }
    }
    zc_tuning tuning;
    field *params=yyjson_obj_get(obj,"tuning");
    if (params) {
        field *beam=yyjson_obj_get(params,"Beam"), *mu=yyjson_obj_get(params,"Mu");
        field *cont=yyjson_obj_get(params,"Continue"), *suggest=yyjson_obj_get(params,"Suggest");
        field *min=yyjson_obj_get(suggest,"MinConf"), *cost=yyjson_obj_get(suggest,"AttentionCost");
        field *rewrite=yyjson_obj_get(suggest,"MinRewriteConf");
        if (!yyjson_is_uint(beam) || yyjson_get_uint(beam)>SIZE_MAX ||
            !yyjson_is_num(cont) || !yyjson_is_num(min) || !yyjson_is_num(cost) ||
            !yyjson_is_num(rewrite) || !yyjson_is_num(mu) ||
            !zc_personal_set_mu(c->model,yyjson_get_num(mu))) return false;
        tuning=(zc_tuning){.beam=(size_t)yyjson_get_uint(beam),.continuation=yyjson_get_num(cont),
            .min_conf=yyjson_get_num(min),.attention_cost=yyjson_get_num(cost),
            .min_rewrite_conf=yyjson_get_num(rewrite),.rewrite_prefix=enabled(suggest,"RewritePrefix"),
            .separate_continuation=enabled(params,"SeparateContinuation")};
        options.tuning=&tuning;
        field *vocab=yyjson_obj_get(obj,"vocab");
        if (vocab) {
            zc_store_status status=zc_custom_load(yyjson_get_str(vocab),yyjson_get_len(vocab),&c->vocab);
            if (status!=ZC_STORE_OK) {
                fputs(status==ZC_STORE_NEWER ? "自訂詞彙檔由較新版本寫成，無法評測\n" :
                      "無法載入評測用的自訂詞彙檔\n",stderr);
                return false;
            }
            if (enabled(obj,"add")) {
                if (!zc_personal_replay_custom(c->model,c->vocab)) {
                    fputs("無法分批加入評測用的自訂詞\n",stderr);
                    return false;
                }
                zc_custom_free(c->vocab);
                c->vocab=NULL;
            } else zc_personal_set_custom(c->model,c->vocab);
        }
    }
    if (enabled(obj,"capture")) {
        c->rank=(zc_rerank_options){.model={.host=&c->capture,.allow_partial=enabled(obj,"partial")},
                                   .observe=zc_capture_request};
        options.rerank=&c->rank;
    }
    c->session=zc_session_new(c->model,zc_data_lm(c->data),options);
    return c->session!=NULL;
}

// 由離線工具提供個人資料內容，不對指定路徑取鎖或寫回。
static bool simulate(console *c, field *obj, doc *d, value *reply) {
    field *store=yyjson_obj_get(obj,"store"), *lift=yyjson_obj_get(obj,"habit_lift");
    if (!yyjson_is_num(lift) || !fresh(c,obj)) return false;
    if (store && (!yyjson_is_str(store) ||
        zc_personal_load(c->model,yyjson_get_str(store),yyjson_get_len(store))!=ZC_STORE_OK)) {
        fputs("無法載入模擬用的個人資料\n",stderr);
        return false;
    }
    if (yyjson_get_num(lift)>=0 && !zc_personal_set_habit_lift(c->model,yyjson_get_num(lift))) return false;
    // 評測既有資料時保留未設定時間的狀態。只有打字模擬才補預設時間。
    bool replay=enabled(obj,"preserve_clock");
    int64_t now=zc_personal_time(c->model,replay ? 0 : 1790000000);
    if (!replay) zc_personal_advance(c->model,now);
    if (replay) {
        field *prior=yyjson_obj_get(obj,"type_prior");
        if (!yyjson_is_num(prior) || (yyjson_get_num(prior)>=0 &&
            !zc_personal_set_type_prior(c->model,yyjson_get_num(prior)))) return false;
        if (!yyjson_mut_obj_add_true(d,reply,"restored")) return false;
    }
    return (!c->timed || yyjson_mut_obj_add_true(d,reply,"keyboard")) &&
           yyjson_mut_obj_add_sint(d,reply,"time",now);
}

static bool prune(console *c, field *obj, doc *d, value *reply) {
    zc_prune_policy p=zc_default_prune_policy();
    struct { const char *name; double *dst; } thresholds[]={
        {"Share",&p.share},{"Evidence",&p.evidence},{"Margin",&p.margin}
    };
    for (size_t i=0; i<sizeof(thresholds)/sizeof(*thresholds); ++i) {
        field *v=yyjson_obj_get(obj,thresholds[i].name);
        if (!yyjson_is_num(v)) return false;
        if (yyjson_get_num(v)>=0) *thresholds[i].dst=yyjson_get_num(v);
    }
    field *pairs=yyjson_obj_get(obj,"MaxPairs"), *evidence=yyjson_obj_get(obj,"MaxEvidence");
    if (!yyjson_is_int(pairs) || !yyjson_is_int(evidence)) return false;
    if (yyjson_is_uint(pairs)) p.max_pairs=(size_t)yyjson_get_uint(pairs);
    if (yyjson_is_uint(evidence)) p.max_evidence=(size_t)yyjson_get_uint(evidence);
    zc_prune_stats st;
    value *stats=yyjson_mut_obj_add_obj(d,reply,"stats");
    return stats && zc_personal_prune(c->model,zc_data_lm(c->data),&p,false,&st) &&
        yyjson_mut_obj_add_uint(d,stats,"Bi",st.bi) &&
        yyjson_mut_obj_add_uint(d,stats,"Ctx",st.context) &&
        yyjson_mut_obj_add_uint(d,stats,"Uni",st.uni) &&
        yyjson_mut_obj_add_uint(d,stats,"Uses",st.uses) &&
        yyjson_mut_obj_add_uint(d,stats,"EvidenceByContext",st.pair_evidence) &&
        yyjson_mut_obj_add_uint(d,stats,"EvidenceByWord",st.word_evidence) &&
        yyjson_mut_obj_add_uint(d,stats,"Confirmed",st.confirmed) &&
        yyjson_mut_obj_add_uint(d,stats,"ZhuyinKeys",st.zhuyin_keys) &&
        yyjson_mut_obj_add_uint(d,stats,"PhraseSeen",st.seen);
}

static bool handle(console *c, field *obj, doc *d, value *reply) {
    field *op=yyjson_obj_get(obj,"op");
    if (c->evaluation && yyjson_equals_str(op,"simulate")) return simulate(c,obj,d,reply);
    if (c->evaluation && yyjson_equals_str(op,"advance")) {
        field *now=yyjson_obj_get(obj,"time");
        if (!yyjson_is_uint(now) || yyjson_get_uint(now)>INT64_MAX) return false;
        zc_personal_advance(c->model,yyjson_get_sint(now));
        return yyjson_mut_obj_add_true(d,reply,"ready");
    }
    if (c->evaluation && yyjson_equals_str(op,"prune")) return prune(c,yyjson_obj_get(obj,"policy"),d,reply);
    if (c->evaluation && yyjson_equals_str(op,"store")) {
        char *data=NULL;
        size_t size=0;
        if (zc_personal_save(c->model,&data,&size)!=ZC_STORE_OK) return false;
        bool ok=yyjson_mut_obj_add_strncpy(d,reply,"store",data,size);
        free(data);
        return ok;
    }
    if (c->evaluation && yyjson_equals_str(op,"fresh"))
        return fresh(c,obj) && yyjson_mut_obj_add_true(d,reply,"ready") &&
               (!c->timed || yyjson_mut_obj_add_true(d,reply,"keyboard")) &&
               (!yyjson_obj_get(obj,"tuning") || yyjson_mut_obj_add_true(d,reply,"tuned")) &&
               (!enabled(obj,"capture") || yyjson_mut_obj_add_true(d,reply,"capture"));
    if (c->evaluation && (yyjson_equals_str(op,"nbest") || yyjson_equals_str(op,"search") ||
                          yyjson_equals_str(op,"compare") || yyjson_equals_str(op,"audit") || yyjson_equals_str(op,"diagnose")))
        return zc_eval_search(&c->recall,c->data,c->session,obj,d,reply);
    // 離線回歸查詢系統詞對加上個人計數後的機率，不限定讀音。
    if (c->evaluation && yyjson_equals_str(op,"probability")) {
        const char *left=zc_ipc_string(obj,"left"), *word=zc_ipc_string(obj,"word");
        if (!left || !*left || !word || !*word) return false;
        zc_entry a={.surface=left,.bytes=strlen(left)}, b={.surface=word,.bytes=strlen(word)};
        const zc_lm *lm=zc_data_lm(c->data);
        uint32_t i=zc_lm_find(lm,left,a.bytes), j=zc_lm_find(lm,word,b.bytes);
        double p=zc_probability(c->model,a,b,zc_lm_uni(lm,j),zc_lm_bi(lm,i,j),false,NULL);
        return yyjson_mut_obj_add_real(d,reply,"probability",p);
    }
    if (c->evaluation && yyjson_equals_str(op,"total"))
        return yyjson_mut_obj_add_real(d,reply,"total",zc_personal_total(c->model));
    if (yyjson_equals_str(op,"learned")) return learned(c,d,reply);
    if (yyjson_equals_str(op,"why")) {
        details list={d,yyjson_mut_obj_add_arr(d,reply,"changes")};
        if (c->fuzzy_eval) {
            value *stats=yyjson_mut_obj_add_obj(d,reply,"stats");
            if (!stats || !yyjson_mut_obj_add_uint(d,stats,"Calls",c->calls) ||
                !yyjson_mut_obj_add_uint(d,stats,"Scored",c->scored) ||
                !yyjson_mut_obj_add_uint(d,stats,"Timeouts",c->timeouts) ||
                !yyjson_mut_obj_add_uint(d,stats,"Errors",c->errors) ||
                !yyjson_mut_obj_add_uint(d,stats,"Unavailable",c->unavailable) ||
                !yyjson_mut_obj_add_uint(d,stats,"TotalUS",c->total_us)) return false;
        }
        return list.items && zc_visit_auto(c->session,explain,&list);
    }
    zc_request r;
    zc_snapshot v;
    bool simplified;
    if (!zc_ipc_request(obj,&r,&simplified)) return false;
    if (!c->replay) zc_personal_advance(c->model,time(NULL));
    // CLI 沒有桌面設定寫入回呼，與舊版相同，回傳目前畫面和 handled=false。
    if (simplified) r.action=ZC_VIEW;
    c->capture=(zc_capture){.d=d};
    // 鍵盤評測只量核心處理時間，排除程序往返和快照編碼。
    int64_t start=c->timed ? zc_monotonic_ns() : 0;
    bool ok=zc_handle(c->session,r,&v);
    if (c->timed && !yyjson_mut_obj_add_sint(d,reply,"engine_ns",zc_monotonic_ns()-start)) ok=false;
    free((void *)r.neighbors);
    if (!ok || c->capture.failed) return false;
    if (c->capture.request && !yyjson_mut_obj_add_val(d,reply,"ranking",c->capture.request)) return false;
    if (simplified) v.handled=false;
    if (c->file && ((v.commit && *v.commit) || v.personal_changed || r.action==ZC_FORGET) &&
        zc_user_flush(c->file,zc_data_lm(c->data),NULL)!=ZC_STORE_OK) {
        fputs("無法儲存個人資料\n",stderr);
        return false;
    }
    return zc_ipc_snapshot(d,reply,&v);
}

static bool exchange(console *c, const char *line, const char *path) {
    yyjson_doc *input=yyjson_read(line,strlen(line),0);
    field *obj=yyjson_doc_get_root(input);
    doc *d=yyjson_mut_doc_new(NULL);
    value *reply=yyjson_mut_obj(d);
    bool ok=false;
    if (reply && yyjson_is_obj(obj)) {
        if (!c->session) {
            ok=configure(c,obj,path) && yyjson_mut_obj_add_true(d,reply,"ready");
            if (ok && c->fuzzy_eval) ok=yyjson_mut_obj_add_true(d,reply,"fuzzy_eval");
            if (ok && c->evaluation && zc_data_has_document_weight(c->data))
                ok=yyjson_mut_obj_add_real(d,reply,"weight",zc_data_document_weight(c->data));
        } else ok=handle(c,obj,d,reply);
    }
    if (ok) {
        yyjson_mut_doc_set_root(d,reply);
        char *json=yyjson_mut_write(d,0,NULL);
        ok=json && puts(json)>=0 && !fflush(stdout);
        free(json);
    }
    yyjson_mut_doc_free(d);
    yyjson_doc_free(input);
    return ok;
}

int zc_host_stdio(int argc, char **argv) {
    if (argc!=3 && argc!=4) return 2;
    const char *failed=NULL;
    console c={.data=zc_data_open(argv[2],&failed),.data_dir=argv[2]};
    if (!c.data) {
        fprintf(stderr,"無法讀取資料包 %s\n",failed ? failed : argv[2]);
        return 1;
    }
    int status=1;
    char *line=malloc(ZC_IPC_MAX_FRAME+2);
    c.model=zc_personal_new(zc_data_lexicon(c.data));
    if (line && c.model) {
        while (fgets(line,ZC_IPC_MAX_FRAME+2,stdin)) {
            // 大型模擬存檔可能超過單一按鍵訊框。僅評測用的匿名管道可續讀。
            size_t used=strlen(line);
            while (used && line[used-1]!='\n') {
                if (!c.evaluation || used>SIZE_MAX-ZC_IPC_MAX_FRAME-2) goto done;
                char *next=realloc(line,used+ZC_IPC_MAX_FRAME+2);
                if (!next) goto done;
                line=next;
                if (!fgets(line+used,ZC_IPC_MAX_FRAME+2,stdin)) goto done;
                used+=strlen(line+used);
            }
            if (!used || !exchange(&c,line,argc==4 ? argv[3] : NULL)) goto done;
        }
        if (c.session && !ferror(stdin)) status=0;
    }
done:
    free(line);
    zc_session_free(c.session);
    zc_symbols_file_free(&c.symbols);
    zc_charfreq_free(c.chars);
    zc_supervisor_free(c.supervisor);
    zc_package_free(c.package);
    zc_user_close(c.file);
    zc_writer_release(&c.writer);
    zc_personal_free(c.model);
    zc_custom_free(c.vocab);
    zc_recall_free(&c.recall);
    zc_table_free(c.table);
    zc_data_close(c.data);
    return status;
}
