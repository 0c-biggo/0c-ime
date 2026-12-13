#!/usr/bin/env python3
"""靈犀注音（0c）Linux 套件的 install.py：把動作轉給同套件的 bin/0c-update bundle（#412）。

0c-install-shim: 1

安裝工具已改寫進 0c-update（internal/linuxinstall），使用者端不需要 python3：直接執行 bin/0c-update bundle install。
這支檔案只為兩種呼叫者保留：0.2.18 以前的 0c-update 更新時執行新套件的 python3 install.py install（帶 ZC_UPDATER=1
等環境變數），回復、移除時執行安裝目錄的 tools/install.py；以及照舊文件手動執行的人。參數與以前相同，原樣轉交，
環境變數、輸出與結束碼都由 0c-update 決定（以 exec 取代這個行程）。上面那行標記讓新版的 0c-update 認出這是薄殼。
"""

import argparse
import os
from pathlib import Path
import sys

ACTIONS = ("check", "install", "rollback", "restore-user", "uninstall")


def updater(here):
    """同一版的 0c-update：套件裡的 bin/0c-update；安裝後的 ~/.local/share/zuin/tools/install.py 用家目錄裡的
    ~/.local/bin/0c-update（同一次安裝放的），沒有時退到排程用的穩定副本。"""
    candidates = [here / "bin" / "0c-update"]
    if here.name == "tools" and here.parent.name == "zuin":
        home = here.parents[3]
        candidates += [home / ".local/bin/0c-update", home / ".local/share/zuin/bin/0c-update"]
    for candidate in candidates:
        if candidate.is_file() and os.access(str(candidate), os.X_OK):
            return candidate
    return None


def command(argv, here):
    parser = argparse.ArgumentParser(description="靈犀注音（0c）Linux 安裝工具；實際工作由 bin/0c-update bundle 完成")
    parser.add_argument("action", choices=ACTIONS)
    parser.add_argument("--backup", help="安裝時顯示的套件備份目錄")
    parser.add_argument("--restore-user", action="store_true",
                        help="rollback 時一併還原該次安裝前保存的個人詞庫；目前的詞庫另存一份")
    parser.add_argument("--home", help="安裝家目錄，預設為目前使用者")
    parser.add_argument("--bundle", help="要驗證及安裝的套件目錄；可用新版安裝工具處理舊套件")
    args = parser.parse_args(argv)
    exe = updater(here)
    if exe is None:
        raise ValueError(f"找不到同一版的 0c-update（{here / 'bin/0c-update'}）")
    bundle = Path(args.bundle).resolve() if args.bundle else here
    result = [str(exe), "bundle", args.action, "--bundle", str(bundle)]
    if args.backup:
        result += ["--backup", args.backup]
    if args.restore_user:
        result.append("--restore-user")
    if args.home:
        result += ["--home", args.home]
    return result


def main():
    try:
        argv = command(sys.argv[1:], Path(__file__).resolve().parent)
        os.execv(argv[0], argv)
    except (OSError, ValueError) as error:
        print(f"安裝工具無法執行：{error}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
