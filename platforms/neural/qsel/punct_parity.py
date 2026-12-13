#!/usr/bin/env python3
"""補標點模型：qsel（qsel_punct）跟 onnxruntime 逐值比對。

輸入照 punct_runtime.py 的雙向套件：[BOS=1][任務=7] 原文的字 id（字表外為 UNK=4），一個窗口最多 128 字。
案例是隨機的字 id（含 UNK），以及 --text 檔裡的句子（照字表編碼，切成 1–128 字）。比對每個位置每個
標點的機率 |qsel - ort| <= --tol。即使在容差內，只要跨過門檻或改變要補的標點也算失敗。

  python3 -I punct_parity.py --lib libqsel.so --qsel punct.qsel --onnx model.onnx --vocab vocab.json \\
      [--text sentences.txt] --random 200

需要 numpy 與 onnxruntime。
"""
import argparse
import ctypes
import json

import numpy as np


class Punct:
    def __init__(self, lib, path, threads):
        self.lib = ctypes.CDLL(lib)
        self.lib.qsel_open.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_int, ctypes.POINTER(ctypes.c_void_p)]
        self.lib.qsel_punct.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_int64, ctypes.c_void_p]
        self.lib.qsel_kind.argtypes = self.lib.qsel_classes.argtypes = [ctypes.c_void_p]
        self.lib.qsel_strerror.restype = ctypes.c_char_p
        self.h = ctypes.c_void_p()
        rc = self.lib.qsel_open(path.encode(), None, threads, ctypes.byref(self.h))
        if rc:
            raise RuntimeError(f'qsel_open: {self.lib.qsel_strerror(rc).decode()}')
        assert self.lib.qsel_kind(self.h) == 1, 'not a punctuation model'
        self.classes = self.lib.qsel_classes(self.h)

    def probs(self, ids):
        ids = np.ascontiguousarray(ids, np.int64)
        out = np.zeros((len(ids), self.classes), np.float32)
        rc = self.lib.qsel_punct(self.h, ids.ctypes.data, len(ids), out.ctypes.data)
        if rc:
            raise RuntimeError(f'qsel_punct: {self.lib.qsel_strerror(rc).decode()}')
        return out


def compare_probs(ref, got, threshold):
    if ref.shape != got.shape:
        raise ValueError(f'probability shapes differ: {ref.shape} vs {got.shape}')
    if not np.isfinite(ref).all() or not np.isfinite(got).all():
        raise ValueError('non-finite probability')

    def decisions(probs):
        # 跳過 BOS、任務與「不補」類別。Go 與舊 Python worker 都先把機率轉成 double 再比門檻。
        p = probs[2:, 1:]
        k = p.argmax(axis=1)
        return k, p[np.arange(len(k)), k].astype(np.float64) >= threshold

    kr, thr_r = decisions(ref)
    kg, thr_g = decisions(got)
    return (float(np.abs(got - ref).max()), int((thr_r != thr_g).sum()),
            int(((kr != kg) & (thr_r | thr_g)).sum()))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--lib', required=True)
    ap.add_argument('--qsel', required=True)
    ap.add_argument('--onnx', required=True)
    ap.add_argument('--vocab', required=True)
    ap.add_argument('--text', help='每行一句；照字表編碼')
    ap.add_argument('--random', type=int, default=100)
    ap.add_argument('--threads', type=int, default=2)
    ap.add_argument('--threshold', type=float, default=0.63)
    ap.add_argument('--tol', type=float, default=1e-5)
    ap.add_argument('--seed', type=int, default=95)
    a = ap.parse_args()
    if not np.isfinite(a.tol) or a.tol < 0 or not 0 <= a.threshold <= 1:
        ap.error('expected finite --tol >= 0 and --threshold in [0, 1]')
    import onnxruntime as ort
    o = ort.SessionOptions()
    o.intra_op_num_threads = a.threads
    o.inter_op_num_threads = 1
    o.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
    o.add_session_config_entry('session.intra_op.allow_spinning', '0')
    sess = ort.InferenceSession(a.onnx, o, providers=['CPUExecutionProvider'])
    q = Punct(a.lib, a.qsel, a.threads)
    chars = {c: i + 8 for i, c in enumerate(json.load(open(a.vocab, encoding='utf-8'))['characters'])}
    vocab = max(chars.values()) + 1
    rng = np.random.default_rng(a.seed)
    cases = []
    for i in range(a.random):
        n = int(rng.integers(1, 129))
        src = [4 if rng.random() < 0.03 else int(rng.integers(8, vocab)) for _ in range(n)]
        cases.append((f'random:{i}', src))
    if a.text:
        k = 0
        for line in open(a.text, encoding='utf-8'):
            s = [chars.get(c, 4) for c in line.strip()]
            while s:
                n = int(rng.integers(1, 129))
                cases.append((f'text:{k}', s[:n]))
                s, k = s[n:], k + 1
    if not cases:
        ap.error('no punctuation cases')
    worst, fails, flips_thr, flips_arg, positions = 0.0, 0, 0, 0, 0
    for name, src in cases:
        ids = np.array([1, 7] + src, np.int64)
        ref = sess.run(['probs'], {'ids': ids[None]})[0]
        got = q.probs(ids)
        d, changed_thr, changed_arg = compare_probs(ref, got, a.threshold)
        worst = max(worst, d)
        flips_thr += changed_thr
        flips_arg += changed_arg
        positions += len(src)
        if d > a.tol or changed_thr or changed_arg:
            fails += 1
            print(f'{name:12s} L={len(ids):4d} max|d|={d:.3e} threshold={changed_thr} punctuation={changed_arg} FAIL')
    print(f'cases={len(cases)} positions={positions} fail={fails} max|d|={worst:.3e} '
          f'threshold decisions differ={flips_thr} punctuation differs={flips_arg}')
    return 1 if fails else 0


if __name__ == '__main__':
    raise SystemExit(main())
