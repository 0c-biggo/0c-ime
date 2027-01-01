package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
	"github.com/0c-biggo/0c-ime/internal/update"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// DefaultFeed 是正式發布的已簽章索引（S3 bucket 0c-releases，公開路徑 https://s3.biggo.com/0c-releases/<key>）。
const DefaultFeed = product.Feed

// pointerSince 是第一個認得引擎指標的完整安裝版本；更舊的外殼只能以完整安裝更新。
var pointerSince = product.Since("0.1.0-dev.18")

// unattendedInstall：這次安裝由背景自動更新執行、沒有使用者在看（macOS 的輸入法程式交接只在使用者離開時做，#178）。
// 終端機、.pkg 與設定程式「立即安裝」（finish）都是使用者自己執行的安裝。這個程式一次只執行一個命令。
var unattendedInstall bool

// system 是真實作業系統上的 autoupdate.Platform。
type system struct {
	base      string
	feed      string
	consent   bool          // 使用者親自執行 finish：可以做需要確認的安裝
	shellIdle time.Duration // 外殼切換前重新核對的閒置門檻
	atLogin   bool          // 登入時、桌面啟動前（Linux login 單元）：可以換外殼
	// archiveSHA 是正在安裝的外殼套件的 SHA-256（自我測試的紀錄用，#293）
	archiveSHA string
}

