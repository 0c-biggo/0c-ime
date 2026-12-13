package releasenotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const feedURL = "https://s3.biggo.com/0c-releases/feeds/public-beta.json"

// 官網清單的樣子：changelog 由新到舊，舊版另帶 platforms（下載檔），最上層還有別的欄位。
const manifest = `{
  "schema": 1, "product": "0c", "channel": "public-beta", "version": "0.2.19", "published": "2026-12-15T08:00:00Z",
  "withdrawn": null,
  "platforms": {"linux-amd64": {"installer": {"url": "https://s3.biggo.com/x", "size": 1, "sha256": "aa"}}},
  "changelog": [
    {"version": "0.2.19", "date": "2026-12-15", "stage": "public-beta", "items": [
      "設定程式的「更新」頁會列出新版的內容。",
      "Windows：工作列圖示換了。",
      "Linux（IBus）：候選窗不再閃一下。",
      "macOS、Windows：候選字可以再大一級。",
      "詳見[說明](https://0c.biggo.com/guide/settings/)。"]},
    {"version": "0.2.18", "date": "2026-12-10", "stage": "public-beta", "platforms": {"x": {"y": [1, 2, {"z": null}]}}, "items": [
      "符號按 ↓ 可以換的同組符號變多了。",
      "macOS：安全輸入卡住時的提醒改了。"]},
    {"version": "0.2.17", "date": "2026-12-04", "stage": "public-beta", "items": [
      "Windows：組字中按鍵會直接交給程式。",
      "Mac：背景檢查不再擋住打字。"]},
    {"version": "0.2.16", "date": "2026-11-28", "stage": "public-beta", "items": ["鍵盤排列多了「小鶴雙拼」。"]}
  ]
}`

func TestParseReadsTheChangelogAsPlainText(t *testing.T) {
	entries, err := Parse(strings.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 || entries[0].Version != "0.2.19" || entries[0].Date != "2026-12-15" || entries[3].Version != "0.2.16" {
		t.Fatalf("%+v", entries)
	}
	if got := entries[0].Items[4]; got != "詳見說明。" {
		t.Errorf("行內連結只留文字，得到 %q", got)
	}
}

func TestParseRejectsWhatIsNotAManifest(t *testing.T) {
	for name, text := range map[string]string{
		"空的":             "",
		"不是 JSON":        "<html><body>502 Bad Gateway</body></html>",
		"陣列":             `[{"version":"0.2.19","items":["x"]}]`,
		"沒有 changelog":   `{"schema":1,"version":"0.2.19"}`,
		"changelog 不是陣列": `{"changelog":{"version":"0.2.19","items":["x"]}}`,
		"changelog 是空的":  `{"changelog":[]}`,
		"沒有一版能用":         `{"changelog":[{"version":"最新版","items":["x"]},{"version":"0.2.19","items":[]},{"version":"0.2.18","items":[1,null,{}]},7,"x"]}`,
		"截斷":             `{"changelog":[{"version":"0.2.19","items":["x`,
	} {
		if entries, err := Parse(strings.NewReader(text)); err == nil {
			t.Errorf("%s：應該失敗，得到 %+v", name, entries)
		}
	}
}

// 壞資料只影響它自己那一版或那一項；後面截斷時前面讀到的照樣能用。
func TestParseKeepsTheUsableParts(t *testing.T) {
	text := `{"changelog":[
	  {"version":"0.2.19","date":"昨天","items":["好的。",7,null,"",["x"],"也是好的。"]},
	  {"version":"../../etc","items":["壞版本號"]},
	  {"version":"0.2.19","items":["重複的版本"]},
	  {"version":"0.2.18","date":20261210,"items":"不是陣列"},
	  {"version":"0.2.17","date":"2026-12-04","items":["舊的。"]},
	  {"version":"0.2.16","items":["截斷`
	entries, err := Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{Version: "0.2.19", Items: []string{"好的。", "也是好的。"}}, {Version: "0.2.17", Date: "2026-12-04", Items: []string{"舊的。"}}}
	if !reflect.DeepEqual(entries, want) {
		t.Errorf("\n got  %+v\n want %+v", entries, want)
	}
}

