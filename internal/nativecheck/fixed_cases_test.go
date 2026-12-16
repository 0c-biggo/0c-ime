//go:build nativecheck || nativegolden

package nativecheck

import "testing"

func TestCandidateNavigation(t *testing.T) { checkRecorded(t, "advanced", 1340) }
func TestRewrite(t *testing.T)             { checkRecorded(t, "advanced", 79) }

// 兩個整頁以上，包含最後一頁不足一列的情形。
func TestCandidateGrid(t *testing.T)    { checkRecorded(t, "advanced", 1140) }
func TestCandidateLabels(t *testing.T)  { checkRecorded(t, "advanced", 106) }
func TestEditSelection(t *testing.T)    { checkRecorded(t, "advanced", 51) }
func TestRewriteContext(t *testing.T)   { checkRecorded(t, "advanced", 77) }
func TestSelectionContext(t *testing.T) { checkRecorded(t, "advanced", 223) }
func TestCandidateSymbols(t *testing.T) { checkRecorded(t, "advanced", 156) }

func TestCustomLattice(t *testing.T)         { checkRecorded(t, "custom_chinese", 23) }
func TestCustomChinese(t *testing.T)         { checkRecorded(t, "custom_chinese", 130) }
func TestCustomLong(t *testing.T)            { checkRecorded(t, "custom_chinese", 113) }
func TestCustomProtected(t *testing.T)       { checkRecorded(t, "custom_chinese", 10) }
func TestCustomCross(t *testing.T)           { checkRecorded(t, "custom_chinese", 11) }
func TestCustomPinned(t *testing.T)          { checkRecorded(t, "custom_chinese", 24) }
func TestCustomPinnedMixed(t *testing.T)     { checkRecorded(t, "custom_chinese", 16) }
func TestCustomChineseShared(t *testing.T)   { checkRecorded(t, "custom_chinese", 52) }
func TestCustomCrossReload(t *testing.T)     { checkRecorded(t, "custom_chinese", 36) }
func TestCustomChineseOpenMenu(t *testing.T) { checkRecorded(t, "custom_chinese", 36) }
func TestCustomChineseRewrite(t *testing.T)  { checkRecorded(t, "custom_chinese", 14) }

// 透過 Go 的格式 1 讀回 C 的存檔，核對目前詞條、順序、來源及整份批次歷史。
func TestCustomEditBatch(t *testing.T)    { checkRecorded(t, "custom_edit", 16) }
func TestCustomEditRejected(t *testing.T) { checkRecorded(t, "custom_edit", 20) }
func TestCustomEditPhrases(t *testing.T)  { checkRecorded(t, "custom_edit", 12) }
func TestCustomEditHistory(t *testing.T)  { checkRecorded(t, "custom_edit", 58) }
func TestCustomEditLearning(t *testing.T) { checkRecorded(t, "custom_edit", 147) }
func TestCustomEditLimits(t *testing.T)   { checkRecorded(t, "custom_edit", 43) }
func TestCustomEditOverlap(t *testing.T)  { checkRecorded(t, "custom_edit", 30) }

// 手改歷史中有不合法的舊讀音。逆序復原先解除「八搭」的不再學標記，
// 下一筆失敗時，必須連同先前的個人資料變更一起回滾。
func TestCustomEditRollback(t *testing.T) { checkRecorded(t, "custom_edit", 8) }

func TestCustomMark(t *testing.T)              { checkRecorded(t, "custom_keys", 47) }
func TestCustomMarkKeys(t *testing.T)          { checkRecorded(t, "custom_keys", 140) }
func TestCustomMarkPrivacy(t *testing.T)       { checkRecorded(t, "custom_keys", 84) }
func TestCustomMarkLength(t *testing.T)        { checkRecorded(t, "custom_keys", 137) }
func TestCustomMarkToneless(t *testing.T)      { checkRecorded(t, "custom_keys", 12) }
func TestCustomMarkForgetEnglish(t *testing.T) { checkRecorded(t, "custom_keys", 35) }

