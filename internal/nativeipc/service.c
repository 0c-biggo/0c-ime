#include "service.h"
#include "custom.h"
#include "data.h"
#include "table.h"
#include "user_file.h"
#include <stdlib.h>
#include <stdio.h>
#include <string.h>

struct zc_service {
    zc_writer *writer;
    zc_writer_state lock;
    zc_data *data;
    zc_personal *model;
    zc_user_file *user, *vocab;
    zc_table_file *tables[ZC_KINDS];
    char *user_path, *data_dir; // 匯入的碼表與個人資料同一個目錄，內建的在資料包，用到才讀
    zc_engine *engine;
    zc_ipc_server *server;
    zc_ipc_options host;
    zc_settings settings;
    zc_symbols_file symbols; // symbols.txt，與設定檔同層，開符號選單時重讀
    zc_idle_keys keys;
    char digest[65], weight[40], words[32];
    zc_save_schedule schedule;
    const char *vocab_state;
    uint64_t saved_version;
    bool vocab_dirty;
#ifdef _WIN32
    uint64_t trimmed_key; // 已釋放時的最後輸入時間；有新輸入才會再釋放
#endif
};

void zc_service_free(zc_service *s) {
    if (!s) return;
    zc_ipc_free(s->server);
    zc_engine_free(s->engine);
    zc_user_close(s->vocab);
    zc_user_close(s->user);
    zc_personal_free(s->model);
    zc_data_close(s->data);
    for (size_t i=0; i<ZC_KINDS; ++i) zc_table_free(s->tables[i]);
    free(s->user_path);
    free(s->data_dir);
    zc_symbols_file_free(&s->symbols);
    zc_writer_release(&s->writer);
    free(s);
}

zc_ipc_server *zc_service_server(zc_service *s) { return s->server; }

static uint64_t now(void *ctx) {
    zc_service *s=ctx;
    return s->host.now(s->host.host);
}

static uint64_t version(zc_service *s) {
    return zc_custom_version(zc_personal_custom(s->model));
}

static zc_store_status save_vocab(zc_service *s) {
    if (!s->vocab || !zc_writer_writable(s->writer) ||
        (!s->vocab_dirty && version(s)==s->saved_version)) return ZC_STORE_OK;
    zc_store_status status=zc_user_save(s->vocab);
    s->vocab_dirty=status!=ZC_STORE_OK;
    if (!s->vocab_dirty) s->saved_version=version(s);
    return status;
}

zc_store_status zc_service_flush(zc_service *s, int64_t unix_seconds, bool force) {
    zc_personal_advance(s->model,unix_seconds);
    zc_engine_expire_learning(s->engine);
    if (!zc_writer_writable(s->writer)) return ZC_STORE_OK;
    if (!force && !zc_save_due(&s->schedule,now(s),zc_ipc_last_key(s->server))) return ZC_STORE_OK;
    if (s->user) {
        zc_store_status status=zc_user_flush_pending(s->user,zc_data_lm(s->data),&s->schedule,NULL);
        if (status!=ZC_STORE_OK) return status;
    }
    return force ? save_vocab(s) : ZC_STORE_OK;
}

static void changed(zc_service *s, bool urgent) {
    if (s->user && zc_writer_writable(s->writer)) zc_save_changed(&s->schedule,now(s),urgent);
}

static void committed(void *ctx) {
    zc_service *s=ctx;
    if (!zc_engine_settings(s->engine)->no_learning) changed(s,false);
    if (s->host.on_commit) s->host.on_commit(s->host.host);
}

static void forgot(void *ctx) {
    zc_service *s=ctx;
    changed(s,true);
    if (s->host.on_forget) s->host.on_forget(s->host.host);
}

static bool edited(void *ctx) {
    zc_service *s=ctx;
    // 字根自訂詞只改 vocab.json，沒有同步修改注音讀音或學習紀錄。
    if (!zc_engine_settings(s->engine)->root_words) changed(s,false);
    bool saved=save_vocab(s)==ZC_STORE_OK;
    if (s->host.on_vocab) s->host.on_vocab(s->host.host);
    return saved;
}

static const char *reset(void *ctx) {
    zc_service *s=ctx;
    if (!zc_writer_writable(s->writer))
        return "另一個輸入法引擎正在使用個人資料，無法清除學習紀錄；請登出再登入後再試";
    if (!s->user) return "個人資料由較新版本寫成，請更新到最新版再修改";
    zc_engine_reset_personal(s->engine);
    zc_save_take(&s->schedule);
    if (zc_user_save(s->user)==ZC_STORE_OK) {
        if (!zc_user_remove_legacy_temp(s->user))
            return "已清除學習紀錄，但無法移除舊版個人資料暫存檔";
        return NULL;
    }
    changed(s,true);
    return "已清除目前的學習紀錄，但寫入個人資料失敗";
}

