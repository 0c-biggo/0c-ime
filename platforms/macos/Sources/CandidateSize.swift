import CoreGraphics

/// 候選字大小（#396）：引擎 health／open 的 candidate_font_size（標準 18，大 24，特大 32）。候選窗的字級、留白、格寬與
/// 浮動組字、游標旁的「中」「英」都照它對 18 的比例放大（CandidatePanel）。舊引擎沒有這一項時是 18，跟 0.2.16 以前一樣。
enum CandidateSize {
    static let standard: CGFloat = 18
    /// 主執行緒讀寫：EngineSession.update(from:) 寫（open、切回 App 與每 5 秒的背景 health），面板每次顯示時讀。
    static var fontSize: CGFloat = standard
    static var scale: CGFloat { fontSize / standard }
    /// info 的 candidate_font_size；沒有或讀不懂時是標準，限制在 12～64 點（設定只有三級，這是防呆）。
    static func fontSize(from info: [String: String]) -> CGFloat {
        guard let raw = info["candidate_font_size"], let value = Double(raw), value.isFinite else { return standard }
        return CGFloat(min(max(value, 12), 64))
    }
}
