#include "search.h"
#include "repeat.h"

#include <math.h>

// 僅保護已經能完整成詞的位置。候選視窗的左右兩邊都用整句的範圍。
void zc_prepare_mass(zc_decoder *d, const zc_syllable *input, size_t n) {
    if (!zc_adapted(d->personal)) return;
    d->input = input;
    memset(d->scale, 0, sizeof(d->scale));
    for (size_t at = 0; at < n; ++at) {
        row *r = d->rows+at;
        r->longest = 0;
        zc_walk w;
        zc_walk_init(&w,d,at,n);
        matches range;
        while (zc_walk_next(&w,d,input,&range)) {
            size_t len=range.length;
            size_t width=d->widths ? w.pos[len]-at : len;
            if (len<=1 || width<=r->longest) continue;
            zc_entry e;
            while (zc_next(d,&range,&e)) {
                if (!e.correction) {
                    r->longest = width;
                    break;
                }
            }
        }
    }
}

// 中文數字在詞裡也能出現，例如「三項」「舞弄」。只在數詞前後都能認出
// 同一套編號時，才借用阿拉伯數字的統計。用每字的成本，分詞方式不影響總分。
static const char *numeral(const zc_syllable *s) {
    static const char *const digits[][2]={
        {"ㄌㄧㄥˊ","零"},{"ㄧ","一"},{"ㄦˋ","二"},{"ㄙㄢ","三"},{"ㄙˋ","四"},
        {"ㄨˇ","五"},{"ㄌㄧㄡˋ","六"},{"ㄑㄧ","七"},{"ㄅㄚ","八"},{"ㄐㄧㄡˇ","九"},
        {"ㄕˊ","十"},{"ㄅㄞˇ","百"},{"ㄑㄧㄢ","千"},{"ㄌㄧㄤˇ","兩"},
    };
    for (size_t i=0; i<sizeof(digits)/sizeof(*digits); ++i)
        if (!strcmp(s->text,digits[i][0])) return digits[i][1];
    return NULL;
}

static uint32_t number_row(const zc_lm *lm, zc_entry left) {
    if (left.bytes<3 || left.bytes>4) return ZC_UNSEEN_ID;
    char key[7]="<#";
    memcpy(key+2,left.surface,left.bytes);
    key[2+left.bytes]='>';
    return zc_lm_find(lm,key,left.bytes+3);
}

typedef struct {
    zc_entry word[8];
    double p[8];
    size_t count;
} units;

static void frequent_unit(void *host, const char *word, size_t bytes, double p) {
    units *u=host;
    if (p<0.125 || u->count==8) return;
    u->word[u->count]=(zc_entry){.surface=word,.bytes=bytes};
    u->p[u->count++]=p;
}

// A # B # C 的中間一層可省略（例如「路 # 巷 # 號」與「路 # 號」）。
// A 和 B 之後都常接 C，且比任一位數直接接 C 常見得多，排除「年、月」等一般用法。
static bool numbered(const zc_lm *lm, const units *u, size_t b, size_t c) {
    if (u->p[c]<0.25 || b==c) return false;
    uint32_t id=zc_lm_find(lm,u->word[c].surface,u->word[c].bytes);
    double p=fmin(u->p[c],zc_lm_bi(lm,number_row(lm,u->word[b]),id));
    if (p<0.25) return false;
    char key[]="<#1>";
    double width=0;
    for (; key[2]<='4'; ++key[2])
        width=fmax(width,zc_lm_bi(lm,zc_lm_find(lm,key,4),id));
    return width>0 && p>=32*width;
}

