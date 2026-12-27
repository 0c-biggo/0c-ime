#!/usr/bin/env python3
"""在真的 Fcitx5 裡以按鍵走過倉頡、速成、行列與大易的規則，並確認與靈犀注音互相切換時不丟字、不混用，沒有碼表的靈米與自訂碼表照樣能打英文。

由 shift_release_test.sh 起私有的 Fcitx5 與引擎；資料包用 scripts/native_toy.go 產生的，字碼見該檔。
"""
import json
import sys

from gi.repository import Gio, GLib

from shift_release_probe import CAP_FORMATTED, CAP_PREEDIT, SHIFT_MASK, SHIFT_R, call, bus, pump, wait_for_fcitx

CAP_PANEL = 1 << 39  # 候選由用戶端畫：Fcitx5 以 UpdateClientSideUI 送出面板內容
KEYS = {'Space': 0x20, 'Enter': 0xff0d, 'Escape': 0xff1b, 'Backspace': 0xff08, 'Tab': 0xff09, 'BackTab': 0xfe20, 'Delete': 0xffff,
        'Left': 0xff51, 'Up': 0xff52, 'Right': 0xff53, 'Down': 0xff54, 'KP1': 0xffb1, 'KP2': 0xffb2, 'Shift_R': SHIFT_R}


class Box:
    """一個輸入欄位；記下送出的文字、組字與候選。"""
    focused = None

    def __init__(self, name):
        self.path = call('org.fcitx.Fcitx5', '/org/freedesktop/portal/inputmethod', 'org.fcitx.Fcitx.InputMethod1',
                         'CreateInputContext', GLib.Variant('(a(ss))', ([('program', name)],)), '(oay)').unpack()[0]
        self.preedit, self.candidates, self.highlight, self.text, self.passed, self.aux = '', [], -1, '', [], ''
        for signal, handler in (('UpdateFormattedPreedit', self._preedit), ('UpdateClientSideUI', self._panel), ('CommitString', self._commit)):
            bus.signal_subscribe('org.fcitx.Fcitx5', 'org.fcitx.Fcitx.InputContext1', signal, self.path, None,
                                 Gio.DBusSignalFlags.NONE, handler)
        self.ic('SetCapability', GLib.Variant('(t)', (CAP_PREEDIT | CAP_FORMATTED | CAP_PANEL,)))
        self.focus()

    def focus(self):
        """同應用程式：前一個輸入框先失焦，再聚焦這一個。"""
        if Box.focused:
            Box.focused.ic('FocusOut'); pump()
        Box.focused = self
        self.ic('FocusIn'); pump()

    def _preedit(self, conn, sender, path, iface, signal, params):
        self.preedit = ''.join(text for text, _ in params.unpack()[0])

    def _panel(self, conn, sender, path, iface, signal, params):
        panel = params.unpack()
        self.candidates, self.highlight = [text for _, text in panel[4]], panel[5]
        self.aux = ''.join(text for text, _ in panel[2])

    def _commit(self, conn, sender, path, iface, signal, params):
        self.text += params.unpack()[0]

    def ic(self, method, args=None, reply=None):
        return call('org.fcitx.Fcitx5', self.path, 'org.fcitx.Fcitx.InputContext1', method, args, reply)

    def use(self, im):
        call('org.fcitx.Fcitx5', '/controller', 'org.fcitx.Fcitx.Controller1', 'SetCurrentIM', GLib.Variant('(s)', (im,)))
        pump()
        current = call('org.fcitx.Fcitx5', '/controller', 'org.fcitx.Fcitx.Controller1', 'CurrentInputMethod', None, '(s)').unpack()[0]
        if current != im:
            raise RuntimeError(f'目前輸入法是 {current!r}，不是 {im}')

    def press(self, *names):
        """依序按鍵；交還應用程式的鍵記在 passed。"""
        for name in names:
            sym = KEYS.get(name) or ord(name)
            for release in (False, True):
                state = SHIFT_MASK if release and name == 'Shift_R' or name == 'BackTab' else 0
                handled = self.ic('ProcessKeyEvent', GLib.Variant('(uuubu)', (sym, 0, state, release, 0)), '(b)').unpack()[0]
                if not release and not handled:
                    self.passed.append(name)
        pump(.04)

    def expect(self, step, text='', preedit='', candidates=None, passed=()):
        """核對並清掉這一步送出的文字。candidates 為 None 時不核對，否則核對開頭幾項。"""
        got = (self.text, self.preedit, self.candidates[:len(candidates)] if candidates else [], self.passed)
        if candidates == [] and self.candidates:
            got = got[:2] + (self.candidates, self.passed)
        want = (text, preedit, candidates or [], list(passed))
        if got != want:
            raise RuntimeError(f'{step}：（送出、組字、候選、放行）{got}，應為 {want}；候選 {self.candidates}')
        self.text, self.passed = '', []


