// WasmAny Browser OS — First-Visit Welcome & Help Window
(function () {
  'use strict';

  const SEEN_KEY = 'wasmany_help_seen_v1';

  const HELP_I18N = {
    zh: {
      winTitle: '欢迎使用 WasmAny OS · 使用指南',
      heroTag: '纯浏览器 WebAssembly 移动应用桌面',
      heroTitle: '在浏览器里直接运行真实的 iOS (.ipa) 与 Android (.apk) 应用',
      heroSub: '无需安装模拟器或上传安装包 —— WasmAny 将 ARM64 与 Dalvik 动态二进制翻译引擎（Wasm DBT）运行在隔离 Web Worker 中，应用文件 100% 留在本地浏览器。',
      secStart: '快速开始（3 步上手）',
      step1Title: '1. 安装与多开应用',
      step1Desc: '将任意 .ipa 或 .apk 文件直接拖放到桌面，或点击「安装应用」。安装包自动持久化在 /Applications 目录，重复上传支持一键开启独立分身 (1)/(2) 并重命名。',
      step2Title: '2. 自由窗口与真实设备环境',
      step2Desc: '支持多窗口并行、四边四角拖动缩放（自动同步分辨率，支持 iPhone Duo 内外屏）、圆角真机边框切换、亮色/暗色模式实时透传，以及独立可控的 Android / iPhone 真机指纹与传感器仿真。',
      step3Title: '3. 文件系统、网络后端与 Tailscale',
      step3Desc: '每个应用拥有独立沙箱文件系统，并默认映射共享目录（Downloads / Files），内置 Markdown/JSON/YAML 编辑器与音视频/PDF 预览。如需非 CORS / 原始 TCP·UDP 网络或内网互联，可连接自建 wasmany-server 并直接在桌面配置 Tailscale 与自建 DERP / IP-DERP。',
      secActions: '常用入口',
      actInstall: '📲 安装 .ipa / .apk',
      actFiles: '📁 打开文件管理器',
      actDevices: '🎛 打开设备管理器',
      actTailscale: '🔗 配置 Tailscale / DERP',
      actBackend: '🌐 配置自建网络后端',
      actTheme: '☀️/🌙 切换亮暗模式',
      actDocs: '📖 自建后端文档',
      actGithub: 'GitHub 开源仓库 →',
      showOnStartup: '下次访问时自动打开本帮助窗口',
      btnGotIt: '开始使用 WasmAny OS',
    },
    en: {
      winTitle: 'Welcome to WasmAny OS · Guide',
      heroTag: 'Pure-Browser WebAssembly Mobile Desktop',
      heroTitle: 'Run unmodified iOS (.ipa) & Android (.apk) apps directly in your browser',
      heroSub: 'Zero emulators, zero uploads — WasmAny runs ARM64 and Dalvik Dynamic Binary Translation (Wasm DBT) inside isolated Web Workers so your packages stay 100% local.',
      secStart: 'Quick Start in 3 Steps',
      step1Title: '1. Install & Multi-Instance',
      step1Desc: 'Drop any .ipa or .apk onto the desktop or click "Install App". Apps persist under /Applications for instant relaunch; duplicate uploads offer independent sandboxes (1)/(2) with custom renaming.',
      step2Title: '2. Flexible Windows & Clean Real-Device Profile',
      step2Desc: 'Run multiple apps side-by-side, resize from any edge or corner (live resolution sync including iPhone Duo cover/inner presets), toggle rounded device frames, pass Light/Dark mode through to apps, and customize realistic Android & iPhone templates + sensors.',
      step3Title: '3. Shared Filesystem, Self-Hosted Backend & Tailscale',
      step3Desc: 'Every app gets an isolated sandbox with mounted shared folders (Downloads / Files) plus a built-in Markdown/JSON/YAML editor and Media/PDF previewer. Connect a self-hosted wasmany-server for full HTTP/TCP/UDP sockets and native Tailscale / Headscale + custom DERP / IP-DERP.',
      secActions: 'Quick Launch',
      actInstall: '📲 Install .ipa / .apk',
      actFiles: '📁 File Manager',
      actDevices: '🎛 Device Manager',
      actTailscale: '🔗 Tailscale / DERP',
      actBackend: '🌐 Network Backend',
      actTheme: '☀️/🌙 Toggle Theme',
      actDocs: '📖 Self-Host Docs',
      actGithub: 'GitHub Repo →',
      showOnStartup: 'Show this guide automatically on next visit',
      btnGotIt: 'Get Started',
    },
  };

  const ht = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (HELP_I18N[l] || HELP_I18N.en)[k] || k;
  };

  function esc(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  let winEl = null;

  function isSeen() {
    try { return localStorage.getItem(SEEN_KEY) === '1'; } catch (_) { return false; }
  }

  function setSeen(v) {
    try {
      if (v) localStorage.setItem(SEEN_KEY, '1');
      else localStorage.removeItem(SEEN_KEY);
    } catch (_) {}
  }

  function renderBody() {
    if (!winEl) return;
    const titleEl = winEl.querySelector('[data-help="title"]');
    if (titleEl) titleEl.textContent = ht('winTitle');
    if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('os-help', ht('winTitle'), 'tool');
    const body = winEl.querySelector('[data-help="body"]');
    if (!body) return;

    const bInfo = window.__WASMANY_BUILD__;
    const verChip = bInfo && bInfo.version
      ? `${bInfo.version}${bInfo.commit && bInfo.commit !== 'dev' ? ' · ' + bInfo.commit : ''}`
      : '';

    body.innerHTML = `
      <div class="help-hero">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;">
          <span class="help-tag">${esc(ht('heroTag'))}</span>
          ${verChip ? `<span class="help-ver">${esc(verChip)}</span>` : ''}
        </div>
        <h2 class="help-title">${esc(ht('heroTitle'))}</h2>
        <p class="help-sub">${esc(ht('heroSub'))}</p>
      </div>

      <div class="help-sec-title">${esc(ht('secStart'))}</div>
      <div class="help-steps">
        <div class="help-step-card">
          <div class="help-step-head">${esc(ht('step1Title'))}</div>
          <div class="help-step-desc">${esc(ht('step1Desc'))}</div>
        </div>
        <div class="help-step-card">
          <div class="help-step-head">${esc(ht('step2Title'))}</div>
          <div class="help-step-desc">${esc(ht('step2Desc'))}</div>
        </div>
        <div class="help-step-card">
          <div class="help-step-head">${esc(ht('step3Title'))}</div>
          <div class="help-step-desc">${esc(ht('step3Desc'))}</div>
        </div>
      </div>

      <div class="help-sec-title">${esc(ht('secActions'))}</div>
      <div class="help-actions">
        <button class="btn btn-sm btn-primary" data-help-act="install">${esc(ht('actInstall'))}</button>
        <button class="btn btn-sm" data-help-act="files">${esc(ht('actFiles'))}</button>
        <button class="btn btn-sm" data-help-act="devices">${esc(ht('actDevices'))}</button>
        <button class="btn btn-sm" data-help-act="tailscale">${esc(ht('actTailscale'))}</button>
        <button class="btn btn-sm" data-help-act="backend">${esc(ht('actBackend'))}</button>
        <button class="btn btn-sm" data-help-act="theme">${esc(ht('actTheme'))}</button>
        <a class="btn btn-sm" href="https://github.com/felix021/wasmany/blob/main/docs/self-host-backend.md" target="_blank" rel="noopener">${esc(ht('actDocs'))}</a>
        <a class="btn btn-sm" href="https://github.com/felix021/wasmany" target="_blank" rel="noopener">${esc(ht('actGithub'))}</a>
      </div>

      <div class="help-footer">
        <label class="help-check">
          <input type="checkbox" id="helpShowStartupChk" ${!isSeen() ? 'checked' : ''} />
          <span>${esc(ht('showOnStartup'))}</span>
        </label>
        <button class="btn btn-sm btn-primary" data-help-act="gotit">${esc(ht('btnGotIt'))}</button>
      </div>
    `;

    const chk = body.querySelector('#helpShowStartupChk');
    if (chk) {
      chk.onchange = () => setSeen(!chk.checked);
    }

    body.querySelectorAll('[data-help-act]').forEach((btn) => {
      btn.onclick = () => {
        const a = btn.dataset.helpAct;
        if (a === 'install') document.getElementById('fileInput')?.click();
        else if (a === 'files') window.__wasmanyFS && window.__wasmanyFS.openFileManager();
        else if (a === 'devices') window.__wasmanyHWPanel && window.__wasmanyHWPanel.open();
        else if (a === 'tailscale') window.__wasmanyTailscale && window.__wasmanyTailscale.open();
        else if (a === 'backend') window.__wasmanyStudio && window.__wasmanyStudio.openBackendModal && window.__wasmanyStudio.openBackendModal();
        else if (a === 'theme') window.__wasmanyTheme && window.__wasmanyTheme.toggleTheme();
        else if (a === 'gotit') {
          setSeen(true);
          close();
        }
      };
    });
  }

  function ensureWindow() {
    if (winEl && document.body.contains(winEl)) return winEl;
    const grid = document.getElementById('devicesGrid');
    if (!grid) return null;
    const el = document.createElement('div');
    el.className = 'os-window os-tool-window os-help-window';
    el.id = 'osHelpWindow';
    el.innerHTML = `
      <div class="os-win-titlebar" data-drag-handle="1">
        <div class="os-win-title-group">
          <span>❓</span>
          <span class="os-win-title" data-help="title">Help</span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-help-win="min" title="Minimize">${window.__wasmanyWM ? window.__wasmanyWM.icons.min : '−'}</button>
          <button class="os-win-btn" data-help-win="max" title="Maximize">${window.__wasmanyWM ? window.__wasmanyWM.icons.max : '□'}</button>
          <button class="os-win-btn os-win-btn-close" data-help-win="close" title="Close">${window.__wasmanyWM ? window.__wasmanyWM.icons.close : '&times;'}</button>
        </div>
      </div>
      <div class="os-tool-body help-body" data-help="body"></div>
    `;
    grid.appendChild(el);
    winEl = el;
    el.querySelector('[data-help-win="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-help');
    el.querySelector('[data-help-win="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-help');
    el.querySelector('[data-help-win="close"]').onclick = () => {
      setSeen(true);
      close();
    };

    const w = Math.min(730, Math.max(420, window.innerWidth - 150));
    const h = Math.min(620, Math.max(420, window.innerHeight - 86));
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: 'os-help',
        el,
        title: ht('winTitle'),
        platform: 'tool',
        width: w,
        height: h,
        minWidth: 400,
        minHeight: 360,
        x: Math.max(108, Math.round((window.innerWidth - w) / 2)),
        y: Math.max(24, Math.round((window.innerHeight - h - 52) / 2)),
      });
    }
    return el;
  }

  function open() {
    ensureWindow();
    if (!winEl) return;
    winEl.style.display = 'flex';
    if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('os-help');
    renderBody();
  }

  function close() {
    if (winEl) {
      winEl.style.display = 'none';
      if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow('os-help');
      winEl.remove();
      winEl = null;
    }
  }

  function toggle() {
    if (winEl && winEl.style.display !== 'none') close();
    else open();
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => {
      if (winEl) renderBody();
    });
  }

  function maybeOpenFirstVisit() {
    if (!isSeen()) {
      // Defer slightly so desktop layout & version.js are settled
      setTimeout(() => {
        if (!isSeen() && (!window.__wasmanyStudio || window.__wasmanyStudio.getInstances().length === 0)) {
          open();
        }
      }, 180);
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', maybeOpenFirstVisit);
  } else {
    maybeOpenFirstVisit();
  }

  window.__wasmanyHelp = {
    open,
    close,
    toggle,
    isSeen,
    setSeen,
  };
})();
