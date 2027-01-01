#define _POSIX_C_SOURCE 200809L
#include "settings.h"
#include "digest.h"
#include "files.h"
#include "product.h"
#include "scalar.h"
#include <errno.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#ifdef _WIN32
#include "win_path.h"
#endif

// 還沒有設定檔時選用的輸入習慣，跟 Go 的 freshSettings 相同。字根版沒有輸入習慣，用不鎖住各項操作的那一份。
#ifdef ZC_PRODUCT_ZIGEN
#define FRESH_PROFILE "legacy"
#else
#define FRESH_PROFILE "0c"
#endif

typedef yyjson_val json;
#define COUNT(a) (sizeof(a)/sizeof((a)[0]))

#ifdef __APPLE__
#define DEFAULT_TOGGLE "none"
#define DEFAULT_CURSOR "before"
#define DEFAULT_MEMORY "shared"
#elif defined(_WIN32)
#define DEFAULT_TOGGLE "both"
#define DEFAULT_CURSOR "after"
#define DEFAULT_MEMORY "native"
#else
#define DEFAULT_TOGGLE "right"
#define DEFAULT_CURSOR "after"
#define DEFAULT_MEMORY "native"
#endif

// 同一個值在平面設定中是布林，在 input_profile.values 中是 on/off。
// 依照 Go map 的鍵名順序建立指紋，使用設定原值，之後才計算實際生效的選項。
enum field {
    ADVANCE, CURSOR, COLUMNS, CAPS, CTRL, EQUALS, EMOJI, ENGLISH, ESC, MIXED,
    KEYS, SPACE, TOGGLE, TONELESS, FIELDS
};
typedef struct { const char *value[FIELDS]; } values;
static const struct {
    const char *name, *key, *initial, *allowed[6];
} spec[FIELDS]={
    [ADVANCE]={"advance_after_select","advance-after-select","off",{NULL}},
    [CURSOR]={"candidate_cursor","candidate-cursor",DEFAULT_CURSOR,{"before","after"}},
    [COLUMNS]={"candidate_layout","candidate-layout","vertical",{"vertical","grid","horizontal"}},
    [CAPS]={"caps_lock_english","caps-lock-english","off",{NULL}},
    [CTRL]={"ctrl_punctuation","ctrl-punctuation","on",{NULL}},
    [EQUALS]={"emoji_equals_first","emoji-equals-first","on",{NULL}},
    [EMOJI]={"emoji_shortcut","emoji-shortcut","equals",{"off","equals"}},
    [ENGLISH]={"english_autocomplete","english-autocomplete","off",{NULL}},
    [ESC]={"esc_clear","esc-clear","on",{NULL}},
    [MIXED]={"mixed_input","mixed-input","off",{NULL}},
    [KEYS]={"selection_keys","selection-keys","1234567890",{"1234567890","1234qweras","asdfghjkl;","qwerasdfzx","asdfzxcvbn"}},
    [SPACE]={"space_selects","space-selects","on",{NULL}},
    [TOGGLE]={"toggle_key","toggle-key",DEFAULT_TOGGLE,{"right","left","both","none"}},
    [TONELESS]={"toneless","toneless","off",{NULL}}
};

static const char *pick(json *v, const char *const *allowed, const char *fallback) {
    for (; *allowed; ++allowed) if (yyjson_equals_str(v,*allowed)) return *allowed;
    return fallback;
}

static bool flag(json *obj, const char *key, bool fallback) {
    json *v=yyjson_obj_get(obj,key);
    return yyjson_is_bool(v) || yyjson_is_null(v) ? yyjson_get_bool(v) : fallback;
}

static bool on(values v, enum field i) { return !strcmp(v.value[i],"on"); }

static bool read_values(json *obj, bool flat, values *v) {
    static const char *const switches[]={"off","on",NULL};
    for (size_t i=0; i<FIELDS; ++i) {
        const char *const *options=spec[i].allowed;
        const char *initial=spec[i].initial;
        if (flat && !options[0]) {
            v->value[i]=switches[flag(obj,spec[i].name,!strcmp(initial,"on"))];
        } else {
            json *val=yyjson_obj_get(obj,flat ? spec[i].name : spec[i].key);
            v->value[i]=pick(val,options[0] ? options : switches,flat ? initial : NULL);
            if (!v->value[i]) return false;
        }
    }
    if (flat && !yyjson_obj_get(obj,"toggle_key") && flag(obj,"left_shift",!strcmp(DEFAULT_TOGGLE,"both")))
        v->value[TOGGLE]="both";
    return true;
}

