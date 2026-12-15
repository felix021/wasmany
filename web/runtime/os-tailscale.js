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
      btnCopyDiag: '复制诊断详情',
      btnOpenHealth: '打开 /healthz ↗',
      diagTitle: '连接诊断详情',
      diagHintOldServer: '后端 /healthz 在线，但缺少 /api/tailscale/* 接口（或未返回 features:["tailscale"]）。原因：本机运行的 wasmany-server 版本过旧。解决：拉取最新代码重新编译并重启 wasmany-server。',
      diagHintPnaPost: '后端 /healthz 可达，但 POST 请求被浏览器拦截（常见于 HTTPS 页面请求本地 HTTP 后端时缺少 Access-Control-Allow-Private-Network: true 响应头，或反代吞掉了 OPTIONS 预检）。解决：升级并重启最新版 wasmany-server，或检查反代 CORS 配置。',
      diagHintOfflinePna: '无法连上网络后端（/healthz 同样失败）。可能原因：1) wasmany-server 未启动或端口不对；2) HTTPS 页面访问本机/内网 HTTP 后端被 Chrome Private Network Access 拦截（需升级到新版 wasmany-server）；3) 自签 HTTPS 证书未被浏览器信任。',
      diagHintTls: '无法连上 HTTPS 后端（/healthz 失败）。请点击右侧「打开 /healthz ↗」检查证书信任状态或防火墙连通性。',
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
      btnCopyDiag: 'Copy Diagnostics',
      btnOpenHealth: 'Open /healthz ↗',
      diagTitle: 'Connection Diagnostics',
      diagHintOldServer: 'Backend /healthz is reachable, but /api/tailscale/* returned 404 or lacks Tailscale support. Cause: running an older wasmany-server binary. Fix: pull latest code, rebuild wasmany-server, and restart it.',
      diagHintPnaPost: 'Backend /healthz is reachable, but the POST request was blocked by the browser (typically missing Access-Control-Allow-Private-Network: true for HTTPS → localhost, or a reverse proxy stripping OPTIONS preflight). Fix: upgrade & restart wasmany-server.',
      diagHintOfflinePna: 'Cannot reach backend (/healthz also failed). Likely causes: (1) wasmany-server is stopped or wrong port; (2) Chrome Private Network Access blocked HTTPS → local HTTP (upgrade wasmany-server); (3) untrusted TLS certificate.',
      diagHintTls: 'Cannot reach HTTPS backend (/healthz failed). Click "Open /healthz ↗" to inspect TLS certificate trust or firewall reachability.',
    },
    fr: {
      winTitle: 'Tailscale',
      state_connected: 'Connecté',
      state_connecting: 'Connexion…',
      state_needs_login: 'Approbation requise',
      state_disconnected: 'Déconnecté',
      state_error: 'Erreur',
      btnConnect: 'Connecter',
      btnDisconnect: 'Déconnecter',
      btnRefresh: 'Actualiser',
      btnSave: 'Enregistrer',
      noBackendBanner: 'Mode navigateur hors-ligne : vous pouvez configurer/exporter DERP localement. Connectez un serveur wasmany-server pour établir un tunnel Tailscale réel.',
      btnConfigBackend: 'Configurer le serveur',
      loginBannerTitle: 'Ouvrez le lien ci-dessous pour approuver cet appareil (connexion automatique après validation) :',
      btnOpenAuth: 'Ouvrir l’autorisation →',
      btnCopy: 'Copier',
      copied: '✓ Copié',
      lblNetwork: 'Serveur de contrôle',
      netOfficial: 'Tailscale officiel (par défaut)',
      netHeadscale: 'Headscale auto-hébergé',
      lblHeadscaleUrl: 'URL Headscale',
      lblCustomDerp: 'URL DERP personnalisée (optionnel — domaine ou IP:port, séparés par des virgules)',
      phCustomDerp: 'ex. https://derp.example.com:6443 ou https://203.0.113.10:33445',
      chkOnlyCustomDerp: 'DERP personnalisé uniquement (ignorer officiel)',
      btnProbe: '⚡ Sonder',
      probing: 'Sondage DERP 101 / UDP STUN…',
      btnCopyAcl: 'Copier ACL derpMap',
      aclLink: 'Console ACL Tailscale →',
      aclHint: 'Tailscale officiel applique derpMap via ACL ; Headscale utilise derp.yaml dans Avancé.',
      lblHostname: 'Nom de l’appareil',
      lblAuthKey: 'Clé Auth (optionnel — laisser vide pour connexion web)',
      phAuthKey: 'Vide = approbation par navigateur',
      peersTitle: 'Pairs (Peers)',
      noPeers: 'Connecté. Aucun autre pair détecté.',
      colHost: 'Hôte',
      colIp: 'IP Tailnet',
      colRelay: 'Chemin',
      colAction: 'Ping',
      advExpand: 'Paramètres avancés (DERP multi-nœuds / Empreinte IP-DERP / Exit Node / Routes / Journaux)',
      advCollapse: 'Masquer les paramètres avancés',
      tabDerp: 'DERP / IP-DERP',
      tabRouting: 'Moteur & Routage',
      tabLogs: 'Journaux & Ping',
      derpDefault: 'DERP officiel',
      derpAppend: 'Ajouter DERP personnalisé',
      derpCustomOnly: 'DERP personnalisé uniquement',
      btnAddIpDerp: '+ Nœud IP-DERP',
      btnAddDomainDerp: '+ DERP Domaine',
      btnAddStunOnly: '+ STUN seul',
      noNodes: 'Aucun nœud DERP personnalisé configuré.',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: 'Nom du nœud',
      lblHostName: 'HostName',
      lblIPv4: 'IPv4 (IP-DERP)',
      lblIPv6: 'IPv6 (optionnel)',
      lblDerpPort: 'Port DERP',
      lblStunPort: 'STUN UDP (-1 off)',
      lblCertName: 'CertName (sha256-raw:<64-hex> ou SNI)',
      chkInsecure: 'InsecureForTests (ignorer TLS auto-signé)',
      chkStunOnly: 'STUNOnly',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: 'Supprimer',
      btnPinCert: '📌 Épingler SHA-256',
      pinnedOk: '✓ CertName épinglé',
      exportTitle: 'Exporter / Importer',
      btnCopyJson: 'Copier derpMap JSON',
      btnCopyYaml: 'Copier Headscale YAML',
      btnImportJson: 'Importer JSON',
      importPrompt: 'Collez le JSON derpMap Tailscale (avec Regions) :',
      importOk: '✓ Carte DERP importée',
      importErr: 'JSON invalide : ',
      lblEngineMode: 'Mode moteur tunnel',
      optAuto: 'Auto (tailscaled userspace isolé)',
      optDaemon: 'tailscaled userspace géré',
      optSocks: 'Proxy SOCKS5 externe',
      lblSocksAddr: 'Adresse SOCKS5',
      lblTags: 'Tags annoncés',
      lblExitNode: 'Nœud de sortie (Exit Node)',
      chkRouteTailnet: 'Router Tailnet (100.64.0.0/10 & *.ts.net)',
      chkRouteAll: 'Router TOUT le trafic via Tailscale',
      chkAcceptRoutes: 'Accepter les routes sous-réseau',
      chkAcceptDns: 'Activer MagicDNS',
      chkEphemeral: 'Nœud éphémère',
      chkExitLan: 'Autoriser l’accès LAN',
      lblExtraCidrs: 'CIDR supplémentaires',
      pingPh: 'IP Tailnet ou nom d’hôte',
      btnPing: 'Ping',
      savedOk: '✓ Synchronisé avec le serveur',
      savedLocal: '✓ Enregistré localement',
      logsEmpty: 'Aucun journal.',
      trayLabel: 'TS',
      btnCopyDiag: 'Copier le diagnostic',
      btnOpenHealth: 'Ouvrir /healthz ↗',
      diagTitle: 'Diagnostic de connexion',
      diagHintOldServer: '/healthz répond mais /api/tailscale/* est absent. Mettez à jour et redémarrez wasmany-server.',
      diagHintPnaPost: '/healthz répond mais POST est bloqué (PNA/CORS). Mettez à jour wasmany-server pour activer Access-Control-Allow-Private-Network.',
      diagHintOfflinePna: 'Serveur inaccessible (/healthz échoue). Vérifiez que wasmany-server tourne et est à jour.',
      diagHintTls: 'Serveur HTTPS inaccessible. Ouvrez /healthz pour vérifier le certificat TLS.',
    },
    es: {
      winTitle: 'Tailscale',
      state_connected: 'Conectado',
      state_connecting: 'Conectando…',
      state_needs_login: 'Esperando aprobación',
      state_disconnected: 'Desconectado',
      state_error: 'Error',
      btnConnect: 'Conectar',
      btnDisconnect: 'Desconectar',
      btnRefresh: 'Actualizar',
      btnSave: 'Guardar',
      noBackendBanner: 'Modo solo navegador: puedes configurar y exportar DERP localmente. Conecta un backend wasmany-server para establecer un túnel Tailscale real.',
      btnConfigBackend: 'Configurar backend',
      loginBannerTitle: 'Abre el enlace para aprobar este dispositivo (se conectará automáticamente):',
      btnOpenAuth: 'Abrir autorización →',
      btnCopy: 'Copiar',
      copied: '✓ Copiado',
      lblNetwork: 'Servidor de control',
      netOfficial: 'Tailscale oficial (predeterminado)',
      netHeadscale: 'Headscale propio',
      lblHeadscaleUrl: 'URL de Headscale',
      lblCustomDerp: 'URL DERP personalizada (opcional — dominio o IP:puerto, separados por comas)',
      phCustomDerp: 'ej. https://derp.example.com:6443 o https://203.0.113.10:33445',
      chkOnlyCustomDerp: 'Solo DERP personalizado (omitir oficial)',
      btnProbe: '⚡ Probar',
      probing: 'Probando DERP 101 / UDP STUN…',
      btnCopyAcl: 'Copiar ACL derpMap',
      aclLink: 'Consola ACL Tailscale →',
      aclHint: 'Tailscale oficial aplica derpMap en ACL; Headscale usa derp.yaml en Avanzado.',
      lblHostname: 'Nombre del dispositivo',
      lblAuthKey: 'Auth Key (opcional — vacío para inicio web)',
      phAuthKey: 'Vacío = aprobación por navegador',
      peersTitle: 'Nodos (Peers)',
      noPeers: 'Conectado. Sin otros nodos aún.',
      colHost: 'Host',
      colIp: 'IP Tailnet',
      colRelay: 'Ruta',
      colAction: 'Ping',
      advExpand: 'Ajustes avanzados (DERP multinodo / Huella IP-DERP / Exit Node / Rutas / Logs)',
      advCollapse: 'Ocultar ajustes avanzados',
      tabDerp: 'DERP / IP-DERP',
      tabRouting: 'Motor y Rutas',
      tabLogs: 'Logs y Ping',
      derpDefault: 'DERP oficial',
      derpAppend: 'Añadir DERP propio',
      derpCustomOnly: 'Solo DERP propio',
      btnAddIpDerp: '+ Nodo IP-DERP',
      btnAddDomainDerp: '+ DERP Dominio',
      btnAddStunOnly: '+ Solo STUN',
      noNodes: 'Sin nodos DERP personalizados configurados.',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: 'Nombre nodo',
      lblHostName: 'HostName',
      lblIPv4: 'IPv4 (IP-DERP)',
      lblIPv6: 'IPv6 (opcional)',
      lblDerpPort: 'Puerto DERP',
      lblStunPort: 'STUN UDP (-1 off)',
      lblCertName: 'CertName (sha256-raw:<64-hex> o SNI)',
      chkInsecure: 'InsecureForTests (ignorar TLS autofirmado)',
      chkStunOnly: 'STUNOnly',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: 'Eliminar',
      btnPinCert: '📌 Fijar SHA-256',
      pinnedOk: '✓ CertName fijado',
      exportTitle: 'Exportar / Importar',
      btnCopyJson: 'Copiar derpMap JSON',
      btnCopyYaml: 'Copiar Headscale YAML',
      btnImportJson: 'Importar JSON',
      importPrompt: 'Pega el JSON derpMap de Tailscale (con Regions):',
      importOk: '✓ Mapa DERP importado',
      importErr: 'JSON inválido: ',
      lblEngineMode: 'Modo motor túnel',
      optAuto: 'Auto (tailscaled userspace aislado)',
      optDaemon: 'tailscaled userspace gestionado',
      optSocks: 'Proxy SOCKS5 externo',
      lblSocksAddr: 'Dirección SOCKS5',
      lblTags: 'Etiquetas (Tags)',
      lblExitNode: 'Nodo de salida (Exit Node)',
      chkRouteTailnet: 'Enrutar Tailnet (100.64.0.0/10 y *.ts.net)',
      chkRouteAll: 'Enrutar TODO el tráfico por Tailscale',
      chkAcceptRoutes: 'Aceptar rutas de subred',
      chkAcceptDns: 'Activar MagicDNS',
      chkEphemeral: 'Nodo efímero',
      chkExitLan: 'Permitir acceso LAN',
      lblExtraCidrs: 'CIDRs adicionales',
      pingPh: 'IP Tailnet o hostname',
      btnPing: 'Ping',
      savedOk: '✓ Sincronizado con el backend',
      savedLocal: '✓ Guardado localmente',
      logsEmpty: 'Sin registros.',
      trayLabel: 'TS',
      btnCopyDiag: 'Copiar diagnóstico',
      btnOpenHealth: 'Abrir /healthz ↗',
      diagTitle: 'Diagnóstico de conexión',
      diagHintOldServer: '/healthz responde pero falta /api/tailscale/*. Actualiza y reinicia wasmany-server.',
      diagHintPnaPost: '/healthz responde pero el POST fue bloqueado (PNA/CORS). Actualiza wasmany-server.',
      diagHintOfflinePna: 'No se puede conectar al backend (/healthz falló). Verifica que wasmany-server esté activo y actualizado.',
      diagHintTls: 'Backend HTTPS inaccesible. Abre /healthz para comprobar el certificado TLS.',
    },
    ru: {
      winTitle: 'Tailscale',
      state_connected: 'Подключено',
      state_connecting: 'Подключение…',
      state_needs_login: 'Ожидание входа',
      state_disconnected: 'Отключено',
      state_error: 'Ошибка',
      btnConnect: 'Подключить',
      btnDisconnect: 'Отключить',
      btnRefresh: 'Обновить',
      btnSave: 'Сохранить',
      noBackendBanner: 'Автономный режим браузера: можно настроить и экспортировать DERP. Для реального туннеля Tailscale подключите сервер wasmany-server.',
      btnConfigBackend: 'Настроить сервер',
      loginBannerTitle: 'Откройте ссылку ниже, чтобы одобрить это устройство:',
      btnOpenAuth: 'Открыть авторизацию →',
      btnCopy: 'Копировать',
      copied: '✓ Скопировано',
      lblNetwork: 'Сервер управления',
      netOfficial: 'Официальный Tailscale',
      netHeadscale: 'Свой Headscale',
      lblHeadscaleUrl: 'URL Headscale',
      lblCustomDerp: 'Свой DERP URL (опционально — домен или IP:порт через запятую)',
      phCustomDerp: 'напр. https://derp.example.com:6443 или https://203.0.113.10:33445',
      chkOnlyCustomDerp: 'Только свой DERP (без официальных)',
      btnProbe: '⚡ Проверить',
      probing: 'Проверка DERP 101 / UDP STUN…',
      btnCopyAcl: 'Копировать ACL derpMap',
      aclLink: 'Консоль ACL Tailscale →',
      aclHint: 'В официальном Tailscale derpMap задаётся в ACL; в Headscale — через derp.yaml.',
      lblHostname: 'Имя устройства',
      lblAuthKey: 'Auth Key (опционально — пусто для веб-входа)',
      phAuthKey: 'Оставьте пустым для входа через браузер',
      peersTitle: 'Узлы (Peers)',
      noPeers: 'Подключено. Другие узлы пока не найдены.',
      colHost: 'Узел',
      colIp: 'Tailnet IP',
      colRelay: 'Маршрут',
      colAction: 'Ping',
      advExpand: 'Расширенные настройки (DERP / IP-DERP / Exit Node / Маршруты / Логи)',
      advCollapse: 'Скрыть расширенные настройки',
      tabDerp: 'DERP / IP-DERP',
      tabRouting: 'Движок и маршруты',
      tabLogs: 'Логи и Ping',
      derpDefault: 'Официальный DERP',
      derpAppend: 'Добавить свой DERP',
      derpCustomOnly: 'Только свой DERP',
      btnAddIpDerp: '+ IP-DERP узел',
      btnAddDomainDerp: '+ Домен DERP',
      btnAddStunOnly: '+ Только STUN',
      noNodes: 'Свои DERP-узлы пока не добавлены.',
      lblRegionId: 'RegionID (900-999)',
      lblRegionCode: 'RegionCode',
      lblRegionName: 'RegionName',
      lblNodeName: 'Имя узла',
      lblHostName: 'HostName',
      lblIPv4: 'IPv4 (IP-DERP)',
      lblIPv6: 'IPv6 (опционально)',
      lblDerpPort: 'Порт DERP',
      lblStunPort: 'STUN UDP (-1 выкл)',
      lblCertName: 'CertName (sha256-raw:<64-hex> или SNI)',
      chkInsecure: 'InsecureForTests (пропустить самоподписанный TLS)',
      chkStunOnly: 'STUNOnly',
      chkCanPort80: 'CanPort80',
      chkAvoid: 'Avoid',
      btnDelNode: 'Удалить',
      btnPinCert: '📌 Закрепить SHA-256',
      pinnedOk: '✓ CertName закреплён',
      exportTitle: 'Экспорт / Импорт',
      btnCopyJson: 'Копировать derpMap JSON',
      btnCopyYaml: 'Копировать Headscale YAML',
      btnImportJson: 'Импорт JSON',
      importPrompt: 'Вставьте JSON derpMap Tailscale (с полем Regions):',
      importOk: '✓ Карта DERP импортирована',
      importErr: 'Ошибка JSON: ',
      lblEngineMode: 'Режим туннеля',
      optAuto: 'Авто (изолированный userspace tailscaled)',
      optDaemon: 'Управляемый userspace tailscaled',
      optSocks: 'Внешний SOCKS5 прокси',
      lblSocksAddr: 'Адрес SOCKS5',
      lblTags: 'Теги (Advertise Tags)',
      lblExitNode: 'Exit Node',
      chkRouteTailnet: 'Маршрутизировать Tailnet (100.64.0.0/10 и *.ts.net)',
      chkRouteAll: 'Весь трафик через Tailscale (Exit Node)',
      chkAcceptRoutes: 'Принимать маршруты подсетей',
      chkAcceptDns: 'Включить MagicDNS',
      chkEphemeral: 'Эфемерный узел',
      chkExitLan: 'Разрешить доступ к LAN',
      lblExtraCidrs: 'Доп. подсети CIDR',
      pingPh: 'Tailnet IP или хост',
      btnPing: 'Ping',
      savedOk: '✓ Синхронизировано с сервером',
      savedLocal: '✓ Сохранено в браузере',
      logsEmpty: 'Логов пока нет.',
      trayLabel: 'TS',
      btnCopyDiag: 'Копировать диагностику',
      btnOpenHealth: 'Открыть /healthz ↗',
      diagTitle: 'Диагностика подключения',
      diagHintOldServer: '/healthz доступен, но нет /api/tailscale/*. Обновите и перезапустите wasmany-server.',
      diagHintPnaPost: '/healthz доступен, но POST заблокирован браузером (PNA/CORS). Обновите wasmany-server.',
      diagHintOfflinePna: 'Бэкенд недоступен (/healthz не отвечает). Проверьте запуск и версию wasmany-server.',
      diagHintTls: 'HTTPS-бэкенд недоступен. Откройте /healthz, чтобы проверить TLS-сертификат.',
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
  let lastErrorDiag = null;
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
    try { window.dispatchEvent(new CustomEvent('wasmany-tailscale-status', { detail: Object.assign({}, status) })); } catch (_) {}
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

  async function diagnoseFetchError(action, endpointUrl, err, httpStatus, httpBody) {
    const healthUrl = apiURL('/healthz');
    const statusUrl = apiURL('/api/tailscale/status');
    const errText = err ? String((err && err.message) || err) : (`HTTP ${httpStatus || 0}`);
    const diag = {
      time: new Date().toISOString(),
      action,
      pageOrigin: window.location.origin,
      endpoint: endpointUrl || '(empty)',
      healthUrl: healthUrl || '(empty)',
      error: errText,
      httpStatus: httpStatus || 0,
      httpBody: httpBody ? String(httpBody).slice(0, 400) : '',
      healthz: null,
      tailscaleStatusProbe: null,
      hint: '',
    };

    if (httpStatus === 404 || httpStatus === 405) {
      diag.hint = tt('diagHintOldServer');
    } else if (healthUrl) {
      try {
        const ac = new AbortController();
        const tid = setTimeout(() => ac.abort(), 3500);
        const hr = await fetch(healthUrl, { cache: 'no-store', signal: ac.signal });
        clearTimeout(tid);
        const hText = await hr.text();
        let hJson = null;
        try { hJson = JSON.parse(hText); } catch (_) {}
        diag.healthz = { ok: hr.ok, status: hr.status, body: hJson || hText.slice(0, 200) };

        const feats = Array.isArray(hJson && hJson.features) ? hJson.features : [];
        if (hr.ok && statusUrl) {
          try {
            const sr = await fetch(statusUrl, { headers: authHeaders(), cache: 'no-store' });
            diag.tailscaleStatusProbe = { ok: sr.ok, status: sr.status };
            if (sr.status === 404 || (!sr.ok && !feats.includes('tailscale'))) {
              diag.hint = tt('diagHintOldServer');
            } else {
              diag.hint = tt('diagHintPnaPost');
            }
          } catch (se) {
            diag.tailscaleStatusProbe = { ok: false, error: String((se && se.message) || se) };
            diag.hint = !feats.includes('tailscale') ? tt('diagHintOldServer') : tt('diagHintPnaPost');
          }
        }
      } catch (he) {
        diag.healthz = { ok: false, error: String((he && he.message) || he) };
        if (endpointUrl && endpointUrl.startsWith('https://')) {
          diag.hint = tt('diagHintTls');
        } else {
          diag.hint = tt('diagHintOfflinePna');
        }
      }
    }

    diag.text = [
      `=== WasmAny Tailscale Diagnostics ===`,
      `Time: ${diag.time}`,
      `Action: ${diag.action}`,
      `Origin: ${diag.pageOrigin}`,
      `Endpoint: ${diag.endpoint}`,
      `Error: ${diag.error}`,
      diag.httpStatus ? `HTTP Status: ${diag.httpStatus}` : '',
      diag.httpBody ? `Response: ${diag.httpBody}` : '',
      `Probe /healthz: ${JSON.stringify(diag.healthz)}`,
      diag.tailscaleStatusProbe ? `Probe /api/tailscale/status: ${JSON.stringify(diag.tailscaleStatusProbe)}` : '',
      `DERP Input: ${cfg.customDerpUrls || '(default)'}`,
      `Diagnosis: ${diag.hint}`,
    ].filter(Boolean).join('\n');

    lastErrorDiag = diag;
    addLocalLog(`[ERROR] ${action} -> ${errText} | ${diag.hint || diag.endpoint}`);
    return diag;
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
        const bodyTxt = await r.text();
        await diagnoseFetchError('POST /api/tailscale/config', url, null, r.status, bodyTxt);
        noticeKind = 'err';
        noticeMsg = bodyTxt || ('HTTP ' + r.status);
        renderWindowBody();
        return false;
      }
      lastErrorDiag = null;
      status = Object.assign(status, await r.json());
      updateIndicators();
      if (!silent) { noticeKind = 'ok'; noticeMsg = tt('savedOk'); renderWindowBody(); }
      return true;
    } catch (e) {
      await diagnoseFetchError('POST /api/tailscale/config', url, e, 0, '');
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
    status.error = '';
    lastErrorDiag = null;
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
        const bodyTxt = await r.text();
        await diagnoseFetchError('POST /api/tailscale/connect', url, null, r.status, bodyTxt);
        status.state = 'error';
        status.error = bodyTxt || ('HTTP ' + r.status);
      } else {
        lastErrorDiag = null;
        status = Object.assign(status, await r.json());
      }
    } catch (e) {
      await diagnoseFetchError('POST /api/tailscale/connect', url, e, 0, '');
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
      if (r.ok) {
        lastErrorDiag = null;
        status = Object.assign(status, await r.json());
      }
    } catch (e) {
      await diagnoseFetchError('POST /api/tailscale/disconnect', url, e, 0, '');
    }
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
    lastErrorDiag = null;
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
        const bodyTxt = await r.text();
        await diagnoseFetchError('POST /api/tailscale/probe-derp', url, null, r.status, bodyTxt);
        noticeKind = 'err';
        noticeMsg = bodyTxt || ('HTTP ' + r.status);
      } else {
        const data = await r.json();
        probeResults = Array.isArray(data.results) ? data.results : [];
        noticeKind = 'ok';
        noticeMsg = `✓ Probed ${probeResults.length} DERP node(s)`;
        addLocalLog(`Probed ${probeResults.length} DERP/STUN node(s)`);
      }
    } catch (e) {
      await diagnoseFetchError('POST /api/tailscale/probe-derp', url, e, 0, '');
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

        ${status.authUrl && !isConn ? `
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
        ${lastErrorDiag ? `
          <div class="ts-banner err" style="flex-direction:column;align-items:stretch;gap:6px;">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;flex-wrap:wrap;">
              <strong>🔍 ${esc(tt('diagTitle'))}</strong>
              <div style="display:flex;gap:5px;flex-wrap:wrap;">
                <button class="btn btn-sm" data-ts-act="copyDiag">${esc(tt('btnCopyDiag'))}</button>
                ${lastErrorDiag.healthUrl && lastErrorDiag.healthUrl.startsWith('http') ? `<a class="btn btn-sm" href="${esc(lastErrorDiag.healthUrl)}" target="_blank" rel="noopener">${esc(tt('btnOpenHealth'))}</a>` : ''}
              </div>
            </div>
            ${lastErrorDiag.hint ? `<div style="font-size:11.5px;line-height:1.45;">${esc(lastErrorDiag.hint)}</div>` : ''}
            <pre class="ts-code-box" style="max-height:120px;margin:0;font-size:10.5px;">${esc(lastErrorDiag.text)}</pre>
          </div>
        ` : ''}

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
        } else if (act === 'copyDiag') {
          copyWithButton((lastErrorDiag && lastErrorDiag.text) || '', btn);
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
