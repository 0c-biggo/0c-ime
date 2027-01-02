#include "decode.h"
#include "data.h"
#include "zhconv.h"
#include "pinyin.h"
#include "custom.h"
#include "third_party/yyjson/yyjson.h"
#include <inttypes.h>
#include "engine.h"
#include "store.h"
#include "search.h"
#include "session_internal.h"
#include "tokens.h"
#include "package.h"
#include "user_file.h"
#include <assert.h>
#include "entry.h"
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "personal_probe.h"
#include "session_probe.h"

static double char_uni(zc_decoder *d, zc_entry e, const zc_syllable *bases, size_t n) {
    d->lone_bases=n ? bases : NULL;
    d->lone_count=n>1 ? n : 0;
    if (n) d->lone=bases[0];
    uint32_t id=zc_lm_entry_id(d->lm,e);
    return zc_char_uni(d,e,zc_prior(d,e,id));
}

// 同一份預建表借給兩個輸入框。第一個可載入自訂詞，釋放後第二個仍須能查自己的字頻。
static void char_unigrams(zc_personal *p, const zc_lm *lm, size_t index, char *input) {
    zc_entry e;
    assert(zc_lex_entry(p->lex,index,&e));
    zc_syllable bases[64];
    size_t n=0;
    for (char *y=strtok(input," "); y; y=strtok(NULL," ")) {
        assert(n<64 && strlen(y)<sizeof(bases[n].text));
        strcpy(bases[n++].text,y);
    }
    zc_personal *plain=zc_personal_new(p->lex);
    zc_charfreq *chars=zc_charfreq_new(p->lex,lm);
    assert(plain && chars);
    zc_options opt={.toneless=true,.chars=chars};
    zc_session *a=zc_session_new(p,lm,opt), *b=zc_session_new(plain,lm,opt);
    zc_session *own=zc_session_new(p,lm,(zc_options){.toneless=true});
    assert(a && b && own && a->d->chars==chars && b->d->chars==chars);
    double value=char_uni(a->d,e,bases,n);
    assert(value==char_uni(own->d,e,bases,n));
    zc_session_free(own);
    zc_session_free(a);
    printf("%.17g\t%.17g\n",value,char_uni(b->d,e,bases,n));
    zc_session_free(b);
    zc_charfreq_free(chars);
    zc_personal_free(plain);
}

// 每一鍵都從新的輸入框開始。分別回報外殼取得的清單和實際被輸入框處理的鍵。
static bool idle_key(zc_engine *e, const char *key, bool wide) {
    uint64_t id=zc_engine_open(e,ZC_KIND_ZHUYIN);
    assert(id);
    zc_snapshot v;
    if (wide) {
        assert(zc_engine_handle(e,id,(zc_request){.action=ZC_KEY,.key="ShiftSpace"},&v));
        assert(v.full_width && !*v.preedit && !*v.commit);
    }
    assert(zc_engine_handle(e,id,(zc_request){.action=ZC_KEY,.key=key},&v));
    assert(zc_engine_close(e,id));
    return v.handled;
}

static void idle_keys(zc_personal *personal, const zc_lm *lm, const char *settings, const char *rules) {
    int layout,mixed,toneless,shift,all,emoji,wide,individual;
    assert(sscanf(settings,"%d,%d,%d,%d,%d,%d,%d,%d",&layout,&mixed,&toneless,&shift,&all,&emoji,&wide,&individual)==8);
    zc_options o={.layout=(zc_layout)layout,.mixed_input=mixed!=0,.toneless=toneless!=0,
                  .shift_symbol_halfwidth=shift!=0,.all_symbols_halfwidth=all!=0,
                  .halfwidth_backslash=individual!=0,.halfwidth_underscore=individual!=0,.halfwidth_double_quote=individual!=0,
                  .disable_emoji=!emoji,.ctrl_punct=all!=0,.vocab_keys=true};
    if (*rules) assert(zc_apply_style(&o,rules,strlen(rules)));
    zc_engine *e=zc_engine_new(personal,lm,(zc_engine_options){.session=o});
    assert(e);
    zc_idle_keys keys=zc_style_keys(zc_engine_settings(e));
    printf("%s\t",wide ? keys.full_width : keys.idle);
    for (char k='!'; k<='~'; ++k)
        if (idle_key(e,(char[]){k,0},wide!=0)) putchar(k);
    if (wide) {
        putchar('\t');
        for (const char *p="0123456789*+-./"; *p; ++p)
            if (idle_key(e,(char[]){'K','P',*p,0},true)) putchar(*p);
    }
    putchar('\n');
    zc_engine_free(e);
}

static unsigned char *read_file(const char *name, size_t *size) {
#ifdef _WIN32
    wchar_t *path=zc_wide(name);
    FILE *f=path ? _wfopen(path,L"rb") : NULL;
    free(path);
#else
    FILE *f = fopen(name, "rb");
#endif
    assert(f && !fseek(f, 0, SEEK_END));
    long n = ftell(f);
    assert(n >= 0);
    rewind(f);
    *size = (size_t)n;
    unsigned char *buf = malloc(*size + 1);
    assert(buf && fread(buf+1, 1, *size, f) == *size);
    fclose(f);
    return buf;
}

static void edit_custom(zc_personal *p, const char *file) {
    size_t size;
    unsigned char *data=read_file(file,&size);
    yyjson_doc *doc=yyjson_read((char *)data+1,size,0);
    assert(doc);
    free(data);
    yyjson_val *root=yyjson_doc_get_root(doc), *items=yyjson_obj_get(root,"items");
    size_t count=yyjson_arr_size(items);
    zc_custom_item *entries=calloc(count+1,sizeof(*entries));
    assert(entries);
    size_t i,n;
    yyjson_val *v;
    yyjson_arr_foreach(items,i,n,v) {
        yyjson_val *keys=yyjson_obj_get(v,"readings"), *key;
        size_t len=yyjson_arr_size(keys), j,m;
        const char **readings=calloc(len+1,sizeof(*readings));
        assert(readings);
        yyjson_arr_foreach(keys,j,m,key) readings[j]=yyjson_get_str(key);
        entries[i]=(zc_custom_item){yyjson_get_str(yyjson_obj_get(v,"word")),readings,len,
                                    yyjson_get_uint(yyjson_obj_get(v,"id"))};
    }
    zc_custom_request q={
        .op=(zc_custom_op)yyjson_get_uint(yyjson_obj_get(root,"op")),
        .items=entries,.count=count,.source=yyjson_get_str(yyjson_obj_get(root,"source")),
        .time=yyjson_get_sint(yyjson_obj_get(root,"time")),
        .id=yyjson_get_uint(yyjson_obj_get(root,"id")),.to=(int)yyjson_get_sint(yyjson_obj_get(root,"to"))
    };
    const zc_custom *prev=zc_personal_custom(p);
    uint64_t version=zc_custom_version(prev);
    zc_custom_result r=zc_personal_edit_custom(p,&q);
    if (!r.changed) assert(prev==zc_personal_custom(p));
    assert(zc_custom_version(zc_personal_custom(p))==version+r.changed);
    printf("%s %d %d %d %d %" PRIu64 "\n",r.error ? r.error : "ok",r.item,r.limit,r.left,r.changed,r.batch);
    for (i=0; i<count; ++i) free((void *)entries[i].readings);
    free(entries);
    yyjson_doc_free(doc);
}


