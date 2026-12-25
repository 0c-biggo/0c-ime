#!/usr/bin/env python3
"""在真的 ibus-daemon 裡確認靈犀注音與靈犀字根各自打得出字、更新互不影響。由 products_test.sh 執行。

用法：products_probe.py <輸入法 ID>=<按鍵>=<應送出的字>…，或 products_probe.py --update <更新目錄>。
"""
import json
from pathlib import Path
import sys
import time

import ibus_zigen_probe as ibus
from ibus_zigen_probe import Box
import products_update_probe as update
from products_update_probe import pid, stage, status

PRODUCT = {'zuin': 'ime', '0c-cangjie': 'zigen', '0c-quick': 'zigen'}
END = {'zuin': 'Enter', '0c-cangjie': 'Space', '0c-quick': 'Enter'}


def typed(box, im, keys, want):
    box.use(im)
    box.press(*keys, END[im])
    if box.text != want or box.passed:
        raise RuntimeError(f'{im} 打 {keys}：送出 {box.text!r}、放行 {box.passed}，應為 {want!r}；組字 {box.preedit!r}、狀態 {box.mode!r}')
    box.text = ''


def updates(box, root):
    checks = []

    def check(ok, name, *detail):
        if not ok:
            raise RuntimeError(f'{name}：{detail}')
        checks.append(name)

    # 靈犀字根選用中、碼還沒選字：不更新，碼還在。
    typed(box, '0c-cangjie', 'hqi', '我')
    old = status('zigen')['version']
    new = stage(root, 1)
    box.press(*'hqi')
    state, out = update.finish()
    check((state.get('blocked') or {}).get('reason') == 'engine_busy' and status('zigen')['version'] == old, '倉頡組字時不更新', state, out)
    check(box.preedit == '竹手戈' and not box.text, '倉頡的碼還在', box.preedit, box.text)
    box.press('Space')
    check(box.text == '我', '倉頡照常送出', box.text)
    box.text = ''
    time.sleep(1)
    zhuyin = pid('0c-server')
    state, out = update.finish()
    ibus.pump(1)
    check(state['stage'] == 'active' and status('zigen')['version'] == new, '更新完成', state, out)
    check(box.ctx.get_engine().get_name() == '0c-cangjie', '更新後仍是倉頡', box.ctx.get_engine().get_name())
    box.press(*'hqi', 'Space')
    check(box.text == '我', '同一個輸入框接著打', box.text, box.passed)
    box.text = ''
    typed(box, '0c-quick', 'hi', '的')

    # 靈犀注音選用中、正在組字：靈犀字根的外殼是另一個行程，換版（這裡是會退回的故障版）不碰注音。
    box.use('zuin')
    box.press(*'su3')
    shown = box.preedit
    bad = stage(root, 2)
    state, out = update.finish()
    ibus.pump(1)
    check(state['stage'] == 'failed' and bad in state.get('failed', []), '故障版退回', state, out)
    check(box.preedit == shown and not box.text and box.ctx.get_engine().get_name() == '0c', '注音的組字沒有動', box.preedit, box.text)
    box.press('Enter')
    check(box.text == '你' and pid('0c-server') == zhuyin, '注音照常送出，引擎沒有重啟', box.text)
    box.text = ''
    typed(box, '0c-cangjie', 'hqi', '我')
    check(status('zigen')['version'] == new, '退回後靈犀字根是 ' + new)
    print(json.dumps({'from': old, 'to': new, 'bad': bad, 'checks': checks}, ensure_ascii=False, indent=1))


def main():
    ibus.connect()
    box = Box('products_probe')
    if sys.argv[1] == '--update':
        updates(box, Path(sys.argv[2]))
        return
    for case in sys.argv[1:]:
        typed(box, *case.split('='))
    print(json.dumps({'typed': sys.argv[1:], 'shells': [n for n in ('0c-ibus', '0c-zigen-ibus') if pid(n)]}, ensure_ascii=False))


if __name__ == '__main__':
    main()
