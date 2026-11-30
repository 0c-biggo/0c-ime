package session

import (
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 「游標前的英數後也加空格」（CJKLeftSpace）：跟游標前已經在文件裡的字之間也補空格：先送出 archlinux（中英混打按 Enter、英文模式直接打），接著打的中文
// 送出時前面補一個半形空格（「archlinux 很好」），不必自己先按空白。補哪些跟著「自動加空格」：游標前是英文字母時
// 跟著 CJKLatinSpace，是半形數字或盤古式的半形符號（% # @ & + = / * ~ ) ] } 等，見 spacedSymbol）時跟著 CJKDigitSpace。
// 只在這次送出的第一個字是漢字時補；私人欄位不補。
//
// 核心只記一個字元（leftRune），而且只記自己看得到、確定在游標前面的：
//   - 這次請求送出的文字的最後一個字；
//   - 沒有組字時交還應用程式、會打出一個字元的按鍵（Linux、macOS 英文模式的按鍵經過核心）。
//
// 看不到游標去了哪裡就清掉，寧可不補也不多補：其他交還的按鍵（Enter、方向鍵、Backspace……）、外殼結束組字
// （commit：失焦、換輸入法）與放棄組字（cancel：Fcitx5 的 reset，點滑鼠、換欄位）、切到英文模式（Windows 英文模式
// 的按鍵不經過核心）、私人欄位。外殼讀到游標前一個字不是數字（digit_before=false）時，記著的數字也清掉。
// 只在記憶體，不寫檔、不進快照。

// spacedSymbol：游標前是這些半形符號時，後面接的漢字前補空格（盤古之白的做法）。左括號、引號與句讀
// （( [ { < ' " ` , . ; : ! ?）不在內：「(中文」「a.中文」照舊。
func spacedSymbol(r rune) bool {
	return r < utf8.RuneSelf && strings.ContainsRune("#$%&*+-/=@^|~\\)]}>", r)
}

// leftSpace 回傳 commit 前面要不要補空格之後的文字；呼叫端已排除私人欄位與兩個開關都關的情況。
func (s *Session) leftSpace(commit string) string {
	first, _ := utf8.DecodeRuneInString(commit)
	if !isHan(first) {
		return commit
	}
	r := s.leftRune
	if s.CJKLatinSpace && isASCIILetter(r) || s.CJKDigitSpace && (isASCIIDigit(r) || spacedSymbol(r)) {
		return " " + commit
	}
	return commit
}

// noteLeftRune 在請求處理完、決定好送出的文字之後更新 leftRune；passed 是這個按鍵交還了應用程式。
func (s *Session) noteLeftRune(r proto.Request, commit string, passed, private bool) {
	if commit != "" {
		s.leftRune, _ = utf8.DecodeLastRuneInString(commit)
	}
	switch {
	case private || r.Private:
		s.leftRune = 0
	case passed:
		s.leftRune = 0
		if c, ok := proto.KeypadChar(r.Key); ok {
			s.leftRune = c
		} else if c, n := utf8.DecodeRuneInString(r.Key); n == len(r.Key) && c != utf8.RuneError {
			s.leftRune = c
		}
	case r.Type == proto.Commit || r.Type == proto.Cancel:
		s.leftRune = 0
	case (r.Type == proto.Toggle || r.Type == proto.Mode || r.Type == proto.CapsLock) && s.english:
		s.leftRune = 0
	}
}
