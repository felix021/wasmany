// WasmAny Browser OS — Native Tailscale & Self-Hosted DERP / IP-DERP Manager
(function () {
  'use strict';

  const STORAGE_KEY = 'wasmany_tailscale_cfg_v1';

  const TS_I18N = {
    zh: {
      winTitle: 'Tailscale 组网与自建 DERP',
      tabStatus: '状态与节点',
      tabControl: '控制面与路由',
      tabDerp: '自建 DERP / IP-DERP',
      tabLogs: '日志',
      state_connected: '已连接',
      state_connecting: '连接中…',
      state_needs_login: '等待授权登录',
      state_disconnected: '未连接',
      state_error: '连接异常',
      btnConnect: '连接 Tailnet',
      btnDisconnect: '断开连接',
      btnRefresh: '刷新状态',
      btnSave: '保存配置',
      btnSaveApply: '保存并同步到后端',
      noBackendBanner: '当前处于纯浏览器离线模式：你可以完整编辑/导出 DERP & IP-DERP 配置；如需拉起真实 Tailscale 隧道并探测节点，请连接自建 wasmany-server 后端。',
      btnConfigBackend: '配置网络后端',
      loginBannerTitle: '需要在浏览器中完成 Tailscale / Headscale 设备授权：',
      btnOpenAuth: '打开授权登录页',
      btnCopy: '复制',
      copied: '✓ 已复制',
      lblSelfIp: '本机 Tailnet IP',
      lblEngine: '隧道引擎',
      lblSocks5: '本地 SOCKS5',
      lblDns: 'MagicDNS 后缀',
      lblBinaries: '后端组件',
      peersTitle: 'Tailnet 在线节点 (Peers)',
      noPeers: '暂无已发现节点（连接 Tailnet 后将显示在线设备与 DERP/直连路径）',
      colHost: '主机名',
      colIp: 'Tailnet IP',
      colRelay: '中继 / 直连',
      colAction: '测速',
      pingPh: '输入 Tailnet IP 或域名（如 100.64.0.1）',
      btnPing: 'Ping 测速',
      secControl: '控制服务器与认证（兼容官方 Tailscale / 自建 Headscale）',
      lblEngineMode: '运行模式',
      optAuto: '自动（优先隔离态 userspace tailscaled，回退 SOCKS5）',
      optDaemon: '托管隔离 tailscaled（--tun=userspace-networking）',
      optSocks: '外部 SOCKS5 代理（复用宿主机 tailscaled）',
      lblControlUrl: '控制面地址 ControlURL（留空使用官方，Headscale 填自建 HTTPS 地址）',
      lblAuthKey: '预授权密钥 Auth Key（可选，tskey-auth-...；留空则走浏览器登录）',
      lblHostname: '节点主机名 Hostname',
      lblTags: '通告标签 Advertise Tags（如 tag:wasmany）',
      lblSocksAddr: 'SOCKS5 监听/代理地址',
      lblExitNode: 'Exit Node 出口节点（可选 IP 或主机名）',
      secRouting: '应用流量路由策略（透明接管 /api/fetch 与 /api/net）',
      chkRouteTailnet: '自动路由 Tailnet 网段（100.64.0.0/10 与 *.ts.net）',
      chkRouteAll: '全局走 Tailscale 隧道（配合 Exit Node 代理所有 App 流量）',
      chkAcceptRoutes: '接收子网路由（--accept-routes）',
      chkAcceptDns: '启用 MagicDNS（--accept-dns）',
      chkEphemeral: '临时节点（断开自动清理）',
      chkExitLan: '允许访问局域网（--exit-node-allow-lan-access）',
      lblExtraCidrs: '额外路由网段 Extra CIDRs（逗号分隔，如 10.0.0.0/8, 192.168.10.0/24）',
      secDerpMode: 'DERP 中继模式与自建节点（完整支持 IP-DERP 必需参数）',
      derpDefault: '官方默认 DERP',
      derpAppend: '追加自建 DERP（保留官方）',
      derpCustomOnly: '仅用自建 DERP（OmitDefaultRegions: true）',
      btnAddIpDerp: '+ IP-DERP 节点',
      btnAddDomainDerp: '+ 域名 DERP 节点',
      btnAddStunOnly: '+ 仅 STUN 节点',
      btnProbeDerp: '⚡ 探测全部 DERP / STUN',
      probing: '正在探测 TLS / DERP 101 / UDP STUN…',
      noNodes: '尚未添加自建 DERP 节点。点击上方「+ IP-DERP 节点」或「+ 域名 DERP 节点」一键创建。',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: '节点名 Name',
      lblHostName: 'HostName（域名或 IP）',
      lblIPv4: 'IPv4 地址（IP-DERP 必填）',
      lblIPv6: 'IPv6 地址（可选）',
      lblDerpPort: 'DERP 端口',
      lblStunPort: 'STUN UDP 端口（-1 禁用）',
      lblCertName: 'CertName（IP-DERP 证书指纹 sha256-raw:<64位hex> 或 SNI）',
      chkInsecure: 'InsecureForTests（跳过自签证书校验）',
      chkStunOnly: 'STUNOnly（仅做 STUN 打洞）',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid（低优先级）',
      btnDelNode: '删除',
      probeResultsTitle: '实时探测结果（TLS + HTTP Upgrade: derp + RFC 5389 UDP STUN）',
      btnPinCert: '📌 填入 CertName 指纹',
      pinnedOk: '✓ 已固定指纹并关闭 InsecureForTests',
      exportTitle: '实时配置预览（可直接粘贴到 Tailscale ACL 或 Headscale derp.yaml）',
      btnCopyJson: '复制 derpMap JSON',
      btnCopyYaml: '复制 Headscale YAML',
      btnImportJson: '导入 derpMap JSON',
      importPrompt: '粘贴 Tailscale derpMap JSON（包含 Regions 字段）：',
      importOk: '✓ 已导入 DERP 配置',
      importErr: 'JSON 解析失败：',
      savedOk: '✓ 配置已保存',
      savedLocal: '✓ 已保存到本地浏览器（连接后端后将自动同步）',
      logsEmpty: '暂无 Tailscale 运行日志。',
      trayLabel: 'TS',
    },
    en: {
      winTitle: 'Tailscale & Self-Hosted DERP',
      tabStatus: 'Status & Peers',
      tabControl: 'Control & Routing',
      tabDerp: 'Custom DERP / IP-DERP',
      tabLogs: 'Logs',
      state_connected: 'Connected',
      state_connecting: 'Connecting…',
      state_needs_login: 'Needs Login',
      state_disconnected: 'Disconnected',
      state_error: 'Error',
      btnConnect: 'Connect Tailnet',
      btnDisconnect: 'Disconnect',
      btnRefresh: 'Refresh',
      btnSave: 'Save Config',
      btnSaveApply: 'Save & Sync Backend',
      noBackendBanner: 'Pure-browser offline mode: you can edit, validate, and export full DERP / IP-DERP configs locally. Connect a self-hosted wasmany-server backend to run the live Tailscale tunnel and probe DERP/STUN nodes.',
      btnConfigBackend: 'Configure Backend',
      loginBannerTitle: 'Complete Tailscale / Headscale device authorization in your browser:',
      btnOpenAuth: 'Open Login URL',
      btnCopy: 'Copy',
      copied: '✓ Copied',
      lblSelfIp: 'Tailnet IP',
      lblEngine: 'Tunnel Engine',
      lblSocks5: 'Local SOCKS5',
      lblDns: 'MagicDNS Suffix',
      lblBinaries: 'Backend Binaries',
      peersTitle: 'Tailnet Peers',
      noPeers: 'No peers yet. Connect to your Tailnet to inspect online peers and direct/DERP relay paths.',
      colHost: 'Hostname',
      colIp: 'Tailnet IP',
      colRelay: 'Relay / Direct',
      colAction: 'Ping',
      pingPh: 'Tailnet IP or hostname (e.g. 100.64.0.1)',
      btnPing: 'Ping',
      secControl: 'Control Plane & Auth (Official Tailscale or Self-Hosted Headscale)',
      lblEngineMode: 'Engine Mode',
      optAuto: 'Auto (prefer isolated userspace tailscaled, fallback SOCKS5)',
      optDaemon: 'Managed isolated tailscaled (--tun=userspace-networking)',
      optSocks: 'External SOCKS5 proxy (host tailscaled)',
      lblControlUrl: 'ControlURL (blank for official Tailscale, or self-hosted Headscale URL)',
      lblAuthKey: 'Pre-Auth Key (optional, tskey-auth-...; leave blank for interactive login)',
      lblHostname: 'Hostname',
      lblTags: 'Advertise Tags (e.g. tag:wasmany)',
      lblSocksAddr: 'SOCKS5 Bind / Proxy Address',
      lblExitNode: 'Exit Node (optional IP or hostname)',
      secRouting: 'App Traffic Routing (Transparent /api/fetch & /api/net)',
      chkRouteTailnet: 'Route Tailnet traffic (100.64.0.0/10 & *.ts.net)',
      chkRouteAll: 'Route ALL app traffic via Tailscale (Exit Node mode)',
      chkAcceptRoutes: 'Accept subnet routes (--accept-routes)',
      chkAcceptDns: 'Accept MagicDNS (--accept-dns)',
      chkEphemeral: 'Ephemeral node',
      chkExitLan: 'Allow LAN access (--exit-node-allow-lan-access)',
      lblExtraCidrs: 'Extra Routed CIDRs (comma-separated, e.g. 10.0.0.0/8, 192.168.10.0/24)',
      secDerpMode: 'DERP Relay Mode & Self-Hosted Nodes (Full IP-DERP Support)',
      derpDefault: 'Official Default DERP',
      derpAppend: 'Append Custom DERP',
      derpCustomOnly: 'Custom DERP Only (OmitDefaultRegions: true)',
      btnAddIpDerp: '+ IP-DERP Node',
      btnAddDomainDerp: '+ Domain DERP',
      btnAddStunOnly: '+ STUN-Only Node',
      btnProbeDerp: '⚡ Probe All DERP / STUN',
      probing: 'Probing TLS / DERP 101 / UDP STUN…',
      noNodes: 'No custom DERP nodes yet. Click "+ IP-DERP Node" or "+ Domain DERP" above to create one.',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: 'Node Name',
      lblHostName: 'HostName (domain or IP)',
      lblIPv4: 'IPv4 Address (required for IP-DERP)',
      lblIPv6: 'IPv6 Address (optional)',
      lblDerpPort: 'DERP Port',
      lblStunPort: 'STUN UDP Port (-1 disables)',
      lblCertName: 'CertName (IP-DERP sha256-raw:<64-hex> or SNI)',
      chkInsecure: 'InsecureForTests (skip self-signed TLS check)',
      chkStunOnly: 'STUNOnly (STUN relay only)',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: 'Remove',
      probeResultsTitle: 'Live Probe Results (TLS + HTTP Upgrade: derp + RFC 5389 UDP STUN)',
      btnPinCert: '📌 Pin CertName SHA-256',
      pinnedOk: '✓ Pinned cert fingerprint & disabled InsecureForTests',
      exportTitle: 'Live Config Export (Tailscale ACL derpMap JSON & Headscale derp.yaml)',
      btnCopyJson: 'Copy derpMap JSON',
      btnCopyYaml: 'Copy Headscale YAML',
      btnImportJson: 'Import JSON',
      importPrompt: 'Paste Tailscale derpMap JSON (with Regions object):',
      importOk: '✓ Imported DERP map',
      importErr: 'Invalid JSON: ',
      savedOk: '✓ Configuration saved',
      savedLocal: '✓ Saved locally (auto-syncs when backend connects)',
      logsEmpty: 'No Tailscale logs yet.',
      trayLabel: 'TS',
    },
  };

  const tt = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (TS_I18N[l] || TS_I18N.en)[k] || k;
  };

  function esc(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function defaultConfig() {
    return {
      enabled: false,
      engineMode: 'auto',
      controlUrl: '',
      authKey: '',
      hostname: 'wasmany-os',
      advertiseTags: '',
      acceptRoutes: true,
      acceptDns: true,
      exitNode: '',
      exitNodeAllowLan: true,
      ephemeral: false,
      socks5Addr: '127.0.0.1:1055',
      routeTailnet: true,
      extraCidrs: '',
      routeAllTraffic: false,
      derpMode: 'default',
      derpMap: {
        OmitDefaultRegions: false,
        Regions: {},
      },
    };
  }

  function loadLocalConfig() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        const def = defaultConfig();
        const merged = Object.assign(def, parsed);
        if (!merged.derpMap || typeof merged.derpMap !== 'object') {
          merged.derpMap = { OmitDefaultRegions: false, Regions: {} };
        }
        if (!merged.derpMap.Regions || typeof merged.derpMap.Regions !== 'object') {
          merged.derpMap.Regions = {};
        }
        return merged;
      }
    } catch (_) {}
    return defaultConfig();
  }

  let cfg = loadLocalConfig();
  let status = {
    state: 'disconnected',
    engine: 'none',
    error: '',
    authUrl: '',
    selfIp: '',
    selfIps: [],
    selfHostName: '',
    magicDnsSuffix: '',
    socks5Addr: '',
    hasTailscaleBin: false,
    hasDaemonBin: false,
    peers: [],
    logs: [],
  };
  let probeResults = [];
  let activeTab = 'status';
  let exportFormat = 'json';
  let noticeMsg = '';
  let noticeKind = 'info';
  let pingOutput = '';
  let localLogs = [];
  let winEl = null;
  let pollTimer = null;

  function saveLocalConfig() {
    try { localStorage.setItem(STORAGE_KEY, JSON.stringify(cfg)); } catch (_) {}
  }

  function apiURL(path) {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.apiURL === 'function') {
      return window.__wasmanyStudio.apiURL(path);
    }
    return '';
  }

  function authHeaders() {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.authHeaders === 'function') {
      return window.__wasmanyStudio.authHeaders();
    }
    return {};
  }

  function normalizeDerpMapForExport() {
    const omit = cfg.derpMode === 'custom_only';
    const regionsOut = {};
    const entries = Object.values(cfg.derpMap.Regions || {}).filter(Boolean);
    entries.sort((a, b) => Number(a.RegionID) - Number(b.RegionID));
    for (const reg of entries) {
      const rid = Math.max(900, Math.min(999, Number(reg.RegionID) || 900));
      const nodes = (reg.Nodes || []).map((n, idx) => {
        const out = {
          Name: (n.Name || `${rid}${String.fromCharCode(97 + idx)}`).trim(),
          RegionID: rid,
          HostName: (n.HostName || n.IPv4 || n.IPv6 || '').trim(),
        };
        if (n.CertName && n.CertName.trim()) out.CertName = n.CertName.trim();
        if (n.IPv4 && n.IPv4.trim()) out.IPv4 = n.IPv4.trim();
        if (n.IPv6 && n.IPv6.trim()) out.IPv6 = n.IPv6.trim();
        const dp = Number(n.DERPPort);
        if (!n.STUNOnly && dp > 0 && dp !== 443) out.DERPPort = dp;
        else if (!n.STUNOnly && dp > 0) out.DERPPort = dp;
        const sp = Number(n.STUNPort);
        if (sp === -1) out.STUNPort = -1;
        else if (sp > 0) out.STUNPort = sp;
        if (n.STUNOnly) out.STUNOnly = true;
        if (n.InsecureForTests) out.InsecureForTests = true;
        if (n.CanPort80) out.CanPort80 = true;
        return out;
      });
      const rObj = {
        RegionID: rid,
        RegionCode: (reg.RegionCode || `custom${rid}`).trim(),
        RegionName: (reg.RegionName || `Custom DERP ${rid}`).trim(),
        Nodes: nodes,
      };
      if (reg.Avoid) rObj.Avoid = true;
      regionsOut[String(rid)] = rObj;
    }
    return {
      OmitDefaultRegions: omit,
      Regions: regionsOut,
    };
  }

  function exportDerpJson() {
    return JSON.stringify({ derpMap: normalizeDerpMapForExport() }, null, 2);
  }

  function exportHeadscaleYaml() {
    const dm = normalizeDerpMapForExport();
    const lines = ['regions:'];
    const ids = Object.keys(dm.Regions).map(Number).sort((a, b) => a - b);
    if (ids.length === 0) {
      lines.push('  # Add custom DERP or IP-DERP nodes above');
    }
    for (const id of ids) {
      const reg = dm.Regions[String(id)];
      lines.push(`  ${id}:`);
      lines.push(`    regionid: ${reg.RegionID}`);
      lines.push(`    regioncode: ${JSON.stringify(reg.RegionCode)}`);
      lines.push(`    regionname: ${JSON.stringify(reg.RegionName)}`);
      if (reg.Avoid) lines.push('    avoid: true');
      lines.push('    nodes:');
      for (const n of reg.Nodes || []) {
        lines.push(`      - name: ${JSON.stringify(n.Name)}`);
        lines.push(`        regionid: ${reg.RegionID}`);
        lines.push(`        hostname: ${JSON.stringify(n.HostName)}`);
        if (n.IPv4) lines.push(`        ipv4: ${JSON.stringify(n.IPv4)}`);
        if (n.IPv6) lines.push(`        ipv6: ${JSON.stringify(n.IPv6)}`);
        if (n.DERPPort) lines.push(`        derpport: ${n.DERPPort}`);
        if (n.STUNPort) lines.push(`        stunport: ${n.STUNPort}`);
        if (n.STUNOnly) lines.push('        stunonly: true');
        if (n.CertName) lines.push(`        certname: ${JSON.stringify(n.CertName)}`);
        if (n.InsecureForTests) lines.push('        insecurefortests: true');
        if (n.CanPort80) lines.push('        canport80: true');
      }
    }
    return lines.join('\n');
  }

  function addLocalLog(msg) {
    const ts = new Date().toTimeString().slice(0, 8);
    localLogs.push(`[${ts}] ${msg}`);
    if (localLogs.length > 100) localLogs = localLogs.slice(-100);
  }

  function nextAvailableRegionID(preferred) {
    const used = new Set(Object.keys(cfg.derpMap.Regions || {}).map((k) => Number(k)));
    let id = preferred || 900;
    while (used.has(id) && id < 999) id++;
    return id;
  }

  function addPresetNode(kind) {
    if (cfg.derpMode === 'default') {
      cfg.derpMode = kind === 'ip_derp' ? 'custom_only' : 'append';
    }
    cfg.derpMap.OmitDefaultRegions = cfg.derpMode === 'custom_only';
    let rid, code, rname, node;
    if (kind === 'ip_derp') {
      rid = nextAvailableRegionID(901);
      code = `ipderp${rid - 900}`;
      rname = `Self-Hosted IP-DERP #${rid}`;
      node = {
        Name: `${rid}a`,
        RegionID: rid,
        HostName: '203.0.113.10',
        IPv4: '203.0.113.10',
        IPv6: '',
        DERPPort: 33445,
        STUNPort: 3478,
        STUNOnly: false,
        CertName: '',
        InsecureForTests: true,
        CanPort80: false,
      };
    } else if (kind === 'stun_only') {
      rid = nextAvailableRegionID(920);
      code = `stun${rid - 919}`;
      rname = `Custom STUN #${rid}`;
      node = {
        Name: `${rid}a`,
        RegionID: rid,
        HostName: 'stun.example.com',
        IPv4: '',
        IPv6: '',
        DERPPort: 0,
        STUNPort: 3478,
        STUNOnly: true,
        CertName: '',
        InsecureForTests: false,
        CanPort80: false,
      };
    } else {
      rid = nextAvailableRegionID(910);
      code = `derp${rid - 909}`;
      rname = `Custom Domain DERP #${rid}`;
      node = {
        Name: `${rid}a`,
        RegionID: rid,
        HostName: 'derp.example.com',
        IPv4: '',
        IPv6: '',
        DERPPort: 443,
        STUNPort: 3478,
        STUNOnly: false,
        CertName: '',
        InsecureForTests: false,
        CanPort80: true,
      };
    }
    cfg.derpMap.Regions[String(rid)] = {
      RegionID: rid,
      RegionCode: code,
      RegionName: rname,
      Avoid: false,
      Nodes: [node],
    };
    saveLocalConfig();
    addLocalLog(`Added ${kind} node in Region ${rid}`);
    renderWindowBody();
  }

  function updateIndicators() {
    const st = status.state || 'disconnected';
    let dotCls = 'off';
    if (st === 'connected') dotCls = 'ok';
    else if (st === 'connecting' || st === 'needs_login') dotCls = 'warn';
    else if (st === 'error') dotCls = 'err';

    const deskDot = document.getElementById('deskTailscaleDot');
    if (deskDot) deskDot.className = 'os-desk-dot ' + dotCls;

    const trayBtn = document.getElementById('btnTrayTailscale');
    if (trayBtn) {
      const ipText = status.selfIp ? ` ${status.selfIp}` : '';
      trayBtn.innerHTML = `<span class="auth-dot ${dotCls}"></span><span>${tt('trayLabel')}${esc(ipText)}</span>`;
      trayBtn.title = `Tailscale: ${tt('state_' + st)}${status.selfIp ? ' (' + status.selfIp + ')' : ''}`;
    }
  }

  async function syncStatusFromBackend(pushLocalFirst = false) {
    const url = apiURL('/api/tailscale/status');
    if (!url) {
      updateIndicators();
      return null;
    }
    try {
      if (pushLocalFirst) {
        await pushConfigToBackend(true);
      }
      const r = await fetch(url, { headers: authHeaders(), cache: 'no-store' });
      if (!r.ok) return null;
      const data = await r.json();
      status = Object.assign(status, data);
      if (data.config && !pushLocalFirst && Object.keys(cfg.derpMap.Regions || {}).length === 0 &&
          data.config.derpMap && data.config.derpMap.Regions && Object.keys(data.config.derpMap.Regions).length > 0) {
        cfg = Object.assign(cfg, data.config);
        saveLocalConfig();
      }
      updateIndicators();
      if (winEl && winEl.style.display !== 'none') renderWindowBody();
      return status;
    } catch (_) {
      return null;
    }
  }

  function buildPayloadConfig() {
    const dm = normalizeDerpMapForExport();
    return Object.assign({}, cfg, {
      derpMap: dm,
    });
  }

  async function pushConfigToBackend(silent = false) {
    saveLocalConfig();
    const url = apiURL('/api/tailscale/config');
    if (!url) {
      if (!silent) {
        noticeKind = 'ok';
        noticeMsg = tt('savedLocal');
        renderWindowBody();
      }
      return true;
    }
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify(buildPayloadConfig()),
      });
      if (!r.ok) {
        const txt = await r.text();
        noticeKind = 'err';
        noticeMsg = txt || ('HTTP ' + r.status);
        renderWindowBody();
        return false;
      }
      const data = await r.json();
      status = Object.assign(status, data);
      updateIndicators();
      if (!silent) {
        noticeKind = 'ok';
        noticeMsg = tt('savedOk');
        renderWindowBody();
      }
      return true;
    } catch (e) {
      if (!silent) {
        noticeKind = 'err';
        noticeMsg = String((e && e.message) || e);
        renderWindowBody();
      }
      return false;
    }
  }

  async function connectTailnet() {
    saveLocalConfig();
    const url = apiURL('/api/tailscale/connect');
    if (!url) {
      noticeKind = 'err';
      noticeMsg = tt('noBackendBanner');
      renderWindowBody();
      return;
    }
    status.state = 'connecting';
    noticeMsg = '';
    updateIndicators();
    renderWindowBody();
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify(buildPayloadConfig()),
      });
      if (!r.ok) {
        const txt = await r.text();
        status.state = 'error';
        status.error = txt || ('HTTP ' + r.status);
      } else {
        const data = await r.json();
        status = Object.assign(status, data);
      }
    } catch (e) {
      status.state = 'error';
      status.error = String((e && e.message) || e);
    }
    updateIndicators();
    renderWindowBody();
  }

  async function disconnectTailnet() {
    const url = apiURL('/api/tailscale/disconnect');
    if (!url) return;
    try {
      const r = await fetch(url, { method: 'POST', headers: authHeaders() });
      if (r.ok) status = Object.assign(status, await r.json());
    } catch (_) {}
    updateIndicators();
    renderWindowBody();
  }

  async function probeAllDerp() {
    const url = apiURL('/api/tailscale/probe-derp');
    if (!url) {
      noticeKind = 'err';
      noticeMsg = tt('noBackendBanner');
      renderWindowBody();
      return;
    }
    const dm = normalizeDerpMapForExport();
    if (Object.keys(dm.Regions).length === 0) {
      noticeKind = 'err';
      noticeMsg = tt('noNodes');
      renderWindowBody();
      return;
    }
    noticeKind = 'info';
    noticeMsg = tt('probing');
    renderWindowBody();
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify({ derpMap: dm }),
      });
      if (!r.ok) {
        noticeKind = 'err';
        noticeMsg = await r.text();
      } else {
        const data = await r.json();
        probeResults = Array.isArray(data.results) ? data.results : [];
        noticeKind = 'ok';
        noticeMsg = `✓ Probed ${probeResults.length} node(s)`;
        addLocalLog(`Probed ${probeResults.length} DERP/STUN node(s)`);
      }
    } catch (e) {
      noticeKind = 'err';
      noticeMsg = String((e && e.message) || e);
    }
    renderWindowBody();
  }

  async function pingTarget(target, port) {
    const url = apiURL('/api/tailscale/ping');
    if (!url || !target) return;
    pingOutput = 'Pinging ' + target + '…';
    renderWindowBody();
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify({ target: target.trim(), port: Number(port) || 0 }),
      });
      const data = await r.json();
      pingOutput = `${data.ok ? '✓' : '✗'} ${target} (${data.rttMs} ms)\n${data.output || ''}`;
    } catch (e) {
      pingOutput = '✗ ' + String((e && e.message) || e);
    }
    renderWindowBody();
  }

  function copyWithButton(text, btn) {
    const done = () => {
      if (!btn) return;
      const old = btn.textContent;
      btn.textContent = tt('copied');
      setTimeout(() => { btn.textContent = old; }, 1300);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(done).catch(done);
    } else {
      done();
    }
  }

  function renderStatusTab() {
    const hasBackend = Boolean(apiURL('/api/tailscale/status'));
    const st = status.state || 'disconnected';
    const stateLabel = tt('state_' + st) || st;
    const isConn = st === 'connected';
    const peers = Array.isArray(status.peers) ? status.peers : [];

    return `
      ${!hasBackend ? `
        <div class="ts-banner warn">
          <span>${esc(tt('noBackendBanner'))}</span>
          <button class="btn btn-sm btn-primary" data-ts-act="openBackend">${esc(tt('btnConfigBackend'))}</button>
        </div>
      ` : ''}
      ${status.authUrl ? `
        <div class="ts-banner info">
          <div style="flex:1;min-width:0;">
            <div style="font-weight:700;margin-bottom:4px;">${esc(tt('loginBannerTitle'))}</div>
            <div class="ts-mono-url">${esc(status.authUrl)}</div>
          </div>
          <div style="display:flex;gap:6px;flex-shrink:0;">
            <a class="btn btn-sm btn-primary" href="${esc(status.authUrl)}" target="_blank" rel="noopener">${esc(tt('btnOpenAuth'))}</a>
            <button class="btn btn-sm" data-ts-act="copyAuthUrl">${esc(tt('btnCopy'))}</button>
          </div>
        </div>
      ` : ''}
      ${status.error ? `<div class="ts-banner err">${esc(status.error)}</div>` : ''}

      <div class="ts-hero">
        <div class="ts-hero-left">
          <span class="ts-state-pill st-${esc(st)}"><span class="ts-dot"></span>${esc(stateLabel)}</span>
          <span class="ts-host-chip">${esc(status.selfHostName || cfg.hostname || 'wasmany-os')}</span>
        </div>
        <div class="ts-hero-actions">
          ${isConn
            ? `<button class="btn btn-sm btn-danger" data-ts-act="disconnect">${esc(tt('btnDisconnect'))}</button>`
            : `<button class="btn btn-sm btn-primary" data-ts-act="connect">${esc(tt('btnConnect'))}</button>`}
          <button class="btn btn-sm" data-ts-act="refresh">${esc(tt('btnRefresh'))}</button>
        </div>
      </div>

      <div class="ts-kv-grid">
        <div class="ts-kv-card"><span>${esc(tt('lblSelfIp'))}</span><code>${esc((status.selfIps && status.selfIps.length ? status.selfIps.join(', ') : status.selfIp) || '—')}</code></div>
        <div class="ts-kv-card"><span>${esc(tt('lblEngine'))}</span><code>${esc(status.engine || cfg.engineMode || 'auto')}</code></div>
        <div class="ts-kv-card"><span>${esc(tt('lblSocks5'))}</span><code>${esc(status.socks5Addr || cfg.socks5Addr || '—')}</code></div>
        <div class="ts-kv-card"><span>${esc(tt('lblDns'))}</span><code>${esc(status.magicDnsSuffix || '—')}</code></div>
        <div class="ts-kv-card"><span>${esc(tt('lblBinaries'))}</span><code>tailscale:${status.hasTailscaleBin ? '✓' : '✗'} · tailscaled:${status.hasDaemonBin ? '✓' : '✗'}</code></div>
        <div class="ts-kv-card"><span>DERP Mode</span><code>${esc(cfg.derpMode)} (${Object.keys(cfg.derpMap.Regions || {}).length})</code></div>
      </div>

      <div class="ts-section-head">
        <strong>${esc(tt('peersTitle'))} (${peers.length})</strong>
        <div style="display:flex;gap:6px;align-items:center;">
          <input class="ts-input sm" id="tsPingTarget" placeholder="${esc(tt('pingPh'))}" style="width:210px;" />
          <button class="btn btn-sm" data-ts-act="pingManual">${esc(tt('btnPing'))}</button>
        </div>
      </div>
      ${pingOutput ? `<pre class="ts-code-box" style="max-height:74px;">${esc(pingOutput)}</pre>` : ''}

      <div class="ts-peers-wrap">
        ${peers.length === 0
          ? `<div class="ts-empty">${esc(tt('noPeers'))}</div>`
          : `<table class="ts-table">
              <thead><tr><th>${esc(tt('colHost'))}</th><th>${esc(tt('colIp'))}</th><th>${esc(tt('colRelay'))}</th><th>${esc(tt('colAction'))}</th></tr></thead>
              <tbody>
                ${peers.map((p) => {
                  const ip = (p.tailscaleIps && p.tailscaleIps[0]) || '';
                  const pathStr = p.curAddr ? `direct ${p.curAddr}` : (p.relay ? `derp(${p.relay})` : '—');
                  return `<tr>
                    <td><span class="ts-online-dot ${p.online ? 'on' : 'off'}"></span>${esc(p.hostName || p.dnsName || p.id)} <span class="ts-dim">${esc(p.os || '')}</span></td>
                    <td><code>${esc(ip)}</code></td>
                    <td><code>${esc(pathStr)}</code></td>
                    <td><button class="btn btn-sm" data-ts-ping="${esc(ip || p.hostName)}">Ping</button></td>
                  </tr>`;
                }).join('')}
              </tbody>
            </table>`}
      </div>
    `;
  }

  function renderControlTab() {
    return `
      <div class="ts-card">
        <div class="ts-card-title">${esc(tt('secControl'))}</div>
        <div class="ts-form-grid">
          <label class="ts-field full">
            <span>${esc(tt('lblEngineMode'))}</span>
            <select class="ts-input" data-ts-field="engineMode">
              <option value="auto" ${cfg.engineMode === 'auto' ? 'selected' : ''}>${esc(tt('optAuto'))}</option>
              <option value="tailscaled" ${cfg.engineMode === 'tailscaled' ? 'selected' : ''}>${esc(tt('optDaemon'))}</option>
              <option value="socks5" ${cfg.engineMode === 'socks5' ? 'selected' : ''}>${esc(tt('optSocks'))}</option>
            </select>
          </label>
          <label class="ts-field full">
            <span>${esc(tt('lblControlUrl'))}</span>
            <input class="ts-input" type="url" data-ts-field="controlUrl" value="${esc(cfg.controlUrl)}" placeholder="https://controlplane.tailscale.com or https://headscale.example.com" />
          </label>
          <label class="ts-field full">
            <span>${esc(tt('lblAuthKey'))}</span>
            <input class="ts-input" type="password" data-ts-field="authKey" value="${esc(cfg.authKey)}" placeholder="tskey-auth-..." />
          </label>
          <label class="ts-field">
            <span>${esc(tt('lblHostname'))}</span>
            <input class="ts-input" type="text" data-ts-field="hostname" value="${esc(cfg.hostname)}" placeholder="wasmany-os" />
          </label>
          <label class="ts-field">
            <span>${esc(tt('lblTags'))}</span>
            <input class="ts-input" type="text" data-ts-field="advertiseTags" value="${esc(cfg.advertiseTags)}" placeholder="tag:wasmany" />
          </label>
          <label class="ts-field">
            <span>${esc(tt('lblSocksAddr'))}</span>
            <input class="ts-input" type="text" data-ts-field="socks5Addr" value="${esc(cfg.socks5Addr)}" placeholder="127.0.0.1:1055" />
          </label>
          <label class="ts-field">
            <span>${esc(tt('lblExitNode'))}</span>
            <input class="ts-input" type="text" data-ts-field="exitNode" value="${esc(cfg.exitNode)}" placeholder="100.x.y.z or exit-node-name" />
          </label>
        </div>
      </div>

      <div class="ts-card">
        <div class="ts-card-title">${esc(tt('secRouting'))}</div>
        <div class="ts-check-grid">
          <label class="ts-check"><input type="checkbox" data-ts-bool="routeTailnet" ${cfg.routeTailnet ? 'checked' : ''} /><span>${esc(tt('chkRouteTailnet'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="routeAllTraffic" ${cfg.routeAllTraffic ? 'checked' : ''} /><span>${esc(tt('chkRouteAll'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="acceptRoutes" ${cfg.acceptRoutes ? 'checked' : ''} /><span>${esc(tt('chkAcceptRoutes'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="acceptDns" ${cfg.acceptDns ? 'checked' : ''} /><span>${esc(tt('chkAcceptDns'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="ephemeral" ${cfg.ephemeral ? 'checked' : ''} /><span>${esc(tt('chkEphemeral'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="exitNodeAllowLan" ${cfg.exitNodeAllowLan ? 'checked' : ''} /><span>${esc(tt('chkExitLan'))}</span></label>
        </div>
        <label class="ts-field full" style="margin-top:8px;">
          <span>${esc(tt('lblExtraCidrs'))}</span>
          <input class="ts-input" type="text" data-ts-field="extraCidrs" value="${esc(cfg.extraCidrs)}" placeholder="10.0.0.0/8, 172.16.0.0/12" />
        </label>
      </div>

      <div style="display:flex;gap:8px;justify-content:flex-end;">
        <button class="btn btn-sm btn-primary" data-ts-act="saveConfig">${esc(tt('btnSaveApply'))}</button>
        <button class="btn btn-sm" data-ts-act="connect">${esc(tt('btnConnect'))}</button>
      </div>
    `;
  }

  function renderDerpTab() {
    const regions = Object.entries(cfg.derpMap.Regions || {})
      .filter(([, v]) => Boolean(v))
      .sort((a, b) => Number(a[1].RegionID) - Number(b[1].RegionID));

    const exportText = exportFormat === 'yaml' ? exportHeadscaleYaml() : exportDerpJson();

    return `
      <div class="ts-card">
        <div class="ts-card-title">${esc(tt('secDerpMode'))}</div>
        <div class="ts-mode-row">
          <button class="ts-mode-chip ${cfg.derpMode === 'default' ? 'active' : ''}" data-ts-derpmode="default">${esc(tt('derpDefault'))}</button>
          <button class="ts-mode-chip ${cfg.derpMode === 'append' ? 'active' : ''}" data-ts-derpmode="append">${esc(tt('derpAppend'))}</button>
          <button class="ts-mode-chip ${cfg.derpMode === 'custom_only' ? 'active' : ''}" data-ts-derpmode="custom_only">${esc(tt('derpCustomOnly'))}</button>
        </div>
        <div class="ts-preset-row">
          <button class="btn btn-sm btn-primary" data-ts-preset="ip_derp">${esc(tt('btnAddIpDerp'))}</button>
          <button class="btn btn-sm" data-ts-preset="domain_derp">${esc(tt('btnAddDomainDerp'))}</button>
          <button class="btn btn-sm" data-ts-preset="stun_only">${esc(tt('btnAddStunOnly'))}</button>
          <button class="btn btn-sm" data-ts-act="probeDerp" style="margin-left:auto;">${esc(tt('btnProbeDerp'))}</button>
          <button class="btn btn-sm btn-primary" data-ts-act="saveConfig">${esc(tt('btnSave'))}</button>
        </div>
      </div>

      ${regions.length === 0 ? `<div class="ts-empty">${esc(tt('noNodes'))}</div>` : regions.map(([rKey, reg]) => {
        const node = (reg.Nodes && reg.Nodes[0]) || { Name: `${reg.RegionID}a`, RegionID: reg.RegionID };
        return `
          <div class="ts-node-card" data-rkey="${esc(rKey)}">
            <div class="ts-node-head">
              <strong>Region #${esc(reg.RegionID)} · ${esc(reg.RegionCode || 'custom')} (${esc(node.Name || '')})</strong>
              <div style="display:flex;gap:8px;align-items:center;">
                <label class="ts-inline-chk"><input type="checkbox" data-reg-bool="Avoid" ${reg.Avoid ? 'checked' : ''} /><span>${esc(tt('chkAvoid'))}</span></label>
                <button class="btn btn-sm btn-danger" data-ts-delreg="${esc(rKey)}">${esc(tt('btnDelNode'))}</button>
              </div>
            </div>
            <div class="ts-form-grid three">
              <label class="ts-field"><span>${esc(tt('lblRegionId'))}</span><input class="ts-input sm" type="number" min="900" max="999" data-reg-num="RegionID" value="${esc(reg.RegionID)}" /></label>
              <label class="ts-field"><span>${esc(tt('lblRegionCode'))}</span><input class="ts-input sm" type="text" data-reg-str="RegionCode" value="${esc(reg.RegionCode || '')}" /></label>
              <label class="ts-field"><span>${esc(tt('lblRegionName'))}</span><input class="ts-input sm" type="text" data-reg-str="RegionName" value="${esc(reg.RegionName || '')}" /></label>
              <label class="ts-field"><span>${esc(tt('lblNodeName'))}</span><input class="ts-input sm" type="text" data-node-str="Name" value="${esc(node.Name || '')}" /></label>
              <label class="ts-field"><span>${esc(tt('lblHostName'))}</span><input class="ts-input sm" type="text" data-node-str="HostName" value="${esc(node.HostName || '')}" placeholder="203.0.113.10 or derp.example.com" /></label>
              <label class="ts-field"><span>${esc(tt('lblIPv4'))}</span><input class="ts-input sm" type="text" data-node-str="IPv4" value="${esc(node.IPv4 || '')}" placeholder="203.0.113.10" /></label>
              <label class="ts-field"><span>${esc(tt('lblIPv6'))}</span><input class="ts-input sm" type="text" data-node-str="IPv6" value="${esc(node.IPv6 || '')}" placeholder="optional" /></label>
              <label class="ts-field"><span>${esc(tt('lblDerpPort'))}</span><input class="ts-input sm" type="number" min="0" max="65535" data-node-num="DERPPort" value="${esc(node.DERPPort != null ? node.DERPPort : 443)}" /></label>
              <label class="ts-field"><span>${esc(tt('lblStunPort'))}</span><input class="ts-input sm" type="number" min="-1" max="65535" data-node-num="STUNPort" value="${esc(node.STUNPort != null ? node.STUNPort : 3478)}" /></label>
              <label class="ts-field full3"><span>${esc(tt('lblCertName'))}</span><input class="ts-input sm" type="text" data-node-str="CertName" value="${esc(node.CertName || '')}" placeholder="sha256-raw:<64-hex-sha256> or custom SNI" /></label>
            </div>
            <div class="ts-node-flags">
              <label class="ts-inline-chk"><input type="checkbox" data-node-bool="InsecureForTests" ${node.InsecureForTests ? 'checked' : ''} /><span>${esc(tt('chkInsecure'))}</span></label>
              <label class="ts-inline-chk"><input type="checkbox" data-node-bool="STUNOnly" ${node.STUNOnly ? 'checked' : ''} /><span>${esc(tt('chkStunOnly'))}</span></label>
              <label class="ts-inline-chk"><input type="checkbox" data-node-bool="CanPort80" ${node.CanPort80 ? 'checked' : ''} /><span>${esc(tt('chkCanPort80'))}</span></label>
            </div>
          </div>
        `;
      }).join('')}

      ${probeResults.length > 0 ? `
        <div class="ts-card">
          <div class="ts-card-title">${esc(tt('probeResultsTitle'))}</div>
          <div style="display:flex;flex-direction:column;gap:8px;">
            ${probeResults.map((pr) => `
              <div class="ts-probe-row">
                <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;">
                  <strong>#${pr.regionId} ${esc(pr.nodeName)} (${esc(pr.targetAddr)})</strong>
                  <div style="display:flex;gap:6px;flex-wrap:wrap;">
                    <span class="ts-badge ${pr.derpOk ? 'ok' : 'err'}">DERP ${pr.derpOk ? `101 OK · ${pr.derpRttMs}ms` : esc(pr.derpError || pr.derpStatus || 'FAIL')}</span>
                    <span class="ts-badge ${pr.stunOk ? 'ok' : 'warn'}">STUN ${pr.stunOk ? `OK · ${pr.stunRttMs}ms (${esc(pr.stunMapped || '')})` : esc(pr.stunError || 'SKIP')}</span>
                  </div>
                </div>
                ${pr.certSha256 ? `
                  <div style="display:flex;align-items:center;gap:8px;margin-top:6px;flex-wrap:wrap;">
                    <code style="font-size:10.5px;color:#7dd3fc;word-break:break-all;flex:1;">sha256-raw:${esc(pr.certSha256)}</code>
                    <button class="btn btn-sm" data-ts-pincert="${esc(pr.regionId)}|${esc(pr.certSha256)}">${esc(tt('btnPinCert'))}</button>
                  </div>
                ` : ''}
              </div>
            `).join('')}
          </div>
        </div>
      ` : ''}

      <div class="ts-card">
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:8px;">
          <div class="ts-card-title" style="margin:0;">${esc(tt('exportTitle'))}</div>
          <div style="display:flex;gap:6px;flex-wrap:wrap;">
            <button class="btn btn-sm ${exportFormat === 'json' ? 'btn-primary' : ''}" data-ts-expfmt="json">derpMap JSON</button>
            <button class="btn btn-sm ${exportFormat === 'yaml' ? 'btn-primary' : ''}" data-ts-expfmt="yaml">Headscale YAML</button>
            <button class="btn btn-sm" data-ts-act="copyExport">${esc(exportFormat === 'yaml' ? tt('btnCopyYaml') : tt('btnCopyJson'))}</button>
            <button class="btn btn-sm" data-ts-act="importJson">${esc(tt('btnImportJson'))}</button>
          </div>
        </div>
        <pre class="ts-code-box" id="tsExportPreview">${esc(exportText)}</pre>
      </div>
    `;
  }

  function renderLogsTab() {
    const all = [...(status.logs || []), ...localLogs];
    return `
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
        <strong>Tailscale & DERP Logs (${all.length})</strong>
        <div style="display:flex;gap:6px;">
          <button class="btn btn-sm" data-ts-act="refresh">${esc(tt('btnRefresh'))}</button>
          <button class="btn btn-sm" data-ts-act="copyLogs">${esc(tt('btnCopy'))}</button>
        </div>
      </div>
      <pre class="ts-code-box" style="flex:1;min-height:360px;max-height:none;">${esc(all.length ? all.join('\n') : tt('logsEmpty'))}</pre>
    `;
  }

  function bindBodyEvents(body) {
    body.querySelectorAll('[data-ts-tab]').forEach((btn) => {
      btn.onclick = () => {
        activeTab = btn.dataset.tsTab;
        renderWindowBody();
      };
    });

    body.querySelectorAll('[data-ts-act]').forEach((btn) => {
      btn.onclick = async () => {
        const act = btn.dataset.tsAct;
        if (act === 'connect') await connectTailnet();
        else if (act === 'disconnect') await disconnectTailnet();
        else if (act === 'refresh') await syncStatusFromBackend(false);
        else if (act === 'saveConfig') await pushConfigToBackend(false);
        else if (act === 'probeDerp') await probeAllDerp();
        else if (act === 'openBackend') {
          if (window.__wasmanyStudio && window.__wasmanyStudio.openBackendModal) {
            window.__wasmanyStudio.openBackendModal();
          }
        } else if (act === 'copyAuthUrl') {
          copyWithButton(status.authUrl || '', btn);
        } else if (act === 'copyExport') {
          const txt = exportFormat === 'yaml' ? exportHeadscaleYaml() : exportDerpJson();
          copyWithButton(txt, btn);
        } else if (act === 'copyLogs') {
          copyWithButton([...(status.logs || []), ...localLogs].join('\n'), btn);
        } else if (act === 'pingManual') {
          const inp = body.querySelector('#tsPingTarget');
          if (inp && inp.value.trim()) await pingTarget(inp.value.trim(), 0);
        } else if (act === 'importJson') {
          const raw = prompt(tt('importPrompt'), exportDerpJson());
          if (!raw) return;
          try {
            const parsed = JSON.parse(raw);
            const dm = parsed.derpMap || parsed;
            if (!dm || !dm.Regions || typeof dm.Regions !== 'object') {
              throw new Error('Missing Regions object');
            }
            cfg.derpMap = { OmitDefaultRegions: !!dm.OmitDefaultRegions, Regions: dm.Regions };
            cfg.derpMode = dm.OmitDefaultRegions ? 'custom_only' : 'append';
            saveLocalConfig();
            noticeKind = 'ok';
            noticeMsg = tt('importOk');
            renderWindowBody();
          } catch (e) {
            noticeKind = 'err';
            noticeMsg = tt('importErr') + ((e && e.message) || e);
            renderWindowBody();
          }
        }
      };
    });

    body.querySelectorAll('[data-ts-ping]').forEach((btn) => {
      btn.onclick = () => pingTarget(btn.dataset.tsPing, 0);
    });

    body.querySelectorAll('[data-ts-field]').forEach((el) => {
      const k = el.dataset.tsField;
      el.onchange = el.oninput = () => {
        cfg[k] = el.value;
        saveLocalConfig();
      };
    });

    body.querySelectorAll('[data-ts-bool]').forEach((el) => {
      const k = el.dataset.tsBool;
      el.onchange = () => {
        cfg[k] = !!el.checked;
        saveLocalConfig();
      };
    });

    body.querySelectorAll('[data-ts-derpmode]').forEach((btn) => {
      btn.onclick = () => {
        cfg.derpMode = btn.dataset.tsDerpmode;
        cfg.derpMap.OmitDefaultRegions = cfg.derpMode === 'custom_only';
        saveLocalConfig();
        renderWindowBody();
      };
    });

    body.querySelectorAll('[data-ts-preset]').forEach((btn) => {
      btn.onclick = () => addPresetNode(btn.dataset.tsPreset);
    });

    body.querySelectorAll('[data-ts-expfmt]').forEach((btn) => {
      btn.onclick = () => {
        exportFormat = btn.dataset.tsExpfmt;
        renderWindowBody();
      };
    });

    body.querySelectorAll('[data-ts-delreg]').forEach((btn) => {
      btn.onclick = () => {
        delete cfg.derpMap.Regions[btn.dataset.tsDelreg];
        saveLocalConfig();
        renderWindowBody();
      };
    });

    body.querySelectorAll('[data-ts-pincert]').forEach((btn) => {
      btn.onclick = () => {
        const [rid, sha] = (btn.dataset.tsPincert || '').split('|');
        const reg = cfg.derpMap.Regions[String(rid)];
        if (reg && reg.Nodes && reg.Nodes[0] && sha) {
          reg.Nodes[0].CertName = 'sha256-raw:' + sha;
          reg.Nodes[0].InsecureForTests = false;
          saveLocalConfig();
          noticeKind = 'ok';
          noticeMsg = tt('pinnedOk');
          renderWindowBody();
        }
      };
    });

    // Live per-node DERP parameter editors
    const refreshExportOnly = () => {
      const pre = body.querySelector('#tsExportPreview');
      if (pre) pre.textContent = exportFormat === 'yaml' ? exportHeadscaleYaml() : exportDerpJson();
    };
    body.querySelectorAll('.ts-node-card').forEach((card) => {
      const rKey = card.dataset.rkey;
      const getReg = () => cfg.derpMap.Regions[rKey];
      const getNode = () => {
        const reg = getReg();
        if (!reg) return null;
        if (!reg.Nodes || !reg.Nodes.length) reg.Nodes = [{ Name: `${reg.RegionID}a`, RegionID: reg.RegionID }];
        return reg.Nodes[0];
      };
      card.querySelectorAll('[data-reg-str]').forEach((inp) => {
        inp.oninput = () => {
          const reg = getReg();
          if (reg) { reg[inp.dataset.regStr] = inp.value; saveLocalConfig(); refreshExportOnly(); }
        };
      });
      card.querySelectorAll('[data-reg-num]').forEach((inp) => {
        inp.onchange = () => {
          const reg = getReg();
          if (!reg) return;
          const nextId = Math.max(900, Math.min(999, Number(inp.value) || 900));
          if (String(nextId) !== rKey) {
            delete cfg.derpMap.Regions[rKey];
            reg.RegionID = nextId;
            if (reg.Nodes && reg.Nodes[0]) reg.Nodes[0].RegionID = nextId;
            cfg.derpMap.Regions[String(nextId)] = reg;
            saveLocalConfig();
            renderWindowBody();
          }
        };
      });
      card.querySelectorAll('[data-reg-bool]').forEach((inp) => {
        inp.onchange = () => {
          const reg = getReg();
          if (reg) { reg[inp.dataset.regBool] = !!inp.checked; saveLocalConfig(); refreshExportOnly(); }
        };
      });
      card.querySelectorAll('[data-node-str]').forEach((inp) => {
        inp.oninput = () => {
          const node = getNode();
          if (node) { node[inp.dataset.nodeStr] = inp.value; saveLocalConfig(); refreshExportOnly(); }
        };
      });
      card.querySelectorAll('[data-node-num]').forEach((inp) => {
        inp.oninput = () => {
          const node = getNode();
          if (node) { node[inp.dataset.nodeNum] = Number(inp.value) || 0; saveLocalConfig(); refreshExportOnly(); }
        };
      });
      card.querySelectorAll('[data-node-bool]').forEach((inp) => {
        inp.onchange = () => {
          const node = getNode();
          if (node) { node[inp.dataset.nodeBool] = !!inp.checked; saveLocalConfig(); refreshExportOnly(); }
        };
      });
    });
  }

  function renderWindowBody() {
    if (!winEl) return;
    const titleEl = winEl.querySelector('[data-ts="title"]');
    if (titleEl) titleEl.textContent = tt('winTitle');
    if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('os-tailscale', tt('winTitle'), 'tool');
    const body = winEl.querySelector('[data-ts="body"]');
    if (!body) return;

    let tabHtml = '';
    if (activeTab === 'status') tabHtml = renderStatusTab();
    else if (activeTab === 'control') tabHtml = renderControlTab();
    else if (activeTab === 'derp') tabHtml = renderDerpTab();
    else tabHtml = renderLogsTab();

    body.innerHTML = `
      <div class="ts-tabs">
        <button class="ts-tab ${activeTab === 'status' ? 'active' : ''}" data-ts-tab="status">${esc(tt('tabStatus'))}</button>
        <button class="ts-tab ${activeTab === 'control' ? 'active' : ''}" data-ts-tab="control">${esc(tt('tabControl'))}</button>
        <button class="ts-tab ${activeTab === 'derp' ? 'active' : ''}" data-ts-tab="derp">${esc(tt('tabDerp'))}</button>
        <button class="ts-tab ${activeTab === 'logs' ? 'active' : ''}" data-ts-tab="logs">${esc(tt('tabLogs'))}</button>
      </div>
      ${noticeMsg ? `<div class="ts-notice ${esc(noticeKind)}">${esc(noticeMsg)}</div>` : ''}
      <div class="ts-content">${tabHtml}</div>
    `;
    bindBodyEvents(body);
  }

  function ensureWindow() {
    if (winEl && document.body.contains(winEl)) return winEl;
    const grid = document.getElementById('devicesGrid');
    if (!grid) return null;
    const el = document.createElement('div');
    el.className = 'os-window os-tool-window os-tailscale-window';
    el.id = 'osTailscaleWindow';
    el.innerHTML = `
      <div class="os-win-titlebar" data-drag-handle="1">
        <div class="os-win-title-group">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="currentColor" style="color:#38bdf8;flex-shrink:0;" aria-hidden="true">
            <circle cx="5" cy="5" r="2.2" opacity="0.45"/><circle cx="12" cy="5" r="2.2" opacity="0.45"/><circle cx="19" cy="5" r="2.2" opacity="0.45"/>
            <circle cx="5" cy="12" r="2.2"/><circle cx="12" cy="12" r="2.2"/><circle cx="19" cy="12" r="2.2"/>
            <circle cx="5" cy="19" r="2.2" opacity="0.45"/><circle cx="12" cy="19" r="2.2"/><circle cx="19" cy="19" r="2.2" opacity="0.45"/>
          </svg>
          <span class="os-win-title" data-ts="title">Tailscale</span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-ts-win="min" title="Minimize">−</button>
          <button class="os-win-btn" data-ts-win="max" title="Maximize">□</button>
          <button class="os-win-btn os-win-btn-close" data-ts-win="close" title="Close">&times;</button>
        </div>
      </div>
      <div class="ts-shell" data-ts="body"></div>
    `;
    grid.appendChild(el);
    winEl = el;
    el.querySelector('[data-ts-win="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-tailscale');
    el.querySelector('[data-ts-win="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-tailscale');
    el.querySelector('[data-ts-win="close"]').onclick = () => close();

    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: 'os-tailscale',
        el,
        title: tt('winTitle'),
        platform: 'tool',
        width: 790,
        height: Math.min(680, Math.max(460, window.innerHeight - 86)),
        minWidth: 520,
        minHeight: 420,
        x: Math.max(110, Math.round((window.innerWidth - 790) / 2)),
        y: Math.max(18, Math.round((window.innerHeight - Math.min(680, window.innerHeight - 86) - 52) / 2)),
      });
    }
    return el;
  }

  function open(tab) {
    if (tab) activeTab = tab;
    ensureWindow();
    if (!winEl) return;
    winEl.style.display = 'flex';
    if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('os-tailscale');
    renderWindowBody();
    syncStatusFromBackend(false);
    if (!pollTimer) {
      pollTimer = setInterval(() => {
        if (winEl && winEl.style.display !== 'none' && (status.state === 'connecting' || status.state === 'needs_login' || status.state === 'connected')) {
          syncStatusFromBackend(false);
        }
      }, 4000);
    }
  }

  function close() {
    if (winEl) {
      winEl.style.display = 'none';
      if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow('os-tailscale');
      winEl.remove();
      winEl = null;
    }
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
  }

  function toggle() {
    if (winEl && winEl.style.display !== 'none') close();
    else open();
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => {
      updateIndicators();
      if (winEl) renderWindowBody();
    });
  }

  // Initial background status probe once backend detection finishes
  setTimeout(() => { syncStatusFromBackend(false); }, 1200);

  window.__wasmanyTailscale = {
    open,
    close,
    toggle,
    getConfig: () => JSON.parse(JSON.stringify(cfg)),
    setConfig: (next) => {
      cfg = Object.assign(defaultConfig(), next || {});
      saveLocalConfig();
      if (winEl) renderWindowBody();
    },
    getStatus: () => JSON.parse(JSON.stringify(status)),
    addPresetNode,
    exportDerpJson,
    exportHeadscaleYaml,
    syncStatus: () => syncStatusFromBackend(false),
  };
})();
