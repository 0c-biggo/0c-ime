#!/usr/bin/env python3
"""在真的 ibus-daemon 裡以按鍵走過倉頡與速成的規則，規則清單與 Fcitx5 外殼共用。由 zigen_test.sh 執行。"""
import json
import pathlib
import sys
import time

import gi
gi.require_version('IBus', '1.0')
from gi.repository import GLib, IBus

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[2] / 'linux-fcitx5/test'))
import zigen_probe as rules

ENGINES = {'zuin': '0c'}  # Fcitx5 的注音 ID → IBus 的 engine 名稱；倉頡與速成兩邊相同


def pump(seconds=.08):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        while GLib.MainContext.default().iteration(False):
            pass
        time.sleep(.005)


class Box:
    """一個輸入欄位，介面同 zigen_probe.Box。"""
    focused = None
    expect = rules.Box.expect

    def __init__(self, name):
        self.ctx = bus.create_input_context(name)
        self.preedit, self.candidates, self.highlight, self.text, self.passed, self.mode, self.aux = '', [], -1, '', [], '', ''
        for signal, handler in (('commit-text', self._commit), ('update-preedit-text', self._preedit), ('hide-preedit-text', self._hide),
                                ('update-lookup-table', self._table), ('hide-lookup-table', self._hide_table),
                                ('update-auxiliary-text', self._aux), ('hide-auxiliary-text', self._hide_aux),
                                ('register-properties', self._props), ('update-property', self._prop)):
            self.ctx.connect(signal, handler)
        self.ctx.set_capabilities(IBus.Capabilite.PREEDIT_TEXT | IBus.Capabilite.AUXILIARY_TEXT | IBus.Capabilite.LOOKUP_TABLE
                                  | IBus.Capabilite.FOCUS | IBus.Capabilite.PROPERTY)
        self.focus()

    def _commit(self, ctx, text):
        self.text += text.get_text()

    def _preedit(self, ctx, text, cursor, visible):
        self.preedit = text.get_text() if visible else ''

    def _hide(self, ctx):
        self.preedit = ''

    def _table(self, ctx, table, visible):
        self.candidates, self.highlight = [], table.get_cursor_pos() if table.is_cursor_visible() else -1
        for i in range(table.get_number_of_candidates() if visible else 0):
            self.candidates.append(' '.join(table.get_candidate(i).get_text().split()))

    def _hide_table(self, ctx):
        self.candidates = []

    def _aux(self, ctx, text, visible):
        self.aux = text.get_text() if visible else ''

    def _hide_aux(self, ctx):
        self.aux = ''

    def _props(self, ctx, props):
        i = 0
        while (p := props.get(i)) is not None:
            self._prop(ctx, p)
            i += 1

    def _prop(self, ctx, prop):
        if prop.get_key() == 'InputMode':
            self.mode = prop.get_label().get_text()

    def focus(self):
        if Box.focused:
            Box.focused.ctx.focus_out()
            pump()
        Box.focused = self
        self.ctx.focus_in()
        pump()

    def use(self, im):
        name = ENGINES.get(im, im)
        bus.set_global_engine(name)  # 同 GNOME：所有輸入框共用目前的 engine
        for _ in range(50):
            pump()
            desc = self.ctx.get_engine()
            if desc and desc.get_name() == name:
                return
        raise RuntimeError(f'切不到 {name}')

    def press(self, *names):
        for name in names:
            sym = rules.KEYS.get(name) or ord(name)
            for release in (0, IBus.ModifierType.RELEASE_MASK):
                state = release | (IBus.ModifierType.SHIFT_MASK if release and name == 'Shift_R' or name == 'BackTab' else 0)
                if not self.ctx.process_key_event(sym, 0, state) and not release:
                    self.passed.append(name)
        pump(.04)


def unavailable(b, step):
    """資料包沒有字根詞庫：按鍵放行、寫「無法使用」；注音照常。"""
    for im, name in (('0c-cangjie', '倉頡'), ('0c-quick', '速成')):
        b.use(im)
        b.press('h', 'q', 'i'); b.expect(step(f'{name}缺詞庫時放行'), passed=['h', 'q', 'i'], candidates=[])
        if b.mode != name + '無法使用':
            raise RuntimeError(f'頂列是 {b.mode!r}')
    b.use('zuin'); b.press('j'); b.expect(step('注音照常'), preedit='ㄨ')


def main():
    report = {'passed': False, 'checks': []}

    def step(name):
        report['checks'].append(name)
        return name
    try:
        names = {e.get_name(): e.get_longname() for e in bus.list_engines()}
        for engine, name in (('0c-cangjie', '靈犀倉頡'), ('0c-quick', '靈犀速成'), ('0c-array', '靈犀行列'), ('0c-dayi', '靈犀大易'), ('0c-lingmi', '靈米'), ('0c-table', '靈犀自訂碼表')):
            if names.get(step(engine)) != name:
                raise RuntimeError(f'IBus 列出的 {engine} 是 {names.get(engine)!r}')
        box, other = Box('zigen_probe'), Box('zigen_probe_other')
        box.focus()
        if sys.argv[1:] == ['unavailable']:
            unavailable(box, step)
        else:
            rules.cangjie(box, step)
            if not box.mode.startswith('倉頡'):
                raise RuntimeError(f'頂列是 {box.mode!r}')
            rules.quick(box, step)
            rules.array(box, step)
            rules.dayi(box, step)
            # 倉頡的組字區是碼，不是字；IBus 失焦時只能原樣送出或清掉，所以清掉（preeditMode）。
            rules.switching(box, other, step, left='')
            rules.no_table(box, step)
            box.use('0c-table'); box.press('a')
            if box.mode != '靈犀自訂碼表沒有可用的碼表，請到「靈犀字根設定」匯入':
                raise RuntimeError(f'頂列是 {box.mode!r}')
        report['passed'] = True
    finally:
        print(json.dumps(report, ensure_ascii=False, indent=1))


bus = IBus.Bus()


def connect():
    """等 ibus-daemon 起來。"""
    global bus
    for _ in range(100):
        if bus.is_connected():
            return
        time.sleep(.1)
        bus = IBus.Bus()
    raise RuntimeError('連不上 ibus-daemon')


if __name__ == '__main__':
    connect()
    main()
