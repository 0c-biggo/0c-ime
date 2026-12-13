#!/usr/bin/env python3
"""Fuzz 0c-neural (best built with -fsanitize=address,undefined): its stdin protocol and qsel_open.

  python3 -I qsel_fuzz.py --worker build/asan/0c-neural [--seconds 40] [--seed 1]

Uses the small random selection model of qsel_test.py (no real model needed). Two parts, sharing the time budget:

- protocol: valid requests, mutated requests (bytes, truncation, header fields at the limits), random bytes and
  wrong action codes, against workers with 1 and 4 threads and with the prefix cache on. Valid requests must
  succeed; anything else must be refused with a status while the worker keeps serving; the worker must exit 0
  when stdin closes, with nothing from the sanitizers.
- model file: header, tensor table and weights damaged with the header CRC recomputed (so the parser, not the CRC
  check, sees them), and truncation. The worker must refuse (exit 1, one line) or serve; never crash.

A failure prints the worker's stderr and writes the input that caused it next to --out.
Needs numpy. Exit status 1 on any finding.
"""
import argparse
import os
import struct
import subprocess
import sys
import tempfile
import time
import zlib

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import qsel_test  # noqa: E402
from qsel_parity import pack, random_inputs  # noqa: E402

EINPUT = 3
ENV = dict(os.environ, ASAN_OPTIONS='detect_leaks=1:halt_on_error=1',
           UBSAN_OPTIONS='print_stacktrace=1:halt_on_error=1')


class Died(Exception):
    pass


def read(p, n):
    b = b''
    while len(b) < n:
        c = p.stdout.read(n - len(b))
        if not c:
            raise Died
        b += c
    return b


def start(worker, model, threads, prefix):
    args = [worker, '--model', model, '--threads', str(threads)]
    if prefix:
        args += ['--prefix-rows', str(prefix)]
    p = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=ENV)
    ready = read(p, struct.unpack('<I', read(p, 4))[0])
    if ready[:8] != b'0CNEURAL':
        raise SystemExit('0c-neural did not send ready')
    return p