static bool simplified(void *ctx, bool enabled) {
    zc_service *s=ctx;
    return s->host.save_simplified(s->host.host,enabled);
}

// 資料包已驗證完成。只取這次載入的內容，health 不重讀磁碟上的 manifest。
static void data_info(zc_service *s) {
    const uint8_t *digest=zc_data_digest(s->data);
    for (size_t i=0; i<32; ++i) snprintf(s->digest+i*2,3,"%02x",(unsigned)digest[i]);
    snprintf(s->words,sizeof(s->words),"%zu",zc_english_count(zc_data_english(s->data)));
    // 權重在 [0,1]，與 Go 的 %g 同樣用能讀回原值的最少有效位數。
    double w=zc_data_document_weight(s->data);
    for (int digits=1; digits<=17; ++digits) {
        snprintf(s->weight,sizeof(s->weight),"%.*g",digits,w);
        if (strtod(s->weight,NULL)==w) break;
    }
    char *comma=strchr(s->weight,',');
    if (comma) *comma='.';
}

static const char *boolean(bool value) { return value ? "true" : "false"; }

static bool input_info(const zc_options *o, zc_ipc_info *out) {
    static const char *const layouts[]={"standard","eten","hsu","pinyin","xiaohe"};
    if ((unsigned)o->layout>ZC_XIAOHE) return false;
    return zc_ipc_info_set(out,"keyboard_layout",layouts[o->layout]) &&
        zc_ipc_info_set(out,"ctrl_punctuation",boolean(o->ctrl_punct)) &&
        zc_ipc_info_set(out,"ctrl_punctuation_keys",ZC_CTRL_PUNCT_KEYS) &&
        zc_ipc_info_set(out,"shift_symbol_halfwidth",boolean(o->shift_symbol_halfwidth)) &&
        zc_ipc_info_set(out,"all_symbols_halfwidth",boolean(o->all_symbols_halfwidth)) &&
        zc_ipc_info_set(out,"symbol_menu_key",o->symbol_menu_key==ZC_SYMBOL_MENU_SHIFT_APOSTROPHE ?
                        "shift_apostrophe" : o->symbol_menu_key==ZC_SYMBOL_MENU_BACKTICK ? "backtick" : "both") &&
#ifdef ZC_PRODUCT_ZIGEN
        zc_ipc_info_set(out,"dayi_address",boolean(o->dayi_address)) &&
#endif
        zc_ipc_info_set(out,"cjk_latin_space",boolean(o->cjk_latin_space)) &&
        zc_ipc_info_set(out,"cjk_digit_space",boolean(o->cjk_digit_space)) &&
        zc_ipc_info_set(out,"caps_lock_request",boolean(o->caps_lock_english)) &&
        zc_ipc_info_set(out,"mixed_input",boolean(o->mixed_input)) &&
        zc_ipc_info_set(out,"english_autocomplete",boolean(o->english_autocomplete)) &&
        zc_ipc_info_set(out,"toneless",boolean(o->toneless)) &&
        zc_ipc_info_set(out,"zhuyin_error_hint",boolean(o->error_hint)) &&
        zc_ipc_info_set(out,"personal_learning",boolean(!o->no_learning)) &&
        zc_ipc_info_set(out,"document_context",boolean(!o->document_context_off)) &&
        zc_ipc_info_set(out,"esc_clear",boolean(!o->esc_keep_composition)) &&
        zc_ipc_info_set(out,"space_selects",boolean(!o->space_inserts_space)) &&
        zc_ipc_info_set(out,"advance_after_select",boolean(o->advance_after_select)) &&
        zc_ipc_info_set(out,"auto_candidates",boolean(o->auto_candidates)) &&
        zc_ipc_info_set(out,"chinese_completion",boolean(!o->chinese_completion_off)) &&
        zc_ipc_info_set(out,"right_accepts_rewrite",boolean(o->right_accepts_rewrite)) &&
        zc_ipc_info_set(out,"candidate_cursor",o->candidate_before_cursor ? "before" : "after") &&
        zc_ipc_info_set(out,"candidate_layout",o->candidate_columns>5 ? "horizontal" :
                        o->candidate_columns>1 ? "grid" : "vertical") &&
        zc_ipc_info_set(out,"selection_keys",*o->selection_keys ? o->selection_keys : "1234567890") &&
        zc_ipc_info_set(out,"emoji_shortcut",o->disable_emoji ? "off" : "equals") &&
        zc_ipc_info_set(out,"emoji_equals_first",boolean(!o->hide_equals));
}

const zc_settings *zc_service_settings(const zc_service *s) {
    return s->settings.toggle ? &s->settings : NULL;
}

