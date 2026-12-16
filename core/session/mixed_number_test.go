package session

import (
	"testing"
)

func TestNumberLike(t *testing.T) {
	for raw, want := range map[string]bool{
		"20": true, "3.5": true, "1,000": true, "10:30": true, "5/8": true, "2-3": true, "2.": true, "1,": true,
		"2;": false, "1;": false, "5/": false, "2-": false, "": false, ";": false, ".5": false, "2..3": false, "1;2": false,
	} {
		if got := numberLike(raw); got != want {
			t.Errorf("numberLike(%q) = %v，要 %v", raw, got, want)
		}
	}
}