func TestCleanTextIsPlainAndBounded(t *testing.T) {
	cases := map[string]string{
		"  前後  空白\t與\n換行\r\n ":                       "前後 空白 與 換行",
		"控制\x00字\x07元\x1b[31m紅":                      "控制字元[31m紅",
		"雙向\u202e覆寫\u2066隔離\u2069與\ufeffBOM\u200b零寬": "雙向覆寫隔離與BOM零寬",
		"全形\u3000空白留著":                               "全形\u3000空白留著",
		"👨\u200d👩\u200d👧 的連接字元留著":                    "👨\u200d👩\u200d👧 的連接字元留著",
		"<b>標籤</b>與 `反引號` 照字面":                       "<b>標籤</b>與 `反引號` 照字面",
		"[連結](https://example.com/a?b=c) 只留文字":       "連結 只留文字",
		"[連結](javascript:alert(1)) 也只留文字":            "連結) 也只留文字",
		"壞掉的 UTF-8 \xff\xfe 拿掉":                      "壞掉的 UTF-8 拿掉",
	}
	for in, want := range cases {
		if got := cleanText(in, MaxItemRunes); got != want {
			t.Errorf("%q\n got  %q\n want %q", in, got, want)
		}
	}
	long := cleanText(strings.Repeat("長", MaxItemRunes+50), MaxItemRunes)
	if n := utf8.RuneCountInString(long); n != MaxItemRunes || !strings.HasSuffix(long, "…") {
		t.Errorf("超過上限要截到 %d 字並加「…」，得到 %d 字", MaxItemRunes, n)
	}
}

// 超長、超多的資料：版本數、每版項目數、每項長度與總量都有上限。
func TestParseBoundsHostileInput(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"changelog":[`)
	for v := 100; v > 0; v-- {
		if v < 100 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"version":"1.0.%d","items":[`, v)
		for i := 0; i < 50; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "%q", strings.Repeat("長", 700))
		}
		b.WriteString("]}")
	}
	b.WriteString("]}")
	entries, err := Parse(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, e := range entries {
		if len(e.Items) > MaxItems {
			t.Fatalf("%s 有 %d 項", e.Version, len(e.Items))
		}
		for _, item := range e.Items {
			if utf8.RuneCountInString(item) > MaxItemRunes {
				t.Fatalf("%s 有一項 %d 字", e.Version, utf8.RuneCountInString(item))
			}
			total += len(item)
		}
	}
	if len(entries) == 0 || len(entries) > MaxVersions || entries[0].Version != "1.0.100" {
		t.Errorf("留了 %d 版，第一版 %s", len(entries), entries[0].Version)
	}
	if total > MaxTotalBytes+MaxItemRunes*4 {
		t.Errorf("總量 %d 超過上限 %d", total, MaxTotalBytes)
	}
	// 清單比 MaxBytes 還大時，最新的幾版在前面，照樣讀得到。
	huge := `{"changelog":[{"version":"2.0.0","items":["最新的一版。"]},{"version":"1.9.9","items":["` + strings.Repeat("x", MaxBytes) + `"]}]}`
	entries, err = Parse(strings.NewReader(huge))
	if err != nil || len(entries) != 1 || entries[0].Version != "2.0.0" {
		t.Errorf("超大的清單要留下讀得到的部分：%v %v", entries, err)
	}
	// 一開始就超過上限（最上層塞了很大的欄位）：整份不用。
	if _, err = Parse(strings.NewReader(`{"junk":"` + strings.Repeat("x", MaxBytes) + `","changelog":[{"version":"2.0.0","items":["x"]}]}`)); err == nil {
		t.Error("changelog 之前就超過上限應該失敗")
	}
}

