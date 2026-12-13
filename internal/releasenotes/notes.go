package releasenotes

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/internal/update"
)

// 上限。官網清單沒有簽章，內容再怎麼寫都只會變成這麼多的純文字。
const (
	// MaxBytes 是讀官網清單的位元組上限。清單由新到舊排列，讀到 MaxVersions 版就停，所以清單長大以後照樣讀得到最新的幾版。
	MaxBytes = 4 << 20
	// MaxVersions 是快取留的版本數（由新到舊）。
	MaxVersions = 60
	// MaxItems 是每一版留的項目數；MaxItemRunes 是每一項的字數，超過的截掉並加「…」。
	MaxItems     = 40
	MaxItemRunes = 600
	// MaxTotalBytes 是快取裡所有項目文字的總量。
	MaxTotalBytes = 256 << 10
	// MaxShown 是更新頁一次列的版本數；跳過更多版時只列最新的這幾版，其餘看官網。
	MaxShown = 12
)

// Entry 是一版的公開摘要：官網清單 changelog[] 的 version、date、items。
type Entry struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	Items   []string `json:"items"`
}

var (
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	// 公開摘要允許 [文字](https://…) 的行內連結（官網照樣顯示成連結）；這裡只留文字，不帶網址。
	linkPattern = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
)

// cleanText 把一項整理成純文字：行內連結只留文字，換行與 Tab 變空白，其他控制字元與看不見的格式字元（雙向控制、
// 零寬空白、BOM）拿掉，連續空白合成一個，前後空白去掉。limit 大於 0 時超過的字截掉並加「…」。
func cleanText(text string, limit int) string {
	text = linkPattern.ReplaceAllString(strings.ToValidUTF8(text, ""), "$1")
	var b strings.Builder
	space := false
	for _, r := range text {
		switch {
		case r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == '\v' || r == '\f' || r == '\u0085' || r == '\u00a0' || r == '\u2028' || r == '\u2029':
			space = true // 全形空白（U+3000）是內容，照原樣留著
			continue
		case r == '\u200d': // 零寬連接字元：Emoji 組合要用
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError:
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	out := b.String()
	if limit > 0 && utf8.RuneCountInString(out) > limit {
		out = strings.TrimRight(string([]rune(out)[:limit-1]), " ") + "…"
	}
	return out
}

// Clean 把一批來自網路或快取檔的版本整理成可以顯示的樣子：版本號不合法、重複或沒有項目的丟掉，文字照 cleanText
// 整理，依上限截斷，由新到舊排列。
func Clean(entries []Entry) []Entry {
	out := make([]Entry, 0, len(entries))
	seen := map[string]bool{}
	total := 0
	for _, e := range entries {
		if len(out) >= MaxVersions || total >= MaxTotalBytes {
			break
		}
		if !update.ValidVersion(e.Version) || seen[e.Version] {
			continue
		}
		clean := Entry{Version: e.Version}
		if datePattern.MatchString(e.Date) {
			clean.Date = e.Date
		}
		for _, item := range e.Items {
			if len(clean.Items) >= MaxItems || total >= MaxTotalBytes {
				break
			}
			if text := cleanText(item, MaxItemRunes); text != "" {
				clean.Items = append(clean.Items, text)
				total += len(text)
			}
		}
		if len(clean.Items) == 0 {
			continue
		}
		seen[e.Version] = true
		out = append(out, clean)
	}
	sort.SliceStable(out, func(i, j int) bool {
		order, _ := update.CompareVersion(out[i].Version, out[j].Version)
		return order > 0
	})
	return out
}

// Parse 從官網清單讀出各版的公開摘要。只看最上層的 changelog 陣列，一版一版解，讀滿 MaxVersions 版就停、
// 不再讀後面；其他欄位（下載檔、平台）跳過不看。格式不對時回傳錯誤，呼叫端當成「沒有內容」。
func Parse(r io.Reader) ([]Entry, error) {
	dec := json.NewDecoder(io.LimitReader(r, MaxBytes))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("release notes: not a JSON object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key != "changelog" {
			var skip json.RawMessage
			if err = dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return nil, errors.New("release notes: changelog is not an array")
		}
		var raw []Entry
		for dec.More() && len(raw) < MaxVersions {
			var element json.RawMessage
			if err = dec.Decode(&element); err != nil {
				if len(raw) > 0 {
					break // 後面壞了：前面讀到的幾版照樣能用
				}
				return nil, err
			}
			// 一版壞掉（不是物件、欄位型別不對）只丟掉那一版或那一項。
			var fields map[string]json.RawMessage
			if json.Unmarshal(element, &fields) != nil {
				continue
			}
			e := Entry{}
			_ = json.Unmarshal(fields["version"], &e.Version)
			_ = json.Unmarshal(fields["date"], &e.Date)
			var items []json.RawMessage
			_ = json.Unmarshal(fields["items"], &items)
			for _, item := range items {
				var text string
				if len(e.Items) < MaxItems && json.Unmarshal(item, &text) == nil {
					e.Items = append(e.Items, text)
				}
			}
			raw = append(raw, e)
		}
		if entries := Clean(raw); len(entries) > 0 {
			return entries, nil
		}
		return nil, errors.New("release notes: no usable entries")
	}
	return nil, errors.New("release notes: no changelog")
}

// Version 是更新頁上的一版：All 是所有系統的項目，System 是這個系統的項目（已去掉平台名稱）。別的系統的項目不在裡面；
// 兩組都空表示這一版的改動都在別的系統。
type Version struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	All     []string `json:"all"`
	System  []string `json:"system"`
}

