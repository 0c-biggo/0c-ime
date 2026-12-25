//go:build linux

package main

// Linux 完整套件的安裝工具（#412）：install.py 改寫進 0c-update，使用者端不再需要 python3。
//
//	0c-update bundle check|install|rollback|restore-user|uninstall [--backup 目錄] [--restore-user] [--home 目錄] [--bundle 目錄]
//
// 參數、訊息與結束碼與 0.2.18 以前的 install.py 相同；套件仍附一支只轉交參數的 install.py
// （scripts/install_package.py），0.2.18 以前的更新器照舊執行 python3 install.py install 也會走到這裡。

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/linuxinstall"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// installShimMarker 出現在 #412 起套件裡的 install.py（轉給 bin/0c-update bundle 的薄殼）。沒有它的是舊套件：
// install.py 是完整的 Python 安裝工具，改由這一版的 bundle 處理，不需要 python3。
const installShimMarker = "0c-install-shim: 1"

// bundleExit 是 bundle 子命令的結束碼；訊息已經印過。
type bundleExit int

func (e bundleExit) Error() string        { return fmt.Sprintf("bundle 結束碼 %d", int(e)) }
func (e bundleExit) Is(target error) bool { return target == errReported }

func bundleCommand(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	// 預設的套件是自己所在的套件：<套件>/bin/0c-update。
	defaultBundle := filepath.Dir(filepath.Dir(exe))
	if code := linuxinstall.Command(args, defaultBundle, undoCommand(exe), os.Stdout, os.Stderr); code != 0 {
		return bundleExit(code)
	}
	return nil
}

// undoCommand 是撤回還原個人詞庫時要執行的命令（訊息用）。回復之後 ~/.local/bin/0c-update 是舊版，可能沒有 bundle；
// 改指排程用的穩定副本，它只往新版走。
func undoCommand(exe string) string {
	home, err := os.UserHomeDir()
	if err == nil && exe == filepath.Join(home, ".local/bin/"+product.ID+"-update") {
		if stable := filepath.Join(home, linuxinstall.StableUpdater); regularFile(stable) {
			exe = stable
		}
	}
	return exe + " bundle"
}

// goInstaller：root 的 install.py 是 #412 起轉給 0c-update 的薄殼。
func goInstaller(script string) bool {
	if product.Zigen {
		return true // 靈犀字根的每一版都由 0c-zigen-update 安裝，套件不附 install.py
	}
	b, err := os.ReadFile(script)
	return err == nil && bytes.Contains(b, []byte(installShimMarker))
}

// selfExe 是這一支 0c-update。/proc/self/exe 指的是執行中的 inode：自己的檔案在安裝或回復中被換掉也還執行得到原版。
const selfExe = "/proc/self/exe"

// bundleInstallerFor 是安裝套件 root 的程式：新版套件由它自己的 0c-update 安裝（新版才知道新版有哪些檔案，
// 與以前執行套件的 install.py 相同）；舊套件由這一支安裝。
func bundleInstallerFor(root string) string {
	if goInstaller(filepath.Join(root, "install.py")) {
		return filepath.Join(root, "bin/"+product.ID+"-update")
	}
	return selfExe
}

// installedInstaller 是回復、移除與還原個人詞庫的程式。以前執行安裝目錄的 tools/install.py（已安裝那一版的安裝工具）；
// 現在由這一支處理，只有已安裝的版本比這一支新、而且它有 bundle（tools/install.py 是薄殼）時交給已安裝的
// ~/.local/bin/0c-update：新版可能多了這一支不認得的檔案。
func installedInstaller(base string) string {
	installed, err := installedVersion()
	if err != nil || installed == "" {
		return selfExe
	}
	if order, err := update.CompareVersion(installed, buildVersion); err != nil || order <= 0 {
		return selfExe
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return selfExe
	}
	exe := filepath.Join(home, ".local/bin/"+product.ID+"-update")
	if goInstaller(filepath.Join(base, "tools/install.py")) && regularFile(exe) {
		return exe
	}
	return selfExe
}

// runBundle 執行 exe bundle args。capture 時收下輸出交給呼叫者（外殼更新改寫訊息），否則直接接到這一支的輸出。
func runBundle(ctx context.Context, exe string, args, env []string, capture bool) (string, error) {
	cmd := exec.CommandContext(ctx, exe, append([]string{"bundle"}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	if capture {
		cmd.Stdout, cmd.Stderr = &out, &out
	} else {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	err := cmd.Run()
	return out.String(), err
}

func rollbackArgs(backup string, restoreUser bool) []string {
	args := []string{"rollback", "--backup", backup}
	if restoreUser {
		args = append(args, "--restore-user")
	}
	return args
}

// bundleError 把安裝工具的失敗說明成一行（訊息已經印過時只說結束碼）。
func bundleError(what, text string, err error) error {
	if text = strings.TrimSpace(text); text != "" {
		return fmt.Errorf("%s：%s (%w)", what, text, err)
	}
	return fmt.Errorf("%s (%w)", what, err)
}
