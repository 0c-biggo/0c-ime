// 更新頁的「新版內容」（#410，ui/update-notes.js）：node --test platforms/settings/test/
// 由 scripts/test_release.py 在有 node 時執行。
'use strict';
const test = require('node:test');
const assert = require('node:assert');

globalThis.window = globalThis;
require('../ui/update-notes.js');
const notes = window.ZcUpdateNotes;

const doc = (overrides = {}) => ({
  schema: 1, ok: true,
  notes: {
    kind: 'update', from: '0.2.17', to: '0.2.19', system: 'Linux',
    versions: [
      { version: '0.2.19', date: '2026-12-15', all: ['更新頁會列出新版的內容。'], system: ['IBus：候選窗不再閃一下。'] },
      { version: '0.2.18', date: '2026-12-10', all: ['符號按 ↓ 可以換的同組符號變多了。'], system: [] },
    ],
    ...overrides,
  },
});

test('有新版：每一版分「所有系統」與這個系統兩組，沒有項目的那一組不列組名', () => {
  const view = notes.model(doc());
  assert.strictEqual(view.kind, 'update');
  assert.strictEqual(view.title, '新版內容');
  assert.strictEqual(view.summary, '從目前的版本到 0.2.19 共 2 個版本，新的在上面。');
  assert.deepStrictEqual(view.versions, [
    { version: '0.2.19', date: '2026-12-15', empty: false, groups: [
      { name: '所有系統', items: ['更新頁會列出新版的內容。'] },
      { name: 'Linux', items: ['IBus：候選窗不再閃一下。'] }] },
    { version: '0.2.18', date: '2026-12-10', empty: false, groups: [
      { name: '所有系統', items: ['符號按 ↓ 可以換的同組符號變多了。'] }] },
  ]);
  assert.strictEqual(view.more, 0);
});

test('組名用 0c-update 給的系統名稱；只有這個系統的項目時只列那一組', () => {
  for (const system of ['Windows', 'macOS', 'Linux']) {
    const view = notes.model(doc({ system, versions: [{ version: '0.2.19', all: [], system: ['工作列圖示換了。'] }] }));
    assert.deepStrictEqual(view.versions[0].groups, [{ name: system, items: ['工作列圖示換了。'] }]);
    assert.strictEqual(view.summary, '', '只更新一版不用說明');
  }
  // 不認得的平台（0c-update 回空字串）不會有這一組；萬一有，組名退回「這個系統」。
  assert.strictEqual(notes.model(doc({ system: '', versions: [{ version: '0.2.19', all: [], system: ['x'] }] })).versions[0].groups[0].name, '這個系統');
});

test('沒有新版：標題是「這一版的內容」', () => {
  const view = notes.model(doc({ kind: 'current', from: '0.2.18', to: '0.2.18', versions: [{ version: '0.2.18', date: '2026-12-10', all: ['一項。'], system: [] }] }));
  assert.strictEqual(view.title, '這一版的內容');
  assert.strictEqual(view.summary, '');
  assert.strictEqual(view.versions.length, 1);
});

test('這一版的改動都在其他系統：照樣列出版本，標成 empty', () => {
  const view = notes.model(doc({ versions: [{ version: '0.2.19', date: '2026-12-15', all: [], system: [] }] }));
  assert.deepStrictEqual(view.versions, [{ version: '0.2.19', date: '2026-12-15', groups: [], empty: true }]);
});

test('跳了很多版：0c-update 沒列出的版本數記在 more，說明裡的版本數也算進去', () => {
  const view = notes.model(doc({ more: 7 }));
  assert.strictEqual(view.more, 7);
  assert.match(view.summary, /共 9 個版本/);
  for (const more of [-1, 1.5, '3', null, {}]) assert.strictEqual(notes.model(doc({ more })).more, 0);
});

test('沒有內容、失敗或格式不對：一律 null（整塊不顯示）', () => {
  for (const bad of [
    null, undefined, '', 'text', 7, [], {},
    { ok: true }, { ok: true, notes: null }, { ok: true, notes: 'x' }, { ok: true, notes: [] },
    { ok: false, error: { code: 'usage', message: '未知命令' } },
    { ok: false, notes: doc().notes },
    { ok: 'true', notes: doc().notes },
    doc({ kind: 'everything' }), doc({ kind: undefined }),
    doc({ versions: null }), doc({ versions: {} }), doc({ versions: [] }),
    doc({ versions: [null, 7, 'x', {}, { version: 19 }, { version: '最新版', all: ['x'] }, { version: '../../etc', all: ['x'] }] }),
  ]) {
    assert.strictEqual(notes.model(bad), null, JSON.stringify(bad));
  }
});