// 單獨的讀音不能判定左字。例如「錄一段」和「路一段」按鍵相同，
// 左字需有前一層編號或個人更正支持，或是「中山路」這種詞的末字。
// 同長的同音詞只信詞頻較高的寫法，以免「季路」蓋過「紀錄」。
static bool number_anchor(const zc_decoder *d, const zc_syllable *s, size_t begin, size_t start,
                          zc_entry left) {
    const choice *picked=&d->rows[start].picked;
    if (picked->cost) return zc_same(picked->character,left);
    // 「自由二路」要連同數詞前的字一起成詞，以免在「這三項五號公布」裡只看到「三巷」。
    for (size_t len=start-begin+2; len<=start+1 && len<=zc_lex_longest(d->lex); ++len) {
        zc_range r=zc_lex_find(d->lex,s+start+1-len,len,false);
        double match=0, other=0;
        for (size_t i=r.begin; i<r.end; ++i) {
            zc_entry e;
            if (!zc_lex_entry(d->lex,i,&e) || e.correction) continue;
            double p=zc_lm_uni(d->lm,zc_lm_find(d->lm,e.surface,e.bytes))*e.prw;
            if (zc_same(zc_slice(e,len-1,len),left)) match=fmax(match,p);
            else other=fmax(other,p);
        }
        if (match>other) return true;
    }
    return false;
}

static bool number_match(const zc_lm *lm, const units *u, zc_entry right) {
    for (size_t b=0; b<u->count; ++b) {
        if (!zc_same(right,u->word[b])) continue;
        for (size_t c=0; c<u->count; ++c)
            if (numbered(lm,u,b,c) || numbered(lm,u,c,b)) return true;
    }
    return false;
}

static void score_number(zc_decoder *d, const zc_syllable *s, size_t start, size_t end) {
    size_t begin=start;
    while (begin && numeral(s+begin-1)) --begin;
    zc_range before=zc_lex_find(d->lex,s+start,1,false);
    for (size_t j=before.begin; j<before.end; ++j) {
        zc_entry left;
        if (!zc_lex_entry(d->lex,j,&left) || left.correction || left.prw<1) continue;
        units u={0};
        zc_lm_successors(d->lm,number_row(d->lm,left),frequent_unit,&u);
        if (u.count<2) continue;
        zc_range after=zc_lex_find(d->lex,s+end,1,false);
        for (size_t k=after.begin; k<after.end; ++k) {
            zc_entry right;
            if (!zc_lex_entry(d->lex,k,&right) || right.correction || !number_match(d->lm,&u,right)) continue;
            bool initial_number=begin==0 && start>0;
            if (!initial_number && !number_anchor(d,s,begin,start,left)) continue;
            // 每字沿用單字更正的成本。只補沒有手選紀錄的位置，解碼鎖仍由 zc_allowed 檢查。
            // 神經重排也會暫時鎖住上一輪的文字，不能因此免除舊候選的成本。
            for (size_t at=initial_number ? 0 : start; at<=end; ++at) {
                zc_entry e=at==start ? left : at==end ? right : text(numeral(s+at));
                if (!d->rows[at].picked.cost)
                    d->rows[at].picked=(choice){.character=e,.cost=8};
            }
            return;
        }
    }
}

void zc_number_choices(zc_decoder *d, const zc_syllable *s, size_t n) {
    if (n<3 || d->probe || zc_has_untoned(d,n)) return;
    for (size_t i=1; i+1<n; ++i) {
        if (!numeral(s+i)) continue;
        size_t start=i-1;
        while (i<n && numeral(s+i)) ++i;
        if (i<n) score_number(d,s,start,i);
    }
}

static const char *const numbers[]={"一","兩","三","五","八","十","二十","百","幾"};

// 有左字時同時參考跨數字詞對及位數。混打試切尚無實際數字範圍，
// 舊資料包和未觀察到的搭配仍用中文數詞的平均機率。
static double number_bi(const zc_decoder *d, zc_entry word, uint32_t id) {
    // 統計未標音，不能把「3 分」的主讀音次數也算給 ㄈㄣˋ。
    if (d->probe || word.prw<1) return 0;
    double width=zc_lm_bi(d->lm,d->number_width,id);
    // 「3筆」停在單字時以同類結尾為主，保留兩成一般分布給低頻或未完的搭配。
    // 繼續打成「3比2」或接上下一個音節時，回到完整的位數統計。
    if (d->number_end!=ZC_UNSEEN_ID)
        width=0.8*zc_lm_bi(d->lm,d->number_end,id)+0.2*width;
    double left=zc_lm_bi(d->lm,d->number_left,id);
    return left>0 ? (width+left)*0.5 : width;
}

