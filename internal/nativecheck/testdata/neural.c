#define _POSIX_C_SOURCE 200809L
// 測試程式只交換張量。模型、時間與程序都留在宿主。
#include "neural.h"
#include "supervisor.h"
#include "package.h"
#include <time.h>
#ifndef _WIN32
#include <unistd.h>
#endif
#include "third_party/yyjson/yyjson.h"
#include <assert.h>
#include "entry.h"
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bool score(void *host, const int64_t *ids, size_t n, float *probs) {
    (void)host;
    uint32_t rows=(uint32_t)n;
    assert(fwrite(&rows,4,1,stdout)==1 && fwrite(ids,8,n,stdout)==n);
    if (getchar()!=1) return false;
    assert(fread(probs,4*ZC_PUNCT_CLASSES,n,stdin)==n);
    return true;
}

static size_t sequence_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    (void)host;
    assert(fwrite(packed,1,bytes,stdout)==bytes);
    return fread(scores,sizeof(float),rows,stdin);
}

static const char *str(yyjson_val *v, const char *key) {
    const char *text=yyjson_get_str(yyjson_obj_get(v,key));
    return text ? text : "";
}

static bool flag(yyjson_val *v, const char *key) {
    return yyjson_is_true(yyjson_obj_get(v,key));
}

static size_t syllables(yyjson_val *arr, zc_syllable *ys) {
    size_t i,max;
    yyjson_val *y;
    assert(yyjson_arr_size(arr)<=ZC_SEQ_MAX);
    yyjson_arr_foreach(arr,i,max,y) {
        const char *s=yyjson_get_str(y);
        assert(s && strlen(s)<sizeof(ys[i].text));
        strcpy(ys[i].text,s);
    }
    return yyjson_arr_size(arr);
}

static void sequence(zc_vocab *v, const char *policy, const char *request, zc_seq_score fn, void *host) {
    yyjson_doc *pm=yyjson_read(policy,strlen(policy),0), *rm=yyjson_read(request,strlen(request),0);
    assert(pm && rm);
    yyjson_val *m=yyjson_doc_get_root(pm), *r=yyjson_doc_get_root(rm);
    zc_syllable neutral[ZC_SEQ_MAX], reading[ZC_SEQ_MAX];
    zc_sequence p={.vocab=v,.score=fn,.host=host,.allow_partial=flag(m,"allow_partial"),
        .unknown_tones=!strcmp(str(m,"schema"),"zuin-sequence-runtime-v2"),
        .text_mode=yyjson_get_num(yyjson_obj_get(m,"text_weight"))>0,
        .neutral_expand=yyjson_get_num(yyjson_obj_get(m,"neutral_expand_penalty"))>0,
        .neutral=neutral,.neutral_count=syllables(yyjson_obj_get(m,"neutral_tolerant_last"),neutral)};
    yyjson_val *tones=yyjson_obj_get(r,"tone_known"), *candidates=yyjson_obj_get(r,"candidates");
    bool known[ZC_SEQ_MAX]={0};
    size_t i,max;
    yyjson_val *item;
    assert(yyjson_arr_size(tones)<=ZC_SEQ_MAX && yyjson_arr_size(candidates)<=ZC_SEQ_CANDIDATES);
    yyjson_arr_foreach(tones,i,max,item) known[i]=yyjson_is_true(item);
    zc_seq_candidate rows[ZC_SEQ_CANDIDATES];
    zc_segment segments[ZC_SEQ_CANDIDATES][ZC_SEQ_MAX];
    yyjson_arr_foreach(candidates,i,max,item) {
        yyjson_val *segs=yyjson_obj_get(item,"segments"), *g;
        assert(yyjson_arr_size(segs)<=ZC_SEQ_MAX);
        rows[i]=(zc_seq_candidate){str(item,"text"),
            {segments[i],yyjson_arr_size(segs),yyjson_get_num(yyjson_obj_get(item,"log_score"))}};
        size_t j,limit;
        yyjson_arr_foreach(segs,j,limit,g) {
            const char *word=str(g,"Word");
            segments[i][j]=(zc_segment){.start=yyjson_get_uint(yyjson_obj_get(g,"Start")),
                .end=yyjson_get_uint(yyjson_obj_get(g,"End")),.partial=flag(g,"Partial"),
                .entry={.surface=word,.bytes=strlen(word),.correction=flag(g,"Correction")}};
        }
    }
    zc_seq_request q={.context=str(r,"context"),.reading=reading,
        .length=syllables(yyjson_obj_get(r,"reading"),reading),.tone_known=tones ? known : NULL,
        .tone_count=yyjson_arr_size(tones),.candidates=rows,.count=yyjson_arr_size(candidates),
        .allow_partial=flag(r,"allow_partial"),.text_only=!strcmp(str(r,"mode"),"text"),
        .digit_before=flag(r,"digit_before")};
    double values[ZC_SEQ_CANDIDATES]={0};
    if (zc_score_sequence(&p,&q,values)) {
        assert(fwrite(values,sizeof(double),q.count,stdout)==q.count);
        zc_decision d=zc_decide(rows,q.count,values,2,1,NULL);
        putchar((int)d.winner);
    } else {
        for (size_t i=0; i<q.count; ++i) assert(values[i]==0);
        fputs("fallback",stdout);
    }
    yyjson_doc_free(pm);
    yyjson_doc_free(rm);
}

