"""Linux 套件的檔案配置與桌面設定輔助（開發與打包用）。

使用者端的安裝、更新、回復與移除在 0c-update（internal/linuxinstall，#412），不再用 Python。這裡留下的是
打包（digest、regular、verify）與 make upgrade（從原始碼更新自己的桌面）共用的部分：套件的檔案配置與 Kimpanel、
狀態圖示、addon 設定的處理。兩邊的配置要一致：改這裡的常數或規則時，internal/linuxinstall 也要跟著改。
"""

import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import stat
import subprocess
import sys


# 安裝工具自己的目錄。整個目錄連到別處可以（#250），裡面的項目不行：更新與回復靠同一個檔案系統上的改名
# （神經模型、核心版本目錄），清理舊備份會刪內容（#179），連到別處就不成立。
MANAGED_DIR = Path(".local/share/zuin")

PAYLOAD = {
    "bin/0c-update": ".local/bin/0c-update",
    "install.py": ".local/share/zuin/tools/install.py",
    "bin/0c-server": ".local/bin/0c-server",
    "bin/0c-trace": ".local/bin/0c-trace",
    "lib/lib0c.so": ".local/lib/fcitx5/lib0c.so",
    "config/0c-addon.conf": ".local/share/fcitx5/addon/0c.conf",
    # The file name is the Fcitx input method ID saved in each user's profile; keep it.
    "config/0c-im.conf": ".local/share/fcitx5/inputmethod/zuin.conf",
    **{f"data/{name}": f".local/share/zuin/data/{name}" for name in
       ("lexicon.bin", "lm.bin", "manifest.json", "NOTICE.txt", "report.txt")},
}
# 選用的檔案：套件有才安裝。舊的安裝紀錄沒有它們，所以不算回復時必備的檔案（rollback 的 required）；
# 套件沒帶時，移除先前安裝的舊版（回復時放回），不留下沒人更新、收據也沒記錄的檔案。
STATUS_ICONS = {f"icons/{name}.svg": f".local/share/icons/hicolor/scalable/status/{name}.svg"
                for name in ("0c-zhuyin", "0c-english")}
# 舊套件曾附單色圖。新版不再附，避免 Kimpanel 優先選它而失去綠底；
# 保留舊檔的交易路徑，才能清除、降版及回復舊套件。
LEGACY_STATUS_ICONS = {f"icons/{name}-symbolic.svg": f".local/share/icons/hicolor/scalable/status/{name}-symbolic.svg"
                       for name in ("0c-zhuyin", "0c-english")}
ICON_THEME = ".local/share/icons/hicolor"
APPLICATIONS = ".local/share/applications"
CLASSIC_UI = ".config/fcitx5/conf/classicui.conf"
UI_CONFIGS = (CLASSIC_UI, ".config/fcitx5/conf/kimpanel.conf")
KIMPANEL_INDICATOR = ".local/share/gnome-shell/extensions/kimpanel@kde.org/indicator.js"
KIMPANEL_SPACING = "config/kimpanel-spacing.js"
KIMPANEL_RECORD = ".local/share/0c/gnome/kimpanel-spacing.json"
KIMPANEL_START = "        // BEGIN 0c compact brand icons\n"
KIMPANEL_END = "        // END 0c compact brand icons\n"
KIMPANEL_HOOK = "    _setIcon(property) {\n"


def kimpanel_block(content):
    if content.count(KIMPANEL_START) != 1 or content.count(KIMPANEL_END) != 1:
        return None
    start = content.index(KIMPANEL_START)
    end = content.index(KIMPANEL_END) + len(KIMPANEL_END)
    return content[start:end] if end > start else None


def kimpanel_record(snippet):
    payload = snippet.encode("utf-8") if isinstance(snippet, str) else snippet
    return (json.dumps({"schema": 1, "snippet_sha256": hashlib.sha256(payload).hexdigest()},
                       indent=2) + "\n").encode("utf-8")


