#ifndef ZC_ROOTS_H
#define ZC_ROOTS_H

#include "lexicon.h"

// 字根碼借用 zc_syllable 存放，一格一個字，內容是按鍵：速成、倉頡是小寫字母，使用者匯入的碼表還可以有數字與標點。
// 詞庫把每個字的讀音換成字根碼，查詞、整句解碼和手選就能沿用注音的程式。
enum {
    ZC_ROOT_KEYS=10, // 一個碼最多幾鍵，匯入時擋下更長的（internal/tables）
    ZC_ROOT_NAME=15, // 一個字根名稱最多幾個位元組
    ZC_ROOT_TEXT=ZC_ROOT_NAME*ZC_ROOT_KEYS+1,
    ZC_ROOT_ANY='*' // 忘記的字根，代表零到多鍵
};
bool zc_root_key_valid(char c); // 可以當字根的按鍵：大寫以外的可見 ASCII
bool zc_root_code(const zc_syllable *s);
// 解碼輸入可以是注音或字根碼。同一份詞庫只會有其中一種。
bool zc_reading_token(const zc_syllable *s);

// 一份碼表：內建的行列、大易，或使用者匯入的。碼的每一鍵各是一個讀音，prw 只表示同碼的順序。
// space 以後的欄位只有內建碼表會設定，意義見 docs/zigen-tables.md。
typedef struct {
    const zc_lexicon *lex;
    char keys[95], select[11]; // select 的第一格可以是空白，表示空白選第一個字、其他選字鍵按過空白才有效
    char names['~'-'!'+1][ZC_ROOT_NAME+1]; // 以按鍵減 '!' 為索引，空字串表示沒有名稱
    unsigned longest;
    // 按空白時：送出第一個字；或只有一個字才送，同碼的字留著給使用者選；或再加上不只一頁時空白翻頁。
    enum { ZC_SPACE_SEND, ZC_SPACE_LIST, ZC_SPACE_PAGE } space;
    char quick; // 行列的簡碼在詞庫裡是這個字元加上碼，第幾格用 prw=1/格號
    char symbols[11]; // 碼裡有這些鍵的是符號，列出後直接選字
    char direct[8]; // 沒在打字時直接送出的鍵；詞庫裡第一個是標點，第二個是地址
} zc_table;
bool zc_table_begins(const zc_table *t, const char *code, size_t n); // 有沒有以 code 開頭的碼
bool zc_table_root(const zc_table *t, char key); // key 可以當第一碼：內建碼表另外看有沒有這種碼，行列的數字就沒有
// 把還沒收成字的碼顯示成字根，例如倉頡 op 顯示「人心」。table 為 NULL 時是倉頡的字根。
const char *zc_root_preview(const zc_table *table, const char *keys, char out[ZC_ROOT_TEXT]);
#endif
