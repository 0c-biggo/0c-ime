#include "engine.h"
#include "session_internal.h"
#include <stdlib.h>
#include <string.h>

typedef struct input_box {
    struct input_box *next;
    zc_session *session;
    uint64_t id, seen;
    bool local_english;
} input_box;

enum { HISTORY_LIMIT=20, HISTORY_SECONDS=600 };
typedef struct { zc_undo *undo; uint64_t id; int64_t at; } learning_change;

struct zc_engine {
    learning_change history[HISTORY_LIMIT];
    size_t history_size;
    uint64_t undo_serial;
    zc_annotator *annotator;
    zc_charfreq *chars[ZC_KINDS]; // 建表要走訪整個詞庫，同種類的輸入框共用一份
    zc_decoder *ranker;
    zc_personal *model, *roots[ZC_KINDS]; // 各碼表獨立解碼，字根補全的詞面統計另存於 model
    const zc_lexicon *(*root_lexicon)(void *host, zc_input_kind kind);
    const zc_table *(*table)(void *host, zc_input_kind kind);
    void *host;
    const zc_lm *lm;
    zc_options options;
    char keys[11];
    input_box *boxes;
    uint64_t last, generation;
    bool shared, initial_english;
};

zc_engine *zc_engine_new(zc_personal *model, const zc_lm *lm, zc_engine_options options) {
    if (!model || !lm) return NULL;
    zc_engine *e=calloc(1,sizeof(*e));
    if (!e) return NULL;
    e->model=model;
    e->lm=lm;
    e->options=options.session;
    const char *keys=options.session.selection_keys;
    if (keys && strlen(keys)<sizeof(e->keys)) strcpy(e->keys,keys);
    e->options.selection_keys=e->keys;
    e->root_lexicon=options.root_lexicon;
    e->table=options.table;
    e->host=options.host;
    e->shared=options.shared_mode;
    e->initial_english=options.start_english;
    return e;
}

static void release_box(input_box *b) {
    zc_session_free(b->session);
    free(b);
}

static void clear_history(zc_engine *e) {
    while (e->history_size) {
        learning_change *c=e->history+--e->history_size;
        zc_undo_free(c->undo);
        *c=(learning_change){0};
    }
}

void zc_engine_free(zc_engine *e) {
    if (!e) return;
    clear_history(e);
    zc_decoder_free(e->ranker);
    zc_annotator_free(e->annotator);
    while (e->boxes) {
        input_box *b=e->boxes;
        e->boxes=b->next;
        release_box(b);
    }
    for (size_t i=0; i<ZC_KINDS; ++i) {
        zc_charfreq_free(e->chars[i]);
        zc_personal_free(e->roots[i]);
    }
    free(e);
}

const zc_options *zc_engine_settings(const zc_engine *e) { return &e->options; }
bool zc_engine_initial_english(const zc_engine *e) { return e->initial_english; }

static bool set_mode(zc_session *s, bool english, zc_snapshot *out) {
    return zc_handle(s,(zc_request){.action=ZC_MODE,.on=english},out);
}

static zc_personal *model_for(zc_engine *e, zc_input_kind kind, const zc_table *table) {
    if (kind==ZC_KIND_ZHUYIN) return e->model;
    if (!e->roots[kind]) {
        const zc_lexicon *lex=table ? table->lex : e->root_lexicon ? e->root_lexicon(e->host,kind) : NULL;
        if (lex) e->roots[kind]=zc_root_personal(lex);
    }
    return e->roots[kind];
}

uint64_t zc_engine_open(zc_engine *e, zc_input_kind kind) {
    if (e->last==UINT64_MAX || (unsigned)kind>=ZC_KINDS) return 0;
    const zc_table *table=NULL;
    if (kind>=ZC_KIND_LINGMI && (!e->table || !(table=e->table(e->host,kind)))) return 0;
    zc_personal *model=model_for(e,kind,table);
    if (!model) return 0;
    zc_options options=e->options;
    options.kind=kind;
    options.table=table;
    if (table && e->root_lexicon) options.char_frequency=e->root_lexicon(e->host,ZC_KIND_CANGJIE);
    if (kind!=ZC_KIND_ZHUYIN) zc_root_options(&options);
    if (!options.chars && zc_needs_charfreq(&options)) {
        zc_charfreq **chars=e->chars+kind;
        if (!*chars) *chars=zc_charfreq_new(model->lex,e->lm);
        if (!*chars) return 0;
        options.chars=*chars;
    }
    input_box *b=calloc(1,sizeof(*b));
    if (!b) return 0;
    b->session=zc_session_new(model,e->lm,options);
    zc_snapshot initial;
    if (!b->session || (e->initial_english && !set_mode(b->session,true,&initial))) {
        release_box(b);
        return 0;
    }
    b->id=++e->last;
    b->seen=e->generation;
    b->next=e->boxes;
    e->boxes=b;
    return b->id;
}

zc_input_kind zc_engine_kind(const zc_engine *e, uint64_t id) {
    const input_box *b=e->boxes;
    while (b && b->id!=id) b=b->next;
    return b ? b->session->opt.kind : ZC_KIND_ZHUYIN;
}

bool zc_engine_close(zc_engine *e, uint64_t id) {
    input_box **link=&e->boxes;
    while (*link && (*link)->id!=id) link=&(*link)->next;
    if (!*link) return false;
    input_box *b=*link;
    *link=b->next;
    release_box(b);
    return true;
}

