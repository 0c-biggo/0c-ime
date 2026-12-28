package session

import "github.com/0c-biggo/0c-ime/core/proto"

// #156：外殼依 Shift＋實體數字送 Select。字面符號照常組字。
// 翻頁、滑鼠點選和 Esc 也走原本的請求，其餘鍵（包括 ↓ 和 Tab）先收起再照常組字。
func (s *Session) previewRequest(r proto.Request) proto.Request {
	switch r.Type {
	case proto.Context, proto.Display, proto.Select, proto.Page:
		return r
	case proto.Key:
		switch r.Key {
		case proto.KeyEscape:
			r.Type = proto.Close
			return r
		case proto.KeyPageDown, proto.KeyPageUp:
			step := 1
			if r.Key == proto.KeyPageUp {
				step = -1
			}
			r.Type, r.Index = proto.Page, (s.candidatePage()+step+s.pages())%s.pages()
			return r
		}
	}
	s.cand = nil
	return r
}

// 只預覽新打的音節。聲調選填時先在副本上試算，使用者仍能補聲調、改韻母或退格。
func (s *Session) previewCandidates() {
	if s.cand != nil || s.english || s.symbolPrefix || s.mixed.raw != "" || s.ninePending() {
		return
	}
	t := s
	if s.pinyinPending() {
		// 小鶴聲調選填每兩鍵就收音，剩下的一鍵還不能預覽。
		if _, live := s.shuangpinLive(); !s.Toneless || live {
			return
		}
		t = s.pendingCopy()
		if !t.closePinyin(0, true) {
			return
		}
	} else if !s.comp.Empty() {
		t = s.pendingTrial()
		if t == nil {
			return
		}
	}
	if t.cursor == 0 || t.literals[t.cursor-1] {
		return
	}
	t.openWordCandidates(0, t.cursor-1, true)
	if t.cand != nil {
		s.styleGrid = false
		s.cand = t.cand
		s.cand.preview = true
	}
}
