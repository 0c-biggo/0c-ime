package compile

import (
	"github.com/0c-biggo/0c-ime/core/lm"
	"os"
	"path/filepath"
	"testing"
)

func TestNumberContext(t *testing.T) {
	p := filepath.Join(t.TempDir(), "numbers.tsv")
	write := func(s string) {
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	uni := map[string]float64{"字": 0.1}
	bi := map[[2]string]float64{}
	write("3\t字\t2\t4\nC\t字\t1\t4\n行\t字\t3\t5\n-\t無\t1\t3\n")
	if err := addNumberContext(p, uni, bi); err != nil {
		t.Fatal(err)
	}
	m, err := lm.BuildCompact(uni, bi)
	if err != nil {
		t.Fatal(err)
	}
	if len(bi) != 3 || m.Bi("<#C>", "字") < 0.24 || m.Bi("<#3>", "字") < 0.48 || m.Bi("<#行>", "字") < 0.57 {
		t.Fatal(bi)
	}
	if len(m.UniQuantileByLen()) != 2 {
		t.Fatal("數字搭配條件不能改變自訂詞門檻")
	}
	for _, s := range []string{"5\t字\t1\t2", "3\t字\t2\t1", "街\t字\t1\t4\n街\t字\t1\t4", "街\t字\t1\t4\n街\t行\t1\t5"} {
		write(s)
		if err := addNumberContext(p, uni, map[[2]string]float64{}); err == nil {
			t.Errorf("未拒絕 %q", s)
		}
	}
}
