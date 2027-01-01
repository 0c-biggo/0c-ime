// Package nativeinput 用匿名管道操作一個獨立的 C 輸入框。各呼叫須依序完成。
package nativeinput

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// Options 對應 cmd/0c-server/native/stdio.c，不套用桌面的預設設定。
// Replay 停用系統時鐘與個人資料寫回，保留輸入框內的學習。
type Options struct {
	FuzzyEval                                                 *FuzzyEval `json:",omitempty"`
	Evaluation                                                bool       // 限無個人檔的離線評測，可重建輸入框與模型
	Replay                                                    bool
	Layout, SelectionKeys                                     string
	Kind                                                      string `json:",omitempty"` // quick 速成、cangjie 倉頡、array 行列、dayi 大易，資料包要有同名的 .bin，不能指定個人檔。空字串是注音
	CandidateColumns                                          int
	CandidateBeforeCursor                                     bool
	FuzzySelect, FuzzyAuto                                    uint
	MixedInput, EnglishAutocomplete, Toneless                 bool
	NineSegment, MixedWithToneless, Abbreviation              bool
	DisableEmoji, HideEquals                                  bool
	EscKeepComposition, SpaceInsertsSpace, AdvanceAfterSelect bool
	AutoCandidates, ChineseCompletionOff, RightAcceptsRewrite bool
	CtrlPunct, ShiftSymbolHalfwidth, AllSymbolsHalfwidth      bool
	SymbolMenuKey                                             string `json:",omitempty"` // shift_apostrophe、backtick 或 both（空字串同 both）
	CJKLatinSpace, CJKDigitSpace, ZhuyinErrorHint             bool
	NoLearning, CapsLockEnglish, OutputSimplified             bool
}

func (o *Options) SetFuzzy(config fuzzy.Config) {
	o.FuzzyAuto, o.FuzzySelect = 0, 0
	for _, p := range fuzzy.Pairs() {
		switch config.Mode(p) {
		case fuzzy.Auto:
			o.FuzzyAuto |= 1 << p
		case fuzzy.Select:
			o.FuzzySelect |= 1 << p
		}
	}
}

type Input struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *json.Decoder
	temp   string
	server string
	weight *float64
	stats  NeuralStats
}

func serverPath() (string, error) {
	dir := os.Getenv("ZC_NATIVE_BIN")
	if dir == "" {
		executable, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir = filepath.Dir(executable)
	}
	name := "0c-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Abs(filepath.Join(dir, name))
}

