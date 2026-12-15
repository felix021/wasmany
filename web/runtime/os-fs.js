// WasmAny Browser OS — Persistent IndexedDB Filesystem, Per-App Isolated Sandboxes,
// Bidirectional Shared Directory Mounts (Android Downloads / iOS Files), & Built-in File Manager.
(function () {
  'use strict';

  const DB_NAME = 'wasmany_os_fs_v1';
  const MOUNTS_KEY = 'wasmany_os_mounts_v1';

  const FS_I18N = {
    zh: {
      fmTitle: '文件管理器',
      secShared: 'OS 共享目录',
      secApps: '运行中应用（独立沙箱）',
      secConfig: '目录映射',
      navDownloads: 'Downloads（下载）',
      navFiles: 'Files（iOS 文件）',
      navDocuments: 'Documents（文档）',
      navPictures: 'Pictures（图片）',
      navSharedRoot: '全部共享 (/Shared)',
      navMounts: '共享目录映射管理',
      noRunningApps: '暂无运行中的应用',
      btnUp: '上级',
      btnRefresh: '刷新',
      btnUpload: '上传文件',
      btnNewFolder: '新建文件夹',
      btnNewFile: '新建文本',
      colName: '名称',
      colSize: '大小',
      colActions: '操作',
      actPreview: '预览',
      actDownload: '导出',
      actCopyShared: '复制到共享',
      actDelete: '删除',
      emptyDir: '此目录为空 — 可拖入或点击「上传文件」添加文件',
      promptFolder: '输入新文件夹名称：',
      promptFile: '输入新文件名（如 note.txt）：',
      promptFileContent: '输入文本内容：',
      copiedToShared: '已复制到 /Shared/Downloads',
      mountsTitle: '共享目录映射（宿主 OS ↔ 应用沙箱）',
      mountsDesc: '每个应用拥有完全独立的子文件系统；下方启用的映射会自动将共享目录双向同步进对应应用（例如 Android 的 /sdcard/Download 与 iOS 的 $HOME/Documents）。',
      mountHost: 'OS 共享目录',
      mountTarget: '应用内目标路径',
      mountPlat: '适用平台',
      mountAdd: '添加映射',
      mountEnabled: '已启用',
      mountDisabled: '已暂停',
      mountDelete: '移除',
      mountSynced: '已实时同步',
      platAll: '双端 (Android + iOS)',
      platAndroid: '仅 Android',
      platIOS: '仅 iOS',
      previewTitle: '文件预览',
      previewClose: '关闭预览',
      previewBinary: '二进制文件（可点击导出到本地查看）',
      sandboxBanner: '独立应用沙箱（与其他应用完全隔离；仅共享映射路径与 OS 互通）',
      sharedBanner: 'OS 持久化共享存储（IndexedDB 本地保存，已自动映射至运行中的应用）',
      winMin: '最小化',
      winMax: '最大化 / 还原',
      winClose: '关闭',
    },
    en: {
      fmTitle: 'File Manager',
      secShared: 'OS Shared Folders',
      secApps: 'Running Apps (Isolated FS)',
      secConfig: 'Mount Rules',
      navDownloads: 'Downloads',
      navFiles: 'Files (iOS)',
      navDocuments: 'Documents',
      navPictures: 'Pictures',
      navSharedRoot: 'All Shared (/Shared)',
      navMounts: 'Shared Mount Manager',
      noRunningApps: 'No running apps yet',
      btnUp: 'Up',
      btnRefresh: 'Refresh',
      btnUpload: 'Upload',
      btnNewFolder: 'New Folder',
      btnNewFile: 'New File',
      colName: 'Name',
      colSize: 'Size',
      colActions: 'Actions',
      actPreview: 'Preview',
      actDownload: 'Download',
      actCopyShared: 'Copy to Shared',
      actDelete: 'Delete',
      emptyDir: 'Empty folder — click Upload or create a file',
      promptFolder: 'Enter new folder name:',
      promptFile: 'Enter new file name (e.g. note.txt):',
      promptFileContent: 'Enter file text content:',
      copiedToShared: 'Copied to /Shared/Downloads',
      mountsTitle: 'Shared Directory Mounts (Host OS ↔ App Sandbox)',
      mountsDesc: 'Every app has a completely isolated sub-filesystem. Enabled mounts below bidirectionally map shared OS folders into running apps (e.g. Android /sdcard/Download and iOS $HOME/Documents).',
      mountHost: 'OS Shared Folder',
      mountTarget: 'App Guest Path',
      mountPlat: 'Platform',
      mountAdd: 'Add Mount',
      mountEnabled: 'Enabled',
      mountDisabled: 'Paused',
      mountDelete: 'Remove',
      mountSynced: 'Live synced',
      platAll: 'All (Android + iOS)',
      platAndroid: 'Android only',
      platIOS: 'iOS only',
      previewTitle: 'File Preview',
      previewClose: 'Close',
      previewBinary: 'Binary file (use Download to save locally)',
      sandboxBanner: 'Isolated app sandbox (private from other apps; only mounted folders sync with OS)',
      sharedBanner: 'Persistent OS shared storage (IndexedDB, automatically mounted into running apps)',
      winMin: 'Minimize',
      winMax: 'Maximize / Restore',
      winClose: 'Close',
    },
  };

  function ft(k) {
    const lang = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'en';
    return (FS_I18N[lang] || FS_I18N.en)[k] || k;
  }

  function normPath(p) {
    let s = String(p || '/').replace(/\\/g, '/').trim();
    if (!s.startsWith('/')) s = '/' + s;
    const parts = s.split('/').filter((x) => x && x !== '.');
    const out = [];
    for (const part of parts) {
      if (part === '..') out.pop();
      else out.push(part);
    }
    return '/' + out.join('/');
  }

  function parentPath(p) {
    const n = normPath(p);
    if (n === '/') return '/';
    const idx = n.lastIndexOf('/');
    return idx <= 0 ? '/' : n.slice(0, idx);
  }

  function baseName(p) {
    const n = normPath(p);
    if (n === '/') return '/';
    const idx = n.lastIndexOf('/');
    return n.slice(idx + 1);
  }

  function fmtSize(n) {
    if (n == null || n < 0) return '—';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(2) + ' MB';
  }

  function escHtml(s) {
    return String(s || '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  // ---- 1. Default & Persisted Shared Mount Rules ----
  function defaultMounts() {
    return [
      { id: 'and-dl', platform: 'android', hostPath: '/Shared/Downloads', guestPath: '/sdcard/Download', aliasGuestPaths: ['/storage/emulated/0/Download'], enabled: true, builtin: true },
      { id: 'and-doc', platform: 'android', hostPath: '/Shared/Documents', guestPath: '/sdcard/Documents', aliasGuestPaths: ['/storage/emulated/0/Documents'], enabled: true, builtin: true },
      { id: 'and-pic', platform: 'android', hostPath: '/Shared/Pictures', guestPath: '/sdcard/Pictures', aliasGuestPaths: ['/storage/emulated/0/Pictures'], enabled: true, builtin: true },
      { id: 'ios-files', platform: 'ios', hostPath: '/Shared/Files', guestPath: '$HOME/Documents', aliasGuestPaths: [], enabled: true, builtin: true },
      { id: 'ios-dl', platform: 'ios', hostPath: '/Shared/Downloads', guestPath: '$HOME/Documents/Downloads', aliasGuestPaths: [], enabled: true, builtin: true },
    ];
  }

  let mounts = (() => {
    try {
      const raw = localStorage.getItem(MOUNTS_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed) && parsed.length > 0) return parsed;
      }
    } catch (_) {}
    return defaultMounts();
  })();

  function saveMounts() {
    try { localStorage.setItem(MOUNTS_KEY, JSON.stringify(mounts)); } catch (_) {}
  }

  // ---- 2. Persistent IndexedDB OS Filesystem (with in-memory fallback) ----
  const memNodes = new Map();
  let dbPromise = null;

  function getDB() {
    if (dbPromise) return dbPromise;
    dbPromise = new Promise((resolve) => {
      if (typeof indexedDB === 'undefined') return resolve(null);
      const req = indexedDB.open(DB_NAME, 1);
      req.onupgradeneeded = () => {
        if (!req.result.objectStoreNames.contains('nodes')) {
          req.result.createObjectStore('nodes', { keyPath: 'path' });
        }
      };
      req.onerror = () => resolve(null);
      req.onsuccess = () => resolve(req.result);
    });
    return dbPromise;
  }

  async function dbPut(node) {
    memNodes.set(node.path, node);
    const db = await getDB();
    if (!db) return;
    await new Promise((resolve) => {
      const tx = db.transaction('nodes', 'readwrite');
      tx.objectStore('nodes').put(node);
      tx.oncomplete = resolve;
      tx.onerror = resolve;
    });
  }

  async function dbDelete(path) {
    memNodes.delete(path);
    const db = await getDB();
    if (!db) return;
    await new Promise((resolve) => {
      const tx = db.transaction('nodes', 'readwrite');
      tx.objectStore('nodes').delete(path);
      tx.oncomplete = resolve;
      tx.onerror = resolve;
    });
  }

  async function dbLoadAll() {
    const db = await getDB();
    if (!db) return;
    const rows = await new Promise((resolve) => {
      const tx = db.transaction('nodes', 'readonly');
      const req = tx.objectStore('nodes').getAll();
      req.onsuccess = () => resolve(req.result || []);
      req.onerror = () => resolve([]);
    });
    for (const r of rows) {
      if (r && r.path) {
        if (r.bytes && !(r.bytes instanceof Uint8Array)) {
          r.bytes = new Uint8Array(r.bytes);
        }
        memNodes.set(r.path, r);
      }
    }
  }

  let fsReadyPromise = null;
  function ensureFSReady() {
    if (fsReadyPromise) return fsReadyPromise;
    fsReadyPromise = (async () => {
      await dbLoadAll();
      const seedDirs = ['/', '/Shared', '/Shared/Downloads', '/Shared/Files', '/Shared/Documents', '/Shared/Pictures'];
      for (const d of seedDirs) {
        if (!memNodes.has(d)) {
          await dbPut({ path: d, isDir: true, bytes: null, mtime: Date.now() });
        }
      }
      if (!memNodes.has('/Shared/Downloads/README.txt')) {
        const msg = new TextEncoder().encode(
          'WasmAny OS Shared Downloads Folder\n' +
          '==================================\n' +
          'Files here are automatically mounted into:\n' +
          '  - Android: /sdcard/Download (and /storage/emulated/0/Download)\n' +
          '  - iOS:     $HOME/Documents/Downloads\n\n' +
          'Files written by apps into mounted folders also appear here immediately.\n'
        );
        await dbPut({ path: '/Shared/Downloads/README.txt', isDir: false, bytes: msg, mtime: Date.now() });
      }
    })();
    return fsReadyPromise;
  }

  async function osMkdir(dirPath) {
    await ensureFSReady();
    const n = normPath(dirPath);
    const parts = n.split('/').filter(Boolean);
    let cur = '';
    for (const part of parts) {
      cur += '/' + part;
      if (!memNodes.has(cur)) {
        await dbPut({ path: cur, isDir: true, bytes: null, mtime: Date.now() });
      }
    }
    return n;
  }

  async function osWriteFile(filePath, bytes, skipBroadcast) {
    await ensureFSReady();
    const n = normPath(filePath);
    await osMkdir(parentPath(n));
    const u8 = bytes instanceof Uint8Array ? new Uint8Array(bytes) : new TextEncoder().encode(String(bytes || ''));
    await dbPut({ path: n, isDir: false, bytes: u8, mtime: Date.now() });
    if (!skipBroadcast) {
      await broadcastHostChangeToApps('write', n, u8, null);
    }
    refreshFMIfOpen();
    return n;
  }

  async function osDelete(targetPath, skipBroadcast) {
    await ensureFSReady();
    const n = normPath(targetPath);
    if (n === '/' || n === '/Shared') return false;
    const prefix = n + '/';
    const toDel = [];
    for (const k of memNodes.keys()) {
      if (k === n || k.startsWith(prefix)) toDel.push(k);
    }
    for (const k of toDel) {
      await dbDelete(k);
    }
    if (!skipBroadcast) {
      await broadcastHostChangeToApps('remove', n, null, null);
    }
    refreshFMIfOpen();
    return toDel.length > 0;
  }

  async function osListDir(dirPath) {
    await ensureFSReady();
    const n = normPath(dirPath);
    const prefix = n === '/' ? '/' : n + '/';
    const map = new Map();
    for (const node of memNodes.values()) {
      if (!node.path.startsWith(prefix) || node.path === n) continue;
      const rest = node.path.slice(prefix.length);
      if (!rest) continue;
      const slash = rest.indexOf('/');
      if (slash >= 0) {
        const name = rest.slice(0, slash);
        if (!map.has(name)) {
          map.set(name, { name, path: prefix + name, isDir: true, size: 0, mtime: node.mtime || 0 });
        }
      } else {
        map.set(rest, {
          name: rest,
          path: node.path,
          isDir: !!node.isDir,
          size: node.bytes ? node.bytes.byteLength : 0,
          mtime: node.mtime || 0,
        });
      }
    }
    return [...map.values()].sort((a, b) => (a.isDir !== b.isDir ? (a.isDir ? -1 : 1) : a.name.localeCompare(b.name)));
  }

  async function osReadFile(filePath) {
    await ensureFSReady();
    const n = normPath(filePath);
    const node = memNodes.get(n);
    if (!node || node.isDir || !node.bytes) return null;
    return new Uint8Array(node.bytes);
  }

  // ---- 3. Bidirectional Shared Mount Synchronization ----
  const appVfsInfo = new Map(); // instanceId -> { platform, bundleId, dataDir, bundleDir }

  function getRunningInstances() {
    return (window.__wasmanyStudio && window.__wasmanyStudio.getInstances)
      ? window.__wasmanyStudio.getInstances()
      : [];
  }

  function resolveGuestTargets(mount, vfsInfo) {
    const home = (vfsInfo && vfsInfo.dataDir) ? vfsInfo.dataDir : '/var/mobile/Containers/Data/Application/WASMANY';
    const sub = (p) => normPath(String(p || '').replace(/\$HOME/g, home));
    const list = [sub(mount.guestPath)];
    if (Array.isArray(mount.aliasGuestPaths)) {
      for (const a of mount.aliasGuestPaths) {
        const na = sub(a);
        if (na && !list.includes(na)) list.push(na);
      }
    }
    return list;
  }

  function mountAppliesToApp(mount, inst, vfsInfo) {
    if (!mount || !mount.enabled) return false;
    const plat = (vfsInfo && vfsInfo.platform) || (inst && inst.platform) || '';
    if (mount.platform && mount.platform !== 'all' && mount.platform !== plat) return false;
    if (mount.bundleId && vfsInfo && vfsInfo.bundleId && mount.bundleId !== vfsInfo.bundleId) return false;
    return true;
  }

  async function pushMountIntoApp(inst, mount, vfsInfo) {
    if (!inst || !inst.worker || !inst.callWorker) return;
    await ensureFSReady();
    const hostRoot = normPath(mount.hostPath);
    const hostPrefix = hostRoot === '/' ? '/' : hostRoot + '/';
    const targets = resolveGuestTargets(mount, vfsInfo);
    for (const tgt of targets) {
      try { await inst.callWorker('mkdirVfs', { path: tgt }); } catch (_) {}
    }
    for (const node of memNodes.values()) {
      if (!node.path.startsWith(hostPrefix)) continue;
      const rel = node.path.slice(hostPrefix.length);
      if (!rel) continue;
      for (const tgt of targets) {
        const gPath = normPath(tgt + '/' + rel);
        try {
          if (node.isDir) {
            await inst.callWorker('mkdirVfs', { path: gPath });
          } else {
            const copy = new Uint8Array(node.bytes || 0);
            await inst.callWorker('writeVfsFile', { path: gPath, bytes: copy.buffer }, [copy.buffer]);
          }
        } catch (_) {}
      }
    }
  }

  async function syncAppOnBoot(inst) {
    if (!inst || !inst.worker || !inst.callWorker) return;
    await ensureFSReady();
    let info = null;
    try {
      info = await inst.callWorker('getVfsInfo', {});
    } catch (_) {}
    if (info && info.dataDir) {
      appVfsInfo.set(inst.id, info);
    } else {
      info = { platform: inst.platform || 'android', bundleId: inst.snapshot?.bundleId || '', dataDir: '/' };
      appVfsInfo.set(inst.id, info);
    }
    for (const m of mounts) {
      if (mountAppliesToApp(m, inst, info)) {
        await pushMountIntoApp(inst, m, info);
      }
    }
    refreshFMIfOpen();
  }

  async function broadcastHostChangeToApps(op, hostPath, bytes, skipInstId) {
    const nHost = normPath(hostPath);
    for (const inst of getRunningInstances()) {
      if (!inst || !inst.worker || !inst.callWorker || inst.id === skipInstId) continue;
      const info = appVfsInfo.get(inst.id) || { platform: inst.platform, bundleId: inst.snapshot?.bundleId || '', dataDir: '/' };
      for (const m of mounts) {
        if (!mountAppliesToApp(m, inst, info)) continue;
        const mRoot = normPath(m.hostPath);
        const mPrefix = mRoot === '/' ? '/' : mRoot + '/';
        if (nHost !== mRoot && !nHost.startsWith(mPrefix)) continue;
        const rel = nHost === mRoot ? '' : nHost.slice(mPrefix.length);
        const targets = resolveGuestTargets(m, info);
        for (const tgt of targets) {
          const gPath = rel ? normPath(tgt + '/' + rel) : tgt;
          try {
            if (op === 'write' && bytes) {
              const copy = new Uint8Array(bytes);
              await inst.callWorker('writeVfsFile', { path: gPath, bytes: copy.buffer }, [copy.buffer]);
            } else if (op === 'remove') {
              await inst.callWorker('deleteVfsPath', { path: gPath });
            }
          } catch (_) {}
        }
      }
    }
  }

  async function handleAppVFSChange(inst, op, guestPath, bytes) {
    if (!inst || !guestPath) return;
    const nGuest = normPath(guestPath);
    const info = appVfsInfo.get(inst.id) || { platform: inst.platform, bundleId: inst.snapshot?.bundleId || '', dataDir: '/' };
    for (const m of mounts) {
      if (!mountAppliesToApp(m, inst, info)) continue;
      const targets = resolveGuestTargets(m, info);
      for (const tgt of targets) {
        const tPrefix = tgt === '/' ? '/' : tgt + '/';
        if (nGuest === tgt || nGuest.startsWith(tPrefix)) {
          const rel = nGuest === tgt ? '' : nGuest.slice(tPrefix.length);
          if (!rel) continue;
          const hostDest = normPath(m.hostPath + '/' + rel);
          if (op === 'write') {
            await osWriteFile(hostDest, bytes || new Uint8Array(0), true);
            await broadcastHostChangeToApps('write', hostDest, bytes || new Uint8Array(0), inst.id);
          } else if (op === 'remove') {
            await osDelete(hostDest, true);
            await broadcastHostChangeToApps('remove', hostDest, null, inst.id);
          }
          refreshFMIfOpen();
          return;
        }
      }
    }
    // Even if outside shared mounts, refresh File Manager if user is browsing this app's sandbox
    if (fmWinEl && fmScope.type === 'app' && fmScope.instanceId === inst.id) {
      refreshFMIfOpen();
    }
  }

  // ---- 4. Built-in File Manager OS Window ----
  let fmWinEl = null;
  let fmScope = { type: 'shared', path: '/Shared/Downloads' }; // { type: 'shared'|'app'|'mounts', path, instanceId? }
  let fmRefreshTimer = null;

  function refreshFMIfOpen() {
    if (!fmWinEl) return;
    if (fmRefreshTimer) return;
    fmRefreshTimer = setTimeout(() => {
      fmRefreshTimer = null;
      renderFileManager();
    }, 80);
  }

  function fileIcon(ent) {
    if (ent.isDir) return '📁';
    const lo = ent.name.toLowerCase();
    if (/\.(png|jpg|jpeg|webp|gif|svg)$/.test(lo)) return '🖼';
    if (/\.(mp4|webm|mov|mkv)$/.test(lo)) return '🎬';
    if (/\.(mp3|wav|ogg|m4a)$/.test(lo)) return '🎵';
    if (/\.(json|xml|plist|txt|md|log|html|css|js|sh|cfg|ini)$/.test(lo)) return '📄';
    if (/\.(db|sqlite|sqlite3)$/.test(lo)) return '🗄';
    if (/\.(apk|ipa|zip|gz|tar)$/.test(lo)) return '📦';
    return '📃';
  }

  function downloadBytes(name, bytes) {
    const blob = new Blob([bytes], { type: 'application/octet-stream' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 4000);
  }

  function showPreview(name, bytes) {
    if (!fmWinEl) return;
    const prev = fmWinEl.querySelector('[data-fm="preview"]');
    if (!prev) return;
    prev.style.display = 'flex';
    const lo = name.toLowerCase();
    let inner = '';
    if (/\.(png|jpg|jpeg|webp|gif|svg)$/.test(lo)) {
      const mime = lo.endsWith('.svg') ? 'image/svg+xml' : ('image/' + lo.split('.').pop().replace('jpg', 'jpeg'));
      const url = URL.createObjectURL(new Blob([bytes], { type: mime }));
      inner = `<img src="${url}" style="max-width:100%;max-height:240px;border-radius:8px;object-fit:contain;" />`;
    } else if (/\.(mp4|webm|mov)$/.test(lo)) {
      const url = URL.createObjectURL(new Blob([bytes], { type: 'video/mp4' }));
      inner = `<video src="${url}" controls style="max-width:100%;max-height:240px;border-radius:8px;"></video>`;
    } else if (/\.(mp3|wav|ogg|m4a)$/.test(lo)) {
      const url = URL.createObjectURL(new Blob([bytes], { type: 'audio/mpeg' }));
      inner = `<audio src="${url}" controls style="width:100%;"></audio>`;
    } else if (bytes.byteLength <= 256 * 1024 && !bytes.slice(0, 512).includes(0)) {
      const text = new TextDecoder('utf-8', { fatal: false }).decode(bytes);
      inner = `<pre class="fm-preview-text">${escHtml(text.slice(0, 16000))}</pre>`;
    } else {
      inner = `<div style="color:#94a3b8;font-size:12px;">${escHtml(ft('previewBinary'))} (${fmtSize(bytes.byteLength)})</div>`;
    }
    prev.innerHTML = `
      <div class="fm-preview-head">
        <strong>${escHtml(ft('previewTitle'))}: ${escHtml(name)}</strong>
        <button class="btn btn-sm btn-ghost" data-fm="closePreview">${escHtml(ft('previewClose'))} &times;</button>
      </div>
      <div class="fm-preview-content">${inner}</div>
    `;
    prev.querySelector('[data-fm="closePreview"]').onclick = () => {
      prev.style.display = 'none';
      prev.innerHTML = '';
    };
  }

  async function renderFileManager() {
    if (!fmWinEl) return;
    await ensureFSReady();
    const titleEl = fmWinEl.querySelector('[data-fm="title"]');
    if (titleEl) titleEl.textContent = ft('fmTitle');
    if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('os-files', ft('fmTitle'), 'tool');

    const nav = fmWinEl.querySelector('[data-fm="nav"]');
    const main = fmWinEl.querySelector('[data-fm="main"]');
    if (!nav || !main) return;

    const insts = getRunningInstances();
    const isNavActive = (t, p, id) => {
      if (fmScope.type !== t) return false;
      if (t === 'shared') return fmScope.path === p;
      if (t === 'app') return fmScope.instanceId === id;
      return true;
    };

    nav.innerHTML = `
      <div class="fm-nav-sec">${escHtml(ft('secShared'))}</div>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Downloads') ? 'active' : ''}" data-go="shared:/Shared/Downloads">📥 ${escHtml(ft('navDownloads'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Files') ? 'active' : ''}" data-go="shared:/Shared/Files">📂 ${escHtml(ft('navFiles'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Documents') ? 'active' : ''}" data-go="shared:/Shared/Documents">📄 ${escHtml(ft('navDocuments'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Pictures') ? 'active' : ''}" data-go="shared:/Shared/Pictures">🖼 ${escHtml(ft('navPictures'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared') ? 'active' : ''}" data-go="shared:/Shared">💾 ${escHtml(ft('navSharedRoot'))}</button>

      <div class="fm-nav-sec">${escHtml(ft('secApps'))}</div>
      ${insts.length === 0
        ? `<div class="fm-nav-empty">${escHtml(ft('noRunningApps'))}</div>`
        : insts.map((inst) => {
            const label = inst.spec?.name || inst.snapshot?.appName || ('App #' + inst.id);
            const dot = inst.platform === 'ios' ? 'ios' : 'android';
            return `<button class="fm-nav-item ${isNavActive('app', null, inst.id) ? 'active' : ''}" data-app="${inst.id}"><span class="os-task-dot ${dot}"></span><span class="fm-nav-ellipsis">${escHtml(label)}</span></button>`;
          }).join('')}

      <div class="fm-nav-sec">${escHtml(ft('secConfig'))}</div>
      <button class="fm-nav-item ${isNavActive('mounts') ? 'active' : ''}" data-go="mounts">🔗 ${escHtml(ft('navMounts'))}</button>
    `;

    nav.querySelectorAll('[data-go]').forEach((b) => {
      b.onclick = () => {
        const val = b.dataset.go;
        if (val === 'mounts') fmScope = { type: 'mounts', path: '/' };
        else fmScope = { type: 'shared', path: val.replace(/^shared:/, '') };
        renderFileManager();
      };
    });
    nav.querySelectorAll('[data-app]').forEach((b) => {
      b.onclick = () => {
        const id = Number(b.dataset.app);
        const info = appVfsInfo.get(id);
        fmScope = { type: 'app', instanceId: id, path: (info && info.dataDir) || '/' };
        renderFileManager();
      };
    });

    // --- Mount Manager View ---
    if (fmScope.type === 'mounts') {
      main.innerHTML = `
        <div class="fm-mounts-wrap">
          <div style="font-size:13.5px;font-weight:700;margin-bottom:4px;">🔗 ${escHtml(ft('mountsTitle'))}</div>
          <div style="font-size:12px;color:#94a3b8;line-height:1.5;margin-bottom:12px;">${escHtml(ft('mountsDesc'))}</div>
          <div class="fm-mount-list">
            ${mounts.map((m) => `
              <div class="fm-mount-row">
                <div style="min-width:0;flex:1;">
                  <div style="font-family:var(--mono);font-size:12px;color:#f8fafc;">
                    <span style="color:#38bdf8;">${escHtml(m.hostPath)}</span>
                    <span style="color:#64748b;"> ↔ </span>
                    <span style="color:#34d399;">${escHtml(m.guestPath)}</span>
                  </div>
                  <div style="font-size:11px;color:#94a3b8;margin-top:2px;">
                    ${escHtml(m.platform === 'android' ? ft('platAndroid') : (m.platform === 'ios' ? ft('platIOS') : ft('platAll')))}
                    ${m.aliasGuestPaths && m.aliasGuestPaths.length ? ' · ' + escHtml(m.aliasGuestPaths.join(', ')) : ''}
                  </div>
                </div>
                <label class="fm-toggle">
                  <input type="checkbox" data-mtoggle="${escHtml(m.id)}" ${m.enabled ? 'checked' : ''} />
                  <span>${escHtml(m.enabled ? ft('mountEnabled') : ft('mountDisabled'))}</span>
                </label>
                ${m.builtin ? '' : `<button class="btn btn-sm btn-ghost" data-mdel="${escHtml(m.id)}">${escHtml(ft('mountDelete'))}</button>`}
              </div>
            `).join('')}
          </div>
          <div class="fm-mount-add">
            <input class="hw-input" id="fmAddHost" placeholder="${escHtml(ft('mountHost'))} (/Shared/Downloads)" value="/Shared/Downloads" />
            <select class="hw-select" id="fmAddPlat">
              <option value="android">${escHtml(ft('platAndroid'))}</option>
              <option value="ios">${escHtml(ft('platIOS'))}</option>
              <option value="all">${escHtml(ft('platAll'))}</option>
            </select>
            <input class="hw-input" id="fmAddGuest" placeholder="${escHtml(ft('mountTarget'))} (/sdcard/MyDir or $HOME/Documents/MyDir)" />
            <button class="btn btn-primary btn-sm" id="fmAddBtn">+ ${escHtml(ft('mountAdd'))}</button>
          </div>
        </div>
      `;
      main.querySelectorAll('[data-mtoggle]').forEach((cb) => {
        cb.onchange = async () => {
          const m = mounts.find((x) => x.id === cb.dataset.mtoggle);
          if (!m) return;
          m.enabled = cb.checked;
          saveMounts();
          if (m.enabled) {
            for (const inst of getRunningInstances()) {
              const info = appVfsInfo.get(inst.id);
              if (mountAppliesToApp(m, inst, info)) await pushMountIntoApp(inst, m, info);
            }
          }
          renderFileManager();
        };
      });
      main.querySelectorAll('[data-mdel]').forEach((btn) => {
        btn.onclick = () => {
          mounts = mounts.filter((x) => x.id !== btn.dataset.mdel);
          saveMounts();
          renderFileManager();
        };
      });
      const addBtn = main.querySelector('#fmAddBtn');
      if (addBtn) {
        addBtn.onclick = async () => {
          const hostPath = normPath(main.querySelector('#fmAddHost').value || '/Shared/Downloads');
          const guestPath = (main.querySelector('#fmAddGuest').value || '').trim();
          const platform = main.querySelector('#fmAddPlat').value || 'all';
          if (!guestPath) return;
          await osMkdir(hostPath);
          const nm = { id: 'custom-' + Date.now(), platform, hostPath, guestPath, aliasGuestPaths: [], enabled: true, builtin: false };
          mounts.push(nm);
          saveMounts();
          for (const inst of getRunningInstances()) {
            const info = appVfsInfo.get(inst.id);
            if (mountAppliesToApp(nm, inst, info)) await pushMountIntoApp(inst, nm, info);
          }
          renderFileManager();
        };
      }
      return;
    }

    // --- Shared or App Sandbox Directory View ---
    let entries = [];
    let activeInst = null;
    if (fmScope.type === 'shared') {
      entries = await osListDir(fmScope.path);
    } else if (fmScope.type === 'app') {
      activeInst = insts.find((i) => i.id === fmScope.instanceId) || null;
      if (!activeInst || !activeInst.worker) {
        fmScope = { type: 'shared', path: '/Shared/Downloads' };
        return renderFileManager();
      }
      try {
        entries = await activeInst.callWorker('listVfs', { dir: fmScope.path });
        if (!Array.isArray(entries)) entries = [];
      } catch (_) {
        entries = [];
      }
    }

    const bannerText = fmScope.type === 'app' ? ft('sandboxBanner') : ft('sharedBanner');
    const curPath = normPath(fmScope.path);

    main.innerHTML = `
      <div class="fm-toolbar">
        <button class="btn btn-sm" data-fmact="up">↑ ${escHtml(ft('btnUp'))}</button>
        <div class="fm-path" title="${escHtml(curPath)}">${escHtml(curPath)}</div>
        <label class="btn btn-primary btn-sm" style="cursor:pointer;">
          <span>↑</span><span>${escHtml(ft('btnUpload'))}</span>
          <input type="file" multiple id="fmUploadInput" hidden />
        </label>
        <button class="btn btn-sm" data-fmact="mkdir">+ ${escHtml(ft('btnNewFolder'))}</button>
        <button class="btn btn-sm" data-fmact="newfile">+ ${escHtml(ft('btnNewFile'))}</button>
        <button class="btn btn-sm btn-ghost" data-fmact="refresh" title="${escHtml(ft('btnRefresh'))}">↻</button>
      </div>
      <div class="fm-banner ${fmScope.type === 'app' ? 'sandbox' : 'shared'}">${escHtml(bannerText)}</div>
      <div class="fm-list">
        ${entries.length === 0
          ? `<div class="fm-empty">${escHtml(ft('emptyDir'))}</div>`
          : entries.map((ent, idx) => `
            <div class="fm-row" data-idx="${idx}">
              <div class="fm-row-name" data-open="${idx}">
                <span>${fileIcon(ent)}</span>
                <span>${escHtml(ent.name)}</span>
              </div>
              <div class="fm-row-size">${ent.isDir ? '—' : fmtSize(ent.size)}</div>
              <div class="fm-row-acts">
                ${ent.isDir ? '' : `<button class="btn btn-sm btn-ghost" data-preview="${idx}">${escHtml(ft('actPreview'))}</button>`}
                ${ent.isDir ? '' : `<button class="btn btn-sm btn-ghost" data-dl="${idx}">${escHtml(ft('actDownload'))}</button>`}
                ${(!ent.isDir && fmScope.type === 'app') ? `<button class="btn btn-sm btn-ghost" data-copy="${idx}">${escHtml(ft('actCopyShared'))}</button>` : ''}
                <button class="btn btn-sm btn-ghost" data-del="${idx}" style="color:#f87171;">${escHtml(ft('actDelete'))}</button>
              </div>
            </div>
          `).join('')}
      </div>
      <div class="fm-preview-pane" data-fm="preview" style="display:none;"></div>
    `;

    main.querySelector('[data-fmact="up"]').onclick = () => {
      fmScope.path = parentPath(curPath);
      renderFileManager();
    };
    main.querySelector('[data-fmact="refresh"]').onclick = () => renderFileManager();
    main.querySelector('[data-fmact="mkdir"]').onclick = async () => {
      const name = prompt(ft('promptFolder'));
      if (!name || !name.trim()) return;
      const target = normPath(curPath + '/' + name.trim());
      if (fmScope.type === 'shared') await osMkdir(target);
      else if (activeInst) await activeInst.callWorker('mkdirVfs', { path: target });
      renderFileManager();
    };
    main.querySelector('[data-fmact="newfile"]').onclick = async () => {
      const name = prompt(ft('promptFile'));
      if (!name || !name.trim()) return;
      const text = prompt(ft('promptFileContent'), '') ?? '';
      const bytes = new TextEncoder().encode(text);
      const target = normPath(curPath + '/' + name.trim());
      if (fmScope.type === 'shared') {
        await osWriteFile(target, bytes);
      } else if (activeInst) {
        const cp = new Uint8Array(bytes);
        await activeInst.callWorker('writeVfsFile', { path: target, bytes: cp.buffer }, [cp.buffer]);
        await handleAppVFSChange(activeInst, 'write', target, bytes);
      }
      renderFileManager();
    };
    const upIn = main.querySelector('#fmUploadInput');
    if (upIn) {
      upIn.onchange = async () => {
        for (const f of Array.from(upIn.files || [])) {
          const u8 = new Uint8Array(await f.arrayBuffer());
          const target = normPath(curPath + '/' + f.name);
          if (fmScope.type === 'shared') {
            await osWriteFile(target, u8);
          } else if (activeInst) {
            const cp = new Uint8Array(u8);
            await activeInst.callWorker('writeVfsFile', { path: target, bytes: cp.buffer }, [cp.buffer]);
            await handleAppVFSChange(activeInst, 'write', target, u8);
          }
        }
        renderFileManager();
      };
    }

    const readEntryBytes = async (ent) => {
      if (fmScope.type === 'shared') return await osReadFile(ent.path);
      if (activeInst) {
        const ab = await activeInst.callWorker('readVfsFile', { path: ent.path });
        return ab ? new Uint8Array(ab) : null;
      }
      return null;
    };

    main.querySelectorAll('[data-open]').forEach((el) => {
      el.onclick = async () => {
        const ent = entries[Number(el.dataset.open)];
        if (!ent) return;
        if (ent.isDir) {
          fmScope.path = ent.path;
          renderFileManager();
        } else {
          const bytes = await readEntryBytes(ent);
          if (bytes) showPreview(ent.name, bytes);
        }
      };
    });
    main.querySelectorAll('[data-preview]').forEach((b) => {
      b.onclick = async () => {
        const ent = entries[Number(b.dataset.preview)];
        if (!ent) return;
        const bytes = await readEntryBytes(ent);
        if (bytes) showPreview(ent.name, bytes);
      };
    });
    main.querySelectorAll('[data-dl]').forEach((b) => {
      b.onclick = async () => {
        const ent = entries[Number(b.dataset.dl)];
        if (!ent) return;
        const bytes = await readEntryBytes(ent);
        if (bytes) downloadBytes(ent.name, bytes);
      };
    });
    main.querySelectorAll('[data-copy]').forEach((b) => {
      b.onclick = async () => {
        const ent = entries[Number(b.dataset.copy)];
        if (!ent) return;
        const bytes = await readEntryBytes(ent);
        if (bytes) {
          await osWriteFile('/Shared/Downloads/' + ent.name, bytes);
          b.textContent = '✓';
          setTimeout(() => { b.textContent = ft('actCopyShared'); }, 1400);
        }
      };
    });
    main.querySelectorAll('[data-del]').forEach((b) => {
      b.onclick = async () => {
        const ent = entries[Number(b.dataset.del)];
        if (!ent) return;
        if (fmScope.type === 'shared') {
          await osDelete(ent.path);
        } else if (activeInst) {
          await activeInst.callWorker('deleteVfsPath', { path: ent.path });
          await handleAppVFSChange(activeInst, 'remove', ent.path, null);
        }
        renderFileManager();
      };
    });
  }

  function openFileManager(initialScope) {
    if (initialScope) fmScope = initialScope;
    if (fmWinEl && window.__wasmanyWM && window.__wasmanyWM.getWindows().some((w) => w.id === 'os-files')) {
      window.__wasmanyWM.restoreWindow('os-files');
      renderFileManager();
      return;
    }
    const desk = document.getElementById('osDesktop');
    if (!desk || !window.__wasmanyWM) return;
    const win = document.createElement('div');
    win.className = 'os-tool-win os-fm-win';
    win.innerHTML = `
      <div class="os-win-titlebar">
        <div class="os-win-title-group">
          <span>📁</span>
          <span class="os-win-title" data-fm="title"></span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-fmw="min" title="${escHtml(ft('winMin'))}">—</button>
          <button class="os-win-btn" data-fmw="max" title="${escHtml(ft('winMax'))}">□</button>
          <button class="os-win-btn os-win-btn-close" data-fmw="close" title="${escHtml(ft('winClose'))}">&times;</button>
        </div>
      </div>
      <div class="fm-shell">
        <aside class="fm-nav" data-fm="nav"></aside>
        <section class="fm-main" data-fm="main"></section>
      </div>
    `;
    desk.appendChild(win);
    fmWinEl = win;
    window.__wasmanyWM.registerWindow({
      id: 'os-files',
      el: win,
      title: ft('fmTitle'),
      platform: 'tool',
      width: 780,
      height: 520,
      minWidth: 500,
      minHeight: 360,
    });
    win.querySelector('[data-fmw="min"]').onclick = () => window.__wasmanyWM.minimizeWindow('os-files');
    win.querySelector('[data-fmw="max"]').onclick = () => window.__wasmanyWM.toggleMaximize('os-files');
    win.querySelector('[data-fmw="close"]').onclick = () => {
      window.__wasmanyWM.unregisterWindow('os-files');
      win.remove();
      fmWinEl = null;
    };
    renderFileManager();
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => refreshFMIfOpen());
  }

  window.__wasmanyFS = {
    ensureFSReady,
    osMkdir,
    osWriteFile,
    osDelete,
    osListDir,
    osReadFile,
    syncAppOnBoot,
    handleAppVFSChange,
    openFileManager,
    getMounts: () => JSON.parse(JSON.stringify(mounts)),
    notifyAppsChanged: () => refreshFMIfOpen(),
  };

  ensureFSReady();
})();
