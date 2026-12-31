#include "mixed.h"
#include "search.h"
#include <math.h>

typedef enum { UNKNOWN, TOKEN, KEYS } token_kind;
static token_kind token(const char *raw) {
    static const struct { const char *word; token_kind kind; } tokens[] = {
#include "alnum.inc"
    };
    if (!strpbrk(raw,"0123456789")) return UNKNOWN;
    for (size_t i=0; i<sizeof(tokens)/sizeof(*tokens); ++i) {
        const char *a=raw, *b=tokens[i].word;
        while (*a && (*a|32)==*b) { ++a; ++b; }
        if (!*a && !*b) return tokens[i].kind;
    }
    return UNKNOWN;
}

bool mixed_token(const char *raw) { return token(raw)!=UNKNOWN; }

// alnum.tsv 照字面的英數詞（x264、win10），不是照順序打就是注音的 keys 類（mp3）。
bool mixed_literal_token(const char *raw) { return token(raw)==TOKEN; }

static bool digit(char c) { return c>='0' && c<='9'; }

// 聲調鍵看的是注音字符，不是鍵位表：哪個數字鍵帶聲調由排列的符號決定（#158）。
bool mixed_tone_digit(zc_layout layout, char key) {
    return digit(key) && zc_class_of(zc_fixed_symbol(layout,key))==ZC_TONE;
}
static bool neutral_key(zc_layout layout, char key) {
    return zc_fixed_symbol(layout,key)==U'˙';
}
static bool letter(char c) { return (c|32)>='a' && (c|32)<='z'; }
static bool letters(const char *s) {
    for (; *s; ++s) if (letter(*s)) return true;
    return false;
}

// 一個音節各類按鍵最多一次，允許快打時介音和韻母順序相反。
static bool compose(zc_layout layout, const char *raw, zc_composer *c, bool *ordered) {
    if (!*raw || strlen(raw)>3) return false;
    unsigned seen=0;
    zc_class last=ZC_NONE;
    for (; *raw; ++raw) {
        zc_step step=zc_press(c,layout,*raw);
        zc_class cl=zc_class_of(step.symbol);
        if (step.status!=ZC_PENDING || (seen & (1u<<cl))) return false;
        if (ordered && cl<=last) *ordered=false;
        seen |= 1u<<cl;
        last=cl;
    }
    return true;
}

zc_syllable mixed_spelling(zc_layout layout, const char *raw, char tone) {
    zc_composer c={0};
    if (!compose(layout,raw,&c,NULL)) return (zc_syllable){0};
    return tone ? zc_press(&c,layout,tone).done : zc_pending(&c);
}

static bool ordered(zc_layout layout, const char *raw) {
    zc_composer c={0};
    bool ok=true;
    return compose(layout,raw,&c,&ok) && ok;
}

bool mixed_keys_second(zc_layout layout, const char *keys, bool single) {
    size_t n=strlen(keys);
    if (n<2) return false;
    if (n>4) return true; // 重按改錯，仍讓使用者選回完整按鍵
    // 手選一聲可能沒有按空白，這時末鍵仍是注音的一部分。
    if (keys[n-1]!=' ' && !mixed_tone_digit(layout,keys[n-1])) return !ordered(layout,keys);
    char base[5];
    memcpy(base,keys,n);
    base[n-1]=0;
    if (!ordered(layout,base)) return true;
    if (!single) return false;
    if (keys[n-1]!=' ') return token(keys)==KEYS || strspn(keys,"0123456789")==n;
    return strspn(base,"0123456789")==n-1 ||
           (!base[1] && !letter(*base) && !digit(*base)); // 單一標點注音鍵＋空白（. 歐、倚天 . 吃、; 資）
}

