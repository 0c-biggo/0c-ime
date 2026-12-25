#!/usr/bin/env python3
"""用真的套件與字典，確認裝著的靈犀注音、靈犀字根各自打得出字。由 products_test.sh 執行。

用法：products_probe.py <輸入法 ID>=<按鍵>=<應送出的字>…，例如 zuin=ji3=我、0c-cangjie=hqi=我。
"""
import json
import subprocess
import sys

from shift_release_probe import wait_for_fcitx
from zigen_probe import Box


def main():
    wait_for_fcitx()
    box, got = Box('products_probe'), {}
    for case in sys.argv[1:]:
        im, keys, want = case.split('=')
        box.use(im)
        box.press(*keys, *(['Space'] if im == '0c-cangjie' else ['Enter']))
        got[im] = box.text
        if box.text != want or box.passed:
            raise RuntimeError(f'{im} 打 {keys}：送出 {box.text!r}、放行 {box.passed}，應為 {want!r}；組字 {box.preedit!r}')
        box.text = ''
    pid = subprocess.run(['pgrep', '-x', 'fcitx5'], capture_output=True, text=True).stdout.split()[0]
    with open(f'/proc/{pid}/maps') as maps:
        shells = sorted({line.split('/')[-1].strip() for line in maps if '/lib0c' in line})
    engines = sorted(subprocess.run(['ps', '-eo', 'comm='], capture_output=True, text=True).stdout.split())
    print(json.dumps({'typed': got, 'shells': shells, 'engines': [e for e in engines if e.startswith('0c')]}, ensure_ascii=False))


if __name__ == '__main__':
    main()
