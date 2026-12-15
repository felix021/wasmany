// WasmAny Browser OS — Native Tailscale & Self-Hosted DERP / IP-DERP Manager
// Default: ultra-clean 1-screen Quick Connect (Official Tailscale + optional Custom DERP URL).
// Collapsible Advanced panel exposes full multi-node DERP/IP-DERP, routing, engine & logs.
(function () {
  'use strict';

  const STORAGE_KEY = 'wasmany_tailscale_cfg_v2';

  const TS_I18N = {
    zh: {
      winTitle: 'Tailscale 组网',
      state_connected: '已连接',
      state_connecting: '连接中…',
      state_needs_login: '等待网页审批',
      state_disconnected: '未连接',
      state_error: '连接异常',
      btnConnect: '开始连接',
      btnDisconnect: '断开连接',
      btnRefresh: '刷新',
      btnSave: '保存',
      noBackendBanner: '当前为纯前端离线模式，可先配置/导出 DERP；如需发起真实 Tailscale 连接与节点探测，请先连接自建 wasmany-server 后端。',
      btnConfigBackend: '配置网络后端',
      loginBannerTitle: '请点击下方链接完成设备登录 / 审批授权（通过后将自动连接）：',
      btnOpenAuth: '打开审批授权页 →',
      btnCopy: '复制',
      copied: '✓ 已复制',
      lblNetwork: '接入控制面',
      netOfficial: '官方 Tailscale（默认）',
      netHeadscale: '自建 Headscale',
      lblHeadscaleUrl: 'Headscale 地址',
      lblCustomDerp: '自建 DERP 地址（可选，支持域名或 IP:端口，逗号分隔多个）',
      phCustomDerp: '例如 https://derp.example.com:6443 或 https://203.0.113.10:33445',
      chkOnlyCustomDerp: '仅用自建 DERP（跳过官方）',
      btnProbe: '⚡ 探测',
      probing: '正在探测 DERP 101 / UDP STUN…',
      btnCopyAcl: '复制 ACL derpMap',
      aclLink: 'Tailscale ACL 控制台 →',
      aclHint: '官方 Tailscale 需将此 derpMap 粘贴到 ACL 生效；Headscale 请在高级设置复制 derp.yaml。',
      lblHostname: '设备名称',
      lblAuthKey: 'Auth Key（可选，留空走网页审批）',
      phAuthKey: '留空即弹出网页授权链接',
      peersTitle: '在线节点 (Peers)',
      noPeers: '已连接，暂未发现其他在线节点。',
      colHost: '设备',
      colIp: 'Tailnet IP',
      colRelay: '路径',
      colAction: '测速',
      advExpand: '展开高级设置（多节点 DERP / IP-DERP 证书指纹 / Exit Node / 子网路由 / 日志）',
      advCollapse: '收起高级设置',
      tabDerp: '多节点 DERP / IP-DERP',
      tabRouting: '引擎与路由策略',
      tabLogs: '日志与 Ping',
      derpDefault: '官方默认 DERP',
      derpAppend: '追加自建 DERP',
      derpCustomOnly: '仅用自建 DERP (OmitDefaultRegions)',
      btnAddIpDerp: '+ IP-DERP 节点',
      btnAddDomainDerp: '+ 域名 DERP',
      btnAddStunOnly: '+ 仅 STUN',
      noNodes: '尚未配置自定义 DERP 节点。可在上方快速输入 DERP 地址，或点击预设按钮添加。',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: '节点名 Name',
      lblHostName: 'HostName',
      lblIPv4: 'IPv4 (IP-DERP)',
      lblIPv6: 'IPv6 (可选)',
      lblDerpPort: 'DERP 端口',
      lblStunPort: 'STUN UDP (-1禁用)',
      lblCertName: 'CertName（IP-DERP 证书指纹 sha256-raw:<64-hex> 或 SNI）',
      chkInsecure: 'InsecureForTests（跳过自签证书校验）',
      chkStunOnly: 'STUNOnly',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: '删除',
      btnPinCert: '📌 固定此证书指纹',
      pinnedOk: '✓ 已写入 CertName 并关闭 InsecureForTests',
      exportTitle: '配置导出 / 导入',
      btnCopyJson: '复制 derpMap JSON',
      btnCopyYaml: '复制 Headscale YAML',
      btnImportJson: '导入 JSON',
      importPrompt: '粘贴 Tailscale derpMap JSON（包含 Regions 字段）：',
      importOk: '✓ 已导入 DERP 配置',
      importErr: 'JSON 解析失败：',
      lblEngineMode: '隧道引擎模式',
      optAuto: '自动（优先隔离态 userspace tailscaled）',
      optDaemon: '托管 userspace tailscaled',
      optSocks: '复用外部 SOCKS5 代理',
      lblSocksAddr: 'SOCKS5 地址',
      lblTags: '通告标签 Advertise Tags',
      lblExitNode: 'Exit Node 出口节点',
      chkRouteTailnet: '自动路由 Tailnet（100.64.0.0/10 & *.ts.net）',
      chkRouteAll: '全局流量走 Tailscale（Exit Node 模式）',
      chkAcceptRoutes: '接收子网路由（--accept-routes）',
      chkAcceptDns: '启用 MagicDNS（--accept-dns）',
      chkEphemeral: '临时节点（Ephemeral）',
      chkExitLan: '允许局域网访问',
      lblExtraCidrs: '额外路由网段 Extra CIDRs（逗号分隔）',
      pingPh: '输入 Tailnet IP 或主机名',
      btnPing: 'Ping',
      savedOk: '✓ 配置已同步到后端',
      savedLocal: '✓ 已保存在本地浏览器',
      logsEmpty: '暂无日志。',
      trayLabel: 'TS',
    },
    en: {
      winTitle: 'Tailscale',
      state_connected: 'Connected',
      state_connecting: 'Connecting…',
      state_needs_login: 'Awaiting Approval',
      state_disconnected: 'Disconnected',
      state_error: 'Error',
      btnConnect: 'Connect',
      btnDisconnect: 'Disconnect',
      btnRefresh: 'Refresh',
      btnSave: 'Save',
      noBackendBanner: 'Pure-browser offline mode: you can configure and export DERP configs locally. Connect a self-hosted wasmany-server backend to establish a live Tailscale tunnel and probe nodes.',
      btnConfigBackend: 'Configure Backend',
      loginBannerTitle: 'Open the authorization link below to approve this device (connects automatically once approved):',
      btnOpenAuth: 'Open Approval URL →',
      btnCopy: 'Copy',
      copied: '✓ Copied',
      lblNetwork: 'Control Server',
      netOfficial: 'Official Tailscale (Default)',
      netHeadscale: 'Self-Hosted Headscale',
      lblHeadscaleUrl: 'Headscale URL',
      lblCustomDerp: 'Custom DERP URL (optional — domain or IP:port, comma-separated)',
      phCustomDerp: 'e.g. https://derp.example.com:6443 or https://203.0.113.10:33445',
      chkOnlyCustomDerp: 'Custom DERP only (omit official)',
      btnProbe: '⚡ Probe',
      probing: 'Probing DERP 101 / UDP STUN…',
      btnCopyAcl: 'Copy ACL derpMap',
      aclLink: 'Tailscale ACL Console →',
      aclHint: 'Official Tailscale applies custom derpMap via ACLs; Headscale uses derp.yaml in Advanced.',
      lblHostname: 'Device Name',
      lblAuthKey: 'Auth Key (optional — leave blank for browser login)',
      phAuthKey: 'Leave empty to approve via browser URL',
      peersTitle: 'Peers',
      noPeers: 'Connected. No other peers reported yet.',
      colHost: 'Host',
      colIp: 'Tailnet IP',
      colRelay: 'Path',
      colAction: 'Ping',
      advExpand: 'Advanced Settings (Multi-Node DERP / IP-DERP Cert Pin / Exit Node / Routes / Logs)',
      advCollapse: 'Hide Advanced Settings',
      tabDerp: 'Multi-Node DERP / IP-DERP',
      tabRouting: 'Engine & Routing',
      tabLogs: 'Logs & Ping',
      derpDefault: 'Official Default DERP',
      derpAppend: 'Append Custom DERP',
      derpCustomOnly: 'Custom DERP Only (OmitDefaultRegions)',
      btnAddIpDerp: '+ IP-DERP Node',
      btnAddDomainDerp: '+ Domain DERP',
      btnAddStunOnly: '+ STUN-Only',
      noNodes: 'No custom DERP nodes configured yet. Enter a DERP URL above or add a preset.',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: 'Node Name',
      lblHostName: 'HostName',
      lblIPv4: 'IPv4 (IP-DERP)',
      lblIPv6: 'IPv6 (optional)',
      lblDerpPort: 'DERP Port',
      lblStunPort: 'STUN UDP (-1 off)',
      lblCertName: 'CertName (IP-DERP sha256-raw:<64-hex> or SNI)',
      chkInsecure: 'InsecureForTests (skip self-signed TLS check)',
      chkStunOnly: 'STUNOnly',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: 'Remove',
      btnPinCert: '📌 Pin Cert SHA-256',
      pinnedOk: '✓ Pinned CertName & disabled InsecureForTests',
      exportTitle: 'Export / Import',
      btnCopyJson: 'Copy derpMap JSON',
      btnCopyYaml: 'Copy Headscale YAML',
      btnImportJson: 'Import JSON',
      importPrompt: 'Paste Tailscale derpMap JSON (with Regions object):',
      importOk: '✓ Imported DERP map',
      importErr: 'Invalid JSON: ',
      lblEngineMode: 'Tunnel Engine Mode',
      optAuto: 'Auto (prefer isolated userspace tailscaled)',
      optDaemon: 'Managed userspace tailscaled',
      optSocks: 'External SOCKS5 proxy',
      lblSocksAddr: 'SOCKS5 Address',
      lblTags: 'Advertise Tags',
      lblExitNode: 'Exit Node',
      chkRouteTailnet: 'Route Tailnet (100.64.0.0/10 & *.ts.net)',
      chkRouteAll: 'Route ALL traffic via Tailscale (Exit Node)',
      chkAcceptRoutes: 'Accept subnet routes (--accept-routes)',
      chkAcceptDns: 'Accept MagicDNS (--accept-dns)',
      chkEphemeral: 'Ephemeral node',
      chkExitLan: 'Allow LAN access',
      lblExtraCidrs: 'Extra Routed CIDRs (comma-separated)',
      pingPh: 'Tailnet IP or hostname',
      btnPing: 'Ping',
      savedOk: '✓ Synced to backend',
      savedLocal: '✓ Saved locally in browser',
      logsEmpty: 'No logs yet.',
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

  function isIPv4(h) {
    return /^(\d{1,3}\.){3}\d{1,3}$/.test(h);
  }

  function isIPv6(h) {
    return h.includes(':');
  }

  function defaultConfig() {
    return {
      enabled: false,
      engineMode: 'auto',
      controlType: 'official', // 'official' | 'headscale'
      controlUrl: '',
      authKey: '',
      hostname: 'wasmany-os',
      advertiseTags: '',
      acceptRoutes: true,
      acceptDns: true,
      exitNode: '',
      exitNodeAllowLan: true,
      ephemeral: false,
      socks5Addr: '',
      routeTailnet: true,
      extraCidrs: '',
      routeAllTraffic: false,
      derpMode: 'default',
      customDerpUrls: '',
      derpMap: {
        OmitDefaultRegions: false,
        Regions: {},
      },
    };
  }

  function loadLocalConfig() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY) || localStorage.getItem('wasmany_tailscale_cfg_v1');
      if (raw) {
        const parsed = JSON.parse(raw);
        const merged = Object.assign(defaultConfig(), parsed);
        if (!merged.controlType) {
          merged.controlType = (merged.controlUrl && !merged.controlUrl.includes('controlplane.tailscale.com')) ? 'headscale' : 'official';
        }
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
  let advancedOpen = false;
  let advTab = 'derp';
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

  function parseSimpleDerpUrlsIntoConfig(raw, keepOmitMode = true) {
    cfg.customDerpUrls = raw;
    const trimmed = String(raw || '').trim();
    if (!trimmed) {
      cfg.derpMap = { OmitDefaultRegions: false, Regions: {} };
      cfg.derpMode = 'default';
      saveLocalConfig();
      return { ok: true, count: 0 };
    }
    const parts = trimmed.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean);
    const regions = {};
    let rid = 901;
    for (const part of parts) {
      let s = part;
      if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(s)) s = 'https://' + s;
      let u;
      try { u = new URL(s); } catch (_) { return { ok: false, error: 'Invalid DERP URL: ' + part }; }
      const host = u.hostname.replace(/^\[|\]$/g, '');
      if (!host) return { ok: false, error: 'Missing host in: ' + part };
      const port = u.port ? Number(u.port) : 443;
      if (!Number.isFinite(port) || port < 1 || port > 65535) return { ok: false, error: 'Invalid port: ' + part };
      const qp = u.searchParams;
      let stunPort = 3478;
      if (qp.has('stun')) {
        const sp = Number(qp.get('stun'));
        if (Number.isFinite(sp) && sp >= -1 && sp <= 65535) stunPort = sp;
      }
      const cert = (qp.get('cert') || '').trim();
      const ip4 = isIPv4(host) ? host : '';
      const ip6 = !ip4 && isIPv6(host) ? host : '';
      const insecure = qp.get('insecure') === '1' || qp.get('insecure') === 'true' || ((Boolean(ip4) || Boolean(ip6)) && !cert);
      regions[String(rid)] = {
        RegionID: rid,
        RegionCode: `custom${rid - 900}`,
        RegionName: `Custom DERP (${host}:${port})`,
        Avoid: false,
        Nodes: [{
          Name: `${rid}a`,
          RegionID: rid,
          HostName: host,
          IPv4: ip4,
          IPv6: ip6,
          DERPPort: port,
          STUNPort: stunPort,
          STUNOnly: false,
          CertName: cert,
          InsecureForTests: insecure,
          CanPort80: false,
        }],
      };
      rid++;
      if (rid > 999) break;
    }
    const omit = keepOmitMode ? (cfg.derpMode === 'custom_only') : true;
    cfg.derpMode = omit ? 'custom_only' : 'append';
    cfg.derpMap = { OmitDefaultRegions: omit, Regions: regions };
    saveLocalConfig();
    return { ok: true, count: Object.keys(regions).length };
  }

  function syncSimpleUrlsFromRegions() {
    const regs = Object.values(cfg.derpMap.Regions || {}).filter(Boolean).sort((a, b) => Number(a.RegionID) - Number(b.RegionID));
    const list = [];
    for (const r of regs) {
      const n = r.Nodes && r.Nodes[0];
      if (!n) continue;
      const h = n.HostName || n.IPv4 || n.IPv6;
      if (!h) continue;
      const p = Number(n.DERPPort) || 443;
      list.push(`https://${h.includes(':') ? '[' + h + ']' : h}${p === 443 ? '' : ':' + p}`);
    }
    cfg.customDerpUrls = list.join(', ');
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
        if (!n.STUNOnly && dp > 0) out.DERPPort = dp;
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
    return { OmitDefaultRegions: omit, Regions: regionsOut };
  }

  function exportDerpJson() {
    return JSON.stringify({ derpMap: normalizeDerpMapForExport() }, null, 2);
  }

  function exportHeadscaleYaml() {
    const dm = normalizeDerpMapForExport();
    const lines = ['regions:'];
    const ids = Object.keys(dm.Regions).map(Number).sort((a, b) => a - b);
    if (ids.length === 0) lines.push('  # Add custom DERP or IP-DERP nodes above');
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
    let id = preferred || 901;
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
      node = { Name: `${rid}a`, RegionID: rid, HostName: '203.0.113.10', IPv4: '203.0.113.10', IPv6: '', DERPPort: 33445, STUNPort: 3478, STUNOnly: false, CertName: '', InsecureForTests: true, CanPort80: false };
    } else if (kind === 'stun_only') {
      rid = nextAvailableRegionID(920);
      code = `stun${rid - 919}`;
      rname = `Custom STUN #${rid}`;
      node = { Name: `${rid}a`, RegionID: rid, HostName: 'stun.example.com', IPv4: '', IPv6: '', DERPPort: 0, STUNPort: 3478, STUNOnly: true, CertName: '', InsecureForTests: false, CanPort80: false };
    } else {
      rid = nextAvailableRegionID(910);
      code = `derp${rid - 909}`;
      rname = `Custom Domain DERP #${rid}`;
      node = { Name: `${rid}a`, RegionID: rid, HostName: 'derp.example.com', IPv4: '', IPv6: '', DERPPort: 443, STUNPort: 3478, STUNOnly: false, CertName: '', InsecureForTests: false, CanPort80: true };
    }
    cfg.derpMap.Regions[String(rid)] = { RegionID: rid, RegionCode: code, RegionName: rname, Avoid: false, Nodes: [node] };
    syncSimpleUrlsFromRegions();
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

  function buildPayloadConfig() {
    const dm = normalizeDerpMapForExport();
    return Object.assign({}, cfg, {
      controlUrl: cfg.controlType === 'headscale' ? (cfg.controlUrl || '').trim() : '',
      derpMap: dm,
    });
  }

  async function syncStatusFromBackend() {
    const url = apiURL('/api/tailscale/status');
    if (!url) {
      updateIndicators();
      return null;
    }
    try {
      const r = await fetch(url, { headers: authHeaders(), cache: 'no-store' });
      if (!r.ok) return null;
      const data = await r.json();
      status = Object.assign(status, data);
      updateIndicators();
      if (winEl && winEl.style.display !== 'none') renderWindowBody();
      return status;
    } catch (_) {
      return null;
    }
  }

  async function pushConfigToBackend(silent = false) {
    saveLocalConfig();
    const url = apiURL('/api/tailscale/config');
    if (!url) {
      if (!silent) { noticeKind = 'ok'; noticeMsg = tt('savedLocal'); renderWindowBody(); }
      return true;
    }
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify(buildPayloadConfig()),
      });
      if (!r.ok) {
        noticeKind = 'err';
        noticeMsg = (await r.text()) || ('HTTP ' + r.status);
        renderWindowBody();
        return false;
      }
      status = Object.assign(status, await r.json());
      updateIndicators();
      if (!silent) { noticeKind = 'ok'; noticeMsg = tt('savedOk'); renderWindowBody(); }
      return true;
    } catch (e) {
      if (!silent) { noticeKind = 'err'; noticeMsg = String((e && e.message) || e); renderWindowBody(); }
      return false;
    }
  }

  async function connectTailnet() {
    if (cfg.customDerpUrls && Object.keys(cfg.derpMap.Regions || {}).length === 0) {
      const p = parseSimpleDerpUrlsIntoConfig(cfg.customDerpUrls, true);
      if (!p.ok) { noticeKind = 'err'; noticeMsg = p.error; renderWindowBody(); return; }
    }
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
        status.state = 'error';
        status.error = (await r.text()) || ('HTTP ' + r.status);
      } else {
        status = Object.assign(status, await r.json());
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
    if (cfg.customDerpUrls && Object.keys(cfg.derpMap.Regions || {}).length === 0) {
      const p = parseSimpleDerpUrlsIntoConfig(cfg.customDerpUrls, true);
      if (!p.ok) { noticeKind = 'err'; noticeMsg = p.error; renderWindowBody(); return; }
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
        noticeMsg = `✓ Probed ${probeResults.length} DERP node(s)`;
        addLocalLog(`Probed ${probeResults.length} DERP/STUN node(s)`);
      }
    } catch (e) {
      noticeKind = 'err';
      noticeMsg = String((e && e.message) || e);
    }
    renderWindowBody();
  }

  async function pingTarget(target) {
    const url = apiURL('/api/tailscale/ping');
    if (!url || !target) return;
    pingOutput = 'Pinging ' + target + '…';
    renderWindowBody();
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: Object.assign({ 'Content-Type': 'application/json' }, authHeaders()),
        body: JSON.stringify({ target: target.trim() }),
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
    } else done();
  }

  function renderProbeResultsBlock() {
    if (!probeResults.length) return '';
    return `
      <div style="display:flex;flex-direction:column;gap:6px;">
        ${probeResults.map((pr) => `
          <div class="ts-probe-row">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;flex-wrap:wrap;">
              <strong>#${pr.regionId} ${esc(pr.targetAddr)}</strong>
              <div style="display:flex;gap:5px;flex-wrap:wrap;">
                <span class="ts-badge ${pr.derpOk ? 'ok' : 'err'}">DERP ${pr.derpOk ? `101 · ${pr.derpRttMs}ms` : esc(pr.derpError || pr.derpStatus || 'FAIL')}</span>
                <span class="ts-badge ${pr.stunOk ? 'ok' : 'warn'}">STUN ${pr.stunOk ? `OK · ${pr.stunRttMs}ms` : esc(pr.stunError || 'SKIP')}</span>
              </div>
            </div>
            ${pr.certSha256 ? `
              <div style="display:flex;align-items:center;gap:6px;margin-top:5px;flex-wrap:wrap;">
                <code style="font-size:10px;color:#38bdf8;word-break:break-all;flex:1;">sha256-raw:${esc(pr.certSha256)}</code>
                <button class="btn btn-sm" data-ts-pincert="${esc(pr.regionId)}|${esc(pr.certSha256)}">${esc(tt('btnPinCert'))}</button>
              </div>
            ` : ''}
          </div>
        `).join('')}
      </div>
    `;
  }

  function renderAdvancedSection() {
    if (!advancedOpen) return '';
    const regions = Object.entries(cfg.derpMap.Regions || {})
      .filter(([, v]) => Boolean(v))
      .sort((a, b) => Number(a[1].RegionID) - Number(b[1].RegionID));
    const exportText = exportFormat === 'yaml' ? exportHeadscaleYaml() : exportDerpJson();
    const allLogs = [...(status.logs || []), ...localLogs];

    let inner = '';
    if (advTab === 'derp') {
      inner = `
        <div class="ts-mode-row">
          <button class="ts-mode-chip ${cfg.derpMode === 'default' ? 'active' : ''}" data-ts-derpmode="default">${esc(tt('derpDefault'))}</button>
          <button class="ts-mode-chip ${cfg.derpMode === 'append' ? 'active' : ''}" data-ts-derpmode="append">${esc(tt('derpAppend'))}</button>
          <button class="ts-mode-chip ${cfg.derpMode === 'custom_only' ? 'active' : ''}" data-ts-derpmode="custom_only">${esc(tt('derpCustomOnly'))}</button>
        </div>
        <div class="ts-preset-row">
          <button class="btn btn-sm btn-primary" data-ts-preset="ip_derp">${esc(tt('btnAddIpDerp'))}</button>
          <button class="btn btn-sm" data-ts-preset="domain_derp">${esc(tt('btnAddDomainDerp'))}</button>
          <button class="btn btn-sm" data-ts-preset="stun_only">${esc(tt('btnAddStunOnly'))}</button>
          <button class="btn btn-sm" data-ts-act="probeDerp" style="margin-left:auto;">${esc(tt('btnProbe'))}</button>
          <button class="btn btn-sm btn-primary" data-ts-act="saveConfig">${esc(tt('btnSave'))}</button>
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
                <label class="ts-field"><span>${esc(tt('lblHostName'))}</span><input class="ts-input sm" type="text" data-node-str="HostName" value="${esc(node.HostName || '')}" /></label>
                <label class="ts-field"><span>${esc(tt('lblIPv4'))}</span><input class="ts-input sm" type="text" data-node-str="IPv4" value="${esc(node.IPv4 || '')}" /></label>
                <label class="ts-field"><span>${esc(tt('lblIPv6'))}</span><input class="ts-input sm" type="text" data-node-str="IPv6" value="${esc(node.IPv6 || '')}" /></label>
                <label class="ts-field"><span>${esc(tt('lblDerpPort'))}</span><input class="ts-input sm" type="number" min="0" max="65535" data-node-num="DERPPort" value="${esc(node.DERPPort != null ? node.DERPPort : 443)}" /></label>
                <label class="ts-field"><span>${esc(tt('lblStunPort'))}</span><input class="ts-input sm" type="number" min="-1" max="65535" data-node-num="STUNPort" value="${esc(node.STUNPort != null ? node.STUNPort : 3478)}" /></label>
                <label class="ts-field full3"><span>${esc(tt('lblCertName'))}</span><input class="ts-input sm" type="text" data-node-str="CertName" value="${esc(node.CertName || '')}" placeholder="sha256-raw:<64-hex> or SNI" /></label>
              </div>
              <div class="ts-node-flags">
                <label class="ts-inline-chk"><input type="checkbox" data-node-bool="InsecureForTests" ${node.InsecureForTests ? 'checked' : ''} /><span>${esc(tt('chkInsecure'))}</span></label>
                <label class="ts-inline-chk"><input type="checkbox" data-node-bool="STUNOnly" ${node.STUNOnly ? 'checked' : ''} /><span>${esc(tt('chkStunOnly'))}</span></label>
                <label class="ts-inline-chk"><input type="checkbox" data-node-bool="CanPort80" ${node.CanPort80 ? 'checked' : ''} /><span>${esc(tt('chkCanPort80'))}</span></label>
              </div>
            </div>
          `;
        }).join('')}
        <div class="ts-card">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;flex-wrap:wrap;">
            <strong style="font-size:11.5px;">${esc(tt('exportTitle'))}</strong>
            <div style="display:flex;gap:5px;flex-wrap:wrap;">
              <button class="btn btn-sm ${exportFormat === 'json' ? 'btn-primary' : ''}" data-ts-expfmt="json">derpMap JSON</button>
              <button class="btn btn-sm ${exportFormat === 'yaml' ? 'btn-primary' : ''}" data-ts-expfmt="yaml">Headscale YAML</button>
              <button class="btn btn-sm" data-ts-act="copyExport">${esc(exportFormat === 'yaml' ? tt('btnCopyYaml') : tt('btnCopyJson'))}</button>
              <button class="btn btn-sm" data-ts-act="importJson">${esc(tt('btnImportJson'))}</button>
            </div>
          </div>
          <pre class="ts-code-box" id="tsExportPreview">${esc(exportText)}</pre>
        </div>
      `;
    } else if (advTab === 'routing') {
      inner = `
        <div class="ts-form-grid">
          <label class="ts-field full">
            <span>${esc(tt('lblEngineMode'))}</span>
            <select class="ts-input sm" data-ts-field="engineMode">
              <option value="auto" ${cfg.engineMode === 'auto' ? 'selected' : ''}>${esc(tt('optAuto'))}</option>
              <option value="tailscaled" ${cfg.engineMode === 'tailscaled' ? 'selected' : ''}>${esc(tt('optDaemon'))}</option>
              <option value="socks5" ${cfg.engineMode === 'socks5' ? 'selected' : ''}>${esc(tt('optSocks'))}</option>
            </select>
          </label>
          <label class="ts-field"><span>${esc(tt('lblSocksAddr'))}</span><input class="ts-input sm" type="text" data-ts-field="socks5Addr" value="${esc(cfg.socks5Addr)}" placeholder="127.0.0.1:1055" /></label>
          <label class="ts-field"><span>${esc(tt('lblExitNode'))}</span><input class="ts-input sm" type="text" data-ts-field="exitNode" value="${esc(cfg.exitNode)}" placeholder="100.x.y.z" /></label>
          <label class="ts-field"><span>${esc(tt('lblTags'))}</span><input class="ts-input sm" type="text" data-ts-field="advertiseTags" value="${esc(cfg.advertiseTags)}" placeholder="tag:wasmany" /></label>
          <label class="ts-field"><span>${esc(tt('lblExtraCidrs'))}</span><input class="ts-input sm" type="text" data-ts-field="extraCidrs" value="${esc(cfg.extraCidrs)}" placeholder="10.0.0.0/8, 192.168.10.0/24" /></label>
        </div>
        <div class="ts-check-grid">
          <label class="ts-check"><input type="checkbox" data-ts-bool="routeTailnet" ${cfg.routeTailnet ? 'checked' : ''} /><span>${esc(tt('chkRouteTailnet'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="routeAllTraffic" ${cfg.routeAllTraffic ? 'checked' : ''} /><span>${esc(tt('chkRouteAll'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="acceptRoutes" ${cfg.acceptRoutes ? 'checked' : ''} /><span>${esc(tt('chkAcceptRoutes'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="acceptDns" ${cfg.acceptDns ? 'checked' : ''} /><span>${esc(tt('chkAcceptDns'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="ephemeral" ${cfg.ephemeral ? 'checked' : ''} /><span>${esc(tt('chkEphemeral'))}</span></label>
          <label class="ts-check"><input type="checkbox" data-ts-bool="exitNodeAllowLan" ${cfg.exitNodeAllowLan ? 'checked' : ''} /><span>${esc(tt('chkExitLan'))}</span></label>
        </div>
        <div style="display:flex;justify-content:flex-end;">
          <button class="btn btn-sm btn-primary" data-ts-act="saveConfig">${esc(tt('btnSave'))}</button>
        </div>
      `;
    } else {
      inner = `
        <div style="display:flex;gap:6px;align-items:center;">
          <input class="ts-input sm" id="tsPingTarget" placeholder="${esc(tt('pingPh'))}" style="flex:1;" />
          <button class="btn btn-sm" data-ts-act="pingManual">${esc(tt('btnPing'))}</button>
          <button class="btn btn-sm" data-ts-act="copyLogs">${esc(tt('btnCopy'))}</button>
        </div>
        ${pingOutput ? `<pre class="ts-code-box" style="max-height:70px;">${esc(pingOutput)}</pre>` : ''}
        <pre class="ts-code-box" style="max-height:220px;">${esc(allLogs.length ? allLogs.join('\n') : tt('logsEmpty'))}</pre>
      `;
    }

    return `
      <div class="ts-card" style="gap:10px;">
        <div class="ts-tabs" style="padding:0;background:transparent;">
          <button class="ts-tab ${advTab === 'derp' ? 'active' : ''}" data-ts-advtab="derp">${esc(tt('tabDerp'))}</button>
          <button class="ts-tab ${advTab === 'routing' ? 'active' : ''}" data-ts-advtab="routing">${esc(tt('tabRouting'))}</button>
          <button class="ts-tab ${advTab === 'logs' ? 'active' : ''}" data-ts-advtab="logs">${esc(tt('tabLogs'))}</button>
        </div>
        ${inner}
      </div>
    `;
  }

  function renderWindowBody() {
    if (!winEl) return;
    const titleEl = winEl.querySelector('[data-ts="title"]');
    if (titleEl) titleEl.textContent = tt('winTitle');
    if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('os-tailscale', tt('winTitle'), 'tool');
    const body = winEl.querySelector('[data-ts="body"]');
    if (!body) return;

    const hasBackend = Boolean(apiURL('/api/tailscale/status'));
    const st = status.state || 'disconnected';
    const isConn = st === 'connected';
    const peers = Array.isArray(status.peers) ? status.peers : [];
    const regionCount = Object.keys(cfg.derpMap.Regions || {}).length;
    const firstReg = regionCount > 0 ? Object.values(cfg.derpMap.Regions)[0] : null;
    const firstNode = firstReg && firstReg.Nodes && firstReg.Nodes[0];

    body.innerHTML = `
      <div class="ts-content">
        ${!hasBackend ? `
          <div class="ts-banner warn">
            <span>${esc(tt('noBackendBanner'))}</span>
            <button class="btn btn-sm btn-primary" data-ts-act="openBackend">${esc(tt('btnConfigBackend'))}</button>
          </div>
        ` : ''}

        <!-- Top Status + 1-Click Connect -->
        <div class="ts-hero">
          <div class="ts-hero-left">
            <span class="ts-state-pill st-${esc(st)}"><span class="ts-dot"></span>${esc(tt('state_' + st) || st)}</span>
            ${status.selfIp ? `<code class="ts-host-chip">${esc(status.selfIp)}</code>` : ''}
            ${status.magicDnsSuffix ? `<span class="ts-dim">${esc(status.magicDnsSuffix)}</span>` : ''}
          </div>
          <div class="ts-hero-actions">
            ${isConn
              ? `<button class="btn btn-sm btn-danger" data-ts-act="disconnect">${esc(tt('btnDisconnect'))}</button>`
              : `<button class="btn btn-sm btn-primary" data-ts-act="connect">${esc(tt('btnConnect'))}</button>`}
            <button class="btn btn-sm" data-ts-act="refresh">${esc(tt('btnRefresh'))}</button>
          </div>
        </div>

        ${status.authUrl ? `
          <div class="ts-banner info">
            <div style="flex:1;min-width:0;">
              <div style="font-weight:700;margin-bottom:3px;">${esc(tt('loginBannerTitle'))}</div>
              <div class="ts-mono-url">${esc(status.authUrl)}</div>
            </div>
            <div style="display:flex;gap:6px;flex-shrink:0;">
              <a class="btn btn-sm btn-primary" href="${esc(status.authUrl)}" target="_blank" rel="noopener">${esc(tt('btnOpenAuth'))}</a>
              <button class="btn btn-sm" data-ts-act="copyAuthUrl">${esc(tt('btnCopy'))}</button>
            </div>
          </div>
        ` : ''}
        ${status.error ? `<div class="ts-banner err">${esc(status.error)}</div>` : ''}
        ${noticeMsg ? `<div class="ts-notice ${esc(noticeKind)}" style="margin:0;">${esc(noticeMsg)}</div>` : ''}

        <!-- Simple 3-Field Quick Setup -->
        <div class="ts-card">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;">
            <span class="ts-field" style="margin:0;"><span>${esc(tt('lblNetwork'))}</span></span>
            <div class="ts-seg">
              <button class="ts-seg-btn ${cfg.controlType !== 'headscale' ? 'active' : ''}" data-ts-net="official">${esc(tt('netOfficial'))}</button>
              <button class="ts-seg-btn ${cfg.controlType === 'headscale' ? 'active' : ''}" data-ts-net="headscale">${esc(tt('netHeadscale'))}</button>
            </div>
          </div>

          ${cfg.controlType === 'headscale' ? `
            <label class="ts-field full">
              <span>${esc(tt('lblHeadscaleUrl'))}</span>
              <input class="ts-input sm" type="url" data-ts-field="controlUrl" value="${esc(cfg.controlUrl)}" placeholder="https://headscale.example.com" />
            </label>
          ` : ''}

          <div class="ts-field full">
            <span>${esc(tt('lblCustomDerp'))}</span>
            <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;">
              <input class="ts-input sm" id="tsSimpleDerpInput" type="text" value="${esc(cfg.customDerpUrls || '')}" placeholder="${esc(tt('phCustomDerp'))}" style="flex:1;min-width:220px;" />
              <button class="btn btn-sm" data-ts-act="probeDerp">${esc(tt('btnProbe'))}</button>
            </div>
            <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-top:4px;">
              <label class="ts-inline-chk">
                <input type="checkbox" id="tsSimpleOmitChk" ${cfg.derpMode === 'custom_only' ? 'checked' : ''} />
                <span>${esc(tt('chkOnlyCustomDerp'))}</span>
              </label>
              ${regionCount > 0 ? `
                <div style="display:flex;gap:6px;align-items:center;">
                  <button class="btn btn-sm" data-ts-act="copyAclQuick">${esc(tt('btnCopyAcl'))}</button>
                  ${cfg.controlType !== 'headscale' ? `<a href="https://login.tailscale.com/admin/acls" target="_blank" rel="noopener" style="font-size:11px;color:#38bdf8;text-decoration:none;font-weight:600;">${esc(tt('aclLink'))}</a>` : ''}
                </div>
              ` : ''}
            </div>
          </div>

          ${regionCount > 0 && firstNode ? `
            <div class="ts-parsed-pill">
              <span>✓ ${regionCount} DERP · Region #${firstReg.RegionID} <code>${esc(firstNode.HostName)}:${firstNode.DERPPort || 443}</code>${firstNode.IPv4 ? ' (IP-DERP)' : ''}</span>
              <span style="font-size:10.5px;opacity:0.85;">${esc(tt('aclHint'))}</span>
            </div>
          ` : ''}

          ${renderProbeResultsBlock()}

          <div class="ts-form-grid">
            <label class="ts-field">
              <span>${esc(tt('lblHostname'))}</span>
              <input class="ts-input sm" type="text" data-ts-field="hostname" value="${esc(cfg.hostname)}" placeholder="wasmany-os" />
            </label>
            <label class="ts-field">
              <span>${esc(tt('lblAuthKey'))}</span>
              <input class="ts-input sm" type="password" data-ts-field="authKey" value="${esc(cfg.authKey)}" placeholder="${esc(tt('phAuthKey'))}" />
            </label>
          </div>
        </div>

        ${isConn ? `
          <div class="ts-card">
            <div class="ts-card-title">${esc(tt('peersTitle'))} (${peers.length})</div>
            ${peers.length === 0 ? `<div class="ts-empty">${esc(tt('noPeers'))}</div>` : `
              <table class="ts-table">
                <thead><tr><th>${esc(tt('colHost'))}</th><th>${esc(tt('colIp'))}</th><th>${esc(tt('colRelay'))}</th><th>${esc(tt('colAction'))}</th></tr></thead>
                <tbody>
                  ${peers.map((p) => {
                    const ip = (p.tailscaleIps && p.tailscaleIps[0]) || '';
                    const pathStr = p.curAddr ? `direct` : (p.relay ? `derp(${p.relay})` : '—');
                    return `<tr>
                      <td><span class="ts-online-dot ${p.online ? 'on' : 'off'}"></span>${esc(p.hostName || p.dnsName || p.id)}</td>
                      <td><code>${esc(ip)}</code></td>
                      <td><code>${esc(pathStr)}</code></td>
                      <td><button class="btn btn-sm" data-ts-ping="${esc(ip || p.hostName)}">Ping</button></td>
                    </tr>`;
                  }).join('')}
                </tbody>
              </table>
            `}
          </div>
        ` : ''}

        <!-- Collapsible Advanced Settings Toggle -->
        <button class="ts-adv-toggle" id="btnTsToggleAdv">
          <span>${advancedOpen ? '▾ ' + esc(tt('advCollapse')) : '▸ ' + esc(tt('advExpand'))}</span>
          <span>⚙</span>
        </button>

        ${renderAdvancedSection()}
      </div>
    `;

    bindBodyEvents(body);
  }

  function bindBodyEvents(body) {
    const btnAdv = body.querySelector('#btnTsToggleAdv');
    if (btnAdv) {
      btnAdv.onclick = () => {
        advancedOpen = !advancedOpen;
        if (window.__wasmanyWM) {
          if (advancedOpen) {
            const tw = Math.min(760, Math.max(540, window.innerWidth - 130));
            const th = Math.min(740, Math.max(540, window.innerHeight - 76));
            window.__wasmanyWM.resizeWindowTo('os-tailscale', tw, th);
          } else {
            const tw = Math.min(590, Math.max(460, window.innerWidth - 140));
            const th = Math.min(440, Math.max(380, window.innerHeight - 130));
            window.__wasmanyWM.resizeWindowTo('os-tailscale', tw, th);
          }
        }
        renderWindowBody();
        if (advancedOpen) {
          const content = winEl && winEl.querySelector('.ts-content');
          if (content) setTimeout(() => { content.scrollTop = 210; }, 20);
        }
      };
    }

    body.querySelectorAll('[data-ts-net]').forEach((btn) => {
      btn.onclick = () => {
        cfg.controlType = btn.dataset.tsNet;
        if (cfg.controlType === 'official') cfg.controlUrl = '';
        saveLocalConfig();
        renderWindowBody();
      };
    });

    const simpleDerpInp = body.querySelector('#tsSimpleDerpInput');
    if (simpleDerpInp) {
      simpleDerpInp.onchange = () => {
        const res = parseSimpleDerpUrlsIntoConfig(simpleDerpInp.value, true);
        if (!res.ok) { noticeKind = 'err'; noticeMsg = res.error; }
        else { noticeMsg = ''; }
        renderWindowBody();
      };
      simpleDerpInp.oninput = () => {
        cfg.customDerpUrls = simpleDerpInp.value;
        saveLocalConfig();
      };
    }
    const simpleOmitChk = body.querySelector('#tsSimpleOmitChk');
    if (simpleOmitChk) {
      simpleOmitChk.onchange = () => {
        if (cfg.customDerpUrls && Object.keys(cfg.derpMap.Regions || {}).length === 0) {
          parseSimpleDerpUrlsIntoConfig(cfg.customDerpUrls, false);
        }
        cfg.derpMode = simpleOmitChk.checked ? 'custom_only' : (Object.keys(cfg.derpMap.Regions || {}).length > 0 ? 'append' : 'default');
        cfg.derpMap.OmitDefaultRegions = simpleOmitChk.checked;
        saveLocalConfig();
        renderWindowBody();
      };
    }

    body.querySelectorAll('[data-ts-advtab]').forEach((btn) => {
      btn.onclick = () => { advTab = btn.dataset.tsAdvtab; renderWindowBody(); };
    });

    body.querySelectorAll('[data-ts-act]').forEach((btn) => {
      btn.onclick = async () => {
        const act = btn.dataset.tsAct;
        if (act === 'connect') await connectTailnet();
        else if (act === 'disconnect') await disconnectTailnet();
        else if (act === 'refresh') await syncStatusFromBackend();
        else if (act === 'saveConfig') await pushConfigToBackend(false);
        else if (act === 'probeDerp') await probeAllDerp();
        else if (act === 'openBackend') {
          if (window.__wasmanyStudio && window.__wasmanyStudio.openBackendModal) window.__wasmanyStudio.openBackendModal();
        } else if (act === 'copyAuthUrl') {
          copyWithButton(status.authUrl || '', btn);
        } else if (act === 'copyAclQuick') {
          copyWithButton(exportDerpJson(), btn);
        } else if (act === 'copyExport') {
          copyWithButton(exportFormat === 'yaml' ? exportHeadscaleYaml() : exportDerpJson(), btn);
        } else if (act === 'copyLogs') {
          copyWithButton([...(status.logs || []), ...localLogs].join('\n'), btn);
        } else if (act === 'pingManual') {
          const inp = body.querySelector('#tsPingTarget');
          if (inp && inp.value.trim()) await pingTarget(inp.value.trim());
        } else if (act === 'importJson') {
          const raw = prompt(tt('importPrompt'), exportDerpJson());
          if (!raw) return;
          try {
            const parsed = JSON.parse(raw);
            const dm = parsed.derpMap || parsed;
            if (!dm || !dm.Regions || typeof dm.Regions !== 'object') throw new Error('Missing Regions');
            cfg.derpMap = { OmitDefaultRegions: !!dm.OmitDefaultRegions, Regions: dm.Regions };
            cfg.derpMode = dm.OmitDefaultRegions ? 'custom_only' : 'append';
            syncSimpleUrlsFromRegions();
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
      btn.onclick = () => pingTarget(btn.dataset.tsPing);
    });

    body.querySelectorAll('[data-ts-field]').forEach((el) => {
      const k = el.dataset.tsField;
      el.onchange = el.oninput = () => { cfg[k] = el.value; saveLocalConfig(); };
    });

    body.querySelectorAll('[data-ts-bool]').forEach((el) => {
      const k = el.dataset.tsBool;
      el.onchange = () => { cfg[k] = !!el.checked; saveLocalConfig(); };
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
      btn.onclick = () => { exportFormat = btn.dataset.tsExpfmt; renderWindowBody(); };
    });

    body.querySelectorAll('[data-ts-delreg]').forEach((btn) => {
      btn.onclick = () => {
        delete cfg.derpMap.Regions[btn.dataset.tsDelreg];
        syncSimpleUrlsFromRegions();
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
        inp.oninput = () => { const reg = getReg(); if (reg) { reg[inp.dataset.regStr] = inp.value; saveLocalConfig(); refreshExportOnly(); } };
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
        inp.onchange = () => { const reg = getReg(); if (reg) { reg[inp.dataset.regBool] = !!inp.checked; saveLocalConfig(); refreshExportOnly(); } };
      });
      card.querySelectorAll('[data-node-str]').forEach((inp) => {
        inp.oninput = () => { const node = getNode(); if (node) { node[inp.dataset.nodeStr] = inp.value; syncSimpleUrlsFromRegions(); saveLocalConfig(); refreshExportOnly(); } };
      });
      card.querySelectorAll('[data-node-num]').forEach((inp) => {
        inp.oninput = () => { const node = getNode(); if (node) { node[inp.dataset.nodeNum] = Number(inp.value) || 0; syncSimpleUrlsFromRegions(); saveLocalConfig(); refreshExportOnly(); } };
      });
      card.querySelectorAll('[data-node-bool]').forEach((inp) => {
        inp.onchange = () => { const node = getNode(); if (node) { node[inp.dataset.nodeBool] = !!inp.checked; saveLocalConfig(); refreshExportOnly(); } };
      });
    });
  }

  function ensureWindow() {
    if (winEl && document.body.contains(winEl)) return winEl;
    const grid = document.getElementById('devicesGrid');
    if (!grid) return null;
    const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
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
          <button class="os-win-btn" data-ts-win="min" title="Minimize">${icons.min}</button>
          <button class="os-win-btn" data-ts-win="max" title="Maximize">${icons.max}</button>
          <button class="os-win-btn os-win-btn-close" data-ts-win="close" title="Close">${icons.close}</button>
        </div>
      </div>
      <div class="ts-shell" data-ts="body"></div>
    `;
    grid.appendChild(el);
    winEl = el;
    el.querySelector('[data-ts-win="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-tailscale');
    el.querySelector('[data-ts-win="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-tailscale');
    el.querySelector('[data-ts-win="close"]').onclick = () => close();

    const w = Math.min(590, Math.max(460, window.innerWidth - 140));
    const h = Math.min(440, Math.max(380, window.innerHeight - 130));
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: 'os-tailscale',
        el,
        title: tt('winTitle'),
        platform: 'tool',
        width: w,
        height: h,
        minWidth: 440,
        minHeight: 360,
        x: Math.max(116, Math.round((window.innerWidth - w) / 2)),
        y: Math.max(24, Math.round((window.innerHeight - h - 52) / 2)),
      });
    }
    return el;
  }

  function open(opts) {
    if (opts === 'derp' || opts === 'routing' || opts === 'logs') {
      advancedOpen = true;
      advTab = opts;
    }
    ensureWindow();
    if (!winEl) return;
    winEl.style.display = 'flex';
    if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('os-tailscale');
    renderWindowBody();
    syncStatusFromBackend();
    if (!pollTimer) {
      pollTimer = setInterval(() => {
        if (winEl && winEl.style.display !== 'none' && (status.state === 'connecting' || status.state === 'needs_login' || status.state === 'connected')) {
          syncStatusFromBackend();
        }
      }, 2500);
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

  setTimeout(() => { syncStatusFromBackend(); }, 1200);

  window.__wasmanyTailscale = {
    open,
    close,
    toggle,
    setAdvancedOpen: (v) => { advancedOpen = !!v; if (winEl) renderWindowBody(); },
    parseSimpleDerpUrls: (raw) => { const r = parseSimpleDerpUrlsIntoConfig(raw, true); if (winEl) renderWindowBody(); return r; },
    getConfig: () => JSON.parse(JSON.stringify(cfg)),
    setConfig: (next) => { cfg = Object.assign(defaultConfig(), next || {}); saveLocalConfig(); if (winEl) renderWindowBody(); },
    getStatus: () => JSON.parse(JSON.stringify(status)),
    addPresetNode,
    exportDerpJson,
    exportHeadscaleYaml,
    syncStatus: () => syncStatusFromBackend(),
  };
})();
