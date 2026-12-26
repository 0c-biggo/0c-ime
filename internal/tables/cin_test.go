package tables

import (
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// sample 是測試自己編的小碼表，不是任何輸入法的碼。
const sample = `%gen_inp
%ename Sample
%cname 測試碼表
%encoding UTF-8
%selkey 0123456789
%keyname begin
a 甲
b 乙
c 丙
, ，
%keyname end
%chardef begin
a 天
ab 地
ab 人
abc 山
c, 水
cc 火車站
%chardef end
`

func lines(t *Table) []string {
	var out []string
	for _, e := range t.entries {
		out = append(out, e.code+" "+e.text)
	}
	return out
}

func parse(t *testing.T, s string) *Table {
	t.Helper()
	table, err := Parse(KindTable, []byte(s))
	if err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	return table
}

func expect(t *testing.T, table *Table, want ...string) {
	t.Helper()
	if got := lines(table); !reflect.DeepEqual(got, want) {
		t.Fatalf("有 %q\n要 %q", got, want)
	}
}

func TestCIN(t *testing.T) {
	table := parse(t, sample)
	expect(t, table, "a 天", "ab 地", "ab 人", "abc 山", "c, 水", "cc 火車站")
	if table.Title != "測試碼表" || table.SelectionKeys != "0123456789" ||
		!reflect.DeepEqual(table.Names, map[string]string{"a": "甲", "b": "乙", "c": "丙", ",": "，"}) {
		t.Fatalf("%+v", table)
	}
}

// 同一份內容換編碼、換行與大小寫，讀出來都一樣。
func TestCINEncodings(t *testing.T) {
	want := parse(t, sample)
	big5, err := traditionalchinese.Big5.NewEncoder().String(sample)
	if err != nil {
		t.Fatal(err)
	}
	utf16le := []byte{0xff, 0xfe}
	utf16be := []byte{0xfe, 0xff}
	for _, u := range utf16.Encode([]rune(sample)) {
		utf16le = binary.LittleEndian.AppendUint16(utf16le, u)
		utf16be = binary.BigEndian.AppendUint16(utf16be, u)
	}
	upper := strings.NewReplacer("\nab ", "\nAB ", "\nabc ", "\naBc ", "\na 甲", "\nA 甲").Replace(sample)
	for name, data := range map[string]string{
		"BOM": "\ufeff" + sample, "CRLF": strings.ReplaceAll(sample, "\n", "\r\n"), "CR": strings.ReplaceAll(sample, "\n", "\r"),
		"UTF-16LE": string(utf16le), "UTF-16BE": string(utf16be), "大寫": upper,
		"Big5": big5, "寫明 Big5": strings.Replace(big5, "UTF-8", "Big5", 1), "沒寫編碼的 Big5": strings.Replace(big5, "%encoding UTF-8\n", "", 1),
		"寫著 Big5 的 UTF-8": strings.Replace(sample, "UTF-8", "big5", 1), "沒有 %chardef end": strings.Replace(sample, "%chardef end\n", "", 1),
	} {
		if got := parse(t, data); !reflect.DeepEqual(got, want) {
			t.Errorf("%s：%+v", name, got)
		}
	}
	// 夾了一個壞字的 UTF-8 檔案只丟那一行。
	expect(t, parse(t, strings.Replace(sample, "人", "\xe4\xba", 1)), "a 天", "ab 地", "abc 山", "c, 水", "cc 火車站")

	// 簡體編碼的碼表當 Big5 也轉得出字，要說清楚，不能收下一份錯字。
	var body strings.Builder
	for i := range 200 {
		body.WriteString("a" + string(rune('a'+i%26)) + " " + string([]rune("的一是在不了有和人这中大为上个国我以要他时来用们生到作地于出就分对成会可主发年动同工也能下过子说产种面而方后多定行学法所民得经")[i%60]) + "\n")
	}
	gbk, err := simplifiedchinese.GBK.NewEncoder().String(chardef(body.String()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Parse(KindTable, []byte(gbk)); err == nil || err.Error() != "這個碼表的文字不是 UTF-8 或 Big5 編碼，請先另存成 UTF-8 再匯入。" {
		t.Fatal(err)
	}
}

// chardef 把 body 包成只有字碼的碼表，另加五項湊足下限。
func chardef(body string) string {
	return "%chardef begin\n" + body + "\n%chardef end\n%chardef begin\nz1 一\nz2 二\nz3 三\nz4 四\nz5 五\n%chardef end\n"
}

// 各種程式寫出來的行。
func TestCINLines(t *testing.T) {
	tail := []string{"z1 一", "z2 二", "z3 三", "z4 四", "z5 五"}
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"tab 與多個空格", "a\t天\nab    地", []string{"a 天", "ab 地"}},
		{"行尾空白", "a 天  \t", []string{"a 天"}},
		{"字頻欄", "a\t天\t123\nab 地\t5", []string{"a 天", "ab 地"}},
		{"片語裡的 #", "a 天 # 地\nab #", []string{"a 天 # 地", "ab #"}},
		{"片語裡的空格", "a New York\nab 天#地", []string{"a New York", "ab 天#地"}},
		{"有空格的顏文字", "a ^ _ ^", []string{"a ^ _ ^"}},
		{"沒有宣告的 #", "# ＃\n# 地 以下是罕用字\n#a 人", []string{"# ＃"}},
		{"全形空格", "a \u3000", []string{"a \u3000"}},
		{"重複的項目", "a 天\na 地\na 天\nA 天", []string{"a 天", "a 地"}},
		{"空碼、空行與註解", "\n天\na\n# a 註解\na 天", []string{"a 天"}},
		{"控制字元與非 ASCII 的碼", "a 天\x01\nｂ 地\na 人", []string{"a 人"}},
		{"增補平面的字", "a \U00020000", []string{"a \U00020000"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			expect(t, parse(t, chardef(c.body)), append(c.want, tail...)...)
		})
	}
}

// 其他區段的內容不是碼；「%」「#」宣告成字根鍵後就是碼。
func TestCINSections(t *testing.T) {
	table := parse(t, "%quick begin\na 甲乙丙\n%quick end\n"+chardef("a 天")+"%symboldef begin\nab 地\n%symboldef end\n")
	expect(t, table, "a 天", "z1 一", "z2 二", "z3 三", "z4 四", "z5 五")

	table = parse(t, "%keyname begin\n# 這是註解\n# ＃\n% ％\n%keyname end\n%chardef begin\n# ＃\n# 以下是罕用字\n# End of A\n#a 井\n% ％\n%a 百\na 天\n%chardef end\n")
	expect(t, table, "# ＃", "#a 井", "% ％", "%a 百", "a 天")
	if table.Names["#"] != "＃" || table.Names["%"] != "％" {
		t.Fatalf("%q", table.Names)
	}
}

// 整份都在行尾加說明的碼表，說明不是字。
func TestCINTrailingNotes(t *testing.T) {
	expect(t, parse(t, "%chardef begin\na     天    # 甲\nab    地    # 甲乙\nabc   人    # 甲乙丙\nb     #    # 乙\nc     山\n%chardef end\n"),
		"a 天", "ab 地", "abc 人", "b #", "c 山")
}

func TestCINHeader(t *testing.T) {
	for head, want := range map[string]string{
		"%selkey 1234567890\n": "1234567890", "%selkey ASDF\n": "asdf", "": defaultSelectionKeys, "%selkey\n": defaultSelectionKeys,
		"%selkey 1123\n": defaultSelectionKeys, "%selkey 1234567890-\n": defaultSelectionKeys, "%selkey １２３\n": defaultSelectionKeys,
		"%selkey aA\n": defaultSelectionKeys, "%selkey 12 34\n": defaultSelectionKeys,
	} {
		if got := parse(t, head+chardef("a 天")).SelectionKeys; got != want {
			t.Errorf("%q：%q", head, got)
		}
	}
	if table, err := Parse(KindLingmi, []byte("%selkey 1234567890\n"+chardef("a 天"))); err != nil || table.SelectionKeys != "0123456789" {
		t.Fatal("靈米一律從 0 起算：", err, table)
	}
	names := parse(t, "%keyname begin\na 一二三四五\nb 一二三四五六\n%keyname end\n"+chardef("a 天")).Names
	if !reflect.DeepEqual(names, map[string]string{"a": "一二三四五"}) {
		t.Fatal(names)
	}
	for head, want := range map[string]string{
		"%ename E\n%cname 中\n%tcname 繁\n": "中", "%ename E\n%tcname 繁\n": "繁", "%ename E\n%prompt 提示\n": "提示", "%ename E F\n": "E F",
		"%cname " + strings.Repeat("長", 41) + "\n%ename E\n": "E", "": "",
	} {
		if got := parse(t, head+chardef("a 天")).Title; got != want {
			t.Errorf("%q：%q", head, got)
		}
	}
}

func TestRejects(t *testing.T) {
	const cin, both = "讀不懂這個檔案，請選 .cin。", "讀不懂這個檔案，請選 .cin 或 liu-uni.tab。"
	var many strings.Builder
	for i := range maxEntries + 1 {
		many.WriteString("a" + string(rune('a'+i%26)) + " " + string(rune(0x4e00+i/26)) + string(rune(0x4e00+i%26)) + "\n")
	}
	for _, c := range []struct{ name, kind, data, want string }{
		{"空檔", KindTable, "", cin},
		{"空檔（靈米）", KindLingmi, "", both},
		{"一般文字", KindTable, "這是一封信\n沒有碼表\n", cin},
		{"網頁", KindTable, "<!DOCTYPE html><html><body>a 天</body></html>", cin},
		{"二進位", KindLingmi, strings.Repeat("\x00\x01\xff\xfe\x80", 2000), both},
		{"圖片", KindTable, "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 100), cin},
		{"太少", KindTable, "%chardef begin\na 天\n%chardef end\n", cin},
		{"多半讀不懂", KindTable, chardef(strings.Repeat("天 a\n", 20)), cin},
		{"沒有區段", KindTable, "a 天\nb 地\nc 人\nd 山\ne 水\nf 火\n", cin},
		{"壓縮檔", KindTable, "PK\x03\x04liu.cin", "這是壓縮檔。請先解壓縮，再選裡面的碼表檔。"},
		{"碼太長", KindTable, chardef("abcdefghijkl 天"), "這個碼表的碼最長 12 鍵，目前最多 10 鍵。"},
		{"項目太多", KindTable, chardef(many.String()), "這個碼表有 400006 項，目前最多 400000 項。"},
	} {
		if _, err := Parse(c.kind, []byte(c.data)); err == nil || err.Error() != c.want {
			t.Errorf("%s：%v", c.name, err)
		}
	}
	parse(t, chardef("abcdefghij "+strings.Repeat("天", 32))) // 剛好到上限
	want := parse(t, chardef("a 天")).entries
	if got := parse(t, chardef("a "+strings.Repeat("天", 33)+"\na 天")).entries; !reflect.DeepEqual(got, want) {
		t.Error("超過 32 個字的項目要略過，其他照收：", got)
	}
}