static bool reachable_from(mixed_context ctx, zc_syllable y, size_t minimum) {
    if (!*y.text) return false;
    zc_syllable saved=ctx.left[ctx.n];
    ctx.left[ctx.n]=y;
    bool found=false;
    for (size_t len=minimum; len<=ctx.n+1 && len<=zc_limit(ctx.d); ++len) {
        zc_syllable *start=ctx.left+ctx.n+1-len;
        zc_range r=zc_system_find(ctx.d->lex,start,len,true);
        if (r.begin!=r.end) { found=true; break; }
        matches it=zc_matches(ctx.d,start,len);
        zc_entry e;
        if (zc_next_phrase(ctx.d,&it,true,&e)) { found=true; break; }
    }
    ctx.left[ctx.n]=saved;
    return found;
}

static bool reachable(mixed_context ctx, zc_syllable y) {
    return reachable_from(ctx,y,1);
}

bool zc_reachable_reading(mixed_context ctx, zc_syllable *out) {
    if (reachable(ctx,*out)) return true;
    zc_syllable first=*out;
    char *tone=strstr(first.text,"˙");
    if (!tone) return false;
    *tone=0;
    if (!reachable(ctx,first)) return false;
    *out=first;
    return true;
}

static bool reading(mixed_context ctx, const char *raw, char tone, zc_syllable *out) {
    *out=mixed_spelling(ctx.layout,raw,tone);
    return zc_reachable_reading(ctx,out);
}

static bool word(mixed_context ctx, const char *s) {
    return *s && (s[1] || (*s|32)=='a' || (*s|32)=='i') && zc_english_has(ctx.english,s);
}

static zc_class slot(zc_layout layout, char key) {
    return zc_class_of(zc_fixed_symbol(layout,key));
}

static bool number_like(const char *raw, bool prev) {
    for (; *raw; ++raw) {
        if (digit(*raw)) prev=true;
        else {
            if (!prev || !strchr(".,:/-",*raw) ||
                (raw[1] ? !digit(raw[1]) : !strchr(".,",*raw))) return false;
            prev=false;
        }
    }
    return true;
}

// 整段試讀的最佳斷詞必須把修正音節和前文組成一個完整詞。
static bool completes_word(mixed_context ctx, zc_syllable y) {
    if (!ctx.n) return false;
    zc_syllable saved=ctx.left[ctx.n];
    ctx.left[ctx.n]=y;
    zc_path path;
    ctx.d->probe=true;
    zc_decode_status status=zc_decode_exact(ctx.d,ctx.left,ctx.n+1,NULL,ctx.d->tuning.beam,&path);
    ctx.d->probe=false;
    ctx.left[ctx.n]=saved;
    return status==ZC_DECODE_OK && path.count && path.segments[path.count-1].start<ctx.n;
}

static bool ambiguous_retype(zc_layout layout, const char *body, size_t alpha, char tone) {
    if (!alpha) return false;
    const char *suffix=body+alpha;
    if (!*suffix) return tone==' ' || (alpha==3 && slot(layout,*body)!=ZC_MEDIAL);
    // 結尾是韻母標點鍵（標準排列的 / , ; . -、倚天的 - =）：分不出是標點還是注音。
    if (slot(layout,*suffix)==ZC_FINAL && !letter(*suffix) && !digit(*suffix)) {
        if (!suffix[1] && (*suffix=='/' || *suffix=='=' || (*suffix=='.' && alpha==2))) return true;
        if (tone==' ' && !suffix[1] && *suffix!='-') return true;
        // 句點之後改按其他韻母（ru.,6）仍可改錯。
        if (*suffix=='.' && digit(suffix[1])) return true;
        if (*suffix=='-') ++suffix;
        else return false;
    }
    return *suffix && number_like(suffix,false);
}

