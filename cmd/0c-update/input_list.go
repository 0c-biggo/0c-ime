package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// tipLanguage 是繁體中文（台灣），guids.rs 的 LANGID。
const tipLanguage = "0404"

// inputTip 是一種輸入法在 Windows 語言清單裡的識別：語言、TSF 的 CLSID 與語言 profile。
func inputTip(profile string) string { return tipLanguage + ":" + product.WindowsCLSID + profile }

// tipProfiles 是各種類的語言 profile。
var tipProfiles = func() map[string]string {
	out := map[string]string{}
	for _, m := range product.InputMethods {
		out[m.Kind] = m.TSF
	}
	return out
}()

// tipList 是 Windows 輸入法清單的操作，由 input_methods_windows.go 實作（測試換成假的）。
type tipList interface {
	enabled() (map[string]bool, error)            // 這個帳號清單裡屬於靈犀的 profile
	registered(profile string) (bool, error)      // DLL 註冊時寫進 HKLM 的 profile 在不在
	install(tip string) error                     // 加入這個帳號的清單
	remove(tip string) error                      // 從這個帳號的清單拿掉
	alone(profiles map[string]bool) (bool, error) // 有語言的鍵盤只剩這幾個靈犀的 profile
	forgetDefault(profile string) error           // 「覆寫預設輸入法」是這個 profile 時清掉
	forget() error                                // 取消註冊後，刪掉系統替這個帳號記的啟用狀態與預設輸入法
}

// microsoftBopomofo 是微軟注音，中文（台灣）的預設輸入法。
const microsoftBopomofo = "0404:{B115690A-EA02-48D5-A231-E3578D2FDF80}{B2F9C502-1742-11D4-9790-0080C882687E}"

// keepKeyboard 在拿掉這些 profile 之前呼叫：拿掉一個語言的最後一個鍵盤，Windows 會連語言一起刪掉，使用者就沒有中文可以打。
// 會變成這樣時先補上微軟注音；補不上就回傳錯誤，這些 profile 不能拿。
func keepKeyboard(l tipList, profiles map[string]bool) error {
	alone, err := l.alone(profiles)
	if err != nil || !alone {
		return err
	}
	if err := l.install(microsoftBopomofo); err != nil {
		return err
	}
	if alone, err = l.alone(profiles); err == nil && alone {
		err = errors.New("Windows 沒有把微軟注音加入清單")
	}
	return err
}

// delistingRegistrar 解除安裝時，先把靈犀的輸入法從這個帳號的清單拿掉，再取消註冊。先取消註冊的話，Windows 不認得這些
// 項目，InstallLayoutOrTip 會回報成功卻拿不掉，「語言選項」就一直留著「無法使用的輸入法」。取消註冊失敗而恢復註冊時，一併加回。
// 只用在解除安裝：更新與回復也會取消註冊，那時清單要留著。
type delistingRegistrar struct {
	update.Registrar
	list    tipList
	removed []string
}

func (r *delistingRegistrar) Unregister(dll string) error {
	enabled, err := r.list.enabled()
	if err == nil && len(enabled) > 0 {
		err = keepKeyboard(r.list, enabled)
	}
	if err == nil {
		for _, m := range product.InputMethods {
			if tip := inputTip(m.TSF); enabled[m.TSF] && r.list.remove(tip) == nil {
				r.removed = append(r.removed, tip)
			}
		}
	}
	return r.Registrar.Unregister(dll)
}

func (r *delistingRegistrar) Register(dll string) error {
	err := r.Registrar.Register(dll)
	for _, tip := range r.removed {
		if err == nil {
			err = r.list.install(tip)
		}
	}
	if err == nil {
		r.removed = nil
	}
	return err
}

// finish 在解除安裝完成後呼叫。拿掉過的話忘掉「已加入過」的記號，重新安裝時才會再加入清單；使用者自己先移除的照舊不加回。
// 回傳還留在清單裡的輸入法，由呼叫端提示使用者自己移除。
func (r *delistingRegistrar) finish(base string) (left []string) {
	if len(r.removed) > 0 {
		os.Remove(inputListMarker(base))
		r.list.forget() // 使用者看不到，刪不掉也不影響
	}
	enabled, _ := r.list.enabled()
	for _, m := range product.InputMethods {
		if enabled[m.TSF] {
			left = append(left, m.Name)
		}
	}
	return left
}

// addedTips 是已加入、而且這台電腦確實有註冊的種類。清單是使用者的設定，移除靈犀 0.9.7 以前的版本之後
// 項目會留在裡面，但已經不能用。
func addedTips(l tipList) (map[string]bool, error) {
	enabled, err := l.enabled()
	if err != nil {
		return nil, err
	}
	added := map[string]bool{}
	for kind, profile := range tipProfiles {
		if !enabled[profile] {
			continue
		}
		if added[kind], err = l.registered(profile); err != nil {
			return nil, err
		}
	}
	return added, nil
}

