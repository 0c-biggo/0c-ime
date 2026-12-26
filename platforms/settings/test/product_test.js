// 兩套輸入法共用一份畫面（#433，ui/product.js）：node --test platforms/settings/test/
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');

globalThis.window = globalThis;
require('../ui/product.js');

test('沒有 product 的舊版 0c-update、不認得的產品：都是靈犀注音', () => {
  for (const product of [undefined, null, {}, { id: 'x' }]) {
    const p = window.ZcProduct(product);
    assert.deepStrictEqual([p.name, p.settings, p.updater, p.icon, p.guide], ['靈犀注音', '靈犀注音設定', '0c-update', 'icon.png', true]);
  }
});

test('靈犀字根：名稱、圖示、範例都換，沒有一處提到注音', () => {
  const p = window.ZcProduct({ id: '0c-zigen', name: '靈犀字根', settings: '靈犀字根設定' });
  assert.deepStrictEqual([p.name, p.settings, p.updater, p.candidates], ['靈犀字根', '靈犀字根設定', '0c-zigen-update', '的我得等特風待私射符']);
  assert.ok(!/注音|模糊音|聲調/.test(JSON.stringify(p)));
  assert.ok(fs.existsSync(path.join(__dirname, '../ui', p.icon)));
});

test('「大易」那一組與搜尋建議只有靈犀字根有', () => {
  const [zhuyin, zigen] = [window.ZcProduct(null), window.ZcProduct({ id: '0c-zigen' })];
  assert.deepStrictEqual(zigen.keyboardGroups, [{ title: '大易', keys: ['dayi-keys'] }]);
  assert.ok(zigen.suggestions.includes('大易'));
  assert.strictEqual(zhuyin.keyboardGroups, undefined);
  assert.ok(!/大易|行列|dayi/.test(JSON.stringify(zhuyin)));
});

test('index.html 在 app.js 之前載入 product.js', () => {
  const html = fs.readFileSync(path.join(__dirname, '../ui/index.html'), 'utf8');
  assert.ok(html.indexOf('src="product.js"') > 0 && html.indexOf('src="product.js"') < html.indexOf('src="app.js"'));
});

test('命令列範例可以照貼：macOS、Windows 寫路徑，Linux 寫名稱', () => {
  const mac = '/Users/someone/Library/Input Methods/0c-zigen.app/Contents/MacOS/0c-zigen-update';
  assert.strictEqual(window.ZcCommand('0c-zigen-update', mac, 'macos/aarch64'), '~/Library/Input\\ Methods/0c-zigen.app/Contents/MacOS/0c-zigen-update');
  assert.strictEqual(window.ZcCommand('0c-update', 'C:\\Users\\me\\bin\\0c-update.exe', 'windows/x86_64'), 'C:\\Users\\me\\bin\\0c-update.exe');
  assert.strictEqual(window.ZcCommand('0c-update', 'C:\\Users\\a b\\0c-update.exe', 'windows/x86_64'), '& "C:\\Users\\a b\\0c-update.exe"');
  assert.strictEqual(window.ZcCommand('0c-update', '/home/me/.local/bin/0c-update', 'linux/x86_64'), '0c-update');
  assert.strictEqual(window.ZcCommand('0c-update', null, 'macos/aarch64'), '0c-update');
});