static void decode(zc_decoder *d, const zc_personal *p, const char *mode,
                   const char *left, const char *keys) {
    zc_composer c = {0};
    zc_syllable input[1024];
    size_t n = 0;
    while (*keys) {
        zc_step step = zc_press(&c, ZC_STANDARD, (unsigned char)*keys++);
        assert(step.status == ZC_PENDING || step.status == ZC_COMPLETE);
        if (step.status == ZC_COMPLETE) {
            assert(n < sizeof(input)/sizeof(*input));
            input[n++] = step.done;
            zc_reset(&c);
        }
    }
    assert(!zc_pending(&c).text[0]);
    zc_destroy(&c);
    if (!strcmp(mode,"cost")) {
        // 第二欄為詞條索引，可接「:起始音節」指定句中的詞，預設在句尾。
        zc_entry word;
        size_t index,at;
        int fields=sscanf(left,"%zu:%zu",&index,&at);
        assert(fields>=1 && zc_lex_entry(d->lex,index,&word) && word.length<=n);
        if (fields==1) at=n-word.length;
        assert(at<=n-word.length);
        row *choices=calloc(n,sizeof(*choices));
        assert(choices);
        zc_choices(d,input,n,choices);
        printf("%.17g\n",zc_penalty(choices,at,word.length,word));
        free(choices);
        return;
    }
    if (*mode == 'D' || *mode == 'H') {
        zc_entry context = {.surface = left, .bytes = strlen(left)};
        const zc_entry *prev = *left ? &context : NULL, *display = NULL;
        size_t start = n > 2 ? n-2 : 0;
        if (*mode == 'D') {
            zc_path path;
            size_t beam = strtoul(mode+1, NULL, 10);
            assert(zc_decode_prefix(d, input, n, left, beam, &path) == ZC_DECODE_OK && path.count);
            start = path.segments[path.count-1].start;
            display = &path.segments[path.count-1].entry;
            if (path.count > 1) prev = &path.segments[path.count-2].entry;
        }
        zc_completion c;
        if (!zc_complete_at(d, input, n, start, prev, display, &c)) {
            puts("0");
            return;
        }
        printf("%.17g\t%.*s", c.confidence, (int)c.entry.bytes, c.entry.surface);
        for (size_t i = 0; i < c.entry.length; ++i) {
            zc_syllable s;
            assert(zc_personal_reading(p, c.index, i, &s));
            printf(" %s", s.text);
        }
        putchar('\n');
        return;
    }
    if (*mode == 'C') {
        size_t beam, start, end;
        assert(sscanf(mode, "C%zu,%zu,%zu", &beam, &start, &end) == 3);
        zc_candidates list;
        assert(zc_candidates_in_context(d, input, n, left, beam, start, end, &list) == ZC_DECODE_OK);
        printf("%zu", list.count);
        for (size_t i = 0; i < list.count; ++i) {
            const zc_candidate *c = &list.items[i];
            const zc_entry *e = &c->entry;
            printf("\t%.17g:%d:%d:%.*s", c->score, e->rare, e->correction, (int)e->bytes, e->surface);
        }
        putchar('\n');
        return;
    }
    bool prefix = *mode == 'P';
    size_t beam = strtoul(mode + prefix, NULL, 10);
    zc_path path;
    zc_decode_status status = prefix ? zc_decode_prefix(d, input, n, left, beam, &path)
                                     : zc_decode_exact(d, input, n, left, beam, &path);
    if (status == ZC_NO_PATH) {
        assert(path.score == -INFINITY && !path.count);
        puts("-Inf");
        return;
    }
    assert(status == ZC_DECODE_OK && isfinite(path.score));
    printf("%.17g", path.score);
    for (size_t i = 0; i < path.count; ++i) {
        zc_segment s = path.segments[i];
        zc_syllable read;
        assert(s.partial ? s.entry.index == SIZE_MAX : zc_personal_reading(p, s.entry.index, 0, &read));
        printf("\t%zu-%zu:%d:%d:%.*s", s.start, s.end, s.partial, s.entry.correction,
               (int)s.entry.bytes, s.entry.surface);
    }
    putchar('\n');
}

