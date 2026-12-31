package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// #396：「候選字大小」預設標準，舊設定檔沒有欄位時也是；三級可以存、讀回，讀不懂的值退回標準並保留原文。
// 只有 macOS、Windows 有這一項（Linux 的候選窗由 Fcitx5／IBus 畫）。
func TestCandidateSizeDefaultsStandardAndPersists(t *testing.T) {
	if !CandidateSizeSetting("darwin") || !CandidateSizeSetting("windows") || CandidateSizeSetting("linux") {
		t.Fatal("只有 macOS、Windows 有這一項")
	}
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || s.CandidateSize != SizeStandard {
		t.Fatalf("預設標準：%+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"selection":"statistical","candidate_layout":"grid","future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || s.CandidateSize != SizeStandard || s.ReadOnly() {
		t.Fatalf("舊設定檔沒有這個欄位時是標準：%+v %v", s, err)
	}
	for _, size := range []string{SizeExtraLarge, SizeLarge, SizeStandard, SizeExtraLarge} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("candidate-size", size); CandidateSizeSetting(runtime.GOOS) && err != nil {
			t.Fatal(err)
		}
		s.CandidateSize = size // Linux 上 Set 回未知的設定；檔案的讀寫三個平台都一樣
		s.forget("candidate_size")
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.CandidateSize != size || back.Selection != Statistical || back.CandidateLayout != "grid" {
			t.Fatalf("重新讀取：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"candidate_size": "`+size+`"`) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
	}
	for _, raw := range []string{`"huge"`, `32`, `true`} {
		if err := os.WriteFile(path, []byte(`{"schema":1,"candidate_size":`+raw+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.CandidateSize != SizeStandard {
			t.Fatalf("讀不懂的值 %s 退回標準：%+v %v", raw, s, err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"candidate_size": `+raw) {
			t.Fatalf("讀不懂的原值應保留：%s", b)
		}
	}
}

// 字級：標準維持 0.2.16 以前寫死的 18（既有使用者看到的不變），特大到 32；不認得的值當標準。
func TestCandidateFontSizeLevels(t *testing.T) {
	want := map[string]int{SizeStandard: 18, SizeLarge: 24, SizeExtraLarge: 32, "": 18, "huge": 18}
	for size, pt := range want {
		if got := CandidateFontSize(size); got != pt {
			t.Errorf("%q：%d，應是 %d", size, got, pt)
		}
	}
	prev := 0
	for _, size := range CandidateSizes {
		if CandidateFontSize(size) <= prev {
			t.Fatalf("選項要由小到大：%v", CandidateSizes)
		}
		prev = CandidateFontSize(size)
	}
}

// 設定程式與 0c-update 只在 macOS、Windows 列出這一項，排在最後的平台限定項目後面（0c-update 列出的順序與舊版相同）；
// 選項名稱白話，不因其他設定停用，也不屬於輸入習慣風格（換風格不會改字級）。
func TestCandidateSizeItemOnlyOnMacAndWindows(t *testing.T) {
	for _, it := range Default().itemsOn("linux") {
		if it.Key == "candidate-size" {
			t.Fatal("Linux 不該有這一項")
		}
	}
	for _, goos := range []string{"darwin", "windows"} {
		s := Default()
		s.CandidateSize = SizeLarge
		s.CandidateLayout = "grid"
		items := s.itemsOn(goos)
		found := false
		for i, it := range items {
			if it.Key != "candidate-size" {
				continue
			}
			found = true
			labels := it.ValueLabels
			if it.Value != SizeLarge || it.Default != SizeStandard || it.Label != "候選字大小" || it.Disabled || it.Locked ||
				strings.Join(it.Values, ",") != "standard,large,extra-large" ||
				labels[SizeStandard] != "標準" || labels[SizeLarge] != "大" || labels[SizeExtraLarge] != "特大" ||
				it.HelpURL != HelpBase+"#candidate-size" || len(it.Keywords) == 0 || strings.HasPrefix(items[i-1].Key, "fuzzy-") {
				t.Fatalf("%s 的項目：%+v（前一項 %s）", goos, it, items[i-1].Key)
			}
		}
		if !found {
			t.Fatalf("%s 的設定程式看不到候選字大小", goos)
		}
	}
	for _, key := range profileKeys {
		if key == "candidate-size" {
			t.Fatal("候選字大小不屬於輸入習慣風格")
		}
	}
}

// #474：「多排的排數」預設兩排，舊設定檔沒有欄位時也是；讀不懂的值退回兩排並保留原文。
func TestCandidateRowsDefaultsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	for _, tc := range []struct{ raw, want string }{{"", "2"}, {`"4"`, "4"}, {`"6"`, "6"}, {`"3"`, "2"}, {"4", "2"}} {
		body := `{"schema":1,"candidate_layout":"grid"`
		if tc.raw != "" {
			body += `,"candidate_rows":` + tc.raw
		}
		if err := os.WriteFile(path, []byte(body+"}"), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.CandidateRows != tc.want || s.ReadOnly() {
			t.Fatalf("%s：%+v %v", tc.raw, s, err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if tc.raw == "" {
			tc.raw = `"2"`
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"candidate_rows": `+tc.raw) {
			t.Fatalf("存檔：%s", b)
		}
	}
	s := Default()
	err := s.Set("candidate-rows", "6")
	if !CandidateSizeSetting(runtime.GOOS) {
		if se, ok := err.(*SetError); !ok || se.Code != CodeUnknownKey {
			t.Fatalf("這個平台沒有這一項：%v", err)
		}
	} else if err != nil || s.CandidateRows != "6" || s.Set("candidate-rows", "3") == nil {
		t.Fatalf("六排：%+v %v", s, err)
	}
}

// 不是多排、候選窗的 Tab 也不展開多排時停用，原因指向選字排列；不屬於輸入習慣風格。
func TestCandidateRowsItem(t *testing.T) {
	find := func(s Settings, goos string) *Item {
		for _, it := range s.itemsOn(goos) {
			if it.Key == "candidate-rows" {
				return &it
			}
		}
		return nil
	}
	if find(Default(), "linux") != nil || slices.Contains(profileKeys, "candidate-rows") {
		t.Fatal("Linux 與輸入習慣風格都沒有這一項")
	}
	for _, goos := range []string{"darwin", "windows"} {
		s := Default()
		s.CandidateRows = "4"
		it := find(s, goos)
		if it == nil || it.Value != "4" || it.Default != "2" || it.ValueLabels["6"] != "六排" ||
			!it.Disabled || it.DisabledBy != "candidate-layout" {
			t.Fatalf("%s 直排：%+v", goos, it)
		}
		s.CandidateLayout = "grid"
		if it = find(s, goos); it.Disabled || it.Locked {
			t.Fatalf("%s 多排：%+v", goos, it)
		}
	}
}

// 這台機器有這一項時 0c-update set candidate-size 可用；Linux 回未知的設定（同 Caps Lock 那一項在 macOS）。
func TestCandidateSizeSetOnThisPlatform(t *testing.T) {
	s := Default()
	err := s.Set("candidate-size", SizeExtraLarge)
	if !CandidateSizeSetting(runtime.GOOS) {
		if se, ok := err.(*SetError); !ok || se.Code != CodeUnknownKey {
			t.Fatalf("這個平台沒有這一項：%v", err)
		}
		return
	}
	if err != nil || s.CandidateSize != SizeExtraLarge {
		t.Fatalf("特大：%+v %v", s, err)
	}
	if v, _ := s.Value("candidate-size"); v != SizeExtraLarge {
		t.Fatalf("命令列的值：%q", v)
	}
	if err := s.Set("candidate-size", "32"); err == nil {
		t.Fatal("不認得的值應拒絕")
	}
	if err := s.Set("candidate-size", SizeStandard); err != nil || s.CandidateSize != SizeStandard {
		t.Fatalf("改回標準：%+v %v", s, err)
	}
}
