//go:build nativecheck && !nativegolden

package nativecheck

import (
	"bytes"

	"github.com/0c-biggo/0c-ime/core/vocab"
)

func (r *replay) saveCustom() {
	r.t.Helper()
	var b bytes.Buffer
	v := r.m.Vocab
	if v == nil {
		v = vocab.New()
	}
	if err := v.Save(&b); err != nil {
		r.t.Fatal(err)
	}
	r.add("savecustom\t\t", b.String())
}
