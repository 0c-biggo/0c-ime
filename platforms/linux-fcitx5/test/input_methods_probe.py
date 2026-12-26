#!/usr/bin/env python3
"""0c-zigen-update input-methods 對真的 Fcitx5：列出六種、加入與移除，不動其他輸入法、順序、預設輸入法與目前的狀態。

由 shift_release_test.sh 執行：input_methods_probe.py <0c-zigen-update> live|stopped。
live 是 Fcitx5 執行中；stopped 自己在 Fcitx5 沒在執行時改 profile，再啟動它，看它讀到的清單。
"""
import json
import os
import pathlib
import subprocess
import sys
import time

from gi.repository import GLib

from shift_release_probe import call, pump, wait_for_fcitx

KINDS = ('cangjie', 'quick', 'array', 'dayi', 'lingmi', 'table')
FCITX = ('fcitx5', '--disable=xcb,xim,wayland,waylandim,classicui,kimpanel,notificationitem,virtualkeyboard')
checks = []


def controller(method, args=None, reply=None):
    return call('org.fcitx.Fcitx5', '/controller', 'org.fcitx.Fcitx.Controller1', method, args, reply)


def update(*args):
    out = subprocess.run([sys.argv[1], 'input-methods', *args], capture_output=True, text=True)
    doc = json.loads(out.stdout)
    if out.returncode or not doc['ok'] or doc['note'] or [m['kind'] for m in doc['input_methods']] != list(KINDS):
        raise RuntimeError(f'input-methods {args}：{out.stdout}{out.stderr}')
    return {m['kind'] for m in doc['input_methods'] if m['added']}


def group():
    """目前群組：預設輸入法與輸入法 ID（連同各自的鍵盤配置）。"""
    name = controller('CurrentInputMethodGroup', None, '(s)').unpack()[0]
    default = controller('FullInputMethodGroupInfo', GLib.Variant('(s)', (name,)), '(sssa{sv}a(sssssssbsa{sv}))').unpack()[1]
    items = controller('InputMethodGroupInfo', GLib.Variant('(s)', (name,)), '(sa(ss))').unpack()[1]
    return default, [im + (f'/{layout}' if layout else '') for im, layout in items]


def set_group(*items):
    name = controller('CurrentInputMethodGroup', None, '(s)').unpack()[0]
    controller('SetInputMethodGroupInfo', GLib.Variant('(ssa(ss))', (name, 'us', [tuple((i + '/').split('/')[:2]) for i in items])))
    pump()


def expect(step, added, default, items, current=None):
    pump(.3)
    got = (update(), *group())
    if got != (set(added), default, items):
        raise RuntimeError(f'{step}：（已加入、預設、清單）{got}，應為 {(set(added), default, items)}')
    if current and (im := controller('CurrentInputMethod', None, '(s)').unpack()[0]) != current:
        raise RuntimeError(f'{step}：目前輸入法是 {im}，應為 {current}')
    checks.append(step)


def live():
    from zigen_probe import Box
    wait_for_fcitx()
    known = {row[0]: row[1] for row in controller('AvailableInputMethods', None, '(a(ssssssb))').unpack()[0]}
    names = {f'0c-{kind}': known.get(f'0c-{kind}') for kind in KINDS}
    if list(names.values()) != ['靈犀倉頡', '靈犀速成', '靈犀行列', '靈犀大易', '靈米', '靈犀自訂碼表']:
        raise RuntimeError(f'Fcitx5 列出的輸入法：{names}')
    checks.append('Fcitx5 列得出六種')
    box = Box('input_methods_probe')
    all_six = ['keyboard-us', 'zuin/us', '0c-cangjie', '0c-quick', '0c-array', '0c-dayi', '0c-lingmi', '0c-table']
    set_group(*all_six)
    box.use('0c-quick')
    expect('六種都在清單', KINDS, '0c-quick', all_six, '0c-quick')
    for kind in ('array', 'dayi'):
        update('remove', kind)
    expect('移除行列、大易', ('cangjie', 'quick', 'lingmi', 'table'), '0c-quick', [im for im in all_six if im not in ('0c-array', '0c-dayi')], '0c-quick')
    for step in ('移除靈米', '再移除一次不變'):
        update('remove', 'lingmi')
        expect(step, ('cangjie', 'quick', 'table'), '0c-quick', ['keyboard-us', 'zuin/us', '0c-cangjie', '0c-quick', '0c-table'], '0c-quick')
    controller('Deactivate'); pump()
    update('remove', 'table')
    expect('停在鍵盤時移除，不切換', ('cangjie', 'quick'), '0c-quick', ['keyboard-us', 'zuin/us', '0c-cangjie', '0c-quick'], 'keyboard-us')
    update('add', 'lingmi')
    expect('加入靈米', ('cangjie', 'quick', 'lingmi'), '0c-quick', ['keyboard-us', 'zuin/us', '0c-cangjie', '0c-quick', '0c-lingmi'], 'keyboard-us')
    update('remove', 'quick')
    expect('移除預設輸入法', ('cangjie', 'lingmi'), 'zuin', ['keyboard-us', 'zuin/us', '0c-cangjie', '0c-lingmi'])
    set_group('0c-lingmi')
    update('remove', 'lingmi')
    expect('只有它時換成鍵盤', (), 'keyboard-us', ['keyboard-us'])
    set_group('keyboard-us', 'zuin', '0c-cangjie', '0c-quick') # 留給 stopped


def stopped():
    profile = pathlib.Path(os.environ['XDG_CONFIG_HOME'], 'fcitx5/profile')
    before = profile.read_text()
    for step, args, added in (('加入行列', ('add', 'array'), {'cangjie', 'quick', 'array'}), ('移除行列', ('remove', 'array'), {'cangjie', 'quick'}),
                              ('加入靈米', ('add', 'lingmi'), {'cangjie', 'quick', 'lingmi'}), ('加入自訂碼表', ('add', 'table'), {'cangjie', 'quick', 'lingmi', 'table'}),
                              ('移除靈米', ('remove', 'lingmi'), {'cangjie', 'quick', 'table'}), ('移除倉頡', ('remove', 'cangjie'), {'quick', 'table'})):
        if (got := update(*args)) != added:
            raise RuntimeError(f'沒在執行時{step}：{got}\n{profile.read_text()}')
        checks.append(f'沒在執行時{step}')
    fcitx = subprocess.Popen(FCITX, stderr=subprocess.DEVNULL)
    try:
        wait_for_fcitx()
        expect('啟動後讀到改過的清單', ('quick', 'table'), 'zuin', ['keyboard-us', 'zuin', '0c-quick', '0c-table'])
    except Exception:
        print(before, profile.read_text(), sep='\n----\n')
        raise
    finally:
        fcitx.terminate(); fcitx.wait(10)


if __name__ == '__main__':
    try:
        {'live': live, 'stopped': stopped}[sys.argv[2]]()
        print(json.dumps({'passed': True, 'checks': checks}, ensure_ascii=False, indent=1))
    except Exception:
        print(json.dumps({'passed': False, 'checks': checks}, ensure_ascii=False, indent=1))
        raise