size_t zc_engine_sessions(const zc_engine *e, size_t *composing) {
    size_t count=0, active=0;
    for (const input_box *b=e->boxes; b; b=b->next) {
        ++count;
        if (composing && zc_session_composing(b->session)) ++active;
    }
    if (composing) *composing=active;
    return count;
}

const zc_custom *zc_engine_custom(const zc_engine *e) {
    return zc_personal_custom(e->model);
}

zc_custom_result zc_engine_edit_custom(zc_engine *e, zc_custom_request request) {
    if (!request.source || !*request.source) request.source="manual";
    request.time=e->model->wall_time;
    zc_custom_result result=zc_personal_edit_custom(e->model,&request);
    if (result.changed) for (input_box *b=e->boxes; b; b=b->next)
        if (b->session->root_hint) b->session->root_hint_stale=true;
    return result;
}

bool zc_engine_annotate(zc_engine *e, const char *word, zc_annotation *out) {
    if (!e->annotator) e->annotator=zc_annotator_new(e->model->lex,e->lm);
    return e->annotator && zc_annotate(e->annotator,word,out);
}

bool zc_engine_rank(zc_engine *e, const char *word, const char *reading, zc_rank *out) {
    if (!e->ranker) {
        e->ranker=zc_decoder_new(e->model->lex,e->lm);
        if (!e->ranker || !zc_decoder_set_personal(e->ranker,e->model)) {
            zc_decoder_free(e->ranker);
            e->ranker=NULL;
            return false;
        }
    }
    return zc_rank_word(e->ranker,word,reading,out);
}

const zc_personal *zc_engine_personal(const zc_engine *e) { return e->model; }

static void discard_change(zc_engine *e, size_t pos) {
    zc_undo_free(e->history[pos].undo);
    --e->history_size;
    memmove(e->history+pos,e->history+pos+1,(e->history_size-pos)*sizeof(learning_change));
    e->history[e->history_size]=(learning_change){0};
}

void zc_engine_expire_learning(zc_engine *e) {
    for (size_t i=e->history_size; i--;) {
        int64_t at=e->history[i].at;
        if (at && e->model->wall_time-at>HISTORY_SECONDS) discard_change(e,i);
    }
}

bool zc_engine_learning(zc_engine *e, zc_learning_op op, const char *const *words, size_t count, uint64_t *id) {
    zc_engine_expire_learning(e);
    zc_undo *undo=NULL;
    *id=0;
    if (!zc_learning_edit(e->model,op,words,count,&undo)) return false;
    if (!undo) return true;
    if (e->history_size==HISTORY_LIMIT) discard_change(e,0);
    *id=++e->undo_serial;
    e->history[e->history_size++]=(learning_change){undo,*id,e->model->wall_time};
    return true;
}

bool zc_engine_learning_undo(zc_engine *e, uint64_t id) {
    zc_engine_expire_learning(e);
    for (size_t i=0; i<e->history_size; ++i) {
        if (e->history[i].id!=id) continue;
        bool ok=zc_personal_restore(e->model,e->history[i].undo);
        discard_change(e,i);
        return ok;
    }
    return false;
}

void zc_engine_reset_personal(zc_engine *e) {
    clear_history(e);
    zc_personal_reset(e->model);
    for (input_box *b=e->boxes; b; b=b->next) {
        zc_session *s=b->session;
        zc_clear_document(s);
        zc_clear_predictions(s);
        zc_undo_free(s->undo);
        s->undo=NULL;
        s->learning_cleared=zc_session_composing(s);
        if (s->root_hint) s->root_hint_stale=true;
    }
}

bool zc_engine_output_simplified(const zc_engine *e) { return e->options.output_simplified; }

void zc_engine_set_output_simplified(zc_engine *e, bool enabled) {
    e->options.output_simplified=enabled;
    for (input_box *b=e->boxes; b; b=b->next) zc_set_output_simplified(b->session,enabled);
}

bool zc_engine_handle(zc_engine *e, uint64_t id, zc_request r, zc_snapshot *out) {
    input_box *b=e->boxes;
    while (b && b->id!=id) b=b->next;
    if (!b || !out) return false;
    zc_session *s=b->session;
    // 查看全域輸出設定時不消耗這個輸入框尚未同步的中英切換。
    if (!e->shared || r.action==ZC_VIEW) return zc_handle(s,r,out);

    // #115、#173。只有主動切換會改變共用模式。其他輸入框等下一個請求才跟上，
    // 保留 Caps Lock 或 macOS mode 帶來的暫時英文，直到外殼解除。
    bool english=e->initial_english;
    bool temporary=!english && (s->caps || b->local_english);
    if (r.action==ZC_MODE) {
        b->local_english=r.on && !english;
        if (!r.on) r.on=english;
    } else {
        if (r.action==ZC_TOGGLE) b->local_english=false;
        if (b->seen!=e->generation && s->english!=english && !temporary &&
            !set_mode(s,english,out)) return false;
    }
    if (!zc_handle(s,r,out)) return false;
    if (r.action==ZC_CAPS_LOCK && !r.on && out->handled && s->english!=english &&
        !set_mode(s,english,out)) return false;
    if (r.action==ZC_TOGGLE && s->english!=english) {
        e->initial_english=s->english;
        ++e->generation;
    }
    b->seen=e->generation;
    return true;
}
