//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func (r *replay) dictionary(data []byte, valid bool) {
	name := filepath.Join(r.files, fmt.Sprint("dict", len(r.commands)))
	if err := os.WriteFile(name, data, 0600); err != nil {
		r.t.Fatal(err)
	}
	r.add("words\t"+name+"\t", fmt.Sprint(btoi(valid)))
}

func (r *replay) seedEnglish() {
	for day := 1; day <= 3; day++ {
		r.m.AdvanceTime(int64(day) * 86400)
		r.m.LearnEnglish([]personal.EnglishCommit{{Text: "Hello"}, {Text: "HelpMe"}, {Text: "Helio"}, {Text: "Secret"}, {Text: "Help_123"}, {Text: "QzProj"}})
	}
	r.load()
}

func TestEnglishPack(t *testing.T) {
	r, d := packReplay(t)
	r.seedEnglish()
	words := strings.Fields("teh THI tH I im dont wouldn't wouldntve ip IP iP iPhone iphonE ai AI aiR aim a a' he hello hEL HELLO helo Helol helop HELP_1 HELp_12 helpme helip Helio HELI sec SECRET secre secrte recieve RecIEVE recieved qZp qzproj QzPRjo meetings keYbrd oPeNaI b0x 中文 0abc 'hi")
	words = append(words, "", strings.Repeat("a", 48), strings.Repeat("a", 49))
	rng := rand.New(rand.NewSource(415))
	for range 100 {
		w := []byte(words[rng.Intn(36)])
		w[rng.Intn(len(w))] = byte('a' + rng.Intn(26))
		words = append(words, string(w))
	}
	for i, w := range words {
		for mask := 0; mask < 4; mask++ {
			base := d
			if mask&1 != 0 {
				base = d.Mixed()
			}
			limit := []int{1, 5, 7, 33}[i%4]
			known := base.Has(w)
			pre, cor := base.Prefix(w, limit), base.Corrections(w, limit)
			if mask&2 != 0 {
				known = known || r.m.EnglishKnown(w)
				pre = r.m.EnglishPrefix(base, w, limit)
				cor = r.m.EnglishCorrections(base, w, limit)
			}
			min := 50.
			if d.Ranked() {
				min = 39
			}
			result := fmt.Sprintf("%d,%d", btoi(known), btoi(d.NearCommon(w, min)))
			for _, list := range [][]english.Candidate{pre, cor} {
				result += "|"
				for _, c := range list {
					result += fmt.Sprintf("%s,%d,%.12g ", c.Text, c.Distance, c.Weight)
				}
			}
			r.add(fmt.Sprintf("query\t%d,%d,%d\t%s", mask&1, mask>>1, limit, w), result)
		}
	}
	r.run()
}
func (r *replay) keys(s *session.Session, keys ...string) {
	for _, k := range keys {
		if strings.HasPrefix(k, "=") {
			for _, ch := range k[1:] {
				r.send(s, 0, string(ch), false, false)
			}
		} else {
			r.send(s, 0, k, false, false)
		}
	}
}

func packReplay(t *testing.T) (*replay, *english.Dictionary) {
	t.Helper()
	dir := os.Getenv("ZC_NATIVE_DATA")
	if dir == "" {
		t.Skip("未指定完整資料包")
	}
	pack, err := datapack.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &replay{t: t, m: personal.NewModel(pack.Lex, pack.LM), files: t.TempDir(), dataDir: dir, documentWeight: pack.DocumentContextWeight}, pack.English
}

// Go 參照引擎沒有 #108 的數字搭配，會把「70億」當成「70一」，
// 「30幾」的補全和學習也不同。這幾組在新資料包改用下方 C 服務測試。
var numberPackCases = map[string]string{
	"2u49h4": "第9次", "70u4": "70億", "60ej3": "60股", "30ru3": "30幾", "g;4j38g6": "上午8時",
	"1 5 10 20 ": "1 支班丹", // 混打按鍵，含三次空白定調
}