func mustParse(t *testing.T) []Entry {
	t.Helper()
	entries, err := Parse(strings.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// 有新版：列目前版本之後、到待更新版本為止的每一版，新的在上，分成所有系統與這個系統兩組。
func TestSelectListsEveryVersionUpToTheTarget(t *testing.T) {
	entries := mustParse(t)
	got := Select(entries, "0.2.17", "0.2.19", Linux)
	want := &View{Kind: KindUpdate, From: "0.2.17", To: "0.2.19", System: "Linux", Versions: []Version{
		{Version: "0.2.19", Date: "2026-12-15", All: []string{"設定程式的「更新」頁會列出新版的內容。", "詳見說明。"}, System: []string{"IBus：候選窗不再閃一下。"}},
		{Version: "0.2.18", Date: "2026-12-10", All: []string{"符號按 ↓ 可以換的同組符號變多了。"}, System: []string{}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Linux 0.2.17 → 0.2.19\n got  %+v\n want %+v", got, want)
	}
	win := Select(entries, "0.2.16", "0.2.19", Windows)
	if win == nil || len(win.Versions) != 3 || win.System != "Windows" ||
		!reflect.DeepEqual(win.Versions[0].System, []string{"工作列圖示換了。", "候選字可以再大一級。"}) ||
		!reflect.DeepEqual(win.Versions[2], Version{Version: "0.2.17", Date: "2026-12-04", All: []string{}, System: []string{"組字中按鍵會直接交給程式。"}}) {
		t.Errorf("Windows 0.2.16 → 0.2.19：%+v", win)
	}
	mac := Select(entries, "0.2.18", "0.2.19", MacOS)
	if mac == nil || len(mac.Versions) != 1 || !reflect.DeepEqual(mac.Versions[0].System, []string{"候選字可以再大一級。"}) {
		t.Errorf("macOS 0.2.18 → 0.2.19：%+v", mac)
	}
	// 只挑一版的更新也一樣。
	if one := Select(entries, "0.2.18", "0.2.19", Linux); one == nil || len(one.Versions) != 1 || one.Versions[0].Version != "0.2.19" {
		t.Errorf("0.2.18 → 0.2.19：%+v", one)
	}
}

// 沒有新版：列目前這一版。
func TestSelectShowsTheCurrentVersionWhenUpToDate(t *testing.T) {
	entries := mustParse(t)
	for _, target := range []string{"", "0.2.18", "0.2.17", "不是版本"} {
		got := Select(entries, "0.2.18", target, MacOS)
		want := &View{Kind: KindCurrent, From: "0.2.18", To: "0.2.18", System: "macOS", Versions: []Version{
			{Version: "0.2.18", Date: "2026-12-10", All: []string{"符號按 ↓ 可以換的同組符號變多了。"}, System: []string{"安全輸入卡住時的提醒改了。"}},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("target=%q\n got  %+v\n want %+v", target, got, want)
		}
	}
	// 這一版的改動都在別的系統：照樣列出這一版，兩組都是空的，畫面說明。
	if got := Select(entries, "0.2.17", "", Linux); got == nil || len(got.Versions) != 1 || len(got.Versions[0].All)+len(got.Versions[0].System) != 0 {
		t.Errorf("0.2.17 在 Linux：%+v", got)
	}
}

// 挑不到就整塊不顯示：清單沒有這一版、版本號不合法、有新版但清單還沒有它的內容。
func TestSelectReturnsNothingWhenTheVersionIsMissing(t *testing.T) {
	entries := mustParse(t)
	for _, c := range [][2]string{
		{"0.2.15", ""}, {"dev", ""}, {"", ""}, {"0.3.0", ""},
		{"0.2.19", "0.2.20"}, // 待更新的版本不在清單裡：不拿別版充數
		{"0.2.17", "0.2.20"}, // 中間的版本有、目標沒有：也不列
		{"dev", "0.2.19"},
	} {
		if got := Select(entries, c[0], c[1], Linux); got != nil {
			t.Errorf("installed=%q target=%q 應該沒有內容，得到 %+v", c[0], c[1], got)
		}
	}
	if got := Select(nil, "0.2.18", "0.2.19", Linux); got != nil {
		t.Errorf("沒有資料：%+v", got)
	}
}

// 跳了很多版：只列最新的 MaxShown 版，其餘的數目記在 More。
func TestSelectCapsTheNumberOfVersions(t *testing.T) {
	var entries []Entry
	for v := 40; v >= 1; v-- {
		entries = append(entries, Entry{Version: fmt.Sprintf("1.0.%d", v), Items: []string{"一項。"}})
	}
	got := Select(entries, "1.0.1", "1.0.40", Windows)
	if got == nil || len(got.Versions) != MaxShown || got.More != 39-MaxShown || got.Versions[0].Version != "1.0.40" || got.Versions[MaxShown-1].Version != fmt.Sprintf("1.0.%d", 41-MaxShown) {
		t.Errorf("%+v", got)
	}
}

// JSON 的樣子：兩組一定是陣列（空的也是 []），畫面不必處理 null。
func TestViewJSONShape(t *testing.T) {
	b, err := json.Marshal(Select(mustParse(t), "0.2.17", "", Linux))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"kind":"current","from":"0.2.17","to":"0.2.17","system":"Linux","versions":[{"version":"0.2.17","date":"2026-12-04","all":[],"system":[]}]}`
	if string(b) != want {
		t.Errorf("\n got  %s\n want %s", b, want)
	}
}

type fakeServer struct {
	body  string
	err   error
	calls []string
}

func (f *fakeServer) fetch(_ context.Context, url string) (io.ReadCloser, error) {
	f.calls = append(f.calls, url)
	if f.err != nil {
		return nil, f.err
	}
	return io.NopCloser(strings.NewReader(f.body)), nil
}

func TestURLSitsNextToTheFeed(t *testing.T) {
	for feed, want := range map[string]string{
		feedURL:                               "https://s3.biggo.com/0c-releases/feeds/public-beta-site.json",
		"https://127.0.0.1:8443/feeds/t.json": "https://127.0.0.1:8443/feeds/t-site.json",
		"https://example.com/feed":            "",
		"":                                    "",
	} {
		if got := URL(feed); got != want {
			t.Errorf("%q → %q，應該是 %q", feed, got, want)
		}
	}
}

// 快取沒有要的版本才連線；有了就不再連。同一版只取一次。
func TestEnsureFetchesOncePerVersion(t *testing.T) {
	base := t.TempDir()
	server := &fakeServer{body: manifest}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	c := Ensure(context.Background(), base, feedURL, "0.2.19", time.Hour, now, server.fetch)
	if !c.Has("0.2.19") || len(server.calls) != 1 || server.calls[0] != "https://s3.biggo.com/0c-releases/feeds/public-beta-site.json" {
		t.Fatalf("第一次要連線取得：%+v %v", c, server.calls)
	}
	for _, wanted := range []string{"0.2.19", "0.2.18", "0.2.16"} {
		if c = Ensure(context.Background(), base, feedURL, wanted, 0, now.Add(time.Minute), server.fetch); !c.Has(wanted) {
			t.Errorf("快取應該有 %s", wanted)
		}
	}
	if len(server.calls) != 1 {
		t.Errorf("快取裡有的版本不該再連線：%v", server.calls)
	}
	// 快取檔在更新狀態目錄，內容是整理過的純文字。
	b, err := os.ReadFile(filepath.Join(base, "update", "release-notes.json"))
	if err != nil || !strings.Contains(string(b), `"0.2.19"`) || strings.Contains(string(b), "https://0c.biggo.com/guide") || strings.Contains(string(b), "platforms") {
		t.Errorf("快取檔：%v\n%s", err, b)
	}
}

// 清單上還沒有這一版、離線、壞資料：不報錯，隔 retry 才再試，舊的內容留著。
func TestEnsureFailsQuietlyAndBacksOff(t *testing.T) {
	base := t.TempDir()
	server := &fakeServer{body: manifest}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	Ensure(context.Background(), base, feedURL, "0.2.19", time.Hour, now, server.fetch)

	// 0.2.20 的索引先上、清單還沒上：取一次，沒有；一小時內不再試。
	c := Ensure(context.Background(), base, feedURL, "0.2.20", time.Hour, now.Add(time.Minute), server.fetch)
	if c.Has("0.2.20") || !c.Has("0.2.19") || len(server.calls) != 2 {
		t.Fatalf("%+v %v", c, server.calls)
	}
	Ensure(context.Background(), base, feedURL, "0.2.20", time.Hour, now.Add(30*time.Minute), server.fetch)
	if len(server.calls) != 2 {
		t.Errorf("retry 之內不該再連線：%d 次", len(server.calls))
	}
	// 使用者開更新頁用比較短的間隔：超過就再試。
	Ensure(context.Background(), base, feedURL, "0.2.20", 10*time.Minute, now.Add(30*time.Minute), server.fetch)
	if len(server.calls) != 3 {
		t.Errorf("超過較短的 retry 要再試：%d 次", len(server.calls))
	}
	// 離線與壞資料：舊的內容照樣能用，嘗試時間有記下。
	for _, broken := range []*fakeServer{{err: errors.New("dial tcp: no route to host")}, {body: "<html>502</html>"}, {body: `{"changelog":[]}`}} {
		at := now.Add(3 * time.Hour)
		c = Ensure(context.Background(), base, feedURL, "0.2.20", time.Hour, at, broken.fetch)
		if len(broken.calls) != 1 || !c.Has("0.2.19") || c.Has("0.2.20") || !c.AttemptedAt.Equal(at) {
			t.Errorf("失敗時舊內容要留著：calls=%d %+v", len(broken.calls), c)
		}
		c = Ensure(context.Background(), base, feedURL, "0.2.20", time.Hour, at.Add(time.Minute), broken.fetch)
		if len(broken.calls) != 1 {
			t.Errorf("失敗後 retry 之內不該再試")
		}
		now = at
	}
	// 清單補上之後取得。
	server.body = strings.Replace(manifest, `"changelog": [`, `"changelog": [{"version":"0.2.20","date":"2026-12-20","items":["新的一版。"]},`, 1)
	if c = Ensure(context.Background(), base, feedURL, "0.2.20", time.Hour, now.Add(2*time.Hour), server.fetch); !c.Has("0.2.20") || !c.Has("0.2.19") {
		t.Errorf("清單補上後要取得：%+v", c)
	}
}

// 不連線的情況：版本號不合法（開發建置）、索引網址沒有對應的清單、沒有 fetcher。
func TestEnsureDoesNotFetchWithoutAReason(t *testing.T) {
	base := t.TempDir()
	server := &fakeServer{body: manifest}
	now := time.Now()
	Ensure(context.Background(), base, feedURL, "dev", 0, now, server.fetch)
	Ensure(context.Background(), base, feedURL, "", 0, now, server.fetch)
	Ensure(context.Background(), base, "https://example.com/feed", "0.2.19", 0, now, server.fetch)
	if c := Ensure(context.Background(), base, feedURL, "0.2.19", 0, now, nil); c == nil || len(c.Entries) != 0 {
		t.Errorf("沒有 fetcher：%+v", c)
	}
	if len(server.calls) != 0 {
		t.Errorf("不該連線：%v", server.calls)
	}
	if _, err := os.Stat(Path(base)); !os.IsNotExist(err) {
		t.Errorf("沒連線就不寫快取檔：%v", err)
	}
}

// 快取檔壞掉、被改過、來自別的索引：當成沒有，或只顯示成整理過的純文字。
func TestLoadTreatsTheCacheFileAsUntrusted(t *testing.T) {
	base := t.TempDir()
	source := URL(feedURL)
	if err := os.MkdirAll(filepath.Join(base, "update"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(Path(base), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"", "{", `{"schema":2,"source":"` + source + `","entries":[{"version":"0.2.19","items":["x"]}]}`,
		`{"schema":1,"source":"https://example.com/other-site.json","entries":[{"version":"0.2.19","items":["x"]}]}`} {
		write(text)
		if c := Load(base, source); len(c.Entries) != 0 || c.Source != source {
			t.Errorf("%q 應該當成沒有快取：%+v", text, c)
		}
	}
	write(`{"schema":1,"source":"` + source + `","entries":[{"version":"0.2.19","date":"x","items":["好\u202e的\n一項","` + strings.Repeat("長", 5000) + `"]},{"version":"bad","items":["x"]}]}`)
	c := Load(base, source)
	if len(c.Entries) != 1 || c.Entries[0].Date != "" || c.Entries[0].Items[0] != "好的 一項" || utf8.RuneCountInString(c.Entries[0].Items[1]) != MaxItemRunes {
		t.Errorf("%+v", c.Entries)
	}
}
