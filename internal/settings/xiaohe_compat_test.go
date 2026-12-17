package settings

import (
	"path/filepath"
	"testing"
)

func TestXiaoheAllowsCandidateSpaceSelect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	if err := s.ProfileAction("copy", "0c", "我的設定"); err != nil {
		t.Fatalf("ProfileAction(copy): %v", err)
	}
	if err := s.Set("keyboard-layout", LayoutXiaohe); err != nil {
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
			t.Fatalf("Xiaohe should allow candidate_space=select, got unavailable: %s", it.Reason)
		}
	}

	// 其他排列仍不開放 candidate_space=select（切換排列時 Set 會拒絕）。
	for _, other := range []string{LayoutETen, LayoutHsu, LayoutPinyin} {
		if err := back.Set("keyboard-layout", other); err == nil {
			t.Fatalf("%s should reject candidate_space=select", other)
		}
	}

	// 小鶴若改其他風格規則仍應被拒絕。
	if err := back.Set("style-tab", "cycle"); err == nil {
		t.Fatalf("Xiaohe should still reject non-default style-tab")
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
