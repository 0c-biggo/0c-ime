#!/usr/bin/env python3
"""Assemble the bundled neural/ directory: the native worker 0c-neural and the paired model packages.

The result sits next to the paired system dictionary in a release bundle; 0c-server finds it there.
Nothing is installed on this machine.

模型是 models/models.lock.json 記的 Hugging Face 公開版（#180）：由 scripts/hf_models.py 取得原檔（--models 指定的
目錄、快取或下載，逐檔核對 models.lock），依 --dictionary 配對，model.onnx 轉成 model.qsel；結果等於這份字典的
pairing.lock.json。

worker 是平台的執行檔（platforms/neural/qsel/worker.c）：--worker 給建好的檔案（Windows 以 MSVC 建置，
見 platforms/neural/qsel/README.md）；省略時在本機以 make 建置，只限本機就是目標平台（Linux 與 0c-server 在同一台建置，
需要的 glibc 相同），或在 Apple Silicon 上建 Intel Mac 版。
檔案格式與 CPU 架構都要符合 --platform。
"""

import argparse
import os
from pathlib import Path
import platform as host
import shutil
import subprocess
import sys
import tempfile

import hf_models

ROOT = Path(__file__).resolve().parents[1]
QSEL = ROOT / "platforms/neural/qsel"
PLATFORMS = ("linux-amd64", "linux-arm64", "macos-arm64", "macos-amd64", "windows-amd64")
ELF_MACHINE = {"linux-amd64": 62, "linux-arm64": 183}
MACHO_CPU = {"macos-arm64": 0x0100000C, "macos-amd64": 0x01000007}


def host_platform():
    machine = {"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(host.machine())
    system = {"linux": "linux", "darwin": "macos", "win32": "windows"}.get(sys.platform)
    return f"{system}-{machine}" if system and machine else None


def check_worker(path, platform):
    """worker 是 platform 的執行檔：Linux 為 ELF（對應的 e_machine）、macOS 為單一架構 Mach-O、Windows 為 x64 PE。"""
    path = Path(path)
    if path.is_symlink() or not path.is_file():
        raise ValueError(f"worker 不存在或不是一般檔案：{path}")
    b = path.read_bytes()[:4096]
    if platform in ELF_MACHINE:
        ok = len(b) >= 20 and b[:4] == b"\x7fELF" and int.from_bytes(b[18:20], "little") == ELF_MACHINE[platform]
    elif platform in MACHO_CPU:
        ok = len(b) >= 8 and b[:4] == b"\xcf\xfa\xed\xfe" and int.from_bytes(b[4:8], "little") == MACHO_CPU[platform]
    else:
        pe = int.from_bytes(b[0x3C:0x40], "little") if len(b) >= 0x40 else 0
        ok = b[:2] == b"MZ" and len(b) >= pe + 6 and b[pe:pe + 4] == b"PE\0\0" and int.from_bytes(b[pe + 4:pe + 6], "little") == 0x8664
    if not ok:
        raise ValueError(f"worker 不是 {platform} 的執行檔：{path}")
    return hf_models.check_worker_source(path)


def build_worker(platform, temp):
    """在本機建置 0c-neural：本機就是目標平台，或在 Apple Silicon 上交叉編譯 Intel 版（x86-64 照樣編 AVX2 的那一份）。"""
    make = ["make", "-C", str(QSEL), f"BUILD={Path(temp) / 'qsel'}"]
    if platform == "macos-amd64" and host_platform() == "macos-arm64":
        make += ["CC=cc -arch x86_64", "ARCH=x86_64-apple-darwin"]
    elif host_platform() != platform:
        raise ValueError(f"本機是 {host_platform()}，不能建置 {platform} 的 worker；請以 --worker 指定建好的檔案")
    worker = Path(temp) / "qsel/0c-neural"
    subprocess.run(make + [str(worker)], check=True, stdout=subprocess.DEVNULL)
    return worker


def build(args):
    dictionary = hf_models.digest(args.dictionary / "manifest.json")
    weights = hf_models.fetch(args.models, args.models_cache, log=sys.stderr)
    out = args.out
    if out.exists():
        raise ValueError(f"輸出已存在：{out}")
    out.parent.mkdir(parents=True, exist_ok=True)
    stage = Path(tempfile.mkdtemp(prefix=".neural-", dir=out.parent))
    try:
        with tempfile.TemporaryDirectory(prefix=".worker-", dir=out.parent) as temp:
            worker = check_worker(args.worker or build_worker(args.platform, temp), args.platform)
            target = stage / hf_models.worker_name(args.platform)
            shutil.copyfile(worker, target)
            target.chmod(0o755)
        hf_models.write_packages(weights, dictionary, stage, go=args.go, compact_select=args.compact_select)
        (stage / "README.txt").write_text(
            "靈犀注音內附的神經選字與提交時補標點：原生推論程式 0c-neural 與模型（model.qsel 由 Hugging Face 公開版的 "
            "model.onnx 轉出）。只在本機執行，不連網。\n"
            "切換：0c-update set selection statistical|neural、0c-update set punctuation on|off。\n",
            encoding="utf-8")
        os.replace(stage, out)
    except BaseException:
        shutil.rmtree(stage, ignore_errors=True)
        raise
    return out


def main():
    parser = argparse.ArgumentParser(description="組出套件內附的 neural/ 目錄（原生 worker 與模型）")
    parser.add_argument("--platform", required=True, choices=PLATFORMS)
    parser.add_argument("--worker", type=Path, help="建好的 0c-neural（Windows 為 0c-neural.exe）；省略則在本機以 make 建置")
    parser.add_argument("--models", type=Path, help="Hugging Face 原檔目錄（<dir>/<select|punct>/model.onnx、LICENSE、README.md，"
                        "例如 0c-ime 的 models/）；省略則用 --models-cache 或從 Hugging Face 下載。一律核對 models.lock")
    parser.add_argument("--models-cache", type=Path, default=hf_models.CACHE, help="模型下載快取")
    parser.add_argument("--dictionary", required=True, type=Path, help="將一起出貨的系統字典目錄（模型配對到它）")
    parser.add_argument("--out", required=True, type=Path, help="輸出目錄（不可已存在）")
    parser.add_argument("--go", default="go", help="Go 工具鏈（轉檔用 cmd/0c-qsel）")
    parser.add_argument("--compact-select", action="store_true", help="實驗用，僅選字轉為 qsel v3，補標點固定使用 fp32 v2")
    args = parser.parse_args()
    try:
        print(build(args))
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        print(f"準備神經套件失敗：{error}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
