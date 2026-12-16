package proto

import "testing"

func TestKeypadChar(t *testing.T) {
	for k, want := range map[string]rune{"KP1": '1', "KP.": '.', "KP/": '/', "KP=": '='} {
		if c, ok := KeypadChar(k); !ok || c != want {
			t.Fatalf("%s → %q %v", k, c, ok)
		}
	}
	for _, k := range []string{"1", "KP", "KP12", "PageUp", "KP "} {
		if _, ok := KeypadChar(k); ok {
			t.Fatalf("%q 不是數字鍵盤", k)
		}
	}
}
