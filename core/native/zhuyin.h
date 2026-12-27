#ifndef ZC_ZHUYIN_H
#define ZC_ZHUYIN_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef enum { ZC_STANDARD, ZC_ETEN, ZC_HSU, ZC_PINYIN, ZC_XIAOHE } zc_layout;
typedef enum { ZC_NONE, ZC_INITIAL, ZC_MEDIAL, ZC_FINAL, ZC_TONE } zc_class;

// 三個注音符號（各 3 bytes）、聲調（2 bytes）與結尾 NUL。
typedef struct { char text[12]; } zc_syllable;
typedef struct { uint16_t initial, medial, final; } zc_base;

// 每個輸入框各自持有，初值 {0}，不可淺複製。更換排列前先 reset。
// 只有許氏需要保留按鍵歷史，reset 後可重用空間。
typedef struct {
    zc_base base;
    zc_base *undo;
    size_t depth, capacity;
} zc_composer;

zc_class zc_class_of(uint32_t symbol);
// 檢查 UTF-8 與正規音節結構，與 zhuyin.Syllable.Valid 相同，不限制實際音節清單。
bool zc_valid(const zc_syllable *s);
// 除了結構，也核對國語音節表。
bool zc_legal(const zc_syllable *s);
bool zc_legal_prefix(const zc_syllable *s);

// 標準與倚天的一鍵一符號對照。其他排列或非注音鍵回傳 0。
uint16_t zc_fixed_symbol(zc_layout layout, uint32_t key);
// 許氏同鍵的兩個讀音，預設讀音在前。沒有歧義時不寫 out。
bool zc_readings(zc_layout layout, const zc_syllable *s, zc_syllable out[2]);
typedef struct {
    zc_syllable reading;
    double cost;
} zc_hypothesis;

// 原音加一次增刪或替換。兩符號時至多有三個插入位置和兩個替換位置。
enum { ZC_SYMBOL_READINGS=1+3+5*37 };
size_t zc_symbol_readings(zc_syllable y, zc_hypothesis out[ZC_SYMBOL_READINGS]);

enum {
    ZC_Z_ZH=1, ZC_C_CH=2, ZC_S_SH=4, ZC_EN_ENG=8,
    ZC_MAX_READINGS=21 // 五聲各自最多四種聲韻組合，另保留許氏同鍵讀音
};
// 讀音依原音、許氏同鍵讀音、模糊音排列。untoned 展開五聲，fuzzy 是上列配對的位元遮罩。
// 只展開假設，是否自動套用近音由呼叫端決定。無效輸入回傳 0。
size_t zc_expand(zc_layout layout, zc_syllable s, bool untoned, unsigned fuzzy,
                 zc_hypothesis out[ZC_MAX_READINGS]);
zc_syllable zc_pending(const zc_composer *c);
void zc_reset(zc_composer *c);
void zc_destroy(zc_composer *c);
bool zc_backspace(zc_composer *c);

typedef enum { ZC_IGNORED, ZC_PENDING, ZC_COMPLETE, ZC_NO_MEMORY } zc_status;
typedef struct {
    zc_status status;
    uint32_t symbol;
    zc_syllable done;
} zc_step;

// 觸控鍵直接送注音碼位，不經實體鍵盤的鍵位轉換。
zc_step zc_symbol(zc_composer *c, uint32_t symbol);
// key 是實際按鍵字元。空暫存時聲調鍵不完成音節，交回上層判斷。
// COMPLETE 回傳含許氏收尾修正的讀音，原狀態不變。接受才呼叫 zc_reset，
// 聲調被拒絕時保留原注音和退格歷史（#300）。
zc_step zc_press(zc_composer *c, zc_layout layout, uint32_t key);
bool zc_phonetic_key(zc_layout layout, uint32_t key);
const char *zc_punct(zc_layout layout, uint32_t key);

#endif
