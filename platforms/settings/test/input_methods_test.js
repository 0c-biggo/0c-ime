// 總覽的「倉頡與速成」（#433，ui/input-methods.js）：node --test platforms/settings/test/
// 結果依 0c-update input-methods 的契約（docs/settings-contract.md）。
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');

globalThis.window = globalThis;
require('../ui/input-methods.js');
const L = window.ZcInputMethodsLogic;

const NAMES = { zhuyin: '靈犀注音', cangjie: '靈犀倉頡', quick: '靈犀速成' };
const doc = (added, note = '') => ({ schema: 1, ok: true, note, input_methods: Object.entries(NAMES).map(([kind, name]) => ({ kind, name, added: added.includes(kind) })) });
const failed = (message) => ({ schema: 1, ok: false, error: { code: 'io', message } });

test('只列倉頡與速成，不列注音，也不列不認得的種類', () => {
  const more = doc(['zhuyin', 'quick']);
  more.input_methods.push({ kind: 'future', name: '以後的', added: false });
  assert.deepStrictEqual(L.rowsOf(more), [
    { kind: 'cangjie', name: '靈犀倉頡', added: false }, { kind: 'quick', name: '靈犀速成', added: true }]);
});

test('失敗、看不懂或沒有這兩種：沒有可畫的列', () => {
  for (const bad of [null, undefined, {}, failed('x'), { schema: 1, input_methods: 'x' }, { schema: 1, input_methods: [null, { kind: 'zhuyin', name: '靈犀注音', added: true }] }]) {
    assert.strictEqual(L.rowsOf(bad), null);
  }
});

// 不碰真的 DOM：h() 做出節點樹，按鈕的 onclick 直接呼叫。replies 依序是每次 invoke 的回應（Error 表示失敗，函式則呼叫它）。
function mount(replies, mac = false) {
  globalThis.document = { body: {}, activeElement: null, querySelector: () => null };
  const calls = [];
  const toasts = [];
  let renders = 0;
  const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat().filter((k) => k != null) });
  const ui = window.ZcInputMethods({
    h, row: (left, right) => h('row', {}, left, right), toast: (...t) => toasts.push(t), render: () => { renders += 1; },
    errorText: (error) => (error && error.message) || '發生未知的錯誤。', isMac: () => mac,
    invoke: async (command, args) => {
      calls.push([command, args.add]);
      let reply = replies.shift();
      if (typeof reply === 'function') reply = await reply();
      if (reply instanceof Error) throw reply.message;
      return reply;
    },
  });
  const text = (node) => (typeof node === 'string' ? node : node.kids.map(text).join(''));
  const buttons = (node) => (typeof node === 'string' ? [] : [...(node.tag === 'button' ? [node] : []), ...node.kids.flatMap(buttons)]);
  return {
    ui, calls, toasts, renders: () => renders,
    rows: () => (ui.section()[1] ? ui.section()[1].kids.map((r) => r.kids.map(text).join('|')) : null),
    buttons: () => ui.section().flatMap(buttons),
  };
}

test('查不到清單：說明原因、沒有按鈕；之後查到了就換成兩列', async () => {
  for (const reply of [new Error('讀不到清單'), failed('讀不到清單')]) {
    const m = mount([reply, doc([])]);
    assert.deepStrictEqual(m.ui.section(), []); // 還沒查完
    await m.ui.refresh();
    assert.deepStrictEqual([m.ui.section()[1].kids, m.buttons(), m.toasts], [['現在沒辦法在這裡加入：讀不到清單'], [], []]);
    await m.ui.refresh();
    assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成|加入']);
  }
});

test('macOS 加入中：先說系統會問、第一次問兩次，加入後收掉', async () => {
  const m = mount([doc([]), doc(['quick']), doc(['quick'])], true);
  await m.ui.refresh();
  const adding = m.buttons()[1].attrs.onclick();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成' + L.MAC_ASKS + '|加入中…']);
  assert.match(L.MAC_ASKS, /「允許」.*兩次/);
  await adding;
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成|已加入']);
});