// 單字結尾表有最低次數門檻。稀疏的位數統計不應蓋掉中文數詞的強搭配，
// 對每個數詞分別取較高分，再照常計入個人學習及平均。比分和後續音節仍用完整位數統計。
static double number_pair(const zc_decoder *d, uint32_t lid, uint32_t id, double arabic) {
    if (arabic>0 && d->number_end==ZC_UNSEEN_ID) return arabic;
    return fmax(arabic,zc_lm_bi(d->lm,lid,id));
}

double zc_word_prob(const zc_decoder *d, zc_entry left, zc_entry word, double uni, double bi,
                    bool specific, double *prior) {
    const zc_personal *p=d->system_only ? NULL : d->personal;
    // 先分別計算句首及文件末詞的個人化機率，再混合，保留兩邊各自的分母。
    if (d->document_weight) {
        double base=zc_probability(p,left,word,uni,bi,specific,prior);
        if (!zc_same(left,zc_bos())) return base;
        uint32_t id=zc_lm_entry_id(d->lm,word);
        double w=d->document_weight,other;
        double prob=zc_probability(p,d->document,word,uni,zc_lm_bi(d->lm,d->document_id,id),
                                   specific,&other);
        if (prior) *prior=(1-w)*(*prior)+w*other;
        return (1-w)*base+w*prob;
    }
    if (d->before_number && word.length==1 && zc_same(left,zc_bos())) {
        uint32_t row=zc_lm_find(d->lm,"<#->",4);
        double freq=zc_lm_bi(d->lm,row,zc_lm_entry_id(d->lm,word));
        if (freq>bi) bi=freq;
    }
    if (*d->lone.text && zc_same(left,zc_bos()))
        return zc_probability(p,left,word,zc_char_uni(d,word,uni),0,specific,prior);
    if (!d->after_number || !zc_same(left,zc_bos()))
        return zc_probability(p,left,word,uni,bi,specific,prior);
    size_t count=sizeof(numbers)/sizeof(*numbers);
    uint32_t id=zc_lm_entry_id(d->lm,word);
    double arabic=number_bi(d,word,id);
    double prob=0,base=0;
    for (size_t i=0; i<count; ++i) {
        zc_entry l=text(numbers[i]);
        uint32_t lid=zc_lm_entry_id(d->lm,l);
        double part;
        prob+=zc_probability(p,l,word,uni,number_pair(d,lid,id,arabic),specific,&part);
        base+=part;
    }
    if (prior) *prior=base/count;
    return prob/count;
}

void zc_context_completion(const zc_decoder *d, zc_entry word, uint32_t id, double uni,
                          double *prior, double *evidence) {
    size_t count=sizeof(numbers)/sizeof(*numbers);
    if (d->document_weight) {
        double w=d->document_weight;
        uint32_t bos=zc_lm_find(d->lm,"<s>",3);
        *prior=(1-w)*zc_model_prob(d->personal,uni,zc_lm_bi(d->lm,bos,id))+
               w*zc_model_prob(d->personal,uni,zc_lm_bi(d->lm,d->document_id,id));
        *evidence=(1-w)*zc_evidence(d->personal,zc_bos(),word)+
                  w*zc_evidence(d->personal,d->document,word);
        return;
    }
    double arabic=number_bi(d,word,id);
    double p=0,e=0;
    for (size_t i=0; i<count; ++i) {
        zc_entry l=text(numbers[i]);
        uint32_t lid=zc_lm_entry_id(d->lm,l);
        p+=zc_model_prob(d->personal,uni,number_pair(d,lid,id,arabic));
        e+=zc_evidence(d->personal,l,word);
    }
    *prior=p/count;
    *evidence=e/count;
}

