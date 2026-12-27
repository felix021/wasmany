// WasmAny Multi-App Studio
// Runs multiple isolated iOS (.ipa) and Android (.apk) instances side-by-side in Web Workers.

(() => {
  // Opaque-origin WebView guest boot: index.html/404.html may hand this document
  // straight to the sandboxed guest bootstrap (needsBoot handshake). Never init Studio then.
  if (window.__WASMANY_WV_BOOT__) return;
  window.addEventListener('pagehide', () => {
    try {
      for (const inst of (typeof instances !== 'undefined' && instances instanceof Map ? instances.values() : [])) {
        if (inst && typeof inst.flushWebStorageSave === 'function') inst.flushWebStorageSave();
      }
    } catch (_) {}
  });
  const I18N = {
    zh: {
      subtitle: '纯浏览器 WebAssembly 运行时 · 同时运行多个 iOS (.ipa) & Android (.apk)',
      uploadBtn: '安装本地 .ipa / .apk',
      launchDual: '同时启动 iOS + Android',
      emptyTitle: '拖放或选择 .ipa / .apk 即可在浏览器运行',
      emptyDesc: '每个应用实例在独立 Web Worker 内运行（统一引擎约 3.9MB gzip），支持同页同时打开多个 iOS 与 Android 应用，内置硬件加速视频播放与全屏交互式 WebView。',
      cancel: '取消',
      booting: '正在启动隔离 Web Worker 运行时…',
      downloading: '正在拉取安装包…',
      console: '日志',
      copyDiag: '复制诊断',
      reportIssue: '提交 Issue',
      copied: '✓ 已复制',
      copiedOpenIssue: '✓ 已复制诊断日志，正在打开 GitHub Issue…',
      anomalyTitleExc: '运行遇到异常',
      anomalyTitleBlank: '应用启动后未渲染可见界面',
      anomalyHint: '无需上传 .apk / .ipa —— 点击下方按钮将一键复制含异常堆栈与缺失 API 的诊断日志，并跳转 GitHub Issue 页面粘贴反馈。',
      anomalyCta: '一键复制诊断日志并提交 Issue',
      anomalyShortCta: '复制日志并提 Issue',
      anomalyViewLogs: '查看日志',
      anomalyDismiss: '忽略',
      anomalyBarPrefix: '运行时异常',
      restart: '重启',
      close: '关闭',
      videoBadge: '硬件视频播放中',
      videoLoading: '正在加载视频…',
      tapToPlay: '▶ 点击播放视频',
      webOverlayBadge: '页面视图',
      navPromptTitle: '拦截到页面跳转请求',
      navPromptDesc: '应用内触发打开以下页面，是否在模拟浏览器窗口中打开？',
      navOpenSim: '在模拟浏览器打开',
      simBrowserDone: '完成',
      simBrowserLoading: '正在加载页面…',
      simMore: '更多操作',
      simMenuReload: '↻ 刷新',
      simMenuCopy: '📋 拷贝地址',
      simMenuOpenBrowser: '🧭 在浏览器里打开',
      simStoreTitleIOS: '模拟 App Store 商店页',
      simStoreTitleAnd: '模拟 Google Play 商店页',
      simExternalFallback: '外部页面预览',
      simClickedUrl: '原始链接',
      simFinalUrl: '重定向最终目标',
      simAppId: '应用标识',
      simBlockedNote: '已安全拦截在运行环境模拟浏览器内，未打开宿主真实浏览器标签页。',
      authSignIn: '登录授权',
      authModalTitle: '登录以启用后端网络转发',
      authModalDesc: '通过 OAuth / OIDC 登录后将签发 Bearer Token；账号通过后端白名单校验即可使用 HTTP / TCP / UDP 网络中继。',
      authRelayOk: '转发已授权',
      authRelayDenied: '未在转发白名单',
      authCopyToken: '复制 Bearer Token',
      authSignOut: '退出登录',
      authSwitchAccount: '使用其他方式登录',
      homeLink: '← 主页',
      backendOffline: '无后端离线模式',
      backendLocal: '本地后端已连接',
      backendCustom: '自建后端已连接',
      backendModalTitle: '网络后端设置（自建 wasmany-server）',
      backendModalDesc: 'WasmAny 默认在浏览器内完全离线运行（安装包零上传）。如需让应用访问非 CORS 接口或真实 TCP / UDP Socket，可自建轻量 Go 后端并在此填入服务地址。',
      backendUrlLabel: '后端地址（留空表示纯前端离线模式）',
      backendSaveBtn: '测试并保存',
      backendOfflineBtn: '切换离线模式',
      backendOfflineSwitch: '离线模式（保留下方已保存地址，随时可切回）',
      backendClearBtn: '清空地址',
      backendCleared: '✓ 已清空保存的后端地址',
      backendDocLink: '查看自建后端文档 →',
      backendTesting: '正在探测后端 /healthz …',
      backendSavedOk: '✓ 已连接并保存（新启动或重启实例生效）',
      backendSavedOffline: '✓ 已切换为纯前端无后端离线模式',
      backendErrReach: '无法连接该后端：请确认 wasmany-server 已运行且支持 CORS / HTTPS。',
      emptyOfflineNote: '当前为纯前端无后端模式（安装包仅在本地浏览器执行，不上传任何文件）。需要完整 HTTP / TCP / UDP 网络能力？',
      emptyConfigBackend: '配置自建后端',
      emptyReadDoc: '查看自建后端文档 →',
      filesBtn: '📁 文件',
      wallpaperBtn: '🖼 壁纸',
      arrangeTile: '⊞ 平铺',
      arrangeCascade: '❐ 层叠',
      desktopInstall: '安装应用',
      desktopFiles: '文件管理器',
      desktopBrowser: '浏览器',
      desktopTerminal: '终端',
      desktopWabo: 'Wabo 助手',
      askWaboBtn: '🤖 Wabo 排障',
      appCtxOpen: '打开应用',
      appCtxInfo: '应用详情',
      appCtxRename: '重命名',
      appCtxDelete: '卸载删除',
      ccTitle: '控制中心',
      ccToday: '今天',
      ccNetwork: '网络后端',
      ccOnline: '已开启',
      ccOffline: '离线模式',
      ccTailscale: 'Tailscale',
      ccConnected: '已连接',
      ccDisconnected: '未连接',
      ccAppearance: '色彩模式',
      ccDark: '暗色',
      ccLight: '亮色',
      ccLanguage: '语言',
      desktopWallpaper: '桌面背景',
      desktopDevices: '设备管理器',
      desktopBackend: '网络后端',
      desktopTailscale: 'Tailscale',
      desktopHelp: '使用帮助',
      openSandboxFS: '查看此应用沙箱文件',
      resCustom: '自定义分辨率…',
      resApply: '应用',
      winMin: '最小化',
      winMax: '最大化 / 还原',
      winClose: '关闭',
      winInfo: '应用详情',
      winSettings: '窗口设置',
      infoName: '应用名称',
      infoPkg: '包名 / Bundle ID',
      infoEngine: '运行引擎',
      infoRes: '当前分辨率',
      infoHash: '安装包 SHA-256',
      infoPath: '安装路径',
      infoSteps: '运行步数',
      infoRename: '重命名',
      setResolution: '窗口分辨率',
      setRoundedFrame: '圆角真机边框（含状态栏）',
      setTouchEmulation: '移动端触控仿真（鼠标转触控）',
      setSandboxBtn: '打开应用沙箱目录',
      lpSearchPh: '搜索已安装应用或系统设置…',
      lpAppsTitle: '已安装应用 (/Applications)',
      lpQuickTitle: '系统工具与常用设置',
      lpNoApps: '暂未安装应用，点击下方「安装应用」或直接拖入 .apk / .ipa',
      lpRename: '重命名',
      lpDelete: '卸载',
      lpBackend: '网络后端设置',
      lpTheme: '亮色 / 暗色模式',
      lpLang: '切换语言 (中/EN)',
      lpCopyDiag: '复制全部诊断',
      cloneTitle: '检测到重复安装包',
      cloneDesc: '已安装相同哈希的安装包「{name}」（SHA-256: {hash}）。是否开启独立分身（独立沙箱数据），或直接打开原应用？',
      cloneNameLabel: '分身名称（可自定义重命名）',
      cloneOpenOrig: '直接打开原应用',
      cloneCreate: '开启独立分身',
      renamePrompt: '输入新的应用名称：',
      uninstallConfirm: '确定要从 /Applications 卸载「{name}」及其数据吗？',
      installWinTitle: '安装应用',
      installDesc: '仅在本地浏览器沙箱运行，不上传服务器；重复安装可开分身。',
      installDropTitle: '拖放安装包到此处',
      installDropSub: '支持 .ipa / .apk / .apks / .xapk 或多包目录',
      installPickBtn: '📂 选择文件',
      installPickDirBtn: '📁 Split APK 目录',
      installUrlLabel: '或从直链 URL 安装',
      installUrlPlaceholder: 'https://example.com/app.apk 或 .ipa',
      installUrlBtn: '⬇ 安装',
      installUrlDownloading: '正在下载安装包…',
      installUrlInvalid: '请输入有效的 http:// 或 https:// 安装包地址',
      installUrlCorsHint: '下载失败（可能是目标站点未开放 CORS）。请开启「网络后端」后重试。',
      installUrlDone: '✓ 下载完成，正在安装…',
      installRecentTitle: '已安装应用（点击直接启动）',
      installEmptyRecent: '尚未安装应用，拖入或选择一个 .ipa / .apk 即可开始。',
    },
    en: {
      subtitle: 'Pure-browser WebAssembly runtime · Run multiple iOS (.ipa) & Android (.apk) apps side-by-side',
      uploadBtn: 'Install .ipa / .apk',
      launchDual: 'Launch iOS + Android',
      emptyTitle: 'Drop or pick an .ipa / .apk to run natively in your browser',
      emptyDesc: 'Each app runs in its own isolated Web Worker (~3.9 MB gzipped unified engine) with GPU-accelerated video playback and full-screen interactive WebViews.',
      cancel: 'Cancel',
      booting: 'Booting isolated Web Worker runtime…',
      downloading: 'Fetching app package…',
      console: 'Logs',
      copyDiag: 'Copy Diag',
      reportIssue: 'Report Issue',
      copied: '✓ Copied',
      copiedOpenIssue: '✓ Diagnostics copied — opening GitHub Issue…',
      anomalyTitleExc: 'Runtime Exception Detected',
      anomalyTitleBlank: 'No Visible UI Rendered',
      anomalyHint: 'No need to attach your .apk / .ipa — click below to copy full diagnostics (stack traces & missing APIs) and open a pre-filled GitHub Issue.',
      anomalyCta: 'Copy Diag & Open GitHub Issue',
      anomalyShortCta: 'Copy & Report Issue',
      anomalyViewLogs: 'View Logs',
      anomalyDismiss: 'Dismiss',
      anomalyBarPrefix: 'Runtime error',
      restart: 'Restart',
      close: 'Close',
      videoBadge: 'Hardware Video',
      videoLoading: 'Loading video…',
      tapToPlay: '▶ Tap to Play Video',
      webOverlayBadge: 'Web View',
      navPromptTitle: 'External Page Request Intercepted',
      navPromptDesc: 'The app requested to open the URL below. Open it inside the simulated in-device browser?',
      navOpenSim: 'Open in Simulated Browser',
      simBrowserDone: 'Done',
      simBrowserLoading: 'Loading page…',
      simMore: 'More Actions',
      simMenuReload: '↻ Reload',
      simMenuCopy: '📋 Copy URL',
      simMenuOpenBrowser: '🧭 Open in Browser',
      simStoreTitleIOS: 'Simulated App Store Sheet',
      simStoreTitleAnd: 'Simulated Google Play Page',
      simExternalFallback: 'External Page Preview',
      simClickedUrl: 'Original URL',
      simFinalUrl: 'Resolved Final URL',
      simAppId: 'App Identifier',
      simBlockedNote: 'Safely contained inside the simulated phone browser — no real browser tab was opened.',
      authSignIn: 'Sign In',
      authModalTitle: 'Sign In for Network Relay',
      authModalDesc: 'Authenticate via OAuth / OIDC to receive a Bearer token. Accounts matching the backend whitelist can use HTTP / TCP / UDP relay.',
      authRelayOk: 'Relay Allowed',
      authRelayDenied: 'Not Whitelisted',
      authCopyToken: 'Copy Bearer Token',
      authSignOut: 'Sign Out',
      authSwitchAccount: 'Sign in with another provider',
      homeLink: '← Home',
      backendOffline: 'Offline Mode',
      backendLocal: 'Local Backend',
      backendCustom: 'Custom Backend',
      backendModalTitle: 'Network Backend (Self-Hosted wasmany-server)',
      backendModalDesc: 'WasmAny runs 100% client-side by default (packages never leave your browser). To unlock non-CORS HTTP and raw TCP/UDP sockets, run your own lightweight Go backend and enter its URL below.',
      backendUrlLabel: 'Backend URL (leave empty for pure-browser offline mode)',
      backendSaveBtn: 'Test & Save',
      backendOfflineBtn: 'Use Offline Mode',
      backendOfflineSwitch: 'Offline Mode (keeps saved backend URL for quick toggle)',
      backendClearBtn: 'Clear URL',
      backendCleared: '✓ Saved backend URL cleared',
      backendDocLink: 'Self-Host Backend Docs →',
      backendTesting: 'Probing backend /healthz …',
      backendSavedOk: '✓ Connected and saved (applies to new or restarted apps)',
      backendSavedOffline: '✓ Switched to pure-browser offline mode',
      backendErrReach: 'Could not reach backend: ensure wasmany-server is running and reachable over HTTPS/localhost.',
      emptyOfflineNote: 'Running in pure-browser serverless mode (your packages stay 100% local). Need full HTTP / TCP / UDP networking?',
      emptyConfigBackend: 'Configure Backend',
      emptyReadDoc: 'Self-Hosting Guide →',
      filesBtn: '📁 Files',
      wallpaperBtn: '🖼 Wallpaper',
      arrangeTile: '⊞ Tile',
      arrangeCascade: '❐ Cascade',
      desktopInstall: 'Install App',
      desktopFiles: 'File Manager',
      desktopBrowser: 'Browser',
      desktopTerminal: 'Terminal',
      desktopWabo: 'Wabo Agent',
      askWaboBtn: '🤖 Ask Wabo',
      appCtxOpen: 'Open',
      appCtxInfo: 'App Info',
      appCtxRename: 'Rename',
      appCtxDelete: 'Uninstall',
      ccTitle: 'Control Center',
      ccToday: 'Today',
      ccNetwork: 'Network',
      ccOnline: 'Online',
      ccOffline: 'Offline',
      ccTailscale: 'Tailscale',
      ccConnected: 'Connected',
      ccDisconnected: 'Disconnected',
      ccAppearance: 'Appearance',
      ccDark: 'Dark',
      ccLight: 'Light',
      ccLanguage: 'Language',
      desktopWallpaper: 'Wallpaper',
      desktopDevices: 'Devices',
      desktopBackend: 'Backend',
      desktopTailscale: 'Tailscale',
      desktopHelp: 'Help Guide',
      openSandboxFS: 'Browse App Sandbox Files',
      resCustom: 'Custom…',
      resApply: 'Apply',
      winMin: 'Minimize',
      winMax: 'Maximize / Restore',
      winClose: 'Close',
      winInfo: 'App Info',
      winSettings: 'Window Settings',
      infoName: 'App Name',
      infoPkg: 'Package / Bundle ID',
      infoEngine: 'Runtime Engine',
      infoRes: 'Resolution',
      infoHash: 'Package SHA-256',
      infoPath: 'Install Path',
      infoSteps: 'Execution Steps',
      infoRename: 'Rename',
      setResolution: 'Resolution',
      setRoundedFrame: 'Rounded Device Frame (w/ Statusbar)',
      setTouchEmulation: 'Mobile Touch Emulation (Mouse → Touch)',
      setSandboxBtn: 'Open App Sandbox Folder',
      lpSearchPh: 'Search installed apps or settings…',
      lpAppsTitle: 'Applications (/Applications)',
      lpQuickTitle: 'System Tools & Settings',
      lpNoApps: 'No installed apps yet — click Install App or drop an .apk / .ipa here',
      lpRename: 'Rename',
      lpDelete: 'Uninstall',
      lpBackend: 'Network Backend',
      lpTheme: 'Light / Dark Mode',
      lpLang: 'Language (ZH/EN)',
      lpCopyDiag: 'Copy Diagnostics',
      cloneTitle: 'Duplicate Package Detected',
      cloneDesc: 'An app with the same package hash "{name}" (SHA-256: {hash}) is already installed. Launch the original app or create an independent clone?',
      cloneNameLabel: 'Clone Display Name (editable)',
      cloneOpenOrig: 'Open Original',
      cloneCreate: 'Create Clone',
      renamePrompt: 'Enter new application name:',
      uninstallConfirm: 'Uninstall "{name}" and remove it from /Applications?',
      installWinTitle: 'Install App',
      installDesc: 'Runs 100% locally in your browser sandbox — never uploaded. Duplicates can launch as clones.',
      installDropTitle: 'Drop packages here',
      installDropSub: 'Supports .ipa / .apk / .apks / .xapk or split APK folders',
      installPickBtn: '📂 Choose Files',
      installPickDirBtn: '📁 Split APK Folder',
      installUrlLabel: 'Or install from direct URL',
      installUrlPlaceholder: 'https://example.com/app.apk or .ipa',
      installUrlBtn: '⬇ Install',
      installUrlDownloading: 'Downloading package…',
      installUrlInvalid: 'Please enter a valid http:// or https:// package URL',
      installUrlCorsHint: 'Download failed (target may block browser CORS). Enable Network Backend and retry.',
      installUrlDone: '✓ Downloaded, installing…',
      installRecentTitle: 'Installed Applications (click to launch)',
      installEmptyRecent: 'No installed apps yet — drop or choose an .ipa / .apk above.',
    },
    fr: {
      subtitle: 'Runtime WebAssembly navigateur · Exécutez iOS (.ipa) et Android (.apk) côte à côte',
      uploadBtn: 'Installer .ipa / .apk',
      cancel: 'Annuler',
      booting: 'Démarrage du Web Worker isolé…',
      downloading: 'Téléchargement du paquet…',
      console: 'Journaux',
      copyDiag: 'Copier diag',
      reportIssue: 'Signaler un bug',
      copied: '✓ Copié',
      restart: 'Redémarrer',
      close: 'Fermer',
      simMore: 'Plus d’actions',
      simMenuReload: '↻ Recharger',
      simMenuCopy: '📋 Copier l’URL',
      simMenuOpenBrowser: '🧭 Ouvrir dans le navigateur',
      backendOffline: 'Mode hors-ligne',
      backendLocal: 'Serveur local',
      backendCustom: 'Serveur personnalisé',
      backendModalTitle: 'Serveur réseau (wasmany-server)',
      backendModalDesc: 'WasmAny fonctionne hors-ligne par défaut. Connectez votre propre serveur wasmany-server pour HTTP/TCP/UDP complet et Tailscale/SMB/NFS.',
      backendUrlLabel: 'URL du serveur (vide = hors-ligne)',
      backendSaveBtn: 'Tester et enregistrer',
      backendOfflineBtn: 'Passer hors-ligne',
      backendDocLink: 'Documentation serveur →',
      desktopInstall: 'Installer',
      desktopFiles: 'Fichiers',
      desktopBrowser: 'Navigateur',
      desktopTerminal: 'Terminal',
      desktopWabo: 'Agent Wabo',
      askWaboBtn: '🤖 Wabo',
      appCtxOpen: 'Ouvrir', appCtxInfo: 'Détails', appCtxRename: 'Renommer', appCtxDelete: 'Supprimer',
      ccTitle: 'Centre de contrôle', ccToday: 'Aujourd’hui', ccNetwork: 'Réseau', ccOnline: 'En ligne', ccOffline: 'Hors ligne',
      ccTailscale: 'Tailscale', ccConnected: 'Connecté', ccDisconnected: 'Déconnecté', ccAppearance: 'Apparence', ccDark: 'Sombre', ccLight: 'Clair', ccLanguage: 'Langue',
      desktopWallpaper: 'Fond d’écran',
      desktopDevices: 'Appareils',
      desktopBackend: 'Serveur',
      desktopTailscale: 'Tailscale',
      desktopHelp: 'Aide',
      arrangeTile: '⊞ Mosaïque',
      arrangeCascade: '❐ Cascade',
      winMin: 'Réduire',
      winMax: 'Agrandir',
      winClose: 'Fermer',
      winInfo: 'Infos app',
      winSettings: 'Paramètres',
      lpSearchPh: 'Rechercher des applications ou paramètres…',
      lpAppsTitle: 'Applications (/Applications)',
      lpQuickTitle: 'Outils système et paramètres',
      lpNoApps: 'Aucune application installée — glissez un .apk / .ipa ici',
      lpRename: 'Renommer',
      lpDelete: 'Désinstaller',
      lpBackend: 'Serveur réseau',
      lpTheme: 'Mode Clair / Sombre',
      lpLang: 'Langue (5 langues)',
      lpCopyDiag: 'Copier diagnostics',
      cloneTitle: 'Paquet déjà installé',
      cloneOpenOrig: 'Ouvrir l’original',
      cloneCreate: 'Créer un clone',
      renamePrompt: 'Nouveau nom de l’application :',
      uninstallConfirm: 'Désinstaller « {name} » de /Applications ?',
      installWinTitle: 'Installer une app',
      installDesc: '100% local dans le navigateur, sans envoi serveur.',
      installDropTitle: 'Déposez vos paquets ici',
      installDropSub: '.ipa / .apk / .apks / .xapk ou dossier Split APK',
      installPickBtn: '📂 Fichiers',
      installPickDirBtn: '📁 Dossier Split APK',
      installUrlLabel: 'Ou installer depuis une URL',
      installUrlPlaceholder: 'https://example.com/app.apk ou .ipa',
      installUrlBtn: '⬇ Installer',
      backendOfflineSwitch: 'Mode hors-ligne (conserve l’URL du backend)',
      backendClearBtn: 'Effacer l’URL',
      installRecentTitle: 'Applications installées',
      installEmptyRecent: 'Aucune application installée pour le moment.',
    },
    es: {
      subtitle: 'Entorno WebAssembly en navegador · Ejecuta iOS (.ipa) y Android (.apk) en paralelo',
      uploadBtn: 'Instalar .ipa / .apk',
      cancel: 'Cancelar',
      booting: 'Iniciando Web Worker aislado…',
      downloading: 'Descargando paquete…',
      console: 'Logs',
      copyDiag: 'Copiar diag',
      reportIssue: 'Reportar problema',
      copied: '✓ Copiado',
      restart: 'Reiniciar',
      close: 'Cerrar',
      simMore: 'Más acciones',
      simMenuReload: '↻ Recargar',
      simMenuCopy: '📋 Copiar URL',
      simMenuOpenBrowser: '🧭 Abrir en navegador',
      backendOffline: 'Modo sin conexión',
      backendLocal: 'Backend local',
      backendCustom: 'Backend propio',
      backendModalTitle: 'Backend de red (wasmany-server)',
      backendModalDesc: 'WasmAny funciona sin conexión por defecto. Conecta un servidor wasmany-server para HTTP/TCP/UDP completo y Tailscale/SMB/NFS.',
      backendUrlLabel: 'URL del backend (vacío = sin conexión)',
      backendSaveBtn: 'Probar y guardar',
      backendOfflineBtn: 'Modo sin conexión',
      backendDocLink: 'Guía de autoalojamiento →',
      desktopInstall: 'Instalar app',
      desktopFiles: 'Archivos',
      desktopBrowser: 'Navegador',
      desktopTerminal: 'Terminal',
      desktopWabo: 'Agente Wabo',
      askWaboBtn: '🤖 Wabo',
      appCtxOpen: 'Abrir', appCtxInfo: 'Detalles', appCtxRename: 'Renombrar', appCtxDelete: 'Eliminar',
      ccTitle: 'Centro de control', ccToday: 'Hoy', ccNetwork: 'Red', ccOnline: 'En línea', ccOffline: 'Sin conexión',
      ccTailscale: 'Tailscale', ccConnected: 'Conectado', ccDisconnected: 'Desconectado', ccAppearance: 'Apariencia', ccDark: 'Oscuro', ccLight: 'Claro', ccLanguage: 'Idioma',
      desktopWallpaper: 'Fondo',
      desktopDevices: 'Dispositivos',
      desktopBackend: 'Backend',
      desktopTailscale: 'Tailscale',
      desktopHelp: 'Ayuda',
      arrangeTile: '⊞ Mosaico',
      arrangeCascade: '❐ Cascada',
      winMin: 'Minimizar',
      winMax: 'Maximizar',
      winClose: 'Cerrar',
      winInfo: 'Info app',
      winSettings: 'Ajustes',
      lpSearchPh: 'Buscar apps instaladas o ajustes…',
      lpAppsTitle: 'Aplicaciones (/Applications)',
      lpQuickTitle: 'Herramientas y ajustes',
      lpNoApps: 'Sin apps instaladas — arrastra un .apk o .ipa aquí',
      lpRename: 'Renombrar',
      lpDelete: 'Desinstalar',
      lpBackend: 'Backend de red',
      lpTheme: 'Modo Claro / Oscuro',
      lpLang: 'Idioma (5 idiomas)',
      lpCopyDiag: 'Copiar diagnósticos',
      cloneTitle: 'Paquete duplicado',
      cloneOpenOrig: 'Abrir original',
      cloneCreate: 'Crear clon',
      renamePrompt: 'Nuevo nombre de la aplicación:',
      uninstallConfirm: '¿Desinstalar "{name}" de /Applications?',
      installWinTitle: 'Instalar app',
      installDesc: '100% local en el navegador, sin subir archivos.',
      installDropTitle: 'Suelta paquetes aquí',
      installDropSub: '.ipa / .apk / .apks / .xapk o carpeta Split APK',
      installPickBtn: '📂 Archivos',
      installPickDirBtn: '📁 Carpeta Split APK',
      installUrlLabel: 'O instalar desde URL directa',
      installUrlPlaceholder: 'https://example.com/app.apk o .ipa',
      installUrlBtn: '⬇ Instalar',
      backendOfflineSwitch: 'Modo sin conexión (conserva la URL guardada)',
      backendClearBtn: 'Borrar URL',
      installRecentTitle: 'Aplicaciones instaladas',
      installEmptyRecent: 'Aún no hay aplicaciones instaladas.',
    },
    ru: {
      subtitle: 'Среда WebAssembly в браузере · Запуск iOS (.ipa) и Android (.apk) рядом',
      uploadBtn: 'Установить .ipa / .apk',
      cancel: 'Отмена',
      booting: 'Запуск изолированного Web Worker…',
      downloading: 'Загрузка пакета…',
      console: 'Логи',
      copyDiag: 'Копировать диаг',
      reportIssue: 'Сообщить об ошибке',
      copied: '✓ Скопировано',
      restart: 'Перезапуск',
      close: 'Закрыть',
      simMore: 'Ещё',
      simMenuReload: '↻ Обновить',
      simMenuCopy: '📋 Копировать URL',
      simMenuOpenBrowser: '🧭 Открыть в браузере',
      backendOffline: 'Автономный режим',
      backendLocal: 'Локальный сервер',
      backendCustom: 'Свой сервер',
      backendModalTitle: 'Сетевой бэкенд (wasmany-server)',
      backendModalDesc: 'По умолчанию WasmAny работает автономно в браузере. Подключите wasmany-server для полного HTTP/TCP/UDP и Tailscale/SMB/NFS.',
      backendUrlLabel: 'Адрес сервера (пусто = автономно)',
      backendSaveBtn: 'Проверить и сохранить',
      backendOfflineBtn: 'Автономный режим',
      backendDocLink: 'Документация сервера →',
      desktopInstall: 'Установить',
      desktopFiles: 'Файлы',
      desktopBrowser: 'Браузер',
      desktopTerminal: 'Терминал',
      desktopWabo: 'Агент Wabo',
      askWaboBtn: '🤖 Wabo',
      appCtxOpen: 'Открыть', appCtxInfo: 'Сведения', appCtxRename: 'Переименовать', appCtxDelete: 'Удалить',
      ccTitle: 'Центр управления', ccToday: 'Сегодня', ccNetwork: 'Сеть', ccOnline: 'В сети', ccOffline: 'Офлайн',
      ccTailscale: 'Tailscale', ccConnected: 'Подключено', ccDisconnected: 'Отключено', ccAppearance: 'Тема', ccDark: 'Тёмная', ccLight: 'Светлая', ccLanguage: 'Язык',
      desktopWallpaper: 'Обои',
      desktopDevices: 'Устройства',
      desktopBackend: 'Бэкенд',
      desktopTailscale: 'Tailscale',
      desktopHelp: 'Справка',
      arrangeTile: '⊞ Плитка',
      arrangeCascade: '❐ Каскад',
      winMin: 'Свернуть',
      winMax: 'Развернуть',
      winClose: 'Закрыть',
      winInfo: 'О приложении',
      winSettings: 'Настройки',
      lpSearchPh: 'Поиск приложений и настроек…',
      lpAppsTitle: 'Приложения (/Applications)',
      lpQuickTitle: 'Инструменты и настройки',
      lpNoApps: 'Нет установленных приложений — перетащите .apk или .ipa сюда',
      lpRename: 'Переименовать',
      lpDelete: 'Удалить',
      lpBackend: 'Сетевой бэкенд',
      lpTheme: 'Светлая / Тёмная тема',
      lpLang: 'Язык (5 языков)',
      lpCopyDiag: 'Копировать диагностику',
      cloneTitle: 'Пакет уже установлен',
      cloneOpenOrig: 'Открыть оригинал',
      cloneCreate: 'Создать клон',
      renamePrompt: 'Новое имя приложения:',
      uninstallConfirm: 'Удалить «{name}» из /Applications?',
      installWinTitle: 'Установить приложение',
      installDesc: '100% локально в браузере, без отправки на сервер.',
      installDropTitle: 'Перетащите пакеты сюда',
      installDropSub: '.ipa / .apk / .apks / .xapk или папка Split APK',
      installPickBtn: '📂 Файлы',
      installPickDirBtn: '📁 Папка Split APK',
      installUrlLabel: 'Или установить по прямой ссылке',
      installUrlPlaceholder: 'https://example.com/app.apk или .ipa',
      installUrlBtn: '⬇ Установить',
      backendOfflineSwitch: 'Автономный режим (сохраняет адрес сервера)',
      backendClearBtn: 'Очистить URL',
      installRecentTitle: 'Установленные приложения',
      installEmptyRecent: 'Приложения пока не установлены.',
    },
  };

  let lang = window.__wasmanyI18n
    ? window.__wasmanyI18n.getLang()
    : ((navigator.language || '').toLowerCase().startsWith('zh') ? 'zh' : 'en');
  const t = (k) => (I18N[lang] && I18N[lang][k]) || I18N.en[k] || k;

  const ANDROID_ICON_SVG = '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M17.6 9.48l1.84-3.18a.5.5 0 00-.18-.68.5.5 0 00-.68.18l-1.88 3.25a11.43 11.43 0 00-9.4 0L5.42 5.8a.5.5 0 00-.68-.18.5.5 0 00-.18.68L6.4 9.48A10.78 10.78 0 001.5 18h21a10.78 10.78 0 00-4.9-8.52zM7.5 14.5a1 1 0 110-2 1 1 0 010 2zm9 0a1 1 0 110-2 1 1 0 010 2z"/></svg>';
  const IOS_ICON_SVG = '<svg width="15" height="15" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M18.71 19.5c-.83 1.24-1.71 2.45-3.05 2.47-1.34.03-1.77-.79-3.29-.79-1.53 0-2 .77-3.27.82-1.31.05-2.3-1.32-3.14-2.53C4.25 17 2.94 12.45 4.7 9.39c.87-1.52 2.43-2.48 4.12-2.51 1.28-.02 2.5.87 3.29.87.78 0 2.26-1.07 3.81-.91.65.03 2.47.26 3.64 1.98-.09.06-2.17 1.28-2.15 3.81.03 3.02 2.65 4.03 2.68 4.04-.03.07-.42 1.44-1.38 2.83M15.96 6.33c.67-.81 1.12-1.94 1-3.08-.96.04-2.13.64-2.82 1.45-.61.71-1.15 1.86-1 2.97 1.07.08 2.16-.54 2.82-1.34z"/></svg>';
  const INFO_ICON_SVG = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>';
  const SETTINGS_ICON_SVG = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 00.33 1.82l.06.06a2 2 0 01-2.83 2.83l-.06-.06a1.65 1.65 0 00-1.82-.33 1.65 1.65 0 00-1 1.51V21a2 2 0 01-4 0v-.09A1.65 1.65 0 009 19.4a1.65 1.65 0 00-1.82.33l-.06.06a2 2 0 01-2.83-2.83l.06-.06a1.65 1.65 0 00.33-1.82 1.65 1.65 0 00-1.51-1H3a2 2 0 010-4h.09A1.65 1.65 0 004.6 9a1.65 1.65 0 00-.33-1.82l-.06-.06a2 2 0 012.83-2.83l.06.06a1.65 1.65 0 001.82.33H9a1.65 1.65 0 001-1.51V3a2 2 0 014 0v.09a1.65 1.65 0 001 1.51 1.65 1.65 0 001.82-.33l.06-.06a2 2 0 012.83 2.83l-.06.06a1.65 1.65 0 00-.33 1.82V9a1.65 1.65 0 001.51 1H21a2 2 0 010 4h-.09a1.65 1.65 0 00-1.51 1z"/></svg>';

  const ROUNDED_FRAME_KEY = 'wasmany_rounded_frame_v1';
  function defaultRoundedFrame() {
    try { return localStorage.getItem(ROUNDED_FRAME_KEY) === '1'; } catch (_) { return false; }
  }
  const TOUCH_EMULATION_KEY = 'wasmany_touch_emulation_v1';
  function defaultTouchEmulation() {
    try { return localStorage.getItem(TOUCH_EMULATION_KEY) !== '0'; } catch (_) { return true; }
  }

  const RESOLUTION_PRESETS = [
    { id: '390x844', label: '390×844 (iPhone 16 Pro)', w: 390, h: 844 },
    { id: '466x678', label: '466×678 (iPhone Duo Cover)', w: 466, h: 678 },
    { id: '626x890', label: '626×890 (iPhone Duo Inner)', w: 626, h: 890 },
    { id: '412x915', label: '412×915 (Pixel 8 Pro)', w: 412, h: 915 },
    { id: '360x800', label: '360×800 (Android)', w: 360, h: 800 },
    { id: '768x1024', label: '768×1024 (iPad / Tablet)', w: 768, h: 1024 },
    { id: '844x390', label: '844×390 (Landscape)', w: 844, h: 390 },
    { id: '1024x640', label: '1024×640 (Tab Land)', w: 1024, h: 640 },
  ];

  function currentThemeMode() {
    return window.__wasmanyTheme ? window.__wasmanyTheme.getTheme() : 'dark';
  }

  function applyColorSchemeToFrameWindow(w, theme) {
    if (!w) return;
    const mode = theme === 'light' ? 'light' : 'dark';
    try {
      w.__wasmanyColorScheme = mode;
      if (w.document && w.document.documentElement) {
        w.document.documentElement.style.colorScheme = mode;
        w.document.documentElement.dataset.wasmanyTheme = mode;
      }
      if (!w.__wasmanyMatchMediaHooked && typeof w.matchMedia === 'function') {
        const origMM = w.matchMedia.bind(w);
        const tracked = [];
        w.__wasmanyTrackedMQL = tracked;
        w.matchMedia = (q) => {
          const qs = String(q || '');
          const mDark = /prefers-color-scheme\s*:\s*dark/i.test(qs);
          const mLight = /prefers-color-scheme\s*:\s*light/i.test(qs);
          if (!mDark && !mLight) return origMM(q);
          const listeners = new Set();
          const mql = {
            media: qs,
            get matches() {
              const cur = w.__wasmanyColorScheme || 'dark';
              return mDark ? cur === 'dark' : cur === 'light';
            },
            onchange: null,
            addEventListener: (_t, fn) => { if (typeof fn === 'function') listeners.add(fn); },
            removeEventListener: (_t, fn) => { listeners.delete(fn); },
            addListener: (fn) => { if (typeof fn === 'function') listeners.add(fn); },
            removeListener: (fn) => { listeners.delete(fn); },
            dispatchEvent: () => true,
            _notify: () => {
              const ev = { matches: mql.matches, media: qs };
              if (typeof mql.onchange === 'function') { try { mql.onchange(ev); } catch (_) {} }
              for (const fn of listeners) { try { fn(ev); } catch (_) {} }
            },
          };
          tracked.push(mql);
          return mql;
        };
        w.__wasmanyMatchMediaHooked = true;
      }
      if (Array.isArray(w.__wasmanyTrackedMQL)) {
        for (const mql of w.__wasmanyTrackedMQL) {
          try { mql._notify(); } catch (_) {}
        }
      }
    } catch (_) {}
  }

  function buildThemeShimScript(theme) {
    const mode = theme === 'light' ? 'light' : 'dark';
    return `<meta name="color-scheme" content="${mode}"><style>:root{color-scheme:${mode};}</style><script>(function(){var cur=${JSON.stringify(mode)};var orig=window.matchMedia?window.matchMedia.bind(window):null;var list=[];window.__wasmanySetTheme=function(m){cur=m==='light'?'light':'dark';try{document.documentElement.style.colorScheme=cur;}catch(e){}list.forEach(function(item){var ev={matches:item.matches,media:item.media};if(typeof item.onchange==='function'){try{item.onchange(ev);}catch(e){}}item._ls.forEach(function(fn){try{fn(ev);}catch(e){}});});};if(orig){window.matchMedia=function(q){var qs=String(q||'');var d=/prefers-color-scheme\\s*:\\s*dark/i.test(qs);var l=/prefers-color-scheme\\s*:\\s*light/i.test(qs);if(!d&&!l)return orig(q);var ls=[];var obj={media:qs,_ls:ls,onchange:null,get matches(){return d?cur==='dark':cur==='light';},addEventListener:function(_,fn){if(typeof fn==='function'&&ls.indexOf(fn)<0)ls.push(fn);},removeEventListener:function(_,fn){var i=ls.indexOf(fn);if(i>=0)ls.splice(i,1);},addListener:function(fn){this.addEventListener('change',fn);},removeListener:function(fn){this.removeEventListener('change',fn);},dispatchEvent:function(){return true;}};list.push(obj);return obj;};}window.addEventListener('message',function(e){if(e&&e.data&&e.data.__wasmanyTheme)window.__wasmanySetTheme(e.data.__wasmanyTheme);});})();</script>`;
  }

  let authState = { enabled: false, providers: [], authenticated: false, relayAllowed: true, relayReason: '', user: null };
  let authToken = '';
  try { authToken = localStorage.getItem('wasmany_auth_token') || ''; } catch (_) {}

  const SELF_HOST_DOC_URL = 'https://github.com/felix021/wasmany/blob/main/docs/self-host-backend.md';
  const GITHUB_NEW_ISSUE_URL = 'https://github.com/felix021/wasmany/issues/new';
  let backendState = { mode: 'offline', origin: '', sameOriginAvailable: false, policy: null };
  let customBackendURL = '';
  let backendOffline = false;
  try { customBackendURL = (localStorage.getItem('wasmany_backend_url') || '').trim(); } catch (_) {}
  try { backendOffline = localStorage.getItem('wasmany_backend_offline') === '1'; } catch (_) {}

  function normalizeBackendOrigin(raw) {
    const s = String(raw || '').trim();
    if (!s) return '';
    try {
      const u = new URL(s);
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return '';
      return u.origin;
    } catch (_) {
      return '';
    }
  }

  function activeBackendOrigin() {
    return backendState.origin || '';
  }

  function apiURL(path) {
    const base = activeBackendOrigin();
    if (!base) return '';
    return base + (path.startsWith('/') ? path : '/' + path);
  }

  async function probeBackend(origin) {
    const clean = normalizeBackendOrigin(origin);
    if (!clean) return { ok: false, error: 'Invalid URL' };
    try {
      const ctrl = new AbortController();
      const tid = setTimeout(() => ctrl.abort(), 3500);
      const r = await fetch(clean + '/healthz', { cache: 'no-store', signal: ctrl.signal });
      clearTimeout(tid);
      if (!r.ok) return { ok: false, error: 'HTTP ' + r.status };
      const j = await r.json();
      if (!j || j.service !== 'wasmany-server') return { ok: false, error: 'Not a wasmany-server endpoint' };
      let policy = null;
      try {
        const pr = await fetch(clean + '/api/net-policy', { cache: 'no-store' });
        if (pr.ok) policy = await pr.json();
      } catch (_) {}
      // Check whether this backend serves the exact same build commit so workers can fast-load Wasm locally.
      let runtimeBaseMatch = '';
      try {
        const myCommit = (window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || '';
        if (myCommit && clean !== location.origin) {
          const vr = await fetch(clean + '/version.js', { cache: 'no-store' });
          if (vr.ok) {
            const txt = await vr.text();
            const m = txt.match(/commit\s*:\s*["']([^"']+)["']/);
            if (m && m[1] === myCommit) {
              runtimeBaseMatch = clean + '/runtime/';
            }
          }
        }
      } catch (_) {}
      return { ok: true, origin: clean, policy, runtimeBaseMatch };
    } catch (e) {
      return { ok: false, error: e && e.message ? e.message : String(e) };
    }
  }

  function renderBackendUI() {
    const slot = document.getElementById('backendSlot');
    if (slot) {
      slot.innerHTML = '';
      const btn = document.createElement('button');
      btn.className = 'auth-pill';
      btn.id = 'btnBackendTrigger';
      let dotCls = 'off';
      let label = t('backendOffline');
      if (backendState.mode === 'local') { dotCls = 'ok'; label = t('backendLocal'); }
      else if (backendState.mode === 'custom') { dotCls = 'ok'; label = t('backendCustom'); }
      btn.innerHTML = `<span class="auth-dot ${dotCls}"></span><span>${escapeHtml(label)}</span>`;
      btn.onclick = () => openBackendModal();
      slot.appendChild(btn);
      const deskDot = document.getElementById('deskBackendDot');
      if (deskDot) deskDot.className = 'os-desk-dot ' + dotCls;
      const deskBtn = document.getElementById('deskIconBackend');
      if (deskBtn) deskBtn.title = label + (backendState.origin ? ' · ' + backendState.origin : '');
    }
    const hint = document.getElementById('emptyBackendHint');
    if (hint) {
      if (backendState.mode === 'offline') {
        hint.style.display = 'block';
        hint.innerHTML = `
          <span>${escapeHtml(t('emptyOfflineNote'))}</span>
          <span style="margin-left:6px;display:inline-flex;gap:10px;align-items:center;">
            <a href="#" id="lnkOpenBackendModal" style="color:#38bdf8;font-weight:600;text-decoration:none;">${escapeHtml(t('emptyConfigBackend'))}</a>
            <a href="${SELF_HOST_DOC_URL}" target="_blank" rel="noopener" style="color:#a5b4fc;font-weight:600;text-decoration:none;">${escapeHtml(t('emptyReadDoc'))}</a>
          </span>
        `;
        const lnk = hint.querySelector('#lnkOpenBackendModal');
        if (lnk) lnk.onclick = (e) => { e.preventDefault(); openBackendModal(); };
      } else {
        hint.style.display = 'none';
      }
    }
  }

  let backendWinRegistered = false;

  function closeBackendWindow() {
    const win = document.getElementById('osBackendWindow');
    if (win) win.style.display = 'none';
    if (backendWinRegistered && window.__wasmanyWM) {
      window.__wasmanyWM.unregisterWindow('os-backend');
      backendWinRegistered = false;
    }
  }

  function openBackendModal(preserveMsg = false) {
    const win = document.getElementById('osBackendWindow');
    const box = document.getElementById('backendStatusBox');
    const inp = document.getElementById('backendUrlInput');
    const msg = document.getElementById('backendTestMsg');
    if (!win || !box || !inp) return;
    const grid = document.getElementById('devicesGrid');
    if (grid && win.parentElement !== grid) grid.appendChild(win);

    const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : null;
    if (icons) {
      const bMin = document.getElementById('btnMinBackend');
      const bMax = document.getElementById('btnMaxBackend');
      const bCls = document.getElementById('btnCloseBackend');
      if (bMin) bMin.innerHTML = icons.min;
      if (bMax) bMax.innerHTML = icons.max;
      if (bCls) bCls.innerHTML = icons.close;
    }

    inp.value = customBackendURL || (backendState.mode === 'custom' ? backendState.origin : '');
    const offToggle = document.getElementById('backendOfflineToggle');
    if (offToggle) offToggle.checked = backendState.mode === 'offline';
    if (msg && !preserveMsg) { msg.textContent = ''; msg.style.color = '#94a3b8'; }
    const dotCls = backendState.mode === 'offline' ? 'warn' : 'ok';
    const modeLabel = backendState.mode === 'local' ? t('backendLocal') : (backendState.mode === 'custom' ? t('backendCustom') : t('backendOffline'));
    let polLine = '';
    if (backendState.policy) {
      const p = backendState.policy;
      const caps = [p.enable_http !== false ? 'HTTP' : null, p.enable_tcp !== false ? 'TCP' : null, p.enable_udp !== false ? 'UDP' : null].filter(Boolean).join(' / ');
      polLine = `<div style="font-family:var(--mono);font-size:11px;color:#94a3b8;">Relay: ${escapeHtml(caps || 'none')} · Origin: ${escapeHtml(backendState.origin)}</div>`;
    } else if (backendState.origin) {
      polLine = `<div style="font-family:var(--mono);font-size:11px;color:#94a3b8;">Origin: ${escapeHtml(backendState.origin)}</div>`;
    }
    box.innerHTML = `<span class="auth-status-badge ${dotCls}">${escapeHtml(modeLabel)}</span>${polLine}`;
    win.style.display = 'flex';
    if (window.__wasmanyWM) {
      if (!backendWinRegistered) {
        backendWinRegistered = true;
        const w = Math.min(540, Math.max(380, window.innerWidth - 120));
        const h = 390;
        window.__wasmanyWM.registerWindow({
          id: 'os-backend',
          el: win,
          title: t('backendModalTitle'),
          platform: 'tool',
          width: w,
          height: h,
          minWidth: 360,
          minHeight: 310,
          x: Math.max(116, Math.round((window.innerWidth - w) / 2)),
          y: Math.max(40, Math.round((window.innerHeight - h - 52) / 2)),
        });
      } else {
        window.__wasmanyWM.updateWindowTitle('os-backend', t('backendModalTitle'), 'tool');
        window.__wasmanyWM.restoreWindow('os-backend');
      }
    }
  }

  function authHeaders() {
    return authToken ? { Authorization: 'Bearer ' + authToken } : {};
  }

  function localWebURL(raw, URLCtor = URL) {
    if (!/^https?:\/\//i.test(raw || '')) return false;
    try {
      const host = new URLCtor(raw).hostname.toLowerCase().replace(/\.$/, '');
      if (host === 'localhost' || host.endsWith('.localhost') || host === '0.0.0.0' ||
          host === '[::1]' || host === '[::]' || /^127\.\d+\.\d+\.\d+$/.test(host)) {
        return true;
      }
      // IPv4-mapped IPv6 loopback/unspecified (normalized by URL parser to hex or dotted).
      if (/^\[::ffff:(7f[0-9a-f]{2}:[0-9a-f]{1,4}|0:0|127\.\d+\.\d+\.\d+|0\.0\.0\.0)\]$/.test(host)) {
        return true;
      }
      return false;
    } catch { return false; }
  }

  // Use the same virtual origin and transport as fetch. Keep real XHRs for
  // unrelated URLs so browser progress, CORS and streaming stay native.
  function installWebXHR(w, base, intercept, URLCtor = w.URL) {
    const fetch = w.fetch.bind(w);
    const invalid = () => new w.DOMException('Invalid request state', 'InvalidStateError');
    w.XMLHttpRequest = class extends w.XMLHttpRequest {
      #local;
      open(method, path, async = true, ...args) {
        const url = new URLCtor(path, base);
        const local = intercept(url);
        if (!local && localWebURL(url.href, URLCtor)) throw new w.DOMException('Cross-origin local request', 'SecurityError');
        if (local && !async) throw new w.DOMException('Synchronous guest request', 'NotSupportedError');
        const old = this.#local;
        if (old) {
          clearTimeout(old.timer);
          old.controller?.abort();
          this.#local = null;
        }
        if (!local) return super.open(method, url.href, async, ...args);
        // Native open validates the method and resets browser state. The
        // placeholder is never sent. Only the worker reads the virtual URL.
        const notify = super.readyState === 1 && old?.state !== 1;
        this.#local = { url, method, state: 1, headers: new w.Headers() };
        try {
          super.open(method, 'about:blank', true);
        } catch (err) {
          this.#local = null;
          throw err;
        }
        if (notify) this.dispatchEvent(new w.Event('readystatechange'));
      }
      get readyState() { return this.#local?.state ?? super.readyState; }
      get responseURL() { return this.#local ? this.#local.result?.url || '' : super.responseURL; }
      get status() { return this.#local ? this.#local.result?.status || 0 : super.status; }
      get statusText() { return this.#local ? this.#local.result?.statusText || '' : super.statusText; }
      get response() {
        if (!this.#local) return super.response;
        return this.#local.value ?? (this.responseType && this.responseType !== 'text' ? null : '');
      }
      get responseText() {
        if (!this.#local) return super.responseText;
        if (this.responseType && this.responseType !== 'text') throw invalid();
        return this.response;
      }
      get responseXML() {
        if (!this.#local) return super.responseXML;
        if (this.responseType && this.responseType !== 'document') throw invalid();
        return this.#local.xml || null;
      }
      setRequestHeader(name, value) {
        const x = this.#local;
        if (!x) return super.setRequestHeader(name, value);
        if (x.state !== 1 || x.controller) throw invalid();
        x.headers.append(name, value);
      }
      getResponseHeader(name) {
        if (!this.#local) return super.getResponseHeader(name);
        return this.#local.result?.headers.get(name) ?? null;
      }
      getAllResponseHeaders() {
        if (!this.#local) return super.getAllResponseHeaders();
        const headers = this.#local.result?.headers;
        return headers ? Array.from(headers, ([k, v]) => k + ': ' + v + '\r\n').join('') : '';
      }
      #state(x, state) {
        x.state = state;
        this.dispatchEvent(new w.Event('readystatechange'));
        return this.#local === x && x.state === state;
      }
      #finish(x, type, size = 0) {
        clearTimeout(x.timer);
        x.controller = null;
        if (!this.#state(x, 4)) return;
        const progress = { loaded: size, total: size, lengthComputable: type === 'load' };
        this.dispatchEvent(new w.ProgressEvent(type, progress));
        if (this.#local === x) this.dispatchEvent(new w.ProgressEvent('loadend', progress));
      }
      #cancel(x, type) {
        x.controller?.abort();
        x.result = x.value = x.xml = null;
        if (x.controller) this.#finish(x, type);
      }
      abort() {
        const x = this.#local;
        if (!x) return super.abort();
        this.#cancel(x, 'abort');
        x.state = 0;
      }
      send(body = null) {
        const x = this.#local;
        if (!x) return super.send(body);
        if (x.state !== 1 || x.controller) throw invalid();
        x.controller = new w.AbortController();
        const signal = x.controller.signal;
        if (this.timeout) x.timer = setTimeout(() => this.#cancel(x, 'timeout'), this.timeout);
        this.dispatchEvent(new w.ProgressEvent('loadstart'));
        if (signal.aborted) return;
        if (/^(GET|HEAD)$/i.test(x.method)) body = null;
        fetch(x.url.href, { method: x.method, headers: x.headers, body, signal }).then(async result => {
          if (signal.aborted) return;
          x.result = result;
          if (!this.#state(x, 2)) return;
          const buffer = await result.arrayBuffer();
          if (signal.aborted) return;
          const mime = result.headers.get('content-type') || '';
          if (this.responseType === 'arraybuffer') x.value = buffer;
          else if (this.responseType === 'blob') x.value = new w.Blob([buffer], { type: mime });
          else {
            const text = new TextDecoder().decode(buffer);
            if (this.responseType === 'json') {
              try { x.value = w.JSON.parse(text); } catch { x.value = null; }
            } else {
              if (this.responseType === 'document' || (!this.responseType && /[/+]xml\b/i.test(mime))) {
                x.xml = new w.DOMParser().parseFromString(text, /^text\/html/i.test(mime) ? 'text/html' : 'application/xml');
              }
              x.value = this.responseType === 'document' ? x.xml : text;
            }
          }
          const size = buffer.byteLength;
          if (size) {
            if (!this.#state(x, 3)) return;
            this.dispatchEvent(new w.ProgressEvent('progress', { loaded: size, total: size, lengthComputable: true }));
          }
          if (!signal.aborted) this.#finish(x, 'load', size);
        }).catch(() => {
          if (!signal.aborted) this.#cancel(x, 'error');
        });
      }
    };
  }

  function proxyURL(u) {
    if (!u) return '';
    if (localWebURL(u)) return 'about:blank';
    if (u.startsWith(location.origin + '/') || u.startsWith('/') || u.startsWith('blob:') || u.startsWith('data:')) {
      return u;
    }
    const base = activeBackendOrigin();
    if (!base) return u;
    let out = base + '/api/fetch?url=' + encodeURIComponent(u);
    if (authState.enabled && authToken) {
      out += '&access_token=' + encodeURIComponent(authToken);
    }
    return out;
  }

  function broadcastAuthTokenToWorkers() {
    for (const inst of instances.values()) {
      if (inst.worker) {
        inst.callWorker('setAuthToken', { token: authToken }).catch(() => {});
      }
    }
  }

  function escapeHtml(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function renderAuthUI() {
    const slot = document.getElementById('authSlot');
    if (!slot) return;
    if (!authState.enabled) {
      slot.style.display = 'none';
      slot.innerHTML = '';
      return;
    }
    slot.style.display = 'flex';
    const btn = document.createElement('button');
    btn.className = 'auth-pill';
    btn.id = 'btnAuthTrigger';
    if (authState.authenticated && authState.user) {
      const dotCls = authState.relayAllowed ? 'ok' : 'warn';
      const label = authState.user.name || authState.user.username || authState.user.email || authState.user.sub;
      const badge = authState.relayAllowed ? t('authRelayOk') : t('authRelayDenied');
      btn.innerHTML = `<span class="auth-dot ${dotCls}"></span><span>${escapeHtml(label)}</span><span style="opacity:.65;font-weight:500;">· ${escapeHtml(badge)}</span>`;
    } else {
      btn.innerHTML = `<span class="auth-dot off"></span><span>${escapeHtml(t('authSignIn'))}</span>`;
    }
    btn.onclick = () => openAuthModal();
    slot.innerHTML = '';
    slot.appendChild(btn);
  }

  function openAuthModal(errMsg) {
    const modal = document.getElementById('authModal');
    const accPanel = document.getElementById('authAccountPanel');
    const listEl = document.getElementById('authProviderList');
    const errEl = document.getElementById('authError');
    if (!modal || !listEl) return;

    if (errMsg) {
      errEl.textContent = errMsg;
      errEl.style.display = 'block';
    } else {
      errEl.style.display = 'none';
    }

    if (authState.authenticated && authState.user) {
      const u = authState.user;
      accPanel.style.display = 'flex';
      accPanel.innerHTML = `
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;">
          <div>
            <div style="font-weight:700;color:#f8fafc;">${escapeHtml(u.name || u.username || u.sub)}</div>
            <div style="color:#94a3b8;font-family:var(--mono);font-size:11px;">${escapeHtml(u.provider)} · ${escapeHtml(u.email || u.username || u.sub)}</div>
          </div>
          <span class="auth-status-badge ${authState.relayAllowed ? 'ok' : 'warn'}">${escapeHtml(authState.relayAllowed ? t('authRelayOk') : t('authRelayDenied'))}</span>
        </div>
        ${!authState.relayAllowed && authState.relayReason ? `<div style="color:#fbbf24;font-size:11px;">${escapeHtml(authState.relayReason)}</div>` : ''}
        <div style="display:flex;gap:8px;flex-wrap:wrap;">
          <button class="btn btn-sm" id="btnCopyBearerToken">${escapeHtml(t('authCopyToken'))}</button>
          <button class="btn btn-sm" id="btnSignOutAuth">${escapeHtml(t('authSignOut'))}</button>
        </div>
      `;
      const copyBtn = accPanel.querySelector('#btnCopyBearerToken');
      if (copyBtn) copyBtn.onclick = () => copyTextWithFeedback(authToken, copyBtn);
      const outBtn = accPanel.querySelector('#btnSignOutAuth');
      if (outBtn) {
        outBtn.onclick = async () => {
          authToken = '';
          try { localStorage.removeItem('wasmany_auth_token'); } catch (_) {}
          try {
            const lo = apiURL('/api/auth/logout');
            if (lo) await fetch(lo, { method: 'POST' });
          } catch (_) {}
          await refreshAuthStatus();
          broadcastAuthTokenToWorkers();
          modal.classList.remove('open');
        };
      }
    } else {
      accPanel.style.display = 'none';
      accPanel.innerHTML = '';
    }

    listEl.innerHTML = '';
    for (const p of authState.providers || []) {
      const b = document.createElement('button');
      b.className = 'auth-provider-btn';
      b.innerHTML = `<span>${escapeHtml(p.name || p.id)}</span><span class="auth-provider-type">${escapeHtml(p.type || 'oidc')}</span>`;
      b.onclick = () => {
        const loginURL = apiURL('/api/auth/login/' + encodeURIComponent(p.id));
        if (!loginURL) return;
        const w = 520, h = 660;
        const left = Math.max(0, Math.round((screen.width - w) / 2));
        const top = Math.max(0, Math.round((screen.height - h) / 2));
        const pop = window.open(loginURL, 'wasmany_oauth', `width=${w},height=${h},left=${left},top=${top},noopener=no`);
        if (!pop) {
          location.href = loginURL;
        }
      };
      listEl.appendChild(b);
    }
    modal.classList.add('open');
  }

  async function refreshAuthStatus() {
    const statusURL = apiURL('/api/auth/status');
    if (!statusURL) {
      authState = { enabled: false, providers: [], authenticated: false, relayAllowed: true, relayReason: '', user: null };
      renderAuthUI();
      return;
    }
    try {
      const resp = await fetch(statusURL, { headers: authHeaders() });
      if (resp.ok) {
        authState = await resp.json();
        if (authState.enabled && !authState.authenticated && authToken) {
          authToken = '';
          try { localStorage.removeItem('wasmany_auth_token'); } catch (_) {}
        }
      }
    } catch (_) {}
    renderAuthUI();
  }

  function buildNavGuardScript(instanceId, isSimBrowser, baseHref) {
    const msgType = isSimBrowser ? 'wasmany:simNav' : 'wasmany:openUrl';
    const baseTag = baseHref ? `<base href="${String(baseHref).replace(/"/g, '&quot;')}">` : '';
    return `${baseTag}<script>(function(){
      window.__wasmanyInstanceId=${Number(instanceId) || 0};
      function notify(u,src){
        if(!u) return;
        try{
          var abs=u;
          try{ abs=new URL(String(u), document.baseURI).href; }catch(_){}
          window.parent.postMessage({type:${JSON.stringify(msgType)},instanceId:window.__wasmanyInstanceId,url:abs,source:src},'*');
        }catch(_){}
      }
      window.open=function(u){ if(u) notify(u,'window.open'); return null; };
      document.addEventListener('click',function(e){
        var a=e.target&&e.target.closest?e.target.closest('a[href]'):null;
        if(!a) return;
        var raw=a.getAttribute('href')||'';
        if(!raw||raw.startsWith('#')||raw.startsWith('javascript:')) return;
        e.preventDefault();
        e.stopPropagation();
        notify(a.href||raw,'anchor');
      },true);
    })();</script>`;
  }

  // A MutationObserver runs after the browser has started fetching. Intercept
  // assignments in this frame only, before exposing the URL to the loader.
  function installWebElements(w, base, accepts, load, current, release, URLCtor = w.URL) {
    const state = new WeakMap();
    let ordered = Promise.resolve();
    const bind = (proto, attr, type) => {
      const native = Object.getOwnPropertyDescriptor(proto, attr);
      const { hasAttribute, getAttribute, setAttribute, removeAttribute, setAttributeNS, removeAttributeNS } = proto;
      function assign(value) {
        const raw = String(value);
        let url;
        try { url = new URLCtor(raw, base); } catch { /* Let the browser handle malformed URLs. */ }
        state.delete(this);
        if (!url || (!accepts(url) && !localWebURL(url.href, URLCtor) && url.protocol !== 'file:')) {
          native.set.call(this, raw);
          return;
        }
        removeAttribute.call(this, attr);
        const entry = { raw, href: url.href, pending: true };
        state.set(this, entry);
        const valid = () => current() && state.get(this) === entry;
        const result = accepts(url)
          ? load(url, type || (this.relList?.contains('stylesheet') ? 'text/css' : '')).catch(() => '')
          : Promise.resolve('');
        const apply = async () => {
          const blob = await result;
          if (!valid()) {
            if (blob) release(blob);
            return;
          }
          entry.pending = false;
          if (!blob) {
            this.dispatchEvent(new w.Event('error'));
            return;
          }
          const done = () => {
            this.removeEventListener('load', done);
            this.removeEventListener('error', done);
            release(blob);
          };
          this.addEventListener('load', done);
          this.addEventListener('error', done);
          native.set.call(this, blob);
          return true;
        };
        // Fetch concurrently but submit non-async scripts to the HTML loader
        // in order. Its script queue then handles execution and load events.
        if (type && !this.async) ordered = entry.ready = ordered.then(apply, apply);
        else entry.ready = apply();
      }
      Object.defineProperty(proto, attr, {
        ...native, set: assign,
        get() { return state.get(this)?.href ?? native.get.call(this); },
      });
      const match = name => String(name).toLowerCase() === attr;
      const methods = {
        hasAttribute(name) {
          return (match(name) && state.has(this)) || hasAttribute.call(this, name);
        },
        getAttribute(name) {
          if (match(name) && state.has(this)) return state.get(this).raw;
          return getAttribute.call(this, name);
        },
        setAttribute(name, value) {
          if (match(name)) return assign.call(this, value);
          return setAttribute.call(this, name, value);
        },
        removeAttribute(name) {
          if (match(name)) state.delete(this);
          return removeAttribute.call(this, name);
        },
        setAttributeNS(ns, name, value) {
          if (!ns && name === attr) return assign.call(this, value);
          return setAttributeNS.call(this, ns, name, value);
        },
        removeAttributeNS(ns, name) {
          if (!ns && name === attr) state.delete(this);
          return removeAttributeNS.call(this, ns, name);
        },
      };
      for (const [name, value] of Object.entries(methods)) {
        Object.defineProperty(proto, name, { configurable: true, writable: true, value });
      }
    };
    bind(w.HTMLScriptElement.prototype, 'src', 'text/javascript');
    bind(w.HTMLLinkElement.prototype, 'href', '');
    const image = w.HTMLImageElement.prototype;
    bind(image, 'src', '');
    const complete = Object.getOwnPropertyDescriptor(image, 'complete');
    Object.defineProperty(image, 'complete', {
      ...complete,
      get() { return !state.get(this)?.pending && complete.get.call(this); },
    });
    const decode = image.decode;
    if (decode) image.decode = async function () {
      const entry = state.get(this);
      if (entry && (!await entry.ready || state.get(this) !== entry || !current())) {
        throw new w.DOMException('Image unavailable', 'EncodingError');
      }
      return decode.call(this);
    };
  }

  // Tokenize just CSS resource references. Keep comments, string contents,
  // import conditions and the rest of the stylesheet byte-for-byte intact.
  async function rewriteAssetCSS(css, resolve) {
    if (!/(?:\burl\(|@import\b)/i.test(css)) return css;
    const tokens = /\/\*[\s\S]*?(?:\*\/|$)|\s+|@import\b|"(?:\\[\s\S]|[^"\\\n\r])*"|'(?:\\[\s\S]|[^'\\\n\r])*'|\burl\(\s*(?:"((?:\\[\s\S]|[^"\\\n\r])*)"|'((?:\\[\s\S]|[^'\\\n\r])*)'|((?:\\[\s\S]|[^()"'\\\s])*))\s*\)|[^\s"'@/u]+|./gi;
    const parts = [];
    const references = new Map();
    let offset = 0, importing = false;
    for (const match of css.matchAll(tokens)) {
      const token = match[0];
      if (token.startsWith('/*') || /^\s/.test(token)) continue;
      const raw = match[1] ?? match[2] ?? match[3] ??
        (importing && /^["']/.test(token) ? token.slice(1, -1) : null);
      if (raw != null) {
        const key = importing ? '@import ' + token : token;
        if (references.has(key)) {
          parts.push(css.slice(offset, match.index), references.get(key));
          offset = match.index + token.length;
          importing = false;
          continue;
        }
        const path = raw.replace(/\\(?:([0-9a-f]{1,6})\s?|\r\n|([\s\S]))/gi, (_, hex, c) => {
          if (!hex) return c && !/[\r\n\f]/.test(c) ? c : '';
          const code = parseInt(hex, 16);
          return String.fromCodePoint(code > 0 && code <= 0x10ffff ? code : 0xfffd);
        });
        if (path && !path.startsWith('#') && !/^(?:data|blob):/i.test(path)) {
          const mapped = resolve(path, importing).then(url => url ? 'url("' + url + '")' : token);
          references.set(key, mapped);
          parts.push(css.slice(offset, match.index), mapped);
          offset = match.index + token.length;
        }
      }
      importing = token.toLowerCase() === '@import';
    }
    if (!parts.length) return css;
    parts.push(css.slice(offset));
    return (await Promise.all(parts)).join('');
  }

  function buildOpaqueCompatShimScript() {
    return `<script>(function(){
      function mkStore(){
        var m=Object.create(null);
        var api={
          get length(){return Object.keys(m).length;},
          key:function(n){var k=Object.keys(m);return n>=0&&n<k.length?k[n]:null;},
          getItem:function(k){var s=String(k);return Object.prototype.hasOwnProperty.call(m,s)?m[s]:null;},
          setItem:function(k,v){m[String(k)]=String(v);},
          removeItem:function(k){delete m[String(k)];},
          clear:function(){m=Object.create(null);}
        };
        return typeof Proxy==='function'?new Proxy(api,{
          get:function(t,p,r){if(typeof p==='string'&&!(p in t))return Object.prototype.hasOwnProperty.call(m,p)?m[p]:undefined;var v=Reflect.get(t,p,r);return typeof v==='function'?v.bind(t):v;},
          set:function(t,p,v){if(typeof p==='string'&&!(p in t)){m[p]=String(v);return true;}return Reflect.set(t,p,v);},
          deleteProperty:function(t,p){if(typeof p==='string'&&!(p in t)){delete m[p];return true;}return true;},
          has:function(t,p){return (p in t)||(typeof p==='string'&&Object.prototype.hasOwnProperty.call(m,p));},
          ownKeys:function(){return Object.keys(m);},
          getOwnPropertyDescriptor:function(t,p){if(typeof p==='string'&&Object.prototype.hasOwnProperty.call(m,p))return{value:m[p],writable:true,enumerable:true,configurable:true};return Object.getOwnPropertyDescriptor(t,p);}
        }):api;
      }
      try{void window.localStorage.length;}catch(_){try{Object.defineProperty(window,'localStorage',{value:mkStore(),configurable:true});}catch(__){}}
      try{void window.sessionStorage.length;}catch(_){try{Object.defineProperty(window,'sessionStorage',{value:mkStore(),configurable:true});}catch(__){}}
      try{void document.cookie;}catch(_){
        var cj=Object.create(null);
        try{Object.defineProperty(document,'cookie',{configurable:true,
          get:function(){return Object.keys(cj).map(function(k){return k+'='+cj[k];}).join('; ');},
          set:function(v){var parts=String(v||'').split(';');var eq=parts[0].indexOf('=');if(eq<=0)return;var k=parts[0].slice(0,eq).trim(),val=parts[0].slice(eq+1).trim(),del=false;for(var i=1;i<parts.length;i++){var a=parts[i].trim(),ae=a.indexOf('='),ak=(ae>0?a.slice(0,ae):a).trim().toLowerCase(),av=ae>0?a.slice(ae+1).trim():'';if(ak==='max-age'&&Number(av)<=0)del=true;if(ak==='expires'&&Date.parse(av)<=Date.now())del=true;}if(del)delete cj[k];else cj[k]=val;}
        });}catch(__){}
      }
      if(window.history){
        var origPush=window.history.pushState,origRep=window.history.replaceState,vState=null;
        if(typeof origPush==='function')window.history.pushState=function(st,ti,u){vState=st;try{return origPush.call(this,st,ti,u);}catch(_){}};
        if(typeof origRep==='function')window.history.replaceState=function(st,ti,u){vState=st;try{return origRep.call(this,st,ti,u);}catch(_){}};
        try{Object.defineProperty(window.history,'state',{configurable:true,get:function(){return vState;}});}catch(_){}
      }
    })();<\/script>`.replace('<\/script>', '</script>');
  }

  function prepareIframeHTML(html, instanceId = 0, isSimBrowser = false, baseHref = '', init = '') {
    if (!html) return '';
    const compat = buildOpaqueCompatShimScript();
    const guard = buildNavGuardScript(instanceId, isSimBrowser, baseHref);
    const themeShim = buildThemeShimScript(currentThemeMode());
    const vp = /<meta[^>]+viewport/i.test(html)
      ? ''
      : '<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1,user-scalable=no">';
    const inject = vp + compat + themeShim + guard + init;
    if (/<head[^>]*>/i.test(html)) return html.replace(/<head[^>]*>/i, (m) => m + inject);
    if (/<html[^>]*>/i.test(html)) return html.replace(/<html[^>]*>/i, (m) => m + '<head>' + inject + '</head>');
    return inject + html;
  }

  const pendingWebViewMounts = new Map();
  const frameAssetControllers = new WeakMap();
  let nextWebViewMountSeq = 1;
  let nextAssetPlaceholderSeq = 1;

  function makeWebViewMountToken() {
    const seq = ++nextWebViewMountSeq;
    if (globalThis.crypto && typeof globalThis.crypto.randomUUID === 'function') {
      return 'wv_' + seq + '_' + globalThis.crypto.randomUUID();
    }
    if (globalThis.crypto && typeof globalThis.crypto.getRandomValues === 'function') {
      const buf = new Uint32Array(4);
      globalThis.crypto.getRandomValues(buf);
      return 'wv_' + seq + '_' + Array.from(buf, (x) => x.toString(16).padStart(8, '0')).join('');
    }
    return 'wv_' + seq + '_' + Math.random().toString(36).slice(2);
  }

  function closeWebViewFramePort(frame, inst = null) {
    if (!frame) return;
    if (frame.__wasmanyWVFallback) {
      clearTimeout(frame.__wasmanyWVFallback);
      frame.__wasmanyWVFallback = null;
    }
    if (frame.__wasmanyMountToken) {
      pendingWebViewMounts.delete(frame.__wasmanyMountToken);
      delete frame.__wasmanyMountToken;
    }
    const ctrls = frame.__wasmanyRpcControllers;
    if (ctrls && ctrls.size) {
      delete frame.__wasmanyRpcControllers;
      for (const ac of ctrls.values()) {
        try { ac.abort(); } catch (_) {}
      }
      ctrls.clear();
    }
    const evals = frame.__wasmanyPendingEvals;
    if (evals && evals.size) {
      delete frame.__wasmanyPendingEvals;
      for (const reply of evals.values()) {
        if (reply && inst) inst.sendWebValue(reply, 'null', 'WebView closed');
      }
    }
    if (frame.__wasmanyPort) {
      try { frame.__wasmanyPort.postMessage({ type: 'teardown' }); } catch (_) {}
      try { frame.__wasmanyPort.onmessage = null; frame.__wasmanyPort.close(); } catch (_) {}
      delete frame.__wasmanyPort;
    }
    frameAssetControllers.delete(frame);
  }

  // Resolve the in-site path a guest iframe should navigate to so window.location keeps
  // a meaningful pathname/search/hash (Tauri & SPA entry detection, e.g. Oh My Term's
  // location.pathname-based entry loader). Only plain HTML paths on the studio origin
  // qualify: web/index.html & web/404.html carry the wasmany-wv boot guard, and any
  // other unknown path is served the same guarded 404 page by wasmany-server (or the
  // host's 404 page on static mirrors). Studio's own non-HTML assets and /api//runtime
  // collide with real resources, so those fall back to the srcdoc bootstrap.
  const MAX_APP_WEBSTORAGE_BYTES = 5 * 1024 * 1024;
  const MAX_APP_WEBSTORAGE_KEYS = 1024;
  const MAX_APP_WEBSTORAGE_ORIGINS = 32;
  const DEFAULT_APP_WEBSTORAGE_ORIGIN = 'http://tauri.localhost';
  const webStorageEncoder = new TextEncoder();

  function resolveWebViewStorageOrigin(cfg) {
    if (!cfg || cfg.isSimBrowser === true) return null;
    if (typeof cfg.storageOrigin === 'string' && cfg.storageOrigin && cfg.storageOrigin !== 'null') {
      return cfg.storageOrigin.toLowerCase();
    }
    if (typeof cfg.origin === 'string' && cfg.origin && cfg.origin !== 'null') {
      try {
        const u = new URL(cfg.origin);
        if (u.origin && u.origin !== 'null') return u.origin.toLowerCase();
      } catch (_) {}
    }
    for (const raw of [cfg.baseURL, cfg.base]) {
      if (typeof raw !== 'string' || !raw.trim()) continue;
      try {
        const u = new URL(raw);
        if (u.protocol === 'http:' || u.protocol === 'https:') {
          return u.origin.toLowerCase();
        }
        if (u.protocol === 'tauri:' || u.protocol === 'ipc:' || u.protocol === 'asset:') {
          return `${u.protocol}//${(u.host || 'localhost').toLowerCase()}`;
        }
        if (u.protocol === 'file:') {
          return 'file://local';
        }
      } catch (_) {}
    }
    return 'app://inline';
  }

  function normalizeWebStorageOrigins(raw) {
    const origins = Object.create(null);
    if (!raw || typeof raw !== 'object') return origins;
    let totalKeys = 0;
    let totalBytes = 0;
    let originCount = 0;
    const putEntry = (orig, k, v) => {
      if (!orig || typeof k !== 'string' || k === '') return;
      const normOrig = String(orig).trim().toLowerCase();
      if (!normOrig || normOrig === 'null') return;
      const sv = String(v ?? '');
      let bucket = origins[normOrig];
      const hasBucket = !!bucket;
      if (!hasBucket) {
        if (originCount >= MAX_APP_WEBSTORAGE_ORIGINS) return;
        bucket = Object.create(null);
      }
      const exists = Object.prototype.hasOwnProperty.call(bucket, k);
      const oldBytes = exists ? (webStorageEncoder.encode(k).byteLength + webStorageEncoder.encode(bucket[k]).byteLength) : 0;
      const nextBytes = totalBytes - oldBytes + webStorageEncoder.encode(k).byteLength + webStorageEncoder.encode(sv).byteLength;
      const nextKeys = exists ? totalKeys : totalKeys + 1;
      if (nextKeys > MAX_APP_WEBSTORAGE_KEYS || nextBytes > MAX_APP_WEBSTORAGE_BYTES) return;
      if (!hasBucket) {
        origins[normOrig] = bucket;
        originCount++;
      }
      bucket[k] = sv;
      totalKeys = nextKeys;
      totalBytes = nextBytes;
    };
    if (raw.__v === 2 && raw.origins && typeof raw.origins === 'object') {
      for (const orig of Object.keys(raw.origins)) {
        const bucket = raw.origins[orig];
        if (!bucket || typeof bucket !== 'object') continue;
        for (const k of Object.keys(bucket)) {
          putEntry(orig, k, bucket[k]);
        }
      }
    } else {
      for (const k of Object.keys(raw)) {
        if (k === '' || k === '__v' || k === 'origins') continue;
        if (typeof raw[k] === 'string') {
          putEntry(DEFAULT_APP_WEBSTORAGE_ORIGIN, k, raw[k]);
        }
      }
    }
    return origins;
  }

  function resolveWebViewVirtualPath(cfg) {
    if (!/^https?:$/.test(location.protocol)) return '';
    let virtualPath = typeof cfg.urlPath === 'string' ? cfg.urlPath.trim() : '';
    if (!virtualPath) {
      const base = cfg.base || cfg.baseURL || '';
      if (!base) return '';
      try {
        const parsed = new URL(base, location.href);
        if (!/^(?:https?|tauri|asset):$/i.test(parsed.protocol)) return '';
        virtualPath = parsed.pathname + parsed.search + parsed.hash;
      } catch (_) { return ''; }
    }
    if (!virtualPath.startsWith('/') || virtualPath.startsWith('//')) return '';
    const pathOnly = virtualPath.split(/[?#]/)[0];
    if (/[\u0000-\u001f\u007f]/.test(pathOnly)) return '';
    if (/^\/(?:api|apps|runtime|studio|404\.html|_headers|_redirects|styles\.css|app\.js|worker\.js|version\.js|favicon\.|apple-touch-icon)(?:\/|$)/i.test(pathOnly)) return '';
    const lastSeg = pathOnly.slice(pathOnly.lastIndexOf('/') + 1);
    if (lastSeg.includes('.') && !/\.html?$/i.test(lastSeg)) return '';
    return virtualPath;
  }

  // Self-contained guest bootstrap executed inside opaque-origin sandboxed WebView iframes.
  // TOKEN: string mount token (srcdoc path — guest performs the parent handshake itself),
  // or an already-handshaked MessagePort (needsBoot path — index.html/404.html guard did it).
  function opaqueWebViewGuestMain(TOKEN_OR_PORT, localWebURLSrc, installWebXHRSrc, installWebElementsSrc) {
    'use strict';
    const TOKEN = typeof TOKEN_OR_PORT === 'string' ? TOKEN_OR_PORT : '';
    const NativeURL = window.URL;
    const NativeCreateObjectURL = NativeURL.createObjectURL.bind(NativeURL);
    const NativeRevokeObjectURL = NativeURL.revokeObjectURL.bind(NativeURL);
    const localWebURL = (0, eval)('(' + localWebURLSrc + ')');
    const installWebXHR = (0, eval)('(' + installWebXHRSrc + ')');
    const installWebElements = (0, eval)('(' + installWebElementsSrc + ')');

    function installOpaqueStorageFallback(w, notifyChange) {
      const MAX_STORAGE_BYTES = 5 * 1024 * 1024;
      const MAX_STORAGE_KEYS = 1024;
      const enc = typeof TextEncoder === 'function' ? new TextEncoder() : null;
      const utf8Bytes = (s) => (enc ? enc.encode(s).byteLength : s.length * 2);
      const throwQuotaError = () => {
        let err;
        try {
          err = new w.DOMException('The quota has been exceeded.', 'QuotaExceededError');
        } catch (_) {
          err = new Error('The quota has been exceeded.');
          err.name = 'QuotaExceededError';
        }
        throw err;
      };
      let localMapRef = null;
      function makeStorage(isLocal) {
        let map = Object.create(null);
        let keyCount = 0;
        let usedBytes = 0;
        if (isLocal) {
          localMapRef = {
            hydrate(initObj) {
              map = Object.create(null);
              keyCount = 0;
              usedBytes = 0;
              if (!initObj || typeof initObj !== 'object') return;
              for (const k of Object.keys(initObj)) {
                const sk = String(k);
                if (sk === '') continue;
                const sv = String(initObj[k] ?? '');
                const entryBytes = utf8Bytes(sk) + utf8Bytes(sv);
                if (keyCount + 1 > MAX_STORAGE_KEYS || usedBytes + entryBytes > MAX_STORAGE_BYTES) break;
                map[sk] = sv;
                keyCount++;
                usedBytes += entryBytes;
              }
            },
          };
        }
        const emit = (op, k, v) => {
          if (isLocal && typeof notifyChange === 'function') {
            try { notifyChange(op, k, v); } catch (_) {}
          }
        };
        const setEntry = (rawKey, rawVal) => {
          const sk = String(rawKey);
          if (sk === '') return;
          const sv = String(rawVal);
          const has = Object.prototype.hasOwnProperty.call(map, sk);
          if (has && map[sk] === sv) return;
          const oldBytes = has ? (utf8Bytes(sk) + utf8Bytes(map[sk])) : 0;
          const nextBytes = usedBytes - oldBytes + utf8Bytes(sk) + utf8Bytes(sv);
          const nextKeys = has ? keyCount : keyCount + 1;
          if (nextKeys > MAX_STORAGE_KEYS || nextBytes > MAX_STORAGE_BYTES) {
            throwQuotaError();
          }
          map[sk] = sv;
          keyCount = nextKeys;
          usedBytes = nextBytes;
          emit('set', sk, sv);
        };
        const removeEntry = (rawKey) => {
          const sk = String(rawKey);
          if (sk === '' || !Object.prototype.hasOwnProperty.call(map, sk)) return;
          usedBytes -= (utf8Bytes(sk) + utf8Bytes(map[sk]));
          keyCount--;
          delete map[sk];
          emit('remove', sk, '');
        };
        const clearEntries = () => {
          if (keyCount === 0) return;
          map = Object.create(null);
          keyCount = 0;
          usedBytes = 0;
          emit('clear', '', '');
        };
        const api = {
          get length() { return keyCount; },
          key(n) { const ks = Object.keys(map); return n >= 0 && n < ks.length ? ks[n] : null; },
          getItem(k) { const s = String(k); return Object.prototype.hasOwnProperty.call(map, s) ? map[s] : null; },
          setItem(k, v) { setEntry(k, v); },
          removeItem(k) { removeEntry(k); },
          clear() { clearEntries(); },
        };
        if (typeof Proxy !== 'function') return api;
        return new Proxy(api, {
          get(target, prop, receiver) {
            if (typeof prop === 'string' && !(prop in target)) {
              return Object.prototype.hasOwnProperty.call(map, prop) ? map[prop] : undefined;
            }
            const v = Reflect.get(target, prop, receiver);
            return typeof v === 'function' ? v.bind(target) : v;
          },
          set(target, prop, value) {
            if (typeof prop === 'string' && !(prop in target)) {
              setEntry(prop, value);
              return true;
            }
            return Reflect.set(target, prop, value);
          },
          deleteProperty(target, prop) {
            if (typeof prop === 'string' && !(prop in target)) {
              removeEntry(prop);
              return true;
            }
            return true;
          },
          has(target, prop) {
            return (prop in target) || (typeof prop === 'string' && Object.prototype.hasOwnProperty.call(map, prop));
          },
          ownKeys() {
            return Object.keys(map);
          },
          getOwnPropertyDescriptor(target, prop) {
            if (typeof prop === 'string' && Object.prototype.hasOwnProperty.call(map, prop)) {
              return { value: map[prop], writable: true, enumerable: true, configurable: true };
            }
            return Object.getOwnPropertyDescriptor(target, prop);
          },
        });
      }
      function makeIndexedDB() {
        const dbs = new Map();
        const deferMicro = (fn) => Promise.resolve().then(fn);
        const mkErr = (msg, name) => {
          try { return new DOMException(msg, name); } catch (_) {
            const e = new Error(msg);
            e.name = name;
            return e;
          }
        };
        function makeReq(tx) {
          const lsMap = Object.create(null);
          const req = {
            result: undefined,
            error: null,
            transaction: tx || null,
            readyState: 'pending',
            onsuccess: null,
            onerror: null,
            onupgradeneeded: null,
            onblocked: null,
            addEventListener(t, fn) {
              if (typeof fn !== 'function') return;
              (lsMap[t] = lsMap[t] || []).push(fn);
            },
            removeEventListener(t, fn) {
              const a = lsMap[t];
              if (!a) return;
              const i = a.indexOf(fn);
              if (i >= 0) a.splice(i, 1);
            },
            _fire(type, extra) {
              let prevented = false;
              const ev = Object.assign({
                type,
                target: req,
                currentTarget: req,
                preventDefault() { prevented = true; },
                get defaultPrevented() { return prevented; },
              }, extra || {});
              const h = req['on' + type];
              if (typeof h === 'function') { try { h.call(req, ev); } catch (_) {} }
              for (const fn of (lsMap[type] || []).slice()) { try { fn.call(req, ev); } catch (_) {} }
              return ev;
            },
          };
          return req;
        }
        function buildDBHandle(rec) {
          let activeUpgTx = null;
          const makeStoreHandle = (tx, srec) => {
            const ensureActive = () => {
              if (tx._aborted || tx._finished) throw mkErr('The transaction is not active.', 'TransactionInactiveError');
            };
            const ensureWritable = () => {
              ensureActive();
              if (tx.mode === 'readonly') throw mkErr('Cannot write in a readonly transaction.', 'ReadOnlyError');
            };
            const writeOp = (val, key, isAdd) => {
              ensureWritable();
              const req = makeReq(tx);
              tx._pending++;
              deferMicro(() => {
                if (tx._aborted) {
                  req.error = mkErr('The transaction was aborted.', 'AbortError');
                  req.readyState = 'done';
                  req._fire('error');
                  tx._doneOne();
                  return;
                }
                let k = key;
                if (k === undefined && srec.keyPath && val && typeof val === 'object') k = val[srec.keyPath];
                if (k === undefined && srec.autoIncrement) {
                  k = ++srec.seq;
                  if (srec.keyPath && val && typeof val === 'object') val[srec.keyPath] = k;
                }
                if (isAdd && srec.data.has(k)) {
                  const cerr = mkErr('Key already exists in the object store.', 'ConstraintError');
                  req.error = cerr;
                  req.readyState = 'done';
                  const ev = req._fire('error');
                  tx.error = cerr;
                  tx._fireTx('error', { error: cerr });
                  if (!ev.defaultPrevented) tx.abort(cerr);
                  tx._doneOne();
                  return;
                }
                srec.data.set(k, val);
                req.result = k;
                req.readyState = 'done';
                req._fire('success');
                tx._doneOne();
              });
              return req;
            };
            return {
              name: srec.name,
              keyPath: srec.keyPath,
              autoIncrement: srec.autoIncrement,
              transaction: tx,
              indexNames: { length: 0, contains() { return false; } },
              createIndex(name) { return { name }; },
              index(name) { return { name, get(k) { return makeStoreHandle(tx, srec).get(k); } }; },
              put(val, key) { return writeOp(val, key, false); },
              add(val, key) { return writeOp(val, key, true); },
              get(key) {
                ensureActive();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) { req.error = mkErr('Aborted', 'AbortError'); req.readyState = 'done'; req._fire('error'); tx._doneOne(); return; }
                  req.result = srec.data.get(key);
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
              getAll() {
                ensureActive();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) { req.error = mkErr('Aborted', 'AbortError'); req.readyState = 'done'; req._fire('error'); tx._doneOne(); return; }
                  req.result = Array.from(srec.data.values());
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
              getAllKeys() {
                ensureActive();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) { req.error = mkErr('Aborted', 'AbortError'); req.readyState = 'done'; req._fire('error'); tx._doneOne(); return; }
                  req.result = Array.from(srec.data.keys());
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
              count() {
                ensureActive();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) { req.error = mkErr('Aborted', 'AbortError'); req.readyState = 'done'; req._fire('error'); tx._doneOne(); return; }
                  req.result = srec.data.size;
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
              delete(key) {
                ensureWritable();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) {
                    req.error = mkErr('The transaction was aborted.', 'AbortError');
                    req.readyState = 'done';
                    req._fire('error');
                    tx._doneOne();
                    return;
                  }
                  srec.data.delete(key);
                  req.result = undefined;
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
              clear() {
                ensureWritable();
                const req = makeReq(tx);
                tx._pending++;
                deferMicro(() => {
                  if (tx._aborted) {
                    req.error = mkErr('The transaction was aborted.', 'AbortError');
                    req.readyState = 'done';
                    req._fire('error');
                    tx._doneOne();
                    return;
                  }
                  srec.data.clear();
                  req.result = undefined;
                  req.readyState = 'done';
                  req._fire('success');
                  tx._doneOne();
                });
                return req;
              },
            };
          };
          const makeTx = (mode, snapshotBefore) => {
            const txLs = Object.create(null);
            const tx = {
              db: null,
              mode: mode || 'readonly',
              error: null,
              oncomplete: null,
              onerror: null,
              onabort: null,
              _pending: 0,
              _finished: false,
              _aborted: false,
              addEventListener(t, fn) { if (typeof fn !== 'function') return; (txLs[t] = txLs[t] || []).push(fn); },
              removeEventListener(t, fn) { const a = txLs[t]; if (a) { const i = a.indexOf(fn); if (i >= 0) a.splice(i, 1); } },
              _fireTx(type, extra) {
                const ev = Object.assign({ type, target: tx, currentTarget: tx }, extra || {});
                const h = tx['on' + type];
                if (typeof h === 'function') { try { h.call(tx, ev); } catch (_) {} }
                for (const fn of (txLs[type] || []).slice()) { try { fn.call(tx, ev); } catch (_) {} }
              },
              objectStore(sName) {
                const srec = rec.stores.get(String(sName));
                if (!srec) throw mkErr('Object store not found: ' + sName, 'NotFoundError');
                return makeStoreHandle(tx, srec);
              },
              commit() { tx._maybeComplete(); },
              abort(reason) {
                if (tx._finished) return;
                tx._finished = true;
                tx._aborted = true;
                if (reason && !tx.error) tx.error = reason;
                if (snapshotBefore) snapshotBefore();
                const fireAbort = () => {
                  if (tx._abortFired) return;
                  tx._abortFired = true;
                  tx._fireTx('abort');
                };
                if (tx._pending === 0) {
                  deferMicro(fireAbort);
                } else {
                  tx._onAbortSettled = fireAbort;
                }
              },
              _doneOne() {
                if (tx._pending > 0) tx._pending--;
                if (tx._aborted) {
                  if (tx._pending === 0 && tx._onAbortSettled) {
                    const fn = tx._onAbortSettled;
                    tx._onAbortSettled = null;
                    deferMicro(fn);
                  }
                  return;
                }
                tx._maybeComplete();
              },
              _maybeComplete() {
                if (tx._finished || tx._aborted || tx._pending > 0) return;
                deferMicro(() => {
                  if (tx._finished || tx._aborted || tx._pending > 0) return;
                  tx._finished = true;
                  tx._fireTx('complete');
                });
              },
            };
            deferMicro(() => tx._maybeComplete());
            return tx;
          };
          const db = {
            name: rec.name,
            get version() { return rec.version; },
            get objectStoreNames() {
              const arr = Array.from(rec.stores.keys());
              arr.contains = (n) => rec.stores.has(String(n));
              return arr;
            },
            createObjectStore(sName, opts) {
              if (!activeUpgTx || activeUpgTx._aborted || activeUpgTx._finished) {
                throw mkErr('createObjectStore called outside versionchange transaction.', 'InvalidStateError');
              }
              const nm = String(sName);
              if (rec.stores.has(nm)) {
                throw mkErr('Object store already exists: ' + nm, 'ConstraintError');
              }
              const srec = {
                name: nm,
                keyPath: (opts && opts.keyPath) || null,
                autoIncrement: !!(opts && opts.autoIncrement),
                seq: 0,
                data: new Map(),
              };
              rec.stores.set(nm, srec);
              return makeStoreHandle(activeUpgTx, srec);
            },
            deleteObjectStore(sName) {
              if (!activeUpgTx || activeUpgTx._aborted || activeUpgTx._finished) {
                throw mkErr('deleteObjectStore called outside versionchange transaction.', 'InvalidStateError');
              }
              rec.stores.delete(String(sName));
            },
            transaction(_names, mode, rollbackFn) {
              const effMode = mode || 'readonly';
              let rb = rollbackFn;
              if (!rb && effMode === 'readwrite') {
                const snap = new Map(Array.from(rec.stores.entries(), ([k, v]) => [k, { seq: v.seq, data: new Map(v.data) }]));
                rb = () => {
                  for (const [k, st] of snap.entries()) {
                    const cur = rec.stores.get(k);
                    if (cur) {
                      cur.seq = st.seq;
                      cur.data = new Map(st.data);
                    }
                  }
                };
              }
              const tx = makeTx(effMode, rb);
              tx.db = db;
              return tx;
            },
            _beginUpgrade(rollbackFn) {
              const tx = db.transaction([], 'versionchange', rollbackFn);
              activeUpgTx = tx;
              return tx;
            },
            _endUpgrade() { activeUpgTx = null; },
            close() {},
            addEventListener() {},
            removeEventListener() {},
          };
          return db;
        }
        return {
          open(name, version) {
            if (arguments.length === 0) throw new TypeError("Failed to execute 'open' on 'IDBFactory': 1 argument required.");
            const nm = String(name);
            let reqVer;
            if (version !== undefined) {
              const num = Number(version);
              if (!Number.isFinite(num) || Math.trunc(num) <= 0 || num > Number.MAX_SAFE_INTEGER) {
                throw new TypeError("Failed to execute 'open' on 'IDBFactory': Invalid version.");
              }
              reqVer = Math.trunc(num);
            }
            const req = makeReq(null);
            deferMicro(() => {
              const existed = dbs.has(nm);
              let rec = dbs.get(nm);
              const oldVersion = rec ? rec.version : 0;
              if (rec && reqVer !== undefined && reqVer < rec.version) {
                req.error = mkErr('The requested version (' + reqVer + ') is less than the existing version (' + rec.version + ').', 'VersionError');
                req.readyState = 'done';
                req._fire('error');
                return;
              }
              const targetVer = reqVer !== undefined ? reqVer : (rec ? rec.version : 1);
              const needUpgrade = !rec || targetVer > rec.version;
              const prevStores = rec ? new Map(Array.from(rec.stores.entries(), ([k, v]) => [k, { ...v, data: new Map(v.data) }])) : null;
              if (!rec) {
                rec = { name: nm, version: targetVer, stores: new Map() };
                dbs.set(nm, rec);
              } else if (needUpgrade) {
                rec.version = targetVer;
              }
              const db = buildDBHandle(rec);
              req.result = db;
              if (needUpgrade) {
                const rollback = () => {
                  if (!existed) dbs.delete(nm);
                  else if (prevStores) { rec.version = oldVersion; rec.stores = prevStores; }
                };
                const upgTx = db._beginUpgrade(rollback);
                req.transaction = upgTx;
                upgTx.addEventListener('complete', () => {
                  db._endUpgrade();
                  req.transaction = null;
                  req.readyState = 'done';
                  req._fire('success');
                });
                upgTx.addEventListener('abort', () => {
                  db._endUpgrade();
                  req.transaction = null;
                  req.result = undefined;
                  req.error = mkErr('The upgrade transaction was aborted.', 'AbortError');
                  req.readyState = 'done';
                  req._fire('error');
                });
                req._fire('upgradeneeded', { oldVersion, newVersion: targetVer });
                return;
              }
              req.readyState = 'done';
              req._fire('success');
            });
            return req;
          },
          deleteDatabase(name) {
            const req = makeReq(null);
            deferMicro(() => {
              dbs.delete(String(name));
              req.result = undefined;
              req.readyState = 'done';
              req._fire('success');
            });
            return req;
          },
          cmp(a, b) { return a < b ? -1 : (a > b ? 1 : 0); },
        };
      }
      let ls = null, ss = null, idb = null, cookieJar = null, histHooked = false, histState = null;
      try { void w.localStorage.length; } catch (_) {
        ls = makeStorage(true);
        try { Object.defineProperty(w, 'localStorage', { value: ls, configurable: true }); } catch (__) {}
      }
      try { void w.sessionStorage.length; } catch (_) {
        ss = makeStorage(false);
        try { Object.defineProperty(w, 'sessionStorage', { value: ss, configurable: true }); } catch (__) {}
      }
      let needIDBShim = w.origin === 'null';
      if (!needIDBShim) {
        try {
          if (!w.indexedDB) needIDBShim = true;
        } catch (_) {
          needIDBShim = true;
        }
      }
      if (needIDBShim) {
        idb = makeIndexedDB();
        try { Object.defineProperty(w, 'indexedDB', { value: idb, configurable: true }); } catch (_) {}
      }
      function reapplyDocStorage() {
        if (ls) { try { Object.defineProperty(w, 'localStorage', { value: ls, configurable: true }); } catch (_) {} }
        if (ss) { try { Object.defineProperty(w, 'sessionStorage', { value: ss, configurable: true }); } catch (_) {} }
        if (idb) { try { Object.defineProperty(w, 'indexedDB', { value: idb, configurable: true }); } catch (_) {} }
        try { void w.document.cookie; } catch (_) {
          cookieJar = cookieJar || Object.create(null);
          try {
            Object.defineProperty(w.document, 'cookie', {
              configurable: true,
              get() { return Object.keys(cookieJar).map(k => k + '=' + cookieJar[k]).join('; '); },
              set(v) {
                const parts = String(v || '').split(';');
                const eq = parts[0].indexOf('=');
                if (eq <= 0) return;
                const name = parts[0].slice(0, eq).trim();
                const val = parts[0].slice(eq + 1).trim();
                let expired = false;
                for (let i = 1; i < parts.length; i++) {
                  const attr = parts[i].trim();
                  const aeq = attr.indexOf('=');
                  const ak = (aeq > 0 ? attr.slice(0, aeq) : attr).trim().toLowerCase();
                  const av = aeq > 0 ? attr.slice(aeq + 1).trim() : '';
                  if (ak === 'max-age' && Number(av) <= 0) expired = true;
                  if (ak === 'expires' && Date.parse(av) <= Date.now()) expired = true;
                }
                if (expired) delete cookieJar[name];
                else cookieJar[name] = val;
              },
            });
          } catch (__) {}
        }
        if (w.history && !histHooked) {
          histHooked = true;
          const origPush = w.history.pushState;
          const origReplace = w.history.replaceState;
          const origStateDesc = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(w.history) || {}, 'state') ||
            Object.getOwnPropertyDescriptor(w.history, 'state');
          let useFallbackState = false;
          if (typeof origPush === 'function') {
            w.history.pushState = function (state, title, url) {
              histState = state;
              try { return origPush.call(this, state, title, url); } catch (_) { useFallbackState = true; }
            };
          }
          if (typeof origReplace === 'function') {
            w.history.replaceState = function (state, title, url) {
              histState = state;
              try { return origReplace.call(this, state, title, url); } catch (_) { useFallbackState = true; }
            };
          }
          try {
            Object.defineProperty(w.history, 'state', {
              configurable: true,
              get() {
                if (useFallbackState) return histState;
                if (origStateDesc && typeof origStateDesc.get === 'function') {
                  try { return origStateDesc.get.call(this); } catch (_) { useFallbackState = true; return histState; }
                }
                return histState;
              },
            });
          } catch (__) {}
        }
      }
      reapplyDocStorage.hydrateLocal = (initObj) => {
        if (localMapRef) localMapRef.hydrate(initObj);
      };
      return reapplyDocStorage;
    }

    const bootPort = typeof TOKEN_OR_PORT !== 'string' ? TOKEN_OR_PORT : null;
    const ch = bootPort ? null : new MessageChannel();
    const port = bootPort || ch.port1;
    let alive = true;
    let suppressStorageSync = false;
    const reapplyStorage = installOpaqueStorageFallback(window, (op, key, value) => {
      if (!alive || suppressStorageSync) return;
      try { port.postMessage({ type: 'webStorageSync', op, key, value }); } catch (_) {}
    });
    let reqSeq = 1;
    let inFlightIpc = 0;
    let activeInstallBridges = null;
    const pendingRpc = new Map();
    const staticBlobs = new Set();
    const dynamicBlobs = new Set();

    function rpcCall(payload, signal, transfer) {
      return new Promise((resolve, reject) => {
        if (signal?.aborted) {
          reject(signal.reason || new DOMException('The operation was aborted.', 'AbortError'));
          return;
        }
        if (!alive) {
          reject(new DOMException('Page closed', 'AbortError'));
          return;
        }
        const reqId = reqSeq++;
        let onAbort = null;
        if (signal) {
          onAbort = () => {
            pendingRpc.delete(reqId);
            try { port.postMessage({ type: 'rpcAbort', reqId }); } catch (_) {}
            reject(signal.reason || new DOMException('The operation was aborted.', 'AbortError'));
          };
          signal.addEventListener('abort', onAbort, { once: true });
        }
        pendingRpc.set(reqId, {
          resolve(v) {
            if (signal && onAbort) signal.removeEventListener('abort', onAbort);
            resolve(v);
          },
          reject(e) {
            if (signal && onAbort) signal.removeEventListener('abort', onAbort);
            reject(e);
          },
        });
        port.postMessage({ ...payload, reqId }, transfer || []);
      });
    }

    function escapeRe(s) {
      return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    }

    function stripRestrictiveCSP(html) {
      if (typeof html !== 'string') return '';
      return html.replace(/<meta[^>]+http-equiv\s*=\s*["']?Content-Security-Policy["']?[^>]*>/gi, '');
    }

    async function encodeBodyBase64(body) {
      if (body === undefined || body === null) return '';
      let bytes;
      if (typeof body === 'string') bytes = new TextEncoder().encode(body);
      else if (body instanceof ArrayBuffer) bytes = new Uint8Array(body);
      else if (ArrayBuffer.isView(body)) bytes = new Uint8Array(body.buffer, body.byteOffset, body.byteLength);
      else if (typeof Blob !== 'undefined' && body instanceof Blob) bytes = new Uint8Array(await body.arrayBuffer());
      else bytes = new TextEncoder().encode(String(body));
      let bin = '';
      const CH = 0x8000;
      for (let i = 0; i < bytes.length; i += CH) {
        bin += String.fromCharCode.apply(null, bytes.subarray(i, Math.min(bytes.length, i + CH)));
      }
      return btoa(bin);
    }

    const origMM = window.matchMedia ? window.matchMedia.bind(window) : null;
    const mqlList = [];
    let curTheme = 'dark';
    const mobileEnv = {
      enabled: false,
      platform: '',
      userAgent: '',
      touchEmulation: false,
    };
    window.__wasmanySetTheme = function (m) {
      curTheme = m === 'light' ? 'light' : 'dark';
      try {
        if (document.documentElement) {
          document.documentElement.style.colorScheme = curTheme;
          document.documentElement.dataset.wasmanyTheme = curTheme;
        }
      } catch (_) {}
      for (const item of mqlList) {
        const ev = { matches: item.matches, media: item.media };
        if (typeof item.onchange === 'function') { try { item.onchange(ev); } catch (_) {} }
        for (const fn of item._ls) { try { fn(ev); } catch (_) {} }
      }
    };
    const makeStaticMQL = (qs, matched) => ({
      media: qs,
      matches: !!matched,
      onchange: null,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
      dispatchEvent() { return true; },
    });
    if (origMM) {
      window.matchMedia = function (q) {
        const qs = String(q || '');
        const d = /prefers-color-scheme\s*:\s*dark/i.test(qs);
        const l = /prefers-color-scheme\s*:\s*light/i.test(qs);
        if (d || l) {
          const ls = [];
          const obj = {
            media: qs,
            _ls: ls,
            onchange: null,
            get matches() { return d ? curTheme === 'dark' : curTheme === 'light'; },
            addEventListener(_, fn) { if (typeof fn === 'function' && ls.indexOf(fn) < 0) ls.push(fn); },
            removeEventListener(_, fn) { const i = ls.indexOf(fn); if (i >= 0) ls.splice(i, 1); },
            addListener(fn) { this.addEventListener('change', fn); },
            removeListener(fn) { this.removeEventListener('change', fn); },
            dispatchEvent() { return true; },
          };
          mqlList.push(obj);
          return obj;
        }
        if (mobileEnv.enabled) {
          const trimmed = qs.trim();
          if (/^\(\s*(?:any-)?pointer\s*:\s*coarse\s*\)$/i.test(trimmed)) return makeStaticMQL(qs, true);
          if (/^\(\s*(?:any-)?pointer\s*:\s*fine\s*\)$/i.test(trimmed)) return makeStaticMQL(qs, false);
          if (/^\(\s*(?:any-)?hover\s*:\s*none\s*\)$/i.test(trimmed)) return makeStaticMQL(qs, true);
          if (/^\(\s*(?:any-)?hover\s*:\s*hover\s*\)$/i.test(trimmed)) return makeStaticMQL(qs, false);
          if (/\(\s*(?:any-)?(?:pointer|hover)\s*:/i.test(trimmed)) {
            const rewritten = trimmed
              .replace(/\(\s*(?:any-)?pointer\s*:\s*coarse\s*\)/gi, 'all')
              .replace(/\(\s*(?:any-)?pointer\s*:\s*fine\s*\)/gi, 'not all')
              .replace(/\(\s*(?:any-)?hover\s*:\s*none\s*\)/gi, 'all')
              .replace(/\(\s*(?:any-)?hover\s*:\s*hover\s*\)/gi, 'not all');
            return origMM(rewritten);
          }
        }
        return origMM(q);
      };
    }
    const onWindowThemeMessage = (e) => {
      if (e && e.data && e.data.__wasmanyTheme) window.__wasmanySetTheme(e.data.__wasmanyTheme);
    };
    window.addEventListener('message', onWindowThemeMessage);

    const DEFAULT_MOBILE_UA = {
      android: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36',
      ios: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148',
    };
    const defineNavigatorProp = (prop, getter) => {
      try {
        if (window.navigator) {
          Object.defineProperty(window.navigator, prop, { get: getter, configurable: true });
          return;
        }
      } catch (_) {}
      try {
        if (typeof Navigator !== 'undefined' && Navigator.prototype) {
          Object.defineProperty(Navigator.prototype, prop, { get: getter, configurable: true });
        }
      } catch (_) {}
    };
    const applyMobileNavigatorSpoof = () => {
      if (!mobileEnv.enabled) return;
      const ua = mobileEnv.userAgent || DEFAULT_MOBILE_UA[mobileEnv.platform] || DEFAULT_MOBILE_UA.android;
      const isIOS = mobileEnv.platform === 'ios';
      const appVersion = ua.replace(/^Mozilla\//, '');
      const navPlatform = isIOS ? 'iPhone' : 'Linux armv81';
      const navVendor = isIOS ? 'Apple Computer, Inc.' : 'Google Inc.';
      defineNavigatorProp('userAgent', () => ua);
      defineNavigatorProp('appVersion', () => appVersion);
      defineNavigatorProp('platform', () => navPlatform);
      defineNavigatorProp('vendor', () => navVendor);
      defineNavigatorProp('maxTouchPoints', () => 5);
      if (isIOS) {
        defineNavigatorProp('userAgentData', () => undefined);
      } else {
        const uaData = {
          mobile: true,
          platform: 'Android',
          brands: [
            { brand: 'Chromium', version: '126' },
            { brand: 'Google Chrome', version: '126' },
            { brand: 'Not-A.Brand', version: '99' },
          ],
          getHighEntropyValues: async (hints) => {
            const out = {
              mobile: true,
              platform: 'Android',
              platformVersion: '14.0.0',
              model: 'Pixel 8',
              architecture: 'arm',
              bitness: '64',
              uaFullVersion: '126.0.6478.122',
              fullVersionList: [
                { brand: 'Chromium', version: '126.0.6478.122' },
                { brand: 'Google Chrome', version: '126.0.6478.122' },
              ],
            };
            if (!Array.isArray(hints)) return out;
            const filtered = { brands: uaData.brands, mobile: true, platform: 'Android' };
            for (const h of hints) if (Object.prototype.hasOwnProperty.call(out, h)) filtered[h] = out[h];
            return filtered;
          },
          toJSON: () => ({ brands: uaData.brands, mobile: true, platform: 'Android' }),
        };
        defineNavigatorProp('userAgentData', () => uaData);
      }
      for (const prop of ['ontouchstart', 'ontouchmove', 'ontouchend', 'ontouchcancel']) {
        if (!(prop in window)) {
          try { Object.defineProperty(window, prop, { value: null, writable: true, configurable: true }); } catch (_) {}
        }
        if (typeof HTMLElement !== 'undefined' && HTMLElement.prototype && !(prop in HTMLElement.prototype)) {
          try { Object.defineProperty(HTMLElement.prototype, prop, { value: null, writable: true, configurable: true }); } catch (_) {}
        }
      }
    };

    // Suppress host desktop browser contextmenu when unhandled inside mobile WebViews.
    const onMobileContextMenuBubble = (e) => {
      if (!mobileEnv.enabled) return;
      if (!e.defaultPrevented) e.preventDefault();
    };

    // Desktop Mouse -> Mobile Touch hybrid emulation for mobile WebViews.
    // - Real touch input (pointerType === 'touch') passes through untouched.
    // - Elements that claim touchstart (preventDefault) or prefer touch (canvas / touch-action:none)
    //   run in full touch mode (enabling drag handles, sliders, touch games).
    // - Holding mouse still >= 450ms triggers mobile long-press (selection menus, context menus).
    // - Immediate desktop mouse click-and-drag (< 450ms) cancels synthetic touch cleanly and
    //   yields to native mouse drag-selection / drag-and-drop, while rapid multi-clicks stay native.
    let touchState = null;
    let nextTouchId = 1;
    let swallowMouseUpUntil = 0;
    let swallowTrustedClickUntil = 0;
    let lastQuickTapUpAt = 0;
    let lastQuickTapX = 0;
    let lastQuickTapY = 0;
    let lastUserActivationAt = 0;
    let inSpeculativeTouchStart = false;
    const listenerCapture = (options) => typeof options === 'boolean' ? options : !!(options && options.capture);
    const commitSpeculativeMouseDown = (st) => {
      const pending = st.pendingMouseDown;
      st.pendingMouseDown = null;
      if (!pending) return;
      for (const reg of pending) {
        if (reg.options && reg.options.signal && reg.options.signal.aborted) continue;
        reg.add.call(reg.target, 'mousedown', reg.listener, reg.options);
      }
    };

    const wrapSpeculativeAddRemove = (targetObj) => {
      if (!targetObj || typeof targetObj.addEventListener !== 'function' || targetObj.__wasmanySpecHooked) return;
      const origETAdd = targetObj.addEventListener;
      const origETRemove = typeof targetObj.removeEventListener === 'function' ? targetObj.removeEventListener : null;
      try {
        Object.defineProperty(targetObj, '__wasmanySpecHooked', { value: true });
        targetObj.addEventListener = function (type, listener, options) {
          if (inSpeculativeTouchStart && touchState && type === 'mousedown' && listener && (typeof listener === 'function' || typeof listener === 'object')) {
            const capture = listenerCapture(options);
            const pending = touchState.pendingMouseDown || (touchState.pendingMouseDown = []);
            if (pending.some((reg) => reg.target === this && reg.listener === listener && reg.capture === capture && !(reg.options && reg.options.signal && reg.options.signal.aborted))) return;
            const savedOptions = options && typeof options === 'object'
              ? { capture, once: !!options.once, passive: !!options.passive, signal: options.signal }
              : capture;
            if (savedOptions && savedOptions.signal && savedOptions.signal.aborted) return;
            pending.push({ target: this, listener, capture, options: savedOptions, add: origETAdd });
            return;
          }
          return origETAdd.call(this, type, listener, options);
        };
        if (origETRemove) {
          targetObj.removeEventListener = function (type, listener, options) {
            if (type === 'mousedown' && touchState && touchState.pendingMouseDown) {
              const capture = listenerCapture(options);
              touchState.pendingMouseDown = touchState.pendingMouseDown.filter((reg) =>
                reg.target !== this || reg.listener !== listener || reg.capture !== capture);
            }
            return origETRemove.call(this, type, listener, options);
          };
        }
      } catch (_) {}
    };

    const MAX_CLIPBOARD_BYTES = 2 * 1024 * 1024;
    const USER_GESTURE_WINDOW_MS = 5000;
    const utf8Encoder = typeof TextEncoder === 'function' ? new TextEncoder() : null;
    const clipboardByteLength = (str) => (utf8Encoder ? utf8Encoder.encode(str).byteLength : str.length * 2);
    const noteUserActivation = (e) => {
      if (!e || e.isTrusted !== false) lastUserActivationAt = Date.now();
    };
    const makeDomErr = (msg, name) => {
      try {
        if (typeof DOMException === 'function') return new DOMException(msg, name);
      } catch (_) {}
      const err = new Error(msg);
      err.name = name || 'Error';
      return err;
    };
    const requestHostClipboardWrite = async (rawText) => {
      if (!alive) throw makeDomErr('Page closed', 'AbortError');
      const text = rawText === undefined || rawText === null ? '' : String(rawText);
      if (clipboardByteLength(text) > MAX_CLIPBOARD_BYTES) {
        throw makeDomErr('Clipboard text exceeds 2 MiB limit', 'DataError');
      }
      if (Date.now() - lastUserActivationAt > USER_GESTURE_WINDOW_MS) {
        throw makeDomErr('Clipboard write requires a recent user gesture', 'NotAllowedError');
      }
      const res = await rpcCall({ type: 'clipboardWrite', text });
      if (res && res.ok === false) {
        throw makeDomErr(res.error || 'Clipboard write failed', 'NotAllowedError');
      }
    };
    const origExecCommand = typeof Document !== 'undefined' && Document.prototype && typeof Document.prototype.execCommand === 'function'
      ? Document.prototype.execCommand
      : null;
    const readSelectedTextForCopy = () => {
      try {
        const active = document.activeElement;
        if (active && (active.tagName === 'TEXTAREA' || active.tagName === 'INPUT') && typeof active.selectionStart === 'number' && typeof active.selectionEnd === 'number' && active.selectionEnd > active.selectionStart) {
          return String(active.value || '').slice(active.selectionStart, active.selectionEnd);
        }
      } catch (_) {}
      try {
        const sel = typeof window.getSelection === 'function' ? window.getSelection() : null;
        if (sel && !sel.isCollapsed) return String(sel.toString() || '');
      } catch (_) {}
      return '';
    };
    const clipboardShimObj = {
      writeText: (text) => requestHostClipboardWrite(text),
      write: async (items) => {
        if (!Array.isArray(items) || !items.length) {
          throw makeDomErr('Clipboard items must be a non-empty array', 'NotAllowedError');
        }
        for (const item of items) {
          if (item && typeof item.getType === 'function' && Array.isArray(item.types) && item.types.includes('text/plain')) {
            const blob = await item.getType('text/plain');
            const txt = blob && typeof blob.text === 'function' ? await blob.text() : '';
            await requestHostClipboardWrite(txt);
            return;
          }
        }
        throw makeDomErr('Only text/plain clipboard items are supported', 'NotAllowedError');
      },
      readText: () => Promise.reject(makeDomErr('Clipboard read is disabled in sandboxed WebView', 'NotAllowedError')),
      read: () => Promise.reject(makeDomErr('Clipboard read is disabled in sandboxed WebView', 'NotAllowedError')),
    };
    let activeClipboardCommand = null;
    const clipboardTransfers = new WeakMap();
    const isClipboardText = (format) => {
      const fmt = String(format || '').toLowerCase();
      return fmt === 'text/plain' || fmt === 'text';
    };
    const commitClipboardEvent = (record) => {
      if (record.committed) return false;
      record.committed = true;
      const dt = record.event && record.event.clipboardData;
      if (dt && clipboardTransfers.get(dt) === record) clipboardTransfers.set(dt, null);
      let text = record.text;
      if (text === null && !record.touched && !(record.event && record.event.defaultPrevented)) {
        text = record.selected;
      }
      if (typeof text !== 'string' || (!text.length && !record.touched) || !alive ||
          Date.now() - lastUserActivationAt > USER_GESTURE_WINDOW_MS ||
          clipboardByteLength(text) > MAX_CLIPBOARD_BYTES) return false;
      requestHostClipboardWrite(text).catch(() => {});
      return true;
    };
    const onClipboardEventCapture = (e) => {
      const command = activeClipboardCommand;
      const fromCommand = command && command.type === e.type && !command.record;
      const record = {
        event: e, text: null, touched: false, committed: false,
        selected: fromCommand ? command.selected : readSelectedTextForCopy(),
      };
      if (fromCommand) command.record = record;
      const dt = e.clipboardData;
      if (dt && typeof dt.setData === 'function') {
        const hooked = clipboardTransfers.has(dt);
        clipboardTransfers.set(dt, record);
        if (!hooked) {
          const origSetData = dt.setData;
          const origClearData = dt.clearData;
          try {
            dt.setData = function (format, data) {
              const result = origSetData.apply(this, arguments);
              const current = clipboardTransfers.get(this);
              if (current && !current.committed) {
                current.touched = true;
                if (isClipboardText(format)) current.text = String(data);
              }
              return result;
            };
            if (typeof origClearData === 'function') {
              dt.clearData = function (format) {
                const result = origClearData.apply(this, arguments);
                const current = clipboardTransfers.get(this);
                if (current && !current.committed && (format === undefined || isClipboardText(format))) {
                  current.touched = true;
                  current.text = null;
                }
                return result;
              };
            }
          } catch (_) {}
        }
      }
      // Native event dispatch may run microtasks between listeners.
      if (!fromCommand) NativeSetTimeout(() => commitClipboardEvent(record), 0);
    };
    const applyClipboardShim = () => {
      defineNavigatorProp('clipboard', () => clipboardShimObj);
      if (origExecCommand && typeof Document !== 'undefined' && Document.prototype) {
        try {
          Document.prototype.execCommand = function (cmd, showUI, value) {
            const lc = String(cmd || '').toLowerCase();
            const isCopy = lc === 'copy' || lc === 'cut';
            const previous = activeClipboardCommand;
            const command = isCopy ? { type: lc, selected: readSelectedTextForCopy(), record: null } : null;
            if (command) activeClipboardCommand = command;
            let ok = false;
            try {
              ok = !!origExecCommand.call(this, cmd, showUI, value);
            } catch (_) {
            } finally {
              activeClipboardCommand = previous;
            }
            if (!command) return ok;
            const bridged = commitClipboardEvent(command.record || {
              event: null, text: null, touched: false, committed: false, selected: command.selected,
            });
            return ok || (lc === 'copy' && bridged);
          };
        } catch (_) {}
      }
    };

    const isTextEditableTarget = (rawTarget) => {
      let el = rawTarget && rawTarget.nodeType === 1 ? rawTarget : rawTarget?.parentElement || null;
      while (el) {
        const tag = String(el.tagName || '').toUpperCase();
        if (tag === 'SELECT' || tag === 'OPTION') return true;
        if (tag === 'TEXTAREA') {
          if (typeof el.getBoundingClientRect === 'function') {
            const r = el.getBoundingClientRect();
            if (r.width <= 2 || r.height <= 2) return false;
          }
          return true;
        }
        if (tag === 'INPUT') {
          const it = String(el.type || 'text').toLowerCase();
          return !['button', 'submit', 'reset', 'checkbox', 'radio', 'file', 'image'].includes(it);
        }
        if (el.isContentEditable) return true;
        el = el.parentElement || null;
      }
      return false;
    };

    const findScrollableAncestor = (startEl) => {
      let el = startEl && startEl.nodeType === 1 ? startEl : startEl?.parentElement || null;
      while (el && el !== document.body && el !== document.documentElement) {
        try {
          const cs = typeof window.getComputedStyle === 'function' ? window.getComputedStyle(el) : null;
          if (cs) {
            const ovY = cs.overflowY;
            const ovX = cs.overflowX;
            const canY = (ovY === 'auto' || ovY === 'scroll' || ovY === 'overlay') && el.scrollHeight > el.clientHeight + 1;
            const canX = (ovX === 'auto' || ovX === 'scroll' || ovX === 'overlay') && el.scrollWidth > el.clientWidth + 1;
            if (canY || canX) return el;
          }
        } catch (_) {}
        el = el.parentElement || null;
      }
      return document.scrollingElement || document.documentElement || document.body || null;
    };

    const makeSynthTouch = (id, target, e, isEnd) => {
      const cx = Number(e.clientX) || 0;
      const cy = Number(e.clientY) || 0;
      const sx = Number(e.screenX) || cx;
      const sy = Number(e.screenY) || cy;
      const px = cx + (Number(window.scrollX) || 0);
      const py = cy + (Number(window.scrollY) || 0);
      const init = {
        identifier: id,
        target,
        clientX: cx,
        clientY: cy,
        screenX: sx,
        screenY: sy,
        pageX: px,
        pageY: py,
        radiusX: 12,
        radiusY: 12,
        rotationAngle: 0,
        force: isEnd ? 0 : 0.5,
      };
      if (typeof window.Touch === 'function') {
        try { return new window.Touch(init); } catch (_) {}
      }
      return init;
    };

    const dispatchSynthTouch = (type, st, e) => {
      const isEnd = type === 'touchend' || type === 'touchcancel';
      const touch = makeSynthTouch(st.id, st.target, e, isEnd);
      const activeList = isEnd ? [] : [touch];
      const changedList = [touch];
      let tev = null;
      if (typeof window.TouchEvent === 'function') {
        try {
          tev = new window.TouchEvent(type, {
            bubbles: true,
            cancelable: type !== 'touchcancel',
            composed: true,
            view: window,
            touches: activeList,
            targetTouches: activeList,
            changedTouches: changedList,
          });
        } catch (_) {}
      }
      if (!tev) {
        tev = typeof window.Event === 'function'
          ? new window.Event(type, { bubbles: true, cancelable: type !== 'touchcancel', composed: true })
          : { type, bubbles: true, cancelable: type !== 'touchcancel', defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
        try {
          Object.defineProperties(tev, {
            touches: { value: activeList, configurable: true },
            targetTouches: { value: activeList, configurable: true },
            changedTouches: { value: changedList, configurable: true },
          });
        } catch (_) {}
      }
      if (st.target && typeof st.target.dispatchEvent === 'function') {
        try { return st.target.dispatchEvent(tev); } catch (_) { return true; }
      }
      return true;
    };

    const dispatchSynthPointer = (type, st, e) => {
      if (typeof window.PointerEvent !== 'function' || !st.target || typeof st.target.dispatchEvent !== 'function') return true;
      const isEnd = type === 'pointerup' || type === 'pointercancel';
      try {
        const pev = new window.PointerEvent(type, {
          bubbles: true,
          cancelable: type !== 'pointercancel',
          composed: true,
          view: window,
          pointerId: st.id,
          pointerType: 'touch',
          isPrimary: true,
          width: 24,
          height: 24,
          pressure: isEnd ? 0 : 0.5,
          button: isEnd ? 0 : 0,
          buttons: isEnd ? 0 : 1,
          clientX: Number(e.clientX) || 0,
          clientY: Number(e.clientY) || 0,
          screenX: Number(e.screenX) || 0,
          screenY: Number(e.screenY) || 0,
        });
        return st.target.dispatchEvent(pev);
      } catch (_) {
        return true;
      }
    };

    const startMouseTouch = (e, startedByPointer) => {
      const target = e.target;
      if (!target) return null;
      const st = {
        id: nextTouchId++,
        target,
        startedByPointer,
        sentSynthPointer: false,
        touchClaimed: false,
        startX: Number(e.clientX) || 0,
        startY: Number(e.clientY) || 0,
        lastX: Number(e.clientX) || 0,
        lastY: Number(e.clientY) || 0,
        startTime: Date.now(),
        moved: false,
        startPrevented: false,
        movePrevented: false,
        scrollEl: findScrollableAncestor(target),
      };
      touchState = st;
      inSpeculativeTouchStart = true;
      try {
        st.startPrevented = !dispatchSynthTouch('touchstart', st, e);
      } finally {
        inSpeculativeTouchStart = false;
      }
      if (st.startPrevented) {
        st.touchClaimed = true;
        commitSpeculativeMouseDown(st);
        st.sentSynthPointer = true;
        dispatchSynthPointer('pointerdown', st, e);
      }
      return st;
    };

    const moveMouseTouch = (st, e, viaPointer) => {
      const cx = Number(e.clientX) || 0;
      const cy = Number(e.clientY) || 0;
      const dx = cx - st.lastX;
      const dy = cy - st.lastY;
      st.lastX = cx;
      st.lastY = cy;
      const dist = Math.hypot(cx - st.startX, cy - st.startY);
      if (!st.moved && dist >= 4) {
        st.moved = true;
        if (!st.touchClaimed) {
          if (Date.now() - st.startTime < 450) {
            // Immediate desktop mouse drag: cancel synthetic touch cleanly before selection starts
            // and yield to native mouse drag-selection.
            st.pendingMouseDown = null;
            touchState = null;
            dispatchSynthTouch('touchcancel', st, e);
            return false;
          }
          // Drag started after long-press threshold: promote to claimed touch drag.
          st.touchClaimed = true;
          commitSpeculativeMouseDown(st);
        }
      }
      if (!st.touchClaimed) return false;
      if (st.sentSynthPointer) dispatchSynthPointer('pointermove', st, e);
      const moveAllowed = dispatchSynthTouch('touchmove', st, e);
      if (!moveAllowed) st.movePrevented = true;
      if (st.moved && !st.startPrevented && !st.movePrevented && st.scrollEl) {
        try {
          if (dy && st.scrollEl.scrollHeight > st.scrollEl.clientHeight + 1) st.scrollEl.scrollTop -= dy;
          if (dx && st.scrollEl.scrollWidth > st.scrollEl.clientWidth + 1) st.scrollEl.scrollLeft -= dx;
        } catch (_) {}
      }
      return true;
    };

    const endMouseTouch = (st, e, isCancel, viaPointer) => {
      st.pendingMouseDown = null;
      touchState = null;
      const elapsed = Date.now() - st.startTime;
      if (st.sentSynthPointer) {
        dispatchSynthPointer(isCancel ? 'pointercancel' : 'pointerup', st, e);
      }
      const endAllowed = dispatchSynthTouch(isCancel ? 'touchcancel' : 'touchend', st, e);
      const longPress = elapsed >= 450 && !st.moved;
      const claimedEnd = st.touchClaimed || longPress || !endAllowed;
      if (!isCancel && !st.moved && !claimedEnd) {
        lastQuickTapUpAt = Date.now();
        lastQuickTapX = Number(e.clientX) || st.lastX;
        lastQuickTapY = Number(e.clientY) || st.lastY;
      }
      if (claimedEnd) {
        if (viaPointer) swallowMouseUpUntil = Date.now() + 120;
        if (isCancel || st.moved || st.startPrevented || !endAllowed || longPress) {
          swallowTrustedClickUntil = Date.now() + 250;
        }
      }
      return claimedEnd;
    };

    const isRapidMultiClick = (e) => {
      if ((Number(e.detail) || 0) >= 2) return true;
      const now = Date.now();
      if (now - lastQuickTapUpAt < 450) {
        const cx = Number(e.clientX) || 0;
        const cy = Number(e.clientY) || 0;
        if (Math.hypot(cx - lastQuickTapX, cy - lastQuickTapY) < 14) return true;
      }
      return false;
    };

    const onTouchEmulPointerDown = (e) => {
      if (!mobileEnv.enabled || !mobileEnv.touchEmulation) return;
      if (!e.isTrusted || e.pointerType !== 'mouse' || e.button !== 0) return;
      swallowMouseUpUntil = 0;
      swallowTrustedClickUntil = 0;
      if (isTextEditableTarget(e.target)) return;
      if (touchState) endMouseTouch(touchState, e, true, touchState.startedByPointer);
      if (isRapidMultiClick(e)) return;
      const st = startMouseTouch(e, true);
      if (st && st.touchClaimed) e.stopImmediatePropagation();
    };
    const onTouchEmulPointerMove = (e) => {
      if (!touchState || !touchState.startedByPointer) return;
      if (!e.isTrusted || e.pointerType !== 'mouse') return;
      const claimed = moveMouseTouch(touchState, e, true);
      if (claimed) e.stopImmediatePropagation();
    };
    const onTouchEmulPointerUp = (e) => {
      if (!touchState || !touchState.startedByPointer) return;
      if (!e.isTrusted || e.pointerType !== 'mouse') return;
      const claimed = endMouseTouch(touchState, e, e.type === 'pointercancel', true);
      if (claimed) e.stopImmediatePropagation();
    };
    const onClaimedMousePointer = (e) => {
      if (!mobileEnv.enabled || !touchState || !touchState.touchClaimed || !touchState.sentSynthPointer) return;
      if (!e.isTrusted || e.pointerType !== 'mouse') return;
      e.stopImmediatePropagation();
      if (e.type === 'pointercancel') endMouseTouch(touchState, e, true, true);
    };
    const onTouchEmulMouseDown = (e) => {
      if (!mobileEnv.enabled || !mobileEnv.touchEmulation) return;
      if (!e.isTrusted || e.button !== 0) return;
      if (touchState && touchState.startedByPointer) {
        if (touchState.touchClaimed) {
          e.preventDefault();
          e.stopImmediatePropagation();
        }
        return;
      }
      swallowMouseUpUntil = 0;
      swallowTrustedClickUntil = 0;
      if (isTextEditableTarget(e.target)) return;
      if (isRapidMultiClick(e)) return;
      const st = startMouseTouch(e, false);
      if (st && st.touchClaimed) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    const onTouchEmulMouseMove = (e) => {
      if (!touchState || !e.isTrusted) return;
      if (touchState.startedByPointer) {
        if (touchState.touchClaimed) {
          e.preventDefault();
          e.stopImmediatePropagation();
        }
        return;
      }
      const claimed = moveMouseTouch(touchState, e, false);
      if (claimed) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    const onTouchEmulMouseUp = (e) => {
      if (!e.isTrusted) return;
      if (touchState && !touchState.startedByPointer) {
        const claimed = endMouseTouch(touchState, e, false, false);
        if (claimed) {
          e.preventDefault();
          e.stopImmediatePropagation();
        }
        return;
      }
      if (swallowMouseUpUntil > Date.now()) {
        swallowMouseUpUntil = 0;
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    const onTouchEmulClickCapture = (e) => {
      if (!e.isTrusted) return;
      if (swallowTrustedClickUntil > Date.now()) {
        swallowTrustedClickUntil = 0;
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    const onTouchEmulBlur = () => {
      if (touchState) {
        const st = touchState;
        endMouseTouch(st, { clientX: st.lastX, clientY: st.lastY, screenX: st.lastX, screenY: st.lastY }, true, st.startedByPointer);
      }
    };

    const NativeFetch = window.fetch.bind(window);
    const NativeRequest = window.Request;
    const NativeXHR = window.XMLHttpRequest;
    const NativeSetTimeout = window.setTimeout.bind(window);
    const NativeClearTimeout = window.clearTimeout.bind(window);
    const origDocOpen = Document.prototype.open;
    const origDocWrite = Document.prototype.write;
    const origDocWriteln = Document.prototype.writeln;
    const origDocClose = Document.prototype.close;

    function mountDocument(cfg) {
      curTheme = cfg.themeMode === 'light' ? 'light' : 'dark';
      const plat = String(cfg.platform || '').toLowerCase();
      mobileEnv.platform = plat;
      mobileEnv.enabled = plat === 'android' || plat === 'ios';
      mobileEnv.userAgent = typeof cfg.userAgent === 'string' && cfg.userAgent.trim()
        ? cfg.userAgent.trim()
        : (DEFAULT_MOBILE_UA[plat] || '');
      mobileEnv.touchEmulation = mobileEnv.enabled && cfg.mobileTouchEmulation !== false;
      applyMobileNavigatorSpoof();
      const blobMap = new Map();
      const replacePlaceholders = (text) => {
        if (!text || !blobMap.size) return text;
        const keys = Array.from(blobMap.keys()).sort((a, b) => b.length - a.length);
        const re = new RegExp(keys.map(escapeRe).join('|'), 'g');
        return text.replace(re, (m) => blobMap.get(m) || m);
      };
      for (const a of (cfg.assets || [])) {
        const payload = a.isCSS && typeof a.data === 'string' ? replacePlaceholders(a.data) : a.data;
        const loc = NativeCreateObjectURL(new Blob([payload], { type: a.type || 'application/octet-stream' }));
        blobMap.set(a.placeholder, loc);
        staticBlobs.add(loc);
      }
      const hydratedHTML = replacePlaceholders(cfg.html || '');

      const base = cfg.base || cfg.baseURL || 'http://tauri.localhost/';
      const origin = cfg.origin || null;
      const local = !!cfg.local;
      const intercepted = (url) => origin && url.origin === origin && /^https?:$/.test(url.protocol);
      const customSchemes = Array.isArray(cfg.customSchemes) ? cfg.customSchemes.map((s) => String(s).toLowerCase()) : [];

      const shouldInterceptFullURL = (rawUrl) => {
        if (!rawUrl || typeof rawUrl !== 'string') return null;
        if (/^https?:\/\/(tauri\.localhost|ipc\.localhost|appassets\.androidplatform\.net)(\/|$)/i.test(rawUrl)) {
          return rawUrl;
        }
        const sm = rawUrl.match(/^([a-z][a-z0-9+.-]*):\/\//i);
        if (sm) {
          const sc = sm[1].toLowerCase();
          if (sc === 'tauri' || sc === 'ipc' || sc === 'asset' || customSchemes.includes(sc)) {
            return rawUrl;
          }
        }
        if (rawUrl.startsWith('/') && !/^\/(api|apps|runtime|ios|ios-runtime)(\/|$)/i.test(rawUrl)) {
          try { return new NativeURL(rawUrl, base).href; } catch (_) { return null; }
        }
        return null;
      };

      suppressStorageSync = cfg.isSimBrowser === true;
      if (typeof reapplyStorage.hydrateLocal === 'function') {
        reapplyStorage.hydrateLocal(cfg.isSimBrowser === true ? null : (cfg.initialLocalStorage || null));
      }
      const installBridges = () => {
        if (typeof EventTarget !== 'undefined' && EventTarget.prototype) wrapSpeculativeAddRemove(EventTarget.prototype);
        wrapSpeculativeAddRemove(window);
        if (typeof document !== 'undefined') wrapSpeculativeAddRemove(document);
        reapplyStorage();
        applyMobileNavigatorSpoof();
        applyClipboardShim();
        window.addEventListener('message', onWindowThemeMessage);
        for (const evType of ['pointerdown', 'mousedown', 'mouseup', 'touchstart', 'touchend', 'click', 'keydown']) {
          window.addEventListener(evType, noteUserActivation, true);
        }
        window.addEventListener('copy', onClipboardEventCapture, true);
        window.addEventListener('cut', onClipboardEventCapture, true);
        if (mobileEnv.enabled) {
          window.addEventListener('contextmenu', onMobileContextMenuBubble, false);
          for (const type of ['pointermove', 'pointerup', 'pointercancel']) {
            window.addEventListener(type, onClaimedMousePointer, true);
          }
          window.addEventListener('mousedown', onTouchEmulMouseDown, true);
          window.addEventListener('mousemove', onTouchEmulMouseMove, true);
          window.addEventListener('mouseup', onTouchEmulMouseUp, true);
          window.addEventListener('click', onTouchEmulClickCapture, true);
          window.addEventListener('blur', onTouchEmulBlur, false);
        }
        window.__wasmanyInstanceId = Number(cfg.instanceId) || 0;
        window.__wasmanySetTheme(curTheme);

        // 1. Android @JavascriptInterface proxies
        const syncVals = cfg.jsSyncValues || {};
        const jsIfaces = Array.isArray(cfg.jsInterfaces) ? cfg.jsInterfaces : [];
        for (const ifaceName of jsIfaces) {
          const cached = syncVals[ifaceName] || {};
          const proxyObj = new Proxy({}, {
            get: (_, prop) => {
              if (typeof prop !== 'string') return undefined;
              if (Object.prototype.hasOwnProperty.call(cached, prop)) {
                return () => cached[prop];
              }
              return (...args) => {
                if (!alive) return;
                const strArgs = args.map((a) => (a === undefined || a === null ? '' : String(a)));
                if (ifaceName === 'ipc' && prop === 'postMessage') inFlightIpc++;
                port.postMessage({ type: 'jsInterface', iface: ifaceName, method: prop, args: strArgs });
              };
            },
          });
          try {
            Object.defineProperty(window, ifaceName, { value: proxyObj, configurable: true, writable: true });
          } catch (_) {
            window[ifaceName] = proxyObj;
          }
        }

        // 2. iOS WKWebView window.webkit.messageHandlers
        const wkHandlers = Array.isArray(cfg.wkHandlers) ? cfg.wkHandlers : [];
        if (wkHandlers.length > 0) {
          const handlersObj = {};
          for (const hName of wkHandlers) {
            handlersObj[hName] = {
              postMessage(body) {
                if (!alive) return;
                if (hName === 'ipc') inFlightIpc++;
                port.postMessage({ type: 'wkMessage', handler: hName, body });
              },
            };
          }
          try {
            Object.defineProperty(window, 'webkit', { value: { messageHandlers: handlersObj }, configurable: true, writable: true });
          } catch (_) {
            window.webkit = { messageHandlers: handlersObj };
          }
        }

        // 3. Asset / Local HTTP / Full-WebView fetch + Request + XHR + Elements
        if (cfg.hasAssetBridge) {
          if (!window.__wasmanyAssetFetchInstalled) {
          window.__wasmanyAssetFetchInstalled = true;
          window.XMLHttpRequest = NativeXHR;
          window.Request = class Request extends NativeRequest {
            constructor(input, init) {
              super(input instanceof NativeRequest ? input : new NativeURL(input, base).href, init);
            }
            clone() { return new window.Request(super.clone()); }
          };
          const describe = (response, properties) => Object.defineProperties(response, {
            ...properties,
            clone: { value() { return describe(window.Response.prototype.clone.call(this), properties); } },
          });
          window.fetch = async (input, init) => {
            const url = new NativeURL(input?.url ?? input, base);
            if (origin ? !intercepted(url) : url.protocol !== 'file:') {
              if (cfg.fullWebIntercept) {
                const rawUrl = typeof input === 'string' ? input : (input && input.url) || '';
                const targetUrl = shouldInterceptFullURL(rawUrl);
                if (targetUrl) return runFullInterceptFetch(targetUrl, input, init);
              }
              if (localWebURL(url.href, NativeURL)) throw new window.TypeError('Cross-origin local request');
              return NativeFetch(input, init);
            }
            if (!alive) throw new window.DOMException('Page closed', 'AbortError');
            const request = new window.Request(input?.url ? input : url.href, init);
            request.signal.throwIfAborted();
            if (origin) {
              url.hash = '';
              let bodyBytes = null;
              if (local && request.body) {
                bodyBytes = new Uint8Array(await request.arrayBuffer());
                request.signal.throwIfAborted();
              }
              let result;
              try {
                result = await rpcCall({
                  type: 'assetFetch',
                  isOrigin: true,
                  href: url.href,
                  method: request.method,
                  headers: Object.fromEntries(request.headers),
                  credentials: request.credentials,
                  redirect: request.redirect,
                  body: bodyBytes,
                }, request.signal, bodyBytes ? [bodyBytes.buffer] : []);
              } catch (err) {
                request.signal.throwIfAborted();
                if (err && err.name === 'AbortError') throw err;
                throw new window.TypeError(err?.message || String(err));
              }
              request.signal.throwIfAborted();
              if (!alive) throw new window.DOMException('Page closed', 'AbortError');
              if (result && result.rpcError) throw new window.TypeError(result.rpcError);
              if (!result || !result.found) return new window.Response(null, { status: 404 });
              if (result.manual) {
                return describe(window.Response.error(), { type: { value: 'opaqueredirect' } });
              }
              const headers = new window.Headers(JSON.parse(result.headersJSON || '{}') || {});
              headers.delete('set-cookie');
              headers.delete('set-cookie2');
              if (result.mime && !headers.has('content-type')) headers.set('content-type', result.mime);
              const empty = request.method === 'HEAD' || [204, 205, 304].includes(result.status);
              const response = new window.Response(empty ? null : result.bytes, {
                status: result.status, statusText: result.statusText || '', headers,
              });
              if (local && result.url) {
                const finalURL = new NativeURL(result.url);
                finalURL.hash = '';
                return describe(response, {
                  url: { value: finalURL.href }, redirected: { value: !!result.redirected },
                });
              }
              return response;
            }
            if (url.host || !url.pathname.startsWith('/android_asset/')) return new window.Response(null, { status: 403 });
            if (!['GET', 'HEAD'].includes(request.method)) return new window.Response(null, { status: 405 });
            url.hash = '';
            const res = await rpcCall({
              type: 'assetFetch',
              href: url.href,
              method: request.method,
            }, request.signal);
            request.signal.throwIfAborted();
            if (!alive) throw new window.DOMException('Page closed', 'AbortError');
            if (res && res.rpcError) throw new window.TypeError(res.rpcError);
            if (!res || !res.found || !res.bytes) return new window.Response(null, { status: (res && res.status) || 404 });
            return new window.Response(request.method === 'HEAD' ? null : res.bytes, {
              headers: { 'content-type': res.mime || 'application/octet-stream', 'content-length': String(res.bytes.byteLength) },
            });
          };
          installWebXHR(window, base, (url) => origin ? intercepted(url) : url.protocol === 'file:', NativeURL);
          const accepts = (url) => origin ? intercepted(url) :
            url.protocol === 'file:' && !url.host && url.pathname.startsWith('/android_asset/');
          installWebElements(window, base, accepts, async (url, type) => {
            const hash = url.hash;
            url.hash = '';
            const res = await rpcCall({ type: 'assetElementLoad', href: url.href, mimeType: type || '' });
            if (!res || !res.ok || !res.assets || !res.assets.length) return '';
            const dynMap = new Map(blobMap);
            const replaceDyn = (text) => {
              if (!text || !dynMap.size) return text;
              const keys = Array.from(dynMap.keys()).sort((a, b) => b.length - a.length);
              const re = new RegExp(keys.map(escapeRe).join('|'), 'g');
              return text.replace(re, (m) => dynMap.get(m) || m);
            };
            let rootLocal = '';
            for (const a of res.assets) {
              if (dynMap.has(a.placeholder)) {
                rootLocal = dynMap.get(a.placeholder);
                continue;
              }
              const payload = a.isCSS && typeof a.data === 'string' ? replaceDyn(a.data) : a.data;
              const loc = NativeCreateObjectURL(new Blob([payload], { type: a.type || 'application/octet-stream' }));
              dynMap.set(a.placeholder, loc);
              dynamicBlobs.add(loc);
              rootLocal = loc;
            }
            return rootLocal ? rootLocal + hash : '';
          }, () => alive, (blob) => {
            const key = String(blob || '').split('#')[0];
            if (dynamicBlobs.delete(key)) NativeRevokeObjectURL(key);
          }, NativeURL);
          }
        } else if (cfg.fullWebIntercept && !window.__wasmanyFullFetchHooked) {
          window.__wasmanyFullFetchHooked = true;
          window.fetch = async (input, init) => {
            const rawUrl = typeof input === 'string' ? input : (input && input.url) || '';
            const targetUrl = shouldInterceptFullURL(rawUrl);
            if (!targetUrl) return NativeFetch(input, init);
            return runFullInterceptFetch(targetUrl, input, init);
          };
        }

        // 4. Navigation guard (window.open & external links)
        const notifyNav = (u, src) => {
          if (!u || !alive) return;
          let abs = String(u);
          try { abs = new NativeURL(abs, base || document.baseURI).href; } catch (_) {}
          port.postMessage({ type: cfg.isSimBrowser ? 'simNav' : 'openUrl', url: abs, source: src });
        };
        window.open = function (u) {
          if (u) notifyNav(u, 'webview');
          return null;
        };
        if (!document.__wasmanyClickGuard) {
          document.__wasmanyClickGuard = true;
          document.addEventListener('click', (e) => {
            const a = e.target && e.target.closest ? e.target.closest('a[href]') : null;
            if (!a) return;
            const raw = a.getAttribute('href') || '';
            if (!raw || raw.startsWith('#') || raw.startsWith('javascript:')) return;
            if (cfg.fullWebIntercept && shouldInterceptFullURL(raw)) return;
            e.preventDefault();
            e.stopPropagation();
            notifyNav(raw, 'anchor');
          }, true);
        }

        // 5. Console error & rejection forwarding + watchdog timer deferral for full WebView
        if (cfg.fullWebIntercept) {
          if (!window.__wasmanyErrHooked) {
            window.__wasmanyErrHooked = true;
            window.addEventListener('error', (ev) => {
              port.postMessage({ type: 'log', msg: '[webview-err] ' + (ev.message || String(ev.error || 'error')) });
            });
            window.addEventListener('unhandledrejection', (ev) => {
              port.postMessage({ type: 'log', msg: '[webview-rej] ' + String(ev.reason || 'rejection') });
            });
          }
          if (!window.__wasmanyTimerHooked) {
            window.__wasmanyTimerHooked = true;
            const activeHandles = new Map();
            window.setTimeout = (fn, delay, ...rest) => {
              const ms = Number(delay) || 0;
              if (ms < 2500 || typeof fn !== 'function') return NativeSetTimeout(fn, delay, ...rest);
              let waited = 0;
              const token = Math.floor(Math.random() * 1e9) + 1;
              const fire = () => {
                if (!activeHandles.has(token)) return;
                if (inFlightIpc > 0 && waited < 60000) {
                  waited += 3000;
                  activeHandles.set(token, NativeSetTimeout(fire, 3000));
                  return;
                }
                activeHandles.delete(token);
                fn(...rest);
              };
              activeHandles.set(token, NativeSetTimeout(fire, ms));
              return token;
            };
            window.clearTimeout = (id) => {
              if (activeHandles.has(id)) {
                NativeClearTimeout(activeHandles.get(id));
                activeHandles.delete(id);
                return;
              }
              return NativeClearTimeout(id);
            };
          }
        }
      };
      activeInstallBridges = installBridges;

      async function runFullInterceptFetch(targetUrl, input, init) {
        const method = (init && init.method) || (input && input.method) || 'GET';
        const hdrObj = {};
        const hIn = (init && init.headers) || (input && input.headers);
        if (hIn) {
          if (typeof hIn.forEach === 'function') hIn.forEach((v, k) => { hdrObj[k] = v; });
          else if (Array.isArray(hIn)) { for (const [k, v] of hIn) hdrObj[k] = v; }
          else if (typeof hIn === 'object') Object.assign(hdrObj, hIn);
        }
        const bodyBase64 = await encodeBodyBase64(init && init.body);
        inFlightIpc++;
        let r;
        try {
          r = await rpcCall({
            type: 'interceptFetch',
            url: targetUrl,
            method,
            headersJSON: JSON.stringify(hdrObj),
            bodyBase64,
          });
        } finally {
          if (inFlightIpc > 0) inFlightIpc--;
        }
        if (!r || !r.handled) return new Response('', { status: 404 });
        const binStr = atob(r.bodyBase64 || '');
        const bytes = new Uint8Array(binStr.length);
        for (let i = 0; i < binStr.length; i++) bytes[i] = binStr.charCodeAt(i);
        const respHdrs = new Headers(r.headers || {});
        if (r.mime && !respHdrs.has('content-type')) respHdrs.set('content-type', r.mime);
        return new Response(bytes, { status: r.status || 200, headers: respHdrs });
      }

      const wkUserScripts = Array.isArray(cfg.wkUserScripts) ? cfg.wkUserScripts : [];
      const runUserScripts = (timing) => {
        for (const us of wkUserScripts) {
          if ((us.injectionTime || 0) !== timing || !us.source) continue;
          try {
            (0, eval)(us.source);
          } catch (ue) {
            port.postMessage({ type: 'log', msg: '[wk-userscript-err] ' + String((ue && ue.message) || ue) });
          }
        }
      };

      const vp = /<meta[^>]+viewport/i.test(hydratedHTML)
        ? ''
        : '<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1,user-scalable=no">';
      const themeHead = `<meta name="color-scheme" content="${curTheme}"><style>:root{color-scheme:${curTheme};}</style>`;
      const baseTag = cfg.injectBaseHref ? `<base href="${String(cfg.injectBaseHref).replace(/"/g, '&quot;')}">` : '';
      const headInject = vp + themeHead + baseTag;
      let docHTML = stripRestrictiveCSP(hydratedHTML);
      if (/<head[^>]*>/i.test(docHTML)) docHTML = docHTML.replace(/<head[^>]*>/i, (m) => m + headInject);
      else if (/<html[^>]*>/i.test(docHTML)) docHTML = docHTML.replace(/<html[^>]*>/i, (m) => m + '<head>' + headInject + '</head>');
      else docHTML = headInject + docHTML;

      let readySent = false;
      const finishReady = () => {
        if (readySent || !alive) return;
        readySent = true;
        installBridges();
        runUserScripts(1);
        const hasContent = Boolean(
          document.body?.childElementCount ||
          document.body?.textContent?.trim() ||
          Array.from(document.scripts || []).some((sc) => sc.src || sc.textContent?.trim())
        );
        port.postMessage({ type: 'ready', hasContent });
      };

      origDocOpen.call(document);
      installBridges();
      if (cfg.urlPath) {
        try { window.history.replaceState(null, '', cfg.urlPath); } catch (_) {}
      }
      runUserScripts(0);
      document.addEventListener('DOMContentLoaded', finishReady, { once: true });
      window.addEventListener('load', finishReady, { once: true });
      if (!Document.prototype.__wasmanyWriteHooked) {
        Document.prototype.__wasmanyWriteHooked = true;
        // document.open() wipes window listeners; reinstall bridges immediately so
        // the first inline <script> of a rewritten document (e.g. Tauri document.write
        // reloads) already sees them. mountDocument itself calls origDocOpen directly.
        Document.prototype.open = function (...args) {
          const res = origDocOpen.apply(this, args);
          if (activeInstallBridges) activeInstallBridges();
          return res;
        };
        Document.prototype.write = function (...chunks) {
          const res = origDocWrite.call(this, stripRestrictiveCSP(chunks.map(String).join('')));
          if (activeInstallBridges) activeInstallBridges();
          return res;
        };
        Document.prototype.writeln = function (...chunks) {
          const res = origDocWriteln.call(this, stripRestrictiveCSP(chunks.map(String).join('')));
          if (activeInstallBridges) activeInstallBridges();
          return res;
        };
      }
      origDocWrite.call(document, docHTML);
      origDocClose.call(document);
      if (cfg.urlPath) {
        try { window.history.replaceState(null, '', cfg.urlPath); } catch (_) {}
      }
      installBridges();
      if (document.readyState && document.readyState !== 'loading') {
        NativeSetTimeout(finishReady, 0);
      } else {
        NativeSetTimeout(finishReady, 2500);
      }
    }

    port.onmessage = (ev) => {
      const msg = ev.data;
      if (!msg || typeof msg !== 'object') return;
      switch (msg.type) {
        case 'mount':
          mountDocument(msg.cfg || {});
          break;
        case 'rpcReply': {
          const p = pendingRpc.get(msg.reqId);
          if (p) {
            pendingRpc.delete(msg.reqId);
            if (msg.rejectError) p.reject(new Error(msg.rejectError));
            else p.resolve(msg.result);
          }
          break;
        }
        case 'ipcDone':
          if (inFlightIpc > 0) inFlightIpc--;
          break;
        case 'eval': {
          const sc = String(msg.script || '');
          if (sc.includes('runCallback(') && inFlightIpc > 0) inFlightIpc--;
          let value = 'null';
          let error = '';
          try {
            const res = (0, eval)(sc);
            if (msg.wantReply) value = JSON.stringify(res) ?? 'null';
          } catch (err) {
            error = String((err && err.message) || err);
          }
          port.postMessage({ type: 'evalResult', evalId: msg.evalId, value, error });
          break;
        }
        case 'theme':
          window.__wasmanySetTheme(msg.mode);
          break;
        case 'touchEmulation':
          mobileEnv.touchEmulation = mobileEnv.enabled && msg.enabled !== false;
          if (!mobileEnv.touchEmulation && touchState) onTouchEmulBlur();
          break;
        case 'teardown':
          alive = false;
          for (const u of staticBlobs) NativeRevokeObjectURL(u);
          for (const u of dynamicBlobs) NativeRevokeObjectURL(u);
          staticBlobs.clear();
          dynamicBlobs.clear();
          for (const p of pendingRpc.values()) {
            try { p.reject(new DOMException('Page closed', 'AbortError')); } catch (_) {}
          }
          pendingRpc.clear();
          try { port.onmessage = null; port.close(); } catch (_) {}
          break;
      }
    };

    if (ch) window.parent.postMessage({ __wasmanyWVBoot: true, token: TOKEN }, '*', [ch.port2]);
  }

  function buildOpaqueWebViewBootstrapHTML(token) {
    const args = [
      JSON.stringify(token),
      JSON.stringify(localWebURL.toString()),
      JSON.stringify(installWebXHR.toString()),
      JSON.stringify(installWebElements.toString()),
    ].join(',');
    const body = '(' + opaqueWebViewGuestMain.toString().replace(/<\/script/gi, '<\\/script') + ')(' + args + ');';
    return '<!doctype html><html><head><meta charset="utf-8"><script>' + body + '<\/script></head><body></body></html>';
  }

  let catalog = { apps: [], rewrites: [] };
  const instances = new Map();
  document.addEventListener('visibilitychange', () => {
    for (const app of instances.values()) app.syncVisibility();
  });
  let nextInstId = 1;

  function applyI18n() {
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : lang;
    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const k = el.getAttribute('data-i18n');
      if (k) el.textContent = t(k);
    });
    const btnLang = document.getElementById('btnLang');
    if (btnLang) {
      const meta = window.__wasmanyI18n && window.__wasmanyI18n.meta && window.__wasmanyI18n.meta[lang];
      btnLang.textContent = meta ? meta.short : lang.toUpperCase();
      btnLang.title = meta ? meta.label : lang;
    }
    renderAuthUI();
    renderCatalogControls();
    for (const inst of instances.values()) {
      inst.refreshLabels();
      if (inst.snapshot) inst.renderSnapshot(inst.snapshot);
    }
  }

  const MAX_HOST_CLIPBOARD_BYTES = 2 * 1024 * 1024;
  async function writeHostClipboardText(rawText) {
    const text = rawText === undefined || rawText === null ? '' : String(rawText);
    const byteLen = typeof TextEncoder === 'function' ? new TextEncoder().encode(text).byteLength : text.length * 2;
    if (byteLen > MAX_HOST_CLIPBOARD_BYTES) {
      throw new Error('Clipboard text exceeds 2 MiB limit');
    }
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch (_) {}
    }
    const prevActive = document.activeElement;
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    ta.style.top = '0';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    let ok = false;
    try {
      ta.focus({ preventScroll: true });
      ta.select();
      ta.setSelectionRange(0, ta.value.length);
      ok = !!document.execCommand('copy');
    } finally {
      ta.remove();
      if (prevActive && typeof prevActive.focus === 'function') {
        try { prevActive.focus({ preventScroll: true }); } catch (_) {}
      }
    }
    if (!ok) throw new Error('Host clipboard write failed');
  }

  async function copyTextWithFeedback(text, btn) {
    try {
      await writeHostClipboardText(text);
    } catch (_) {}
    if (btn) {
      const prev = btn.textContent;
      btn.textContent = t('copied');
      setTimeout(() => { btn.textContent = prev; }, 1600);
    }
  }

  const androidVisibleTags = new Set(['Button', 'EditText', 'ImageView', 'Switch', 'CheckBox', 'SeekBar', 'ProgressBar', 'SurfaceView', 'GLSurfaceView', 'VideoView']);
  const iosVisibleClasses = new Set(['UIButton', 'UILabel', 'UIImageView', 'UITextField', 'UITextView', 'UISegmentedControl', 'MTKView', 'GLKView']);
  const emptyWebDocument = /^(?:\s|<!--(?:[^-]|-(?!->))*-->|<!doctype\b[^>]*>|<\/?(?:html|head|body)(?=[\s/>])[^>]*>|<(?:base|meta)(?=[\s/>])[^>]*>|<title(?=[\s>])[^>]*>[^<]*<\/title\s*>)*$/i;

  // Physical KeyboardEvent.code values match the Android hardware-key API.
  // Text and IME composition travel through the editor's separate input path.
  const androidKeyCodes = new Map(Object.entries({
    ArrowUp: 19, ArrowDown: 20, ArrowLeft: 21, ArrowRight: 22,
    Comma: 55, Period: 56, AltLeft: 57, AltRight: 58, ShiftLeft: 59, ShiftRight: 60,
    Tab: 61, Space: 62, Enter: 66, Backspace: 67, Backquote: 68, Minus: 69,
    Equal: 70, BracketLeft: 71, BracketRight: 72, Backslash: 73, Semicolon: 74,
    Quote: 75, Slash: 76, ContextMenu: 82, PageUp: 92, PageDown: 93,
    Escape: 111, Delete: 112, ControlLeft: 113, ControlRight: 114, CapsLock: 115,
    ScrollLock: 116, MetaLeft: 117, MetaRight: 118, PrintScreen: 120, Pause: 121,
    Home: 122, End: 123, Insert: 124, NumLock: 143, NumpadDivide: 154,
    NumpadMultiply: 155, NumpadSubtract: 156, NumpadAdd: 157, NumpadDecimal: 158,
    NumpadComma: 159, NumpadEnter: 160, NumpadEqual: 161,
  }));
  for (let i = 0; i < 26; i++) androidKeyCodes.set('Key' + String.fromCharCode(65 + i), 29 + i);
  for (let i = 0; i < 10; i++) {
    androidKeyCodes.set('Digit' + i, 7 + i);
    androidKeyCodes.set('Numpad' + i, 144 + i);
  }
  for (let i = 1; i <= 12; i++) androidKeyCodes.set('F' + i, 130 + i);

  function androidMetaState(event, held) {
    let meta = 0;
    if (event.shiftKey) meta |= 1 | (held.has(59) ? 64 : 0) | (held.has(60) ? 128 : 0);
    if (event.altKey) meta |= 2 | (held.has(57) ? 16 : 0) | (held.has(58) ? 32 : 0);
    if (event.ctrlKey) meta |= 0x1000 | (held.has(113) ? 0x2000 : 0) | (held.has(114) ? 0x4000 : 0);
    if (event.metaKey) meta |= 0x10000 | (held.has(117) ? 0x20000 : 0) | (held.has(118) ? 0x40000 : 0);
    if (event.getModifierState('CapsLock')) meta |= 0x100000;
    if (event.getModifierState('NumLock')) meta |= 0x200000;
    if (event.getModifierState('ScrollLock')) meta |= 0x400000;
    return meta;
  }

  class AppInstance {
    constructor(spec) {
      this.id = nextInstId++;
      this.spec = spec;
      this.platform = spec.platform || '';
      this.worker = null;
      this.minimized = false;
      this.reqSeq = 1;
      this.pending = new Map();
      this.busyRequests = 0;
      this.pointerCancels = new Set();
      this.androidKeys = new Map();
      this.snapshot = null;
      this.logs = [];
      this.showConsole = false;
      this.videoBlobCache = new Map();
      this.lastRenderedWebKey = '';
      this.inlineWebHTML = '';
      this.lastRenderedOverlayKey = '';
      this.overlayHTML = '';
      this.lastSnapshotJSON = '';
      this.timerHandle = null;
      this.fullWebFrame = null;
      this.fullWebKey = '';
      this.fullWebHTML = '';
      this.fullWebReady = false;
      this.fullWebMountState = '';
      this.pendingEvalScripts = [];
      this.pendingDocumentScripts = [];
      this.inFlightWebIpc = 0;
      this.simHistory = [];
      this.simHistIdx = -1;
      this.lastPromptAt = 0;
      this.lastPromptUrl = '';

      // GPU / VSync / Audio state
      this.gpuActiveKind = '';
      this.vsyncRAF = 0;
      this.vsyncActive = false;
      this.vsyncInFlight = false;
      this.vsyncPending = false;
      this.lastHarmonyFrame = -1;
      this.fallbackGL = null;
      this.fallback2D = null;
      this.audio = typeof WasmAnyAudio === 'function' ? new WasmAnyAudio() : null;
      this.logicalWidth = 390;
      this.logicalHeight = 766;
      this.surfaceWidth = 780;
      this.surfaceHeight = 1532;
      this.roundedFrame = defaultRoundedFrame();
      this.touchEmulation = defaultTouchEmulation();
      this.displayName = this.spec.displayName || (window.__wasmanyFS ? window.__wasmanyFS.deriveDisplayName(this.spec.name) : (this.spec.name || 'App'));
      this.openPopover = null; // 'info' | 'settings' | null

      // Structured diagnostics & anomaly tracking
      this.exceptions = [];
      this.unimplCounts = new Map();
      this.runtimeStats = { engineMode: '', launcher: '', dexCount: 0, classCount: 0, dalvikSteps: 0, arm64Steps: 0 };
      this.bootError = '';
      this.bootCompleted = false;
      this.anomalyDismissed = false;
      this.blankCheckTimer = null;

      this.buildDOM();
    }

    buildDOM() {
      const card = document.createElement('div');
      card.className = 'device-card ' + (this.roundedFrame ? 'rounded-window' : 'rect-window');
      card.dataset.instanceId = String(this.id);

      card.innerHTML = `
        <div class="device-header">
          <div class="device-header-top os-win-titlebar">
            <div class="device-meta">
              <span class="platform-icon" data-role="pill"></span>
              <span class="device-title" data-role="title"></span>
            </div>
            <div class="os-win-controls">
              <button class="os-win-btn" data-action="navigateBack" style="display:none;" title="Back (Esc)" aria-label="Back">←</button>
              <button class="os-win-btn" data-action="mute" style="display:none;" title="Mute / Unmute">🔊</button>
              <button class="os-win-btn" data-action="info">${INFO_ICON_SVG}</button>
              <button class="os-win-btn" data-action="settings">${SETTINGS_ICON_SVG}</button>
              <button class="os-win-btn" data-action="minimize">${window.__wasmanyWM ? window.__wasmanyWM.icons.min : '−'}</button>
              <button class="os-win-btn" data-action="maximize">${window.__wasmanyWM ? window.__wasmanyWM.icons.max : '□'}</button>
              <button class="os-win-btn os-win-btn-close" data-action="close">${window.__wasmanyWM ? window.__wasmanyWM.icons.close : '&times;'}</button>
            </div>
          </div>

          <div class="os-win-popover" data-role="infoPop" style="display:none;">
            <div class="os-pop-grid" data-role="infoBody"></div>
            <div class="os-pop-actions">
              <button class="btn btn-sm" data-action="renameApp"></button>
              <button class="btn btn-sm" data-action="copyDiag"></button>
              <button class="btn btn-sm" data-action="reportIssue"></button>
              <button class="btn btn-sm" data-action="console"></button>
            </div>
          </div>

          <div class="os-win-popover" data-role="settingsPop" style="display:none;">
            <div class="os-pop-row">
              <span class="os-pop-lbl" data-role="lblRes"></span>
              <select class="os-res-select" data-action="resSelect"></select>
            </div>
            <div class="os-res-custom" data-role="resCustom">
              <input type="number" min="240" max="1920" value="390" data-role="resW" />
              <span>×</span>
              <input type="number" min="240" max="1920" value="844" data-role="resH" />
              <button class="btn btn-sm btn-primary" data-action="resApply"></button>
            </div>
            <label class="os-pop-check">
              <input type="checkbox" data-action="roundedToggle" />
              <span data-role="lblRounded"></span>
            </label>
            <label class="os-pop-check" data-role="touchEmulRow">
              <input type="checkbox" data-action="touchEmulToggle" />
              <span data-role="lblTouchEmul"></span>
            </label>
            <div class="os-pop-actions">
              <button class="btn btn-sm" data-action="openFS"></button>
              <button class="btn btn-sm" data-action="restart"></button>
            </div>
          </div>
        </div>
        <div class="os-bezel-stage" data-role="bezelStage">
        <div class="phone-bezel ${this.roundedFrame ? '' : 'rect-frame'}" data-role="bezel">
          <div class="phone-statusbar">
            <span>9:41</span>
            <div data-role="cameraCutout"></div>
            <span>5G · 100%</span>
          </div>
          <div class="phone-busy-bar" data-role="busyBar"></div>
          <div class="phone-screen" data-role="screen"></div>
          <div class="gpu-stage" data-role="gpuStage" tabindex="0">
            <div class="gpu-hud" data-role="gpuHud" style="display:none;"></div>
          </div>
          <div class="boot-cover" data-role="bootCover">
            <div class="spinner"></div>
            <div data-role="bootText"></div>
          </div>
          <div class="stage-overlay" data-role="stageOverlay" style="display:none;"></div>
          <div class="sim-browser" data-role="simBrowser">
            <div class="sim-browser-bar">
              <button class="sim-nav-btn" data-sim="back" disabled title="Back"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 18 9 12 15 6"/></svg></button>
              <button class="sim-nav-btn" data-sim="reload" title="Reload"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="23 4 23 10 17 10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/></svg></button>
              <div class="sim-addr" data-sim="addr">about:blank</div>
              <div class="sim-more-wrap">
                <button class="sim-nav-btn" data-sim="more" title="More"><svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/></svg></button>
                <div class="sim-more-menu" data-sim="moreMenu" style="display:none;"></div>
              </div>
              <button class="sim-done-btn" data-sim="done"></button>
            </div>
            <div class="sim-browser-progress" data-sim="progress"></div>
            <div class="sim-browser-body" data-sim="body"></div>
          </div>
          <div class="nav-prompt-backdrop" data-role="navPrompt"></div>
          <div class="dialog-backdrop" data-role="dialogBackdrop" style="display:none;"></div>
          <div class="anomaly-panel" data-role="anomalyPanel" style="display:none;"></div>
          <div class="toast-banner" data-role="toast" style="display:none;"></div>
        </div>
        </div>
        <div class="console-box hidden" data-role="console"></div>
      `;

      this.el = card;
      this.elBezelStage = card.querySelector('[data-role="bezelStage"]');
      this.elBezel = card.querySelector('[data-role="bezel"]');
      this.elInfoPop = card.querySelector('[data-role="infoPop"]');
      this.elInfoBody = card.querySelector('[data-role="infoBody"]');
      this.elSettingsPop = card.querySelector('[data-role="settingsPop"]');
      this.elLblRes = card.querySelector('[data-role="lblRes"]');
      this.elLblRounded = card.querySelector('[data-role="lblRounded"]');
      this.elRoundedToggle = card.querySelector('[data-action="roundedToggle"]');
      this.elTouchEmulRow = card.querySelector('[data-role="touchEmulRow"]');
      this.elLblTouchEmul = card.querySelector('[data-role="lblTouchEmul"]');
      this.elTouchEmulToggle = card.querySelector('[data-action="touchEmulToggle"]');
      this.elResSelect = card.querySelector('[data-action="resSelect"]');
      this.elResCustom = card.querySelector('[data-role="resCustom"]');
      this.elResW = card.querySelector('[data-role="resW"]');
      this.elResH = card.querySelector('[data-role="resH"]');
      this.btnResApply = card.querySelector('[data-action="resApply"]');
      this.btnBack = card.querySelector('[data-action="navigateBack"]');
      this.btnBack.onclick = async () => {
        const worker = this.worker;
        if (this.btnBack.disabled || !worker || this.backgrounded) return;
        this.btnBack.disabled = true;
        try {
          if (this.snapshot?.harmony) {
            await this.arkBack?.();
            return;
          }
          if (this.nativeEdit) await this.nativeEdit;
          if (worker !== this.worker || this.backgrounded || this.btnBack.style.display === 'none') return;
          const sj = await this.callWorker('navigateBack');
          if (worker === this.worker) this.applySnapshotJSON(sj);
        } catch (error) {
          if (worker === this.worker) this.appendLog('[navigateBack] ' + error);
        } finally {
          this.btnBack.disabled = false;
        }
      };
      card.addEventListener('keydown', event => {
        if (event.key === 'Escape' && !event.isComposing && !event.repeat &&
            this.btnBack.style.display !== 'none' && this.elScreen.contains(event.target)) {
          event.preventDefault();
          this.btnBack.click();
        }
      });
      this.btnInfo = card.querySelector('[data-action="info"]');
      this.btnSettings = card.querySelector('[data-action="settings"]');
      this.btnRenameApp = card.querySelector('[data-action="renameApp"]');
      this.btnOpenFS = card.querySelector('[data-action="openFS"]');
      this.btnMinimize = card.querySelector('[data-action="minimize"]');
      this.btnMaximize = card.querySelector('[data-action="maximize"]');
      this.elPill = card.querySelector('[data-role="pill"]');
      this.elTitle = card.querySelector('[data-role="title"]');
      this.elCameraCutout = card.querySelector('[data-role="cameraCutout"]');
      this.elBusyBar = card.querySelector('[data-role="busyBar"]');
      this.elScreen = card.querySelector('[data-role="screen"]');
      this.elGpuStage = card.querySelector('[data-role="gpuStage"]');
      this.elGpuHud = card.querySelector('[data-role="gpuHud"]');
      this.elBootCover = card.querySelector('[data-role="bootCover"]');
      this.elBootText = card.querySelector('[data-role="bootText"]');
      this.elOverlay = card.querySelector('[data-role="stageOverlay"]');
      this.elSimBrowser = card.querySelector('[data-role="simBrowser"]');
      this.elSimBack = card.querySelector('[data-sim="back"]');
      this.elSimReload = card.querySelector('[data-sim="reload"]');
      this.elSimAddr = card.querySelector('[data-sim="addr"]');
      this.elSimMore = card.querySelector('[data-sim="more"]');
      this.elSimMoreMenu = card.querySelector('[data-sim="moreMenu"]');
      this.elSimDone = card.querySelector('[data-sim="done"]');
      this.elSimProgress = card.querySelector('[data-sim="progress"]');
      this.elSimBody = card.querySelector('[data-sim="body"]');
      this.elNavPrompt = card.querySelector('[data-role="navPrompt"]');
      this.elDialog = card.querySelector('[data-role="dialogBackdrop"]');
      this.currentSimUrl = '';

      this.elSimDone.onclick = () => this.closeSimBrowser();
      this.elSimBack.onclick = () => {
        if (this.simHistIdx > 0) {
          this.simHistIdx--;
          this.loadSimBrowserURL(this.simHistory[this.simHistIdx], false);
        }
      };
      this.elSimReload.onclick = () => {
        const u = this.currentSimUrl || (this.simHistIdx >= 0 ? this.simHistory[this.simHistIdx] : '');
        if (u) this.loadSimBrowserURL(u, false);
      };
      if (this.elSimMore && this.elSimMoreMenu) {
        this.elSimMore.onclick = (e) => {
          e.stopPropagation();
          const isOpen = this.elSimMoreMenu.style.display === 'flex';
          if (isOpen) { this.elSimMoreMenu.style.display = 'none'; return; }
          const curUrl = this.currentSimUrl || (this.simHistIdx >= 0 ? this.simHistory[this.simHistIdx] : '');
          this.elSimMoreMenu.innerHTML = `
            <button class="sim-menu-item" data-sm="reload">${escapeHtml(t('simMenuReload'))}</button>
            <button class="sim-menu-item" data-sm="copy" ${curUrl ? '' : 'disabled'}>${escapeHtml(t('simMenuCopy'))}</button>
            <button class="sim-menu-item" data-sm="browser" ${curUrl ? '' : 'disabled'}>${escapeHtml(t('simMenuOpenBrowser'))}</button>
          `;
          this.elSimMoreMenu.querySelector('[data-sm="reload"]').onclick = (ev) => {
            ev.stopPropagation();
            this.elSimMoreMenu.style.display = 'none';
            if (curUrl) this.loadSimBrowserURL(curUrl, false);
          };
          this.elSimMoreMenu.querySelector('[data-sm="copy"]').onclick = (ev) => {
            ev.stopPropagation();
            if (curUrl) copyTextWithFeedback(curUrl, ev.currentTarget);
            setTimeout(() => { this.elSimMoreMenu.style.display = 'none'; }, 700);
          };
          this.elSimMoreMenu.querySelector('[data-sm="browser"]').onclick = (ev) => {
            ev.stopPropagation();
            this.elSimMoreMenu.style.display = 'none';
            if (curUrl && window.__wasmanyBrowser) window.__wasmanyBrowser.open(curUrl);
          };
          this.elSimMoreMenu.style.display = 'flex';
        };
        this.elSimBrowser.addEventListener('click', () => {
          if (this.elSimMoreMenu) this.elSimMoreMenu.style.display = 'none';
        });
      }
      this.elAnomaly = card.querySelector('[data-role="anomalyPanel"]');
      this.elToast = card.querySelector('[data-role="toast"]');
      this.elConsole = card.querySelector('[data-role="console"]');

      this.btnMute = card.querySelector('[data-action="mute"]');
      this.btnCopyDiag = card.querySelector('[data-action="copyDiag"]');
      this.btnReportIssue = card.querySelector('[data-action="reportIssue"]');
      this.btnConsole = card.querySelector('[data-action="console"]');
      this.btnRestart = card.querySelector('[data-action="restart"]');
      this.btnClose = card.querySelector('[data-action="close"]');

      if (this.btnMute && this.audio) {
        this.btnMute.onclick = () => {
          this.audio.setMuted(!this.audio.muted);
          this.btnMute.textContent = this.audio.muted ? '🔇' : '🔊';
        };
      }
      this._bindGPUInput();

      const togglePopover = (which) => {
        this.openPopover = (this.openPopover === which) ? null : which;
        this.elInfoPop.style.display = this.openPopover === 'info' ? 'flex' : 'none';
        this.elSettingsPop.style.display = this.openPopover === 'settings' ? 'flex' : 'none';
        this.btnInfo.classList.toggle('active', this.openPopover === 'info');
        this.btnSettings.classList.toggle('active', this.openPopover === 'settings');
        if (this.openPopover === 'info') this.renderInfoPopover();
      };
      this.closePopovers = () => {
        if (!this.openPopover) return;
        this.openPopover = null;
        this.elInfoPop.style.display = 'none';
        this.elSettingsPop.style.display = 'none';
        this.btnInfo.classList.remove('active');
        this.btnSettings.classList.remove('active');
      };
      this.btnInfo.onclick = (ev) => { ev.stopPropagation(); togglePopover('info'); };
      this.btnSettings.onclick = (ev) => { ev.stopPropagation(); togglePopover('settings'); };
      this.elBezelStage.addEventListener('pointerdown', () => this.closePopovers());

      if (this.btnRenameApp) {
        this.btnRenameApp.onclick = async () => {
          const next = prompt(t('renamePrompt'), this.displayName);
          if (!next || !next.trim()) return;
          const clean = next.trim();
          try {
            if (this.spec.appDir && window.__wasmanyFS) {
              const updated = await window.__wasmanyFS.renameInstalledApp(this.spec.appDir, clean, true);
              if (updated) {
                this.spec.appDir = updated.appDir;
                this.spec.displayName = updated.name;
                this.spec.userRenamed = true;
                this.displayName = updated.name;
              }
            } else {
              this.displayName = clean;
              this.spec.displayName = clean;
              this.spec.userRenamed = true;
            }
            this.elTitle.textContent = this.displayName;
            if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('app-' + this.id, this.displayName, this.platform);
            this.renderInfoPopover();
          } catch (e) {
            alert((e && e.message) || String(e));
          }
        };
      }

      if (this.elRoundedToggle) {
        this.elRoundedToggle.checked = this.roundedFrame;
        this.elRoundedToggle.onchange = () => {
          this.setRoundedFrame(this.elRoundedToggle.checked);
        };
      }
      if (this.elTouchEmulToggle) {
        this.elTouchEmulToggle.checked = this.touchEmulation;
        this.elTouchEmulToggle.onchange = () => {
          this.setTouchEmulation(this.elTouchEmulToggle.checked);
        };
      }

      this.btnCopyDiag.onclick = () => copyTextWithFeedback(this.exportDiagnostics(), this.btnCopyDiag);
      this.btnReportIssue.onclick = () => this.copyDiagAndOpenIssue(this.btnReportIssue);
      this.btnConsole.onclick = () => {
        this.showConsole = !this.showConsole;
        this.elConsole.classList.toggle('hidden', !this.showConsole);
        this.closePopovers();
        this.fitBezelToWindow();
      };
      this.btnRestart.onclick = () => { this.closePopovers(); this.start(); };
      this.btnClose.onclick = () => removeInstance(this.id);
      if (this.btnOpenFS) {
        this.btnOpenFS.onclick = () => {
          this.closePopovers();
          if (window.__wasmanyFS) {
            window.__wasmanyFS.openFileManager({ type: 'app', instanceId: this.id, path: '/' });
          }
        };
      }
      if (this.btnMinimize) {
        this.btnMinimize.onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('app-' + this.id);
      }
      if (this.btnMaximize) {
        this.btnMaximize.onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('app-' + this.id);
      }
      if (this.elResSelect) {
        this.elResSelect.onchange = () => {
          const val = this.elResSelect.value;
          if (val === 'custom') {
            this.elResCustom.classList.add('open');
            this.elResW.value = String(this.logicalWidth);
            this.elResH.value = String(this.logicalHeight);
          } else {
            this.elResCustom.classList.remove('open');
            const p = RESOLUTION_PRESETS.find((x) => x.id === val);
            if (p) this.applyResolution(p.w, p.h, true);
          }
        };
      }
      if (this.btnResApply) {
        this.btnResApply.onclick = () => {
          const w = Math.max(240, Math.min(1920, Number(this.elResW.value) || 390));
          const h = Math.max(240, Math.min(1920, Number(this.elResH.value) || 844));
          this.elResCustom.classList.remove('open');
          this.applyResolution(w, h, true);
        };
      }

      this.elTitle.textContent = this.displayName;
      this.elTitle.title = this.spec.bundleId || this.spec.name || '';
      this.refreshLabels();
    }

    setRoundedFrame(rounded) {
      this.roundedFrame = !!rounded;
      try { localStorage.setItem(ROUNDED_FRAME_KEY, this.roundedFrame ? '1' : '0'); } catch (_) {}
      if (this.el) {
        this.el.classList.toggle('rounded-window', this.roundedFrame);
        this.el.classList.toggle('rect-window', !this.roundedFrame);
      }
      if (this.elBezel) {
        this.elBezel.classList.toggle('rect-frame', !this.roundedFrame);
        this.elBezel.style.borderRadius = this.roundedFrame ? (this.logicalWidth > 550 ? '18px' : '30px') : '0px';
      }
      // Preserve current recorded logicalWidth × logicalHeight without resetting resolution
      this.fitBezelToWindow();
      this.syncResolutionUI();
    }

    setTouchEmulation(enabled) {
      this.touchEmulation = !!enabled;
      try { localStorage.setItem(TOUCH_EMULATION_KEY, this.touchEmulation ? '1' : '0'); } catch (_) {}
      if (this.elTouchEmulToggle) this.elTouchEmulToggle.checked = this.touchEmulation;
      const frames = [];
      if (this.fullWebFrame) frames.push(this.fullWebFrame);
      if (this.elScreen) {
        this.elScreen.querySelectorAll('iframe.webview-frame').forEach((f) => frames.push(f));
      }
      for (const f of frames) {
        if (f && f.__wasmanyPort) {
          try { f.__wasmanyPort.postMessage({ type: 'touchEmulation', enabled: this.touchEmulation }); } catch (_) {}
        }
      }
    }

    applyThemeToApp(theme) {
      const mode = theme === 'light' ? 'light' : 'dark';
      if (this.elBezel) this.elBezel.dataset.theme = mode;
      if (this.elScreen) this.elScreen.dataset.theme = mode;
      this.el.querySelectorAll('iframe').forEach((ifr) => {
        try {
          if (ifr.__wasmanyPort) {
            ifr.__wasmanyPort.postMessage({ type: 'theme', mode });
          } else if (ifr.contentWindow) {
            ifr.contentWindow.postMessage({ __wasmanyTheme: mode }, '*');
          }
        } catch (_) {}
      });
    }

    renderInfoPopover() {
      if (!this.elInfoBody) return;
      const pkgId = (this.snapshot && this.snapshot.bundleId) || this.spec.bundleId || '—';
      const engine = this.platform === 'ios' ? 'iOS ARM64 (Wasm DBT)' : 'Android Dalvik + ARM64 (Wasm DBT)';
      const hashStr = this.spec.hash ? this.spec.hash.slice(0, 16) + '…' : '—';
      const appPath = this.spec.appDir || '—';
      const steps = `Dalvik ${this.runtimeStats.dalvikSteps || 0} · ARM64 ${this.runtimeStats.arm64Steps || 0}`;
      this.elInfoBody.innerHTML = `
        <div class="os-pop-kv"><span>${escapeHtml(t('infoName'))}</span><strong>${escapeHtml(this.displayName)}</strong></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoPkg'))}</span><code title="${escapeHtml(pkgId)}">${escapeHtml(pkgId)}</code></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoEngine'))}</span><span>${escapeHtml(engine)}</span></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoRes'))}</span><code>${this.logicalWidth}×${this.logicalHeight}</code></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoHash'))}</span><code title="${escapeHtml(this.spec.hash || '')}">${escapeHtml(hashStr)}</code></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoPath'))}</span><code title="${escapeHtml(appPath)}">${escapeHtml(appPath)}</code></div>
        <div class="os-pop-kv"><span>${escapeHtml(t('infoSteps'))}</span><code>${escapeHtml(steps)}</code></div>
      `;
    }

    syncResolutionUI() {
      const lw = Math.max(200, Math.round(this.logicalWidth || 390));
      const lh = Math.max(200, Math.round(this.logicalHeight || 844));
      if (this.elResW) this.elResW.value = String(lw);
      if (this.elResH) this.elResH.value = String(lh);
      if (this.elResSelect) {
        const match = RESOLUTION_PRESETS.find((p) => Math.abs(p.w - lw) <= 2 && Math.abs(p.h - lh) <= 2);
        const customOpt = this.elResSelect.querySelector('option[value="custom"]');
        if (customOpt) {
          customOpt.textContent = match ? t('resCustom') : `${lw}×${lh} (${lang === 'zh' ? '自定义' : 'Custom'})`;
        }
        this.elResSelect.value = match ? match.id : 'custom';
      }
      if (this.openPopover === 'info') this.renderInfoPopover();
    }

    scheduleWorkerResize(surfW, surfH, logicalW, logicalH, immediate = false) {
      if (!this.worker) return;
      const send = () => {
        this._resizeTimer = null;
        if (!this.worker) return;
        const scale = Math.max(2, Math.min(window.devicePixelRatio || 2, 3));
        this.worker.postMessage({
          cmd: 'resizeSurface',
          width: surfW,
          height: surfH,
          logicalWidth: Math.round(logicalW || this.logicalWidth || 390),
          logicalHeight: Math.round(logicalH || this.logicalHeight || 844),
          screenScale: scale,
        });
      };
      if (this._resizeTimer) { clearTimeout(this._resizeTimer); this._resizeTimer = null; }
      if (immediate) send();
      else this._resizeTimer = setTimeout(send, 85);
    }

    fitIOSStageToScreen() {
      if (!this.elScreen || this.platform !== 'ios') return;
      const wrap = this.elScreen.querySelector('.ios-stage-wrap');
      const stage = wrap && wrap.querySelector('.ios-stage');
      if (!wrap || !stage) return;
      const screenW = wrap.parentElement.clientWidth;
      const screenH = wrap.parentElement.clientHeight;
      if (screenW < 40 || screenH < 40) return;
      const designW = Number(stage.dataset.designW) || 390;
      const designH = Number(stage.dataset.designH) || 844;
      const ratio = screenW / designW;
      const unscaledH = Math.max(designH, Math.ceil(screenH / ratio));
      stage.style.width = designW + 'px';
      stage.style.height = unscaledH + 'px';
      stage.style.transformOrigin = '0 0';
      stage.style.transform = Math.abs(ratio - 1) < 0.004 ? '' : `scale(${ratio.toFixed(4)})`;
      wrap.style.width = screenW + 'px';
      wrap.style.height = Math.max(screenH, Math.ceil(unscaledH * ratio)) + 'px';
    }

    applyResolution(w, h, resizeWin = false) {
      this.logicalWidth = Math.round(w);
      this.logicalHeight = Math.round(h);
      if (this.elBezel) {
        this.elBezel.style.width = this.logicalWidth + 'px';
        this.elBezel.style.height = this.logicalHeight + 'px';
        this.elBezel.style.borderRadius = this.roundedFrame ? (this.logicalWidth > 550 ? '18px' : '34px') : '0px';
      }
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const surfW = Math.round(Math.max(120, this.logicalWidth) * dpr);
      const surfH = Math.round(Math.max(120, this.logicalHeight - (this.roundedFrame ? 30 : 0)) * dpr);
      this.surfaceWidth = surfW;
      this.surfaceHeight = surfH;
      this.scheduleWorkerResize(surfW, surfH, this.logicalWidth, this.logicalHeight, true);
      if (resizeWin && window.__wasmanyWM) {
        const chromeH = (this.el.querySelector('.device-header')?.offsetHeight || 38) + (this.showConsole ? 168 : 0) + (this.roundedFrame ? 12 : 0);
        const padW = this.roundedFrame ? 12 : 0;
        const targetW = Math.min(Math.max(300, this.logicalWidth + padW), Math.max(360, window.innerWidth - 120));
        const targetH = Math.min(Math.max(360, this.logicalHeight + chromeH), Math.max(420, window.innerHeight - 62));
        window.__wasmanyWM.resizeWindowTo('app-' + this.id, targetW, targetH);
      }
      this.fitBezelToWindow();
      this.syncResolutionUI();
    }

    handleWindowResize(reason = 'layout') {
      if (!this.elBezelStage || !this.elBezel) return;
      if (reason === 'resize-drag' || reason === 'maximize' || reason === 'arrange' || reason === 'init') {
        const pad = this.roundedFrame ? 12 : 0;
        const cw = Math.round(this.elBezelStage.clientWidth - pad);
        const ch = Math.round(this.elBezelStage.clientHeight - pad);
        if (cw >= 180 && ch >= 180) {
          this.logicalWidth = cw;
          this.logicalHeight = ch;
          this.syncResolutionUI();
        }
      }
      this.fitBezelToWindow();
    }

    fitBezelToWindow() {
      if (!this.elBezelStage || !this.elBezel) return;
      if (!this.roundedFrame) {
        // Flush edge-to-edge rectangular viewport (no extra outer wrapper)
        this.elBezel.style.width = '';
        this.elBezel.style.height = '';
        this.elBezel.style.transform = '';
        const cw = Math.max(200, Math.round(this.elBezelStage.clientWidth));
        const ch = Math.max(200, Math.round(this.elBezelStage.clientHeight));
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const sw = Math.round(cw * dpr);
        const sh = Math.round(ch * dpr);
        if (this.worker && (Math.abs(sw - this.surfaceWidth) > 8 || Math.abs(sh - this.surfaceHeight) > 8)) {
          this.surfaceWidth = sw;
          this.surfaceHeight = sh;
          this.scheduleWorkerResize(sw, sh, cw, ch, false);
        }
        this.fitIOSStageToScreen();
        return;
      }
      const availW = Math.max(120, this.elBezelStage.clientWidth - 12);
      const availH = Math.max(120, this.elBezelStage.clientHeight - 12);
      const scale = Math.min(availW / this.logicalWidth, availH / this.logicalHeight, 1.5);
      this.elBezel.style.width = this.logicalWidth + 'px';
      this.elBezel.style.height = this.logicalHeight + 'px';
      this.elBezel.style.borderRadius = this.logicalWidth > 550 ? '18px' : '30px';
      this.elBezel.style.transform = `scale(${scale.toFixed(4)})`;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const sw = Math.round(Math.max(120, this.logicalWidth) * dpr);
      const sh = Math.round(Math.max(120, this.logicalHeight - 30) * dpr);
      if (this.worker && (Math.abs(sw - this.surfaceWidth) > 8 || Math.abs(sh - this.surfaceHeight) > 8)) {
        this.surfaceWidth = sw;
        this.surfaceHeight = sh;
        this.scheduleWorkerResize(sw, sh, this.logicalWidth, this.logicalHeight, false);
      }
      this.fitIOSStageToScreen();
    }

    refreshLabels() {
      if (this.btnRenameApp) this.btnRenameApp.textContent = '✎ ' + t('infoRename');
      this.btnCopyDiag.textContent = t('copyDiag');
      if (this.btnReportIssue) this.btnReportIssue.textContent = t('reportIssue');
      this.btnConsole.textContent = t('console');
      if (this.btnInfo) this.btnInfo.title = t('winInfo');
      if (this.btnSettings) this.btnSettings.title = t('winSettings');
      if (this.btnOpenFS) this.btnOpenFS.textContent = '📁 ' + t('setSandboxBtn');
      if (this.elLblRes) this.elLblRes.textContent = t('setResolution');
      if (this.elLblRounded) this.elLblRounded.textContent = t('setRoundedFrame');
      if (this.elLblTouchEmul) this.elLblTouchEmul.textContent = t('setTouchEmulation');
      if (this.elTouchEmulRow) {
        const isMobilePlat = !this.platform || this.platform === 'android' || this.platform === 'ios';
        this.elTouchEmulRow.style.display = isMobilePlat ? '' : 'none';
      }
      if (this.btnMinimize) this.btnMinimize.title = t('winMin');
      if (this.btnMaximize) this.btnMaximize.title = t('winMax');
      if (this.btnClose) this.btnClose.title = t('winClose');
      if (this.btnResApply) this.btnResApply.textContent = t('resApply');
      if (this.elResSelect) {
        this.elResSelect.innerHTML =
          RESOLUTION_PRESETS.map((p) => `<option value="${p.id}">${p.label}</option>`).join('') +
          `<option value="custom">${escapeHtml(t('resCustom'))}</option>`;
        this.syncResolutionUI();
      }
      this.btnRestart.textContent = '↻ ' + t('restart');
      if (this.elSimDone) this.elSimDone.textContent = t('simBrowserDone');
      if (this.platform === 'ios') {
        this.elPill.innerHTML = IOS_ICON_SVG;
        this.elPill.className = 'platform-icon icon-ios';
        this.elPill.title = 'iOS';
        this.elCameraCutout.className = 'phone-notch';
      } else if (this.platform === 'android') {
        this.elPill.innerHTML = ANDROID_ICON_SVG;
        this.elPill.className = 'platform-icon icon-android';
        this.elPill.title = 'Android';
        this.elCameraCutout.className = 'phone-punch';
      }
      if (this.openPopover === 'info') this.renderInfoPopover();
      this.updateAnomalyUI();
    }

    appendLog(line) {
      const ts = new Date().toISOString().slice(11, 23);
      const entry = `${ts} ${line}`;
      this.logs.push(entry);
      if (this.logs.length > 500) this.logs.shift();
      this.elConsole.textContent = this.logs.join('\n');
      this.elConsole.scrollTop = this.elConsole.scrollHeight;
      this.inspectLogLine(line, ts);
      if (line.startsWith('[diag]') || line.startsWith('[video]') || line.startsWith('[av]') || line.startsWith('[media]') || line.startsWith('[worker') || line.startsWith('[webview') || line.startsWith('[web-ipc') || line.startsWith('[net/') || line.startsWith('[rust/') || line.startsWith('[arm64-') || line.startsWith('[dalvik-') || line.startsWith('[runtime]') || line.startsWith('[gpu') || line.startsWith('[egl') || line.startsWith('[gles') || line.startsWith('[metal')) {
        console.log(`[WasmAny#${this.id}:${this.platform || '?'}] ${entry}`);
      }
    }

    inspectLogLine(line, ts) {
      if (!line) return;
      // Track runtime stats from structured engine logs
      let m;
      if ((m = line.match(/^\[arm64-cpp\] engine ready \(mode=([^)]+)\)/))) {
        this.runtimeStats.engineMode = m[1];
        return;
      }
      if ((m = line.match(/^\[dalvik-cpp\] engine ready \(mode=([^)]+)\)/))) {
        this.runtimeStats.dalvikMode = m[1];
        return;
      }
      if ((m = line.match(/^\[wasmany\/android\] Mounted [^\s]+ \(dex=(\d+), classes=(\d+), launcher=([^)]+)\)/))) {
        this.runtimeStats.dexCount = Number(m[1]);
        this.runtimeStats.classCount = Number(m[2]);
        this.runtimeStats.launcher = m[3];
        return;
      }
      if ((m = line.match(/^\[wasmany\/android\] Ready \((\d+) Dalvik steps, (\d+) ARM64 steps\)/))) {
        this.runtimeStats.dalvikSteps = Number(m[1]);
        this.runtimeStats.arm64Steps = Number(m[2]);
        return;
      }
      if ((m = line.match(/^\[wasmany\/ios\] Ready \((\d+) ARM64 steps\)/))) {
        this.runtimeStats.arm64Steps = Number(m[1]);
        return;
      }
      // Track deduplicated missing APIs / native symbols
      if ((m = line.match(/^\[(UNIMPL|UNIMPL-SYM|elf-unimpl)\]\s+(.+)$/))) {
        const key = `[${m[1]}] ${m[2].trim()}`;
        this.unimplCounts.set(key, (this.unimplCounts.get(key) || 0) + 1);
        return;
      }
      // Detect real uncaught runtime / VM / native / worker / WebView exceptions
      const isExc =
        line.startsWith('[boot-error]') ||
        line.startsWith('[worker-error]') ||
        line.startsWith('[webview-err]') ||
        line.startsWith('[webview-mount-err]') ||
        line.startsWith('[web-ipc-err]') ||
        line.includes(' exc: ') ||
        line.includes('exit err:') ||
        line.includes('VM step limit exceeded') ||
        line.includes('step limit exceeded') ||
        line.includes('executed zero instruction') ||
        line.includes('native abort()');
      if (isExc) {
        const clean = line.trim();
        const existing = this.exceptions.find((x) => x.message === clean);
        if (existing) {
          existing.count++;
          existing.lastAt = ts;
        } else if (this.exceptions.length < 30) {
          this.exceptions.push({ at: ts, lastAt: ts, count: 1, message: clean });
        }
        if (this.bootCompleted || this.bootError) {
          this.updateAnomalyUI();
        }
      }
    }

    hasWebViewContent(html, url, visibility) {
      if (html?.trim()) return !emptyWebDocument.test(html);
      const src = (url || '').trim();
      if (/^(?:https?:\/\/[^/\s]+|\/)/i.test(src)) {
        // URL-only network navigation can keep loading in the iframe without
        // publishing any new snapshots. Give it room without counting it as content.
        visibility.loading = true;
        return false;
      }
      return /^(?:blob:\S+|data:[^,]*,.+)/is.test(src);
    }

    hasAndroidVisibleNode(node, visibility) {
      if (!node || node.visibility === 8 || node.visibility === 4) return false;
      if (node.text && String(node.text).trim()) return true;
      if (node.imageB64 || node.bgImage || node.srcImage ||
          this.hasWebViewContent(node.webHtml, node.webUrl, visibility)) return true;
      const tag = node.tag || '';
      const shortTag = tag.includes('.') ? tag.slice(tag.lastIndexOf('.') + 1) : tag;
      if (androidVisibleTags.has(shortTag) || shortTag.endsWith('Button') || shortTag.includes('EditText')) return true;
      for (const ch of node.children || []) {
        if (this.hasAndroidVisibleNode(ch, visibility)) return true;
      }
      return false;
    }

    hasIOSVisibleNode(node, visibility) {
      if (!node || node.hidden || node.alpha === 0) return false;
      if ((node.text && String(node.text).trim()) || (node.title && String(node.title).trim())) return true;
      if (node.imageB64 || this.hasWebViewContent(node.webHtml, node.webUrl, visibility)) return true;
      if (iosVisibleClasses.has(node.class)) return true;
      for (const ch of node.children || []) {
        if (this.hasIOSVisibleNode(ch, visibility)) return true;
      }
      return false;
    }

    classifySnapshotVisibility(snapshot, visibility) {
      const platform = snapshot?.platform;
      if (platform !== 'android' && platform !== 'ios') return;
      const ui = snapshot[platform];
      if (!ui) return;
      const overlay = ui.overlay;
      const web = ui.webView;
      const iosNavigation = platform === 'ios' && (ui.tabBar?.items?.length ||
        (!visibility.fullWebMount && !ui.navigationBarHidden && (ui.title?.trim() ||
          ui.navigationButtons?.left?.length || ui.navigationButtons?.right?.length)));
      if (ui.dialog || ui.alert || iosNavigation || overlay?.isModalSheet ||
          (overlay?.videoUrl && !overlay.videoEnded) ||
          this.hasWebViewContent(overlay?.webHtml, overlay?.webUrl, visibility)) {
        visibility.visible = true;
        return;
      }
      if (visibility.fullWebMount) {
        visibility.visible = visibility.fullWebMount === 'content';
        visibility.loading ||= visibility.fullWebMount === 'loading';
        return;
      }
      visibility.visible = this.hasWebViewContent(web?.html, web?.url, visibility) ||
        (platform === 'android'
          ? this.hasAndroidVisibleNode(ui.root, visibility)
          : this.hasIOSVisibleNode(ui.root, visibility));
    }

    snapshotVisibility() {
      const snapshot = this.snapshot;
      const fullWebMount = this.fullWebFrame?.isConnected ? this.fullWebMountState : '';
      const cached = this.visibilityCache;
      if (cached && cached.snapshot === snapshot && cached.fullWebMount === fullWebMount) return cached;
      const visibility = { snapshot, fullWebMount, visible: false, loading: false };
      this.classifySnapshotVisibility(snapshot, visibility);
      this.visibilityCache = visibility;
      return visibility;
    }

    hasVisibleUI() {
      return !!this.gpuActiveKind || this.snapshotVisibility().visible;
    }

    getTopUnimpl(limit = 25) {
      return [...this.unimplCounts.entries()]
        .sort((a, b) => b[1] - a[1])
        .slice(0, limit)
        .map(([api, count]) => ({ api, count }));
    }

    updateAnomalyUI(allowBlankAlert = false) {
      if (!this.elAnomaly) return;
      if (this.anomalyDismissed) {
        this.elAnomaly.style.display = 'none';
        return;
      }
      const hasUIOrLoading = this.hasVisibleUI() || this.snapshotVisibility().loading;
      const fgExceptions = this.exceptions.filter((x) => !String(x.message || '').startsWith('[elf-thread '));
      const hasExc = (hasUIOrLoading ? fgExceptions.length > 0 : this.exceptions.length > 0) || !!this.bootError;
      const isBlankAfterBoot = this.bootCompleted && !hasUIOrLoading && (hasExc || allowBlankAlert);

      // Hide while healthy or still booting without fatal error
      if (!this.bootError && !isBlankAfterBoot && !hasExc) {
        this.elAnomaly.style.display = 'none';
        return;
      }
      if (!this.bootError && !this.bootCompleted) {
        this.elAnomaly.style.display = 'none';
        return;
      }

      const mode = (this.bootError || isBlankAfterBoot) ? 'card' : 'bar';
      const activeExcs = (hasUIOrLoading && fgExceptions.length > 0) ? fgExceptions : this.exceptions;
      const firstErr = this.bootError || (activeExcs[0] ? activeExcs[0].message : '');

      if (mode === 'card') {
        const title = hasExc ? t('anomalyTitleExc') : t('anomalyTitleBlank');
        const detailLines = [];
        if (this.bootError) detailLines.push('[boot-error] ' + this.bootError);
        for (const ex of this.exceptions.slice(0, 4)) {
          const suffix = ex.count > 1 ? ` (×${ex.count})` : '';
          if (!this.bootError || !ex.message.includes(this.bootError)) {
            detailLines.push(ex.message + suffix);
          }
        }
        if (detailLines.length === 0) {
          const topU = this.getTopUnimpl(6);
          if (topU.length > 0) {
            detailLines.push('Top unimplemented APIs:');
            for (const u of topU) detailLines.push(`  ${u.api}${u.count > 1 ? ` (×${u.count})` : ''}`);
          } else {
            detailLines.push(`Platform=${this.platform || 'unknown'} · Dalvik=${this.runtimeStats.dalvikSteps} · ARM64=${this.runtimeStats.arm64Steps}`);
          }
        }
        this.elAnomaly.className = 'anomaly-panel mode-card';
        this.elAnomaly.innerHTML = '';

        const box = document.createElement('div');
        box.className = 'anomaly-card';

        const hdr = document.createElement('div');
        hdr.className = 'anomaly-hdr';
        hdr.textContent = '⚠️ ' + title;
        box.appendChild(hdr);

        const pre = document.createElement('pre');
        pre.className = 'anomaly-detail';
        pre.textContent = detailLines.join('\n');
        box.appendChild(pre);

        const hint = document.createElement('div');
        hint.className = 'anomaly-hint';
        hint.textContent = t('anomalyHint');
        box.appendChild(hint);

        const primaryBtn = document.createElement('button');
        primaryBtn.className = 'btn btn-primary anomaly-cta';
        primaryBtn.textContent = '📋 ' + t('anomalyCta');
        primaryBtn.onclick = () => this.copyDiagAndOpenIssue(primaryBtn);
        box.appendChild(primaryBtn);

        const row = document.createElement('div');
        row.className = 'anomaly-sub-actions';

        const logBtn = document.createElement('button');
        logBtn.className = 'btn btn-sm';
        logBtn.textContent = t('anomalyViewLogs');
        logBtn.onclick = () => {
          this.showConsole = true;
          this.elConsole.classList.remove('hidden');
        };
        row.appendChild(logBtn);

        const waboBtn = document.createElement('button');
        waboBtn.className = 'btn btn-sm';
        waboBtn.textContent = t('askWaboBtn');
        waboBtn.onclick = () => window.__wasmanyAgent && window.__wasmanyAgent.debugInstance(this.id);
        row.appendChild(waboBtn);

        const dismissBtn = document.createElement('button');
        dismissBtn.className = 'btn btn-sm btn-ghost';
        dismissBtn.textContent = t('anomalyDismiss');
        dismissBtn.onclick = () => {
          this.anomalyDismissed = true;
          this.elAnomaly.style.display = 'none';
        };
        row.appendChild(dismissBtn);

        box.appendChild(row);
        this.elAnomaly.appendChild(box);
        this.elAnomaly.style.display = 'flex';
      } else {
        this.elAnomaly.className = 'anomaly-panel mode-bar';
        this.elAnomaly.innerHTML = '';

        const bar = document.createElement('div');
        bar.className = 'anomaly-bar';

        const txt = document.createElement('div');
        txt.className = 'anomaly-bar-text';
        txt.title = firstErr;
        txt.textContent = `⚠️ ${t('anomalyBarPrefix')} (${this.exceptions.length}): ${firstErr.slice(0, 72)}`;
        bar.appendChild(txt);

        const acts = document.createElement('div');
        acts.className = 'anomaly-bar-actions';

        const waboBarBtn = document.createElement('button');
        waboBarBtn.className = 'btn btn-sm';
        waboBarBtn.textContent = t('askWaboBtn');
        waboBarBtn.onclick = () => window.__wasmanyAgent && window.__wasmanyAgent.debugInstance(this.id);
        acts.appendChild(waboBarBtn);

        const repBtn = document.createElement('button');
        repBtn.className = 'btn btn-sm btn-primary';
        repBtn.textContent = t('anomalyShortCta');
        repBtn.onclick = () => this.copyDiagAndOpenIssue(repBtn);
        acts.appendChild(repBtn);

        const closeBtn = document.createElement('button');
        closeBtn.className = 'btn btn-sm btn-ghost';
        closeBtn.textContent = '×';
        closeBtn.title = t('anomalyDismiss');
        closeBtn.onclick = () => {
          this.anomalyDismissed = true;
          this.elAnomaly.style.display = 'none';
        };
        acts.appendChild(closeBtn);

        bar.appendChild(acts);
        this.elAnomaly.appendChild(bar);
        this.elAnomaly.style.display = 'flex';
      }
    }

    buildGitHubIssueURL() {
      const appName = this.spec.name || this.snapshot?.appName || 'Unknown App';
      const bundleId = this.snapshot?.bundleId || '';
      const plat = this.platform || 'unknown';
      const firstErr = (this.bootError || (this.exceptions[0] ? this.exceptions[0].message : '') || (!this.hasVisibleUI() ? 'Blank screen after launch' : 'Runtime issue'))
        .replace(/\s+/g, ' ')
        .slice(0, 80);
      const title = `[Compat][${plat}] ${bundleId || appName}: ${firstErr}`;

      const lines = [
        '### App Info (no APK/IPA upload needed)',
        `- **App**: \`${appName}\``,
        `- **Bundle / Package ID**: \`${bundleId || '(unknown)'}\``,
        `- **Platform**: \`${plat}\` · **Engine**: \`${this.runtimeStats.engineMode || 'default'}\` · **Backend**: \`${backendState.mode}\``,
        `- **Build**: \`${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.version) || 'dev'} (${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || 'dev'})\``,
        `- **Steps**: Dalvik=${this.runtimeStats.dalvikSteps}, ARM64=${this.runtimeStats.arm64Steps}`,
        `- **Browser**: \`${navigator.userAgent}\``,
        '',
        '### Captured Exceptions',
      ];
      if (this.bootError) {
        lines.push('```text', '[boot-error] ' + this.bootError, '```');
      } else if (this.exceptions.length > 0) {
        lines.push('```text');
        for (const ex of this.exceptions.slice(0, 5)) {
          lines.push(ex.message.slice(0, 260) + (ex.count > 1 ? ` (×${ex.count})` : ''));
        }
        lines.push('```');
      } else {
        lines.push('_No explicit exception logged (e.g. blank screen or UI mismatch)._');
      }
      const topU = this.getTopUnimpl(10);
      if (topU.length > 0) {
        lines.push('', '### Top Unimplemented APIs', '```text');
        for (const u of topU) lines.push(`${u.api}${u.count > 1 ? ` (×${u.count})` : ''}`);
        lines.push('```');
      }
      lines.push(
        '',
        '### Full Diagnostics',
        '> 📋 Full WasmAny diagnostics have been copied to your clipboard — please paste (`Ctrl+V` / `Cmd+V`) inside the code block below:',
        '',
        '```text',
        '<!-- Paste WasmAny Diagnostics here -->',
        '```'
      );
      const body = lines.join('\n').slice(0, 3200);
      return `${GITHUB_NEW_ISSUE_URL}?title=${encodeURIComponent(title)}&body=${encodeURIComponent(body)}`;
    }

    copyDiagAndOpenIssue(btn) {
      const diag = this.exportDiagnostics();
      copyTextWithFeedback(diag, btn);
      this.showToast(t('copiedOpenIssue'));
      const url = this.buildGitHubIssueURL();
      window.open(url, '_blank', 'noopener,noreferrer');
    }

    sendAndroidKey(action, keyCode, metaState, repeatCount, gpu) {
      const worker = this.worker;
      const payload = { action, keyCode, metaState, repeatCount };
      if (gpu) {
        worker.postMessage({ cmd: 'key', ...payload });
        return;
      }
      return this.callWorker('key', { ...payload, snapshot: true }).then(sj => {
        if (worker === this.worker && !this.backgrounded && sj) this.applySnapshotJSON(sj);
      }).catch(error => {
        if (worker === this.worker) this.appendLog('[key] ' + error);
      });
    }

    releaseAndroidKeys() {
      if (!this.androidKeys.size) return;
      const pending = [];
      if (this.worker) {
        for (const keyCode of this.androidKeys.keys()) {
          const task = this.sendAndroidKey(1, keyCode, 0, 0, this.gpuActiveKind);
          if (task) pending.push(task);
        }
      }
      this.androidKeys.clear();
      if (pending.length) return Promise.all(pending);
    }

    handleKey(event) {
      if (event.isComposing || event.keyCode === 229 || !this.worker || this.backgrounded) return;
      const gpu = event.currentTarget === this.elGpuStage;
      if (gpu && !this.gpuActiveKind) return;
      const action = event.type === 'keydown' ? 0 : 1;
      if (this.platform !== 'android') {
        if (gpu) this.worker.postMessage({ cmd: 'key', action, keyCode: event.keyCode || 0 });
        return;
      }
      if (!gpu) {
        if (event.target !== this.elScreen && !event.target.closest('.and-root')) return;
        if (event.target.closest('input,textarea,select,a,[contenteditable]')) return;
        if (event.key === 'Escape' || event.key === 'Tab') return;
        if ((event.key === 'Enter' || event.key === ' ') && event.target.closest('button,[role="button"]')) return;
      }
      const keyCode = androidKeyCodes.get(event.code);
      if (!keyCode) return;
      const held = this.androidKeys;
      if (action && !held.has(keyCode)) return;
      const repeat = !action && event.repeat ? (held.get(keyCode) || 0) + 1 : 0;
      if (action) held.delete(keyCode);
      else held.set(keyCode, repeat);
      if (!event.ctrlKey && !event.metaKey && !event.altKey) event.preventDefault();
      this.sendAndroidKey(action, keyCode, androidMetaState(event, held), repeat, gpu);
    }

    _bindGPUInput() {
      const stage = this.elGpuStage;
      if (!stage) return;
      const active = new Map();
      const send = (action, ev) => {
        const id = ev.pointerId;
        const pointer = active.get(id);
        if (!pointer) return;
        // Minimized stages have no bounds. Cancel at the last known point.
        if (action !== 3) {
          const rect = stage.getBoundingClientRect();
          if (rect.width && rect.height) {
            pointer.x = (ev.clientX - rect.left) * this.surfaceWidth / rect.width;
            pointer.y = (ev.clientY - rect.top) * this.surfaceHeight / rect.height;
          }
        }
        if (action === 1 || action === 3) {
          active.delete(id);
          this.pointerCancels.delete(pointer.cancel);
          if (stage.hasPointerCapture(id)) stage.releasePointerCapture(id);
        }
        if (pointer.worker === this.worker) {
          this.worker.postMessage({ cmd: 'touch', action, pointerId: id, x: pointer.x, y: pointer.y });
        }
      };
      stage.addEventListener('pointerdown', ev => {
        if (!this.worker || !this.gpuActiveKind || this.backgrounded || active.has(ev.pointerId)) return;
        if (this.audio) this.audio.ensureContext();
        stage.focus();
        try { stage.setPointerCapture(ev.pointerId); } catch (_) {}
        const cancel = () => send(3, ev);
        active.set(ev.pointerId, { worker: this.worker, x: 0, y: 0, cancel });
        this.pointerCancels.add(cancel);
        send(0, ev);
      });
      stage.addEventListener('pointermove', ev => send(2, ev));
      stage.addEventListener('pointerup', ev => send(1, ev));
      stage.addEventListener('pointercancel', ev => send(3, ev));
      stage.addEventListener('lostpointercapture', ev => send(3, ev));
      for (const target of [stage, this.elScreen]) {
        target.addEventListener('keydown', event => this.handleKey(event));
        target.addEventListener('keyup', event => this.handleKey(event));
        target.addEventListener('focusout', event => {
          if (this.mountingNative || !this.androidKeys.size) return;
          if (!target.contains(event.relatedTarget) ||
              event.relatedTarget.closest('input,textarea,select,a,[contenteditable]')) this.releaseAndroidKeys();
        });
      }
    }

    _createGPUSurfaces() {
      this.gpuActiveKind = '';
      this.fallbackGL = null;
      this.fallback2D = null;
      this.elGpuStage.classList.remove('active');
      this.elGpuHud.style.display = 'none';
      for (const old of this.elGpuStage.querySelectorAll('canvas.gpu-canvas')) old.remove();

      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      this.surfaceWidth = Math.round(380 * dpr);
      this.surfaceHeight = Math.round(724 * dpr);

      const cGL = document.createElement('canvas');
      cGL.className = 'gpu-canvas';
      cGL.width = this.surfaceWidth;
      cGL.height = this.surfaceHeight;
      this.elCanvasGL = cGL;

      const c2D = document.createElement('canvas');
      c2D.className = 'gpu-canvas';
      c2D.width = this.surfaceWidth;
      c2D.height = this.surfaceHeight;
      this.elCanvas2D = c2D;

      this.elGpuStage.insertBefore(c2D, this.elGpuHud);
      this.elGpuStage.insertBefore(cGL, c2D);

      let offGL = null;
      let off2D = null;
      if (typeof cGL.transferControlToOffscreen === 'function') {
        try {
          offGL = cGL.transferControlToOffscreen();
          off2D = c2D.transferControlToOffscreen();
        } catch (_) {
          offGL = null;
          off2D = null;
        }
      }
      return { offGL, off2D };
    }

    _activateGPU(kind) {
      if (this.gpuActiveKind === kind) return;
      this.gpuActiveKind = kind;
      this.elGpuStage.classList.add('active');
      this.elCanvasGL.classList.toggle('active', kind === 'webgl2');
      this.elCanvas2D.classList.toggle('active', kind === 'canvas2d');
      this.elGpuHud.style.display = 'block';
      this._startVSyncLoop();
      this.updateAnomalyUI(false);
    }

    _updateGPUHud(st) {
      if (!st || !this.elGpuHud) return;
      const fps = st.fps ? `${st.fps} FPS` : `${st.frames}f`;
      const extra = st.lastFrameDraws !== undefined ? ` · ${st.lastFrameDraws} draws` : '';
      const tag = st.backend && st.backend.includes('canvas2d') ? '2D' : 'WebGL2';
      this.elGpuHud.textContent = `${fps} · ${tag}${extra}`;
    }

    _startTimerLoop() {
      // ArkUI is event driven. Its WebApp variant owns its browser timers.
      if (this.timerHandle || this.backgrounded || this.platform === 'harmony') return;
      const worker = this.worker;
      this.timerHandle = setInterval(() => {
        const nonVsyncPending = this.pending.size - (this.vsyncInFlight ? 1 : 0);
        if (worker === this.worker && !this.backgrounded && nonVsyncPending <= 0 && !this.fullWebFrame && !this.gpuActiveKind) {
          this.callWorker('tickTimers').then(sj => {
            if (worker === this.worker && !this.backgrounded) this.applySnapshotJSON(sj);
          }).catch(() => {});
        }
      }, 2000);
    }

    // Captured pointers can survive a rerender. End them before suspending
    // the guest, even if the browser never delivers pointerup or cancel.
    cancelPointers() {
      const pending = [];
      for (const cancel of this.pointerCancels) {
        const result = cancel();
        if (result) pending.push(result);
      }
      this.pointerCancels.clear();
      this.androidMotion = null;
      return pending.length ? Promise.all(pending) : null;
    }

    syncVisibility() {
      if (!this.bootCompleted || !this.worker || !['ios', 'android', 'harmony'].includes(this.platform)) return;
      const hidden = this.minimized || document.hidden;
      if (hidden === this.backgrounded) return;
      this.backgrounded = hidden;
      const worker = this.worker;
      const cancelled = hidden && this.cancelPointers();
      const released = hidden && this.releaseAndroidKeys();
      if (hidden && this.timerHandle) {
        clearInterval(this.timerHandle);
        this.timerHandle = null;
      }
      if (hidden) this._armJavaFrame();
      if (hidden && this.vsyncActive) {
        this.resumeVSync = this.platform !== 'harmony';
        this._stopVSyncLoop();
      }
      // ArkUI edits normally travel with the next user action. Commit the
      // current draft before the guest's page-hide hooks run.
      const edits = [];
      if (hidden && this.platform === 'harmony') {
        for (const input of this.elScreen.querySelectorAll('input.harmony-text-input')) {
          if (input.value !== input.defaultValue) edits.push([input.dataset.action, input.value]);
        }
      }
      const edit = this.nativeEdit;
      const transition = this.visibilityUpdate.then(async () => {
        if (cancelled) await cancelled;
        if (released) await released;
        if (edit) await edit.catch(() => {});
        if (this.worker !== worker) return;
        const sj = await this.callWorker('setBackgrounded', { hidden, edits });
        if (this.worker !== worker || hidden || this.backgrounded || transition !== this.visibilityUpdate) return;
        this.applySnapshotJSON(sj);
        this.scheduleAndroidScroll();
        this._startTimerLoop();
        this._armJavaFrame();
        if (this.resumeVSync) this._startVSyncLoop();
      }).catch(err => {
        if (this.worker === worker) this.appendLog('[visibility] ' + err);
      });
      this.visibilityUpdate = transition;
    }

    // Java Choreographer callbacks are one-shot. Keep delayed work asleep
    // until its deadline and let an active surface loop drive its own frames.
    _armJavaFrame() {
      clearTimeout(this.javaFrameTimer);
      cancelAnimationFrame(this.javaFrameRAF);
      if (this.javaFrameDue == null || this.javaFrameBusy || !this.bootCompleted ||
          this.backgrounded || this.vsyncActive || !this.worker) return;
      const worker = this.worker;
      const wait = this.javaFrameDue - performance.now();
      if (wait > 0) {
        this.javaFrameTimer = setTimeout(() => this._armJavaFrame(), Math.min(2147483647, Math.ceil(wait)));
        return;
      }
      this.javaFrameRAF = requestAnimationFrame(async ts => {
        if (this.worker !== worker || this.backgrounded || this.vsyncActive) return;
        this.javaFrameDue = null;
        this.javaFrameBusy = true;
        try {
          const snapshot = await this.callWorker('vsync', { ts, javaFrame: true });
          if (snapshot && this.worker === worker && !this.backgrounded) this.applySnapshotJSON(snapshot);
        } catch (error) {
          if (this.worker === worker) this.appendLog('[frame] ' + error);
        } finally {
          if (this.worker === worker) {
            this.javaFrameBusy = false;
            this._armJavaFrame();
          }
        }
      });
    }

    _startVSyncLoop() {
      if (this.platform === 'harmony' || this.snapshot?.harmony) {
        this._requestHarmonyVSync();
        return;
      }
      if (this.backgrounded) { this.resumeVSync = true; return; }
      this.resumeVSync = false;
      if (this.vsyncActive) return;
      this.vsyncActive = true;
      const tick = (ts) => {
        if (!this.vsyncActive || !this.worker) return;
        this.vsyncRAF = requestAnimationFrame(tick);
        if (this.vsyncInFlight) return;
        this.vsyncInFlight = true;
        this.callWorker('vsync', { ts }).catch(() => {}).finally(() => {
          this.vsyncInFlight = false;
        });
      };
      this.vsyncRAF = requestAnimationFrame(tick);
    }

    _requestHarmonyVSync() {
      if (!this.worker || this.backgrounded) return;
      this.vsyncPending = true;
      if (!this.bootCompleted || this.vsyncRAF || this.vsyncInFlight) return;

      const worker = this.worker;
      this.vsyncActive = true;
      this.vsyncRAF = requestAnimationFrame(ts => {
        this.vsyncRAF = 0;
        this.vsyncPending = false;
        if (this.worker !== worker || this.backgrounded) {
          this.vsyncActive = false;
          return;
        }
        // Chromium can repeat a compositor timestamp under load. The
        // guest accepts strictly increasing nanoseconds and still has
        // its callback armed, so wait for a new frame before delivery.
        const ns = Math.round(ts * 1e6);
        if (ns <= this.lastHarmonyFrame) {
          this._requestHarmonyVSync();
          return;
        }
        this.lastHarmonyFrame = ns;
        const request = this.callWorker('vsync', { ts });
        this.vsyncInFlight = request;
        request.catch(() => {}).finally(() => {
          if (this.vsyncInFlight !== request) return;
          this.vsyncInFlight = false;
          this.vsyncActive = false;
          if (this.vsyncPending) this._requestHarmonyVSync();
        });
      });
    }

    _stopVSyncLoop() {
      this.vsyncActive = false;
      this.vsyncInFlight = false;
      this.vsyncPending = false;
      if (this.vsyncRAF) { cancelAnimationFrame(this.vsyncRAF); this.vsyncRAF = 0; }
    }

    showToast(msg) {
      this.elToast.textContent = msg;
      this.elToast.style.display = 'block';
      clearTimeout(this._toastTimer);
      this._toastTimer = setTimeout(() => { this.elToast.style.display = 'none'; }, 2400);
    }

    exportDiagnostics() {
      const vid = this.elOverlay.querySelector('video');
      const vidState = vid ? {
        src: vid.currentSrc || vid.src,
        readyState: vid.readyState,
        networkState: vid.networkState,
        videoWidth: vid.videoWidth,
        videoHeight: vid.videoHeight,
        duration: vid.duration,
        currentTime: vid.currentTime,
        paused: vid.paused,
        muted: vid.muted,
        error: vid.error ? { code: vid.error.code, message: vid.error.message } : null,
      } : null;
      const ov = this.snapshot && (this.snapshot.ios?.overlay || this.snapshot.android?.overlay || null);
      const header = {
        build: window.__WASMANY_BUILD__ || null,
        instanceId: this.id,
        platform: this.platform,
        app: this.spec.name,
        bundleId: this.snapshot?.bundleId || '',
        origin: location.href,
        backendMode: backendState.mode,
        ua: navigator.userAgent,
        runtimeStats: this.runtimeStats,
        uiState: {
          hasVisibleUI: this.hasVisibleUI(),
          hasFullWebView: !!this.fullWebFrame,
          gpuActiveKind: this.gpuActiveKind || '',
          overlayDisplay: getComputedStyle(this.elOverlay).display,
        },
        bootError: this.bootError || '',
        exceptions: this.exceptions,
        topUnimpl: this.getTopUnimpl(30),
        lastVideoSource: this.snapshot?.lastVideoSource || '',
        lastRenderedOverlayKey: this.lastRenderedOverlayKey,
        overlay: ov ? {
          videoUrl: ov.videoUrl,
          videoEnded: ov.videoEnded,
          webUrl: ov.webUrl,
          webHtmlLen: (ov.webHtml || '').length,
          vcClass: ov.vcClass || ov.activityClass || '',
        } : null,
        videoDOM: vidState,
      };
      return `=== WasmAny Diagnostics (#${this.id} ${this.platform}) ===\n${JSON.stringify(header, null, 2)}\n--- Last 120 Logs ---\n${this.logs.slice(-120).join('\n')}`;
    }

    callWorker(cmd, payload = {}, transfers = []) {
      const showBusy = cmd === 'tapView' || cmd === 'selectSegment' || cmd === 'tapDialog';
      if (showBusy && this.elBusyBar) this.elBusyBar.classList.add('active');
      return new Promise((resolve, reject) => {
        if (!this.worker) {
          if (showBusy && this.elBusyBar) this.elBusyBar.classList.remove('active');
          return reject(new Error('Worker not running'));
        }
        const reqId = this.reqSeq++;
        const finish = callback => value => {
          this.pending.delete(reqId);
          if (showBusy && this.elBusyBar) {
            this.busyRequests--;
            if (!this.busyRequests) this.elBusyBar.classList.remove('active');
          }
          callback(value);
        };
        if (showBusy && this.elBusyBar) this.busyRequests++;
        const request = { resolve: finish(resolve), reject: finish(reject) };
        this.pending.set(reqId, request);
        try {
          this.worker.postMessage(Object.assign({ reqId, cmd }, payload), transfers);
        } catch (err) {
          request.reject(err);
        }
      });
    }

    // A process restart cancels outstanding taps. Keep both replies and
    // cancellation errors scoped to the worker that received the event.
    async dispatchViewAction(cmd, payload) {
      const worker = this.worker;
      if (!worker) return;
      try {
        const snapshot = await this.callWorker(cmd, payload);
        if (this.worker === worker) this.applySnapshotJSON(snapshot);
      } catch (error) {
        if (this.worker === worker) throw error;
      }
    }

    recreateProcess() {
      if (this.recreating) return this.recreating;
      this.recreating = this.saveAndRestart().finally(() => { this.recreating = null; });
      return this.recreating;
    }

    async saveAndRestart() {
      const worker = this.worker;
      await this.visibilityUpdate;
      if (worker !== this.worker) return;
      if (this.nativeEdit) await this.nativeEdit;
      if (worker !== this.worker) return;
      await this.flushWebStorageSave();
      if (worker !== this.worker) return;
      let state = null;
      try {
        const raw = await this.callWorker('saveActivityState');
        if (raw && raw.byteLength > 0) state = raw;
      } catch (_) {}
      if (worker === this.worker) await this.start(state);
    }

    async start(activityState) {
      this.teardownWorker();
      this.bootController = new AbortController();
      const { signal } = this.bootController;
      this.logs = [];
      this.exceptions = [];
      this.unimplCounts = new Map();
      this.runtimeStats = { engineMode: '', launcher: '', dexCount: 0, classCount: 0, dalvikSteps: 0, arm64Steps: 0 };
      this.bootError = '';
      this.bootCompleted = false;
      this.anomalyDismissed = false;
      if (this.elAnomaly) {
        this.elAnomaly.style.display = 'none';
        this.elAnomaly.innerHTML = '';
      }
      this.elConsole.textContent = '';
      this.lastRenderedWebKey = '';
      this.inlineWebHTML = '';
      this.lastRenderedOverlayKey = '';
      this.overlayHTML = '';
      this.lastSnapshotJSON = '';
      this.elOverlay.style.display = 'none';
      this.elOverlay.innerHTML = '';
      this.elDialog.style.display = 'none';
      this.elBootCover.style.display = 'flex';

      try {
        let pkgBytes = this.spec.bytes;
        if (!pkgBytes && this.spec.file) {
          this.elBootText.textContent = t('booting');
          pkgBytes = new Uint8Array(await this.spec.file.arrayBuffer());
          // File.arrayBuffer cannot be cancelled on close or restart.
          if (signal.aborted) return;
          this.spec.bytes = pkgBytes;
        } else if (!pkgBytes && this.spec.url) {
          this.elBootText.textContent = t('downloading') + ' ' + (this.spec.name || '');
          const resp = await fetch(this.spec.url, { signal });
          if (!resp.ok) throw new Error('HTTP ' + resp.status + ' loading ' + this.spec.url);
          pkgBytes = new Uint8Array(await resp.arrayBuffer());
          if (signal.aborted) return;
          this.spec.bytes = pkgBytes;
        }

        this.elBootText.textContent = t('booting');
        const _wv = (window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || '';
        this.worker = new Worker('./worker.js' + (_wv ? ('?v=' + encodeURIComponent(_wv)) : ''));
        const worker = this.worker;
        const installationId = this.spec.installationId;
        this.worker.onmessage = (ev) => {
          if (signal.aborted) return;
          const msg = ev.data || {};
          if (msg.type === 'runtimeExit') {
            this.failWorker(msg.error);
            return;
          }
          if (msg.type === 'loadFiles') {
            const port = ev.ports[0];
            window.__wasmanyFS.loadAppFiles(this, msg.info).then(entries => {
              const buffers = new Set(entries.filter(e => e.bytes).map(e => e.bytes.buffer));
              port.postMessage({ entries }, [...buffers]);
            }).catch(err => port.postMessage({ error: String(err) })).finally(() => port.close());
            return;
          }
          if (msg.type === 'preferences' && installationId) {
            window.__wasmanyFS.savePreferences(installationId, msg.edits)
              .catch(err => this.appendLog('[preferences] ' + err.message));
            return;
          }
          if (msg.type === 'bootStatus') {
          if (this.elBootText && msg.text) this.elBootText.textContent = msg.text;
          return;
        }
        if (msg.type === 'log') {
            this.appendLog(msg.line);
          } else if (msg.type === 'ui') {
            // An edit also returns its snapshot. Avoid applying an older echo
            // over newer keystrokes. Modal callbacks must remain responsive.
            if (!this.nativeEdit || /"(dialog|alert)":\{/.test(msg.snapshot)) {
              this.applySnapshotJSON(msg.snapshot);
            }
          } else if (msg.type === 'openUrl') {
            this.requestOpenURL(msg.url, msg.source || 'native');
          } else if (msg.type === 'clipboardWrite') {
            writeHostClipboardText(msg.text || '').catch(() => {});
          } else if (msg.type === 'evalJs') {
            this.handleEvalJS(msg.script, msg.viewId, msg.revision, msg.request);
          } else if (msg.type === 'gpuActivated') {
            this._activateGPU(msg.kind || 'webgl2');
          } else if (msg.type === 'gpuStats') {
            this._updateGPUHud(msg.stats);
          } else if (msg.type === 'needVSync') {
            if (typeof msg.delayMs === 'number') {
              this.javaFrameDue = msg.delayMs < 0 ? null : performance.now() + msg.delayMs;
              this._armJavaFrame();
            } else {
              this._startVSyncLoop();
            }
          } else if (msg.type === 'gpuGLBatch') {
            if (!this.fallbackGL && typeof WasmAnyWebGL2 === 'function') {
              try {
                this.fallbackGL = new WasmAnyWebGL2(this.elCanvasGL, {
                  offscreen: false,
                  onActivated: (k) => this._activateGPU(k),
                  onFrame: (st) => this._updateGPUHud(st),
                });
              } catch (_) {}
            }
            if (this.fallbackGL && msg.buf) {
              const u8 = new Uint8Array(msg.buf);
              this.fallbackGL.executeBatch(u8, 0, u8.byteLength, 0, null, '');
            }
          } else if (msg.type === 'gpu2DBatch') {
            if (!this.fallback2D && typeof WasmAnyCanvas2D === 'function') {
              try {
                this.fallback2D = new WasmAnyCanvas2D(this.elCanvas2D, {
                  offscreen: false,
                  onActivated: (k) => this._activateGPU(k),
                  onFrame: (st) => this._updateGPUHud(st),
                });
              } catch (_) {}
            }
            if (this.fallback2D && msg.buf) {
              const u8 = new Uint8Array(msg.buf);
              this.fallback2D.executeBatch(u8, 0, u8.byteLength);
            }
          } else if (msg.type === 'audioPCM') {
            if (this.btnMute) this.btnMute.style.display = 'inline-flex';
            if (this.audio && msg.buf) {
              this.audio.enqueuePCM16(msg.sampleRate, msg.channels, msg.buf);
            }
          } else if (msg.type === 'vfsChanges') {
            window.__wasmanyFS?.handleAppVFSChanges(this, msg.changes)
              .catch(err => this.appendLog('[files] ' + err.message));
          } else if (msg.type === 'vfsChange') {
            if (window.__wasmanyFS) {
              window.__wasmanyFS.handleAppVFSChange(
                this,
                msg.op,
                msg.path,
                msg.buf ? new Uint8Array(msg.buf) : null
              ).catch(err => this.appendLog('[files] ' + err.message));
            }
          } else if (msg.type === 'resp') {
            const p = this.pending.get(msg.reqId);
            if (p) {
              if (msg.ok) p.resolve(msg.data);
              else p.reject(new Error(msg.error || 'Worker error'));
            }
          }
        };
        this.worker.onerror = event => {
          if (signal.aborted) return;
          const message = event.message || 'Worker script failed to load';
          if (!this.bootCompleted) this.failWorker(message);
          else this.appendLog('[worker-error] ' + message);
        };

        const { offGL, off2D } = this._createGPUSurfaces();
        const rewrites = (catalog.rewrites || []).map((r) => ({
          from: r.from,
          to: r.to.startsWith('/') ? location.origin + r.to : r.to,
        }));
        const processArgs = (this.spec.processArgs || []).map((a) =>
          a.replace(/=\//, '=' + location.origin + '/')
        );

        const copy = new Uint8Array(pkgBytes);
        const transfers = [copy.buffer];
        const splitTransfers = [];
        if (Array.isArray(this.spec.splits) && this.spec.splits.length > 0) {
          for (const sp of this.spec.splits) {
            if (!sp || !sp.bytes) continue;
            const sc = new Uint8Array(sp.bytes);
            splitTransfers.push({ name: sp.name || 'split.apk', buf: sc.buffer });
            transfers.push(sc.buffer);
          }
        }
        if (offGL) transfers.push(offGL);
        if (off2D) transfers.push(off2D);
        const buildCommit = (window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || '';
        const savedPreferences = installationId ? await window.__wasmanyFS.readPreferences(installationId) : '';
        this.webStorageByOrigin = normalizeWebStorageOrigins(
          installationId && window.__wasmanyFS?.readWebStorage
            ? await window.__wasmanyFS.readWebStorage(installationId)
            : null
        );
        this.recomputeWebStorageStats();
        if (this.worker !== worker) return;
        const snapJSON = await this.callWorker(
          'boot',
          {
            runtimeBase: new URL('./runtime/', location.href).href,
            buildCommit,
            localRuntimeBase: backendState.runtimeBaseMatch || '',
            platform: this.spec.platform || '',
            bytes: copy.buffer,
            splits: splitTransfers,
            offscreenGL: offGL,
            offscreen2D: off2D,
            surfaceWidth: this.surfaceWidth,
            surfaceHeight: this.surfaceHeight,
            logicalWidth: Math.round(this.logicalWidth || 390),
            logicalHeight: Math.round(this.logicalHeight || 844),
            screenScale: Math.max(2, Math.min(window.devicePixelRatio || 2, 3)),
            options: {
              proxyPrefix: activeBackendOrigin() ? (activeBackendOrigin() + '/api/fetch?url=') : '',
              origin: activeBackendOrigin(),
              authToken,
              processArgs,
              rewrites,
              savedPreferences,
              activityState,
              loadFiles: !!window.__wasmanyFS?.loadAppFiles,
              persistPreferences: !!installationId,
              prefsJSON: this.spec.prefs ? JSON.stringify(this.spec.prefs) : '',
            },
          },
          transfers
        );

        if (signal.aborted) return;
        // Boot posts its final snapshot via onUIUpdate before resolving the RPC.
        // Reuse that DOM when both deliveries are identical.
        this.applySnapshotJSON(snapJSON);
        this.platform = this.snapshot.platform;
        const rawAppName = (this.snapshot.appName || '').trim();
        const looksGeneric = !rawAppName || rawAppName.includes('.') || /Activity$/i.test(rawAppName);
        const reportedName = looksGeneric ? '' : rawAppName;
        if (!this.spec.userRenamed && !this.spec.isClone && reportedName) {
          this.displayName = reportedName;
        }
        this.elTitle.textContent = this.displayName;
        this.elTitle.title = this.snapshot.bundleId || this.spec.bundleId || this.spec.name || '';
        this.bootCompleted = true;
        this.syncVisibility();
        this._armJavaFrame();
        if (this.platform === 'harmony' && this.vsyncPending) this._requestHarmonyVSync();
        this.refreshLabels();
        if (window.__wasmanyWM) {
          window.__wasmanyWM.updateWindowTitle('app-' + this.id, this.displayName, this.platform);
        }
        if (window.__wasmanyFS) {
          if (this.spec.appDir) {
            window.__wasmanyFS.updateInstalledAppMeta(this.spec.appDir, {
              bundleId: this.snapshot.bundleId || '',
              displayName: reportedName,
            }).then((updated) => {
              if (!signal.aborted && updated && updated.appDir) {
                this.spec.appDir = updated.appDir;
                if (!this.spec.userRenamed && !this.spec.isClone) {
                  this.displayName = updated.name;
                  this.elTitle.textContent = this.displayName;
                  if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('app-' + this.id, this.displayName, this.platform);
                }
              }
            }).catch(() => {});
          }
          window.__wasmanyFS.syncAppOnBoot(this).catch(() => {});
        }
        this.elBootCover.style.display = 'none';
        this.updateAnomalyUI(false);
        this.blankCheckTimer = setTimeout(() => {
          if (this.bootCompleted && !this.backgrounded && !this.hasVisibleUI()) {
            this.updateAnomalyUI(true);
          }
        }, 1200);

        this._startTimerLoop();
      } catch (err) {
        if (signal.aborted) return;
        this.bootError = String((err && err.message) || err);
        this.elBootCover.style.display = 'none';
        this.elBootText.textContent = 'Error: ' + this.bootError;
        this.appendLog('[boot-error] ' + this.bootError);
        this.updateAnomalyUI(true);
      }
    }

    failWorker(message) {
      this.bootCompleted = false;
      this.bootError = message;
      this.teardownWorker(new Error(message));
      this.elBootCover.style.display = 'none';
      this.elDialog.style.display = 'none';
      this.elOverlay.style.display = 'none';
      this.elScreen.replaceChildren();
      this.appendLog('[worker-error] ' + message);
      this.updateAnomalyUI(true);
    }

    teardownWorker(reason = new Error('Worker terminated')) {
      this.flushWebStorageSave();
      this.cancelPointers();
      this.androidKeys.clear();
      clearTimeout(this.javaFrameTimer);
      cancelAnimationFrame(this.javaFrameRAF);
      this.javaFrameDue = null;
      this.javaFrameBusy = false;
      this.releaseWebAssets(true);
      this.bootController?.abort();
      this.bootController = null;
      this.backgrounded = false;
      this.resumeVSync = false;
      this.visibilityUpdate = Promise.resolve();
      if (this.scrollFrame) {
        cancelAnimationFrame(this.scrollFrame);
        this.scrollFrame = 0;
      }
      this.androidMotion = null;
      this.renderDialog(null);
      this.nativeEdit = null;
      this.arkBack = null;
      this.arkListPatch = null;
      this.btnBack.style.display = 'none';
      this._stopVSyncLoop();
      if (this._resizeTimer) { clearTimeout(this._resizeTimer); this._resizeTimer = null; }
      if (this.blankCheckTimer) { clearTimeout(this.blankCheckTimer); this.blankCheckTimer = null; }
      if (this.timerHandle) { clearInterval(this.timerHandle); this.timerHandle = null; }
      if (this.worker) { this.worker.terminate(); this.worker = null; }
      for (const p of this.pending.values()) p.reject(reason);
      this.pending.clear();
      for (const u of this.videoBlobCache.values()) URL.revokeObjectURL(u);
      this.videoBlobCache.clear();
      this.clearFullWebView();
      this.fullWebKey = '';
      this.pendingEvalScripts = [];
      this.pendingDocumentScripts = [];
      this.inFlightWebIpc = 0;
      this.gpuActiveKind = '';
      this.fallbackGL = null;
      this.fallback2D = null;
      if (this.elGpuStage) this.elGpuStage.classList.remove('active');
    }

    findIOSInlineWeb(node) {
      if (!node || node.hidden) return null;
      if (node.webHtml || node.webUrl) return node;
      for (const ch of node.children || []) {
        const h = this.findIOSInlineWeb(ch);
        if (h) return h;
      }
      return null;
    }

    findAndroidInlineWeb(node) {
      if (!node || node.visibility === 8) return null;
      if (node.webHtml || node.webUrl) return node;
      for (const ch of node.children || []) {
        const h = this.findAndroidInlineWeb(ch);
        if (h) return h;
      }
      return null;
    }

    applySnapshotJSON(sj, force = false, editor = null) {
      if (!sj || sj === '{}') return;
      // Resuming delivers a fresh snapshot. A dialog can block the very
      // callback we are waiting on and must remain available to the user.
      if (this.backgrounded && !/"(dialog|alert)":\{/.test(sj)) return;
      // Scrollers request another frame only while computeScroll is pending.
      // Even identical snapshots must advance a delayed first frame.
      if (!force && !editor && sj === this.lastSnapshotJSON) {
        this.scheduleAndroidScroll();
        return;
      }
      try {
        const next = JSON.parse(sj);
        if (editor?.isConnected && this.isEditorEcho(next, editor)) {
          this.lastSnapshotJSON = sj;
          this.snapshot = next;
          this.scheduleAndroidScroll();
          return;
        }
        // A timer can publish the new scroll position before the RPC resolves.
        // Route either delivery through the same in-flight scroll update.
        if (!force && this.iosScrollUpdates?.size) {
          for (const apply of this.iosScrollUpdates) {
            if (apply(next)) {
              this.lastSnapshotJSON = sj;
              this.snapshot = next;
              return;
            }
          }
        }
        this.lastSnapshotJSON = sj;
        this.snapshot = next;
        this.renderSnapshot(this.snapshot);
        this.scheduleAndroidScroll();
      } catch (_) {}
    }

    scheduleAndroidScroll() {
      if (this.backgrounded || !this.snapshot?.android?.scrollPending || this.scrollFrame || !this.worker) return;
      const worker = this.worker;
      this.scrollFrame = requestAnimationFrame(async () => {
        if (this.backgrounded || this.worker !== worker || !this.snapshot?.android?.scrollPending) {
          this.scrollFrame = 0;
          return;
        }
        try {
          const sj = await this.callWorker('tickTimers');
          this.scrollFrame = 0;
          if (this.worker === worker) this.applySnapshotJSON(sj);
        } catch {
          this.scrollFrame = 0;
        }
      });
    }

    renderSnapshot(us) {
      if (!us) return;
      if (us.platform === 'ios' && us.ios) this.renderIOSNative(us.ios);
      else if (us.platform === 'android' && us.android) this.renderAndroidNative(us.android);
      this.releaseWebAssets(false);
      if (this.bootCompleted) this.updateAnomalyUI(false);
    }

    // An accepted keystroke normally changes nothing outside its field.
    // Keep the browser's selection, undo stack and pending click intact.
    isEditorEcho(next, editor) {
      const ios = next.platform === 'ios';
      const id = Number(editor.dataset.viewId);
      let matches = false;
      const outside = snapshot => JSON.stringify(snapshot, (_, node) => {
        if (!node || (ios ? node.ptr : node.id) !== id) return node;
        const { text, focused, ...rest } = node;
        matches = (text || '') === editor.value &&
          (!ios || !!focused === (document.activeElement === editor));
        return rest;
      });
      return outside(this.snapshot) === outside(next) && matches;
    }

    // Keep the DOM editor and its selection alive across guest status updates.
    // The row token distinguishes two bindings of the same Android view.
    bindNativeEditor(input, node, ios) {
      const worker = this.worker;
      const id = ios ? node.ptr : node.id;
      input.dataset.viewId = String(id);
      const send = phase => {
        if (this.worker !== worker || this.mountingNative || !input.isConnected) return;
        const rowToken = Number(input.closest('[data-row-token]')?.dataset.rowToken || 0);
        const edit = this.callWorker('setViewText', { id, text: input.value, phase, rowToken });
        this.nativeEdit = edit;
        edit.then(sj => {
          if (this.nativeEdit !== edit) return;
          this.nativeEdit = null;
          this.applySnapshotJSON(sj, false, input);
        }).catch(error => {
          if (this.nativeEdit === edit) this.nativeEdit = null;
          if (this.worker === worker) this.appendLog('[setViewText] ' + error);
        });
      };
      let last = input.value;
      const commit = () => {
        if (last === input.value) return;
        last = input.value;
        send('change');
      };
      input.oncompositionstart = () => { input.composing = true; };
      input.oncompositionend = () => { input.composing = false; commit(); };
      input.oninput = event => { if (!input.composing && !event.isComposing) commit(); };
      input.onchange = commit;
      if (ios) {
        input.onfocus = () => send('focus');
        input.onblur = () => { commit(); send('blur'); };
        input.onkeydown = event => {
          if (event.key === 'Enter' && !event.isComposing && !input.composing) {
            event.preventDefault();
            commit();
            send('return');
          }
        };
      }
    }

    mountNativeScreen(root, ios) {
      const active = document.activeElement;
      const refocus = !ios && this.elScreen.contains(active) && active !== this.elScreen;
      const editing = this.elScreen.contains(active) && active.matches('input[data-view-id]');
      const focused = ios ? root.querySelector('input[data-focused]') : null;
      let input = focused;
      if (editing && !ios) {
        input = root.querySelector('input[data-view-id="' + active.dataset.viewId + '"]');
        const token = el => el.closest('[data-row-token]')?.dataset.rowToken;
        if (input && token(input) !== token(active)) input = null;
      }
      if (input?.closest('[inert]')) input = null;
      const keep = editing && input && input.dataset.viewId === active.dataset.viewId;
      const selection = keep && active.value === input.value
        ? [active.selectionStart, active.selectionEnd, active.selectionDirection] : null;
      this.mountingNative = true;
      try {
        this.elScreen.replaceChildren(root);
        if (input) {
          input.focus({ preventScroll: true });
          if (selection) input.setSelectionRange(...selection);
        } else if (refocus) {
          this.elScreen.focus({ preventScroll: true });
        }
      } finally {
        this.mountingNative = false;
      }
    }

    // ==================== Native iOS UIKit Renderer ====================
    iosBarButton(item) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'ios-btn';
      button.textContent = item.title;
      button.disabled = item.enabled === false;
      button.dataset.barItem = String(item.ptr);
      // A blur can redraw the entire controller before click fires. Commit
      // editing at activation, then check the item still exists in the new bar.
      button.onpointerdown = event => {
        if (event.button === 0 && this.elScreen.contains(document.activeElement) &&
            document.activeElement.matches('.ios-input')) event.preventDefault();
      };
      button.onclick = async event => {
        const worker = this.worker;
        if (!worker || this.backgrounded || !button.isConnected || button.disabled) return;
        const keyboard = event.detail === 0;
        const active = document.activeElement;
        if (this.elScreen.contains(active) && active.matches('.ios-input')) active.blur();
        button.disabled = true;
        try {
          if (this.nativeEdit) await this.nativeEdit;
          if (worker !== this.worker || this.backgrounded) return;
          const current = this.elScreen.querySelector('[data-bar-item="' + item.ptr + '"]');
          if (!current || (current !== button && current.disabled)) return;
          const sj = await this.callWorker('tapView', { id: item.ptr });
          if (worker !== this.worker) return;
          this.applySnapshotJSON(sj);
        } catch (error) {
          if (worker === this.worker) this.appendLog('[navigation] ' + error);
        } finally {
          button.disabled = false;
          if (keyboard && worker === this.worker && !this.backgrounded && document.activeElement === document.body) {
            this.elScreen.querySelector('[data-bar-item="' + item.ptr + '"]')?.focus({ preventScroll: true });
          }
        }
      };
      return button;
    }

    iosTabBar(tabs) {
      if (!tabs?.items?.length) return null;
      const bar = document.createElement('div');
      bar.className = 'ios-tab-bar';
      bar.setAttribute('role', 'tablist');
      tabs.items.forEach((item, index) => {
        const button = this.iosBarButton(item);
        const selected = index === tabs.selectedIndex;
        button.setAttribute('role', 'tab');
        button.setAttribute('aria-selected', String(selected));
        button.tabIndex = selected ? 0 : -1;
        const label = document.createElement('span');
        label.className = 'ios-tab-label';
        label.textContent = item.title || String(index + 1);
        button.replaceChildren(label);
        if (item.badge != null && item.badge !== '') {
          const badge = document.createElement('span');
          badge.className = 'ios-tab-badge';
          badge.textContent = item.badge;
          button.setAttribute('aria-label', label.textContent);
          button.setAttribute('aria-description', String(item.badge));
          button.appendChild(badge);
        }
        bar.appendChild(button);
      });
      if (!bar.querySelector('button:enabled[tabindex="0"]')) {
        const first = bar.querySelector('button:enabled');
        if (first) first.tabIndex = 0;
      }
      bar.onkeydown = event => {
        if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
        const buttons = Array.from(bar.querySelectorAll('button:enabled'));
        const i = buttons.indexOf(event.target);
        if (i < 0) return;
        event.preventDefault();
        const n = buttons.length;
        const index = event.key === 'Home' ? 0 : event.key === 'End' ? n - 1 :
          (i + (event.key === 'ArrowRight' ? 1 : -1) + n) % n;
        buttons.forEach((button, j) => { button.tabIndex = j === index ? 0 : -1; });
        buttons[index].focus();
      };
      return bar;
    }

    renderIOSNative(snap) {
      const tabBar = this.iosTabBar(snap.tabBar);
      this.btnBack.style.display = snap.canGoBack && !snap.alert && !snap.overlay ? '' : 'none';
      if (snap.webView && (snap.webView.html || snap.webView.url)) {
        this.renderFullWebView(snap.webView);
        this.elScreen.querySelector('.ios-tab-bar')?.remove();
        if (tabBar) this.elScreen.appendChild(tabBar);
        this.renderDialog(snap.alert);
        this.renderOverlay(snap.overlay);
        return;
      }
      this.clearFullWebView();
      const inlineWeb = this.findIOSInlineWeb(snap.root);
      const webKey = inlineWeb ? `ios:${inlineWeb.ptr}:${inlineWeb.webRevision || 1}:${(inlineWeb.webHtml || '').length}:${inlineWeb.webUrl || ''}` : '';
      let preservedFrame = null;
      if (webKey && webKey === this.lastRenderedWebKey && this.inlineWebHTML === inlineWeb.webHtml) {
        preservedFrame = this.elScreen.querySelector('iframe.webview-frame');
      }

      const rootW = (snap.root && snap.root.w > 0) ? snap.root.w : 390;
      const rootH = (snap.root && snap.root.h > 0) ? snap.root.h : 844;
      let hasTransform = false;
      let maxContentRight = 0;
      let minContentLeft = Infinity;
      let maxContentBottom = 0;
      const measureContent = (node, absX, absY, depth) => {
        if (!node || node.hidden) return;
        if (node.transform) hasTransform = true;
        const nx = absX + (node.x || 0);
        const ny = absY + (node.y || 0);
        const nw = node.w || 0;
        const nh = node.h || 0;
        const cls = node.class || 'UIView';
        const isContainer = cls === 'UIWindow' || cls === 'UIView' || node.scroll;
        if (depth >= 1 && nw > 0 && nh > 0 && (!isContainer || nw < rootW - 2)) {
          if (nx + nw > maxContentRight) maxContentRight = nx + nw;
          if (nx < minContentLeft) minContentLeft = nx;
          if (ny + nh > maxContentBottom) maxContentBottom = ny + nh;
        }
        if (node.tableHeight != null || node.scroll) return;
        for (const ch of node.children || []) measureContent(ch, nx, ny, depth + 1);
      };
      if (snap.root) measureContent(snap.root, 0, 0, 0);

      let designW = rootW;
      if (!tabBar && !hasTransform && maxContentRight > 120) {
        const symPad = (minContentLeft >= 0 && minContentLeft < 48) ? minContentLeft : 0;
        const inferredW = Math.round(maxContentRight + symPad);
        // If static-frame iOS app did not widen subviews after root view grew, scale from actual content width
        if (inferredW < rootW * 0.88 && inferredW >= 240) {
          designW = inferredW;
        }
      }
      const designH = tabBar ? Math.max(1, rootH - 49) : Math.max(rootH, Math.ceil(maxContentBottom + 20));

      const wrap = document.createElement('div');
      wrap.className = 'ios-stage-wrap';
      const stage = document.createElement('div');
      stage.className = 'ios-stage';
      stage.dataset.designW = String(designW);
      stage.dataset.designH = String(designH);
      stage.style.width = designW + 'px';
      stage.style.height = designH + 'px';
      if (!snap.navigationBarHidden && (snap.title || snap.navigationButtons)) {
        const nav = document.createElement('nav');
        nav.className = 'ios-navigation';
        const buttons = side => {
          const group = document.createElement('div');
          group.className = 'ios-navigation-' + side;
          for (const item of snap.navigationButtons?.[side] || []) {
            group.appendChild(this.iosBarButton(item));
          }
          return group;
        };
        const title = document.createElement('div');
        title.className = 'ios-navigation-title';
        title.textContent = snap.title || '';
        nav.append(buttons('left'), title, buttons('right'));
        stage.appendChild(nav);
      }

      let modal;
      const restoreScroll = [];
      const walk = (node, parentEl, ox, oy) => {
        if (!node || node.hidden) return;
        const x = (node.x || 0) - ox;
        const y = (node.y || 0) - oy;
        const w = node.w || 0;
        const h = node.h || 0;
        const cls = node.class || 'UIView';

        let el;
        if (node.textField || cls === 'UITextField') {
          el = document.createElement('input');
          el.className = 'ios-node ios-input';
          el.type = node.secureTextEntry ? 'password' : 'text';
          el.placeholder = node.placeholder || '';
          el.disabled = node.enabled === false;
          el.value = node.text || '';
          if (node.focused) el.dataset.focused = 'true';
          this.bindNativeEditor(el, node, true);
        } else if (cls === 'UIButton') {
          el = document.createElement('button');
          el.className = 'ios-node ios-btn';
          el.textContent = node.title || node.text || '';
          el.disabled = node.enabled === false;
          el.onclick = async () => {
            await this.dispatchViewAction('tapView', { id: node.ptr });
          };
        } else if (cls === 'UISegmentedControl') {
          el = document.createElement('div');
          el.className = 'ios-node ios-seg';
          (node.segments || []).forEach((label, idx) => {
            const b = document.createElement('button');
            b.textContent = label;
            if (idx === node.selectedSegment) b.className = 'active';
            b.onclick = async () => {
              await this.dispatchViewAction('selectSegment', { id: node.ptr, index: idx });
            };
            el.appendChild(b);
          });
        } else {
          el = document.createElement('div');
          el.className = 'ios-node';
          if (node.text && cls !== 'UIView' && cls !== 'UIScrollView') {
            el.textContent = node.text;
            el.style.whiteSpace = cls === 'UITextView' ? 'pre-wrap' : 'pre-line';
            el.style.overflowY = cls === 'UITextView' ? 'auto' : 'hidden';
            el.style.wordBreak = 'break-word';
            if (cls === 'UILabel') {
              el.style.lineHeight = '1.25';
              el.style.alignContent = 'safe center';
              if (node.numLines === 1) {
                el.style.whiteSpace = 'nowrap';
                el.style.textOverflow = 'ellipsis';
                el.style.overflow = 'hidden';
              } else if (node.numLines > 1) {
                el.style.display = '-webkit-box';
                el.style.webkitBoxOrient = 'vertical';
                el.style.webkitLineClamp = String(node.numLines);
              }
            }
          }
        }

        if (snap.modalPtr && node.ptr === snap.modalPtr) modal = el;
        el.style.left = x + 'px';
        el.style.top = y + 'px';
        if (w > 0) el.style.width = w + 'px';
        if (h > 0) el.style.height = h + 'px';
        if (node.transform?.length === 6 && node.transform.every(Number.isFinite)) {
          el.style.transform = 'matrix(' + node.transform.join(',') + ')';
          el.style.transformOrigin = '50% 50%';
        }
        if (node.touchEvents) {
          el.style.touchAction = 'none';
          el.addEventListener('pointerdown', ev => {
            if (ev.button !== 0 || !this.worker || ev.target.closest('input,button,textarea,a')) return;
            ev.stopPropagation();
            const worker = this.worker, screen = this.elScreen;
            // The guest can replace the whole stage in touchesBegan. Capture on
            // the stable screen and keep coordinates in the original window.
            const rect = stage.getBoundingClientRect();
            if (!rect.width || !rect.height) return;
            const sx = stage.offsetWidth / rect.width, sy = stage.offsetHeight / rect.height;
            const listeners = new AbortController();
            let last = ev;
            const cancel = () => send(3, last);
            const send = (action, e) => {
              if (e.pointerId !== ev.pointerId) return;
              last = e;
              if (action === 1 || action === 3) {
                listeners.abort();
                this.pointerCancels.delete(cancel);
                if (screen.hasPointerCapture(e.pointerId)) screen.releasePointerCapture(e.pointerId);
              }
              if (this.worker !== worker) return;
              worker.postMessage({ cmd: 'touch', action, pointerId: e.pointerId,
                x: (e.clientX - rect.left) * sx, y: (e.clientY - rect.top) * sy });
            };
            screen.setPointerCapture(ev.pointerId);
            this.pointerCancels.add(cancel);
            for (const [event, action] of [['pointermove', 2], ['pointerup', 1], ['pointercancel', 3], ['lostpointercapture', 3]]) {
              screen.addEventListener(event, e => send(action, e), { signal: listeners.signal });
            }
            send(0, ev);
          });
        }
        if (node.bgColor) el.style.background = node.bgColor;
        if (node.textColor) el.style.color = node.textColor;
        if (node.fontSize) el.style.fontSize = node.fontSize + 'px';
        if (node.fontWeight >= 100) el.style.fontWeight = String(node.fontWeight);
        else if (node.fontWeight >= 0.2) el.style.fontWeight = '700';
        if (node.borderWidth && node.borderColor) el.style.border = `${node.borderWidth}px solid ${node.borderColor}`;
        if (node.textAlign === 1) el.style.textAlign = 'center';
        else if (node.textAlign === 2) el.style.textAlign = 'right';
        if (node.alpha !== undefined && node.alpha < 1) el.style.opacity = String(node.alpha);
        if (node.cornerRadius) el.style.borderRadius = node.cornerRadius + 'px';
        if (cls === 'UITextView') { el.style.padding = '8px'; el.style.fontFamily = 'var(--mono)'; }

        if (node.webHtml || node.webUrl) {
          el.style.overflow = 'hidden';
          if (w > 0 && h < 120) el.style.height = Math.max(h, 240) + 'px';
          if (preservedFrame && inlineWeb && node.ptr === inlineWeb.ptr) {
            el.appendChild(preservedFrame);
          } else {
            const ifr = document.createElement('iframe');
            ifr.className = 'webview-frame';
            ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
            if (node.webHtml || localWebURL(node.webUrl)) this.setInlineWebHTML(ifr, node.webHtml, node.webUrl, { id: node.ptr, webRevision: node.webRevision || 1 });
            else if (node.webUrl && !/^file:/i.test(node.webUrl)) ifr.src = proxyURL(node.webUrl);
            el.appendChild(ifr);
          }
        }

        if (node.tableRow) {
          el.style.cursor = 'pointer';
          if (!parentEl.classList.contains('ios-collection')) el.style.borderBottom = '1px solid rgba(128,128,128,.25)';
          el.onclick = async event => {
            if (event.target.closest('button, input, textarea, a')) return;
            event.stopPropagation();
            await this.dispatchViewAction('tapView', { id: node.ptr, path: node.tableRow });
          };
        }
        if (node.tableHeight != null) {
          el.classList.add('ios-table');
          if (node.collection) el.classList.add('ios-collection');
          const horizontal = node.tableHorizontal;
          const scroll = horizontal ? 'scrollLeft' : 'scrollTop';
          el.style.overflowY = horizontal ? 'hidden' : 'auto';
          el.style.overflowX = horizontal ? 'auto' : 'hidden';
          el.style.overflowAnchor = 'none';
          const spacer = document.createElement('div');
          spacer.style.height = horizontal ? '1px' : node.tableHeight + 'px';
          if (horizontal) spacer.style.width = node.tableHeight + 'px';
          el.appendChild(spacer);
          // Preserve the scroll container while replacing its visible rows.
          // Coalesce events during a Worker round trip to the latest position.
          let sent = node.tableOffset || 0;
          let pending = false;
          const outsideTable = snapshot => JSON.stringify(snapshot, (key, value) => {
            if (value?.ptr !== node.ptr) return value;
            // A frame or style change still needs a full render.
            const { children, tableHeight, tableOffset, ...container } = value;
            return container;
          });
          const applyTable = next => {
            if (!el.isConnected) return false;
            const find = n => {
              if (!n || n.ptr === node.ptr) return n;
              for (const ch of n.children || []) {
                const hit = find(ch);
                if (hit) return hit;
              }
            };
            const table = find(next.ios?.root);
            if (!table || table.tableHorizontal !== horizontal || table.tableHeight == null ||
                outsideTable(this.snapshot) !== outsideTable(next)) {
              return false;
            }
            // Measurements can change both content length and the anchor.
            // Keep any extra user movement while the Worker was busy.
            const movement = el[scroll] - sent;
            sent = table.tableOffset || 0;
            spacer.style[horizontal ? 'width' : 'height'] = table.tableHeight + 'px';
            el.replaceChildren(spacer);
            el[scroll] = sent + movement;
            if (!movement) sent = el[scroll];
            for (const ch of table.children || []) walk(ch, el, 0, 0);
            return true;
          };
          const update = async () => {
            if (pending || !el.isConnected || Math.abs(el[scroll] - sent) < 0.5) return;
            pending = true;
            sent = el[scroll];
            this.iosScrollUpdates ??= new Set();
            this.iosScrollUpdates.add(applyTable);
            try {
              const sj = await this.callWorker('scrollTable', { id: node.ptr, y: sent });
              if (el.isConnected) this.applySnapshotJSON(sj);
            } catch (error) {
              this.appendLog('[scrollTable] ' + error);
            } finally {
              this.iosScrollUpdates.delete(applyTable);
              pending = false;
              if (el.isConnected && Math.abs(el[scroll] - sent) >= 0.5) requestAnimationFrame(update);
            }
          };
          el.onscroll = () => {
            if (!pending) requestAnimationFrame(update);
          };
          if (sent) {
            if (el.isConnected) el[scroll] = sent;
            else restoreScroll.push(() => { el[scroll] = sent; });
          }
        }
        parentEl.appendChild(el);
        if (node.scroll) {
          const { min, max, offset, disabled } = node.scroll;
          el.classList.add('ios-scroll');
          el.style.overflow = disabled ? 'hidden' : 'auto';
          el.style.scrollbarWidth = 'none';
          el.style.overflowAnchor = 'none';
          // UIKit can programmatically scroll beyond either content edge.
          const origin = offset.map((value, axis) => Math.min(min[axis], value));
          const end = offset.map((value, axis) => Math.max(max[axis], value));
          const content = document.createElement('div');
          content.style.position = 'relative';
          content.style.overflow = 'clip';
          content.style.width = end[0] - origin[0] + w + 'px';
          content.style.height = end[1] - origin[1] + h + 'px';
          el.appendChild(content);
          for (const ch of node.children || []) walk(ch, content, ...origin);
          let x, y, pending = false;
          restoreScroll.push(() => {
            el.scrollLeft = offset[0] - origin[0];
            el.scrollTop = offset[1] - origin[1];
            x = el.scrollLeft;
            y = el.scrollTop;
          });
          if (!disabled) {
            const withoutOffset = snapshot => JSON.stringify(snapshot, (key, value) => {
              if (value?.ptr !== node.ptr || !value.scroll) return value;
              const { offset, ...rest } = value.scroll;
              return { ...value, scroll: rest };
            });
            const applyScroll = next => {
              if (!el.isConnected || withoutOffset(this.snapshot) !== withoutOffset(next)) return false;
              const find = view => {
                if (!view || view.ptr === node.ptr) return view;
                for (const child of view.children || []) {
                  const found = find(child);
                  if (found) return found;
                }
              };
              const moved = find(next.ios?.root)?.scroll?.offset;
              return moved?.[0] === x + origin[0] && moved[1] === y + origin[1] &&
                moved.every((value, axis) => Math.min(min[axis], value) === origin[axis] &&
                  Math.max(max[axis], value) === end[axis]);
            };
            const update = async () => {
              if (pending || !el.isConnected || (el.scrollLeft === x && el.scrollTop === y)) return;
              pending = true;
              x = el.scrollLeft;
              y = el.scrollTop;
              this.iosScrollUpdates ??= new Set();
              this.iosScrollUpdates.add(applyScroll);
              try {
                await this.dispatchViewAction('scrollIOSView', { id: node.ptr, x: x + origin[0], y: y + origin[1] });
              } catch (error) {
                if (el.isConnected) this.appendLog('[scrollIOSView] ' + error);
              } finally {
                this.iosScrollUpdates.delete(applyScroll);
                pending = false;
                if (el.isConnected && (el.scrollLeft !== x || el.scrollTop !== y)) requestAnimationFrame(update);
              }
            };
            el.onscroll = () => requestAnimationFrame(update);
          }
          return;
        }
        for (const ch of node.children || []) walk(ch, el, 0, 0);
      };

      if (snap.root) walk(snap.root, stage, 0, 0);
      // Keep the underlying controller mounted but exclude its controls from
      // keyboard focus and hit testing while presenting a native modal.
      if (modal) {
        modal.setAttribute('role', 'dialog');
        modal.setAttribute('aria-modal', 'true');
        for (let view = modal; view.parentElement && view.parentElement !== stage; view = view.parentElement) {
          for (const sibling of view.parentElement.children) {
            if (sibling !== view) sibling.inert = true;
          }
        }
      }
      wrap.appendChild(stage);
      if (tabBar) {
        const layout = document.createElement('div');
        layout.className = 'ios-tab-layout';
        const content = document.createElement('div');
        content.className = 'ios-tab-content';
        content.setAttribute('role', 'tabpanel');
        content.appendChild(wrap);
        layout.append(content, tabBar);
        this.mountNativeScreen(layout, true);
      } else {
        this.mountNativeScreen(wrap, true);
      }
      for (const restore of restoreScroll) restore();
      this.lastRenderedWebKey = webKey;
      this.inlineWebHTML = inlineWeb?.webHtml;
      this.fitIOSStageToScreen();

      this.renderDialog(snap.alert);
      this.renderOverlay(snap.overlay);
    }

    // ==================== Full-Bleed Interactive WebView App Shell (Tauri / Hybrid Android) ====================
    needsAndroidLayout(node, active) {
      if (!node || node.visibility === 8 || node.visibility === 4) return false;
      // The most recently navigated WebView can have visible siblings.
      // Promoting it to full screen would remove those documents.
      if (node.webHtml || node.webUrl) return !!active.viewId && node.id !== active.viewId;
      if (!active.jsInterfaces?.length && (node.tag === 'Button' || node.tag === 'EditText' ||
          (node.tag === 'TextView' && (node.clickable || node.text?.trim())))) {
        return true;
      }
      for (const ch of node.children || []) {
        if (this.needsAndroidLayout(ch, active)) return true;
      }
      return false;
    }

    webDocumentReady(frame) {
      if (!frame.isConnected || !frame.documentKey) return;
      frame.documentReady = true;
      const waiting = this.pendingDocumentScripts;
      this.pendingDocumentScripts = waiting.filter(item => item.key !== frame.documentKey);
      for (const item of waiting) {
        if (item.key === frame.documentKey && frame.isConnected) this.evalInWebView(frame, item.script, item.reply);
      }
    }

    handleEvalJS(script, viewId, revision, request) {
      if (!script) return;
      this.appendLog('[webview-eval] ' + script.slice(0, 140));
      if (viewId && revision) {
        const key = viewId + ':' + revision;
        const reply = request ? { viewId, revision, request } : null;
        for (const frame of this.elScreen.querySelectorAll('iframe')) {
          if (frame.documentKey === key && frame.documentReady) {
            this.evalInWebView(frame, script, reply);
            return;
          }
        }
        // Boot can emit a script before the corresponding UI snapshot.
        // Never deliver it to another window or a later navigation.
        if (this.pendingDocumentScripts.length >= 128) {
          const dropped = this.pendingDocumentScripts.shift();
          if (dropped.reply) this.sendWebValue(dropped.reply, 'null', 'WebView eval queue overflow');
        }
        this.pendingDocumentScripts.push({ key, script, reply });
        return;
      }
      const reply = request ? { viewId: 0, revision: 0, request } : null;
      if (!this.fullWebReady || !this.fullWebFrame || !this.fullWebFrame.contentWindow) {
        if (this.pendingEvalScripts.length >= 128) {
          const dropped = this.pendingEvalScripts.shift();
          if (dropped && dropped.reply) this.sendWebValue(dropped.reply, 'null', 'WebView eval queue overflow');
        }
        this.pendingEvalScripts.push({ script, reply });
        return;
      }
      this.evalInWebView(this.fullWebFrame, script, reply);
    }

    sendWebValue(reply, value, error = '') {
      if (!this.worker || !reply) return;
      this.callWorker('webEvaluationResult', {
        ...reply,
        value: String(value ?? 'null'),
        error: String(error || ''),
      }).catch(err => this.appendLog('[webview-reply] ' + err));
    }

    drainPendingEvalScripts(error = 'WebView closed') {
      if (!Array.isArray(this.pendingEvalScripts) || !this.pendingEvalScripts.length) return;
      const queued = this.pendingEvalScripts.splice(0);
      for (const item of queued) {
        if (item && item.reply) this.sendWebValue(item.reply, 'null', error);
      }
    }

    drainPendingDocumentScripts(documentKey = '', error = 'WebView closed') {
      if (!Array.isArray(this.pendingDocumentScripts) || !this.pendingDocumentScripts.length) return;
      if (!documentKey) {
        const queued = this.pendingDocumentScripts.splice(0);
        for (const item of queued) {
          if (item && item.reply) this.sendWebValue(item.reply, 'null', error);
        }
        return;
      }
      const keep = [];
      for (const item of this.pendingDocumentScripts) {
        if (item && item.key === documentKey) {
          if (item.reply) this.sendWebValue(item.reply, 'null', error);
        } else {
          keep.push(item);
        }
      }
      this.pendingDocumentScripts = keep;
    }

    recomputeWebStorageStats() {
      const originStats = new Map();
      let totalKeys = 0;
      let totalBytes = 0;
      const src = this.webStorageByOrigin || Object.create(null);
      for (const orig of Object.keys(src)) {
        const b = src[orig];
        if (!b || typeof b !== 'object') continue;
        let oKeys = 0;
        let oBytes = 0;
        const keyBytes = new Map();
        for (const ek of Object.keys(b)) {
          const sz = webStorageEncoder.encode(ek).byteLength + webStorageEncoder.encode(b[ek]).byteLength;
          keyBytes.set(ek, sz);
          oKeys++;
          oBytes += sz;
        }
        if (oKeys > 0) {
          originStats.set(orig, { keys: oKeys, bytes: oBytes, keyBytes });
          totalKeys += oKeys;
          totalBytes += oBytes;
        }
      }
      this._webStorageOriginStats = originStats;
      this._webStorageTotalKeys = totalKeys;
      this._webStorageTotalBytes = totalBytes;
    }

    getWebStorageForOrigin(storageOrigin, isSimBrowser = false) {
      if (isSimBrowser || !storageOrigin) return null;
      const bucket = this.webStorageByOrigin && this.webStorageByOrigin[storageOrigin];
      return Object.assign(Object.create(null), bucket || null);
    }

    scheduleWebStorageSave() {
      if (!this.spec?.installationId || !window.__wasmanyFS?.saveWebStorage) return;
      this._webStorageDirty = true;
      if (this._webStorageSaveTimer) return;
      this._webStorageSaveTimer = setTimeout(() => {
        this._webStorageSaveTimer = null;
        this.flushWebStorageSave();
      }, 100);
    }

    flushWebStorageSave() {
      if (this._webStorageSaveTimer) {
        clearTimeout(this._webStorageSaveTimer);
        this._webStorageSaveTimer = null;
      }
      if (!this._webStorageDirty || !this.spec?.installationId || !window.__wasmanyFS?.saveWebStorage) {
        this._webStorageDirty = false;
        return Promise.resolve();
      }
      this._webStorageDirty = false;
      const originsSnap = Object.create(null);
      const src = this.webStorageByOrigin || Object.create(null);
      for (const orig of Object.keys(src)) {
        const b = src[orig];
        if (!b || typeof b !== 'object') continue;
        const copy = Object.assign(Object.create(null), b);
        if (Object.keys(copy).length > 0) originsSnap[orig] = copy;
      }
      const payload = Object.assign(Object.create(null), { __v: 2, origins: originsSnap });
      return window.__wasmanyFS.saveWebStorage(this.spec.installationId, payload)
        .catch(err => {
          this._webStorageDirty = true;
          this.appendLog('[webstorage] ' + (err && err.message ? err.message : err));
        });
    }

    applyWebStorageSync(cfg, msg) {
      if (!cfg || cfg.isSimBrowser === true) return;
      const storageOrigin = resolveWebViewStorageOrigin(cfg);
      if (!storageOrigin) return;
      const op = String(msg.op || '');
      const k = typeof msg.key === 'string' ? msg.key : '';
      const v = typeof msg.value === 'string' ? msg.value : String(msg.value ?? '');
      this.webStorageByOrigin ??= Object.create(null);
      if (!this._webStorageOriginStats) this.recomputeWebStorageStats();
      if (op === 'clear') {
        const bucket = this.webStorageByOrigin[storageOrigin];
        if (!bucket || Object.keys(bucket).length === 0) return;
        const st = this._webStorageOriginStats.get(storageOrigin);
        if (st) {
          this._webStorageTotalKeys = Math.max(0, this._webStorageTotalKeys - st.keys);
          this._webStorageTotalBytes = Math.max(0, this._webStorageTotalBytes - st.bytes);
          this._webStorageOriginStats.delete(storageOrigin);
        }
        delete this.webStorageByOrigin[storageOrigin];
        this.scheduleWebStorageSave();
        return;
      }
      if (k === '') return;
      if (op === 'remove') {
        const bucket = this.webStorageByOrigin[storageOrigin];
        if (!bucket || !Object.prototype.hasOwnProperty.call(bucket, k)) return;
        const st = this._webStorageOriginStats.get(storageOrigin);
        if (st && st.keyBytes.has(k)) {
          const oldSz = st.keyBytes.get(k);
          st.keyBytes.delete(k);
          st.keys = Math.max(0, st.keys - 1);
          st.bytes = Math.max(0, st.bytes - oldSz);
          this._webStorageTotalKeys = Math.max(0, this._webStorageTotalKeys - 1);
          this._webStorageTotalBytes = Math.max(0, this._webStorageTotalBytes - oldSz);
          if (st.keys === 0) this._webStorageOriginStats.delete(storageOrigin);
        }
        delete bucket[k];
        if (Object.keys(bucket).length === 0) delete this.webStorageByOrigin[storageOrigin];
        this.scheduleWebStorageSave();
        return;
      }
      if (op === 'set') {
        let bucket = this.webStorageByOrigin[storageOrigin];
        if (bucket && Object.prototype.hasOwnProperty.call(bucket, k) && bucket[k] === v) return;
        let st = this._webStorageOriginStats.get(storageOrigin);
        if (!bucket && this._webStorageOriginStats.size >= MAX_APP_WEBSTORAGE_ORIGINS) {
          this.appendLog('[webstorage] Origin quota exceeded');
          return;
        }
        const exists = !!(bucket && Object.prototype.hasOwnProperty.call(bucket, k));
        const newSz = webStorageEncoder.encode(k).byteLength + webStorageEncoder.encode(v).byteLength;
        const oldSz = exists
          ? (st && st.keyBytes.has(k) ? st.keyBytes.get(k) : (webStorageEncoder.encode(k).byteLength + webStorageEncoder.encode(bucket[k]).byteLength))
          : 0;
        const nextBytes = this._webStorageTotalBytes - oldSz + newSz;
        const nextKeys = exists ? this._webStorageTotalKeys : this._webStorageTotalKeys + 1;
        if (nextKeys > MAX_APP_WEBSTORAGE_KEYS || nextBytes > MAX_APP_WEBSTORAGE_BYTES) {
          this.appendLog('[webstorage] Storage quota exceeded');
          return;
        }
        if (!bucket) {
          bucket = Object.create(null);
          this.webStorageByOrigin[storageOrigin] = bucket;
        }
        if (!st) {
          st = { keys: 0, bytes: 0, keyBytes: new Map() };
          this._webStorageOriginStats.set(storageOrigin, st);
        }
        bucket[k] = v;
        st.keyBytes.set(k, newSz);
        if (!exists) st.keys++;
        st.bytes = st.bytes - oldSz + newSz;
        this._webStorageTotalKeys = nextKeys;
        this._webStorageTotalBytes = nextBytes;
        this.scheduleWebStorageSave();
      }
    }

    evalInWebView(frame, script, reply) {
      if (!frame || !frame.__wasmanyPort) {
        if (reply) this.sendWebValue(reply, 'null', 'WebView port unavailable');
        return;
      }
      if (script.includes('runCallback(') && this.inFlightWebIpc > 0) {
        this.inFlightWebIpc--;
      }
      const evalId = (frame.__wasmanyNextEvalId = (frame.__wasmanyNextEvalId || 0) + 1);
      if (reply) {
        frame.__wasmanyPendingEvals ??= new Map();
        frame.__wasmanyPendingEvals.set(evalId, reply);
      }
      try {
        frame.__wasmanyPort.postMessage({ type: 'eval', evalId, script, wantReply: !!reply });
      } catch (err) {
        if (reply) {
          frame.__wasmanyPendingEvals?.delete(evalId);
          this.sendWebValue(reply, 'null', String((err && err.message) || err));
        }
        this.appendLog('[webview-eval-err] ' + String((err && err.message) || err));
      }
    }

    releaseWebAssets(all) {
      if (!this.webAssets) return;
      for (const [frame, urls] of this.webAssets) {
        if (!all && frame.isConnected) continue;
        try { frame.__wasmanyPort?.postMessage({ type: 'teardown' }); } catch (_) {}
        closeWebViewFramePort(frame, this);
        frameAssetControllers.delete(frame);
        for (const url of urls) URL.revokeObjectURL(url);
        this.webAssets.delete(frame);
      }
    }

    // Resolve packaged resources before inserting the document so parser-blocking
    // scripts still execute in document order. Never map arbitrary guest files.
    async prepareWebAssets(frame, html, base, page = null) {
      const local = !page?.webIntercepted && localWebURL(base);
      const origin = page?.webIntercepted || local ? new URL(base).origin : null;
      const intercepted = url => origin && url.origin === origin && /^https?:$/.test(url.protocol);
      const worker = this.worker;
      const doc = document.implementation.createHTMLDocument('');
      const urls = new Set();
      const assetList = [];
      const assetByPlaceholder = new Map();
      this.webAssets ??= new Map();
      for (const old of this.webAssets.get(frame) || []) URL.revokeObjectURL(old);
      this.webAssets.set(frame, urls);
      const types = { png: 'image/png', svg: 'image/svg+xml', jpg: 'image/jpeg', jpeg: 'image/jpeg',
        json: 'application/json', wasm: 'application/wasm', txt: 'text/plain', html: 'text/html',
        xml: 'application/xml', mp3: 'audio/mpeg', mp4: 'video/mp4', mjs: 'text/javascript',
        gif: 'image/gif', webp: 'image/webp', ico: 'image/x-icon', css: 'text/css', js: 'text/javascript',
        woff: 'font/woff', woff2: 'font/woff2', ttf: 'font/ttf', otf: 'font/otf', avif: 'image/avif' };
      const pending = new Map();
      const imports = new Map();
      const current = () => worker === this.worker && this.webAssets.get(frame) === urls;
      // Two sheets can start loading concurrently. Break cycles before
      // awaiting a shared promise, even when each sheet has a different root.
      const reaches = (from, target, seen = new Set()) => {
        if (from === target) return true;
        if (seen.has(from)) return false;
        seen.add(from);
        for (const next of imports.get(from) || []) {
          if (reaches(next, target, seen)) return true;
        }
        return false;
      };
      const assetType = url => types[url.pathname.split('.').pop().toLowerCase()] || 'application/octet-stream';
      // Limit simultaneous decompressions. Release the slot before parsing
      // child stylesheets, which may themselves need a slot.
      let free = 8;
      const waiting = [];
      const read = async (url, request) => {
        if (free) free--;
        else await new Promise(resolve => waiting.push(resolve));
        try {
          if (!current()) return null;
          request?.signal?.throwIfAborted();
          if (local) {
            const body = request?.body ? (request.body instanceof Uint8Array ? request.body : new Uint8Array(await request.arrayBuffer())) : null;
            if (!current()) return null;
            request?.signal?.throwIfAborted();
            return await this.callWorker('readLocalHTTP', {
              url, method: request?.method, body, redirect: request?.redirect,
              headersJSON: request ? JSON.stringify(request.headersObj || Object.fromEntries(request.headers)) : '',
            }, body ? [body.buffer] : []);
          }
          if (origin) {
            return await this.callWorker('readWebResource', {
              viewId: page.viewId || page.id, revision: page.webRevision, url,
              allowCookies: request?.credentials !== 'omit',
              method: request?.method, headersJSON: request ? JSON.stringify(request.headersObj || Object.fromEntries(request.headers)) : '',
            });
          }
          return this.spec.bytes && window.__wasmanyFS?.readAPKWebAsset && typeof DecompressionStream === 'function'
            ? await window.__wasmanyFS.readAPKWebAsset(this.spec, url)
            : await this.callWorker('readWebAsset', { url });
        } finally {
          if (waiting.length) waiting.shift()();
          else free++;
        }
      };
      const resource = async (url, type, depth, dynamic = false, collector = null) => {
        if (!current()) return '';
        const result = await read(url);
        const bytes = origin ? (result?.status >= 200 && result.status < 300 ? result.bytes : null) : result;
        if (!current()) return '';
        if (!bytes) {
          this.appendLog('[webview] Missing asset ' + url);
          return dynamic ? '' : 'data:,';
        }
        if (origin && result.mime) type = result.mime.split(';')[0].trim().toLowerCase();
        let data = bytes;
        // Blob scripts do not inherit the response's charset. Decode only
        // text used for rendering. fetch() still returns the original bytes.
        const sheet = type === 'text/css';
        const script = type === 'text/javascript' || type === 'application/javascript';
        if (sheet || script) {
          const charset = origin && /;\s*charset\s*=\s*["']?([^;"'\s]+)/i.exec(result.mime || '')?.[1];
          let decoder;
          if (charset) {
            try { decoder = new TextDecoder(charset); } catch { /* Unknown label uses the document default. */ }
          }
          if (sheet || (decoder && decoder.encoding !== 'utf-8')) {
            data = (decoder || new TextDecoder()).decode(bytes);
          }
        }
        if (sheet) {
          data = await rewriteAssetCSS(data, (path, sheet) =>
            resolve(path, result.url || url, sheet ? 'text/css' : '', depth + 1, url, collector));
          if (!current()) return '';
        }
        const placeholder = 'wasmany-asset://ph/' + (++nextAssetPlaceholderSeq) + '/';
        const rec = { placeholder, type, isCSS: sheet, data };
        assetList.push(rec);
        assetByPlaceholder.set(placeholder, rec);
        if (collector) collector.push(rec);
        return placeholder;
      };
      const resolve = async (path, parent, type, depth = 0, owner = parent, collector = null) => {
        let url;
        try { url = new URL(path, parent); } catch { return ''; }
        if (origin ? !intercepted(url) :
            url.protocol !== 'file:' || url.host || !url.pathname.startsWith('/android_asset/')) return '';
        const hash = url.hash;
        url.hash = '';
        const href = url.href;
        type ||= assetType(url);
        if (type === 'text/css' && depth) {
          if (depth > 32 || reaches(href, owner)) return 'data:text/css,';
          if (!imports.has(owner)) imports.set(owner, new Set());
          imports.get(owner).add(href);
        }
        const key = type + ' ' + href;
        if (!pending.has(key)) pending.set(key, resource(href, type, depth, false, collector));
        const blob = await pending.get(key);
        if (blob && collector && assetByPlaceholder.has(blob)) collector.push(assetByPlaceholder.get(blob));
        return blob ? blob + hash : '';
      };
      if (local && !html) {
        const response = await read(base);
        if (!current()) return null;
        if (!response || response.status < 200 || response.status >= 300) {
          throw new Error('Local document unavailable (' + (response?.status || 0) + ')');
        }
        html = new TextDecoder().decode(response.bytes);
        base = response.url;
      }
      const documentURL = base;
      doc.documentElement.innerHTML = html;
      const baseTag = doc.querySelector('base[href]');
      if (baseTag) {
        try { base = new URL(baseTag.getAttribute('href'), base).href; } catch { /* Keep the document URL. */ }
      }
      const inline = css => rewriteAssetCSS(css, (path, sheet) => resolve(path, base, sheet ? 'text/css' : ''));
      await Promise.all([...doc.querySelectorAll('script[src], link[href], img[src], style, [style]')].map(async el => {
        if (el.hasAttribute('style')) el.setAttribute('style', await inline(el.getAttribute('style')));
        if (el.localName === 'style') {
          el.textContent = await inline(el.textContent);
          return;
        }
        const attr = el.localName === 'link' ? 'href' : 'src';
        if (!el.hasAttribute(attr) || !['script', 'link', 'img'].includes(el.localName)) return;
        const type = el.localName === 'script' ? 'text/javascript' :
          el.relList?.contains('stylesheet') ? 'text/css' : '';
        const mapped = await resolve(el.getAttribute(attr), base, type);
        if (mapped) el.setAttribute(attr, mapped);
      }));
      if (!current()) return null;

      const isAllowedAssetURL = (u) => u.protocol === 'file:' && !u.host && u.pathname.startsWith('/android_asset/');
      const controller = {
        base,
        origin,
        local,
        assets: assetList,
        current,
        async fetchAsset(msg, signal) {
          if (!current()) throw new DOMException('Page closed', 'AbortError');
          let u;
          try {
            u = new URL(String(msg?.href || ''));
          } catch (_) {
            return { found: false, status: 400 };
          }
          u.hash = '';
          if (origin) {
            if (!intercepted(u)) {
              throw new TypeError('Blocked cross-origin WebView assetFetch: ' + u.href);
            }
            const reqShim = {
              method: String(msg.method || 'GET').toUpperCase(),
              headersObj: msg.headers || {},
              credentials: msg.credentials || 'same-origin',
              redirect: msg.redirect || 'follow',
              body: msg.body instanceof ArrayBuffer
                ? new Uint8Array(msg.body)
                : (ArrayBuffer.isView(msg.body)
                    ? new Uint8Array(msg.body.buffer, msg.body.byteOffset, msg.body.byteLength)
                    : null),
              signal,
              async arrayBuffer() {
                return this.body
                  ? this.body.buffer.slice(this.body.byteOffset, this.body.byteOffset + this.body.byteLength)
                  : new ArrayBuffer(0);
              },
            };
            const result = await read(u.href, reqShim);
            if (!result) return { found: false };
            return {
              found: true,
              manual: !!result.manual,
              status: result.status,
              statusText: result.statusText || '',
              headersJSON: result.headersJSON || '{}',
              mime: result.mime || '',
              bytes: result.bytes || null,
              url: result.url || '',
              redirected: !!result.redirected,
            };
          }
          if (!isAllowedAssetURL(u)) {
            return { found: false, status: 403 };
          }
          const mth = String(msg?.method || 'GET').toUpperCase();
          if (mth !== 'GET' && mth !== 'HEAD') {
            return { found: false, status: 405 };
          }
          const bytes = await read(u.href, { signal });
          if (!bytes) return { found: false, status: 404 };
          return { found: true, status: 200, mime: assetType(u), bytes };
        },
        async loadDynamicElement(href, mimeType) {
          if (!current()) return { ok: false };
          let u;
          try {
            u = new URL(String(href || ''));
          } catch (_) {
            return { ok: false };
          }
          u.hash = '';
          if (origin ? !intercepted(u) : !isAllowedAssetURL(u)) {
            return { ok: false };
          }
          const collected = [];
          const ph = await resource(u.href, mimeType || assetType(u), 0, true, collected);
          if (!ph) return { ok: false };
          return { ok: true, assets: collected };
        },
      };
      frameAssetControllers.set(frame, controller);
      return { documentURL, html: (/^\s*<!doctype html/i.test(html) ? '<!doctype html>' : '') + doc.documentElement.outerHTML };
    }

    mountOpaqueWebView(frame, cfg, onMounted = null) {
      closeWebViewFramePort(frame, this);
      const token = makeWebViewMountToken();
      frame.__wasmanyMountToken = token;
      pendingWebViewMounts.set(token, {
        inst: this,
        worker: this.worker,
        frame,
        cfg,
        onMounted,
      });
      setTimeout(() => {
        if (pendingWebViewMounts.get(token)?.frame === frame) {
          pendingWebViewMounts.delete(token);
        }
      }, 30000);
      const virtualPath = resolveWebViewVirtualPath(cfg);
      if (virtualPath) {
        // HTML spec initializes a browsing context's window.name from iframe.name only
        // when the browsing context is created (on DOM insertion). Re-inserting an
        // already-connected iframe creates a fresh browsing context with the new name.
        const parent = frame.parentNode;
        const next = parent ? frame.nextSibling : null;
        if (parent) parent.removeChild(frame);
        frame.removeAttribute('srcdoc');
        frame.name = 'wasmany-wv:' + token;
        frame.src = virtualPath;
        if (parent) parent.insertBefore(frame, next);
        // Hosts without a boot-guarded 404 page (plain mirrors, proxies, slow links)
        // never hand-shake; fall back to the srcdoc bootstrap then. The handshake
        // cancels this timer, and closeWebViewFramePort clears it on remount/teardown.
        frame.__wasmanyWVFallback = setTimeout(() => {
          frame.__wasmanyWVFallback = null;
          if (frame.__wasmanyMountToken !== token || pendingWebViewMounts.get(token)?.frame !== frame || frame.__wasmanyPort) return;
          frame.removeAttribute('src');
          frame.srcdoc = buildOpaqueWebViewBootstrapHTML(token);
        }, 1500);
      } else {
        frame.name = '';
        frame.removeAttribute('src');
        frame.srcdoc = buildOpaqueWebViewBootstrapHTML(token);
      }
    }

    bindOpaqueWebViewPort(frame, port, cfg, onMounted) {
      const worker = this.worker;
      const rpcControllers = new Map();
      frame.__wasmanyRpcControllers = rpcControllers;
      frame.__wasmanyPort = port;
      port.onmessage = async (ev) => {
        const msg = ev.data;
        if (!msg || typeof msg !== 'object') return;
        if (worker !== this.worker || frame.__wasmanyPort !== port) return;
        switch (msg.type) {
          case 'ready':
            if (frame.documentKey) this.webDocumentReady(frame);
            if (typeof onMounted === 'function') onMounted(!!msg.hasContent);
            break;
          case 'evalResult': {
            if (msg.error) this.appendLog('[webview-eval-err] ' + msg.error);
            const reply = frame.__wasmanyPendingEvals?.get(msg.evalId);
            if (reply) {
              frame.__wasmanyPendingEvals.delete(msg.evalId);
              this.sendWebValue(reply, String(msg.value ?? 'null'), String(msg.error || ''));
            }
            break;
          }
          case 'webStorageSync': {
            this.applyWebStorageSync(cfg, msg);
            break;
          }
          case 'jsInterface': {
            const ifaceName = String(msg.iface || '');
            const prop = String(msg.method || '');
            const strArgs = Array.isArray(msg.args) ? msg.args : [];
            const tracked = ifaceName === 'ipc' && prop === 'postMessage';
            if (tracked) this.inFlightWebIpc++;
            this.appendLog(`[web-ipc] ${ifaceName}.${prop}`);
            this.callWorker('webCallJSInterface', {
              viewId: cfg.viewId, revision: cfg.webRevision,
              iface: ifaceName,
              method: prop,
              argsJSON: JSON.stringify(strArgs),
            }).catch((e) => {
              if (tracked && this.inFlightWebIpc > 0) this.inFlightWebIpc--;
              try { if (tracked) port.postMessage({ type: 'ipcDone' }); } catch (_) {}
              this.appendLog(`[web-ipc-err] ${ifaceName}.${prop}: ${e.message || e}`);
            });
            break;
          }
          case 'wkMessage': {
            const hName = String(msg.handler || '');
            const tracked = hName === 'ipc';
            if (tracked) this.inFlightWebIpc++;
            const preview = typeof msg.body === 'string' ? msg.body : JSON.stringify(msg.body);
            this.appendLog(`[wk-ipc] ${hName}.postMessage(${String(preview || '').slice(0, 140)})`);
            this.callWorker('webCallJSInterface', {
              iface: '__webkit__',
              method: hName,
              argsJSON: JSON.stringify([msg.body]),
            }).catch((e) => {
              if (tracked && this.inFlightWebIpc > 0) this.inFlightWebIpc--;
              try { if (tracked) port.postMessage({ type: 'ipcDone' }); } catch (_) {}
              this.appendLog(`[wk-ipc-err] ${hName}: ${e.message || e}`);
            });
            break;
          }
          case 'interceptFetch': {
            this.inFlightWebIpc++;
            let result = { handled: false };
            try {
              const resJSON = await this.callWorker('webInterceptRequest', {
                url: msg.url,
                method: msg.method || 'GET',
                headersJSON: msg.headersJSON || '{}',
                bodyBase64: msg.bodyBase64 || '',
              });
              result = JSON.parse(resJSON || '{}');
            } catch (e) {
              result = { handled: false, error: String(e?.message || e) };
            } finally {
              if (this.inFlightWebIpc > 0) this.inFlightWebIpc--;
            }
            try { port.postMessage({ type: 'rpcReply', reqId: msg.reqId, result }); } catch (_) {}
            break;
          }
          case 'rpcAbort': {
            const ac = rpcControllers.get(msg.reqId);
            if (ac) {
              rpcControllers.delete(msg.reqId);
              ac.abort();
            }
            break;
          }
          case 'assetFetch': {
            const ctl = frameAssetControllers.get(frame);
            if (!ctl) {
              try { port.postMessage({ type: 'rpcReply', reqId: msg.reqId, result: { found: false } }); } catch (_) {}
              return;
            }
            const ac = new AbortController();
            rpcControllers.set(msg.reqId, ac);
            try {
              const result = await ctl.fetchAsset(msg, ac.signal);
              try { port.postMessage({ type: 'rpcReply', reqId: msg.reqId, result }); } catch (_) {}
            } catch (err) {
              try {
                port.postMessage({
                  type: 'rpcReply',
                  reqId: msg.reqId,
                  result: { rpcError: String((err && err.message) || err) },
                });
              } catch (_) {}
            } finally {
              rpcControllers.delete(msg.reqId);
            }
            break;
          }
          case 'assetElementLoad': {
            const ctl = frameAssetControllers.get(frame);
            let result = { ok: false };
            if (ctl) {
              try { result = await ctl.loadDynamicElement(msg.href, msg.mimeType); } catch (_) {}
            }
            try { port.postMessage({ type: 'rpcReply', reqId: msg.reqId, result }); } catch (_) {}
            break;
          }
          case 'clipboardWrite': {
            const text = typeof msg.text === 'string' ? msg.text : String(msg.text ?? '');
            try {
              await writeHostClipboardText(text);
              this.callWorker('setClipboard', { text }).catch(() => {});
              try { port.postMessage({ type: 'rpcReply', reqId: msg.reqId, result: { ok: true } }); } catch (_) {}
            } catch (err) {
              try {
                port.postMessage({
                  type: 'rpcReply',
                  reqId: msg.reqId,
                  result: { ok: false, error: String((err && err.message) || err) },
                });
              } catch (_) {}
            }
            break;
          }
          case 'openUrl':
            this.requestOpenURL(msg.url, msg.source || 'webview');
            break;
          case 'simNav':
            if (cfg.isSimBrowser === true) {
              this.loadSimBrowserURL(msg.url, true);
            } else {
              this.requestOpenURL(msg.url, msg.source || 'webview');
            }
            break;
          case 'log':
            if (msg.msg) this.appendLog(String(msg.msg));
            break;
        }
      };
      port.postMessage({ type: 'mount', cfg });
    }

    setInlineWebHTML(frame, html, url, page = null, isSimBrowser = false) {
      const worker = this.worker;
      const setDocument = (source, docURL = url) => {
        if (worker !== this.worker) return;
        if (page?.id && page.webRevision) {
          frame.documentKey = page.id + ':' + page.webRevision;
        }
        const ctl = frameAssetControllers.get(frame);
        const bridge = page?.webBridge || null;
        const effBase = ctl ? ctl.base : (docURL || '');
        const storageOrigin = resolveWebViewStorageOrigin({
          origin: ctl ? ctl.origin : null,
          base: effBase,
          isSimBrowser: !!isSimBrowser,
        });
        this.mountOpaqueWebView(frame, {
          html: source || '',
          assets: ctl ? ctl.assets : [],
          hasAssetBridge: !!ctl,
          base: effBase,
          origin: ctl ? ctl.origin : null,
          storageOrigin,
          local: ctl ? ctl.local : false,
          instanceId: this.id,
          platform: this.platform || '',
          userAgent: bridge?.userAgent || page?.webUserAgent || '',
          mobileTouchEmulation: this.touchEmulation !== false && (this.platform === 'android' || this.platform === 'ios'),
          isSimBrowser: !!isSimBrowser,
          themeMode: currentThemeMode(),
          viewId: page?.id,
          webRevision: page?.webRevision,
          jsInterfaces: bridge?.jsInterfaces || [],
          jsSyncValues: bridge?.jsSyncValues || {},
          wkHandlers: [],
          wkUserScripts: [],
          customSchemes: [],
          fullWebIntercept: false,
          initialLocalStorage: this.getWebStorageForOrigin(storageOrigin, !!isSimBrowser),
        });
      };
      if (localWebURL(url) || this.platform === 'android' && (page?.webIntercepted || /^file:\/\/(?:localhost)?\/+android_asset\//i.test(url))) {
        this.prepareWebAssets(frame, html, url, page).then(prepared => {
          if (prepared != null && frame.isConnected) setDocument(prepared.html, prepared.documentURL);
          else if (frame.documentKey) this.drainPendingDocumentScripts(frame.documentKey, 'WebView document unavailable');
        }).catch(err => {
          if (frame.documentKey) this.drainPendingDocumentScripts(frame.documentKey, String((err && err.message) || err));
          this.appendLog('[webview] ' + err.message);
        });
      } else {
        setDocument(html, url);
      }
    }

    clearFullWebView() {
      this.drainPendingEvalScripts('WebView closed');
      if (!this.fullWebFrame) {
        this.drainPendingDocumentScripts('', 'WebView closed');
        return;
      }
      const oldFrame = this.fullWebFrame;
      this.fullWebFrame = null;
      if (oldFrame.documentKey) this.drainPendingDocumentScripts(oldFrame.documentKey, 'WebView closed');
      oldFrame.remove();
      this.releaseWebAssets(false);
      closeWebViewFramePort(oldFrame, this);
      this.fullWebHTML = '';
      this.fullWebReady = false;
      this.fullWebMountState = '';
      this.elScreen.classList.remove('screen-full-webview');
    }

    renderFullWebView(wv) {
      const key = `${wv.viewId || 0}|${wv.webRevision || 0}|${wv.url || ''}|${(wv.html || '').length}`;
      if (this.fullWebFrame?.isConnected && this.fullWebKey === key && this.fullWebHTML === wv.html) {
        return;
      }
      const prevFrame = this.fullWebFrame;
      this.fullWebFrame = null;
      this.fullWebKey = key;
      this.fullWebHTML = wv.html;
      this.fullWebReady = false;
      this.fullWebMountState = 'loading';
      this.elScreen.innerHTML = '';
      if (prevFrame) {
        if (prevFrame.documentKey) this.drainPendingDocumentScripts(prevFrame.documentKey, 'WebView navigated');
        this.releaseWebAssets(false);
        closeWebViewFramePort(prevFrame, this);
      }
      this.elScreen.classList.add('screen-full-webview');

      const ifr = document.createElement('iframe');
      ifr.className = 'webview-full-frame';
      ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
      if (wv.viewId && wv.webRevision) ifr.documentKey = wv.viewId + ':' + wv.webRevision;
      this.fullWebFrame = ifr;
      this.elScreen.appendChild(ifr);

      const baseURL = wv.url || 'http://tauri.localhost/';
      let urlPath = '/';
      try {
        const parsed = new URL(baseURL);
        urlPath = parsed.pathname + parsed.search + parsed.hash;
      } catch (_) {}

      const jsIfaces = Array.isArray(wv.jsInterfaces) ? wv.jsInterfaces : [];
      const wkHandlers = Array.isArray(wv.messageHandlers) ? wv.messageHandlers : [];
      const wkUserScripts = Array.isArray(wv.userScripts) ? wv.userScripts : [];
      const customSchemes = Array.isArray(wv.customSchemes) ? wv.customSchemes.map((s) => String(s).toLowerCase()) : [];

      (async () => {
        try {
          let html = wv.html || '';
          let ctl = null;
          if (localWebURL(baseURL) || this.platform === 'android' && (wv.webIntercepted || /^file:\/\/(?:localhost)?\/+android_asset\//i.test(baseURL))) {
            const prepared = await this.prepareWebAssets(ifr, html, baseURL, wv);
            html = prepared?.html;
            ctl = frameAssetControllers.get(ifr) || null;
            if (prepared && prepared.documentURL !== baseURL) {
              const final = new URL(prepared.documentURL);
              urlPath = final.pathname + final.search + final.hash;
            }
          }
          if (this.fullWebFrame !== ifr || !ifr.isConnected) return;
          if (html == null) throw new Error('WebView document unavailable');
          const effBase = ctl ? ctl.base : baseURL;
          const storageOrigin = resolveWebViewStorageOrigin({
            origin: ctl ? ctl.origin : null,
            baseURL,
            base: effBase,
            isSimBrowser: false,
          });
          this.mountOpaqueWebView(ifr, {
            html,
            assets: ctl ? ctl.assets : [],
            hasAssetBridge: !!ctl,
            base: effBase,
            baseURL,
            urlPath,
            origin: ctl ? ctl.origin : null,
            storageOrigin,
            local: ctl ? ctl.local : false,
            instanceId: this.id,
            platform: this.platform || '',
            userAgent: wv.userAgent || '',
            mobileTouchEmulation: this.touchEmulation !== false && (this.platform === 'android' || this.platform === 'ios'),
            isSimBrowser: false,
            themeMode: currentThemeMode(),
            viewId: wv.viewId,
            webRevision: wv.webRevision,
            jsInterfaces: jsIfaces,
            jsSyncValues: wv.jsSyncValues || {},
            wkHandlers,
            wkUserScripts,
            customSchemes,
            fullWebIntercept: true,
            initialLocalStorage: this.getWebStorageForOrigin(storageOrigin, false),
          }, (guestHasContent) => {
            if (this.fullWebFrame !== ifr || !ifr.isConnected) return;
            this.fullWebReady = true;
            this.appendLog(`[webview] Mounted ${baseURL} (${(wv.html || '').length}B, ifaces=[${jsIfaces.join(',')}], wkHandlers=[${wkHandlers.join(',')}], scripts=${wkUserScripts.length})`);
            const queued = this.pendingEvalScripts.splice(0);
            for (const item of queued) {
              if (item && typeof item === 'object') {
                this.evalInWebView(ifr, item.script, item.reply);
              } else {
                this.evalInWebView(ifr, item);
              }
            }
            const hasContent = Boolean(this.hasWebViewContent(wv.html, '', {}) || guestHasContent);
            this.fullWebMountState = hasContent ? 'content' : 'empty';
            if (this.bootCompleted) this.updateAnomalyUI(!hasContent);
          });
        } catch (err) {
          if (this.fullWebFrame !== ifr || !ifr.isConnected) return;
          this.fullWebReady = false;
          this.fullWebMountState = 'failed';
          const errMsg = String((err && err.message) || err);
          if (ifr.documentKey) this.drainPendingDocumentScripts(ifr.documentKey, errMsg);
          this.drainPendingEvalScripts(errMsg);
          this.appendLog('[webview-mount-err] ' + errMsg);
        }
      })();
    }

    // ==================== Native Android View Renderer ====================
    bindAndroidScroll(el, node) {
      const screen = this.elScreen;
      const worker = this.worker;
      const [width, height] = node.viewport;
      el.dataset.scrollView = node.id;
      el.style.touchAction = 'none';
      el.style.userSelect = 'none';
      // The Worker replaces the list on every frame. Accumulate motion on the
      // instance so events arriving on a replacement element share one queue.
      const move = (x, y) => {
        if (worker !== this.worker) return;
        let q = this.androidMotion;
        if (!q || q.id !== node.id || q.worker !== worker) {
          q = this.androidMotion = { id: node.id, worker, x: 0, y: 0, busy: false };
        }
        q.x += x;
        q.y += y;
        const schedule = () => {
          if (q !== this.androidMotion || q.busy || (!Math.round(q.x) && !Math.round(q.y))) return;
          q.busy = true;
          requestAnimationFrame(async () => {
            if (q !== this.androidMotion || worker !== this.worker) return;
            const dx = Math.round(q.x), dy = Math.round(q.y);
            q.x -= dx;
            q.y -= dy;
            try {
              const sj = await this.callWorker('scrollViewBy', { id: node.id, dx, dy });
              if (q === this.androidMotion && worker === this.worker) this.applySnapshotJSON(sj);
            } catch (error) {
              this.appendLog('[scrollViewBy] ' + error);
            } finally {
              q.busy = false;
              schedule();
            }
          });
        };
        schedule();
      };
      el.addEventListener('wheel', e => {
        if (e.ctrlKey) return;
        e.preventDefault();
        e.stopPropagation();
        const rect = el.getBoundingClientRect();
        const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? rect.height : 1;
        move(e.deltaX * unit * width / rect.width, e.deltaY * unit * height / rect.height);
      }, { passive: false });
      el.addEventListener('pointerdown', down => {
        if (!down.isPrimary || down.button !== 0) return;
        down.stopPropagation();
        let prev = down;
        const rect = el.getBoundingClientRect();
        const drag = e => {
          if (e.pointerId !== down.pointerId) return;
          if (prev === down) {
            if (Math.hypot(e.clientX - down.clientX, e.clientY - down.clientY) < 5) return;
            screen.setPointerCapture(e.pointerId);
          }
          move((prev.clientX - e.clientX) * width / rect.width, (prev.clientY - e.clientY) * height / rect.height);
          prev = e;
        };
        const cancel = () => stop(down);
        const stop = e => {
          if (e.pointerId !== down.pointerId) return;
          this.pointerCancels.delete(cancel);
          if (screen.hasPointerCapture(down.pointerId)) screen.releasePointerCapture(down.pointerId);
          document.removeEventListener('pointermove', drag);
          document.removeEventListener('pointerup', stop);
          document.removeEventListener('pointercancel', stop);
        };
        this.pointerCancels.add(cancel);
        document.addEventListener('pointermove', drag);
        document.addEventListener('pointerup', stop);
        document.addEventListener('pointercancel', stop);
      });
    }

    renderAndroidNative(snap) {
      this.elDialog.classList.toggle('and-dark', !!snap.darkMode);
      this.btnBack.style.display = snap.canGoBack && !snap.dialog && !snap.overlay ? '' : 'none';
      if (snap.webView && snap.webView.html && !snap.overlay &&
          !this.needsAndroidLayout(snap.root, snap.webView)) {
        this.renderFullWebView(snap.webView);
        if (snap.toast) this.showToast(snap.toast);
        this.renderDialog(snap.dialog);
        return;
      }
      this.clearFullWebView();
      const inlineWeb = this.findAndroidInlineWeb(snap.root);
      const webKey = inlineWeb ? `and:${inlineWeb.id}:${inlineWeb.webRevision || 0}:${(inlineWeb.webHtml || '').length}:${inlineWeb.webUrl || ''}` : '';
      let preservedFrame = null;
      if (webKey && webKey === this.lastRenderedWebKey && this.inlineWebHTML === inlineWeb.webHtml) {
        preservedFrame = this.elScreen.querySelector('iframe.webview-frame');
      }

      const rootEl = document.createElement('div');
      this.elScreen.tabIndex = -1;
      rootEl.className = 'and-root';
      rootEl.classList.toggle('and-dark', !!snap.darkMode);

      // A row may contain nested buttons or text fields. Dispatch only to
      // the nearest interactive view and retain its binding across the RPC.
      const rowToken = el => Number(el.closest('[data-row-token]')?.dataset.rowToken || 0);
      rootEl.addEventListener('click', async event => {
        const target = event.target.closest('[data-android-tap], input, textarea, a, button');
        if (!target?.dataset.androidTap || target.getAttribute('aria-disabled') === 'true') return;
        await this.dispatchViewAction('tapView', {
          id: Number(target.dataset.androidTap),
          path: rowToken(target),
        });
      });
      rootEl.addEventListener('keydown', event => {
        if (event.target.matches('[data-android-tap][role="button"]') &&
            (event.key === 'Enter' || event.key === ' ')) {
          event.preventDefault();
          if (!event.repeat) event.target.click();
        }
      });

      const walk = (node, parentEl) => {
        if (!node || node.visibility === 8) return;
        const append = el => {
          if (node.visibility === 4) el.style.visibility = 'hidden';
          const layout = node.layout;
          if (layout) {
            // Match Android's 440 dpi DisplayMetrics.
            const px = n => (n / 2.75) + 'px';
            const edges = ([l, t, r, b]) => [t, r, b, l].map(px).join(' ');
            el.style.boxSizing = 'border-box';
            if (layout.padding.some(Boolean)) el.style.padding = edges(layout.padding);
            if (layout.margin.some(Boolean)) el.style.margin = edges(layout.margin);
            if (layout.width > 0) el.style.width = px(layout.width);
            if (layout.height > 0) el.style.height = px(layout.height);
            if ((layout.height === -1 && parentEl.classList.contains('and-ll-h')) ||
                (layout.width === -1 && parentEl.classList.contains('and-ll-v'))) {
              el.style.alignSelf = 'stretch';
            }
          }
          if (node.weight > 0) {
            const horizontal = parentEl.classList.contains('and-ll-h');
            const base = horizontal ? layout?.width : layout?.height;
            el.style.flex = node.weight + (base > 0 ? ' 1 auto' : ' 1 0px');
            if (base === 0) {
              el.style[horizontal ? 'minWidth' : 'minHeight'] = '0';
              el.style[horizontal ? 'paddingInline' : 'paddingBlock'] = '0';
            }
          }
          if (node.viewport) {
            el.style.position = 'relative';
            el.style.overflow = 'hidden';
            if (!(layout?.width > 0)) el.style.width = '100%';
            el.style.containerType = 'inline-size';
            el.style.aspectRatio = node.viewport.join(' / ');
            if (!node.frame && this.elScreen.clientHeight) el.style.maxHeight = this.elScreen.clientHeight + 'px';
          }
          if (node.frame && parentEl.dataset.viewport) {
            const [pw, ph] = parentEl.dataset.viewport.split(',').map(Number);
            const [x, y, w, h] = node.frame;
            Object.assign(el.style, {
              position: 'absolute', boxSizing: 'border-box', margin: '0',
              left: (100 * x / pw) + '%', top: (100 * y / ph) + '%',
              width: (100 * w / pw) + '%', height: (100 * h / ph) + '%',
              minWidth: '0', minHeight: '0', overflow: 'hidden',
            });
            if (node.clip && w > 0 && h > 0) {
              const [left, top, right, bottom] = node.clip;
              el.style.clipPath = 'inset(' + [top / h, right / w, bottom / h, left / w]
                .map(value => (100 * value) + '%').join(' ') + ')';
            }
            if (el.tagName === 'BUTTON') Object.assign(el.style, {
              padding: '2px', whiteSpace: 'normal', overflowWrap: 'anywhere',
              ...(shortTag === 'View' && !node.bgColor ? {
                background: 'transparent', color: 'inherit', borderRadius: '0',
                border: '1px solid #8882', fontWeight: 'normal',
                fontSize: 'clamp(9px, ' + (10 * w / pw) + 'cqw, 14px)',
              } : {}),
            });
          }
          if (node.transform) {
            const [opacity, x, y] = node.transform;
            el.style.opacity = opacity;
            const tx = node.frame ? (100 * x / node.frame[2]) + '%' : (x / 2.75) + 'px';
            const ty = node.frame ? (100 * y / node.frame[3]) + '%' : (y / 2.75) + 'px';
            el.style.transform = 'translate(' + tx + ',' + ty + ')';
          }
          if (node.rowToken) el.dataset.rowToken = String(node.rowToken);
          if ((node.clickable && el.tagName !== 'INPUT') || el.tagName === 'BUTTON') {
            el.dataset.androidTap = String(node.id);
            if (el.tagName !== 'BUTTON') {
              el.setAttribute('role', 'button');
              if (node.enabled === false) el.setAttribute('aria-disabled', 'true');
              else {
                el.tabIndex = 0;
                el.style.cursor = 'pointer';
              }
            }
          }
          if (node.viewport) el.dataset.viewport = node.viewport.join(',');
          if (node.scrollable && node.viewport) this.bindAndroidScroll(el, node);
          parentEl.appendChild(el);
        };
        const tag = node.tag || 'View';
        const shortTag = tag.includes('.') ? tag.slice(tag.lastIndexOf('.') + 1) : tag;
        const rn = node.resName || '';

        if (node.webHtml || node.webUrl) {
          const box = document.createElement('div');
          box.className = 'and-embed-box';
          box.style.height = '260px';
          if (preservedFrame && inlineWeb && node.id === inlineWeb.id) {
            box.appendChild(preservedFrame);
          } else {
            const ifr = document.createElement('iframe');
            ifr.className = 'webview-frame';
            ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
            if (node.webHtml || localWebURL(node.webUrl)) {
              const active = snap.webView;
              const page = active?.viewId === node.id && active.jsInterfaces?.length
                ? { ...node, webBridge: active } : node;
              this.setInlineWebHTML(ifr, node.webHtml, node.webUrl, page);
            }
            else if (node.webUrl && !/^file:/i.test(node.webUrl)) ifr.src = proxyURL(node.webUrl);
            box.appendChild(ifr);
          }
          append(box);
          return;
        }

        const isEditText = shortTag.includes('EditText');
        const isImageView = shortTag.includes('ImageView') || shortTag.includes('ImageButton');
        const isButton = !isImageView && !isEditText && (shortTag === 'Button' || shortTag.endsWith('Button'));
        // Custom TextView subclasses can have arbitrary (including minified) names.
        const textLeaf = node.text && !node.children?.length && !isImageView;
        const isTextView = !isEditText && !isButton && (shortTag.includes('TextView') || textLeaf);

        if (isEditText) {
          const inp = document.createElement('input');
          inp.className = 'and-input';
          const rnLow = rn.toLowerCase();
          const tagLow = shortTag.toLowerCase();
          inp.type = (rnLow.includes('pass') || rnLow.includes('pin') || tagLow.includes('secure')) ? 'password' : 'text';
          inp.placeholder = node.hint || rn || '';
          inp.value = node.text || '';
          inp.disabled = node.enabled === false;
          inp.style.width = '100%';
          inp.style.padding = '10px 12px';
          inp.style.borderRadius = '8px';
          inp.style.border = '1px solid rgba(148,163,184,0.35)';
          if (node.bgColor) inp.style.background = node.bgColor;
          if (node.textColor) inp.style.color = node.textColor;
          inp.style.fontSize = '14px';
          this.bindNativeEditor(inp, node, false);
          append(inp);
          return;
        }

        if (isImageView && (node.srcImage || node.bgImage || !node.text)) {
          const imgSrc = node.srcImage || node.bgImage;
          if (!imgSrc) return;
          const img = document.createElement('img');
          img.src = imgSrc;
          img.alt = node.text || rn || '';
          img.style.maxWidth = '100%';
          img.style.maxHeight = '320px';
          img.style.objectFit = 'contain';
          img.style.display = 'block';
          img.style.margin = '0 auto';
          append(img);
          return;
        }

        if (isButton || ((isTextView || isImageView) && node.clickable && !node.rowToken)) {
          const el = document.createElement('button');
          const bgName = node.bgResName || '';
          const isChip = rn.startsWith('chip') || bgName.includes('chip');
          const isOutline = bgName.includes('secondary') || bgName.includes('outline') || (node.textColor && node.textColor.includes('37,99,235'));
          el.className = isChip ? 'and-chip' : (isOutline ? 'and-btn and-btn-outline' : 'and-btn');
          if (bgName.includes('selected')) el.classList.add('selected');
          el.textContent = (node.text || rn || 'Button').replace(/\uFFFD+/g, '').trim();
          el.disabled = node.enabled === false;
          if (node.bgColor) el.style.background = node.bgColor;
          if (node.textColor) el.style.color = node.textColor;
          append(el);
          return;
        }

        if (isTextView || (isImageView && node.text)) {
          if (!node.text && !node.bgImage && !node.bgColor) return;
          const el = document.createElement('div');
          if (node.bgColor) el.style.backgroundColor = node.bgColor;
          if (rn === 'tvLog' || node.monospace) el.className = 'and-log';
          else {
            el.style.whiteSpace = 'pre-wrap';
            el.style.wordBreak = 'break-word';
            el.style.lineHeight = '1.45';
            if (node.bold) el.style.fontWeight = '700';
            if (node.textSize) el.style.fontSize = Math.max(11, node.textSize) + 'px';
            if (node.textColor) el.style.color = node.textColor;
          }
          el.textContent = node.text || '';
          append(el);
          return;
        }

        const el = document.createElement('div');
        if (node.bgResName === 'primary') el.className = 'and-header ' + (node.orientation === 'horizontal' ? 'and-ll-h' : 'and-ll-v');
        else if (node.bgResName === 'bg_card') { el.className = 'and-card and-ll-v'; el.style.gap = '8px'; }
        else if (node.orientation || shortTag.includes('LinearLayout')) { el.className = node.orientation === 'horizontal' ? 'and-ll-h' : 'and-ll-v'; el.style.gap = node.layout || node.children?.some(ch => ch.layout) ? '0' : '6px'; }
        if (node.bgColor) el.style.backgroundColor = node.bgColor;
        if (node.bgImage) {
          el.style.backgroundImage = `url("${node.bgImage}")`;
          el.style.backgroundSize = 'contain';
          el.style.backgroundPosition = 'center';
          el.style.backgroundRepeat = 'no-repeat';
          el.style.minHeight = '100%';
          el.style.width = '100%';
          el.style.flex = '1';
          if (!node.bgColor) el.style.backgroundColor = '#ffffff';
        }
        if (shortTag.includes('FrameLayout') || shortTag.includes('FitWindows') || shortTag === 'merge') {
          el.style.display = 'flex';
          el.style.flexDirection = 'column';
          el.style.flex = '1';
          el.style.width = '100%';
        }
        append(el);
        for (const ch of node.children || []) walk(ch, el);
      };

      rootEl.style.minHeight = '100%';
      if (snap.root) walk(snap.root, rootEl);
      this.mountNativeScreen(rootEl, false);
      this.lastRenderedWebKey = webKey;
      this.inlineWebHTML = inlineWeb?.webHtml;

      if (snap.toast) this.showToast(snap.toast);
      this.renderDialog(snap.dialog);
      this.renderOverlay(snap.overlay);
    }

    // ==================== Dialog & Fullscreen Modal / Media Overlay ====================
    renderDialog(dl) {
      if (!dl && !this.dialogKey) return;
      this.elScreen.inert = !!dl;
      if (!dl) {
        this.dialogKey = '';
        this.elDialog.style.display = 'none';
        this.elDialog.replaceChildren();
        return;
      }
      const fields = dl.inputs || (dl.hasInput || dl.hasText ? [dl] : []);
      const actions = dl.actions || [];
      const key = JSON.stringify([dl.dialogId, fields, actions, dl.actionStyles]);
      const update = box => {
        const title = box.querySelector('.dialog-title');
        const message = box.querySelector('.dialog-msg');
        const text = dl.message || dl.bodyText || '';
        if (title.textContent !== (dl.title || '')) {
          title.textContent = dl.title || '';
          box.setAttribute('aria-label', title.textContent);
        }
        if (message.textContent !== text) message.textContent = text;
        box.querySelectorAll('button').forEach((button, idx) => {
          button.disabled = box.hasAttribute('aria-busy') || !!dl.disabled?.[idx];
        });
      };
      if (key === this.dialogKey && this.elDialog.firstChild) {
        update(this.elDialog.firstChild);
        return;
      }
      this.dialogKey = key;
      this.elDialog.style.display = 'flex';
      const box = document.createElement('div');
      box.className = 'dialog-box';
      box.setAttribute('role', 'dialog');
      box.setAttribute('aria-modal', 'true');
      for (const cls of ['dialog-title', 'dialog-msg']) {
        const line = document.createElement('div');
        line.className = cls;
        box.appendChild(line);
      }
      const inputs = fields.map(field => {
        const input = document.createElement(field.multiline ? 'textarea' : 'input');
        input.className = 'dialog-input';
        if (field.multiline) input.rows = 6;
        if (field.secure) input.type = 'password';
        input.placeholder = field.hint || field.prompt || '';
        input.value = field.initialText || '';
        box.appendChild(input);
        return input;
      });

      const actionsRow = document.createElement('div');
      actionsRow.className = 'dialog-actions';
      const worker = this.worker;
      actions.forEach((label, idx) => {
        const b = document.createElement('button');
        const style = dl.actionStyles?.[idx];
        b.className = (style ? style === 'default' : idx === actions.length - 1) ? 'and-btn' : 'and-chip';
        if (style === 'destructive') b.classList.add('dialog-destructive');
        b.textContent = label;
        b.onclick = async () => {
          if (!box.isConnected || b.disabled || this.backgrounded || !worker || worker !== this.worker) return;
          box.setAttribute('aria-busy', 'true');
          for (const button of actionsRow.children) button.disabled = true;
          try {
            const sj = await this.callWorker('tapDialog', {
              index: idx, dialogId: dl.dialogId, inputs: inputs.map(input => input.value),
            });
            if (worker === this.worker && box.isConnected) this.applySnapshotJSON(sj);
          } catch (error) {
            if (worker === this.worker) this.appendLog('[dialog] ' + error);
          } finally {
            box.removeAttribute('aria-busy');
            if (box.isConnected) this.renderDialog(this.snapshot.android?.dialog || this.snapshot.ios?.alert);
          }
        };
        actionsRow.appendChild(b);
      });
      box.appendChild(actionsRow);
      update(box);
      this.elDialog.replaceChildren(box);
    }

    async closeOverlay() {
      const sj = await this.callWorker('dismissOverlay');
      this.applySnapshotJSON(sj, true);
    }

    async renderOverlay(ov) {
      const hasMediaOrWeb = ov && (ov.isModalSheet || (!ov.videoEnded && ov.videoUrl) || ov.webHtml || ov.webUrl);
      if (!hasMediaOrWeb) {
        if (this.lastRenderedOverlayKey !== '') {
          this.lastRenderedOverlayKey = '';
          this.overlayHTML = '';
          this.elOverlay.style.display = 'none';
          this.elOverlay.innerHTML = '';
        }
        return;
      }

      if (ov.isModalSheet) {
        this.elOverlay.style.display = 'flex';
        this.elOverlay.innerHTML = '';
        const bar = document.createElement('div');
        bar.className = 'stage-overlay-bar';
        const titleEl = document.createElement('span');
        titleEl.textContent = ov.sheetTitle || 'Detail';
        bar.appendChild(titleEl);
        const btnClose = document.createElement('button');
        btnClose.className = 'btn btn-sm';
        btnClose.dataset.action = 'dismiss-overlay';
        btnClose.innerHTML = '&times;';
        btnClose.onclick = () => this.closeOverlay();
        bar.appendChild(btnClose);
        const body = document.createElement('div');
        body.style.cssText = 'flex:1;overflow:auto;padding:12px;background:#0f172a;color:#e2e8f0;font-family:var(--mono);font-size:11.5px;white-space:pre-wrap;word-break:break-word;';
        body.textContent = ov.sheetBody || '';
        this.elOverlay.append(bar, body);
        return;
      }

      const mode = (!ov.videoEnded && ov.videoUrl) ? 'video' : 'web';
      const key = `${mode}|${ov.videoUrl || ''}|${ov.webUrl || ''}|${(ov.webHtml || '').length}`;
      if (key === this.lastRenderedOverlayKey && this.overlayHTML === ov.webHtml) return;
      this.overlayHTML = ov.webHtml;
      this.lastRenderedOverlayKey = key;

      this.elOverlay.style.display = 'flex';
      this.elOverlay.innerHTML = '';

      const bar = document.createElement('div');
      bar.className = 'stage-overlay-bar';
      const titleSpan = document.createElement('span');
      titleSpan.textContent = mode === 'video' ? `▶ ${t('videoBadge')}` : (ov.vcClass || ov.activityClass || t('webOverlayBadge'));
      bar.appendChild(titleSpan);

      const ctrl = document.createElement('div');
      ctrl.style.display = 'flex';
      ctrl.style.gap = '6px';
      ctrl.style.alignItems = 'center';
      if (mode === 'web') {
        const moreWrap = document.createElement('div');
        moreWrap.className = 'sim-more-wrap';
        const moreBtn = document.createElement('button');
        moreBtn.className = 'btn btn-sm';
        moreBtn.title = t('simMore');
        moreBtn.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/></svg>';
        const moreMenu = document.createElement('div');
        moreMenu.className = 'sim-more-menu dark';
        moreMenu.style.display = 'none';
        moreBtn.onclick = (e) => {
          e.stopPropagation();
          if (moreMenu.style.display === 'flex') { moreMenu.style.display = 'none'; return; }
          const ovUrl = ov.webUrl || '';
          moreMenu.innerHTML = `
            <button class="sim-menu-item" data-ovm="reload">${escapeHtml(t('simMenuReload'))}</button>
            <button class="sim-menu-item" data-ovm="copy" ${ovUrl ? '' : 'disabled'}>${escapeHtml(t('simMenuCopy'))}</button>
            <button class="sim-menu-item" data-ovm="browser" ${ovUrl ? '' : 'disabled'}>${escapeHtml(t('simMenuOpenBrowser'))}</button>
          `;
          moreMenu.querySelector('[data-ovm="reload"]').onclick = (ev) => {
            ev.stopPropagation();
            moreMenu.style.display = 'none';
            const ifr = body.querySelector('iframe');
            if (ifr) {
              if (localWebURL(ovUrl)) this.setInlineWebHTML(ifr, ov.webHtml, ovUrl);
              else if (ov.webHtml) ifr.srcdoc = prepareIframeHTML(ov.webHtml, this.id, false, ovUrl);
              else if (ovUrl && !/^file:/i.test(ovUrl)) ifr.src = proxyURL(ovUrl);
            }
          };
          moreMenu.querySelector('[data-ovm="copy"]').onclick = (ev) => {
            ev.stopPropagation();
            if (ovUrl) copyTextWithFeedback(ovUrl, ev.currentTarget);
            setTimeout(() => { moreMenu.style.display = 'none'; }, 700);
          };
          moreMenu.querySelector('[data-ovm="browser"]').onclick = (ev) => {
            ev.stopPropagation();
            moreMenu.style.display = 'none';
            if (ovUrl && window.__wasmanyBrowser) window.__wasmanyBrowser.open(ovUrl);
          };
          moreMenu.style.display = 'flex';
        };
        this.elOverlay.addEventListener('click', () => { moreMenu.style.display = 'none'; });
        moreWrap.append(moreBtn, moreMenu);
        ctrl.appendChild(moreWrap);
      }
      const btnDismiss = document.createElement('button');
      btnDismiss.className = 'btn btn-sm';
      btnDismiss.dataset.action = 'dismiss-overlay';
      btnDismiss.innerHTML = '&times;';
      btnDismiss.onclick = () => this.closeOverlay();
      ctrl.appendChild(btnDismiss);
      bar.appendChild(ctrl);

      const body = document.createElement('div');
      body.className = 'stage-overlay-body';
      this.elOverlay.append(bar, body);

      if (mode === 'video' && ov.videoUrl) {
        const vid = document.createElement('video');
        vid.controls = true;
        vid.autoplay = true;
        vid.defaultMuted = true;
        vid.muted = true;
        vid.playsInline = true;
        vid.preload = 'auto';
        vid.setAttribute('muted', '');
        vid.setAttribute('playsinline', '');
        vid.setAttribute('autoplay', '');
        vid.onended = async () => {
          const sj = await this.callWorker('videoEnded');
          this.applySnapshotJSON(sj, true);
        };
        body.appendChild(vid);

        const statusOv = document.createElement('div');
        statusOv.className = 'video-status-overlay';
        statusOv.innerHTML = `<div class="spinner"></div><div>${t('videoLoading')}</div>`;
        body.appendChild(statusOv);

        const hideStatus = () => statusOv.classList.add('hidden');
        const showTapToPlay = (reason) => {
          statusOv.classList.remove('hidden');
          statusOv.innerHTML = '';
          const playBtn = document.createElement('button');
          playBtn.className = 'btn btn-primary';
          playBtn.textContent = t('tapToPlay');
          playBtn.onclick = () => { vid.muted = true; vid.play().then(hideStatus).catch(() => {}); };
          statusOv.appendChild(playBtn);
          if (reason) {
            const note = document.createElement('div');
            note.style.cssText = 'font-size:11px;color:#94a3b8;max-width:300px;word-break:break-word;';
            note.textContent = reason;
            statusOv.appendChild(note);
          }
        };

        vid.addEventListener('loadeddata', () => { if (!vid.paused) hideStatus(); });
        vid.addEventListener('playing', hideStatus);

        const resolveFallbackURL = () => {
          let src = (this.snapshot && this.snapshot.lastVideoSource) || '';
          if (!src) return '';
          for (const rw of catalog.rewrites || []) {
            if (rw.from && src.startsWith(rw.from)) {
              src = (rw.to.startsWith('/') ? location.origin + rw.to : rw.to) + src.slice(rw.from.length);
              break;
            }
          }
          return proxyURL(src);
        };

        let triedFallback = false;
        vid.addEventListener('error', () => {
          const fb = resolveFallbackURL();
          if (!triedFallback && fb && vid.src !== fb) {
            triedFallback = true;
            vid.src = fb;
            vid.load();
            vid.play().then(hideStatus).catch((e) => showTapToPlay(String(e)));
          } else {
            showTapToPlay('Video decode error');
          }
        });

        const startPlay = () => {
          vid.load();
          const pr = vid.play();
          if (pr && typeof pr.then === 'function') pr.then(hideStatus).catch((e) => showTapToPlay(String(e)));
        };

        if (ov.videoUrl.startsWith('/') || ov.videoUrl.startsWith('file://')) {
          const p = ov.videoUrl.replace(/^file:\/\//, '');
          const buf = await this.callWorker('readVfsFile', { path: p });
          if (vid.isConnected) {
            if (buf && buf.byteLength > 0) {
              let blobURL = this.videoBlobCache.get(p);
              if (!blobURL) {
                blobURL = URL.createObjectURL(new Blob([buf], { type: 'video/mp4' }));
                this.videoBlobCache.set(p, blobURL);
              }
              vid.src = blobURL;
              startPlay();
            } else {
              const fb = resolveFallbackURL();
              if (fb) { triedFallback = true; vid.src = fb; startPlay(); }
              else showTapToPlay('VFS video not found');
            }
          }
        } else {
          vid.src = proxyURL(ov.videoUrl);
          startPlay();
        }
      } else {
        const html = ov.webHtml || '';
        const url = ov.webUrl || '';
        if (localWebURL(url)) {
          const ifr = document.createElement('iframe');
          ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
          body.appendChild(ifr);
          this.setInlineWebHTML(ifr, html, url);
        } else if (url && !/^file:/i.test(url) && /\.(png|jpe?g|gif|webp)(\?|$)/i.test(url)) {
          const img = document.createElement('img');
          img.src = proxyURL(url);
          img.alt = 'Preview';
          body.appendChild(img);
        } else if (html) {
          const ifr = document.createElement('iframe');
          ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
          ifr.srcdoc = prepareIframeHTML(html, this.id, false);
          body.appendChild(ifr);
        } else if (url && !/^file:/i.test(url)) {
          const ifr = document.createElement('iframe');
          ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
          ifr.src = proxyURL(url);
          body.appendChild(ifr);
        }
      }
    }

    // ==================== External Navigation Guard & Simulated In-Phone Browser ====================
    requestOpenURL(rawUrl, source = 'webview') {
      const url = String(rawUrl || '').trim();
      if (!url) return;
      // Deduplicate rapid duplicate fire (e.g. window.open + anchor click in 300ms)
      const now = Date.now();
      if (url === this.lastPromptUrl && now - this.lastPromptAt < 400) return;
      this.lastPromptUrl = url;
      this.lastPromptAt = now;

      this.appendLog(`[nav] intercepted openUrl (${source}): ${url}`);

      let host = url;
      try {
        const u = new URL(url);
        host = u.hostname || u.protocol.replace(/:$/, '');
      } catch (_) {}

      this.elNavPrompt.innerHTML = '';
      const box = document.createElement('div');
      box.className = 'dialog-box';

      const title = document.createElement('div');
      title.className = 'dialog-title';
      title.textContent = t('navPromptTitle');
      box.appendChild(title);

      const desc = document.createElement('div');
      desc.className = 'dialog-msg';
      desc.textContent = t('navPromptDesc');
      box.appendChild(desc);

      const card = document.createElement('div');
      card.className = 'nav-url-card';
      card.innerHTML = `
        <div class="nav-url-host">
          <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escapeHtml(host)}</span>
          <span class="nav-src-pill">${escapeHtml(source)}</span>
        </div>
        <div class="nav-url-full"></div>
      `;
      card.querySelector('.nav-url-full').textContent = url;
      box.appendChild(card);

      const actions = document.createElement('div');
      actions.className = 'dialog-actions';

      const btnCancel = document.createElement('button');
      btnCancel.className = 'and-chip';
      btnCancel.dataset.navAction = 'cancel';
      btnCancel.textContent = t('cancel');
      btnCancel.onclick = () => {
        this.elNavPrompt.classList.remove('open');
        this.elNavPrompt.innerHTML = '';
      };

      const btnOpen = document.createElement('button');
      btnOpen.className = 'and-btn';
      btnOpen.dataset.navAction = 'confirm';
      btnOpen.textContent = t('navOpenSim');
      btnOpen.onclick = () => {
        this.elNavPrompt.classList.remove('open');
        this.elNavPrompt.innerHTML = '';
        this.openSimBrowser(url);
      };

      actions.append(btnCancel, btnOpen);
      box.appendChild(actions);
      this.elNavPrompt.appendChild(box);
      this.elNavPrompt.classList.add('open');
    }

    openSimBrowser(url) {
      this.simHistory = [];
      this.simHistIdx = -1;
      this.elSimBrowser.classList.add('open');
      this.loadSimBrowserURL(url, true);
    }

    closeSimBrowser() {
      this.elSimBrowser.classList.remove('open');
      for (const ifr of this.elSimBody.querySelectorAll('iframe')) {
        closeWebViewFramePort(ifr, this);
      }
      this.elSimBody.innerHTML = '';
      this.releaseWebAssets(false);
      this.elSimProgress.classList.remove('loading');
    }

    isStoreLink(u) {
      const low = String(u || '').toLowerCase();
      return (
        low.startsWith('itms-apps://') ||
        low.startsWith('itms-appss://') ||
        low.startsWith('market://') ||
        low.startsWith('intent://') ||
        low.includes('apps.apple.com/') ||
        low.includes('itunes.apple.com/') ||
        low.includes('play.google.com/store')
      );
    }

    renderSimStoreCard(origUrl, finalUrl, note) {
      const target = finalUrl || origUrl;
      const isPlay = /play\.google\.com|market:\/\//i.test(target);
      const isApple = /apps\.apple\.com|itunes\.apple\.com|itms-apps/i.test(target);
      let appId = '';
      const idMatch = target.match(/[?&]id=([^&]+)/i) || target.match(/\/id(\d+)/i);
      if (idMatch) appId = idMatch[1];

      const wrap = document.createElement('div');
      wrap.className = 'sim-store-card';

      const hero = document.createElement('div');
      hero.className = 'sim-store-hero';
      const badge = document.createElement('span');
      badge.className = 'sim-store-badge' + (isPlay ? ' play' : '');
      badge.textContent = isApple ? 'App Store' : (isPlay ? 'Google Play' : 'Web Page');

      const heading = document.createElement('div');
      heading.className = 'sim-store-title';
      heading.textContent = isApple ? t('simStoreTitleIOS') : (isPlay ? t('simStoreTitleAnd') : t('simExternalFallback'));

      const sub = document.createElement('div');
      sub.style.cssText = 'font-size:11.5px;color:#475569;line-height:1.5;';
      sub.textContent = note || t('simBlockedNote');
      hero.append(badge, heading, sub);
      wrap.appendChild(hero);

      const kv = document.createElement('div');
      kv.className = 'sim-store-kv';
      const addRow = (label, val) => {
        if (!val) return;
        const l = document.createElement('div');
        l.className = 'sim-store-kv-label';
        l.textContent = label;
        const v = document.createElement('div');
        v.className = 'sim-store-kv-val';
        v.textContent = val;
        kv.append(l, v);
      };
      addRow(t('simAppId'), appId);
      addRow(t('simFinalUrl'), finalUrl);
      if (origUrl && origUrl !== finalUrl) addRow(t('simClickedUrl'), origUrl);
      wrap.appendChild(kv);

      this.elSimBody.innerHTML = '';
      this.elSimBody.appendChild(wrap);
    }

    async loadSimBrowserURL(url, pushHistory = true) {
      if (!url) return;
      if (pushHistory) {
        this.simHistory = this.simHistory.slice(0, this.simHistIdx + 1);
        this.simHistory.push(url);
        this.simHistIdx = this.simHistory.length - 1;
      }
      this.elSimBack.disabled = this.simHistIdx <= 0;
      this.currentSimUrl = url;
      this.elSimAddr.textContent = url;
      this.elSimProgress.classList.add('loading');

      // Deep links (itms-apps://, market://, intent://) render immediately as simulated Store sheet
      if (!/^https?:\/\//i.test(url)) {
        this.elSimProgress.classList.remove('loading');
        this.renderSimStoreCard(url, url, '');
        return;
      }

      for (const oldIfr of this.elSimBody.querySelectorAll('iframe')) {
        closeWebViewFramePort(oldIfr, this);
      }
      this.elSimBody.innerHTML = `<div style="display:flex;align-items:center;justify-content:center;height:100%;color:#64748b;font-size:12.5px;">${t('simBrowserLoading')}</div>`;
      this.releaseWebAssets(false);

      try {
        if (localWebURL(url)) {
          const ifr = document.createElement('iframe');
          ifr.setAttribute('sandbox', 'allow-scripts allow-forms');
          this.elSimBody.replaceChildren(ifr);
          this.setInlineWebHTML(ifr, '', url, null, true);
          return;
        }
        const resp = await fetch(proxyURL(url), { headers: authHeaders() });
        const finalUrl = resp.headers.get('X-Final-URL') || url;
        const ct = (resp.headers.get('Content-Type') || '').toLowerCase();
        this.currentSimUrl = finalUrl;
        this.elSimAddr.textContent = finalUrl;
        this.appendLog(`[sim-browser] ${resp.status} ${finalUrl} (${ct})`);

        if (this.isStoreLink(finalUrl)) {
          this.renderSimStoreCard(url, finalUrl, '');
        } else if (resp.ok && (ct.includes('text/html') || ct.includes('application/xhtml') || ct === '')) {
          const html = await resp.text();
          const ifr = document.createElement('iframe');
          ifr.setAttribute('sandbox', 'allow-scripts allow-forms');
          ifr.srcdoc = prepareIframeHTML(html, this.id, true, finalUrl);
          this.elSimBody.innerHTML = '';
          this.elSimBody.appendChild(ifr);
        } else {
          this.renderSimStoreCard(url, finalUrl, `HTTP ${resp.status} (${ct || 'unknown'})`);
        }
      } catch (err) {
        this.renderSimStoreCard(url, url, String(err && err.message || err));
      } finally {
        this.elSimProgress.classList.remove('loading');
      }
    }
  }

  function updateEmptyVisibility() {
    const emptyEl = document.getElementById('emptyState');
    if (!emptyEl) return;
    if (window.__wasmanyWM) {
      const anyWin = window.__wasmanyWM.getWindows().some((w) => !w.minimized);
      emptyEl.style.display = anyWin ? 'none' : 'block';
    } else {
      emptyEl.style.display = instances.size === 0 ? 'block' : 'none';
    }
  }

  function addInstance(spec) {
    const inst = new AppInstance(spec);
    window.__wasmanyStudio?.prepareInstance?.(inst);
    instances.set(inst.id, inst);
    document.getElementById('devicesGrid').appendChild(inst.el);
    inst.applyThemeToApp(currentThemeMode());
    if (window.__wasmanyWM) {
      const availH = Math.max(460, window.innerHeight - 86);
      const initH = Math.min(790, availH);
      const initW = Math.min(432, Math.max(330, Math.round(initH * 0.54)));
      window.__wasmanyWM.registerWindow({
        id: 'app-' + inst.id,
        el: inst.el,
        title: inst.displayName || spec.name || 'App',
        platform: spec.platform || 'android',
        width: initW,
        height: initH,
        minWidth: 290,
        minHeight: 360,
        onResize: (_w, _h, reason) => inst.handleWindowResize(reason),
        onMinimize: hidden => { inst.minimized = hidden; inst.syncVisibility(); },
      });
      inst.handleWindowResize('init');
    }
    updateEmptyVisibility();
    if (window.__wasmanyFS) window.__wasmanyFS.notifyAppsChanged();
    inst.start();
    return inst;
  }

  function removeInstance(id) {
    const inst = instances.get(id);
    if (!inst) return;
    inst.teardownWorker();
    if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow('app-' + id);
    inst.el.remove();
    instances.delete(id);
    updateEmptyVisibility();
    if (window.__wasmanyFS) window.__wasmanyFS.notifyAppsChanged();
  }

  function renderCatalogControls() {
    const container = document.getElementById('catalogButtons');
    const emptyActions = document.getElementById('emptyActions');
    if (container) container.innerHTML = '';
    if (emptyActions) emptyActions.innerHTML = '';

    const apps = catalog.apps || [];
    const iosApp = apps.find((a) => a.platform === 'ios');
    const andApp = apps.find((a) => a.platform === 'android');

    if (iosApp && andApp) {
      const mkDual = () => {
        const b = document.createElement('button');
        b.className = 'btn btn-primary';
        b.textContent = t('launchDual');
        b.onclick = () => { addInstance(iosApp); addInstance(andApp); };
        return b;
      };
      if (container) container.appendChild(mkDual());
      if (emptyActions) emptyActions.appendChild(mkDual());
    }

    for (const app of apps) {
      const mkBtn = () => {
        const b = document.createElement('button');
        b.className = 'btn ' + (app.platform === 'ios' ? 'btn-ios' : 'btn-android');
        b.textContent = `+ ${app.label || app.name}`;
        b.onclick = () => addInstance(app);
        return b;
      };
      if (container) container.appendChild(mkBtn());
      if (emptyActions) emptyActions.appendChild(mkBtn());
    }
  }

  async function init() {
    // Route intercepted openUrl & simulated-browser link navigation from sandboxed iframes
    window.addEventListener('message', async (ev) => {
      const data = ev.data;
      if (!data || typeof data !== 'object') return;
      if (data.type === 'wasmany-auth' && (ev.origin === location.origin || (activeBackendOrigin() && ev.origin === activeBackendOrigin()))) {
        if (data.ok && data.token) {
          authToken = data.token;
          try { localStorage.setItem('wasmany_auth_token', authToken); } catch (_) {}
          await refreshAuthStatus();
          broadcastAuthTokenToWorkers();
          const am = document.getElementById('authModal');
          if (am) {
            if (authState.relayAllowed) am.classList.remove('open');
            else openAuthModal(authState.relayReason || t('authRelayDenied'));
          }
        } else if (data.error) {
          openAuthModal(String(data.error));
        }
        return;
      }
      if (data.__wasmanyWVBoot === true && typeof data.token === 'string') {
        const entry = pendingWebViewMounts.get(data.token);
        const port = ev.ports && ev.ports[0];
        if (!entry || !port || ev.source !== entry.frame.contentWindow) return;
        pendingWebViewMounts.delete(data.token);
        delete entry.frame.__wasmanyMountToken;
        if (entry.frame.__wasmanyWVFallback) {
          clearTimeout(entry.frame.__wasmanyWVFallback);
          entry.frame.__wasmanyWVFallback = null;
        }
        if (entry.worker === entry.inst.worker && entry.frame.isConnected) {
          if (data.needsBoot === true) {
            // Guest document was navigated to a real site path (index.html/404.html
            // boot guard). Hand it the guest runtime over the same port, then mount.
            try {
              port.postMessage({
                type: 'boot',
                guestMainSrc: opaqueWebViewGuestMain.toString(),
                localWebURLSrc: localWebURL.toString(),
                installWebXHRSrc: installWebXHR.toString(),
                installWebElementsSrc: installWebElements.toString(),
              });
            } catch (_) {
              try { port.close(); } catch (__) {}
              return;
            }
          }
          entry.inst.bindOpaqueWebViewPort(entry.frame, port, entry.cfg, entry.onMounted);
        } else {
          try { port.close(); } catch (_) {}
        }
        return;
      }
      if (data.type !== 'wasmany:openUrl' && data.type !== 'wasmany:simNav') return;
      if (!ev.source) return;
      let target = null;
      let matchedFrame = null;
      for (const inst of instances.values()) {
        const frames = inst.el.querySelectorAll('iframe');
        for (const f of frames) {
          if (f.contentWindow === ev.source) { target = inst; matchedFrame = f; break; }
        }
        if (target) break;
      }
      if (!target || !matchedFrame) return;
      if (data.type === 'wasmany:simNav' && target.elSimBody && target.elSimBody.contains(matchedFrame)) {
        target.loadSimBrowserURL(data.url, true);
      } else {
        target.requestOpenURL(data.url, data.source || 'webview');
      }
    });

    const btnCopyAll = document.getElementById('btnCopyAllDiag');
    if (btnCopyAll) {
      btnCopyAll.onclick = () => {
        const all = [...instances.values()].map((i) => i.exportDiagnostics()).join('\n\n');
        copyTextWithFeedback(all || 'No running instances', btnCopyAll);
      };
    }

    const btnLangEl = document.getElementById('btnLang');
    if (btnLangEl) {
      btnLangEl.onclick = (e) => {
        e.stopPropagation();
        if (window.__wasmanyI18n && typeof window.__wasmanyI18n.openLangMenu === 'function') {
          window.__wasmanyI18n.openLangMenu(e.currentTarget);
        } else if (window.__wasmanyI18n) {
          window.__wasmanyI18n.cycleLang();
        } else {
          lang = lang === 'zh' ? 'en' : 'zh';
          applyI18n();
          renderBackendUI();
        }
      };
    }
    if (window.__wasmanyI18n) {
      window.__wasmanyI18n.onLangChange((next) => {
        lang = next;
        applyI18n();
        renderBackendUI();
        if (ccOpen) renderControlCenter();
      });
    }

    // Wire OS desktop icons, bottom bar, Launchpad, & /Applications persistent app store
    const bindClick = (id, fn) => { const el = document.getElementById(id); if (el) el.onclick = fn; };
    bindClick('deskIconFiles', () => window.__wasmanyFS && window.__wasmanyFS.openFileManager());
    bindClick('deskIconBrowser', () => window.__wasmanyBrowser && window.__wasmanyBrowser.open());
    bindClick('deskIconTerminal', () => window.__wasmanyTerminal && window.__wasmanyTerminal.open());
    bindClick('deskIconWabo', () => window.__wasmanyAgent && window.__wasmanyAgent.open());
    bindClick('emptyOpenFilesBtn', () => window.__wasmanyFS && window.__wasmanyFS.openFileManager());
    bindClick('deskIconWallpaper', () => window.__wasmanyWM && window.__wasmanyWM.openWallpaperPicker());
    bindClick('emptyOpenWpBtn', () => window.__wasmanyWM && window.__wasmanyWM.openWallpaperPicker());
    bindClick('deskIconInstall', () => openInstallWindow());
    bindClick('deskIconDevices', () => window.__wasmanyHWPanel && window.__wasmanyHWPanel.toggle());
    bindClick('deskIconBackend', () => openBackendModal());
    bindClick('deskIconTailscale', () => window.__wasmanyTailscale && window.__wasmanyTailscale.open());
    bindClick('btnTrayTailscale', () => window.__wasmanyTailscale && window.__wasmanyTailscale.toggle());
    bindClick('deskIconHelp', () => window.__wasmanyHelp && window.__wasmanyHelp.open());
    bindClick('btnThemeToggle', () => window.__wasmanyTheme && window.__wasmanyTheme.toggleTheme());
    bindClick('btnArrangeTile', () => window.__wasmanyWM && window.__wasmanyWM.arrangeTile());
    bindClick('btnArrangeCascade', () => window.__wasmanyWM && window.__wasmanyWM.arrangeCascade());

    if (window.__wasmanyTheme) {
      window.__wasmanyTheme.onThemeChange((mode) => {
        for (const inst of instances.values()) {
          inst.applyThemeToApp(mode);
        }
      });
    }

    function renderAppGlyphInner(app) {
      if (app && app.iconDataUrl) {
        return `<img class="os-app-logo" src="${app.iconDataUrl}" alt="">`;
      }
      return app && app.platform === 'ios' ? IOS_ICON_SVG : ANDROID_ICON_SVG;
    }

    async function downloadAndInstallFromUrl(rawUrl, statusEl, btnEl) {
      const s = String(rawUrl || '').trim();
      let u;
      try {
        u = new URL(s);
        if (u.protocol !== 'http:' && u.protocol !== 'https:') throw new Error('bad protocol');
      } catch (_) {
        if (statusEl) { statusEl.textContent = t('installUrlInvalid'); statusEl.style.color = '#f87171'; }
        return;
      }
      if (btnEl) btnEl.disabled = true;
      if (statusEl) { statusEl.textContent = t('installUrlDownloading'); statusEl.style.color = '#94a3b8'; }
      try {
        const isSameOrigin = u.origin === window.location.origin;
        const relayUrl = isSameOrigin ? '' : apiURL('/api/fetch?url=' + encodeURIComponent(u.toString()));
        const fetchUrl = relayUrl || u.toString();
        const resp = await fetch(fetchUrl, { headers: relayUrl ? authHeaders() : undefined });
        if (!resp.ok) {
          const errTxt = (await resp.text().catch(() => '')).trim();
          throw new Error(`HTTP ${resp.status}${errTxt ? ': ' + errTxt.slice(0, 120) : ''}`);
        }
        const total = parseInt(resp.headers.get('content-length') || '0', 10) || 0;
        let bytes;
        if (resp.body && typeof resp.body.getReader === 'function') {
          const reader = resp.body.getReader();
          const chunks = [];
          let received = 0;
          let lastPaint = 0;
          while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            if (value) {
              chunks.push(value);
              received += value.byteLength;
              const now = performance.now();
              if (statusEl && (now - lastPaint > 120)) {
                lastPaint = now;
                const mb = (received / (1024 * 1024)).toFixed(1);
                const pct = total > 0 ? ` (${Math.min(100, Math.round((received / total) * 100))}%)` : '';
                statusEl.textContent = `${t('installUrlDownloading')} ${mb} MB${pct}`;
              }
            }
          }
          bytes = new Uint8Array(received);
          let off = 0;
          for (const c of chunks) { bytes.set(c, off); off += c.byteLength; }
        } else {
          bytes = new Uint8Array(await resp.arrayBuffer());
        }
        // Infer filename from Content-Disposition, X-Final-URL, or original URL path
        let fname = '';
        const cd = resp.headers.get('content-disposition') || '';
        const mFn = cd.match(/filename\*?=(?:UTF-8''|")?([^";\n]+)/i);
        if (mFn && mFn[1]) {
          try { fname = decodeURIComponent(mFn[1].replace(/^"|"$/g, '').trim()); } catch (_) { fname = mFn[1].trim(); }
        }
        if (!fname) {
          const finalUrl = resp.headers.get('x-final-url') || u.toString();
          try {
            const fu = new URL(finalUrl);
            const seg = fu.pathname.split('/').filter(Boolean).pop() || '';
            fname = decodeURIComponent(seg);
          } catch (_) {}
        }
        if (!fname || !/\.(ipa|apk|apks|xapk|apkm|zip)$/i.test(fname)) {
          const meta = window.__wasmanyFS && window.__wasmanyFS.inspectAPKMetadata
            ? await window.__wasmanyFS.inspectAPKMetadata(bytes) : null;
          const ext = meta && meta.isIOS ? '.ipa' : '.apk';
          fname = (fname ? fname.replace(/[^a-zA-Z0-9._-]/g, '_') : 'downloaded-app') + ext;
        }
        if (statusEl) { statusEl.textContent = t('installUrlDone'); statusEl.style.color = '#34d399'; }
        const file = new File([bytes], fname, { type: 'application/octet-stream' });
        await handleIncomingPackageFiles([file]);
        await renderInstallWindowBody();
      } catch (err) {
        const msg = (err && err.message) || String(err);
        const hint = (!activeBackendOrigin() && /failed to fetch|cors|networkerror/i.test(msg))
          ? t('installUrlCorsHint')
          : msg;
        if (statusEl) { statusEl.textContent = hint; statusEl.style.color = '#f87171'; }
      } finally {
        if (btnEl) btnEl.disabled = false;
      }
    }

    // ---- Standard OS Install App Window (informs formats + drag/drop + choose file + URL download) ----
    let installWinEl = null;
    function fitInstallWindowToContent() {
      if (!installWinEl || !document.body.contains(installWinEl)) return;
      const body = installWinEl.querySelector('[data-inst="body"]');
      const titlebar = installWinEl.querySelector('.os-win-titlebar');
      if (!body) return;
      const maxW = Math.max(380, window.innerWidth - 64);
      const maxH = Math.max(320, window.innerHeight - 96);
      const idealW = Math.min(580, maxW);
      installWinEl.style.width = `${idealW}px`;
      const prevH = installWinEl.style.height;
      installWinEl.style.height = 'auto';
      const neededH = Math.ceil((titlebar ? titlebar.offsetHeight : 38) + body.scrollHeight + 8);
      const finalH = Math.min(maxH, Math.max(320, neededH));
      installWinEl.style.height = `${finalH}px`;
      const curLeft = parseFloat(installWinEl.style.left) || 0;
      const curTop = parseFloat(installWinEl.style.top) || 0;
      if (curLeft + idealW > window.innerWidth - 12) {
        installWinEl.style.left = `${Math.max(16, Math.round((window.innerWidth - idealW) / 2))}px`;
      }
      if (curTop + finalH > window.innerHeight - 56) {
        installWinEl.style.top = `${Math.max(16, Math.round((window.innerHeight - finalH - 52) / 2))}px`;
      }
      void prevH;
    }

    async function renderInstallWindowBody() {
      if (!installWinEl) return;
      const titleEl = installWinEl.querySelector('[data-inst="title"]');
      if (titleEl) titleEl.textContent = t('installWinTitle');
      if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('os-install', t('installWinTitle'), 'tool');
      const body = installWinEl.querySelector('[data-inst="body"]');
      if (!body) return;
      body.innerHTML = `
        <div style="font-size:12.5px;color:#94a3b8;line-height:1.45;">${escapeHtml(t('installDesc'))}</div>
        <div class="os-install-badges">
          <span class="os-install-badge ios">${IOS_ICON_SVG}<span>iOS (.ipa)</span></span>
          <span class="os-install-badge and">${ANDROID_ICON_SVG}<span>Android (.apk / .apks / .xapk)</span></span>
          <span class="os-install-badge local">🔒 Local Wasm</span>
        </div>
        <div class="os-install-dropzone" id="osInstallDropzone">
          <div style="font-size:26px;line-height:1;">📦</div>
          <div style="font-size:13.5px;font-weight:700;">${escapeHtml(t('installDropTitle'))}</div>
          <div style="font-size:11.5px;color:#94a3b8;">${escapeHtml(t('installDropSub'))}</div>
          <div style="display:flex;gap:8px;flex-wrap:wrap;justify-content:center;margin-top:4px;">
            <button class="btn btn-primary btn-sm" id="btnInstallChooseFile">${escapeHtml(t('installPickBtn'))}</button>
            <button class="btn btn-sm" id="btnInstallChooseDir">${escapeHtml(t('installPickDirBtn'))}</button>
          </div>
        </div>
        <div class="os-install-url-box">
          <label for="installUrlInput" style="font-size:11.5px;font-weight:600;color:#94a3b8;">${escapeHtml(t('installUrlLabel'))}</label>
          <div style="display:flex;gap:6px;margin-top:5px;">
            <input id="installUrlInput" class="ts-input" type="url" style="flex:1;min-width:0;" placeholder="${escapeHtml(t('installUrlPlaceholder'))}" />
            <button class="btn btn-primary btn-sm" id="btnInstallFromUrl" style="white-space:nowrap;">${escapeHtml(t('installUrlBtn'))}</button>
          </div>
          <div id="installUrlStatus" style="font-size:11.5px;min-height:14px;margin-top:4px;color:#94a3b8;"></div>
        </div>
      `;
      const pickBtn = body.querySelector('#btnInstallChooseFile');
      if (pickBtn) pickBtn.onclick = () => document.getElementById('fileInput')?.click();
      const pickDirBtn = body.querySelector('#btnInstallChooseDir');
      if (pickDirBtn) pickDirBtn.onclick = () => document.getElementById('dirInput')?.click();
      const urlInp = body.querySelector('#installUrlInput');
      const urlBtn = body.querySelector('#btnInstallFromUrl');
      const urlStatus = body.querySelector('#installUrlStatus');
      if (urlBtn && urlInp) {
        const triggerUrl = () => downloadAndInstallFromUrl(urlInp.value, urlStatus, urlBtn);
        urlBtn.onclick = triggerUrl;
        urlInp.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); triggerUrl(); } });
      }
      const dz = body.querySelector('#osInstallDropzone');
      if (dz) {
        dz.addEventListener('dragover', (e) => { e.preventDefault(); e.stopPropagation(); dz.classList.add('over'); });
        dz.addEventListener('dragleave', () => dz.classList.remove('over'));
        dz.addEventListener('drop', async (e) => {
          e.preventDefault();
          e.stopPropagation();
          dz.classList.remove('over');
          document.body.classList.remove('drag-active');
          const files = await extractDroppedFiles(e.dataTransfer);
          const handler = (window.__wasmanyStudio && window.__wasmanyStudio.handleIncomingPackageFiles) || handleIncomingPackageFiles;
          await handler(files);
        });
      }
      requestAnimationFrame(() => fitInstallWindowToContent());
    }

    function openInstallWindow() {
      if (installWinEl && document.body.contains(installWinEl)) {
        installWinEl.style.display = 'flex';
        if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('os-install');
        renderInstallWindowBody();
        return;
      }
      const grid = document.getElementById('devicesGrid');
      if (!grid) return;
      const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
      const el = document.createElement('div');
      el.className = 'os-window os-tool-window os-install-window';
      el.id = 'osInstallWindow';
      el.innerHTML = `
        <div class="os-win-titlebar" data-drag-handle="1">
          <div class="os-win-title-group">
            <span>📲</span>
            <span class="os-win-title" data-inst="title"></span>
          </div>
          <div class="os-win-controls">
            <button class="os-win-btn" data-inst-win="min" title="Minimize">${icons.min}</button>
            <button class="os-win-btn" data-inst-win="max" title="Maximize">${icons.max}</button>
            <button class="os-win-btn os-win-btn-close" data-inst-win="close" title="Close">${icons.close}</button>
          </div>
        </div>
        <div class="os-tool-body" data-inst="body" style="display:flex;flex-direction:column;gap:12px;"></div>
      `;
      grid.appendChild(el);
      installWinEl = el;
      const closeInst = () => {
        if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow('os-install');
        el.remove();
        installWinEl = null;
      };
      el.querySelector('[data-inst-win="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-install');
      el.querySelector('[data-inst-win="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-install');
      el.querySelector('[data-inst-win="close"]').onclick = closeInst;

      const w = Math.min(580, Math.max(400, window.innerWidth - 64));
      const h = Math.min(420, Math.max(340, window.innerHeight - 96));
      if (window.__wasmanyWM) {
        window.__wasmanyWM.registerWindow({
          id: 'os-install',
          el,
          title: t('installWinTitle'),
          platform: 'tool',
          width: w,
          height: h,
          minWidth: 380,
          minHeight: 340,
          x: Math.max(116, Math.round((window.innerWidth - w) / 2)),
          y: Math.max(24, Math.round((window.innerHeight - h - 52) / 2)),
        });
      }
      renderInstallWindowBody();
    }

    // ---- Duplicate Upload / Clone Modal ----
    function promptCloneOrOpen(existingApp, suggestedCloneName, hash) {
      return new Promise((resolve) => {
        const modal = document.getElementById('cloneModal');
        const titleEl = document.getElementById('cloneModalTitle');
        const descEl = document.getElementById('cloneModalDesc');
        const lblEl = document.getElementById('cloneNameLabel');
        const inpEl = document.getElementById('cloneNameInput');
        const btnOrig = document.getElementById('btnCloneOpenOrig');
        const btnClone = document.getElementById('btnCloneCreate');
        const btnClose = document.getElementById('btnCloseClone');
        if (!modal) return resolve({ action: 'open', app: existingApp });

        titleEl.textContent = t('cloneTitle');
        descEl.textContent = t('cloneDesc')
          .replace('{name}', existingApp.name)
          .replace('{hash}', (hash || '').slice(0, 12));
        lblEl.textContent = t('cloneNameLabel');
        inpEl.value = suggestedCloneName;
        btnOrig.textContent = t('cloneOpenOrig');
        btnClone.textContent = t('cloneCreate');

        const finish = (res) => {
          modal.classList.remove('open');
          btnOrig.onclick = null;
          btnClone.onclick = null;
          btnClose.onclick = null;
          resolve(res);
        };
        btnOrig.onclick = () => finish({ action: 'open', app: existingApp });
        btnClone.onclick = () => finish({ action: 'clone', name: (inpEl.value || suggestedCloneName).trim() || suggestedCloneName });
        btnClose.onclick = () => finish({ action: 'cancel' });
        modal.classList.add('open');
        inpEl.focus();
        inpEl.select();
      });
    }

    const pendingLaunches = new Map();
    async function launchInstalledApp(meta) {
      if (!meta || !window.__wasmanyFS) return null;
      // If already running from this exact appDir, focus it!
      for (const inst of instances.values()) {
        if (inst.spec && inst.spec.appDir && inst.spec.appDir === meta.appDir) {
          if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('app-' + inst.id);
          return inst;
        }
      }
      // Share the package read and the resulting Worker across rapid clicks.
      const key = meta.id || meta.appDir;
      if (pendingLaunches.has(key)) return pendingLaunches.get(key);
      const launch = loadAndLaunch(meta.appDir);
      pendingLaunches.set(key, launch);
      try {
        return await launch;
      } finally {
        pendingLaunches.delete(key);
      }
    }

    async function loadAndLaunch(appDir) {
      const loaded = await window.__wasmanyFS.loadInstalledAppBytes(appDir);
      if (!loaded) return null;
      return addInstance({
        name: loaded.meta.originalName || loaded.meta.name,
        displayName: loaded.meta.name,
        platform: loaded.meta.platform,
        bundleId: loaded.meta.bundleId || '',
        hash: loaded.meta.hash || '',
        appDir: loaded.meta.appDir,
        installationId: loaded.meta.id,
        isClone: !!loaded.meta.isClone,
        userRenamed: !!loaded.meta.userRenamed,
        bytes: loaded.bytes,
        splits: loaded.splits || [],
      });
    }

    async function extractDroppedFiles(dt) {
      if (!dt) return [];
      const out = [];
      const readEntry = (entry, parentFolder = '') => new Promise((resolve) => {
        if (!entry) return resolve();
        if (entry.isFile) {
          entry.file((f) => {
            if (parentFolder && !f.__parentFolder) f.__parentFolder = parentFolder;
            out.push(f);
            resolve();
          }, () => resolve());
        } else if (entry.isDirectory) {
          const rootFolder = parentFolder || entry.name;
          const reader = entry.createReader();
          const all = [];
          const step = () => {
            reader.readEntries(async (batch) => {
              if (!batch || !batch.length) {
                for (const ch of all) await readEntry(ch, rootFolder);
                return resolve();
              }
              all.push(...batch);
              step();
            }, () => resolve());
          };
          step();
        } else {
          resolve();
        }
      });
      if (dt.items && dt.items.length && typeof dt.items[0].webkitGetAsEntry === 'function') {
        const entries = [];
        for (const it of Array.from(dt.items)) {
          const ent = it.webkitGetAsEntry();
          if (ent) entries.push(ent);
        }
        if (entries.length) {
          for (const ent of entries) await readEntry(ent, '');
          return out;
        }
      }
      return Array.from(dt.files || []);
    }

    function deriveFriendlyBundleName(file, pkg) {
      const folder = file.__parentFolder || (file.webkitRelativePath ? file.webkitRelativePath.split('/')[0] : '');
      const base = window.__wasmanyFS ? window.__wasmanyFS.deriveDisplayName(file.name) : file.name;
      const isGenericBase = /^base(\.apk)?$/i.test(base);
      if (isGenericBase && folder && !/^base$/i.test(folder)) return folder;
      if (isGenericBase && pkg) {
        const parts = pkg.split('.').filter((p) => p && p !== 'com' && p !== 'org' && p !== 'net' && p !== 'android' && p !== 'app' && p !== 'mobile');
        if (parts.length) return parts[0];
      }
      return base;
    }

    async function handleIncomingPackageFiles(rawFiles, opts = {}) {
      const files = Array.from(rawFiles || []).filter((f) => {
        const l = (f && f.name ? f.name : '').toLowerCase();
        return l.endsWith('.ipa') || l.endsWith('.apk') || l.endsWith('.apks') || l.endsWith('.xapk') || l.endsWith('.apkm');
      });
      if (!files.length) return [];

      // Fast path when FS isn't ready
      if (!window.__wasmanyFS || typeof window.__wasmanyFS.inspectAPKMetadata !== 'function') {
        const res = [];
        for (const f of files) res.push(await handleIncomingPackageFile(f, opts));
        return res;
      }

      // Inspect every incoming package so Android Split APKs sharing the same package name
      // (e.g. base.apk + split_config.arm64_v8a.apk + split_config.zh.apk) install as ONE app!
      const items = [];
      for (const file of files) {
        const lower = file.name.toLowerCase();
        const bytes = new Uint8Array(await file.arrayBuffer());
        const meta = await window.__wasmanyFS.inspectAPKMetadata(bytes);
        const isIOS = lower.endsWith('.ipa') || meta.isIOS;
        const isSplit = !isIOS && !meta.isBundle && (Boolean(meta.split) || (!meta.hasDex && /^(split_|config\.)/i.test(lower)));
        items.push({ file, bytes, meta, isIOS, isSplit });
      }

      const results = [];
      // Separate iOS & single-archive bundles (.apks/.xapk) from raw .apk files
      const apkItems = [];
      for (const it of items) {
        if (it.isIOS || it.meta.isBundle) {
          results.push(await installSingleOrSplitGroup({
            baseFile: it.file,
            baseBytes: it.bytes,
            platform: it.isIOS ? 'ios' : 'android',
            bundleId: it.meta.pkg || '',
            splits: [],
          }, opts));
        } else {
          apkItems.push(it);
        }
      }

      // Group raw .apk files by Android package name (falling back to folder/batch group if manifest unreadable)
      const groups = new Map();
      for (const it of apkItems) {
        const folder = it.file.__parentFolder || (it.file.webkitRelativePath ? it.file.webkitRelativePath.split('/')[0] : '');
        const key = it.meta.pkg ? ('pkg:' + it.meta.pkg) : (folder ? ('dir:' + folder) : 'batch:default');
        if (!groups.has(key)) groups.set(key, { bases: [], splits: [], pkg: it.meta.pkg || '' });
        const g = groups.get(key);
        if (!g.pkg && it.meta.pkg) g.pkg = it.meta.pkg;
        if (it.isSplit) g.splits.push(it);
        else g.bases.push(it);
      }

      for (const g of groups.values()) {
        if (g.bases.length > 0) {
          // Install primary base APK with all sibling split_config.*.apk attached as ONE single app!
          const primary = g.bases.find((b) => /^base\.apk$/i.test(b.file.name)) || g.bases[0];
          const extraSplits = [
            ...g.bases.filter((b) => b !== primary),
            ...g.splits,
          ].map((s) => ({ name: s.file.name, bytes: s.bytes }));
          results.push(await installSingleOrSplitGroup({
            baseFile: primary.file,
            baseBytes: primary.bytes,
            platform: 'android',
            bundleId: g.pkg || primary.meta.pkg || '',
            splits: extraSplits,
          }, opts));
        } else if (g.splits.length > 0) {
          // Split APK(s) dropped without base.apk: merge into existing installed app if package matches!
          const existing = g.pkg ? await window.__wasmanyFS.findAppsByBundleId(g.pkg) : [];
          if (existing.length > 0) {
            const target = existing[0];
            const splitPayload = g.splits.map((s) => ({ name: s.file.name, bytes: s.bytes }));
            results.push(await mergeAndRestart(target, splitPayload));
          } else {
            const names = g.splits.map((s) => s.file.name).join(', ');
            alert(
              lang === 'zh'
                ? `检测到 Android Split 分包（${names}${g.pkg ? ' · ' + g.pkg : ''}），缺少主包 base.apk。\n\n请同时多选 base.apk 与所有 split_config.*.apk，或直接拖入包含它们的整个文件夹。`
                : `Detected Android Split APK(s) (${names}${g.pkg ? ' · ' + g.pkg : ''}) without base.apk.\n\nPlease select base.apk together with all split_config.*.apk files, or drag the entire folder.`
            );
          }
        }
      }
      return results;
    }

    async function mergeAndRestart(meta, splits) {
      const updated = await window.__wasmanyFS.mergeSplitsIntoApp(meta.appDir, splits);
      if (!updated) return null;
      // Reload the complete set from storage, including previously installed splits.
      const pending = pendingLaunches.get(meta.id || meta.appDir);
      if (pending) await pending;
      for (const inst of instances.values()) {
        if (inst.spec.appDir === updated.appDir) removeInstance(inst.id);
      }
      return launchInstalledApp(updated);
    }

    async function installSingleOrSplitGroup({ baseFile, baseBytes, platform, bundleId, splits }, opts = {}) {
      const hash = await window.__wasmanyFS.sha256Hex(baseBytes);
      const matches = await window.__wasmanyFS.findAppsByHash(hash);
      if (matches.length > 0) {
        const orig = matches[0];
        if (splits && splits.length > 0) {
          return mergeAndRestart(orig, splits);
        }
        const nextClone = await window.__wasmanyFS.nextCloneName(orig.name);
        const choice = opts.autoAction
          ? { action: opts.autoAction, app: orig, name: opts.cloneName || nextClone.name }
          : await promptCloneOrOpen(orig, nextClone.name, hash);
        if (!choice || choice.action === 'cancel') return null;
        if (choice.action === 'open') {
          return launchInstalledApp(orig);
        }
        const cloneMeta = await window.__wasmanyFS.installApp({
          name: choice.name || nextClone.name,
          originalName: baseFile.name,
          platform,
          bundleId: orig.bundleId || bundleId || '',
          hash,
          bytes: baseBytes,
          splits,
          isClone: true,
          cloneIndex: nextClone.cloneIndex,
        });
        return launchInstalledApp(cloneMeta);
      }
      const meta = await window.__wasmanyFS.installApp({
        name: deriveFriendlyBundleName(baseFile, bundleId),
        originalName: baseFile.name,
        platform,
        bundleId: bundleId || '',
        hash,
        bytes: baseBytes,
        splits,
      });
      return launchInstalledApp(meta);
    }

    async function handleIncomingPackageFile(file, opts = {}) {
      const res = await handleIncomingPackageFiles([file], opts);
      return res[0] || null;
    }

    // ---- Render Installed /Applications on Desktop & macOS Launchpad ----
    let launchpadOpen = false;
    function setLaunchpadOpen(open) {
      launchpadOpen = !!open;
      const el = document.getElementById('osLaunchpad');
      const btn = document.getElementById('btnOsLauncher');
      if (el) el.style.display = launchpadOpen ? 'flex' : 'none';
      if (btn) btn.classList.toggle('active', launchpadOpen);
      if (launchpadOpen) {
        renderLaunchpad();
        const s = document.getElementById('osLpSearch');
        if (s) { s.value = ''; s.placeholder = t('lpSearchPh'); s.focus(); }
      }
    }

    async function promptRenameInstalledApp(app) {
      if (!app || !window.__wasmanyFS) return;
      const next = prompt(t('renamePrompt'), app.name);
      if (!next || !next.trim() || next.trim() === app.name) return;
      try {
        const oldDir = app.appDir;
        const updated = await window.__wasmanyFS.renameInstalledApp(oldDir, next.trim(), true);
        if (updated) {
          for (const inst of instances.values()) {
            if (inst.spec && inst.spec.appDir === oldDir) {
              inst.spec.appDir = updated.appDir;
              inst.spec.displayName = updated.name;
              inst.spec.userRenamed = true;
              inst.displayName = updated.name;
              inst.elTitle.textContent = updated.name;
              if (window.__wasmanyWM) window.__wasmanyWM.updateWindowTitle('app-' + inst.id, updated.name, inst.platform);
            }
          }
        }
      } catch (e) {
        alert((e && e.message) || String(e));
      }
    }

    // ---- App Context Menu (Right-click & Long-press) + App Details Modal ----
    let appCtxMenuEl = null;
    function closeAppContextMenu() {
      if (appCtxMenuEl) { appCtxMenuEl.remove(); appCtxMenuEl = null; }
    }
    document.addEventListener('pointerdown', (ev) => {
      if (appCtxMenuEl && !appCtxMenuEl.contains(ev.target)) closeAppContextMenu();
    }, true);
    window.addEventListener('keydown', (ev) => { if (ev.key === 'Escape') closeAppContextMenu(); });

    function openAppInfoModal(app) {
      if (!app) return;
      const old = document.getElementById('osAppInfoModal');
      if (old) old.remove();
      const backdrop = document.createElement('div');
      backdrop.className = 'os-modal-backdrop';
      backdrop.id = 'osAppInfoModal';
      const isIOS = app.platform === 'ios';
      const sizeStr = app.size ? (app.size > 1048576 ? (app.size / 1048576).toFixed(2) + ' MB' : Math.round(app.size / 1024) + ' KB') : '—';
      const splitsCnt = Array.isArray(app.splits) ? app.splits.length : 0;
      backdrop.innerHTML = `
        <div class="os-app-info-card">
          <div class="os-app-info-hdr">
            <div class="os-desk-glyph ${isIOS ? 'app-glyph-ios' : 'app-glyph-android'}${app.iconDataUrl ? ' has-logo' : ''}" style="width:44px;height:44px;flex-shrink:0;">${renderAppGlyphInner(app)}</div>
            <div style="min-width:0;flex:1;">
              <div style="font-size:15px;font-weight:700;">${escapeHtml(app.name)}</div>
              <div style="font-size:12px;color:var(--muted);font-family:var(--mono);word-break:break-all;">${escapeHtml(app.bundleId || '(unknown)')}</div>
            </div>
            <button class="os-win-btn os-win-btn-close" data-info-act="close">&times;</button>
          </div>
          <div class="os-app-info-grid">
            <div><span>Platform</span><strong>${isIOS ? 'iOS (.ipa)' : 'Android (.apk)'}${splitsCnt ? ` (+${splitsCnt} splits)` : ''}</strong></div>
            <div><span>Size</span><strong>${escapeHtml(sizeStr)}</strong></div>
            <div><span>SHA-256</span><strong style="font-family:var(--mono);font-size:11px;">${escapeHtml(app.hash ? app.hash.slice(0, 16) + '…' : '—')}</strong></div>
            <div><span>Path</span><strong style="font-family:var(--mono);font-size:11px;word-break:break-all;">${escapeHtml(app.appDir || '—')}</strong></div>
          </div>
          <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:12px;">
            <button class="btn btn-sm" data-info-act="rename">${escapeHtml(t('appCtxRename'))}</button>
            <button class="btn btn-sm btn-danger" data-info-act="delete">${escapeHtml(t('appCtxDelete'))}</button>
            <button class="btn btn-sm btn-primary" data-info-act="open">${escapeHtml(t('appCtxOpen'))}</button>
          </div>
        </div>
      `;
      document.body.appendChild(backdrop);
      backdrop.onclick = (e) => { if (e.target === backdrop) backdrop.remove(); };
      backdrop.querySelector('[data-info-act="close"]').onclick = () => backdrop.remove();
      backdrop.querySelector('[data-info-act="open"]').onclick = () => { backdrop.remove(); launchInstalledApp(app); };
      backdrop.querySelector('[data-info-act="rename"]').onclick = () => { backdrop.remove(); promptRenameInstalledApp(app); };
      backdrop.querySelector('[data-info-act="delete"]').onclick = async () => {
        if (confirm(t('uninstallConfirm').replace('{name}', app.name))) {
          backdrop.remove();
          await window.__wasmanyFS.uninstallApp(app.appDir);
        }
      };
    }

    function openAppContextMenu(app, clientX, clientY, opts) {
      closeAppContextMenu();
      const menu = document.createElement('div');
      menu.className = 'os-ctx-menu os-app-ctx-menu';
      const mkItem = (icon, label, fn, danger = false) => {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'os-ctx-item' + (danger ? ' danger' : '');
        b.innerHTML = `<span class="os-ctx-ico">${icon}</span><span>${escapeHtml(label)}</span>`;
        b.onclick = (e) => { e.stopPropagation(); closeAppContextMenu(); fn(); };
        return b;
      };
      const sep = () => { const d = document.createElement('div'); d.className = 'os-ctx-sep'; return d; };
      menu.append(
        mkItem('▶', t('appCtxOpen'), () => { if (opts && opts.fromLaunchpad) setLaunchpadOpen(false); launchInstalledApp(app); }),
        mkItem('ℹ️', t('appCtxInfo'), () => { if (opts && opts.fromLaunchpad) setLaunchpadOpen(false); openAppInfoModal(app); }),
        sep(),
        mkItem('✏️', t('appCtxRename'), () => promptRenameInstalledApp(app)),
        mkItem('🗑', t('appCtxDelete'), async () => {
          if (confirm(t('uninstallConfirm').replace('{name}', app.name))) {
            await window.__wasmanyFS.uninstallApp(app.appDir);
          }
        }, true),
      );
      document.body.appendChild(menu);
      const r = menu.getBoundingClientRect();
      const x = Math.min(Math.max(8, clientX), Math.max(8, window.innerWidth - r.width - 8));
      const y = Math.min(Math.max(8, clientY), Math.max(8, window.innerHeight - r.height - 54));
      menu.style.left = x + 'px';
      menu.style.top = y + 'px';
      appCtxMenuEl = menu;
    }

    function bindAppContextTrigger(el, app, opts) {
      el.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        openAppContextMenu(app, e.clientX, e.clientY, opts);
      });
      let lpTimer = 0;
      let startX = 0;
      let startY = 0;
      let triggeredLongPress = false;
      const clearLP = () => { if (lpTimer) { clearTimeout(lpTimer); lpTimer = 0; } };
      el.addEventListener('pointerdown', (e) => {
        if (e.button === 2) return;
        triggeredLongPress = false;
        startX = e.clientX;
        startY = e.clientY;
        clearLP();
        lpTimer = setTimeout(() => {
          lpTimer = 0;
          triggeredLongPress = true;
          openAppContextMenu(app, startX, startY, opts);
        }, 520);
      });
      el.addEventListener('pointermove', (e) => {
        if (lpTimer && Math.hypot(e.clientX - startX, e.clientY - startY) > 8) clearLP();
      });
      el.addEventListener('pointerup', clearLP);
      el.addEventListener('pointercancel', clearLP);
      el.addEventListener('click', (e) => {
        if (triggeredLongPress) {
          e.preventDefault();
          e.stopImmediatePropagation();
          triggeredLongPress = false;
        }
      }, true);
    }

    async function renderDesktopInstalledApps() {
      const container = document.getElementById('osDesktopApps');
      if (!container || !window.__wasmanyFS) return;
      const apps = await window.__wasmanyFS.listInstalledApps();
      container.innerHTML = '';
      for (const app of apps) {
        const wrap = document.createElement('div');
        wrap.className = 'os-desk-app-wrap';
        wrap.dataset.iconId = 'app:' + app.appDir;
        const btn = document.createElement('button');
        btn.className = 'os-desk-icon os-desk-app-icon';
        btn.title = app.bundleId ? `${app.name}\n${app.bundleId}` : app.name;
        const isIOS = app.platform === 'ios';
        btn.innerHTML = `
          <div class="os-desk-glyph ${isIOS ? 'app-glyph-ios' : 'app-glyph-android'}${app.iconDataUrl ? ' has-logo' : ''}">${renderAppGlyphInner(app)}</div>
          <span>${escapeHtml(app.name)}</span>
        `;
        if (!app.iconDataUrl && !app.iconChecked && window.__wasmanyFS && window.__wasmanyFS.ensureAppIcon) {
          window.__wasmanyFS.ensureAppIcon(app).catch(() => {});
        }
        btn.onclick = () => launchInstalledApp(app);
        bindAppContextTrigger(wrap, app, { fromLaunchpad: false });
        wrap.append(btn);
        container.appendChild(wrap);
      }
      if (window.__wasmanyWM && typeof window.__wasmanyWM.layoutDesktopIcons === 'function') {
        window.__wasmanyWM.layoutDesktopIcons(false);
      }
    }

    async function renderLaunchpad() {
      const appsGrid = document.getElementById('osLpAppsGrid');
      const quickGrid = document.getElementById('osLpQuickGrid');
      const searchEl = document.getElementById('osLpSearch');
      if (!appsGrid || !quickGrid) return;
      const q = (searchEl ? searchEl.value : '').trim().toLowerCase();
      const apps = window.__wasmanyFS ? await window.__wasmanyFS.listInstalledApps() : [];
      const filteredApps = apps.filter((a) => !q || a.name.toLowerCase().includes(q) || (a.bundleId || '').toLowerCase().includes(q));

      appsGrid.innerHTML = '';
      if (filteredApps.length === 0) {
        const empty = document.createElement('div');
        empty.className = 'os-lp-empty';
        empty.textContent = t('lpNoApps');
        appsGrid.appendChild(empty);
      } else {
        for (const app of filteredApps) {
          const card = document.createElement('div');
          card.className = 'os-lp-app';
          const isIOS = app.platform === 'ios';
          card.innerHTML = `
            <div class="os-lp-app-tile ${isIOS ? 'app-glyph-ios' : 'app-glyph-android'}${app.iconDataUrl ? ' has-logo' : ''}">${renderAppGlyphInner(app)}</div>
            <div class="os-lp-app-name" title="${escapeHtml(app.bundleId || app.name)}">${escapeHtml(app.name)}</div>
            <div class="os-lp-app-sub">${escapeHtml(app.bundleId || (app.hash ? app.hash.slice(0, 8) : ''))}</div>
          `;
          card.onclick = () => { setLaunchpadOpen(false); launchInstalledApp(app); };
          bindAppContextTrigger(card, app, { fromLaunchpad: true });
          appsGrid.appendChild(card);
        }
      }

      const quickItems = [
        { glyph: '📲', label: t('desktopInstall'), fn: () => { setLaunchpadOpen(false); openInstallWindow(); } },
        { glyph: '📁', label: t('desktopFiles'), fn: () => { setLaunchpadOpen(false); window.__wasmanyFS && window.__wasmanyFS.openFileManager(); } },
        { glyph: '🧭', label: t('desktopBrowser'), fn: () => { setLaunchpadOpen(false); window.__wasmanyBrowser && window.__wasmanyBrowser.open(); } },
        { glyph: '>_', label: t('desktopTerminal'), fn: () => { setLaunchpadOpen(false); window.__wasmanyTerminal && window.__wasmanyTerminal.open(); } },
        { glyph: '🤖', label: t('desktopWabo'), fn: () => { setLaunchpadOpen(false); window.__wasmanyAgent && window.__wasmanyAgent.open(); } },
        { glyph: '🎛', label: t('desktopDevices'), fn: () => { setLaunchpadOpen(false); window.__wasmanyHWPanel && window.__wasmanyHWPanel.open(); } },
        { glyph: '🔗', label: t('desktopTailscale'), fn: () => { setLaunchpadOpen(false); window.__wasmanyTailscale && window.__wasmanyTailscale.open(); } },
        { glyph: '🌐', label: t('lpBackend'), fn: () => { setLaunchpadOpen(false); openBackendModal(); } },
        { glyph: '🖼', label: t('desktopWallpaper'), fn: () => { setLaunchpadOpen(false); window.__wasmanyWM && window.__wasmanyWM.openWallpaperPicker(); } },
        { glyph: currentThemeMode() === 'light' ? '🌙' : '☀️', label: t('lpTheme'), fn: () => { window.__wasmanyTheme && window.__wasmanyTheme.toggleTheme(); renderLaunchpad(); } },
        { glyph: '❓', label: t('desktopHelp'), fn: () => { setLaunchpadOpen(false); window.__wasmanyHelp && window.__wasmanyHelp.open(); } },
        { glyph: '⊞', label: t('arrangeTile'), fn: () => { setLaunchpadOpen(false); window.__wasmanyWM && window.__wasmanyWM.arrangeTile(); } },
        { glyph: '❐', label: t('arrangeCascade'), fn: () => { setLaunchpadOpen(false); window.__wasmanyWM && window.__wasmanyWM.arrangeCascade(); } },
        { glyph: '📋', label: t('lpCopyDiag'), fn: (btnEl) => {
          const all = [...instances.values()].map((i) => i.exportDiagnostics()).join('\n\n');
          copyTextWithFeedback(all || 'No running instances', btnEl);
        } },
        { glyph: '🌍', label: t('lpLang'), fn: () => {
          if (window.__wasmanyI18n && typeof window.__wasmanyI18n.cycleLang === 'function') {
            window.__wasmanyI18n.cycleLang();
          } else if (window.__wasmanyI18n) {
            window.__wasmanyI18n.setLang(lang === 'zh' ? 'en' : 'zh');
          }
          renderLaunchpad();
        } },
      ];
      quickGrid.innerHTML = '';
      for (const item of quickItems) {
        if (q && !item.label.toLowerCase().includes(q)) continue;
        const b = document.createElement('button');
        b.className = 'os-lp-quick-btn';
        b.innerHTML = `<span>${item.glyph}</span><span>${escapeHtml(item.label)}</span>`;
        b.onclick = () => item.fn(b);
        quickGrid.appendChild(b);
      }
    }

    bindClick('btnOsLauncher', () => setLaunchpadOpen(!launchpadOpen));
    bindClick('btnCloseLaunchpad', () => setLaunchpadOpen(false));
    const lpBackdrop = document.getElementById('osLaunchpad');
    if (lpBackdrop) {
      lpBackdrop.addEventListener('click', (ev) => {
        if (ev.target === lpBackdrop) setLaunchpadOpen(false);
      });
    }
    const lpSearch = document.getElementById('osLpSearch');
    if (lpSearch) lpSearch.addEventListener('input', () => renderLaunchpad());
    window.addEventListener('keydown', (ev) => {
      if (ev.key === 'Escape' && launchpadOpen) setLaunchpadOpen(false);
    });

    if (window.__wasmanyFS) {
      window.__wasmanyFS.onInstalledAppsChange(() => {
        renderDesktopInstalledApps();
        if (launchpadOpen) renderLaunchpad();
        if (installWinEl) renderInstallWindowBody();
      });
      renderDesktopInstalledApps();
    }
    if (window.__wasmanyI18n) {
      window.__wasmanyI18n.onLangChange(() => {
        renderDesktopInstalledApps();
        if (launchpadOpen) renderLaunchpad();
        if (installWinEl) renderInstallWindowBody();
      });
    }

    window.__wasmanyStudio.handleIncomingPackageFile = handleIncomingPackageFile;
    window.__wasmanyStudio.handleIncomingPackageFiles = handleIncomingPackageFiles;
    window.__wasmanyStudio.launchInstalledApp = launchInstalledApp;
    window.__wasmanyStudio.setLaunchpadOpen = setLaunchpadOpen;
    window.__wasmanyStudio.apiURL = apiURL;
    window.__wasmanyStudio.hasBackend = () => Boolean(activeBackendOrigin());
    window.__wasmanyStudio.getBackendMode = () => backendState.mode;
    window.__wasmanyStudio.authHeaders = authHeaders;
    window.__wasmanyStudio.openBackendModal = openBackendModal;
    window.__wasmanyStudio.openInstallWindow = openInstallWindow;

    const beDocLink = document.getElementById('backendDocLink');
    if (beDocLink) {
      beDocLink.onclick = (e) => {
        if (window.__wasmanyBrowser && window.__wasmanyBrowser.hasBackend && window.__wasmanyBrowser.hasBackend()) {
          e.preventDefault();
          window.__wasmanyBrowser.open(beDocLink.href);
        }
      };
    }

    // ---- Bottom-Right Control Center (Clock, Calendar, Theme, Language, Network, Tailscale, Version) ----
    let ccOpen = false;
    let ccCalYear = new Date().getFullYear();
    let ccCalMonth = new Date().getMonth();
    let ccClockTimer = 0;

    function buildCalendarGridHtml(year, month) {
      const today = new Date();
      const firstDay = new Date(year, month, 1).getDay();
      const daysInMonth = new Date(year, month + 1, 0).getDate();
      const wkLabels = lang === 'zh'
        ? ['日', '一', '二', '三', '四', '五', '六']
        : ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'];
      const cells = wkLabels.map((w) => `<div class="os-cc-cal-wk">${w}</div>`);
      for (let i = 0; i < firstDay; i++) cells.push('<div class="os-cc-cal-day empty"></div>');
      for (let d = 1; d <= daysInMonth; d++) {
        const isToday = d === today.getDate() && month === today.getMonth() && year === today.getFullYear();
        cells.push(`<div class="os-cc-cal-day${isToday ? ' today' : ''}">${d}</div>`);
      }
      return cells.join('');
    }

    function renderControlCenter() {
      const pop = document.getElementById('osControlCenter');
      if (!pop) return;
      const now = new Date();
      const timeStr = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}:${String(now.getSeconds()).padStart(2, '0')}`;
      const dateStr = now.toLocaleDateString(lang === 'zh' ? 'zh-CN' : (lang === 'fr' ? 'fr-FR' : (lang === 'es' ? 'es-ES' : (lang === 'ru' ? 'ru-RU' : 'en-US'))), {
        year: 'numeric', month: 'long', day: 'numeric', weekday: 'short',
      });
      const calTitle = `${ccCalYear}-${String(ccCalMonth + 1).padStart(2, '0')}`;
      const isLight = currentThemeMode() === 'light';
      const netOnline = backendState.mode !== 'offline' && Boolean(activeBackendOrigin());
      const tsStatus = (window.__wasmanyTailscale && window.__wasmanyTailscale.getStatus) ? window.__wasmanyTailscale.getStatus() : { state: 'disconnected' };
      const tsConnected = tsStatus.state === 'connected';
      const tsSub = tsConnected ? (tsStatus.selfIp || t('ccConnected')) : t('ccDisconnected');
      const bInfo = window.__WASMANY_BUILD__ || {};
      const verTxt = bInfo.version ? (bInfo.commit && bInfo.commit !== 'dev' ? `${bInfo.version} · ${bInfo.commit}` : bInfo.version) : 'dev';
      const verHref = bInfo.fullCommit ? `https://github.com/felix021/wasmany/commit/${bInfo.fullCommit}` : 'https://github.com/felix021/wasmany';
      const langs = [
        { code: 'zh', label: '中文' },
        { code: 'en', label: 'EN' },
        { code: 'fr', label: 'FR' },
        { code: 'es', label: 'ES' },
        { code: 'ru', label: 'RU' },
      ];

      pop.innerHTML = `
        <div class="os-cc-hero">
          <div class="os-cc-time" id="osCcTime">${timeStr}</div>
          <div class="os-cc-date">${escapeHtml(dateStr)}</div>
        </div>
        <div class="os-cc-cal">
          <div class="os-cc-cal-hdr">
            <button type="button" class="os-cc-cal-nav" data-cc="prevM">‹</button>
            <span class="os-cc-cal-title">${calTitle}</span>
            <button type="button" class="os-cc-cal-today" data-cc="today">${escapeHtml(t('ccToday'))}</button>
            <button type="button" class="os-cc-cal-nav" data-cc="nextM">›</button>
          </div>
          <div class="os-cc-cal-grid">${buildCalendarGridHtml(ccCalYear, ccCalMonth)}</div>
        </div>
        <div class="os-cc-tiles">
          <div class="os-cc-tile ${netOnline ? 'on' : ''}" data-cc="netToggle">
            <div class="os-cc-tile-ico">🌐</div>
            <div class="os-cc-tile-info">
              <div class="os-cc-tile-name">${escapeHtml(t('ccNetwork'))}</div>
              <div class="os-cc-tile-sub">${escapeHtml(netOnline ? t('ccOnline') : t('ccOffline'))}</div>
            </div>
            <button type="button" class="os-cc-tile-cfg" data-cc="netCfg" title="Settings">⚙</button>
          </div>
          <div class="os-cc-tile ${tsConnected ? 'on' : ''}" data-cc="tsOpen">
            <div class="os-cc-tile-ico">🔗</div>
            <div class="os-cc-tile-info">
              <div class="os-cc-tile-name">${escapeHtml(t('ccTailscale'))}</div>
              <div class="os-cc-tile-sub">${escapeHtml(tsSub)}</div>
            </div>
          </div>
          <div class="os-cc-tile ${isLight ? 'on' : ''}" data-cc="themeToggle">
            <div class="os-cc-tile-ico">${isLight ? '☀️' : '🌙'}</div>
            <div class="os-cc-tile-info">
              <div class="os-cc-tile-name">${escapeHtml(t('ccAppearance'))}</div>
              <div class="os-cc-tile-sub">${escapeHtml(isLight ? t('ccLight') : t('ccDark'))}</div>
            </div>
          </div>
          <div class="os-cc-tile" data-cc="openWabo">
            <div class="os-cc-tile-ico">🤖</div>
            <div class="os-cc-tile-info">
              <div class="os-cc-tile-name">${escapeHtml(t('desktopWabo'))}</div>
              <div class="os-cc-tile-sub">AI Agent</div>
            </div>
          </div>
        </div>
        <div class="os-cc-lang-section">
          <div class="os-cc-sec-lbl">${escapeHtml(t('ccLanguage'))}</div>
          <div class="os-cc-lang-row">
            ${langs.map((l) => `<button type="button" class="os-cc-lang-btn${lang === l.code ? ' active' : ''}" data-cc-lang="${l.code}">${l.label}</button>`).join('')}
          </div>
        </div>
        <div class="os-cc-footer">
          <a class="os-cc-ver-link" id="osBuildBadge" href="${escapeHtml(verHref)}" target="_blank" rel="noopener">WasmAny ${escapeHtml(verTxt)}</a>
        </div>
      `;

      pop.querySelector('[data-cc="prevM"]').onclick = () => { ccCalMonth--; if (ccCalMonth < 0) { ccCalMonth = 11; ccCalYear--; } renderControlCenter(); };
      pop.querySelector('[data-cc="nextM"]').onclick = () => { ccCalMonth++; if (ccCalMonth > 11) { ccCalMonth = 0; ccCalYear++; } renderControlCenter(); };
      pop.querySelector('[data-cc="today"]').onclick = () => { const d = new Date(); ccCalYear = d.getFullYear(); ccCalMonth = d.getMonth(); renderControlCenter(); };
      pop.querySelector('[data-cc="netCfg"]').onclick = (e) => { e.stopPropagation(); setControlCenterOpen(false); openBackendModal(); };
      pop.querySelector('[data-cc="netToggle"]').onclick = () => {
        if (backendState.mode === 'offline') {
          if (backendState.customUrl || (typeof DEFAULT_ORIGIN !== 'undefined' && DEFAULT_ORIGIN)) {
            backendState.mode = backendState.customUrl ? 'custom' : 'same-origin';
            saveBackendState();
            renderBackendUI();
            renderControlCenter();
          } else {
            setControlCenterOpen(false);
            openBackendModal();
          }
        } else {
          backendState.mode = 'offline';
          saveBackendState();
          renderBackendUI();
          renderControlCenter();
        }
      };
      pop.querySelector('[data-cc="tsOpen"]').onclick = () => {
        setControlCenterOpen(false);
        window.__wasmanyTailscale && window.__wasmanyTailscale.open();
      };
      pop.querySelector('[data-cc="themeToggle"]').onclick = () => {
        window.__wasmanyTheme && window.__wasmanyTheme.toggleTheme();
        renderControlCenter();
      };
      pop.querySelector('[data-cc="openWabo"]').onclick = () => {
        setControlCenterOpen(false);
        window.__wasmanyAgent && window.__wasmanyAgent.open();
      };
      pop.querySelectorAll('[data-cc-lang]').forEach((b) => {
        b.onclick = () => {
          const nextL = b.dataset.ccLang;
          if (window.__wasmanyI18n && window.__wasmanyI18n.setLang) window.__wasmanyI18n.setLang(nextL);
          else { lang = nextL; applyI18n(); renderBackendUI(); }
          renderControlCenter();
        };
      });
    }

    function setControlCenterOpen(open) {
      ccOpen = !!open;
      const pop = document.getElementById('osControlCenter');
      const btn = document.getElementById('btnControlCenter');
      if (pop) pop.style.display = ccOpen ? 'flex' : 'none';
      if (btn) {
        btn.classList.toggle('active', ccOpen);
        btn.setAttribute('aria-expanded', ccOpen ? 'true' : 'false');
      }
      if (ccClockTimer) { clearInterval(ccClockTimer); ccClockTimer = 0; }
      if (ccOpen) {
        const d = new Date();
        ccCalYear = d.getFullYear();
        ccCalMonth = d.getMonth();
        renderControlCenter();
        ccClockTimer = setInterval(() => {
          const el = document.getElementById('osCcTime');
          if (!el) return;
          const n = new Date();
          el.textContent = `${String(n.getHours()).padStart(2, '0')}:${String(n.getMinutes()).padStart(2, '0')}:${String(n.getSeconds()).padStart(2, '0')}`;
        }, 1000);
      }
    }

    const ccBtn = document.getElementById('btnControlCenter');
    if (ccBtn) {
      ccBtn.onclick = (e) => { e.stopPropagation(); setControlCenterOpen(!ccOpen); };
    }
    document.addEventListener('pointerdown', (ev) => {
      if (!ccOpen) return;
      const pop = document.getElementById('osControlCenter');
      const btn = document.getElementById('btnControlCenter');
      if (pop && !pop.contains(ev.target) && (!btn || !btn.contains(ev.target))) {
        setControlCenterOpen(false);
      }
    });
    window.addEventListener('keydown', (ev) => { if (ev.key === 'Escape' && ccOpen) setControlCenterOpen(false); });
    window.addEventListener('wasmany-tailscale-status', () => { if (ccOpen) renderControlCenter(); });

    const fileInput = document.getElementById('fileInput');
    fileInput.onchange = async () => {
      const picked = Array.from(fileInput.files || []);
      fileInput.value = '';
      const handler = (window.__wasmanyStudio && window.__wasmanyStudio.handleIncomingPackageFiles) || handleIncomingPackageFiles;
      await handler(picked);
    };
    const dirInput = document.getElementById('dirInput');
    if (dirInput) {
      dirInput.onchange = async () => {
        const picked = Array.from(dirInput.files || []);
        dirInput.value = '';
        const handler = (window.__wasmanyStudio && window.__wasmanyStudio.handleIncomingPackageFiles) || handleIncomingPackageFiles;
        await handler(picked);
      };
    }

    let dragDepth = 0;
    window.addEventListener('drop', () => {
      dragDepth = 0;
      document.body.classList.remove('drag-active');
    }, true);
    window.addEventListener('dragend', () => {
      dragDepth = 0;
      document.body.classList.remove('drag-active');
    }, true);
    window.addEventListener('dragenter', (e) => { e.preventDefault(); dragDepth++; document.body.classList.add('drag-active'); });
    window.addEventListener('dragleave', () => { dragDepth = Math.max(0, dragDepth - 1); if (dragDepth === 0) document.body.classList.remove('drag-active'); });
    window.addEventListener('dragover', (e) => e.preventDefault());
    window.addEventListener('drop', async (e) => {
      e.preventDefault();
      dragDepth = 0;
      document.body.classList.remove('drag-active');
      const dz = document.getElementById('osInstallDropzone');
      if (dz) dz.classList.remove('over');
      const dropped = await extractDroppedFiles(e.dataTransfer);
      const handler = (window.__wasmanyStudio && window.__wasmanyStudio.handleIncomingPackageFiles) || handleIncomingPackageFiles;
      await handler(dropped);
    });

    const btnCloseAuth = document.getElementById('btnCloseAuth');
    if (btnCloseAuth) btnCloseAuth.onclick = () => document.getElementById('authModal').classList.remove('open');

    // Wire Backend / Relay standard OS window
    const btnMinBackend = document.getElementById('btnMinBackend');
    if (btnMinBackend) btnMinBackend.onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-backend');
    const btnMaxBackend = document.getElementById('btnMaxBackend');
    if (btnMaxBackend) btnMaxBackend.onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-backend');
    const btnCloseBackend = document.getElementById('btnCloseBackend');
    if (btnCloseBackend) btnCloseBackend.onclick = () => closeBackendWindow();
    const btnSaveBackend = document.getElementById('btnSaveBackend');
    if (btnSaveBackend) {
      btnSaveBackend.onclick = async () => {
        const inp = document.getElementById('backendUrlInput');
        const msg = document.getElementById('backendTestMsg');
        const raw = (inp ? inp.value : '').trim();
        if (!raw) {
          backendOffline = true;
          try { localStorage.setItem('wasmany_backend_offline', '1'); } catch (_) {}
          backendState = { mode: 'offline', origin: '', sameOriginAvailable: backendState.sameOriginAvailable, policy: null };
          renderBackendUI();
          await refreshAuthStatus();
          if (msg) { msg.textContent = t('backendSavedOffline'); msg.style.color = '#34d399'; }
          openBackendModal(true);
          return;
        }
        if (msg) { msg.textContent = t('backendTesting'); msg.style.color = '#94a3b8'; }
        const res = await probeBackend(raw);
        if (!res.ok) {
          if (msg) { msg.textContent = t('backendErrReach') + ' (' + res.error + ')'; msg.style.color = '#f87171'; }
          return;
        }
        customBackendURL = res.origin;
        backendOffline = false;
        try {
          localStorage.setItem('wasmany_backend_url', customBackendURL);
          localStorage.setItem('wasmany_backend_offline', '0');
        } catch (_) {}
        backendState = {
          mode: res.origin === location.origin ? 'local' : 'custom',
          origin: res.origin,
          sameOriginAvailable: backendState.sameOriginAvailable,
          policy: res.policy,
          runtimeBaseMatch: res.runtimeBaseMatch || '',
        };
        renderBackendUI();
        await refreshAuthStatus();
        if (window.__wasmanyTailscale && window.__wasmanyTailscale.syncStatus) window.__wasmanyTailscale.syncStatus();
        if (msg) { msg.textContent = t('backendSavedOk'); msg.style.color = '#34d399'; }
        openBackendModal(true);
      };
    }
    const backendOfflineToggle = document.getElementById('backendOfflineToggle');
    if (backendOfflineToggle) {
      backendOfflineToggle.onchange = async () => {
        const msg = document.getElementById('backendTestMsg');
        const inp = document.getElementById('backendUrlInput');
        if (backendOfflineToggle.checked) {
          // Switch to offline WITHOUT clearing customBackendURL
          backendOffline = true;
          try { localStorage.setItem('wasmany_backend_offline', '1'); } catch (_) {}
          backendState = { mode: 'offline', origin: '', sameOriginAvailable: backendState.sameOriginAvailable, policy: null };
          renderBackendUI();
          await refreshAuthStatus();
          if (window.__wasmanyTailscale && window.__wasmanyTailscale.syncStatus) window.__wasmanyTailscale.syncStatus();
          if (msg) { msg.textContent = t('backendSavedOffline'); msg.style.color = '#34d399'; }
          openBackendModal(true);
          return;
        }
        // Re-enable backend using saved URL (or input URL / same-origin)
        backendOffline = false;
        try { localStorage.setItem('wasmany_backend_offline', '0'); } catch (_) {}
        const target = normalizeBackendOrigin((inp ? inp.value : '') || customBackendURL) || (backendState.sameOriginAvailable ? location.origin : '');
        if (!target) {
          backendOffline = true;
          try { localStorage.setItem('wasmany_backend_offline', '1'); } catch (_) {}
          backendOfflineToggle.checked = true;
          if (msg) { msg.textContent = t('backendUrlLabel'); msg.style.color = '#f59e0b'; }
          return;
        }
        if (msg) { msg.textContent = t('backendTesting'); msg.style.color = '#94a3b8'; }
        const res = await probeBackend(target);
        if (!res.ok) {
          backendOffline = true;
          try { localStorage.setItem('wasmany_backend_offline', '1'); } catch (_) {}
          backendOfflineToggle.checked = true;
          if (msg) { msg.textContent = t('backendErrReach') + ' (' + res.error + ')'; msg.style.color = '#f87171'; }
          return;
        }
        if (res.origin !== location.origin) {
          customBackendURL = res.origin;
          try { localStorage.setItem('wasmany_backend_url', customBackendURL); } catch (_) {}
        }
        backendState = {
          mode: res.origin === location.origin ? 'local' : 'custom',
          origin: res.origin,
          sameOriginAvailable: backendState.sameOriginAvailable,
          policy: res.policy,
          runtimeBaseMatch: res.runtimeBaseMatch || '',
        };
        renderBackendUI();
        await refreshAuthStatus();
        if (window.__wasmanyTailscale && window.__wasmanyTailscale.syncStatus) window.__wasmanyTailscale.syncStatus();
        if (msg) { msg.textContent = t('backendSavedOk'); msg.style.color = '#34d399'; }
        openBackendModal(true);
      };
    }
    const btnClearBackend = document.getElementById('btnClearBackend');
    if (btnClearBackend) {
      btnClearBackend.onclick = async () => {
        customBackendURL = '';
        backendOffline = true;
        try {
          localStorage.removeItem('wasmany_backend_url');
          localStorage.setItem('wasmany_backend_offline', '1');
        } catch (_) {}
        backendState = { mode: 'offline', origin: '', sameOriginAvailable: backendState.sameOriginAvailable, policy: null };
        renderBackendUI();
        await refreshAuthStatus();
        if (window.__wasmanyTailscale && window.__wasmanyTailscale.syncStatus) window.__wasmanyTailscale.syncStatus();
        const msg = document.getElementById('backendTestMsg');
        if (msg) { msg.textContent = t('backendCleared'); msg.style.color = '#94a3b8'; }
        openBackendModal(true);
      };
    }

    // Detect backend: ?backend= query param -> offline toggle -> saved custom backend -> same-origin /healthz -> serverless offline mode
    const qp = new URLSearchParams(location.search);
    const qpBackend = normalizeBackendOrigin(qp.get('backend') || '');
    if (qpBackend) {
      customBackendURL = qpBackend;
      backendOffline = false;
      try {
        localStorage.setItem('wasmany_backend_url', customBackendURL);
        localStorage.setItem('wasmany_backend_offline', '0');
      } catch (_) {}
    }
    const localProbe = await probeBackend(location.origin);
    backendState.sameOriginAvailable = localProbe.ok;
    if (backendOffline) {
      backendState = { mode: 'offline', origin: '', sameOriginAvailable: localProbe.ok, policy: null };
    } else if (customBackendURL) {
      const customProbe = await probeBackend(customBackendURL);
      if (customProbe.ok) {
        backendState = { mode: customProbe.origin === location.origin ? 'local' : 'custom', origin: customProbe.origin, sameOriginAvailable: localProbe.ok, policy: customProbe.policy, runtimeBaseMatch: customProbe.runtimeBaseMatch || '' };
      } else if (localProbe.ok) {
        backendState = { mode: 'local', origin: location.origin, sameOriginAvailable: true, policy: localProbe.policy, runtimeBaseMatch: '' };
      } else {
        backendState = { mode: 'offline', origin: '', sameOriginAvailable: false, policy: null, runtimeBaseMatch: '' };
      }
    } else if (localProbe.ok) {
      backendState = { mode: 'local', origin: location.origin, sameOriginAvailable: true, policy: localProbe.policy, runtimeBaseMatch: '' };
    } else {
      backendState = { mode: 'offline', origin: '', sameOriginAvailable: false, policy: null, runtimeBaseMatch: '' };
    }
    renderBackendUI();

    // Gently pre-warm core Wasm binaries into versioned Cache Storage while idle on the desktop.
    if (typeof caches !== 'undefined' && caches && typeof caches.open === 'function' && typeof DecompressionStream === 'function') {
      setTimeout(async () => {
        try {
          const commitTag = (window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || '';
          const versionQ = commitTag ? ('?v=' + encodeURIComponent(commitTag)) : '';
          const cacheName = 'wasmany-wasm-v1-' + (commitTag || 'dev');
          const cache = await caches.open(cacheName);
          const base = new URL('./runtime/', location.href).href;
          const localBase = backendState.runtimeBaseMatch || '';
          const targets = ['sql-wasm.wasm.gz', 'arm64_core.wasm.gz', 'dalvik_core.wasm.gz'];
          if (window.__wasmanyFS && window.__wasmanyFS.listInstalledApps) {
            const installed = await window.__wasmanyFS.listInstalledApps();
            if (installed.some((a) => a.platform === 'android')) targets.push('wasmany-android.wasm.gz');
            if (installed.some((a) => a.platform === 'ios')) targets.push('wasmany-ios.wasm.gz');
          }
          for (const file of targets) {
            const key = base + file + versionQ;
            const hit = await cache.match(key);
            if (hit && hit.ok) continue;
            const srcUrl = (localBase ? (localBase + file + versionQ) : key);
            const r = await fetch(srcUrl).catch(() => null);
            if (r && r.ok) {
              const raw = new Uint8Array(await r.arrayBuffer());
              if (raw.byteLength > 0) {
                await cache.put(key, new Response(raw, { status: 200, headers: { 'Content-Type': 'application/gzip' } }));
              }
            }
          }
        } catch (_) {}
      }, 2500);
    }

    await refreshAuthStatus();
    const catalogURL = apiURL('/api/catalog');
    if (catalogURL) {
      try {
        const resp = await fetch(catalogURL);
        if (resp.ok) catalog = await resp.json();
      } catch (_) {}
    }

    applyI18n();
    renderBackendUI();
    if (window.__wasmanyTailscale && window.__wasmanyTailscale.syncStatus) window.__wasmanyTailscale.syncStatus();

    // Pick up local file handed off from Homepage dropzone via IndexedDB (?handoff=1)
    if (qp.get('handoff') === '1' && typeof indexedDB !== 'undefined') {
      try {
        const handed = await new Promise((resolve) => {
          const req = indexedDB.open('wasmany_handoff', 1);
          req.onupgradeneeded = () => { req.result.createObjectStore('files'); };
          req.onerror = () => resolve(null);
          req.onsuccess = () => {
            const db = req.result;
            const tx = db.transaction('files', 'readwrite');
            const store = tx.objectStore('files');
            const g = store.get('pending');
            g.onsuccess = () => {
              const val = g.result || null;
              if (val) store.delete('pending');
              tx.oncomplete = () => { db.close(); resolve(val); };
            };
            g.onerror = () => { db.close(); resolve(null); };
          };
        });
        if (handed && handed.bytes) {
          const f = new File([handed.bytes], handed.name || 'app.apk');
          await handleIncomingPackageFile(f);
          try { history.replaceState(null, '', location.pathname + (qpBackend ? '?backend=' + encodeURIComponent(qpBackend) : '')); } catch (_) {}
        }
      } catch (_) {}
    }

    const auto = qp.get('autolaunch') || catalog.autoLaunch || '';
    const apps = catalog.apps || [];
    if (auto === 'dual') {
      const iosApp = apps.find((a) => a.platform === 'ios');
      const andApp = apps.find((a) => a.platform === 'android');
      if (iosApp) addInstance(iosApp);
      if (andApp) addInstance(andApp);
    } else if (auto === 'ios') {
      const iosApp = apps.find((a) => a.platform === 'ios');
      if (iosApp) addInstance(iosApp);
    } else if (auto === 'android') {
      const andApp = apps.find((a) => a.platform === 'android');
      if (andApp) addInstance(andApp);
    }
  }

  window.__wasmanyOpenLocalURL = (url, name) => {
    const fileName = String(name || 'app.apk');
    const platform = /\.(hap|hpa|app)$/i.test(fileName) ? 'harmony' : /\.ipa$/i.test(fileName) ? 'ios' : 'android';
    window.__wasmanyStudio.addInstance({ name: fileName, platform, url: String(url) });
  };

  window.__wasmanyStudio = {
    getInstances: () => [...instances.values()],
    addInstance,
    removeInstance,
    setLang: (l) => {
      if (window.__wasmanyI18n) window.__wasmanyI18n.setLang(l);
      else { lang = l; applyI18n(); }
    },
    getAuthState: () => ({ ...authState, hasToken: Boolean(authToken) }),
    setAuthToken: async (tok) => {
      authToken = String(tok || '');
      try {
        if (authToken) localStorage.setItem('wasmany_auth_token', authToken);
        else localStorage.removeItem('wasmany_auth_token');
      } catch (_) {}
      await refreshAuthStatus();
      broadcastAuthTokenToWorkers();
    },
  };

  init();
})();
