#!/usr/bin/env python3
"""在 macOS 上建置設定程式（Tauri），輸出 0c-settings.app 與第三方授權聲明；--product zigen 是靈犀字根的 0c-zigen-settings.app。

Apple Silicon 可建 arm64 與 amd64（Intel，交叉編譯；--test 的測試在 Rosetta 下跑），Intel Mac 只建 amd64。

scripts/package_macos.py --settings 只收這裡的輸出，所以打包機不必自己裝 Rust。Rust 工具鏈裝在輸出目錄旁的
快取（--out/cache），不改任何 shell 設定檔（rustup 一律 --no-modify-path），不寫進家目錄。

  python3 scripts/build_settings_macos.py --version 0.1.0-dev.43
  python3 scripts/build_settings_macos.py --version 0.1.0-dev.43 --test   # 另外跑 Rust 單元測試
  python3 scripts/build_settings_macos.py --version 0.1.0-dev.43 --arch amd64   # Intel 版

App 在這裡只做 ad-hoc 簽章（讓本機可以跑）；正式簽章與公證由 package_macos.py 在整個 0c.app 完成後做，
巢狀的 0c-settings.app 會先被簽成 bundle。需與 Python 3.9（macOS 內建）相容。
"""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import plistlib
import re
import shutil
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from macos_version import bundle_version  # noqa: E402
from products import PRODUCTS, product_option  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
APP = ROOT / "platforms/settings"
ICONS = {"zhuyin": ROOT / "platforms/macos/Icon/AppIcon.icns", "zigen": ROOT / "platforms/macos/Icon/AppIcon-zigen.icns"}
# 套件架構（Go 的 GOARCH）對 Rust target；rustup 本身裝本機架構的版本。
TARGETS = {"arm64": "aarch64-apple-darwin", "amd64": "x86_64-apple-darwin"}
HOST = {"arm64": "arm64", "x86_64": "amd64"}
MINIMUM_SYSTEM = "13.0"


def run(cmd, **kwargs):
    return subprocess.run([str(c) for c in cmd], check=True, **kwargs)


def info_plist(version, product=PRODUCTS["zhuyin"]):
    """Info.plist 的內容。CFBundleShortVersionString 只放數字部分（預覽版後綴不合 macOS 的版本格式），
    完整版本由程式內的 ZC_BUILD_VERSION 顯示。LSMultipleInstancesProhibited：重複啟動時由系統把既有的視窗帶到前面。"""
    match = re.match(r"^(\d+\.\d+\.\d+)", version)
    if not match:
        raise ValueError("版本請用 0.1.0-beta.1 形式")
    return {
        "CFBundleDevelopmentRegion": "zh_TW",
        # 要跟檔名相同，系統才採用 InfoPlist.strings 的名稱；不同時當成使用者改過名，Dock 與 Cmd＋Tab 顯示檔名（同 #25）。
        "CFBundleDisplayName": product.settings_program,
        "CFBundleName": product.settings,
        "CFBundleExecutable": product.settings_program,
        "CFBundleIconFile": "AppIcon",
        "CFBundleIdentifier": product.settings_id,
        "CFBundlePackageType": "APPL",
        "CFBundleShortVersionString": match.group(1),
        "CFBundleVersion": bundle_version(version),  # 隨版本遞增，見 macos_version.py（#77）
        "LSHasLocalizedDisplayName": True,
        "LSMinimumSystemVersion": MINIMUM_SYSTEM,
        "LSApplicationCategoryType": "public.app-category.utilities",
        "LSMultipleInstancesProhibited": True,
        "NSHighResolutionCapable": True,
        "NSPrincipalClass": "NSApplication",
    }


def assemble(app, binary, version, name):
    """把編好的執行檔包成 App：Info.plist、圖示與執行檔，全部是一般檔案。"""
    product = PRODUCTS[name]
    program = app / "Contents/MacOS" / product.settings_program
    if app.exists():
        shutil.rmtree(app)
    (app / "Contents/MacOS").mkdir(parents=True)
    (app / "Contents/Resources").mkdir()
    shutil.copy2(binary, program)
    program.chmod(0o755)
    shutil.copy2(ICONS[name], app / "Contents/Resources/AppIcon.icns")
    with open(app / "Contents/Info.plist", "wb") as handle:
        plistlib.dump(info_plist(version, product), handle)
    for language in ("en", "zh_TW"):
        strings = app / "Contents/Resources" / (language + ".lproj") / "InfoPlist.strings"
        strings.parent.mkdir()
        strings.write_text("".join(f'"{key}" = "{product.settings}";\n' for key in ("CFBundleDisplayName", "CFBundleName")), encoding="utf-8")
    # 權限不跟著來源或 umask 走：0c-update 會拒絕群組或其他人可寫的檔案。
    for path in app.rglob("*"):
        path.chmod(0o755 if path.is_dir() or path == program else 0o644)
    run(["plutil", "-lint", app / "Contents/Info.plist"], capture_output=True)
    run(["codesign", "--force", "--sign", "-", app], capture_output=True)
    run(["codesign", "--verify", "--strict", app], capture_output=True)