bool mixed_retyped_reading(mixed_context ctx, const char *keys, mixed_retype mode, zc_syllable *out) {
    size_t n=strlen(keys);
    if (n<3 || n>=MIXED_KEY_CAP) return false;
    char tone=' ';
    if (mixed_tone_digit(ctx.layout,keys[n-1])) tone=keys[--n];
    if (n<3 || n>MIXED_KEY_CAP-2) return false;
    char body[MIXED_KEY_CAP];
    memcpy(body,keys,n);
    body[n]=0;

    bool automatic=mode!=RETYPE_MANUAL;
    bool ambiguous=false;
    if (automatic) {
        if (!letters(body)) return false;
        size_t alpha=strspn(body,"abcdefghijklmnopqrstuvwxyz");
        ambiguous=ambiguous_retype(ctx.layout,body,alpha,tone);
        // 原本按英數保留的型號、路徑和縮寫標點，不因前面有中文就重解。
        // 已切出注音時才容許末鍵為數字或標點，另須通過下方的組詞檢查。
        if (ambiguous && !ctx.n) return false;
        if (ambiguous && alpha<n && (mode!=RETYPE_SPLIT || alpha<3)) return false;
    }

    char corrected[4]={0};
    size_t count=0, first=0;
    zc_class last=ZC_NONE;
    bool changed=false;
    for (size_t i=0; i<n; ++i) {
        zc_class cl=slot(ctx.layout,body[i]);
        if (cl<ZC_INITIAL || cl>ZC_FINAL || cl<last) return false;
        if (cl==last) {
            // 每類只換一次。第一次改錯須是鄰鍵，才自動套用到整個音節。
            if (changed || body[i]==body[i-1]) return false;
            if (!first) {
                if (automatic && !zc_key_adjacent(body[i-1],body[i])) return false;
                first=i;
            }
            changed=true;
        } else {
            ++count;
            changed=false;
        }
        corrected[count-1]=body[i];
        last=cl;
    }
    if (!first || count<2 || mixed_token(keys) || mixed_token(body)) return false;
    // 短按鍵要有介音才加強改錯，避免把 sdk、cio 當作聲母加韻母。
    if (ambiguous && count<3 && last!=ZC_MEDIAL && slot(ctx.layout,*body)!=ZC_MEDIAL) return false;
    zc_english_info e;
    if (tone!=' ' && zc_english_lookup(ctx.english.personal,keys,&e) && e.known && !strcmp(e.text,keys))
        return false;

    // 保留已知英文與英文前綴。自動改錯前，至少曾顯示過注音。
    bool phonetic=false;
    for (size_t i=n; i; --i) {
        body[i]=0;
        if (word(ctx,body)) return false;
        if (automatic && i<=first && !phonetic) {
            zc_syllable shown;
            phonetic=mixed_show_phonetic(ctx,body,AUTO,&shown);
        }
    }
    if ((automatic && !phonetic) || !reading(ctx,corrected,tone,out)) return false;
    // 已有英文接注音的斷詞時，單字常見不足以推翻分界。
    if (mode==RETYPE_SPLIT) return count==3 && completes_word(ctx,*out);
    // 只出現在詞頭的讀音（如 dfu7 的 ㄑㄧ˙）會留下原樣注音，無法還原型號。
    if (ambiguous) {
        matches it=zc_matches(ctx.d,out,1);
        zc_entry e;
        if (!zc_next(ctx.d,&it,&e)) return completes_word(ctx,*out);
    }
    // 空白也可能是英文分隔符。短音節的一聲必須能與前文組詞。
    return !ambiguous || count==3 || tone!=' ' || reachable_from(ctx,*out,2);
}

static bool swapped(mixed_context ctx, const char *raw) {
    size_t n=strlen(raw);
    if (n!=2 && n!=3) return false;
    zc_class a=slot(ctx.layout,raw[0]), b=slot(ctx.layout,raw[1]), c=slot(ctx.layout,raw[2]);
    if (a==ZC_MEDIAL && b==ZC_INITIAL && c==ZC_FINAL) return true;
    if (ctx.digit_before && digit(raw[0])) return false;
    return (n==2 && a==ZC_FINAL && b==ZC_MEDIAL) ||
           (a==ZC_INITIAL && b==ZC_FINAL && c==ZC_MEDIAL);
}

