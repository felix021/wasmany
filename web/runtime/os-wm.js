// WasmAny Browser OS — Shared i18n Bus, Desktop Wallpaper Engine & Floating Multi-Window Manager
(function () {
  'use strict';

  // ---- 1. Unified i18n Coordinator (shared by app.js, hw-panel.js, os-fs.js, os-wm.js) ----
  const LANG_KEY = 'wasmany_lang';
  let currentLang = (() => {
    try {
      const saved = localStorage.getItem(LANG_KEY);
      if (saved === 'zh' || saved === 'en') return saved;
    } catch (_) {}
    return (navigator.language || '').toLowerCase().startsWith('zh') ? 'zh' : 'en';
  })();
  const langListeners = new Set();

  const i18nBus = {
    getLang: () => currentLang,
    setLang: (next) => {
      const normalized = next === 'zh' ? 'zh' : 'en';
      if (normalized === currentLang) {
        // Still notify so initial sync is idempotent if requested
      }
      currentLang = normalized;
      try { localStorage.setItem(LANG_KEY, currentLang); } catch (_) {}
      document.documentElement.lang = currentLang === 'zh' ? 'zh-CN' : 'en';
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
      winMin: '最小化',
      winMax: '最大化 / 还原',
      winClose: '关闭',
      tileRestore: '还原平铺前布局',
      tileTitle: '平铺窗口',
      noWindows: '桌面就绪',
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
      winMin: 'Minimize',
      winMax: 'Maximize / Restore',
      winClose: 'Close',
      tileRestore: 'Restore Pre-Tile Layout',
      tileTitle: 'Tile Windows',
      noWindows: 'Desktop Ready',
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

  const WP_STORAGE_KEY = 'wasmany_os_wallpaper_v1';
  const WP_DB_NAME = 'wasmany_os_prefs_v1';
  let currentWallpaperId = 'aurora';
  let customWallpaperUrl = '';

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

  async function saveCustomWallpaperBlob(blob) {
    try {
      const db = await openPrefsDB();
      await new Promise((resolve, reject) => {
        const tx = db.transaction('kv', 'readwrite');
        tx.objectStore('kv').put(blob, 'wallpaper_blob');
        tx.oncomplete = () => { db.close(); resolve(); };
        tx.onerror = () => { db.close(); reject(tx.error); };
      });
    } catch (_) {}
  }

  async function loadCustomWallpaperBlob() {
    try {
      const db = await openPrefsDB();
      return await new Promise((resolve) => {
        const tx = db.transaction('kv', 'readonly');
        const req = tx.objectStore('kv').get('wallpaper_blob');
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
    if (currentWallpaperId === 'custom' && customWallpaperUrl) {
      desktop.style.backgroundImage = `linear-gradient(rgba(7,11,20,0.22), rgba(7,11,20,0.34)), url("${customWallpaperUrl}")`;
      desktop.style.backgroundSize = 'cover';
      desktop.style.backgroundPosition = 'center';
      return;
    }
    let effId = currentWallpaperId;
    if (effId === 'aurora' && currentTheme === 'light') {
      effId = 'daylight';
    }
    const preset = WALLPAPER_PRESETS.find((p) => p.id === effId) || WALLPAPER_PRESETS[0];
    desktop.style.backgroundImage = preset.bg;
    desktop.style.backgroundSize = preset.bgSize || 'auto';
    desktop.style.backgroundPosition = 'center';
  }

  async function initWallpaper() {
    try {
      const saved = localStorage.getItem(WP_STORAGE_KEY);
      if (saved) currentWallpaperId = saved;
    } catch (_) {}
    if (currentWallpaperId === 'custom') {
      const blob = await loadCustomWallpaperBlob();
      if (blob) {
        customWallpaperUrl = URL.createObjectURL(blob);
      } else {
        currentWallpaperId = 'aurora';
      }
    }
    applyWallpaper();
  }

  function setWallpaperPreset(id) {
    currentWallpaperId = id;
    try { localStorage.setItem(WP_STORAGE_KEY, id); } catch (_) {}
    applyWallpaper();
    renderWallpaperPickerBody();
  }

  async function setCustomWallpaperFile(file) {
    if (!file) return;
    if (customWallpaperUrl) URL.revokeObjectURL(customWallpaperUrl);
    customWallpaperUrl = URL.createObjectURL(file);
    currentWallpaperId = 'custom';
    try { localStorage.setItem(WP_STORAGE_KEY, 'custom'); } catch (_) {}
    await saveCustomWallpaperBlob(file);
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
    w.minimized = true;
    w.el.classList.add('os-minimized');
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
    body.innerHTML = `
      <div style="font-size:12px;color:#94a3b8;line-height:1.5;margin-bottom:10px;">${wt('wallpaperDesc')}</div>
      <div class="wp-grid">
        ${WALLPAPER_PRESETS.map((p) => `
          <button class="wp-swatch ${currentWallpaperId === p.id ? 'active' : ''}" data-wpid="${p.id}">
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
    body.querySelectorAll('[data-wpid]').forEach((b) => {
      b.onclick = () => setWallpaperPreset(b.dataset.wpid);
    });
    const fileIn = body.querySelector('#osWpFileInput');
    if (fileIn) {
      fileIn.onchange = () => {
        if (fileIn.files && fileIn.files[0]) setCustomWallpaperFile(fileIn.files[0]);
      };
    }
    const resetBtn = body.querySelector('#osWpResetBtn');
    if (resetBtn) resetBtn.onclick = () => setWallpaperPreset('aurora');
  }

  function openWallpaperPicker() {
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

  const bootWM = () => {
    initWallpaper();
    startClock();
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', bootWM);
  else bootWM();
})();
