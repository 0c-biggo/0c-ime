// 總覽的「輸入法」與匯入碼表（#433、#463，ui/input-methods.js）：node --test platforms/settings/test/*_test.js
// 結果依 0c-update input-methods 與 tables 的契約（docs/settings-contract.md、docs/zigen-tables.md）。
// 前半是沒有 features.tables 的 0c-update（只有倉頡與速成、只能加入），後半是有的。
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
    errorText: (error) => (error && error.message) || '發生未知的錯誤。', isMac: () => mac, platform: () => 'linux/x86_64', hasTables: () => false, visible: () => true,
    invoke: async (command, args) => {
      calls.push([command, args.action, args.kind]);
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
  assert.deepStrictEqual(m.calls, [['input_methods', null, null], ['input_methods', 'add', 'cangjie'], ['input_methods', null, null]]);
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

// ---- 有 features.tables 的 0c-update（#463） ----

const FOUND = { supported: true, path: 'C:\\Program Files\\BoshiamyTIP\\liu-uni.tab' };
const METHODS = { cangjie: '靈犀倉頡', quick: '靈犀速成', array: '靈犀行列', dayi: '靈犀大易', lingmi: '靈米', table: '靈犀自訂碼表' };
const ready = (file, stamp = 1) => ({ state: 'ready', file, chars: 13000, imported_at: stamp });

test('碼表的狀態：看不懂就是 null；supported 為假時不用 path', () => {
  const none = [{ kind: 'lingmi', state: 'none' }, { kind: 'table', state: 'none' }];
  assert.deepStrictEqual(L.tablesOf({ ok: true, tables: none, installed: FOUND }).installed, FOUND);
  assert.deepStrictEqual(L.tablesOf({ ok: true, tables: none, installed: { supported: false, path: '/x' } }).installed, { supported: false, path: '' });
  assert.deepStrictEqual(L.tablesOf({ ok: true, tables: none }).installed, { supported: false, path: '' });
  for (const bad of [null, {}, failed('x'), { tables: 'x' }, { tables: none.slice(1) }, { tables: [{ kind: 'lingmi', state: 'new' }, none[1]] }]) assert.strictEqual(L.tablesOf(bad), null);
});

test('怎麼切過去依平台寫；macOS 要按允許時寫兩次', () => {
  assert.strictEqual(L.switchHint('windows/x86_64'), '按 Win＋空白切換。');
  assert.strictEqual(L.switchHint('macos/aarch64'), '按 Control＋空白，或從選單列切換。');
  assert.strictEqual(L.switchHint('linux/x86_64'), '從輸入法選單切換。');
  assert.strictEqual(L.switchHint(''), '從輸入法選單切換。');
});

test('原本的碼表沒有變動：確定還在才說，命令說過就不重複', () => {
  assert.strictEqual(L.failedText('讀不懂這個檔案。', true), '讀不懂這個檔案。原本的碼表沒有變動。');
  assert.strictEqual(L.failedText('逾時', true), '逾時。原本的碼表沒有變動。');
  assert.strictEqual(L.failedText('讀不懂，原本的碼表還在。', true), '讀不懂，原本的碼表還在。');
  assert.strictEqual(L.failedText('逾時', false), '逾時');
});

// 假的 0c-update：state 是 { added, tables, installed, kinds }，kinds 是它認得的輸入法，沒寫就是全部；on[命令] 可以換掉某個命令的回應（丟出的字串是呼叫失敗）。
// 每按一下過一秒；連按兩下時第二下只隔 wait 毫秒。
let clock = 0;
Date.now = () => clock;

function mountTables(state, { platform = 'windows/x86_64', on = {} } = {}) {
  const body = {};
  const main = { scrollTop: 9 };
  const calls = [];
  const toasts = [];
  let ui = null;
  let focused = null;
  let visible = true;
  let hasTables = true;
  const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat().filter((k) => k != null && k !== false) });
  const text = (node) => (typeof node === 'string' ? node : node.kids.map(text).join(''));
  const nodes = (node) => (typeof node === 'string' ? [] : [node, ...node.kids.flatMap(nodes)]);
  const all = () => (ui.importPage() || ui.section()).flatMap(nodes);
  const find = (focus) => all().find((node) => node.attrs['data-focus'] === focus);
  // querySelector 只認這個模組用的三種寫法；焦點留在還按得到的控制項上，重畫後停用或不見就掉到 body。
  globalThis.document = {
    body, get activeElement() { return focused && find(focused) && !find(focused).attrs.disabled ? focused : body; },
    querySelector: (selector) => {
      if (selector === 'main') return main;
      const [, prefix, name, enabled] = selector.match(/^\[data-focus(\^?)="([^"]+)"\](:not\(:disabled\))?$/);
      const node = all().find(({ attrs }) => attrs['data-focus'] && (prefix ? attrs['data-focus'].startsWith(name) : attrs['data-focus'] === name) && !(enabled && attrs.disabled));
      return node ? { focus: () => { if (!node.attrs.disabled) focused = node.attrs['data-focus']; } } : null;
    },
  };
  const methods = () => ({ ok: true, note: '', input_methods: (state.kinds || Object.keys(METHODS)).map((kind) => ({ kind, name: METHODS[kind], added: state.added.includes(kind) })) });
  const tables = () => ({ ok: true, tables: ['lingmi', 'table', ...(state.tables.dayi ? ['dayi'] : [])].map((kind) => ({ kind, state: 'none', ...(state.tables[kind] || {}) })), installed: state.installed || { supported: false } });
  const commands = {
    input_methods: ({ action, kind }) => {
      state.added = state.added.filter((other) => other !== kind).concat(action === 'add' ? kind : []);
      return methods();
    },
    tables_command: ({ delete: kind }) => {
      if (kind) {
        if (kind === 'dayi') state.tables.dayi = { state: 'none' };
        else delete state.tables[kind];
        state.added = state.added.filter((other) => other !== kind);
      }
      return tables();
    },
    import_table: ({ kind, source, value }) => {
      const had = state.tables[kind]?.state === 'ready';
      state.tables[kind] = ready(source === 'download' ? 'dayi.bin' : source === 'installed' ? 'liu-uni.tab' : value.split('/').pop(), calls.length);
      if (had) return { ...tables(), apply: { state: 'applied' } };
      state.added.push(kind);
      return { ...tables(), ...methods(), apply: { state: 'applied' } };
    },
    pick_table_file: () => null,
    cancel_import: () => null,
  };
  ui = window.ZcInputMethods({
    h, row: (left, right) => h('row', {}, left, right), toast: (...t) => toasts.push(t), render: () => {}, errorText: (error) => (error && error.message) || '發生未知的錯誤。',
    isMac: () => platform.startsWith('macos/'), platform: () => platform, hasTables: () => hasTables, visible: () => visible,
    invoke: async (command, args) => {
      if (!(command in commands)) throw new Error('沒有這個指令：' + command);
      const query = (command === 'input_methods' && !args.action) || (command === 'tables_command' && !args.delete);
      if (!query) calls.push([command, ...Object.values(args || {}).filter((value) => value != null)]);
      const reply = on[(query ? 'query_' : '') + command];
      return reply ? reply(args, commands[command]) : commands[command](args || {});
    },
  });
  const button = (focus) => { const node = find(focus); assert.ok(node, '沒有 ' + focus); assert.ok(!node.attrs.disabled, focus + ' 停用中'); return node; };
  return {
    ui, state, calls, toasts, main, find, text, focused: () => (document.activeElement === body ? null : focused),
    press: (focus, wait = 1000) => { clock += wait; focused = focus; return button(focus).attrs.onclick(); },
    hide: () => { visible = false; }, old: () => { hasTables = false; },
    type: (value) => find('table-url').attrs.oninput({ target: { value } }),
    submit: () => { focused = 'table-download'; button('table-download'); return all().find((node) => node.tag === 'form').attrs.onsubmit({ preventDefault() {} }); },
    page: () => (ui.importPage() || []).map(text),
    rows: () => ui.section().filter((node) => node.attrs.class === 'card').flatMap((card) => card.kids.map((row) => row.kids.map(text).join('|').replaceAll('\u00a0', ' '))),
    disabled: () => all().filter((node) => ['button', 'input'].includes(node.tag) && node.attrs.disabled).map((node) => node.attrs['data-focus']),
  };
}
const settle = async (times = 20) => { for (let i = 0; i < times; i++) await null; };

