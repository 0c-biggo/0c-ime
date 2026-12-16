// 個人化測試專用，僅由 decode.c 引入。
#include "adapt.h"

static size_t field64(const unsigned char *buf, size_t index);

// 同時比較一般解碼及單音節查字的個人分數、系統分數與先驗量。
static void personal_lone_terms(zc_personal *p, const zc_lm *lm, const char *word, const char *base) {
    zc_session *s=zc_session_new(p,lm,(zc_options){.toneless=true});
    assert(s && strlen(base)<sizeof(s->d->lone.text));
    zc_decoder *d=s->d;
    zc_entry e=text(word);
    uint32_t id=zc_lm_find(lm,word,e.bytes), bos=zc_lm_find(lm,"<s>",3);
    double uni=zc_prior(d,e,id), bi=zc_lm_bi(lm,bos,id);
    for (int lone=0; lone<=1; ++lone) {
        if (lone) {
            strcpy(d->lone.text,*base ? base : "ㄙㄚ");
            d->lone_bases=*base ? &d->lone : NULL;
        }
        double prior;
        double personal=zc_word_prob(d,zc_bos(),e,uni,bi,false,&prior);
        d->system_only=true;
        double system=zc_word_prob(d,zc_bos(),e,uni,bi,false,NULL);
        d->system_only=false;
        printf("%.17g\t%.17g\t%.17g%c",personal,system,prior,lone ? '\n' : '\t');
    }
    zc_session_free(s);
}

typedef struct {
    zc_vocab *vocab;
    size_t calls;
    float city;
    bool saw_city;
} personal_ranker;

static size_t personal_rank(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    personal_ranker *r=host;
    ++r->calls;
    size_t l=field64(packed,0), p=field64(packed,1), n=field64(packed,3);
    assert(rows==field64(packed,2) && bytes==8*(4+5*l+p+2*rows*n)+l*l);
    size_t at=4+5*l+p+rows*n;
    size_t yi=(size_t)zc_char_id(r->vocab,0x5b9c)-TARGET_OFFSET; // 宜
    size_t cheng=(size_t)zc_char_id(r->vocab,0x57ce)-TARGET_OFFSET; // 城
    size_t shi=(size_t)zc_char_id(r->vocab,0x5e02)-TARGET_OFFSET; // 市
    size_t xin=(size_t)zc_char_id(r->vocab,0x65b0)-TARGET_OFFSET; // 新
    size_t xiu=(size_t)zc_char_id(r->vocab,0x4fee)-TARGET_OFFSET; // 修
    for (size_t i=0; i<rows; ++i,at+=n) {
        scores[i]=0;
        for (size_t j=0; j<n; ++j) {
            size_t x=field64(packed,at+j);
            if (x==yi) scores[i]+=13;
            if (x==cheng && j+1<n && field64(packed,at+j+1)==shi) {
                size_t left=j ? field64(packed,at+j-1) : 0;
                r->saw_city=true;
                scores[i]+=r->city ? r->city : (left==xin || left==xiu ? 7 : 4);
            }
        }
        // 原 Go 測試只設 Weight=2。C 桌面沒有前文時，三音節內限為 0.5，
        // 其餘限為 1。調整測試評分器的輸出，讓融合後的分差與原案例相同。
        scores[i]*=n<=3 ? 4 : 2;
    }
    return rows;
}