static void decisions(void) {
    zc_seq_candidate rows[3]={0};
    double scores[]={-4,-3,-1};
    bool veto[]={true,false,true};
    zc_decision d=zc_decide(rows,3,scores,2,2,veto);
    assert(d.winner==0 && d.second==1 && d.gap==-2 && d.gain==0);
    d=zc_decide(rows,3,scores,2,1,veto);
    assert(d.winner==1 && d.second==0 && d.gap==2 && d.gain==2);
    scores[2]=NAN;
    d=zc_decide(rows,3,scores,2,1,NULL);
    assert(d.winner==0 && d.second==SIZE_MAX);
    assert(zc_decide(rows,3,NULL,2,0,NULL).winner==0);
    assert(!zc_score_sequence(NULL,NULL,NULL));
}

static int64_t fake_clock;
static int64_t clock_ms(void) { return fake_clock; }

static zc_worker_state await_state_change(zc_supervisor *s, zc_worker_state from) {
    for (int i=0; i<5000; ++i) {
        zc_worker_state state=zc_supervisor_state(s);
        if (state!=from) return state;
#ifdef _WIN32
        Sleep(1);
#else
        nanosleep(&(struct timespec){.tv_nsec=1000000},NULL);
#endif
    }
    assert(0);
    return ZC_LOADING;
}

static zc_worker_state await_start(zc_supervisor *s) {
    return await_state_change(s,ZC_LOADING);
}

static void remove_file(const char *name) {
#ifdef _WIN32
    wchar_t *path=zc_wide(name);
    assert(path && DeleteFileW(path));
    free(path);
#else
    assert(!unlink(name));
#endif
}

static void next_worker_succeeds(void) {
#ifdef _WIN32
    assert(SetEnvironmentVariableW(L"ZUIN_TEST_NATIVE_CHILD",L"success"));
#else
    assert(!setenv("ZUIN_TEST_NATIVE_CHILD","success",1));
#endif
}

