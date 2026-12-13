package releasenotes

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/atomicfile"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// cacheSchema 是快取檔的版本；不認得的版本當成沒有快取。
const cacheSchema = 1

// Cache 是 <個人資料目錄>/update/release-notes.json：最近一次取到的各版公開摘要。只是顯示用的副本，隨時可以刪。
type Cache struct {
	Schema int `json:"schema"`
	// Source 是取得這份內容的網址；更新索引換了（測試用的索引）就不沿用。
	Source string `json:"source"`
	// FetchedAt 是最近一次成功取得的時間。AttemptedAt、AttemptedFor 是最近一次嘗試（不論成敗）的時間與當時要找的版本：
	// 同一版找不到時隔一段時間才再試，換了要找的版本（又有更新的版本）就不必等。
	FetchedAt    time.Time `json:"fetched_at,omitempty"`
	AttemptedAt  time.Time `json:"attempted_at,omitempty"`
	AttemptedFor string    `json:"attempted_for,omitempty"`
	Entries      []Entry   `json:"entries"`
}

// Path 是快取檔的位置。
func Path(base string) string { return filepath.Join(base, "update", "release-notes.json") }

// URL 由更新索引的網址得出官網清單的網址：feeds/<feed>.json → feeds/<feed>-site.json（發布時兩個檔案放在一起，
// 同一個主機）。索引網址不是 .json 結尾時沒有對應的清單。
func URL(feed string) string {
	if !strings.HasSuffix(feed, ".json") {
		return ""
	}
	return strings.TrimSuffix(feed, ".json") + "-site.json"
}

// Load 讀快取；沒有、壞掉、版本不認得或來源不是 source 時回傳空的快取。內容重新照上限整理過，
// 所以快取檔被改過也只會顯示成純文字。
func Load(base, source string) *Cache {
	empty := &Cache{Schema: cacheSchema, Source: source}
	f, err := os.Open(Path(base))
	if err != nil {
		return empty
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxBytes))
	if err != nil {
		return empty
	}
	var c Cache
	if json.Unmarshal(b, &c) != nil || c.Schema != cacheSchema || c.Source != source {
		return empty
	}
	c.Entries = Clean(c.Entries)
	return &c
}

// Has 回報快取裡有沒有 version 這一版的內容。
func (c *Cache) Has(version string) bool {
	for _, e := range c.Entries {
		if e.Version == version {
			return true
		}
	}
	return false
}

// Fetcher 開啟網址並回傳內容；0c-update 用查詢更新索引的同一個 HTTP 用戶端（同樣的 User-Agent、只走 HTTPS）。
type Fetcher func(ctx context.Context, url string) (io.ReadCloser, error)

// Ensure 讓快取有 wanted 這一版的內容，回傳目前可用的快取（取不到時是舊的，可能是空的）。
//
// 只有快取沒有 wanted 時才連線，所以同一版取到之後不再連；清單上還沒有這一版（索引先上、清單晚一點才上）或
// 離線時，同一版隔 retry 才再試。任何失敗都不回報：更新內容只是附帶顯示，不影響更新本身。
func Ensure(ctx context.Context, base, feed, wanted string, retry time.Duration, now time.Time, fetch Fetcher) *Cache {
	source := URL(feed)
	c := Load(base, source)
	if source == "" || fetch == nil || !update.ValidVersion(wanted) || c.Has(wanted) {
		return c
	}
	if c.AttemptedFor == wanted && !now.Before(c.AttemptedAt) && now.Sub(c.AttemptedAt) < retry {
		return c
	}
	c.AttemptedAt, c.AttemptedFor = now, wanted
	if entries, err := fetchEntries(ctx, source, fetch); err == nil {
		c.Entries, c.FetchedAt = entries, now
	}
	if err := os.MkdirAll(filepath.Dir(Path(base)), 0o700); err == nil {
		_ = atomicfile.WriteJSON(Path(base), c)
	}
	return c
}

func fetchEntries(ctx context.Context, source string, fetch Fetcher) ([]Entry, error) {
	body, err := fetch(ctx, source)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return Parse(body)
}
