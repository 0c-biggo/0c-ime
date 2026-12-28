// 輸入面板的顯示規則：兩條提示列的內容與組字分段的樣式。不需要 Fcitx。
#pragma once

#include <string>
#include <vector>

#include "session.h"

namespace zuin {

struct PanelAux {
    std::string up, down; // Fcitx 的 auxUp、auxDown
};

// 組字分段的顯示樣式，對應 Fcitx 的 TextFormatFlag。
struct PreeditStyle {
    bool underline = true, bold = false, italic = false, highlight = false;
};

inline PreeditStyle preeditStyle(const std::string &style) {
    PreeditStyle out;
    if (style == "locked") { out.bold = true; }         // 使用者選過的字
    else if (style == "corrected") { out.italic = true; } // 自動修正：以不同樣式標示
    // Shift＋←／→ 標示要加入詞庫的範圍（#123）：反白，與一般組字的底線一眼分得出來。
    // classicui／kimpanel 畫成選取色，GTK／Qt 前端轉成反白的前景與背景色；GTK3 的選取色就是反白色，
    // 跟滑鼠選取只差一條底線，所以範圍前後另加【】（見 preeditLayout）。
    else if (style == "marked") { out.highlight = true; }
    // 按空白會組成中文的數字（reading，#162）：Fcitx5 的組字格式沒有顏色，畫不出灰字，
    // 照一般組字畫底線；讀音畫在提示列（見 panelAux）。
    return out;
}

// 組字的一段。display 為 true 的是只顯示、不屬於組字文字的記號；unfinished 是未打完的注音（#322）。
// 兩者都標 Fcitx 的 DontCommit（dontCommit()）：失焦時 Fcitx 或應用程式自己照畫面提交組字，也不會把它們帶進文件，
// 送出的文字與核心 commit 請求送出的一樣。
struct PreeditRun {
    std::string text;
    PreeditStyle style;
    bool display = false;
    bool unfinished = false;
    bool dontCommit() const { return display || unfinished; }
};

struct PreeditLayout {
    std::vector<PreeditRun> runs;
    int cursor = 0; // 在所有 runs 接起來的文字中的 UTF-8 位元組位置
};

// 組字分段加上加詞標示的【】：Fcitx5 只能要求反白，不能指定顏色，GTK3 把反白畫成程式的選取色，
// 標示看起來就像選取了文字（2026-10-18 使用者在 A/B 截圖中選定括號）。游標照舊停在範圍外側：
// 範圍左端的游標在【之前，右端的在】之後。
// cursor 是游標在原本組字（segments 接起來）中的 UTF-8 位元組位置（Snapshot::cursorByte）。
// bell（快照的 bell，#300 打錯注音時提示）：按了聲調但讀音沒有字，Fcitx5 沒有統一的提示音，停住的注音（pending）反白，
// 下一個快照就恢復成一般的底線。
inline PreeditLayout preeditLayout(const std::vector<Segment> &segments, int cursor, bool bell = false) {
    static const std::string open = "【", close = "】";
    PreeditLayout out;
    int at = 0, shift = 0;
    const auto marked = [&](size_t i) { return i < segments.size() && segments[i].style == "marked"; };
    for (size_t i = 0; i < segments.size(); ++i) {
        const auto &g = segments[i];
        if (marked(i) && (i == 0 || !marked(i - 1))) {
            out.runs.push_back({open, PreeditStyle{}, true});
            if (cursor > at) { shift += static_cast<int>(open.size()); }
        }
        auto style = preeditStyle(g.style);
        if (bell && g.style == "pending") { style.highlight = true; }
        out.runs.push_back({g.text, style, false, g.unfinished});
        at += static_cast<int>(g.text.size());
        if (marked(i) && !marked(i + 1)) {
            out.runs.push_back({close, PreeditStyle{}, true});
            if (cursor >= at) { shift += static_cast<int>(close.size()); }
        }
    }
    out.cursor = cursor + shift;
    return out;
}

// 提示（通知、Tab 補全、候選標題）與頁碼要放哪一列。Fcitx5 的 classicui 與 kimpanel 都把 auxUp 直接接在面板組字前面，
// 畫成同一列；auxDown 自成一列，在組字之下、候選之上。應用程式自己畫組字（clientPreedit）時面板第一列只有 auxUp，
// 提示照舊放在那裡；組字畫在面板上時提示改放 auxDown，免得與組字擠成「[Tab] 側刺 → 冊次側刺」（#136），
// 頁碼則接在同一列後面。
// 通知（例如候選窗的 Shift＋Delete 之後「已從詞庫刪除：…」）是使用者剛做的動作的回饋，只出現在這一次快照，
// 優先於候選標題；標題在下一個按鍵就回來。兩者擠在同一列會太長，kimpanel 也會截斷。
// 讀音提示（中英混打時數字按空白會組成的注音，#162）只有讀音本身（ㄉㄢ），畫在游標旁的提示列，跟常見注音輸入法在數字下方附注音一樣短；
// 通知優先，補全提示在後（兩者跟讀音提示實際上不會同時出現；開候選時核心不送讀音提示）。
inline PanelAux panelAux(const Snapshot &snap, bool clientPreedit) {
    std::string hint;
    if (!snap.notices.empty()) {
        hint = snap.notices.front();
    } else if (!snap.readingHint.empty()) {
        hint = snap.readingHint;
    } else if (!snap.suggestion.empty()) { // 補全與改字提示：在提示列顯示，不塞進應用程式的組字區
        hint = (snap.suggestionRight ? "[→] " : "[Tab] ") + snap.suggestion;
    }
    std::string page;
    if (!snap.candidates.empty()) {
        if (snap.notices.empty() && !snap.candidateTitle.empty()) {
            hint = snap.preview && !hint.empty() ? hint + "　" + snap.candidateTitle : snap.candidateTitle;
        }
        if (snap.pages > 1) { page = std::to_string(snap.page + 1) + "/" + std::to_string(snap.pages); }
    }
    if (clientPreedit) { return {hint, page}; }
    if (hint.empty() || page.empty()) { return {"", hint + page}; }
    return {"", hint + "　" + page};
}

// 候選的鍵標。classicui 與 kimpanel 把鍵標直接接在候選前面、用比例字型畫，字母的寬度不同（w 寬、f 窄），
// 數字在有些字型也不等寬（GNOME 的 Adwaita Sans 的 1 較窄），上下列的候選就對不齊（#458）。
// 直向排列一律用全形字，每個都是一個中文字寬；橫排不必上下對齊，照舊「1. 」「q. 」。空的鍵標（英文補字、大易按空白之前）不畫。
// 大易的空白鍵「␣」本來就不是 ASCII，直向時同樣不加點。
inline std::vector<std::string> candidateLabels(const std::vector<std::string> &keys, bool horizontal) {
    std::vector<std::string> out;
    for (const auto &key : keys) {
        if (!horizontal && key.size() == 1 && key[0] > ' ' && key[0] <= '~') {
            const unsigned code = 0xFF00u + static_cast<unsigned>(key[0]) - 0x20u; // U+FF01–FF5E
            out.push_back({static_cast<char>(0xE0u | code >> 12), static_cast<char>(0x80u | (code >> 6 & 0x3Fu)),
                           static_cast<char>(0x80u | (code & 0x3Fu)), ' '});
        } else if (!horizontal && key.size() > 1) {
            out.push_back(key + " ");
        } else {
            out.push_back(key.empty() ? std::string() : key + ". ");
        }
    }
    return out;
}

// 送出文字前要不要先清掉應用程式畫的組字：網址欄位（Fcitx 的 CapabilityFlag::Url）正顯示組字時要。
//
// Chrome 網址列在送出的文字後面補上推薦網址並選取它。KWin 送出文字時一併送空組字（text-input-v3 的
// preedit_string(nil)＋commit_string＋done），Chromium 先插入文字、補上推薦，再把組字從原本的「ant」改成空的；
// 這時沒有組字又有選取，它刻意用空組字刪掉選取（InputMethodAuraLinux::UpdateCompositionIfTextSelected，b/223500609），
// 推薦網址就不見了，再按 Enter 只會搜尋打的字。先送一次空組字，送出文字時組字已經是空的，沒有改變，Chromium 不再處理組字，
// 推薦留著。Windows 的 TSF 結束組字不經過這一步，沒有這個問題。
//
// 只限網址欄位：先清組字再提交，Chromium 把它當成組字取消、之後一般的文字輸入，xterm.js 這類終端機會把同一段字送兩次
// （cmd/0c-ibus/engine.go 的 render）；終端機不會是網址欄位。組字畫在輸入法面板上（沒有 clientPreedit）時不必。
//
// 副作用：網頁的 <input type=url> 也帶 Url 旗標（Chromium 把它當成 text-input-v3 的 purpose=url），一樣走這條。網頁看到的是
// 組字先被取消（先一筆 input，inputType=deleteContentBackward，這時欄位的值是空的；compositionend 的 data 是空字串），再來一筆
// 不屬於組字的一般輸入（input，inputType=insertText）；一般表單最後的欄位內容相同，每次 input 都檢查或即時搜尋的網頁會先看到一次空值。自己攔組字事件、靠 compositionend 取字的網頁編輯器，理論上可能漏字或跟其他欄位行為不同（沒有實際回報）。
// X11 的 Chrome（GTK 路徑不設 input purpose）與 XIM 沒有 Url 旗標，不會走這條，也修不到；KWin 自己代送的提交（失焦、點擊）仍會刪推薦。
inline bool clearPreeditBeforeCommit(bool clientPreedit, bool urlField, bool preeditShown) {
    return clientPreedit && urlField && preeditShown;
}

} // namespace zuin