test('六列的順序、各自的狀態與按鈕；列名不帶「靈犀」', async () => {
  for (const [state, lingmi, table] of [
    [{ added: ['cangjie'], tables: {}, installed: FOUND }, '靈米找到這台電腦的嘸蝦米碼表，可以直接匯入。|其他方式匯入', '自訂碼表匯入其他輸入法的 .cin 碼表。|匯入碼表'],
    [{ added: ['cangjie'], tables: {}, installed: { supported: true } }, '靈米要先匯入嘸蝦米碼表。|匯入碼表', '自訂碼表匯入其他輸入法的 .cin 碼表。|匯入碼表'],
    [{ added: ['cangjie'], tables: { lingmi: ready('liu.cin'), table: { state: 'broken' } } }, '靈米碼表：liu.cin，共 13,000 字|更換碼表加入', '自訂碼表讀不到碼表，自訂碼表現在打不出字。|重新匯入'],
    [{ added: ['cangjie', 'lingmi', 'table'], tables: { table: ready('array.cin') } }, '靈米還沒有碼表，靈米現在打不出字。|匯入碼表已加入移除', '自訂碼表碼表：array.cin，共 13,000 字|更換碼表已加入移除'],
  ]) {
    const m = mountTables(state);
    assert.deepStrictEqual(m.ui.section(), []); // 還沒查完
    await m.ui.refresh();
    assert.strictEqual(m.text(m.ui.section()[0]), '輸入法');
    assert.deepStrictEqual(m.rows(), ['倉頡|已加入移除', '速成|加入', '行列|加入', '大易|加入', lingmi, table]);
  }
});