def cangjie(b, step):
    b.use('0c-cangjie')
    b.press('h', 'q', 'i'); b.expect(step('打碼列出字與猜測'), preedit='竹手戈', candidates=['我', '牛 猜測 竹手', '風 猜測 竹弓戈'])
    b.press('Space'); b.expect(step('空白送出第一個字'), text='我', candidates=[])
    b.press('h', 'q', 'i', 'KP2'); b.expect(step('數字鍵盤選第二個'), text='牛', candidates=[])
    b.press('d', 'v', 'p'); b.expect(step('沒有字的碼照收'), preedit='木女心', candidates=[])
    b.press('Space'); b.expect(step('空白列出猜測，不送出'), preedit='木女心', candidates=['想 猜測 木山心'])
    b.press('1'); b.expect(step('數字選猜測'), text='想', candidates=[])
    b.press('d', 'u', 'Backspace'); b.expect(step('退格刪一碼'), preedit='木')
    b.press('u', 'p', 'Enter'); b.expect(step('Enter 送出字'), text='想', candidates=[])
    b.press('q', 'q', 'q', 'q', 'q', 'q'); b.expect(step('最多五碼'), preedit='手手手手手')
    b.press('Escape'); b.expect(step('Esc 清掉碼'), candidates=[])
    b.press('h', 'q', 'i', ','); b.expect(step('標點先送字'), text='我，', candidates=[])
    b.press('Space', 'Enter', 'Backspace', 'Left', '7'); b.expect(step('沒有組字時交還按鍵'), passed=['Space', 'Enter', 'Backspace', 'Left', '7'])
    b.press('h', 'q', 'i', 'Shift_R'); b.expect(step('切英文時送字'), text='我', passed=['Shift_R'], candidates=[])
    b.press('a'); b.expect(step('英文模式'), passed=['a'])
    b.press('Shift_R', 'a', 'Escape'); b.expect(step('切回中文'), passed=['Shift_R'], candidates=[])


def quick(b, step):
    b.use('0c-quick')
    b.press('d', 'p'); b.expect(step('滿兩碼收字'), preedit='想', candidates=['想'])
    b.press('Enter'); b.expect(step('Enter 送出'), text='想', candidates=[])
    b.press('h', 'i')
    step('同碼字')
    if b.highlight < 0 or b.candidates[b.highlight][0] != b.preedit:
        raise RuntimeError(f'組字是 {b.preedit!r}，反白第 {b.highlight} 項：{b.candidates}')
    step('反白組字區裡的字')
    other = {'我': '風', '風': '我'}[b.preedit]
    at = [c[0] for c in b.candidates].index(other) + 1
    b.press(str(at)); b.expect(step('數字選字'), preedit=other)
    b.press('Backspace'); b.expect(step('退格刪掉整個字'), candidates=[])
    b.press('z', 'z')
    page = list(b.candidates)
    b.press('Space')
    if not page or b.candidates == page or b.text or not b.preedit:
        raise RuntimeError(f'空白沒有翻頁：{page} → {b.candidates}、送出 {b.text!r}')
    step('候選不只一頁時空白翻頁')
    if b.highlight >= 0:
        raise RuntimeError(f'{b.preedit!r} 不在這一頁，卻反白第 {b.highlight} 項：{b.candidates}')
    step('組字區的字不在這一頁時不反白')
    want = b.candidates[0][0]
    b.press('1'); b.expect(step('翻頁後選字'), preedit=want)
    b.press('Enter'); b.expect(step('送出選的字'), text=want, candidates=[])
    b.press('h', 'i', 'a', 'f'); b.expect(step('整句依詞選字'), preedit='風景')
    b.press('Enter'); b.expect(step('送出整句'), text='風景', candidates=[])


def array(b, step):
    b.use('0c-array')
    b.press('t', 'Space'); b.expect(step('行列只有一個字時空白送出'), text='的', candidates=[])
    b.press('p', 'u'); b.expect(step('行列列出簡碼'), preedit='0^7^', candidates=['明', '胃'])
    if b.highlight >= 0:
        raise RuntimeError(f'按空白之前反白了第 {b.highlight} 項')
    b.press('2'); b.expect(step('行列數字選簡碼'), text='胃', candidates=[])
    b.press('p', 'u', 'Space'); b.expect(step('行列有重碼時停下來選'), preedit='0^7^', candidates=['明', '胃'])
    if b.highlight != 0:
        raise RuntimeError(f'選字時反白第 {b.highlight} 項')
    b.press('Down', 'Enter'); b.expect(step('行列方向鍵與 Enter 選字'), text='胃', candidates=[])
    b.press('w', '1'); b.expect(step('行列符號'), preedit='2^1', candidates=['，', '、'])
    b.press('2'); b.expect(step('行列數字選符號'), text='、', candidates=[])
    b.press('1', '0'); b.expect(step('沒有組字時數字交還'), passed=['1', '0'], candidates=[])


