"""起三個私有引擎跑 main.swift：正式、缺字根詞庫（之後換成正式）、不認得 kind 的舊引擎。

用法：run.py <0c-server> <資料包> <測試程式>；資料包用 scripts/native_toy.go 產生的。
"""
import json
import pathlib
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import threading
import time


def frame(peer):
    def exact(size):
        data = b""
        while len(data) < size:
            chunk = peer.recv(size - len(data))
            if not chunk:
                raise EOFError
            data += chunk
        return data
    return json.loads(exact(struct.unpack("<I", exact(4))[0]))


def send(peer, value):
    body = json.dumps(value).encode()
    peer.sendall(struct.pack("<I", len(body)) + body)


def old_engine(client, target):
    """拿掉 kind 與 input_kind，等同不認得它們的引擎。"""
    try:
        with client, socket.socket(socket.AF_UNIX) as upstream:
            upstream.connect(target)
            while True:
                request = frame(client)
                request.pop("kind", None)
                send(upstream, request)
                reply = frame(upstream)
                reply.get("info", {}).pop("input_kind", None)
                send(client, reply)
    except (EOFError, BrokenPipeError, ConnectionResetError):
        pass


with tempfile.TemporaryDirectory(prefix="zigen-", dir="/private/tmp") as temporary:
    root = pathlib.Path(temporary)
    data, missing = pathlib.Path(sys.argv[2]), root / "missing"
    shutil.copytree(data, missing)
    shutil.rmtree(missing / "zigen")
    engines = []

    def start(name, pack):
        home = root / name
        home.mkdir(exist_ok=True)
        (home / "settings.json").write_text(json.dumps({"schema": 1, "selection": "statistical", "punctuation": False,
            "english_autocomplete": False, "mixed_input": False, "mode_memory": "native", "start_mode": "zhuyin", "toggle_key": "right"}))
        path = home / "engine.sock"
        log = (home / "log").open("a")
        process = subprocess.Popen([sys.argv[1], "-socket", str(path), "-data", str(pack), "-user", str(home / "user.json")],
                                   stdout=log, stderr=log)
        engines.append(process)
        deadline = time.monotonic() + 10
        while True:
            try:
                with socket.socket(socket.AF_UNIX) as probe:
                    probe.connect(str(path))
                return process
            except OSError:
                if process.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError(f"引擎 {name} 沒有啟動：{(home / 'log').read_text()}")
                time.sleep(0.02)

    def accept(listener, target):
        while True:
            try:
                client, _ = listener.accept()
            except OSError:
                return
            threading.Thread(target=old_engine, args=(client, target), daemon=True).start()

    test = None
    try:
        start("full", data)
        old = root / "old.sock"
        listener = socket.socket(socket.AF_UNIX)
        listener.bind(str(old))
        listener.listen()
        threading.Thread(target=accept, args=(listener, str(root / "full/engine.sock")), daemon=True).start()
        begin, swap = root / "begin", root / "swap"
        test = subprocess.Popen([sys.argv[3], str(root / "full/engine.sock"), str(root / "later/engine.sock"), str(old), str(begin), str(swap)])
        later, deadline = None, time.monotonic() + 60
        while test.poll() is None:
            if time.monotonic() > deadline:
                raise RuntimeError("測試逾時")
            if later is None and begin.exists():
                later = start("later", missing)
            if swap.exists():
                swap.unlink()
                later.terminate()
                later.wait(timeout=10)
                start("later", data)
                pathlib.Path(str(swap) + ".done").touch()
            time.sleep(0.02)
        result = test.returncode
    finally:
        for process in [test, *engines]:
            if process and process.poll() is None:
                process.kill()
                process.wait(timeout=5)
sys.exit(result)