test('順序與 0c-update 回報的先後無關；沒有回報的不列，搜尋也找不到', async () => {
  let m = mountTables({ added: ['array'], tables: {}, kinds: ['table', 'dayi', 'lingmi', 'array', 'quick', 'cangjie'] });
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows().map((row) => row.split('|')[0]), ['倉頡', '速成', '行列', '大易', '靈米要先匯入嘸蝦米碼表。', '自訂碼表匯入其他輸入法的 .cin 碼表。']);
  assert.deepStrictEqual(m.ui.names(), ['倉頡', '速成', '行列', '大易', '靈米', '自訂碼表']);

  m = mountTables({ added: ['cangjie'], tables: {}, kinds: ['cangjie', 'quick', 'lingmi', 'table'] });
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows(), ['倉頡|已加入移除', '速成|加入', '靈米要先匯入嘸蝦米碼表。|匯入碼表', '自訂碼表匯入其他輸入法的 .cin 碼表。|匯入碼表']);
  assert.deepStrictEqual(m.ui.names(), ['倉頡', '速成', '靈米', '自訂碼表']);
});

test('行列、大易內建碼表：直接加入與移除，沒有匯入，提示也不提碼表', async () => {
  const m = mountTables({ added: [], tables: {} });
  await m.ui.refresh();
  const adding = m.press('input-method-array');
  assert.strictEqual(m.rows()[2], '行列|加入中…');
  await adding;
  await m.press('input-method-dayi');
  assert.deepStrictEqual([m.rows().slice(2, 4), m.focused()], [['行列|已加入移除', '大易|已加入移除'], 'input-method-dayi']);
  await m.press('input-method-array');
  assert.deepStrictEqual(m.calls, [['input_methods', 'add', 'array'], ['input_methods', 'add', 'dayi'], ['input_methods', 'remove', 'array']]);
  assert.deepStrictEqual(m.toasts, [['行列可以用了。按 Win＋空白切換。', 'ok'], ['大易可以用了。按 Win＋空白切換。', 'ok'], ['已移除行列。', 'ok']]);
  for (const kind of ['array', 'dayi']) assert.strictEqual(m.find('table-open-' + kind), undefined);
});

test('連按兩下「加入」：第二下落在換上來的「移除」，不算', async () => {
  const m = mountTables({ added: [], tables: {} });
  await m.ui.refresh();
  await m.press('input-method-array');
  await m.press('input-method-array', 200);
  assert.deepStrictEqual(m.calls, [['input_methods', 'add', 'array']]);
  assert.strictEqual(m.rows()[2], '行列|已加入移除');
  await m.press('input-method-dayi', 200); // 別的輸入法照常
  await m.press('input-method-array', 400);
  assert.deepStrictEqual(m.calls.slice(1), [['input_methods', 'add', 'dayi'], ['input_methods', 'remove', 'array']]);
});

