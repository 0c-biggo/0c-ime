package corpus

import (
	"bytes"
	"strings"
	"testing"
)

func TestNumberCounts(t *testing.T) {
	c := make(NumberCounts)
	c.Add("路216巷、共 3 項、第 20 項、路3巷、12345人。A4紙，3.15元，2,000筆")
	other := make(NumberCounts)
	other.Add("街 21 巷、路 10 號")
	c.Merge(other)
	if c['路']['巷'] != 2 || c['-']['路'] != 3 || c['-']['第'] != 1 || c['1']['項'] != 1 || c['2']['巷'] != 1 || c['3']['巷'] != 1 || c['4']['人'] != 1 {
		t.Fatal(c)
	}
	if c['1']['紙'] != 0 || c['2']['元'] != 0 || c['3']['筆'] != 0 {
		t.Fatal(c)
	}
	var out bytes.Buffer
	if err := c.Write(&out, 2); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "\n-\t路\t3\t6\n路\t巷\t2\t3\n") {
		t.Fatal(out.String())
	}
}

func TestNumberSingleEnding(t *testing.T) {
	c := make(NumberCounts)
	c.Add("3比2、3 比 2、3筆資料、3 筆 資料、3 筆、10枚。216巷27弄、12345人")
	if c['1']['比'] != 2 || c['A']['比'] != 0 || c['1']['筆'] != 3 || c['A']['筆'] != 1 ||
		c['B']['枚'] != 1 || c['C']['巷'] != 0 || c['B']['弄'] != 1 || c['D']['人'] != 1 {
		t.Fatal(c)
	}
}