// 省調時，跟同字的主讀音或通行音只差聲調（如「鄉」的 ㄒㄧㄤˋ）也可用最高一級的計數。
// 只調整查個人計數的副本，弧與同音詞組仍乘原來的讀音權重（#373、#375）。
static zc_entry counting_entry(const zc_decoder *d, size_t at, zc_entry e,
                               const zc_syllable *reading) {
    if (e.length!=1 || e.correction || e.prw>=1 || !d->lattice ||
        !d->lattice[at].untoned || d->lattice[at].abbreviated) return e;
    if (!number(wordval(d->personal,UNI,e)) && !wordval(d->personal,PHRASES,e)) return e;
    zc_hypothesis tones[ZC_MAX_READINGS];
    size_t n=zc_expand(ZC_STANDARD,*reading,true,0,tones);
    for (size_t i=0; i<n; ++i) {
        if (!strcmp(tones[i].reading.text,reading->text)) continue;
        matches range=zc_matches(d,&tones[i].reading,1);
        zc_entry other;
        while (zc_next(d,&range,&other)) {
            if (zc_same(e,other) && !other.correction && other.prw>0.1f) {
                e.prw=1;
                return e;
            }
        }
    }
    return e;
}

// 短詞可在同音詞中重新分配機率，但不能靠累積次數撐大整組而拆掉長詞。
// 每次搜尋只快取同一前詞、同一段讀音的比例。未登錄前詞仍要核對詞面。
static double mass_factor(zc_decoder *d, size_t at, zc_entry word, uint32_t id, zc_entry left,
                          const zc_syllable *reading) {
    size_t len=word.length;
    // 多讀音時，同一區間的不同讀音不可共用比例。用詞庫範圍起點代表同一組同音詞。
    matches range={0};
    size_t group=0;
    if (d->lattice) {
        range=zc_matches(d,reading,len);
        group=range.sys.begin!=range.sys.end ? range.sys.begin : word.index;
    }
    size_t key = (at*31 + len)*37 + id + group;
    // 同音詞的候選會輪流查詢同一批前詞。碰撞時往後找空位，
    // 避免前詞互相逐出，讓每個候選都重掃整組。預設搜尋寬度為 8。
    const size_t count=sizeof(d->scale)/sizeof(*d->scale);
    mass_cache *cached = &d->scale[key % count];
    for (size_t i=0; i<8; ++i) {
        mass_cache *slot=&d->scale[(key+i)%count];
        if (!slot->length) { cached=slot; break; }
        if (slot->length==len && slot->at==at && slot->reading==group && zc_same(slot->left,left))
            return slot->factor;
    }
    double system = 0, learned = 0;
    if (!d->lattice) range=zc_matches(d,reading,len);
    zc_entry e;
    while (zc_next(d,&range,&e)) {
        uint32_t right = zc_lm_entry_id(d->lm,e);
        double prior, uni = zc_prior(d,e,right), bi = zc_lm_bi(d->lm, id, right);
        zc_entry q=counting_entry(d,at,e,reading);
        learned += zc_word_prob(d, left, q, uni, bi, true, &prior) * e.prw;
        system += prior * e.prw;
    }
    double factor = system > 0 && learned > 0 ? fmin(1, system/learned) : 1;
    *cached = (mass_cache){at,len,group,left,factor};
    return factor;
}