def kimpanel_spacing_changes(home, snippet, enabled=True):
    """Only patch the recognized per-user Kimpanel hook; unknown versions are left intact."""
    if snippet is None:
        return []
    path = destination(home, KIMPANEL_INDICATOR)
    if not path.is_file():
        return []
    content = path.read_bytes().decode("utf-8")
    old = kimpanel_block(content)
    block = KIMPANEL_START + "".join("        " + line + "\n" for line in snippet.splitlines()) + KIMPANEL_END
    if not enabled:
        return [(path, content.replace(block, "", 1).encode("utf-8"))] if old == block else []
    if old == block:
        return []
    # Do not overwrite an edited patch or guess at a different extension's implementation.
    if old is not None or "0c compact brand icons" in content or content.count(KIMPANEL_HOOK) != 1:
        print("警告：Kimpanel 結構或既有留白修正已變更，保留原檔。", file=sys.stderr)
        return []
    if "this.mainIcon" not in content or "property.icon" not in content:
        return []
    return [(path, content.replace(KIMPANEL_HOOK, KIMPANEL_HOOK + block, 1).encode("utf-8"))]


def with_text_icon_preference(content, value):
    """只修改頂層圖示偏好；保留其他設定、區段、註解及換行。None 表示移除。"""
    lines = content.splitlines(keepends=True)
    output, found, root = [], False, True
    newline = "\r\n" if "\r\n" in content else "\n"
    for line in lines:
        if root and line.lstrip().startswith("["):
            if not found and value is not None:
                output.append(f"PreferTextIcon={value}{newline}")
                found = True
            root = False
        if root and re.match(r"\s*PreferTextIcon\s*=", line):
            found = True
            if value is not None:
                ending = "\r\n" if line.endswith("\r\n") else "\n" if line.endswith("\n") else ""
                output.append(f"PreferTextIcon={value}{ending}")
        else:
            output.append(line)
    if not found and value is not None:
        if output and not output[-1].endswith(("\n", "\r")):
            output[-1] += newline
        output.append(f"PreferTextIcon={value}{newline}")
    return "".join(output)


def status_icon_config_changes(home):
    changes = []
    for relative in UI_CONFIGS:
        path = destination(home, relative)
        before = path.read_bytes() if path.exists() else b""
        after = with_text_icon_preference(before.decode("utf-8"), "False").encode("utf-8")
        if before != after:
            changes.append((path, after))
    return changes


OPTIONAL = {"bin/0c-settings": ".local/bin/0c-settings",
            "bin/0c-ibus": ".local/bin/0c-ibus",
            # 只支援 stdio 的 AI 工具用的轉接（#126）；路徑不隨版本變動，設定程式把它填進範例。
            "bin/0c-mcp": ".local/bin/0c-mcp",
            KIMPANEL_SPACING: ".local/share/0c/gnome/kimpanel-spacing.js",
            **STATUS_ICONS,
            **LEGACY_STATUS_ICONS,
            **{f"data/english/{name}": f".local/share/zuin/data/english/{name}"
               for name in ("words.bin", "bigram.bin", "manifest.json", "NOTICE.txt")}}
# 英文資料包要嘛三個檔都在、要嘛都不在；詞頻包（格式 2，#358）另有 bigram.bin，只能跟著這三個檔一起出現。
ENGLISH_REQUIRED = {f"data/english/{name}" for name in ("words.bin", "manifest.json", "NOTICE.txt")}
# Fcitx5 外殼的 addon 設定：安裝時把 Library 改寫成家目錄裡 lib0c 的絕對路徑（見 addon_conf）。
ADDON_CONF = "config/0c-addon.conf"
ADDON_LIBRARY = ".local/lib/fcitx5/lib0c"  # Fcitx5 自己補上 .so
# 0.1.0-dev.59 以前寫入的 addon 搜尋路徑。新版不需要；安裝時只移除舊版寫的設定（見 addon_env_cleanup）。
ADDON_ENV = ".config/environment.d/90-0c.conf"
OLD_ADDON_ENV_COMMENTS = ("# 讓 Fcitx 5 在使用者目錄找", "# 靈犀注音 Fcitx5 外殼路徑")
# 各發行版的 Fcitx5 系統 addon 目錄：/usr/lib/<多架構>/fcitx5、/usr/lib64/fcitx5、/usr/lib/fcitx5 等。
SYSTEM_ADDON_DIR = re.compile(r"/(usr/)?(local/)?lib[^/:]*(/[^/:]+)?/fcitx5")


