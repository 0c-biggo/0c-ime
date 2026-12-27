// 靈犀字根總覽的「輸入法」（#433、#463）：裝好後不會自己加進輸入法清單，由使用者在這裡加入或移除；靈米和自訂碼表不附碼表，
// 先在這裡匯入。查詢、加入、移除是 0c-update input-methods（Rust 的 input_methods，docs/settings-contract.md），碼表是
// 0c-update tables（tables_command、import_table，docs/zigen-tables.md）。features.tables 不為真（舊版 0c-update）時只有倉頡與
// 速成兩列、只能加入。靈犀注音沒有這些命令，app.js 不呼叫。
// 這台電腦查不到輸入法清單時說明原因（裝好後的第一步就在這裡，不能靜靜消失）。
(function () {
  'use strict';

  const KINDS = ['cangjie', 'quick'];
  // 畫面上的名稱與順序；0c-update 沒有回報的種類不列。
  const NAMES = { cangjie: '倉頡', quick: '速成', array: '行列', dayi: '大易', lingmi: '靈米', table: '自訂碼表' };
  const TABLE_KINDS = ['lingmi', 'table'];

  // 契約輸出 → 要畫的幾列；失敗、看不懂或沒有這幾種時是 null。
  function rowsOf(result, kinds = KINDS) {
    if (!result || result.ok === false || !Array.isArray(result.input_methods)) return null;
    const rows = kinds.map((kind) => result.input_methods.find((item) => item && item.kind === kind && typeof item.name === 'string' && item.name))
      .filter(Boolean).map((item) => ({ kind: item.kind, name: item.name, added: item.added === true }));
    return rows.length ? rows : null;
  }

  // 0c-update tables 的輸出 → { lingmi, table, installed: { supported, path } }；失敗或看不懂是 null。
  function tablesOf(result) {
    if (!result || result.ok === false || !Array.isArray(result.tables)) return null;
    const out = { installed: { supported: !!result.installed?.supported, path: (result.installed?.supported && result.installed.path) || '' } };
    for (const kind of [...TABLE_KINDS, 'dayi']) {
      const found = result.tables.find((table) => table && table.kind === kind);
      if (kind === 'dayi' && !found) continue; // 內附時沒有下載狀態
      if (!found || !['none', 'ready', 'broken'].includes(found.state)) return null;
      out[kind] = found;
    }
    return out;
  }

  // 「碼表：liu.cin，共 13,000 字」；數字旁用不斷行的空格，檔名長的時候不會從中間折開。
  function tableText(table) {
    const name = table.file || table.title || '';
    const chars = table.chars > 0 ? '共\u00a0' + table.chars.toLocaleString('en-US') + '\u00a0字' : '';
    return '碼表：' + [name, chars].filter(Boolean).join('，');
  }

  // 大易、靈米、自訂碼表那一列的說明：[文字, 是不是要處理的問題]。
  function rowText(kind, table, installed, added) {
    if (kind === 'dayi') {
      if (table.state === 'ready') return ['已下載大易四碼和符號表。', false];
      if (table.state === 'broken') return ['大易碼表驗證失敗，請重新下載。', true];
      return ['從 GitHub 下載大易四碼和符號表（約 150 KB）。', added];
    }
    if (table.state === 'broken') return ['讀不到碼表，' + NAMES[kind] + '現在打不出字。', true];
    if (table.state === 'ready') return [tableText(table), false];
    // 系統的輸入法設定裡也能加入，那時還沒有碼表。
    if (added) return ['還沒有碼表，' + NAMES[kind] + '現在打不出字。', true];
    if (kind === 'table') return ['匯入其他輸入法的 .cin 碼表。', false];
    return [installed.path ? '找到這台電腦的嘸蝦米碼表，可以直接匯入。' : '要先匯入嘸蝦米碼表。', false];
  }

  // 加入後怎麼切過去。Linux 的切換鍵依桌面與輸入法框架而不同，只寫一定成立的。
  function switchHint(platform) {
    if (/^windows\//.test(platform)) return '按 Win＋空白切換。';
    if (/^macos\//.test(platform)) return '按 Control＋空白，或從選單列切換。';
    return '從輸入法選單切換。';
  }

  // 加入之後的提示：失敗說原因；還有一步要做（note）時寫在那一列下面，不另外提示；清單還沒列出來時照實說。
  function addedText(name, added, note, error, hint) {
    if (added) return note ? null : [hint ? name + '可以用了。' + hint : '已加入' + name + '。', 'ok'];
    if (error) return ['沒有加入' + name + '：' + error, 'error'];
    return note ? null : ['系統的輸入法清單還沒有列出' + name + '，請稍後再看。', 'warn'];
  }

  // note：macOS 不讓程式移除，要使用者在系統設定按「−」，同樣寫在那一列下面。
  function removedText(name, added, hasTable, note, error) {
    if (!added) return ['已移除' + name + '。' + (hasTable ? '碼表還在，再按「加入」就能用。' : ''), 'ok'];
    if (error) return ['沒有移除' + name + '：' + error, 'error'];
    return note ? null : ['系統的輸入法清單還列著' + name + '，請稍後再看。', 'warn'];
  }

  // 匯入成功的提示。had：原本就有能用的碼表（這時不會自動加入）；note 寫在總覽那一列下面。
  function importedText(name, { had, added, note, addError, apply, hint, downloaded }) {
    if (had) {
      return ['deferred_composing', 'timeout', 'failed'].includes(apply?.state)
        ? ['已換成新的碼表，輸入法下次重新啟動時生效。', 'warn'] : ['已換成新的碼表。', 'ok'];
    }
    const done = downloaded ? '已下載大易碼表' : '碼表匯入好了';
    if (added) return [note ? done + '。' : name + '可以用了。' + hint, 'ok'];
    if (addError) return [done + '，但沒有加入' + name + '：' + addError, 'warn'];
    return [done + '。' + (note ? '' : '再按「加入」就能用。'), 'ok'];
  }

  // 失敗的說明。kept：確定原有的碼表還在，沒說過才補上。
  function failedText(error, kept) {
    if (!kept || error.includes('原本的碼表')) return error;
    return error + (/[。！？]$/.test(error) ? '' : '。') + '原本的碼表沒有變動。';
  }

  // macOS 加入時系統會問；第一次加入問兩次（先靈犀字根，再選的那一種），先說好才不會以為第一次沒按到。
  const MAC_ASKS = '請在系統的詢問中按「允許」。第一次加入會問兩次，都要按。';
  const CANCELLED = 'cancelled'; // updater.rs 的 CANCELLED
  // 做完後，同一個位置的按鈕換成相反的動作（加入變成移除）。這段時間內再按，算同一次的連按兩下。
  const DOUBLE_CLICK = 500;

  window.ZcInputMethodsLogic = { rowsOf, tablesOf, tableText, rowText, switchHint, addedText, removedText, importedText, failedText, MAC_ASKS };

  // ctx：h、row、invoke、toast、errorText、isMac、platform、hasTables（features.tables）、visible（總覽是不是目前的頁面）、
  // render（重畫目前的頁面）。
  window.ZcInputMethods = function (ctx) {
    const { h, row, invoke, toast } = ctx;
    // busy：{ kind, what }，進行中的動作；what 是 add、remove、delete、pick（等使用者選檔）、file、url、installed。
    const st = { rows: null, error: '', tables: null, tablesError: '', busy: null, notes: {}, importing: null, importError: '', url: '', composing: false };
    let turn = 0;
    let changed = { kind: '', at: 0 }; // 剛加入或移除的那一種

    const full = () => !!ctx.hasTables();
    const kinds = () => (full() ? Object.keys(NAMES) : KINDS);
    const nameOf = (item) => (full() ? NAMES[item.kind] : item.name);
    const isAdded = (kind) => !!st.rows?.find((item) => item.kind === kind)?.added;
    const busyWith = (kind, ...what) => st.busy?.kind === kind && what.includes(st.busy.what);

    // 呼叫一個命令：{ result, error }，契約裡的錯誤與呼叫失敗都放在 error。
    async function ask(command, args) {
      try {
        const result = await invoke(command, args);
        return result && result.ok !== false ? { result, error: '' } : { result: null, error: ctx.errorText(result && result.error) };
      } catch (reason) {
        return { result: null, error: String(reason) };
      }
    }

    async function query() { // { rows, error, tables, tablesError }
      const [list, tables] = await Promise.all([ask('input_methods', { action: null, kind: null }), full() ? ask('tables_command', { delete: null }) : null]);
      const rows = rowsOf(list.result, kinds());
      const found = tables && tablesOf(tables.result);
      return {
        rows, error: rows ? '' : list.error || ctx.errorText(null),
        tables: found, tablesError: !tables || found ? '' : tables.error || ctx.errorText(null),
      };
    }

    // 查到的狀態；查不到的留著上一次的，錯誤才有地方看，正在匯入的那一頁也不會消失。
    function use(found) {
      if (found.rows) st.rows = found.rows;
      if (found.tables) st.tables = found.tables;
      st.tablesError = st.tables ? '' : found.tablesError || '';
      // 說明只對當時的狀態成立（等使用者按允許、等使用者自己移除），之後查到加入或移除了就收掉。
      for (const item of st.rows || []) if (st.notes[item.kind] && st.notes[item.kind].added !== item.added) delete st.notes[item.kind];
    }

    // 開始另一個動作：這一種的說明重新來過；別種「請自己移除」的說明也收掉，使用者已經去做別的事了。
    function forgetNotes(kind) {
      for (const k of Object.keys(st.notes)) if (k === kind || st.notes[k].removing) delete st.notes[k];
    }

    // 開啟、回到總覽、視窗重新取得焦點時重查（使用者可能剛在系統設定改過）。動作進行中不查，做完會查。
    async function refresh() {
      if (st.busy) return;
      const mine = ++turn;
      const found = await query();
      if (mine !== turn) return;
      const now = () => JSON.stringify([st.rows, st.error, st.tables, st.tablesError]);
      const before = now();
      use(found);
      Object.assign(st, { rows: found.rows, error: found.error });
      if (now() !== before) ctx.render();
    }

    function start(kind, what) {
      turn += 1; // 進行中的查詢是動作之前的狀態，丟掉
      st.busy = { kind, what };
      ctx.render();
    }

    function finish() {
      st.busy = null;
      ctx.render();
    }

    // 進行中按鈕停用，焦點掉到頁面上：移到這幾個裡第一個能按的。使用者已經移到別的地方就不動。
    function focusOn(...names) {
      if (document.activeElement !== document.body || !ctx.visible()) return;
      for (const name of names) {
        const node = document.querySelector('[data-focus^="' + name + '"]:not(:disabled)');
        if (node) { node.focus(); return; }
      }
    }

    async function change(item, action) {
      const { kind } = item;
      if (st.busy || (kind === changed.kind && Date.now() - changed.at < DOUBLE_CLICK)) return;
      const name = nameOf(item);
      forgetNotes(kind);
      start(kind, action);
      const { result, error } = await ask('input_methods', { action, kind });
      // 重查才算數：剛加入時的回應可能早於系統更新清單。重查失敗時用這次的回應，再沒有就維持原樣。
      const found = await query();
      use({ ...found, rows: found.rows || rowsOf(result, kinds()) });
      const added = isAdded(kind);
      const note = typeof result?.note === 'string' ? result.note : '';
      if (note) st.notes[kind] = { text: note, added, removing: action === 'remove' };
      changed = { kind, at: Date.now() };
      finish();
      const message = action === 'add' ? addedText(name, added, note, error, full() ? switchHint(ctx.platform()) : '')
        : removedText(name, added, st.tables?.[kind]?.state === 'ready', note, error);
      if (message) toast(...message);
      // 沒加入成時回到這一顆，舊版 0c-update 加入後沒有按鈕，就到另一顆。
      focusOn('input-method-' + kind, 'input-method-');
    }

    // ---- 匯入碼表（#463）：總覽裡的一頁，側欄仍停在總覽 ----
    const turnTo = (kind) => Object.assign(st, { importing: kind, importError: '', url: '', composing: false });

    function open(kind) {
      turnTo(kind);
      ctx.render();
      document.querySelector('main').scrollTop = 0;
      document.querySelector('[data-focus="table-heading"]').focus();
    }

    function close() {
      if (st.busy) invoke('cancel_import'); // 下載中才按得到
      const kind = st.importing;
      turnTo(null);
      ctx.render();
      focusOn('table-open-' + kind);
    }

    // 換到別頁或再按一次側欄的「總覽」：收起匯入頁。還在匯入就留著，回來看得到進度。
    function leave() { if (!st.busy) turnTo(null); }

    async function load(kind, source, value = null) {
      if (st.busy) return;
      const before = st.tables[kind];
      const had = before.state === 'ready';
      const name = NAMES[kind];
      st.importError = '';
      forgetNotes(kind);
      start(kind, source);
      focusOn('table-cancel');
      const { result, error } = await ask('import_table', { kind, source, value });
      const found = await query();
      use({ rows: found.rows || rowsOf(result, kinds()), tables: found.tables || tablesOf(result) });
      const after = st.tables[kind];
      // 取消或逾時的時候碼表可能已經換好，以查到的為準。
      const same = JSON.stringify(after) === JSON.stringify(before);
      if (!result && (same || after?.state !== 'ready')) {
        const cancelled = error === CANCELLED;
        if (!cancelled) {
          st.importError = failedText(error, had && same);
          // 直接在總覽按「匯入」失敗：打開匯入頁，說明原因，也看得到另外兩種方式。
          if (!st.importing && source === 'installed') st.importing = kind;
          if (!ctx.visible() || !st.importing) toast(st.importError, 'error');
        }
        finish();
        focusOn(...(source === 'url' ? (cancelled ? ['table-download'] : ['table-url']) : ['table-' + source]), 'table-open-' + kind);
        return;
      }
      const added = isAdded(kind);
      const note = typeof result?.note === 'string' ? result.note : '';
      if (note) st.notes[kind] = { text: note, added };
      if (source === 'download') changed = { kind, at: Date.now() };
      turnTo(null);
      finish();
      toast(...importedText(name, { had, added, note, addError: result?.add_error, apply: result?.apply, downloaded: source === 'download', hint: switchHint(ctx.platform()) }));
      focusOn('input-method-' + kind, 'table-open-' + kind);
    }

    async function pick(kind) {
      if (st.busy) return;
      st.importError = '';
      start(kind, 'pick');
      let path = null;
      try { path = await invoke('pick_table_file', { kind }); } catch (reason) { st.importError = String(reason); }
      st.busy = null;
      if (path) { await load(kind, 'file', path); return; }
      ctx.render();
      focusOn('table-file');
    }

    function download(kind) {
      const url = st.url.trim();
      if (!url || st.busy) return;
      if (/^https:\/\//i.test(url)) { load(kind, 'url', url); return; }
      st.importError = '網址要以 https:// 開頭。';
      ctx.render();
      document.querySelector('[data-focus="table-url"]').focus();
    }

    async function scan() {
      await refresh();
      if (st.tables && !st.tables.installed.path) toast('還是沒有找到。', 'warn');
    }

    async function remove(kind) {
      if (st.busy) return;
      const added = isAdded(kind);
      st.importError = '';
      forgetNotes(kind);
      start(kind, 'delete');
      const { result, error } = await ask('tables_command', { delete: kind });
      const found = await query();
      use({ rows: found.rows || rowsOf(result, kinds()), tables: found.tables || tablesOf(result) });
      if (st.tables[kind].state !== 'none') {
        st.importError = error || '碼表還在，請稍後再試。';
        finish();
        focusOn('table-delete');
        return;
      }
      if (result?.note) st.notes[kind] = { text: String(result.note), added: isAdded(kind), removing: true };
      turnTo(null);
      finish();
      toast('已刪除碼表' + (added && !isAdded(kind) ? '，' + NAMES[kind] + '也移除了。' : '。'), 'ok');
      focusOn(kind === 'dayi' ? 'table-download-dayi' : 'table-open-' + kind);
    }

    // ---- 畫面 ----
    function button(text, cls, focus, onclick, attrs) {
      return h('button', { type: 'button', class: cls, 'data-focus': focus, disabled: !!st.busy, onclick, ...attrs }, text);
    }

    // 說明下面的一行：還有一步要做，或 macOS 先說好系統會問。
    const noteOf = (kind) => st.notes[kind] || (busyWith(kind, 'add', 'installed', 'download') && ctx.isMac() && !isAdded(kind) ? { text: MAC_ASKS } : null);

    // 加入與移除共用一個焦點名稱：做完之後焦點還在同一個位置。
    function changeButton(item, cls, noteId) {
      const { kind } = item;
      const action = item.added ? 'remove' : 'add';
      const [text, doing] = item.added ? ['移除', '移除中'] : ['加入', '加入中'];
      const busy = busyWith(kind, action);
      return button(busy ? doing + '…' : text, cls, 'input-method-' + kind, () => change(item, action),
        { 'aria-label': (busy ? doing + '：' : text) + nameOf(item), 'aria-describedby': noteId });
    }

    // 大易、靈米、自訂碼表那一列右邊與碼表有關的按鈕。
    function tableButtons(kind, added) {
      const { [kind]: table, installed } = st.tables;
      if (kind === 'dayi') {
        const manage = button('管理碼表', 'link', 'table-open-dayi', () => open(kind), { 'aria-label': '管理大易碼表' });
        if (table.state === 'ready') return [manage];
        if (busyWith(kind, 'download')) return [
          h('span', { role: 'status' }, '下載中…'),
          button('取消', 'secondary', 'table-cancel', () => invoke('cancel_import'), { disabled: false }),
        ];
        const label = added ? '下載碼表' : '下載並加入';
        return [table.state === 'broken' ? manage : null, button(label, 'primary', 'table-download-dayi', () => load(kind, 'download'), { 'aria-label': label + '大易' })];
      }
      const opens = (text, cls) => button(text, cls, 'table-open-' + kind, () => open(kind), { 'aria-label': text + '：' + NAMES[kind] });
      if (table.state === 'ready') return [opens('更換碼表', 'link')];
      if (table.state === 'broken') return [opens('重新匯入', 'primary')];
      if (kind !== 'lingmi' || !installed.path) return [opens('匯入碼表', added ? 'primary' : 'secondary')];
      const busy = busyWith(kind, 'installed');
      return [opens('其他方式', 'link'),
        button(busy ? '匯入中…' : '匯入', 'primary', 'table-installed', () => load(kind, 'installed'), { 'aria-label': (busy ? '匯入中：' : '匯入') + '靈米碼表' })];
    }

    function methodRow(kind) {
      const item = st.rows?.find((other) => other.kind === kind);
      const isTable = TABLE_KINDS.includes(kind) || (kind === 'dayi' && !!st.tables?.dayi);
      const table = isTable ? st.tables?.[kind] : null;
      if (!item && !table) return null;
      const added = !!item?.added;
      const note = noteOf(kind);
      const noteId = note ? 'input-method-note-' + kind : null;
      let desc = null;
      if (table) {
        const [text, trouble] = rowText(kind, table, st.tables.installed, added);
        desc = h('div', { class: trouble ? 'desc trouble' : 'desc' }, text);
      } else if (isTable) desc = h('div', { class: 'desc trouble' }, '現在讀不到碼表的狀態：' + st.tablesError);
      // 碼表能用才給「加入」；已經加入的都能移除，碼表壞了先請使用者重新匯入。
      const canChange = item && (isTable ? added && table?.state !== 'broken' || table?.state === 'ready' : true);
      const status = added && table?.state !== 'broken' ? h('span', { class: 'status-ok' }, '已加入') : null;
      return row(
        h('div', {}, h('div', { class: 'label' }, full() ? NAMES[kind] : item.name), desc, note ? h('div', { class: 'desc', id: noteId, role: 'status' }, note.text) : null),
        full() ? h('div', { class: 'method-actions' }, table ? tableButtons(kind, added) : null, status,
          canChange ? changeButton(item, table && !added ? 'primary' : 'secondary', noteId) : null)
          : added ? h('div', { class: 'value' }, status) : changeButton(item, 'secondary', noteId));
    }

    function section() {
      if ((!st.rows && !st.error) || (full() && !st.tables && !st.tablesError)) return []; // 還沒查完
      const rows = kinds().map(methodRow).filter(Boolean);
      return [h('h2', {}, full() ? '輸入法' : '倉頡與速成'),
        st.rows ? null : h('div', { class: 'notice', role: 'status' }, '現在沒辦法在這裡加入：' + st.error),
        rows.length ? h('div', { class: 'card' }, ...rows) : null].filter(Boolean);
    }

    function installedRow(kind) {
      const { path } = st.tables.installed;
      const busy = busyWith(kind, 'installed');
      return row(
        h('div', {}, h('div', { class: 'label' }, '從已安裝的嘸蝦米匯入'),
          h('div', { class: 'desc' }, path ? '已自動找到 ' + path : '這台電腦沒有找到。裝好後按「再找一次」，或用下面兩種方式。')),
        path ? button(busy ? '匯入中…' : '匯入', 'primary', 'table-installed', () => load(kind, 'installed'), { 'aria-label': '從已安裝的嘸蝦米匯入' })
          : button('再找一次', 'secondary', 'table-installed', scan));
    }

    function urlForm(kind) {
      const busy = busyWith(kind, 'url');
      const submit = h('button', { type: 'submit', class: 'secondary', 'data-focus': 'table-download', disabled: !!st.busy || !st.url.trim() }, '下載並匯入');
      const input = h('input', {
        type: 'url', id: 'table-url', class: 'table-url', 'data-focus': 'table-url', autocomplete: 'off', spellcheck: 'false', maxlength: 2048, value: st.url,
        disabled: !!st.busy, 'aria-describedby': 'table-url-help',
        oninput: (event) => { st.url = event.target.value; submit.disabled = !st.url.trim(); },
        oncompositionstart: () => { st.composing = true; },
        oncompositionend: (event) => { st.composing = false; st.url = event.target.value; ctx.render(); },
      });
      return h('form', { class: 'table-download', novalidate: true, onsubmit: (event) => { event.preventDefault(); download(kind); } },
        h('label', { class: 'label', for: 'table-url' }, '從網址下載'),
        h('div', { class: 'table-url-row' }, input,
          busy ? h('button', { type: 'button', class: 'secondary', 'data-focus': 'table-cancel', onclick: () => invoke('cancel_import') }, '取消') : submit),
        busy ? [h('div', { class: 'desc', id: 'table-url-help', role: 'status' }, '下載中…'), h('progress', { 'aria-label': '下載進度' })]
          : h('div', { class: 'desc', id: 'table-url-help' }, '貼上碼表檔的網址，GitHub 的檔案頁也可以。'));
    }

    // 匯入頁的內容；沒有打開時是 null。
    function importPage() {
      const kind = st.importing;
      if (!kind || !full() || !st.tables) return null;
      const table = st.tables[kind];
      if (!table) return null;
      const dayi = kind === 'dayi';
      const reading = busyWith(kind, 'file');
      const current = table.state === 'ready' ? tableText(table) : '讀不到這份碼表' + (table.detail ? '：' + table.detail : '。');
      return [
        h('button', { type: 'button', class: 'link table-back', 'data-focus': 'table-back', disabled: !!st.busy && st.busy.what !== 'url', onclick: close }, '回到總覽'),
        h('h1', { tabindex: '-1', 'data-focus': 'table-heading' }, dayi ? '管理大易碼表' : '匯入' + (kind === 'table' ? '自訂碼表' : '靈米碼表')),
        h('p', { class: 'lead' }, dayi ? '刪除碼表會一併移除大易輸入法。要再使用時，可從總覽重新下載。' : '匯入後就能切換使用。碼表只存在這台電腦，不會上傳。'),
        st.importError ? h('div', { class: 'notice error', role: 'alert' }, st.importError) : null,
        !dayi && ctx.isMac() && table.state !== 'ready' && !isAdded(kind) ? h('div', { class: 'notice info' }, '匯入後會加入輸入法清單，' + MAC_ASKS) : null,
        table.state === 'none' ? null : h('div', { class: 'card table-current' }, row(
          h('div', {}, h('div', { class: 'label' }, '目前的碼表'), h('div', { class: table.state === 'ready' ? 'desc' : 'desc trouble' }, current)),
          button(busyWith(kind, 'delete') ? '刪除中…' : '刪除碼表', 'secondary', 'table-delete', () => remove(kind)))),
        !dayi && h('div', { class: 'card' },
          kind === 'lingmi' && st.tables.installed.supported ? installedRow(kind) : null,
          row(h('div', {}, h('div', { class: 'label' }, '選擇檔案'), h('div', { class: 'desc' }, kind === 'lingmi' ? '.cin 或 liu-uni.tab' : '.cin')),
            button(reading ? '匯入中…' : '選擇檔案…', 'secondary', 'table-file', () => pick(kind))),
          urlForm(kind)),
      ].filter(Boolean);
    }

    // 搜尋找得到總覽的名稱：列得出來的那幾種；查不到清單時全部都算，那一段會說明原因。
    const names = () => kinds().filter((kind) => !st.rows || st.rows.some((item) => item.kind === kind)).map((kind) => NAMES[kind]);

    return { refresh, section, names, importPage, leave, composing: () => st.composing, waiting: () => full() && !st.tables && !st.tablesError };
  };
})();
