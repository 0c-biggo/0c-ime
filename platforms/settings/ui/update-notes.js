// 更新頁的「新版內容」與「這一版的內容」（#410）：把 0c-update notes -json 的結果整理成要畫的樣子，並組出那一塊畫面。
// 判斷的部分不碰畫面，node 測試直接載入（platforms/settings/test/update_notes_test.js）。
//
// 資料是官網清單裡各版的公開摘要，由 0c-update 取得、分好組（internal/releasenotes）：每一版分「所有系統」與
// 「這個系統」兩組，別的系統的項目不在裡面。設定程式自己不連網，也不解析平台前綴。
// 內容沒有簽章，這裡再守一次：只收字串、限制版本數、項目數與長度，一律以 textContent 放進畫面。
// 沒有內容（離線、清單還沒有這一版、舊版 0c-update 沒有這個命令）時整塊不顯示，只留官網「完整更新紀錄」的連結。
(function () {
  'use strict';

  // 官網的完整更新紀錄；Rust 的 open_url 只放行這個網址（platforms/settings/src/updater.rs 的 browser_url）。
  const MORE_URL = 'https://0c.biggo.com/updates/';
  // 與 internal/releasenotes 的上限相同（MaxShown、MaxItems、MaxItemRunes）；0c-update 已經限制過，這裡是第二道。
  const MAX_VERSIONS = 12;
  const MAX_ITEMS = 40;
  const MAX_ITEM = 600;
  const VERSION = /^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$/;
  const DATE = /^\d{4}-\d{2}-\d{2}$/;

  function items(list) {
    if (!Array.isArray(list)) return [];
    const out = [];
    for (const item of list) {
      if (out.length >= MAX_ITEMS) break;
      if (typeof item !== 'string') continue;
      const text = Array.from(item.trim()).slice(0, MAX_ITEM).join('');
      if (text) out.push(text);
    }
    return out;
  }

  // 0c-update notes -json 的整份回應 → { kind, title, summary, versions:[{version, date, groups:[{name, items}], empty}], more }；
  // 沒有可以列的內容、或格式不對時回 null。
  function model(doc) {
    const notes = doc && doc.ok === true && doc.notes;
    if (!notes || typeof notes !== 'object' || !Array.isArray(notes.versions)) return null;
    const kind = notes.kind === 'update' ? 'update' : notes.kind === 'current' ? 'current' : null;
    if (!kind) return null;
    const system = typeof notes.system === 'string' && notes.system.length <= 20 ? notes.system : '';
    const versions = [];
    for (const entry of notes.versions) {
      if (versions.length >= MAX_VERSIONS) break;
      if (!entry || typeof entry.version !== 'string' || !VERSION.test(entry.version) || entry.version.length > 40) continue;
      const groups = [];
      const all = items(entry.all);
      const own = items(entry.system);
      // 某一組沒有項目就不顯示那個組名。
      if (all.length) groups.push({ name: '所有系統', items: all });
      if (own.length) groups.push({ name: system || '這個系統', items: own });
      versions.push({
        version: entry.version,
        date: typeof entry.date === 'string' && DATE.test(entry.date) ? entry.date : '',
        groups,
        // 兩組都空：這一版的改動都在別的系統，照實說，不讓版本號底下一片空白。
        empty: groups.length === 0,
      });
    }
    if (!versions.length) return null;
    const more = Number.isInteger(notes.more) && notes.more > 0 ? notes.more : 0;
    const skipped = versions.length + more;
    return {
      kind,
      title: kind === 'update' ? '新版內容' : '這一版的內容',
      // 一次跳好幾版時說明列的是哪幾版。
      summary: kind === 'update' && skipped > 1 ? '從目前的版本到 ' + versions[0].version + ' 共 ' + skipped + ' 個版本，新的在上面。' : '',
      versions,
      more,
    };
  }

  // 什麼時候要重新讀：目前應該在跑的版本、待更新的版本或它的進度變了（裝好之後「新版內容」要換成「這一版的內容」）。
  function key(status, expected) {
    const update = (status && status.update) || {};
    return [expected || '', (update.target && update.target.version) || '', update.stage || ''].join('|');
  }

  // 0.2.19 起的 0c-update 才有 notes 命令（status -json 的 features.update_notes）；由套件管理員更新時（#181）不顯示。
  function enabled(status) {
    return !!(status && status.features && status.features.update_notes === true && status.updates !== 'package-manager');
  }

  // 那一塊畫面。h 是 app.js 的節點產生函式，open 是開官網的函式。內容放在高度有上限、可以捲動的框裡，
  // 版本再多也不會把頁面其他部分推到很遠；框可以用 Tab 取得焦點，再用方向鍵捲動。open 是 null 時不放官網連結
  // （靈犀字根在官網還沒有更新紀錄）。
  function build(h, view, open) {
    const link = open && h('button', {
      type: 'button', class: 'link notes-more', 'data-focus': 'update-history', title: MORE_URL,
      'aria-label': '完整更新紀錄（在瀏覽器開啟）', onclick: () => open(MORE_URL),
    }, '完整更新紀錄', h('span', { 'aria-hidden': 'true' }, ' ↗'));
    if (!view) return h('div', { class: 'notes', 'data-notes': 'none' }, link ? h('p', { class: 'notes-foot' }, link) : null);
    const blocks = view.versions.map((version) => h('section', { class: 'notes-version', 'data-version': version.version },
      h('h3', {}, version.version, version.date ? h('span', { class: 'notes-date' }, version.date) : null),
      version.empty ? h('p', { class: 'muted notes-empty' }, '這一版的改動都在其他系統。') : null,
      ...version.groups.flatMap((group) => [
        h('h4', {}, group.name),
        h('ul', {}, ...group.items.map((text) => h('li', {}, text))),
      ])));
    return h('div', { class: 'notes', 'data-notes': view.kind },
      h('h2', { id: 'notes-title' }, view.title),
      view.summary ? h('p', { class: 'muted notes-summary' }, view.summary) : null,
      h('div', { class: 'card notes-box', tabindex: '0', role: 'region', 'aria-labelledby': 'notes-title', 'data-focus': 'update-notes' }, blocks),
      h('p', { class: 'notes-foot' },
        view.more ? h('span', { class: 'muted' }, '還有 ' + view.more + ' 個較早的版本沒有列出。') : null, link));
  }

  window.ZcUpdateNotes = { model, key, enabled, build, MORE_URL };
})();