// 與 inputstyle.Rules 宣告順序一致。序列化後的欄位順序是 ProfileFingerprint 的一部分。
static const struct { const char *name, *initial; } rules[]={
    {"caps_letter","platform"},{"candidate_navigation","0c"},{"shift_delete","0c"},
    {"up","0c"},{"candidate_tab","length"},{"candidate_page_size",NULL},{"version",NULL},
    {"punctuation","0c"},{"shift_space","disabled"},{"tab","0c"},{"candidate_space","page"},
    {"candidate_enter","select"},{"shift_letter","inline"}
};

static bool write_profile(yyjson_mut_doc *d, yyjson_mut_val *root, values v, json *stored, bool stored_keys) {
    yyjson_mut_val *fields=yyjson_mut_obj_add_obj(d,root,stored_keys ? "values" : "Values");
    if (!fields) return false;
    for (size_t i=0; i<FIELDS; ++i)
        if (!yyjson_mut_obj_add_str(d,fields,spec[i].key,v.value[i])) return false;
    yyjson_mut_val *r=yyjson_mut_obj_add_obj(d,root,stored_keys ? "rules" : "Rules");
    if (!r) return false;
    for (size_t i=0; i<COUNT(rules); ++i) {
        const char *key=rules[i].name;
        json *val=yyjson_obj_get(stored,key);
        if (rules[i].initial) {
            const char *s=stored ? yyjson_get_str(val) : rules[i].initial;
            if (!yyjson_mut_obj_add_str(d,r,key,s ? s : "")) return false;
        } else {
            int64_t n=stored ? yyjson_get_sint(val) : !strcmp(key,"version") ? 1 : 10;
            if (!yyjson_mut_obj_add_sint(d,r,key,n)) return false;
        }
    }
    return true;
}

static bool fingerprint(zc_settings *cfg, values v, json *stored) {
    yyjson_mut_doc *d=yyjson_mut_doc_new(NULL);
    if (!d) return false;
    yyjson_mut_val *root=yyjson_mut_obj(d);
    bool ok=false;
    if (!root || !yyjson_mut_obj_add_str(d,root,"ID",cfg->profile)) goto done;
    yyjson_mut_doc_set_root(d,root);
    if (!write_profile(d,root,v,stored,false)) goto done;
    size_t bytes;
    char *encoded=yyjson_mut_write(d,0,&bytes);
    if (!encoded) goto done;
    uint8_t digest[32];
    zc_sha256(encoded,bytes,digest);
    free(encoded);
    for (size_t i=0; i<32; ++i) snprintf(cfg->fingerprint+i*2,3,"%02x",(unsigned)digest[i]);
    ok=true;
done:
    yyjson_mut_doc_free(d);
    return ok;
}

static bool valid_name(json *name) {
    const char *s=yyjson_get_str(name);
    if (!s || !*s) return false;
    const char *end=s+yyjson_get_len(name);
    unsigned count=0;
    uint32_t c;
    while (s<end) {
        if (++count>80 || !zc_next_scalar(&s,end,&c) || c<32 || (c>=127 && c<160) ||
            ((count==1 || s==end) && zc_is_space(c))) return false;
    }
    return true;
}

static bool valid_id(json *val) {
    const char *id=yyjson_get_str(val);
    return id && *id && yyjson_get_len(val)<=128 &&
        strspn(id,"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_")==yyjson_get_len(val);
}

static bool known(json *obj, const char *const *keys) {
    if (!yyjson_is_obj(obj)) return false;
    size_t i,n;
    json *k,*v;
    yyjson_obj_foreach(obj,i,n,k,v) if (!pick(k,keys,NULL)) return false;
    return true;
}

