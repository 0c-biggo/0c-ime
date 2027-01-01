#define _POSIX_C_SOURCE 200809L
#include "tokens.h"
#include "entry.h"
#include "third_party/yyjson/yyjson.h"
#include <math.h>
#ifdef _WIN32
#include "pipes.h"
#else
#include "unix.h"
#include <signal.h>
#include <unistd.h>
#endif
#include <stdio.h>
#include <stdlib.h>
#include <time.h>
#include <string.h>

typedef struct {
    const char *current, *legacy;
    unsigned commits, forgets, edits;
    bool fail, ibus;
    int digit;
} fixture;

// 測試可推進單調時鐘，讓實際端點走過交接逾時和自動存檔。
#ifdef _WIN32
static unsigned ticks;
static void advance_clock(void) {
    HANDLE in=GetStdHandle(STD_INPUT_HANDLE);
    DWORD n;
    char b;
    if (PeekNamedPipe(in,NULL,0,NULL,&n,NULL) && n && ReadFile(in,&b,1,&n,NULL) && n) ++ticks;
}
#else
static volatile sig_atomic_t ticks;
static void advance_clock(int signo) {
    (void)signo;
    if (ticks<1000) ++ticks;
}

#endif

static uint64_t now(void *ctx) {
    (void)ctx;
#ifdef _WIN32
    return (GetTickCount64()+31000u*ticks)*1000000;
#else
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC,&t)) abort();
    return ((uint64_t)t.tv_sec+31u*ticks)*1000000000+t.tv_nsec;
#endif
}

static bool serving(void *ctx) {
    fixture *f=ctx;
#ifdef _WIN32
    return zc_pipes_serving(f->current) || zc_pipes_serving(f->legacy);
#else
    return zc_unix_serving(f->current) || zc_unix_serving(f->legacy);
#endif
}

static void commit(void *ctx) { ++((fixture *)ctx)->commits; }
static void forget(void *ctx) { ++((fixture *)ctx)->forgets; }
static bool edit(void *ctx) { ++((fixture *)ctx)->edits; return true; }

static bool save(void *ctx, bool enabled) {
    fixture *f=ctx;
    if (f->ibus) putchar(enabled ? 'S' : 'T');
    return !f->fail;
}

static void observe_digit(void *host, const zc_seq_request *request) {
    ((fixture *)host)->digit=request->digit_before;
}

// 用小字表走完整的重排流程。按鍵邊界回歸只記下前文類型，
// 重排回歸另外提供字表與分數，記錄模型實際收到的完整封包。
typedef struct {
    zc_vocab *vocab;
    FILE *trace;
    yyjson_doc *config;
    zc_syllable neutral;
    zc_auto_policy auto_policy;
    zc_punctuator punct;
    FILE *punct_trace;
} boundary_scorer;

static size_t field64(const unsigned char *buf, size_t index) {
    size_t value=0;
    for (size_t j=8; j; --j) value=value*256+buf[8*index+j-1];
    return value;
}

// 封包格式同 decode.c 的 rank_score。依照測試指定的字串加分，
// 可以偏好整詞或逐字計分，也能模擬模型失敗。
static size_t fixture_score(boundary_scorer *s, const void *packed, size_t bytes, float *scores,
                            size_t rows, size_t n, size_t at) {
    if (fwrite(packed,1,bytes,s->trace)!=bytes || fflush(s->trace)) abort();
    yyjson_val *root=yyjson_doc_get_root(s->config);
    yyjson_val *chars=yyjson_obj_get(root,"characters");
    yyjson_val *bonus=yyjson_obj_get(root,"bonus");
    const char *failure=yyjson_get_str(yyjson_obj_get(root,"failure"));
    for (size_t i=0; i<rows; ++i) {
        char text[4*ZC_SEQ_MAX+1]={0};
        for (size_t j=0; j<n; ++j) {
            size_t id=field64(packed,at++)+TARGET_OFFSET-CHAR_OFFSET;
            const char *ch=yyjson_get_str(yyjson_arr_get(chars,id));
            if (!ch || strlen(ch)>4) abort();
            strcat(text,ch);
        }
        scores[i]=0;
        size_t j,max;
        yyjson_val *key,*value;
        yyjson_obj_foreach(bonus,j,max,key,value) {
            const char *word=yyjson_get_str(key);
            if (!*word) abort();
            for (const char *p=text; (p=strstr(p,word)); p+=strlen(word))
                scores[i]+=(float)yyjson_get_num(value);
        }
    }
    if (yyjson_get_bool(yyjson_obj_get(root,"preferSecond")) && rows>1) scores[1]=100;
    if (failure) {
        if (!strcmp(failure,"error")) return 0;
        if (!strcmp(failure,"count")) return rows-1;
        if (!strcmp(failure,"nan")) scores[0]=NAN;
    }
    return rows;
}