// 系統 libm 的 log 末位因平台而異，同分路徑可能因此交換順序。
// 用 fdlibm 的區間縮減與多項式，運算順序對齊 Go math.Log 的 amd64 評測基準。
#if defined(__GNUC__) && !defined(__clang__)
__attribute__((optimize("fp-contract=off")))
#endif
double zc_score_log(double p) {
#if defined(__clang__)
#pragma clang fp contract(off)
#endif
    if (p == 1) return 0;
    if (!(p > 0) || !isfinite(p)) return log(p);

    int k;
    double m = frexp(p, &k);
    if (m < 0.70710678118654752440) {
        m *= 2;
        --k;
    }
    // log(m) = 2 atanh(s)，將一次項拆開，避免 m 接近 1 時損失精度。
    double f = m - 1, s = f / (2 + f);
    double z = s*s, w = z*z;
    double odd = z * (6.666666666666735130e-1 + w * (2.857142874366239149e-1 +
                 w * (1.818357216161805012e-1 + w * 1.479819860511658591e-1)));
    double even = w * (3.999999999940941908e-1 + w * (2.222219843214978396e-1 +
                  w * 1.531383769920937332e-1));
    const double ln2_hi = 6.93147180369123816490e-1, ln2_lo = 1.90821492927058770002e-10;
    double half = 0.5*f*f;
    return k*ln2_hi - ((half - (s*(half + (odd + even)) + k*ln2_lo)) - f);
}

static double base_log(zc_decoder *d, size_t at, uint32_t id, zc_entry left,
                   zc_entry word, double uni, double bi, double log_weight, double cost) {
    log_weight -= cost;
    log_weight -= zc_penalty(d->rows,at,word.length,word);
    if (d->system_only || !zc_adapted(d->personal))
        return zc_score_log(zc_word_prob(d,left,word,uni,bi,true,NULL)) + log_weight;
    const zc_syllable *reading=d->input+at;
    zc_syllable actual[UINT8_MAX];
    if (d->lattice) {
        for (size_t i=0; i<word.length; ++i)
            if (!zc_personal_reading(d->personal,word.index,i,actual+i)) return -INFINITY;
        reading=actual;
    }
    zc_entry q=counting_entry(d,at,word,reading);
    double prob = zc_word_prob(d, left, q, uni, bi, true, NULL);
    if (d->after_number) return zc_score_log(prob) + log_weight;
    if ((d->widths ? d->arc_width : word.length) < d->rows[at].longest)
        return zc_score_log(prob * mass_factor(d,at,word,id,left,reading)) + log_weight;
    double score = zc_score_log(prob) + log_weight;
    if (cost>0) return score;
    double lift = zc_reading_lift(d->personal, d->lm, reading, word);
    if (lift <= 0) return score;
    // 在完整詞中間切一刀，只有曾經這樣打過的詞對才可加分，補回前詞的折扣。
    size_t prev=d->widths ? d->left_width : left.length;
    if (prev && prev <= at && d->rows[at-prev].longest > prev)
        return zc_observed(d->personal, left, word) ? score + 2*lift : score;
    return score + lift;
}

// 同一段裡重複的讀音：只要有右鄰就必須也相同，句尾則比較左鄰。
// 每個不同的手選詞只計一次，鄰詞的弱證據只在前詞也相同時使用。
static bool same_input(const zc_syllable *input, size_t i, size_t j, size_t n) {
    for (size_t k=0; k<n; ++k)
        if (strcmp(input[i+k].text,input[j+k].text)) return false;
    return true;
}

static bool repeats(const zc_decoder *d, zc_local_pick p, size_t at) {
    size_t pos=p.start, n=p.length, limit=d->local_length;
    if (at+n>limit || (at<pos+n && pos<at+n)) return false;
    const zc_syllable *input=d->local_input;
    if (pos+n<limit && at+n<limit) return same_input(input,pos,at,n+1);
    return pos && at && same_input(input,pos-1,at-1,n+1);
}

double zc_local_score(const zc_decoder *d, size_t at, zc_entry left, zc_entry word, double score) {
    for (int weak=0; weak<2; ++weak) {
        size_t count=0;
        bool match=false;
        for (size_t i=0; i<d->local_count; ++i) {
            const zc_local_pick *p=d->local+i;
            if (p->forgotten) continue;
            if (weak) {
                if (!p->next.bytes || p->next.length!=word.length || at<p->length ||
                    !zc_same(left,text(p->word)) || !repeats(d,*p,at-p->length) ||
                    !same_input(d->local_input,p->start+p->length,at,word.length)) continue;
            } else if (p->length!=word.length || !repeats(d,*p,at)) continue;
            bool duplicate=false;
            for (size_t j=0; j<i; ++j) {
                const zc_local_pick *q=d->local+j;
                if (p->length!=q->length || strcmp(p->word,q->word)) continue;
                if (weak && !zc_same(p->next,q->next)) continue;
                if (repeats(d,*q,weak ? at-q->length : at)) { duplicate=true; break; }
            }
            if (duplicate) continue;
            ++count;
            match |= zc_same(word,weak ? p->next : text(p->word));
        }
        if (count) {
            double weight=weak ? 0.25 : 1;
            return zc_score_log((exp(score)+weight*match)/(1+weight*count));
        }
    }
    return score;
}