def toolchain(cache, rust, target):
    """安裝（或沿用）快取裡指定版本的 Rust，回傳 (環境變數, cargo 路徑)。rustup-init 直接下載並核對官方公布的雜湊。"""
    cargo_home, rustup_home = cache / "cargo", cache / "rustup"
    env = dict(os.environ, CARGO_HOME=str(cargo_home), RUSTUP_HOME=str(rustup_home))
    cargo = cargo_home / "bin/cargo"
    env["PATH"] = str(cargo_home / "bin") + os.pathsep + env.get("PATH", "")
    if not (cargo.exists() and subprocess.run([str(cargo), "--version"], env=env, capture_output=True, text=True).stdout.split()[1:2] == [rust]):
        install_rustup(cache, rust, env)
    if target != TARGETS[HOST[platform.machine()]]:
        run([cargo_home / "bin/rustup", "target", "add", target], env=env, capture_output=True)
    return env, cargo


def install_rustup(cache, rust, env):
    base = "https://static.rust-lang.org/rustup/dist/" + TARGETS[HOST[platform.machine()]] + "/rustup-init"
    download = cache / "download"
    download.mkdir(parents=True, exist_ok=True)
    init = download / "rustup-init"
    for url, name in ((base, "rustup-init"), (base + ".sha256", "rustup-init.sha256")):
        run(["curl", "--proto", "=https", "--tlsv1.2", "-fsSL", "-o", download / name, url])
    expected = (download / "rustup-init.sha256").read_text().split()[0]
    if hashlib.sha256(init.read_bytes()).hexdigest() != expected:
        raise ValueError("rustup-init 的雜湊與官方公布的不符")
    init.chmod(0o755)
    run([init, "-y", "--no-modify-path", "--profile", "minimal", "--default-toolchain", rust], env=env, capture_output=True)


def build(args):
    if sys.platform != "darwin" or platform.machine() not in HOST or (HOST[platform.machine()] == "amd64" and args.arch == "arm64"):
        raise ValueError("macOS 設定程式需在 macOS 建置；Apple Silicon 版只能在 Apple Silicon 建置")
    info_plist(args.version)  # 版本格式
    product = PRODUCTS[args.product]
    target = TARGETS[args.arch]
    out = args.out.resolve()
    cache = out / "cache"
    cache.mkdir(parents=True, exist_ok=True)
    env, cargo = toolchain(cache, args.rust, target)
    work = cache / "work/settings"
    if work.exists():
        shutil.rmtree(work)
    shutil.copytree(APP, work, ignore=shutil.ignore_patterns("target", "gen"))
    env.update(ZC_BUILD_VERSION=args.version, CARGO_TARGET_DIR=str(cache / "target"), MACOSX_DEPLOYMENT_TARGET=MINIMUM_SYSTEM)
    # --locked：建置結果由 Cargo.lock 決定，鎖定檔需更新時直接失敗。
    # 一律指定 --target（輸出在 target/<triple>/release），兩種架構的建置不互相覆蓋。
    run([cargo, "build", "--release", "--locked", "--target", target, "--features", product.settings_features], cwd=work, env=env)
    if args.test:
        run([cargo, "test", "--release", "--locked", "--target", target, "--features", product.settings_features], cwd=work, env=env)
    target_dir = out / f"macos-{args.arch}"
    target_dir.mkdir(parents=True, exist_ok=True)
    assemble(target_dir / (product.settings_program + ".app"), cache / "target" / target / "release/0c-settings", args.version, args.product)
    notices = subprocess.run([sys.executable, str(ROOT / "scripts/collect_notices.py"), "rust", "--workspace", str(work),
                              "--target", target, "--cargo", str(cargo)],
                             check=True, env=env, capture_output=True, text=True, encoding="utf-8").stdout
    (target_dir / "NOTICES.txt").write_text(notices, encoding="utf-8")
    if (work / "Cargo.lock").read_bytes() != (APP / "Cargo.lock").read_bytes():
        raise ValueError("建置改動了 Cargo.lock；請先更新並提交鎖定檔")
    return target_dir


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--version", required=True, help="顯示在「關於」的設定程式版本，通常與套件版本相同")
    parser.add_argument("--out", type=Path, default=ROOT / "build/settings")
    parser.add_argument("--rust", default="1.99.0", help="Rust 工具鏈版本（Tauri 2.12 需要 1.90 以上）")
    parser.add_argument("--arch", choices=sorted(TARGETS), default="arm64", help="arm64（Apple Silicon）或 amd64（Intel）")
    parser.add_argument("--test", action="store_true", help="另外執行 Rust 單元測試")
    product_option(parser)
    args = parser.parse_args()
    try:
        print(build(args))
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        print(f"建置失敗：{error}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