func (p *system) Installed() (string, error) {
	if v := autoupdate.PointerVersion(p.base); v != "" {
		return v, nil
	}
	return installedVersion()
}
func (p *system) Running(context.Context) (string, bool, error) {
	info, running, err := autoupdate.Health(dialEngine)
	return info["version"], running, err
}
func (p *system) Fetch(ctx context.Context, lastSerial uint64) (*update.SignedFeed, error) {
	f, _, err := update.ReadSignedFeed(ctx, update.Client(), p.feed, update.TrustedKeys(), time.Now(), lastSerial)
	if err == nil {
		// 索引上的版本還沒有更新內容的快取時順便取一次（#410）；取不到不影響這次查詢。
		refreshNotes(p.base, p.feed, f.Version, notesBackgroundRetry)
	}
	return f, err
}
func (p *system) Download(ctx context.Context, t autoupdate.Target, dir string) (string, error) {
	goos, arch := p.Target()
	keep := "0c-" + t.SHA256
	entries, _ := os.ReadDir(dir)
	for _, e := range entries { // 只保留本次目標
		if !strings.HasPrefix(e.Name(), keep) {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	interactive := p.consent || autoupdate.DownloadRequested(p.base, t)
	var lastRequest, lastProgress time.Time
	return update.DownloadWithOptions(ctx, update.Client(), update.Asset{OS: goos, Arch: arch, URL: t.URL, SHA256: t.SHA256, Size: t.Size}, dir, update.DownloadOptions{
		BytesPerSecond: update.BackgroundBytesPerSecond,
		Rate: func() int64 {
			if !interactive && time.Since(lastRequest) >= 250*time.Millisecond {
				lastRequest = time.Now()
				interactive = autoupdate.DownloadRequested(p.base, t)
			}
			if interactive {
				return 0
			}
			return update.BackgroundBytesPerSecond
		},
		Progress: func(progress update.DownloadProgress) {
			if progress.Phase == "downloading" && progress.Received != progress.Total && time.Since(lastProgress) < 250*time.Millisecond {
				return
			}
			lastProgress = time.Now()
			_ = autoupdate.WriteOperation(p.base, autoupdate.Operation{Version: t.Version, SHA256: t.SHA256, Phase: progress.Phase, Received: progress.Received, Total: progress.Total, Interactive: interactive})
		},
	})
}
func (p *system) Prepare(_ context.Context, archive string, t autoupdate.Target) (string, error) {
	layout, ok := coreLayout()
	if !ok || !shellSupportsPointer() {
		return "", autoupdate.ErrNeedsShell
	}
	goos, arch := p.Target()
	return autoupdate.PrepareCore(p.base, scratchRoot(), archive, t, goos, arch, layout)
}
func (p *system) SwitchCore(dir, version string) error {
	if product.Zigen {
		_, old := offlineEngine(p.base)
		zigen.PreserveDayi(p.base, old, filepath.Join(p.base, filepath.FromSlash(dir), "data"))
	}
	return autoupdate.SwitchPointer(p.base, dir, version)
}
func (p *system) RevertCore(dir string) error { return autoupdate.RevertPointer(p.base, dir) }
func (p *system) Drain(ctx context.Context) error {
	return autoupdate.Drain(ctx, dialEngine, 40*time.Second)
}
func (p *system) StartEngine(ctx context.Context) error {
	if err := startEngine(p.base); err != nil {
		return err
	}
	return waitForEngine(ctx, dialEngine)
}

// waitForEngine 等引擎開始服務，最多 15 秒。
func waitForEngine(ctx context.Context, dial autoupdate.Dialer) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := dial(time.Second); err == nil {
			c.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("引擎未在 15 秒內開始服務")
}
func (p *system) InstallShell(ctx context.Context, archive string) (bool, error) {
	if !p.ReloadsShell() && deferShell() && !p.atLogin {
		return false, autoupdate.ErrAtLogin
	}
	if !p.consent && !p.atLogin && !shellUnattended() && !shellKeepsRegistration(p.base, archive) {
		return false, autoupdate.ErrNeedsConsent
	}
	s, err := autoupdate.Load(p.base)
	if err != nil || s.Target == nil {
		return false, fmt.Errorf("沒有待安裝的版本")
	}
	// 這個套件裡的新版更新器上次自我測試無法判定、還在冷卻：不必再解開套件（#293）。
	if result, detail, ok := stagedVerdict(p.base, s.Target.SHA256); ok && result == selftestInconclusive && handsOver(s.Target.Version) {
		return false, fmt.Errorf("新版更新器自我測試無法完成，稍後再試（%s）", detail)
	}
	p.archiveSHA = s.Target.SHA256
	goos, arch := p.Target()
	root, cleanup, err := update.StageIn(scratchRoot(), archive, s.Target.SHA256, goos, arch)
	if err != nil {
		return false, err
	}
	defer cleanup()
	r, err := update.Verify(root, goos, arch)
	if err != nil {
		return false, err
	}
	if r.Version != s.Target.Version {
		return false, fmt.Errorf("套件版本 %s 與索引 %s 不符", r.Version, s.Target.Version)
	}
	// #292：這一版只核對，安裝交給套件裡新版的 0c-update（Windows 要系統管理員時提權的也是新版）。還沒有交接命令的
	// 舊套件（回復、特殊規則）照舊在這個行程裡安裝。
	if handsOver(r.Version) {
		return p.handOverInstall(ctx, root, r)
	}
	return p.installStaged(ctx, root, r)
}

// installStaged 在這個行程裡安裝已核對的套件：交接後的新版（install-staged）與還沒有交接命令的舊套件都走這裡。
func (p *system) installStaged(ctx context.Context, root string, r *update.Release) (bool, error) {
	if p.ReloadsShell() {
		return p.installReloadableShell(ctx, root, r)
	}
	// 沒有使用者親自確認的安裝（背景自動更新）：macOS 只在使用者離開時交接輸入法程式（#178）。
	unattendedInstall = !p.consent
	if err := install(root, r); err != nil {
		return false, err
	}
	afterInstall()
	// Windows 不等重新登入（#253）；macOS 安裝時已請舊的輸入法程式結束（#170），只有要重新登入的情況才回 pending。
	// 其餘由協調器接著以 ShellReady 與執行中的引擎核對。
	return shellPendingAfterInstall(), nil
}

func (p *system) ReloadsShell() bool { return reloadableShell() }

func (p *system) ShellNeedsIdle() bool { return runtime.GOOS == "darwin" }

// ShellNeedsIdleFor（autoupdate.ShellArchiveIdleGate）：Windows 背景排程能以一般權限裝好的外殼更新（TSF 註冊不變，#294）
// 同核心更新一樣等使用者閒置；要改註冊的不等，馬上停在 needs_consent 通知使用者。使用者親自按「立即安裝」時不等。
func (p *system) ShellNeedsIdleFor(archive string) bool {
	return !p.consent && !shellUnattended() && shellKeepsRegistration(p.base, archive)
}

// Conditions：OS 無法判斷閒置時（Wayland 非 GNOME、無桌面等），以引擎距上次按鍵的時間代替；
// 引擎沒有執行即視為閒置。
func (p *system) Conditions() autoupdate.Conditions {
	c := conditions()
	if c.IdleKnown {
		return c
	}
	info, running, err := autoupdate.Health(dialEngine)
	switch {
	case err == nil && !running:
		c.Idle, c.IdleKnown = 24*time.Hour, true
	case err == nil && info["idle_seconds"] != "":
		var sec int
		if _, e := fmt.Sscan(info["idle_seconds"], &sec); e == nil {
			c.Idle, c.IdleKnown = time.Duration(sec)*time.Second, true
		}
	}
	return c
}
func (p *system) Notify(n autoupdate.Notice) error { return notify(n) }
func (p *system) Target() (string, string)         { return runtime.GOOS, runtime.GOARCH }

// Activated：核心更新生效後，把新版的 0c-update 換成排程使用的穩定副本，並清掉用不到的核心目錄。
func (p *system) Activated(t autoupdate.Target, dir string) {
	if dir != "" {
		src := filepath.Join(p.base, filepath.FromSlash(dir), filepath.Base(updaterName()))
		if _, err := os.Stat(src); err == nil {
			// 先自我測試才換（#293）；沒通過時保留原本的穩定副本，之後的背景喚起再試。
			_ = adoptStableUpdater(src, t.Version, p.base)
		}
	}
	refreshStableMCP(p.base)      // 核心目錄附了新的 0c-mcp 時換上（Windows）
	refreshStableLauncher(p.base) // 同上，排程用的啟動器 0c-updatew（Windows，#289）
	autoupdate.PruneCore(p.base)
	os.RemoveAll(filepath.Join(p.base, "update", "downloads"))
}

// installStagedShell 在登入時完成排定的外殼更新：已下載、已核對的套件以完整安裝套用。
func installStagedShell(p *system) error {
	s, err := autoupdate.Load(p.base)
	if err != nil || s.Stage != autoupdate.StagePending || s.Target == nil || s.Target.Kind != "shell" || s.Download == "" {
		return err
	}
	if v, _ := installedVersion(); v == s.Target.Version {
		return nil
	}
	_, err = p.InstallShell(context.Background(), s.Download)
	return err
}

func updaterName() string {
	if runtime.GOOS == "windows" {
		return product.ID + "-update.exe"
	}
	return product.ID + "-update"
}

// stableUpdater 是排程執行的 0c-update 位置，不隨版本目錄移動。
func stableUpdater(base string) string { return filepath.Join(base, "bin", updaterName()) }

// removeOldCopies 清掉先前替換留下的舊檔（dst.old、dst.old-N）；仍在執行的刪不掉，留到下次。
func removeOldCopies(dst string) {
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		return
	}
	prefix := filepath.Base(dst) + ".old"
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			os.Remove(filepath.Join(filepath.Dir(dst), e.Name()))
		}
	}
}

