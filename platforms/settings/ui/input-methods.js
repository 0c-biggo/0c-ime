// 靈犀字根總覽的「倉頡與速成」（#433）：裝好後不會自己加進輸入法清單，由使用者在這裡按「加入」。
// 查詢與加入都是 0c-update input-methods（Rust 的 input_methods；契約見 docs/settings-contract.md）。
// 這台電腦查不到輸入法清單時說明原因（裝好後的第一步就在這裡，不能靜靜消失）；移除由系統自己的輸入法設定處理。靈犀注音沒有這個命令，app.js 不呼叫。
(function () {
  'use strict';

  const KINDS = ['cangjie', 'quick'];

  // 契約輸出 → 要畫的兩列；失敗、看不懂或沒有這兩種時是 null。
  function rowsOf(result) {
    if (!result || result.ok === false || !Array.isArray(result.input_methods)) return null;
    const rows = KINDS.map((kind) => result.input_methods.find((item) => item && item.kind === kind && typeof item.name === 'string' && item.name))
      .filter(Boolean).map((item) => ({ kind: item.kind, name: item.name, added: item.added === true }));
    return rows.length ? rows : null;
  }

  // 加入之後的提示：失敗說原因；還有一步要做（note）時寫在那一列下面，不另外提示；清單還沒列出來時照實說。
  function addedText(name, added, note, error) {
    if (added) return note ? null : ['已加入' + name + '。', 'ok'];
    if (error) return ['沒有加入' + name + '：' + error, 'error'];
    return note ? null : ['系統的輸入法清單還沒有列出' + name + '，請稍後再看。', 'warn'];
  }

  // macOS 加入時系統會問；第一次加入問兩次（先靈犀字根，再選的那一種），先說好才不會以為第一次沒按到。
  const MAC_ASKS = '請在系統的詢問中按「允許」。第一次加入會問兩次，都要按。';

  window.ZcInputMethodsLogic = { rowsOf, addedText, MAC_ASKS };

  // ctx：h、row、invoke、toast、errorText、isMac、render（重畫目前的頁面）。
  window.ZcInputMethods = function (ctx) {
    const { h, row, invoke, toast } = ctx;
    const st = { rows: null, error: '', busy: null, notes: {} };
    let turn = 0;

    async function query() { // { rows, error }
      try {
        const result = await invoke('input_methods', { add: null });
        const rows = rowsOf(result);
        return { rows, error: rows ? '' : ctx.errorText(result && result.error) };
      } catch (reason) {
        return { rows: null, error: String(reason) };
      }
    }

    function use(rows) {
      st.rows = rows;
      // 說明是「還沒加入時」給的（例如等使用者按允許），之後查到已加入就收掉。
      for (const item of rows || []) if (item.added && st.notes[item.kind] && !st.notes[item.kind].added) delete st.notes[item.kind];
    }

    // 開啟、回到總覽、視窗重新取得焦點時重查（使用者可能剛在系統設定改過）。加入中不查，由 add() 查。
    async function refresh() {
      if (st.busy) return;
      const mine = ++turn;
      const { rows, error } = await query();
      if (mine !== turn || (error === st.error && JSON.stringify(rows) === JSON.stringify(st.rows))) return;
      use(rows);
      st.error = error;
      ctx.render();
    }

    async function add(item) {
      if (st.busy) return;
      turn += 1; // 進行中的查詢是加入之前的狀態，丟掉
      st.busy = item.kind;
      delete st.notes[item.kind];
      ctx.render();
      let result = null;
      let error = '';
      try {
        result = await invoke('input_methods', { add: item.kind });
        if (!result || result.ok === false) error = ctx.errorText(result && result.error);
      } catch (reason) {
        error = String(reason);
      }
      // 重查才算數：剛加入時的回應可能早於系統更新清單。重查失敗時用加入的回應，再沒有就維持原樣，錯誤才有地方看。
      const rows = (await query()).rows || rowsOf(result) || st.rows;
      const added = !!rows.find((other) => other.kind === item.kind && other.added);
      const note = !error && typeof result.note === 'string' ? result.note : '';
      st.busy = null;
      use(rows);
      if (note) st.notes[item.kind] = { text: note, added };
      ctx.render();
      const message = addedText(item.name, added, note, error);
      if (message) toast(...message);
      // 加入中按鈕停用，焦點掉到頁面上：回到這一顆（沒加入成時），已加入就到另一顆。
      if (document.activeElement === document.body) {
        const next = document.querySelector('[data-focus="input-method-' + item.kind + '"]') || document.querySelector('[data-focus^="input-method-"]');
        if (next) next.focus();
      }
    }

    function section() {
      if (!st.rows) return st.error ? [h('h2', {}, '倉頡與速成'), h('div', { class: 'notice', role: 'status' }, '現在沒辦法在這裡加入：' + st.error)] : [];
      return [h('h2', {}, '倉頡與速成'), h('div', { class: 'card' }, ...st.rows.map((item) => {
        const note = st.notes[item.kind] || (st.busy === item.kind && ctx.isMac() ? { text: MAC_ASKS } : null);
        const noteId = 'input-method-note-' + item.kind;
        return row(
          h('div', {}, h('div', { class: 'label' }, item.name), note ? h('div', { class: 'desc', id: noteId, role: 'status' }, note.text) : null),
          item.added ? h('div', { class: 'value' }, h('span', { class: 'status-ok' }, '已加入'))
            : h('button', {
              type: 'button', class: 'secondary', 'data-focus': 'input-method-' + item.kind, disabled: !!st.busy,
              'aria-label': (st.busy === item.kind ? '加入中：' : '加入') + item.name, 'aria-describedby': note ? noteId : null, onclick: () => add(item),
            }, st.busy === item.kind ? '加入中…' : '加入'));
      }))];
    }

    return { refresh, section };
  };
})();
