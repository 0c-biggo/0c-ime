package releasenotes

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// 0.2.18 以前 51 版公開摘要實際用過的平台前綴寫法（官網清單 2026-12-13 的內容），每一種都要認得。
func TestClassifyKnowsEveryPrefixThatWasPublished(t *testing.T) {
	cases := []struct {
		item string
		want []Term
		body string
	}{
		{"Windows：組字中靈犀的引擎一時沒有回應時，按的鍵會直接交給程式。", []Term{{Windows, ""}}, "組字中靈犀的引擎一時沒有回應時，按的鍵會直接交給程式。"},
		{"macOS：「中英切換」頁多了「切換中英時在游標旁提示」。", []Term{{MacOS, ""}}, "「中英切換」頁多了「切換中英時在游標旁提示」。"},
		{"Mac：用 Parsec 這類遠端桌面連進來時，單按 Shift 可以切換中英了。", []Term{{MacOS, ""}}, "用 Parsec 這類遠端桌面連進來時，單按 Shift 可以切換中英了。"},
		{"Linux：KDE Plasma Wayland 上用 Chrome 時，推薦網址不會再被刪掉。", []Term{{Linux, ""}}, "KDE Plasma Wayland 上用 Chrome 時，推薦網址不會再被刪掉。"},
		{"Windows、Linux：設定程式的「鍵盤」新增「Caps Lock 開著時直接打英文」。", []Term{{Windows, ""}, {Linux, ""}}, "設定程式的「鍵盤」新增「Caps Lock 開著時直接打英文」。"},
		{"Linux、Windows：打字中按 Ctrl+Enter 時，先送出打好的字。", []Term{{Linux, ""}, {Windows, ""}}, "打字中按 Ctrl+Enter 時，先送出打好的字。"},
		{"Linux／Windows：游標在句尾時按 ↓ 可以選整個詞。", []Term{{Linux, ""}, {Windows, ""}}, "游標在句尾時按 ↓ 可以選整個詞。"},
		{"macOS、Windows：設定程式「選字」頁多了「候選字大小」。", []Term{{MacOS, ""}, {Windows, ""}}, "設定程式「選字」頁多了「候選字大小」。"},
		{"Windows 與 Mac：按 Tab 接受的補全提示改成跟候選字一樣大。", []Term{{Windows, ""}, {MacOS, ""}}, "按 Tab 接受的補全提示改成跟候選字一樣大。"},
		{"Linux（IBus）：在 VS Code 的終端機裡快速打字時，同一段字不再出現兩次。", []Term{{Linux, "IBus"}}, "在 VS Code 的終端機裡快速打字時，同一段字不再出現兩次。"},
		{"Linux（Fcitx5）：應用程式不在視窗裡顯示組字時，提示改顯示在另一行。", []Term{{Linux, "Fcitx5"}}, "應用程式不在視窗裡顯示組字時，提示改顯示在另一行。"},
		{"Linux（GNOME、IBus）：平板模式下，畫面不再每 5 秒卡一下。", []Term{{Linux, "GNOME、IBus"}}, "平板模式下，畫面不再每 5 秒卡一下。"},
		{"Mac（macOS 15 以上）：自動更新裝好新版後不必再登出。", []Term{{MacOS, "macOS 15 以上"}}, "自動更新裝好新版後不必再登出。"},
		{"Linux KDE Plasma（Wayland）：更新之後原生 Wayland 程式打不了中文的問題修好了。", []Term{{Linux, "KDE Plasma（Wayland）"}}, "更新之後原生 Wayland 程式打不了中文的問題修好了。"},
		{"Linux GNOME：修正組字中開選單重複提交。", []Term{{Linux, "GNOME"}}, "修正組字中開選單重複提交。"},
		{"Linux 系統安裝：新使用者也能在設定程式切換、複製輸入習慣。", []Term{{Linux, "系統安裝"}}, "新使用者也能在設定程式切換、複製輸入習慣。"},
	}
	for _, c := range cases {
		got := Classify(c.item)
		if !reflect.DeepEqual(got.Terms, c.want) || got.Body != c.body {
			t.Errorf("%s\n got  %+v %q\n want %+v %q", c.item, got.Terms, got.Body, c.want, c.body)
		}
	}
}

// 沒有平台前綴的、冒號在句子或引號裡的、只是提到平台的，都是所有系統的項目，原文不動。
func TestClassifyLeavesGeneralItemsAlone(t *testing.T) {
	for _, item := range []string{
		"只打 ㄋㄚˇ 現在是「哪」（以前是「那」）。",
		"中英混打：打得快時，韻母鍵比聲母鍵早一步按到，不再變成數字加另一個字。",
		"設定程式：選了內建輸入習慣後，直接改被它固定的項目，會自動複製一份。",
		"Windows、Mac 選單與設定程式的「自動更新」改叫「更新方式：自動（建議）／下載後詢問／手動檢查」，原本的選擇不變。",
		"修正 Linux 登入後黑畫面最長五分鐘：登入時只做本機工作。",
		"macOS 提供雙擊安裝的 .pkg：依畫面安裝即可。",
		"新增「靈犀注音設定」設定程式（Linux、macOS、Windows）：從輸入法選單最上方的「設定…」開啟。",
		"Windows 的候選窗字型跟著系統設定。",
		"Macintosh：不是平台名稱。",
		"Windows11：沒有空白也不算。",
		"Linux：",
		"Linux（）：空的括號。",
		"Linux（" + strings.Repeat("很", 31) + "）：括號裡太長。",
		"Linux 發行版套件：沒加括號的新限定詞。",
		"Intel Mac：平台名稱前面有別的字。",
		"Windows；Linux：不認得的分隔。",
		"",
	} {
		if got := Classify(item); len(got.Terms) != 0 || got.Body != item {
			t.Errorf("%q 應該是通用項目，得到 %+v", item, got)
		}
	}
}

