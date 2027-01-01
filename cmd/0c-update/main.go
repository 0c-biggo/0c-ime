//go:debug default=go1.26

// 0c-update checks, downloads, verifies and installs complete release bundles.
package main

import (
	"context"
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
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
	"github.com/0c-biggo/0c-ime/internal/update"
)

func installedVersion() (string, error) {
	if packageManaged() { // 系統套件（#181）：版本記在 distribution.json，沒有收據
		return distributionVersion(), nil
	}
	b, err := os.ReadFile(receiptPath())
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var r struct {
		Version string `json:"version"`
		Active  *bool  `json:"active"`
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Active != nil && !*r.Active {
		return "", nil
	}
	if r.Version == "legacy" {
		return "", nil
	}
	if !update.ValidVersion(r.Version) {
		return "", fmt.Errorf("invalid installed version")
	}
	return r.Version, nil
}

// printSettings 以文字顯示目前的設定與模型狀態。機器可讀的版本是 settings -json。
func printSettings() error {
	path := settings.Path(filepath.Join(basePath(), "user.json"))
	r, err := settings.Read(path)
	if err != nil {
		return err
	}
	listSettings(os.Stdout, r, path)
	printModelStatus(os.Stdout, modelStatus(dialEngine))
	return nil
}

// listSettings 寫出每一項設定的值與簡短說明；path 是下次修改儲存的位置。
func listSettings(w io.Writer, r settings.Report, path string) {
	if product.Zigen {
		listItems(w, r, path)
		return
	}
	s := r.Settings
	fmt.Fprintf(w, "設定檔：%s\nselection=%s（neural：神經選字；statistical：只用統計引擎）\npunctuation=%s（提交時補標點，Beta）\ndocument-context=%s（依自己剛提交的文字選字）\n",
		r.Path, s.Selection, onOff(s.Punctuation), onOff(s.DocumentContext))
	if r.Path != path {
		fmt.Fprintf(w, "下次修改儲存至：%s\n", path)
	}
	fmt.Fprintf(w, "english-autocomplete=%s（英文自動補字；Tab 接受、Esc 關閉）\n", onOff(s.EnglishAutocomplete))
	fmt.Fprintf(w, "toggle-key=%s（中英切換鍵：right 右 Shift；both 左右 Shift；left 左 Shift；none 不用 Shift）\n", s.ToggleKey)
	fmt.Fprintf(w, "shift-tap-ms=%d（單按 Shift 的時限，毫秒：200、300、400、500 或 600；按下到放開在這個時間內才算單按切換中英）\n", s.ShiftTapMillis())
	locked := ""
	if s.StartMode == settings.StartEnglish && !s.StartsEnglish() {
		locked = "；目前不用 Shift 切換，固定從注音開始" // #184
	}
	fmt.Fprintf(w, "start-mode=%s（開始時的中英模式：zhuyin 注音；english 英文%s）\n", s.StartMode, locked)
	fmt.Fprintf(w, "mode-memory=%s（切換視窗後的中英模式：native 照平台原本的做法；shared 全部共用同一個模式）\n", s.ModeMemory)
	fmt.Fprintf(w, "esc-clear=%s（按 Esc 清除整段組字；off 只清未打完的注音）\n", onOff(s.EscClear))
	fmt.Fprintf(w, "space-selects=%s（注音打完按空白選字；off 空白輸入空格、↓ 選字）\n", onOff(s.SpaceSelects))
	fmt.Fprintf(w, "mixed-input=%s（中英混打，試用；off 使用手動中英切換）\n", onOff(s.MixedInput))
	fmt.Fprintf(w, "candidate-cursor=%s（修改游標前方／後方字詞）\n", s.CandidateCursor)
	fmt.Fprintf(w, "advance-after-select=%s（選字後游標移到下一個字）\n", onOff(s.AdvanceAfterSelect))
	fmt.Fprintf(w, "chinese-completion=%s（顯示中文補全提示）\n", onOff(s.ChineseCompletion))
	fmt.Fprintf(w, "auto-candidates=%s（組字時自動顯示候選，Shift＋數字選字）\n", onOff(s.AutoCandidates))
	fmt.Fprintf(w, "right-accepts-rewrite=%s（游標在組字最後時 → 也接受會改已打文字的建議，同 Tab；off 只有 Tab 能接受）\n", onOff(s.RightAcceptsRewrite))
	fmt.Fprintf(w, "candidate-layout=%s（選字排列）\nemoji-shortcut=%s（表情自選快捷鍵）\n", s.CandidateLayout, s.EmojiShortcut)
	fmt.Fprintf(w, "emoji-equals-first=%s（將 = 放在 Emoji 第一項）\n", onOff(s.EmojiEqualsFirst))
	fmt.Fprintf(w, "output-simplified=%s（輸出簡體字：組字和候選仍是繁體，送出時轉成簡體）\n", onOff(s.OutputSimplified))
	fmt.Fprintf(w, "simplified-hotkey=%s（按 %s 切換輸出簡體字；關閉時這個鍵交給應用程式）\n", onOff(s.SimplifiedHotkey), settings.SimplifiedHotkeyLabel(runtime.GOOS))
	fmt.Fprintf(w, "selection-keys=%s（選字鍵：1234567890、1234qweras、asdfghjkl;、qwerasdfzx 或 asdfzxcvbn；換成字母時數字仍照位置選字）\n", s.SelectionKeys)
	fmt.Fprintf(w, "ctrl-punctuation=%s（注音模式按 Ctrl＋, . ' ; 與 Ctrl＋Shift＋/ 1 ; 9 0 打全形標點；關閉時交給應用程式）\n", onOff(s.CtrlPunctuation))
	symbolWidth, _ := s.Value("shift-symbol-halfwidth")
	fmt.Fprintf(w, "shift-symbol-halfwidth=%s（標點寬度：off 全形標點；on Shift＋符號打半形，例如 Shift＋, 打 ,、Shift＋9 打 (，[ ] 照舊打「」；all 所有符號鍵打按鍵上的字，例如 Shift＋- 打 _、[ 打 [，這時 Ctrl＋標點固定開、標準注音的聲調選填暫停。全形改按 Ctrl＋符號或 ↓）\n", symbolWidth)
	fmt.Fprintf(w, "halfwidth-backslash=%s（反斜線鍵輸出 \\）\n", onOff(s.HalfwidthBackslash))
	fmt.Fprintf(w, "halfwidth-underscore=%s（Shift＋- 輸出 _）\n", onOff(s.HalfwidthUnderscore))
	fmt.Fprintf(w, "halfwidth-double-quote=%s（Shift＋' 輸出 \"）\n", onOff(s.HalfwidthDoubleQuote))
	if product.Zigen {
		dayiKeys, _ := s.Value("dayi-keys")
		fmt.Fprintf(w, "dayi-keys=%s（大易沒在打字時的 ' [ ] - \\ `：punctuation 打 ，。？、；：；address 打 號路街鄉鎮巷）\n", dayiKeys)
		erase, _ := s.Value("double-backspace")
		fmt.Fprintf(w, "double-backspace=%s（打字根時連按兩次 Backspace 清掉整個碼：off 關閉；100、130、150、170 或 200 是兩次之間最多隔幾毫秒；速成不適用）\n", erase)
		guess, _ := s.Value("guess-auto-commit")
		fmt.Fprintf(w, "guess-auto-commit=%s（打錯字根、列出猜測後，打下一個字就送出反白的字；on 時碼打滿沒有字就直接列出猜測；速成不適用）\n", guess)
	}
	cjkSpace, _ := s.Value("cjk-latin-space")
	fmt.Fprintf(w, "cjk-latin-space=%s（自動加空格：off 不補；on 送出時在中文字和英文字母相連處補半形空格，例如「用Python寫」送出「用 Python 寫」，數字旁不補；all 數字旁也補，例如「第2版」送出「第 2 版」、「有50%%的人」送出「有 50%% 的人」。已有空格與標點旁不補，也不跟前面已送出的字補；數字要在組字裡打才補得到；「我的片語」照原樣送出）\n", cjkSpace)
	fmt.Fprintf(w, "zhuyin-error-hint=%s（打錯注音時提示：按了聲調但讀音沒有字時不收聲調、注音留著修改並提示；緊接著再按同一個聲調照舊留下注音；中英混打與不打聲調時不作用）\n", onOff(s.ZhuyinErrorHint))
	fmt.Fprintf(w, "personal-learning=%s（記住我選的字詞：關閉時照常選字、神經選字與已學到的照常使用，只是不再記下新的選擇、英文單字和最近用過的符號；我的詞彙不受影響）\n", onOff(s.PersonalLearning))
	if settings.CapsLockEnglishSetting(runtime.GOOS) {
		fmt.Fprintf(w, "caps-lock-english=%s（Caps Lock 開著時直接打英文：字母大寫、數字與符號半形，關掉回到注音；關閉時注音模式不理 Caps Lock）\n", onOff(s.CapsLockEnglish))
	}
	if !product.Zigen {
		fmt.Fprintf(w, "caps-lock-off-on-zhuyin=%s（切回注音時關閉 Caps Lock）\n", onOff(s.CapsLockOffOnZhuyin))
	}
	if settings.ModeSwitchHintSetting(runtime.GOOS) {
		fmt.Fprintf(w, "mode-switch-hint=%s（切換中英時在游標旁提示：單按 Shift 或開關 Caps Lock 時在游標旁短暫顯示「中」或「英」）\n", onOff(s.ModeSwitchHint))
	}
	if settings.CandidateSizeSetting(runtime.GOOS) {
		fmt.Fprintf(w, "candidate-size=%s（候選字大小：standard 標準 18 點；large 大 24 點；extra-large 特大 32 點。選字鍵、附註、頁碼與提示一起放大）\n", s.CandidateSize)
		if !product.Zigen {
			fmt.Fprintf(w, "candidate-rows=%s（多排的排數：2、4 或 6；選字排列是多排時才作用，四排以上時選字鍵標在反白所在的兩排）\n", s.CandidateRows)
		}
	}
	fmt.Fprintf(w, "toneless=%s（不打聲調也能選字：沒打聲調的字依前後文決定，有打的照聲調。標準排列組字中的 ' 切字，倚天 41 鍵的 ' 是 ㄘ，補聲調就能切字。漢語拼音與小鶴雙拼也適用，小鶴雙拼每兩鍵就換成字、音節後可打 1–5 補聲調；開啟時中英混打停用）\n", onOff(s.Toneless))
	fmt.Fprintf(w, "keyboard-layout=%s（鍵盤排列：standard 標準；eten 倚天 41 鍵，符號表按 = 開 Emoji；hsu 許氏，這時不提供中英混打；pinyin 漢語拼音，數字標調、這時不提供中英混打；xiaohe 小鶴雙拼，每兩鍵一個音節、聲調同漢語拼音，這時不提供中英混打）\n", s.KeyboardLayout)
	for _, it := range s.Items() {
		if strings.HasPrefix(it.Key, "style-") {
			fmt.Fprintf(w, "%s=%s（%s）\n", it.Key, it.Value, it.Label)
		}
	}
	fuzzyConfig := s.FuzzyConfig()
	for _, p := range fuzzy.Pairs() {
		fmt.Fprintf(w, "fuzzy-%s=%s（%s 模糊音：off 關閉；select 開候選時合併近音；auto 另在語境明顯支持近音時自動改字，實驗）\n", p.ID(), fuzzyConfig.Mode(p), p.Symbols())
	}
	// #362：每一行只是值的對照；完整的說明在官網，錨點就是鍵名。
	fmt.Fprintf(w, "各項說明：%s（網址後面加 #鍵名，例如 %s）\n", settings.HelpBase, settings.HelpURL("keyboard-layout"))
}

func isJSONFlag(arg string) bool { return arg == "-json" || arg == "--json" }

func settingsCommand(args []string) error {
	switch {
	case len(args) == 0:
		return printSettings()
	case len(args) == 1 && isJSONFlag(args[0]):
		return emitJSON(os.Stdout, buildSettingsDoc(basePath(), dialEngine))
	}
	return fmt.Errorf("settings 只接受 -json；修改請用 set")
}

// setCommand 修改一到多項設定；引擎只在啟動時讀取，加 -apply 請引擎在沒有組字時交接，下一個按鍵起生效。
func setCommand(args []string) error {
	o, err := parseSetArgs(args)
	if err != nil {
		for _, a := range args {
			if isJSONFlag(a) {
				return failJSON(os.Stdout, err)
			}
		}
		return err
	}
	notice := func(body string) {
		if o.notify {
			if err := notify(autoupdate.Notice{Title: product.Settings, Body: body}); err != nil {
				fmt.Fprintln(os.Stderr, "無法顯示設定通知：", err)
			}
		}
	}
	res, err := runSet(basePath(), dialEngine, o, notice)
	for _, p := range o.pairs {
		if err == nil && p[0] == settings.PreviewRetiredKey { // 舊腳本照常能跑，但說明它已不需要（stdout 的格式不變）
			fmt.Fprintln(os.Stderr, product.ID+"-update:", settings.PreviewRetiredNote)
		}
	}
	if err != nil {
		if o.json {
			return failJSON(os.Stdout, err)
		}
		return err
	}
	if o.json {
		return emitJSON(os.Stdout, res)
	}
	printSetText(os.Stdout, res, notice)
	return nil
}

// checkCommand 只查詢已簽章索引，不下載（check -feed 是舊的未簽章流程，另走下面的分支）。
func checkCommand(asJSON bool) error {
	base := basePath()
	feed := DefaultFeed
	if s, err := autoupdate.Load(base); err == nil && s.Feed != "" {
		feed = s.Feed
	}
	return runCheck(base, &system{base: base, feed: feed}, 30*time.Second, asJSON, os.Stdout)
}

func configureFlags(args []string) (apply, showNotice bool, err error) {
	for _, arg := range args {
		switch {
		case arg == "-apply" && !apply:
			apply = true
		case arg == "-notify" && !showNotice:
			showNotice = true
		default:
			return false, false, fmt.Errorf("未知或重複設定參數：%s", arg)
		}
	}
	return
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}
func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage())
	}
	action := args[0]
	if notInProduct(action) {
		return fmt.Errorf("未知命令：%s", action)
	}
	switch action {
	case "selftest":
		// #293：新版更新器換上穩定副本前的自我測試。只讀，不經過下面的帳號轉換與交給其他安裝的步驟。
		return selftestCommand(args[1:])
	case "bundle":
		// Linux 完整套件的安裝工具（#412，取代套件的 install.py）。套件裡的 install.py 與舊的更新器都轉到這裡；
		// 跟 install.py 一樣只處理指定的家目錄，不經過下面的帳號轉換與交給其他安裝的步驟。
		return bundleCommand(args[1:])
	case "install-staged":
		// #292：舊的更新器核對完套件後交給新版安裝（固定契約見 handover.go）。不列在用法裡。
		return installStagedCommand(args[1:])
	}
	// macOS 以 root 執行時（sudo installer、MDM）改以登入的使用者身分重新執行，成功時不會返回（#198）
	if err := dropRoot(args); err != nil {
		return err
	}
	delegateToPersonal(args) // 系統安裝的 0c-update、而官網安裝也在時，交給官網那一份（成功時不會返回）
	if err := refusePackageManaged(action, args[1:]); err != nil {
		return err
	}
	switch action {
	case "status", "check", "auto", "finish":
		// macOS：背景項目的登記留在已安裝的 App（#205）；舊輸入法程式的選單、設定程式與排程都經過這幾個命令。
		adoptSchedule(action != "status")
	}
	switch action {
	case "settings":
		return settingsCommand(args[1:])
	case "profile":
		return profileCommand(args[1:])
	case "set":
		return setCommand(args[1:])
	case "models": // 個人目錄的神經模型（#180）
		return modelsCommand(args[1:])
	case "vocab": // 自訂詞彙（#122）
		return vocabCommand(args[1:])
	case "personal": // 清除學習紀錄（#301）
		return personalCommand(args[1:])
	case "api": // AI 助手的本機 API（#126）
		return apiCommand(args[1:])
	case "input-methods": // 倉頡與速成的加入（#433，只有靈犀字根）
		return inputMethodsCommand(args[1:], os.Stdout)
	case "tables": // 使用者匯入的碼表（#463，只有靈犀字根）
		return tablesCommand(args[1:], os.Stdout)
	case "open-settings":
		return openSettings(args[1:])
	case "download-now":
		return downloadNowCommand(args[1:])
	case "notes": // 更新內容（#410）
		return notesCommand(args[1:])
	case "engine":
		if len(args) != 1 {
			return fmt.Errorf("engine 不接受參數")
		}
		return ensureEngine()
	case "auto", "finish", "mode", "pause", "resume", "snooze", "schedule", "notify-action", "protocol":
		return autoCommand(action, args[1:])
	case "deploy-tsf":
		// 內部用：版本目錄的 TSF DLL 被舊版更新器 regsvr32 時由 DLL 呼叫（#121），不列在用法裡。
		if len(args) != 1 {
			return fmt.Errorf("deploy-tsf 不接受參數")
		}
		return deployTSF()
	case "check-account":
		// 安裝精靈寫入前先確認提權帳號（#199），再核對既有註冊（#413）。
		if len(args) != 1 {
			return fmt.Errorf("check-account 不接受參數")
		}
		if err := refuseOtherAccount(); err != nil {
			return err
		}
		return checkInstallRegistration()
	case "after-install":
		// 內部用：使用者直接執行套件的安裝工具（bundle install，或舊版的 install.py install）時，由它在裝好後呼叫（#276）。那條路不經過 afterInstall，
		// 沒有自動更新排程，應用程式選單也一直沒有「靈犀注音設定」；這裡補做一行安裝裝完後的同一組步驟。不列在用法裡。
		if len(args) != 1 {
			return fmt.Errorf("after-install 不接受參數")
		}
		directAfterInstall()
		return nil
	case "input-source-followup":
		// 內部用：macOS 安裝後由背景排程啟動，使用者晚一點才按「允許」時接著啟用輸入模式（#348），不列在用法裡。
		if len(args) != 1 {
			return fmt.Errorf("input-source-followup 不接受參數")
		}
		return inputSourceFollowUpCommand()
	case "prune":
		// 內部用：安裝、回復、解除安裝成功後在背景清理舊版（#179，Windows），不列在用法裡。
		if len(args) != 1 {
			return fmt.Errorf("prune 不接受參數")
		}
		return pruneCommand()
	}
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	feedURL := flags.String("feed", "", "HTTPS 更新索引 URL")
	channel := flags.String("channel", "public-beta", "public-beta 或 internal-preview")
	archive := flags.String("archive", "", "已下載的 tar.gz 或 zip")
	checksum := flags.String("sha256", "", "來自可信任來源的壓縮包 SHA-256")
	bundle := flags.String("bundle", ".", "已解壓且完整的套件目錄")
	out := flags.String("out", "", "下載保存目錄")
	backup := flags.String("backup", "", "Linux 回復用備份目錄；Windows 依安裝收據回復上一版")
	allowDowngrade := flags.Bool("allow-downgrade", false, "明確允許安裝較舊版本")
	asJSON := flags.Bool("json", false, "status、check：以 JSON 輸出（輸入法選單與設定程式讀取）")
	diagnostics := flags.Bool("diagnostics", false, "status -json：另附平台診斷（macOS 版本、正在執行的輸入法 App；Windows 的註冊位置、最近用過輸入法的程式與判定），供匯出狀態摘要；輸入法選單的輪詢不帶")
	online := flags.Bool("online", false, "install：從已簽章索引下載並安裝（一行安裝）")
	restoreUser := flags.Bool("restore-user", false, "rollback 時一併還原升級前保存的個人詞庫（目前的詞庫另存於新備份）")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("不接受額外位置參數")
	}
	if *restoreUser && action != "rollback" {
		return fmt.Errorf("-restore-user 只用於 rollback")
	}
	if *channel != "public-beta" && *channel != "internal-preview" {
		return fmt.Errorf("未知的更新通道")
	}
	if action == "check" && *feedURL == "" && *archive == "" {
		return checkCommand(*asJSON)
	}
	if action == "apply" || action == "install" {
		// 以另一個帳號提權時不裝（#199）；安裝程式在 check-account 已擋過，這裡涵蓋 install.ps1 與直接執行。
		if err := refuseOtherAccount(); err != nil {
			return err
		}
	}
	// 之前以 root 安裝留下的檔案，這個帳號改不動；先說明修復指令，不要做到一半才 permission denied（#198）
	if action == "install" || action == "apply" || action == "rollback" || action == "uninstall" {
		if err := refuseForeignOwned(args); err != nil {
			return err
		}
	}
	switch action {
	case "status":
		version, err := installedVersion()
		if err != nil {
			return err
		}
		if *asJSON {
			return statusJSON(version, *diagnostics)
		}
		if packageManaged() {
			if version == "" {
				version = "（版本未知）"
			}
			fmt.Printf(product.Name+"（"+product.ID+"）：%s\n平台：%s/%s\n更新：由系統套件管理員更新\n", version, runtime.GOOS, runtime.GOARCH)
			printInstalls(os.Stdout, installList())
			printModelStatus(os.Stdout, modelStatus(dialEngine))
			return nil
		}
		if version == "" {
			version = "尚未有版本收據"
		}
		fmt.Printf(product.Name+"（"+product.ID+"）：%s\n平台：%s/%s\n收據：%s\n", version, runtime.GOOS, runtime.GOARCH, receiptPath())
		if line := installIntegrity(); line != "" {
			fmt.Println(line)
		}
		if line := ownershipLine(); line != "" {
			fmt.Println(line)
		}
		if engine := autoupdate.PointerVersion(basePath()); engine != "" {
			fmt.Printf("引擎（核心更新）：%s\n", engine)
		}
		if s, err := autoupdate.Load(basePath()); err == nil {
			printState(s)
		}
		fmt.Println(scheduleStatus())
		printInstalls(os.Stdout, installList())
		printModelStatus(os.Stdout, modelStatus(dialEngine))
		return nil
	case "rollback":
		return rollback(*backup, *restoreUser)
	case "uninstall":
		if err := uninstall(); err != nil {
			return err
		}
		// 排程沒移除時照樣請引擎結束、清掉穩定副本，最後再回報錯誤（Windows 的排程刪除改為照實回報，#284）。
		scheduleErr := removeSchedule()
		removeResidentEngine()
		// 排程使用的穩定副本。Windows 上多半就是它在執行解除安裝，刪不掉自己：由結束前啟動的背景清理接著移除（prune）。
		_ = os.RemoveAll(filepath.Join(basePath(), "bin"))
		return scheduleErr
	case "install", "verify":
		if *online {
			if action != "install" {
				return fmt.Errorf("-online 只用於 install")
			}
			feed := *feedURL
			if feed == "" {
				feed = DefaultFeed
			}
			return installOnline(feed, *channel)
		}
		root, err := filepath.Abs(*bundle)
		if err != nil {
			return err
		}
		if *archive != "" {
			if action != "verify" {
				return fmt.Errorf("安裝壓縮包請使用 apply -archive 與 -sha256")
			}
			var cleanup func()
			root, cleanup, err = update.StageIn(scratchRoot(), *archive, *checksum, runtime.GOOS, runtime.GOARCH)
			if err != nil {
				return err
			}
			defer cleanup()
		}
		r, err := update.Verify(root, runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return err
		}
		if action == "verify" {
			fmt.Printf("已驗證"+product.Name+" %s（%s，%s/%s）\n", r.Version, r.Channel, r.OS, r.Arch)
			return nil
		}
		if err = canInstall(r, *channel, *allowDowngrade); err != nil {
			return err
		}
		if err = install(root, r); err != nil {
			return err
		}
		afterInstall()
		forgetInstalledTarget(r.Version)
		return nil
	case "check", "download", "apply":
	default:
		return fmt.Errorf("未知命令：%s", action)
	}
	if *feedURL != "" && *archive != "" {
		return fmt.Errorf("-feed 與 -archive 請擇一")
	}
	var feed *update.Feed
	if *feedURL != "" {
		var err error
		feed, err = update.ReadFeed(context.Background(), update.Client(), *feedURL, *channel)
		if err != nil {
			return err
		}
		asset, err := feed.Select(runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return err
		}
		current, err := installedVersion()
		if err != nil {
			return err
		}
		fmt.Printf("更新通道：%s；最新版本：%s；已安裝：%s\n", feed.Channel, feed.Version, current)
		if action == "check" {
			return nil
		}
		directory := *out
		if directory == "" {
			if action == "download" {
				return fmt.Errorf("download 需要 -out 保存目錄")
			}
			directory, err = os.MkdirTemp(scratchRoot(), "0c-download-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(directory)
		}
		*archive, err = update.Download(context.Background(), update.Client(), asset, directory)
		if err != nil {
			return err
		}
		*checksum = asset.SHA256
		if action == "download" {
			fmt.Println(*archive)
			return nil
		}
	} else if action != "apply" || *archive == "" {
		return fmt.Errorf("check/download 需要 -feed；apply 需要 -feed 或 -archive 與 -sha256")
	}
	root, cleanup, err := update.StageIn(scratchRoot(), *archive, *checksum, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	defer cleanup()
	r, err := update.Verify(root, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	if feed != nil && (r.Version != feed.Version || r.Channel != feed.Channel) {
		return fmt.Errorf("套件版本或通道與更新索引不符")
	}
	if err = canInstall(r, *channel, *allowDowngrade); err != nil {
		return err
	}
	if err = install(root, r); err != nil {
		return err
	}
	afterInstall()
	forgetInstalledTarget(r.Version)
	return nil
}
func canInstall(r *update.Release, channel string, allowDowngrade bool) error {
	if r.Channel != channel {
		return fmt.Errorf("套件屬於 %s，請明確指定 -channel %s", r.Channel, r.Channel)
	}
	current, err := installedVersion()
	if err != nil {
		return err
	}
	if current != "" {
		order, err := update.CompareVersion(r.Version, current)
		if err != nil {
			return err
		}
		if order < 0 && !allowDowngrade {
			return fmt.Errorf("拒絕從 %s 降級至 %s；請使用 rollback 或明確指定 -allow-downgrade", current, r.Version)
		}
	}
	return nil
}
func main() {
	// C 引擎的私有連線只服務本機詞庫 API。與引擎使用同一份版本目錄，
	// 不執行安裝流程、帳號轉換或轉交到其他安裝，也不在 stdout 寫入 CLI 訊息。
	if len(os.Args) == 4 && os.Args[1] == "serve-vocab-api" {
		transport := os.ModeSocket
		if runtime.GOOS == "windows" {
			transport = os.ModeNamedPipe
		}
		for _, f := range []*os.File{os.Stdin, os.Stdout} {
			if info, err := f.Stat(); err != nil || info.Mode()&transport == 0 {
				os.Exit(2)
			}
		}
		serveAPI(os.Args[2], os.Args[3], os.Stdin, os.Stdout)
		return
	}
	flush := installerOutput()
	err := run(os.Args[1:])
	if err != nil && !errors.Is(err, errReported) { // JSON 模式已把錯誤輸出到 stdout
		fmt.Fprintln(os.Stderr, product.ID+"-update:", err)
	}
	launchPrune() // 安裝、回復、解除安裝成功過才有；其餘步驟都做完了，最後才啟動（#179）
	flush()
	code := exitCodeFor(os.Args[1:], err)
	if len(os.Args) > 1 && os.Args[1] == "selftest" {
		code = selftestExitCode(err) // 結束碼是固定契約（0／75／1）
	}
	if code != 0 {
		os.Exit(code)
	}
}