static bool reversed(mixed_context ctx, const char *raw) {
    zc_composer c={0};
    return letters(raw) && strpbrk(raw,"0123456789") && compose(ctx.layout,raw,&c,NULL) &&
           !ordered(ctx.layout,raw) && !swapped(ctx,raw);
}

bool mixed_show_phonetic(mixed_context ctx, const char *raw, mixed_choice choice, zc_syllable *out) {
    *out=mixed_spelling(ctx.layout,raw,0);
    if (!*out->text || choice==AS_TYPED) return false;
    if (choice==PHONETIC) return true;
    if (!letters(raw) || reversed(ctx,raw)) return false;
    size_t n=strlen(raw);
    if (ctx.digit_before && n==1) return false;
    if (ctx.digit_before || strpbrk(raw,"0123456789")) {
        bool can_read=false;
        for (const char *tone=" 0123456789"; *tone && !can_read; ++tone)
            if (*tone==' ' || mixed_tone_digit(ctx.layout,*tone))
                can_read=reachable(ctx,mixed_spelling(ctx.layout,raw,*tone));
        if (!can_read) return false;
    }
    zc_english_candidate candidate;
    bool prior=n==1 ? word(ctx,raw) : zc_english_prefix(ctx.english,raw,1,&candidate)>0;
    return !prior || ((n>1 || (*raw|32)!='a') && reachable(ctx,mixed_spelling(ctx.layout,raw,' ')));
}

static double probe(mixed_context ctx, const zc_syllable *ys, size_t n, bool num, bool system) {
    zc_path path;
    ctx.d->probe=true;
    ctx.d->after_number=num;
    ctx.d->system_only=system;
    zc_decode_status status=zc_decode_prefix(ctx.d,ys,n,NULL,0,&path);
    ctx.d->probe=ctx.d->after_number=ctx.d->system_only=false;
    return status==ZC_DECODE_OK ? path.score : -INFINITY;
}

static double score(mixed_context ctx, zc_syllable y) {
    return *y.text ? exp(probe(ctx,&y,1,false,false)) : 0;
}

// 近期學到的大量其他詞會降低罕用字的個人機率，同時核對系統機率再判斷。
static bool common(mixed_context ctx, zc_syllable y, double floor) {
    return score(ctx,y)>=floor || exp(probe(ctx,&y,1,false,true))>=floor;
}

static bool rare(mixed_context ctx, zc_syllable y) {
    return !reachable_from(ctx,y,2) && !common(ctx,y,1.5e-6);
}

static bool upper(char c) { return c>='A' && c<='Z'; }

static bool literal_prefix(mixed_context ctx, char *prefix, const char *rest, char tone) {
    size_t n=strlen(prefix), end=n, caps=0;
    while (end && !letter(prefix[end-1])) --end;
    while (caps<end && upper(prefix[caps])) ++caps;
    if (caps>=2 && caps+1==end && prefix[caps]!='s') return false;
    if (end==n) return word(ctx,prefix);
    if (tone==' ' || !letters(rest)) return false;
    if (!end || (token(prefix)==TOKEN && mixed_tone_digit(ctx.layout,prefix[n-1]))) return true;
    zc_english_info e;
    if (zc_english_lookup(ctx.english.personal,prefix,&e) && e.known && !strcmp(e.text,prefix)) return true;
    char saved=prefix[end];
    prefix[end]=0;
    bool known=word(ctx,prefix);
    prefix[end]=saved;
    return known;
}

// 仍顯示英數時，↓ 另列結尾按鍵可組成的中文字。
bool mixed_tone_candidate(mixed_context ctx, const char *raw, size_t *split, zc_syllable *out) {
    size_t n=strlen(raw);
    if (n<2 || n>64 || !mixed_tone_digit(ctx.layout,raw[n-1])) return false;
    char tone=raw[--n], body[65], prefix[65];
    memcpy(body,raw,n);
    body[n]=0;
    for (size_t i=n>3 ? n-3 : 0; i<n; ++i) {
        memcpy(prefix,body,i);
        prefix[i]=0;
        bool known=!i || literal_prefix(ctx,prefix,body+i,tone);
        if (!known) {
            size_t j=0;
            while (j<i && letter(prefix[j])) ++j;
            if (j<i || n-i<2 || !ordered(ctx.layout,body+i)) continue;
        }
        if (!reading(ctx,body+i,tone,out) || (!known && score(ctx,*out)<1e-4)) continue;
        matches it=zc_matches(ctx.d,out,1);
        zc_entry e;
        if (zc_next(ctx.d,&it,&e)) { *split=i; return true; }
    }
    return false;
}

