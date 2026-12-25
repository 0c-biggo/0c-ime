//go:build linux

package linuxinstall

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
)

func sortStrings(s []string) { sort.Strings(s) }

// Usage 是 bundle 子命令的說明。參數與舊版 install.py 相同（舊的更新器與文件經由套件的 install.py 轉過來）。
const Usage = "用法：" + product.ID + "-update bundle check|install|rollback|restore-user|uninstall [--backup 備份目錄] [--restore-user] [--home 家目錄] [--bundle 套件目錄]"

// Options 是 bundle 子命令的參數。
type Options struct {
	Action      string
	Backup      string
	RestoreUser bool
	Home        string
	Bundle      string
}

// ParseArgs 解析參數。動作可以出現在選項前後（與 argparse 相同）；選項接受 -x 與 --x、--x=值。
func ParseArgs(args []string, defaultBundle string) (*Options, error) {
	fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := &Options{}
	fs.StringVar(&o.Backup, "backup", "", "安裝時顯示的套件備份目錄")
	fs.BoolVar(&o.RestoreUser, "restore-user", false, "rollback 時一併還原該次安裝前保存的個人詞庫；目前的詞庫另存一份")
	fs.StringVar(&o.Home, "home", "", "安裝家目錄，預設為目前使用者")
	fs.StringVar(&o.Bundle, "bundle", "", "要驗證及安裝的套件目錄；可用新版安裝工具處理舊套件")
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("%v\n%s", err, Usage)
		}
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}
	if len(positional) != 1 {
		return nil, fmt.Errorf("%s", Usage)
	}
	switch o.Action = positional[0]; o.Action {
	case "check", "install", "rollback", "restore-user", "uninstall":
	default:
		return nil, fmt.Errorf("未知動作 %q\n%s", o.Action, Usage)
	}
	if o.Home == "" {
		h, err := homeDir()
		if err != nil {
			return nil, err
		}
		o.Home = h
	}
	if o.Bundle == "" {
		o.Bundle = defaultBundle
	}
	return o, nil
}

// failedVerb：解除安裝、回復失敗時不說「安裝失敗」（#280）。
func failedVerb(action string) string {
	switch action {
	case "uninstall":
		return "解除安裝"
	case "rollback":
		return "回復"
	case "restore-user":
		return "還原個人詞庫"
	case "check":
		return "檢查"
	}
	return "安裝"
}

// Command 執行 bundle 子命令，回傳結束碼。訊息與舊版 install.py 相同：舊的更新器會改寫其中幾句（見 cmd/0c-update）。
// undo 是撤回還原個人詞庫時要執行的命令（說明用），例如 "~/.local/bin/0c-update bundle"。
func Command(args []string, defaultBundle, undo string, out, errOut io.Writer) int {
	stdout, stderr = out, errOut
	defer func() { stdout, stderr = os.Stdout, os.Stderr }()
	warn = func(format string, a ...any) { fmt.Fprintf(errOut, format+"\n", a...) }
	o, err := ParseArgs(args, defaultBundle)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	if err = run1(o, undo); err != nil {
		fmt.Fprintf(errOut, "%s失敗：%v\n", failedVerb(o.Action), err)
		return 1
	}
	return 0
}