static bool valid_profile(json *p, values *v, zc_options *options) {
    static const char *const names[]={"id","name","source","version","builtin","values","rules",NULL};
    static const char *const reserved[]={"0c","microsoft","chewing","mcbopomofo","macos",NULL};
    json *id=yyjson_obj_get(p,"id"), *builtin=yyjson_obj_get(p,"builtin"), *source=yyjson_obj_get(p,"source");
    if (!known(p,names) || !valid_id(id) || !valid_name(yyjson_obj_get(p,"name")) ||
        yyjson_get_uint(yyjson_obj_get(p,"version"))!=1 || (source && !yyjson_is_str(source)) ||
        (builtin && !yyjson_is_bool(builtin))) return false;
    if (pick(id,reserved,NULL)) {
        if (!yyjson_get_bool(builtin)) return false;
    } else if (yyjson_get_bool(builtin) || (!yyjson_equals_str(id,"legacy") &&
               strncmp(yyjson_get_str(id),"custom-",7))) return false;
    json *vals=yyjson_obj_get(p,"values"), *r=yyjson_obj_get(p,"rules");
    if (yyjson_obj_size(vals)!=FIELDS || !read_values(vals,false,v) || yyjson_obj_size(r)!=COUNT(rules)) return false;
    size_t bytes;
    char *raw=yyjson_val_write(r,0,&bytes);
    if (!raw) return false;
    bool ok=zc_apply_style(options,raw,bytes);
    free(raw);
    return ok;
}

static bool compatible(json *r, values v, zc_options o) {
    if (o.layout!=ZC_STANDARD) {
        if (o.candidate_page_size!=10) return false;
        for (size_t i=0; i<COUNT(rules); ++i) {
            if ((o.layout==ZC_PINYIN || o.layout==ZC_XIAOHE) && !strcmp(rules[i].name,"candidate_space")) continue;
            if (rules[i].initial &&
                !yyjson_equals_str(yyjson_obj_get(r,rules[i].name),rules[i].initial)) return false;
        }
    }
    if (on(v,MIXED) && (o.style.shift_space==ZC_SHIFT_WIDTH || o.style.tab==ZC_TAB_SEGMENT ||
        o.style.shift_letter!=ZC_LETTER_INLINE)) return false;
    return !on(v,TONELESS) || o.style.punctuation==ZC_PUNCT_DEFAULT;
}

// 驗證整份風格庫後才取用選中的快照。不認識的風格仍可從平面欄位打字。
static bool profiles(zc_settings *cfg, values *v, json *store) {
    zc_options *o=&cfg->engine.session;
    o->style.version=1;
    o->candidate_page_size=10;
    strcpy(cfg->profile,cfg->state==ZC_SETTINGS_MISSING ? FRESH_PROFILE : "legacy");
    if (!store) return fingerprint(cfg,*v,NULL);
    static const char *const keys[]={"active","items",NULL};
    json *active=yyjson_obj_get(store,"active"), *items=yyjson_obj_get(store,"items"), *selected=NULL;
    bool valid=!cfg->read_only && known(store,keys) && valid_id(active) && yyjson_arr_size(items)<=64;
    size_t i,n;
    json *item;
    values chosen={0};
    zc_options opts=*o;
    yyjson_arr_foreach(items,i,n,item) {
        json *id=yyjson_obj_get(item,"id");
        bool match=valid_id(id) && yyjson_equals_str(active,yyjson_get_str(id));
        if (match && !selected) {
            selected=item;
            strcpy(cfg->profile,yyjson_get_str(id));
        }
        if (!valid) continue;
        values vals;
        zc_options next=*o;
        if (!valid_profile(item,&vals,&next)) { valid=false; continue; }
        for (size_t j=0; j<i; ++j) if (yyjson_equals_str(
            yyjson_obj_get(yyjson_arr_get(items,j),"id"),yyjson_get_str(id))) valid=false;
        if (match) { chosen=vals; opts=next; }
    }
    json *r=yyjson_obj_get(selected,"rules");
    if (valid && selected) {
        *v=chosen;
        if (compatible(r,chosen,opts)) *o=opts;
        else cfg->read_only=true;
    } else cfg->read_only=true;
    if (!selected && (yyjson_is_obj(store) || yyjson_is_null(store))) strcpy(cfg->profile,"0c");
    return fingerprint(cfg,*v,r);
}