func TestCustomEnglish(t *testing.T)  { checkRecorded(t, "custom", 89) }
func TestCustomMixed(t *testing.T)    { checkRecorded(t, "custom", 94) }
func TestCustomToneless(t *testing.T) { checkRecorded(t, "custom", 151) }

// 同樣的提交先手選、再被動出現。自訂詞保留使用證據，但不建立第二份片語。
func TestCustomPhrase(t *testing.T) { checkRecorded(t, "custom", 17) }

func TestEnglishMalformed(t *testing.T) { checkRecorded(t, "english", 326) }
func TestEnglishSession(t *testing.T)   { checkRecorded(t, "english", 102) }
func TestMixed(t *testing.T)            { checkRecorded(t, "english", 589) }
func TestMixedLearning(t *testing.T)    { checkRecorded(t, "english", 230) }

func TestHabitsPrune(t *testing.T) { checkRecorded(t, "habits", 17) }

func TestMixedEdits(t *testing.T)         { checkRecorded(t, "mixed_edit", 211) }
func TestSessionHsuReadings(t *testing.T) { checkRecorded(t, "mixed_edit", 52) }

// 完整詞庫不載入詞對時，兩條路徑的分數相同。單字對數差一個 ULP 就會顛倒順序。
func TestNBestLogTie(t *testing.T) { checkRecorded(t, "nbest", 1) }

func TestNine(t *testing.T) { checkRecorded(t, "nine", 235) }

// 統計首選「八好」的第一音是 ㄅㄚ，評分器偏好「耷好」的 ㄉㄚ。
// 讀音模型限同一拼法換字，支援整句文字評分的模型才可跨拼法。
func TestNineRerank(t *testing.T)       { checkRecorded(t, "nine", 28) }
func TestNineSegment(t *testing.T)      { checkRecorded(t, "nine", 218) }
func TestNineSegmentEdits(t *testing.T) { checkRecorded(t, "nine", 1051) }

func TestOutputSpacing(t *testing.T)        { checkRecorded(t, "output", 508) }
func TestOutputSpacingPhrases(t *testing.T) { checkRecorded(t, "output", 50) }
func TestOutputSpacingMixed(t *testing.T)   { checkRecorded(t, "output", 50) }

func TestPalettePages(t *testing.T)      { checkRecorded(t, "palette", 91) }
func TestPaletteSymbols(t *testing.T)    { checkRecorded(t, "palette", 57) }
func TestPaletteGraphemes(t *testing.T)  { checkRecorded(t, "palette", 301) }
func TestPalettePhrases(t *testing.T)    { checkRecorded(t, "palette", 27) }
func TestPalettePrivacy(t *testing.T)    { checkRecorded(t, "palette", 35) }
func TestPaletteRecent(t *testing.T)     { checkRecorded(t, "palette", 244) }
func TestPaletteMixed(t *testing.T)      { checkRecorded(t, "palette", 44) }
func TestPaletteLayout(t *testing.T)     { checkRecorded(t, "palette", 66) }
func TestPaletteSymbolKeys(t *testing.T) { checkRecorded(t, "palette", 249) }
func TestPaletteWidth(t *testing.T)      { checkRecorded(t, "palette", 998) }

// 以相同按鍵比較實際組字、替換範圍、手選鎖定、撤銷與提交後的存檔。
func TestPhoneticHint(t *testing.T) { checkRecorded(t, "phonetic", 307) }

func TestPinyin(t *testing.T)          { checkRecorded(t, "pinyin", 505) }
func TestPinyinRequests(t *testing.T)  { checkRecorded(t, "pinyin", 56) }
func TestPinyinInventory(t *testing.T) { checkRecorded(t, "pinyin", 3196) }

// 沒有完整路徑時使用拼音切法。單音節內不再分割，隔音符號固定邊界。
func TestPinyinFallback(t *testing.T) { checkRecorded(t, "pinyin", 14) }
func TestPinyinEdges(t *testing.T)    { checkRecorded(t, "pinyin", 193) }

