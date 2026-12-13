/* x86 把 qsel.c 編兩份（一般 C 與 AVX2＋FMA），qsel_dispatch.c 依 CPU 選一份。
 * 每一份以 -DQSEL_VARIANT=<名稱> 編譯，對外的函式加上前綴，例如 qsel_avx2_open。 */
#ifndef QSEL_VARIANT_H
#define QSEL_VARIANT_H
#define QSEL_CAT2(a, b) a##b
#define QSEL_CAT(a, b) QSEL_CAT2(a, b)
#define QSEL_V(name) QSEL_CAT(QSEL_CAT(qsel_, QSEL_VARIANT), QSEL_CAT(_, name))
#define qsel_open QSEL_V(open)
#define qsel_close QSEL_V(close)
#define qsel_score QSEL_V(score)
#define qsel_score_packed QSEL_V(score_packed)
#define qsel_punct QSEL_V(punct)
#define qsel_kind QSEL_V(kind)
#define qsel_classes QSEL_V(classes)
#define qsel_workspace_bytes QSEL_V(workspace_bytes)
#define qsel_release_pages QSEL_V(release_pages)
#define qsel_set_prefix_cache QSEL_V(set_prefix_cache)
#define qsel_prefix_info QSEL_V(prefix_info)
#define qsel_strerror QSEL_V(strerror)
#endif