static void fuzzy(zc_settings *cfg, json *obj) {
    static const char *const keys[]={"z-zh","c-ch","s-sh","en-eng"};
    if (obj && !yyjson_is_null(obj) && !yyjson_is_obj(obj)) return;
    for (size_t i=0; i<COUNT(keys); ++i) {
        json *v=yyjson_obj_get(obj,keys[i]);
        bool automatic=yyjson_equals_str(v,"auto");
        if (!automatic && v && !yyjson_is_null(v) && !yyjson_equals_str(v,"") && !yyjson_equals_str(v,"select")) continue;
        if (automatic) cfg->engine.session.fuzzy_auto|=1u<<i;
        else cfg->engine.session.fuzzy_select|=1u<<i;
        size_t at=strlen(cfg->fuzzy);
        snprintf(cfg->fuzzy+at,sizeof(cfg->fuzzy)-at,"%s%s=%s",at ? "," : "",keys[i],automatic ? "auto" : "select");
    }
}

static bool decode(zc_settings *cfg, json *obj) {
    zc_options *o=&cfg->engine.session;
    json *schema=yyjson_obj_get(obj,"schema");
    cfg->read_only=schema && !yyjson_is_null(schema) &&
        (!yyjson_is_int(schema) || (yyjson_is_uint(schema) && yyjson_get_uint(schema)>2));
    // yyjson 取第一筆，Go 取最後一筆。避免重寫有歧義的版本或輸入樣式。
    size_t index,count;
    json *key,*val;
    yyjson_obj_foreach(obj,index,count,key,val) {
        if ((yyjson_equals_str(key,"schema") && val!=schema) ||
            (yyjson_equals_str(key,"input_profile") && val!=yyjson_obj_get(obj,"input_profile")))
            cfg->read_only=true;
    }
    static const char *const layouts[]={"standard","eten","hsu","pinyin","xiaohe"};
    for (size_t i=0; i<COUNT(layouts); ++i)
        if (yyjson_equals_str(yyjson_obj_get(obj,"keyboard_layout"),layouts[i])) o->layout=(zc_layout)i;
    cfg->neural=!yyjson_equals_str(yyjson_obj_get(obj,"selection"),"statistical");
    cfg->punctuation=flag(obj,"punctuation",false);
    cfg->mode_hint=flag(obj,"mode_switch_hint",true);
    cfg->simplified_hotkey=flag(obj,"simplified_hotkey",false);
    cfg->size=pick(yyjson_obj_get(obj,"candidate_size"),(const char *const[]){"large","extra-large",NULL},"standard");
    uint64_t ms=yyjson_get_uint(yyjson_obj_get(obj,"shift_tap_ms"));
    cfg->shift_ms=ms>=200 && ms<=600 && !(ms%100) ? (unsigned)ms : 300;
    o->document_context_off=!flag(obj,"document_context",true);
    o->shift_symbol_halfwidth=flag(obj,"shift_symbol_halfwidth",false);
    // 符號選單呼叫鍵：不認得的值與缺欄位同預設 both。
    o->symbol_menu_key=yyjson_equals_str(yyjson_obj_get(obj,"symbol_menu_key"),"shift_apostrophe") ?
        ZC_SYMBOL_MENU_SHIFT_APOSTROPHE :
        yyjson_equals_str(yyjson_obj_get(obj,"symbol_menu_key"),"backtick") ?
        ZC_SYMBOL_MENU_BACKTICK : ZC_SYMBOL_MENU_BOTH;
    o->all_symbols_halfwidth=o->shift_symbol_halfwidth && flag(obj,"all_symbols_halfwidth",false);
    o->dayi_address=flag(obj,"dayi_address",false);
    o->cjk_latin_space=flag(obj,"cjk_latin_space",false);
    o->cjk_digit_space=o->cjk_latin_space && flag(obj,"cjk_digit_space",false);
    o->no_learning=!flag(obj,"personal_learning",true);
    o->error_hint=flag(obj,"zhuyin_error_hint",true);
#ifndef ZC_PRODUCT_ZIGEN
    o->auto_candidates=flag(obj,"auto_candidates",false);
#endif
    o->chinese_completion_off=!flag(obj,"chinese_completion",true);
    o->right_accepts_rewrite=flag(obj,"right_accepts_rewrite",false);
    o->output_simplified=flag(obj,"output_simplified",false);
    fuzzy(cfg,yyjson_obj_get(obj,"fuzzy"));
    values v;
    if (!read_values(obj,true,&v) || !profiles(cfg,&v,yyjson_obj_get(obj,"input_profile"))) return false;
    cfg->toggle=v.value[TOGGLE];
    cfg->engine.shared_mode=!strcmp(pick(yyjson_obj_get(obj,"mode_memory"),
        (const char *const[]){"native","shared",NULL},DEFAULT_MEMORY),"shared");
    cfg->engine.start_english=yyjson_equals_str(yyjson_obj_get(obj,"start_mode"),"english");
#ifndef _WIN32
    if (!strcmp(cfg->toggle,"none")) cfg->engine.start_english=false;
#endif
    o->candidate_before_cursor=!strcmp(v.value[CURSOR],"before");
    o->candidate_columns=!strcmp(v.value[COLUMNS],"horizontal") ? o->candidate_page_size :
        !strcmp(v.value[COLUMNS],"grid") ? 5 : 1;
    o->selection_keys=v.value[KEYS];
    o->advance_after_select=on(v,ADVANCE);
    o->esc_keep_composition=!on(v,ESC);
    o->space_inserts_space=!on(v,SPACE);
    o->ctrl_punct=on(v,CTRL) || o->all_symbols_halfwidth;
    o->toneless=on(v,TONELESS) && (o->layout==ZC_ETEN || o->layout>=ZC_PINYIN || !o->all_symbols_halfwidth);
    o->mixed_input=on(v,MIXED);
    o->english_autocomplete=on(v,ENGLISH);
    o->disable_emoji=!strcmp(v.value[EMOJI],"off");
    o->hide_equals=!on(v,EQUALS);
#ifdef __APPLE__
    cfg->caps_setting=on(v,CAPS) && o->style.caps_lower;
    o->caps_lock_english=true;
#else
    cfg->caps_setting=o->caps_lock_english=on(v,CAPS);
#endif
    return true;
}