// addTip 把一種輸入法加入這個帳號的清單；已加入時不變動。沒有註冊的 profile 不加：加了也不能用。加入後再查一次，
// 清單裡真的有才算成功。
func addTip(l tipList, kind, name string) error {
	profile, ok := tipProfiles[kind]
	if !ok {
		return fmt.Errorf("不認得的輸入法：%s", kind)
	}
	registered, err := l.registered(profile)
	if err != nil {
		return err
	}
	if !registered {
		return fmt.Errorf("Windows 還沒有登記%s：請重新安裝最新版的"+product.Name+"，並在系統詢問時確認系統管理員權限", name)
	}
	enabled, err := l.enabled()
	if err != nil {
		return err
	}
	if enabled[profile] {
		return nil
	}
	if err := l.install(inputTip(profile)); err != nil {
		return err
	}
	if enabled, err = l.enabled(); err != nil {
		return err
	}
	if !enabled[profile] {
		return errors.New("Windows 沒有把" + name + "加入輸入法清單：請到 Windows 設定的「時間與語言 → 語言與地區」，在「中文（台灣）」的鍵盤裡新增")
	}
	return nil
}

// removeTip 把一種輸入法移出這個帳號的清單；已經不在時不變動。InstallLayoutOrTip 拿不掉也會回報成功，所以移除後再查一次。
func removeTip(l tipList, kind, name string) error {
	profile, ok := tipProfiles[kind]
	if !ok {
		return fmt.Errorf("不認得的輸入法：%s", kind)
	}
	enabled, err := l.enabled()
	if err != nil {
		return err
	}
	if !enabled[profile] {
		return nil
	}
	const keyboards = "Windows 設定的「時間與語言 → 語言與地區」，在「中文（台灣）」的鍵盤裡"
	if err := keepKeyboard(l, map[string]bool{profile: true}); err != nil {
		return fmt.Errorf("沒有移除%s：它是「中文（台灣）」唯一的鍵盤，移除後就打不出中文，而微軟注音又補不上（%w）。請先到 "+keyboards+"新增另一種輸入法", name, err)
	}
	if err := l.remove(inputTip(profile)); err != nil {
		return err
	}
	if enabled, err = l.enabled(); err != nil {
		return err
	}
	if enabled[profile] {
		return errors.New("Windows 沒有把" + name + "移出輸入法清單：請到 " + keyboards + "移除")
	}
	return l.forgetDefault(profile)
}

// inputListMarker 記下已替這個帳號把靈犀注音加入過語言清單（#191）。
func inputListMarker(base string) string { return filepath.Join(base, "update", "input-list") }

// listInputMethodOnce 第一次安裝（或從還沒有這一步的舊版更新）時把靈犀注音加入這個帳號的輸入法清單，
// 之後不再加：使用者自己從清單移除的，更新不會再放回去。add 失敗時不留記號，下次安裝或更新再試。
// 先看記號再查身分（owns，見 ownsDesktop）：登入工作與每日檢查每次都會走到這裡，已加入過的帳號不必查 token 與帳號名稱
// （網域電腦連不到網域控制站時查帳號可能要等很久，會拖慢引擎啟動）。owns 為 false 時不加入、不留記號。
func listInputMethodOnce(base string, owns func() bool, add func() error) error {
	marker := inputListMarker(base)
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	if !owns() {
		return nil
	}
	if err := add(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(inputTip(product.InputMethods[0].TSF)+"\n"), 0o600)
}

// account 是一個 Windows 帳號：SID 與「網域\帳號」名稱，查不到的留空字串。
type account struct{ sid, name string }

// ownsDesktop 判斷這個程序能不能替它的帳號加入輸入法清單（#191）：InstallLayoutOrTip 寫的是這個程序的 HKCU，記號寫在它的
// LOCALAPPDATA，只有這個程序就是工作階段登入的那位使用者時才加入。在 UAC 對話框輸入另一個系統管理員帳號
// （over-the-shoulder）時，提權的安裝程式是那個管理員：加進去的會是管理員的清單、桌面使用者的清單不變，還可能在桌面使用者的
// 工作階段裡切換鍵盤。這時不加入，只提示。不會有之後補上的時候：提權的安裝程式本來就把整套安裝（%LOCALAPPDATA%\Zuin 的
// 程式與收據、自動更新與登入工作）都寫在那個管理員帳號，桌面使用者沒有登入工作；要以桌面使用者自己的帳號確認系統管理員權限
// 重新安裝才會裝到它那邊（並加入它的清單）。安裝程式在開始安裝前就擋下這種情形（#199，見 installsForOtherAccount），
// 這裡只剩查不到桌面 shell、以名稱比對才認出不同帳號的少數情形。
// 一般權限的程序（登入工作、每日檢查，以 runas 執行的也一樣）一律加入、不查身分：InstallLayoutOrTip 與記號都落在它自己的帳號，
// 只有提權時 UAC 可能換成另一個帳號。
// 提權時以 SID 比對：工作階段使用者的 SID 取自桌面 shell 的擁有者（見 sessionAccount），不靠名稱；Azure AD 與 Microsoft 帳號的
// 電腦上，token 查到的名稱與工作階段的使用者名稱寫法可能不同。拿不到工作階段使用者的 SID 時才退回比名稱。session 兩者皆空是
// 沒有登入使用者（服務、SSH），不加入；查不到工作階段（err）時，提權的程序不加入。
func ownsDesktop(process, session account, err error, elevated bool) bool {
	if !elevated {
		return true
	}
	if err != nil {
		return false
	}
	if process.sid != "" && session.sid != "" {
		return strings.EqualFold(process.sid, session.sid)
	}
	return session.name != "" && strings.EqualFold(process.name, session.name)
}
