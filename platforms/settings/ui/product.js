// 這份設定程式是哪一套輸入法（#433）：靈犀注音與靈犀字根用同一份畫面，名稱、頁首說明與範例依產品換。
// 產品由資料帶來：Rust 開視窗時放的 window.ZC_PRODUCT（第一格畫面就要對），以及 0c-update 的 product 欄位
// （docs/settings-contract.md）。都沒有（舊版 0c-update）就是靈犀注音。頁面藏不藏看 features，不看這裡。
(function () {
  'use strict';

  const ZHUYIN = {
    id: '0c', name: '靈犀注音', settings: '靈犀注音設定', icon: 'icon.png',
    leads: {
      mode: '用哪個鍵切換注音和英文，以及在注音中直接打英文。',
      candidates: '候選字怎麼排、怎麼選，以及要不要列出近音的字（模糊音）。',
      keyboard: '注音的鍵盤排列，以及標點符號和 Emoji 怎麼打。',
    },
    candidates: '是市事式試視室世士示勢適釋飾誓逝氏侍恃嗜噬拭弒仕柿螫豉諡舐筮', // 選字排列的預覽，六排時 30 個
    suggestions: ['候選', '標點', 'Shift', '聲調', '簡體', '英文', '更新'],
    repair: ['selection', 'neural'], // 修復設定檔時一併寫入的一項，值就是預設值
    command: 'set punctuation off -apply',
    guide: true, // 官網有設定說明與更新紀錄
    personal: true, // 有個人詞庫
    features: {}, // 資料還沒到時先當成這樣（同契約的 features）
  };
  const ZIGEN = {
    ...ZHUYIN,
    id: '0c-zigen', name: '靈犀字根', settings: '靈犀字根設定', icon: 'icon-zigen.png',
    leads: {
      mode: '用哪個鍵切換中文和英文。',
      candidates: '候選字怎麼排、怎麼選。',
      keyboard: '標點符號和 Emoji 怎麼打。',
    },
    candidates: '的我得等特風待私射符', // 速成 hi（竹戈）的候選
    suggestions: ['候選', '標點', 'Shift', '倉頡', '大易', '簡體', '英文', '更新'],
    repair: ['document-context', 'on'],
    command: 'set document-context off -apply',
    guide: false,
    rootWords: true,
    // 「選字」頁依適用的輸入法分組（#463；對照表與依據見 README）：速成以外的都一次送出一個字，沒有留在組字區、
    // 可以回頭修改的字，跟修改字詞有關的只有速成用得到。
    candidateGroups: [
      { title: '全部輸入法', keys: ['candidate-layout', 'candidate-size', 'style-page-size', 'zhuyin-error-hint', 'document-context', 'chinese-completion', 'personal-learning', 'double-backspace', 'guess-auto-commit', 'style-candidate-space', 'style-candidate-navigation'] },
      { title: '倉頡、速成', keys: ['selection-keys'] },
      { title: '只有速成', keys: ['space-selects', 'candidate-cursor', 'advance-after-select', 'esc-clear', 'style-tab', 'style-up', 'style-candidate-tab', 'style-candidate-enter'] },
    ],
    keyboardGroups: [{ title: '大易', keys: ['dayi-keys'] }], // 「鍵盤與符號」頁多出來的
    features: { vocab: true, models: false, profiles: false, input_methods: true },
  };

  // 資料的 product（{ id, name, settings }）→ 畫面要用的一份；名稱以資料為準。
  window.ZcProduct = (product) => {
    const base = product && product.id === ZIGEN.id ? ZIGEN : ZHUYIN;
    const text = (key) => (product && typeof product[key] === 'string' && product[key]) || base[key];
    return { ...base, name: text('name'), settings: text('settings'), updater: base.id + '-update' };
  };

  // 命令列範例的程式：Linux 的 ~/.local/bin 在 PATH 上，寫名稱就好；macOS 與 Windows 不在，要寫得出能照貼的路徑
  // （updater 是 app_info 找到的那一份）。
  window.ZcCommand = (name, updater, platform) => {
    if (!updater || /^linux/.test(platform || '')) return name;
    if (/^macos/.test(platform)) return updater.replace(/^\/Users\/[^/]+\//, '~/').replace(/[^\p{L}\p{N}/._~-]/gu, '\\$&');
    return /[\s&()']/.test(updater) ? '& "' + updater + '"' : updater; // 有空白時只有 PowerShell 能用，它是 Windows 終端機的預設
  };
})();