// copyBeside 把 src 複製成 dst 旁邊的暫存檔 dst.new，回傳暫存檔路徑。
func copyBeside(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".new"
	os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if err = out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// replaceUpdater 以改名換上新檔；Windows 上執行中的檔案不能覆寫但可改名，舊檔下次清除。
func replaceUpdater(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if a, err := filepath.Abs(src); err == nil {
		if b, err := filepath.Abs(dst); err == nil && strings.EqualFold(a, b) {
			return nil
		}
	}
	tmp, err := copyBeside(src, dst)
	if err != nil {
		return err
	}
	// 舊檔改名後留給下次清除（Windows 上執行中的檔案刪不掉）。名字每次都不同：上一次留下的 .old 可能仍被執行中的
	// 行程當作映像（例如下載很久的 auto），固定名字會讓下一次替換在改名時失敗，穩定副本就停在舊版。
	removeOldCopies(dst)
	old := fmt.Sprintf("%s.old-%d", dst, time.Now().UnixNano())
	if err = os.Rename(dst, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, dst); err != nil {
		os.Rename(old, dst)
		return err
	}
	os.Remove(old) // Windows 上仍在執行時會失敗，留待下次
	return nil
}

func shellSupportsPointer() bool {
	v, err := installedVersion()
	if err != nil || v == "" {
		return false
	}
	order, err := update.CompareVersion(v, pointerSince)
	return err == nil && order >= 0
}

// autoCommand 處理 auto、finish、mode、pause、resume、schedule。
func autoCommand(action string, args []string) (resultErr error) {
	jsonRequested := false
	for _, arg := range args {
		if isJSONFlag(arg) {
			jsonRequested = true
		}
	}
	defer func() {
		if jsonRequested && resultErr != nil && !errors.Is(resultErr, errReported) {
			if errors.Is(resultErr, autoupdate.ErrLocked) {
				resultErr = autoupdate.ErrUpdateInProgress
			}
			resultErr = failJSON(os.Stdout, resultErr)
		}
	}()
	base := basePath()
	switch action {
	case "mode":
		// 設定程式的「更新方式」下拉選單（#340）加 -json：成功回 {schema,ok,mode}，錯誤照契約格式。
		values := make([]string, 0, len(args))
		for _, arg := range args {
			if !isJSONFlag(arg) {
				values = append(values, arg)
			}
		}
		if len(values) != 1 || (values[0] != autoupdate.ModeAuto && values[0] != autoupdate.ModeAsk && values[0] != autoupdate.ModeManual) {
			return fmt.Errorf("用法：" + product.ID + "-update mode auto|ask|manual [-json]")
		}
		if !jsonRequested {
			return editState(base, func(s *autoupdate.State) { s.Mode = values[0] })
		}
		s, err := autoupdate.EditState(base, func(s *autoupdate.State) error { s.Mode = values[0]; return nil })
		if err != nil {
			return err
		}
		return emitJSON(os.Stdout, struct {
			Schema int    `json:"schema"`
			OK     bool   `json:"ok"`
			Mode   string `json:"mode"`
		}{contractSchema, true, s.Mode})
	case "pause":
		if len(args) != 1 {
			return fmt.Errorf("用法：" + product.ID + "-update pause <天數>，例如 pause 7")
		}
		var days int
		if _, err := fmt.Sscan(args[0], &days); err != nil || days < 1 || days > 30 {
			return fmt.Errorf("暫停天數須為 1–30")
		}
		return editState(base, func(s *autoupdate.State) { s.PausedUntil = time.Now().Add(time.Duration(days) * 24 * time.Hour) })
	case "resume":
		return editState(base, func(s *autoupdate.State) { s.PausedUntil = time.Time{} })
	case "snooze":
		flags := flag.NewFlagSet(action, flag.ContinueOnError)
		target := flags.String("target", "", "通知中的版本")
		hash := flags.String("target-sha256", "", "通知中的資產 SHA-256")
		if err := flags.Parse(args); err != nil {
			return err
		}
		_, hashError := hex.DecodeString(*hash)
		if flags.NArg() != 0 || !update.ValidVersion(*target) || len(*hash) != 64 || hashError != nil || strings.ToLower(*hash) != *hash {
			return fmt.Errorf("用法：" + product.ID + "-update snooze -target <版本> -target-sha256 <SHA-256>")
		}
		return autoupdate.SnoozeNotice(base, *target, *hash, time.Now())
	case "protocol":
		if len(args) != 1 {
			return fmt.Errorf("不支援的網址")
		}
		command, commandArgs, err := noticeProtocolCommand(args[0])
		if err != nil {
			notifyOutcome(nil, err)
			return err
		}
		if command == "download-now" {
			return downloadNowCommand(commandArgs)
		}
		return autoCommand(command, commandArgs)
	case "notify-action":
		// 由有按鈕的通知啟動：等使用者回應，按下「立即安裝」就執行 finish 並回報結果；手動更新的「立即下載」（#340）
		// 執行 download-now，下載好後再送「立即安裝」的通知。
		flags := flag.NewFlagSet(action, flag.ContinueOnError)
		n := autoupdate.Notice{}
		flags.StringVar(&n.Title, "title", "", "")
		flags.StringVar(&n.Body, "body", "", "")
		flags.StringVar(&n.Action, "action", "finish", "")
		flags.StringVar(&n.TargetVersion, "target", "", "")
		flags.StringVar(&n.TargetSHA256, "target-sha256", "", "")
		if err := flags.Parse(args); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		chosen, err := notifyWithAction(ctx, n)
		if err == nil && chosen == "later" {
			return autoupdate.SnoozeNotice(base, n.TargetVersion, n.TargetSHA256, time.Now())
		}
		if err == nil && chosen == "download" && n.Action == "download" {
			return downloadNowCommand([]string{"-notify", "-target", n.TargetVersion, "-target-sha256", n.TargetSHA256})
		}
		if err != nil || chosen != "finish" {
			return err
		}
		finishArgs := []string{"-notify"}
		if n.TargetVersion != "" || n.TargetSHA256 != "" {
			finishArgs = append(finishArgs, "-target", n.TargetVersion, "-target-sha256", n.TargetSHA256)
		}
		return autoCommand("finish", finishArgs)
	case "schedule":
		flags := flag.NewFlagSet(action, flag.ContinueOnError)
		feed := flags.String("feed", "", "改用其他已簽章索引（測試用）；default 回到正式索引")
		report := flags.Bool("notify", false, "repair：無法自動修復時以通知告知使用者")
		var test autoupdate.TestTiming
		if update.E2EBuild {
			flags.Func("test-check", "E2E：查詢週期", durationFlag(&test.CheckEvery))
			flags.Func("test-idle", "E2E：切換前需要的閒置時間", durationFlag(&test.IdleNeeded))
			flags.Func("test-remind", "E2E：已準備未生效多久後提醒", durationFlag(&test.RemindAfter))
		}
		if len(args) == 0 {
			return fmt.Errorf("用法：" + product.ID + "-update schedule install|remove|repair|status|open-settings [-feed URL|default] [-notify]")
		}
		sub := args[0]
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return fmt.Errorf("不接受額外位置參數")
		}
		if test != (autoupdate.TestTiming{}) {
			if err := editState(base, func(s *autoupdate.State) { s.Test = &test }); err != nil {
				return err
			}
		}
		switch sub {
		case "configure":
			// E2E feed selection must not register, restart, or trigger the OS
			// job. Installation still creates its own production schedule.
			if !update.E2EBuild || *feed == "" {
				return fmt.Errorf("configure 僅供 E2E 指定 -feed；不變更 OS 排程")
			}
			return setFeed(base, *feed)
		case "install":
			if *feed != "" {
				if err := setFeed(base, *feed); err != nil {
					return err
				}
			}
			if err := installSchedule(base); err != nil {
				return err
			}
			return setScheduleRemoved(base, false)
		case "remove":
			if err := removeSchedule(); err != nil {
				return err
			}
			return setScheduleRemoved(base, true)
		case "repair":
			// 由 0c-ui 定期以版本目錄內的 0c-update 執行（穩定副本可能已被防毒軟體移除）。
			ensureEngineTask(base)
			ensureEngineService(base)
			settleInstalledShell(base) // 舊版更新器按「立即安裝」留下的待生效：新版 0c-ui 開起來 2 分鐘就清掉（#253）
			repairFixedDLL(base)
			refreshStableMCP(base) // 外殼更新由舊的穩定更新器執行，它不認得 0c-mcp；由新版在這裡補上（Windows）
			listInputMethod(base)  // 同上，舊的更新器不會把靈犀注音加入輸入法清單（Windows，#191）
			// 同上，排程用的啟動器 0c-updatew（Windows，#289）
			refreshStableLauncher(base)
			// 排程定義不是這一版的、而且本人改得了（這一版起提權建立的排程開放給本人）時換新；相同不寫（Windows）
			refreshTaskDefinitions(base)
			return repairUpdater(base, *report, platformRepair)
		case "status":
			fmt.Println(scheduleStatus())
			return nil
		case "adopt":
			// 內部使用（macOS，#205）：status 發現 launchd 啟動不了排程時，在脫離的行程裡重新註冊。
			adoptSchedule(true)
			return nil
		case "open-settings":
			// macOS：使用者在系統設定關閉背景執行後，開啟登入項目頁讓他重新允許。
			return openScheduleSettings()
		}
		return fmt.Errorf("未知的 schedule 動作：%s", sub)
	}
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "以 JSON 回報更新結果")
	feed := flags.String("feed", "", "本次改用的已簽章索引；預設為 schedule install -feed 設定的或正式索引")
	now := flags.Bool("now", false, "立即查詢，不等下一次到期")
	login := flags.Bool("login", false, "登入時、桌面啟動前執行（只做本機工作，不查詢或下載）")
	report := flags.Bool("notify", false, "完成後以通知回報結果（從選單或通知按鈕啟動時）")
	target := flags.String("target", "", "只完成此通知／選單指定的版本")
	targetHash := flags.String("target-sha256", "", "通知／選單指定的資產 SHA-256")
	originUser := flags.String("origin-user", "", "UAC 交接的原使用者（內部使用）")
	originBase := flags.String("origin-base", "", "UAC 交接的原安裝目錄（內部使用）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("不接受額外位置參數")
	}
	// 這個 CLI 一個行程只執行一個命令。-json 時整個命令的 stdout 只留結果的那一份 JSON（設定程式「立即安裝」以
	// serde_json 解析整份 stdout）：安裝程式、登入時補做輸入法清單等印給人看的訊息一律改到 stderr（#195）。
	// 錯誤由 autoCommand 的 defer 以 failJSON 寫到 os.Stdout，這裡的 defer 先執行，屆時已換回原本的 stdout。
	output := os.Stdout
	if *asJSON {
		os.Stdout = os.Stderr
		defer func() { os.Stdout = output }()
	}
	if err := validateElevationOrigin(action, *originUser, *originBase); err != nil {
		return err
	}
	if *target != "" || *targetHash != "" {
		_, hashError := hex.DecodeString(*targetHash)
		if action != "finish" || !update.ValidVersion(*target) || len(*targetHash) != 64 || hashError != nil || strings.ToLower(*targetHash) != *targetHash {
			return fmt.Errorf("通知更新目標無效")
		}
	}
	// 註冊不變的外殼更新（#294）不必 UAC：已下載的套件指紋與已安裝的相同時，以一般權限直接在這個程序完成。
	// 待安裝的外殼有交接命令（#292）時也不提權自己：協調器以一般權限執行，新版判斷要不要系統管理員，要時提權的是新版。
	if action == "finish" && !elevatedOK() && pendingShell(base) && !pendingShellKeepsRegistration(base) && !pendingHandsOver(base) {
		args := []string{"finish"}
		if *feed != "" {
			args = append(args, "-feed", *feed)
		}
		if *target != "" {
			args = append(args, "-target", *target, "-target-sha256", *targetHash)
		}
		err := relaunchElevated(args)
		if *report {
			s, loadErr := autoupdate.Load(base)
			if err == nil && loadErr != nil {
				err = loadErr
			}
			notifyOutcome(s, err)
		}
		if err == nil && *asJSON {
			installed, _ := installedVersion()
			s, loadErr := autoupdate.Load(base)
			if loadErr != nil {
				return loadErr
			}
			return emitJSON(output, checkResult{Schema: contractSchema, OK: true, Update: autoupdate.ViewOf(s, installed)})
		}
		return err
	}
	// #284（Windows）：解除安裝之後留下的排程不再查詢、下載與通知，移除自己後結束。
	if action == "auto" && !*login && !*asJSON && !*report && retireOrphanSchedule() {
		return nil
	}
	if *feed == "" {
		*feed = DefaultFeed
		if s, err := autoupdate.Load(base); err == nil && s.Feed != "" {
			*feed = s.Feed
		}
	}
	p := &system{base: base, feed: *feed, consent: action == "finish", atLogin: *login}
	if *login && !p.ReloadsShell() {
		if err := installStagedShell(p); err != nil {
			fmt.Fprintln(os.Stderr, product.ID+"-update: 登入時安裝排定的更新失敗：", err)
		}
	}
	// macOS 的 launchd 在登入時以 auto 喚起（不帶 -login）；新安裝的輸入法要重新登入後才登記得到，所以每次都補試。
	// macOS 看安裝時留下的記號（inputSourcePending），不看 ProfileAtLogin（#195）；記號留著時每個登入工作階段補試一次，
	// 失敗的重試只會一直跳系統詢問，連續幾個工作階段都失敗就停止（addInputMethod）。不補做時只有背景排程的 auto
	// 查詢使用者是不是已經自己加入（一個工作階段一次）；設定程式「立即安裝」、選單、通知按鈕不必等這個查詢。
	if *login || retriesInputMethodEveryRun {
		if s, err := autoupdate.Load(base); err == nil && (s.ProfileAtLogin || inputSourcePending(base)) {
			if err := retryLoginInputMethod(action == "auto" && !*asJSON && !*report); err != nil {
				fmt.Fprintln(os.Stderr, product.ID+"-update: 加入輸入法清單失敗：", err)
			} else if s.ProfileAtLogin { // macOS 只有記號時不必改狀態檔；改了也不印狀態，免得混進 -json 的結果
				_, _ = autoupdate.EditState(base, func(s *autoupdate.State) error { s.ProfileAtLogin = false; return nil })
			}
		}
	}
	// #93 卡住時換上的外殼：重新登入後把 Fcitx5 存掉的靈犀注音補回輸入法清單（一次）。
	restoreStuckInputMethod(base, *login)
	// #204 KDE Plasma Wayland：補寫上次沒寫回的 kwinrc 虛擬鍵盤（登入時也做，KWin 啟動時就讀得到）；背景排程另外把
	// 舊版更新器自己啟動的 Fcitx5 在閒置時交還 KWin（一次性修復，條件不成立時不動）。
	finishKWinIM(base)
	if action == "auto" && !*login && !*asJSON && !*report {
		repairKWinFcitx(base)
	}
	// 登入單元排在 graphical-session-pre.target 之前，桌面要等它結束才會啟動；
	// 這裡只做上面的本機工作。查詢索引、下載（可達數百 MB、背景限速）與外殼重載／
	// 中斷回復都交給 0c-update.timer，否則使用者登入後會停在黑畫面直到完成或逾時。
	// #120：0.2.0 起引擎常駐，引擎沒在跑就叫起來。以暫時性 service 啟動只要幾十毫秒、不等它載入，
	// 登入單元也做，引擎在登入當下就起來，不必等 timer 第一次喚起（OnStartupSec=5min）。
	ensureEngineService(base)
	// Windows：背景完整更新由舊的穩定更新器安裝，它不會請舊版的 0c-ui 結束；新版的穩定副本每次喚起時補上。
	handOverUI(uiWaitAuto)
	if action == "auto" && !*login && !*asJSON && !*report {
		// #351 macOS：安裝後舊的輸入法程式交接完，檢查一次靈犀注音的輸入來源仍可選取，不行就重新登記。背景更新由舊版的
		// 更新器安裝，這一步要等新版的穩定副本下一次喚起才做，所以放在每次背景喚起。每次安裝只做一輪，查詢失敗時補查一次。
		checkInputSourceAfterHandover(base)
	}
	if *login {
		return nil
	}
	co := &autoupdate.Coordinator{Base: base, Platform: p, Force: *now, Consent: action == "finish", ConsentVersion: *target, ConsentSHA256: *targetHash}
	if s, err := autoupdate.Load(base); err == nil && s.Test != nil && update.E2EBuild {
		co.CheckEvery, co.IdleNeeded, co.RemindAfter = time.Duration(s.Test.CheckEvery), time.Duration(s.Test.IdleNeeded), time.Duration(s.Test.RemindAfter)
		co.CheckJitter = time.Second
	}
	p.shellIdle = co.IdleNeeded
	if p.shellIdle == 0 {
		p.shellIdle = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, err := co.Run(ctx)
	if err == nil && installCancelled != nil {
		err = installCancelled // 使用者在新版的 UAC 按了「否」：待辦保留，照實回報（結束碼 75，見 launcher_exit.go）
	}
	refreshPathUpdater(base)
	if action == "auto" && !*asJSON && !*report {
		// #179：安裝後啟動的背景清理沒做完（關機、被結束）時由排程補做；這次裝了新版就在這裡一起清，不另外啟動。
		// 只在背景排程做，選單、設定程式等著結果的呼叫不做。
		pruneInstalls(base)
		pruneFrom = ""
		// #293：上次沒通過自我測試（例如當時連不上索引）而沒換上的穩定副本，冷卻時間過了再試一次。
		retryPendingUpdater(base)
		// #295：索引給這台電腦「只換更新器」的資產時，在這裡換（不影響協調器的待辦）。
		applyUpdaterOffer(base)
	}
	if *report {
		notifyOutcome(s, err)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		installed, _ := p.Installed()
		return emitJSON(output, checkResult{Schema: contractSchema, OK: true, Update: autoupdate.ViewOf(s, installed)})
	}
	printState(s)
	if action == "finish" && s.Target == nil {
		// 只完成已下載的更新；修復安裝不靠它（#93 的安裝器曾誤導使用者來執行它）。
		fmt.Println("目前沒有已下載、待完成的更新。")
	}
	return nil
}

