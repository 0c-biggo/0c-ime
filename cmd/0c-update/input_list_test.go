package main

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// fakeTips 是假的輸入法清單。on 裡靈犀的是 profile，別的輸入法是整個 tip。ignore 模擬 InstallLayoutOrTip 回報成功、
// 清單卻沒有變。
type fakeTips struct {
	on, reg    map[string]bool
	err        error
	ignore     bool
	installed  []string
	installErr error
	removeErr  error
	forgot     bool
	defaultTip string    // 「覆寫預設輸入法」
	log        *[]string // 移除與註冊的先後
}

func (f *fakeTips) enabled() (map[string]bool, error) {
	own := map[string]bool{}
	for name := range f.on {
		if strings.HasPrefix(name, "{") {
			own[name] = true
		}
	}
	return own, f.err
}
func (f *fakeTips) registered(profile string) (bool, error) { return f.reg[profile], nil }
func (f *fakeTips) install(tip string) error {
	f.installed = append(f.installed, tip)
	if f.installErr == nil && !f.ignore {
		f.on[strings.TrimPrefix(tip, inputTip(""))] = true
	}
	return f.installErr
}

func (f *fakeTips) alone(profiles map[string]bool) (bool, error) {
	for name := range f.on {
		if !profiles[name] {
			return false, nil
		}
	}
	return true, nil
}
func (f *fakeTips) forget() error { f.forgot = true; return nil }
func (f *fakeTips) forgetDefault(profile string) error {
	if f.defaultTip == inputTip(profile) {
		f.defaultTip = ""
	}
	return nil
}
func (f *fakeTips) remove(tip string) error {
	if f.log != nil {
		*f.log = append(*f.log, "remove")
	}
	if f.removeErr == nil && !f.ignore {
		delete(f.on, strings.TrimPrefix(tip, inputTip("")))
	}
	return f.removeErr
}

// fakeRegistration 記下註冊與取消註冊的先後。
type fakeRegistration struct {
	log           *[]string
	unregisterErr error
}

func (f fakeRegistration) Current() (string, error) { return "", nil }
func (f fakeRegistration) Register(string) error    { *f.log = append(*f.log, "register"); return nil }
func (f fakeRegistration) Unregister(string) error {
	*f.log = append(*f.log, "unregister")
	return f.unregisterErr
}

