#include "symbols.h"

#include <string.h>

// 與 core/session/symbols.go 同組。括號的開、閉兩列用相同索引配對。
static const char *const groups[][44]={
    {"＝", "≒", "≠", "≡", "≦", "≧", "﹦", "=", NULL},
    {"＋", "±", "﹢", "+", NULL},
    {"＠", "⊕", "⊙", "㊣", "﹫", "@", NULL},
    {"＃", "﹟", "#", NULL},
    {"＄", "€", "﹩", "￠", "￡", "￥", "$", NULL},
    {"％", "﹪", "%", NULL},
    {"＊", "×", "※", "╳", "﹡", "*", NULL},
    {"＼", "↖", "↘", "﹨", "\\", NULL},
    {"｜", "↑", "↓", "∣", "∥", "︱", "︳", "︴", "|", NULL},
    {"＜", "〈", "《", "︽", "︿", "﹤", "<", NULL},
    {"＞", "〉", "》", "︾", "﹀", "﹥", ">", NULL},
    {"「", "『", "﹁", "﹃", "“", "‘", NULL},
    {"」", "』", "﹂", "﹄", "”", "’", NULL},
    {"（", "〔", "【", "〈", "《", "［", "｛", "︵", "﹙", "︹", "︻", "﹝", "︷", "﹛", NULL},
    {"）", "〕", "】", "〉", "》", "］", "｝", "︶", "﹚", "︺", "︼", "﹞", "︸", "﹜", NULL},
    {"，", "、", "﹐", "､", NULL},
    {"。", "．", "｡", "⋯", "…", NULL},
    {"？", "！", "﹖", "﹗", "／", "/", NULL},
    {"：", "；", "﹕", "﹔", "︰", NULL},
    {"～", "〜", "—", "–", "－", "﹋", "﹌", NULL},
    {"＆", "&", "﹠", NULL},
    {"——", "—", "―", "─", "－", "＿", "←", "→", "_", "…", "‥", "–", "￣", "¯", "ˍ", "╴", "﹉", "﹊", NULL},
    {"……", "⋯⋯", "…", "⋯", "︿", "^", "‥", NULL},
    {"←", "→", "↑", "↓", NULL},
    {"ㄅ", "ㄆ", "ㄇ", "ㄈ", "ㄉ", "ㄊ", "ㄋ", "ㄌ", "ㄍ", "ㄎ", "ㄏ", "ㄐ", "ㄑ", "ㄒ", "ㄓ", "ㄔ", "ㄕ", "ㄖ", "ㄗ", "ㄘ", "ㄙ", "ㄧ", "ㄨ", "ㄩ", "ㄚ", "ㄛ", "ㄜ", "ㄝ", "ㄞ", "ㄟ", "ㄠ", "ㄡ", "ㄢ", "ㄣ", "ㄤ", "ㄥ", "ㄦ", "ˉ", "ˊ", "ˇ", "ˋ", "˙", NULL},
};

static size_t index_in(const char *const *group, const char *symbol) {
    for (size_t j=0; group[j]; ++j)
        if (!strcmp(group[j],symbol)) return j;
    return SIZE_MAX;
}

const char *const *zc_symbol_group(const char *symbol) {
    if (!strcmp(symbol,"–")) symbol="～";
    for (size_t i=sizeof(groups)/sizeof(*groups); i; --i)
        if (index_in(groups[i-1],symbol)!=SIZE_MAX) return groups[i-1];
    return NULL;
}

int zc_bracket(const char *symbol, const char **partner) {
    if (!*symbol) return 0;
    for (size_t i=0; i<4; ++i) {
        size_t j=index_in(groups[11+i],symbol);
        if (j==SIZE_MAX) continue;
        if (partner) *partner=groups[11+(i^1)][j];
        int family=(int)(i/2)+1;
        return i%2 ? -family : family;
    }
    return 0;
}
