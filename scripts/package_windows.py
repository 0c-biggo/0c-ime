#!/usr/bin/env python3
"""Build a Windows x64 bundle on Windows; never install, register, or upload. --product zigen builds 靈犀字根.

The bundle also carries an i686 TSF DLL at x86/0c_tsf.dll for 32-bit applications (#112); the engine,
candidate window and updater stay x64."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import zipfile

from linux_install_helpers import digest, regular
from collect_notices import collect
from package_release import (ROOT, DATA_FILES, check_licenses, copy_licenses, check_release_docs, copy_release_docs, check_data,
                             copy_neural, copy_english, prepare_shipped_data, server_smoke)
import hf_models
from products import PRODUCTS, product_option

# 內嵌 Python 的 ._pth 或 PYTHONPATH 指向另一份原始碼時，會打包出那份程式（2026-10-01 曾因沿用舊建置目錄的
# Python，把 dev.21 的程式標成新版本）。
if ROOT != Path(__file__).resolve().parents[1]:
    raise SystemExit(f"打包模組來自另一份原始碼：{ROOT}；請檢查 Python 的 ._pth 或 PYTHONPATH")

TARGET = "x86_64-pc-windows-msvc"
# 32 位元應用程式（例如 32 位元 Office、HCL Notes 12）只載入 32 位元的 TSF DLL（#112）。只建 DLL：引擎與候選窗
# 由 x64 那份經 named pipe 服務。兩個 target 的 C 執行階段都靜態連結（.cargo/config.toml）：Visual C++ 可轉散發
# 套件不一定有裝，x64 也一樣（#261）。
TARGET32 = "i686-pc-windows-msvc"
ZHUYIN = PRODUCTS["zhuyin"]


def own(name, product=ZHUYIN):
    """套件裡的檔名：0c-ui.exe 在靈犀字根是 0c-zigen-ui.exe。建置輸出一律是 0c-*，複製時改名。"""
    return name.replace("0c", product.id, 1)


def dll32(product=ZHUYIN):
    return "x86/" + own("0c_tsf.dll", product)  # 與 internal/update 的 WindowsDLL32 相同


PLATFORM = ROOT / "platforms/windows"
PE_MACHINE = {"x64": b"\x64\x86", "x86": b"\x4c\x01"}


# TSF 註冊指紋（#294）：0c_tsf.dll 匯出的 ZcRegistrationSpec 是它註冊時寫入登錄的內容（register.rs 的 registration_spec），
# 加上有沒有 32 位元 DLL 後取 SHA-256，寫進 release.json 的 tsf_registration。更新器看新舊版本的指紋相同，就以一般權限
# 只換固定路徑的 DLL，不跳 UAC；不同才以系統管理員重新註冊。
REGISTRATION_EXPORT = "ZcRegistrationSpec"
REGISTRATION_HEADER = "0c-tsf-registration "


def registration_fingerprint(spec, x86, product=ZHUYIN):
    if not spec.startswith(REGISTRATION_HEADER) or not spec.endswith("\n"):
        raise ValueError("TSF DLL 的註冊內容格式不對")
    text = spec + (f"x86 {dll32(product)}\n" if x86 else "")
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def registration_spec(dll):
    """載入建好的 x64 TSF DLL，讀它的註冊內容。DllMain 只記下模組控制代碼，ZcRegistrationSpec 不碰 COM 與登錄；
    載入的是暫存複本，釋放後才刪，簽章與打包用的檔案不會被鎖住。"""
    import ctypes
    from ctypes import wintypes
    if struct.calcsize("P") != 8:
        raise ValueError("要用 64 位元的 Python 才能載入 x64 的 TSF DLL 讀註冊內容")
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.FreeLibrary.argtypes = [wintypes.HMODULE]
    with tempfile.TemporaryDirectory(prefix="0c-tsf-spec-") as temp:
        copy = Path(temp) / "tsf.dll"
        shutil.copyfile(regular(dll), copy)
        library = ctypes.WinDLL(str(copy))
        try:
            export = getattr(library, REGISTRATION_EXPORT)
            export.argtypes, export.restype = [], ctypes.c_char_p
            raw = export()  # c_char_p 回傳複本，釋放 DLL 後仍可用
        finally:
            kernel32.FreeLibrary(library._handle)
    return raw.decode("utf-8")


def check_pe(path, machine="x64"):
    with regular(path).open("rb") as stream:
        if stream.read(2) != b"MZ":
            raise ValueError(f"不是 Windows PE 執行檔：{path}")
        stream.seek(0x3c)
        offset = stream.read(4)
        if len(offset) != 4:
            raise ValueError(f"PE 標頭不完整：{path}")
        stream.seek(struct.unpack("<I", offset)[0])
        if stream.read(6) != b"PE\0\0" + PE_MACHINE[machine]:
            raise ValueError(f"需要 Windows {machine} PE：{path}")


PE_SUBSYSTEM_GUI = 2


def pe_subsystem(path):
    """PE 選用標頭的 Subsystem 欄位（2 是 GUI、3 是主控台）；32／64 位元的位移相同。"""
    data = regular(path).read_bytes()
    if data[:2] != b"MZ":
        raise ValueError(f"不是 Windows PE 執行檔：{path}")
    pe = struct.unpack_from("<I", data, 0x3C)[0]
    if data[pe:pe + 4] != b"PE\0\0":
        raise ValueError(f"PE 標頭不完整：{path}")
    return struct.unpack_from("<H", data, pe + 24 + 68)[0]


def pe_imports(path):
    """PE 匯入表與延遲載入表列出的 DLL 名稱，依出現順序；不在 Windows 上也能讀（只解析檔案）。"""
    data = regular(path).read_bytes()
    try:
        if data[:2] != b"MZ":
            raise ValueError
        pe = struct.unpack_from("<I", data, 0x3C)[0]
        if data[pe:pe + 4] != b"PE\0\0":
            raise ValueError
        count, optional_size = struct.unpack_from("<H", data, pe + 6)[0], struct.unpack_from("<H", data, pe + 20)[0]
        optional = pe + 24
        magic = struct.unpack_from("<H", data, optional)[0]
        directories = optional + {0x10B: 96, 0x20B: 112}[magic]
        image_base = (struct.unpack_from("<I", data, optional + 28) if magic == 0x10B else struct.unpack_from("<Q", data, optional + 24))[0]
        directory_count = struct.unpack_from("<I", data, directories - 4)[0]
        sections = [struct.unpack_from("<IIII", data, optional + optional_size + 40 * i + 8) for i in range(count)]

        def offset(rva):
            for virtual_size, address, raw_size, raw in sections:
                if address <= rva < address + max(virtual_size, raw_size):
                    return raw + rva - address
            raise ValueError

        def name(rva):
            start = offset(rva)
            return data[start:data.index(b"\0", start)].decode("ascii")

        names = []
        # 1：匯入表（每筆 20 位元組，DLL 名稱在 +12）；13：延遲載入表（32 位元組，名稱在 +4，屬性沒有 1 時是 VA）。
        for index, size, field in ((1, 20, 12), (13, 32, 4)):
            if index >= directory_count:
                continue
            rva = struct.unpack_from("<I", data, directories + 8 * index)[0]
            if not rva:
                continue
            at = offset(rva)
            while any(entry := data[at:at + size]):
                if len(entry) < size:
                    raise ValueError
                value = struct.unpack_from("<I", entry, field)[0]
                if index == 13 and not struct.unpack_from("<I", entry, 0)[0] & 1:
                    value -= image_base
                names.append(name(value))
                at += size
        return names
    except (ValueError, KeyError, IndexError, struct.error, UnicodeDecodeError):
        raise ValueError(f"不是可解析的 Windows PE：{path}") from None


# Visual C++ 可轉散發套件的 DLL；UCRT（api-ms-win-crt-*、ucrtbase.dll）是 Windows 10 起內建，不在此列。
VC_REDIST = re.compile(r"^(vcruntime|msvcp|concrt|vccorlib|vcomp|mfc)\d", re.IGNORECASE)


def check_static_crt(path):
    """我們建的執行檔與 DLL 不得依賴 VC++ 可轉散發套件（#261）：沒裝的電腦 regsvr32 載不了 0c_tsf.dll，
    安裝精靈在註冊那步失敗。Rust 由 platforms/windows/.cargo/config.toml 的 +crt-static 靜態連結；設了
    RUSTFLAGS 環境變數會蓋掉那個設定，所以打包時再檢查一次。"""
    needed = [name for name in pe_imports(path) if VC_REDIST.match(name)]
    if needed:
        raise ValueError(f"{Path(path).name} 需要 Visual C++ 可轉散發套件（{', '.join(needed)}），沒裝的電腦載入不了；"
                         "請以 -C target-feature=+crt-static 建置，並確認沒有設定 RUSTFLAGS")


# 檔案內容（說明）出現在檔案內容對話框、工作管理員與 SmartScreen／Defender 的報告；發行者與 Artifact Signing 的
# 法定名稱一致。
PUBLISHER = "FUNMULA PTE. LTD."
DESCRIPTIONS = {  # 前面接產品名稱
    "0c_tsf.dll": "輸入法（TSF 文字服務）",
    "0c-ui.exe": "候選窗",
    "0c-server.exe": "引擎",
    "0c-neural.exe": "神經推論程式",
    "0c-update.exe": "安裝與更新工具",
    "0c-settings.exe": "設定程式",
    "0c-mcp.exe": " AI 工具轉接（MCP）",
    "0c-updatew.exe": "背景更新啟動器",
}


def file_version(version):
    """數字版本只取 x.y.z.0（與安裝精靈相同）；預覽序號留在字串欄位，避免正式版的數字反而比預覽版小。"""
    return tuple(int(part) for part in version.split("-")[0].split(".")) + (0,)


def version_info(name, version, dll, product=ZHUYIN):
    """VS_VERSIONINFO 資源（RT_VERSION）：固定欄位＋一個 zh-TW／UTF-16 字串表。"""
    def pad(data):
        return data + b"\0" * (-len(data) % 4)

    def node(key, value=b"", text=False, children=b""):
        # 每個節點：wLength、wValueLength（文字以字元計、二進位以位元組計）、wType，鍵名與值各自對齊 4 位元組。
        key_part = pad(b"\0" * 6 + (key + "\0").encode("utf-16-le"))[6:]
        rest = key_part + pad(value) + children
        value_length = len(value) // 2 if text else len(value)
        return pad(struct.pack("<HHH", 6 + len(rest), value_length, 1 if text else 0) + rest)

    def text(key, value):
        return node(key, (value + "\0").encode("utf-16-le"), text=True)

    major, minor, patch, build = file_version(version)
    fixed = struct.pack("<13I", 0xFEEF04BD, 0x00010000, major << 16 | minor, patch << 16 | build,
                        major << 16 | minor, patch << 16 | build, 0x3F, 0, 0x00040004, 2 if dll else 1, 0, 0, 0)
    description = product.name + DESCRIPTIONS[name.replace(product.id, "0c", 1)]
    strings = b"".join(text(k, v) for k, v in (
        ("CompanyName", PUBLISHER), ("FileDescription", description), ("FileVersion", version),
        ("InternalName", name.rsplit(".", 1)[0]), ("LegalCopyright", f"© {PUBLISHER}"),
        ("OriginalFilename", name), ("ProductName", f"{product.name}（0c）"), ("ProductVersion", version)))
    table = node("040404B0", children=strings)
    translation = node("Translation", struct.pack("<HH", 0x0404, 1200))
    children = node("StringFileInfo", children=table) + node("VarFileInfo", children=translation)
    return node("VS_VERSION_INFO", fixed, children=children)


def existing_version_languages(path):
    """檔案內已有的版本資源（RT_VERSION、ID 1）的語言；沒有時為空。Tauri 編出的 exe 已經帶一份（0.1.0、
    識別碼當公司名），不先移除，檔案會同時有兩份不同語言的版本資訊。"""
    import ctypes
    from ctypes import wintypes
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.LoadLibraryExW.restype = wintypes.HMODULE
    kernel32.LoadLibraryExW.argtypes = [wintypes.LPCWSTR, wintypes.HANDLE, wintypes.DWORD]
    kernel32.EnumResourceLanguagesW.argtypes = [wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_ssize_t]
    kernel32.FreeLibrary.argtypes = [wintypes.HMODULE]
    module = kernel32.LoadLibraryExW(str(path), None, 0x2)  # LOAD_LIBRARY_AS_DATAFILE
    if not module:
        raise OSError(ctypes.get_last_error(), f"無法讀取檔案資源：{path}")
    languages = []
    callback_type = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p, wintypes.WORD, ctypes.c_ssize_t)

    def collect_language(_module, _kind, _name, language, _param):
        languages.append(language)
        return True

    callback = callback_type(collect_language)
    try:
        kernel32.EnumResourceLanguagesW(module, 16, 1, ctypes.cast(callback, ctypes.c_void_p), 0)  # 沒有這個資源時回傳失敗，languages 維持空
    finally:
        kernel32.FreeLibrary(module)
    return languages


def stamp_version(path, version, product=ZHUYIN):
    """以 Win32 UpdateResource 寫入版本資訊；必須在簽章與計算雜湊之前。"""
    import ctypes
    from ctypes import wintypes
    languages = existing_version_languages(path)
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.BeginUpdateResourceW.restype = wintypes.HANDLE
    kernel32.BeginUpdateResourceW.argtypes = [wintypes.LPCWSTR, wintypes.BOOL]
    kernel32.UpdateResourceW.argtypes = [wintypes.HANDLE, ctypes.c_void_p, ctypes.c_void_p, wintypes.WORD,
                                         ctypes.c_void_p, wintypes.DWORD]
    kernel32.EndUpdateResourceW.argtypes = [wintypes.HANDLE, wintypes.BOOL]
    data = version_info(path.name, version, path.suffix.lower() == ".dll", product)
    handle = kernel32.BeginUpdateResourceW(str(path), False)
    if not handle:
        raise OSError(ctypes.get_last_error(), f"無法寫入版本資訊：{path}")
    ok = all(kernel32.UpdateResourceW(handle, 16, 1, language, None, 0) for language in languages if language != 0x0404)
    buffer = ctypes.create_string_buffer(data, len(data))
    ok = ok and kernel32.UpdateResourceW(handle, 16, 1, 0x0404, buffer, len(data))  # RT_VERSION、ID 1
    if not kernel32.EndUpdateResourceW(handle, not ok) or not ok:
        raise OSError(ctypes.get_last_error(), f"無法寫入版本資訊：{path}")


TIMESTAMP_URL = "http://timestamp.acs.microsoft.com"


def signer(path, args):
    """回傳 signtool verify /pa 認可的簽署者（葉憑證的 Issued to）；未簽章或驗證失敗時為 None。"""
    run = subprocess.run([str(args.signtool), "verify", "/pa", "/v", str(path)], capture_output=True, text=True,
                         encoding="utf-8", errors="replace")
    if run.returncode != 0:
        return None
    return leaf_signer(run.stdout)


def leaf_signer(output):
    """signtool verify /v 先列簽章憑證鏈（根到葉），之後才是時間戳的憑證鏈；取時間戳段落之前最後一個 Issued to。"""
    names = []
    for line in output.splitlines():
        line = line.strip()
        if line.startswith("The signature is timestamped") or line.startswith("Timestamp Verified by"):
            break
        if line.startswith("Issued to:"):
            names.append(line.split(":", 1)[1].strip())
    return names[-1] if names else None


def authenticode_sign(paths, args):
    """以 Artifact Signing（signtool＋dlib）簽章並加時間戳，簽完逐檔核對發行者。"""
    if not paths:
        return
    subprocess.run([str(args.signtool), "sign", "/fd", "SHA256", "/tr", TIMESTAMP_URL, "/td", "SHA256",
                    "/dlib", str(args.sign_dlib), "/dmdf", str(args.sign_metadata), *map(str, paths)], check=True)
    for path in paths:
        if signer(path, args) != PUBLISHER:
            raise ValueError(f"簽章後核對失敗（發行者不是 {PUBLISHER}）：{path}")


def check_settings(directory, product=ZHUYIN):
    """檢查 scripts/build_settings_windows.py 的輸出（設定程式與 NOTICES.txt），回傳 (執行檔, 授權文字)。

    不在打包流程裡建置：Tauri 需要另一個 Rust 工作區與較長的編譯時間，改由事先建好再交給打包；
    這裡只確認它是 Windows x64 的 PE 而不是別的東西。
    """
    program = regular(Path(directory) / own("0c-settings.exe", product))
    check_pe(program)
    notices = regular(Path(directory) / "NOTICES.txt").read_text(encoding="utf-8")
    if not notices.strip():
        raise ValueError("設定程式缺少第三方授權聲明")
    return program, notices


def server_version(args, binary):
    """E2E fault package F: the engine reports a different version, so the post-switch health check fails."""
    if args.e2e_fault == "version-mismatch" and binary == "0c-server":
        return args.version + "-fault"
    return args.version


def build(args):
    product = PRODUCTS[args.product]
    if product.key and args.neural:
        raise ValueError(product.name + "沒有神經選字，不附模型")
    if sys.platform != "win32" or platform.machine().lower() not in ("amd64", "x86_64"):
        raise ValueError("請在 Windows x64 的建置環境執行")
    data = args.data.resolve()
    manifest = check_data(data, not args.preview)
    check_licenses()
    release_docs = check_release_docs(getattr(args, "release_docs", None), product)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    dirty = bool(subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT, text=True).strip())
    if dirty and not args.preview:
        raise ValueError("公開包需要乾淨且已提交的程式碼；未提交版本請用 --preview")
    # Keep version syntax identical to the updater before using it in a path.
    from package_release import valid_version
    if not valid_version(args.version):
        raise ValueError("版本請用 0.1.0-beta.1 形式")
    settings, settings_notices = check_settings(args.settings, product) if args.settings else (None, "")
    args.out.mkdir(parents=True, exist_ok=True)
    name = f"{product.id}-{args.version}-windows-amd64" + ("-preview" if args.preview else "")
    archive = args.out / (name + ".zip")
    checksum = archive.with_suffix(".zip.sha256")
    if archive.exists() or checksum.exists():
        raise ValueError(f"輸出已存在，請使用新版本或新目錄：{archive}")
    with tempfile.TemporaryDirectory(prefix="0c-windows-") as temp:
        stage = Path(temp) / name
        stage.mkdir()
        def copy(src, dst):
            target = stage / dst
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(regular(src), target)
        # Force the documented target even if the shell has another default toolchain. 兩個 target 都由
        # platforms/windows/.cargo/config.toml 靜態連結 C 執行階段（#261），下面 check_static_crt 再核對。
        target = PLATFORM / "target" / product.key  # 兩套的輸出同名，不共用目錄
        cargo = [args.cargo, "build", "--locked", "--release", "--target-dir", str(target), *(["--features", product.key] if product.key else [])]
        subprocess.run([*cargo, "--target", TARGET], cwd=PLATFORM, check=True)
        for binary in ("0c_tsf.dll", "0c-ui.exe"):
            copy(target / TARGET / "release" / binary, own(binary, product))
        subprocess.run([*cargo, "--target", TARGET32, "-p", "zuin-tsf"], cwd=PLATFORM, check=True)
        copy(target / TARGET32 / "release" / "0c_tsf.dll", dll32(product))
        native = Path(temp) / "native"
        native_env = dict(os.environ, ZC_NATIVE_VERSION=server_version(args, "0c-server"),
                          ZC_NATIVE_E2E="1" if args.e2etest else "0", ZC_PRODUCT=product.key)
        subprocess.run([str(ROOT / "scripts/build_native_windows.cmd"), str(native)],
                       cwd=ROOT, env=native_env, check=True)
        server = own("0c-server.exe", product)
        copy(native / "0c-server.exe", server)
        env = dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0")
        # 0c-mcp：只支援 stdio 的 AI 工具用的轉接（#126）；0c-update 安裝時把它複製到不隨版本變動的
        # %LOCALAPPDATA%\Zuin\bin\0c-mcp.exe（穩定副本），設定程式把那個路徑填進範例。
        for binary in ("0c-update", *(() if product.key else ("0c-mcp",))):  # 字根版沒有自訂詞彙
            tags = product.tags + (["e2etest"] if args.e2etest and binary == "0c-update" else [])
            tags = ["-tags", ",".join(tags)] if tags else []
            subprocess.run([args.go, "build", "-trimpath", *tags, "-ldflags", f"-X main.buildVersion={args.version}",
                            "-o", str(stage / own(binary + ".exe", product)), f"./cmd/{binary}"],
                           cwd=ROOT, env=env, check=True)
        # 0c-updatew：排程與通知按鈕執行的啟動器（#289），GUI 子系統、沒有主控台，取代 conhost --headless。
        launcher = stage / own("0c-updatew.exe", product)
        subprocess.run([args.go, "build", "-trimpath", "-tags", product.key, "-ldflags", "-H windowsgui", "-o", str(launcher),
                        "./cmd/0c-updatew"], cwd=ROOT, env=env, check=True)
        if pe_subsystem(launcher) != PE_SUBSYSTEM_GUI:
            raise ValueError(f"{launcher.name} 必須是 GUI 子系統，否則排程會閃出主控台視窗")
        if settings:
            copy(settings, settings.name)
        # copy_neural 會讀取套件內的 data/manifest.json 核對模型與字典配對。
        for filename in DATA_FILES:
            copy(data / filename, "data/" + filename)
        if args.neural:
            # 原生推論 worker（scripts/prepare_neural.py --platform windows-amd64 放進 neural/）跟我們的其他執行檔一樣
            # 靜態連結 C 執行階段、寫版本資訊、簽章。
            copy_neural(args.neural, stage)
        ours = [p for p in stage.iterdir() if p.suffix in (".exe", ".dll")] + ([stage / "neural/0c-neural.exe"] if args.neural else [])
        for binary in ours:
            check_pe(binary)
        check_pe(stage / dll32(product), "x86")
        ours.append(stage / dll32(product))
        for binary in ours:
            check_static_crt(binary)
        for binary in ours:
            stamp_version(binary, args.version, product)
        # 先寫版本資訊再簽章；之後才計算 release.json 與 SHA256SUMS 的雜湊。
        if args.sign:
            authenticode_sign(ours, args)
        copy_english(data, stage / "data", args.go)
        prepare_shipped_data(stage / "data", stage / "neural" if args.neural else None, public=not args.preview, go=args.go, product=args.product)
        if args.neural and not args.preview:  # #180：公開包內建 Hugging Face 公開版，配對出貨字典
            hf_models.check_shipped(stage / "neural", stage / "data", compact_select=args.compact_select)
        if not product.key:  # 字根版只用安裝精靈，ZIP 是更新工具的資產
            copy(PLATFORM / "install.ps1", "install.ps1")
        copy_release_docs(release_docs, stage, product)
        copy_licenses(stage)
        (stage / "THIRD_PARTY_NOTICES.txt").write_text(
            collect("windows-amd64", stage / "neural" if args.neural else None, go=args.go, cargo=args.cargo)
            + ("\n" + settings_notices if settings_notices else ""), encoding="utf-8")
        if args.preview:
            (stage / "PREVIEW.txt").write_text("內部驗證包，非公開發行版。\n", encoding="utf-8")
        subprocess.run([str(stage / server), "-check-data", "-data", str(stage / "data")], check=True)
        server_smoke(str(stage / server), stage / "data", product, args.go)
        release = {"schema": 1, "product": product.id, "name": product.name, "version": args.version,
                   "channel": "internal-preview" if args.preview else "public-beta", "os": "windows", "arch": "amd64",
                   "revision": revision, "dirty": dirty, "build_platform": platform.platform(),
                   "data_format": manifest["format"], "data_manifest_sha256": digest(stage / "data/manifest.json"),
                   "tsf_registration": registration_fingerprint(registration_spec(stage / own("0c_tsf.dll", product)), (stage / dll32(product)).is_file(), product),
                   "files": {p.relative_to(stage).as_posix(): digest(p) for p in sorted(stage.rglob("*")) if p.is_file()}}
        (stage / "release.json").write_text(json.dumps(release, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        subprocess.run([str(stage / own("0c-update.exe", product)), "verify", "-bundle", str(stage)], check=True)
        (stage / "SHA256SUMS").write_text("".join(f"{digest(p)}  {p.relative_to(stage).as_posix()}\n"
                                                 for p in sorted(stage.rglob("*")) if p.is_file() and p.name != "SHA256SUMS"), encoding="utf-8")
        fd, temporary = tempfile.mkstemp(prefix=".0c-", dir=args.out)
        os.close(fd)
        try:
            with zipfile.ZipFile(temporary, "w", zipfile.ZIP_DEFLATED) as zip_file:
                for p in sorted(stage.rglob("*")):
                    if p.is_file():
                        zip_file.write(p, f"{name}/{p.relative_to(stage).as_posix()}")
            os.replace(temporary, archive)
        finally:
            Path(temporary).unlink(missing_ok=True)
        checksum.write_text(f"{digest(archive)}  {archive.name}\n", encoding="utf-8")
    return archive


def main():
    parser = argparse.ArgumentParser(description="建立 Windows x64 完整套件；不安裝、不註冊、不上傳")
    parser.add_argument("--release-docs", required=True, type=Path, help="外部文件目錄，須含 INSTALL.md、PRIVACY.md、UPDATING.md")
    parser.add_argument("--data", required=True, type=Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--out", type=Path, default=ROOT / "build/release")
    parser.add_argument("--preview", action="store_true")
    parser.add_argument("--e2e-fault", choices=["version-mismatch"], help="E2E 故障套件 F：引擎回報不符的版本（須搭配 --e2etest）")
    parser.add_argument("--e2etest", action="store_true", help="E2E 測試版：更新器信任測試金鑰／CA，更新器與引擎包含可控同步點；須搭配 --preview")
    parser.add_argument("--go", default="go")
    product_option(parser)
    hf_models.selection_options(parser)
    parser.add_argument("--neural", type=Path, help="scripts/prepare_neural.py --platform windows-amd64 產生的 neural/ 目錄")
    parser.add_argument("--cargo", default="cargo")
    parser.add_argument("--settings", type=Path, help="scripts/build_settings_windows.py 產生的目錄（設定程式與 NOTICES.txt）；省略則不內附設定程式")
    parser.add_argument("--signtool", type=Path, help="Windows SDK x64 signtool.exe")
    parser.add_argument("--sign-dlib", type=Path, help="Artifact Signing 用戶端的 Azure.CodeSigning.Dlib.dll")
    parser.add_argument("--sign-metadata", type=Path, help="Artifact Signing metadata.json（端點、帳戶、憑證設定檔）")
    try:
        args = parser.parse_args()
        sign = (args.signtool, args.sign_dlib, args.sign_metadata)
        if any(sign) and not all(sign):
            parser.error("簽章需要同時指定 --signtool、--sign-dlib、--sign-metadata")
        args.sign = all(sign)
        if not args.preview and not args.sign:
            parser.error("公開包必須簽章：請指定 --signtool、--sign-dlib、--sign-metadata")
        if args.e2etest and not args.preview:
            parser.error("--e2etest 只能用於 --preview 套件")
        if args.e2e_fault and not args.e2etest:
            parser.error("--e2e-fault 只能用於 --e2etest 套件")
        print(build(args))
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        print(f"打包失敗：{error}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