// 解除安裝要先把自己的輸入法從清單拿掉再取消註冊，否則 Windows 會留下「無法使用的輸入法」。
func TestUninstallTakesOwnMethodsOffTheList(t *testing.T) {
	const other = "0409:00000409"
	all := func() map[string]bool {
		on := map[string]bool{other: true}
		for _, m := range product.InputMethods {
			on[m.TSF] = true
		}
		return on
	}
	setup := func(on map[string]bool) (*delistingRegistrar, *fakeTips, *[]string, string) {
		log := &[]string{}
		list := &fakeTips{on: on, log: log}
		base := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(inputListMarker(base)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(inputListMarker(base), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return &delistingRegistrar{Registrar: fakeRegistration{log: log}, list: list}, list, log, base
	}
	marked := func(base string) bool { _, err := os.Stat(inputListMarker(base)); return err == nil }
	removes := slices.Repeat([]string{"remove"}, len(product.InputMethods))

	r, list, log, base := setup(all())
	if err := r.Unregister("x"); err != nil || !slices.Equal(*log, append(slices.Clone(removes), "unregister")) {
		t.Fatalf("要先拿掉再取消註冊：%v %q", err, *log)
	}
	if left := r.finish(base); len(left) != 0 || !maps.Equal(list.on, map[string]bool{other: true}) {
		t.Fatalf("只能拿掉自己的，而且要拿乾淨：%v %v", list.on, left)
	}
	if marked(base) || !list.forgot {
		t.Fatal("拿掉後要忘掉記號，重新安裝才會再加入")
	}
	if len(list.installed) != 0 {
		t.Fatalf("還有別的鍵盤時不能多加：%q", list.installed)
	}

	// 清單裡只有靈犀：先補上微軟注音再拿，使用者才還能打中文。補不上就不拿。
	r, list, log, base = setup(all())
	delete(list.on, other)
	if err := r.Unregister("x"); err != nil || !slices.Equal(list.installed, []string{microsoftBopomofo}) {
		t.Fatalf("要先補上微軟注音：%v %q", err, list.installed)
	}
	if left := r.finish(base); len(left) != 0 {
		t.Fatalf("補上之後照常拿掉：%v", left)
	}
	r, list, log, base = setup(all())
	delete(list.on, other)
	list.installErr = errors.New("input.dll 失敗")
	if err := r.Unregister("x"); err != nil || !slices.Equal(*log, []string{"unregister"}) {
		t.Fatalf("補不上時不能拿掉最後的鍵盤，仍要完成解除安裝：%v %q", err, *log)
	}
	if left := r.finish(base); len(left) != len(product.InputMethods) || !marked(base) || list.forgot {
		t.Fatalf("沒有拿掉的要回報：%v", left)
	}

	// 取消註冊失敗：恢復註冊後把清單加回去，記號留著。
	r, list, log, base = setup(all())
	r.Registrar = fakeRegistration{log: log, unregisterErr: errors.New("取消註冊失敗")}
	if err := r.Unregister("x"); err == nil {
		t.Fatal("取消註冊的錯誤要回報")
	}
	if err := r.Register("x"); err != nil || !maps.Equal(list.on, all()) {
		t.Fatalf("恢復註冊時要加回清單：%v %v", err, list.on)
	}
	if r.finish(base); !marked(base) {
		t.Fatal("清單已加回，記號要留著")
	}

	// 使用者早就自己移除的：不動清單，重新安裝也不加回去。
	r, _, log, base = setup(map[string]bool{other: true})
	if err := r.Unregister("x"); err != nil || !slices.Equal(*log, []string{"unregister"}) {
		t.Fatalf("清單裡沒有就不用拿：%v %q", err, *log)
	}
	if r.finish(base); !marked(base) {
		t.Fatal("使用者自己移除的，重新安裝不能加回去")
	}

	// 拿不掉也要完成解除安裝，並說明還留著哪些。
	r, list, _, base = setup(all())
	list.removeErr = errors.New("input.dll 失敗")
	if err := r.Unregister("x"); err != nil {
		t.Fatalf("拿不掉清單不能擋住解除安裝：%v", err)
	}
	if left := r.finish(base); len(left) != len(product.InputMethods) || !marked(base) {
		t.Fatalf("要回報還留著的輸入法：%v", left)
	}
}

// #433：查詢與加入一種輸入法。
func TestAddTip(t *testing.T) {
	m := product.InputMethods[len(product.InputMethods)-1]
	on := func() map[string]bool { return map[string]bool{m.TSF: true} }
	f := &fakeTips{on: map[string]bool{}, reg: on()}
	if got, err := addedTips(f); err != nil || got[m.Kind] {
		t.Fatalf("還沒加入：%v %v", got, err)
	}
	if err := addTip(f, m.Kind, m.Name); err != nil {
		t.Fatal(err)
	}
	if want := "0404:" + product.WindowsCLSID + m.TSF; len(f.installed) != 1 || f.installed[0] != want {
		t.Fatalf("加入的是 %q，應為 %q", f.installed, want)
	}
	if err := addTip(f, m.Kind, m.Name); err != nil || len(f.installed) != 1 {
		t.Fatalf("已加入時不能再改清單：%v %q", err, f.installed)
	}
	if got, err := addedTips(f); err != nil || !got[m.Kind] {
		t.Fatalf("清單查詢：%v %v", got, err)
	}

	// 沒有註冊：講清楚，不加入。清單裡留著的也不算已加入。
	f = &fakeTips{on: on()}
	if got, err := addedTips(f); err != nil || got[m.Kind] {
		t.Fatalf("沒有註冊的不能算已加入：%v %v", got, err)
	}
	if err := addTip(f, m.Kind, m.Name); err == nil || !strings.Contains(err.Error(), "還沒有登記"+m.Name) || len(f.installed) != 0 {
		t.Fatalf("沒有註冊時要回報錯誤：%v %q", err, f.installed)
	}

	// 查不到清單、加入失敗、回報成功但清單沒變，都不能當作成功。
	fail := errors.New("input.dll 失敗")
	if _, err := addedTips(&fakeTips{err: fail}); !errors.Is(err, fail) {
		t.Fatalf("查不到清單要回報：%v", err)
	}
	if err := addTip(&fakeTips{on: map[string]bool{}, reg: on(), installErr: fail}, m.Kind, m.Name); !errors.Is(err, fail) {
		t.Fatalf("加入失敗要回報：%v", err)
	}
	if err := addTip(&fakeTips{on: map[string]bool{}, reg: on(), ignore: true}, m.Kind, m.Name); err == nil {
		t.Fatal("清單沒有變時不能回報成功")
	}
}

// #191：第一次安裝（或從沒有這一步的舊版更新）加入一次；之後使用者自己移除的，更新不再放回去；失敗下次再試。
func TestListInputMethodOnce(t *testing.T) {
	base := t.TempDir()
	yes := func() bool { return true }
	calls := 0
	fail := errors.New("input.dll 失敗")
	add := func() error {
		calls++
		if calls == 1 {
			return fail
		}
		return nil
	}
	if err := listInputMethodOnce(base, yes, add); !errors.Is(err, fail) {
		t.Fatalf("第一次失敗應回報錯誤，得到 %v", err)
	}
	if _, err := os.Stat(inputListMarker(base)); !os.IsNotExist(err) {
		t.Fatal("加入失敗不能留下記號，否則之後不會再試")
	}
	if err := listInputMethodOnce(base, yes, add); err != nil || calls != 2 {
		t.Fatalf("下一次安裝要重試：err=%v calls=%d", err, calls)
	}
	if b, err := os.ReadFile(inputListMarker(base)); err != nil || strings.TrimSpace(string(b)) != inputTip(product.InputMethods[0].TSF) {
		t.Fatalf("記號內容不對：%q %v", b, err)
	}
	for i := 0; i < 3; i++ { // 之後的更新
		if err := listInputMethodOnce(base, yes, add); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("加入過之後不能再改使用者的清單，呼叫了 %d 次", calls)
	}
}

// #191 發版前 code review：已加入過的帳號先看記號就結束，不查身分（token、帳號名稱、工作階段的使用者）。
// 登入工作與每日檢查每次都會走到這裡，網域電腦連不到網域控制站時查帳號可能卡住，拖慢引擎啟動。
// 不是工作階段的使用者時不加入、不留記號，那個帳號之後自己安裝或登入時仍會加入。
func TestListInputMethodOnceChecksMarkerBeforeIdentity(t *testing.T) {
	base := t.TempDir()
	asked, added := 0, 0
	add := func() error { added++; return nil }
	notOwner := func() bool { asked++; return false }
	if err := listInputMethodOnce(base, notOwner, add); err != nil || asked != 1 || added != 0 {
		t.Fatalf("不是工作階段的使用者：err=%v asked=%d added=%d", err, asked, added)
	}
	if _, err := os.Stat(inputListMarker(base)); !os.IsNotExist(err) {
		t.Fatal("沒有加入不能留下記號")
	}
	owner := func() bool { asked++; return true }
	if err := listInputMethodOnce(base, owner, add); err != nil || asked != 2 || added != 1 {
		t.Fatalf("工作階段的使用者：err=%v asked=%d added=%d", err, asked, added)
	}
	for i := 0; i < 3; i++ { // 之後的登入與每日檢查
		if err := listInputMethodOnce(base, owner, add); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 2 || added != 1 {
		t.Fatalf("有記號之後不能再查身分：asked=%d added=%d", asked, added)
	}
}

// #191 code review：在 UAC 對話框輸入另一個系統管理員帳號（over-the-shoulder）時，提權的安裝程式是那個管理員，
// 不能替它把靈犀注音加進清單（加進去的是管理員的 HKCU，桌面使用者的清單不變）。
// 發版前 code review：以 SID 比對，不比「網域\帳號」字串；Azure AD 與 Microsoft 帳號的電腦上，token 查到的名稱與
// 工作階段的使用者名稱寫法可能不同，同一位使用者自己提權也會判成不同人，清單就永遠不加。
// 第三輪：工作階段使用者的 SID 改取自桌面 shell 的擁有者，不再由名稱查（Azure AD 帳號的名稱常查不到 SID，原本就退回比名稱）；
// 一般權限的程序就是它自己的帳號，不查身分，查不到 SID、名稱寫法不同也加入。
func TestOwnsDesktop(t *testing.T) {
	const amy, admin = "S-1-5-21-1-2-3-1001", "S-1-5-21-1-2-3-500"
	const aad = "S-1-12-1-111-222-333-444"
	for _, c := range []struct {
		name             string
		process, session account
		err              error
		elevated, want   bool
	}{
		{"同一位使用者以系統管理員權限安裝", account{amy, `PC\amy`}, account{amy, `PC\amy`}, nil, true, true},
		{"登入工作與每日檢查（一般權限）", account{amy, `PC\amy`}, account{amy, `PC\amy`}, nil, false, true},
		{"Azure AD 帳號：名稱寫法不同、SID 相同", account{aad, `AzureAD\AmyLin`}, account{aad, `AzureAD\amy.lin`}, nil, true, true},
		{"Microsoft 帳號：名稱寫法不同、SID 相同", account{amy, `PC\amy`}, account{amy, `PC\amy_000`}, nil, true, true},
		{"SID 大小寫不同", account{"s-1-5-21-1-2-3-1001", ""}, account{amy, `PC\amy`}, nil, true, true},
		{"以另一個管理員帳號確認 UAC", account{admin, `PC\admin`}, account{amy, `PC\amy`}, nil, true, false},
		{"名稱相同但 SID 不同（不同電腦或網域的同名帳號）", account{admin, `PC\amy`}, account{amy, `PC\amy`}, nil, true, false},
		{"另一個帳號的一般權限程序（runas）：加進的是它自己的清單", account{admin, `PC\bob`}, account{amy, `PC\amy`}, nil, false, true},
		{"Azure AD 的登入工作：工作階段 SID 查不到、名稱寫法不同", account{aad, `AzureAD\AmyLin`}, account{"", `AzureAD\amy.lin`}, nil, false, true},
		{"Azure AD 自己提權：SID 取自桌面 shell", account{aad, `AzureAD\AmyLin`}, account{aad, `AzureAD\amy.lin`}, nil, true, true},
		{"Azure AD 帳號的電腦上以另一個管理員確認 UAC", account{admin, `PC\admin`}, account{aad, `AzureAD\amy.lin`}, nil, true, false},
		{"工作階段使用者的 SID 查不到：退回比名稱", account{amy, `PC\amy`}, account{"", `pc\Amy`}, nil, true, true},
		{"工作階段使用者的 SID 查不到：名稱不同", account{admin, `PC\admin`}, account{"", `PC\amy`}, nil, true, false},
		{"沒有登入使用者的工作階段（服務、SSH）", account{amy, `PC\amy`}, account{}, nil, true, false},
		{"沒有登入使用者的工作階段：一般權限是自己的帳號", account{amy, `PC\amy`}, account{}, nil, false, true},
		{"查不到工作階段：系統管理員不加", account{amy, `PC\amy`}, account{}, errors.New("wts"), true, false},
		{"查不到工作階段：一般權限是自己的帳號", account{amy, `PC\amy`}, account{}, errors.New("wts"), false, true},
	} {
		if got := ownsDesktop(c.process, c.session, c.err, c.elevated); got != c.want {
			t.Errorf("%s：ownsDesktop = %v，預期 %v", c.name, got, c.want)
		}
	}
}