typedef struct {
    size_t at;
    double score;
    zc_syllable y;
} cut;

static void try_cut(mixed_context ctx, const char *raw, size_t at, char tone, double floor, cut *best) {
    zc_syllable y;
    if (!ordered(ctx.layout,raw+at) || !reading(ctx,raw+at,tone,&y)) return;
    if (neutral_key(ctx.layout,tone) && !strstr(y.text,"˙")) return;
    double prob=score(ctx,y);
    if (prob>=floor && prob>=0.5*best->score) *best=(cut){at,prob,y};
}

// 大寫縮寫、型號和一般英文詞的分界證據不同。未知小寫詞尾的數字優先當帳號。
static cut token_boundary(mixed_context ctx, const char *raw, char tone) {
    size_t n=strlen(raw), alpha=0, last_upper=0, caps=0, alnum=0, prev_tone=0;
    cut best={0};
    bool space=tone==' ';
    while (letter(raw[alpha])) ++alpha;
    while (upper(raw[caps])) ++caps;
    while (letter(raw[alnum]) || digit(raw[alnum])) ++alnum;
    for (size_t i=0; i<n; ++i) {
        if (upper(raw[i])) last_upper=i+1;
        if (mixed_tone_digit(ctx.layout,raw[i])) prev_tone=i+1;
    }
    // 前一段打錯，從最近一次聲調鍵之後恢復中文。
    char pair[3]={raw[0],raw[1],0};
    if (prev_tone>=2 && prev_tone<n && (!digit(raw[prev_tone-2]) ||
        (prev_tone==3 && reversed(ctx,pair))) &&
        strspn(raw,"abcdefghijklmnopqrstuvwxyz0123456789,./;-'=")>=prev_tone &&
        (alpha || strcspn(raw,"abcdefghijklmnopqrstuvwxyz")<prev_tone) &&
        (!digit(raw[n-1]) || letters(raw+prev_tone)) && (!space || n-prev_tone>=2 || slot(ctx.layout,raw[prev_tone])==ZC_INITIAL)) {
        try_cut(ctx,raw,prev_tone,tone,1.5e-6,&best);
        if (best.at) return best;
    }
    char prefix[66];
    strcpy(prefix,raw);
    if (!space) { prefix[n]=tone; prefix[n+1]=0; }
    if (token(raw)==UNKNOWN && token(prefix)==UNKNOWN && !letter(raw[n-1])) {
        for (size_t i=n-1; i>=2 && n-i<=3; --i) {
            prefix[i]=0;
            if (token(prefix)==UNKNOWN) continue;
            if (letters(raw+i) || (space && n-i<2)) break;
            zc_syllable y;
            if (ordered(ctx.layout,raw+i-1) && reading(ctx,raw+i-1,tone,&y) && score(ctx,y)>=1e-4) break;
            if (ordered(ctx.layout,raw+i) && reading(ctx,raw+i,tone,&y) && score(ctx,y)>=1e-4) return (cut){.at=i,.y=y};
            break;
        }
    }
    size_t end=alpha+strspn(raw+alpha,"0123456789");
    if (alpha && end>alpha && end<n && strpbrk(raw+end,"abcdefghijklmnopqrstuvwxyz")) {
        zc_syllable y;
        if (!ordered(ctx.layout,raw+alpha) || !reading(ctx,raw+alpha,tone,&y)) {
            for (size_t i=alpha+1; i<=end && (!space || n-i>=2); ++i) {
                try_cut(ctx,raw,i,tone,space ? 1e-4 : 1.5e-6,&best);
                if (best.at) return best;
            }
        }
    }
    if (!last_upper || (last_upper==1 && !digit(raw[1]))) {
        if (!space && n>=4 && alpha>=2 && digit(raw[n-1])) try_cut(ctx,raw,2,tone,1e-4,&best);
    } else if (last_upper<=alnum) {
        if (space) {
            if (caps==last_upper && caps>=2 && n-caps>=2 &&
                (letters(raw+caps) || !number_like(raw+caps,false) || raw[n-1]=='.'))
                try_cut(ctx,raw,caps,tone,1.5e-6,&best);
        } else {
            for (size_t i=n-2; i>=2 && i>=last_upper && n-i<=3; --i)
                if (i<=alpha) try_cut(ctx,raw,i,tone,1.5e-6,&best);
            if (best.at) return best;
            end=last_upper+strspn(raw+last_upper,"0123456789");
            size_t stop=end;
            while (letter(raw[stop])) ++stop;
            for (size_t i=n-2; i>=end && n-i<=3; --i)
                if (i<stop) try_cut(ctx,raw,i,tone,1.5e-6,&best);
            if (!best.at && caps>=2 && caps+1==n && letter(raw[caps]))
                try_cut(ctx,raw,caps,tone,1.5e-6,&best);
        }
    }
    if (best.at || space) return best;
    if (!digit(raw[n-1])) {
        for (size_t i=n-2; i>=2 && n-i<=3; --i)
            if (i<=alpha) try_cut(ctx,raw,i,tone,1e-4,&best);
    }
    if (!best.at && n>=3 && caps==1) {
        if (alpha>=2) try_cut(ctx,raw,1,tone,1.5e-6,&best);
        // 單一大寫字母後也可能從數字鍵開始打注音（L2k7 → L的）。
        // 後段還要有小寫字母且能組成常用字，保留 F104、C2d4 等型號。
        else if (digit(raw[1]) && strpbrk(raw+2,"abcdefghijklmnopqrstuvwxyz"))
            try_cut(ctx,raw,1,tone,1e-4,&best);
    }
    return best;
}