typedef struct {
    char *path, *data;
    size_t bytes;
    yyjson_doc *doc;
} source;

static void release(source *file) {
    free(file->path);
    free(file->data);
    yyjson_doc_free(file->doc);
}

static zc_settings_state read_document(const char *path, source *file) {
    uint64_t size;
    FILE *f=zc_pack_regular(path,&size,false);
    if (!f) {
#ifdef _WIN32
        wchar_t *w=zc_wide(path);
        if (!w) return ZC_SETTINGS_UNREADABLE;
        WIN32_FILE_ATTRIBUTE_DATA attr;
        bool found=GetFileAttributesExW(w,GetFileExInfoStandard,&attr)!=0;
        DWORD err=GetLastError();
        free(w);
        if (!found && (err==ERROR_FILE_NOT_FOUND || err==ERROR_PATH_NOT_FOUND)) return ZC_SETTINGS_MISSING;
        if (found && !(attr.dwFileAttributes&FILE_ATTRIBUTE_DIRECTORY) && !attr.nFileSizeHigh && !attr.nFileSizeLow)
            return ZC_SETTINGS_CORRUPT;
#else
        struct stat st;
        if (lstat(path,&st)) return errno==ENOENT ? ZC_SETTINGS_MISSING : ZC_SETTINGS_UNREADABLE;
        if (S_ISREG(st.st_mode) && !st.st_size) return ZC_SETTINGS_CORRUPT;
#endif
        return ZC_SETTINGS_UNREADABLE;
    }
    file->data=size<=SIZE_MAX ? malloc((size_t)size) : NULL;
    file->bytes=(size_t)size;
    bool ok=file->data && fread(file->data,1,file->bytes,f)==file->bytes && fgetc(f)==EOF && !ferror(f);
    fclose(f);
    if (!ok) return ZC_SETTINGS_UNREADABLE;
    file->doc=yyjson_read(file->data,file->bytes,0);
    if (!file->doc) return ZC_SETTINGS_CORRUPT;
    json *root=yyjson_doc_get_root(file->doc);
    return yyjson_is_obj(root) || yyjson_is_null(root) ? ZC_SETTINGS_OK : ZC_SETTINGS_CORRUPT;
}

