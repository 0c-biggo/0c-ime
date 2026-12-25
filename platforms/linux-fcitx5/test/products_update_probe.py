#!/usr/bin/env python3
"""靈犀字根換新版時，靈犀注音與正在打的字都不受影響。由 products_test.sh 執行，Fcitx5 裡已載入兩套外殼。

用法：products_update_probe.py <目錄>。目錄裡有 1.tar.gz（新版）、2.tar.gz（引擎版本不符的故障版）與測試金鑰簽的
1.json、2.json；靈犀字根的套件都以 --e2etest 建置。
"""
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import time

from gi.repository import GLib

from shift_release_probe import call, wait_for_fcitx
from zigen_probe import Box

BASE = Path.home() / '.local/share/0c-zigen'
STATE = BASE / 'update/state.json'


def status(product):
    """外殼的組字保護回報：版本，以及現在能不能重啟 Fcitx5。"""
    name = f'org.biggo.{product}.Update'
    return json.loads(call(name, '/update', name + '1', 'Status', None, '(s)').unpack()[0])


def stage(root, serial):
    archive = root / f'{serial}.tar.gz'
    with tarfile.open(archive) as t:
        release = json.load(t.extractfile(next(m for m in t if m.name.endswith('/release.json'))))
    now = datetime.now(timezone.utc)
    STATE.parent.mkdir(exist_ok=True)
    STATE.write_text(json.dumps({
        'schema': 1, 'install_id': 'products-test', 'mode': 'auto', 'stage': 'prepared', 'feed': f'https://127.0.0.1:8443/{serial}.json',
        'last_check': now.isoformat(), 'next_check': (now + timedelta(hours=1)).isoformat(), 'download': str(archive),
        'prepared_at': '2026-10-03T00:00:00Z', 'test': {'idle_needed': '2s'},
        'target': {'version': release['version'], 'kind': 'shell', 'url': f'https://127.0.0.1:8443/{serial}.tar.gz',
                   'sha256': hashlib.sha256(archive.read_bytes()).hexdigest(), 'size': archive.stat().st_size}}))
    return release['version']


def finish():
    out = subprocess.run([str(Path.home() / '.local/bin/0c-zigen-update'), 'finish'], capture_output=True, text=True, timeout=60)
    return json.loads(STATE.read_text()), out.stdout + out.stderr


def pid(name):
    return subprocess.run(['pgrep', '-x', name], capture_output=True, text=True).stdout.split()


def main():
    root, checks = Path(sys.argv[1]), []

    def check(ok, name, *detail):
        if not ok:
            raise RuntimeError(f'{name}：{detail}')
        checks.append(name)

    wait_for_fcitx()
    old, fcitx = status('zigen')['version'], pid('fcitx5')
    new = stage(root, 1)
    box = Box('products_update')
    # 兩套外殼都要看到對方正在組字，才不會在別人打到一半時重啟 Fcitx5。
    for im, keys, end, want in (('zuin', 'su3', 'Enter', '你'), ('0c-cangjie', 'hqi', 'Space', '我')):
        box.use(im)
        box.press(*keys)
        shown = box.preedit
        check(status('ime')['busy'] and status('zigen')['busy'], f'{im} 組字時兩套外殼都回報忙碌')
        state, out = finish()
        check((state.get('blocked') or {}).get('reason') == 'engine_busy' and pid('fcitx5') == fcitx, f'{im} 組字時不更新', state, out)
        check(box.preedit == shown and not box.text, f'{im} 的組字沒有動', box.preedit, box.text)
        box.press(end)
        check(box.text == want, f'{im} 照常送出', box.text)
        box.text = ''
    ime = status('ime')['version']

    def settled(version, stage_name, what):
        wait_for_fcitx()
        check(state['stage'] == stage_name, what, state, out)
        check(status('zigen')['version'] == version, what + '：靈犀字根是 ' + version, status('zigen'))
        check(status('ime')['version'] == ime, what + '：靈犀注音還是 ' + ime)
        Box.focused = None  # 舊的輸入框隨舊的 Fcitx5 消失
        fresh = Box('products_after_update')
        for im, keys, want in (('0c-cangjie', ('h', 'q', 'i', 'Space'), '我'), ('0c-quick', ('h', 'i', 'Enter'), '的'), ('zuin', ('j', 'i', '3', 'Enter'), '我')):
            fresh.use(im)
            fresh.press(*keys)
            check(fresh.text == want, f'{what}：{im} 打得出字', fresh.text, fresh.preedit)
            fresh.text = ''

    time.sleep(1)
    state, out = finish()
    check(pid('fcitx5') != fcitx, 'Fcitx5 換成新的行程，不必登出')
    settled(new, 'active', '更新')
    bad = stage(root, 2)
    time.sleep(1)
    state, out = finish()
    settled(new, 'failed', '故障版')
    check(bad in state.get('failed', []), '故障版不再重試', state)
    print(json.dumps({'from': old, 'to': new, 'bad': bad, 'checks': checks}, ensure_ascii=False, indent=1))


if __name__ == '__main__':
    main()