// 找不找得到已安裝的碼表由 installed 決定，不看平台。
test('macOS 找得到已安裝的嘸蝦米：總覽直接匯入，匯入頁有「從已安裝的匯入」', async () => {
  const m = mountTables({ added: [], tables: {}, installed: { supported: true, path: '/Library/Input Methods/liu-uni.tab' } }, { platform: 'macos/aarch64' });
  await m.ui.refresh();
  assert.strictEqual(m.rows()[4], '靈米找到這台電腦的嘸蝦米碼表，可以直接匯入。|其他方式匯入');
  m.press('table-open-lingmi');
  assert.match(m.page()[4], /^從已安裝的嘸蝦米匯入已自動找到 \/Library.*liu-uni\.tab匯入選擇檔案/);
  m.press('table-back');
  await m.press('table-installed');
  assert.deepStrictEqual([m.calls, m.toasts], [[['import_table', 'lingmi', 'installed']], [['靈米可以用了。按 Control＋空白，或從選單列切換。', 'ok']]]);
});

test('加入與移除：焦點留在同一顆，提示寫怎麼切過去、碼表還在', async () => {
  const m = mountTables({ added: ['quick'], tables: { lingmi: ready('liu.cin') } }, { platform: 'macos/aarch64' });
  await m.ui.refresh();
  const adding = m.press('input-method-cangjie');
  assert.deepStrictEqual(m.rows()[0], '倉頡' + L.MAC_ASKS + '|加入中…');
  assert.deepStrictEqual(m.disabled(), ['input-method-cangjie', 'input-method-quick', 'input-method-array', 'input-method-dayi', 'table-open-lingmi', 'input-method-lingmi', 'table-open-table']);
  await adding;
  assert.strictEqual(m.focused(), 'input-method-cangjie');
  await m.press('input-method-cangjie');
  await m.press('input-method-lingmi');
  const removing = m.press('input-method-lingmi');
  assert.strictEqual(m.rows()[4], '靈米碼表：liu.cin，共 13,000 字|更換碼表已加入移除中…');
  await removing;
  assert.deepStrictEqual(m.calls, [['input_methods', 'add', 'cangjie'], ['input_methods', 'remove', 'cangjie'], ['input_methods', 'add', 'lingmi'], ['input_methods', 'remove', 'lingmi']]);
  assert.deepStrictEqual(m.toasts, [
    ['倉頡可以用了。按 Control＋空白，或從選單列切換。', 'ok'], ['已移除倉頡。', 'ok'],
    ['靈米可以用了。按 Control＋空白，或從選單列切換。', 'ok'], ['已移除靈米。碼表還在，再按「加入」就能用。', 'ok']]);
  assert.strictEqual(m.rows()[4], '靈米碼表：liu.cin，共 13,000 字|更換碼表加入');
});

test('移除失敗：說明原因，還是已加入；沒有錯誤但清單還列著也照實說', async () => {
  for (const [reply, message, kind] of [[() => failed('系統拒絕'), '沒有移除速成：系統拒絕', 'error'], [() => ({ ok: true, note: '' }), '系統的輸入法清單還列著速成，請稍後再看。', 'warn']]) {
    const m = mountTables({ added: ['quick'], tables: {} }, { on: { input_methods: reply } });
    await m.ui.refresh();
    await m.press('input-method-quick');
    assert.deepStrictEqual([m.toasts, m.rows()[1], m.focused()], [[[message, kind]], '速成|已加入移除', 'input-method-quick']);
  }
});