// dataDir 只為開發用 TSV 建立暫存資料包，正式資料包交給 C 直接驗證及載入。
func (c *Input) dataDir(src string) (string, error) {
	if _, err := os.Stat(filepath.Join(src, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
		return src, err
	}
	tmp, err := os.MkdirTemp("", "0c-cli-")
	if err != nil {
		return "", err
	}
	c.temp = tmp
	if err := datapack.CompileTSV(src, tmp); err != nil {
		return "", err
	}
	english := filepath.Join(src, "english")
	if info, err := os.Lstat(english); err == nil {
		if !info.IsDir() {
			return "", errors.New("英文資料包必須是一般目錄")
		}
		if err := os.CopyFS(filepath.Join(tmp, "english"), os.DirFS(english)); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return tmp, nil
}

// Open 優先使用明確指定的執行檔，否則使用 ZC_NATIVE_BIN 或工具同目錄的 0c-server。
func Open(server, data, user string, options Options) (*Input, error) {
	c := new(Input)
	dir, err := c.dataDir(data)
	if err == nil && server == "" {
		server, err = serverPath()
	}
	if err == nil {
		err = c.start(server, dir, user, options)
	}
	if err != nil {
		return nil, errors.Join(err, c.Close())
	}
	return c, nil
}

func (c *Input) start(server, data, user string, options Options) error {
	args := []string{"-stdio", data}
	if user != "" {
		args = append(args, user)
	}
	c.server = server
	if runner := os.Getenv("ZC_NATIVE_EXEC"); runner != "" {
		args = append([]string{server}, args...)
		server = runner
	}
	cmd := exec.Command(server, args...)
	if os.Getenv("ZC_NATIVE_EXEC") == "" {
		c.server = cmd.Path
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("無法啟動 C 輸入框（請先執行 make native-cli 或指定 -server）：%w", err)
	}
	c.cmd, c.in, c.out = cmd, in, json.NewDecoder(out)
	var initial struct {
		Ready     bool
		Weight    *float64
		FuzzyEval bool `json:"fuzzy_eval"`
	}
	if err := c.exchange(options, &initial); err != nil {
		return err
	}
	c.weight = initial.Weight
	if options.FuzzyEval != nil && !initial.FuzzyEval {
		return errors.New("0c-server 未確認模糊音評測設定")
	}
	if !initial.Ready {
		return errors.New("0c-server 未建立輸入框")
	}
	return nil
}

func (c *Input) Close() error {
	var err error
	if c.cmd != nil {
		err = errors.Join(c.in.Close(), c.cmd.Wait())
		c.cmd = nil
	}
	if c.temp != "" {
		err = errors.Join(err, os.RemoveAll(c.temp))
		c.temp = ""
	}
	return err
}

func (c *Input) exchange(req, reply any) error {
	if err := json.NewEncoder(c.in).Encode(req); err != nil {
		return err
	}
	if err := c.out.Decode(reply); err != nil {
		return fmt.Errorf("讀取 C 輸入框回覆：%w", err)
	}
	return nil
}

func (c *Input) Do(req proto.Request) (proto.Snapshot, error) {
	var reply struct{ Snapshot *proto.Snapshot }
	if err := c.exchange(req, &reply); err != nil {
		return proto.Snapshot{}, err
	}
	if reply.Snapshot == nil {
		return proto.Snapshot{}, errors.New("0c-server 沒有回傳快照")
	}
	return *reply.Snapshot, nil
}

func (c *Input) Learned() ([]string, error) {
	var reply struct{ Learned []string }
	if err := c.exchange(map[string]string{"op": "learned"}, &reply); err != nil {
		return nil, err
	}
	slices.Sort(reply.Learned)
	return reply.Learned, nil
}

// AutoChanges 將連續修正的音節合為一處，顯示其中領先最多的判定。
// 換音範圍、實際讀音與分數由 C 解碼當下記錄，查詢不重新解碼。
func (c *Input) AutoChanges() ([]fuzzy.AutoChange, error) {
	var reply struct {
		Stats   NeuralStats
		Changes []struct {
			At                   int
			Word, Typed, Matched string
			Selected             bool
			Gain, Threshold      float64
		}
	}
	if err := c.exchange(map[string]string{"op": "why"}, &reply); err != nil {
		return nil, err
	}
	c.stats = reply.Stats
	var result []fuzzy.AutoChange
	for _, row := range reply.Changes {
		if len(result) == 0 || result[len(result)-1].End != row.At {
			result = append(result, fuzzy.AutoChange{Start: row.At, Required: true})
		}
		item := &result[len(result)-1]
		item.End = row.At + 1
		item.Text += row.Word
		if row.At > item.Start {
			item.Typed += " "
			item.Matched += " "
		}
		item.Typed += row.Typed
		item.Matched += row.Matched
		if (row.Selected || row.Threshold > 0) && (item.Required || row.Gain > item.Gain) {
			item.Required = false
			item.Gain, item.Threshold = row.Gain, row.Threshold
		}
		for _, rule := range fuzzy.Rules(zhuyin.Syllable(row.Typed), zhuyin.Syllable(row.Matched)) {
			item.Rules = append(item.Rules, rule.ID())
			item.Cost += fuzzy.SwapCost
		}
	}
	return result, nil
}
