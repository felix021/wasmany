// WasmAny Browser OS — Shared i18n Bus, Desktop Wallpaper Engine & Floating Multi-Window Manager
(function () {
  'use strict';

  // ---- 1. Unified 5-Language i18n Coordinator (zh, en, fr, es, ru) ----
  const LANG_KEY = 'wasmany_lang';
  const SUPPORTED_LANGS = ['zh', 'en', 'fr', 'es', 'ru'];
  const LANG_META = {
    zh: { short: '中文', name: '简体中文', htmlLang: 'zh-CN' },
    en: { short: 'EN', name: 'English', htmlLang: 'en' },
    fr: { short: 'FR', name: 'Français', htmlLang: 'fr' },
    es: { short: 'ES', name: 'Español', htmlLang: 'es' },
    ru: { short: 'RU', name: 'Русский', htmlLang: 'ru' },
  };
  function detectInitialLang() {
    try {
      const saved = localStorage.getItem(LANG_KEY);
      if (saved && SUPPORTED_LANGS.includes(saved)) return saved;
    } catch (_) {}
    const nav = (navigator.language || 'en').toLowerCase();
    if (nav.startsWith('zh')) return 'zh';
    if (nav.startsWith('fr')) return 'fr';
    if (nav.startsWith('es')) return 'es';
    if (nav.startsWith('ru')) return 'ru';
    return 'en';
  }
  let currentLang = detectInitialLang();
  const langListeners = new Set();

  let langMenuEl = null;
  function closeLangMenu() {
    if (langMenuEl) { langMenuEl.remove(); langMenuEl = null; }
  }
  function openLangMenu(anchorEl) {
    if (langMenuEl) { closeLangMenu(); return; }
    const menu = document.createElement('div');
    menu.className = 'os-ctx-menu os-lang-menu';
    menu.id = 'osLangMenu';
    for (const code of SUPPORTED_LANGS) {
      const btn = document.createElement('button');
      btn.className = 'os-ctx-item' + (code === currentLang ? ' active' : '');
      btn.dataset.langCode = code;
      btn.innerHTML = `<span>${code === currentLang ? '✓' : ''}</span><span>${LANG_META[code].name}</span><span class="os-ctx-tag">${LANG_META[code].short}</span>`;
      btn.onclick = (e) => {
        e.stopPropagation();
        closeLangMenu();
        i18nBus.setLang(code);
      };
      menu.appendChild(btn);
    }
    document.body.appendChild(menu);
    langMenuEl = menu;
    const rect = anchorEl ? anchorEl.getBoundingClientRect() : { right: window.innerWidth - 16, top: window.innerHeight - 52 };
    const mw = menu.offsetWidth || 168;
    const mh = menu.offsetHeight || 180;
    menu.style.left = Math.max(8, Math.min(window.innerWidth - mw - 8, rect.right - mw)) + 'px';
    menu.style.top = Math.max(8, rect.top - mh - 8) + 'px';
    setTimeout(() => {
      window.addEventListener('click', closeLangMenu, { once: true });
    }, 0);
  }

  const i18nBus = {
    languages: SUPPORTED_LANGS,
    meta: LANG_META,
    getLang: () => currentLang,
    openLangMenu,
    cycleLang: () => {
      const idx = SUPPORTED_LANGS.indexOf(currentLang);
      i18nBus.setLang(SUPPORTED_LANGS[(idx + 1) % SUPPORTED_LANGS.length]);
    },
    setLang: (next) => {
      const normalized = SUPPORTED_LANGS.includes(next) ? next : 'en';
      currentLang = normalized;
      try { localStorage.setItem(LANG_KEY, currentLang); } catch (_) {}
      document.documentElement.lang = LANG_META[currentLang].htmlLang;
      for (const fn of langListeners) {
        try { fn(currentLang); } catch (_) {}
      }
    },
    onLangChange: (fn) => {
      if (typeof fn === 'function') langListeners.add(fn);
      return () => langListeners.delete(fn);
    },
  };
  window.__wasmanyI18n = i18nBus;

  // ---- 1b. Unified Color Scheme Bus (Dark / Light mode, synced to OS UI + Apps) ----
  const THEME_KEY = 'wasmany_theme_v1';
  let currentTheme = (() => {
    try {
      const saved = localStorage.getItem(THEME_KEY);
      if (saved === 'light' || saved === 'dark') return saved;
    } catch (_) {}
    return 'dark';
  })();
  const themeListeners = new Set();

  function applyThemeDOM() {
    const isLight = currentTheme === 'light';
    if (document.body) {
      document.body.classList.toggle('theme-light', isLight);
      document.body.classList.toggle('theme-dark', !isLight);
    }
    document.documentElement.dataset.theme = currentTheme;
    document.documentElement.style.colorScheme = currentTheme;
    const btn = document.getElementById('btnThemeToggle');
    if (btn) {
      btn.textContent = isLight ? '🌙' : '☀️';
      btn.title = currentLang === 'zh'
        ? (isLight ? '切换暗色模式' : '切换亮色模式')
        : (isLight ? 'Switch to Dark Mode' : 'Switch to Light Mode');
    }
  }

  const themeBus = {
    getTheme: () => currentTheme,
    setTheme: (next) => {
      const normalized = next === 'light' ? 'light' : 'dark';
      currentTheme = normalized;
      try { localStorage.setItem(THEME_KEY, currentTheme); } catch (_) {}
      applyThemeDOM();
      applyWallpaper();
      for (const fn of themeListeners) {
        try { fn(currentTheme); } catch (_) {}
      }
    },
    toggleTheme: () => themeBus.setTheme(currentTheme === 'light' ? 'dark' : 'light'),
    onThemeChange: (fn) => {
      if (typeof fn === 'function') themeListeners.add(fn);
      return () => themeListeners.delete(fn);
    },
  };
  window.__wasmanyTheme = themeBus;
  applyThemeDOM();
  i18nBus.onLangChange(() => applyThemeDOM());

  const WM_I18N = {
    zh: {
      wallpaperTitle: '桌面背景设置',
      wallpaperDesc: '选择内置动态渐变桌面或上传本地图片作为 WasmAny OS 桌面壁纸（仅存本地浏览器）。',
      wpUploadBtn: '上传自定义壁纸图片',
      wpResetBtn: '恢复默认',
      wpAurora: '极光午夜',
      wpOcean: '深海微光',
      wpSunset: '暮色霞光',
      wpEmerald: '翡翠秘境',
      wpSlate: '极简石墨',
      wpGrid: '赛博网格',
      wpDaylight: '晴空晨曦',
      wpFrost: '冰川素白',
      wpCustom: '自定义图片',
      wpTabDark: '🌙 暗色模式壁纸',
      wpTabLight: '☀️ 亮色模式壁纸',
      winMin: '最小化',
      winMax: '最大化 / 还原',
      winClose: '关闭',
      tileRestore: '还原平铺前布局',
      tileTitle: '平铺窗口',
      noWindows: '桌面就绪',
      ctxSnapGrid: '对齐到网格',
      ctxFreeOverlap: '自由叠放（不吸附）',
      ctxTidyGrid: '整理图标到网格',
      ctxAlignTitle: '停靠对齐方向',
      ctxAlignLeft: '靠左对齐',
      ctxAlignRight: '靠右对齐',
      ctxAlignTop: '靠上对齐',
      ctxAlignBottom: '靠下对齐',
      ctxSizeTitle: '桌面图标尺寸',
      ctxSizeSm: '小图标',
      ctxSizeMd: '中图标（默认）',
      ctxSizeLg: '大图标（显示更长名称）',
      ctxInstall: '安装应用 (.ipa / .apk / .hpa / .elf)',
      ctxBrowser: '打开浏览器',
      ctxTerminal: '打开终端',
      ctxWabo: '打开 Wabo 助手',
      ctxWallpaper: '更换桌面背景',
    },
    en: {
      wallpaperTitle: 'Desktop Wallpaper',
      wallpaperDesc: 'Choose a built-in theme or upload a local image as your WasmAny OS desktop wallpaper (stored locally in your browser).',
      wpUploadBtn: 'Upload Custom Wallpaper',
      wpResetBtn: 'Reset Default',
      wpAurora: 'Aurora Night',
      wpOcean: 'Deep Ocean',
      wpSunset: 'Warm Sunset',
      wpEmerald: 'Emerald Mist',
      wpSlate: 'Minimal Slate',
      wpGrid: 'Cyber Grid',
      wpDaylight: 'Morning Sky',
      wpFrost: 'Arctic Frost',
      wpCustom: 'Custom Image',
      wpTabDark: '🌙 Dark Mode Wallpaper',
      wpTabLight: '☀️ Light Mode Wallpaper',
      winMin: 'Minimize',
      winMax: 'Maximize / Restore',
      winClose: 'Close',
      tileRestore: 'Restore Pre-Tile Layout',
      tileTitle: 'Tile Windows',
      noWindows: 'Desktop Ready',
      ctxSnapGrid: 'Snap Icons to Grid',
      ctxFreeOverlap: 'Free Placement (Overlap)',
      ctxTidyGrid: 'Clean Up to Grid',
      ctxAlignTitle: 'Align Icons To',
      ctxAlignLeft: 'Align Left',
      ctxAlignRight: 'Align Right',
      ctxAlignTop: 'Align Top',
      ctxAlignBottom: 'Align Bottom',
      ctxSizeTitle: 'Icon Size',
      ctxSizeSm: 'Small Icons',
      ctxSizeMd: 'Medium Icons',
      ctxSizeLg: 'Large Icons (Long Names)',
      ctxInstall: 'Install App (.ipa / .apk / .hpa / .elf)',
      ctxBrowser: 'Open Browser',
      ctxTerminal: 'Open Terminal',
      ctxWabo: 'Open Wabo Agent',
      ctxWallpaper: 'Change Wallpaper',
    },
    fr: {
      wallpaperTitle: 'Fond d\'écran', wallpaperDesc: 'Choisissez un thème intégré ou importez une image locale comme fond d\'écran WasmAny OS.',
      wpUploadBtn: 'Importer une image', wpResetBtn: 'Réinitialiser',
      wpAurora: 'Aurore', wpOcean: 'Océan profond', wpSunset: 'Crépuscule', wpEmerald: 'Émeraude',
      wpSlate: 'Ardoise', wpGrid: 'Grille cyber', wpDaylight: 'Matin clair', wpFrost: 'Givre polaire', wpCustom: 'Image perso',
      wpTabDark: '🌙 Mode sombre', wpTabLight: '☀️ Mode clair',
      winMin: 'Réduire', winMax: 'Agrandir / Restaurer', winClose: 'Fermer',
      tileRestore: 'Restaurer la disposition', tileTitle: 'Mosaïque', noWindows: 'Bureau prêt',
      ctxSnapGrid: 'Aligner sur la grille', ctxFreeOverlap: 'Placement libre', ctxTidyGrid: 'Ranger sur la grille',
      ctxAlignTitle: 'Alignement', ctxAlignLeft: 'À gauche', ctxAlignRight: 'À droite', ctxAlignTop: 'En haut', ctxAlignBottom: 'En bas',
      ctxSizeTitle: 'Taille des icônes', ctxSizeSm: 'Petites', ctxSizeMd: 'Moyennes', ctxSizeLg: 'Grandes (noms longs)',
      ctxInstall: 'Installer .ipa / .apk', ctxBrowser: 'Ouvrir le navigateur', ctxTerminal: 'Ouvrir le terminal', ctxWabo: 'Ouvrir Agent Wabo', ctxWallpaper: 'Changer le fond',
    },
    es: {
      wallpaperTitle: 'Fondo de pantalla', wallpaperDesc: 'Elige un tema integrado o sube una imagen local como fondo de escritorio de WasmAny OS.',
      wpUploadBtn: 'Subir imagen personalizada', wpResetBtn: 'Restablecer',
      wpAurora: 'Aurora', wpOcean: 'Océano profundo', wpSunset: 'Atardecer', wpEmerald: 'Esmeralda',
      wpSlate: 'Pizarra', wpGrid: 'Rejilla cyber', wpDaylight: 'Cielo claro', wpFrost: 'Escarcha', wpCustom: 'Imagen propia',
      wpTabDark: '🌙 Modo oscuro', wpTabLight: '☀️ Modo claro',
      winMin: 'Minimizar', winMax: 'Maximizar / Restaurar', winClose: 'Cerrar',
      tileRestore: 'Restaurar ventanas', tileTitle: 'Mosaico', noWindows: 'Escritorio listo',
      ctxSnapGrid: 'Ajustar a cuadrícula', ctxFreeOverlap: 'Colocación libre', ctxTidyGrid: 'Ordenar en cuadrícula',
      ctxAlignTitle: 'Alinear iconos', ctxAlignLeft: 'Izquierda', ctxAlignRight: 'Derecha', ctxAlignTop: 'Arriba', ctxAlignBottom: 'Abajo',
      ctxSizeTitle: 'Tamaño de iconos', ctxSizeSm: 'Pequeños', ctxSizeMd: 'Medianos', ctxSizeLg: 'Grandes (nombres largos)',
      ctxInstall: 'Instalar .ipa / .apk', ctxBrowser: 'Abrir navegador', ctxTerminal: 'Abrir terminal', ctxWabo: 'Abrir Agente Wabo', ctxWallpaper: 'Cambiar fondo',
    },
    ru: {
      wallpaperTitle: 'Обои рабочего стола', wallpaperDesc: 'Выберите встроенную тему или загрузите локальное изображение для рабочего стола WasmAny OS.',
      wpUploadBtn: 'Загрузить свои обои', wpResetBtn: 'Сбросить',
      wpAurora: 'Северное сияние', wpOcean: 'Глубокий океан', wpSunset: 'Закат', wpEmerald: 'Изумруд',
      wpSlate: 'Графит', wpGrid: 'Кибер-сетка', wpDaylight: 'Утреннее небо', wpFrost: 'Арктический лёд', wpCustom: 'Своё фото',
      wpTabDark: '🌙 Тёмная тема', wpTabLight: '☀️ Светлая тема',
      winMin: 'Свернуть', winMax: 'Развернуть / Восстановить', winClose: 'Закрыть',
      tileRestore: 'Восстановить окна', tileTitle: 'Плитка', noWindows: 'Рабочий стол готов',
      ctxSnapGrid: 'Привязка к сетке', ctxFreeOverlap: 'Свободное размещение', ctxTidyGrid: 'Упорядочить по сетке',
      ctxAlignTitle: 'Выравнивание', ctxAlignLeft: 'По левому краю', ctxAlignRight: 'По правому краю', ctxAlignTop: 'По верхнему краю', ctxAlignBottom: 'По нижнему краю',
      ctxSizeTitle: 'Размер значков', ctxSizeSm: 'Мелкие', ctxSizeMd: 'Средние', ctxSizeLg: 'Крупные (длинные имена)',
      ctxInstall: 'Установить .ipa / .apk', ctxBrowser: 'Открыть браузер', ctxTerminal: 'Открыть терминал', ctxWabo: 'Открыть Агент Wabo', ctxWallpaper: 'Сменить обои',
    },
  };
  const wt = (k) => (WM_I18N[i18nBus.getLang()] || WM_I18N.en)[k] || k;

  // ---- 2. Desktop Wallpapers (built-in CSS presets + IndexedDB custom image) ----
  const WALLPAPER_PRESETS = [
    {
      id: 'aurora',
      i18n: 'wpAurora',
      bg: 'radial-gradient(ellipse 85% 65% at 15% 15%, rgba(56, 189, 248, 0.28), transparent 58%), radial-gradient(ellipse 70% 60% at 85% 20%, rgba(129, 140, 248, 0.28), transparent 55%), radial-gradient(ellipse 65% 55% at 50% 90%, rgba(52, 211, 153, 0.2), transparent 60%), linear-gradient(160deg, #060b16 0%, #0d1629 52%, #070d1a 100%)',
    },
    {
      id: 'ocean',
      i18n: 'wpOcean',
      bg: 'radial-gradient(circle at 22% 78%, rgba(14, 165, 233, 0.34), transparent 48%), radial-gradient(circle at 78% 18%, rgba(37, 99, 235, 0.32), transparent 52%), linear-gradient(145deg, #020b18 0%, #06213c 48%, #041224 100%)',
    },
    {
      id: 'sunset',
      i18n: 'wpSunset',
      bg: 'radial-gradient(ellipse 80% 60% at 20% 20%, rgba(244, 114, 182, 0.28), transparent 55%), radial-gradient(ellipse 75% 60% at 82% 75%, rgba(251, 146, 60, 0.25), transparent 55%), linear-gradient(155deg, #12091b 0%, #241335 48%, #160c1f 100%)',
    },
    {
      id: 'emerald',
      i18n: 'wpEmerald',
      bg: 'radial-gradient(ellipse 80% 60% at 75% 25%, rgba(16, 185, 129, 0.28), transparent 55%), radial-gradient(ellipse 70% 60% at 20% 80%, rgba(6, 182, 212, 0.22), transparent 55%), linear-gradient(160deg, #041313 0%, #082422 50%, #051114 100%)',
    },
    {
      id: 'slate',
      i18n: 'wpSlate',
      bg: 'radial-gradient(ellipse 90% 60% at 50% 0%, rgba(148, 163, 184, 0.14), transparent 60%), linear-gradient(180deg, #0f172a 0%, #090e1a 100%)',
    },
    {
      id: 'grid',
      i18n: 'wpGrid',
      bg: 'linear-gradient(rgba(56, 189, 248, 0.06) 1px, transparent 1px), linear-gradient(90deg, rgba(56, 189, 248, 0.06) 1px, transparent 1px), radial-gradient(ellipse 75% 55% at 50% 20%, rgba(99, 102, 241, 0.26), transparent 60%), #050814',
      bgSize: '36px 36px, 36px 36px, auto, auto',
    },
    {
      id: 'daylight',
      i18n: 'wpDaylight',
      bg: 'radial-gradient(ellipse 80% 60% at 15% 18%, rgba(56, 189, 248, 0.32), transparent 55%), radial-gradient(ellipse 70% 55% at 85% 22%, rgba(167, 139, 250, 0.28), transparent 55%), radial-gradient(ellipse 65% 55% at 50% 90%, rgba(52, 211, 153, 0.22), transparent 60%), linear-gradient(155deg, #e0f2fe 0%, #eef2ff 50%, #f1f5f9 100%)',
    },
    {
      id: 'frost',
      i18n: 'wpFrost',
      bg: 'radial-gradient(ellipse 75% 55% at 25% 20%, rgba(147, 197, 253, 0.35), transparent 55%), radial-gradient(ellipse 70% 50% at 80% 80%, rgba(251, 207, 232, 0.32), transparent 55%), linear-gradient(160deg, #f8fafc 0%, #e2e8f0 100%)',
    },
  ];

  const WP_STORAGE_KEY_DARK = 'wasmany_os_wallpaper_dark_v2';
  const WP_STORAGE_KEY_LIGHT = 'wasmany_os_wallpaper_light_v2';
  const WP_DB_NAME = 'wasmany_os_prefs_v1';
  const wallpaperIds = { dark: 'aurora', light: 'daylight' };
  const customWallpaperUrls = { dark: '', light: '' };
  let wpPickerMode = currentTheme;

  function openPrefsDB() {
    return new Promise((resolve, reject) => {
      if (typeof indexedDB === 'undefined') return reject(new Error('no indexedDB'));
      const req = indexedDB.open(WP_DB_NAME, 1);
      req.onupgradeneeded = () => {
        if (!req.result.objectStoreNames.contains('kv')) req.result.createObjectStore('kv');
      };
      req.onerror = () => reject(req.error);
      req.onsuccess = () => resolve(req.result);
    });
  }

  async function saveCustomWallpaperBlob(mode, blob) {
    try {
      const db = await openPrefsDB();
      await new Promise((resolve, reject) => {
        const tx = db.transaction('kv', 'readwrite');
        tx.objectStore('kv').put(blob, 'wallpaper_blob_' + mode);
        tx.oncomplete = () => { db.close(); resolve(); };
        tx.onerror = () => { db.close(); reject(tx.error); };
      });
    } catch (_) {}
  }

  async function loadCustomWallpaperBlob(mode) {
    try {
      const db = await openPrefsDB();
      return await new Promise((resolve) => {
        const tx = db.transaction('kv', 'readonly');
        const req = tx.objectStore('kv').get('wallpaper_blob_' + mode);
        req.onsuccess = () => { db.close(); resolve(req.result || null); };
        req.onerror = () => { db.close(); resolve(null); };
      });
    } catch (_) {
      return null;
    }
  }

  function applyWallpaper() {
    const desktop = document.getElementById('osDesktop');
    if (!desktop) return;
    const mode = currentTheme === 'light' ? 'light' : 'dark';
    const curId = wallpaperIds[mode] || (mode === 'light' ? 'daylight' : 'aurora');
    const customUrl = customWallpaperUrls[mode];
    if (curId === 'custom' && customUrl) {
      const scrim = mode === 'light'
        ? 'linear-gradient(rgba(255,255,255,0.10), rgba(255,255,255,0.18))'
        : 'linear-gradient(rgba(7,11,20,0.22), rgba(7,11,20,0.34))';
      desktop.style.backgroundImage = `${scrim}, url("${customUrl}")`;
      desktop.style.backgroundSize = 'cover';
      desktop.style.backgroundPosition = 'center';
      return;
    }
    const fallback = mode === 'light' ? 'daylight' : 'aurora';
    const preset = WALLPAPER_PRESETS.find((p) => p.id === curId) || WALLPAPER_PRESETS.find((p) => p.id === fallback) || WALLPAPER_PRESETS[0];
    desktop.style.backgroundImage = preset.bg;
    desktop.style.backgroundSize = preset.bgSize || 'auto';
    desktop.style.backgroundPosition = 'center';
  }

  async function initWallpaper() {
    try {
      const savedDark = localStorage.getItem(WP_STORAGE_KEY_DARK);
      const savedLight = localStorage.getItem(WP_STORAGE_KEY_LIGHT);
      if (savedDark) wallpaperIds.dark = savedDark;
      if (savedLight) wallpaperIds.light = savedLight;
    } catch (_) {}
    for (const mode of ['dark', 'light']) {
      if (wallpaperIds[mode] === 'custom') {
        const blob = await loadCustomWallpaperBlob(mode);
        if (blob) {
          customWallpaperUrls[mode] = URL.createObjectURL(blob);
        } else {
          wallpaperIds[mode] = mode === 'light' ? 'daylight' : 'aurora';
        }
      }
    }
    applyWallpaper();
  }

  function setWallpaperPreset(id, targetMode) {
    const mode = targetMode === 'light' || targetMode === 'dark' ? targetMode : currentTheme;
    wallpaperIds[mode] = id;
    try { localStorage.setItem(mode === 'light' ? WP_STORAGE_KEY_LIGHT : WP_STORAGE_KEY_DARK, id); } catch (_) {}
    applyWallpaper();
    renderWallpaperPickerBody();
  }

  async function setCustomWallpaperFile(file, targetMode) {
    if (!file) return;
    const mode = targetMode === 'light' || targetMode === 'dark' ? targetMode : currentTheme;
    if (customWallpaperUrls[mode]) URL.revokeObjectURL(customWallpaperUrls[mode]);
    customWallpaperUrls[mode] = URL.createObjectURL(file);
    wallpaperIds[mode] = 'custom';
    try { localStorage.setItem(mode === 'light' ? WP_STORAGE_KEY_LIGHT : WP_STORAGE_KEY_DARK, 'custom'); } catch (_) {}
    await saveCustomWallpaperBlob(mode, file);
    applyWallpaper();
    renderWallpaperPickerBody();
  }

  // ---- 3. Floating Multi-Window Manager ----
  const WIN_ICONS = {
    min: '<svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><line x1="3" y1="9.5" x2="9" y2="9.5"/></svg>',
    max: '<svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" aria-hidden="true"><rect x="2.2" y="2.2" width="7.6" height="7.6" rx="1.2"/></svg>',
    close: '<svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><line x1="3" y1="3" x2="9" y2="9"/><line x1="9" y1="3" x2="3" y2="9"/></svg>',
  };

  const windows = new Map();
  let topZ = 100;
  let activeWinId = null;
  let cascadeIdx = 0;
  let isTiled = false;
  let tileSavedGeom = new Map();

  function clearTiledState() {
    if (!isTiled) return;
    isTiled = false;
    tileSavedGeom.clear();
    syncTileButtonUI();
  }

  function syncTileButtonUI() {
    const btn = document.getElementById('btnArrangeTile');
    if (!btn) return;
    btn.classList.toggle('active', isTiled);
    btn.title = isTiled ? wt('tileRestore') : wt('tileTitle');
  }

  function getDesktopRect() {
    const desk = document.getElementById('osDesktop');
    if (!desk) return { width: window.innerWidth, height: window.innerHeight - 52 };
    return { width: desk.clientWidth || window.innerWidth, height: desk.clientHeight || (window.innerHeight - 52) };
  }

  function updateEmptyDesktopState() {
    const empty = document.getElementById('emptyState');
    if (!empty) return;
    const anyVisible = [...windows.values()].some((w) => !w.minimized);
    empty.style.display = anyVisible ? 'none' : '';
  }

  function renderTaskbarWindows() {
    const slot = document.getElementById('osTaskbarWindows');
    if (!slot) return;
    slot.innerHTML = '';
    for (const w of windows.values()) {
      const chip = document.createElement('button');
      chip.className = 'os-task-chip' + (w.id === activeWinId && !w.minimized ? ' active' : '') + (w.minimized ? ' minimized' : '');
      chip.dataset.winId = w.id;
      const dotCls = w.platform === 'ios' ? 'ios' : (w.platform === 'android' ? 'android' : 'tool');
      chip.innerHTML = `<span class="os-task-dot ${dotCls}"></span><span class="os-task-label"></span>`;
      chip.querySelector('.os-task-label').textContent = w.title || w.id;
      chip.title = w.title || w.id;
      chip.onclick = () => {
        if (w.minimized) {
          restoreWindow(w.id);
        } else if (activeWinId === w.id) {
          minimizeWindow(w.id);
        } else {
          focusWindow(w.id);
        }
      };
      slot.appendChild(chip);
    }
  }

  function clampPosition(w, x, y) {
    const dr = getDesktopRect();
    const maxX = Math.max(0, dr.width - Math.min(w.width, 160));
    const maxY = Math.max(0, dr.height - 44);
    const minX = -Math.max(0, w.width - 140);
    return {
      x: Math.max(minX, Math.min(x, maxX)),
      y: Math.max(0, Math.min(y, maxY)),
    };
  }

  function applyWindowGeometry(w, source = 'layout') {
    w.el.style.left = Math.round(w.x) + 'px';
    w.el.style.top = Math.round(w.y) + 'px';
    w.el.style.width = Math.round(w.width) + 'px';
    w.el.style.height = Math.round(w.height) + 'px';
    if (typeof w.onResize === 'function') {
      try { w.onResize(w.width, w.height, source); } catch (_) {}
    }
  }

  function focusWindow(id) {
    const w = windows.get(id);
    if (!w) return;
    if (w.minimized) {
      w.minimized = false;
      w.el.classList.remove('os-minimized');
      w.onMinimize?.(false);
    }
    topZ += 1;
    w.z = topZ;
    w.el.style.zIndex = String(w.z);
    for (const other of windows.values()) {
      other.el.classList.toggle('os-focused', other.id === id);
    }
    activeWinId = id;
    if (typeof w.onFocus === 'function') {
      try { w.onFocus(); } catch (_) {}
    }
    updateEmptyDesktopState();
    renderTaskbarWindows();
  }

  function minimizeWindow(id) {
    const w = windows.get(id);
    if (!w) return;
    if (w.minimized) return;
    w.minimized = true;
    w.el.classList.add('os-minimized');
    w.onMinimize?.(true);
    w.el.classList.remove('os-focused');
    if (activeWinId === id) activeWinId = null;
    updateEmptyDesktopState();
    renderTaskbarWindows();
  }

  function restoreWindow(id) {
    focusWindow(id);
  }

  function toggleMaximize(id) {
    const w = windows.get(id);
    if (!w) return;
    const dr = getDesktopRect();
    if (!w.maximized) {
      w.prevGeom = { x: w.x, y: w.y, width: w.width, height: w.height };
      w.maximized = true;
      w.el.classList.add('os-maximized');
      w.x = 8;
      w.y = 8;
      w.width = Math.max(w.minWidth, dr.width - 16);
      w.height = Math.max(w.minHeight, dr.height - 16);
    } else {
      w.maximized = false;
      w.el.classList.remove('os-maximized');
      if (w.prevGeom) {
        w.x = w.prevGeom.x;
        w.y = w.prevGeom.y;
        w.width = w.prevGeom.width;
        w.height = w.prevGeom.height;
      }
    }
    applyWindowGeometry(w, 'maximize');
    focusWindow(id);
  }

  function unregisterWindow(id) {
    const w = windows.get(id);
    if (!w) return;
    windows.delete(id);
    if (activeWinId === id) {
      let best = null;
      for (const other of windows.values()) {
        if (!other.minimized && (!best || other.z > best.z)) best = other;
      }
      activeWinId = best ? best.id : null;
      if (best) best.el.classList.add('os-focused');
    }
    updateEmptyDesktopState();
    renderTaskbarWindows();
  }

  function registerWindow(opts) {
    const id = String(opts.id);
    const el = opts.el;
    const dr = getDesktopRect();
    const minW = opts.minWidth || 300;
    const minH = opts.minHeight || 360;
    const initW = Math.min(opts.width || 420, Math.max(minW, dr.width - 32));
    const initH = Math.min(opts.height || 760, Math.max(minH, dr.height - 28));

    let initX = opts.x;
    let initY = opts.y;
    if (initX == null || initY == null) {
      const idx = cascadeIdx++;
      const baseX = dr.width > 900 ? 116 : 16;
      initX = baseX + (idx % 6) * 38;
      initY = 16 + (idx % 5) * 28;
      if (initX + initW > dr.width - 12) initX = Math.max(12, dr.width - initW - 12);
      if (initY + initH > dr.height - 12) initY = Math.max(8, dr.height - initH - 12);
    }

    const w = {
      id,
      el,
      title: opts.title || id,
      platform: opts.platform || 'tool',
      x: initX,
      y: initY,
      width: initW,
      height: initH,
      minWidth: minW,
      minHeight: minH,
      z: ++topZ,
      minimized: false,
      maximized: false,
      prevGeom: null,
      onResize: opts.onResize || null,
      onFocus: opts.onFocus || null,
      onMinimize: opts.onMinimize || null,
      onClose: opts.onClose || null,
    };

    el.classList.add('os-window');
    el.dataset.winId = id;
    windows.set(id, w);
    applyWindowGeometry(w);

    el.addEventListener('pointerdown', () => focusWindow(id), { capture: true });

    // Attach drag-to-move on handle
    const handle = opts.dragHandle || el.querySelector('.os-win-titlebar');
    if (handle) {
      handle.style.cursor = 'grab';
      handle.addEventListener('pointerdown', (ev) => {
        if (ev.button !== 0) return;
        if (ev.target && ev.target.closest('button, input, select, a, label')) return;
        ev.preventDefault();
        focusWindow(id);
        clearTiledState();
        if (w.maximized) {
          // Restore before dragging
          const ratio = (ev.clientX - w.x) / Math.max(1, w.width);
          toggleMaximize(id);
          w.x = ev.clientX - w.width * ratio;
          w.y = Math.max(0, ev.clientY - 20);
        }
        const startX = ev.clientX;
        const startY = ev.clientY;
        const origX = w.x;
        const origY = w.y;
        const desk = document.getElementById('osDesktop');
        if (desk) desk.classList.add('os-dragging');
        handle.style.cursor = 'grabbing';
        try { handle.setPointerCapture(ev.pointerId); } catch (_) {}

        const onMove = (me) => {
          const clamped = clampPosition(w, origX + (me.clientX - startX), origY + (me.clientY - startY));
          w.x = clamped.x;
          w.y = clamped.y;
          el.style.left = Math.round(w.x) + 'px';
          el.style.top = Math.round(w.y) + 'px';
        };
        const onUp = (ue) => {
          handle.style.cursor = 'grab';
          if (desk) desk.classList.remove('os-dragging');
          try { handle.releasePointerCapture(ue.pointerId); } catch (_) {}
          window.removeEventListener('pointermove', onMove);
          window.removeEventListener('pointerup', onUp);
          window.removeEventListener('pointercancel', onUp);
        };
        window.addEventListener('pointermove', onMove);
        window.addEventListener('pointerup', onUp);
        window.addEventListener('pointercancel', onUp);
      });
      handle.addEventListener('dblclick', (ev) => {
        if (ev.target && ev.target.closest('button, input, select, a, label')) return;
        toggleMaximize(id);
      });
    }

    // Attach 8-direction resize handles (4 edges + 4 corners, transparent at rest)
    el.querySelectorAll(':scope > .os-resize-handle').forEach((n) => n.remove());
    if (opts.resizable !== false) {
      const dirs = ['n', 's', 'e', 'w', 'nw', 'ne', 'sw', 'se'];
      for (const dir of dirs) {
        const grip = document.createElement('div');
        grip.className = 'os-resize-handle os-resize-' + dir;
        grip.dataset.dir = dir;
        el.appendChild(grip);

        grip.addEventListener('pointerdown', (ev) => {
          if (ev.button !== 0) return;
          ev.preventDefault();
          ev.stopPropagation();
          focusWindow(id);
          clearTiledState();
          w.maximized = false;
          el.classList.remove('os-maximized');
          const startX = ev.clientX;
          const startY = ev.clientY;
          const origX = w.x;
          const origY = w.y;
          const origW = w.width;
          const origH = w.height;
          const rightEdge = origX + origW;
          const bottomEdge = origY + origH;
          const drNow = getDesktopRect();
          const desk = document.getElementById('osDesktop');
          if (desk) desk.classList.add('os-dragging');
          grip.classList.add('active');
          try { grip.setPointerCapture(ev.pointerId); } catch (_) {}

          const onMove = (me) => {
            const dx = me.clientX - startX;
            const dy = me.clientY - startY;
            if (dir.includes('e')) {
              const nw = Math.max(w.minWidth, Math.min(origW + dx, drNow.width - origX + 120));
              w.width = nw;
            }
            if (dir.includes('w')) {
              const minLeft = Math.min(0, origX);
              const maxW = Math.max(w.minWidth, rightEdge - minLeft);
              const nw = Math.max(w.minWidth, Math.min(origW - dx, maxW));
              w.x = rightEdge - nw;
              w.width = nw;
            }
            if (dir.includes('s')) {
              const nh = Math.max(w.minHeight, Math.min(origH + dy, drNow.height - origY + 80));
              w.height = nh;
            }
            if (dir.includes('n')) {
              const maxH = Math.max(w.minHeight, bottomEdge);
              const nh = Math.max(w.minHeight, Math.min(origH - dy, maxH));
              w.y = bottomEdge - nh;
              w.height = nh;
            }
            applyWindowGeometry(w, 'resize-drag');
          };
          const onUp = (ue) => {
            grip.classList.remove('active');
            if (desk) desk.classList.remove('os-dragging');
            try { grip.releasePointerCapture(ue.pointerId); } catch (_) {}
            window.removeEventListener('pointermove', onMove);
            window.removeEventListener('pointerup', onUp);
            window.removeEventListener('pointercancel', onUp);
          };
          window.addEventListener('pointermove', onMove);
          window.addEventListener('pointerup', onUp);
          window.addEventListener('pointercancel', onUp);
        });
      }
    }

    focusWindow(id);
    return w;
  }

  function updateWindowTitle(id, title, platform) {
    const w = windows.get(id);
    if (!w) return;
    if (title) w.title = title;
    if (platform) w.platform = platform;
    renderTaskbarWindows();
  }

  function resizeWindowTo(id, width, height) {
    const w = windows.get(id);
    if (!w) return;
    const dr = getDesktopRect();
    w.maximized = false;
    w.el.classList.remove('os-maximized');
    w.width = Math.max(w.minWidth, Math.min(width, dr.width - 16));
    w.height = Math.max(w.minHeight, Math.min(height, dr.height - 16));
    const clamped = clampPosition(w, w.x, w.y);
    w.x = clamped.x;
    w.y = clamped.y;
    applyWindowGeometry(w, 'api');
  }

  function arrangeTile() {
    const vis = [...windows.values()].filter((w) => !w.minimized);
    if (!vis.length) {
      clearTiledState();
      return;
    }
    // Second click restores pre-tile geometry cleanly!
    if (isTiled && tileSavedGeom.size > 0) {
      for (const w of windows.values()) {
        const saved = tileSavedGeom.get(w.id);
        if (!saved) continue;
        w.maximized = !!saved.maximized;
        w.el.classList.toggle('os-maximized', w.maximized);
        w.x = saved.x;
        w.y = saved.y;
        w.width = saved.width;
        w.height = saved.height;
        applyWindowGeometry(w, 'arrange');
      }
      clearTiledState();
      return;
    }
    tileSavedGeom.clear();
    for (const w of vis) {
      tileSavedGeom.set(w.id, {
        x: w.x,
        y: w.y,
        width: w.width,
        height: w.height,
        maximized: w.maximized,
      });
    }
    const dr = getDesktopRect();
    const pad = 14;
    const cols = vis.length === 1 ? 1 : (vis.length <= 4 ? 2 : 3);
    const rows = Math.ceil(vis.length / cols);
    const cellW = Math.floor((dr.width - pad * (cols + 1)) / cols);
    const cellH = Math.floor((dr.height - pad * (rows + 1)) / rows);
    vis.forEach((w, idx) => {
      const col = idx % cols;
      const row = Math.floor(idx / cols);
      w.maximized = false;
      w.el.classList.remove('os-maximized');
      w.width = Math.max(w.minWidth, cellW);
      w.height = Math.max(w.minHeight, cellH);
      w.x = pad + col * (cellW + pad);
      w.y = pad + row * (cellH + pad);
      applyWindowGeometry(w, 'arrange');
    });
    isTiled = true;
    syncTileButtonUI();
  }

  function arrangeCascade() {
    clearTiledState();
    const vis = [...windows.values()].filter((w) => !w.minimized);
    const dr = getDesktopRect();
    const baseX = dr.width > 900 ? 116 : 16;
    vis.forEach((w, idx) => {
      w.maximized = false;
      w.el.classList.remove('os-maximized');
      w.x = Math.min(baseX + idx * 36, Math.max(12, dr.width - w.width - 12));
      w.y = Math.min(16 + idx * 28, Math.max(8, dr.height - w.height - 12));
      applyWindowGeometry(w);
      focusWindow(w.id);
    });
  }

  // ---- 4. Built-in Wallpaper Picker Window ----
  let wpWinEl = null;

  function renderWallpaperPickerBody() {
    if (!wpWinEl) return;
    const titleEl = wpWinEl.querySelector('[data-wp="title"]');
    if (titleEl) titleEl.textContent = wt('wallpaperTitle');
    updateWindowTitle('os-wallpaper', wt('wallpaperTitle'), 'tool');
    const body = wpWinEl.querySelector('[data-wp="body"]');
    if (!body) return;
    const activeWpId = wallpaperIds[wpPickerMode] || (wpPickerMode === 'light' ? 'daylight' : 'aurora');
    body.innerHTML = `
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-bottom:10px;">
        <div class="ts-seg">
          <button class="ts-seg-btn ${wpPickerMode === 'dark' ? 'active' : ''}" data-wpmode="dark">${wt('wpTabDark')}</button>
          <button class="ts-seg-btn ${wpPickerMode === 'light' ? 'active' : ''}" data-wpmode="light">${wt('wpTabLight')}</button>
        </div>
      </div>
      <div style="font-size:12px;color:#94a3b8;line-height:1.5;margin-bottom:10px;">${wt('wallpaperDesc')}</div>
      <div class="wp-grid">
        ${WALLPAPER_PRESETS.map((p) => `
          <button class="wp-swatch ${activeWpId === p.id ? 'active' : ''}" data-wpid="${p.id}">
            <div class="wp-preview" style="background-image:${p.bg};${p.bgSize ? 'background-size:' + p.bgSize : ''}"></div>
            <span>${wt(p.i18n)}</span>
          </button>
        `).join('')}
      </div>
      <div style="display:flex;gap:8px;align-items:center;margin-top:12px;flex-wrap:wrap;">
        <label class="btn btn-primary btn-sm" style="cursor:pointer;">
          <span>🖼</span><span>${wt('wpUploadBtn')}</span>
          <input type="file" accept="image/*" id="osWpFileInput" hidden />
        </label>
        <button class="btn btn-sm" id="osWpResetBtn">${wt('wpResetBtn')}</button>
      </div>
    `;
    body.querySelectorAll('[data-wpmode]').forEach((b) => {
      b.onclick = () => {
        wpPickerMode = b.dataset.wpmode;
        renderWallpaperPickerBody();
      };
    });
    body.querySelectorAll('[data-wpid]').forEach((b) => {
      b.onclick = () => setWallpaperPreset(b.dataset.wpid, wpPickerMode);
    });
    const fileIn = body.querySelector('#osWpFileInput');
    if (fileIn) {
      fileIn.onchange = () => {
        if (fileIn.files && fileIn.files[0]) setCustomWallpaperFile(fileIn.files[0], wpPickerMode);
      };
    }
    const resetBtn = body.querySelector('#osWpResetBtn');
    if (resetBtn) resetBtn.onclick = () => setWallpaperPreset(wpPickerMode === 'light' ? 'daylight' : 'aurora', wpPickerMode);
  }

  function openWallpaperPicker() {
    wpPickerMode = currentTheme === 'light' ? 'light' : 'dark';
    if (wpWinEl && windows.has('os-wallpaper')) {
      restoreWindow('os-wallpaper');
      renderWallpaperPickerBody();
      return;
    }
    const host = document.getElementById('devicesGrid') || document.getElementById('osDesktop');
    if (!host) return;
    const win = document.createElement('div');
    win.className = 'os-tool-win';
    win.id = 'osWallpaperWindow';
    win.innerHTML = `
      <div class="os-win-titlebar">
        <div class="os-win-title-group">
          <span>🖼</span>
          <span class="os-win-title" data-wp="title"></span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-wact="min" title="${wt('winMin')}">${WIN_ICONS.min}</button>
          <button class="os-win-btn" data-wact="max" title="${wt('winMax')}">${WIN_ICONS.max}</button>
          <button class="os-win-btn os-win-btn-close" data-wact="close" title="${wt('winClose')}">${WIN_ICONS.close}</button>
        </div>
      </div>
      <div class="os-tool-body" data-wp="body"></div>
    `;
    host.appendChild(win);
    wpWinEl = win;
    registerWindow({
      id: 'os-wallpaper',
      el: win,
      title: wt('wallpaperTitle'),
      platform: 'tool',
      width: 480,
      height: 410,
      minWidth: 360,
      minHeight: 300,
    });
    win.querySelector('[data-wact="min"]').onclick = () => minimizeWindow('os-wallpaper');
    win.querySelector('[data-wact="max"]').onclick = () => toggleMaximize('os-wallpaper');
    win.querySelector('[data-wact="close"]').onclick = () => {
      unregisterWindow('os-wallpaper');
      win.remove();
      wpWinEl = null;
    };
    renderWallpaperPickerBody();
  }

  // ---- 4b. Draggable Desktop Icons + Right-Click Desktop Context Menu ----
  const ICON_PREFS_KEY = 'wasmany_desktop_icons_v1';
  const ICON_GRID_DIMS = {
    sm: { w: 78, h: 80 },
    md: { w: 96, h: 92 },
    lg: { w: 126, h: 118 },
  };
  let iconPrefs = (() => {
    try {
      const saved = JSON.parse(localStorage.getItem(ICON_PREFS_KEY) || 'null');
      if (saved && typeof saved === 'object') {
        return {
          snapToGrid: saved.snapToGrid !== false,
          align: ['left', 'right', 'top', 'bottom'].includes(saved.align) ? saved.align : 'left',
          size: ['sm', 'md', 'lg'].includes(saved.size) ? saved.size : 'md',
          positions: saved.positions && typeof saved.positions === 'object' ? saved.positions : {},
        };
      }
    } catch (_) {}
    return { snapToGrid: true, align: 'left', size: 'md', positions: {} };
  })();

  function saveIconPrefs() {
    try { localStorage.setItem(ICON_PREFS_KEY, JSON.stringify(iconPrefs)); } catch (_) {}
  }

  function getDesktopIconNodes() {
    const root = document.getElementById('osDesktopIcons');
    if (!root) return [];
    const out = [];
    for (const ch of Array.from(root.children)) {
      if (ch.id === 'osDesktopApps') {
        for (const appEl of Array.from(ch.children)) out.push(appEl);
      } else {
        out.push(ch);
      }
    }
    return out;
  }

  function getIconId(el, idx) {
    return el.dataset.iconId || el.id || ('icon-' + idx);
  }

  function computeAlignedSlot(idx, align, dr, cell) {
    const pad = 14;
    const cols = Math.max(1, Math.floor((dr.width - pad * 2) / cell.w));
    const rows = Math.max(1, Math.floor((dr.height - pad * 2) / cell.h));
    if (align === 'right') {
      const col = Math.floor(idx / rows);
      const row = idx % rows;
      return {
        x: Math.max(pad, dr.width - pad - cell.w - col * cell.w),
        y: pad + row * cell.h,
      };
    }
    if (align === 'top') {
      const row = Math.floor(idx / cols);
      const col = idx % cols;
      return {
        x: pad + col * cell.w,
        y: pad + row * cell.h,
      };
    }
    if (align === 'bottom') {
      const row = Math.floor(idx / cols);
      const col = idx % cols;
      return {
        x: pad + col * cell.w,
        y: Math.max(pad, dr.height - pad - cell.h - row * cell.h),
      };
    }
    // Default: align left (top-to-bottom columns)
    const col = Math.floor(idx / rows);
    const row = idx % rows;
    return {
      x: pad + col * cell.w,
      y: pad + row * cell.h,
    };
  }

  function snapCoordToFreeGrid(x, y, selfId, dr, cell) {
    const pad = 14;
    const maxCol = Math.max(0, Math.floor((dr.width - pad * 2 - cell.w) / cell.w));
    const maxRow = Math.max(0, Math.floor((dr.height - pad * 2 - cell.h) / cell.h));
    const baseCol = Math.max(0, Math.min(maxCol, Math.round((x - pad) / cell.w)));
    const baseRow = Math.max(0, Math.min(maxRow, Math.round((y - pad) / cell.h)));
    const occupied = new Set();
    for (const [id, pos] of Object.entries(iconPrefs.positions || {})) {
      if (id === selfId || !pos) continue;
      const oc = Math.round((pos.x - pad) / cell.w);
      const or = Math.round((pos.y - pad) / cell.h);
      occupied.add(`${oc},${or}`);
    }
    const key0 = `${baseCol},${baseRow}`;
    if (!occupied.has(key0)) {
      return { x: pad + baseCol * cell.w, y: pad + baseRow * cell.h };
    }
    // Spiral search for closest unoccupied cell
    for (let dist = 1; dist <= Math.max(maxCol, maxRow) + 4; dist++) {
      for (let dc = -dist; dc <= dist; dc++) {
        for (let drr = -dist; drr <= dist; drr++) {
          if (Math.abs(dc) !== dist && Math.abs(drr) !== dist) continue;
          const nc = baseCol + dc;
          const nr = baseRow + drr;
          if (nc < 0 || nr < 0 || nc > maxCol || nr > maxRow) continue;
          if (!occupied.has(`${nc},${nr}`)) {
            return { x: pad + nc * cell.w, y: pad + nr * cell.h };
          }
        }
      }
    }
    return { x: pad + baseCol * cell.w, y: pad + baseRow * cell.h };
  }

  function applyDesktopIconSizeClass() {
    const root = document.getElementById('osDesktopIcons');
    if (!root) return;
    root.classList.remove('icon-size-sm', 'icon-size-md', 'icon-size-lg');
    root.classList.add('icon-size-' + (iconPrefs.size || 'md'));
  }

  function attachIconDrag(el, iconId) {
    if (el.dataset.dragBound === '1') return;
    el.dataset.dragBound = '1';
    let suppressClick = false;
    el.addEventListener('click', (ev) => {
      if (suppressClick) {
        ev.preventDefault();
        ev.stopImmediatePropagation();
        suppressClick = false;
      }
    }, true);
    el.addEventListener('pointerdown', (ev) => {
      if (ev.button !== 0) return;
      if (ev.target && ev.target.closest('.os-desk-mini-btn')) return;
      const sx = ev.clientX;
      const sy = ev.clientY;
      const origX = parseFloat(el.style.left) || 14;
      const origY = parseFloat(el.style.top) || 14;
      let moved = false;
      const onMove = (me) => {
        const dx = me.clientX - sx;
        const dy = me.clientY - sy;
        if (!moved && Math.hypot(dx, dy) < 6) return;
        moved = true;
        suppressClick = true;
        el.classList.add('dragging');
        const dr = getDesktopRect();
        const cell = ICON_GRID_DIMS[iconPrefs.size] || ICON_GRID_DIMS.md;
        const nx = Math.max(6, Math.min(dr.width - cell.w + 4, origX + dx));
        const ny = Math.max(6, Math.min(dr.height - cell.h + 4, origY + dy));
        el.style.left = Math.round(nx) + 'px';
        el.style.top = Math.round(ny) + 'px';
      };
      const onUp = () => {
        window.removeEventListener('pointermove', onMove);
        window.removeEventListener('pointerup', onUp);
        if (!moved) return;
        el.classList.remove('dragging');
        const dr = getDesktopRect();
        const cell = ICON_GRID_DIMS[iconPrefs.size] || ICON_GRID_DIMS.md;
        let fx = parseFloat(el.style.left) || origX;
        let fy = parseFloat(el.style.top) || origY;
        if (iconPrefs.snapToGrid) {
          const snapped = snapCoordToFreeGrid(fx, fy, iconId, dr, cell);
          fx = snapped.x;
          fy = snapped.y;
        }
        el.style.left = Math.round(fx) + 'px';
        el.style.top = Math.round(fy) + 'px';
        iconPrefs.positions[iconId] = { x: Math.round(fx), y: Math.round(fy) };
        saveIconPrefs();
        setTimeout(() => { suppressClick = false; }, 60);
      };
      window.addEventListener('pointermove', onMove);
      window.addEventListener('pointerup', onUp);
    });
  }

  function layoutDesktopIcons(forceRealign = false) {
    applyDesktopIconSizeClass();
    const nodes = getDesktopIconNodes();
    const dr = getDesktopRect();
    const cell = ICON_GRID_DIMS[iconPrefs.size] || ICON_GRID_DIMS.md;
    if (forceRealign) iconPrefs.positions = {};
    nodes.forEach((el, idx) => {
      const id = getIconId(el, idx);
      el.classList.add('os-desk-positioned');
      let pos = iconPrefs.positions[id];
      if (!pos) {
        pos = computeAlignedSlot(idx, iconPrefs.align, dr, cell);
        if (iconPrefs.snapToGrid && !forceRealign) {
          pos = snapCoordToFreeGrid(pos.x, pos.y, id, dr, cell);
        }
        iconPrefs.positions[id] = { x: Math.round(pos.x), y: Math.round(pos.y) };
      }
      const cx = Math.max(6, Math.min(Math.max(6, dr.width - cell.w), pos.x));
      const cy = Math.max(6, Math.min(Math.max(6, dr.height - cell.h), pos.y));
      el.style.left = Math.round(cx) + 'px';
      el.style.top = Math.round(cy) + 'px';
      attachIconDrag(el, id);
    });
    saveIconPrefs();
  }

  let deskCtxMenu = null;
  function closeDesktopContextMenu() {
    if (deskCtxMenu) { deskCtxMenu.remove(); deskCtxMenu = null; }
  }
  function openDesktopContextMenu(clientX, clientY) {
    closeDesktopContextMenu();
    const menu = document.createElement('div');
    menu.className = 'os-ctx-menu';
    menu.id = 'osDeskCtxMenu';
    const mkItem = (label, checked, fn, icon = '') => {
      const b = document.createElement('button');
      b.className = 'os-ctx-item' + (checked ? ' active' : '');
      b.innerHTML = `<span class="os-ctx-chk">${checked ? '✓' : icon}</span><span>${label}</span>`;
      b.onclick = (e) => { e.stopPropagation(); closeDesktopContextMenu(); fn(); };
      return b;
    };
    const mkSec = (label) => {
      const d = document.createElement('div');
      d.className = 'os-ctx-sec';
      d.textContent = label;
      return d;
    };
    const mkSep = () => { const h = document.createElement('div'); h.className = 'os-ctx-sep'; return h; };

    menu.append(
      mkItem(wt('ctxSnapGrid'), iconPrefs.snapToGrid, () => { iconPrefs.snapToGrid = true; layoutDesktopIcons(true); }),
      mkItem(wt('ctxFreeOverlap'), !iconPrefs.snapToGrid, () => { iconPrefs.snapToGrid = false; saveIconPrefs(); }),
      mkItem(wt('ctxTidyGrid'), false, () => layoutDesktopIcons(true), '⊞'),
      mkSep(),
      mkSec(wt('ctxAlignTitle')),
      mkItem(wt('ctxAlignLeft'), iconPrefs.align === 'left', () => { iconPrefs.align = 'left'; layoutDesktopIcons(true); }, '⬅'),
      mkItem(wt('ctxAlignRight'), iconPrefs.align === 'right', () => { iconPrefs.align = 'right'; layoutDesktopIcons(true); }, '➡'),
      mkItem(wt('ctxAlignTop'), iconPrefs.align === 'top', () => { iconPrefs.align = 'top'; layoutDesktopIcons(true); }, '⬆'),
      mkItem(wt('ctxAlignBottom'), iconPrefs.align === 'bottom', () => { iconPrefs.align = 'bottom'; layoutDesktopIcons(true); }, '⬇'),
      mkSep(),
      mkSec(wt('ctxSizeTitle')),
      mkItem(wt('ctxSizeSm'), iconPrefs.size === 'sm', () => { iconPrefs.size = 'sm'; layoutDesktopIcons(true); }),
      mkItem(wt('ctxSizeMd'), iconPrefs.size === 'md', () => { iconPrefs.size = 'md'; layoutDesktopIcons(true); }),
      mkItem(wt('ctxSizeLg'), iconPrefs.size === 'lg', () => { iconPrefs.size = 'lg'; layoutDesktopIcons(true); }),
      mkSep(),
      mkItem(wt('ctxInstall'), false, () => {
        if (window.__wasmanyStudio && window.__wasmanyStudio.openInstallWindow) window.__wasmanyStudio.openInstallWindow();
        else document.getElementById('fileInput')?.click();
      }, '📲'),
      mkItem(wt('ctxBrowser'), false, () => window.__wasmanyBrowser && window.__wasmanyBrowser.open(), '🧭'),
      mkItem(wt('ctxTerminal'), false, () => window.__wasmanyTerminal && window.__wasmanyTerminal.open(), '>_'),
      mkItem(wt('ctxWabo'), false, () => window.__wasmanyAgent && window.__wasmanyAgent.open(), '🤖'),
      mkItem(wt('ctxWallpaper'), false, () => openWallpaperPicker(), '🖼')
    );

    document.body.appendChild(menu);
    deskCtxMenu = menu;
    const mw = menu.offsetWidth || 210;
    const mh = menu.offsetHeight || 360;
    menu.style.left = Math.max(8, Math.min(window.innerWidth - mw - 8, clientX)) + 'px';
    menu.style.top = Math.max(8, Math.min(window.innerHeight - mh - 56, clientY)) + 'px';
    setTimeout(() => {
      window.addEventListener('click', closeDesktopContextMenu, { once: true });
    }, 0);
  }

  function initDesktopIcons() {
    layoutDesktopIcons(false);
    const desk = document.getElementById('osDesktop');
    if (desk && !desk.dataset.ctxBound) {
      desk.dataset.ctxBound = '1';
      desk.addEventListener('contextmenu', (ev) => {
        if (ev.target && ev.target.closest('.os-window, .os-menubar, .os-launchpad-panel, .os-desk-app-wrap, .os-lp-app, .os-cc-popover, .os-ctx-menu')) return;
        ev.preventDefault();
        openDesktopContextMenu(ev.clientX, ev.clientY);
      });
    }
  }

  // ---- 5. OS Clock + Window Viewport Clamping on Browser Resize ----
  function startClock() {
    const tick = () => {
      const el = document.getElementById('osClock');
      if (!el) return;
      const d = new Date();
      el.textContent = String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0');
    };
    tick();
    setInterval(tick, 15000);
  }

  window.addEventListener('resize', () => {
    for (const w of windows.values()) {
      if (w.maximized) {
        const dr = getDesktopRect();
        w.width = Math.max(w.minWidth, dr.width - 16);
        w.height = Math.max(w.minHeight, dr.height - 16);
        applyWindowGeometry(w);
      } else {
        const clamped = clampPosition(w, w.x, w.y);
        w.x = clamped.x;
        w.y = clamped.y;
        w.el.style.left = Math.round(w.x) + 'px';
        w.el.style.top = Math.round(w.y) + 'px';
      }
    }
  });

  i18nBus.onLangChange(() => {
    renderWallpaperPickerBody();
    renderTaskbarWindows();
    syncTileButtonUI();
  });

  window.__wasmanyWM = {
    icons: WIN_ICONS,
    registerWindow,
    unregisterWindow,
    focusWindow,
    minimizeWindow,
    restoreWindow,
    toggleMaximize,
    updateWindowTitle,
    resizeWindowTo,
    arrangeTile,
    isTiled: () => isTiled,
    arrangeCascade,
    openWallpaperPicker,
    setWallpaperPreset,
    layoutDesktopIcons,
    getDesktopIconPrefs: () => JSON.parse(JSON.stringify(iconPrefs)),
    setDesktopIconPrefs: (patch, realign = true) => {
      iconPrefs = Object.assign(iconPrefs, patch || {});
      layoutDesktopIcons(realign);
    },
    openDesktopContextMenu,
    getWindows: () => [...windows.values()],
    refreshLayout: () => {
      for (const w of windows.values()) {
        if (w.maximized) {
          const dr = getDesktopRect();
          w.width = Math.max(w.minWidth, dr.width - 16);
          w.height = Math.max(w.minHeight, dr.height - 16);
          applyWindowGeometry(w);
        } else {
          const clamped = clampPosition(w, w.x, w.y);
          w.x = clamped.x;
          w.y = clamped.y;
          w.el.style.left = Math.round(w.x) + 'px';
          w.el.style.top = Math.round(w.y) + 'px';
        }
      }
    },
  };

  // Intercept accidental browser window/tab close (Cmd+W / Ctrl+W / closing tab)
  let exitGuardEnabled = true;
  window.addEventListener('beforeunload', (e) => {
    if (!exitGuardEnabled) return;
    e.preventDefault();
    e.returnValue = '';
  });
  window.addEventListener('keydown', (e) => {
    if (e.isComposing || e.keyCode === 229) return;
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && String(e.key || '').toLowerCase() === 'w') {
      // Where browsers/PWAs permit keydown interception for Cmd/Ctrl+W, prompt before closing
      e.preventDefault();
      const l = i18nBus.getLang();
      const msgs = {
        zh: '确定要关闭 WasmAny OS 窗口吗？当前运行中的应用状态将丢失。',
        en: 'Close the WasmAny OS window? Running app sessions will be terminated.',
        fr: 'Fermer la fenêtre WasmAny OS ? Les sessions d’applications en cours seront perdues.',
        es: '¿Cerrar la ventana de WasmAny OS? Se perderán las sesiones activas.',
        ru: 'Закрыть окно WasmAny OS? Активные сеансы приложений будут завершены.',
      };
      if (window.confirm(msgs[l] || msgs.en)) {
        exitGuardEnabled = false;
        window.close();
      }
    }
  });

  const bootWM = () => {
    initWallpaper();
    startClock();
    initDesktopIcons();
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', bootWM);
  else bootWM();
})();