// macOS 不讓程式移除：要做的一步寫在那一列下面，不當成錯誤；使用者移除後回到視窗就收掉。
test('移除與刪除碼表還差一步：說明寫在那一列，移除後收掉', async () => {
  const note = '請選「靈米」，再按下面的「−」。';
  const state = { added: ['lingmi'], tables: { lingmi: ready('liu.cin') } };
  const m = mountTables(state, { platform: 'macos/aarch64', on: { input_methods: () => ({ ok: true, note }), tables_command: () => { state.tables = {}; return { ok: true, note }; } } });
  await m.ui.refresh();
  await m.press('input-method-lingmi');
  assert.deepStrictEqual([m.toasts, m.rows()[4]], [[], '靈米碼表：liu.cin，共 13,000 字' + note + '|更換碼表已加入移除']);
  m.press('table-open-lingmi');
  await m.press('table-delete');
  assert.deepStrictEqual([m.toasts, m.ui.importPage(), m.rows()[4]], [[['已刪除碼表。', 'ok']], null, '靈米還沒有碼表，靈米現在打不出字。' + note + '|匯入碼表已加入移除']);
  state.added = [];
  await m.ui.refresh();
  assert.ok(!m.rows()[4].includes(note), m.rows()[4]);
  // 沒有去移除、改做別的事：說明不留著。
  state.added = ['lingmi', 'quick'];
  await m.ui.refresh();
  await m.press('input-method-lingmi');
  assert.ok(m.rows()[4].includes(note), m.rows()[4]);
  await m.press('input-method-quick');
  assert.deepStrictEqual(m.rows().map((row) => row.includes(note)), [false, true, false, false, false, false]);
});

test('總覽直接匯入找到的碼表：匯入並加入；失敗時打開匯入頁說明原因', async () => {
  const m = mountTables({ added: [], tables: {}, installed: FOUND });
  await m.ui.refresh();
  const importing = m.press('table-installed');
  assert.strictEqual(m.rows()[4], '靈米找到這台電腦的嘸蝦米碼表，可以直接匯入。|其他方式匯入中…');
  await importing;
  assert.deepStrictEqual(m.calls, [['import_table', 'lingmi', 'installed']]);
  assert.deepStrictEqual([m.toasts, m.rows()[4], m.focused()], [[['靈米可以用了。按 Win＋空白切換。', 'ok']], '靈米碼表：liu-uni.tab，共 13,000 字|更換碼表已加入移除', 'input-method-lingmi']);

  const bad = mountTables({ added: [], tables: {}, installed: FOUND }, { on: { import_table: () => failed('讀不到這個檔案。') } });
  await bad.ui.refresh();
  await bad.press('table-installed');
  assert.deepStrictEqual([bad.page()[1], bad.page()[3], bad.toasts, bad.focused()], ['匯入靈米碼表', '讀不到這個檔案。', [], 'table-installed']);
});

test('匯入頁：三種方式依平台；自訂碼表只收 .cin；macOS 先說好會加入', async () => {
  const m = mountTables({ added: [], tables: {}, installed: { supported: true } });
  await m.ui.refresh();
  m.press('table-open-lingmi');
  assert.deepStrictEqual([m.focused(), m.main.scrollTop], ['table-heading', 0]);
  assert.deepStrictEqual(m.page(), ['回到總覽', '匯入靈米碼表', '匯入後就能切換使用。碼表只存在這台電腦，不會上傳。',
    '從已安裝的嘸蝦米匯入這台電腦沒有找到。裝好後按「再找一次」，或用下面兩種方式。再找一次選擇檔案.cin 或 liu-uni.tab選擇檔案…從網址下載下載並匯入貼上碼表檔的網址，GitHub 的檔案頁也可以。']);
  await m.press('table-installed');
  assert.deepStrictEqual(m.toasts, [['還是沒有找到。', 'warn']]);
  m.state.installed = FOUND;
  await m.press('table-installed');
  assert.match(m.page()[3], /^從已安裝的嘸蝦米匯入已自動找到 C:.*liu-uni\.tab匯入選擇檔案/);
  m.press('table-back');
  assert.deepStrictEqual([m.ui.importPage(), m.focused()], [null, 'table-open-lingmi']);

  const mac = mountTables({ added: [], tables: { lingmi: ready('liu.cin') } }, { platform: 'macos/x86_64' });
  await mac.ui.refresh();
  mac.press('table-open-table');
  assert.deepStrictEqual(mac.page().slice(1), ['匯入自訂碼表', '匯入後就能切換使用。碼表只存在這台電腦，不會上傳。', '匯入後會加入輸入法清單，' + L.MAC_ASKS,
    '選擇檔案.cin選擇檔案…從網址下載下載並匯入貼上碼表檔的網址，GitHub 的檔案頁也可以。']);
  mac.press('table-back');
  mac.press('table-open-lingmi'); // 更換碼表不會再加入一次
  assert.ok(!mac.page().join('').includes('允許'));
  mac.ui.leave();
  assert.strictEqual(mac.ui.importPage(), null);
});