// 用同一份個人模型重開輸入框，評分器偏好「宜」與「城市」。
static void personal_ranked_text(zc_personal *p, const zc_lm *lm, const char *keys, float city) {
    const char *json="{\"characters\":[\"陳\",\"怡\",\"宜\",\"君\",\"今\",\"天\",\"程\",\"式\",\"成\",\"是\",\"城\",\"市\","
                     "\"的\",\"這\",\"個\",\"新\",\"修\",\"改\",\"嗎\",\"碼\"],\"bases\":[\"ㄔㄣ\",\"ㄧ\",\"ㄐㄩㄣ\",\"ㄐㄧㄣ\",\"ㄊㄧㄢ\","
                     "\"ㄔㄥ\",\"ㄕ\",\"ㄉㄜ\",\"ㄓㄜ\",\"ㄍㄜ\",\"ㄒㄧㄣ\",\"ㄒㄧㄡ\",\"ㄍㄞ\",\"ㄇㄚ\"]}";
    personal_ranker r={.vocab=zc_vocab_new(json,strlen(json)),.city=city};
    assert(r.vocab);
    zc_rerank_options rank={.weight=2,.hint_gap=100,
        .model={.host=&r,.vocab=r.vocab,.unknown_tones=true,.score=personal_rank}};
    zc_session *s=zc_session_new(p,lm,(zc_options){.rerank=&rank});
    assert(s && *keys);
    zc_snapshot v;
    for (; *keys; ++keys) {
        char key[]={*keys,0};
        assert(zc_handle(s,(zc_request){.action=ZC_KEY,.key=key},&v));
    }
    printf("%s\t%s\t%zu\n",v.preedit,v.suggestion,city && !r.saw_city ? 0 : r.calls);
    zc_session_free(s);
    zc_vocab_free(r.vocab);
}

// 查詢指定詞的更正扣分，? 標出省調的位置。可在句首加一筆尚未送出的手選。
static void personal_choice(zc_personal *p, char *input) {
    char *typed=strchr(input,'\t');
    assert(typed);
    *typed++=0;
    zc_entry e;
    assert(zc_lex_entry(p->lex,strtoull(input,NULL,10),&e));
    char *local=strchr(typed,'\t');
    if (local) *local++=0;
    zc_syllable ys[8];
    zc_hypothesis items[8][ZC_MAX_READINGS];
    zc_reading_row rows[8];
    size_t n=0;
    for (char *s=strtok(typed," "); s; s=strtok(NULL," ")) {
        bool bare=*s=='?';
        if (bare) ++s;
        assert(n<8 && strlen(s)<sizeof(ys[n].text));
        strcpy(ys[n].text,s);
        size_t count=zc_expand(ZC_STANDARD,ys[n],bare,0,items[n]);
        assert(count);
        rows[n]=(zc_reading_row){.items=items[n],.count=count,.untoned=bare};
        ++n;
    }
    assert(n>=e.length);
    zc_decoder d={.personal=p,.lex=p->lex,.lattice=rows};
    zc_local_pick pick={.length=1};
    if (local) {
        assert(strlen(local)<sizeof(pick.word));
        strcpy(pick.word,local);
        zc_context_key(pick.key,ys,n,0,1);
        d.local=&pick;
        d.local_count=1;
    }
    row choices[8]={0};
    zc_choices(&d,ys,n,choices);
    double matched=0;
    const char *key=choices[0].picked.key;
    const blob *v=key ? get(p,CORRECTIONS,key) : NULL;
    if (v) {
        const correction *c=(const correction *)v->data;
        evidence u=decayed(c->usage,p->now);
        matched=u.recent+u.lasting;
    }
    printf("%.17g\t%.17g\n",zc_penalty(choices,0,e.length,e),matched);
}

// 直接查補全信心，不經過輸入框的提示門檻。
static void personal_completion(zc_personal *p, const zc_lm *lm, char *input) {
    char *reading=strchr(input,'\t');
    assert(reading);
    *reading++=0;
    zc_syllable ys[8];
    size_t n=parse_key(reading,ys,8);
    zc_decoder *d=zc_decoder_new(p->lex,lm);
    assert(n && d && zc_decoder_set_personal(d,p));
    zc_completion c;
    zc_entry left=text(input);
    assert(zc_complete_at(d,ys,n,*input ? 1 : 0,*input ? &left : NULL,NULL,&c));
    printf("%.*s\t%.17g\n",(int)c.entry.bytes,c.entry.surface,c.confidence);
    zc_decoder_free(d);
}

