#!/usr/bin/env python3
"""Tests of libqsel that need no model: a small random model in the same format.

  python3 -I qsel_test.py --lib build/libqsel.so

Checks scores against the float64 reference (qsel_reference.py) on random legal
inputs with odd sizes (vocabulary, rows and positions not multiples of the tiles),
that 1, 2 and 3 threads give the same bits, that the packed entry point matches,
that a row with nothing allowed is weighed as onnxruntime does, that the prefix
cache gives the same bits as scoring without it (typing sequences, and inputs where
the prefix must not be reused), and that bad inputs and damaged files are refused.
Needs numpy.
"""
import argparse
import ctypes
import os
import struct
import sys
import tempfile
import zlib

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import qsel_convert as conv  # noqa: E402
import qsel_reference as ref  # noqa: E402
from punct_parity import compare_probs  # noqa: E402
from qsel_parity import NAMES, Inputs, Qsel, build_inputs, pack, random_inputs  # noqa: E402

CFG = dict(hidden=128, layers=2, heads=2, head_dim=64, inter=96, vocab=301, n_bases=20, n_tones=6, n_types=3,
           block=16, reading_type=1, eps=float(np.float32(1e-5)), attn_scale=0.125)


def build(path, seed=1):
    rng = np.random.default_rng(seed)
    D, I, V = CFG['hidden'], CFG['inter'], CFG['vocab']
    out_ids = np.concatenate([[4, 6], np.arange(8, V)]).astype(np.int64)
    cfg = dict(CFG, n_out=len(out_ids), inv_freq=(10000.0 ** (-np.arange(0, 64, 2) / 64)).astype(np.float32))
    blobs = []

    def f32(slot, a):
        a = np.ascontiguousarray(a, np.float32)
        blobs.append((slot, conv.DT_F32, a.shape[0], a.shape[1], a.tobytes()))

    def q4(slot, n, k, scale):
        q = rng.integers(0, 256, (n, k // 2), dtype=np.uint8)
        blobs.append((slot, conv.DT_Q4B16, n, k, q.tobytes()))
        f32(slot + 1, rng.uniform(0.2, 1.0, (n, k // 16)) * scale)
    norm = lambda: 1 + 0.1 * rng.standard_normal((1, D))
    f32(conv.S_EMB_NORM, norm())
    f32(conv.S_FINAL_NORM, norm())
    f32(conv.S_HEAD_DENSE, rng.standard_normal((D, D)) / np.sqrt(D))
    f32(conv.S_HEAD_NORM, norm())
    f32(conv.S_DEC_EMB, rng.standard_normal((V, D)))
    f32(conv.S_BASE_EMB, rng.standard_normal((CFG['n_bases'], D)))
    f32(conv.S_TONE_EMB, rng.standard_normal((CFG['n_tones'], D)))
    f32(conv.S_TYPE_EMB, rng.standard_normal((CFG['n_types'], D)))
    blobs.append((conv.S_OUT_IDS, conv.DT_I64, 1, len(out_ids), out_ids.tobytes()))
    bias = rng.standard_normal((1, V))
    bias[0, np.setdiff1d(np.arange(V), out_ids)] = -np.inf
    f32(conv.S_OUT_BIAS, bias)
    q4(conv.S_OUT_Q, V, D, 0.1)
    for l in range(CFG['layers']):
        b = conv.S_LAYER0 + l * conv.S_LAYER_STRIDE
        if l:
            f32(b + conv.L_ATTN_NORM, norm())
        f32(b + conv.L_MLP_NORM, norm())
        for s_, n, k in ((conv.L_Q_Q, D, D), (conv.L_K_Q, D, D), (conv.L_V_Q, D, D), (conv.L_O_Q, D, D),
                         (conv.L_UP_Q, 2 * I, D), (conv.L_DOWN_Q, D, I)):
            q4(b + s_, n, k, 0.6 / np.sqrt(k))
    data, table = b'', []
    for slot, dt, rows, cols, raw in sorted(blobs):
        data += b'\0' * (-len(data) % 64)  # the smallest alignment the runtime accepts
        table.append((slot, dt, rows, cols, len(data), len(raw)))
        data += raw
    import hashlib
    h = conv.header(cfg, table, conv.DATA_ALIGN, len(data), hashlib.sha256(data).digest(), b'\0' * 32)
    with open(path, 'wb') as f:
        f.write(h + b'\0' * (conv.DATA_ALIGN - len(h)) + data)


def compact_files(tmp, seed=3):
    """同一組 fp32 權重寫成三個檔：fp32（v2）、精簡檔（v3：層內 binary16、輸出層 int16 表，嵌入共用）、
    以及把精簡檔的值解回 fp32 的對照檔（參考實作 qsel_reference 以它當精簡檔的 float64 真值）。"""
    import hashlib
    rng = np.random.default_rng(seed)
    D, I, V = CFG['hidden'], CFG['inter'], CFG['vocab']
    out_ids = np.concatenate([[4, 6], np.arange(8, V)]).astype(np.int64)
    cfg = dict(CFG, n_out=len(out_ids), inv_freq=(10000.0 ** (-np.arange(0, 64, 2) / 64)).astype(np.float32))
    norm = lambda: 1 + 0.1 * rng.standard_normal((1, D))
    t = {conv.S_EMB_NORM: norm(), conv.S_FINAL_NORM: norm(), conv.S_HEAD_DENSE: rng.standard_normal((D, D)) / np.sqrt(D),
         conv.S_HEAD_NORM: norm(), conv.S_DEC_EMB: rng.standard_normal((V, D)) * rng.uniform(0.2, 3, (V, 1)),
         conv.S_BASE_EMB: rng.standard_normal((CFG['n_bases'], D)), conv.S_TONE_EMB: rng.standard_normal((CFG['n_tones'], D)),
         conv.S_TYPE_EMB: rng.standard_normal((CFG['n_types'], D))}
    t[conv.S_DEC_EMB][7] = 0  # 一列全零（縮放 0）
    bias = rng.standard_normal((1, V))
    bias[0, np.setdiff1d(np.arange(V), out_ids)] = -np.inf
    t[conv.S_OUT_BIAS] = bias
    layer = []
    for l in range(CFG['layers']):
        b = conv.S_LAYER0 + l * conv.S_LAYER_STRIDE
        if l:
            t[b + conv.L_ATTN_NORM] = norm()
        t[b + conv.L_MLP_NORM] = norm()
        for s_, n, k in ((conv.L_Q_Q, D, D), (conv.L_K_Q, D, D), (conv.L_V_Q, D, D), (conv.L_O_Q, D, D),
                         (conv.L_UP_Q, 2 * I, D), (conv.L_DOWN_Q, D, I)):
            t[b + s_] = rng.standard_normal((n, k)) * (0.6 / np.sqrt(k))
            layer.append(b + s_)
    f32 = lambda a: np.ascontiguousarray(a, np.float32)
    E = f32(t[conv.S_DEC_EMB])
    mx = np.abs(E).max(1).astype(np.float32)
    sc = (mx / np.float32(32767)).astype(np.float32)  # cmd/0c-qsel -compact と同じ式（compact.go）
    q = np.clip(np.where(sc[:, None] > 0, np.rint(E / np.where(sc > 0, sc, 1)[:, None]), 0), -32767, 32767).astype('<i2')
    tab = q.tobytes() + sc.tobytes()
    eff = (q.astype(np.float32) * sc[:, None])  # 嵌入查表與輸出層面板的 fp32 值
    paths = {n: os.path.join(tmp, n + '.qsel') for n in ('f32', 'compact', 'decoded')}

    def write(path, version, entries, tie=None):
        data, table, offs = b'', [], {}
        for slot, dt, rows, cols, raw in sorted(entries, key=lambda e: e[0]):
            data += b'\0' * (-len(data) % 64)
            offs[slot] = len(data)
            table.append((slot, dt, rows, cols, len(data), len(raw)))
            data += raw
        for slot, src in (tie or {}).items():
            e = [x for x in table if x[0] == src][0]
            table.append((slot, e[1], e[2], e[3], e[4], e[5]))
        table.sort()
        old, conv.VERSION = conv.VERSION, version
        h = conv.header(cfg, table, conv.DATA_ALIGN, len(data), hashlib.sha256(data).digest(), b'\0' * 32)
        conv.VERSION = old
        with open(path, 'wb') as f:
            f.write(h + b'\0' * (conv.DATA_ALIGN - len(h)) + data)

    def common(layer_dt, layer_val, table_entries, tie, out_f32):
        ents = [(s, conv.DT_F32, *f32(v).shape, f32(v).tobytes()) for s, v in t.items()
                if s not in layer and s != conv.S_DEC_EMB]
        ents.append((conv.S_OUT_IDS, conv.DT_I64, 1, len(out_ids), out_ids.tobytes()))
        ents += [(s, layer_dt, *t[s].shape, layer_val(t[s])) for s in layer]
        ents += table_entries
        return ents, tie
    for name, (ldt, lval, tabs, tie, ver) in {
            'f32': (conv.DT_F32, lambda a: f32(a).tobytes(),
                    [(conv.S_DEC_EMB, conv.DT_F32, V, D, E.tobytes()), (conv.S_OUT_Q, conv.DT_F32, V, D, E.tobytes())], None, 2),
            'compact': (conv.DT_F16, lambda a: f32(a).astype('<f2').tobytes(),
                        [(conv.S_DEC_EMB, conv.DT_I16ROW, V, D, tab)], {conv.S_OUT_Q: conv.S_DEC_EMB}, 3),
            'decoded': (conv.DT_F32, lambda a: f32(a).astype('<f2').astype(np.float32).tobytes(),
                        [(conv.S_DEC_EMB, conv.DT_F32, V, D, eff.tobytes()), (conv.S_OUT_Q, conv.DT_F32, V, D, eff.tobytes())], None, 2)}.items():
        ents, tie = common(ldt, lval, tabs, tie, None)
        write(paths[name], ver, ents, tie)
    return paths


def compact_tests(lib, tmp, check, cases=40):
    """精簡檔：跟解回 fp32 的對照檔比（只差輸出層的活化量化）、跟 fp32 檔比、執行緒數、壞檔、v2 檔不得含 v3 的型別。"""
    paths = compact_files(tmp)
    model = ref.load(paths['decoded'])
    f32q = Qsel(lib, paths['f32'], None, 1)
    cq = [Qsel(lib, paths['compact'], None, t) for t in (1, 2, 3)]
    dq = Qsel(lib, paths['decoded'], None, 1)
    rng = np.random.default_rng(11)
    w_ref = w_dec = w_f32 = 0.0
    flips = n = 0
    for i in range(cases):
        x, _ = random_inputs(rng, vocab=CFG['vocab'], n_bases=CFG['n_bases'], max_syllables=12)
        want = ref.forward(model, x)
        got = [q.score(x) for q in cq]
        rel = lambda a, b: float(np.max(np.abs(a - b) / np.maximum(1.0, np.abs(b))))
        w_ref = max(w_ref, rel(got[0], want))
        w_dec = max(w_dec, rel(got[0], dq.score(x)))
        w_f32 = max(w_f32, rel(got[0], f32q.score(x)))
        check(all(np.array_equal(got[0], g) for g in got[1:]), f'compact case {i}: thread counts differ')
    # 輸出層只多了活化量化（每個活化值最多 1/65534 的相對誤差），其餘（嵌入、binary16 層）與對照檔的 fp32 值完全相同
    check(w_ref < 5e-4, f'compact: {w_ref:.2e} from the float64 reference of the decoded weights')
    check(w_f32 < 5e-2, f'compact: {w_f32:.2e} from the fp32 file')
    print(f'compact file: {cases} cases, largest relative difference {w_ref:.2e} from float64 on the decoded weights, '
          f'{w_f32:.2e} from the fp32 file')
    for q in cq + [f32q, dq]:
        q.close()
    raw = bytearray(open(paths['compact'], 'rb').read())
    hdr_len = int.from_bytes(raw[12:16], 'little')
    nt, = struct.unpack_from('<I', raw, 416)
    ent = {}
    for i in range(nt):
        slot, dt, rows, cols, off, ln = struct.unpack_from('<4IQQ', raw, 424 + 32 * i)
        ent[slot] = (424 + 32 * i, dt, rows, cols, off, ln)

    def refused(name, edit_fn):
        b = bytearray(raw)
        edit_fn(b)
        struct.pack_into('<I', b, 16, 0)
        struct.pack_into('<I', b, 16, zlib.crc32(bytes(b[:hdr_len])) & 0xffffffff)
        p = os.path.join(tmp, 'bad3.qsel')
        open(p, 'wb').write(b)
        try:
            Qsel(lib, p, None, 1).close()
            check(False, f'compact: {name} accepted')
        except RuntimeError:
            pass
    sc0 = conv.DATA_ALIGN + ent[conv.S_DEC_EMB][4] + CFG['vocab'] * CFG['hidden'] * 2
    refused('version 2 header with v3 types', lambda b: struct.pack_into('<I', b, 8, 2))
    refused('output table not the embedding table', lambda b: struct.pack_into('<Q', b, ent[conv.S_OUT_Q][0] + 16, 0))
    refused('output table of another dtype', lambda b: struct.pack_into('<I', b, ent[conv.S_OUT_Q][0] + 4, conv.DT_F32))
    refused('NaN scale', lambda b: b.__setitem__(slice(sc0 + 4, sc0 + 8), struct.pack('<f', float('nan'))))
    refused('negative scale', lambda b: b.__setitem__(slice(sc0 + 4, sc0 + 8), struct.pack('<f', -1.0)))
    refused('int16 table in another slot', lambda b: struct.pack_into('<I', b, ent[conv.S_HEAD_DENSE][0] + 4, conv.DT_I16ROW))
    refused('binary16 matrix of the wrong length', lambda b: struct.pack_into('<Q', b, ent[conv.S_LAYER0 + conv.L_Q_Q][0] + 24, 2 * CFG['hidden'] * CFG['hidden'] - 2))


def typing(rng, steps):
    """同一句打字時的請求：前文不變，讀音一次多一個音節或換掉最後一個音節，候選每次都變。"""
    V = CFG['vocab']
    ctx = [int(rng.integers(8, V)) for _ in range(int(rng.choice([0, int(rng.integers(1, 30))])))]
    sounds = [(int(rng.integers(2, CFG['n_bases'])), int(rng.integers(0, 6)))]
    out = []
    while len(out) < steps:
        if len(sounds) < 2 or rng.random() < 0.6:
            sounds.append((int(rng.integers(2, CFG['n_bases'])), int(rng.integers(0, 6))))
        else:
            sounds[-1] = (int(rng.integers(2, CFG['n_bases'])), int(rng.integers(0, 6)))
        n = len(sounds)
        first = [int(rng.integers(8, V)) for _ in range(n)]
        cands = {tuple(first)}
        while len(cands) < int(rng.integers(2, 9)):
            cands.add(tuple(first[i] if rng.random() < 0.6 else int(rng.integers(8, V)) for i in range(n)))
        text = rng.random() < 0.1
        neutral = not text and sounds[-1][1] not in (0, 5) and rng.random() < 0.3
        out.append(build_inputs(ctx, sounds, [list(c) for c in sorted(cands)], text, neutral))
    return out


def prefix_tests(lib, path, check):
    """前綴快取的分數跟不開快取逐位元相同，而且只在確定相同的地方沿用。"""
    plain = Qsel(lib, path, None, 1)
    cached = [Qsel(lib, path, None, t) for t in (1, 3)]
    check(cached[0].prefix_cache(-1) == 3, 'negative prefix rows accepted')
    check(cached[0].prefix_cache(1000) == 0 and cached[1].prefix_cache(24) == 0, 'prefix cache refused')
    rng = np.random.default_rng(336)
    reused = rows = calls = 0
    seqs = [typing(rng, int(rng.integers(3, 9))) for _ in range(12)]
    # 中間插入：重複上一個請求、另一句的請求、候選樹有一列整列遮掉的請求
    seqs.insert(3, [seqs[2][-1]])
    y = {k: v.copy() for k, v in seqs[5][-1].items()}
    y['mask'][0, 0, -1, :] = False
    seqs.insert(6, [y])
    for seq in seqs:
        for x in seq:
            want = plain.score(x).view(np.uint32)
            for q in cached:
                check(np.array_equal(q.score(x).view(np.uint32), want), f'prefix cache changed the scores (call {calls})')
            r, kept, nbytes = cached[0].prefix_info()
            check(0 < kept <= x['proj_pos'].min() and nbytes > 0, f'call {calls}: kept {kept} rows, {nbytes} bytes')
            check(cached[1].prefix_info()[1] <= 24, 'the cache kept more rows than allowed')
            reused, rows, calls = reused + r, rows + x['ids'].shape[-1], calls + 1
    check(reused > rows // 4, f'typing reused only {reused} of {rows} rows')
    print(f'prefix cache: {calls} calls in {len(seqs)} sentences, same bits, {reused} of {rows} rows reused')

    # 投影順序打亂且重複。不參與計分的最後一個投影改指向第 0 列，強制最後一層算完全部列作對照。
    # 跨越注意力、矩陣乘法與 MLP 的分塊邊界，快取關閉、冷啟動及部分重用都要逐位元相同。
    x = build_inputs([8] * 120, [(2, 1), (3, 2)], [[8, 10], [9, 11]])
    L = x['ids'].shape[-1]
    x['target_node'] = np.array([[0, 1], [2, 3]], np.int64)
    for rows in (1, 7, 8, 9, 16, 17, 95, 96, 97):
        x['proj_pos'] = np.array([L - 1, L - rows, L - 1, L - rows, L - 1], np.int64)
        full = x['proj_pos'].copy()
        full[-1] = 0
        want = plain.score(dict(x, proj_pos=full)).view(np.uint32)
        for q in [plain] + cached:
            q.release_pages()
            for _ in range(2):
                got = q.score(x).view(np.uint32)
                check(np.array_equal(got, want), f'last layer changed scores with {rows} output rows')
        check(cached[1].prefix_info()[0] == 24, 'last layer did not preserve partial prefix reuse')

    # 輸入大多相同、但不能全部沿用的情況：沿用的話快取的列會算錯。
    base = typing(np.random.default_rng(5), 3)[-1]
    L = base['ids'].shape[-1]
    S = int(np.nonzero(base['ids'][0] == 3)[0][0]) - 1  # 最後一個音節分支之前的列數
    proj0 = int(base['proj_pos'].min())

    def edited(name, fn, want_reused):
        y = {k: v.copy() for k, v in base.items()}
        fn(y)
        want = plain.score(y).view(np.uint32)
        q = cached[0]
        q.score(base)
        got = q.score(y).view(np.uint32)
        r = q.prefix_info()[0]
        check(np.array_equal(got, want), f'{name}: scores differ from scoring without the cache')
        check(r == want_reused, f'{name}: reused {r} rows, want {want_reused}')
        check(q.prefix_info()[1] <= y['proj_pos'].min(), f'{name}: cached a projected row')
        q.score(y)  # 反過來：快取 y，再算 base
        check(np.array_equal(q.score(base).view(np.uint32), plain.score(base).view(np.uint32)), f'{name}: back to base differs')
    r = S // 2
    edited('same inputs', lambda y: None, proj0)
    edited('a tone changed', lambda y: y['tones'].__setitem__((0, r), (y['tones'][0, r] + 1) % 6), r)
    edited('a position changed', lambda y: y['positions'].__setitem__((0, r), y['positions'][0, r] + 1), r)
    edited('a prefix row attends past the prefix', lambda y: y['mask'].__setitem__((0, 0, r, L - 1), True), r)
    edited('a prefix row attends less', lambda y: y['mask'].__setitem__((0, 0, r, 0), False), r)
    edited('a prefix row attends nothing', lambda y: y['mask'].__setitem__((0, 0, r, slice(None)), False), r)
    edited('a projected row in the prefix', lambda y: y.__setitem__('proj_pos', np.concatenate([[r], y['proj_pos']])), r)
    edited('unordered projections starting at zero',
           lambda y: y.__setitem__('proj_pos', np.append(y['proj_pos'], np.int64(0))), 0)

    # 記憶體要還得回來：關掉快取時，以及記憶體警告（release_pages）時。
    q = cached[0]
    q.score(base)
    check(q.prefix_info()[2] > 0, 'nothing kept')
    q.release_pages()
    check(q.prefix_info()[1:] == (0, 0), 'release_pages kept the prefix')
    q.score(base)
    q.score(base)
    check(q.prefix_info()[0] > 0, 'no reuse after release_pages')
    check(q.prefix_cache(0) == 0 and q.prefix_info()[1:] == (0, 0), 'turning the cache off kept it')
    q.score(base)
    check(q.prefix_info() == (0, 0, 0), 'a cache that is off kept rows')
    # 桌面在記憶體壓力升降時切換快取。恢復後要重新建立前綴，不沿用先前的內容。
    want = plain.score(base).view(np.uint32)
    for rows in (160, 0, 160):
        check(q.prefix_cache(rows) == 0, 'cannot change prefix budget')
        check(np.array_equal(q.score(base).view(np.uint32), want), 'changing prefix budget changed scores')
        check(q.prefix_info()[:2] == (0, min(rows, proj0)), 'stale prefix after budget change')
        check(np.array_equal(q.score(base).view(np.uint32), want), 'repeated request changed scores')
        check(q.prefix_info()[0] == min(rows, proj0), 'prefix did not recover after budget change')
    for h in [plain] + cached:
        h.close()


def pressure_tests(worker, lib, path, check):
    """測試建置的 0c-neural：記憶體壓力通知一到就放掉前綴快取（閒置時也是），解除後下一鍵重建，分數都不變。

    通知從 ZC_NEURAL_TEST_PRESSURE_FD 的 socket 注入，走跟 Windows／macOS 通知相同的 pressure_apply；
    動作 3 讀回前綴快取（上次沿用列數、留著的列數、bytes）。"""
    import socket
    import subprocess
    from contextlib import closing
    from threading import Timer

    ours, theirs = socket.socketpair()
    with ours, theirs, closing(Qsel(lib, path, None, 1)) as plain:
        ours.settimeout(10)
        cmd = [worker, '--model', path, '--threads', '2', '--prefix-rows', '160']
        env = dict(os.environ, ZC_NEURAL_TEST_PRESSURE_FD=str(theirs.fileno()))
        with subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env, pass_fds=[theirs.fileno()]) as p:
            theirs.close()
            # socket 的逾時管不到 stdin／stdout。worker 卡在回覆途中也要能離開阻塞的讀寫。
            watchdog = Timer(30, p.kill)
            try:
                watchdog.start()
                try:
                    check_pressure(p, ours, plain, check)
                finally:
                    watchdog.cancel()
                    watchdog.join()
            finally:
                if p.poll() is None:
                    p.kill()  # Popen 離開 with 時會 wait


def check_pressure(p, ours, plain, check):
    seq = typing(np.random.default_rng(5), 4)
    n = [0]

    def read_exact(size):
        data = p.stdout.read(size)
        if len(data) != size:
            raise EOFError(f'worker stopped or exceeded 30s, received {len(data)} of {size} bytes')
        return data

    def frame():
        size = struct.unpack('<I', read_exact(4))[0]
        return read_exact(size)

    def call(op, body=b''):
        n[0] += 1
        payload = struct.pack('<IB', n[0], op) + body
        p.stdin.write(struct.pack('<I', len(payload)) + payload)
        p.stdin.flush()
        reply = frame()
        check(struct.unpack('<IB', reply[:5]) == (n[0], 0), f'worker refused action {op}')
        return reply[5:]

    def info():
        reused, kept, nbytes = struct.unpack('<IIQ', call(3))
        return reused, kept, nbytes

    def score(x):
        got = np.frombuffer(call(1, pack(x))[4:], np.float32).view(np.uint32)
        check(np.array_equal(got, plain.score(x).view(np.uint32)), 'worker scores differ from the library')

    def notify(level):  # 等 worker 處理完才回來
        try:
            ours.sendall(level)
            check(ours.recv(1) == level, 'pressure notification not acknowledged')
        except TimeoutError as error:
            raise TimeoutError(f'worker did not acknowledge pressure level {level!r} within 10s') from error

    check(frame()[:8] == b'0CNEURAL', 'test worker did not send ready')
    for x in seq[:2]:
        score(x)
    reused, kept, nbytes = info()
    check(reused > 0 and kept > 0 and nbytes > 0, f'prefix cache not in use before pressure: {reused, kept, nbytes}')
    notify(b'1')  # 閒置時收到警告：不等下一次選字就放掉
    check(info()[1:] == (0, 0), 'idle pressure did not release the prefix cache')
    score(seq[2])
    check(info() == (0, 0, 0), 'scoring under pressure kept a prefix')
    notify(b'0')  # 解除：下一鍵重建快取，再下一鍵沿用
    score(seq[2])
    reused, kept, _ = info()
    check(reused == 0 and kept > 0, f'prefix cache not rebuilt after pressure: {reused, kept}')
    score(seq[3])
    check(info()[0] > 0, 'prefix cache not reused after pressure cleared')
    notify(b'1')
    notify(b'0')
    score(seq[3])  # 連續的通知不影響分數
    p.stdin.close()  # 有注入通道開著時照常結束
    check(p.wait(timeout=10) == 0, f'test worker exited {p.returncode}')
    print('memory pressure: idle release, scoring under pressure, recovery')


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--lib', required=True)
    ap.add_argument('--worker', help='make test 建的 0c-neural-test（QSEL_WORKER_TEST），測記憶體壓力')
    ap.add_argument('--cases', type=int, default=60)
    args = ap.parse_args()
    failures = []

    def check(cond, what):
        if not cond:
            failures.append(what)
            print('FAIL', what)
    # float32 的 0.63 略小於 manifest 的 double 0.63。即使只差一個 ULP 也可能改變補標點決定。
    p = np.array([[1, 0, 0], [1, 0, 0], [0.37, 0.63, 0]], dtype=np.float32)
    up = p.copy()
    up[2, 1] = np.nextafter(p[2, 1], np.float32(1))
    check(compare_probs(p, up, 0.63)[1:] == (1, 0), 'punctuation threshold rounding')
    swapped = p[:, [0, 2, 1]]
    check(compare_probs(p, swapped, 0.5)[1:] == (0, 1), 'punctuation label changed')
    check(compare_probs(p, swapped, 0.7)[1:] == (0, 0), 'both labels below threshold')
    for invalid in (np.nan, np.inf):
        bad = p.copy()
        bad[2, 1] = invalid
        try:
            compare_probs(p, bad, 0.63)
            check(False, 'non-finite punctuation probability accepted')
        except ValueError:
            pass
    with tempfile.TemporaryDirectory() as tmp:
        path = os.path.join(tmp, 'tiny.qsel')
        build(path)
        model = ref.load(path)
        q1, q2, q3 = (Qsel(args.lib, path, None, t) for t in (1, 2, 3))
        rng = np.random.default_rng(7)
        worst = 0.0
        for i in range(args.cases):
            x, _ = random_inputs(rng, vocab=CFG['vocab'], n_bases=CFG['n_bases'], max_syllables=12)
            if i % 10 == 9:  # a row with nothing allowed
                x['mask'] = x['mask'].copy()
                x['mask'][0, 0, x['mask'].shape[-1] // 2, :] = False
            want = ref.forward(model, x)
            got = [q.score(x) for q in (q1, q2, q3)]
            d = float(np.max(np.abs(got[0] - want) / np.maximum(1.0, np.abs(want))))
            worst = max(worst, d)
            check(d < 2e-5, f'case {i}: relative difference {d:.2e} from float64')
            check(all(np.array_equal(got[0], g) for g in got[1:]), f'case {i}: thread counts differ')
            buf = pack(x)
            for shift in (0, 3):  # aligned and unaligned buffers
                b = (ctypes.c_char * (len(buf) + shift)).from_buffer_copy(b'\0' * shift + buf)
                out = np.zeros(want.size, np.float32)
                n = ctypes.c_size_t()
                q1.lib.qsel_score_packed.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_void_p,
                                                     ctypes.c_size_t, ctypes.POINTER(ctypes.c_size_t)]
                rc = q1.lib.qsel_score_packed(q1.h, ctypes.addressof(b) + shift, len(buf), out.ctypes.data, out.size,
                                              ctypes.byref(n))
                check(rc == 0 and n.value == want.size and np.array_equal(out, got[0]), f'case {i}: packed (shift {shift})')
        print(f'{args.cases} random cases, largest relative difference from float64 {worst:.2e}')
        prefix_tests(args.lib, path, check)
        if args.worker:
            pressure_tests(args.worker, args.lib, path, check)
        compact_tests(args.lib, tmp, check)

        # refused inputs
        x, _ = random_inputs(rng, vocab=CFG['vocab'], n_bases=CFG['n_bases'], max_syllables=6)
        for name, edit in (('id', lambda y: y['ids'].__setitem__((0, 0), CFG['vocab'])),
                           ('base', lambda y: y['bases'].__setitem__((0, 0), -1)),
                           ('proj_pos', lambda y: y['proj_pos'].__setitem__(0, y['ids'].shape[1])),
                           ('target id', lambda y: y['target_ids'].__setitem__((0, 0), 10 ** 6))):
            y = {k: v.copy() for k, v in x.items()}
            edit(y)
            arrs = {n: np.ascontiguousarray(y[n], dtype=np.uint8 if n == 'mask' else np.int64) for n in NAMES}
            R, N = arrs['target_ids'].shape
            inp = Inputs(arrs['ids'].shape[-1], arrs['proj_pos'].shape[0], R, N, *[arrs[n].ctypes.data for n in NAMES])
            out = np.zeros(R, np.float32)
            check(q1.lib.qsel_score(q1.h, ctypes.byref(inp), out.ctypes.data) == 3, f'bad {name} accepted')
        buf = pack(x)
        out = np.zeros(64, np.float32)
        short = ctypes.create_string_buffer(buf[:-1], len(buf) - 1)
        check(q1.lib.qsel_score_packed(q1.h, ctypes.addressof(short), len(buf) - 1, out.ctypes.data, 64, None) == 3,
              'short packed buffer accepted')
        for q in (q1, q2, q3):
            q.close()

        # damaged files
        raw = open(path, 'rb').read()
        hdr_len = int.from_bytes(raw[12:16], 'little')
        # Keep the checksum valid so the dimension check runs under UBSan.
        bad_heads = bytearray(raw)
        struct.pack_into('<I', bad_heads, 104 + 8, 0x7fffffff)
        struct.pack_into('<I', bad_heads, 16, 0)
        struct.pack_into('<I', bad_heads, 16, zlib.crc32(bad_heads[:hdr_len]))
        for name, bad in (('oversized head count', bad_heads),
                          ('header byte', raw[:200] + bytes([raw[200] ^ 1]) + raw[201:]),
                          ('truncated data', raw[:-100]),
                          ('magic', b'X' + raw[1:])):
            p = os.path.join(tmp, 'bad.qsel')
            open(p, 'wb').write(bad)
            try:
                Qsel(args.lib, p, None, 1)
                check(False, f'{name} accepted')
            except RuntimeError:
                pass
        # header-only file with the data beside it
        cfg_tab = raw[:hdr_len]
        h = bytearray(cfg_tab)
        struct.pack_into('<Q', h, 24, 0)
        struct.pack_into('<I', h, 16, 0)
        struct.pack_into('<I', h, 16, zlib.crc32(bytes(h)) & 0xffffffff)
        hp, dp = os.path.join(tmp, 'tiny.qselh'), os.path.join(tmp, 'tiny.data')
        open(hp, 'wb').write(h)
        open(dp, 'wb').write(raw[conv.DATA_ALIGN:])
        qs = Qsel(args.lib, hp, dp, 2)
        x, _ = random_inputs(rng, vocab=CFG['vocab'], n_bases=CFG['n_bases'], max_syllables=8)
        qa = Qsel(args.lib, path, None, 2)
        check(np.array_equal(qs.score(x), qa.score(x)), 'header-only file differs')
        qs.close()
        qa.close()
    print('ok' if not failures else f'{len(failures)} failures')
    sys.exit(1 if failures else 0)


if __name__ == '__main__':
    main()