// retriesInputMethodEveryRun：每次 auto／finish 都補做登入時的輸入法清單（macOS，見 autoCommand 裡的說明）；測試在 Linux 上打開它走同一條路。
var retriesInputMethodEveryRun = runtime.GOOS == "darwin"

// retryLoginInputMethod 是 autoCommand 補做輸入法清單的入口（retryInputMethod）；測試替換用，確認只有背景排程會查詢。
var retryLoginInputMethod = retryInputMethod

// notifyOutcome 回報使用者親自要求（選單、通知按鈕）的結果；背景排程不發這類通知。
func notifyOutcome(s *autoupdate.State, err error) {
	var installed string
	if s != nil {
		installed, _ = (&system{base: basePath()}).Installed()
	}
	_ = notify(autoupdate.Notice{Title: product.Name, Body: outcomeBody(s, err, installed, time.Now())})
}

func outcomeBody(s *autoupdate.State, err error, installed string, now time.Time) string {
	switch {
	case err != nil:
		return "更新沒有完成：" + err.Error()
	case s.Target == nil && s.CheckFailures > 0:
		return "目前無法連線更新伺服器，稍後會自動再試。"
	case s.Stage == autoupdate.StageActive || s.Stage == autoupdate.StageIdle:
		if s.StaleEngine != "" {
			return installed + " " + s.StaleEngine + "。"
		}
		if shellWithoutRelogin && justInstalledShell(s, installed, now) {
			return "已更新至 " + installed + "，不必登出。之後開啟的應用程式直接使用新版；已經開著的要重新開啟才會換成新版。"
		}
		return "已是最新版本 " + installed + "。"
	case shellWithoutRelogin && s.Stage == autoupdate.StagePending && s.Target != nil && s.Target.Kind == "shell" && s.Blocked != nil:
		return s.Target.Version + " " + s.Blocked.Detail + "。"
	case s.Blocked != nil && s.Blocked.Reason == "needs_relogin":
		return s.Target.Version + " " + s.Blocked.Detail + "。"
	case s.Blocked != nil && s.Blocked.Reason == "needs_download" && s.Target != nil:
		// 手動更新（#340）在選單按「檢查更新」查到新版：不下載，說明怎麼下載。
		return "有新版本 " + s.Target.Version + "，從輸入法選單或設定程式的「更新」頁按「立即下載」。"
	case s.Blocked != nil && s.Blocked.Reason == "needs_consent" && s.Target != nil && s.Stage == autoupdate.StagePrepared:
		return s.Target.Version + " 已下載，按「立即安裝」完成更新。"
	case s.Blocked != nil && s.Blocked.Reason == "engine_busy":
		if s.Mode == autoupdate.ModeAuto {
			return "請先完成組字，閒置時會再嘗試更新至 " + s.Target.Version + "。"
		}
		return "請先完成組字，再按「完成更新」以更新至 " + s.Target.Version + "。"
	case s.Blocked != nil:
		return "更新暫時無法完成：" + s.Blocked.Detail
	}
	return "更新進行中（" + s.Stage + "）。"
}

