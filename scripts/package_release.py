#!/usr/bin/env python3
"""Build a local Linux bundle with an explicit file list and source checks; never upload."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

from collect_notices import collect
from linux_install_helpers import digest, regular, verify
from pairing_lock import pairing_lock
import hf_models
from products import PRODUCTS, product_option

PAIRING_LOCK_NAME = "pairing.lock.json"

ROOT = Path(__file__).resolve().parents[1]
PLATFORM = ROOT / "platforms/linux-fcitx5"
LICENSE_FILES = {
    "LICENSE": "LICENSE",
    "legal/README.md": "legal/README.md",
    "legal/CC-BY-SA-4.0.txt": "legal/CC-BY-SA-4.0.txt",
    "legal/UNICODE-NOTICE.txt": "legal/UNICODE-NOTICE.txt",
    "legal/TERMS.md": "TERMS.md",
}
DATA_FILES = ("lexicon.bin", "lm.bin", "manifest.json", "NOTICE.txt", "report.txt")
# 桌面出貨詞頻英文包（格式 2，#358）：多一份詞對 bigram.bin，桌面先不載入。格式 1 只有前三個。
ENGLISH_FILES = ("words.bin", "bigram.bin", "manifest.json", "NOTICE.txt")
ENGLISH_PACK_FILES = {1: {"words.bin", "NOTICE.txt"}, 2: {"words.bin", "bigram.bin", "NOTICE.txt"}}


def check_licenses():
    for name in LICENSE_FILES:
        if not regular(ROOT / name).read_text(encoding="utf-8").strip():
            raise ValueError(f"授權文件不可為空：{name}")


def copy_licenses(stage):
    check_licenses()
    for source, destination in LICENSE_FILES.items():
        target = stage / destination
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / source, target)


RELEASE_DOC_FILES = ("INSTALL.md", "PRIVACY.md", "UPDATING.md")


def release_doc_files(product=None):
    """安裝與更新說明寫的是靈犀注音；靈犀字根的套件只附隱私說明。"""
    return ("PRIVACY.md",) if product and product.key else RELEASE_DOC_FILES


def check_release_docs(directory, product=None):
    if directory is None:
        raise ValueError("完整安裝包需要 --release-docs 指定安裝說明、隱私與更新文件")
    directory = Path(directory)
    for name in release_doc_files(product):
        if not regular(directory / name).read_text(encoding="utf-8").strip():
            raise ValueError(f"安裝包文件不可為空：{name}")
    return directory


def copy_release_docs(directory, stage, product=None):
    directory = check_release_docs(directory, product)
    for name in release_doc_files(product):
        shutil.copy2(directory / name, stage / name)


def check_english(data):
    directory = data / "english"
    if not directory.exists() and not directory.is_symlink():
        return None  # Older Chinese packs remain usable.
    if directory.is_symlink() or not directory.is_dir():
        raise ValueError("英文資料包必須是一般目錄")
    manifest = json.loads(regular(directory / "manifest.json").read_text(encoding="utf-8"))
    count = manifest.get("words")
    names = ENGLISH_PACK_FILES.get(manifest.get("format"))
    if names is None or type(count) is not int or not 0 < count <= 200000 or not manifest.get("ranking"):
        raise ValueError("英文資料包格式或詞數不合法")
    files = manifest.get("files", {})
    if set(files) != names:
        raise ValueError("英文資料包檔案清單不合法")
    for name in sorted(names):
        path = regular(directory / name)
        info = files[name]
        if digest(path) != info.get("sha256") or path.stat().st_size != info.get("size"):
            raise ValueError(f"英文資料包雜湊或大小不符：{name}")
    if not manifest.get("sources"):
        raise ValueError("英文資料包缺少來源紀錄")
    for source in manifest["sources"]:
        for field in ("name", "version", "url", "sha256", "license", "attribution"):
            if not str(source.get(field, "")).strip():
                raise ValueError(f"英文資料包缺少來源 {field}")
    if not (directory / "NOTICE.txt").read_text(encoding="utf-8").strip():
        raise ValueError("英文資料包缺少授權聲明")
    return manifest


def copy_english(source, destination, go):
    """Stage an independent English pack before packing/signing; no model re-pairing.

    Desktop ships the frequency pack (format 2, #358). A data package that already carries one is copied;
    one without an English pack, or with the older format 1 (0.2.14 and earlier data packages), gets a pack
    compiled from data/english instead. The Chinese manifest and its model pairing are untouched either way."""
    existing = check_english(source)
    if existing is not None and existing["format"] == 2:
        if source.resolve() != destination.resolve():
            target = destination / "english"
            target.mkdir()
            for name in ENGLISH_FILES:
                shutil.copy2(regular(source / "english" / name), target / name)
    else:
        target = destination / "english"
        if target.is_symlink() or target.exists() and not target.is_dir():
            raise ValueError("英文資料包必須是一般目錄")
        if target.is_dir():
            shutil.rmtree(target)
        subprocess.run([go, "run", "./cmd/0c-english", "-frequency", "-source", str(ROOT / "data/english"),
                        "-out", str(target)], cwd=ROOT, check=True)
    if check_english(destination)["format"] != 2:
        raise ValueError("桌面出貨的英文資料包須為格式 2")


def valid_version(version):
    if not re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[a-zA-Z0-9]+(?:\.[a-zA-Z0-9]+)*)?", version):
        return False
    return all(not (part.isdigit() and len(part) > 1 and part[0] == "0")
               for part in version.partition("-")[2].split("."))


def check_data(data, public):
    manifest = json.loads(regular(data / "manifest.json").read_text(encoding="utf-8"))
    if manifest.get("format") not in (1, 2):
        raise ValueError("資料包格式須為 1 或 2")
    for name in DATA_FILES:
        regular(data / name)
    for name in ("lexicon.bin", "lm.bin"):
        info = manifest.get("files", {}).get(name, {})
        if digest(data / name) != info.get("sha256") or (data / name).stat().st_size != info.get("size"):
            raise ValueError(f"資料包雜湊或大小不符：{name}")
    if public:
        check_public_sources(manifest, (data / "NOTICE.txt").read_text(encoding="utf-8"))
    check_english(data)
    return manifest


# Legacy identifiers are rejected for public packages, never silently removed.
PRIVATE_RESEARCH_SOURCE = "zuin-news-stratified-20260921"
PRIVATE_LICENSE = "私有"
NEURAL_PACKAGES = ("select", "punct")


def private_source(source):
    return isinstance(source, dict) and (source.get("ID") == PRIVATE_RESEARCH_SOURCE
                                         or str(source.get("License", "")).strip() == PRIVATE_LICENSE)


def check_public_sources(manifest, notice):
    """Validate public provenance without rewriting the manifest or its notices."""
    options = manifest.get("options")
    if not isinstance(options, dict) or options.get("Public") is not True:
        raise ValueError("公開包需要以 0c-compile -public 重新編譯的資料包")
    # Old post-compilation mixes may have had their source removed by older packagers.
    if "research_news_mix" in manifest:
        raise ValueError("舊混合資料的來源無法完整確認，請以 -public 重新編譯")
    sources = manifest.get("sources")
    if not isinstance(sources, list) or not sources:
        raise ValueError("資料包缺少來源紀錄或來源格式不合法")
    seen = set()
    for source in sources:
        if not isinstance(source, dict):
            raise ValueError("來源紀錄格式不合法")
        source_id = source.get("ID")
        if source.get("Distributable") is not True or private_source(source):
            raise ValueError(f"來源 {source_id!r} 不可散布或未明確標示可散布；請重建資料包")
        for field in ("ID", "Name", "URL", "Version", "License", "Attribution"):
            value = source.get(field)
            if not isinstance(value, str) or value.strip().lower() in ("", "-", "未定", "unknown") or any(c in value for c in "\r\n"):
                raise ValueError(f"來源 {source_id!r} 缺少或具有無效的 {field}")
        if source_id in (".", "..") or any(c in source_id for c in "/\\"):
            raise ValueError(f"來源 ID 無效：{source_id!r}")
        if source_id in seen:
            raise ValueError(f"重複來源 ID：{source_id}")
        seen.add(source_id)
    notice = notice.replace("\r\n", "\n")
    if any(line.lstrip().startswith("研究來源：") for line in notice.splitlines()):
        raise ValueError("NOTICE 含舊混合來源紀錄，請以 -public 重新編譯，不得移除標記後出貨")
    headings = list(re.finditer(r"(?m)^== (.+)（([^（）\n]+)）==$", notice))
    sections = {}
    for index, heading in enumerate(headings):
        name, source_id = heading.groups()
        if source_id in sections:
            raise ValueError(f"NOTICE 有重複來源：{source_id}")
        end = headings[index + 1].start() if index + 1 < len(headings) else len(notice)
        sections[source_id] = (name, notice[heading.end():end].strip())
    if set(sections) != seen:
        raise ValueError("NOTICE 的逐來源授權聲明與 manifest 不一致")
    for source in sources:
        name, section = sections[source["ID"]]
        metadata, separator, statement = section.partition("\n\n")
        expected = [f"{label}：{source[field]}" for label, field in (
            ("授權", "License"), ("版本", "Version"), ("網址", "URL"), ("姓名標示", "Attribution"))]
        if name != source["Name"] or any(line not in metadata.splitlines() for line in expected):
            raise ValueError(f"NOTICE 來源 {source['ID']} 的授權資訊與 manifest 不一致")
        if not separator or not statement.strip():
            raise ValueError(f"NOTICE 來源 {source['ID']} 缺少授權全文或聲明")


def json_bytes(value):
    # 與 0c-compile／模型匯出寫出的格式相同（兩格縮排、不轉義中文、結尾換行）。
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def pack_desktop_lm(data, info, go):
    """只處理已核對過的暫存副本。Go 驗證原包後轉檔，在同一目錄替換，避免截斷已映射的檔案。"""
    path = regular(data / "lm.bin")
    if info.get("sha256") != digest(path) or info.get("size") != path.stat().st_size:
        raise ValueError("資料包雜湊或大小不符：lm.bin")
    with tempfile.TemporaryDirectory(dir=data) as tmp:
        target = Path(tmp) / "lm.bin"
        with target.open("wb") as output:
            subprocess.run([go, "run", "./cmd/0c-compile", "-desktop-lm", str(data.resolve())],
                           cwd=ROOT, stdout=output, check=True)
        sha = digest(target)
        if sha == info["sha256"]:
            return False
        info.update(sha256=sha, size=target.stat().st_size)
        target.replace(path)
        return True


def prepare_data_manifest(data, neural=None, *, go=None):
    """Validate the original binding before packing the staged language model."""
    path = regular(data / "manifest.json")
    original = path.read_bytes()
    old = hashlib.sha256(original).hexdigest()
    packages = {}
    if neural is not None:
        neural = Path(neural)
        for kind in NEURAL_PACKAGES:
            if kind != "select" and not (neural / kind / "manifest.json").exists():
                continue
            package_manifest = json.loads(regular(neural / kind / "manifest.json").read_text(encoding="utf-8"))
            vocab = json.loads(regular(neural / kind / "vocab.json").read_text(encoding="utf-8"))
            if package_manifest.get("files", {}).get("vocab.json") != digest(neural / kind / "vocab.json"):
                raise ValueError(f"神經模型 {kind} 的 vocab.json 與模型 manifest 不符")
            recorded = [m["dictionary_sha256"] for m in (package_manifest, vocab) if "dictionary_sha256" in m]
            if kind == "select" and len(recorded) != 2 or any(value != old for value in recorded):
                raise ValueError("神經選字模型與本套件字典不配對" if kind == "select" else f"神經模型 {kind} 與本套件字典不配對")
            packages[kind] = (package_manifest, vocab)
    manifest = json.loads(original)
    if go is None or not pack_desktop_lm(data, manifest["files"]["lm.bin"], go):
        return old
    updated = json_bytes(manifest)
    new = hashlib.sha256(updated).hexdigest()
    writes = [(path, updated)]
    for kind, (package_manifest, vocab) in packages.items():
        if "dictionary_sha256" in vocab:
            vocab["dictionary_sha256"] = new
        vocab_bytes = json_bytes(vocab)
        if "dictionary_sha256" in package_manifest:
            package_manifest["dictionary_sha256"] = new
        package_manifest["files"]["vocab.json"] = hashlib.sha256(vocab_bytes).hexdigest()
        writes += [(neural / kind / "vocab.json", vocab_bytes), (neural / kind / "manifest.json", json_bytes(package_manifest))]
    for target, content in writes:
        target.write_bytes(content)
    return new


def compile_zigen(data, go):
    """用出貨副本的字典編出倉頡、速成、行列的子包。每次重編，不沿用資料包裡可能配舊字典的那一份。"""
    target = data / "zigen"
    if target.is_symlink() or target.exists() and not target.is_dir():
        raise ValueError("字根資料包必須是一般目錄")
    if target.is_dir():
        shutil.rmtree(target)
    subprocess.run([go, "run", "./cmd/0c-zigen", "-data", str(data.resolve())], cwd=ROOT, check=True)


def prepare_shipped_data(data, neural=None, *, public=True, go=None, product="zhuyin"):
    """Keep all source records and update bindings only for repacked desktop data."""
    check_data(data, public)
    shipped = prepare_data_manifest(data, neural, go=go)
    if product == "zigen":
        compile_zigen(data, go)
    if neural is not None and go is not None:
        lock = Path(neural) / PAIRING_LOCK_NAME
        content = pairing_lock(shipped)
        if not lock.exists() or regular(lock).read_bytes() != content:  # 重跑不改寫
            lock.write_bytes(content)
    return shipped


def copy_neural(source, stage):
    """Add the bundled neural models; the selection model must be paired with this bundle's dictionary."""
    source = source.resolve()
    if any(p.is_symlink() for p in source.rglob("*")):
        raise ValueError("神經套件不接受符號連結")
    select = json.loads(regular(source / "select/manifest.json").read_text(encoding="utf-8"))
    if select.get("dictionary_sha256") != digest(stage / "data/manifest.json"):
        raise ValueError("神經選字模型與本套件字典不配對")
    for name in ("select/model.qsel", "punct/manifest.json", "punct/model.qsel"):
        regular(source / name)
    if (source / "python").exists() or any((source / n).exists() for n in ("sequence_runtime.py", "punct_runtime.py")):
        raise ValueError("neural/ 是 0.2.18 以前的 Python 版；請以 scripts/prepare_neural.py 重新產生")
    shutil.copytree(source, stage / "neural")


def server_version(args, binary):
    """E2E fault package F: the engine reports a different version, so the post-switch health check fails."""
    if args.e2e_fault == "version-mismatch" and binary == "0c-server":
        return args.version + "-fault"
    return args.version


ELF_MACHINE = {"x86_64": 62, "aarch64": 183}


def check_linux_elf(program, machine):
    # 建置機的 GOARCH 或交叉編譯器設定不應讓其他架構的程式混進套件。
    with regular(program).open("rb") as stream:
        header = stream.read(20)
    if len(header) != 20 or header[:4] != b"\x7fELF" or int.from_bytes(header[18:20], "little") != ELF_MACHINE.get(machine):
        raise ValueError(f"不是 {machine} 的 Linux 執行檔：{program}")


def add_settings(stage, directory, machine=None, product="zhuyin"):
    """附上預先建好的設定程式（scripts/build_settings_linux.py 的輸出：0c-settings 與 NOTICES.txt）。

    不在打包機上建置：Tauri 需要 Rust 與 WebKitGTK 開發套件，這些只放在建置容器裡。回傳要接在第三方聲明
    後面的授權文字。檔案必須是這個套件的 CPU 架構的 ELF，避免把錯的二進位打進去。
    """
    machine = machine or platform.machine()
    name = PRODUCTS[product].id + "-settings"
    program = regular(Path(directory) / name)
    notices = regular(Path(directory) / "NOTICES.txt").read_text(encoding="utf-8")
    if not notices.strip():
        raise ValueError("設定程式缺少第三方授權聲明")
    check_linux_elf(program, machine)
    target = stage / "bin" / name
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(program, target)
    target.chmod(0o755)
    return notices


def server_smoke(server, data, product, go):
    """用套件裡的引擎與字典各打一個字。"""
    if not product.key:
        subprocess.run([go, "run", "./cmd/0c-cli", "-server", server, "-data", str(data)],
                       cwd=ROOT, input="", text=True, stdout=subprocess.DEVNULL, check=True)
        return
    roots = json.loads((data / "zigen/manifest.json").read_bytes())
    if (data / "zigen/dayi.bin").exists() or not roots.get("dayi_download_sha256"):
        raise ValueError("大易必須由使用者下載，請檢查字根資料包")
    for kind, keys, want in (("cangjie", "hqi", "我"), ("quick", "hi", "的"), ("array", "t ", "的")):
        lines = [{"Layout": "pinyin", "SelectionKeys": "1234567890", "Kind": kind, "NoLearning": True},
                 *({"type": "key", "key": key} for key in keys)]
        out = subprocess.run([server, "-stdio", str(data)], input="".join(json.dumps(line) + "\n" for line in lines),
                             encoding="utf-8", stdout=subprocess.PIPE, check=True).stdout
        if want not in out:
            raise ValueError(f"套件的引擎打不出「{want}」（{kind} {keys}）：{out[-400:]}")


def build(args):
    product = PRODUCTS[args.product]
    if product.key and args.neural:
        raise ValueError(product.name + "沒有神經選字，不附模型")
    if sys.platform != "linux":
        raise ValueError("目前僅提供 Linux 原生建置")
    if not valid_version(args.version):
        raise ValueError("版本請用 0.1.0-beta.1 形式")
    public = not args.preview
    data = args.data.resolve()
    manifest = check_data(data, public)
    check_licenses()
    release_docs = check_release_docs(getattr(args, "release_docs", None), product)
    if public:
        dirty = subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT, text=True)
        if dirty.strip():
            raise ValueError("公開包需要乾淨且已提交的程式碼；未提交版本請用 --preview")
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    dirty = bool(subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT, text=True).strip())
    args.out.mkdir(parents=True, exist_ok=True)
    machine = platform.machine()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(machine)
    if not arch:
        raise ValueError("目前只支援 Linux amd64 與 arm64 原生建置")
    name = f"{product.id}-{args.version}-linux-{arch}" + ("-preview" if args.preview else "")
    archive = args.out / (name + ".tar.gz")
    if archive.exists() or archive.with_suffix(archive.suffix + ".sha256").exists():
        raise ValueError(f"輸出已存在，請使用新版本或新目錄：{archive}")
    with tempfile.TemporaryDirectory(prefix="0c-package-") as temp:
        stage = Path(temp) / name
        stage.mkdir()
        def copy(src, dst):
            target = stage / dst
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(regular(src), target)
        # 在套件專用目錄建置，避免拿到開發版、其他版本或測試用的引擎與外殼。
        addon = Path(temp) / "fcitx"
        native = Path(temp) / "native"
        subprocess.run(["make", f"BUILD={addon}", f"SHELL_VERSION={args.version}", f"PRODUCT={product.key}",
                        str(addon / f"lib{product.id}.so")],
                       cwd=PLATFORM, check=True)
        subprocess.run(["make", f"NATIVE_OUT={native}", f"NATIVE_VERSION={server_version(args, '0c-server')}",
                        f"PRODUCT={product.key}", "native-server"], cwd=ROOT, check=True)
        copy(native / "0c-server", f"bin/{product.id}-server")
        for binary in ("0c-trace", "0c-update", "0c-ibus", *(() if product.key else ("0c-mcp",))):  # 字根版沒有自訂詞彙
            target = stage / "bin" / binary.replace("0c", product.id, 1)
            target.parent.mkdir(exist_ok=True)
            tags = product.tags + (["e2etest"] if args.e2etest and binary == "0c-update" else [])
            tags = ["-tags", ",".join(tags)] if tags else []
            # 0c-update 也是一行安裝下載的 bootstrap，靜態連結才能在各發行版直接執行；
            # IBus 外殼由 ibus-daemon 啟動，同樣不依賴系統的 C 函式庫；0c-mcp 由使用者的 AI 工具啟動（#126）。
            env = dict(os.environ, CGO_ENABLED="0") if binary in ("0c-update", "0c-ibus", "0c-mcp") else None
            subprocess.run([args.go, "build", "-trimpath", *tags, "-ldflags", f"-X main.buildVersion={server_version(args, binary)}", "-o", str(target),
                            f"./cmd/{binary}"], cwd=ROOT, env=env, check=True)
        library = f"lib{product.id}.so"
        copy(addon / library, "lib/" + library)
        for program in [*sorted((stage / "bin").iterdir()), stage / "lib" / library]:
            check_linux_elf(program, machine)
        settings_notices = add_settings(stage, args.settings, machine, args.product) if args.settings else ""
        configs, icons = ("0c-addon.conf", "0c-im.conf", "kimpanel-spacing.js"), ("0c-zhuyin.svg", "0c-english.svg")
        if product.key:
            configs = ("0c-zigen-addon.conf", "0c-cangjie.conf", "0c-quick.conf", "0c-array.conf", "0c-dayi.conf", "0c-lingmi.conf", "0c-table.conf")
            icons = ("0c-zigen-cangjie.svg", "0c-zigen-quick.svg", "0c-zigen-array.svg", "0c-zigen-dayi.svg",
                     "0c-zigen-lingmi.svg", "0c-zigen-table.svg", "0c-zigen-english.svg")
        for filename in configs:
            copy(PLATFORM / filename, "config/" + filename)
        for filename in icons:
            copy(PLATFORM / "icons" / filename, "icons/" + filename)
        for filename in DATA_FILES:
            copy(data / filename, "data/" + filename)
        copy_english(data, stage / "data", args.go)
        if args.neural:
            copy_neural(args.neural, stage)
            check_linux_elf(stage / "neural/0c-neural", machine)
        prepare_shipped_data(stage / "data", stage / "neural" if args.neural else None, public=public, go=args.go, product=args.product)
        if args.neural:  # #180：出貨字典的模型配對清單（官網套件內建模型，用不到下載；每個出貨字典都有一份）
            if public:  # 公開包內建 Hugging Face 公開版，配對結果就是這份 pairing.lock
                hf_models.check_shipped(stage / "neural", stage / "data", compact_select=args.compact_select)
        if not product.key:  # install.py 只給靈犀注音 0.2.18 以前的更新器；字根版沒有那些版本
            copy(ROOT / "scripts/install_package.py", "install.py")
        copy_release_docs(release_docs, stage, product)
        copy_licenses(stage)
        (stage / "THIRD_PARTY_NOTICES.txt").write_text(
            collect(f"linux-{arch}", stage / "neural" if args.neural else None, go=args.go) + ("\n" + settings_notices if settings_notices else ""),
            encoding="utf-8")
        if not public:
            (stage / "PREVIEW.txt").write_text("內部驗證包，非公開發行版。\n")
        server = str(stage / "bin" / (product.id + "-server"))
        subprocess.run([server, "-h"], check=True)
        subprocess.run([server, "-check-data", "-data", str(stage / "data")], check=True)
        server_smoke(server, stage / "data", product, args.go)
        release = {"schema": 1, "product": product.id, "name": product.name, "version": args.version,
                   "channel": "internal-preview" if args.preview else "public-beta",
                   "revision": revision, "dirty": dirty, "machine": machine,
                   "os": "linux", "arch": arch,
                   "build_platform": platform.platform(), "libc": list(platform.libc_ver()),
                   "data_format": manifest["format"], "data_manifest_sha256": digest(stage / "data/manifest.json"),
                   "files": {str(p.relative_to(stage)): digest(p) for p in sorted(stage.rglob("*")) if p.is_file()}}
        (stage / "release.json").write_text(json.dumps(release, ensure_ascii=False, indent=2) + "\n")
        if product.key:  # verify 是靈犀注音 make upgrade 用的 Python 版清單；字根版由套件自己的 0c-zigen-update 核對
            subprocess.run([str(stage / "bin" / (product.id + "-update")), "verify", "-bundle", str(stage)], check=True)
        else:
            verify(stage)
        (stage / "SHA256SUMS").write_text("".join(f"{digest(p)}  {p.relative_to(stage)}\n"
                                                  for p in sorted(stage.rglob("*")) if p.is_file() and p.name != "SHA256SUMS"))
        temporary = Path(temp) / archive.name
        with tarfile.open(temporary, "w:gz") as tar:
            tar.add(stage, arcname=name)
        # Copy to a temporary file on the output filesystem, then publish atomically.
        fd, output_temp = tempfile.mkstemp(prefix=".0c-", dir=args.out)
        os.close(fd)
        try:
            shutil.copyfile(temporary, output_temp)
            os.replace(output_temp, archive)
        finally:
            Path(output_temp).unlink(missing_ok=True)
        archive.with_suffix(archive.suffix + ".sha256").write_text(f"{digest(archive)}  {archive.name}\n")
    return archive


