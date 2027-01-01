//go:build nativecheck && !nativegolden && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// 自備資料包的詞條和權重會改變期望值，仍與 Go 引擎即時比對。
func (p *ipcProbe) packExpected(flags int) ipcExpected {
	p.Helper()
	pack, err := datapack.Open(p.data)
	if err != nil {
		p.Fatal(err)
	}
	m := personal.NewModel(pack.Lex, pack.LM)
	m.Now = func() int64 { return 1700000000 }
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(p.user), "vocab.json")); err == nil {
		set, err := vocab.Load(bytes.NewReader(raw))
		if err != nil {
			p.Fatal(err)
		}
		m.Vocab = set
		m.Gen++
	} else if !os.IsNotExist(err) {
		p.Fatal(err)
	}
	if raw, err := os.ReadFile(p.user); err == nil {
		store, err := personal.LoadStore(bytes.NewReader(raw))
		if err != nil {
			p.Fatal(err)
		}
		m.Store = store
	} else if !os.IsNotExist(err) {
		p.Fatal(err)
	}
	m.AdvanceTime(m.Now())
	s, info := p.packSession(m, pack, flags)
	ref := &packReference{model: m, session: s}
	srv := ipc.Server{Engine: ref, Info: info, ResetPersonal: ref.reset}

	path := ipcName(p.root, "go")
	ln, err := ipcListen(path)
	if err != nil {
		p.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	p.Cleanup(func() {
		ln.Close()
		if err := <-done; err != nil {
			p.Error(err)
		}
	})
	conn := p.dial(path)
	opened := false
	return ipcExpected{
		reply: func(env ipc.Envelope) json.RawMessage {
			p.Helper()
			if env.Op == ipc.OpOpen {
				if opened {
					p.Fatal("自備資料包對照僅使用單一輸入框")
				}
				opened = true
			}
			return frame(p.T, conn, env)
		},
		user: func() string {
			ref.mu.Lock()
			defer ref.mu.Unlock()
			m.PruneIfDue()
			var b bytes.Buffer
			if err := m.Store.Save(&b); err != nil {
				p.Fatal(err)
			}
			return b.String()
		},
		vocab: func() string {
			var b bytes.Buffer
			ref.mu.Lock()
			defer ref.mu.Unlock()
			v := m.Vocab
			if v == nil {
				v = vocab.New()
			}
			if err := v.Save(&b); err != nil {
				p.Fatal(err)
			}
			return b.String()
		},
	}
}

// 開啟時回報的設定和候選快照使用同一個 session。
func (p *ipcProbe) packSession(m *personal.Model, pack *datapack.Pack, flags int) (*session.Session, map[string]string) {
	p.Helper()
	s := session.New(m)
	s.English = pack.English
	if pack.DocumentContextWeight != nil {
		s.Opt.DocumentContextWeight = *pack.DocumentContextWeight
	}
	s.EnglishAutocomplete, s.MixedInput = flags&4 != 0, flags&8 != 0
	s.CapsLockEnglish, s.ZhuyinErrorHint, s.Preview02 = true, true, true
	s.NoLearning = flags&1024 != 0
	s.Toneless, s.NineSegment = flags&16 != 0, flags&32 != 0
	s.MixedWithToneless, s.Abbreviation = flags&4096 != 0, flags&4096 != 0
	keyboard := []layout.Layout{layout.Standard, layout.ETen, layout.Hsu, layout.Pinyin, layout.Xiaohe}[(flags>>6)&7]
	s.SetLayout(keyboard)
	if preset, _ := ipcStyle(flags); preset.Rules.Version != 0 {
		b := preset.Behavior
		s.InputStyle = preset.Rules
		s.CapsLockEnglish = b.CapsLockEnglish
		s.CandidateBeforeCursor = b.CandidateCursor == "before"
		if b.CandidateLayout == "horizontal" {
			s.CandidateColumns = 10
		}
		s.EscKeepComposition, s.SpaceInsertsSpace, s.AdvanceAfterSelect = !b.EscClear, !b.SpaceSelects, b.AdvanceAfterSelect
		s.EmojiShortcut, s.CtrlPunct = b.EmojiShortcut, b.CtrlPunctuation
		s.AllSymbolsHalfwidth, s.ShiftSymbolHalfwidth = flags&65536 != 0, flags&131072 != 0
	}
	if flags&262144 != 0 {
		s.SelectionKeys, s.CandidateColumns = "asdfghjkl;", 5
		s.EmojiEqualsFirst, s.CJKLatinSpace, s.CJKDigitSpace, s.DocumentContextOff = false, true, true, true
		s.ZhuyinErrorHint = false
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(dataRead(p.T, p.data, "manifest.json")))
	english := pack.EnglishPack
	if english == "" {
		english = "prototype"
	}
	cursor, columns, keys := "after", "vertical", s.SelectionKeys
	if s.CandidateBeforeCursor {
		cursor = "before"
	}
	if s.CandidateColumns >= 9 {
		columns = "horizontal"
	} else if s.CandidateColumns > 1 {
		columns = "grid"
	}
	if keys == "" {
		keys = "1234567890"
	}
	mode := proto.ModeZhuyin
	if flags&2 != 0 {
		mode = proto.ModeEnglish
		s.Handle(proto.Request{Type: proto.Mode, On: true})
	}
	mixed := s.MixedInput && (!s.Toneless || s.MixedWithToneless)
	info := map[string]string{
		"data_sha256": digest, "english_pack": english, "english_words": fmt.Sprint(s.English.Len()),
		"document_context_weight": fmt.Sprintf("%g", s.Opt.DocumentContextWeight), "document_context": fmt.Sprint(!s.DocumentContextOff),
		"keyboard_layout": keyboard.Name(), "ctrl_punctuation": fmt.Sprint(s.CtrlPunct), "ctrl_punctuation_keys": proto.CtrlPunctKeys,
		"shift_symbol_halfwidth": fmt.Sprint(s.ShiftSymbolHalfwidth), "all_symbols_halfwidth": fmt.Sprint(s.AllSymbolsHalfwidth), "symbol_menu_key": "both",
		"cjk_latin_space": fmt.Sprint(s.CJKLatinSpace), "cjk_digit_space": fmt.Sprint(s.CJKDigitSpace),
		"caps_lock_request": fmt.Sprint(s.CapsLockEnglish), "mixed_input": fmt.Sprint(s.MixedInput), "english_autocomplete": fmt.Sprint(s.EnglishAutocomplete),
		"toneless": fmt.Sprint(s.Toneless), "zhuyin_error_hint": fmt.Sprint(s.ZhuyinErrorHint), "personal_learning": fmt.Sprint(!s.NoLearning),
		"esc_clear": fmt.Sprint(!s.EscKeepComposition), "space_selects": fmt.Sprint(!s.SpaceInsertsSpace), "advance_after_select": fmt.Sprint(s.AdvanceAfterSelect),
		"auto_candidates": fmt.Sprint(s.AutoCandidates), "chinese_completion": "true", "right_accepts_rewrite": "false",
		"candidate_cursor": cursor, "candidate_layout": columns, "selection_keys": keys,
		"emoji_shortcut": s.EmojiShortcut, "emoji_equals_first": fmt.Sprint(s.EmojiEqualsFirst),
		"idle_keys": packIdleKeys(s, keyboard, mixed), "idle_keys_full_width": session.FullWidthIdleKeys(keyboard, s.MixedInput && !s.Toneless, s.EmojiShortcut), "tone_mark_keys": fmt.Sprint(session.ToneMarkKeys(mixed, keyboard == layout.Standard || keyboard == layout.ETen)),
		"input_style_shift_space": s.InputStyle.ShiftSpace, "input_style_shift_letter": s.InputStyle.ShiftLetter, "input_style_caps_letter": s.InputStyle.CapsLetter,
		"protocol": "0", "initial_mode": mode, "output_simplified": "false", "output_simplified_live": "true", "personal_lock": "held", "personal_store": "loaded", "vocab_state": "loaded", "vocab_keys": "true",
	}

	return s, info
}

