// WasmAny Browser OS — Multi-Window & Multi-Tab Truecolor Unix Terminal
// Powered by real WebAssembly-compiled BusyBox 1.37.0, GNU Bash 5.3.0, and Zsh 5.9
// mounted directly onto WasmAny OS's unified VFS (/Shared, /Applications, /mnt/<smb|nfs>).
(function () {
  'use strict';

  const TERM_I18N = {
    zh: {
      appTitle: '终端',
      newTab: '新标签',
      newWin: '新建终端窗口',
      btnClear: '清屏',
      btnTheme: '亮/暗配色',
      wasmReady: 'Wasm 已就绪',
      wasmLoading: '正在加载 Wasm…',
      wasmLazy: 'Wasm 按需加载',
      inputPh: '输入 Unix 命令（支持 busybox / bash / zsh / 管道 / 重定向 / Tab 补全）…',
      hintKeys: '↑↓ 历史 · Tab 补全 · Ctrl+L 清屏 · 支持 24-bit Truecolor',
      welcomeLine1: 'WasmAny OS Unix 终端 — 真实 WebAssembly 移植版 BusyBox 1.37 · GNU Bash 5.3 · Zsh 5.9',
      welcomeLine2: '统一挂载 VFS: /Shared (Downloads/Files/Documents/Pictures) · /Applications · /mnt/<smb|nfs>',
      welcomeLine3: '试试运行: busybox --list | bash --version | zsh --version | colorcheck | ls -la /Shared | help',
    },
    en: {
      appTitle: 'Terminal',
      newTab: 'New Tab',
      newWin: 'New Terminal Window',
      btnClear: 'Clear',
      btnTheme: 'Light/Dark',
      wasmReady: 'Wasm Ready',
      wasmLoading: 'Loading Wasm…',
      wasmLazy: 'Wasm Lazy',
      inputPh: 'Enter Unix command (busybox / bash / zsh / pipes / redirects / Tab complete)…',
      hintKeys: '↑↓ History · Tab Complete · Ctrl+L Clear · 24-bit Truecolor',
      welcomeLine1: 'WasmAny OS Unix Terminal — Real WebAssembly BusyBox 1.37 · GNU Bash 5.3 · Zsh 5.9',
      welcomeLine2: 'Unified VFS: /Shared (Downloads/Files/Documents/Pictures) · /Applications · /mnt/<smb|nfs>',
      welcomeLine3: 'Try: busybox --list | bash --version | zsh --version | colorcheck | ls -la /Shared | help',
    },
    fr: {
      appTitle: 'Terminal',
      newTab: 'Nouvel onglet',
      newWin: 'Nouvelle fenêtre',
      btnClear: 'Effacer',
      btnTheme: 'Clair/Sombre',
      wasmReady: 'Wasm prêt',
      wasmLoading: 'Chargement Wasm…',
      wasmLazy: 'Wasm à la demande',
      inputPh: 'Commande Unix (busybox / bash / zsh / pipes / Tab)…',
      hintKeys: '↑↓ Historique · Tab Complétion · Ctrl+L Effacer · Truecolor 24-bit',
      welcomeLine1: 'Terminal Unix WasmAny OS — BusyBox 1.37 · GNU Bash 5.3 · Zsh 5.9 (WebAssembly)',
      welcomeLine2: 'VFS unifié : /Shared · /Applications · /mnt/<smb|nfs>',
      welcomeLine3: 'Essayez : busybox --list | bash --version | zsh --version | colorcheck | help',
    },
    es: {
      appTitle: 'Terminal',
      newTab: 'Nueva pestaña',
      newWin: 'Nueva ventana',
      btnClear: 'Limpiar',
      btnTheme: 'Claro/Oscuro',
      wasmReady: 'Wasm listo',
      wasmLoading: 'Cargando Wasm…',
      wasmLazy: 'Wasm bajo demanda',
      inputPh: 'Comando Unix (busybox / bash / zsh / tuberías / Tab)…',
      hintKeys: '↑↓ Historial · Tab Autocompletar · Ctrl+L Limpiar · Truecolor 24-bit',
      welcomeLine1: 'Terminal Unix WasmAny OS — BusyBox 1.37 · GNU Bash 5.3 · Zsh 5.9 (WebAssembly)',
      welcomeLine2: 'VFS unificado: /Shared · /Applications · /mnt/<smb|nfs>',
      welcomeLine3: 'Prueba: busybox --list | bash --version | zsh --version | colorcheck | help',
    },
    ru: {
      appTitle: 'Терминал',
      newTab: 'Новая вкладка',
      newWin: 'Новое окно',
      btnClear: 'Очистить',
      btnTheme: 'Тема',
      wasmReady: 'Wasm готов',
      wasmLoading: 'Загрузка Wasm…',
      wasmLazy: 'Wasm по запросу',
      inputPh: 'Команда Unix (busybox / bash / zsh / конвейеры / Tab)…',
      hintKeys: '↑↓ История · Tab Дополнение · Ctrl+L Очистить · 24-bit Truecolor',
      welcomeLine1: 'Unix-терминал WasmAny OS — BusyBox 1.37 · GNU Bash 5.3 · Zsh 5.9 (WebAssembly)',
      welcomeLine2: 'Единая ФС: /Shared · /Applications · /mnt/<smb|nfs>',
      welcomeLine3: 'Попробуйте: busybox --list | bash --version | zsh --version | colorcheck | help',
    },
  };

  const tt = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (TERM_I18N[l] || TERM_I18N.en)[k] || k;
  };

  function escHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function normPath(p, cwd) {
    let s = String(p || '').trim();
    if (!s) return cwd || '/Home';
    if (s === '~' || s === '/home/wasmany') return '/Home';
    if (s.startsWith('~/')) s = '/Home/' + s.slice(2);
    else if (s.startsWith('/home/wasmany/')) s = '/Home/' + s.slice('/home/wasmany/'.length);
    if (!s.startsWith('/')) s = (cwd || '/Home').replace(/\/+$/, '') + '/' + s;
    const parts = s.split('/').filter((x) => x && x !== '.');
    const out = [];
    for (const part of parts) {
      if (part === '..') out.pop();
      else out.push(part);
    }
    return '/' + out.join('/');
  }

  // ==================== 1. Full 24-bit Truecolor / 256-color ANSI SGR Parser ====================
  const ANSI_16 = [
    '#1e293b', '#ef4444', '#22c55e', '#eab308', '#3b82f6', '#c084fc', '#06b6d4', '#cbd5e1',
    '#64748b', '#f87171', '#4ade80', '#facc15', '#60a5fa', '#e879f9', '#22d3ee', '#f8fafc',
  ];

  function xterm256ToRgb(n) {
    n = Math.max(0, Math.min(255, n | 0));
    if (n < 16) return ANSI_16[n];
    if (n >= 232) {
      const v = 8 + (n - 232) * 10;
      return `rgb(${v},${v},${v})`;
    }
    const idx = n - 16;
    const r = Math.floor(idx / 36);
    const g = Math.floor((idx % 36) / 6);
    const b = idx % 6;
    const lut = [0, 95, 135, 175, 215, 255];
    return `rgb(${lut[r]},${lut[g]},${lut[b]})`;
  }

  function renderAnsiToHtml(rawText) {
    // Handle carriage return overwrites per line
    const lines = String(rawText || '').replace(/\r\n/g, '\n').split('\n');
    const cleaned = lines.map((ln) => {
      if (!ln.includes('\r')) return ln;
      const parts = ln.split('\r');
      return parts[parts.length - 1];
    }).join('\n');

    let st = { fg: null, bg: null, bold: false, dim: false, italic: false, underline: false, strike: false, inverse: false };
    let out = '';
    const re = /\x1b\[([0-9;?]*)([A-Za-z])|\x1b\][^\x07]*\x07/g;
    let last = 0;
    let m;

    const emitSpan = (txt) => {
      if (!txt) return;
      const styles = [];
      let fg = st.fg;
      let bg = st.bg;
      if (st.inverse) {
        const tmp = fg;
        fg = bg || '#0a0f1c';
        bg = tmp || '#e2e8f0';
      }
      if (fg) styles.push(`color:${fg}`);
      if (bg) styles.push(`background-color:${bg}`);
      if (st.bold) styles.push('font-weight:700');
      if (st.dim) styles.push('opacity:0.65');
      if (st.italic) styles.push('font-style:italic');
      if (st.underline && st.strike) styles.push('text-decoration:underline line-through');
      else if (st.underline) styles.push('text-decoration:underline');
      else if (st.strike) styles.push('text-decoration:line-through');

      const escaped = escHtml(txt);
      if (styles.length) out += `<span style="${styles.join(';')}">${escaped}</span>`;
      else out += escaped;
    };

    while ((m = re.exec(cleaned)) !== null) {
      if (m.index > last) emitSpan(cleaned.slice(last, m.index));
      last = re.lastIndex;
      if (m[2] !== 'm') continue;
      const codes = (m[1] === '' ? '0' : m[1]).split(';').map((x) => parseInt(x, 10) || 0);
      for (let i = 0; i < codes.length; i++) {
        const c = codes[i];
        if (c === 0) st = { fg: null, bg: null, bold: false, dim: false, italic: false, underline: false, strike: false, inverse: false };
        else if (c === 1) st.bold = true;
        else if (c === 2) st.dim = true;
        else if (c === 3) st.italic = true;
        else if (c === 4) st.underline = true;
        else if (c === 7) st.inverse = true;
        else if (c === 9) st.strike = true;
        else if (c === 22) { st.bold = false; st.dim = false; }
        else if (c === 23) st.italic = false;
        else if (c === 24) st.underline = false;
        else if (c === 27) st.inverse = false;
        else if (c === 29) st.strike = false;
        else if (c >= 30 && c <= 37) st.fg = ANSI_16[c - 30];
        else if (c === 39) st.fg = null;
        else if (c >= 40 && c <= 47) st.bg = ANSI_16[c - 40];
        else if (c === 49) st.bg = null;
        else if (c >= 90 && c <= 97) st.fg = ANSI_16[c - 90 + 8];
        else if (c >= 100 && c <= 107) st.bg = ANSI_16[c - 100 + 8];
        else if (c === 38 || c === 48) {
          const isFg = c === 38;
          const mode = codes[i + 1];
          if (mode === 5 && i + 2 < codes.length) {
            const col = xterm256ToRgb(codes[i + 2]);
            if (isFg) st.fg = col; else st.bg = col;
            i += 2;
          } else if (mode === 2 && i + 4 < codes.length) {
            const r = Math.max(0, Math.min(255, codes[i + 2]));
            const g = Math.max(0, Math.min(255, codes[i + 3]));
            const b = Math.max(0, Math.min(255, codes[i + 4]));
            const col = `rgb(${r},${g},${b})`;
            if (isFg) st.fg = col; else st.bg = col;
            i += 4;
          }
        }
      }
    }
    if (last < cleaned.length) emitSpan(cleaned.slice(last));
    return out;
  }

  // ==================== 2. Lazy WebAssembly Shell Loader (BusyBox / Bash / Zsh) ====================
  const SHELL_BUNDLES = {
    busybox: { js: './runtime/shells/busybox.js', wasm: './runtime/shells/busybox.wasm.gz', factory: 'createBusyBoxModule', label: 'BusyBox 1.37' },
    bash:    { js: './runtime/shells/bash.js',    wasm: './runtime/shells/bash.wasm.gz',    factory: 'createBashModule',    label: 'Bash 5.3' },
    zsh:     { js: './runtime/shells/zsh.js',     wasm: './runtime/shells/zsh.wasm.gz',     factory: 'createZshModule',     label: 'Zsh 5.9' },
  };

  const BUSYBOX_APPLETS = new Set([
    'ascii', 'awk', 'base32', 'base64', 'basename', 'bc', 'bunzip2', 'bzip2', 'cal', 'cat',
    'chmod', 'cksum', 'cmp', 'comm', 'cp', 'crc32', 'cut', 'date', 'df', 'diff', 'diff3',
    'dirname', 'dos2unix', 'du', 'echo', 'egrep', 'expand', 'expr', 'false', 'fgrep', 'find',
    'fold', 'getfattr', 'grep', 'gunzip', 'gzip', 'head', 'hexdump', 'id', 'ln', 'ls', 'md5sum',
    'mkdir', 'mv', 'nanozip', 'nl', 'od', 'paste', 'patch', 'printenv', 'printf', 'readlink',
    'realpath', 'rev', 'rm', 'rmdir', 'sed', 'seq', 'sh', 'sha1sum', 'sha256sum', 'sha512sum',
    'shuf', 'sleep', 'sort', 'split', 'stat', 'strings', 'tac', 'tail', 'tar', 'tee', 'test',
    '[', 'touch', 'tr', 'tree', 'true', 'tsort', 'uname', 'unexpand', 'uniq', 'unix2dos',
    'unzip', 'wc', 'which', 'whoami', 'xargs', 'xxd', 'yes', 'zcat', 'busybox',
  ]);

  const loadedEngines = {};
  const loadingPromises = {};
  const engineListeners = new Set();

  function notifyEngineStatus() {
    for (const fn of engineListeners) {
      try { fn(); } catch (_) {}
    }
  }

  function loadScriptOnce(src) {
    return new Promise((resolve, reject) => {
      const existing = document.querySelector(`script[data-wasm-shell="${src}"]`);
      if (existing) {
        if (existing.dataset.loaded === '1') return resolve();
        if (existing.dataset.failed === '1') {
          existing.remove();
        } else {
          const timer = setTimeout(() => reject(new Error('Timeout loading ' + src)), 25000);
          existing.addEventListener('load', () => { clearTimeout(timer); resolve(); }, { once: true });
          existing.addEventListener('error', () => { clearTimeout(timer); existing.remove(); reject(new Error('Failed to load ' + src)); }, { once: true });
          return;
        }
      }
      const s = document.createElement('script');
      s.src = src;
      s.dataset.wasmShell = src;
      const timer = setTimeout(() => { s.dataset.failed = '1'; s.remove(); reject(new Error('Timeout loading ' + src)); }, 25000);
      s.onload = () => { clearTimeout(timer); s.dataset.loaded = '1'; resolve(); };
      s.onerror = () => { clearTimeout(timer); s.dataset.failed = '1'; s.remove(); reject(new Error('Failed to load ' + src)); };
      document.head.appendChild(s);
    });
  }

  async function fetchAndDecompressWasm(url) {
    const commitTag = (window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || '';
    const versionedUrl = commitTag ? `${url}${url.includes('?') ? '&' : '?'}v=${encodeURIComponent(commitTag)}` : url;
    const cacheKey = new URL(versionedUrl, location.href).href;
    const cacheName = 'wasmany-wasm-v1-' + (commitTag || 'dev');
    let cache = null;
    if (typeof caches !== 'undefined' && caches && typeof caches.open === 'function') {
      try { cache = await caches.open(cacheName); } catch (_) {}
    }

    const decodeMaybeGzip = async (raw) => {
      if (raw.length >= 2 && raw[0] === 0x1f && raw[1] === 0x8b) {
        if (typeof DecompressionStream !== 'function') {
          throw new Error('Browser lacks DecompressionStream("gzip")');
        }
        const ds = new DecompressionStream('gzip');
        const stream = new Blob([raw]).stream().pipeThrough(ds);
        return new Uint8Array(await new Response(stream).arrayBuffer());
      }
      return raw;
    };

    if (cache) {
      try {
        const hit = await cache.match(cacheKey);
        if (hit && hit.ok) {
          return await decodeMaybeGzip(new Uint8Array(await hit.arrayBuffer()));
        }
      } catch (_) {}
    }

    let lastErr = null;
    for (let attempt = 0; attempt < 2; attempt++) {
      const ac = typeof AbortController === 'function' ? new AbortController() : null;
      const tid = ac ? setTimeout(() => ac.abort(), 30000) : null;
      try {
        const resp = await fetch(versionedUrl, { cache: attempt === 0 ? 'default' : 'reload', signal: ac ? ac.signal : undefined });
        if (tid) clearTimeout(tid);
        if (!resp.ok) throw new Error(`HTTP ${resp.status} fetching ${versionedUrl}`);
        const raw = new Uint8Array(await resp.arrayBuffer());
        if (cache && raw.byteLength > 0) {
          cache.put(cacheKey, new Response(raw, { status: 200, headers: { 'Content-Type': 'application/gzip' } })).catch(() => {});
        }
        return await decodeMaybeGzip(raw);
      } catch (e) {
        if (tid) clearTimeout(tid);
        lastErr = e;
      }
    }
    throw lastErr || new Error('Failed to fetch ' + url);
  }

  async function ensureWasmEngine(name) {
    if (loadedEngines[name]) return loadedEngines[name];
    if (loadingPromises[name]) return loadingPromises[name];
    const spec = SHELL_BUNDLES[name];
    if (!spec) throw new Error('Unknown Wasm shell: ' + name);
    loadingPromises[name] = (async () => {
      notifyEngineStatus();
      await loadScriptOnce(spec.js);
      const factory = window[spec.factory];
      if (typeof factory !== 'function') {
        throw new Error(`Factory ${spec.factory} not found after loading ${spec.js}`);
      }
      const wasmBytes = await fetchAndDecompressWasm(spec.wasm);
      const module = await WebAssembly.compile(wasmBytes);
      const eng = { name, label: spec.label, factory, module };
      loadedEngines[name] = eng;
      delete loadingPromises[name];
      notifyEngineStatus();
      return eng;
    })().catch((err) => {
      delete loadingPromises[name];
      notifyEngineStatus();
      throw err;
    });
    return loadingPromises[name];
  }

  // ==================== 3. Unified VFS <-> Emscripten MEMFS Sync ====================
  function ensureEmDir(FS, p) {
    const parts = p.split('/').filter(Boolean);
    let cur = '';
    for (const part of parts) {
      cur += '/' + part;
      try { FS.mkdir(cur); } catch (_) {}
    }
  }

  async function snapshotOSTreeIntoEmFS(FS, extraNetPaths) {
    const preFiles = new Map(); // path -> { len, sig }
    const preDirs = new Set([
      '/', '/bin', '/usr', '/usr/bin', '/Home', '/Home/.agents', '/Home/.agents/skills', '/Home/.agents/sessions',
      '/Shared', '/Shared/Downloads', '/Shared/Files', '/Shared/Documents', '/Shared/Pictures',
      '/Applications', '/mnt', '/etc', '/tmp', '/home',
    ]);

    for (const d of preDirs) ensureEmDir(FS, d);
    try { FS.symlink('/Home', '/home/wasmany'); } catch (_) {}

    // Populate real Unix /bin & /usr/bin binaries + ALL BusyBox applet symlinks
    const enc = new TextEncoder();
    const writeBin = (p, content) => {
      try {
        const b = enc.encode(content);
        FS.writeFile(p, b);
        FS.chmod(p, 0o755);
        preFiles.set(p, { len: b.length, sig: quickSig(b), sys: true });
      } catch (_) {}
    };
    writeBin('/bin/busybox', '#!/bin/busybox\n# WasmAny BusyBox 1.37.0 WebAssembly multi-call binary\n');
    writeBin('/bin/bash', '#!/bin/bash\n# WasmAny GNU Bash 5.3.0 WebAssembly binary\n');
    writeBin('/bin/zsh', '#!/bin/zsh\n# WasmAny Zsh 5.9 WebAssembly binary\n');
    for (const applet of BUSYBOX_APPLETS) {
      if (applet === 'busybox') continue;
      try { FS.symlink('/bin/busybox', '/bin/' + applet); } catch (_) {}
      try { FS.symlink('/bin/busybox', '/usr/bin/' + applet); } catch (_) {}
    }
    try { FS.symlink('/bin/busybox', '/bin/ash'); } catch (_) {}
    try { FS.symlink('/bin/busybox', '/usr/bin/busybox'); } catch (_) {}
    try { FS.symlink('/bin/bash', '/usr/bin/bash'); } catch (_) {}
    try { FS.symlink('/bin/zsh', '/usr/bin/zsh'); } catch (_) {}

    // Populate synthetic Unix /etc files
    const writeSys = (p, text) => {
      try {
        const b = enc.encode(text);
        FS.writeFile(p, b);
        preFiles.set(p, { len: b.length, sig: quickSig(b), sys: true });
      } catch (_) {}
    };
    writeSys('/etc/os-release', 'NAME="WasmAny OS"\nVERSION="1.0"\nID=wasmany\nPRETTY_NAME="WasmAny Browser OS (WebAssembly)"\n');
    writeSys('/etc/hostname', 'wasmany-os\n');
    writeSys('/etc/shells', '/bin/sh\n/bin/ash\n/bin/bash\n/bin/zsh\n');
    writeSys('/etc/passwd', 'wasmany:x:1000:1000:WasmAny User:/Home:/bin/bash\nroot:x:0:0:root:/root:/bin/sh\n');

    const fsApi = window.__wasmanyFS;
    if (fsApi && typeof fsApi.osListDir === 'function') {
      await fsApi.ensureFSReady();
      const walk = async (dir, depth) => {
        if (depth > 8) return;
        let list = [];
        try { list = await fsApi.osListDir(dir); } catch (_) { return; }
        for (const ent of list) {
          if (ent.isDir) {
            ensureEmDir(FS, ent.path);
            preDirs.add(ent.path);
            await walk(ent.path, depth + 1);
          } else {
            // Skip huge installed .apk/.ipa binary blobs > 25MB unless specifically in /Shared
            if (ent.path.startsWith('/Applications/') && ent.size > 4 * 1024 * 1024) {
              const stub = enc.encode(`[WasmAny Installed Package: ${ent.name} (${ent.size} bytes)]\n`);
              try {
                FS.writeFile(ent.path, stub);
                preFiles.set(ent.path, { len: stub.length, sig: quickSig(stub), skipWriteback: true });
              } catch (_) {}
              continue;
            }
            try {
              const bytes = await fsApi.osReadFile(ent.path);
              if (bytes) {
                FS.writeFile(ent.path, bytes);
                preFiles.set(ent.path, { len: bytes.length, sig: quickSig(bytes) });
              }
            } catch (_) {}
          }
        }
      };
      await walk('/Home', 0);
      await walk('/Shared', 0);
      await walk('/Applications', 0);
      await walk('/tmp', 0);

      // Mount /mnt/<name> directory entries for any active SMB/NFS mounts
      const netMounts = typeof fsApi.listNetMounts === 'function' ? await fsApi.listNetMounts() : [];
      const netMap = new Map();
      for (const m of netMounts) {
        const mRoot = '/mnt/' + m.name;
        ensureEmDir(FS, mRoot);
        preDirs.add(mRoot);
        netMap.set(m.name, m);
      }
      // If command explicitly touches /mnt/<name>/..., pre-hydrate that directory & target files
      for (const np of (extraNetPaths || [])) {
        const match = /^\/mnt\/([^/]+)(\/.*)?$/.exec(np);
        if (!match) continue;
        const m = netMap.get(match[1]);
        if (!m) continue;
        const rel = match[2] || '/';
        try {
          const entries = await fsApi.listNetDir(m.id, rel);
          ensureEmDir(FS, '/mnt/' + m.name + (rel === '/' ? '' : rel));
          preDirs.add('/mnt/' + m.name + (rel === '/' ? '' : rel));
          for (const e of entries) {
            const full = '/mnt/' + m.name + e.path;
            if (e.isDir) {
              ensureEmDir(FS, full);
              preDirs.add(full);
            } else if (e.size <= 2 * 1024 * 1024) {
              try {
                const bytes = await fsApi.readNetFile(m.id, e.path);
                FS.writeFile(full, bytes);
                preFiles.set(full, { len: bytes.length, sig: quickSig(bytes), netMountId: m.id, netRel: e.path });
              } catch (_) {}
            }
          }
        } catch (_) {
          // Might be a file path instead of dir
          try {
            const bytes = await fsApi.readNetFile(m.id, rel);
            const parent = rel.slice(0, rel.lastIndexOf('/')) || '/';
            ensureEmDir(FS, '/mnt/' + m.name + (parent === '/' ? '' : parent));
            const full = '/mnt/' + m.name + rel;
            FS.writeFile(full, bytes);
            preFiles.set(full, { len: bytes.length, sig: quickSig(bytes), netMountId: m.id, netRel: rel });
          } catch (_) {}
        }
      }
      return { preFiles, preDirs, netMap };
    }
    return { preFiles, preDirs, netMap: new Map() };
  }

  function quickSig(u8) {
    let h = 2166136261 >>> 0;
    const step = u8.length > 4096 ? Math.floor(u8.length / 1024) : 1;
    for (let i = 0; i < u8.length; i += step) {
      h ^= u8[i];
      h = Math.imul(h, 16777619) >>> 0;
    }
    return h;
  }

  async function syncEmFSChangesBackToOS(FS, snap) {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return;
    const postFiles = new Map();
    const postDirs = new Set();

    const walkEm = (dir) => {
      let names = [];
      try { names = FS.readdir(dir); } catch (_) { return; }
      for (const name of names) {
        if (name === '.' || name === '..') continue;
        const full = dir === '/' ? '/' + name : dir + '/' + name;
        let st;
        try { st = FS.stat(full); } catch (_) { continue; }
        if (FS.isDir(st.mode)) {
          postDirs.add(full);
          walkEm(full);
        } else if (FS.isFile(st.mode)) {
          try {
            const data = FS.readFile(full);
            postFiles.set(full, data);
          } catch (_) {}
        }
      }
    };
    walkEm('/Home');
    walkEm('/Shared');
    walkEm('/Applications');
    walkEm('/tmp');
    if (snap.netMap && snap.netMap.size > 0) walkEm('/mnt');

    const isPersistRoot = (p) => (
      p.startsWith('/Home/') || p.startsWith('/Shared/') || p.startsWith('/Applications/') || p.startsWith('/tmp/')
    );
    let changed = false;

    // 1. New directories
    for (const d of postDirs) {
      if (snap.preDirs.has(d)) continue;
      if (isPersistRoot(d)) {
        await fsApi.osMkdir(d);
        changed = true;
      } else if (d.startsWith('/mnt/')) {
        const mm = /^\/mnt\/([^/]+)(\/.+)$/.exec(d);
        if (mm && snap.netMap.has(mm[1])) {
          await fsApi.mkdirNet(snap.netMap.get(mm[1]).id, mm[2]);
          changed = true;
        }
      }
    }

    // 2. Created or modified files
    for (const [p, data] of postFiles.entries()) {
      const prev = snap.preFiles.get(p);
      if (prev && prev.skipWriteback) continue;
      const sig = quickSig(data);
      if (prev && prev.len === data.length && prev.sig === sig) continue;
      if (isPersistRoot(p)) {
        await fsApi.osWriteFile(p, data);
        changed = true;
      } else if (p.startsWith('/mnt/')) {
        const mm = /^\/mnt\/([^/]+)(\/.+)$/.exec(p);
        if (mm && snap.netMap.has(mm[1])) {
          await fsApi.writeNetFile(snap.netMap.get(mm[1]).id, mm[2], data);
          changed = true;
        }
      }
    }

    // 3. Deleted files / directories
    for (const [p, prev] of snap.preFiles.entries()) {
      if (prev.sys || prev.skipWriteback) continue;
      if (!postFiles.has(p)) {
        if (isPersistRoot(p)) {
          await fsApi.osDelete(p);
          changed = true;
        } else if (prev.netMountId && prev.netRel) {
          await fsApi.deleteNet(prev.netMountId, prev.netRel);
          changed = true;
        }
      }
    }
    const protectedDirs = new Set([
      '/Home', '/Home/.agents', '/Home/.agents/skills', '/Home/.agents/sessions',
      '/Shared', '/Shared/Downloads', '/Shared/Files', '/Shared/Documents', '/Shared/Pictures',
      '/Applications', '/tmp', '/mnt',
    ]);
    for (const d of snap.preDirs) {
      if (protectedDirs.has(d)) continue;
      if (!postDirs.has(d) && isPersistRoot(d)) {
        await fsApi.osDelete(d);
        changed = true;
      }
    }

    if (changed && typeof fsApi.notifyAppsChanged === 'function') {
      fsApi.notifyAppsChanged();
    }
  }

  async function runWasmBinary(engineName, programName, args, opts) {
    const eng = await ensureWasmEngine(engineName);
    const stdinBytes = opts.stdin ? new TextEncoder().encode(opts.stdin) : new Uint8Array(0);
    let stdinPos = 0;
    const outBytes = [];
    const errBytes = [];

    let instErr = null;
    const mod = await new Promise((resolve, reject) => {
      eng.factory({
        thisProgram: programName,
        noInitialRun: true,
        preRun: [(m) => {
          if (m && m.ENV && opts.env) {
            for (const [k, v] of Object.entries(opts.env)) {
              m.ENV[k] = String(v);
            }
          }
        }],
        instantiateWasm(imports, successCb) {
          WebAssembly.instantiate(eng.module, imports)
            .then((inst) => successCb(inst, eng.module))
            .catch((err) => { instErr = err; reject(err); });
          return {};
        },
        stdin: () => (stdinPos < stdinBytes.length ? stdinBytes[stdinPos++] : null),
        stdout: (ch) => { if (ch !== null && ch !== undefined) outBytes.push(ch & 0xff); },
        stderr: (ch) => { if (ch !== null && ch !== undefined) errBytes.push(ch & 0xff); },
      }).then(resolve, reject);
    });
    if (instErr) throw instErr;

    const snap = await snapshotOSTreeIntoEmFS(mod.FS, opts.extraNetPaths || []);
    if (mod.ENV && opts.env) {
      for (const [k, v] of Object.entries(opts.env)) {
        mod.ENV[k] = String(v);
      }
    }
    const cwd = opts.cwd || '/Shared';
    ensureEmDir(mod.FS, cwd);
    try { mod.FS.chdir(cwd); } catch (_) {}

    let exitCode = 0;
    try {
      const ret = mod.callMain(args || []);
      exitCode = typeof ret === 'number' ? ret : 0;
    } catch (e) {
      if (e && typeof e.status === 'number') exitCode = e.status;
      else if (e && e.name === 'ExitStatus') exitCode = e.status || 0;
      else {
        const msg = String((e && e.message) || e);
        for (const b of new TextEncoder().encode(msg + '\n')) errBytes.push(b);
        exitCode = 1;
      }
    }

    await syncEmFSChangesBackToOS(mod.FS, snap);

    const dec = new TextDecoder('utf-8');
    return {
      code: exitCode,
      stdout: dec.decode(new Uint8Array(outBytes)),
      stderr: dec.decode(new Uint8Array(errBytes)),
    };
  }

  // ==================== 4. Shell Command Line Parser & Orchestrator ====================
  function splitChains(line) {
    // Splits on ;, &&, || outside quotes
    const items = [];
    let cur = '';
    let q = null;
    let esc = false;
    let nextOp = ';';
    for (let i = 0; i < line.length; i++) {
      const ch = line[i];
      if (esc) { cur += ch; esc = false; continue; }
      if (ch === '\\' && q !== "'") { cur += ch; esc = true; continue; }
      if (q) { if (ch === q) q = null; cur += ch; continue; }
      if (ch === '"' || ch === "'") { q = ch; cur += ch; continue; }
      if (ch === '&' && line[i + 1] === '&') {
        items.push({ op: nextOp, cmd: cur.trim() }); cur = ''; nextOp = '&&'; i++; continue;
      }
      if (ch === '|' && line[i + 1] === '|') {
        items.push({ op: nextOp, cmd: cur.trim() }); cur = ''; nextOp = '||'; i++; continue;
      }
      if (ch === ';') {
        items.push({ op: nextOp, cmd: cur.trim() }); cur = ''; nextOp = ';'; continue;
      }
      cur += ch;
    }
    if (cur.trim()) items.push({ op: nextOp, cmd: cur.trim() });
    return items;
  }

  function splitPipes(segment) {
    const parts = [];
    let cur = '';
    let q = null;
    let esc = false;
    for (let i = 0; i < segment.length; i++) {
      const ch = segment[i];
      if (esc) { cur += ch; esc = false; continue; }
      if (ch === '\\' && q !== "'") { cur += ch; esc = true; continue; }
      if (q) { if (ch === q) q = null; cur += ch; continue; }
      if (ch === '"' || ch === "'") { q = ch; cur += ch; continue; }
      if (ch === '|' && segment[i + 1] !== '|') {
        parts.push(cur.trim()); cur = ''; continue;
      }
      cur += ch;
    }
    if (cur.trim()) parts.push(cur.trim());
    return parts;
  }

  function tokenizeSimple(str, env) {
    const tokens = [];
    let cur = '';
    let inTok = false;
    let q = null;
    const expandVars = (s) => s.replace(/\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*|\?)/g, (_, b, p) => {
      const k = b || p;
      return env[k] !== undefined ? String(env[k]) : '';
    });
    // Build each token from quoted/unquoted segments so single-quoted text NEVER undergoes $VAR expansion
    let seg = '';
    let segQuote = null;
    const flushSeg = () => {
      if (!seg) return;
      cur += (segQuote === "'") ? seg : expandVars(seg);
      seg = '';
    };
    const flushTok = () => {
      flushSeg();
      if (inTok) {
        let tok = cur;
        if (!wasQuoted && (tok === '~' || tok.startsWith('~/'))) {
          const home = (env && env.HOME) || '/Home';
          tok = tok === '~' ? home : home + tok.slice(1);
        }
        tokens.push(tok);
        cur = '';
        inTok = false;
        wasQuoted = false;
      }
    };
    let wasQuoted = false;
    for (let i = 0; i < str.length; i++) {
      const ch = str[i];
      if (q === "'") {
        if (ch === "'") { flushSeg(); q = null; segQuote = null; }
        else { seg += ch; inTok = true; }
        continue;
      }
      if (q === '"') {
        if (ch === '\\' && i + 1 < str.length) {
          const nxt = str[i + 1];
          if (nxt === '"' || nxt === '\\' || nxt === '$' || nxt === '`') {
            seg += nxt; i++; inTok = true; continue;
          }
          // Keep \n, \t, \033, etc. intact for printf/awk/sed!
          seg += ch; inTok = true; continue;
        }
        if (ch === '"') { flushSeg(); q = null; segQuote = null; }
        else { seg += ch; inTok = true; }
        continue;
      }
      if (ch === '\\' && i + 1 < str.length) {
        seg += str[++i]; inTok = true; continue;
      }
      if (ch === "'" || ch === '"') {
        flushSeg();
        q = ch; segQuote = ch; inTok = true; wasQuoted = true; continue;
      }
      if (/\s/.test(ch)) {
        flushTok(); continue;
      }
      if (ch === '>' || ch === '<') {
        flushTok();
        if (ch === '>' && str[i + 1] === '>') { tokens.push('>>'); i++; }
        else tokens.push(ch);
        continue;
      }
      seg += ch;
      inTok = true;
    }
    flushTok();
    return tokens;
  }

  function looksLikeShellScript(raw) {
    const s = raw.trim();
    if (/^(for|while|until|if|case|select|function|declare|typeset|local)\b/.test(s)) return true;
    if (/^[A-Za-z_][A-Za-z0-9_]*\s*\(\)\s*\{/.test(s)) return true;
    // Strip single-quoted sections before checking for shell expansions so awk '{...}' / bash -c '...' stay intact
    const unsq = s.replace(/'[^']*'/g, '');
    if (/\$\(\(|\[\[|\$\{[^}]*[:/#%!]|\{[^}\s]+,[^}\s]+\}|\{\d+\.\.\d+\}/.test(unsq)) return true;
    return false;
  }

  function extractNetPaths(args, cwd) {
    const out = [];
    if (cwd && cwd.startsWith('/mnt/')) out.push(cwd);
    for (const a of (args || [])) {
      if (typeof a !== 'string' || a.startsWith('-')) continue;
      const np = normPath(a, cwd);
      if (np.startsWith('/mnt/')) out.push(np);
    }
    return out;
  }

  function buildTruecolorShowcase() {
    const lines = [];
    lines.push('\x1b[1;38;2;56;189;248m━━ WasmAny OS 24-bit Truecolor & ANSI SGR Test ━━\x1b[0m');
    let bar = '  RGB Gradient: ';
    for (let i = 0; i < 48; i++) {
      const t = i / 47;
      const r = Math.round(Math.sin(t * Math.PI * 2 + 0) * 127 + 128);
      const g = Math.round(Math.sin(t * Math.PI * 2 + 2.094) * 127 + 128);
      const b = Math.round(Math.sin(t * Math.PI * 2 + 4.188) * 127 + 128);
      bar += `\x1b[48;2;${r};${g};${b}m \x1b[0m`;
    }
    lines.push(bar);
    lines.push('  Styles: \x1b[1mBold\x1b[0m · \x1b[2mDim\x1b[0m · \x1b[3mItalic\x1b[0m · \x1b[4mUnderline\x1b[0m · \x1b[9mStrike\x1b[0m · \x1b[7mInverse\x1b[0m');
    let c256 = '  256-Color:    ';
    for (let i = 16; i < 52; i++) c256 += `\x1b[48;5;${i}m \x1b[0m`;
    lines.push(c256);
    lines.push('  Truecolor FG: \x1b[38;2;244;114;182m#f472b6\x1b[0m \x1b[38;2;52;211;153m#34d399\x1b[0m \x1b[38;2;251;191;36m#fbbf24\x1b[0m \x1b[38;2;129;140;248m#818cf8\x1b[0m');
    return lines.join('\n') + '\n';
  }

  function buildHelpText() {
    return [
      '\x1b[1;38;2;56;189;248mWasmAny OS Unix Terminal (WebAssembly)\x1b[0m',
      '',
      '  \x1b[1mReal Compiled Wasm Shells & Coreutils:\x1b[0m',
      '    \x1b[38;2;74;222;128mbusybox\x1b[0m [--list | <applet>]   BusyBox 1.37.0 Wasm (93 C applets: ls, awk, sed, grep, find, tar, gzip, sha256sum, xxd, bc, diff...)',
      '    \x1b[38;2;96;165;250mbash\x1b[0m [-c <script> | --version] GNU Bash 5.3.0 Wasm (arrays, loops, functions, arithmetic, parameter expansion)',
      '    \x1b[38;2;244;114;182mzsh\x1b[0m  [-c <script> | --version] Zsh 5.9 Wasm (floating math, Zsh parameter flags, associative arrays)',
      '',
      '  \x1b[1mOS & Network Builtins:\x1b[0m',
      '    cd <dir>, pwd, export K=V, env, alias, history, clear, colorcheck, neofetch',
      '    mount            List OS shared mounts + SMB/NFS /mnt/* shares',
      '    ps / kill <id>   List or stop running Android/iOS app instances',
      '    curl <url>       Fetch HTTP/HTTPS (routes via wasmany-server & Tailscale if connected)',
      '    ping [-c N] <h>  Ping host via wasmany-server (ICMP / TCP RTT & Tailscale routing)',
      '    open <file>      Open file in OS Viewer / Markdown / Media previewer',
      '    edit <file>      Open file in OS text editor',
      '    tailscale        Open Tailscale / DERP manager window',
      '',
    ].join('\n');
  }

  async function executeSingleCommand(tab, rawCmd, stdinText, isPipedOut) {
    const trimmed = rawCmd.trim();
    if (!trimmed) return { code: 0, stdout: '', stderr: '' };

    // Handle active-shell script blocks directly via real Wasm Bash / Zsh / BusyBox sh
    if (looksLikeShellScript(trimmed)) {
      const sh = tab.shell === 'zsh' ? 'zsh' : (tab.shell === 'busybox' ? 'busybox' : 'bash');
      const prog = sh === 'busybox' ? 'sh' : sh;
      return await runWasmBinary(sh, prog, ['-c', trimmed], {
        cwd: tab.cwd,
        env: tab.env,
        stdin: stdinText,
        extraNetPaths: extractNetPaths(trimmed.split(/\s+/), tab.cwd),
      });
    }

    // Parse simple redirections (> >> <)
    const rawTokens = tokenizeSimple(trimmed, tab.env);
    if (!rawTokens.length) return { code: 0, stdout: '', stderr: '' };

    // Alias expansion
    if (tab.aliases[rawTokens[0]]) {
      const expanded = tokenizeSimple(tab.aliases[rawTokens[0]], tab.env);
      rawTokens.splice(0, 1, ...expanded);
    }

    const argv = [];
    let redirOut = null;
    let redirAppend = false;
    let redirIn = null;
    for (let i = 0; i < rawTokens.length; i++) {
      if (rawTokens[i] === '>' && i + 1 < rawTokens.length) {
        redirOut = normPath(rawTokens[++i], tab.cwd);
        redirAppend = false;
      } else if (rawTokens[i] === '>>' && i + 1 < rawTokens.length) {
        redirOut = normPath(rawTokens[++i], tab.cwd);
        redirAppend = true;
      } else if (rawTokens[i] === '<' && i + 1 < rawTokens.length) {
        redirIn = normPath(rawTokens[++i], tab.cwd);
      } else {
        argv.push(rawTokens[i]);
      }
    }

    if (redirIn && window.__wasmanyFS) {
      try {
        const b = await readAnyPathBytes(redirIn);
        if (b) stdinText = new TextDecoder('utf-8').decode(b);
      } catch (e) {
        return { code: 1, stdout: '', stderr: `${redirIn}: ${e.message || e}\n` };
      }
    }

    const cmd = argv[0];
    const args = argv.slice(1);
    let res;

    // 1. OS & Session Builtins
    if (cmd === 'clear') {
      tab.clearRequested = true;
      res = { code: 0, stdout: '', stderr: '' };
    } else if (cmd === 'help') {
      res = { code: 0, stdout: buildHelpText(), stderr: '' };
    } else if (cmd === 'colorcheck') {
      res = { code: 0, stdout: buildTruecolorShowcase(), stderr: '' };
    } else if (cmd === 'pwd') {
      res = { code: 0, stdout: tab.cwd + '\n', stderr: '' };
    } else if (cmd === 'echo') {
      let noNewline = false;
      let interpEsc = false;
      let idx = 0;
      while (idx < args.length && /^-[neE]+$/.test(args[idx])) {
        if (args[idx].includes('n')) noNewline = true;
        if (args[idx].includes('e')) interpEsc = true;
        if (args[idx].includes('E')) interpEsc = false;
        idx++;
      }
      let txt = args.slice(idx).join(' ');
      if (interpEsc) {
        txt = txt.replace(/\\n/g, '\n').replace(/\\t/g, '\t').replace(/\\r/g, '\r').replace(/\\033|\\e|\\x1b/g, '\x1b').replace(/\\\\/g, '\\');
      }
      res = { code: 0, stdout: txt + (noNewline ? '' : '\n'), stderr: '' };
    } else if (cmd === 'cd') {
      const target = normPath(args[0] || (tab.env && tab.env.HOME) || '/Home', tab.cwd);
      const ok = await checkDirExists(target);
      if (!ok) {
        res = { code: 1, stdout: '', stderr: `cd: ${target}: No such directory\n` };
      } else {
        tab.cwd = target;
        tab.env.PWD = target;
        res = { code: 0, stdout: '', stderr: '' };
      }
    } else if (cmd === 'mkdir' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      let parents = false;
      let verbose = false;
      const targets = [];
      for (const a of args) {
        if (a.startsWith('-') && a.length > 1) {
          if (a.includes('p')) parents = true;
          if (a.includes('v')) verbose = true;
        } else {
          targets.push(a);
        }
      }
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'mkdir: missing operand\n' };
      } else {
        let out = '';
        let err = '';
        let code = 0;
        for (const t of targets) {
          const full = normPath(t, tab.cwd);
          if (full.startsWith('/mnt/')) {
            const mm = /^\/mnt\/([^/]+)(\/.+)$/.exec(full);
            const mounts = fsApi.listNetMounts ? await fsApi.listNetMounts() : [];
            const found = mm && mounts.find((x) => x.name === mm[1]);
            if (!found) { err += `mkdir: cannot create directory '${t}': No such mount\n`; code = 1; continue; }
            try { await fsApi.mkdirNet(found.id, mm[2]); if (verbose) out += `mkdir: created directory '${t}'\n`; }
            catch (e) { err += `mkdir: ${t}: ${(e && e.message) || e}\n`; code = 1; }
            continue;
          }
          const st = await fsApi.osStat(full);
          if (st) {
            if (!parents || !st.isDir) {
              err += `mkdir: cannot create directory '${t}': File exists\n`;
              code = 1;
            }
            continue;
          }
          if (!parents) {
            const par = full.slice(0, full.lastIndexOf('/')) || '/';
            const parOk = await checkDirExists(par);
            if (!parOk) {
              err += `mkdir: cannot create directory '${t}': No such file or directory\n`;
              code = 1;
              continue;
            }
          }
          await fsApi.osMkdir(full);
          if (verbose) out += `mkdir: created directory '${t}'\n`;
        }
        res = { code, stdout: out, stderr: err };
      }
    } else if (cmd === 'rmdir' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const parents = args.some((a) => a === '-p' || a === '--parents');
      const targets = args.filter((a) => !a.startsWith('-'));
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'rmdir: missing operand\n' };
      } else {
        let err = '';
        let code = 0;
        for (const t of targets) {
          let cur = normPath(t, tab.cwd);
          try {
            await fsApi.osRmdir(cur);
            if (parents) {
              while (true) {
                cur = cur.slice(0, cur.lastIndexOf('/')) || '/';
                if (cur === '/' || cur === '/Home' || cur === '/Shared' || cur === '/Applications' || cur === '/tmp') break;
                try { await fsApi.osRmdir(cur); } catch (_) { break; }
              }
            }
          } catch (e) {
            err += ((e && e.message) || String(e)) + '\n';
            code = 1;
          }
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'touch' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const targets = args.filter((a) => !a.startsWith('-'));
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'touch: missing file operand\n' };
      } else {
        let err = '';
        let code = 0;
        for (const t of targets) {
          const full = normPath(t, tab.cwd);
          try {
            if (full.startsWith('/mnt/')) {
              const prev = await readAnyPathBytes(full);
              if (!prev) await writeAnyPathBytes(full, new Uint8Array(0));
            } else {
              await fsApi.osTouch(full);
            }
          } catch (e) {
            err += `touch: ${t}: ${(e && e.message) || e}\n`;
            code = 1;
          }
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'rm' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      let recursive = false;
      let force = false;
      let removeDir = false;
      const targets = [];
      for (const a of args) {
        if (a.startsWith('-') && a.length > 1) {
          if (a.includes('r') || a.includes('R')) recursive = true;
          if (a.includes('f')) force = true;
          if (a.includes('d')) removeDir = true;
        } else {
          targets.push(a);
        }
      }
      if (!targets.length) {
        res = { code: force ? 0 : 1, stdout: '', stderr: force ? '' : 'rm: missing operand\n' };
      } else {
        let err = '';
        let code = 0;
        for (const t of targets) {
          const full = normPath(t, tab.cwd);
          if (full.startsWith('/mnt/')) {
            const mm = /^\/mnt\/([^/]+)(\/.+)$/.exec(full);
            const mounts = fsApi.listNetMounts ? await fsApi.listNetMounts() : [];
            const found = mm && mounts.find((x) => x.name === mm[1]);
            if (!found) { if (!force) { err += `rm: cannot remove '${t}': No such mount\n`; code = 1; } continue; }
            try { await fsApi.deleteNet(found.id, mm[2]); } catch (e) { if (!force) { err += `rm: ${t}: ${(e && e.message) || e}\n`; code = 1; } }
            continue;
          }
          const st = await fsApi.osStat(full);
          if (!st) {
            if (!force) { err += `rm: cannot remove '${t}': No such file or directory\n`; code = 1; }
            continue;
          }
          if (st.isDir && !recursive) {
            if (removeDir) {
              try { await fsApi.osRmdir(full); } catch (e) { err += ((e && e.message) || e) + '\n'; code = 1; }
            } else {
              err += `rm: cannot remove '${t}': Is a directory\n`;
              code = 1;
            }
            continue;
          }
          await fsApi.osDelete(full);
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'cp' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      let recursive = false;
      const targets = [];
      for (const a of args) {
        if (a.startsWith('-') && a.length > 1) {
          if (a.includes('r') || a.includes('R') || a.includes('a')) recursive = true;
        } else targets.push(a);
      }
      if (targets.length < 2) {
        res = { code: 1, stdout: '', stderr: 'cp: missing destination file operand\n' };
      } else {
        const dst = normPath(targets[targets.length - 1], tab.cwd);
        let err = '';
        let code = 0;
        for (const s of targets.slice(0, -1)) {
          try { await fsApi.osCopy(normPath(s, tab.cwd), dst, recursive); }
          catch (e) { err += ((e && e.message) || String(e)) + '\n'; code = 1; }
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'mv' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const targets = args.filter((a) => !a.startsWith('-'));
      if (targets.length < 2) {
        res = { code: 1, stdout: '', stderr: 'mv: missing destination file operand\n' };
      } else {
        const dst = normPath(targets[targets.length - 1], tab.cwd);
        let err = '';
        let code = 0;
        for (const s of targets.slice(0, -1)) {
          try { await fsApi.osRename(normPath(s, tab.cwd), dst); }
          catch (e) { err += ((e && e.message) || String(e)) + '\n'; code = 1; }
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'ln' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const isSym = args.some((a) => a.startsWith('-') && a.includes('s'));
      const targets = args.filter((a) => !a.startsWith('-'));
      if (targets.length < 2) {
        res = { code: 1, stdout: '', stderr: 'ln: missing file operand\n' };
      } else {
        const src = targets[0];
        const dst = normPath(targets[1], tab.cwd);
        try {
          if (isSym) await fsApi.osSymlink(src, dst);
          else await fsApi.osCopy(normPath(src, tab.cwd), dst, false);
          res = { code: 0, stdout: '', stderr: '' };
        } catch (e) {
          res = { code: 1, stdout: '', stderr: `ln: ${(e && e.message) || e}\n` };
        }
      }
    } else if (cmd === 'readlink' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const canon = args.some((a) => a === '-f' || a === '-e' || a === '-m');
      const target = args.find((a) => !a.startsWith('-'));
      if (!target) {
        res = { code: 1, stdout: '', stderr: 'readlink: missing operand\n' };
      } else {
        const full = normPath(target, tab.cwd);
        if (canon) {
          const rp = await fsApi.osRealpath(full);
          res = { code: 0, stdout: rp + '\n', stderr: '' };
        } else {
          const lk = await fsApi.osReadlink(full);
          res = lk !== null ? { code: 0, stdout: lk + '\n', stderr: '' } : { code: 1, stdout: '', stderr: '' };
        }
      }
    } else if (cmd === 'realpath' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const targets = args.filter((a) => !a.startsWith('-'));
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'realpath: missing operand\n' };
      } else {
        const outs = [];
        for (const t of targets) outs.push(await fsApi.osRealpath(normPath(t, tab.cwd)));
        res = { code: 0, stdout: outs.join('\n') + '\n', stderr: '' };
      }
    } else if (cmd === 'chmod' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      if (args.length < 2) {
        res = { code: 1, stdout: '', stderr: 'chmod: missing operand\n' };
      } else {
        const modeArg = args[0];
        let err = '';
        let code = 0;
        for (const t of args.slice(1)) {
          const full = normPath(t, tab.cwd);
          const st = await fsApi.osStat(full);
          if (!st) { err += `chmod: cannot access '${t}': No such file or directory\n`; code = 1; continue; }
          let nextMode = st.mode;
          if (/^[0-7]{3,4}$/.test(modeArg)) nextMode = parseInt(modeArg, 8);
          else if (modeArg.includes('+x')) nextMode |= 0o111;
          else if (modeArg.includes('-x')) nextMode &= ~0o111;
          else if (modeArg.includes('+w')) nextMode |= 0o222;
          else if (modeArg.includes('-w')) nextMode &= ~0o222;
          await fsApi.osChmod(full, nextMode);
        }
        res = { code, stdout: '', stderr: err };
      }
    } else if (cmd === 'truncate' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      let sz = 0;
      const targets = [];
      for (let i = 0; i < args.length; i++) {
        if (args[i] === '-s' && i + 1 < args.length) sz = Number(args[++i]) || 0;
        else if (args[i].startsWith('-s')) sz = Number(args[i].slice(2)) || 0;
        else if (!args[i].startsWith('-')) targets.push(args[i]);
      }
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'truncate: missing file operand\n' };
      } else {
        for (const t of targets) await fsApi.osTruncate(normPath(t, tab.cwd), sz);
        res = { code: 0, stdout: '', stderr: '' };
      }
    } else if (cmd === 'stat' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      const targets = args.filter((a) => !a.startsWith('-'));
      if (!targets.length) {
        res = { code: 1, stdout: '', stderr: 'stat: missing operand\n' };
      } else {
        const blocks = [];
        let err = '';
        let code = 0;
        for (const t of targets) {
          const full = normPath(t, tab.cwd);
          const st = await fsApi.osStat(full);
          if (!st) { err += `stat: cannot stat '${t}': No such file or directory\n`; code = 1; continue; }
          const kind = st.isSymlink ? 'symbolic link' : (st.isDir ? 'directory' : 'regular file');
          const modeOct = '0' + st.mode.toString(8).padStart(3, '0');
          blocks.push(
            `  File: ${st.path}${st.isSymlink ? ` -> ${st.symlinkTarget}` : ''}\n` +
            `  Size: ${st.size}\tType: ${kind}\n` +
            `Access: (${modeOct})\tUid: ( 1000/ wasmany)\tGid: ( 1000/ wasmany)\n` +
            `Modify: ${new Date(st.mtime).toISOString()}`
          );
        }
        res = { code, stdout: blocks.length ? blocks.join('\n') + '\n' : '', stderr: err };
      }
    } else if (cmd === 'flock' && window.__wasmanyFS) {
      const fsApi = window.__wasmanyFS;
      if (args.includes('--list') || args.includes('-l')) {
        const locks = fsApi.osFlockList ? fsApi.osFlockList() : [];
        const txt = locks.length
          ? locks.map((x) => `${x.mode.toUpperCase().padEnd(3)}  ${x.ownerId.padEnd(18)}  ${x.path}`).join('\n') + '\n'
          : '(no active file locks)\n';
        res = { code: 0, stdout: txt, stderr: '' };
      } else {
        let mode = 'ex';
        let nonBlock = false;
        let timeoutMs = 5000;
        let fileArg = null;
        let innerCmd = null;
        for (let i = 0; i < args.length; i++) {
          const a = args[i];
          if (!fileArg && a.startsWith('-')) {
            if (a === '-s' || a === '--shared') mode = 'sh';
            else if (a === '-x' || a === '-e' || a === '--exclusive') mode = 'ex';
            else if (a === '-u' || a === '--unlock') mode = 'un';
            else if (a === '-n' || a === '--nonblock') nonBlock = true;
            else if ((a === '-w' || a === '--timeout') && i + 1 < args.length) timeoutMs = Math.max(0, Number(args[++i]) * 1000);
            else if (a === '-sn' || a === '-ns') { mode = 'sh'; nonBlock = true; }
            else if (a === '-xn' || a === '-nx') { mode = 'ex'; nonBlock = true; }
          } else if (!fileArg) {
            fileArg = a;
          } else if (a === '-c' && i + 1 < args.length) {
            innerCmd = args.slice(i + 1).join(' ');
            break;
          } else {
            innerCmd = args.slice(i).join(' ');
            break;
          }
        }
        if (!fileArg) {
          res = { code: 1, stdout: '', stderr: 'usage: flock [-s|-x|-u] [-n] [-w sec] <file> [-c <command> | <cmd> ...]\n       flock --list\n' };
        } else {
          const lockPath = normPath(fileArg, tab.cwd);
          if (!(await fsApi.osExists(lockPath))) {
            await fsApi.osTouch(lockPath);
          }
          const ownerId = `term:${tab.id || 'headless'}:${Date.now()}`;
          const opStr = nonBlock ? `${mode}-nb` : mode;
          if (mode === 'un') {
            await fsApi.osFlock(lockPath, 'un', `term:${tab.id || 'headless'}`);
            res = { code: 0, stdout: '', stderr: '' };
          } else {
            const lk = await fsApi.osFlock(lockPath, opStr, innerCmd ? ownerId : `term:${tab.id || 'headless'}`, timeoutMs);
            if (!lk.ok) {
              res = { code: 1, stdout: '', stderr: (lk.error || 'flock: lock conflict') + '\n' };
            } else if (innerCmd) {
              try {
                res = await runCommandLine(tab, innerCmd);
              } finally {
                await fsApi.osFlock(lockPath, 'un', ownerId);
              }
            } else {
              res = { code: 0, stdout: '', stderr: '' };
            }
          }
        }
      }
    } else if (cmd === 'export') {
      if (!args.length) {
        const out = Object.entries(tab.env).map(([k, v]) => `declare -x ${k}="${v}"`).join('\n') + '\n';
        res = { code: 0, stdout: out, stderr: '' };
      } else {
        for (const a of args) {
          const eq = a.indexOf('=');
          if (eq > 0) tab.env[a.slice(0, eq)] = a.slice(eq + 1);
        }
        res = { code: 0, stdout: '', stderr: '' };
      }
    } else if (cmd === 'unset') {
      for (const a of args) delete tab.env[a];
      res = { code: 0, stdout: '', stderr: '' };
    } else if (cmd === 'env') {
      res = { code: 0, stdout: Object.entries(tab.env).map(([k, v]) => `${k}=${v}`).join('\n') + '\n', stderr: '' };
    } else if (cmd === 'alias') {
      if (!args.length) {
        res = { code: 0, stdout: Object.entries(tab.aliases).map(([k, v]) => `alias ${k}='${v}'`).join('\n') + '\n', stderr: '' };
      } else {
        for (const a of args) {
          const eq = a.indexOf('=');
          if (eq > 0) tab.aliases[a.slice(0, eq)] = a.slice(eq + 1);
        }
        res = { code: 0, stdout: '', stderr: '' };
      }
    } else if (cmd === 'history') {
      res = { code: 0, stdout: tab.history.map((h, i) => `  ${String(i + 1).padStart(3)}  ${h}`).join('\n') + '\n', stderr: '' };
    } else if (cmd === 'neofetch' || cmd === 'sysinfo') {
      const b = window.__WASMANY_BUILD__ || {};
      const loaded = Object.keys(loadedEngines).map((k) => SHELL_BUNDLES[k].label).join(', ') || 'lazy';
      res = {
        code: 0,
        stdout: [
          '\x1b[38;2;56;189;248m  ╔══════════════════════════════╗\x1b[0m',
          '\x1b[38;2;56;189;248m  ║\x1b[0m  \x1b[1;38;2;248;250;252mWasmAny Browser OS\x1b[0m          \x1b[38;2;56;189;248m║\x1b[0m',
          '\x1b[38;2;56;189;248m  ╚══════════════════════════════╝\x1b[0m',
          `  \x1b[1;38;2;74;222;128mBuild:\x1b[0m   ${b.version || 'dev'} (${b.commit || 'local'})`,
          `  \x1b[1;38;2;74;222;128mShell:\x1b[0m   ${SHELL_BUNDLES[tab.shell].label} (Wasm)`,
          `  \x1b[1;38;2;74;222;128mLoaded:\x1b[0m  ${loaded}`,
          `  \x1b[1;38;2;74;222;128mTerm:\x1b[0m    xterm-256color · 24-bit Truecolor`,
          `  \x1b[1;38;2;74;222;128mCWD:\x1b[0m     ${tab.cwd}`,
        ].join('\n') + '\n',
        stderr: '',
      };
    } else if (cmd === 'mount') {
      const lines = [];
      const fsApi = window.__wasmanyFS;
      if (fsApi) {
        lines.push('\x1b[1;38;2;56;189;248m[OS Shared Mounts]\x1b[0m');
        for (const m of (fsApi.getMounts ? fsApi.getMounts() : [])) {
          lines.push(`  ${m.hostPath}  <->  ${m.guestPath}  (${m.platform}, ${m.enabled ? 'active' : 'paused'})`);
        }
        const net = fsApi.listNetMounts ? await fsApi.listNetMounts() : [];
        lines.push('\x1b[1;38;2;52;211;153m[Network Shares (SMB / NFS)]\x1b[0m');
        if (!net.length) lines.push('  (none — mount via File Manager -> Network Shares)');
        for (const n of net) {
          lines.push(`  /mnt/${n.name}  type ${n.protocol}  (${n.host}:${n.port}/${String(n.share || '').replace(/^\/+/, '')})`);
        }
      }
      res = { code: 0, stdout: lines.join('\n') + '\n', stderr: '' };
    } else if (cmd === 'ps') {
      const insts = window.__wasmanyStudio && window.__wasmanyStudio.getInstances ? window.__wasmanyStudio.getInstances() : [];
      const lines = ['  PID  PLAT     STATUS   NAME'];
      lines.push('    1  wasmos   running  wasmany-desktop');
      for (const i of insts) {
        lines.push(`  ${String(100 + i.id).padStart(3)}  ${String(i.platform || 'app').padEnd(7)}  running  ${i.displayName || i.spec?.name || ('App #' + i.id)}`);
      }
      res = { code: 0, stdout: lines.join('\n') + '\n', stderr: '' };
    } else if (cmd === 'kill') {
      const pid = Number(args[0]);
      const insts = window.__wasmanyStudio && window.__wasmanyStudio.getInstances ? window.__wasmanyStudio.getInstances() : [];
      const found = insts.find((i) => 100 + i.id === pid || i.id === pid);
      if (!found) {
        res = { code: 1, stdout: '', stderr: `kill: (${args[0] || ''}) - No such app process\n` };
      } else {
        if (typeof found.destroy === 'function') found.destroy();
        res = { code: 0, stdout: `Terminated PID ${100 + found.id}\n`, stderr: '' };
      }
    } else if (cmd === 'tailscale') {
      if (window.__wasmanyTailscale) window.__wasmanyTailscale.open();
      res = { code: 0, stdout: 'Opened Tailscale manager window.\n', stderr: '' };
    } else if (cmd === 'open' || cmd === 'edit') {
      const target = normPath(args[0] || '', tab.cwd);
      const bytes = await readAnyPathBytes(target);
      if (!bytes) {
        res = { code: 1, stdout: '', stderr: `${cmd}: ${target}: No such file\n` };
      } else {
        const name = target.split('/').pop() || 'file';
        if (window.__wasmanyFS && window.__wasmanyFS.openFileViewer) {
          window.__wasmanyFS.openFileViewer({ name, path: target, bytes, scope: { type: 'shared', path: target } });
        }
        res = { code: 0, stdout: `Opened ${target} in OS Viewer.\n`, stderr: '' };
      }
    } else if (cmd === 'ping') {
      let count = 4;
      let timeout = 3;
      let host = '';
      for (let i = 0; i < args.length; i++) {
        const a = args[i];
        if (a === '-c' && i + 1 < args.length) { count = Math.max(1, Math.min(10, Number(args[++i]) || 4)); }
        else if (a === '-W' && i + 1 < args.length) { timeout = Math.max(1, Math.min(10, Number(args[++i]) || 3)); }
        else if (!a.startsWith('-') && !host) { host = a; }
      }
      if (!host) {
        res = { code: 1, stdout: '', stderr: 'usage: ping [-c count] [-W timeout] <host>\n' };
      } else {
        const relay = window.__wasmanyStudio && window.__wasmanyStudio.apiURL ? window.__wasmanyStudio.apiURL('/api/ping') : '';
        if (!relay) {
          res = { code: 1, stdout: '', stderr: 'ping: network backend offline — connect wasmany-server (Control Center → Network) to forward ping.\n' };
        } else {
          try {
            const hdrs = window.__wasmanyStudio && window.__wasmanyStudio.authHeaders ? window.__wasmanyStudio.authHeaders() : {};
            const r = await fetch(`${relay}?host=${encodeURIComponent(host)}&count=${count}&timeout=${timeout}`, { headers: hdrs });
            if (!r.ok) {
              const errTxt = await r.text().catch(() => '');
              res = { code: 1, stdout: '', stderr: `ping: HTTP ${r.status} ${errTxt.trim()}\n` };
            } else {
              const d = await r.json();
              const routeTag = d.viaTailscale ? 'tailscale/' + d.method : d.method;
              const lines = [`PING ${d.host} (${d.ip || d.host}) via wasmany-server [${routeTag}]:`];
              for (const h of (d.results || [])) {
                if (h.ok) {
                  lines.push(`64 bytes from ${d.ip || d.host}: seq=${h.seq} ttl=${h.ttl || 64} time=\x1b[38;2;74;222;128m${Number(h.rttMs).toFixed(2)} ms\x1b[0m`);
                } else {
                  lines.push(`\x1b[38;2;248;113;113mRequest timeout for seq=${h.seq}${h.error ? ' (' + h.error + ')' : ''}\x1b[0m`);
                }
              }
              lines.push(`--- ${d.host} ping statistics ---`);
              lines.push(`${d.sent} packets transmitted, ${d.received} received, ${Number(d.lossPct || 0).toFixed(0)}% packet loss`);
              if (d.received > 0) {
                lines.push(`rtt min/avg/max = ${Number(d.minMs).toFixed(2)}/${Number(d.avgMs).toFixed(2)}/${Number(d.maxMs).toFixed(2)} ms`);
              }
              res = { code: d.received > 0 ? 0 : 1, stdout: lines.join('\n') + '\n', stderr: '' };
            }
          } catch (e) {
            res = { code: 1, stdout: '', stderr: `ping: ${(e && e.message) || e}\n` };
          }
        }
      }
    } else if (cmd === 'curl') {
      const targetUrl = args.find((a) => /^https?:\/\//i.test(a));
      if (!targetUrl) {
        res = { code: 1, stdout: '', stderr: 'usage: curl <https://url>\n' };
      } else {
        try {
          const relay = window.__wasmanyStudio && window.__wasmanyStudio.apiURL ? window.__wasmanyStudio.apiURL('/api/fetch') : '';
          const hdrs = window.__wasmanyStudio && window.__wasmanyStudio.authHeaders ? window.__wasmanyStudio.authHeaders() : {};
          const fetchUrl = relay ? `${relay}?url=${encodeURIComponent(targetUrl)}` : targetUrl;
          const r = await fetch(fetchUrl, { headers: relay ? hdrs : {} });
          const txt = await r.text();
          res = { code: r.ok ? 0 : 1, stdout: txt + (txt.endsWith('\n') ? '' : '\n'), stderr: r.ok ? '' : `curl: HTTP ${r.status}\n` };
        } catch (e) {
          res = { code: 1, stdout: '', stderr: `curl: ${(e && e.message) || e}\n` };
        }
      }
    } else if ((cmd === 'bash' || cmd === 'zsh' || cmd === 'busybox' || cmd === 'sh') && args.length === 0) {
      // Interactive shell persona switch!
      const targetEngine = cmd === 'bash' ? 'bash' : (cmd === 'zsh' ? 'zsh' : 'busybox');
      if (!loadedEngines[targetEngine] && typeof tab.appendNotice === 'function') {
        tab.appendNotice(`\x1b[38;2;56;189;248m⏳ Loading ${SHELL_BUNDLES[targetEngine].label} WebAssembly…\x1b[0m`);
      }
      await ensureWasmEngine(targetEngine);
      tab.shell = targetEngine;
      tab.env.SHELL = '/bin/' + cmd;
      const verArgs = targetEngine === 'busybox' ? ['--help'] : ['--version'];
      const v = await runWasmBinary(targetEngine, targetEngine, verArgs, { cwd: tab.cwd, env: tab.env });
      const firstLine = (v.stdout || '').split('\n')[0] || SHELL_BUNDLES[targetEngine].label;
      res = { code: 0, stdout: `\x1b[38;2;74;222;128mSwitched shell to ${firstLine}\x1b[0m\n`, stderr: '' };
    } else if (cmd === 'bash') {
      res = await runWasmBinary('bash', 'bash', args, {
        cwd: tab.cwd, env: tab.env, stdin: stdinText, extraNetPaths: extractNetPaths(args, tab.cwd),
      });
    } else if (cmd === 'zsh') {
      res = await runWasmBinary('zsh', 'zsh', args, {
        cwd: tab.cwd, env: tab.env, stdin: stdinText, extraNetPaths: extractNetPaths(args, tab.cwd),
      });
    } else if (cmd === 'busybox') {
      res = await runWasmBinary('busybox', 'busybox', args, {
        cwd: tab.cwd, env: tab.env, stdin: stdinText, extraNetPaths: extractNetPaths(args, tab.cwd),
      });
    } else if (BUSYBOX_APPLETS.has(cmd)) {
      const finalArgs = (cmd === 'ls' && !isPipedOut && !args.some((a) => a.startsWith('--color')))
        ? ['--color=always', ...args]
        : args;
      res = await runWasmBinary('busybox', cmd, finalArgs, {
        cwd: tab.cwd, env: tab.env, stdin: stdinText, extraNetPaths: extractNetPaths(args, tab.cwd),
      });
    } else {
      // Fallback: let the active real Wasm shell (bash/zsh/busybox sh) evaluate it!
      const sh = tab.shell === 'zsh' ? 'zsh' : (tab.shell === 'busybox' ? 'busybox' : 'bash');
      const prog = sh === 'busybox' ? 'sh' : sh;
      res = await runWasmBinary(sh, prog, ['-c', trimmed], {
        cwd: tab.cwd, env: tab.env, stdin: stdinText, extraNetPaths: extractNetPaths(args, tab.cwd),
      });
    }

    // Apply output redirection (> / >>)
    if (redirOut && window.__wasmanyFS) {
      let content = res.stdout || '';
      if (redirAppend) {
        const prev = await readAnyPathBytes(redirOut);
        if (prev) content = new TextDecoder('utf-8').decode(prev) + content;
      }
      await writeAnyPathBytes(redirOut, new TextEncoder().encode(content));
      res = { code: res.code, stdout: '', stderr: res.stderr };
    }
    return res;
  }

  async function readAnyPathBytes(fullPath) {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return null;
    if (fullPath.startsWith('/mnt/')) {
      const m = /^\/mnt\/([^/]+)(\/.+)$/.exec(fullPath);
      if (!m) return null;
      const mounts = await fsApi.listNetMounts();
      const found = mounts.find((x) => x.name === m[1]);
      if (!found) return null;
      return await fsApi.readNetFile(found.id, m[2]);
    }
    return await fsApi.osReadFile(fullPath);
  }

  async function writeAnyPathBytes(fullPath, bytes) {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return;
    if (fullPath.startsWith('/mnt/')) {
      const m = /^\/mnt\/([^/]+)(\/.+)$/.exec(fullPath);
      if (!m) return;
      const mounts = await fsApi.listNetMounts();
      const found = mounts.find((x) => x.name === m[1]);
      if (!found) return;
      await fsApi.writeNetFile(found.id, m[2], bytes);
      return;
    }
    await fsApi.osWriteFile(fullPath, bytes);
  }

  async function checkDirExists(dirPath) {
    if (dirPath === '/' || dirPath === '/bin' || dirPath === '/usr' || dirPath === '/usr/bin' || dirPath === '/Home' || dirPath === '/Shared' || dirPath === '/Applications' || dirPath === '/mnt' || dirPath === '/etc' || dirPath === '/tmp' || dirPath === '/home' || dirPath === '/home/wasmany') return true;
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return false;
    if (dirPath.startsWith('/mnt/')) {
      const m = /^\/mnt\/([^/]+)(\/.*)?$/.exec(dirPath);
      if (!m) return false;
      const mounts = await fsApi.listNetMounts();
      return mounts.some((x) => x.name === m[1]);
    }
    if (typeof fsApi.osStat === 'function') {
      const st = await fsApi.osStat(dirPath);
      if (st) return Boolean(st.isDir);
    }
    const parent = dirPath.slice(0, dirPath.lastIndexOf('/')) || '/';
    const base = dirPath.slice(dirPath.lastIndexOf('/') + 1);
    const list = await fsApi.osListDir(parent);
    return list.some((e) => e.isDir && e.name === base);
  }

  async function runCommandLine(tab, line) {
    const trimmed = String(line || '').trim();
    if (!trimmed) return { code: 0, stdout: '', stderr: '' };

    // If the entire line is a shell script (e.g. `for i in 1 2 3; do ...; done`), pass intact!
    if (looksLikeShellScript(trimmed)) {
      const r = await executeSingleCommand(tab, trimmed, '', false);
      tab.env['?'] = String(r.code);
      return r;
    }

    const chains = splitChains(trimmed);
    let totalOut = '';
    let totalErr = '';
    let lastCode = 0;

    for (const item of chains) {
      if (item.op === '&&' && lastCode !== 0) continue;
      if (item.op === '||' && lastCode === 0) continue;

      const stages = splitPipes(item.cmd);
      let pipeData = '';
      for (let s = 0; s < stages.length; s++) {
        const isPipedOut = s < stages.length - 1;
        const r = await executeSingleCommand(tab, stages[s], pipeData, isPipedOut);
        lastCode = r.code;
        if (r.stderr) totalErr += r.stderr;
        if (isPipedOut) pipeData = r.stdout || '';
        else totalOut += r.stdout || '';
      }
    }
    tab.env['?'] = String(lastCode);
    return { code: lastCode, stdout: totalOut, stderr: totalErr };
  }

  // ==================== 5. Multi-Window & Multi-Tab Terminal UI ====================
  let nextWinSeq = 1;
  let nextTabSeq = 1;
  const openWindows = new Map();

  function createTabState(shell) {
    const sh = shell || 'bash';
    return {
      id: 'ttab-' + (nextTabSeq++),
      shell: sh,
      cwd: '/Home',
      env: {
        USER: 'wasmany',
        HOME: '/Home',
        PWD: '/Home',
        SHELL: '/bin/' + (sh === 'busybox' ? 'sh' : sh),
        TERM: 'xterm-256color',
        COLORTERM: 'truecolor',
        PATH: '/bin:/usr/bin',
        '?': '0',
      },
      aliases: { ll: 'ls -la', la: 'ls -a' },
      history: [],
      histIdx: -1,
      busy: false,
      queue: [],
      clearRequested: false,
      lines: [
        `\x1b[1;38;2;56;189;248m${tt('welcomeLine1')}\x1b[0m`,
        `\x1b[38;2;148;163;184m${tt('welcomeLine2')}\x1b[0m`,
        `\x1b[38;2;74;222;128m${tt('welcomeLine3')}\x1b[0m`,
        '',
      ],
    };
  }

  function formatPromptAnsi(tab) {
    const shTag = tab.shell === 'zsh' ? '\x1b[38;2;244;114;182mzsh\x1b[0m'
      : (tab.shell === 'busybox' ? '\x1b[38;2;251;191;36mbusybox\x1b[0m' : '\x1b[38;2;74;222;128mbash\x1b[0m');
    const sym = tab.shell === 'zsh' ? '%' : '$';
    return `${shTag}\x1b[38;2;148;163;184m@\x1b[0m\x1b[38;2;56;189;248mwasmany\x1b[0m:\x1b[38;2;129;140;248m${tab.cwd}\x1b[0m${sym}`;
  }

  function createTerminalWindow(opts) {
    const grid = document.getElementById('devicesGrid');
    if (!grid) return null;
    const winId = 'os-term-' + (nextWinSeq++);
    const state = {
      winId,
      tabs: [],
      activeTabId: null,
      fontSize: 13,
      lightMode: false,
      el: null,
    };

    const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
    const el = document.createElement('div');
    el.className = 'os-window os-tool-window os-term-window';
    el.id = 'win_' + winId;
    el.innerHTML = `
      <div class="os-win-titlebar br-tabbar" data-drag-handle="1">
        <div class="br-tabs-scroll" data-term="tabs"></div>
        <button class="os-win-btn br-newtab-btn" data-term="newtab" title="${escHtml(tt('newTab'))}">+</button>
        <div class="os-win-controls">
          <button class="os-win-btn" data-term="newwin" title="${escHtml(tt('newWin'))}">❐</button>
          <button class="os-win-btn" data-term="min" title="Minimize">${icons.min}</button>
          <button class="os-win-btn" data-term="max" title="Maximize">${icons.max}</button>
          <button class="os-win-btn os-win-btn-close" data-term="close" title="Close">${icons.close}</button>
        </div>
      </div>
      <div class="term-toolbar" data-term="toolbar">
        <select class="term-shell-sel" data-term="shellSel">
          <option value="bash">GNU Bash 5.3 (Wasm)</option>
          <option value="zsh">Zsh 5.9 (Wasm)</option>
          <option value="busybox">BusyBox 1.37 sh (Wasm)</option>
        </select>
        <span class="term-wasm-pill" data-term="wasmPill">⚡ ${escHtml(tt('wasmLazy'))}</span>
        <div style="margin-left:auto;display:flex;gap:4px;align-items:center;">
          <button class="btn btn-sm btn-ghost" data-term="fontDec" title="A-">A-</button>
          <button class="btn btn-sm btn-ghost" data-term="fontInc" title="A+">A+</button>
          <button class="btn btn-sm btn-ghost" data-term="theme" title="${escHtml(tt('btnTheme'))}">☀️</button>
          <button class="btn btn-sm btn-ghost" data-term="clear">${escHtml(tt('btnClear'))}</button>
        </div>
      </div>
      <div class="term-viewport" data-term="viewport"></div>
      <div class="term-hint-bar" data-term="hint">
        <span>${escHtml(tt('hintKeys'))}</span>
        <span data-term="cwdStat">/Shared</span>
      </div>
    `;
    grid.appendChild(el);
    state.el = el;
    openWindows.set(winId, state);

    const w = Math.min(820, Math.max(540, window.innerWidth - 150));
    const h = Math.min(540, Math.max(380, window.innerHeight - 130));
    const offset = ((openWindows.size - 1) % 6) * 26;
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: winId,
        el,
        title: tt('appTitle'),
        platform: 'tool',
        width: w,
        height: h,
        minWidth: 440,
        minHeight: 300,
        x: Math.max(120, Math.round((window.innerWidth - w) / 2) + offset),
        y: Math.max(24, Math.round((window.innerHeight - h - 52) / 2) + offset),
      });
    }

    const tabsEl = el.querySelector('[data-term="tabs"]');
    const vpEl = el.querySelector('[data-term="viewport"]');
    const shellSel = el.querySelector('[data-term="shellSel"]');
    const wasmPill = el.querySelector('[data-term="wasmPill"]');
    const cwdStat = el.querySelector('[data-term="cwdStat"]');

    const getActiveTab = () => state.tabs.find((t) => t.id === state.activeTabId) || state.tabs[0];

    const updateWasmPill = () => {
      const t = getActiveTab();
      if (!t || !wasmPill) return;
      const busy = Boolean(loadingPromises.busybox || loadingPromises[t.shell]);
      if (busy) {
        wasmPill.className = 'term-wasm-pill loading';
        wasmPill.textContent = '⏳ ' + tt('wasmLoading');
        return;
      }
      const ready = Object.keys(loadedEngines).map((k) => SHELL_BUNDLES[k].label);
      if (ready.length) {
        wasmPill.className = 'term-wasm-pill';
        wasmPill.textContent = '⚡ ' + ready.join(' · ');
      } else {
        wasmPill.className = 'term-wasm-pill';
        wasmPill.textContent = '⚡ ' + tt('wasmLazy');
      }
    };

    const renderTabs = () => {
      tabsEl.innerHTML = state.tabs.map((tab, idx) => `
        <div class="br-tab ${tab.id === state.activeTabId ? 'active' : ''}" data-tid="${escHtml(tab.id)}">
          <span class="br-tab-ico">&gt;_</span>
          <span class="br-tab-title">${escHtml(tab.shell)} · ${escHtml(tab.cwd.split('/').pop() || '/')}</span>
          <button class="br-tab-x" data-close-tid="${escHtml(tab.id)}" title="Close">&times;</button>
        </div>
      `).join('');
      tabsEl.querySelectorAll('.br-tab').forEach((node) => {
        node.onclick = (e) => {
          if (e.target.closest('[data-close-tid]')) return;
          activateTab(node.dataset.tid);
        };
      });
      tabsEl.querySelectorAll('[data-close-tid]').forEach((btn) => {
        btn.onclick = (e) => { e.stopPropagation(); closeTab(btn.dataset.closeTid); };
      });
      const active = getActiveTab();
      if (active) {
        shellSel.value = active.shell;
        if (cwdStat) cwdStat.textContent = `${active.shell} · ${active.cwd}`;
        if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle(winId, `${tt('appTitle')} — ${active.shell}`, 'tool');
      }
      updateWasmPill();
    };

    const renderTabOutput = (tab) => {
      if (!tab.screenEl) return;
      tab.screenEl.innerHTML = tab.lines.map((ln) => `<div class="term-line">${renderAnsiToHtml(ln)}</div>`).join('');
      tab.screenEl.scrollTop = tab.screenEl.scrollHeight;
      if (tab.promptEl) tab.promptEl.innerHTML = renderAnsiToHtml(formatPromptAnsi(tab));
    };

    const submitCommand = async (tab, cmdText) => {
      if (tab.busy) {
        tab.queue.push(String(cmdText || ''));
        if (tab.inputEl) tab.inputEl.value = '';
        return;
      }
      const cmd = String(cmdText || '');
      tab.lines.push(`${formatPromptAnsi(tab)} ${cmd}`);
      if (cmd.trim()) {
        tab.history.push(cmd);
        if (tab.history.length > 200) tab.history = tab.history.slice(-200);
      }
      tab.histIdx = tab.history.length;
      if (tab.inputEl) tab.inputEl.value = '';
      tab.busy = true;
      if (tab.promptEl) tab.promptEl.style.opacity = '0.55';
      renderTabOutput(tab);

      try {
        const res = await runCommandLine(tab, cmd);
        if (tab.clearRequested) {
          tab.lines = [];
          tab.clearRequested = false;
        } else {
          if (res.stdout) {
            const outLines = res.stdout.replace(/\n$/, '').split('\n');
            for (const l of outLines) tab.lines.push(l);
          }
          if (res.stderr) {
            const errLines = res.stderr.replace(/\n$/, '').split('\n');
            for (const l of errLines) tab.lines.push(`\x1b[38;2;248;113;113m${l}\x1b[0m`);
          }
        }
        if (tab.lines.length > 1500) tab.lines = tab.lines.slice(-1500);
      } catch (e) {
        tab.lines.push(`\x1b[38;2;248;113;113m[error] ${(e && e.message) || e}\x1b[0m`);
      } finally {
        tab.busy = false;
        if (tab.promptEl) tab.promptEl.style.opacity = '';
        renderTabs();
        renderTabOutput(tab);
        if (tab.inputEl && tab.id === state.activeTabId) tab.inputEl.focus();
      }
      if (tab.queue.length > 0) {
        const nextCmd = tab.queue.shift();
        await submitCommand(tab, nextCmd);
      }
    };

    const longestCommonPrefix = (strs) => {
      if (!strs.length) return '';
      let p = strs[0];
      for (let i = 1; i < strs.length; i++) {
        let j = 0;
        while (j < p.length && j < strs[i].length && p[j] === strs[i][j]) j++;
        p = p.slice(0, j);
        if (!p) break;
      }
      return p;
    };

    const escapeShellArg = (s, quoteChar) => {
      if (quoteChar) return s;
      return /[\s"'\\$`]/.test(s) ? s.replace(/([\s"'\\$`])/g, '\\$1') : s;
    };

    const handleTabComplete = async (tab) => {
      if (!tab.inputEl) return;
      const fullVal = tab.inputEl.value;
      const cursor = typeof tab.inputEl.selectionStart === 'number' ? tab.inputEl.selectionStart : fullVal.length;
      const before = fullVal.slice(0, cursor);
      const after = fullVal.slice(cursor);

      // Parse tokens up to cursor (respecting quotes, backslash escapes, and command separators | && || ;)
      let tokenStart = 0;
      let quoteChar = '';
      let escaped = false;
      let cmdWordCount = 0;
      let inToken = false;
      for (let i = 0; i < before.length; i++) {
        const ch = before[i];
        if (escaped) { escaped = false; continue; }
        if (ch === '\\' && quoteChar !== "'") { escaped = true; inToken = true; continue; }
        if (quoteChar) {
          if (ch === quoteChar) quoteChar = '';
          continue;
        }
        if (ch === '"' || ch === "'") {
          if (!inToken) { tokenStart = i; inToken = true; }
          quoteChar = ch;
          continue;
        }
        if (ch === '|' || ch === ';' || ch === '&') {
          cmdWordCount = 0;
          inToken = false;
          tokenStart = i + 1;
          continue;
        }
        if (/\s/.test(ch)) {
          if (inToken) { cmdWordCount++; inToken = false; }
          tokenStart = i + 1;
        } else {
          if (!inToken) { tokenStart = i; inToken = true; }
        }
      }
      const rawToken = before.slice(tokenStart);
      const leadQuote = (rawToken[0] === '"' || rawToken[0] === "'") ? rawToken[0] : '';
      const unquoted = (leadQuote ? rawToken.slice(1) : rawToken).replace(/\\(.)/g, '$1');

      const applyCompletion = (replacement) => {
        const nextBefore = before.slice(0, tokenStart) + replacement;
        tab.inputEl.value = nextBefore + after;
        try { tab.inputEl.setSelectionRange(nextBefore.length, nextBefore.length); } catch (_) {}
      };

      const isPathLike = unquoted.startsWith('/') || unquoted.startsWith('./') || unquoted.startsWith('../') || unquoted.startsWith('~') || unquoted.includes('/');
      const isCmdPos = cmdWordCount === 0 && !isPathLike;

      if (isCmdPos) {
        const builtinSet = new Set([
          ...BUSYBOX_APPLETS,
          'busybox', 'sh', 'ash', 'bash', 'zsh', 'cd', 'pwd', 'export', 'unset', 'env',
          'alias', 'unalias', 'history', 'clear', 'help', 'colorcheck', 'neofetch', 'flock', 'truncate',
          'mount', 'umount', 'ps', 'kill', 'curl', 'ping', 'open', 'edit', 'tailscale', 'exit',
          ...Object.keys(tab.aliases || {}),
        ]);
        // Also include executables from /bin and /usr/bin in VFS if available
        if (window.__wasmanyFS && window.__wasmanyFS.osListDir) {
          for (const binDir of ['/bin', '/usr/bin']) {
            try {
              const ents = await window.__wasmanyFS.osListDir(binDir);
              for (const ent of (ents || [])) {
                if (ent && !ent.isDir && ent.name) builtinSet.add(ent.name);
              }
            } catch (_) {}
          }
        }
        const matches = Array.from(builtinSet).filter((c) => c.startsWith(unquoted)).sort();
        if (matches.length === 1) {
          applyCompletion(leadQuote + matches[0] + (leadQuote || '') + (after.startsWith(' ') ? '' : ' '));
        } else if (matches.length > 1) {
          const lcp = longestCommonPrefix(matches);
          if (lcp.length > unquoted.length) {
            applyCompletion(leadQuote + lcp);
          } else {
            const shown = matches.slice(0, 48).join('  ') + (matches.length > 48 ? `  …(+${matches.length - 48})` : '');
            tab.lines.push(`\x1b[38;2;148;163;184m${shown}\x1b[0m`);
            renderTabOutput(tab);
          }
        }
        return;
      }

      // Path / file completion (supports ~, /, ./, ../, subdirectories, mounted SMB/NFS, spaces)
      const homeDir = (tab.env && tab.env.HOME) || '/Home';
      let workToken = unquoted;
      let tildePrefix = '';
      if (workToken === '~') {
        applyCompletion(leadQuote + '~/');
        return;
      }
      if (workToken.startsWith('~/')) {
        tildePrefix = '~/';
        workToken = homeDir + '/' + workToken.slice(2);
      }
      const slash = workToken.lastIndexOf('/');
      const rawDir = slash >= 0 ? (workToken.slice(0, slash) || '/') : '';
      const dirPart = slash >= 0 ? normPath(rawDir, tab.cwd) : tab.cwd;
      const prefix = slash >= 0 ? workToken.slice(slash + 1) : workToken;

      let entries = [];
      if (window.__wasmanyFS && window.__wasmanyFS.osListDir) {
        try {
          if (dirPart.startsWith('/mnt/')) {
            const mm = /^\/mnt\/([^/]+)(\/.*)?$/.exec(dirPart);
            const mounts = window.__wasmanyFS.listNetMounts ? await window.__wasmanyFS.listNetMounts() : [];
            const found = mm && mounts.find((x) => x.name === mm[1]);
            if (found) entries = (await window.__wasmanyFS.listNetDir(found.id, mm[2] || '/')) || [];
          } else {
            entries = (await window.__wasmanyFS.osListDir(dirPart)) || [];
          }
        } catch (_) {
          entries = [];
        }
      }
      // Merge virtual root & system directories so completing from / or /mnt or /bin always works
      const haveNames = new Set(entries.map((e) => e && e.name));
      if (dirPart === '/') {
        for (const d of ['Home', 'Shared', 'Applications', 'tmp', 'mnt', 'bin', 'usr', 'etc']) {
          if (!haveNames.has(d)) entries.push({ name: d, isDir: true });
        }
      } else if (dirPart === '/mnt' && window.__wasmanyFS && window.__wasmanyFS.listNetMounts) {
        try {
          const mounts = await window.__wasmanyFS.listNetMounts();
          for (const m of (mounts || [])) {
            if (m && m.name && !haveNames.has(m.name)) entries.push({ name: m.name, isDir: true });
          }
        } catch (_) {}
      } else if (dirPart === '/bin' || dirPart === '/usr/bin') {
        for (const a of ['busybox', 'sh', 'ash', 'bash', 'zsh', 'flock', 'truncate', ...BUSYBOX_APPLETS]) {
          if (!haveNames.has(a)) entries.push({ name: a, isDir: false });
        }
      }
      const matches = entries
        .filter((e) => e && e.name && e.name.startsWith(prefix) && (prefix.startsWith('.') || !e.name.startsWith('.')))
        .sort((a, b) => a.name.localeCompare(b.name));

      const homePrefixLen = homeDir.length + 1;
      const basePrefix = tildePrefix
        ? tildePrefix + (slash >= homePrefixLen ? workToken.slice(homePrefixLen, slash + 1) : '')
        : (slash >= 0 ? unquoted.slice(0, slash + 1) : '');

      if (matches.length === 1) {
        const m = matches[0];
        const fullTarget = basePrefix + m.name + (m.isDir ? '/' : '');
        const formatted = leadQuote
          ? leadQuote + fullTarget + (m.isDir ? '' : leadQuote + (after.startsWith(' ') ? '' : ' '))
          : escapeShellArg(fullTarget, '') + (m.isDir ? '' : (after.startsWith(' ') ? '' : ' '));
        applyCompletion(formatted);
      } else if (matches.length > 1) {
        const lcp = longestCommonPrefix(matches.map((m) => m.name));
        if (lcp.length > prefix.length) {
          const fullTarget = basePrefix + lcp;
          applyCompletion(leadQuote ? leadQuote + fullTarget : escapeShellArg(fullTarget, ''));
        } else {
          const listStr = matches.slice(0, 48).map((m) => (m.isDir ? `\x1b[38;2;96;165;250m${m.name}/\x1b[38;2;148;163;184m` : m.name)).join('  ')
            + (matches.length > 48 ? `  …(+${matches.length - 48})` : '');
          tab.lines.push(`\x1b[38;2;148;163;184m${listStr}\x1b[0m`);
          renderTabOutput(tab);
        }
      }
      if (tab.inputEl) tab.inputEl.focus();
    };

    const addTab = (shell) => {
      const tab = createTabState(shell || 'bash');
      const pane = document.createElement('div');
      pane.className = 'term-pane';
      pane.dataset.tid = tab.id;
      pane.innerHTML = `
        <div class="term-screen"></div>
        <div class="term-prompt-row">
          <span class="term-prompt-lbl"></span>
          <input class="term-input" type="text" autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck="false" placeholder="${escHtml(tt('inputPh'))}" />
        </div>
      `;
      vpEl.appendChild(pane);
      tab.paneEl = pane;
      tab.screenEl = pane.querySelector('.term-screen');
      tab.promptEl = pane.querySelector('.term-prompt-lbl');
      tab.inputEl = pane.querySelector('.term-input');
      tab.appendNotice = (line) => {
        tab.lines.push(line);
        renderTabOutput(tab);
      };

      let imeComposing = false;
      tab.inputEl.addEventListener('compositionstart', () => { imeComposing = true; });
      tab.inputEl.addEventListener('compositionend', () => { imeComposing = false; });

      tab.screenEl.onclick = () => {
        if (!window.getSelection || !window.getSelection().toString()) tab.inputEl.focus();
      };
      tab.inputEl.onkeydown = async (e) => {
        // Respect OS IME (Chinese/Japanese/Korean) composition: never hijack Enter/Tab/Arrows while composing!
        if (e.isComposing || e.keyCode === 229 || imeComposing) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          await submitCommand(tab, tab.inputEl.value);
        } else if (e.key === 'ArrowUp') {
          e.preventDefault();
          if (tab.history.length && tab.histIdx > 0) {
            tab.histIdx--;
            tab.inputEl.value = tab.history[tab.histIdx];
          }
        } else if (e.key === 'ArrowDown') {
          e.preventDefault();
          if (tab.histIdx < tab.history.length - 1) {
            tab.histIdx++;
            tab.inputEl.value = tab.history[tab.histIdx];
          } else {
            tab.histIdx = tab.history.length;
            tab.inputEl.value = '';
          }
        } else if (e.key === 'Tab' || e.code === 'Tab' || e.keyCode === 9) {
          e.preventDefault();
          e.stopPropagation();
          await handleTabComplete(tab);
        } else if (e.ctrlKey && (e.key === 'l' || e.key === 'L')) {
          e.preventDefault();
          tab.lines = [];
          renderTabOutput(tab);
        } else if (e.ctrlKey && (e.key === 'c' || e.key === 'C')) {
          e.preventDefault();
          tab.busy = false;
          tab.queue.length = 0;
          if (tab.promptEl) tab.promptEl.style.opacity = '';
          tab.lines.push(`${formatPromptAnsi(tab)} ${tab.inputEl.value}^C`);
          tab.inputEl.value = '';
          renderTabOutput(tab);
        }
      };

      state.tabs.push(tab);
      renderTabOutput(tab);
      activateTab(tab.id);
      return tab;
    };

    const activateTab = (tid) => {
      state.activeTabId = tid;
      for (const t of state.tabs) {
        if (t.paneEl) t.paneEl.classList.toggle('active', t.id === tid);
      }
      renderTabs();
      const active = getActiveTab();
      if (active && active.inputEl) setTimeout(() => active.inputEl.focus(), 10);
    };

    const closeTab = (tid) => {
      const idx = state.tabs.findIndex((t) => t.id === tid);
      if (idx < 0) return;
      const [rem] = state.tabs.splice(idx, 1);
      if (rem.paneEl) rem.paneEl.remove();
      if (state.tabs.length === 0) {
        closeWindow();
        return;
      }
      if (state.activeTabId === tid) {
        activateTab(state.tabs[Math.min(idx, state.tabs.length - 1)].id);
      } else {
        renderTabs();
      }
    };

    const closeWindow = () => {
      engineListeners.delete(updateWasmPill);
      if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow(winId);
      el.remove();
      openWindows.delete(winId);
    };

    el.querySelector('[data-term="newtab"]').onclick = () => {
      const active = getActiveTab();
      addTab(active ? active.shell : 'bash');
    };
    el.querySelector('[data-term="newwin"]').onclick = () => createTerminalWindow({ shell: (getActiveTab() || {}).shell });
    el.querySelector('[data-term="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow(winId);
    el.querySelector('[data-term="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize(winId);
    el.querySelector('[data-term="close"]').onclick = closeWindow;
    el.querySelector('[data-term="clear"]').onclick = () => {
      const t = getActiveTab();
      if (t) { t.lines = []; renderTabOutput(t); t.inputEl && t.inputEl.focus(); }
    };
    el.querySelector('[data-term="fontDec"]').onclick = () => {
      state.fontSize = Math.max(10, state.fontSize - 1);
      vpEl.style.fontSize = state.fontSize + 'px';
    };
    el.querySelector('[data-term="fontInc"]').onclick = () => {
      state.fontSize = Math.min(20, state.fontSize + 1);
      vpEl.style.fontSize = state.fontSize + 'px';
    };
    const themeBtn = el.querySelector('[data-term="theme"]');
    themeBtn.onclick = () => {
      state.lightMode = !state.lightMode;
      el.classList.toggle('term-light', state.lightMode);
      themeBtn.textContent = state.lightMode ? '🌙' : '☀️';
    };
    shellSel.onchange = () => {
      const t = getActiveTab();
      if (!t) return;
      t.shell = shellSel.value;
      t.env.SHELL = '/bin/' + (t.shell === 'busybox' ? 'sh' : t.shell);
      ensureWasmEngine(t.shell).catch(() => {});
      renderTabs();
      renderTabOutput(t);
    };

    engineListeners.add(updateWasmPill);

    const firstTab = addTab((opts && opts.shell) || 'bash');
    // Pre-warm BusyBox Wasm immediately in background when Terminal opens
    ensureWasmEngine('busybox').catch(() => {});
    if (opts && opts.command) {
      submitCommand(firstTab, opts.command);
    }

    state.addTab = addTab;
    state.submitCommand = (cmd) => submitCommand(getActiveTab(), cmd);
    state.getActiveTab = getActiveTab;
    return state;
  }

  function open(opts) {
    if (opts && opts.newWindow) return createTerminalWindow(opts);
    if (openWindows.size > 0) {
      const first = openWindows.values().next().value;
      if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow(first.winId);
      if (opts && opts.command) first.submitCommand(opts.command);
      return first;
    }
    return createTerminalWindow(opts || {});
  }

  async function execHeadless(command, opts) {
    const tab = createTabState((opts && opts.shell) || 'bash');
    if (opts && opts.cwd) {
      tab.cwd = normPath(opts.cwd, '/Home');
      tab.env.PWD = tab.cwd;
    }
    if (opts && opts.env) Object.assign(tab.env, opts.env);
    const r = await runCommandLine(tab, String(command || ''));
    return { code: r.code, stdout: r.stdout || '', stderr: r.stderr || '', cwd: tab.cwd };
  }

  window.__wasmanyTerminal = {
    open,
    openNewWindow: (opts) => createTerminalWindow(opts || {}),
    execHeadless,
    runWasmBinary,
    renderAnsiToHtml,
    ensureWasmEngine,
    getWindows: () => [...openWindows.values()],
  };
})();