def main():
    parser = argparse.ArgumentParser(description="建立靈犀注音或靈犀字根的 Linux 完整套件；不安裝、不上傳")
    product_option(parser)
    parser.add_argument("--release-docs", required=True, type=Path, help="外部文件目錄，須含 INSTALL.md、PRIVACY.md、UPDATING.md")
    parser.add_argument("--data", required=True, type=Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--out", type=Path, default=ROOT / "build/release")
    parser.add_argument("--preview", action="store_true", help="產生明確標示為內部驗證的套件")
    parser.add_argument("--e2e-fault", choices=["version-mismatch"], help="E2E 故障套件 F：引擎回報不符的版本（須搭配 --e2etest）")
    parser.add_argument("--e2etest", action="store_true", help="E2E 測試版：0c-update 以 -tags e2etest 建置（信任測試金鑰與測試 CA）；須搭配 --preview")
    parser.add_argument("--go", default="go", help="Go 工具鏈執行檔")
    hf_models.selection_options(parser)
    parser.add_argument("--neural", type=Path, help="scripts/prepare_neural.py 產生的 neural/ 目錄；省略則不內附神經模型")
    parser.add_argument("--settings", type=Path, help="scripts/build_settings_linux.py 產生的目錄（0c-settings 與 NOTICES.txt）；省略則不內附設定程式")
    args = parser.parse_args()
    if args.e2etest and not args.preview:
        parser.error("--e2etest 只能用於 --preview 套件")
    if args.e2e_fault and not args.e2etest:
        parser.error("--e2e-fault 只能用於 --e2etest 套件")
    try:
        print(build(args))
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        print(f"打包失敗：{error}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