def addon_conf(content, home):
    """addon 設定的 Library 改成家目錄裡外殼的絕對路徑，Fcitx5 不必設定 FCITX_ADDON_DIRS 就找得到。

    相對的 Library 只在 FCITX_ADDON_DIRS（未設定時是編譯時的系統目錄）裡找；絕對路徑則直接載入：
    5.1.7～5.1.12 的 StandardPath::locateAll 先判斷 isAbsolutePath，5.1.13 起 StandardPaths 的
    scanDirectories 遇到絕對路徑只看它本身。原本的 FCITX_ADDON_DIRS 寫的是建置機的系統目錄，在 Fedora
    等發行版會讓 Fcitx5 連自己的 addon 都找不到（#92）；D-Bus 啟動的 Fcitx5 也拿不到登入環境的變數（#93）。
    """
    library = str(home / ADDON_LIBRARY)
    # Fcitx5 的 Library 以分號分隔多個函式庫，設定值的反斜線、引號與前後空白另有意義。
    if any(c in library for c in ';"\\\n\r') or library != library.strip():
        raise ValueError(f"家目錄路徑含有 Fcitx5 設定無法表示的字元：{home}")
    lines = content.decode("utf-8").splitlines(keepends=True)
    found = [i for i, line in enumerate(lines) if re.match(r"\s*Library\s*=", line)]
    if len(found) != 1:
        raise ValueError("外殼的 addon 設定應有一行 Library")
    line = lines[found[0]]
    lines[found[0]] = f"Library={library}" + line[len(line.rstrip("\r\n")):]
    return "".join(lines).encode("utf-8")


def user_addon_dirs(home):
    """FCITX_ADDON_DIRS 裡指向家目錄外殼目錄的寫法。家目錄可能是符號連結（例如 Fedora Silverblue 的 /home → /var/home），兩種都認。"""
    return {"${HOME}/.local/lib/fcitx5", "$HOME/.local/lib/fcitx5", str(home / ".local/lib/fcitx5"),
            str(home.resolve() / ".local/lib/fcitx5")}


def addon_dirs_parts(value):
    return [part.rstrip("/") or part for part in value.strip().strip("\"'").split(":") if part]


def obsolete_addon_dirs(value, home):
    """FCITX_ADDON_DIRS 是舊版安裝器寫的（外殼的使用者目錄加上系統 addon 目錄），不是使用者自己加的目錄。"""
    user = user_addon_dirs(home)
    parts = addon_dirs_parts(value)
    return any(part in user for part in parts) and all(part in user or SYSTEM_ADDON_DIR.fullmatch(part) for part in parts)


def addon_env_cleanup(content, home):
    """移除舊版寫入的 FCITX_ADDON_DIRS 與它的註解；使用者自己的其他設定（含自訂 addon 目錄）保留。"""
    lines = content.splitlines(keepends=True)

    def ours(line):
        key, sep, value = line.strip().removeprefix("export ").partition("=")
        return bool(sep) and key.strip() == "FCITX_ADDON_DIRS" and obsolete_addon_dirs(value, home)

    if not any(ours(line) for line in lines):
        return content
    return "".join(line for line in lines if not ours(line) and not line.lstrip().startswith(OLD_ADDON_ENV_COMMENTS))


def addon_env_change(home):
    """舊版的 90-0c.conf 要怎麼處理：(路徑, 新內容)，只剩空行與註解時新內容為 None（移除）；不必改時回傳 None。"""
    path = destination(home, ADDON_ENV)
    if not path.is_file():
        return None
    content = path.read_bytes().decode("utf-8", errors="surrogateescape")
    cleaned = addon_env_cleanup(content, home)
    if cleaned == content:
        return None
    if all(not line.strip() or line.lstrip().startswith("#") for line in cleaned.splitlines()):
        return path, None
    return path, cleaned.encode("utf-8", errors="surrogateescape")


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


def regular(path):
    if path.is_symlink() or not path.is_file():
        raise ValueError(f"需要一般檔案：{path}")
    return path