test('選擇檔案：按取消什麼都不做；選了就匯入，換碼表不說怎麼切換', async () => {
  let path = null;
  const m = mountTables({ added: ['table'], tables: { table: ready('old.cin', 0) } }, { on: { pick_table_file: () => path } });
  await m.ui.refresh();
  m.press('table-open-table');
  await m.press('table-file');
  assert.deepStrictEqual([m.calls, m.focused()], [[['pick_table_file', 'table']], 'table-file']);
  path = '/home/u/碼 表/new.cin';
  const importing = m.press('table-file');
  assert.deepStrictEqual(m.disabled().sort(), ['table-back', 'table-delete', 'table-download', 'table-file', 'table-url']);
  await importing;
  assert.deepStrictEqual(m.calls.at(-1), ['import_table', 'table', 'file', path]);
  assert.deepStrictEqual([m.toasts, m.ui.importPage(), m.rows()[5]], [[['已換成新的碼表。', 'ok']], null, '自訂碼表碼表：new.cin，共 13,000 字|更換碼表已加入移除']);
});

test('更換失敗：留在匯入頁，說原本的碼表沒有變動；再試一次就收掉', async () => {
  let reply = () => failed('讀不懂這個檔案，請選 .cin 或 liu-uni.tab。');
  const m = mountTables({ added: ['lingmi'], tables: { lingmi: ready('liu.cin', 0) } }, { on: { pick_table_file: () => '/x/a.cin', import_table: (args, run) => reply(args, run) } });
  await m.ui.refresh();
  m.press('table-open-lingmi');
  await m.press('table-file');
  assert.deepStrictEqual([m.page()[3], m.focused(), m.toasts], ['讀不懂這個檔案，請選 .cin 或 liu-uni.tab。原本的碼表沒有變動。', 'table-file', []]);
  assert.strictEqual(m.ui.importPage()[3].attrs.role, 'alert');
  reply = (args, run) => run(args);
  await m.press('table-file');
  assert.deepStrictEqual(m.toasts, [['已換成新的碼表。', 'ok']]);
});

test('從網址下載：沒填不能按；不是 https 不送出；下載中可以取消，網址留著', async () => {
  let stop = null;
  const m = mountTables({ added: [], tables: {} }, { on: {
    import_table: () => new Promise((resolve, reject) => { stop = reject; }),
    cancel_import: () => stop('cancelled'), // updater.rs 的 CANCELLED
  } });
  await m.ui.refresh();
  m.press('table-open-lingmi');
  assert.ok(m.find('table-download').attrs.disabled);
  m.type('http://example.com/liu.cin');
  m.submit();
  assert.deepStrictEqual([m.page()[3], m.calls, m.focused()], ['網址要以 https:// 開頭。', [], 'table-url']);
  m.type('  https://example.com/liu.cin ');
  const loading = m.submit();
  await settle();
  assert.deepStrictEqual(m.calls, [['import_table', 'lingmi', 'url', 'https://example.com/liu.cin']]);
  assert.deepStrictEqual([m.focused(), m.disabled()], ['table-cancel', ['table-file', 'table-url']]);
  assert.match(m.page()[3], /取消下載中…$/);
  m.press('table-cancel');
  await loading; await settle();
  assert.deepStrictEqual([m.toasts, m.page()[3].includes('下載並匯入'), m.focused(), m.find('table-url').attrs.value], [[], true, 'table-download', '  https://example.com/liu.cin ']);

  // 下載中按「回到總覽」也是取消。
  m.submit(); await settle();
  m.press('table-back'); await settle();
  assert.deepStrictEqual([m.ui.importPage(), m.calls.at(-1), m.focused(), m.disabled()], [null, ['cancel_import'], 'table-open-lingmi', []]);
});