// 補標點模型同樣以實際收到的 token 還原每窗文字，指定插入位置或模擬逾時。
static bool fixture_punct(void *host, const int64_t *ids, size_t n, float *probs) {
    boundary_scorer *s=host;
    yyjson_val *root=yyjson_doc_get_root(s->config);
    yyjson_val *chars=yyjson_obj_get(root,"characters");
    if (n<2 || ids[0]!=BOS || ids[1]!=TASK) abort();
    for (size_t i=2; i<n; ++i) {
        const char *ch=yyjson_get_str(yyjson_arr_get(chars,(size_t)ids[i]-CHAR_OFFSET));
        if (fputs(ch ? ch : "�",s->punct_trace)<0) abort();
    }
    if (fputc('\n',s->punct_trace)==EOF || fflush(s->punct_trace)) abort();
    if (yyjson_get_bool(yyjson_obj_get(root,"punctFail"))) return false;
    size_t after=(size_t)yyjson_get_uint(yyjson_obj_get(root,"punctAfter"));
    memset(probs,0,sizeof(*probs)*n*ZC_PUNCT_CLASSES);
    if (after && after<=n-2) probs[(after+1)*ZC_PUNCT_CLASSES+1]=1;
    return true;
}

static size_t boundary_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    boundary_scorer *s=host;
    size_t l=field64(packed,0), p=field64(packed,1), n=field64(packed,3);
    if (rows!=field64(packed,2) || bytes!=8*(4+5*l+p+2*rows*n)+l*l || l<3) abort();
    size_t at=4+5*l+p+rows*n;
    if (s->config) return fixture_score(s,packed,bytes,scores,rows,n,at);
    size_t first=field64(packed,5);
    bool digit=first==(size_t)zc_char_id(s->vocab,'1') && field64(packed,6)==SEP;
    if (fputc(digit ? 'D' : first==SEP ? 'N' : 'C',s->trace)==EOF || fflush(s->trace)) abort();
    size_t hui=(size_t)zc_char_id(s->vocab,0x56de)-TARGET_OFFSET; // 回
    size_t yi=(size_t)zc_char_id(s->vocab,0x61b6)-TARGET_OFFSET; // 憶
    size_t jing=(size_t)zc_char_id(s->vocab,0x4e95)-TARGET_OFFSET; // 井
    for (size_t i=0; i<rows; ++i,at+=n) {
        scores[i]=n==2 && field64(packed,at)==hui && field64(packed,at+1)==yi ? 1.0f : 0.0f;
        for (size_t j=0; j<n; ++j)
            if (field64(packed,at+j)==jing) scores[i]=1000;
    }
    return rows;
}

static FILE *score_file(const char *user, const char *suffix, bool input) {
    char *file=malloc(strlen(user)+strlen(suffix)+1);
    if (!file) return NULL;
    strcat(strcpy(file,user),suffix);
#ifdef _WIN32
    wchar_t *path=zc_wide(file);
    FILE *trace=path ? _wfopen(path,input ? L"rb" : L"wb") : NULL;
    free(path);
#else
    FILE *trace=fopen(file,input ? "rb" : "wb");
#endif
    free(file);
    return trace;
}

// 與 ipc_rank_model_test.go 共用一份字表，封包中的 id 可在 Go 端還原。
static void rank_fixture(boundary_scorer *s, const char *user, zc_rerank_options *rank, zc_options *opts) {
    FILE *input=score_file(user,".rank",true);
    char buf[8192];
    if (!input) abort();
    size_t n=fread(buf,1,sizeof(buf),input);
    if (!feof(input) || fclose(input)) abort();
    s->config=yyjson_read(buf,n,0);
    s->vocab=zc_vocab_new(buf,n);
    if (!s->config || !s->vocab) abort();
    yyjson_val *root=yyjson_doc_get_root(s->config);
    if (yyjson_get_uint(yyjson_obj_get(root,"punctAfter"))) {
        s->punct_trace=score_file(user,".punct",false);
        if (!s->punct_trace) abort();
        s->punct=(zc_punctuator){.vocab=s->vocab,.window=32,.stride=16,.threshold=0.5,
                                 .score=fixture_punct,.host=s};
        opts->punct=&s->punct;
    }
    yyjson_val *policy=yyjson_obj_get(root,"autoPolicy");
    if (yyjson_is_obj(policy)) {
        s->auto_policy=(zc_auto_policy){
            yyjson_get_num(yyjson_obj_get(policy,"Margin")),yyjson_get_num(yyjson_obj_get(policy,"Short")),
            yyjson_get_num(yyjson_obj_get(policy,"PerExtra")),yyjson_get_num(yyjson_obj_get(policy,"NeuralExtra"))};
        opts->auto_policy=&s->auto_policy;
    }
    if (yyjson_get_bool(yyjson_obj_get(root,"noScorer"))) opts->rerank=NULL;
    rank->model.unknown_tones=!yyjson_get_bool(yyjson_obj_get(root,"tonedOnly"));
    rank->model.allow_partial=yyjson_get_bool(yyjson_obj_get(root,"allowPartial"));
    rank->model.text_mode=yyjson_get_bool(yyjson_obj_get(root,"textMode"));
    rank->model.text_any_length=yyjson_get_bool(yyjson_obj_get(root,"anyLength"));
    rank->text_weight=yyjson_get_num(yyjson_obj_get(root,"textWeight"));
    rank->text_margin=1;
    rank->hint_gap=yyjson_get_num(yyjson_obj_get(root,"hintGap"));
    if (yyjson_get_bool(yyjson_obj_get(root,"noContext"))) rank->context_runes=0;
    const char *neutral=yyjson_get_str(yyjson_obj_get(root,"neutral"));
    if (neutral && *neutral) {
        if (strlen(neutral)>=sizeof(s->neutral.text)) abort();
        strcpy(s->neutral.text,neutral);
        rank->model.neutral_expand=true;
        rank->model.neutral=&s->neutral;
        rank->model.neutral_count=1;
        rank->neutral_penalty=4;
    }
}