// justInstalledShell：這個版本是剛才這一次完整安裝完成的（不是核心更新，也不是之後才按的「檢查更新」）。
func justInstalledShell(s *autoupdate.State, installed string, now time.Time) bool {
	for i := len(s.History) - 1; i >= 0; i-- {
		e := s.History[i]
		if e.Version == installed && e.Kind == "installed" {
			return now.Sub(e.At) < 10*time.Minute
		}
	}
	return false
}

// shellWithoutRelogin：這個平台的外殼裝好不等重新登入（Windows，#253；協調器看 ShellActiveWithoutRelogin）。測試可替換。
var shellWithoutRelogin = runtime.GOOS == "windows"

// settleWait 是 settleInstalledShell 等協調器的上限：0.2.7 按「立即安裝」時，提權的舊更新器還在收尾。登入工作只有 2 分鐘。
const settleWait = 45 * time.Second

// settleInstalledShell（登入工作、每日修復）：這一版已裝好、狀態還沒收尾時核對一次，不必等 15 分鐘後的排程。
// 舊的穩定更新器裝完會把狀態寫成 pending／needs_relogin；它還拿著協調器的鎖時等它寫完。其他情況都是一次讀檔就結束。
func settleInstalledShell(base string) {
	if !shellWithoutRelogin {
		return
	}
	s, err := autoupdate.Load(base)
	if err != nil || s.Target == nil || s.Target.Kind != "shell" {
		return
	}
	if v, err := installedVersion(); err != nil || v != s.Target.Version {
		return
	}
	co := &autoupdate.Coordinator{Base: base, Platform: &system{base: base}}
	ctx, cancel := context.WithTimeout(context.Background(), settleWait)
	defer cancel()
	for {
		_, err := co.ConfirmShell(ctx)
		if !errors.Is(err, autoupdate.ErrUpdateInProgress) {
			if err != nil {
				fmt.Fprintln(os.Stderr, product.ID+"-update: 更新狀態未核對：", err)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// pendingHandsOver：待安裝的外殼版本有交接命令（install-staged，#292）。
func pendingHandsOver(base string) bool {
	s, err := autoupdate.Load(base)
	return err == nil && s.Target != nil && handsOver(s.Target.Version)
}

// pendingShell 回報待完成的是否為還沒裝好的外殼更新（Windows 需要系統管理員；核心更新不需要）。已裝好的只差新引擎接手，
// 不用再要一次系統管理員權限。
func pendingShell(base string) bool {
	s, err := autoupdate.Load(base)
	return err == nil && s.Target != nil && s.Target.Kind == "shell" && s.Stage != autoupdate.StagePending
}

func durationFlag(d *autoupdate.Duration) func(string) error {
	return func(v string) error {
		x, err := time.ParseDuration(v)
		if err != nil || x <= 0 {
			return fmt.Errorf("無效的時間：%s", v)
		}
		*d = autoupdate.Duration(x)
		return nil
	}
}

// scheduleEvery 是排程喚起間隔：15 分鐘；E2E 建置設定了測試週期時縮短為 1 分鐘（L3 以正式參數執行）。
func scheduleEvery(base string) time.Duration {
	if update.E2EBuild {
		if s, err := autoupdate.Load(base); err == nil && s.Test != nil {
			return time.Minute
		}
	}
	return 15 * time.Minute
}

func setFeed(base, feed string) error {
	if feed == "default" {
		feed = ""
	} else if !strings.HasPrefix(feed, "https://") {
		return fmt.Errorf("更新索引必須是 HTTPS 網址")
	}
	return editState(base, func(s *autoupdate.State) {
		if s.Feed != feed {
			// 不同的索引有各自的序號；前一個索引的失敗與退避不延後新索引的查詢。
			s.Feed, s.FeedSerial = feed, 0
			s.NextCheck, s.CheckFailures, s.LastError = time.Time{}, 0, ""
			s.LastCheck = time.Time{}
		}
	})
}

// directAfterInstall 是 after-install 指令要做的事（測試換掉：go test 不動這台機器的 systemd 排程）。
var directAfterInstall = afterInstall

// afterInstall：完整安裝成功後建立（或更新）自動更新排程；失敗只提示，不影響安裝結果。
func afterInstall() {
	defer restartRetiredUI() // Windows：排程與穩定副本都處理完才帶起新版 0c-ui；排程建不起來時也要帶（#243）
	if os.Getenv("ZC_NO_SCHEDULE") != "" {
		return
	}
	// 0.2.3 以前的 worker 會讓 onnxruntime 留下未送出的遙測事件；新版不再讀寫，安裝後刪掉，免得別的程式送出（docs/46）。
	if home, err := os.UserHomeDir(); err == nil {
		if err := bundle.RemoveTelemetryQueue(home); err != nil {
			fmt.Fprintln(os.Stderr, product.ID+"-update: 舊的推論元件遙測暫存未刪除：", err)
		}
	}
	// Windows：第一次安裝（或從還沒有這一步的版本更新）時把靈犀注音加入這個帳號的輸入法清單（#191）。
	listInputMethod(basePath())
	if err := installSchedule(basePath()); err != nil {
		fmt.Fprintln(os.Stderr, product.ID+"-update: 自動更新排程未建立：", err)
		return
	}
	_ = setScheduleRemoved(basePath(), false)
	engineAfterInstall(basePath())
	// 排程之後做，ZC_NO_SCHEDULE 的測試環境不會碰到真實的應用程式選單。完整安裝時補回使用者移除過的入口（#284）。
	restoreSettingsEntry()
}

// forgetInstalledTarget：使用者自己完整安裝後，背景更新準備的同版或舊版待辦已沒有意義，
// 立刻清掉，選單才不會繼續顯示「立即安裝」同一版。失敗只提示，下一次查詢也會清掉。
func forgetInstalledTarget(installed string) {
	if _, err := autoupdate.ForgetInstalled(basePath(), installed); err != nil {
		fmt.Fprintln(os.Stderr, product.ID+"-update: 更新待辦未清除：", err)
	}
}

// setScheduleRemoved 記錄使用者是否自己關閉排程；關閉時 schedule repair 不會重建。重新建立時一併清除修復紀錄。
func setScheduleRemoved(base string, removed bool) error {
	_, err := autoupdate.EditState(base, func(s *autoupdate.State) error {
		s.ScheduleRemoved = removed
		if !removed {
			s.UpdaterBroken, s.UpdaterRepairs = "", nil
		}
		return nil
	})
	return err
}

func editState(base string, change func(*autoupdate.State)) error {
	s, err := autoupdate.EditState(base, func(s *autoupdate.State) error { change(s); return nil })
	if err != nil {
		return err
	}
	printState(s)
	return nil
}

// modeLine 是狀態輸出的第一列（#244）：顯示名稱與選單相同，方括號是 0c-update mode 接受的值。
func modeLine(mode string) string {
	label := map[string]string{autoupdate.ModeAuto: "自動更新（建議）", autoupdate.ModeAsk: "下載後詢問", autoupdate.ModeManual: "手動更新"}[mode]
	if label == "" {
		return "更新方式：" + mode
	}
	return "更新方式：" + label + " [" + mode + "]"
}

func printState(s *autoupdate.State) {
	fmt.Print(modeLine(s.Mode))
	if time.Now().Before(s.PausedUntil) {
		fmt.Printf("（暫停至 %s）", s.PausedUntil.Local().Format("2006-01-02 15:04"))
	}
	fmt.Printf("\n階段：%s\n", s.Stage)
	if s.Target != nil {
		fmt.Printf("目標版本：%s（%s）\n", s.Target.Version, s.Target.Kind)
	}
	if s.Snooze != nil && time.Now().Before(s.Snooze.Until) {
		fmt.Printf("更新提醒稍後至：%s\n", s.Snooze.Until.Local().Format("2006-01-02 15:04"))
	}
	if s.Blocked != nil {
		fmt.Printf("待處理：%s（自 %s）%s\n", s.Blocked.Reason, s.Blocked.Since.Local().Format("2006-01-02 15:04"), s.Blocked.Detail)
		switch s.Blocked.Reason {
		case "needs_consent":
			fmt.Println("執行 " + product.ID + "-update finish 完成安裝。")
		case "needs_download":
			fmt.Println("執行 " + product.ID + "-update download-now 下載，下載好後再執行 " + product.ID + "-update finish 安裝。")
		case "needs_relogin":
			if !shellWithoutRelogin {
				fmt.Println("登出再登入後生效。")
			}
		}
	}
	if !s.LastSuccess.IsZero() {
		fmt.Printf("上次成功查詢：%s\n", s.LastSuccess.Local().Format("2006-01-02 15:04"))
	}
	if s.LastError != "" {
		fmt.Printf("上次查詢失敗：%s\n", s.LastError)
	}
}

// statusJSON 是輸入法選單讀取的狀態：版本、模式、階段、待辦與設定。不含個人資料。
func statusJSON(installed string, diagnostics bool) error {
	out := statusMap(basePath(), installed, dialEngine)
	// 平台診斷要開 ps、lsof 等子程序：只在匯出狀態摘要時收集，輸入法選單每 15 秒的輪詢不帶。
	if diagnostics {
		if d := shellDiagnostics(); d != nil {
			out["shell"] = d
		}
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func statusMap(base, installed string, dial autoupdate.Dialer) map[string]any {
	out := map[string]any{"schema": contractSchema, "product": thisProduct, "installed": installed, "engine": autoupdate.PointerVersion(base)}
	out["runtime"] = modelStatus(dial)
	// #181：怎麼更新（self／package-manager），以及這台電腦上找得到的安裝（Linux；外殼用的那一份 active）。
	managed := packageManaged()
	out["updates"] = updatesMode()
	if list := installList(); len(list) > 0 {
		out["installs"] = list
	}
	if managed {
		// 系統套件的引擎不跟官網安裝的核心更新指標（外殼以 -data 指定系統字典）；更新狀態也是官網安裝的。
		out["engine"] = ""
	}
	if s, err := autoupdate.Load(base); err == nil && !managed {
		hideLegacyRelogin(s)
		appendUpdateStateStatus(out, s, time.Now())
		if p := updaterProblem(base, s, platformRepair); p != "" {
			out["updater"] = p
		}
		current := installed
		if pointer := autoupdate.PointerVersion(base); pointer != "" {
			current = pointer // 核心更新後實際運作的版本以引擎指標為準
		}
		view := autoupdate.ViewOf(s, current)
		view.Operation = autoupdate.ReadOperation(base, s.Target)
		out["update"] = view
	}
	// 設定檔的狀態另外回報：損毀或來自較新版本時，介面要能說明，而不是什麼都不顯示。
	r, err := settings.Read(settings.Path(filepath.Join(base, "user.json")))
	out["settings_state"] = r.State
	if r.ReadOnly {
		out["settings_read_only"] = true
	}
	f := featuresOf()
	f.EngineService = true // 0.2.0 起一律常駐（#120）
	f.EngineServiceState, f.EngineServiceUnit = engineServiceState()
	out["features"] = f
	if err == nil {
		st := r.Settings
		fuzzyModes := map[string]string{}
		for _, p := range fuzzy.Pairs() {
			fuzzyModes[p.ID()] = st.FuzzyConfig().Mode(p).String()
		}
		values := map[string]any{"selection": st.Selection, "punctuation": st.Punctuation, "document_context": st.DocumentContext, "mixed_input": st.MixedInput, "english_autocomplete": st.EnglishAutocomplete, "left_shift": st.LeftShift, "shift_tap_ms": st.ShiftTapMillis(), "esc_clear": st.EscClear, "space_selects": st.SpaceSelects, "advance_after_select": st.AdvanceAfterSelect, "chinese_completion": st.ChineseCompletion, "auto_candidates": st.AutoCandidates, "right_accepts_rewrite": st.RightAcceptsRewrite, "output_simplified": st.OutputSimplified, "simplified_hotkey": st.SimplifiedHotkey, "ctrl_punctuation": st.CtrlPunctuation, "shift_symbol_halfwidth": st.ShiftSymbolHalfwidth, "all_symbols_halfwidth": st.AllSymbolsHalfwidth, "cjk_latin_space": st.CJKLatinSpace, "cjk_digit_space": st.CJKDigitSpace, "zhuyin_error_hint": st.ZhuyinErrorHint, "personal_learning": st.PersonalLearning, "caps_lock_english": st.CapsLockEnglish, "caps_lock_off_on_zhuyin": st.CapsLockOffOnZhuyin, "mode_switch_hint": st.ModeSwitchHint, "candidate_size": st.CandidateSize, "candidate_rows": st.CandidateRows, "toneless": st.Toneless, "keyboard_layout": st.KeyboardLayout, "fuzzy": fuzzyModes}
		if product.Zigen { // 只對注音有作用的不帶
			for _, key := range []string{"selection", "punctuation", "mixed_input", "auto_candidates", "right_accepts_rewrite", "caps_lock_off_on_zhuyin", "toneless", "keyboard_layout", "fuzzy", "left_shift", "candidate_rows"} {
				delete(values, key)
			}
			values["dayi_address"] = st.DayiAddress
			values["double_backspace_ms"] = st.DoubleBackspaceMS
			values["guess_auto_commit"] = st.GuessAutoCommit
		} else {
			values["halfwidth_backslash"] = st.HalfwidthBackslash
			values["halfwidth_underscore"] = st.HalfwidthUnderscore
			values["halfwidth_double_quote"] = st.HalfwidthDoubleQuote
		}
		out["settings"] = values
	}
	return out
}

// Shared by the real status endpoint and the cross-language menu regression.
// The asset hash is essential: the presenter cannot create a bounded action
// without it, even when version/action are present.
func appendUpdateStateStatus(out map[string]any, s *autoupdate.State, now time.Time) {
	out["mode"], out["stage"] = s.Mode, s.Stage
	out["last_error"] = s.LastError
	if now.Before(s.PausedUntil) {
		out["paused_until"] = s.PausedUntil
	}
	if s.Target != nil {
		out["target"] = map[string]string{"version": s.Target.Version, "kind": s.Target.Kind, "sha256": s.Target.SHA256}
		if s.Snooze != nil && s.Target.Version == s.Snooze.Version && s.Target.SHA256 == s.Snooze.SHA256 && now.Before(s.Snooze.Until) {
			out["notice_snoozed_until"] = s.Snooze.Until
		}
	}
	if s.Blocked != nil {
		out["blocked"] = s.Blocked
		out["action"] = actionFor(s)
	}
	if !s.LastSuccess.IsZero() {
		out["last_success"] = s.LastSuccess
	}
}

// hideLegacyRelogin：舊版更新器寫的 needs_relogin 在 Windows 已經不是真的（#253），協調器下一次核對就會換掉。在那之前
// 選單與設定程式（可能還是舊版 DLL，直接顯示這段說明）不要再叫人登出。只改讀出來的這一份，狀態檔照舊由協調器收尾。
func hideLegacyRelogin(s *autoupdate.State) {
	if shellWithoutRelogin && s.Blocked != nil && s.Blocked.Reason == "needs_relogin" {
		b := *s.Blocked
		b.Reason, b.Detail = "waiting_idle", autoupdate.ShellEngineIdleDetail
		s.Blocked = &b
	}
}

// actionFor 回傳選單上「立即完成」要執行的動作；沒有可由使用者完成的待辦時為空字串。
func actionFor(s *autoupdate.State) string {
	switch {
	case s.Target == nil:
		return ""
	case (reloadableShell() || shellWithoutRelogin) && s.Target.Kind == "shell" && s.Stage == autoupdate.StagePending:
		return "finish"
	case s.Blocked == nil:
		return ""
	case s.Blocked.Reason == "needs_consent", s.Stage == autoupdate.StagePrepared, s.Blocked.Reason == "engine_busy":
		return "finish"
	case s.Blocked.Reason == "needs_download" && s.Stage == autoupdate.StageFound:
		return "download" // 手動更新查到新版（#340）：選單第一列「立即下載」，執行 0c-update download-now -notify
	}
	return ""
}