static void supervisor_test(const zc_worker_config *cfg, const char *mode) {
    zc_supervisor *s=zc_supervisor_new(cfg,clock_ms);
    assert(s);
    float out[2*ZC_PUNCT_CLASSES];
    int64_t packed[]={4,1,2,1}, ids[]={8,9};
    if (!strcmp(mode,"slow_ready") || !strcmp(mode,"hold_ready")) {
        assert(zc_supervisor_state(s)==ZC_LOADING && !zc_supervisor_begin(s,100));
        if (!strcmp(mode,"slow_ready")) {
            zc_supervisor_free(s);
            return;
        }
        remove_file(cfg->model);
        assert(await_start(s)==ZC_READY);
    } else if (!strcmp(mode,"missing")) {
        assert(await_start(s)==ZC_RUNTIME_MISSING);
        assert(zc_supervisor_reason(s) && !strcmp(zc_supervisor_reason(s),"runtime_missing"));
#ifdef _WIN32
        wchar_t *path=zc_wide(cfg->exe);
        assert(path && CopyFileW(_wgetenv(L"ZC_TEST_PROGRAM"),path,TRUE));
        free(path);
#else
        assert(!symlink("worker",cfg->exe));
#endif
        fake_clock=599999;
        for (int i=0; i<3; ++i)
            assert(!zc_supervisor_begin(s,100) && zc_supervisor_state(s)==ZC_RUNTIME_MISSING);
        ++fake_clock;
        assert(!zc_supervisor_begin(s,100) && await_start(s)==ZC_READY);
    } else if (!strcmp(mode,"crash") || !strcmp(mode,"timeout") ||
               !strcmp(mode,"exit_ready") || !strcmp(mode,"bad_ready") || !strcmp(mode,"silent_exit")) {
        zc_worker_state state=await_start(s);
        if (!strcmp(mode,"bad_ready") || !strcmp(mode,"silent_exit")) {
            assert(state==ZC_FALLBACK && zc_supervisor_reason(s) && !strcmp(zc_supervisor_reason(s),"failed"));
        } else if (!strcmp(mode,"exit_ready")) {
            // 握手後自行退出，下一次評分前就要看得到。
            if (state==ZC_READY) state=await_state_change(s,ZC_READY);
            assert(state==ZC_FALLBACK);
        } else {
            assert(state==ZC_READY);
            bool timeout=!strcmp(mode,"timeout");
            int calls=timeout ? 8 : 1;
            for (int i=1; i<=calls; ++i) {
                zc_worker *w=zc_supervisor_begin(s,timeout ? 20 : 500);
                assert(w);
                if (cfg->punctuation) assert(!zc_worker_punct(w,ids,2,out));
                else assert(!zc_worker_score(w,packed,sizeof(packed),out,2));
                assert(zc_worker_timed_out(w)==timeout);
                assert(zc_worker_dead(w)==(i==calls));
            }
        }
        assert(zc_supervisor_state(s)==ZC_FALLBACK);
        next_worker_succeeds();
        fake_clock=2999;
        assert(!zc_supervisor_begin(s,500) && zc_supervisor_state(s)==ZC_FALLBACK);
        ++fake_clock;
        assert(zc_supervisor_state(s)==ZC_FALLBACK);
        assert(!zc_supervisor_begin(s,500) && await_start(s)==ZC_READY);
    } else {
        assert(await_start(s)==ZC_FALLBACK);
        for (int i=0; i<30; ++i) {
            fake_clock+=3000;
            assert(!zc_supervisor_begin(s,100) && await_start(s)==ZC_FALLBACK);
        }
        next_worker_succeeds();
        fake_clock=3602999;
        assert(!zc_supervisor_begin(s,100) && await_start(s)==ZC_FALLBACK);
        ++fake_clock;
        assert(!zc_supervisor_begin(s,100) && await_start(s)==ZC_READY);
    }
    assert(!zc_supervisor_reason(s));
    zc_worker *w=zc_supervisor_begin(s,500);
    assert(w);
    if (cfg->punctuation) {
        assert(zc_worker_punct(w,ids,2,out));
        assert(out[0]==1 && out[ZC_PUNCT_CLASSES+1]==0.9f);
    } else assert(zc_worker_score(w,packed,sizeof(packed),out,2)==2 && out[1]==20);
    zc_supervisor_free(s);
    if (!strcmp(mode,"missing")) remove_file(cfg->exe);
}

static void worker_test(zc_worker *w, const char *mode) {
    if (!strcmp(mode,"missing") || !strcmp(mode,"bad_ready") || !strcmp(mode,"silent_exit")) {
        assert(!w);
        return;
    }
    assert(w);
    float out[2];
    int64_t packed[]={4,1,2,1};
    if (!strcmp(mode,"slow_first") || !strcmp(mode,"slow_read") || !strcmp(mode,"split_reply")) {
        // 大於 socket 緩衝區的兩筆請求，驗證延遲回覆與跨次寫入。
        uint8_t *large=calloc(1,1<<20);
        assert(large);
        memcpy(large,packed,sizeof(packed));
        large[(1<<20)-1]=1;
        zc_worker_begin(w,25);
        assert(!zc_worker_score(w,large,1<<20,out,2) && !zc_worker_dead(w));
        large[(1<<20)-1]=2;
        zc_worker_begin(w,1000);
        assert(zc_worker_score(w,large,1<<20,out,2)==2 && out[1]==20);
        free(large);
    } else if (!strcmp(mode,"timeout")) {
        for (int i=1; i<=8; ++i) {
            zc_worker_begin(w,20);
            assert(!zc_worker_score(w,packed,sizeof(packed),out,2));
            assert(zc_worker_dead(w)==(i==8));
        }
    } else {
        zc_worker_begin(w,500);
        assert(!zc_worker_score(w,packed,sizeof(packed),out,2));
        assert(zc_worker_dead(w)==(strcmp(mode,"einput")!=0));
    }
}

// 真實套件對照不接受因為逾時而碰巧相同的原文。
static bool verified_punct(void *host,const int64_t *ids,size_t n,float *probs) {
    bool ok=zc_worker_punct(host,ids,n,probs);
    assert(ok);
    return ok;
}