static bool info(void *ctx, zc_ipc_info *out) {
    zc_service *s=ctx;
    const char *lock=s->lock==ZC_WRITER_HELD ? "held" : s->lock==ZC_WRITER_BUSY ? "busy" : "unavailable";
    static const char *const space[]={"disabled","fullwidth","space","single"};
    static const char *const letter[]={"inline","commit","lower"};
    const char *pack=zc_data_english_version(s->data);
    zc_options o=*zc_engine_settings(s->engine);
    zc_idle_keys keys=s->keys;
    zc_input_kind kind=zc_ipc_info_kind(out);
    if (kind!=ZC_KIND_ZHUYIN) {
        o.kind=kind;
        if (s->tables[kind]) {
            o.table=zc_table_get(s->tables[kind]);
            o.selection_keys=o.table->select;
        }
        zc_root_options(&o);
        keys=zc_style_keys(&o);
    }
    zc_input_style r=o.style;
    if ((unsigned)r.shift_space>ZC_SHIFT_SINGLE || (unsigned)r.shift_letter>ZC_LETTER_LOWER) return false;
    return (!s->host.info || s->host.info(s->host.host,out)) &&
        (!zc_service_settings(s) || zc_settings_info(&s->settings,out)) &&
        input_info(&o,out) &&
        zc_ipc_info_set(out,"protocol","0") &&
        zc_ipc_info_set(out,"data_sha256",s->digest) &&
        zc_ipc_info_set(out,"english_words",s->words) &&
        zc_ipc_info_set(out,"english_pack",*pack ? pack : "prototype") &&
        zc_ipc_info_set(out,"document_context_weight",s->weight) &&
        zc_ipc_info_set(out,"idle_keys",keys.idle) &&
        zc_ipc_info_set(out,"idle_keys_full_width",keys.full_width) &&
        zc_ipc_info_set(out,"tone_mark_keys",keys.tone_mark ? "true" : "false") &&
        zc_ipc_info_set(out,"input_style_shift_space",r.version ? space[r.shift_space] : "") &&
        zc_ipc_info_set(out,"input_style_shift_letter",r.version ? letter[r.shift_letter] : "") &&
        zc_ipc_info_set(out,"input_style_caps_letter",!r.version ? "" : r.caps_lower ? "lower" : "platform") &&
        zc_ipc_info_set(out,"personal_lock",lock) &&
        zc_ipc_info_set(out,"personal_store",s->user ? "loaded" : "newer_format_not_loaded") &&
        zc_ipc_info_set(out,"vocab_state",s->vocab_state) &&
        zc_ipc_info_set(out,"vocab_keys",kind==ZC_KIND_ZHUYIN && s->vocab && zc_writer_writable(s->writer) ? "true" : "false") &&
        zc_ipc_info_set(out,"initial_mode",zc_engine_initial_english(s->engine) ? "english" : "zhuyin") &&
        zc_ipc_info_set(out,"output_simplified",zc_engine_output_simplified(s->engine) ? "true" : "false") &&
        zc_ipc_info_set(out,"output_simplified_live",s->host.save_simplified ? "true" : "false");
}

static const char *open_vocab(zc_service *s) {
    zc_store_status status=zc_user_open_vocab(s->model,s->writer,&s->vocab);
    if (status==ZC_STORE_NEWER) {
        s->vocab_state="newer_format_not_loaded";
        return "自訂詞彙檔由較新版本寫成，請更新到最新版再修改";
    }
    if (status!=ZC_STORE_OK) {
        s->vocab_state="unreadable";
        return "自訂詞彙檔無法讀取，請到問題排解匯出狀態";
    }
    if (!zc_writer_writable(s->writer)) {
        s->vocab_state="read_only_locked";
        return "另一個引擎正在使用個人資料，暫時不能修改自訂詞彙";
    }
    s->vocab_state="loaded";
    s->saved_version=version(s);
    return NULL;
}

#ifdef _WIN32
#define ZC_TRIM_IDLE_SECONDS 30

// 超過閒置秒數沒有輸入，就把字典映射頁移出工作集。ZC_DATA_TRIM_IDLE_SEC 可改秒數，ZC_DATA_TRIM=0 關閉。
void zc_service_trim_idle(zc_service *s) {
    if (!s || !s->data || !zc_data_trim_enabled()) return;
    static uint64_t limit;
    if (!limit) {
        const char *v=getenv("ZC_DATA_TRIM_IDLE_SEC");
        long n=v ? atol(v) : ZC_TRIM_IDLE_SECONDS;
        limit=(uint64_t)(n>0 ? n : ZC_TRIM_IDLE_SECONDS)*UINT64_C(1000000000);
    }
    uint64_t key=zc_ipc_last_key(s->server);
    if (s->trimmed_key==key || now(s)-key<limit) return;
    zc_data_trim(s->data);
    s->trimmed_key=key;
}
#endif

