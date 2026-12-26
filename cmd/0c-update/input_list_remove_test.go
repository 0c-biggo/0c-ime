package main

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// #463：從這個帳號的清單移除一種輸入法。
func TestRemoveTip(t *testing.T) {
	const english = "0409:00000409"
	m := product.InputMethods[len(product.InputMethods)-1]
	fail := errors.New("input.dll 失敗")
	list := func(names ...string) *fakeTips {
		f := &fakeTips{on: map[string]bool{}, log: &[]string{}}
		for _, name := range names {
			f.on[name] = true
		}
		return f
	}
	left := func(f *fakeTips) []string { return slices.Sorted(maps.Keys(f.on)) }

	f := list(m.TSF, english)
	f.defaultTip = inputTip(m.TSF)
	if err := removeTip(f, m.Kind, m.Name); err != nil || !slices.Equal(left(f), []string{english}) || len(f.installed) != 0 {
		t.Fatalf("只移除這一種，還有別的鍵盤時不多加：%v %q %q", err, left(f), f.installed)
	}
	if f.defaultTip != "" {
		t.Fatalf("預設輸入法不能指向移除了的：%q", f.defaultTip)
	}
	*f.log = nil
	if err := removeTip(f, m.Kind, m.Name); err != nil || len(*f.log) != 0 {
		t.Fatalf("已經不在時不變動、不報錯：%v %q", err, *f.log)
	}
	f = list(m.TSF, english)
	f.defaultTip = microsoftBopomofo
	if err := removeTip(f, m.Kind, m.Name); err != nil || f.defaultTip != microsoftBopomofo {
		t.Fatalf("別的預設輸入法不動：%v %q", err, f.defaultTip)
	}

	// 唯一的鍵盤：先補上微軟注音。清單裡還有靈犀的另一種時不用補。
	f = list(m.TSF)
	if err := removeTip(f, m.Kind, m.Name); err != nil || !slices.Equal(left(f), []string{microsoftBopomofo}) {
		t.Fatalf("要先補上微軟注音：%v %q", err, left(f))
	}
	if len(product.InputMethods) > 1 {
		another := product.InputMethods[0].TSF
		f = list(m.TSF, another)
		if err := removeTip(f, m.Kind, m.Name); err != nil || !slices.Equal(left(f), []string{another}) {
			t.Fatalf("另一種還在，不用補：%v %q", err, left(f))
		}
	}
	// 補不上（加入失敗，或回報成功但清單沒變）就不移除，並說明原因。
	for _, broken := range []func(*fakeTips){func(f *fakeTips) { f.installErr = fail }, func(f *fakeTips) { f.ignore = true }} {
		f = list(m.TSF)
		broken(f)
		err := removeTip(f, m.Kind, m.Name)
		if err == nil || !strings.Contains(err.Error(), "沒有移除"+m.Name) || !strings.Contains(err.Error(), "微軟注音") || len(*f.log) != 0 || !f.on[m.TSF] {
			t.Fatalf("補不上時不能移除：%v %q", err, *f.log)
		}
		if f.installErr != nil && !errors.Is(err, fail) {
			t.Fatalf("要帶原本的錯誤：%v", err)
		}
	}

	// 查不到清單、移除失敗、回報成功但清單沒變，都不能當作成功；預設輸入法留著。
	for name, broken := range map[string]func(*fakeTips){
		"查不到": func(f *fakeTips) { f.err = fail },
		"失敗":  func(f *fakeTips) { f.removeErr = fail },
		"沒變":  func(f *fakeTips) { f.ignore = true },
	} {
		f = list(m.TSF, english)
		f.defaultTip = inputTip(m.TSF)
		broken(f)
		if err := removeTip(f, m.Kind, m.Name); err == nil || f.defaultTip == "" {
			t.Fatalf("%s：%v %q", name, err, f.defaultTip)
		}
	}
	if err := removeTip(list(), "wubi", "五筆"); err == nil {
		t.Fatal("不認得的種類要回報錯誤")
	}
}