// 與設定檔同層的檔案路徑：Linux 標準目錄 ~/.local/share/zuin 改用同層的 0c，
// 所以 symbols.txt 在 ~/.local/share/0c/；macOS 與 Windows 的資料目錄由宿主給的
// user_file 決定（~/Library/Application Support/0c/、%LOCALAPPDATA%\Zuin\），同層即可。
// prefix 回傳 Linux 標準目錄的前綴長度（舊路徑 fallback 用），不是標準目錄時為 SIZE_MAX。
static char *sibling_path(const char *user_file, const char *name, size_t *prefix) {
    const char *sep=strrchr(user_file,'/');
#ifdef _WIN32
    const char *win=strrchr(user_file,'\\');
    if (win && (!sep || win>sep)) sep=win;
#endif
    size_t n=sep ? (size_t)(sep-user_file)+1 : 0;
    if (n>SIZE_MAX-32) return NULL;
    char *path=malloc(n+32);
    if (!path) return NULL;
    memcpy(path,user_file,n);
    path[n]=0;
    *prefix=SIZE_MAX;
#ifdef __linux__
    static const char old[]="/.local/share/zuin/", current[]="/.local/share/0c/";
    if (path[0]=='/' && n>=sizeof(old)-1 && !strcmp(path+n-sizeof(old)+1,old))
        *prefix=n-sizeof(old)+1;
    else if (path[0]=='/' && n>=sizeof(current)-1 && !strcmp(path+n-sizeof(current)+1,current))
        *prefix=n-sizeof(current)+1;
    if (*prefix!=SIZE_MAX) strcpy(path+*prefix,current);
#endif
    strcat(path,name);
    return path;
}

char *zc_symbols_path(const char *user_file) {
    if (!user_file) return NULL;
    size_t prefix;
    return sibling_path(user_file,"symbols.txt",&prefix);
}

void zc_symbols_file_init(zc_symbols_file *file, const char *user_file) {
    file->path=zc_symbols_path(user_file);
    file->data=NULL;
}

void zc_symbols_file_free(zc_symbols_file *file) {
    free(file->path);
    free(file->data);
    file->path=file->data=NULL;
}

zc_symbol_file zc_symbols_file_read(void *host) {
    zc_symbols_file *file=host;
    zc_symbol_file out={0};
    if (!file->path) return out;
    uint64_t size;
    FILE *f=zc_pack_regular(file->path,&size,false);
    if (!f) {
        free(file->data);
        file->data=NULL;
        return out;
    }
    out.present=true;
    if (size>(1u<<20)) { // 太大視為壞檔；stamp 帶大小，改小之後會重讀
        fclose(f);
        out.stamp=size^UINT64_C(0x9e3779b97f4a7c15);
        return out;
    }
    char *data=malloc((size_t)size+1);
    bool ok=data && fread(data,1,(size_t)size,f)==(size_t)size && fgetc(f)==EOF && !ferror(f);
    fclose(f);
    if (!ok) {
        free(data);
        return (zc_symbol_file){0};
    }
    data[size]=0;
    uint64_t stamp=UINT64_C(1469598103934665603)^size; // FNV-1a，內容變了 stamp 就變
    for (uint64_t i=0; i<size; ++i) {
        stamp^=(unsigned char)data[i];
        stamp*=UINT64_C(1099511628211);
    }
    free(file->data);
    file->data=data;
    out.data=data;
    out.bytes=(size_t)size;
    out.stamp=stamp;
    return out;
}