int run_driver(int argc, char **argv) {
#ifdef _WIN32
    if (argc>1 && !strcmp(argv[1],"--model")) {
        const char *start=getenv("ZC_TEST_WORKER_START");
        if (start && !strcmp(start,"timeout")) Sleep(30000);
        return 1;
    }
#endif
    assert(argc>=2);
    if (!strcmp(argv[1],"package-punct")) {
        assert(argc>=5);
        zc_package *p=zc_package_open(argv[2],NULL);
        assert(p && zc_package_punct(p));
        zc_worker_config cfg=zc_package_worker(p,argv[3],test_threads());
        zc_worker *worker=zc_worker_open(&cfg);
        assert(worker);
        zc_punctuator punct=*zc_package_punct(p);
        punct.score=verified_punct;
        punct.host=worker;
        for (int i=4; i<argc; ++i) {
            zc_worker_begin(worker,500);
            char *out=zc_punctuate(&punct,argv[i]);
            puts(out ? out : argv[i]);
            free(out);
        }
        zc_worker_close(worker);
        zc_package_free(p);
        return 0;
    }
    if (!strcmp(argv[1],"package")) {
        assert(argc==3 || argc==4);
        zc_package *p=zc_package_open(argv[2],argc==4 ? argv[3] : NULL);
        if (!p) puts("fallback");
        else {
            zc_worker_config cfg=zc_package_worker(p,"0c-neural",2);
            assert(cfg.model && cfg.threads==2 && cfg.punctuation==(argc==3));
            if (cfg.punctuation) {
                const zc_punctuator *q=zc_package_punct(p);
                assert(q && q->vocab && !zc_package_select(p));
                printf("punct %u %u %.6g\n",q->window,q->stride,q->threshold);
            } else {
                const zc_rerank_options *o=zc_package_select(p);
                assert(o && o->model.vocab && !zc_package_punct(p));
                printf("select %.6g %.6g %d %zu\n",o->weight,o->margin,o->model.allow_partial,o->model.neutral_count);
            }
        }
        zc_package_free(p);
        return 0;
    }
    uint32_t size;
    assert(fread(&size,4,1,stdin)==1);
    char *json=malloc(size+1);
    assert(json && fread(json,1,size,stdin)==size);
    zc_vocab *v=zc_vocab_new(json,size);
    free(json);
    zc_seq_score seq=sequence_score;
    zc_punct_score punct=score;
    void *host=NULL;
    if (!strcmp(argv[1],"worker")) {
        assert(argc>=5);
        zc_worker_config cfg={.exe=argv[2],.model=argv[3],.threads=test_threads(),.punctuation=!strcmp(argv[4],"punct")};
        argv+=3;
        argc-=3;
        assert(fread(cfg.data_sha,1,32,stdin)==32 && fread(cfg.source_sha,1,32,stdin)==32);
        if (!strcmp(argv[1],"supervisor")) {
            cfg.punctuation=!strncmp(argv[2],"punct_",6);
            supervisor_test(&cfg,argv[2]+(cfg.punctuation ? 6 : 0));
            zc_vocab_free(v);
            return 0;
        }
        host=zc_worker_open(&cfg);
        seq=zc_worker_score;
        punct=verified_punct;
        zc_worker_begin(host,cfg.punctuation ? 500 : 100);
    }
    if (!strcmp(argv[1],"failure")) worker_test(host,argv[2]);
    else
    if (!strcmp(argv[1],"punct") || !strcmp(argv[1],"punct-bytes")) {
        assert(argc==6);
        char buf[4*ZC_PUNCT_MAX+1];
        const char *text=argv[5];
        if (!strcmp(argv[1],"punct-bytes")) {
            size_t len=strtoul(argv[5],NULL,10);
            assert(len<sizeof(buf) && fread(buf,1,len,stdin)==len);
            buf[len]=0;
            text=buf;
        }
        zc_punctuator p={v,atoi(argv[2]),atoi(argv[3]),strtod(argv[4],NULL),punct,host,NULL};
        char *out=zc_punctuate(&p,text);
        fputs(out ? out : text,stdout);
        free(out);
    } else if (!strcmp(argv[1],"seq")) {
        assert(argc==4);
        decisions();
        sequence(v,argv[2],argv[3],seq,host);
    } else assert(0);
    zc_worker_close(host);
    zc_vocab_free(v);
    assert(getchar()==EOF);
    return ferror(stdin) || ferror(stdout);
}