func packIdleKeys(s *session.Session, keyboard layout.Layout, mixed bool) string {
	keys := session.IdleKeys(keyboard, mixed, s.EmojiShortcut)
	var drop string
	if s.InputStyle.Punctuation == "microsoft" {
		// 風格的半形原字元交還應用程式；設定「Shift＋符號打半形」開著時也一樣（#272）。
		drop = "\\'\"<>?"
	}
	if s.ShiftSymbolHalfwidth || s.AllSymbolsHalfwidth {
		// Shift＋符號打半形（#258）與所有符號鍵打半形（#282）：沒在組字時這些鍵交還應用程式，TestKeyDown 不能吃。
		// 所有符號鍵打半形拿掉排列裡全部的標點鍵，涵蓋前者（< > " 打鍵帽字元，不由核心送出 , . ;）。
		if s.AllSymbolsHalfwidth {
			drop += session.AllSymbolsHalfwidthKeys(keyboard)
		} else {
			drop += session.HalfwidthShiftKeys(keyboard)
		}
	}
	if drop != "" {
		keys = strings.Map(func(r rune) rune {
			if strings.ContainsRune(drop, r) {
				return -1
			}
			return r
		}, keys)
	}
	if s.InputStyle.ShiftLetter == "commit" || s.InputStyle.ShiftLetter == "lower" {
		keys += "ABCDEFGHIJKLMNOPQRSTUVWXYZ" // 送出組字或改打小寫（#210）：沒在組字時也要吃，不能交給應用程式打大寫
	}
	return keys // 聲調選填時混打停用（#150）
}

// 自備詞庫的 IPC 案例各自只有一個輸入框。保留真實的 Go 訊框和交接流程，
// 直接以該詞庫的 session 計算候選。多輸入框與全域開關由固定的 C 回歸涵蓋。
type packReference struct {
	mu      sync.Mutex // drain 會在另一個 goroutine 查詢組字狀態
	model   *personal.Model
	session *session.Session
	open    bool
	support map[rune]map[zhuyin.Syllable]float64
}

func (r *packReference) OpenSession() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open = true
	return 1
}

func (r *packReference) CloseSession(uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open = false
}

func (r *packReference) Sessions() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.open {
		return 0, 0
	}
	if r.session.Composing() {
		return 1, 1
	}
	return 1, 0
}

func (r *packReference) Do(id uint64, req proto.Request) (proto.Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.open || id != 1 {
		return proto.Snapshot{}, fmt.Errorf("找不到輸入框 %d", id)
	}
	if req.Type == proto.OutputSimplified {
		return proto.Snapshot{}, fmt.Errorf("繁簡切換請使用固定 IPC 對照")
	}
	return r.session.Handle(req), nil
}

func (r *packReference) reset() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.model.ResetStore()
	if r.open {
		r.session.ForgetLearning()
	}
	return nil
}
