package neural

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func maskedRequest() rerank.Request {
	return rerank.Request{Revision: 7, Reading: []zhuyin.Syllable{"ㄐㄧㄚ", "ㄧ"}, ToneKnown: []bool{false, false}, Candidates: []decode.Hypothesis{
		{Text: "甲乙", LogScore: -2, Segments: []decode.Seg{{Word: "甲乙", Start: 0, End: 2}}},
		{Text: "甲已", LogScore: -3, Segments: []decode.Seg{{Word: "甲已", Start: 0, End: 2}}},
	}}
}

// 桌面出貨的選字模型（#281 起是 v2 套件，宣告了未知聲調）照樣不開未知聲調：沒打聲調的段落照舊走統計引擎，
// 請求也不帶 tone_known；有前文的權重照 manifest，沒前文用桌面的 DesktopContextlessWeight（#337）。
func TestShippedManifestKeepsKnownTones(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "models", "upstream", "select", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if !validContract(m) {
		t.Fatalf("shipped manifest: %s valid=%v", m.Schema, validContract(m))
	}
	opt := m.options(nil)
	if opt.UnknownTones || !desktopContextless(opt) || opt.Weight != 2 || m.supports(maskedRequest()) {
		t.Fatalf("桌面不開未知聲調、權重照 manifest：%+v", opt)
	}
}

func desktopContextless(o rerank.Options) bool {
	return o.ContextlessWeight == rerank.DesktopContextlessWeight && o.ShortContextlessWeight == rerank.DesktopShortContextlessWeight &&
		o.ShortContextlessSyllables == rerank.DesktopShortContextlessSyllables
}

// 套件的 weight 比桌面沒前文的權重還低時，沒前文不會比有前文更依賴模型：兩個都截到套件的 weight。
func TestDesktopContextlessWeightNeverExceedsPackageWeight(t *testing.T) {
	opt := Manifest{Weight: .4}.options(nil)
	if opt.Weight != .4 || opt.ContextlessWeight != .4 || opt.ShortContextlessWeight != .4 || opt.ShortContextlessSyllables != rerank.DesktopShortContextlessSyllables {
		t.Fatalf("%+v", opt)
	}
	opt = Manifest{Weight: .8}.options(nil)
	if opt.ContextlessWeight != .8 || opt.ShortContextlessWeight != rerank.DesktopShortContextlessWeight {
		t.Fatalf("%+v", opt)
	}
}

// v2 套件的 manifest 欄位
func v2Fields(edit func(map[string]any)) map[string]any {
	m := map[string]any{"schema": rerank.SequenceSchemaV2, "tone_policy": map[string]any{"schema": rerank.ToneMaskSchema, "unknown_tone_id": 0},
		"weight": 2.0, "margin": 0.0}
	edit(m)
	return m
}

// 桌面拿到 v2 套件：照常載入、打了聲調的段落照樣送，但不開未知聲調（桌面評估前，使用者決定）。
func TestDesktopV2PackageKeepsUnknownTonesOff(t *testing.T) {
	m, err := loadManifest(selectConfig(t, v2Fields(func(map[string]any) {})))
	if err != nil {
		t.Fatal(err)
	}
	if !rerank.UnknownTonesDeclared(m.Schema, m.TonePolicy) {
		t.Fatal("測試套件應宣告未知聲調")
	}
	opt := m.options(nil)
	if opt.UnknownTones || !desktopContextless(opt) || opt.Weight != 2 || len(opt.Bases) != len(testBases) || m.supports(maskedRequest()) {
		t.Fatalf("桌面 v2：%+v", opt)
	}
	toned := maskedRequest()
	toned.Reading, toned.ToneKnown = zhuyin.ParseReading("ㄐㄧㄚˇ ㄧˇ"), nil
	if !m.supports(toned) {
		t.Fatal("打了聲調的請求應照常送")
	}
	outside := toned
	outside.Reading = zhuyin.ParseReading("ㄐㄧㄚˇ ㄅㄚ")
	if m.supports(outside) {
		t.Fatal("字表外的基底被送出")
	}
	for name, edit := range map[string]func(map[string]any){
		"v2 without tone_policy": func(m map[string]any) { delete(m, "tone_policy") },
		"unknown_tone_id 1": func(m map[string]any) {
			m["tone_policy"] = map[string]any{"schema": rerank.ToneMaskSchema, "unknown_tone_id": 1}
		},
		"v1 with tone_policy": func(m map[string]any) { m["schema"] = rerank.SequenceSchemaV1 },
	} {
		if _, err := loadManifest(selectConfig(t, v2Fields(edit))); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	v1, err := loadManifest(selectConfig(t, v2Fields(func(m map[string]any) { m["schema"] = rerank.SequenceSchemaV1; delete(m, "tone_policy") })))
	if err != nil || v1.options(nil).UnknownTones || v1.options(nil).Bases == nil {
		t.Fatalf("v1 套件：%v %+v", err, v1.options(nil))
	}
}

func TestDesktopWorkerNeverSendsToneKnown(t *testing.T) {
	v1 := testManifest(t, nil)
	if _, err := childWorker(t, "context", v1).Score(maskedRequest()); err == nil {
		t.Fatal("v1 worker accepted tone_known")
	}
	w := childWorker(t, "context", testManifest(t, v2Fields(func(map[string]any) {})))
	if _, err := w.Score(maskedRequest()); err == nil || w.Options().UnknownTones || w.Dead() {
		t.Fatalf("桌面 v2 worker 不送 tone_known（本機擋，worker 不受影響）：%v", err)
	}
	if scores, err := w.Score(request()); err != nil || len(scores) != 2 {
		t.Fatalf("桌面 v2 worker 打了聲調照常評分：%v %v", scores, err)
	}
}

// 真的 v2 套件（tone0-only）在桌面：載入、打了聲調照常評分，沒打聲調的請求在本機就擋掉、不送 worker。
func TestNativeDesktopV2Package(t *testing.T) {
	worker, packagePath := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	if worker == "" || packagePath == "" {
		t.Skip("requires ZUIN_TEST_NEURAL_WORKER and ZUIN_TEST_NEURAL_PACKAGE")
	}
	var m Manifest
	b, err := os.ReadFile(filepath.Join(packagePath, "manifest.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !rerank.UnknownTonesDeclared(m.Schema, m.TonePolicy) {
		t.Skip("package does not declare unknown tones")
	}
	w, err := Open(Config{Worker: worker, Package: packagePath, DictionarySHA256: m.DictionarySHA256, Threads: 2, Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	toned := request()
	toned.AllowPartial = m.AllowPartial
	if scores, err := w.Score(toned); err != nil || len(scores) != 2 {
		t.Fatalf("v2 打了聲調：%v %v", scores, err)
	}
	masked := maskedRequest()
	masked.AllowPartial = m.AllowPartial
	before := w.Stats()
	if _, err := w.Score(masked); err == nil || w.Options().UnknownTones || w.Dead() || w.Stats().TotalUS != before.TotalUS {
		t.Fatalf("桌面不送 tone_known：%v %+v", err, w.Stats())
	}
}