func run1(o *Options, undo string) error {
	if getuid() == 0 {
		return errors.New("請以一般使用者執行，不要使用 sudo")
	}
	home := realpath(o.Home)
	switch o.Action {
	case "uninstall", "rollback", "restore-user":
		verb := map[string]string{"uninstall": "移除", "rollback": "回復"}[o.Action]
		if verb == "" {
			verb = "還原"
		}
		if err := requireDesktopStopped(false, verb); err != nil {
			return err
		}
		unlock, err := lock(home)
		if err != nil {
			return err
		}
		defer unlock()
		icons := iconFiles(home)
		switch o.Action {
		case "restore-user":
			if o.Backup == "" {
				return errors.New("restore-user 需要 --backup")
			}
			kept, err := RestoreUserStore(o.Home, o.Backup)
			if err != nil {
				return err
			}
			show("已還原個人詞庫；還原前的詞庫另存於：%s", kept)
			show("撤回：%s restore-user --backup %s", undo, kept)
			return nil
		case "rollback":
			if o.Backup == "" {
				return errors.New("rollback 需要 --backup")
			}
			kept, err := Rollback(o.Home, o.Backup, o.RestoreUser)
			if err != nil {
				return err
			}
			forgetZuinRestore(home)
			refreshIconTheme(home, icons)
			restoreSessionAddonDirs(o.Home)
			if kept != "" {
				show("已回復程式與配對字典，並還原安裝前的個人詞庫；回復前的詞庫另存於：%s", kept)
				// 回復後已安裝的是舊版；撤回要用新版的安裝工具（舊版可能沒有 restore-user）。
				show("撤回：%s restore-user --backup %s", undo, kept)
			} else if product.Zigen {
				show("已回復程式與配對字典。")
			} else {
				show("已回復程式與配對字典，個人詞庫保留；若舊版無法讀取新版格式，會照常輸入但不存檔，可加 --restore-user。")
			}
			show("重新登入後生效。")
			return nil
		}
		retained, err := Uninstall(home)
		if err != nil {
			return err
		}
		forgetZuinRestore(home)
		refreshIconTheme(home, icons)
		unlock()
		if product.Zigen {
			show("已移除套件程式；字典、診斷紀錄與備份保留。")
		} else {
			show("已移除套件程式；字典、個人詞庫、診斷紀錄與備份保留。")
		}
		if len(retained) > 0 {
			show("本機曾修改，保留：%s", strings.Join(retained, ", "))
		}
		return nil
	}
	bundle := realpath(o.Bundle)
	r, err := Verify(bundle)
	if err != nil {
		return err
	}
	if err = RuntimeCheck(bundle, r); err != nil {
		return err
	}
	show("已驗證"+product.Name+" %s（%s）", r.Version, r.Channel)
	if o.Action != "install" {
		return nil
	}
	if !firstInstall(o.Home) {
		if err = requireDesktopStopped(true, "覆蓋"); err != nil {
			return err
		}
	}
	unlock, err := lock(home)
	if err != nil {
		return err
	}
	icons := iconFiles(home)
	oldEnv, err := addonEnvChange(home)
	if err != nil {
		unlock()
		return err
	}
	restoreZuin := zuinRestoreNeeded(o.Home) // 要在移除 90-0c.conf 的舊設定之前判斷
	backup, err := Install(bundle, o.Home, r)
	if err != nil {
		unlock()
		return err
	}
	pruneBackups(home, backup)
	if restoreZuin {
		markZuinRestore(home, r.Version, time.Now())
	}
	afterInstall(o.Home) // 在刷新圖示之前：選單項目的圖示也算進這次的圖示變動
	refreshIconTheme(home, icons)
	unlock()
	show("安裝完成，舊程式與配對字典備份：%s", backup)
	clearSessionAddonDirs(o.Home, oldEnv != nil)
	known := false                          // Fcitx5 回答了載入與否（已說明過，下面不再提示重新啟動）
	if getenv("ZC_MANAGED_RELOAD") != "1" { // 更新器代為執行時由它重新載入並核對
		settingsDependencies(home)
		if which("fcitx5") {
			_, known = reportFcitxAddon(o.Home, 3*time.Second)
		}
	}
	ibus := isFile(filepath.Join(o.Home, optionalDst("bin/"+product.ID+"-ibus")))
	// done 說明接下來要做什麼；靈犀字根沒有個人詞庫，只說後半句。
	done := func(mark, next string) {
		if product.Zigen {
			if next != "" {
				show("%s", next)
			}
			return
		}
		show("個人詞庫已保留%s%s", mark, next)
	}
	switch {
	case getenv("ZC_INPUT_SETUP") == "1":
		done("。", "") // 0c-update 接著設定輸入法框架並說明下一步
	case getenv("ZC_SHELL_UNUSED") == "1":
		done("。", "登出再登入後生效。")
	case getenv("ZC_MANAGED_RELOAD") == "1":
		done("，", "更新器將重新載入輸入法並核對生效。")
	case ibus && isFile(filepath.Join(o.Home, ibusComponent)):
		done("。", "下次登入（或重新選用 IBus 的"+product.Methods+"）後載入新版。")
	case known:
		done("。", "")
	default:
		done("。", "重新啟動 Fcitx5 或下次登入後載入新版。")
		if ibus && !which("fcitx5") {
			show("使用 IBus（例如 Ubuntu／GNOME）：執行 %s register", filepath.Join(o.Home, optionalDst("bin/"+product.ID+"-ibus")))
		}
	}
	return nil
}