test('取消時碼表其實已經匯入：照實說，不當成取消', async () => {
  const m = mountTables({ added: [], tables: {} }, { on: { import_table: () => { m.state.tables.table = ready('a.cin'); return Promise.reject('cancelled'); } } });
  await m.ui.refresh();
  m.press('table-open-table');
  m.type('https://example.com/a.cin');
  m.submit(); await settle();
  assert.deepStrictEqual([m.toasts, m.rows()[5]], [[['碼表匯入好了。再按「加入」就能用。', 'ok']], '自訂碼表碼表：a.cin，共 13,000 字|更換碼表加入']);
});

test('匯入好了但沒有加入、還要使用者做一步、換了但引擎還沒重讀', async () => {
  const only = (extra) => ({ on: { import_table: (args) => { m.state.tables[args.kind] = ready('a.cin'); return { ok: true, ...extra }; } } });
  let m = mountTables({ added: [], tables: {}, installed: FOUND }, only({ add_error: '系統拒絕', note: '' }));
  await m.ui.refresh(); await m.press('table-installed');
  assert.deepStrictEqual(m.toasts, [['碼表匯入好了，但沒有加入靈米：系統拒絕', 'warn']]);
  assert.strictEqual(m.rows()[4], '靈米碼表：a.cin，共 13,000 字|更換碼表加入');

  m = mountTables({ added: [], tables: {}, installed: FOUND }, only({ note: '請在系統的詢問中按「允許」。' }));
  await m.ui.refresh(); await m.press('table-installed');
  assert.deepStrictEqual(m.toasts, [['碼表匯入好了。', 'ok']]);
  assert.strictEqual(m.rows()[4], '靈米碼表：a.cin，共 13,000 字請在系統的詢問中按「允許」。|更換碼表加入');

  m = mountTables({ added: ['lingmi'], tables: { lingmi: ready('old.cin', 0) }, installed: FOUND }, only({ apply: { state: 'deferred_composing' } }));
  await m.ui.refresh(); m.press('table-open-lingmi'); await m.press('table-installed');
  assert.deepStrictEqual(m.toasts, [['已換成新的碼表，輸入法下次重新啟動時生效。', 'warn']]);
});

test('刪除碼表：也移出清單並回到總覽；刪不掉就留著說明', async () => {
  const m = mountTables({ added: ['lingmi'], tables: { lingmi: ready('liu.cin'), table: { state: 'broken', detail: '檔案不完整' } } });
  await m.ui.refresh();
  m.press('table-open-lingmi');
  assert.strictEqual(m.page()[3].replaceAll('\u00a0', ' '), '目前的碼表碼表：liu.cin，共 13,000 字刪除碼表');
  await m.press('table-delete');
  assert.deepStrictEqual([m.calls, m.toasts, m.ui.importPage(), m.focused()], [[['tables_command', 'lingmi']], [['已刪除碼表，靈米也移除了。', 'ok']], null, 'table-open-lingmi']);
  m.press('table-open-table');
  assert.strictEqual(m.page()[3], '目前的碼表讀不到這份碼表：檔案不完整刪除碼表');
  await m.press('table-delete');
  assert.deepStrictEqual(m.toasts.at(-1), ['已刪除碼表。', 'ok']);

  const bad = mountTables({ added: ['lingmi'], tables: { lingmi: ready('liu.cin') } }, { on: { tables_command: () => failed('刪不掉碼表檔，請稍後再試。') } });
  await bad.ui.refresh();
  bad.press('table-open-lingmi');
  await bad.press('table-delete');
  assert.deepStrictEqual([bad.page()[3], bad.focused(), bad.toasts], ['刪不掉碼表檔，請稍後再試。', 'table-delete', []]);
});

