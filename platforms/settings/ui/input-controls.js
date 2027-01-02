// 四個輸入設定頁共用的控制項。預覽只用設定值和固定範例，不送按鍵給引擎。
(function () {
  'use strict';

  window.ZcInputControls = function ({ h, labels, candidates, resume }) {
    const segmented = new Set(['toggle-key', 'mode-memory', 'start-mode', 'selection', 'candidate-cursor',
      'candidate-layout', 'candidate-rows', 'candidate-size', 'style-page-size', 'dayi-keys']);
    const dropdown = new Set(['keyboard-layout', 'selection-keys', 'shift-symbol-halfwidth', 'cjk-latin-space', 'double-backspace']);
    const label = (item, value) => item.value_labels?.[value] || labels[value] || value;
    let lastTap = null;
    let fullPage = false;

    // 只在這個按鈕上量時間，不攔截實體 Shift 或其他程式的快捷鍵。
    function trial(key, disabled) {
      const result = h('div', { class: 'trial-result', role: 'status' });
      const button = h('button', {
        type: 'button', class: 'trial-key', disabled, 'data-focus': 'shift-trial',
        'aria-label': '按住再放開，模擬單按 ' + key,
      }, '⇧ ', key);
      const help = '按住左邊按鈕再放開，或在按鈕上按住空白鍵。';
      const node = h('div', { class: 'setting-preview trial' }, button, result);
      let active = null;
      let started, limit;
      function show(ms) {
        limit = ms;
        if (active !== null) return;
        if (lastTap === null) {
          result.replaceChildren(h('strong', {}, '試按看看　'), help);
          return;
        }
        const ok = lastTap <= ms;
        result.replaceChildren('上次按了 ' + (lastTap / 1000).toFixed(3) + ' 秒　',
          h('strong', { class: ok ? 'status-ok' : 'status-warn' }, ok ? '會切換中英' : '超過時限，不切換'),
          h('div', {}, '調整時限就能比較同一次按壓的結果。'));
      }
      function start(id) {
        if (active !== null || disabled) return;
        active = id;
        started = performance.now();
        button.classList.add('holding');
        window.addEventListener('blur', cancel);
        result.textContent = '按住中… 放開看看結果。';
      }
      function finish(id, save) {
        if (active === null || id !== active) return;
        if (save) lastTap = Math.round(performance.now() - started);
        active = null;
        window.removeEventListener('blur', cancel);
        button.classList.remove('holding');
        show(limit);
        resume();
      }
      function cancel() { finish(active, false); }
      button.addEventListener('pointerdown', (e) => {
        if (e.button !== 0 || !e.isPrimary) return;
        button.setPointerCapture(e.pointerId);
        start(e.pointerId);
      });
      button.addEventListener('pointerup', (e) => finish(e.pointerId, true));
      button.addEventListener('lostpointercapture', (e) => finish(e.pointerId, false));
      button.addEventListener('blur', cancel);
      button.addEventListener('keydown', (e) => {
        if (e.key !== ' ' && e.key !== 'Enter') return;
        e.preventDefault();
        if (!e.repeat) start(e.key);
      });
      button.addEventListener('keyup', (e) => finish(e.key, true));
      return { node, show };
    }

    function timing(item, shown, attrs, commit, toggle) {
      const values = item.values;
      const name = toggle && toggle.value !== 'both' ? label(toggle, toggle.value) : 'Shift';
      const test = item.disabled ? null : trial(name, attrs.disabled);
      const output = h('span', { class: 'tap-value' });
      const defaultLabel = h('span', { class: 'tap-default' }, '預設');
      const reset = h('button', {
        type: 'button', class: 'link', disabled: attrs.disabled, 'data-focus': 'tap-reset',
        onclick: () => choose(item.default),
      }, '恢復預設');
      const range = h('input', {
        ...attrs, type: 'range', min: values[0], max: values[values.length - 1], step: Number(values[1]) - Number(values[0]),
        value: shown, 'aria-describedby': 'tap-guidance',
        oninput: display, onchange: () => { if (range.value !== shown) commit(range.value); },
        onpointerdown: () => range.classList.add('holding'),
        onpointerup: release, onpointercancel: release, onblur: release,
      });
      function release() {
        range.classList.remove('holding');
        resume();
      }
      function choose(value) {
        range.focus();
        if (value !== shown) commit(value);
      }
      const ticks = values.map((value) => h('button', {
        type: 'button', tabindex: '-1', disabled: attrs.disabled, 'aria-label': label(item, value),
        onclick: () => choose(value),
      }, String(Number(value) / 1000)));
      function display() {
        const value = range.value;
        const text = label(item, value);
        range.setAttribute('aria-valuetext', text);
        output.textContent = text;
        defaultLabel.hidden = value !== item.default;
        reset.hidden = value === item.default || !values.includes(item.default) || !!item.disabled;
        ticks.forEach((tick, i) => tick.classList.toggle('current', value === values[i]));
        test?.show(Number(value));
      }
      display();
      return h('div', { class: 'tap-control' },
        h('div', { class: 'tap-readout' }, reset, defaultLabel, output),
        h('div', { class: 'tap-scale' }, range, h('div', { class: 'tap-ticks' }, ...ticks)),
        h('div', { id: 'tap-guidance' }, h('span', {}, '← 常誤切就調短'), h('span', {}, '常切不過去就調長 →')),
        test?.node);
    }

    function choice(item, shown, disabled, copy, commit, items) {
      const { key, values = [] } = item;
      const group = { 'aria-labelledby': 'label-' + key, disabled, title: copy };
      const attrs = { ...group, name: key, 'data-focus': key };
      // 只有等距且遞增的數值才用滑桿。新舊契約的其他選項照原樣列出。
      if (key === 'shift-tap-ms' && values.includes(shown)) {
        const step = Number(values[1]) - Number(values[0]);
        if (Number.isInteger(step) && step > 0 && values.every((v, i) => v === String(Number(values[0]) + i * step))) {
          return timing(item, shown, attrs, commit, items.find((other) => other.key === 'toggle-key'));
        }
      }
      if (dropdown.has(key) || (key.startsWith('style-') && !segmented.has(key))) {
        return h('select', {
          ...attrs, class: 'setting-select', onblur: resume,
          onchange: (e) => commit(e.target.value),
        }, ...values.map((value) => h('option', { value, selected: value === shown }, label(item, value))));
      }
      return h('fieldset', { ...group, class: segmented.has(key) ? 'choices segments' : 'choices' },
        ...values.map((value) => h('label', {},
          h('input', {
            type: 'radio', name: key, value, checked: shown === value, 'data-focus': key + ':' + value,
            onclick: copy ? (e) => { e.preventDefault(); if (value !== shown) commit(value); } : null,
            onchange: () => commit(value),
          }), h('span', {}, label(item, value)))));
    }

    // 同核心：選字鍵分在鍵盤幾排時每排四個。
    const fourPerRow = ['1234qweras', 'qwerasdfzx', 'asdfzxcvbn'];

    function candidatePreview(items) {
      const get = (key) => {
        const item = items.find((i) => i.key === key);
        return item?.effective || item?.value;
      };
      const keys = get('selection-keys') || '1234567890';
      const layout = get('candidate-layout');
      const size = get('candidate-size');
      const perPage = Number(get('style-page-size')) || 10;
      const rows = layout === 'grid' ? Number(get('candidate-rows')) || 2 : 2;
      // 四排以上時每兩排共用一組選字鍵，每頁 8 個的鍵排成 4＋4。
      const columns = fourPerRow.includes(keys) || (rows > 2 && perPage === 8) ? 4 : 5;
      const count = rows > 2 ? rows * columns : perPage;
      const keyed = rows > 2 ? Math.min(perPage, columns * 2) : perPage;
      const list = h('div', { class: 'candidate-example' });
      list.classList.add(layout === 'grid' ? (columns === 4 ? 'four' : 'five') : layout === 'horizontal' ? 'across' : 'down');
      if (size === 'large' || size === 'extra-large') list.classList.add(size);
      const button = h('button', {
        type: 'button', class: 'link', 'data-focus': 'candidate-preview',
        onclick: () => { fullPage = !fullPage; draw(); },
      });
      function draw() {
        const n = fullPage || layout === 'grid' ? count : layout === 'horizontal' ? 5 : 3;
        button.textContent = fullPage ? '收合預覽' : '看整頁';
        button.setAttribute('aria-expanded', String(fullPage));
        list.replaceChildren(...Array.from(candidates().slice(0, n), (c, i) =>
          h('span', {}, h('small', {}, i < keyed ? keys[i] : ''), c)));
      }
      draw();
      return h('div', { class: 'setting-preview' },
        h('div', { class: 'candidate-caption' }, '排列預覽', layout !== 'grid' ? button : null), list);
    }

    function preview(item, items) {
      if (item.key === 'candidate-layout') return candidatePreview(items);
      const simplified = item.key === 'output-simplified';
      if (!simplified && item.key !== 'cjk-latin-space') return null;
      const value = window.ZcInputStylesLogic.controlState(item, false).value;
      const before = simplified ? '軟體開發' : '用Go寫第2版';
      const after = simplified ? (value === 'on' ? '软体开发' : before)
        : value === 'all' ? '用 Go 寫第 2 版' : value === 'on' ? '用 Go 寫第2版' : before;
      return h('div', { class: 'setting-preview text-example' },
        '組字', h('span', {}, before), '→　送出', h('strong', {}, after));
    }
    return { choice, preview };
  };
})();