double zc_arc_log(zc_decoder *d, size_t at, uint32_t id, zc_entry left,
                  zc_entry word, double uni, double bi, double log_weight, double cost) {
    double score=base_log(d,at,id,left,word,uni,bi,log_weight,cost);
    return d->local_count ? zc_local_score(d,at,left,word,score) : score;
}

matches zc_matches(const zc_decoder *d, const zc_syllable *input, size_t len) {
    zc_range r = d->personal ? zc_system_find(d->lex,input,len,true) : zc_lex_find(d->lex,input,len,true);
    return (matches){.sys=r,.input=input,.length=len};
}

static bool custom_duplicate(const zc_personal *p, const matches *it, zc_entry word) {
    zc_range r=zc_system_find(p->lex,it->input,it->length,false);
    for (size_t i=r.begin; i<r.end; ++i) {
        zc_entry sys;
        if (zc_system_entry(p->lex,i,&sys) && !sys.correction && zc_same(word,sys)) return true;
    }
    const blob *key=wordval(p,PHRASES,word);
    if (!key || it->length>MAX_PHRASE) return false;
    zc_syllable syllables[MAX_PHRASE];
    if (parse_key(str(key),syllables,MAX_PHRASE)!=it->length) return false;
    for (size_t i=0; i<it->length; ++i)
        if (strcmp(syllables[i].text,it->input[i].text)) return false;
    return true;
}

bool zc_next_phrase(const zc_decoder *d, matches *it, bool prefix, zc_entry *e) {
    const zc_personal *p = d->personal;
    if (!p || !it->length) return false;
    while (it->length<=MAX_PHRASE && it->personal < p->nphrases) {
        const phrase *ph = p->phrases+it->personal++;
        if (ph->entry.length < it->length || (!prefix && ph->entry.length != it->length)) continue;
        size_t j = 0;
        while (j < it->length && !strcmp(it->input[j].text,ph->input[j].text)) ++j;
        if (j == it->length) {
            *e = ph->entry;
            return true;
        }
    }
    // 精確查詢略過已在系統詞或個人片語的同詞同音。修正詞不會擋掉使用者的正確讀音。
    // 句尾前綴則仿 PersonalPrefixed，先全部列出，與系統前 64 筆一起依詞面合併。
    size_t longest=zc_custom_longest(p->custom);
    if (it->length>longest) return false;
    for (;;) {
        if (it->custom.begin==it->custom.end) {
            if (!it->custom_len) it->custom_len=it->length;
            else if (!prefix || it->custom_len==longest) return false;
            else ++it->custom_len;
            it->custom=zc_custom_find(p->custom,it->input,it->length,it->custom_len);
            continue;
        }
        if (!zc_custom_entry(p->custom,it->custom.begin++,e,NULL)) return false;
        if (!prefix && custom_duplicate(p,it,*e)) continue;
        e->index+=zc_system_count(p->lex)+p->nphrases;
        return true;
    }
}

bool zc_next(const zc_decoder *d, matches *it, zc_entry *e) {
    while (it->sys.begin < it->sys.end) {
        zc_system_entry(d->lex,it->sys.begin++,e);
        if (e->length != it->length) {
            it->sys.begin = it->sys.end;
            break;
        }
        if (is_rejected(d->personal,*e)) continue;
        zc_adjust(d->personal,e);
        return true;
    }
    return zc_next_phrase(d,it,false,e);
}
