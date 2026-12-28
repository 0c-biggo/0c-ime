package main

import (
	"errors"
	"flag"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/tables"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 使用者匯入的碼表（#463，只有靈犀字根）；規格見 docs/zigen-tables.md。

// 測試替換用。
var (
	tablesHTTPClient = func() *http.Client { return update.Client() }
	installedTableFn = func() installedTable { return findInstalledTable(runtime.GOOS, os.Getenv) }
	applyTablesFn    = func(base string) applyView {
		v := applySettings(base, dialEngine, func(string) {})
		ensureEngineService(base)
		return v
	}
)

// installedTable 是這台電腦上已安裝的行易輸入法附的碼表。
type installedTable struct {
	Supported bool   `json:"supported"`
	Path      string `json:"path,omitempty"`
}

// tablesDoc 是碼表命令共用的成功輸出。
type tablesDoc struct {
	Schema       int             `json:"schema"`
	OK           bool            `json:"ok"`
	Tables       []tables.Status `json:"tables"`
	Installed    installedTable  `json:"installed"`
	Apply        *applyView      `json:"apply,omitempty"`
	InputMethods []inputMethod   `json:"input_methods,omitempty"`
	Note         *string         `json:"note,omitempty"`
	AddError     string          `json:"add_error,omitempty"`
}

func tableKinds() []string {
	var kinds []string
	for _, m := range product.InputMethods {
		if m.Table {
			kinds = append(kinds, m.Kind)
		}
	}
	return kinds
}

func tablesUsage() error {
	kinds := strings.Join(tableKinds(), "|")
	msg := "用法：" + product.ID + "-update tables [import " + kinds + " --file <路徑>|--url <https 網址>|--installed（只有 " + tables.KindLingmi + "）]、tables delete " + kinds
	if dayiDownloadEnabled() {
		msg += "|dayi、tables download dayi"
	}
	return usageError(msg)
}

// tablesCommand 是 0c-zigen-update tables [import|delete|download …]，輸出一律是 JSON。
func tablesCommand(args []string, w io.Writer) error {
	base := basePath()
	doc := tablesDoc{Schema: contractSchema, OK: true}
	optionalDayi := dayiDownloadEnabled()
	if optionalDayi && len(args) == 2 && args[0] == "download" && args[1] == "dayi" {
		if err := downloadDayi(&doc, base); err != nil {
			return failJSON(w, err)
		}
	} else if len(args) > 0 {
		deleteDayi := optionalDayi && len(args) == 2 && args[0] == "delete" && args[1] == "dayi"
		if len(args) < 2 || (!deleteDayi && !slices.Contains(tableKinds(), args[1])) {
			return failJSON(w, tablesUsage())
		}
		var err error
		switch kind := args[1]; {
		case args[0] == "import":
			err = importTable(&doc, base, kind, args[2:])
		case args[0] == "delete" && len(args) == 2:
			err = deleteTable(&doc, base, kind)
		default:
			err = tablesUsage()
		}
		if err != nil {
			return failJSON(w, err)
		}
	}
	for _, kind := range tableKinds() {
		doc.Tables = append(doc.Tables, tables.Read(base, kind))
	}
	if optionalDayi {
		doc.Tables = append(doc.Tables, dayiStatus(base))
	}
	doc.Installed = installedTableFn()
	return emitJSON(w, doc)
}

func importTable(doc *tablesDoc, base, kind string, args []string) error {
	flags := flag.NewFlagSet("tables", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("file", "", "")
	address := flags.String("url", "", "")
	installed := flags.Bool("installed", false, "")
	if err := flags.Parse(args); err != nil || flags.NFlag() != 1 || flags.NArg() != 0 || *installed && kind != tables.KindLingmi {
		return tablesUsage()
	}
	var data []byte
	var source, name string
	var err error
	switch {
	case *file != "":
		source, name = tables.SourceFile, filepath.Base(*file)
		data, err = tables.ReadSource(*file)
	case *address != "":
		source = tables.SourceURL
		data, name, err = tables.Fetch(tablesHTTPClient(), update.UserAgent, *address)
	case *installed:
		found := installedTableFn()
		if found.Path == "" {
			return errors.New("這台電腦上找不到已安裝的嘸蝦米碼表，請改選檔案匯入。")
		}
		source, name = tables.SourceInstalled, installedTableName
		data, err = tables.ReadSource(found.Path)
	default:
		return tablesUsage()
	}
	if err != nil {
		return err
	}
	t, err := tables.Parse(kind, data)
	if err != nil {
		return err
	}
	b, err := t.Encode(kind, source, name, time.Now())
	if err != nil {
		return err
	}
	first := tables.Read(base, kind).State != tables.StateReady
	if err := tables.Save(base, kind, b); err != nil {
		return err
	}
	// 引擎只在第一次開這個種類時讀碼表：交接後讀到的才是新的。
	apply := applyTablesFn(base)
	doc.Apply = &apply
	if first {
		addTableInputMethod(doc, kind)
	}
	return nil
}

// addTableInputMethod 把剛有碼表的輸入法加進系統的清單。碼表已經匯入，加不進去只說明原因。
func addTableInputMethod(doc *tablesDoc, kind string) {
	note, err := addInputMethodFn(kind)
	list, listErr := listInputMethods()
	if err == nil {
		err = listErr
		doc.Note = &note
	}
	if err != nil {
		doc.AddError = err.Error()
	}
	doc.InputMethods = list
}

// deleteTable 先移出清單再刪：反過來的話，移不掉時清單上會留著一種打不出字的輸入法。要使用者自己移出清單時（macOS）
// 照樣刪掉，還差的一步寫在 note。
func deleteTable(doc *tablesDoc, base, kind string) error {
	note, err := removeInputMethodFn(kind)
	if err != nil {
		return err
	}
	if note != "" {
		doc.Note = &note
	}
	_, statErr := os.Lstat(tables.Path(base, kind))
	if err := tables.Delete(base, kind); err != nil {
		return err
	}
	if !os.IsNotExist(statErr) { // 引擎記憶體裡還有一份
		apply := applyTablesFn(base)
		doc.Apply = &apply
	}
	return nil
}

const installedTableName = "liu-uni.tab"

// findInstalledTable 找行易輸入法安裝時放的碼表；Windows 與 macOS 版會裝這個檔案。
func findInstalledTable(goos string, getenv func(string) string) installedTable {
	switch goos {
	case "windows":
		for _, dir := range [][2]string{{"ProgramFiles", `\BoshiamyTIP\`}, {"ProgramFiles(x86)", `\BoshiamyTIP\`}, {"WINDIR", `\SysWOW64\`}, {"WINDIR", `\System32\`}} {
			root := getenv(dir[0])
			if root == "" {
				continue
			}
			path := root + dir[1] + installedTableName
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return installedTable{Supported: true, Path: path}
			}
		}
		return installedTable{Supported: true}
	case "darwin":
		dirs := []string{"/Library/Input Methods"}
		if home := getenv("HOME"); home != "" {
			dirs = append(dirs, filepath.Join(home, "Library/Input Methods"))
		}
		return installedTable{Supported: true, Path: findMacTable(dirs)}
	}
	return installedTable{}
}

const (
	macTableDepth = 12    // 已知的位置在 App 底下第 7 層
	macTableFiles = 20000 // 每個 App 最多看幾個項目
)

// findMacTable 在各個 Input Methods 目錄的 Boshiamy*.app 裡找碼表。X1 放在 Contents/Resources/Modules/IMBoshiamy.bundle/
// Contents/Resources，這個位置可能隨版本改，所以找檔名。WalkDir 不跟著符號連結走，不會離開 App。
func findMacTable(dirs []string) string {
	for _, dir := range dirs {
		apps, _ := os.ReadDir(dir)
		for _, app := range apps {
			if match, _ := filepath.Match("Boshiamy*.app", app.Name()); !match || !app.IsDir() {
				continue
			}
			root, found, seen := filepath.Join(dir, app.Name()), "", 0
			filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if seen++; seen > macTableFiles {
					return filepath.SkipAll
				}
				if err != nil { // 讀不了的子目錄略過，其他地方照找
					return nil
				}
				if d.Type().IsRegular() && d.Name() == installedTableName {
					found = path
					return filepath.SkipAll
				}
				if rel, _ := filepath.Rel(root, path); d.IsDir() && strings.Count(rel, string(filepath.Separator)) >= macTableDepth-1 {
					return filepath.SkipDir
				}
				return nil
			})
			if found != "" {
				return found
			}
		}
	}
	return ""
}
