package settings

import (
	"path/filepath"
	"testing"
)

func TestPinyinFamilyAllowsCandidateSpaceSelect(t *testing.T) {
	for _, layout := range []string{LayoutXiaohe, LayoutPinyin} {
		t.Run(layout, func(t *testing.T) {
			testCandidateSpaceSelect(t, layout)
		})
	}
}

func testCandidateSpaceSelect(t *testing.T, layout string) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	if err := s.ProfileAction("copy", "0c", "我的設定"); err != nil {
		t.Fatalf("ProfileAction(copy): %v", err)
	}
	if err := s.Set("keyboard-layout", layout); err != nil {
		t.Fatalf("Set(keyboard-layout): %v", err)
	}
	if err := s.Set("style-candidate-space", "select"); err != nil {
		t.Fatalf("Set(style-candidate-space): %v", err)
	}
	if err := Save(path, s); err != nil {
		t.Fatalf("Save: %v", err)
	}
	back, err := Load(path)
	if err != nil || back.ReadOnly() {
		t.Fatalf("Load: err=%v readOnly=%v", err, back.ReadOnly())
	}
	if got := back.ProfileRules().CandidateSpace; got != "select" {
		t.Fatalf("ProfileRules().CandidateSpace = %q, want select", got)
	}
	p := back.Profiles()
	for _, it := range p.Items {
		if it.ID == p.Active && !it.Available {
			t.Fatalf("profile should allow candidate_space=select, got unavailable: %s", it.Reason)
		}
	}

	// 在兩種拼音之間切換仍保留選字規則。
	otherLayout := LayoutXiaohe
	if layout == LayoutXiaohe {
		otherLayout = LayoutPinyin
	}
	for _, other := range []string{otherLayout, layout} {
		if err := back.Set("keyboard-layout", other); err != nil || back.ProfileRules().CandidateSpace != "select" {
			t.Fatalf("切換到 %s 後應保留空白選字，得到 %+v, %v", other, back.ProfileRules(), err)
		}
	}
	for _, other := range []string{LayoutETen, LayoutHsu} {
		if err := back.Set("keyboard-layout", other); err == nil {
			t.Fatalf("%s should reject candidate_space=select", other)
		}
	}

	// 其他風格規則仍應被拒絕。
	if err := back.Set("style-tab", "cycle"); err == nil {
		t.Fatalf("profile should still reject non-default style-tab")
	}
}

func TestPinyinFamilyKeepsTonelessWithAllSymbolsHalfwidth(t *testing.T) {
	for _, layout := range []string{LayoutPinyin, LayoutXiaohe} {
		s := Default()
		s.KeyboardLayout = layout
		s.Toneless = true
		s.ShiftSymbolHalfwidth = true
		s.AllSymbolsHalfwidth = true
		if !s.EffectiveToneless() {
			t.Errorf("%s: EffectiveToneless() = false, want true", layout)
		}
		if r := s.disabledReason("toneless"); r != "" {
			t.Errorf("%s: disabledReason(toneless) = %q, want empty", layout, r)
		}
	}
}