// View 是更新頁要列的內容。
type View struct {
	// Kind：update 是「目前版本之後、到待更新版本為止」的每一版；current 是目前這一版。
	Kind string `json:"kind"`
	// From、To：update 時是目前版本與待更新版本；current 時兩者都是目前版本。
	From string `json:"from"`
	To   string `json:"to"`
	// System 是「這個系統」那一組的組名（Windows、macOS、Linux）；不認得的平台是空字串。
	System   string    `json:"system"`
	Versions []Version `json:"versions"`
	// More 是因為 MaxShown 沒列出來的較舊版本數。
	More int `json:"more,omitempty"`
}

// Kind 的值。
const (
	KindUpdate  = "update"
	KindCurrent = "current"
)

// Select 從快取的各版摘要挑出更新頁要列的：有待更新版本（target 比 installed 新）時是 installed 之後到 target 為止的
// 每一版，新的在上；否則是 installed 這一版。挑不到任何一版時回傳 nil（整塊不顯示）；有待更新版本而清單裡還沒有
// 它的內容時也是 nil，不拿目前這一版的內容充數。
func Select(entries []Entry, installed, target, goos string) *View {
	view := &View{Kind: KindCurrent, From: installed, To: installed, System: SystemName(goos)}
	keep := func(v string) bool { return v == installed }
	if order, err := update.CompareVersion(target, installed); err == nil && order > 0 {
		view.Kind, view.To = KindUpdate, target
		keep = func(v string) bool {
			above, err1 := update.CompareVersion(v, installed)
			below, err2 := update.CompareVersion(v, target)
			return err1 == nil && err2 == nil && above > 0 && below <= 0
		}
	} else if !update.ValidVersion(installed) {
		return nil
	}
	for _, e := range Clean(entries) {
		if !keep(e.Version) {
			continue
		}
		if len(view.Versions) >= MaxShown {
			view.More++
			continue
		}
		v := Version{Version: e.Version, Date: e.Date, All: []string{}, System: []string{}}
		for _, item := range e.Items {
			text, system, show := Classify(item).For(goos)
			switch {
			case !show:
			case system:
				v.System = append(v.System, text)
			default:
				v.All = append(v.All, text)
			}
		}
		view.Versions = append(view.Versions, v)
	}
	if len(view.Versions) == 0 || (view.Kind == KindUpdate && view.Versions[0].Version != target) {
		return nil
	}
	return view
}
