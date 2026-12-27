package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// userProfileKey 是使用者的語言與輸入法清單（Windows 設定的「語言與地區」、Get-WinUserLanguageList 讀寫的那一份）：
// Languages 列出語言，每個語言的子機碼以輸入法識別（inputTip 的格式）為值名稱。
const userProfileKey = `Control Panel\International\User Profile`

// windowsTips 是這個帳號的輸入法清單。
type windowsTips struct{}

// enabled 直接讀語言清單。input.dll 的 EnumEnabledLayoutOrTip 與 TSF 的 GetProfile、IsEnabledLanguageProfile 不能用：
// 使用者還沒動過清單時，它們把 HKLM 註冊了的 profile 都算成啟用，剛註冊、還沒加入的倉頡與速成會變成「已加入」
// （2026-12-25 在 Windows 11 25H2 的新帳號實測）。Win＋空白的清單也這樣算，所以 0.9.8 之後才有的種類（行列、大易、靈米、
// 自訂碼表）在註冊時設成預設不啟用（register.rs 的 register_profiles）。
func (windowsTips) enabled() (map[string]bool, error) {
	return enabledIn(registry.CURRENT_USER, userProfileKey)
}

func enabledIn(root registry.Key, path string) (map[string]bool, error) {
	languages, err := keyboardsIn(root, path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, keyboards := range languages {
		for _, name := range keyboards {
			if profile, ok := strings.CutPrefix(name, inputTip("")); ok {
				out[profile] = true
			}
		}
	}
	return out, nil
}

func (windowsTips) alone(profiles map[string]bool) (bool, error) {
	return aloneIn(registry.CURRENT_USER, userProfileKey, profiles)
}

func aloneIn(root registry.Key, path string, profiles map[string]bool) (bool, error) {
	languages, err := keyboardsIn(root, path)
	if err != nil {
		return false, err
	}
	for _, keyboards := range languages {
		own := 0
		for _, name := range keyboards {
			if profile, ok := strings.CutPrefix(name, inputTip("")); ok && profiles[profile] {
				own++
			}
		}
		if own > 0 && own == len(keyboards) {
			return true, nil
		}
	}
	return false, nil
}

// keyboardName 是語言子機碼裡代表鍵盤的值名稱：「0404:{CLSID}{profile}」或「0409:00000409」。其他的值是語言自己的設定。
var keyboardName = regexp.MustCompile(`^[0-9A-F]{4}:`)

// Languages 有時只寫 zh-TW，但 InstallLayoutOrTip 和 Get-WinUserLanguageList 都用 zh-Hant-TW
// 的子機碼。即使有同名的 zh-TW 子機碼，裡面的舊鍵盤也不算。香港、澳門亦同。
func keyboardLanguageKey(tag string) string {
	switch strings.ToUpper(tag) {
	case "ZH-TW":
		return "zh-Hant-TW"
	case "ZH-HK":
		return "zh-Hant-HK"
	case "ZH-MO":
		return "zh-Hant-MO"
	}
	return tag
}

// keyboardsIn 是清單裡各語言的鍵盤，名稱一律轉成大寫。
func keyboardsIn(root registry.Key, path string) (map[string][]string, error) {
	fail := func(err error) (map[string][]string, error) {
		return nil, fmt.Errorf("讀不到 Windows 的輸入法清單：%w", err)
	}
	list, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return fail(err)
	}
	defer list.Close()
	languages, _, err := list.GetStringsValue("Languages")
	if err != nil {
		return fail(err)
	}
	out := map[string][]string{}
	for _, language := range languages {
		key, err := registry.OpenKey(root, path+`\`+keyboardLanguageKey(language), registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) { // 沒有自己的輸入法設定的語言
			continue
		}
		if err != nil {
			return fail(err)
		}
		names, err := key.ReadValueNames(0)
		key.Close()
		if err != nil {
			return fail(err)
		}
		for _, name := range names {
			if name = strings.ToUpper(name); keyboardName.MatchString(name) {
				out[language] = append(out[language], name)
			}
		}
	}
	return out, nil
}

// forget 刪掉取消註冊不會帶走的兩項：Windows 移除時替這個帳號寫下的「停用」，以及指向靈犀的預設輸入法。
func (windowsTips) forget() error {
	err := deleteTree(registry.CURRENT_USER, `SOFTWARE\Microsoft\CTF\TIP\`+product.WindowsCLSID, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		err = nil
	}
	return errors.Join(err, forgetDefaultIn(registry.CURRENT_USER, userProfileKey, inputTip("")))
}

func (windowsTips) forgetDefault(profile string) error {
	return forgetDefaultIn(registry.CURRENT_USER, userProfileKey, inputTip(profile))
}

// forgetDefaultIn 清掉以 tip 開頭的「覆寫預設輸入法」；指向別的輸入法時不動。
func forgetDefaultIn(root registry.Key, path, tip string) error {
	const name = "InputMethodOverride"
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil || !strings.HasPrefix(strings.ToUpper(value), tip) {
		return err
	}
	return key.DeleteValue(name)
}

// registered 看 DLL 註冊時（register.rs 的 register_profiles）寫進 HKLM 的語言 profile。
func (windowsTips) registered(profile string) (bool, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, tipProfileKey+profile, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, key.Close()
}

func (windowsTips) install(tip string) error { return changeTip(tip, 0) }
func (windowsTips) remove(tip string) error  { return changeTip(tip, ilotUninstall) }

func platformInputMethods() (map[string]bool, error) { return addedTips(windowsTips{}) }

// platformAddInputMethod 以一般權限執行即可：清單是目前帳號的設定。加入後立刻出現在 Win＋空白的清單。
func platformAddInputMethod(kind string) (string, error) {
	if err := addTip(windowsTips{}, kind, inputMethodName(kind)); err != nil {
		return "", err
	}
	return reopenNote(basePath(), kind), nil
}

// reopenNote：還有程式載著 0.9.8 的 DLL 時，提醒要重新開啟（見 newSince098）。
func reopenNote(base, kind string) string {
	if !newSince098(kind) {
		return ""
	}
	_, _ = update.RepairFixed(base) // 沒有程式在用的舊 DLL 先清掉，剩下的才是還載著的
	for _, dir := range []string{"", "x86"} {
		if old, _ := filepath.Glob(filepath.Join(base, update.FixedDir, dir, "*_tsf.dll.old-0.9.8*")); len(old) > 0 {
			return "按 Win＋空白切換。更新前就開著的程式，要重新開啟才能用。"
		}
	}
	return ""
}

// platformRemoveInputMethod 同樣以一般權限執行，立刻從 Win＋空白的清單消失。
func platformRemoveInputMethod(kind string) (string, error) {
	return "", removeTip(windowsTips{}, kind, inputMethodName(kind))
}

func inputMethodName(kind string) string {
	for _, m := range inputMethodNames {
		if m.Kind == kind {
			return m.Name
		}
	}
	return kind
}