static bool load(const char *user_file, zc_settings *out, source *file) {
    if (!user_file || !out) return false;
    *out=(zc_settings){0};
    size_t prefix;
    char *path=sibling_path(user_file,"settings.json",&prefix);
    if (!path) return false;
    file->path=path;
#ifdef __linux__
    static const char old[]="/.local/share/zuin/", current[]="/.local/share/0c/";
#endif
    (void)prefix;
    out->state=read_document(path,file);
#ifdef __linux__
    if (out->state==ZC_SETTINGS_MISSING && prefix!=SIZE_MAX) {
        strcpy(path+prefix,old);
        strcat(path,"settings.json");
        out->state=read_document(path,file);
        strcpy(path+prefix,current);
        strcat(path,"settings.json");
    }
#endif
    return decode(out,out->state==ZC_SETTINGS_OK ? yyjson_doc_get_root(file->doc) : NULL);
}

bool zc_settings_read(const char *user_file, zc_settings *out) {
    source file={0};
    bool ok=load(user_file,out,&file);
    release(&file);
    return ok;
}

#ifdef _WIN32
bool zc_settings_adopt_both(const char *user_file, zc_settings_write write) {
    source file={0};
    zc_settings cfg;
    yyjson_doc *raw=NULL;
    yyjson_mut_doc *d=NULL;
    char *encoded=NULL;
    bool ok=false;
    if (!load(user_file,&cfg,&file)) goto done;
    if (cfg.state==ZC_SETTINGS_MISSING) { ok=true; goto done; }
    if (cfg.state!=ZC_SETTINGS_OK) goto done;
    json *obj=yyjson_doc_get_root(file.doc);
    if (cfg.read_only || yyjson_obj_get(obj,"input_profile")) { ok=true; goto done; }
    if (!yyjson_is_obj(obj)) goto done;
    size_t i,count;
    json *key,*value;
    bool found=false;
    yyjson_obj_foreach(obj,i,count,key,value) {
        if (!yyjson_equals_str(key,"toggle_key")) continue;
        if (!yyjson_equals_str(value,"right")) { ok=true; goto done; }
        found=true;
    }
    if (!found) { ok=true; goto done; }
    // 留住原有順序、重複欄位和大數字，不把舊版平面設定轉換成樣式。
    raw=yyjson_read(file.data,file.bytes,YYJSON_READ_NUMBER_AS_RAW);
    if (!raw || !(d=yyjson_doc_mut_copy(raw,NULL))) goto done;
    yyjson_mut_val *k,*v;
    yyjson_mut_obj_foreach(yyjson_mut_doc_get_root(d),i,count,k,v) {
        if (yyjson_mut_equals_str(k,"toggle_key")) yyjson_mut_set_str(v,"both");
        if (yyjson_mut_equals_str(k,"left_shift") && yyjson_mut_is_false(v)) yyjson_mut_set_bool(v,true);
    }
    size_t n;
    encoded=yyjson_mut_write(d,YYJSON_WRITE_PRETTY_TWO_SPACES|YYJSON_WRITE_NEWLINE_AT_END,&n);
    if (encoded) ok=write(file.path,encoded,n);
done:
    free(encoded);
    yyjson_mut_doc_free(d);
    yyjson_doc_free(raw);
    release(&file);
    return ok;
}
#endif

static bool add_profile(yyjson_mut_doc *d, yyjson_mut_val *root, json *obj, const zc_settings *cfg) {
    values v;
    if (!read_values(obj,true,&v)) return false;
    bool fresh=strcmp(cfg->profile,"legacy")!=0;
    yyjson_mut_val *profile=yyjson_mut_obj_add_obj(d,root,"input_profile");
    yyjson_mut_val *items=yyjson_mut_obj_add_arr(d,profile,"items");
    yyjson_mut_val *p=yyjson_mut_arr_add_obj(d,items);
    return p && yyjson_mut_obj_add_str(d,profile,"active",cfg->profile) &&
        yyjson_mut_obj_add_str(d,p,"id",cfg->profile) &&
        yyjson_mut_obj_add_str(d,p,"name",fresh ? ZC_PRODUCT_NAME : "我的原有設定") &&
        yyjson_mut_obj_add_bool(d,p,"builtin",fresh) &&
        yyjson_mut_obj_add_str(d,p,"source",cfg->profile) &&
        yyjson_mut_obj_add_int(d,p,"version",1) && write_profile(d,p,v,NULL,true);
}