test('加入成功：加入中停用兩顆按鈕，重新查詢後顯示「已加入」', async () => {
  const m = mount([doc(['zhuyin']), doc(['zhuyin', 'cangjie']), doc(['zhuyin', 'cangjie'])]);
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成|加入']);
  const adding = m.buttons()[0].attrs.onclick();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入中…', '靈犀速成|加入']);
  assert.ok(m.buttons().every((b) => b.attrs.disabled));
  await adding;
  assert.deepStrictEqual(m.calls, [['input_methods', null], ['input_methods', 'cangjie'], ['input_methods', null]]);
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|已加入', '靈犀速成|加入']);
  assert.deepStrictEqual(m.toasts, [['已加入靈犀倉頡。', 'ok']]);
});

test('還要使用者做一步：note 在那一列下面；之後查到已加入就收掉', async () => {
  const note = '請在跳出的詢問按「允許」';
  const m = mount([doc(['zhuyin']), doc(['zhuyin'], note), doc(['zhuyin']), doc(['zhuyin', 'quick'])]);
  await m.ui.refresh();
  await m.buttons()[1].attrs.onclick();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成' + note + '|加入']);
  assert.deepStrictEqual(m.toasts, []);
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成|已加入']);
});

test('已加入但還有一步（例如重新登入）：note 留著，重查也不收', async () => {
  const added = ['zhuyin', 'quick'];
  const m = mount([doc(['zhuyin']), doc(added, '重新登入後可用'), doc(added), doc(['cangjie', ...added])]);
  await m.ui.refresh();
  await m.buttons()[1].attrs.onclick();
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|已加入', '靈犀速成重新登入後可用|已加入']);
});

test('加入失敗：顯示原因，按鈕留著；連重查都失敗時這一段也還在', async () => {
  for (const [reply, again] of [[failed('系統拒絕'), doc(['zhuyin'])], [new Error('系統拒絕'), failed('讀不到清單')]]) {
    const m = mount([doc(['zhuyin']), reply, again]);
    await m.ui.refresh();
    await m.buttons()[1].attrs.onclick();
    assert.deepStrictEqual(m.toasts, [['沒有加入靈犀速成：系統拒絕', 'error']]);
    assert.deepStrictEqual(m.rows(), ['靈犀倉頡|加入', '靈犀速成|加入']);
    assert.ok(m.buttons().every((b) => !b.attrs.disabled));
  }
});

test('回報失敗但重查已經加入：算加入了，不說沒加入', async () => {
  const m = mount([doc(['zhuyin']), failed('讀不到清單'), doc(['zhuyin', 'quick'])]);
  await m.ui.refresh();
  await m.buttons()[1].attrs.onclick();
  assert.deepStrictEqual(m.toasts, [['已加入靈犀速成。', 'ok']]);
});

test('回報成功但清單還沒列出來、也沒有說明：照實說', async () => {
  const m = mount([doc(['zhuyin']), doc(['zhuyin']), doc(['zhuyin'])]);
  await m.ui.refresh();
  await m.buttons()[1].attrs.onclick();
  assert.strictEqual(m.toasts[0][1], 'warn');
  assert.match(m.toasts[0][0], /還沒有列出靈犀速成/);
});

test('加入之前發出、之後才回來的查詢不蓋掉加入的結果', async () => {
  let release;
  const slow = new Promise((resolve) => { release = resolve; });
  const m = mount([doc(['zhuyin']), () => slow, doc(['zhuyin', 'cangjie']), doc(['zhuyin', 'cangjie'])]);
  await m.ui.refresh();
  const stale = m.ui.refresh();
  await m.buttons()[0].attrs.onclick();
  release(doc(['zhuyin']));
  await stale;
  assert.deepStrictEqual(m.rows(), ['靈犀倉頡|已加入', '靈犀速成|加入']);
});

test('狀態沒變就不重畫', async () => {
  const m = mount([doc(['zhuyin']), doc(['zhuyin'])]);
  await m.ui.refresh();
  await m.ui.refresh();
  assert.strictEqual(m.renders(), 1);
});

test('index.html 在 app.js 之前載入 input-methods.js', () => {
  const html = fs.readFileSync(path.join(__dirname, '../ui/index.html'), 'utf8');
  assert.ok(html.indexOf('src="input-methods.js"') > 0 && html.indexOf('src="input-methods.js"') < html.indexOf('src="app.js"'));
});