// 分界最多回看三鍵。先試已知詞，複數 s 和下一音節的 ㄋ 需比較兩種切法。
static bool boundary(mixed_context ctx, const char *raw, char tone, size_t *split, zc_syllable *out) {
    size_t n=strlen(raw);
    if (n<2) return false;
    char prefix[65];
    strcpy(prefix,raw);
    if (tone==' ') {
        size_t i=n;
        while (i && !letter(raw[i-1]) && !digit(raw[i-1])) --i;
        prefix[i]=0;
        if (i<n && word(ctx,prefix)) return false;
        if (n>=3 && upper(*raw) && strspn(raw+1,"0123456789")==n-1) return false;
        strcpy(prefix,raw);
    }
    size_t alpha=0;
    while (letter(raw[alpha])) ++alpha;
    size_t end=alpha+strspn(raw+alpha,"0123456789");
    cut best={0};
    for (size_t i=n-1; i && n-i<=3; --i) {
        prefix[i]=0;
        if (!ordered(ctx.layout,raw+i) || !literal_prefix(ctx,prefix,raw+i,tone)) continue;
        zc_syllable y;
        if (!reading(ctx,raw+i,tone,&y)) continue;
        if (tone!=' ' && !letters(raw+i) && rare(ctx,y)) continue;
        double prob=score(ctx,y);
        double ratio=best.at==i+1 && raw[i]=='s' && word(ctx,prefix) ? 0.25 : 10;
        double need=alpha && i>=alpha && best.at<=end ? 1.5e-6 : ratio*best.score;
        if (!best.at || (prob>0 && prob>=need)) best=(cut){i,prob,y};
    }
    if (!best.at) best=token_boundary(ctx,raw,tone);
    if (!best.at) return false;
    *split=best.at;
    *out=best.y;
    return true;
}

