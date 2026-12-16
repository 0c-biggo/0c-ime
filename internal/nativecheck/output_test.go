//go:build nativecheck && !nativegolden

package nativecheck

import (
	"github.com/0c-biggo/0c-ime/core/session"
)

const (
	spaceLatin = 1 << 28
	spaceDigit = 1 << 29
)

func (r *replay) spacing(flags int) *session.Session {
	s := r.palette(flags | hideEquals)
	s.CJKLatinSpace = flags&spaceLatin != 0
	s.CJKDigitSpace = flags&spaceDigit != 0
	return s
}