// 用相同的原音、排列及模糊音設定，比對展開的音節、整句路徑與首字候選。
static void lattice(zc_decoder *d, zc_personal *personal, const char *mode, char *input, bool rank) {
    unsigned layout, fuzzy, tones;
    double limit;
    assert(sscanf(mode,"%u,%u,%u,%lf",&layout,&fuzzy,&tones,&limit)==4);
    assert(zc_decoder_set_personal(d,personal));
    zc_hypothesis items[64][ZC_MAX_READINGS];
    zc_reading_row rows[64];
    size_t n=0;
    for (char *x=strtok(input," "); x; x=strtok(NULL," ")) {
        zc_syllable y={0};
        assert(n<64 && strlen(x)<sizeof(y.text));
        strcpy(y.text,x);
        size_t count=zc_expand((zc_layout)layout,y,tones,fuzzy,items[n]);
        assert(count);
        rows[n]=(zc_reading_row){items[n],count,tones,false,{0}};
        if (!rank) {
            for (size_t j=0; j<count; ++j) printf("%s:%.1f,",items[n][j].reading.text,items[n][j].cost);
            putchar('|');
        }
        ++n;
    }
    for (unsigned prefix=0; prefix<=1; ++prefix) {
        if (rank) {
            size_t beam,k,count;
            assert(sscanf(mode,"%*u,%*u,%*u,%*f,%zu,%zu",&beam,&k)==2);
            zc_ranked result[ZC_SEQ_CANDIDATES];
            assert(zc_nbest_lattice(d,rows,n,NULL,beam,limit,prefix,k,result,&count)==ZC_DECODE_OK);
            for (size_t i=0; i<count; ++i) {
                const zc_ranked *h=result+i;
                printf("%s:%.7f:%d%d",h->text,h->score,h->nonword_repeat,h->weak_prefix);
                for (size_t j=0; j<h->count; ++j) {
                    zc_segment g=h->segments[j];
                    printf("/%zu-%zu:%d%d:%.*s",g.start,g.end,g.partial,g.entry.correction,(int)g.entry.bytes,g.entry.surface);
                }
                putchar(',');
            }
            putchar('|');
            continue;
        }
        zc_path path;
        zc_decode_status status=zc_decode_lattice(d,rows,n,NULL,8,limit,prefix,&path);
        if (status==ZC_NO_PATH) { printf("none|"); continue; }
        assert(status==ZC_DECODE_OK);
        printf("%.7f",path.score);
        for (size_t i=0; i<path.count; ++i) {
            zc_segment g=path.segments[i];
            printf("/%zu-%zu:%d:%.*s",g.start,g.end,g.partial,(int)g.entry.bytes,g.entry.surface);
            for (size_t j=g.start; j<g.end; ++j) {
                zc_syllable y;
                assert(zc_personal_reading(personal,g.reading_index,j-g.start,&y));
                if (!tones && strcmp(y.text,rows[j].items[0].reading.text)) printf(":%zu=%s",j,y.text);
            }
        }
        putchar('|');
    }
    if (rank) { putchar('\n'); return; }
    zc_candidates list;
    assert(zc_candidates_lattice(d,rows,n,NULL,8,limit,0,1,&list)==ZC_DECODE_OK);
    for (size_t i=0; i<list.count; ++i) {
        zc_candidate c=list.items[i];
        zc_syllable y;
        assert(zc_personal_reading(personal,c.entry.index,0,&y));
        printf("%.*s:%s:",(int)c.entry.bytes,c.entry.surface,y.text);
        if (c.score==-INFINITY) printf("-Inf,");
        else printf("%.7f,",c.score);
    }
    putchar('\n');
}

// 解開真正送給 qsel 的 target_ids。前八個字給高分，另可模擬一次逾時。
typedef struct {
    int *calls;
    bool timeout;
    size_t variant_id;
    bool scored_variant;
    size_t context[ZC_SEQ_CONTEXT], count;
} rank_host;
static size_t field64(const unsigned char *buf, size_t index) {
    size_t value=0;
    for (size_t j=8; j; --j) value=value*256+buf[8*index+j-1];
    return value;
}

#include "touch_probe.h"

static size_t rank_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    rank_host *h=host;
    ++*h->calls;
    if (h->timeout) { h->timeout=false; return 0; }
    size_t l=field64(packed,0), p=field64(packed,1), n=field64(packed,3);
    assert(rows==field64(packed,2) && bytes==8*(4+5*l+p+2*rows*n)+l*l);
    h->count=0;
    for (size_t i=1; i<l && field64(packed,4+i)!=2; ++i) {
        assert(h->count<ZC_SEQ_CONTEXT);
        h->context[h->count++]=field64(packed,4+i);
    }
    size_t at=4+5*l+p+rows*n;
    for (size_t i=0; i<rows; ++i) {
        scores[i]=0;
        for (size_t j=0; j<n; ++j) {
            size_t id=field64(packed,at++);
            if (id<10) scores[i]+=100;
            if (n==3 && !j && id==h->variant_id) h->scored_variant=true;
        }
    }
    return rows;
}

typedef struct { zc_worker *worker; int *calls; } score_probe;
static size_t score_pack(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    score_probe *p=host;
    zc_worker_begin(p->worker,100);
    size_t got=zc_worker_score(p->worker,packed,bytes,scores,rows);
    assert(got==rows);
    ++*p->calls;
    return got;
}

static bool comma(void *host, const int64_t *ids, size_t n, float *probs) {
    ++*(int *)host;
    assert(n==4 && ids[0]==1 && ids[1]==7 &&
           ((ids[2]==8 && ids[3]==9) || (ids[2]==10 && ids[3]==11)));
    memset(probs,0,n*ZC_PUNCT_CLASSES*sizeof(*probs));
    probs[2*ZC_PUNCT_CLASSES+1]=0.9f;
    return true;
}

static bool serving(void *host) {
    bool *first=host;
    if (!*first) return false;
    *first=false;
    puts("waiting");
    fflush(stdout);
    char reply[16];
    assert(fgets(reply,sizeof(reply),stdin));
    return !strcmp(reply,"yield\n");
}

static void replace_file(const char *from, const char *to) {
#ifdef _WIN32
    wchar_t *a=zc_wide(from), *b=zc_wide(to);
    assert(a && b && MoveFileExW(a,b,MOVEFILE_REPLACE_EXISTING));
    free(a);
    free(b);
#else
    assert(!rename(from,to));
#endif
}