// 數字鍵可能是晚到的聲母，也可能是量詞前的數字。比較接前文與接數詞的機率。
static bool late_initial(mixed_context ctx, const char *raw, char tone, zc_syllable alone) {
    zc_syllable y;
    if (!ctx.n || strlen(raw)!=2 || !digit(*raw) || !letter(raw[1]) || slot(ctx.layout,raw[1])!=ZC_INITIAL ||
        !reading(ctx,raw,tone,&y) || (neutral_key(ctx.layout,tone) && !strstr(y.text,"˙"))) return false;
    double base=probe(ctx,ctx.left,ctx.n,false,false);
    zc_syllable saved=ctx.left[ctx.n];
    ctx.left[ctx.n]=y;
    double follow=probe(ctx,ctx.left,ctx.n+1,false,false)-base;
    ctx.left[ctx.n]=saved;
    return exp(probe(ctx,&alone,1,true,false)) < 3*exp(follow);
}

// 待定的一個標點鍵加這一鍵數字，照聲母、介音、韻母的順序組得成詞庫裡的音節（倚天 ,8 ㄓㄢ、.8 ㄔㄢ）：
// 是下一個音節的開頭，不是千分位。標準排列的標點鍵都是韻母，後面接數字組不成音節，照舊回頭改數字。
bool mixed_punct_syllable_start(mixed_context ctx, const char *raw, char k) {
    char joined[3]={*raw,k,0};
    if (raw[1] || !ordered(ctx.layout,joined)) return false;
    for (const char *tone=" 0123456789"; *tone; ++tone) {
        if (*tone!=' ' && !mixed_tone_digit(ctx.layout,*tone)) continue;
        zc_syllable y;
        if (reading(ctx,joined,*tone,&y)) return true;
    }
    return false;
}