static const zc_lexicon *root_lexicon(void *ctx, zc_input_kind kind) {
    zc_service *s=ctx;
    return kind==ZC_KIND_QUICK ? zc_data_quick(s->data) : zc_data_cangjie(s->data);
}

// 沒有碼表時每次切過來都再看一次檔案，匯入之後馬上能用。讀進來的用到引擎結束，更換碼表由 0c-update 請引擎交接。
static const zc_table *table(void *ctx, zc_input_kind kind) {
    zc_service *s=ctx;
    static const char *const names[ZC_KINDS]={[ZC_KIND_LINGMI]="lingmi",[ZC_KIND_TABLE]="table",[ZC_KIND_ARRAY]="array",[ZC_KIND_DAYI]="dayi"};
    if (!s->tables[kind] && kind>=ZC_KIND_ARRAY) s->tables[kind]=zc_table_builtin(s->data_dir,names[kind]);
    if (!s->tables[kind] && (kind<ZC_KIND_ARRAY || kind==ZC_KIND_DAYI))
        s->tables[kind]=zc_table_open(s->user_path,names[kind],s->data_dir);
    return s->tables[kind] ? zc_table_get(s->tables[kind]) : NULL;
}

zc_service *zc_service_open(zc_service_config cfg, const char **failed) {
    const char *error="engine.lock";
    zc_service *s=calloc(1,sizeof(*s));
    if (!s || !cfg.ipc.now) goto fail;
    s->host=cfg.ipc;
    if (cfg.serving && cfg.serving(cfg.ipc.host)) { error=NULL; goto fail; }
    s->lock=zc_writer_claim(cfg.user_file,cfg.wait_ms,cfg.serving,cfg.ipc.host,&s->writer);
    if (s->lock==ZC_WRITER_YIELD) { error=NULL; goto fail; }
    if (!s->writer) goto fail;
    error="tables";
    size_t length=strlen(cfg.user_file)+1;
    s->user_path=malloc(length);
    if (!s->user_path) goto fail;
    memcpy(s->user_path,cfg.user_file,length);
    length=strlen(cfg.data_dir)+1;
    s->data_dir=malloc(length);
    if (!s->data_dir) goto fail;
    memcpy(s->data_dir,cfg.data_dir,length);
    s->data=zc_data_open(cfg.data_dir,&error);
    if (!s->data) goto fail;
    error="user.json";
    s->model=zc_personal_new(zc_data_lexicon(s->data));
    if (!s->model) goto fail;
    zc_store_status status=zc_user_open(s->model,s->writer,&s->user);
    if (status!=ZC_STORE_OK && status!=ZC_STORE_NEWER) goto fail;
    if (cfg.warning && status==ZC_STORE_NEWER) cfg.warning("個人資料由較新版本寫成，不載入也不存檔");
    if (cfg.warning && !zc_writer_writable(s->writer)) cfg.warning("無法取得個人資料鎖，本次不存檔");
    if (cfg.read_settings) {
        if (cfg.migrate_settings && zc_writer_writable(s->writer)) cfg.migrate_settings(cfg.user_file);
        error="settings.json";
        if (!zc_settings_read(cfg.user_file,&s->settings)) goto fail;
        cfg.engine=s->settings.engine;
    }
    const char *disabled=open_vocab(s);
    if (cfg.warning && disabled) cfg.warning(disabled);
    s->keys=zc_style_keys(&cfg.engine.session);
    data_info(s);
    if (cfg.root_words) cfg.engine.session.root_words=s->model;
    cfg.engine.session.dictionary=zc_data_english(s->data);
    cfg.engine.session.document_weight=zc_data_document_weight(s->data);
    zc_symbols_file_init(&s->symbols,cfg.user_file);
    cfg.engine.session.symbol_file=zc_symbols_file_read;
    cfg.engine.session.symbol_host=&s->symbols;
    cfg.engine.session.vocab_keys=!disabled;
    if (cfg.models) cfg.models(cfg.ipc.host,zc_data_digest(s->data),zc_service_settings(s),&cfg.engine.session);
    cfg.engine.root_lexicon=root_lexicon;
    cfg.engine.table=table;
    cfg.engine.host=s;
    error="engine";
    s->engine=zc_engine_new(s->model,zc_data_lm(s->data),cfg.engine);
    if (!s->engine) goto fail;
    s->server=zc_ipc_new(s->engine,(zc_ipc_options){
        .host=s,.now=now,.pid=cfg.ipc.pid,.drain_timeout_ns=cfg.ipc.drain_timeout_ns,.info=info,
        .on_commit=committed,.on_forget=forgot,.on_vocab=edited,.reset_personal=reset,
        .save_simplified=cfg.ipc.save_simplified ? simplified : NULL,.vocab_disabled=disabled});
    if (!s->server) goto fail;
    if (failed) *failed=NULL;
    return s;
fail:
    if (failed) *failed=error;
    zc_service_free(s);
    return NULL;
}