test('查不到其中一邊：說明原因，另一邊照常；重查失敗不收掉匯入頁', async () => {
  let m = mountTables({ added: [], tables: {} }, { on: { query_input_methods: () => failed('找不到 Fcitx5。') } });
  await m.ui.refresh();
  assert.strictEqual(m.text(m.ui.section()[1]), '現在沒辦法在這裡加入：找不到 Fcitx5。');
  assert.deepStrictEqual(m.rows(), ['靈米要先匯入嘸蝦米碼表。|匯入碼表', '自訂碼表匯入其他輸入法的 .cin 碼表。|匯入碼表']);

  let broken = true;
  m = mountTables({ added: ['lingmi'], tables: {} }, { on: { query_tables_command: (args, run) => (broken ? failed('讀不到') : run(args)) } });
  await m.ui.refresh();
  assert.deepStrictEqual(m.rows(), ['倉頡|加入', '速成|加入', '行列|加入', '大易|加入', '靈米現在讀不到碼表的狀態：讀不到|已加入移除', '自訂碼表現在讀不到碼表的狀態：讀不到|']);
  assert.ok(!m.ui.waiting());
  broken = false;
  await m.ui.refresh();
  m.press('table-open-table');
  broken = true;
  await m.ui.refresh();
  assert.strictEqual(m.page()[1], '匯入自訂碼表');
});

test('在別頁時：失敗改用提示說，不搶焦點', async () => {
  const m = mountTables({ added: [], tables: {} }, { on: { import_table: () => { m.hide(); return failed('連不上這個網站。'); } } });
  await m.ui.refresh();
  m.press('table-open-table');
  m.type('https://example.com/a.cin');
  m.submit(); await settle();
  assert.deepStrictEqual([m.toasts, m.focused()], [[['連不上這個網站。', 'error']], null]);
});

test('回到沒有 features.tables 的舊版：變回倉頡與速成兩列', async () => {
  const m = mountTables({ added: ['quick'], tables: {} });
  await m.ui.refresh();
  m.press('table-open-table');
  m.old();
  assert.strictEqual(m.ui.importPage(), null);
  await m.ui.refresh();
  assert.deepStrictEqual([m.text(m.ui.section()[0]), m.rows()], ['倉頡與速成', ['靈犀倉頡|加入', '靈犀速成|已加入']]);
});

test('index.html 在 app.js 之前載入 input-methods.js', () => {
  const html = fs.readFileSync(path.join(__dirname, '../ui/index.html'), 'utf8');
  assert.ok(html.indexOf('src="input-methods.js"') > 0 && html.indexOf('src="input-methods.js"') < html.indexOf('src="app.js"'));
});

test('系統套件的大易只從固定來源下載，完成後直接加入，移除後可離線再加入', async () => {
  const m = mountTables({ added: [], tables: { dayi: { state: 'none' } } }, { platform: 'linux/x86_64' });
  await m.ui.refresh();
  assert.strictEqual(m.find('input-method-dayi'), undefined);
  assert.match(m.rows()[3], /GitHub.*下載並加入/);
  assert.deepStrictEqual(m.calls, []);
  const download = m.press('table-download-dayi');
  assert.match(m.rows()[3], /下載中…取消/);
  await download;
  assert.match(m.rows()[3], /已下載.*已加入移除/);
  await m.press('input-method-dayi', 100);
  assert.deepStrictEqual(m.calls, [['import_table', 'dayi', 'download']]);
  await m.press('input-method-dayi');
  await m.press('input-method-dayi');
  assert.deepStrictEqual(m.calls.slice(1), [['input_methods', 'remove', 'dayi'], ['input_methods', 'add', 'dayi']]);
});

test('大易損壞可重新下載，下載失敗保留重試按鈕', async () => {
  const m = mountTables({ added: [], tables: { dayi: { state: 'broken' } } }, { on: { import_table: () => failed('下載失敗') } });
  await m.ui.refresh();
  assert.match(m.rows()[3], /重新下載/);
  await m.press('table-download-dayi');
  assert.deepStrictEqual(m.toasts, [['下載失敗', 'error']]);
  assert.ok(m.find('table-download-dayi'));
  assert.strictEqual(m.find('input-method-dayi'), undefined);
});

test('大易可刪除已下載碼表，管理頁不提供檔案或自訂網址', async () => {
  const m = mountTables({ added: ['dayi'], tables: { dayi: { state: 'ready', title: '大易四碼' } } });
  await m.ui.refresh();
  await m.press('table-open-dayi');
  assert.ok(m.find('table-delete'));
  assert.strictEqual(m.find('table-file'), undefined);
  assert.strictEqual(m.find('table-url'), undefined);
  await m.press('table-delete');
  assert.deepStrictEqual(m.calls, [['tables_command', 'dayi']]);
  assert.ok(m.find('table-download-dayi'));
});