// 前文混合前後，各自查完整詞及指定讀音的機率。補全另外查系統先驗和使用證據。
static void personal_document(zc_personal *p, const zc_lm *lm, char *input) {
    char *left=strchr(input,'\t');
    assert(left);
    *left++=0;
    zc_entry e;
    assert(zc_lex_entry(p->lex,strtoull(input,NULL,10),&e));
    zc_adjust(p,&e);
    zc_decoder d={.personal=p,.lm=lm,.lex=p->lex,.document=text(left),
                  .document_id=zc_lm_find(lm,left,strlen(left))};
    uint32_t bos=zc_lm_find(lm,"<s>",3),word=zc_lm_find(lm,e.surface,e.bytes);
    double u=zc_prior(&d,e,word);
    for (int i=0; i<4; ++i) {
        zc_entry l=i%2 ? d.document : zc_bos();
        double b=zc_lm_bi(lm,i%2 ? d.document_id : bos,word);
        d.document_weight=i>=2 ? .1 : 0;
        double prior,full=zc_word_prob(&d,l,e,u,b,false,&prior);
        double arc=zc_word_prob(&d,l,e,u,b,true,NULL);
        double sys,usage;
        if (i==2) zc_context_completion(&d,e,word,u,&sys,&usage);
        else {
            sys=zc_model_prob(p,u,b);
            usage=zc_evidence(p,l,e);
        }
        printf("%.17g\t%.17g\t%.17g\t%.17g\t%.17g%c",full,arc,prior,sys,usage,i==3 ? '\n' : '\t');
    }
}

// 暫時關閉習慣分數，從同一路徑的分差量出實際的加分，不在測試重寫前綴規則。
static void personal_habit_gap(zc_personal *p, const zc_lm *lm, const char *input) {
    zc_syllable ys[8];
    size_t n=parse_key(input,ys,8);
    zc_hypothesis exact[8];
    zc_reading_row rows[8];
    for (size_t i=0; i<n; ++i) {
        exact[i]=(zc_hypothesis){.reading=ys[i]};
        rows[i]=(zc_reading_row){.items=exact+i,.count=1};
    }
    zc_decoder *d=zc_decoder_new(p->lex,lm);
    assert(n && d && zc_decoder_set_personal(d,p));
    zc_ranked ranked[8];
    size_t count;
    assert(zc_nbest_lattice(d,rows,n,NULL,8,0,false,8,ranked,&count)==ZC_DECODE_OK && count);
    zc_ranked top=ranked[0];
    double gap=NAN,lift=NAN;
    for (size_t i=1; i<count; ++i) {
        if (strstr(ranked[i].text,"城市")) {
            gap=top.score-ranked[i].score;
            break;
        }
    }
    double limit=p->habit_lift;
    assert(zc_personal_set_habit_lift(p,0));
    assert(zc_nbest_lattice(d,rows,n,NULL,8,0,false,8,ranked,&count)==ZC_DECODE_OK);
    for (size_t i=0; i<count; ++i) {
        if (strcmp(ranked[i].text,top.text) || top.count!=ranked[i].count) continue;
        bool same=true;
        for (size_t j=0; j<top.count; ++j) {
            if (top.segments[j].end!=ranked[i].segments[j].end) same=false;
        }
        if (same) lift=top.score-ranked[i].score;
    }
    assert(zc_personal_set_habit_lift(p,limit));
    printf("%.17g\t%.17g\t%s\n",lift,gap,top.text);
    zc_decoder_free(d);
}

// 先依真實按鍵手選詞，再確認長詞把這次選取整段包住，才檢查提交的學習結果。
static void personal_enclosed(zc_personal *p, const zc_lm *lm, char *input) {
    char *word=strchr(input,'\t');
    assert(word);
    *word++=0;
    zc_session *s=zc_session_new(p,lm,(zc_options){.fuzzy_select=ZC_Z_ZH});
    assert(s);
    zc_snapshot v;
    for (; *input; ++input) {
        char key[]={*input,0};
        assert(zc_handle(s,(zc_request){.action=ZC_KEY,.key=key},&v));
    }
    assert(zc_handle(s,(zc_request){.action=ZC_MOVE,.index=1},&v));
    // 指定兩音節候選，避免依目前的「資」單字自動決定詞長。
    assert(zc_handle(s,(zc_request){.action=ZC_CANDIDATES,.index=2},&v));
    for (size_t i=0; i<v.count; ++i) {
        if (strcmp(v.items[i],word)) continue;
        size_t id=v.ids[i];
        assert(zc_handle(s,(zc_request){.action=ZC_SELECT,.index=id},&v));
        assert(zc_handle(s,(zc_request){.action=ZC_KEY,.key="End"},&v));
        bool enclosed=s->count==1 && s->path[0].start==0 && s->path[0].end==3 &&
                      s->cells[1].span==2;
        bool cross_reading=s->cells[1].near_lock;
        assert(zc_handle(s,(zc_request){.action=ZC_COMMIT},&v));
        printf("%d\t%d\t%s\n",enclosed,cross_reading,v.commit);
        zc_session_free(s);
        return;
    }
    puts("missing");
    zc_session_free(s);
}