// 寫法的寬容度：大小寫、半形冒號與括號、空白、同一個平台寫兩次。
func TestClassifyAcceptsHarmlessVariants(t *testing.T) {
	cases := map[string][]Term{
		"windows：小寫":                   {{Windows, ""}},
		"MACOS：大寫":                     {{MacOS, ""}},
		"Linux: 半形冒號":                  {{Linux, ""}},
		"Linux (IBus)：半形括號":            {{Linux, "IBus"}},
		"Windows / macOS：斜線":           {{Windows, ""}, {MacOS, ""}},
		"Windows 和 Linux：和":            {{Windows, ""}, {Linux, ""}},
		"Windows及Linux：及":              {{Windows, ""}, {Linux, ""}},
		"Mac、macOS：重複":                 {{MacOS, ""}},
		"Windows、Linux（Fcitx5）、Mac：三個": {{Windows, ""}, {Linux, "Fcitx5"}, {MacOS, ""}},
	}
	for item, want := range cases {
		if got := Classify(item); !reflect.DeepEqual(got.Terms, want) {
			t.Errorf("%q 得到 %+v，應該是 %+v", item, got.Terms, want)
		}
	}
}

// 分組與顯示的字：通用項目照原文；這個系統的項目去掉平台名稱、只留限定詞；別的系統的不列。
func TestScopeForGroupsAndStripsThePlatformName(t *testing.T) {
	cases := []struct {
		item, goos, text string
		system, show     bool
	}{
		{"只打 ㄋㄚˇ 現在是「哪」。", Linux, "只打 ㄋㄚˇ 現在是「哪」。", false, true},
		{"Windows：組字中按鍵會直接交給程式。", Windows, "組字中按鍵會直接交給程式。", true, true},
		{"Windows：組字中按鍵會直接交給程式。", Linux, "", false, false},
		{"Mac：單按 Shift 可以切換中英了。", MacOS, "單按 Shift 可以切換中英了。", true, true},
		{"Windows、Linux：新增「Caps Lock 開著時直接打英文」。", Linux, "新增「Caps Lock 開著時直接打英文」。", true, true},
		{"Windows、Linux：新增「Caps Lock 開著時直接打英文」。", MacOS, "", false, false},
		{"Linux（IBus）：同一段字不再出現兩次。", Linux, "IBus：同一段字不再出現兩次。", true, true},
		{"Linux KDE Plasma（Wayland）：打不了中文的問題修好了。", Linux, "KDE Plasma（Wayland）：打不了中文的問題修好了。", true, true},
		{"Linux（Fcitx5）、Windows：提示改顯示在另一行。", Windows, "提示改顯示在另一行。", true, true},
		{"Linux（Fcitx5）、Windows：提示改顯示在另一行。", Linux, "Fcitx5：提示改顯示在另一行。", true, true},
		{"Windows：只有 Windows。", "freebsd", "", false, false},
		{"都有的項目。", "freebsd", "都有的項目。", false, true},
	}
	for _, c := range cases {
		text, system, show := Classify(c.item).For(c.goos)
		if text != c.text || system != c.system || show != c.show {
			t.Errorf("%q 在 %s：得到 (%q, %v, %v)，應該是 (%q, %v, %v)", c.item, c.goos, text, system, show, c.text, c.system, c.show)
		}
	}
}

func TestSystemName(t *testing.T) {
	for goos, want := range map[string]string{"windows": "Windows", "darwin": "macOS", "linux": "Linux", "freebsd": ""} {
		if got := SystemName(goos); got != want {
			t.Errorf("%s：%q，應該是 %q", goos, got, want)
		}
	}
}