test('壞掉的項目只丟掉它自己；日期不對就不顯示日期', () => {
  const view = notes.model(doc({ versions: [
    { version: '0.2.19', date: '<b>昨天</b>', all: ['好的。', 7, null, '', '   ', { html: '<script>' }, ['x'], '也是好的。'], system: 'Windows：不是陣列' },
    { version: 'bad' },
    { version: '0.2.18', date: 20261210, all: ['舊的。'] },
  ] }));
  assert.deepStrictEqual(view.versions, [
    { version: '0.2.19', date: '', empty: false, groups: [{ name: '所有系統', items: ['好的。', '也是好的。'] }] },
    { version: '0.2.18', date: '', empty: false, groups: [{ name: '所有系統', items: ['舊的。'] }] },
  ]);
});

test('上限：版本數、每組項目數、每項長度（0c-update 已經限制過，這裡是第二道）', () => {
  const versions = Array.from({ length: 50 }, (_, i) => ({ version: '1.0.' + (50 - i), all: Array.from({ length: 100 }, () => '字'.repeat(5000)), system: [] }));
  const view = notes.model(doc({ versions }));
  assert.strictEqual(view.versions.length, 12);
  assert.strictEqual(view.versions[0].version, '1.0.50');
  assert.strictEqual(view.versions[0].groups[0].items.length, 40);
  assert.strictEqual(Array.from(view.versions[0].groups[0].items[0]).length, 600);
  // 系統名稱太長（不是 0c-update 會給的）就不用。
  assert.strictEqual(notes.model(doc({ system: 'x'.repeat(200) })).versions[0].groups[1].name, '這個系統');
});

test('標籤與指令碼只是文字：model 不解析、不改寫', () => {
  const text = '<img src=x onerror=alert(1)> [連結](https://evil.example) `code`';
  assert.deepStrictEqual(notes.model(doc({ versions: [{ version: '0.2.19', all: [text], system: [] }] })).versions[0].groups[0].items, [text]);
});

test('什麼時候重讀：目前版本、待更新版本或進度變了', () => {
  const status = (target, stage) => ({ update: { stage, ...(target ? { target: { version: target } } : {}) } });
  const base = notes.key(status('0.2.19', 'found'), '0.2.18');
  assert.strictEqual(notes.key(status('0.2.19', 'found'), '0.2.18'), base, '每秒的輪詢內容沒變，不重讀');
  assert.notStrictEqual(notes.key(status('0.2.20', 'found'), '0.2.18'), base);
  assert.notStrictEqual(notes.key(status('0.2.19', 'prepared'), '0.2.18'), base);
  assert.notStrictEqual(notes.key(status(null, 'idle'), '0.2.19'), base, '裝好之後換成這一版的內容');
  assert.strictEqual(typeof notes.key(null, ''), 'string');
  assert.strictEqual(typeof notes.key({}, undefined), 'string');
});

test('入口：0.2.19 起的 0c-update 才有 notes 命令；由套件管理員更新時不顯示', () => {
  assert.strictEqual(notes.enabled({ features: { update_notes: true }, updates: 'self' }), true);
  assert.strictEqual(notes.enabled({ features: { update_notes: true } }), true);
  assert.strictEqual(notes.enabled({ features: { update_mode: true, vocab: true }, updates: 'self' }), false, '舊版 0c-update 沒有這個欄位');
  assert.strictEqual(notes.enabled({ features: { update_notes: 'yes' } }), false);
  assert.strictEqual(notes.enabled({ features: { update_notes: true }, updates: 'package-manager' }), false);
  for (const none of [null, undefined, {}, { features: null }]) assert.strictEqual(notes.enabled(none), false);
});

test('完整更新紀錄的網址是官網那一頁（Rust 的 open_url 只放行這一個）', () => {
  assert.strictEqual(notes.MORE_URL, 'https://0c.biggo.com/updates/');
});