def mutate(rng, b):
    b = bytearray(b)
    k = int(rng.integers(0, 6))
    if k == 0 and b:
        for _ in range(int(rng.integers(1, 8))):
            b[int(rng.integers(0, len(b)))] = int(rng.integers(0, 256))
    elif k == 1:
        b = b[:int(rng.integers(0, len(b) + 1))]
    elif k == 2:
        b += rng.integers(0, 256, int(rng.integers(1, 64)), dtype=np.uint8).tobytes()
    elif k == 3 and len(b) >= 32:
        limits = [0, 1, -1, 2, 4095, 4096, 4097, 1 << 20, (1 << 20) + 1, 1 << 31, (1 << 63) - 1, -(1 << 63)]
        i = int(rng.integers(0, 4))
        b[i * 8:i * 8 + 8] = struct.pack('<q', limits[int(rng.integers(0, len(limits)))])
    elif k == 4 and len(b) > 40:
        i = int(rng.integers(4, len(b) // 8))
        b[i * 8:i * 8 + 8] = struct.pack('<q', int(rng.choice([-1, 1 << 31, (1 << 63) - 1, -(1 << 63), 1 << 20])))
    else:
        b = bytearray(rng.integers(0, 256, len(b), dtype=np.uint8).tobytes())
    return bytes(b)


def protocol(a, model, deadline, rng):
    counts = {}
    configs = [(1, 0), (4, 0), (2, 160)]
    n = 0
    while time.time() < deadline:
        threads, prefix = configs[n % len(configs)]
        p = start(a.worker, model, threads, prefix)
        for i in range(400):
            r = rng.random()
            op = 1
            x, _ = random_inputs(rng, vocab=qsel_test.CFG['vocab'], n_bases=qsel_test.CFG['n_bases'], max_syllables=12)
            body = pack(x)
            if r < 0.35:
                what = 'valid'
            elif r < 0.85:
                what, body = 'mutated', mutate(rng, body)
            elif r < 0.95:
                what, body = 'random', rng.integers(0, 256, int(rng.integers(0, 600)), dtype=np.uint8).tobytes()
            else:
                what, op = 'wrong action', int(rng.choice([0, 2, 3, 255]))
            payload = struct.pack('<IB', i, op) + body
            try:
                p.stdin.write(struct.pack('<I', len(payload)) + payload)
                p.stdin.flush()
                rep = read(p, struct.unpack('<I', read(p, 4))[0])
            except (Died, BrokenPipeError):
                p.wait(timeout=60)
                return fail(a, f'protocol: worker died on a {what} request (action {op}, {len(body)} bytes, '
                               f'threads {threads}, prefix {prefix}), exit {p.returncode}',
                            p.stderr.read(), 'request.bin', struct.pack('<I', len(payload)) + payload)
            seq, status = struct.unpack('<IB', rep[:5])
            if seq != i or (what == 'valid' and status != 0) or status not in (0, EINPUT):
                p.kill()
                return fail(a, f'protocol: {what} request {i} got sequence {seq} status {status}', b'',
                            'request.bin', struct.pack('<I', len(payload)) + payload)
            counts[what] = counts.get(what, 0) + 1
            if time.time() > deadline:
                break
        p.stdin.close()
        rc = p.wait(timeout=120)
        err = p.stderr.read()
        if rc != 0 or err.strip():
            return fail(a, f'protocol: worker exit {rc} after stdin closed', err, None, None)
        n += 1
    print('protocol:', ', '.join(f'{v} {k}' for k, v in sorted(counts.items())), f'({n} workers)')
    return True


def fix_crc(b):
    hbytes = struct.unpack_from('<I', b, 12)[0]
    if 20 <= hbytes <= len(b):
        h = bytearray(b[:hbytes])
        h[16:20] = bytes(4)
        struct.pack_into('<I', b, 16, zlib.crc32(bytes(h)))


def model_files(a, model, tmp, deadline, rng):
    orig = open(model, 'rb').read()
    hbytes = struct.unpack_from('<I', orig, 12)[0]
    check = bytearray(orig)
    fix_crc(check)
    if bytes(check) != orig:
        raise SystemExit('qsel_fuzz: the header CRC is not what this script recomputes')
    path = os.path.join(tmp, 'damaged.qsel')
    counts = {'refused': 0, 'served': 0}
    while time.time() < deadline:
        b = bytearray(orig)
        k = int(rng.integers(0, 5))
        if k == 0:
            for _ in range(int(rng.integers(1, 6))):
                j = int(rng.integers(0, min(hbytes, 600)))
                if not 16 <= j < 20:
                    b[j] = int(rng.integers(0, 256))
        elif k == 1:
            for _ in range(int(rng.integers(1, 6))):
                b[int(rng.integers(416, hbytes))] = int(rng.integers(0, 256))
        elif k == 2:
            j = int(rng.integers(0, hbytes - 8)) & ~3
            j = 24 if 16 <= j < 20 else j
            struct.pack_into('<I', b, j, int(rng.choice([0, 1, 0xffffffff, 0x7fffffff, 4096, 1 << 24, len(orig), hbytes])))
        elif k == 3:
            b = b[:int(rng.integers(0, len(b)))]
        else:
            for _ in range(64):
                b[int(rng.integers(hbytes, len(b)))] = int(rng.integers(0, 256))
        if k != 3 and len(b) >= 20:
            fix_crc(b)
        open(path, 'wb').write(b)
        p = subprocess.run([a.worker, '--model', path, '--threads', '2', '--prefix-rows', '64'], input=b'',
                           capture_output=True, env=ENV, timeout=120)
        if p.returncode not in (0, 1) or b'Sanitizer' in p.stderr or b'runtime error' in p.stderr:
            return fail(a, f'model file: exit {p.returncode}', p.stderr, 'model.qsel', bytes(b))
        counts['served' if p.returncode == 0 else 'refused'] += 1
    print(f"model file: {counts['refused']} refused, {counts['served']} served")
    return True


def fail(a, what, stderr, name, data):
    print('FAIL', what)
    if stderr:
        print(stderr.decode(errors='replace')[-4000:])
    if name:
        os.makedirs(a.out, exist_ok=True)
        dest = os.path.join(a.out, name)
        open(dest, 'wb').write(data)
        print('input written to', dest)
    return False


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--worker', required=True)
    ap.add_argument('--seconds', type=float, default=40)
    ap.add_argument('--seed', type=int, default=1)
    ap.add_argument('--out', default='.', help='directory for the input of a failure')
    a = ap.parse_args()
    rng = np.random.default_rng(a.seed)
    start_t = time.time()
    with tempfile.TemporaryDirectory() as tmp:
        model = os.path.join(tmp, 'tiny.qsel')
        qsel_test.build(model)
        ok = protocol(a, model, start_t + a.seconds * 0.7, rng)
        ok = ok and model_files(a, model, tmp, start_t + a.seconds, rng)
    sys.exit(0 if ok else 1)


if __name__ == '__main__':
    main()