int run_driver(int argc, char **argv) {
    if (argc!=6 && argc!=8 && argc!=9) return 1;
#ifdef _WIN32
    uint64_t pid=GetCurrentProcessId();
#else
    uint64_t pid=(uint64_t)getpid();
    struct sigaction action={0};
    action.sa_handler=advance_clock;
    sigemptyset(&action.sa_mask);
    if (sigaction(SIGUSR1,&action,NULL)) return 1;
#endif
    unsigned flags=(unsigned)atoi(argv[4]);
    zc_options opts={.caps_lock_english=true,.error_hint=true,.english_autocomplete=flags&4,
        .mixed_input=flags&8,.toneless=flags&16,.nine_segment=flags&32,
        .mixed_with_toneless=flags&4096,.abbreviation=flags&4096,
        .layout=(zc_layout)((flags>>6)&7),.no_learning=flags&1024};
    int64_t epoch=1700000000, seconds_per_tick=(flags&2048) ? 600 : 0;
    if (argc>=8) {
        if (*argv[6] && !zc_apply_style(&opts,argv[6],strlen(argv[6]))) return 1;
        unsigned b=(unsigned)atoi(argv[7]);
        if (b&2048) { // 沿用跨日學習案例的起始時間，每次推進一天。
            epoch=1800000000;
            seconds_per_tick=86400;
        }
        opts.caps_lock_english=b&1;
        opts.candidate_before_cursor=b&2;
        opts.candidate_columns=(b&1024) ? 5 : (b&4) ? 10 : 1;
        opts.candidate_rows=(b&(1<<20)) ? 4 : 2;
        // ipc_fuzzy_helpers_test.go 依 zc_expand 的配對順序分別設定選字與自動修正。
        opts.fuzzy_select=(b>>12)&15;
        opts.fuzzy_auto=(b>>16)&15;
        if (argc==9) opts.selection_keys=argv[8];
        opts.esc_keep_composition=b&8;
        opts.space_inserts_space=b&16;
        opts.advance_after_select=b&32;
        opts.disable_emoji=b&64;
        opts.ctrl_punct=b&128;
        opts.all_symbols_halfwidth=b&256;
        opts.shift_symbol_halfwidth=b&512;
    }
    if (flags&262144) {
        opts.selection_keys="asdfghjkl;";
        opts.candidate_columns=5;
        opts.hide_equals=opts.cjk_latin_space=opts.cjk_digit_space=opts.document_context_off=true;
        opts.error_hint=false;
    }
    // 逐項測試開關，不改變其他鍵盤設定。
    if (flags&(1<<21)) opts.double_backspace_ms=200;
    const char *guess=getenv("ZC_TEST_GUESS_AUTO_COMMIT"); // 旗標用完了
    opts.guess_auto_commit=guess && *guess=='1';
    if (flags&(1<<20)) opts.right_accepts_rewrite=true;
    if (flags&(1<<22)) opts.abbreviation=true;
    if (flags&(1<<23)) opts.hide_equals=true;
    if (flags&(1<<24)) opts.cjk_digit_space=true;
    if (flags&(1<<25)) opts.disable_emoji=true;
    if (flags&(1<<26)) opts.error_hint=false;
    if (flags&(1<<27)) opts.fuzzy_select=1<<1; // ㄘ／ㄔ
    if (flags&(1<<28)) opts.cjk_latin_space=true;
    if (flags&(1<<29)) opts.selection_keys="1234qweras";
    if (flags&(1<<30)) opts.dayi_address=true;
    fixture f={.current=argv[2],.legacy=argv[3],.fail=flags&512};
    // Linux IBus 外殼測試另用自己的旗標與設定，覆寫上述選項。
    enum { IBUS=1<<19, CAPS=1<<20, CTRL=1<<21, KEYS=1<<22, VOCAB=1<<23, DIGIT=1<<24 };
    zc_rerank_options rank={.context_runes=64,.digit_context=true,.weight=1,
                            .model={.host=&f},.observe=observe_digit};
    boundary_scorer scorer={0};
    unsigned style=argc>=8 ? (unsigned)atoi(argv[7]) : 0;
    if (flags&IBUS) {
        f.ibus=true;
        f.digit=-1;
        opts=(zc_options){.caps_lock_english=flags&CAPS,.ctrl_punct=flags&CTRL,
                          .selection_keys=(flags&KEYS) ? "asdfghjkl;" : NULL,
                          .vocab_keys=flags&VOCAB,.rerank=(flags&DIGIT) ? &rank : NULL};
    } else if (style&(1<<20)) {
        const char *json="{\"characters\":[\"會\",\"回\",\"議\",\"憶\",\"意\",\"我\",\"井\",\"景\",\"1\"],"
                         "\"bases\":[\"ㄏㄨㄟ\",\"ㄧ\",\"ㄨㄛ\",\"ㄐㄧㄥ\"]}";
        scorer.trace=score_file(argv[5],".score",false);
        rank=(zc_rerank_options){.context_runes=64,.digit_context=!(style&(1<<21)),
            .weight=opts.mixed_input ? 0.1 : 1,
            .model={.host=&scorer,.unknown_tones=true,.score=boundary_score}};
        opts.rerank=&rank;
        if (style&(1<<23)) rank_fixture(&scorer,argv[5],&rank,&opts);
        else scorer.vocab=zc_vocab_new(json,strlen(json));
        if (!scorer.vocab || !scorer.trace) abort();
        rank.model.vocab=scorer.vocab;
        opts.document_context_off=style&(1<<22);
    } else if (style&(1<<22)) opts.document_context_off=true;
    const char *error=NULL;
    zc_service *service=zc_service_open((zc_service_config){
        .root_words=style&(1<<24),
        .data_dir=argv[1],.user_file=argv[5],.serving=serving,.wait_ms=20,
        .engine={.shared_mode=flags&1,.start_english=flags&2,
                 .session=opts},
        .ipc={.host=&f,.now=now,.pid=pid,.on_commit=commit,
              .on_forget=forget,.on_vocab=edit,.save_simplified=(flags&(1<<30)) ? NULL : save}
    },&error);
    if (!service) {
        if (scorer.punct_trace) fclose(scorer.punct_trace);
        yyjson_doc_free(scorer.config);
        if (scorer.trace) fclose(scorer.trace);
        zc_vocab_free(scorer.vocab);
        if (error) { fprintf(stderr,"%s\n",error); return 2; }
        puts("yield");
        return 0;
    }
#ifdef _WIN32
    zc_pipes *u=zc_pipes_open(service,f.current,f.legacy);
#else
    zc_unix *u=zc_unix_open(service,f.current,f.legacy);
#endif
    int result=3;
    if (u) {
        puts("ready");
        fflush(stdout);
        zc_service_flush(service,epoch,false);
        zc_store_status saved;
#ifdef _WIN32
        zc_pipes_state state;
        do {
            advance_clock();
            state=zc_pipes_step(u,100,epoch+seconds_per_tick*ticks,&saved);
        } while (state==ZC_PIPES_RUNNING);
        if (saved!=ZC_STORE_OK) result=5;
        else if (state==ZC_PIPES_DRAINED) result=0;
        zc_pipes_close(u);
#else
        zc_unix_state state;
        do {
            state=zc_unix_step(u,100,epoch+seconds_per_tick*ticks,&saved);
        } while (state==ZC_UNIX_RUNNING);
        if (saved!=ZC_STORE_OK) result=5;
        else if (state==ZC_UNIX_LOST) result=4;
        else if (state==ZC_UNIX_DRAINED) result=0;
        zc_unix_close(u);
#endif
        if (f.ibus) printf("digit=%d\n",f.digit);
        else printf("%u %u %u\n",f.commits,f.forgets,f.edits);
    }
    zc_service_free(service);
    if (scorer.punct_trace) fclose(scorer.punct_trace);
    yyjson_doc_free(scorer.config);
    if (scorer.trace) fclose(scorer.trace);
    zc_vocab_free(scorer.vocab);
    return result;
}