mixed_tone_result mixed_tone(mixed_context ctx, const char *raw, char tone, mixed_choice choice,
                             size_t *split, zc_syllable *out, bool *literal) {
    *split=0;
    *literal=false;
    if (choice==AS_TYPED || !*raw) return MIXED_KEEP;
    size_t n=strlen(raw);
    bool digits=strspn(raw,"0123456789")==n, alpha=letters(raw);
    bool english_number=false;
    if (choice==AUTO) {
        char full[66];
        memcpy(full,raw,n);
        full[n]=tone==' ' ? 0 : tone;
        full[n+1]=0;
        zc_english_info e;
        if (token(full)==TOKEN || (tone!=' ' && zc_english_lookup(ctx.english.personal,full,&e) &&
            e.known && !strcmp(e.text,full))) return MIXED_KEEP;
        if (tone==' ') {
            if (!alpha) {
                for (size_t i=1; i<n && !digit(raw[i-1]); ++i) {
                    const char *rest=raw+i;
                    if (!strpbrk(rest,"0123456789") || (number_like(rest,false) && raw[n-1]!='.')) continue;
                    if (reading(ctx,rest,tone,out)) { *split=i; return MIXED_RESOLVED; }
                }
            }
            if (ctx.digit_before && n==1 && alpha && reading(ctx,raw,tone,out) && score(ctx,*out)<1e-4) return MIXED_KEEP;
            if (n==1 && (*raw|32)=='a' && word(ctx,raw)) return MIXED_KEEP;
            if (!alpha && !ctx.n) {
                // 標點注音鍵一聲：標準排列 . ㄡ、, ㄝ 韻母照舊；聲母在標點鍵上的排列（倚天 . ㄔ、, ㄓ、; ㄗ）
                // 一聲是常用字時也組字（. f84 吃飯、; lez4 資料），/ ㄕ 詩、' ㄘ 疵不到門檻照舊是標點（#170 後續）。
                bool punct=n==1 && !ctx.ascii_before &&
                    ((strchr(".,",*raw) && slot(ctx.layout,*raw)==ZC_FINAL) ||
                     (slot(ctx.layout,*raw)==ZC_INITIAL && !letter(*raw) && !digit(*raw) &&
                      score(ctx,mixed_spelling(ctx.layout,raw,' '))>=1e-4));
                zc_syllable first=mixed_spelling(ctx.layout,raw,' ');
                bool digit_word=false;
                if ((digits || punct) && !ctx.number_before && ordered(ctx.layout,raw)) {
                    matches it=zc_matches(ctx.d,&first,1);
                    zc_entry e;
                    digit_word=zc_next(ctx.d,&it,&e);
                }
                if (!digit_word && (!strpbrk(raw,"0123456789") ||
                    (!ctx.malformed_number && number_like(raw,ctx.digit_before) && raw[n-1]!='.') || !reachable(ctx,mixed_spelling(ctx.layout,raw,' ')))) return MIXED_KEEP;
            }
        } else {
            if (digits && (ctx.number_before || (!ctx.n && !ordered(ctx.layout,raw)))) return MIXED_KEEP;
            if (!alpha && ctx.number_before && !ctx.malformed_number && number_like(full,ctx.digit_before)) return MIXED_KEEP;
            if (!alpha && neutral_key(ctx.layout,tone) && strpbrk(raw,"0123456789") && !reachable(ctx,mixed_spelling(ctx.layout,raw,tone))) return MIXED_KEEP;
            if (neutral_key(ctx.layout,tone) && n==1 && slot(ctx.layout,*raw)==ZC_INITIAL) {
                zc_syllable neutral=mixed_spelling(ctx.layout,raw,tone);
                if (!reachable_from(ctx,neutral,2) && score(ctx,neutral)<5e-6) return MIXED_KEEP;
            }
            size_t end=n;
            while (end && !letter(raw[end-1])) --end;
            english_number=end && end<n && strpbrk(full+end,".,:") && !strchr(full+end,'/') &&
                           number_like(full+end,false) && !(swapped(ctx,raw) && reading(ctx,raw,tone,out));
            if (english_number && !ctx.n) return MIXED_KEEP;
        }
        if (reversed(ctx,raw)) {
            if (tone==' ') {
                if (!ctx.n) return MIXED_KEEP;
            } else {
                cut best={0};
                for (size_t i=strspn(raw,"0123456789.,:/-"); i; --i)
                    try_cut(ctx,raw,i,tone,1.5e-6,&best);
                if (best.at && !late_initial(ctx,raw,tone,best.y)) {
                    *split=best.at;
                    *out=best.y;
                    return MIXED_RESOLVED;
                }
                if (!ctx.n && reading(ctx,raw,tone,out) &&
                    !(n==2 && letter(*raw) && digit(raw[1]) && slot(ctx.layout,raw[1])==ZC_INITIAL &&
                      common(ctx,*out,1e-4))) return MIXED_KEEP;
            }
        }
    }
    if (reading(ctx,raw,tone,out)) {
        if (choice==AUTO && !alpha && tone!=' ' && rare(ctx,*out)) return MIXED_KEEP;
        if (choice==AUTO && alpha && tone==' ' && strpbrk(raw,"0123456789")) {
            matches it=zc_matches(ctx.d,out,1);
            zc_entry e;
            if (zc_next(ctx.d,&it,&e) && rare(ctx,*out)) {
                *literal=true; // 保留英數，未經手選
                return MIXED_KEEP;
            }
        }
        return MIXED_RESOLVED;
    }
    if (english_number || (choice==AUTO && word(ctx,raw))) return MIXED_KEEP;
    if (boundary(ctx,raw,tone,split,out)) return MIXED_RESOLVED;
    if (tone!=' ' && choice!=PHONETIC) return MIXED_NO_MATCH;
    if (!mixed_show_phonetic(ctx,raw,choice,out)) return MIXED_NO_MATCH;
    *out=mixed_spelling(ctx.layout,raw,tone);
    *literal=true;
    return *out->text ? MIXED_RESOLVED : MIXED_KEEP;
}