def verify(bundle):
    release = json.loads(regular(bundle / "release.json").read_text())
    if release.get("schema") != 1 or release.get("product") != "0c":
        raise ValueError("不支援的套件格式")
    files = release.get("files", {})
    if not (set(PAYLOAD) | {"install.py"}).issubset(files):
        raise ValueError("套件缺少必要檔案")
    english = {name for name in OPTIONAL if name.startswith("data/english/")}
    if english.intersection(files) and not ENGLISH_REQUIRED.issubset(files):
        raise ValueError("英文資料包缺少必要檔案")
    if (STATUS_ICONS.keys() | LEGACY_STATUS_ICONS.keys()) & files.keys() and not STATUS_ICONS.keys() <= files.keys():
        raise ValueError("狀態圖示缺少注音或英文檔案")
    if LEGACY_STATUS_ICONS.keys() & files.keys() and not LEGACY_STATUS_ICONS.keys() <= files.keys():
        raise ValueError("舊版單色狀態圖示缺少注音或英文檔案")
    if KIMPANEL_SPACING in files and not STATUS_ICONS.keys() <= files.keys():
        raise ValueError("Kimpanel 留白修正需要注音與英文狀態圖示")
    for name, expected in files.items():
        relative = Path(name)
        if relative.is_absolute() or ".." in relative.parts:
            raise ValueError("套件含不安全的檔案路徑")
        path = bundle / relative
        if any(parent.is_symlink() for parent in path.parents if parent != bundle.parent):
            raise ValueError("套件不接受符號連結目錄")
        if digest(regular(path)) != expected:
            raise ValueError(f"套件雜湊不符：{name}")
    return release


def user_processes(names):
    """目前使用者名為 names 之一、尚未結束的行程：[(名稱, /proc/PID)]。"""
    found = []
    for proc in Path("/proc").iterdir():
        if not proc.name.isdigit():
            continue
        try:
            if proc.stat().st_uid != os.getuid():
                continue
            # 已退出但尚未收屍的行程不再讀取套件；不把 zombie 當成正在使用。
            if (proc / "stat").read_text().rpartition(") ")[2].startswith("Z "):
                continue
            name = (proc / "comm").read_text().strip()
            if name in names:
                found.append((name, proc))
        except (FileNotFoundError, ProcessLookupError, PermissionError):
            pass
    return found


def system_addon_dir(run=subprocess.run):
    """這台電腦 Fcitx5 的系統 addon 目錄：fcitx5 實際連結的 libFcitx5Core 旁的 fcitx5/。

    Debian 系是 /usr/lib/<多架構>/fcitx5，Fedora、openSUSE 是 /usr/lib64/fcitx5，Arch 是 /usr/lib/fcitx5；
    找不到或目錄裡沒有 addon 時回傳 None。
    """
    fcitx = shutil.which("fcitx5")
    if not fcitx:
        return None
    try:
        out = run(["ldd", fcitx], capture_output=True, text=True, timeout=10).stdout
    except (OSError, subprocess.SubprocessError):
        return None
    for line in out.splitlines():
        name, sep, rest = line.partition("=>")
        if sep and name.strip().startswith("libFcitx5Core.so"):
            library = rest.split("(")[0].strip()
            candidate = Path(os.path.realpath(library)).parent / "fcitx5"
            if library.startswith("/") and any(candidate.glob("*.so")):
                return candidate
    return None


def environ(proc):
    try:
        pairs = (proc / "environ").read_bytes().split(b"\0")
    except (FileNotFoundError, ProcessLookupError, PermissionError):
        return {}
    return dict(os.fsdecode(pair).split("=", 1) for pair in pairs if b"=" in pair)