// 呼叫端已持有 settings-write.lock。先重讀，再只修改繁簡選項，避免拿啟動時的設定蓋掉其他變更。
bool zc_settings_change(const char *user_file, bool simplified, zc_settings_write write) {
    source file={0};
    zc_settings cfg;
    yyjson_doc *raw=NULL;
    yyjson_mut_doc *d=NULL;
    char *encoded=NULL;
    bool ok=false;
    if (!load(user_file,&cfg,&file) || cfg.read_only ||
        (cfg.state!=ZC_SETTINGS_OK && cfg.state!=ZC_SETTINGS_MISSING)) goto done;
    if (cfg.engine.session.output_simplified==simplified) { ok=true; goto done; }
    json *obj=yyjson_doc_get_root(file.doc);
    if (yyjson_is_obj(obj)) {
        // 未知欄位可能是超過 double 精度的數字，照原文保留。
        raw=yyjson_read(file.data,file.bytes,YYJSON_READ_NUMBER_AS_RAW);
        if (!raw) goto done;
        d=yyjson_doc_mut_copy(raw,NULL);
    } else d=yyjson_mut_doc_new(NULL);
    if (!d) goto done;
    yyjson_mut_val *root=yyjson_mut_doc_get_root(d);
    if (!root) {
        root=yyjson_mut_obj(d);
        if (!root) goto done;
        yyjson_mut_doc_set_root(d,root);
    }
    if (!yyjson_obj_get(obj,"input_profile") && !add_profile(d,root,obj,&cfg)) goto done;
    yyjson_mut_obj_remove_key(root,"output_simplified");
    yyjson_mut_obj_remove_key(root,"schema");
    if (!yyjson_mut_obj_add_int(d,root,"schema",2) ||
        !yyjson_mut_obj_add_bool(d,root,"output_simplified",simplified)) goto done;
    size_t n;
    encoded=yyjson_mut_write(d,YYJSON_WRITE_PRETTY_TWO_SPACES|YYJSON_WRITE_NEWLINE_AT_END,&n);
    if (encoded) ok=write(file.path,encoded,n);
done:
    free(encoded);
    yyjson_mut_doc_free(d);
    yyjson_doc_free(raw);
    release(&file);
    return ok;
}

static const char *boolean(bool v) { return v ? "true" : "false"; }

bool zc_settings_info(const zc_settings *c, zc_ipc_info *out) {
    char ms[12];
    snprintf(ms,sizeof(ms),"%u",c->shift_ms);
    bool both=!strcmp(c->toggle,"both");
    return zc_ipc_info_set(out,"input_profile",c->profile) &&
        zc_ipc_info_set(out,"input_profile_fingerprint",c->fingerprint) &&
        zc_ipc_info_set(out,"selection_setting",c->neural ? "neural" : "statistical") &&
        zc_ipc_info_set(out,"left_shift",boolean(both || !strcmp(c->toggle,"left"))) &&
        zc_ipc_info_set(out,"right_shift",boolean(both || !strcmp(c->toggle,"right"))) &&
        zc_ipc_info_set(out,"toggle_key",c->toggle) &&
        zc_ipc_info_set(out,"shift_tap_ms",ms) &&
        zc_ipc_info_set(out,"mode_memory",c->engine.shared_mode ? "shared" : "native") &&
        zc_ipc_info_set(out,"start_mode",c->engine.start_english ? "english" : "zhuyin") &&
        zc_ipc_info_set(out,"caps_lock_english",boolean(c->caps_setting)) &&
        zc_ipc_info_set(out,"simplified_hotkey",boolean(c->simplified_hotkey)) &&
        zc_ipc_info_set(out,"mode_switch_hint",boolean(c->mode_hint)) &&
        zc_ipc_info_set(out,"candidate_size",c->size) &&
        zc_ipc_info_set(out,"candidate_font_size",!strcmp(c->size,"large") ? "24" :
                        !strcmp(c->size,"extra-large") ? "32" : "18") &&
        zc_ipc_info_set(out,"fuzzy",c->fuzzy) &&
        zc_ipc_info_set(out,"preview_0_2","true");
}