// 發布檢查：開頭像平台前綴、卻不是認得的寫法就擋下；LintFrom 以前的版本不檢查；太長、太多項也擋。
func TestLintBlocksUnknownPlatformPrefixes(t *testing.T) {
	bad := []string{
		"Linux 發行版套件：神經模型不再需要系統的 python3。",
		"Intel Mac：選字快了一倍。",
		"Windows 11：工作列圖示換了。",
		"Windows 版：候選窗可以拖曳。",
		"GNOME：平板模式不再卡。",
		"修正 Wayland 下候選窗位置：跟著游標。",
		"Windows；Linux：不認得的分隔。",
		"MacOS 與 Win11：混著寫。",
		"Linux（）：空的括號。",
		"Fcitx5: 半形冒號也算。",
	}
	good := []string{
		"Linux（發行版套件）：神經模型不再需要系統的 python3。",
		"macOS（Intel）：選字快了一倍。",
		"Windows：工作列圖示換了。",
		"Windows、macOS：候選窗可以拖曳。",
		"候選窗可以拖曳；Windows 與 Linux 的位置會記住。",
		"設定程式：更新頁列出新版內容。",
		"Windows、Mac 選單的「自動更新」改叫「更新方式：自動（建議）」。",
		"在 Linux 上，Ctrl＋空白切換輸入法：這句的冒號前面有逗號。",
		"用 Macro 鍵的人：不是 Mac。",
		"開「不打聲調也能選字」時，只打一個字的注音、不打聲調，第一個字改照這個字平常出現的次數排（這句很長，冒號在很後面，而且前面有 Windows 這個字也沒關係）：例子。",
	}
	for _, item := range bad {
		if got := Lint([]Entry{{Version: "0.2.19", Items: []string{item}}}); len(got) != 1 {
			t.Errorf("%q 應該被擋下，得到 %v", item, got)
		}
		if got := Lint([]Entry{{Version: "未發布", Items: []string{item}}}); len(got) != 1 {
			t.Errorf("未發布的 %q 應該被擋下，得到 %v", item, got)
		}
		if got := Lint([]Entry{{Version: "0.2.18", Items: []string{item}}}); len(got) != 0 {
			t.Errorf("%s 以前的版本不檢查，%q 卻被擋下：%v", LintFrom, item, got)
		}
	}
	for _, item := range good {
		if got := Lint([]Entry{{Version: "0.3.0", Items: []string{item}}}); len(got) != 0 {
			t.Errorf("%q 不該被擋下：%v", item, got)
		}
	}
	long := strings.Repeat("字", MaxItemRunes+1)
	if got := Lint([]Entry{{Version: "0.2.19", Items: []string{long}}}); len(got) != 1 || !strings.Contains(got[0].Reason, "最多顯示") {
		t.Errorf("超過字數上限應該被擋下：%v", got)
	}
	if got := Lint([]Entry{{Version: "0.2.19", Items: []string{strings.Repeat("字", MaxItemRunes)}}}); len(got) != 0 {
		t.Errorf("剛好在上限內不該被擋下：%v", got)
	}
	many := make([]string, MaxItems+1)
	for i := range many {
		many[i] = "一項。"
	}
	if got := Lint([]Entry{{Version: "0.2.19", Items: many}}); len(got) != 1 || !strings.Contains(got[0].Reason, "超過") {
		t.Errorf("超過項數上限應該被擋下：%v", got)
	}
}

// repo 的 CHANGELOG.md：每一版公開摘要的項目照規則分一次。認得的前綴寫法要正好是下面這幾種（多了表示有人寫了新的
// 寫法而規則也認得，補進清單即可；規則改壞了認不得舊寫法時這裡會少）。像前綴卻認不得的只能是 LintFrom 以前
// 已經發布的那幾項，新的會被 Lint 擋下（scripts/test_release.py 另外用 0c-release notes-lint 檢查一次）。
func TestRepositoryChangelogPrefixes(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Skip("沒有 CHANGELOG.md：", err)
	}
	recognized := map[string]bool{}
	var unknown []string
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			section = ""
		case strings.HasPrefix(line, "### "):
			section = strings.TrimSpace(line)
		case section == "### 公開摘要" && strings.HasPrefix(line, "- "):
			item := strings.TrimSpace(line[2:])
			scope := Classify(item)
			if len(scope.Terms) > 0 {
				recognized[strings.TrimSuffix(strings.TrimSuffix(item, scope.Body), "：")] = true
			} else if looksLikePlatformPrefix(item) {
				head, _, _ := strings.Cut(item, "：")
				unknown = append(unknown, head)
			}
		}
	}
	var got []string
	for prefix := range recognized {
		got = append(got, prefix)
	}
	sort.Strings(got)
	want := []string{
		"Linux", "Linux GNOME", "Linux KDE Plasma（Wayland）", "Linux 系統安裝", "Linux、Windows", "Linux／Windows",
		"Linux（Fcitx5）", "Linux（GNOME、IBus）", "Linux（IBus）", "Linux（發行版套件）",
		"Mac", "Mac（macOS 15 以上）", "Windows", "Windows 與 Mac", "Windows、Linux", "macOS", "macOS、Windows",
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CHANGELOG 公開摘要裡認得的平台前綴\n got  %q\n want %q", got, want)
	}
	// 已經發布、不回頭改的項目：都提到平台，但前綴是一句話，照通用項目列。
	wantUnknown := []string{"macOS 提供雙擊安裝的 .pkg", "修正 Linux 登入後黑畫面最長五分鐘"}
	sort.Strings(unknown)
	sort.Strings(wantUnknown)
	if !reflect.DeepEqual(unknown, wantUnknown) {
		t.Errorf("像平台前綴卻認不得的項目\n got  %q\n want %q", unknown, wantUnknown)
	}
}
