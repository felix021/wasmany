// WasmAny Browser OS — Multi-Account Google Play & Direct AAB Installer Window
(function () {
  'use strict';

  const WIN_ID = 'os-playstore';
  let winEl = null;
  let accountsState = { active_id: '', accounts: [] };
  let catalogApps = [];
  let statusMsg = '';
  let statusIsError = false;
  let busyPkg = '';

  function apiBase() {
    try {
      if (localStorage.getItem('wasmany_backend_offline') !== '1') {
        const saved = (localStorage.getItem('wasmany_backend_url') || '').trim();
        if (saved) return saved.replace(/\/$/, '');
      }
    } catch (_) {}
    return location.origin;
  }

  function setStatus(msg, isErr) {
    statusMsg = msg || '';
    statusIsError = !!isErr;
    const el = document.getElementById('playStatusBanner');
    if (el) {
      el.textContent = statusMsg;
      el.style.display = statusMsg ? 'block' : 'none';
      el.style.borderColor = statusIsError ? 'rgba(248,113,113,0.45)' : 'rgba(56,189,248,0.38)';
      el.style.background = statusIsError ? 'rgba(127,29,29,0.35)' : 'rgba(14,116,144,0.24)';
      el.style.color = statusIsError ? '#fecaca' : '#e0f2fe';
    }
  }

  async function refreshAccountsAndCatalog() {
    try {
      const [accResp, catResp] = await Promise.all([
        fetch(apiBase() + '/api/play/accounts'),
        fetch(apiBase() + '/api/play/catalog'),
      ]);
      if (accResp.ok) {
        accountsState = await accResp.json();
      }
      if (catResp.ok) {
        const cd = await catResp.json();
        catalogApps = cd.apps || [];
      }
      renderPlayContent();
    } catch (err) {
      setStatus('无法连接后端 Google Play 服务 (/api/play/*): ' + String(err.message || err), true);
    }
  }

  async function loginAccount(email, token, displayName, locale) {
    if (!email) {
      setStatus('请输入 Google Play 账号邮箱', true);
      return;
    }
    const cleanTok = (token || '').trim();
    setStatus('正在登录并同步 Google Play GSF / FDFE 设备凭证…', false);
    try {
      const resp = await fetch(apiBase() + '/api/play/accounts/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          email: email.trim(),
          auth_mode: cleanTok ? 'google_aas' : 'open_store',
          aas_token: cleanTok,
          display_name: (displayName || '').trim(),
          locale: locale || 'zh-CN',
        }),
      });
      const data = await resp.json();
      if (!resp.ok) throw new Error(data.error || ('HTTP ' + resp.status));
      setStatus(`✓ 已登录 Google Play 账号 ${data.account.email} (Profile: ${data.account.device_profile || 'pixel_8_pro'})`, false);
      await refreshAccountsAndCatalog();
    } catch (err) {
      setStatus('登录失败: ' + String(err.message || err), true);
    }
  }

  async function switchAccount(accountId) {
    try {
      const resp = await fetch(apiBase() + '/api/play/accounts/switch', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ account_id: accountId }),
      });
      const data = await resp.json();
      if (!resp.ok) throw new Error(data.error || ('HTTP ' + resp.status));
      setStatus(`✓ 已切换当前活跃 Google Play 账号为 ${data.account.email}`, false);
      await refreshAccountsAndCatalog();
    } catch (err) {
      setStatus('切换账号失败: ' + String(err.message || err), true);
    }
  }

  async function removeAccount(accountId) {
    try {
      const resp = await fetch(apiBase() + '/api/play/accounts/' + encodeURIComponent(accountId), {
        method: 'DELETE',
      });
      if (!resp.ok) {
        const d = await resp.json().catch(() => ({}));
        throw new Error(d.error || ('HTTP ' + resp.status));
      }
      setStatus('已移除该 Google Play 账号会话', false);
      await refreshAccountsAndCatalog();
    } catch (err) {
      setStatus('移除账号失败: ' + String(err.message || err), true);
    }
  }

  async function downloadAndInstallAAB(packageName, title) {
    if (!accountsState.active_id && (!accountsState.accounts || accountsState.accounts.length === 0)) {
      setStatus('请先登录至少一个 Google Play 账号后再下载 AAB 安装包', true);
      return;
    }
    busyPkg = packageName;
    renderPlayContent();
    setStatus(`正在使用当前活跃账号下载 ${title || packageName} 的 Android App Bundle (.aab)…`, false);
    try {
      const resp = await fetch(apiBase() + '/api/play/download-aab', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          package_name: packageName,
          account_id: accountsState.active_id,
        }),
      });
      if (!resp.ok) {
        const errData = await resp.json().catch(() => ({}));
        throw new Error(errData.error || ('HTTP ' + resp.status));
      }
      const acctEmail = resp.headers.get('X-Play-Account-Email') || '';
      const ab = await resp.arrayBuffer();
      const u8 = new Uint8Array(ab);
      const kb = (u8.byteLength / 1024).toFixed(1);
      setStatus(`✓ 已通过账号 ${acctEmail} 下载 ${packageName}.aab (${kb} KB)，正在浏览器内原生解析 resources.pb 并直接安装运行…`, false);

      if (window.__wasmanyStudio && typeof window.__wasmanyStudio.handleIncomingPackageFile === 'function') {
        const aabFile = new File([u8], packageName + '.aab', { type: 'application/octet-stream' });
        await window.__wasmanyStudio.handleIncomingPackageFile(aabFile, { autoAction: 'open' });
      }
      await refreshAccountsAndCatalog();
    } catch (err) {
      setStatus('AAB 下载或安装失败: ' + String(err.message || err), true);
    } finally {
      busyPkg = '';
      renderPlayContent();
    }
  }

  function renderPlayContent() {
    if (!winEl) return;
    const accListEl = winEl.querySelector('#playAccountsList');
    const catalogEl = winEl.querySelector('#playCatalogGrid');
    const vaultBadge = winEl.querySelector('#playVaultBadge');

    if (vaultBadge) {
      const count = (accountsState.accounts || []).length;
      vaultBadge.textContent = `🔐 AES-256-GCM 账号保险箱 · 已登录 ${count} 个账号`;
    }

    if (accListEl) {
      const accs = accountsState.accounts || [];
      if (accs.length === 0) {
        accListEl.innerHTML = `<div style="font-size:12px;color:#94a3b8;padding:8px 10px;border-radius:8px;background:rgba(15,23,42,0.45);border:1px dashed rgba(148,163,184,0.25);">尚未登录 Google Play 账号。请在下方添加 1 个或多个账号（支持同时在线与一键切换）。</div>`;
      } else {
        accListEl.innerHTML = '';
        accs.forEach((acc) => {
          const isAct = acc.id === accountsState.active_id || acc.active;
          const row = document.createElement('div');
          row.className = 'play-account-row';
          row.dataset.accountEmail = acc.email;
          row.style.cssText = `display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 12px;border-radius:10px;background:${isAct ? 'rgba(16,185,129,0.14)' : 'rgba(15,23,42,0.55)'};border:1px solid ${isAct ? 'rgba(16,185,129,0.5)' : 'rgba(148,163,184,0.2)'};`;
          row.innerHTML = `
            <div style="display:flex;align-items:center;gap:10px;min-width:0;">
              <div style="width:30px;height:30px;border-radius:50%;background:${isAct ? '#10b981' : '#334155'};color:#fff;display:flex;align-items:center;justify-content:center;font-weight:700;font-size:13px;flex-shrink:0;">
                ${(acc.email || 'G')[0].toUpperCase()}
              </div>
              <div style="min-width:0;">
                <div style="font-size:12.5px;font-weight:700;color:#f8fafc;display:flex;align-items:center;gap:6px;">
                  <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${acc.email}</span>
                  ${isAct ? '<span class="play-active-pill" style="font-size:10px;padding:1px 6px;border-radius:999px;background:#10b981;color:#022c22;font-weight:800;">当前活跃</span>' : ''}
                </div>
                <div style="font-size:11px;color:#94a3b8;">${acc.device_profile || 'pixel_8_pro'} · ${acc.locale || 'zh-CN'} · 已下载 ${acc.download_count || 0} 个 AAB</div>
              </div>
            </div>
            <div style="display:flex;gap:6px;flex-shrink:0;">
              ${!isAct ? '<button class="btn btn-sm btn-primary play-btn-switch" style="font-size:11px;padding:4px 9px;">切换为此账号</button>' : ''}
              <button class="btn btn-sm btn-ghost play-btn-remove" style="font-size:11px;padding:4px 8px;color:#fca5a5;">移除</button>
            </div>
          `;
          const swBtn = row.querySelector('.play-btn-switch');
          if (swBtn) swBtn.onclick = () => switchAccount(acc.id);
          const rmBtn = row.querySelector('.play-btn-remove');
          if (rmBtn) rmBtn.onclick = () => removeAccount(acc.id);
          accListEl.appendChild(row);
        });
      }
    }

    if (catalogEl) {
      catalogEl.innerHTML = '';
      catalogApps.forEach((app) => {
        const pkgName = app.package_name || app.packageName;
        const title = app.name || app.title || pkgName;
        const isBusy = busyPkg === pkgName;
        const card = document.createElement('div');
        card.className = 'play-app-card';
        card.dataset.pkg = pkgName;
        card.style.cssText = 'display:flex;flex-direction:column;justify-content:space-between;gap:8px;padding:11px 12px;border-radius:10px;background:rgba(15,23,42,0.62);border:1px solid rgba(148,163,184,0.2);';
        card.innerHTML = `
          <div>
            <div style="display:flex;align-items:center;justify-content:space-between;gap:6px;">
              <strong style="font-size:13px;color:#f8fafc;">${title}</strong>
              <span style="font-size:10px;padding:2px 6px;border-radius:6px;background:rgba(56,189,248,0.16);color:#38bdf8;font-weight:700;">AAB 直装</span>
            </div>
            <div style="font-size:11px;color:#64748b;font-family:var(--mono);margin-top:2px;">${pkgName}</div>
            <div style="font-size:11.5px;color:#cbd5e1;margin-top:6px;line-height:1.45;">${app.summary || ''}</div>
          </div>
          <div style="display:flex;align-items:center;justify-content:space-between;margin-top:4px;">
            <span style="font-size:10.5px;color:#94a3b8;">${app.license || 'FOSS'} · ${app.source || 'AAB'}</span>
            <button class="btn btn-sm btn-primary play-btn-install-aab" ${isBusy ? 'disabled' : ''} style="font-size:11.5px;padding:5px 10px;">
              ${isBusy ? '⏳ 下载转换中…' : '⬇ 下载 AAB 并安装'}
            </button>
          </div>
        `;
        card.querySelector('.play-btn-install-aab').onclick = () => downloadAndInstallAAB(pkgName, title);
        catalogEl.appendChild(card);
      });
    }
  }

  function ensurePlayWindow() {
    if (winEl) return winEl;
    winEl = document.createElement('div');
    winEl.id = 'osPlayStoreWindow';
    winEl.className = 'os-window os-tool-window';
    winEl.style.cssText = 'display:none;width:760px;height:600px;left:90px;top:52px;';
    winEl.innerHTML = `
      <div class="os-win-titlebar" data-drag-handle="1">
        <div class="os-win-title-group">
          <span>▶️</span>
          <span class="os-win-title">Google Play 商店 — 多账号管理与 AAB 原生直装</span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" id="btnMinPlayStore" title="Minimize">−</button>
          <button class="os-win-btn" id="btnMaxPlayStore" title="Maximize">□</button>
          <button class="os-win-btn os-win-btn-close" id="btnClosePlayStore" title="Close">&times;</button>
        </div>
      </div>
      <div class="os-tool-body" style="display:flex;flex-direction:column;gap:12px;overflow-y:auto;padding:14px;">
        <div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px;">
          <div style="font-size:12px;color:#cbd5e1;">支持同时登录多个 Google Play 账号、热切换当前身份，并拉取 <code>.aab</code> (Android App Bundle) 在浏览器内零依赖直接解析安装。</div>
          <span id="playVaultBadge" style="font-size:11px;padding:3px 8px;border-radius:999px;background:rgba(16,185,129,0.16);color:#6ee7b7;font-weight:600;">🔐 AES-256-GCM 账号保险箱</span>
        </div>

        <div id="playStatusBanner" style="display:none;font-size:12px;padding:8px 11px;border-radius:8px;border:1px solid rgba(56,189,248,0.38);line-height:1.45;"></div>

        <div id="playAccountsList" style="display:flex;flex-direction:column;gap:6px;"></div>

        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;padding:10px;border-radius:10px;background:rgba(2,6,23,0.55);border:1px solid rgba(148,163,184,0.18);">
          <input id="playEmailInput" class="ts-input" type="email" placeholder="Google 账号邮箱 (如 alice@gmail.com)" style="flex:1.2;min-width:180px;" />
          <input id="playTokenInput" class="ts-input" type="password" placeholder="AAS / OAuth2 Token (可选，留空使用开源商店通道)" style="flex:1.2;min-width:180px;" />
          <select id="playLocaleSelect" class="ts-input" style="width:105px;">
            <option value="zh-CN">zh-CN (区)</option>
            <option value="en-US">en-US (美)</option>
            <option value="ja-JP">ja-JP (日)</option>
          </select>
          <button class="btn btn-primary btn-sm" id="btnPlayAddAccount">+ 登录新账号</button>
        </div>

        <div style="display:flex;gap:8px;align-items:center;">
          <input id="playCustomPkgInput" class="ts-input" type="text" placeholder="输入包名直接下载 AAB (如 com.uberspot.a2048 或 de.markusfisch.android.binaryeye)" style="flex:1;" />
          <button class="btn btn-sm" id="btnPlayDownloadCustomAAB">⬇ 拉取 AAB 直装</button>
        </div>

        <div style="font-size:12px;font-weight:700;color:#94a3b8;margin-top:2px;">开源免费 Android 应用目录 (Google Play AAB 格式投递)</div>
        <div id="playCatalogGrid" style="display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px;"></div>
      </div>
    `;
    document.body.appendChild(winEl);

    winEl.querySelector('#btnPlayAddAccount').onclick = () => {
      const email = winEl.querySelector('#playEmailInput').value;
      const tok = winEl.querySelector('#playTokenInput').value;
      const loc = winEl.querySelector('#playLocaleSelect').value;
      loginAccount(email, tok, '', loc).then(() => {
        winEl.querySelector('#playEmailInput').value = '';
        winEl.querySelector('#playTokenInput').value = '';
      });
    };

    winEl.querySelector('#btnPlayDownloadCustomAAB').onclick = () => {
      const pkg = (winEl.querySelector('#playCustomPkgInput').value || '').trim();
      if (!pkg) {
        setStatus('请输入要下载 AAB 的 Android 包名', true);
        return;
      }
      downloadAndInstallAAB(pkg, pkg);
    };

    winEl.querySelector('#btnClosePlayStore').onclick = () => closePlayStore();
    winEl.querySelector('#btnMinPlayStore').onclick = () => {
      if (window.__wasmanyWM) window.__wasmanyWM.minimizeWindow(WIN_ID);
    };
    winEl.querySelector('#btnMaxPlayStore').onclick = () => {
      if (window.__wasmanyWM) window.__wasmanyWM.toggleMaximize(WIN_ID);
    };
    return winEl;
  }

  function openPlayStore() {
    const el = ensurePlayWindow();
    el.style.display = 'flex';
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: WIN_ID,
        el,
        title: 'Google Play (多账号 AAB)',
        kind: 'tool',
        icon: '▶️',
        defaultWidth: 760,
        defaultHeight: 600,
        onClose: () => closePlayStore(),
      });
      window.__wasmanyWM.restoreWindow(WIN_ID);
      window.__wasmanyWM.focusWindow(WIN_ID);
    }
    refreshAccountsAndCatalog();
  }

  function closePlayStore() {
    if (!winEl) return;
    winEl.style.display = 'none';
    if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow(WIN_ID);
  }

  const deskBtn = document.getElementById('deskIconPlayStore');
  if (deskBtn) deskBtn.addEventListener('click', openPlayStore);

  window.__wasmanyPlayStore = {
    open: openPlayStore,
    close: closePlayStore,
    loginAccount,
    switchAccount,
    downloadAndInstallAAB,
    getState: () => accountsState,
  };
})();