func TestPredict(t *testing.T)             { checkRecorded(t, "predict", 51) }
func TestPredictBoundaries(t *testing.T)   { checkRecorded(t, "predict", 214) }
func TestPredictRanking(t *testing.T)      { checkRecorded(t, "predict", 30) }
func TestPredictReading(t *testing.T)      { checkRecorded(t, "predict", 34) }
func TestDocumentContext(t *testing.T)     { checkRecorded(t, "predict", 78) }
func TestDocumentClear(t *testing.T)       { checkRecorded(t, "predict", 104) }
func TestDocumentFieldSwitch(t *testing.T) { checkRecorded(t, "predict", 15) }
func TestDocumentWeight(t *testing.T)      { checkRecorded(t, "predict", 27) }
func TestDocumentNeural(t *testing.T)      { checkRecorded(t, "predict", 75) }
func TestDocumentNeuralTail(t *testing.T)  { checkRecorded(t, "predict", 325) }
func TestDocumentDigit(t *testing.T)       { checkRecorded(t, "predict", 225) }

func TestRerank(t *testing.T)                { checkRecorded(t, "rerank", 123) }
func TestRerankProtectPick(t *testing.T)     { checkRecorded(t, "rerank", 21) }
func TestRerankRescore(t *testing.T)         { checkRecorded(t, "rerank", 92) }
func TestRerankProtectSpelling(t *testing.T) { checkRecorded(t, "rerank", 18) }

// 觸控外殼可以指定另一個輸入框已經評過分的整句。指定失敗要保留原本的神經結果。
func TestRerankCommitShown(t *testing.T) { checkRecorded(t, "rerank", 45) }

func TestSimplified(t *testing.T)       { checkRecorded(t, "simplified", 86) }
func TestSimplifiedSwitch(t *testing.T) { checkRecorded(t, "simplified", 52) }
func TestSimplifiedPhrase(t *testing.T) { checkRecorded(t, "simplified", 49) }
func TestSimplifiedPunct(t *testing.T)  { checkRecorded(t, "simplified", 10) }

func TestSpatial(t *testing.T)      { checkRecorded(t, "spatial", 239) }
func TestSpatialFuzzy(t *testing.T) { checkRecorded(t, "spatial", 48) }
func TestSpatialEdits(t *testing.T) { checkRecorded(t, "spatial", 112) }

// 尾段撤銷可能隔著其他字或預覽。每一步連同合併前的音節、讀音和學習一起比。
func TestSpatialTail(t *testing.T) { checkRecorded(t, "spatial", 85) }

func TestTyping(t *testing.T)         { checkRecorded(t, "typing", 360) }
func TestTypingReject(t *testing.T)   { checkRecorded(t, "typing", 87) }
func TestTypingLearning(t *testing.T) { checkRecorded(t, "typing", 86) }

// 固定輸出另驗證門檻與學習界線，避免只比對兩邊相同。
func TestTypingPolicy(t *testing.T)     { checkRecorded(t, "typing", 40) }
func TestTypingCompletion(t *testing.T) { checkRecorded(t, "typing", 15) }

// 「不」的輕聲只有整詞讀音。若只看「不消」兩音，會把「吃不消」打成「吃ㄅㄨ˙消」。
func TestNeutralInsideWord(t *testing.T) { checkRecorded(t, "typing", 138) }

func TestPhoneticKey(t *testing.T)         { checkRecorded(t, "zhuyin_keys", 328) }
func TestPhoneticKeyAge(t *testing.T)      { checkRecorded(t, "zhuyin_keys", 42) }
func TestPhoneticKeyBlocked(t *testing.T)  { checkRecorded(t, "zhuyin_keys", 133) }
func TestPhoneticKeyNeural(t *testing.T)   { checkRecorded(t, "zhuyin_keys", 45) }
func TestPhoneticKeyTones(t *testing.T)    { checkRecorded(t, "zhuyin_keys", 17) }
func TestPhoneticKeySelectID(t *testing.T) { checkRecorded(t, "zhuyin_keys", 29) }