// 數字後方的量詞用九個數詞的平均；單打省調音節時，詞頻取代句首詞對。
// 兩條路徑都要區分查整詞及查特定讀音，並保留同一份先驗。
static void personal_wrappers(zc_personal *p, const zc_lm *lm, size_t index) {
    zc_entry e;
    assert(zc_lex_entry(p->lex,index,&e));
    zc_decoder d={.personal=p,.lm=lm,.lex=p->lex};
    uint32_t id=zc_lm_find(lm,e.surface,e.bytes);
    double uni=zc_prior(&d,e,id);
    for (int mode=0; mode<2; ++mode) {
        d.after_number=mode==0;
        if (mode) strcpy(d.lone.text,"ㄨ");
        double prior,reading_prior;
        double full=zc_word_prob(&d,zc_bos(),e,uni,.9,false,&prior);
        double arc=zc_word_prob(&d,zc_bos(),e,uni,.9,true,&reading_prior);
        printf("%.17g\t%.17g\t%.17g\t%.17g%c",full,arc,prior,reading_prior,mode ? '\n' : '\t');
    }
}

static void personal_document_weights(zc_personal *p, const zc_lm *lm, const char *word) {
    zc_session *s=zc_session_new(p,lm,(zc_options){0});
    assert(s && strlen(word)<sizeof(s->confirmed.word));
    strcpy(s->confirmed.word,word);
    const double weights[]={0,-1,2,NAN,INFINITY,1};
    for (size_t i=0; i<sizeof(weights)/sizeof(*weights); ++i) {
        zc_set_document_weight(s,.1);
        zc_document_scoring(s,0);
        assert(s->d->document_weight==.1);
        zc_set_document_weight(s,weights[i]);
        zc_document_scoring(s,0);
        printf("%.17g\t",s->d->document_weight);
    }
    zc_document_scoring(s,1);
    printf("%.17g\n",s->d->document_weight);
    zc_session_free(s);
}

static void personal_probe(zc_personal *p, const zc_lm *lm, const char *op, char *input) {
    if (!strcmp(op,"document_weights")) {
        personal_document_weights(p,lm,input);
    } else if (!strcmp(op,"enclosed")) {
        personal_enclosed(p,lm,input);
    } else if (!strcmp(op,"wrappers")) {
        personal_wrappers(p,lm,strtoull(input,NULL,10));
    } else if (!strcmp(op,"completion")) {
        personal_completion(p,lm,input);
    } else if (!strcmp(op,"document")) {
        personal_document(p,lm,input);
    } else if (!strcmp(op,"choice")) {
        personal_choice(p,input);
    } else if (!strcmp(op,"rank")) {
        personal_ranked_text(p,lm,input,0);
    } else if (!strcmp(op,"city")) {
        char *keys=strchr(input,'\t');
        assert(keys);
        *keys++=0;
        personal_ranked_text(p,lm,keys,strtof(input,NULL));
    } else if (!strcmp(op,"habit_gap")) {
        personal_habit_gap(p,lm,input);
    } else if (!strcmp(op,"lone")) {
        char *base=strchr(input,'\t');
        assert(base);
        *base++=0;
        personal_lone_terms(p,lm,input,base);
    } else {
        assert(!strcmp(op,"repeat"));
        size_t index,n;
        assert(sscanf(input,"%zu,%zu",&index,&n)==2);
        zc_observation obs={index,ZC_PASSIVE};
        for (size_t i=0; i<n; ++i) assert(zc_personal_learn(p,&obs,1));
        puts("0");
    }
}
