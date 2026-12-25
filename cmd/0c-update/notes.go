package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/releasenotes"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 更新內容（#410）：設定程式更新頁列的「新版內容」與「這一版的內容」。資料是官網清單（跟更新索引放在一起的
// feeds/<feed>-site.json）裡各版的公開摘要，規則與上限在 internal/releasenotes。
//
// 什麼時候連線：
//   - 查詢更新索引成功之後（背景排程、「檢查更新」、立即下載與安裝前的重新核對），索引上的版本不在快取裡才取一次；
//     所以平常一個新版本只多一次請求，沒有另外的定期連線。
//   - 使用者開設定程式的更新頁（0c-update notes -json）而快取沒有要列的版本時。
//
// 清單沒有簽章，內容只當純文字顯示；取不到就不顯示，不影響更新。

const (
	// notesFetchTimeout 是取官網清單的時間上限：內容只是附帶顯示，不能讓查詢更新多等太久。
	notesFetchTimeout = 8 * time.Second
	// 清單上還沒有要找的那一版（或連不上）時，同一版隔多久再試：背景排程每 6 小時查詢一次，照它的步調；
	// 使用者開著更新頁時短一點。
	notesBackgroundRetry = 6 * time.Hour
	notesPageRetry       = 10 * time.Minute
)

// notesMoreURL 是完整更新紀錄：靈犀注音在官網，設定程式的「完整更新紀錄」連結也開這一頁（Rust 的 open_url 只放行
// 這個網址）；官網還沒有靈犀字根的，放在它的公開 repo，設定程式不放連結。
var notesMoreURL = func() string {
	if product.Zigen {
		return "https://github.com/0c-biggo/0c-zigen/releases"
	}
	return "https://0c.biggo.com/updates/"
}()

// notesFetcher 以查詢索引的同一個 HTTP 用戶端取官網清單；測試替換。
var notesFetcher releasenotes.Fetcher = func(ctx context.Context, url string) (io.ReadCloser, error) {
	return update.Open(ctx, update.Client(), url)
}

// refreshNotes 讓快取有 wanted 這一版的內容；不回報錯誤。
func refreshNotes(base, feed, wanted string, retry time.Duration) *releasenotes.Cache {
	ctx, cancel := context.WithTimeout(context.Background(), notesFetchTimeout)
	defer cancel()
	return releasenotes.Ensure(ctx, base, feed, wanted, retry, time.Now(), notesFetcher)
}

type notesResult struct {
	Schema int  `json:"schema"`
	OK     bool `json:"ok"`
	// Notes 為 null：沒有可以列的內容（清單取不到、沒有這一版、開發建置），畫面整塊不顯示。
	Notes *releasenotes.View `json:"notes"`
}

// notesView 算出更新頁要列的內容：有待更新版本時是目前版本之後到它為止的每一版，否則是目前這一版。
// fetch 為真時快取沒有要列的版本就連線取一次（受 notesPageRetry 限制）。
func notesView(base string, fetch bool) *releasenotes.View {
	installed, _ := installedVersion()
	if pointer := autoupdate.PointerVersion(base); pointer != "" {
		installed = pointer // 核心更新後實際運作的版本以引擎指標為準（同 status -json 的 update.installed）
	}
	feed, target := DefaultFeed, ""
	if s, err := autoupdate.Load(base); err == nil {
		if s.Feed != "" {
			feed = s.Feed
		}
		if t := autoupdate.ViewOf(s, installed).Target; t != nil {
			target = t.Version
		}
	}
	wanted := installed
	if order, err := update.CompareVersion(target, installed); err == nil && order > 0 {
		wanted = target
	}
	var cache *releasenotes.Cache
	if fetch {
		cache = refreshNotes(base, feed, wanted, notesPageRetry)
	} else {
		cache = releasenotes.Load(base, releasenotes.URL(feed))
	}
	return releasenotes.Select(cache.Entries, installed, target, runtime.GOOS)
}

// notesCommand：0c-update notes [-json] [-offline]。
func notesCommand(args []string) error {
	asJSON, offline := false, false
	for _, a := range args {
		switch a {
		case "-json", "--json":
			asJSON = true
		case "-offline", "--offline":
			offline = true
		default:
			err := usageError("用法：" + product.ID + "-update notes [-json] [-offline]")
			if asJSON {
				return failJSON(os.Stdout, err)
			}
			return err
		}
	}
	view := notesView(basePath(), !offline)
	if asJSON {
		return emitJSON(os.Stdout, notesResult{Schema: contractSchema, OK: true, Notes: view})
	}
	printNotes(os.Stdout, view)
	return nil
}

func printNotes(w io.Writer, view *releasenotes.View) {
	if view == nil {
		fmt.Fprintf(w, "目前沒有可以顯示的更新內容。完整更新紀錄：%s\n", notesMoreURL)
		return
	}
	if view.Kind == releasenotes.KindUpdate {
		fmt.Fprintf(w, "%s 之後到 %s 的更新內容：\n", view.From, view.To)
	} else {
		fmt.Fprintf(w, "目前版本 %s 的內容：\n", view.To)
	}
	for _, v := range view.Versions {
		fmt.Fprintf(w, "\n%s", v.Version)
		if v.Date != "" {
			fmt.Fprintf(w, "（%s）", v.Date)
		}
		fmt.Fprintln(w)
		group := func(name string, items []string) {
			if len(items) == 0 {
				return
			}
			fmt.Fprintf(w, "  %s\n", name)
			for _, item := range items {
				fmt.Fprintf(w, "  - %s\n", item)
			}
		}
		group("所有系統", v.All)
		group(view.System, v.System)
		if len(v.All)+len(v.System) == 0 {
			fmt.Fprintln(w, "  這一版的改動都在其他系統。")
		}
	}
	if view.More > 0 {
		fmt.Fprintf(w, "\n還有 %d 個較早的版本沒有列出。", view.More)
	}
	fmt.Fprintf(w, "\n完整更新紀錄：%s\n", notesMoreURL)
}