int run_driver(int argc, char **argv) {
    assert(argc>=2 && argc<=4);
    bool inspect=!strcmp(argv[1],"--inspect");
    zc_data *data_pack=NULL;
    if (inspect || !strcmp(argv[1],"--data")) {
        assert(argc>=3);
        const char *failed;
        data_pack=zc_data_open(argv[2],&failed);
        if (!data_pack) {
            printf("invalid\t%s\n",failed);
            return inspect ? 0 : 1;
        }
        if (inspect) {
            const zc_lm *lm=zc_data_lm(data_pack);
            printf("%zu\t%zu\t%zu\t%zu\t%s\t%.17g\t",zc_lex_count(zc_data_lexicon(data_pack)),
                   zc_lm_words(lm),zc_lm_bigrams(lm),zc_english_count(zc_data_english(data_pack)),
                   zc_data_english_version(data_pack),zc_data_document_weight(data_pack));
            for (size_t i=0; i<32; ++i) printf("%02x",zc_data_digest(data_pack)[i]);
            if (argc==4) {
                zc_package *p=zc_package_open_digest(argv[3],zc_data_digest(data_pack));
                printf("\t%d",zc_package_select(p)!=NULL);
                zc_package_free(p);
            }
            puts("");
            zc_data_close(data_pack);
            return 0;
        }
    }
    size_t n;
    unsigned char *model = data_pack ? NULL : read_file(argv[1], &n);
    zc_lm *raw_lm=model ? zc_lm_open(model+1,n) : NULL;
    const zc_lm *lm=data_pack ? zc_data_lm(data_pack) : raw_lm;
    if (!lm) {
        puts("invalid");
        free(model);
        return 0;
    }
    printf("%zu %zu\n", zc_lm_words(lm), zc_lm_bigrams(lm));
    assert(argc == 3);
    unsigned char *dict=data_pack ? NULL : read_file(argv[2], &n);
    zc_lexicon *raw_lex=dict ? zc_lex_open(dict+1,n) : NULL;
    const zc_lexicon *lex=data_pack ? zc_data_lexicon(data_pack) : raw_lex;
    zc_decoder *d = zc_decoder_new(lex, lm);
    assert(d);
    zc_path path;
    assert(zc_decode_exact(d, NULL, 1, NULL, 8, &path) == ZC_DECODE_INVALID);
    assert(zc_decode_exact(d, &(zc_syllable){"ㄅ?"}, 1, NULL, 8, &path) == ZC_DECODE_INVALID);
    assert(zc_decode_exact(d, &(zc_syllable){"ㄅ"}, SIZE_MAX, NULL, 8, &path) == ZC_DECODE_INVALID);
    zc_hypothesis h[]={{{"ㄋㄧˇ"},0},{{"ㄋㄧˇ"},0.7}};
    zc_reading_row r={h,2,false,false,{0}};
    assert(zc_decode_lattice(d,&r,1,NULL,8,0,true,&path)==ZC_DECODE_INVALID);
    h[1]=(zc_hypothesis){{"ㄋㄧ"},NAN};
    assert(zc_decode_lattice(d,&r,1,NULL,8,0,true,&path)==ZC_DECODE_INVALID);
    assert(zc_decode_lattice(d,NULL,0,NULL,8,0,false,&path)==ZC_DECODE_OK);
    zc_candidates list;
    assert(zc_candidates_in_context(d, NULL, 0, NULL, 8, 0, 0, &list) == ZC_DECODE_INVALID);
    assert(zc_candidates_in_context(d, NULL, 1, NULL, 8, 0, SIZE_MAX, &list) == ZC_DECODE_INVALID);
    assert(!list.items && !list.count);
    zc_personal *personal = zc_personal_new(lex);
    assert(personal);
    zc_observation bad[] = {{0, ZC_PASSIVE}, {SIZE_MAX, ZC_MANUAL}};
    assert(!zc_personal_learn(personal, bad, 2));
    assert(!zc_personal_learn(personal, bad, SIZE_MAX));
    assert(!zc_personal_follow(personal, "", "好"));
    assert(zc_personal_usage(personal, NULL, "好").total == 0);
    zc_undo *undo = NULL;
    zc_user_file *file = NULL, *vocab_file=NULL;
    zc_writer *writer=NULL;
    zc_save_schedule pending={0};
    zc_worker *worker=NULL;
    zc_package *package=NULL;
    score_probe probe;
    zc_session *session = NULL;
    zc_engine *engine=NULL;
    bool simplified=false;
    int calls=0;
    const char *json="{\"characters\":[\"你\",\"好\",\"土\",\"著\"]}";
    zc_vocab *vocab=zc_vocab_new(json,strlen(json));
    assert(vocab);
    zc_punctuator punct={vocab,128,64,0.63,comma,&calls,NULL};
    const char *rank_json="{\"characters\": [\"巴\", \"耷\", \"抹\", \"罰\", \"塌\", \"嘛\", \"她\", \"甚\", \"八\", \"搭\", \"媽\", \"發\", \"他\", \"馬\", \"碼\", \"嗎\", \"好\", \"什\", \"麼\", \"末\", \"1\", \"很\", \"狠\"], \"bases\": [\"ㄅㄚ\", \"ㄉㄚ\", \"ㄇㄚ\", \"ㄈㄚ\", \"ㄊㄚ\", \"ㄏㄠ\", \"ㄕㄣ\", \"ㄇㄜ\", \"ㄏㄣ\"]}";
    zc_vocab *rank_vocab=zc_vocab_new(rank_json,strlen(rank_json));
    assert(rank_vocab);
    rank_host ranker={.calls=&calls,.variant_id=(size_t)zc_char_id(rank_vocab,0x5979)-TARGET_OFFSET}; // 她
    zc_syllable neutral={"ㄇㄚ"};
    zc_rerank_options missing={0};
    touch_ranker nine_ranker={0};
    zc_rerank_options nine_rank={0};
    zc_rerank_options rank={
        .context_runes=64,.digit_context=true,
        .model={.vocab=rank_vocab,.allow_partial=true,.text_mode=true,.neutral_expand=true,
                .neutral=&neutral,.neutral_count=1,.score=rank_score,.host=&ranker},
        .weight=2,.text_weight=2,.text_margin=1,.neutral_penalty=4
    };
    zc_custom *custom = NULL;
    zc_english *raw_english=NULL;
    const zc_english *english=data_pack ? zc_data_english(data_pack) : NULL;
    unsigned char *words = NULL;
    char line[8192];
    bool interactive=false;
    while (fgets(line, sizeof(line), stdin)) {
        char *first = strchr(line, '\t');
        assert(first);
        *first++ = 0;
        char *second = strchr(first, '\t');
        assert(second);
        *second++ = 0;
        char *end = strchr(second, '\n');
        assert(end);
        *end = 0;
        zc_undo **out = strchr(line,'+') ? &undo : NULL;
        if (out) { zc_undo_free(undo); undo = NULL; }
        if (!strcmp(line,"interactive")) {
            interactive=true;
        } else if (!strcmp(line,"touch_probe")) {
            touch_probe(session,first,second);
        } else if (!strcmp(line,"observe")) {
            observe_session(session,first,second);
        } else if (!strcmp(line,"personal_probe")) {
            personal_probe(personal,lm,first,second);
        } else if (!strcmp(line,"charuni")) {
            char_unigrams(personal,lm,strtoull(first,NULL,10),second);
        } else if (!strcmp(line,"idle")) {
            idle_keys(personal,lm,first,second);
        } else if (!strcmp(line,"engine")) {
            assert(!engine);
            int flags=atoi(first);
            engine=zc_engine_new(personal,lm,(zc_engine_options){
                .shared_mode=flags&1,.start_english=flags&2,
                .session={.caps_lock_english=flags&4,.error_hint=true,.dictionary=english,
                          .mixed_input=flags&8,.layout=(zc_layout)(flags>>4),
                          .document_weight=data_pack ? zc_data_document_weight(data_pack) : 0.1}});
            assert(engine);
            printf("%d\n",zc_engine_initial_english(engine));
        } else if (!strcmp(line,"expire")) {
            zc_engine_expire_learning(engine);
            puts("0");
        } else if (!strcmp(line,"restore")) {
            printf("%d\n",zc_engine_learning_undo(engine,strtoull(first,NULL,10)));
        } else if (!strcmp(line,"history") || !strcmp(line,"edit+")) {
            const char *items[64];
            size_t count=0;
            for (char *w=strtok(second,","); w; w=strtok(NULL,",")) {
                assert(count<64);
                items[count++]=w;
            }
            zc_learning_op op=!strcmp(first,"forget") ? ZC_BLOCK_LEARNED :
                              !strcmp(first,"unlearn") ? ZC_REMOVE_LEARNED : ZC_ALLOW_LEARNED;
            assert(op!=ZC_ALLOW_LEARNED || !strcmp(first,"relearn"));
            if (out) {
                assert(zc_learning_edit(personal,op,items,count,out));
                printf("%d\n",*out!=NULL);
            } else {
                uint64_t id;
                assert(zc_engine_learning(engine,op,items,count,&id));
                printf("%" PRIu64 "\n",id);
            }
        } else if (!strcmp(line,"forgotten")) {
            const char **items;
            size_t count;
            assert(zc_forgotten_list(personal,&items,&count));
            for (size_t i=0; i<count; ++i) printf("%s%s",i ? "\t" : "",items[i]);
            puts("");
            free(items);
        } else if (!strcmp(line,"revision")) {
            printf("%" PRIu64 "\n",personal->revision);
        } else if (!strcmp(line,"reading")) {
            zc_entry e, left=text(first);
            assert(zc_lex_entry(lex,strtoull(second,NULL,10),&e));
            zc_adjust(personal,&e);
            uint32_t a=zc_lm_entry_id(lm,left), b=zc_lm_entry_id(lm,e);
            double uni=zc_lm_uni(lm,b), bi=zc_lm_bi(lm,a,b), prior;
            double arc=zc_probability(personal,left,e,uni,bi,true,&prior);
            printf("%.17g\t%.17g\t%.17g\n",arc,zc_probability(personal,left,e,uni,bi,false,NULL),prior);
        } else if (!strcmp(line,"lift")) {
            zc_entry e;
            zc_syllable input[UINT8_MAX];
            assert(zc_lex_entry(lex,strtoull(second,NULL,10),&e));
            for (size_t i=0; i<e.length; ++i) assert(zc_lex_reading(lex,e.index,i,input+i));
            char key[sizeof input];
            assert(reading_key(personal,e.index,key));
            evidence confirmed=usage(lookup(personal,CONFIRMED,e,text(key)));
            printf("%.17g\t%.17g\n",zc_reading_lift(personal,lm,input,e),
                   decayed(confirmed,personal->now).lasting);
        } else if (!strcmp(line,"type_prior")) {
            assert(zc_personal_set_type_prior(personal,strtod(first,NULL)));
            puts("0");
        } else if (!strcmp(line,"prob")) {
            uint32_t a=zc_lm_find(lm,first,strlen(first)), b=zc_lm_find(lm,second,strlen(second));
            printf("%.17g\n",zc_probability(personal,text(first),text(second),
                zc_lm_uni(lm,b),zc_lm_bi(lm,a,b),false,NULL));
        } else if (!strcmp(line,"openbox")) {
            printf("%" PRIu64 "\n",zc_engine_open(engine,ZC_KIND_ZHUYIN));
        } else if (!strcmp(line,"closebox")) {
            printf("%d\n",zc_engine_close(engine,strtoull(first,NULL,10)));
        } else if (!strcmp(line,"boxes")) {
            size_t composing, total=zc_engine_sessions(engine,&composing);
            printf("%zu,%zu,%d\n",total,composing,zc_engine_initial_english(engine));
        } else if (!strcmp(line,"tw2s")) {
            char *converted=zc_tw2s(second,NULL,0);
            assert(converted);
            puts(converted);
            free(converted);
        } else if (!strcmp(line,"weight")) {
            zc_set_document_weight(session,strtod(first,NULL));
            puts("0");
        } else if (!strcmp(line,"output")) {
            simplified=atoi(first)!=0;
            if (engine) zc_engine_set_output_simplified(engine,simplified);
            else zc_set_output_simplified(session,simplified);
            puts("0");
        } else if (!strcmp(line,"py")) {
            zc_syllable parts[64];
            size_t count=0, n=strlen(second);
            int tone=atoi(first)%10;
            bool sp=atoi(first)>=10;
            assert(n && n<=64);
            if (sp) {
                char *buf=NULL;
                size_t cap=0;
                assert(zc_sp_preview(second,n,&buf,&cap));
                printf("%s\t",buf);
                free(buf);
            }
            zc_decode_status status=zc_py_split(d,NULL,NULL,0,sp,second,n,tone,parts,&count);
            assert(status==ZC_NO_PATH || status==ZC_DECODE_OK);
            if (status==ZC_NO_PATH) puts("-");
            else {
                for (size_t i=0; i<count; ++i) {
                    char out[12];
                    printf("%s%s,%s,%c",i ? " " : "",parts[i].text,
                           zc_py_display(parts[i],i+1<count || !tone,out),zc_sp_initial(parts[i]));
                }
                putchar('\n');
            }
        } else if (!strcmp(line,"lattice") || !strcmp(line,"nbest")) {
            lattice(d,personal,first,second,!strcmp(line,"nbest"));
        } else if (!strcmp(line,"edit")) {
            edit_custom(personal,first);
        } else if (!strcmp(line,"openvocab")) {
            zc_user_close(vocab_file);
            zc_store_status status=zc_user_open_vocab(personal,writer,&vocab_file);
            assert((status==ZC_STORE_OK)==(vocab_file!=NULL));
            printf("%d\n",status);
            fflush(stdout);
        } else if (!strcmp(line,"savevocab")) {
            printf("%d\n",zc_user_save(vocab_file));
            fflush(stdout);
        } else if (!strcmp(line,"savecustom")) {
            char *data=NULL;
            size_t size;
            const zc_custom *v=zc_personal_custom(personal);
            if (!v) puts("{}");
            else {
                assert(zc_custom_save(v,&data,&size)==ZC_STORE_OK);
                puts(data);
                free(data);
            }
        } else if (!strcmp(line,"custom")) {
            size_t bytes;
            unsigned char *data=read_file(first,&bytes);
            zc_custom *next=NULL;
            assert(zc_custom_load((const char *)data+1,bytes,&next)==ZC_STORE_OK);
            free(data);
            zc_personal_set_custom(personal,next);
            zc_custom_free(custom);
            custom=next;
            puts("0");
        } else if (!strcmp(line,"words")) {
            zc_session_free(session);
            session = NULL;
            zc_english_free(raw_english);
            free(words);
            size_t len;
            words = read_file(first,&len);
            english = raw_english = zc_english_open(words+1,len);
            printf("%d\n",english!=NULL);
        } else if (!strcmp(line,"query")) {
            unsigned mixed, use_personal, limit;
            assert(sscanf(first,"%u,%u,%u",&mixed,&use_personal,&limit)==3);
            zc_english_view view = {english,use_personal ? personal : NULL,mixed};
            zc_english_candidate items[32];
            printf("%d,%d",zc_english_has(view,second),zc_english_suspicious(english,second));
            for (int j=0; j<2; ++j) {
                size_t count = j ? zc_english_correct(view,second,limit,items)
                                 : zc_english_prefix(view,second,limit,items);
                printf("|");
                for (size_t i=0; i<count; ++i)
                    printf("%s,%u,%.12g ",items[i].text,items[i].distance,items[i].weight);
            }
            puts("");
        } else if (!strcmp(line,"rankpack")) {
            assert(!session && !worker);
            assert(data_pack);
            package=zc_package_open_digest(first,zc_data_digest(data_pack));
            assert(package && zc_package_select(package));
#ifdef _WIN32
            char *exe=zc_utf8(_wgetenv(L"ZUIN_TEST_NEURAL_WORKER"));
#else
            const char *exe=getenv("ZUIN_TEST_NEURAL_WORKER");
#endif
            zc_worker_config cfg=zc_package_worker(package,exe,test_threads());
            worker=zc_worker_open(&cfg);
#ifdef _WIN32
            free(exe);
#endif
            assert(worker);
            probe=(score_probe){worker,&calls};
            rank=*zc_package_select(package);
            rank.model.score=score_pack;
            rank.model.host=&probe;
            puts("0");
        } else if (!strcmp(line,"rescore")) {
            printf("%d\n",zc_rescore(session));
        } else if (!strcmp(line,"ctx")) {
            printf("%d",calls);
            for (size_t j=0; j<ranker.count; ++j) printf(",%zu",ranker.context[j]);
            puts("");
        } else if (!strcmp(line,"scored_variant")) {
            printf("%d\n",ranker.scored_variant);
        } else if (!strcmp(line,"calls")) {
            printf("%d\n",calls);
        } else if (!strcmp(line,"nine_rank")) {
            printf("%d,%d\n",nine_ranker.preferred_mi,nine_ranker.reading_ok);
        } else if (*line == 's') {
            zc_session_free(session);
            unsigned before=0, columns=0;
            char keys[32]={0};
            sscanf(second,"%*u,%u,%u,%31s",&before,&columns,keys);
            ranker.timeout=atoi(second)&16384;
            if (rank.model.score==rank_score) {
                rank.model.unknown_tones=atoi(second)&16777216;
                rank.model.text_any_length=atoi(second)&33554432;
            }
            if (rank.model.score==rank_score) rank.hint_gap=atoi(second)&32768 ? 120 : 0;
            zc_spatial_options spatial={0};
            if (strchr(first,',')) {
                assert(sscanf(first,"%*u,%lf,%lf,%lf,%lf,%lf,%lf,%lf",&spatial.weight,&spatial.penalty,
                              &spatial.max_cost,&spatial.missed,&spatial.swap,&spatial.repeat,&spatial.rejoin)==7);
            }
            simplified=(atoi(second)&(1<<30))!=0;
            bool rank_nine=!strcmp(line,"s-nine-rank");
            if (rank_nine) touch_rank_setup(&nine_ranker,&nine_rank);
            session = zc_session_new(personal,lm,(zc_options){.layout=(zc_layout)atoi(first),
                .document_weight=data_pack ? zc_data_document_weight(data_pack) : 0.1,
                .output_simplified=simplified,.document_context_off=!strcmp(line,"s-off"),
                .cjk_latin_space=atoi(second)&(1<<28),.cjk_digit_space=atoi(second)&(1<<29),
                .spatial=spatial,.abbreviation=atoi(second)&134217728,
                .mixed_with_toneless=!strcmp(line,"s-touch") || !strcmp(line,"s-english"),
                .english_context=!strcmp(line,"s-english"),
                .rerank=rank_nine ? &nine_rank : atoi(second)&65536 ? &missing : atoi(second)&8192 ? &rank : NULL,
                .vocab_keys=atoi(second)&131072,.nine_segment=atoi(second)&67108864,
                .hide_equals=atoi(second)&262144,.disable_emoji=atoi(second)&524288,
                .no_learning=atoi(second)&1048576,
                .shift_symbol_halfwidth=atoi(second)&2097152,.all_symbols_halfwidth=atoi(second)&4194304,
                .ctrl_punct=atoi(second)&8388608,
                .punct=atoi(second)&4096 ? &punct : NULL,
                .candidate_page_size=atoi(second)&8 ? 9 : 10,
                .selection_keys=keys,.candidate_columns=columns,.candidate_before_cursor=before,
                .caps_lock_english=true,.dictionary=english,.english_autocomplete=atoi(second)&1,
                .mixed_input=atoi(second)&2,.error_hint=true,.toneless=atoi(second)&4,
                .fuzzy_select=(atoi(second)>>4)&15,.fuzzy_auto=(atoi(second)>>8)&15});
            assert(session);
            puts("0");
        } else if (!strcmp(line,"preview")) {
            zc_snapshot v;
            assert(zc_preview_pending(session,&v));
            printf("%zu",v.count);
            for (size_t i=0; i<v.count; ++i) printf("\t%zu,%s",v.ids[i],v.items[i]);
            puts("");
        } else if (*line == 'k') {
            unsigned action, on, privacy;
            size_t index, length=0;
            assert(sscanf(first,"%u,%u,%u,%zu,%zu",&action,&on,&privacy,&index,&length)>=4);
            char *group=NULL;
            if (action==ZC_SYMBOL && (group=strchr(second,'\t'))) *group++=0;
            zc_snapshot v;
            zc_near_key neighbors[64];
            size_t nn=0;
            if (group && strstr(line,"touch")) {
                char *rest=strchr(group,'\t');
                if (rest) *rest++=0;
                while (rest && *rest) {
                    char *cost=strchr(rest,',');
                    assert(cost && nn<64);
                    *cost++=0;
                    neighbors[nn++]=(zc_near_key){rest,strtod(cost,NULL)};
                    rest=strchr(cost,'\t');
                    if (rest) ++rest;
                }
            }
            bool doc=strstr(line,"doc")!=NULL;
            uint64_t context=0;
            if (doc) assert(sscanf(first,"%*u,%*u,%*u,%*u,%*u,%" SCNu64,&context)==1);
            zc_request req={(zc_action)action,second,index,on,privacy,group,length,neighbors,nn,doc && length,context,
                            strstr(line,"digit")!=NULL,strstr(line,"digit1")!=NULL,strstr(line,"restore")!=NULL,0};
            if (!strncmp(line,"keybox",6)) {
                if (!zc_engine_handle(engine,strtoull(line+6,NULL,10),req,&v)) {
                    puts("invalid");
                    continue;
                }
                printf("%" PRIu64 ",%d\t",v.revision,v.caps_english);
            } else assert(zc_handle(session,req,&v));
            if (doc) {
                printf("%" PRIu64 ",%" PRIu64,v.revision,v.context_id);
                for (size_t i=0; i<v.notice_count; ++i) printf(",%s",v.notices[i]);
                printf("\t");
            }
            assert(v.output_simplified==simplified);
            printf("%d,%d,%d,%d,%d,%zu,%zu\t%s\t",
                   v.handled,v.composing,v.english,v.caps_lock,v.bell,v.cursor,v.utf16,
                   v.preedit);
            for (const char *p=v.commit; *p; ++p) {
                if (*p=='\n') fputs("\\n",stdout);
                else if (*p=='\r') fputs("\\r",stdout);
                else putchar((unsigned char)*p);
            }
            printf("\t%s\t%zu,%zu,%d,%zu,%zu",v.suggestion,v.page,v.pages,v.highlight,v.start,v.length);
            for (size_t j = 0; j < v.count; ++j) printf("\t%s",v.items[j]);
            if (!strncmp(line,"key",3)) {
                if (v.count) {
                    printf("\tmenu=%u,%d,%s",v.columns,v.step_keys,v.title ? v.title : "");
                    if (v.kind) printf("\tkind=%s",v.kind);
                    for (size_t j=0; j<v.count; ++j)
                        printf("\t%zu,%c,%s,%s",v.ids[j],v.keys[j] ? v.keys[j] : ' ',
                               v.labels[j] ? v.labels[j] : "",v.notes[j] ? v.notes[j] : "");
                }
                zc_hint h=v.suggestion_edit;
                if (h.text) printf("\tedit=%zu,%zu,%s",h.start,h.length,h.text);
                h=v.reading_hint;
                if (h.text) printf("\treading=%zu,%zu,%s",h.start,h.length,h.text);
            }
            if (strstr(line,"touch")) {
                if (!strncmp(line,"keyread",7))
                    for (size_t j=0; j<v.corrected_count; ++j)
                        printf("\tchange=%zu,%zu",v.corrected[j].begin,v.corrected[j].end);
                for (size_t j=0; j<16; ++j) {
                    zc_syllable items[3];
                    size_t n=zc_typed_at(session,j,items);
                    if (!n) break;
                    printf("\t%zu=%s",j,zc_reading_at(session,j).text);
                    for (size_t k=0; k<n; ++k) printf(",%s",items[k].text);
                }
                for (size_t i=0; i<v.notice_count; ++i) printf("\t%s",v.notices[i]);
            }
            if (strstr(line,"nine")) {
                zc_nine_readings n=v.nine;
                if (n.count) {
                    printf("\tnine=%zu,%d,%zu",n.at,n.pending,n.current);
                    for (size_t i=0; i<n.count; ++i) printf(",%s",n.readings[i].text);
                    if (n.keys[0]) {
                        printf("\tkeys=%zu",n.key);
                        for (size_t i=0; i<n.count; ++i) printf(",%u",n.keys[i]);
                    }
                }
                for (size_t i=0; i<v.nine_count; ++i) {
                    zc_nine_segment g=v.nine_segments[i];
                    printf("\tseg=%zu,%zu,%zu,%s,%d,%d,%d",g.at,g.key,g.keys,g.reading.text,g.anchor,g.fixed,g.partial);
                }
                for (size_t i=0; i<v.notice_count; ++i) printf("\t%s",v.notices[i]);
                for (size_t j=0; j<16; ++j) {
                    zc_syllable y=zc_reading_at(session,j);
                    if (!*y.text) continue;
                    printf("\t%zu=%s",j,y.text);
                    n=zc_nine_at(session,j);
                    for (size_t i=0; i<n.count; ++i) printf(",%s",n.readings[i].text);
                }
            }
            if (strstr(line,"mark")) {
                printf("\tmark=%zu,%zu,%d,%d,%d",v.marked.begin,v.marked.end,v.vocab_changed,v.forgot,v.personal_changed);
                for (size_t i=0; i<v.notice_count; ++i) printf("\t%s",v.notices[i]);
            }
            if (!strncmp(line,"keyread",7) && !strstr(line,"touch")) {
                for (size_t j=0; j<v.corrected_count; ++j)
                    printf("\tchange=%zu,%zu",v.corrected[j].begin,v.corrected[j].end);
            }
            puts("");
        } else if (*line == 'e') {
            zc_english_commit events[80];
            size_t n = 0;
            for (char *w = strtok(first,","); w; w = strtok(NULL,",")) {
                unsigned flags = (unsigned)(*w-'0');
                assert(n < 80);
                events[n++] = (zc_english_commit){w+1,flags&1,flags&2,flags&4};
            }
            assert(zc_personal_english(personal,events,n));
            zc_english_info e;
            bool found = zc_english_lookup(personal,second,&e);
            printf("%d,%d,%s\n",found,e.known,e.text);
        } else if (*line == 'v') {
            const char *cue = second;
            printf("%d\n",zc_pronoun_variant(personal,first,&cue,*cue ? 1 : 0));
        } else if (*line == 'p') {
            zc_prune_stats st;
            zc_prune_policy q = zc_default_prune_policy();
            if (!strcmp(first,"all")) {
                q=(zc_prune_policy){.share=1e9};
            } else if (strchr(first,',')) {
                assert(sscanf(first,"%zu,%zu,%zu",&q.max_pairs,&q.max_evidence,&q.max_word)==3);
                q.share=q.evidence=0;
            } else if (*first) {
                q.max_pairs = q.max_evidence = q.max_word = (size_t)atoi(first);
                q.share = 0;
            }
            if (file && !*first && atoi(second)) {
                zc_save_schedule schedule={0};
                zc_save_changed(&schedule,0,false);
                assert(zc_save_due(&schedule,10000000000ULL,0));
                assert(zc_user_flush_pending(file,lm,&schedule,&st)==ZC_STORE_OK && !schedule.dirty);
            } else
            assert(zc_personal_prune(personal,lm,*first ? &q : NULL,atoi(second),&st));
            printf("%d,%zu,%zu,%zu,%zu,%zu,%zu,%zu,%zu,%zu\n",st.ran,st.bi,st.context,st.uni,
                   st.uses,st.pair_evidence,st.word_evidence,st.confirmed,st.zhuyin_keys,st.seen);
        } else if (*line == 'w') {
            char *data;
            size_t len;
            assert(zc_personal_save(personal,&data,&len) == ZC_STORE_OK);
            assert(fwrite(data,1,len,stdout) == len);
            free(data);
        } else if (!strcmp(line,"claim")) {
            assert(!file && !writer);
            bool notify=true;
            zc_writer_state state=zc_writer_claim(first,strtoull(second,NULL,10),serving,&notify,&writer);
            const char *names[]={"held","busy","unavailable","yield","error"};
            if (state==ZC_WRITER_HELD || state==ZC_WRITER_BUSY)
                assert(zc_user_open(personal,writer,&file)==ZC_STORE_OK);
            assert(zc_writer_writable(writer)==(state==ZC_WRITER_HELD || state==ZC_WRITER_UNAVAILABLE));
            puts(names[state]);
            fflush(stdout);
        } else if (!strcmp(line,"flush")) {
            if (*first) {
                assert(zc_personal_follow(personal,"風",first));
                zc_save_changed(&pending,0,false);
            }
            zc_store_status status=zc_user_flush_pending(file,lm,&pending,NULL);
            if (!zc_writer_writable(writer)) assert(zc_user_save(file)==ZC_STORE_IO);
            printf("%d,%d\n",status,pending.dirty);
            fflush(stdout);
        } else if (!strcmp(line,"release")) {
            zc_user_close(vocab_file);
            vocab_file=NULL;
            zc_user_close(file);
            file=NULL;
            zc_writer_release(&writer);
            zc_writer_release(&writer);
            puts("released");
            fflush(stdout);
        } else if (*line == 'J') {
            size_t len;
            zc_user_close(vocab_file);
            vocab_file=NULL;
            zc_user_close(file);
            zc_writer_release(&writer);
            assert(zc_writer_claim(first,0,NULL,NULL,&writer)==ZC_WRITER_HELD);
            zc_store_status status = zc_user_open(personal,writer,&file);
            assert((status == ZC_STORE_OK) == (file != NULL));
            assert(status == (zc_store_status)atoi(second));
            assert(zc_decoder_set_personal(d,personal));
            if (status == ZC_STORE_INVALID || status == ZC_STORE_NEWER) {
                char *failed;
                assert(zc_personal_save(personal,&failed,&len) == status && !failed && !len);
            }
            puts("0");
        } else if (*line == '!') {
            replace_file(first,second);
            zc_save_schedule schedule={0};
            assert(zc_user_flush_pending(file,lm,&schedule,NULL)==ZC_STORE_OK);
            zc_save_changed(&schedule,0,true);
            assert(zc_user_flush_pending(file,lm,&schedule,NULL)==ZC_STORE_IO);
            assert(zc_save_due(&schedule,0,0));
            puts("0");
        } else if (*line == 'W' || *line == 'B') {
            char *data;
            size_t len;
            assert(zc_personal_save(personal,&data,&len) == ZC_STORE_OK && len > 0);
            if (*line == 'B') {
                assert(zc_personal_load(personal,data,len) == ZC_STORE_OK);
                puts("0");
            } else {
                assert(zc_user_save(file) == ZC_STORE_OK);
                size_t size;
                unsigned char *saved = read_file(first,&size);
                assert(size == len && !memcmp(saved+1,data,len));
                free(saved);
                assert(fwrite(data,1,len,stdout) == len);
            }
            free(data);
        } else if (*line == 'X') {
            assert(zc_personal_remove(personal,first,atoi(second) != 0,out));
            puts("0");
        } else if (*line == 'A') {
            assert(zc_personal_relearn(personal,first,out));
            puts("0");
        } else if (*line == 'Z') {
            assert(zc_personal_restore(personal,undo) == (atoi(first) != 0));
            assert(!zc_personal_restore(personal,undo));
            puts("0");
        } else if (*line == '?') {
            uint32_t a = zc_lm_find(lm, first, strlen(first));
            uint32_t b = zc_lm_find(lm, second, strlen(second));
            printf("%.17g\t%.17g\t%d\n", zc_lm_uni(lm, b), zc_lm_bi(lm, a, b),
                   zc_lm_has_left(lm, a));
        } else if (*line == 'U') {
            zc_usage u = zc_personal_usage(personal, first, second);
            printf("%.17g\t%.17g\t%.17g\t%.17g\t%.17g\t%.17g\n", u.uni, u.bi, u.context,
                   u.total, u.evidence, u.word_evidence);
        } else if (*line == 'L') {
            zc_observation path[64];
            size_t count = 0;
            for (char *part = strtok(first, ","); part; part = strtok(NULL, ",")) {
                unsigned source;
                size_t index;
                assert(count < 64 && sscanf(part, "%u:%zu", &source, &index) == 2);
                path[count++] = (zc_observation){index, (zc_source)source};
            }
            zc_commit ev = {.path=path,.count=count};
            zc_selection pick;
            if (*second) {
                assert(sscanf(second+1,"%zu:%zu",&pick.start,&pick.index) == 2);
                if (*second == 'S') { ev.selected = &pick; ev.selected_count = 1; }
                else { ev.rejected = &pick; ev.rejected_count = 1; }
            }
            assert(zc_personal_commit(personal,&ev,out));
            puts("0");
        } else if (*line == 'T') {
            assert(zc_decoder_set_personal(d, personal));
            zc_personal_advance(personal, strtoll(first, NULL, 10));
            puts("0");
        } else if (*line == 'F') {
            assert(zc_personal_follow_undo(personal, first, second, out));
            puts("0");
        } else if (*line == 'R') {
            zc_personal_reset(personal);
            puts("0");
        } else decode(d, personal, line, first, second);
        if (interactive) fflush(stdout);
    }
    assert(zc_decoder_set_personal(d, NULL));
    zc_user_close(vocab_file);
    zc_user_close(file);
    zc_writer_release(&writer);
    zc_undo_free(undo);
    zc_engine_free(engine);
    zc_session_free(session);
    zc_worker_close(worker);
    zc_package_free(package);
    zc_vocab_free(vocab);
    zc_vocab_free(rank_vocab);
    zc_vocab_free(nine_ranker.vocab);
    zc_english_free(raw_english);
    free(words);
    zc_personal_free(personal);
    zc_custom_free(custom);
    zc_decoder_free(d);
    zc_data_close(data_pack);
    zc_lex_close(raw_lex);
    zc_lm_close(raw_lm);
    free(dict);
    free(model);
    return ferror(stdin) || ferror(stdout);
}