func TestMixedPack(t *testing.T) {
	r, dict := packReplay(t)
	numbers := r.m.LM.Bi("<#2>", "億") > 0
	s := session.New(r.m)
	s.MixedInput = true
	s.English = dict
	s.EnglishAutocomplete = true
	r.add("s\t0\t3", "0")
	for _, keys := range []string{"su3cl3", "hellosu3", "su3hello world", "i7", "i love you", "win10 usb4", "2026 3.5 10:30", "iphone", "su3https://hello.world/file", "su3C:\\Users\\hello", "qzfoobar test", "su3cl3hello>", "5pm 3d", "su3hello!", "20 ", "u2 ", "co6", "mp3", "5 ", "184", "su3abc123", "i7",
		"3.4", "3.7", "3,472", "6/23", "4-6-1", "3.4ji3", "03:00", "04:30", "53,082", "84.73", "103,020", "846,000", "534,154", "04-06", "04/09", "2.7", "ji32.7",
		"184su3", "u2/4", "k27", "20u4", "5g ", "3nm ", "4k ", "PS4 ", "hello3.4", "su3hello world", "hello123", "hello@world.com", "hello/world", "su3QzFoobar hello", "Q3su3", "abc/xyz ", "co6 ", "hellos u3", "OKa87", "GCP187", "GCPg4", "GCPwu0 ", "AIru/4", "Vxk7", "Q2h96", "CoWoSq06", "AI2842k7", "nina87", "kevin87", "GT1030", "GCP187@x", "GCP187_x", "qji3su3", ",2. ", "ji3,2. ",
		"M354", "I754", "MP354", "A5 u ", "https://example.com/i7?q=A5",
		// 罕用字、錯序聲母、數量詞、縮寫與數字標點。
		"2k ", "32k ", "ji3n7", "6j ", "70u4", "30ru3", "60ej3", "302j4", "3602j4", "4.2u4",
		"qji3y ", "iPhone1u3rul4", "apple1u3", "google5j04", "bike1u04ru6", "i16", "2u49h4", "g;4j38g6",
		"ji38g4", "a938t3", "8t6", "9h6", "ji330h4", "ji39y7", "15 jo4", "1 5 10 20 ", "hello2.4", "hello1/3",
		"GT86", "FOO(ji3(DNS))", "ji3[DNS(X)]", "DNS{ji3}", "ji3(SEE FOO(X))"} {
		if numbers && numberPackCases[keys] != "" {
			continue
		}
		r.keys(s, "="+keys, "Enter")
		r.save()
	}
	for _, word := range []string{"gcp187", "nina87", "su3", "20 ", "mp3", "m3", "m4", "i7", "i3", "A5 ", "k27", "15 jo4", "i16", "cl3k27", "30ru3"} {
		if numbers && word == "30ru3" {
			continue
		}
		r.keys(s, "="+word, "Down", "2", "Enter")
		r.save()
	}
	r.send(s, 5, "", true, false)
	r.keys(s, "=recieve", "Tab", "Backspace", "Tab", " ", "=iphone", "Tab", " ", "=hel", "Down", "Tab", " ")
	r.save()
	r.run()
}

func TestMixedNumberPack(t *testing.T) {
	r, _ := packReplay(t)
	if r.m.LM.Bi("<#2>", "億") == 0 {
		t.Skip("資料包沒有阿拉伯數字統計")
	}
	type example struct{ keys, want string }
	cases := []example{
		{"3ej3", "3股"}, {"3ru6", "3級"},
		{"216vu;427sj/416cl43x.6", "216巷27弄16號3樓"},
		{"n0 vu;4j3sj/4fu cl4-4x.6", "三巷五弄七號二樓"},
		{"n0 vu;4j3xj/4fu cl4-4x.6", "三巷五弄七號二樓"},
		{"5j/ g0 xj4n0 2j04-4g6j3vu;4", "中山路三段二十五巷"},
		{"aup6g/ ru, n0 vu;4", "民生街三巷"},
		{"y4u.6-4xj4xu.4vu;4", "自由二路六巷"},
		{"5j/ g0 u xj4n0 vu;4", "中山一路三巷"},
		{"5k4n0 vu;4j3cl4ej/ 1j4", "這三項五號公布"},
		{"ej/4n0 vu;4", "共三項"}, {"2u4n0 vu;4", "第三項"},
		{"n0 vu;4", "三項"}, {"j3sj/4", "舞弄"},
		{"2/ xj4n0 vu;4", "登錄三項"}, {"283nj04ru, n0 vu;4ej/ yji4", "打算接三項工作"},
		{"5j03vu;4u cl4tk ", "轉向一號車"},
		{"ej/43vu;4", "共3項"}, {"2u42vu;4", "第2項"}, {"3zp4", "3份"}, {"3zp ", "3分"},
		{"31u32", "3比2"}, {"3 1u3 2", "3 比 2"},
	}
	for keys, want := range numberPackCases {
		cases = append(cases, example{keys, want})
	}
	if r.m.LM.Bi("<#A>", "筆") > 0 {
		cases = append(cases, []example{
			{"31u3", "3筆"}, {"ej/431u3", "共3筆"}, {"3ao6", "3枚"}, {"100ao6", "100枚"},
			{"216vu;4", "216巷"}, {"5zp4", "5份"},
			{"3 2j/4", "3 棟"}, {"3 w.6", "3 頭"}, {"12 ep ", "12 根"}, {"12 ao6", "12 枚"},
			{"216 y4", "216 字"}, {"2000 jo4", "2000 位"}, {"2000 t;3", "2000 場"},
		}...)
	}
	e := connectEngine(t, startIPC(t, r.dataDir, ipcMixedInput|ipcNoLearning))
	for _, c := range cases {
		s := sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
		got := s.typeKeys(c.keys).Text()
		commit := s.key(proto.KeyEnter).Commit
		e.close(s.id)
		if got != c.want || commit != c.want {
			t.Errorf("%q 顯示 %q，送出 %q，要 %q", c.keys, got, commit, c.want)
		}
	}

	s := sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
	s.typeKeys("30ru3")
	menu := s.key(proto.KeyDown).Candidates
	if menu == nil || len(menu.Items) < 2 {
		t.Fatal("30幾缺第二候選")
	}
	s.key("2")
	if got, want := s.key(proto.KeyEnter).Commit, "30"+menu.Items[1].Text; got != want {
		t.Errorf("選第二候選送出 %q，要 %q", got, want)
	}
	e.close(s.id)
}
