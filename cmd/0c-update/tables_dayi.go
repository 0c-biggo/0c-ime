package main

import (
	"errors"
	"io/fs"

	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/installs"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/tables"
	"github.com/0c-biggo/0c-ime/internal/update"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// 讀目前的引擎資料包，包含官網完整安裝、核心更新及發行版套件。
func dayiDownloadEnabled() bool {
	if !product.Zigen {
		return false
	}
	if packageManaged() {
		return zigen.DownloadsDayi(installs.Default().SystemData())
	}
	_, data := offlineEngine(basePath())
	return zigen.DownloadsDayi(data)
}

func dayiStatus(base string) tables.Status {
	s := tables.Status{Kind: "dayi"}
	b, err := tables.ReadSource(tables.Path(base, s.Kind))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.State = tables.StateNone
	case err == nil && englishpack.Sum(b) == zigen.DayiSHA256:
		s.State, s.Title = tables.StateReady, "大易四碼"
	default:
		s.State, s.Detail = tables.StateBroken, "大易碼表驗證失敗，請重新下載。"
	}
	return s
}

// 固定到出貨的公開版本。先核對兩份來源，再核對編出的碼表，最後一次換檔。
const dayiSource = "https://raw.githubusercontent.com/0c-biggo/0c-ime/913933b5d22f37573528b462f8ec997c7083d0ab/data/zigen/"

func downloadDayi(doc *tablesDoc, base string) error {
	if dayiStatus(base).State != tables.StateReady {
		if err := installDayi(base); err != nil {
			return err
		}
		apply := applyTablesFn(base)
		doc.Apply = &apply
	}
	// 上次若已下載但沒加進輸入法清單，這次可以離線重試。
	addTableInputMethod(doc, "dayi")
	return nil
}

func installDayi(base string) error {
	client := tablesHTTPClient()
	fetch := func(name, sum string) ([]byte, error) {
		b, _, err := tables.Fetch(client, update.UserAgent, dayiSource+name)
		if err != nil {
			// 一般匯入的訊息可能建議貼網址或選檔，固定來源不提供這些動作。
			return nil, &tables.Error{Message: "無法從 GitHub 下載大易碼表，請檢查網路後重試。", Cause: err}
		}
		if englishpack.Sum(b) != sum {
			return nil, errors.New("下載的大易碼表驗證失敗，請稍後重試。")
		}
		return b, nil
	}
	raw, err := fetch("dayi4.tsv", "afedc2c5b8d14fc2e41fd91d9472d933b6f18afd585d0de9e26d6a0bafbb5a54")
	if err != nil {
		return err
	}
	marks, err := fetch("dayi-symbols.tsv", "91f897140abe4aca3ea1d3af19f307205c1fbeab372a43169f5a670f6429b4c3")
	if err != nil {
		return err
	}
	t, err := zigen.Dayi(raw, marks)
	if err != nil {
		return err
	}
	b, err := t.Encode()
	if err != nil {
		return err
	}
	if englishpack.Sum(b) != zigen.DayiSHA256 {
		return errors.New("編出的碼表與資料包不符，請更新靈犀字根。")
	}
	return tables.Save(base, "dayi", b)
}