def systemd_addon_dirs(run=subprocess.run):
    """systemd 使用者管理員環境裡的 FCITX_ADDON_DIRS；沒有設定或查不到時為 None。"""
    try:
        shown = run(["systemctl", "--user", "show-environment"], capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return None
    for line in shown.stdout.splitlines():
        key, _, value = line.partition("=")
        if key == "FCITX_ADDON_DIRS":
            return value
    return None


def clear_session_addon_dirs(home, stale=False, run=subprocess.run):
    """登入中的 systemd 使用者管理員與 D-Bus 若還帶著舊版寫的 FCITX_ADDON_DIRS，一併清掉。

    environment.d 只在使用者管理員啟動時讀取。管理員與 D-Bus 可能跨登出存活（#93），刪掉檔案後，下次由
    D-Bus 啟動的 Fcitx5 仍會拿到舊值；舊值的系統目錄是建置機的，在 Fedora 等發行版會讓 Fcitx5 找不到自己的
    addon（#92）。dbus-daemon 的啟動環境刪不掉變數，改設成這台電腦的系統 addon 目錄，與沒有設定時相同；
    dbus-broker 把它轉給 systemd，所以之後再從 systemd 拿掉。stale：這次安裝移除了舊版的 90-0c.conf，
    工作階段很可能載入過它（D-Bus 的啟動環境讀不到，只能這樣推斷）。
    只處理安裝給目前使用者的情況；沒有桌面工作階段時什麼都不做。
    """
    if home.resolve() != Path.home().resolve():
        return False
    managed = obsolete_addon_dirs(systemd_addon_dirs(run) or "", home)
    stale = stale or managed or any(obsolete_addon_dirs(environ(proc).get("FCITX_ADDON_DIRS", ""), home)
                                    for _, proc in user_processes(("fcitx5",)))
    if not stale:
        return False
    system = system_addon_dir(run)
    try:
        if system and shutil.which("dbus-update-activation-environment"):
            run(["dbus-update-activation-environment", f"FCITX_ADDON_DIRS={system}"], capture_output=True, timeout=10)
        current = systemd_addon_dirs(run)
        if current is not None and (obsolete_addon_dirs(current, home) or current == str(system)):
            run(["systemctl", "--user", "unset-environment", "FCITX_ADDON_DIRS"], capture_output=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        pass
    return True


def link_steps(link):
    """逐層解開目錄連結 link，依序回傳經過的每一層 (路徑, lstat)，含中途的連結；最後一層是實際的目錄。"""
    current, pending, steps, hops = Path(os.path.realpath(link.parent)), [link.name], [], 0
    while pending:
        part = pending.pop()
        if part == "..":
            current = current.parent
            continue
        step = current / part
        try:
            info = os.lstat(step)
        except OSError as error:
            raise ValueError(f"{link} 指向的 {step} 不存在或讀不到（{error.strerror}）；磁碟沒掛上時請先掛上") from None
        steps.append((step, info))
        if not stat.S_ISLNK(info.st_mode):
            current = step
            continue
        hops += 1
        if hops > 40:
            raise ValueError(f"{link} 經過的連結太多層")
        target = Path(os.readlink(step))
        if target.is_absolute():
            current = Path("/")
        pending.extend(reversed(target.relative_to("/").parts if target.is_absolute() else target.parts))
    return steps


def private_group(gid, uid):
    """這個群組只有 uid 一個人。Debian、Ubuntu 預設的使用者私人群組：登入後 umask 是 002，新目錄都是 775，
    群組可寫不代表別人可寫（Debian 的 OpenSSH 對 ~/.ssh 也是這樣認定，user-group-modes.patch）。"""
    import grp
    import pwd
    try:
        me = pwd.getpwuid(uid).pw_name
        members = set(grp.getgrgid(gid).gr_mem) | {user.pw_name for user in pwd.getpwall() if user.pw_gid == gid}
    except KeyError:
        return False
    return members == {me}


def check_directory_link(home, link):
    """家目錄底下的目錄連結（例如 ~/.local → /mnt/md0/me/.local，#250）只接受別人動不了的：

    - 連結本身與它指向的目錄都屬於目前使用者，指向的目錄別人不可寫；
    - 從根目錄走到那裡經過的每一層都屬於目前使用者或 root；別人可寫的上層只接受有黏著位的（/tmp），
      否則對方可以把整個目錄換掉，下一次更新就把程式裝到對方準備的地方、Fcitx5 也會載入那裡的外殼。

    「別人可寫」是其他人可寫，或群組可寫而群組裡還有別人（private_group）。
    家目錄與它的上層不檢查：安裝本來就信任它們，要檢查的是連結多帶進來的路徑。
    root 一律不接受（main 與 upgrade.py 本來就拒絕 root，這裡不留後路）。
    """
    uid = os.getuid()
    if uid == 0:
        raise ValueError(f"以 root 執行時不跟隨連結：{link}")
    steps = link_steps(link)
    real_home = Path(os.path.realpath(home))
    trusted = {real_home, *real_home.parents}
    last = len(steps) - 1
    for index, (path, info) in enumerate(steps):
        if path in trusted and index != last:
            continue
        own = index == 0 or index == last  # 連結本身與實際的目錄不接受 root 擁有：/usr/share 不是使用者的目錄
        if info.st_uid != uid and (own or info.st_uid != 0):
            raise ValueError(f"{link} 經過的 {path} 屬於其他使用者")
        if stat.S_ISLNK(info.st_mode):
            continue
        if not stat.S_ISDIR(info.st_mode):
            raise ValueError(f"{link} 指向的 {path} 不是目錄")
        writable = info.st_mode & 0o002 or (info.st_mode & 0o020 and not private_group(info.st_gid, uid))
        if writable and (index == last or not info.st_mode & stat.S_ISVTX):
            raise ValueError(f"{link} 經過的 {path} 群組或其他人可寫；請執行 chmod go-w {shlex.quote(str(path))} 後重試")


def check_target_links(home, path, follow):
    """path 本身不能是連結（連結的檔案或目錄換新時會變成一般檔案，或寫到連結指向的別處）；

    上層的目錄連結照 check_directory_link 判斷。follow=False（備份裡的檔案）一律拒絕。
    """
    if path.is_symlink():
        raise ValueError(f"安裝目標不接受符號連結：{path}")
    for part in path.parents:
        if part == home:
            break
        if not part.is_symlink():
            continue
        relative = part.relative_to(home)
        if not follow or MANAGED_DIR in relative.parents:
            raise ValueError(f"安裝目標不接受符號連結：{part}（安裝工具自己的目錄）")
        try:
            check_directory_link(home, part)
        except ValueError as error:
            raise ValueError(f"安裝目標不接受這個符號連結：{error}") from None


def destination(home, relative, follow=True):
    path = home / relative
    check_target_links(home, path, follow)
    if path.exists() and not path.is_file():
        raise ValueError(f"安裝目標不是一般檔案：{path}")
    return path


def icon_files(home):
    root = home / ICON_THEME
    if not root.is_dir() or root.is_symlink():
        return {}
    return {path.relative_to(root).as_posix(): digest(path)
            for path in root.rglob("0c-*") if path.is_file() and not path.is_symlink()}


def refresh_kde_icons(home, run=subprocess.run):
    """通知目前工作階段的 KIconLoader 重新掃描圖示目錄（#227）。

    KDE 在載入主題時記住當時存在的目錄，首次安裝才建立的 scalable/status 不會因 touch
    hicolor 被加入。使用與 KIconLoader::emitChange 相同的廣播；不啟動桌面服務、不改主題。
    安裝到別的 --home 或沒有工作階段匯流排時，不影響目前使用者的桌面。
    """
    if home.resolve() != Path.home().resolve() or not os.environ.get("DBUS_SESSION_BUS_ADDRESS"):
        return False
    try:
        if shutil.which("busctl"):
            return run(["busctl", "--user", "emit", "/KIconLoader", "org.kde.KIconLoader", "iconChanged", "i", "0"],
                       capture_output=True, timeout=3).returncode == 0
        if shutil.which("dbus-send"):
            return run(["dbus-send", "--session", "--type=signal", "/KIconLoader", "org.kde.KIconLoader.iconChanged", "int32:0"],
                       capture_output=True, timeout=3).returncode == 0
    except (OSError, subprocess.SubprocessError):
        pass  # 圖示通知失敗不應回復已成功的安裝
    return False


def refresh_icon_theme(home, before):
    """自有圖示有增刪改時，讓登入中的 GNOME Shell／KDE 重讀圖示主題。

    GNOME Shell 只在應用程式清單變動時、依 hicolor 目錄本身的時間判斷要不要重讀；只換 scalable/status
    裡的檔案，工作階段會一直沿用登入時的結果。dev.51 刪掉單色圖後，在那之前登入的桌面還照舊選它，
    黑色狀態列上就只剩看不清的暗灰「注」，要重新登入才恢復綠底。兩個目錄都更新時間，就不必重新登入。
    """
    if icon_files(home) == before:
        return False
    for relative in (ICON_THEME, APPLICATIONS):
        path = home / relative
        if path.is_dir() and not path.is_symlink():
            try:
                os.utime(path)
            except OSError:
                pass  # 只影響登入中的桌面何時換圖，不影響安裝結果
    refresh_kde_icons(home)
    return True