def dayi(b, step):
    b.use('0c-dayi')
    b.press('d', 'j', 'Space'); b.expect(step('大易空白送出'), text='明', candidates=[])
    b.press('d', 'Space'); b.expect(step('大易有重碼時停下來選'), preedit='日', candidates=['日', '曰'])
    b.press("'"); b.expect(step("大易用 ' 選第二個"), text='曰', candidates=[])
    b.press('4', 'Space', 'Space'); b.expect(step('大易數字是字根，空白選第一個'), text='四', candidates=[])
    b.press("'", '['); b.expect(step('大易沒有組字時單按打標點'), text='，。', candidates=[])
    b.press('=', ','); b.expect(step('大易符號'), preedit='=,', candidates=['，', '、'])
    b.press('Escape'); b.expect(step('大易 Esc 清掉'), candidates=[])
    b.press('=', 'Tab'); b.expect(step('大易按 = 再按 Tab 開 Emoji 選單'), candidates=['=', '😀'])
    b.press("'"); b.expect(step("Emoji 選單用 ' 選第二個"), text='😀', candidates=[])
    b.press('=', 'Tab', 'Escape', 'Tab'); b.expect(step('Emoji 選單按 Esc 關掉，不留下 ='), passed=['Tab'], candidates=[])
    b.press('=', 'BackTab'); b.expect(step('大易按 = 再按 Shift＋Tab 開符號選單'), candidates=['，', '、'])
    b.press('Backspace', 'd', 'j', 'Space'); b.expect(step('符號選單按退格關掉，接著打字'), text='明', candidates=[])


def switching(b, other, step, left='我'):
    """換輸入法、換輸入框時送出打完的字，之後照新的種類打。left 是倉頡碼還沒選字就換走時送出的字。"""
    b.use('0c-cangjie'); b.press('h', 'q', 'i')
    b.use('0c-quick'); b.expect(step('倉頡換速成'), text=left, candidates=[])
    b.press('d', 'p'); b.expect(step('換成速成'), preedit='想')
    b.use('zuin'); b.expect(step('速成換注音時送字'), text='想', candidates=[])
    b.press('j'); b.expect(step('換成注音'), preedit='ㄨ')
    b.press('Escape'); b.expect(step('注音 Esc'), candidates=[])
    b.use('0c-cangjie'); b.press('h', 'q', 'i')
    other.focus(); other.use('0c-cangjie')
    other.press('d', 'u', 'p', 'Space'); other.expect(step('另一個輸入框'), text='想', candidates=[])
    b.focus(); b.text, b.passed = '', []
    b.press('a', 'Escape'); b.expect(step('回到第一個輸入框'), candidates=[])


def no_table(b, step):
    """還沒匯入碼表：按鍵放行，每次切過來在輸入框旁說明一次，過幾秒收掉。"""
    for im, name in (('0c-lingmi', '靈米'), ('0c-table', '靈犀自訂碼表')):
        b.use(im)
        b.press('a', 'Space', '1', 'Enter'); b.expect(step(f'{name}沒有碼表時放行'), passed=['a', 'Space', '1', 'Enter'], candidates=[])
        if b.aux != name + '沒有可用的碼表，請到「靈犀字根設定」匯入':
            raise RuntimeError(f'說明是 {b.aux!r}')
        pump(4.5)
        b.press('b'); b.expect(step(f'{name}的說明收掉後不再出現'), passed=['b'], candidates=[])
        if b.aux:
            raise RuntimeError(f'還留著 {b.aux!r}')
    b.use('0c-cangjie'); b.use('0c-lingmi'); b.press('a')
    if not b.aux.startswith('靈米沒有'):
        raise RuntimeError(f'再切過來沒有說明：{b.aux!r}')
    b.use('0c-cangjie'); b.passed = []
    b.press('h', 'q', 'i', 'Space'); b.expect(step('換回倉頡照常'), text='我', candidates=[])
    if b.aux:
        raise RuntimeError(f'換回倉頡還留著 {b.aux!r}')


def main():
    report = {'passed': False, 'checks': []}

    def step(name):
        report['checks'].append(name)
        return name
    try:
        wait_for_fcitx()
        box, other = Box('zigen_probe'), Box('zigen_probe_other')
        box.focus()
        cangjie(box, step)
        array(box, step)
        dayi(box, step)
        quick(box, step)
        switching(box, other, step)
        no_table(box, step)
        report['passed'] = True
    finally:
        print(json.dumps(report, ensure_ascii=False, indent=1))
    return 0


if __name__ == '__main__':
    sys.exit(main())
