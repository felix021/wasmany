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
      navApplications: 'Applications（已安装应用）',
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
      actPreview: '打开',
      actEdit: '编辑',
      actDownload: '导出',
      actCopyShared: '复制到共享',
      actDelete: '删除',
      viewerModeEdit: '编辑',
      viewerModePreview: '渲染预览',
      viewerModeSplit: '分屏',
      viewerSave: '保存',
      viewerSaved: '已保存',
      viewerOpenTab: '浏览器 / 系统打开',
      viewerFormatJson: '格式化 JSON',
      viewerJsonValid: 'JSON 语法有效',
      viewerJsonInvalid: 'JSON 语法错误',
      viewerZoomFit: '适应',
      viewerPdfHint: '使用浏览器内置 PDF 阅读器渲染；如浏览器不支持嵌入，可点击右上角「浏览器 / 系统打开」。',
      viewerDocHint: '此文档/二进制文件可调用浏览器新标签页或导出使用本机应用打开。',
      appsBanner: '已安装应用目录 (/Applications) — 上传的 .apk / .ipa 持久化保存在此，刷新页面可直接启动',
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
      secNetFS: '网络挂载 (SMB / NFS)',
      navNetMount: '挂载 SMB / NFS 共享',
      netMountsTitle: 'Samba (SMB) & NFS 网络文件系统挂载',
      netMountsDesc: '将局域网或 Tailscale 内网中的 Samba / NFS 共享挂载到 /mnt/<名称>，可在文件管理器与终端中直接读写。',
      netNoBackend: '挂载 SMB / NFS 需要连接自建 wasmany-server 后端（纯浏览器无法直接发起 TCP/SMB/NFS 连接）。',
      netOpenBackend: '配置网络后端',
      netProto: '协议',
      netName: '挂载名 (/mnt/...)',
      netHost: '服务器地址 / Tailnet IP',
      netPort: '端口',
      netShare: '共享名 / NFS 导出路径',
      netUser: '用户名（留空为访客）',
      netPass: '密码',
      netDomain: '工作组 / 域',
      netMountPort: 'MOUNTD 端口（可选，留空自动探测）',
      netTestBtn: '⚡ 测试连通',
      netMountBtn: '+ 挂载共享',
      netUnmount: '卸载',
      netOpenShare: '打开',
      netEmptyMounts: '暂无已挂载的网络共享。',
      netBanner: '远程网络文件系统挂载点（经由 wasmany-server 实时读写）',
      netErrPrefix: '网络共享操作失败：',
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
      navApplications: 'Applications',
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
      actPreview: 'Open',
      actEdit: 'Edit',
      actDownload: 'Download',
      actCopyShared: 'Copy to Shared',
      actDelete: 'Delete',
      viewerModeEdit: 'Edit',
      viewerModePreview: 'Preview',
      viewerModeSplit: 'Split',
      viewerSave: 'Save',
      viewerSaved: 'Saved',
      viewerOpenTab: 'Open in Browser / OS',
      viewerFormatJson: 'Format JSON',
      viewerJsonValid: 'Valid JSON',
      viewerJsonInvalid: 'Invalid JSON',
      viewerZoomFit: 'Fit',
      viewerPdfHint: 'Rendered via browser native PDF viewer. Use "Open in Browser / OS" if embedded viewing is blocked.',
      viewerDocHint: 'Open this document in a new browser tab or download to view with your OS app.',
      appsBanner: 'Installed Applications (/Applications) — uploaded .apk / .ipa packages persist here across reloads',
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
      secNetFS: 'Network Shares (SMB / NFS)',
      navNetMount: 'Mount SMB / NFS Share',
      netMountsTitle: 'Samba (SMB) & NFS Network Filesystem Mounts',
      netMountsDesc: 'Mount LAN or Tailscale Samba / NFS shares under /mnt/<name> for direct browsing, editing, and Terminal access.',
      netNoBackend: 'SMB / NFS mounting requires a self-hosted wasmany-server backend (browsers cannot open raw TCP/SMB/NFS sockets).',
      netOpenBackend: 'Configure Backend',
      netProto: 'Protocol',
      netName: 'Mount Name (/mnt/...)',
      netHost: 'Host / Tailnet IP',
      netPort: 'Port',
      netShare: 'Share Name / NFS Export Path',
      netUser: 'Username (blank = guest)',
      netPass: 'Password',
      netDomain: 'Domain / Workgroup',
      netMountPort: 'MOUNTD Port (optional, auto portmap)',
      netTestBtn: '⚡ Test',
      netMountBtn: '+ Mount Share',
      netUnmount: 'Unmount',
      netOpenShare: 'Open',
      netEmptyMounts: 'No network shares mounted yet.',
      netBanner: 'Remote network share (live read/write via wasmany-server)',
      netErrPrefix: 'Network share error: ',
    },
    fr: {
      fmTitle: 'Gestionnaire de fichiers',
      secShared: 'Dossiers partagés OS',
      secApps: 'Applications actives (Sandbox)',
      secConfig: 'Règles de montage',
      secNetFS: 'Partages réseau (SMB / NFS)',
      navDownloads: 'Téléchargements',
      navFiles: 'Fichiers (iOS)',
      navDocuments: 'Documents',
      navPictures: 'Images',
      navApplications: 'Applications',
      navSharedRoot: 'Tout partagé (/Shared)',
      navMounts: 'Montages partagés',
      navNetMount: 'Monter SMB / NFS',
      noRunningApps: 'Aucune application active',
      btnUp: 'Parent',
      btnRefresh: 'Actualiser',
      btnUpload: 'Téléverser',
      btnNewFolder: 'Nouveau dossier',
      btnNewFile: 'Nouveau fichier',
      colName: 'Nom',
      colSize: 'Taille',
      colActions: 'Actions',
      actPreview: 'Ouvrir',
      actEdit: 'Éditer',
      actDownload: 'Exporter',
      actCopyShared: 'Copier vers partagé',
      actDelete: 'Supprimer',
      viewerModeEdit: 'Éditer',
      viewerModePreview: 'Aperçu',
      viewerModeSplit: 'Scindé',
      viewerSave: 'Enregistrer',
      viewerSaved: 'Enregistré',
      viewerOpenTab: 'Ouvrir dans navigateur / OS',
      viewerFormatJson: 'Formater JSON',
      viewerJsonValid: 'JSON valide',
      viewerJsonInvalid: 'JSON invalide',
      viewerZoomFit: 'Ajuster',
      viewerPdfHint: 'Rendu via le lecteur PDF intégré du navigateur.',
      viewerDocHint: 'Ouvrez ce document dans un nouvel onglet ou téléchargez-le.',
      appsBanner: 'Applications installées (/Applications) — paquets .apk / .ipa conservés localement',
      emptyDir: 'Dossier vide — cliquez sur Téléverser ou créez un fichier',
      promptFolder: 'Nom du nouveau dossier :',
      promptFile: 'Nom du nouveau fichier (ex. note.txt) :',
      promptFileContent: 'Contenu texte :',
      copiedToShared: 'Copié vers /Shared/Downloads',
      mountsTitle: 'Montages partagés (Hôte OS ↔ Sandbox)',
      mountsDesc: 'Chaque app possède son propre système de fichiers isolé ; les montages actifs synchronisent les dossiers partagés.',
      mountHost: 'Dossier partagé OS',
      mountTarget: 'Chemin dans l’app',
      mountPlat: 'Plateforme',
      mountAdd: 'Ajouter',
      mountEnabled: 'Actif',
      mountDisabled: 'En pause',
      mountDelete: 'Supprimer',
      mountSynced: 'Synchronisé',
      platAll: 'Tous (Android + iOS)',
      platAndroid: 'Android seul',
      platIOS: 'iOS seul',
      previewTitle: 'Aperçu',
      previewClose: 'Fermer',
      previewBinary: 'Fichier binaire',
      sandboxBanner: 'Sandbox d’application isolée',
      sharedBanner: 'Stockage partagé persistant (IndexedDB)',
      winMin: 'Réduire',
      winMax: 'Agrandir / Restaurer',
      winClose: 'Fermer',
      netMountsTitle: 'Montages réseau Samba (SMB) & NFS',
      netMountsDesc: 'Montez vos partages SMB / NFS LAN ou Tailscale sous /mnt/<nom>.',
      netNoBackend: 'Le montage SMB / NFS nécessite un serveur wasmany-server.',
      netOpenBackend: 'Configurer le serveur',
      netProto: 'Protocole',
      netName: 'Nom (/mnt/...)',
      netHost: 'Hôte / IP Tailnet',
      netPort: 'Port',
      netShare: 'Partage / Export NFS',
      netUser: 'Utilisateur (vide = invité)',
      netPass: 'Mot de passe',
      netDomain: 'Domaine / Workgroup',
      netMountPort: 'Port MOUNTD (optionnel)',
      netTestBtn: '⚡ Tester',
      netMountBtn: '+ Monter',
      netUnmount: 'Démonter',
      netOpenShare: 'Ouvrir',
      netEmptyMounts: 'Aucun partage réseau monté.',
      netBanner: 'Partage réseau distant (via wasmany-server)',
      netErrPrefix: 'Erreur partage réseau : ',
    },
    es: {
      fmTitle: 'Gestor de archivos',
      secShared: 'Carpetas compartidas OS',
      secApps: 'Apps activas (Sandbox)',
      secConfig: 'Reglas de montaje',
      secNetFS: 'Recursos de red (SMB / NFS)',
      navDownloads: 'Descargas',
      navFiles: 'Archivos (iOS)',
      navDocuments: 'Documentos',
      navPictures: 'Imágenes',
      navApplications: 'Aplicaciones',
      navSharedRoot: 'Todo compartido (/Shared)',
      navMounts: 'Montajes compartidos',
      navNetMount: 'Montar SMB / NFS',
      noRunningApps: 'Sin apps en ejecución',
      btnUp: 'Subir',
      btnRefresh: 'Actualizar',
      btnUpload: 'Subir archivo',
      btnNewFolder: 'Nueva carpeta',
      btnNewFile: 'Nuevo archivo',
      colName: 'Nombre',
      colSize: 'Tamaño',
      colActions: 'Acciones',
      actPreview: 'Abrir',
      actEdit: 'Editar',
      actDownload: 'Descargar',
      actCopyShared: 'Copiar a compartido',
      actDelete: 'Eliminar',
      viewerModeEdit: 'Editar',
      viewerModePreview: 'Vista previa',
      viewerModeSplit: 'Dividido',
      viewerSave: 'Guardar',
      viewerSaved: 'Guardado',
      viewerOpenTab: 'Abrir en navegador / OS',
      viewerFormatJson: 'Formatear JSON',
      viewerJsonValid: 'JSON válido',
      viewerJsonInvalid: 'JSON inválido',
      viewerZoomFit: 'Ajustar',
      viewerPdfHint: 'Mostrado con el visor PDF del navegador.',
      viewerDocHint: 'Abre este documento en otra pestaña o descárgalo.',
      appsBanner: 'Aplicaciones instaladas (/Applications) — paquetes .apk / .ipa persistentes',
      emptyDir: 'Carpeta vacía — sube o crea un archivo',
      promptFolder: 'Nombre de la nueva carpeta:',
      promptFile: 'Nombre del archivo (ej. nota.txt):',
      promptFileContent: 'Contenido de texto:',
      copiedToShared: 'Copiado a /Shared/Downloads',
      mountsTitle: 'Montajes compartidos (OS ↔ Sandbox)',
      mountsDesc: 'Cada app tiene un sistema de archivos aislado; los montajes activos sincronizan carpetas compartidas.',
      mountHost: 'Carpeta compartida OS',
      mountTarget: 'Ruta en la app',
      mountPlat: 'Plataforma',
      mountAdd: 'Añadir',
      mountEnabled: 'Activo',
      mountDisabled: 'Pausado',
      mountDelete: 'Quitar',
      mountSynced: 'Sincronizado',
      platAll: 'Todos (Android + iOS)',
      platAndroid: 'Solo Android',
      platIOS: 'Solo iOS',
      previewTitle: 'Vista previa',
      previewClose: 'Cerrar',
      previewBinary: 'Archivo binario',
      sandboxBanner: 'Sandbox de app aislado',
      sharedBanner: 'Almacenamiento compartido persistente (IndexedDB)',
      winMin: 'Minimizar',
      winMax: 'Maximizar / Restaurar',
      winClose: 'Cerrar',
      netMountsTitle: 'Montajes de red Samba (SMB) y NFS',
      netMountsDesc: 'Monta recursos SMB / NFS locales o de Tailscale en /mnt/<nombre>.',
      netNoBackend: 'Montar SMB / NFS requiere un backend wasmany-server.',
      netOpenBackend: 'Configurar backend',
      netProto: 'Protocolo',
      netName: 'Nombre (/mnt/...)',
      netHost: 'Servidor / IP Tailnet',
      netPort: 'Puerto',
      netShare: 'Recurso / Exportación NFS',
      netUser: 'Usuario (vacío = invitado)',
      netPass: 'Contraseña',
      netDomain: 'Dominio / Workgroup',
      netMountPort: 'Puerto MOUNTD (opcional)',
      netTestBtn: '⚡ Probar',
      netMountBtn: '+ Montar',
      netUnmount: 'Desmontar',
      netOpenShare: 'Abrir',
      netEmptyMounts: 'Sin recursos de red montados.',
      netBanner: 'Recurso de red remoto (vía wasmany-server)',
      netErrPrefix: 'Error de recurso de red: ',
    },
    ru: {
      fmTitle: 'Файловый менеджер',
      secShared: 'Общие папки OS',
      secApps: 'Активные приложения (Sandbox)',
      secConfig: 'Правила монтирования',
      secNetFS: 'Сетевые диски (SMB / NFS)',
      navDownloads: 'Загрузки',
      navFiles: 'Файлы (iOS)',
      navDocuments: 'Документы',
      navPictures: 'Изображения',
      navApplications: 'Приложения',
      navSharedRoot: 'Все общие (/Shared)',
      navMounts: 'Общие точки монтирования',
      navNetMount: 'Подключить SMB / NFS',
      noRunningApps: 'Нет запущенных приложений',
      btnUp: 'Вверх',
      btnRefresh: 'Обновить',
      btnUpload: 'Загрузить',
      btnNewFolder: 'Новая папка',
      btnNewFile: 'Новый файл',
      colName: 'Имя',
      colSize: 'Размер',
      colActions: 'Действия',
      actPreview: 'Открыть',
      actEdit: 'Править',
      actDownload: 'Скачать',
      actCopyShared: 'В общие',
      actDelete: 'Удалить',
      viewerModeEdit: 'Правка',
      viewerModePreview: 'Просмотр',
      viewerModeSplit: 'Раздельно',
      viewerSave: 'Сохранить',
      viewerSaved: 'Сохранено',
      viewerOpenTab: 'Открыть в браузере / ОС',
      viewerFormatJson: 'Формат JSON',
      viewerJsonValid: 'Валидный JSON',
      viewerJsonInvalid: 'Ошибка JSON',
      viewerZoomFit: 'Вписать',
      viewerPdfHint: 'Открыто во встроенном PDF-просмотрщике браузера.',
      viewerDocHint: 'Откройте файл в новой вкладке или скачайте.',
      appsBanner: 'Установленные приложения (/Applications) — пакеты .apk / .ipa сохраняются локально',
      emptyDir: 'Папка пуста — загрузите или создайте файл',
      promptFolder: 'Имя новой папки:',
      promptFile: 'Имя файла (напр. note.txt):',
      promptFileContent: 'Содержимое текста:',
      copiedToShared: 'Скопировано в /Shared/Downloads',
      mountsTitle: 'Общие монтирования (OS ↔ Sandbox)',
      mountsDesc: 'У каждого приложения изолированная ФС; активные правила синхронизируют общие папки.',
      mountHost: 'Общая папка OS',
      mountTarget: 'Путь в приложении',
      mountPlat: 'Платформа',
      mountAdd: 'Добавить',
      mountEnabled: 'Вкл',
      mountDisabled: 'Пауза',
      mountDelete: 'Удалить',
      mountSynced: 'Синхронизировано',
      platAll: 'Все (Android + iOS)',
      platAndroid: 'Только Android',
      platIOS: 'Только iOS',
      previewTitle: 'Просмотр файла',
      previewClose: 'Закрыть',
      previewBinary: 'Бинарный файл',
      sandboxBanner: 'Изолированная песочница приложения',
      sharedBanner: 'Постоянное хранилище OS (IndexedDB)',
      winMin: 'Свернуть',
      winMax: 'Развернуть / Восстановить',
      winClose: 'Закрыть',
      netMountsTitle: 'Сетевые ФС Samba (SMB) и NFS',
      netMountsDesc: 'Подключайте шары SMB / NFS из LAN или Tailscale в /mnt/<имя>.',
      netNoBackend: 'Для монтирования SMB / NFS требуется сервер wasmany-server.',
      netOpenBackend: 'Настроить сервер',
      netProto: 'Протокол',
      netName: 'Имя (/mnt/...)',
      netHost: 'Хост / Tailnet IP',
      netPort: 'Порт',
      netShare: 'Шара / Путь экспорта NFS',
      netUser: 'Логин (пусто = гость)',
      netPass: 'Пароль',
      netDomain: 'Домен / Workgroup',
      netMountPort: 'Порт MOUNTD (опц.)',
      netTestBtn: '⚡ Проверить',
      netMountBtn: '+ Подключить',
      netUnmount: 'Отключить',
      netOpenShare: 'Открыть',
      netEmptyMounts: 'Сетевые диски не подключены.',
      netBanner: 'Удалённый сетевой диск (через wasmany-server)',
      netErrPrefix: 'Ошибка сетевого диска: ',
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

  const BLOB_THRESHOLD_BYTES = 256 * 1024; // Store >=256KB files as out-of-line IndexedDB Blobs (avoids Chromium 128MB IPC/LevelDB limit & saves RAM)

  function normalizeNodeForStorage(node) {
    if (!node || node.isDir) return node;
    if (node.blob instanceof Blob) {
      return {
        path: node.path,
        isDir: false,
        blob: node.blob,
        size: typeof node.size === 'number' ? node.size : node.blob.size,
        mtime: node.mtime || Date.now(),
      };
    }
    if (node.bytes) {
      const u8 = node.bytes instanceof Uint8Array ? node.bytes : new Uint8Array(node.bytes);
      if (u8.byteLength >= BLOB_THRESHOLD_BYTES && typeof Blob !== 'undefined') {
        return {
          path: node.path,
          isDir: false,
          blob: new Blob([u8]),
          size: u8.byteLength,
          mtime: node.mtime || Date.now(),
        };
      }
      return {
        path: node.path,
        isDir: false,
        bytes: u8,
        size: u8.byteLength,
        mtime: node.mtime || Date.now(),
      };
    }
    return node;
  }

  async function dbPut(node, requireStorage = false) {
    const stored = normalizeNodeForStorage(node);
    memNodes.set(stored.path, stored);
    const db = await getDB();
    if (!db) {
      if (requireStorage) throw new Error('IndexedDB unavailable, changes are in memory only');
      return;
    }
    await new Promise((resolve, reject) => {
      const tx = db.transaction('nodes', 'readwrite');
      tx.objectStore('nodes').put(stored);
      tx.oncomplete = resolve;
      tx.onerror = tx.onabort = (ev) => {
        if (requireStorage) {
          reject(tx.error || new Error('IndexedDB write failed'));
          return;
        }
        console.warn('[wasmany/fs] IndexedDB put failed:', stored.path, ev && ev.target && ev.target.error);
        resolve();
      };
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
    // Use cursor iteration instead of getAll() so large packages never hit Chromium's single-IPC message size limit.
    await new Promise((resolve) => {
      try {
        const tx = db.transaction('nodes', 'readonly');
        const req = tx.objectStore('nodes').openCursor();
        req.onsuccess = () => {
          const cursor = req.result;
          if (!cursor) { resolve(); return; }
          const r = cursor.value;
          if (r && r.path) {
            if (r.blob instanceof Blob) {
              if (typeof r.size !== 'number') r.size = r.blob.size;
            } else if (r.bytes && !(r.bytes instanceof Uint8Array)) {
              r.bytes = new Uint8Array(r.bytes);
            }
            if (!r.isDir && typeof r.size !== 'number') {
              r.size = r.bytes ? r.bytes.byteLength : 0;
            }
            memNodes.set(r.path, r);
          }
          cursor.continue();
        };
        req.onerror = () => resolve();
      } catch (_) {
        resolve();
      }
    });
  }

  let fsReadyPromise = null;
  function ensureFSReady() {
    if (fsReadyPromise) return fsReadyPromise;
    fsReadyPromise = (async () => {
      await dbLoadAll();
      const seedDirs = ['/', '/Home', '/Home/.agents', '/Home/.agents/skills', '/Home/.agents/sessions', '/tmp', '/Applications', '/Shared', '/Shared/Downloads', '/Shared/Files', '/Shared/Documents', '/Shared/Pictures'];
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
    let created = false;
    for (const part of parts) {
      cur += '/' + part;
      if (!memNodes.has(cur)) {
        await dbPut({ path: cur, isDir: true, bytes: null, mode: 0o755, mtime: Date.now() });
        created = true;
      }
    }
    if (created) refreshFMIfOpen();
    return n;
  }

  async function osStat(targetPath) {
    await ensureFSReady();
    const n = normPath(targetPath);
    const node = memNodes.get(n);
    if (!node) return null;
    const size = node.isDir ? 4096 : (typeof node.size === 'number' ? node.size : (node.blob ? node.blob.size : (node.bytes ? node.bytes.byteLength : 0)));
    return {
      path: node.path,
      isDir: Boolean(node.isDir),
      isSymlink: Boolean(node.isSymlink),
      symlinkTarget: node.symlinkTarget || '',
      size,
      mtime: node.mtime || Date.now(),
      mode: typeof node.mode === 'number' ? node.mode : (node.isSymlink ? 0o777 : (node.isDir ? 0o755 : 0o644)),
    };
  }

  async function osExists(targetPath) {
    await ensureFSReady();
    return memNodes.has(normPath(targetPath));
  }

  async function osRmdir(dirPath) {
    await ensureFSReady();
    const n = normPath(dirPath);
    if (n === '/' || n === '/Shared' || n === '/Home' || n === '/Applications' || n === '/tmp') {
      throw new Error(`rmdir: failed to remove '${n}': Device or resource busy`);
    }
    const node = memNodes.get(n);
    if (!node) throw new Error(`rmdir: failed to remove '${n}': No such file or directory`);
    if (!node.isDir) throw new Error(`rmdir: failed to remove '${n}': Not a directory`);
    const children = await osListDir(n);
    if (children.length > 0) throw new Error(`rmdir: failed to remove '${n}': Directory not empty`);
    await dbDelete(n);
    refreshFMIfOpen();
    return true;
  }

  async function osTouch(filePath) {
    await ensureFSReady();
    const n = normPath(filePath);
    const existing = memNodes.get(n);
    if (existing) {
      await dbPut({ ...existing, mtime: Date.now() });
      refreshFMIfOpen();
      return n;
    }
    return await osWriteFile(n, new Uint8Array(0));
  }

  async function osChmod(targetPath, mode) {
    await ensureFSReady();
    const n = normPath(targetPath);
    const existing = memNodes.get(n);
    if (!existing) throw new Error(`chmod: cannot access '${n}': No such file or directory`);
    await dbPut({ ...existing, mode: Number(mode) & 0o7777, mtime: Date.now() });
    return n;
  }

  async function osTruncate(filePath, size) {
    await ensureFSReady();
    const n = normPath(filePath);
    const sz = Math.max(0, Number(size) || 0);
    const existing = await osReadFile(n);
    const next = new Uint8Array(sz);
    if (existing) next.set(existing.subarray(0, Math.min(existing.length, sz)));
    return await osWriteFile(n, next);
  }

  async function osSymlink(target, linkPath) {
    await ensureFSReady();
    const n = normPath(linkPath);
    await osMkdir(parentPath(n));
    const enc = new TextEncoder().encode(String(target || ''));
    await dbPut({ path: n, isDir: false, isSymlink: true, symlinkTarget: String(target || ''), bytes: enc, size: enc.byteLength, mode: 0o777, mtime: Date.now() });
    refreshFMIfOpen();
    return n;
  }

  async function osReadlink(targetPath) {
    await ensureFSReady();
    const n = normPath(targetPath);
    const node = memNodes.get(n);
    if (!node || !node.isSymlink) return null;
    return node.symlinkTarget || '';
  }

  async function osRealpath(targetPath) {
    await ensureFSReady();
    let cur = normPath(targetPath);
    for (let depth = 0; depth < 16; depth++) {
      const node = memNodes.get(cur);
      if (!node || !node.isSymlink || !node.symlinkTarget) break;
      const t = node.symlinkTarget;
      cur = t.startsWith('/') ? normPath(t) : normPath(parentPath(cur) + '/' + t);
    }
    return cur;
  }

  async function osCopy(srcPath, dstPath, recursive = false) {
    await ensureFSReady();
    const s = normPath(srcPath);
    let d = normPath(dstPath);
    const srcNode = memNodes.get(s);
    if (!srcNode) throw new Error(`cp: cannot stat '${s}': No such file or directory`);
    const dstNode = memNodes.get(d);
    if (dstNode && dstNode.isDir) {
      d = normPath(d + '/' + baseName(s));
    }
    if (srcNode.isDir) {
      if (!recursive) throw new Error(`cp: -r not specified; omitting directory '${s}'`);
      await osMkdir(d);
      const prefix = s === '/' ? '/' : s + '/';
      const items = [...memNodes.values()].filter((x) => x.path.startsWith(prefix));
      for (const item of items) {
        const rel = item.path.slice(prefix.length);
        const target = normPath(d + '/' + rel);
        if (item.isDir) {
          await osMkdir(target);
        } else if (item.isSymlink) {
          await osSymlink(item.symlinkTarget || '', target);
        } else {
          const bytes = await osReadFile(item.path);
          await osWriteFile(target, bytes || new Uint8Array(0));
        }
      }
      refreshFMIfOpen();
      return d;
    }
    if (srcNode.isSymlink) {
      await osSymlink(srcNode.symlinkTarget || '', d);
      return d;
    }
    const bytes = await osReadFile(s);
    await osWriteFile(d, bytes || new Uint8Array(0));
    return d;
  }

  async function osRename(srcPath, dstPath) {
    await ensureFSReady();
    const s = normPath(srcPath);
    let d = normPath(dstPath);
    const srcNode = memNodes.get(s);
    if (!srcNode) throw new Error(`mv: cannot stat '${s}': No such file or directory`);
    const dstNode = memNodes.get(d);
    if (dstNode && dstNode.isDir && s !== d) {
      d = normPath(d + '/' + baseName(s));
    }
    if (s === d) return d;
    if (srcNode.isDir) {
      await osCopy(s, d, true);
      await osDelete(s);
    } else if (srcNode.isSymlink) {
      await osSymlink(srcNode.symlinkTarget || '', d);
      await osDelete(s);
    } else {
      const bytes = await osReadFile(s);
      await osWriteFile(d, bytes || new Uint8Array(0));
      await osDelete(s);
    }
    refreshFMIfOpen();
    return d;
  }

  // ---- Advisory POSIX flock() table for OS Terminal, Agent, and background tasks ----
  const osFileLocks = new Map(); // normPath -> Map<ownerId, 'sh' | 'ex'>
  const osLockWaiters = [];

  function notifyLockWaiters() {
    while (osLockWaiters.length) {
      const fn = osLockWaiters.shift();
      try { fn(); } catch (_) {}
    }
  }

  async function osFlock(targetPath, op, ownerId = 'default', timeoutMs = 5000) {
    await ensureFSReady();
    const key = normPath(targetPath);
    const mode = String(op || 'ex').toLowerCase();
    const nonBlock = mode.includes('nb') || mode.includes('nonblock');
    const isUnlock = mode.startsWith('un');
    const isShared = mode.startsWith('sh');
    const want = isShared ? 'sh' : 'ex';

    if (isUnlock) {
      const m = osFileLocks.get(key);
      if (m && m.has(ownerId)) {
        m.delete(ownerId);
        if (m.size === 0) osFileLocks.delete(key);
        notifyLockWaiters();
      }
      return { ok: true, path: key, mode: 'un' };
    }

    const deadline = Date.now() + Math.max(0, Number(timeoutMs) || 5000);
    while (true) {
      const m = osFileLocks.get(key);
      let conflict = false;
      if (m) {
        for (const [otherOwner, otherMode] of m.entries()) {
          if (otherOwner === ownerId) continue;
          if (want === 'ex' || otherMode === 'ex') {
            conflict = true;
            break;
          }
        }
      }
      if (!conflict) {
        if (!osFileLocks.has(key)) osFileLocks.set(key, new Map());
        osFileLocks.get(key).set(ownerId, want);
        notifyLockWaiters();
        return { ok: true, path: key, mode: want, ownerId };
      }
      if (nonBlock || Date.now() >= deadline) {
        return { ok: false, errno: 'EWOULDBLOCK', error: `flock: ${key}: Resource temporarily unavailable` };
      }
      await new Promise((resolve) => {
        const rem = Math.max(20, Math.min(250, deadline - Date.now()));
        const tid = setTimeout(resolve, rem);
        osLockWaiters.push(() => { clearTimeout(tid); resolve(); });
      });
    }
  }

  function osFlockRelease(ownerId) {
    let changed = false;
    for (const [k, m] of osFileLocks.entries()) {
      if (m.delete(ownerId)) {
        changed = true;
        if (m.size === 0) osFileLocks.delete(k);
      }
    }
    if (changed) notifyLockWaiters();
  }

  function osFlockList() {
    const out = [];
    for (const [p, m] of osFileLocks.entries()) {
      for (const [ownerId, mode] of m.entries()) {
        out.push({ path: p, ownerId, mode });
      }
    }
    return out;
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
          size: typeof node.size === 'number' ? node.size : (node.blob ? node.blob.size : (node.bytes ? node.bytes.byteLength : 0)),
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
    if (!node || node.isDir) return null;
    if (node.blob instanceof Blob) {
      return new Uint8Array(await node.blob.arrayBuffer());
    }
    if (!node.bytes) return null;
    return new Uint8Array(node.bytes);
  }

  // ---- 3. Bidirectional Shared Mount Synchronization ----
  const appVfsInfo = new WeakMap(); // Worker -> { platform, bundleId, dataDir, bundleDir }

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
            const raw = await osReadFile(node.path);
            const copy = raw ? new Uint8Array(raw) : new Uint8Array(0);
            await inst.callWorker('writeVfsFile', { path: gPath, bytes: copy.buffer }, [copy.buffer]);
          }
        } catch (_) {}
      }
    }
  }

  // Nested mounts (e.g. Documents/Downloads) shadow their parent in both directions.
  function guestRoots(inst, info) {
    return mounts.filter(m => mountAppliesToApp(m, inst, info))
      .flatMap(m => resolveGuestTargets(m, info).map(target => ({ target, host: normPath(m.hostPath) })))
      .sort((a, b) => b.target.length - a.target.length);
  }

  function mountFor(roots, path) {
    return roots.find(r => path === r.target || path.startsWith(r.target === '/' ? '/' : r.target + '/'));
  }

  function loadAppFiles(inst, info) {
    const worker = inst.worker;
    const id = inst.spec?.installationId;
    return withAppData(async () => {
      await ensureFSReady();
      const roots = guestRoots(inst, info);
      const entries = new Map(roots.map(r => [r.target, { path: r.target }]));
      const dir = installationDirs.get(id);
      const sources = roots.slice();
      if (dir) sources.push({ host: dir + '/data/sandbox', target: info.dataDir });
      for (const node of memNodes.values()) {
        let bytes;
        for (const source of sources) {
          const prefix = source.host === '/' ? '/' : source.host + '/';
          if (!node.path.startsWith(prefix)) continue;
          const path = normPath(source.target + '/' + node.path.slice(prefix.length));
          const owner = mountFor(roots, path);
          if (owner && owner !== source) continue;
          if (!node.isDir && !bytes) bytes = await osReadFile(node.path);
          entries.set(path, node.isDir ? { path } : { path, bytes: bytes || new Uint8Array() });
        }
      }
      if (worker === inst.worker) {
        appVfsInfo.set(inst.worker, info);
      }
      return [...entries.values()];
    });
  }

  async function syncAppOnBoot(inst) {
    if (appVfsInfo.has(inst?.worker)) return;
    if (!inst || !inst.worker || !inst.callWorker) return;
    await ensureFSReady();
    const worker = inst.worker;
    let info = null;
    try {
      info = await inst.callWorker('getVfsInfo', {});
    } catch (_) {}
    if (!worker || worker !== inst.worker) return;
    if (info && info.dataDir) {
      appVfsInfo.set(inst.worker, info);
    } else {
      info = { platform: inst.platform || 'android', bundleId: inst.snapshot?.bundleId || '', dataDir: '/' };
      appVfsInfo.set(inst.worker, info);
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
      const info = appVfsInfo.get(inst.worker);
      if (!info) continue;
      const roots = guestRoots(inst, info);
      for (const root of roots) {
        const prefix = root.host === '/' ? '/' : root.host + '/';
        if (nHost !== root.host && !nHost.startsWith(prefix)) continue;
        const rel = nHost === root.host ? '' : nHost.slice(prefix.length);
        const gPath = rel ? normPath(root.target + '/' + rel) : root.target;
        if (mountFor(roots, gPath) !== root) continue;
        try {
          if (op === 'write' && bytes) {
            const copy = new Uint8Array(bytes);
            await inst.callWorker('writeVfsFile', { path: gPath, bytes: copy.buffer }, [copy.buffer]);
          } else if (op === 'mkdir') {
            await inst.callWorker('mkdirVfs', { path: gPath });
          } else if (op === 'remove') {
            await inst.callWorker('deleteVfsPath', { path: gPath });
          }
        } catch (_) {}
      }
    }
  }

  function handleAppVFSChange(inst, op, path, bytes) {
    return handleAppVFSChanges(inst, [{ op, path, bytes }]);
  }

  async function handleAppVFSChanges(inst, changes) {
    const info = appVfsInfo.get(inst?.worker);
    if (!info) return;
    const roots = guestRoots(inst, info);
    const id = inst.spec?.installationId;
    const shared = [];
    await withAppData(async () => {
      const dir = installationDirs.get(id);
      const meta = dir && await osReadFile(dir + '/app.json');
      const privateDir = meta && JSON.parse(new TextDecoder().decode(meta)).id === id && dir + '/data/sandbox';
      const transient = info.platform === 'ios' ? /^(tmp|Library\/Caches)(\/|$)/ :
        info.platform === 'harmony' ? /^(cache|temp)(\/|$)/ : /^(cache|code_cache)(\/|$)/;
      const pending = new Map();
      const mtime = Date.now();
      function mkdir(path) {
        if (path === '/' || (pending.has(path) ? pending.get(path) : memNodes.has(path))) return;
        mkdir(parentPath(path));
        pending.set(path, { path, isDir: true, mode: 0o755, mtime });
      }
      for (const { op, path: guest, bytes } of changes) {
        if (!guest || guest.includes('\0') || normPath(guest) !== guest) continue;
        const root = mountFor(roots, guest);
        let path;
        if (root) {
          if (guest === root.target) continue;
          path = normPath(root.host + '/' + guest.slice(root.target.length));
          if (path === '/' || path === '/Shared') continue;
          shared.push({ op, path, bytes });
        } else {
          if (!privateDir || !info.dataDir || info.dataDir === '/' || !guest.startsWith(info.dataDir + '/')) continue;
          const rel = guest.slice(info.dataDir.length + 1);
          if (transient.test(rel)) continue;
          path = privateDir + '/' + rel;
        }
        if (op === 'mkdir') mkdir(path);
        if (op === 'write') {
          mkdir(parentPath(path));
          pending.set(path, normalizeNodeForStorage({ path, isDir: false, bytes: bytes || new Uint8Array(), mtime }));
        }
        if (op === 'remove') {
          const node = pending.has(path) ? pending.get(path) : memNodes.get(path);
          if (node?.isDir) {
            const prefix = path + '/';
            for (const key of memNodes.keys()) if (key.startsWith(prefix)) pending.set(key, null);
            for (const key of pending.keys()) if (key.startsWith(prefix)) pending.set(key, null);
          }
          pending.set(path, null);
        }
      }
      if (!pending.size) return;
      const db = await getDB();
      if (db) await new Promise((resolve, reject) => {
        const tx = db.transaction('nodes', 'readwrite');
        const store = tx.objectStore('nodes');
        tx.oncomplete = resolve;
        tx.onabort = () => reject(tx.error || new Error('File transaction failed'));
        for (const [path, node] of pending) {
          if (node) store.put(node);
          else store.delete(path);
        }
      });
      for (const [path, node] of pending) {
        if (node) memNodes.set(path, node);
        else memNodes.delete(path);
      }
      if (!db) throw new Error('IndexedDB unavailable, changes are in memory only');
    });
    for (const { op, path, bytes } of shared) {
      await broadcastHostChangeToApps(op, path, bytes || new Uint8Array(), inst.id);
    }
    refreshFMIfOpen();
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
    if (/\.(png|jpg|jpeg|webp|gif|svg|bmp|ico)$/.test(lo)) return '🖼';
    if (/\.(mp4|webm|mov|mkv|m4v|ogv)$/.test(lo)) return '🎬';
    if (/\.(mp3|wav|ogg|m4a|aac|flac)$/.test(lo)) return '🎵';
    if (/\.pdf$/.test(lo)) return '📕';
    if (/\.(md|markdown)$/.test(lo)) return '📝';
    if (/\.(json|yaml|yml|toml|xml|plist)$/.test(lo)) return '🧾';
    if (/\.(txt|log|html|htm|css|js|ts|go|py|c|cpp|h|java|kt|swift|sh|cfg|ini|csv|sql)$/.test(lo)) return '📄';
    if (/\.(db|sqlite|sqlite3)$/.test(lo)) return '🗄';
    if (/\.(apk|ipa|zip|gz|tar)$/.test(lo)) return '📦';
    return '📃';
  }

  function mimeForName(name) {
    const lo = String(name || '').toLowerCase();
    if (lo.endsWith('.png')) return 'image/png';
    if (lo.endsWith('.jpg') || lo.endsWith('.jpeg')) return 'image/jpeg';
    if (lo.endsWith('.gif')) return 'image/gif';
    if (lo.endsWith('.webp')) return 'image/webp';
    if (lo.endsWith('.svg')) return 'image/svg+xml';
    if (lo.endsWith('.bmp')) return 'image/bmp';
    if (lo.endsWith('.ico')) return 'image/x-icon';
    if (lo.endsWith('.mp4') || lo.endsWith('.m4v')) return 'video/mp4';
    if (lo.endsWith('.webm')) return 'video/webm';
    if (lo.endsWith('.mov')) return 'video/quicktime';
    if (lo.endsWith('.ogv')) return 'video/ogg';
    if (lo.endsWith('.mp3')) return 'audio/mpeg';
    if (lo.endsWith('.wav')) return 'audio/wav';
    if (lo.endsWith('.ogg')) return 'audio/ogg';
    if (lo.endsWith('.m4a')) return 'audio/mp4';
    if (lo.endsWith('.aac')) return 'audio/aac';
    if (lo.endsWith('.flac')) return 'audio/flac';
    if (lo.endsWith('.pdf')) return 'application/pdf';
    if (lo.endsWith('.html') || lo.endsWith('.htm')) return 'text/html;charset=utf-8';
    if (lo.endsWith('.json')) return 'application/json;charset=utf-8';
    if (lo.endsWith('.md') || lo.endsWith('.markdown')) return 'text/markdown;charset=utf-8';
    if (lo.endsWith('.yaml') || lo.endsWith('.yml')) return 'text/yaml;charset=utf-8';
    if (lo.endsWith('.xml') || lo.endsWith('.plist')) return 'application/xml;charset=utf-8';
    if (lo.endsWith('.txt') || lo.endsWith('.log')) return 'text/plain;charset=utf-8';
    return 'application/octet-stream';
  }

  function classifyFile(name, bytes) {
    const lo = String(name || '').toLowerCase();
    if (/\.(png|jpg|jpeg|webp|gif|svg|bmp|ico)$/.test(lo)) return 'image';
    if (/\.(mp4|webm|mov|m4v|ogv)$/.test(lo)) return 'video';
    if (/\.(mp3|wav|ogg|m4a|aac|flac)$/.test(lo)) return 'audio';
    if (/\.pdf$/.test(lo)) return 'pdf';
    if (/\.(md|markdown)$/.test(lo)) return 'markdown';
    if (/\.json$/.test(lo)) return 'json';
    if (/\.(yaml|yml)$/.test(lo)) return 'yaml';
    if (/\.(html|htm)$/.test(lo)) return 'html';
    if (/\.(txt|log|js|mjs|cjs|ts|tsx|jsx|go|py|rs|c|cc|cpp|h|hpp|java|kt|swift|xml|plist|css|scss|sh|bash|zsh|ini|conf|cfg|toml|csv|tsv|sql|gradle|properties|env|gitignore)$/.test(lo)) return 'text';
    if (bytes && bytes.byteLength <= 512 * 1024) {
      const sample = bytes.subarray(0, Math.min(bytes.byteLength, 1024));
      let nul = 0;
      for (let i = 0; i < sample.length; i++) if (sample[i] === 0) nul++;
      if (nul === 0) return 'text';
    }
    return 'document';
  }

  // ---- Built-in Rich Renderers: Markdown, JSON, YAML, Code ----
  function renderMarkdownHtml(src) {
    const lines = String(src || '').replace(/\r\n/g, '\n').split('\n');
    const out = [];
    let inCode = false;
    let codeLang = '';
    let codeBuf = [];
    let inList = null; // 'ul' | 'ol'
    let inTable = false;
    let tableRows = [];

    const inlineFmt = (s) => {
      let h = escHtml(s);
      h = h.replace(/`([^`]+)`/g, '<code class="md-inline-code">$1</code>');
      h = h.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
      h = h.replace(/__([^_]+)__/g, '<strong>$1</strong>');
      h = h.replace(/\*([^*]+)\*/g, '<em>$1</em>');
      h = h.replace(/~~([^~]+)~~/g, '<del>$1</del>');
      h = h.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener" style="color:#38bdf8;">$1</a>');
      return h;
    };
    const flushList = () => { if (inList) { out.push(`</${inList}>`); inList = null; } };
    const flushTable = () => {
      if (!inTable || tableRows.length === 0) { inTable = false; tableRows = []; return; }
      let html = '<table class="md-table"><thead><tr>';
      tableRows[0].forEach((c) => { html += `<th>${inlineFmt(c)}</th>`; });
      html += '</tr></thead><tbody>';
      for (let i = 1; i < tableRows.length; i++) {
        html += '<tr>' + tableRows[i].map((c) => `<td>${inlineFmt(c)}</td>`).join('') + '</tr>';
      }
      html += '</tbody></table>';
      out.push(html);
      inTable = false;
      tableRows = [];
    };

    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const fence = line.match(/^```(.*)$/);
      if (fence) {
        flushList(); flushTable();
        if (!inCode) { inCode = true; codeLang = fence[1].trim(); codeBuf = []; }
        else {
          out.push(`<pre class="md-code"><code>${escHtml(codeBuf.join('\n'))}</code></pre>`);
          inCode = false; codeLang = ''; codeBuf = [];
        }
        continue;
      }
      if (inCode) { codeBuf.push(line); continue; }

      if (/^\s*\|.+\|\s*$/.test(line)) {
        flushList();
        const cells = line.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim());
        if (cells.every((c) => /^:?-+:?$/.test(c))) continue; // separator row
        inTable = true;
        tableRows.push(cells);
        continue;
      } else if (inTable) {
        flushTable();
      }

      if (/^\s*([-*_])\1{2,}\s*$/.test(line)) { flushList(); out.push('<hr class="md-hr" />'); continue; }
      const hm = line.match(/^(#{1,6})\s+(.+)$/);
      if (hm) { flushList(); const lvl = hm[1].length; out.push(`<h${lvl} class="md-h${lvl}">${inlineFmt(hm[2])}</h${lvl}>`); continue; }
      const bq = line.match(/^>\s?(.*)$/);
      if (bq) { flushList(); out.push(`<blockquote class="md-bq">${inlineFmt(bq[1])}</blockquote>`); continue; }
      const ul = line.match(/^\s*[-*+]\s+(.+)$/);
      if (ul) {
        if (inList !== 'ul') { flushList(); inList = 'ul'; out.push('<ul class="md-ul">'); }
        const item = ul[1].replace(/^\[( |x|X)\]\s+/, (_, chk) => `<input type="checkbox" disabled ${chk.trim() ? 'checked' : ''} /> `);
        out.push(`<li>${inlineFmt(item)}</li>`);
        continue;
      }
      const ol = line.match(/^\s*\d+\.\s+(.+)$/);
      if (ol) {
        if (inList !== 'ol') { flushList(); inList = 'ol'; out.push('<ol class="md-ol">'); }
        out.push(`<li>${inlineFmt(ol[1])}</li>`);
        continue;
      }
      if (!line.trim()) { flushList(); continue; }
      flushList();
      out.push(`<p class="md-p">${inlineFmt(line)}</p>`);
    }
    if (inCode) out.push(`<pre class="md-code"><code>${escHtml(codeBuf.join('\n'))}</code></pre>`);
    flushList();
    flushTable();
    return out.join('\n');
  }

  function highlightJSON(text) {
    let pretty = text;
    let valid = true;
    let errMsg = '';
    try {
      pretty = JSON.stringify(JSON.parse(text), null, 2);
    } catch (e) {
      valid = false;
      errMsg = (e && e.message) || String(e);
    }
    const html = escHtml(pretty).replace(
      /("(\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d*)?(?:[eE][+-]?\d+)?)/g,
      (m) => {
        if (m.startsWith('"')) {
          if (m.endsWith(':')) return `<span class="syn-key">${m}</span>`;
          return `<span class="syn-str">${m}</span>`;
        }
        if (/^(true|false)$/.test(m)) return `<span class="syn-bool">${m}</span>`;
        if (m === 'null') return `<span class="syn-null">${m}</span>`;
        return `<span class="syn-num">${m}</span>`;
      }
    );
    return { html, valid, errMsg, pretty };
  }

  function highlightYAML(text) {
    return String(text || '').replace(/\r\n/g, '\n').split('\n').map((line) => {
      const esc = escHtml(line);
      if (/^\s*#/.test(line)) return `<span class="syn-cmt">${esc}</span>`;
      const m = esc.match(/^(\s*(?:-\s+)?)([^:#]+?)(:\s*)(.*)$/);
      if (m) {
        const [, lead, key, colon, rest] = m;
        let val = rest;
        if (/^(true|false|yes|no|on|off)$/i.test(rest.trim())) val = `<span class="syn-bool">${rest}</span>`;
        else if (/^(null|~)$/i.test(rest.trim())) val = `<span class="syn-null">${rest}</span>`;
        else if (/^-?\d+(?:\.\d+)?$/.test(rest.trim())) val = `<span class="syn-num">${rest}</span>`;
        else if (rest.trim().startsWith('#')) val = `<span class="syn-cmt">${rest}</span>`;
        else if (rest.trim()) val = `<span class="syn-str">${rest}</span>`;
        return `${lead}<span class="syn-key">${key}</span>${colon}${val}`;
      }
      if (/^\s*-\s+/.test(esc)) {
        return esc.replace(/^(\s*-\s+)(.*)$/, '$1<span class="syn-str">$2</span>');
      }
      return esc;
    }).join('\n');
  }

  function renderNumberedCode(text) {
    const lines = String(text || '').replace(/\r\n/g, '\n').split('\n');
    return lines.map((l, i) => `<div class="code-line"><span class="code-ln">${i + 1}</span><span class="code-tx">${escHtml(l) || ' '}</span></div>`).join('');
  }

  // ---- Persistent /Applications App Store Helpers ----
  const appStoreListeners = new Set();
  function emitInstalledAppsChanged() {
    for (const fn of appStoreListeners) { try { fn(); } catch (_) {} }
    refreshFMIfOpen();
  }

  async function sha256Hex(bytes) {
    const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
    if (window.crypto && crypto.subtle && typeof crypto.subtle.digest === 'function') {
      try {
        const digest = await crypto.subtle.digest('SHA-256', u8);
        return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('');
      } catch (_) {}
    }
    // Pure-JS deterministic FNV/SHA-fallback for non-HTTPS origins
    let h1 = 0xdeadbeef ^ u8.length, h2 = 0x41c6ce57 ^ u8.length;
    for (let i = 0; i < u8.length; i++) {
      h1 = Math.imul(h1 ^ u8[i], 2654435761);
      h2 = Math.imul(h2 ^ u8[i], 1597334677);
    }
    h1 = Math.imul(h1 ^ (h1 >>> 16), 2246822507) ^ Math.imul(h2 ^ (h2 >>> 13), 3266489909);
    h2 = Math.imul(h2 ^ (h2 >>> 16), 2246822507) ^ Math.imul(h1 ^ (h1 >>> 13), 3266489909);
    return (h2 >>> 0).toString(16).padStart(8, '0') + (h1 >>> 0).toString(16).padStart(8, '0') + u8.length.toString(16).padStart(8, '0');
  }

  function sanitizeAppFolderName(name) {
    return String(name || 'App').replace(/[\\/:"*?<>|]+/g, ' ').replace(/\s+/g, ' ').trim() || 'App';
  }

  function deriveDisplayName(fileName) {
    let s = String(fileName || 'App').replace(/\.(apk|ipa)$/i, '');
    // Trim common release suffixes like -v1.2.3-arm64-release-resign
    s = s.replace(/[-_ ](v?\d+\.\d+[\w.-]*|arm64|armv8|x86_64|universal|free|release|debug|resign|signed)+$/gi, '').trim();
    return s || String(fileName || 'App').replace(/\.(apk|ipa)$/i, '');
  }

  async function listInstalledApps() {
    await ensureFSReady();
    const dirs = await osListDir('/Applications');
    const apps = [];
    for (const d of dirs) {
      if (!d.isDir) continue;
      const metaBytes = await osReadFile(d.path + '/app.json');
      if (!metaBytes) continue;
      try {
        const meta = JSON.parse(new TextDecoder().decode(metaBytes));
        meta.appDir = d.path;
        // Hydrate cached icon file from VFS (/Applications/<App>/icon.<ext>)
        try {
          const cachedUrl = await readCachedAppIconUrl(d.path, meta);
          if (cachedUrl) meta.iconDataUrl = cachedUrl;
        } catch (_) {}
        apps.push(meta);
      } catch (_) {}
    }
    apps.sort((a, b) => (a.installedAt || 0) - (b.installedAt || 0));
    return apps;
  }

  async function findAppsByHash(hash) {
    const all = await listInstalledApps();
    return all.filter((a) => a.hash && a.hash === hash);
  }

  async function nextCloneName(baseName) {
    const all = await listInstalledApps();
    const used = new Set(all.map((a) => a.name.toLowerCase()));
    const cleanBase = sanitizeAppFolderName(baseName).replace(/\s*\(\d+\)$/, '').trim() || 'App';
    let idx = 1;
    while (used.has(`${cleanBase} (${idx})`.toLowerCase())) idx++;
    return { name: `${cleanBase} (${idx})`, cloneIndex: idx };
  }

  async function uniqueAppName(desired) {
    const all = await listInstalledApps();
    const used = new Set(all.map((a) => a.name.toLowerCase()));
    const clean = sanitizeAppFolderName(desired);
    if (!used.has(clean.toLowerCase())) return clean;
    let idx = 1;
    while (used.has(`${clean} (${idx})`.toLowerCase())) idx++;
    return `${clean} (${idx})`;
  }

  // Fast pure-JS ZIP Central Directory + Android Binary XML (AXML) <manifest> peeker.
  // Extracts package name, split attribute, hasDex, and whether the archive is an .apks/.xapk bundle
  // without copying or decompressing the entire 200MB+ APK.
  async function inspectAPKMetadata(bytes) {
    const out = { isZip: false, isIOS: false, isAndroid: false, isBundle: false, hasDex: false, pkg: '', split: '' };
    if (!bytes || bytes.byteLength < 22) return out;
    const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
    const dv = new DataView(u8.buffer, u8.byteOffset, u8.byteLength);
    const minPos = Math.max(0, u8.byteLength - 65557);
    let eocd = -1;
    for (let i = u8.byteLength - 22; i >= minPos; i--) {
      if (dv.getUint32(i, true) === 0x06054b50) { eocd = i; break; }
    }
    if (eocd < 0) return out;
    out.isZip = true;
    const cdSize = dv.getUint32(eocd + 12, true);
    const cdOff = dv.getUint32(eocd + 16, true);
    const cdEnd = Math.min(u8.byteLength, cdOff + cdSize);
    const dec = new TextDecoder('utf-8');
    let pos = cdOff;
    let manifestEntry = null;
    let innerApkCount = 0;
    while (pos + 46 <= cdEnd && dv.getUint32(pos, true) === 0x02014b50) {
      const compMethod = dv.getUint16(pos + 10, true);
      const compSize = dv.getUint32(pos + 20, true);
      const uncompSize = dv.getUint32(pos + 24, true);
      const nameLen = dv.getUint16(pos + 28, true);
      const extraLen = dv.getUint16(pos + 30, true);
      const commLen = dv.getUint16(pos + 32, true);
      const localHdrOff = dv.getUint32(pos + 42, true);
      const nameStart = pos + 46;
      if (nameStart + nameLen <= u8.byteLength) {
        const name = dec.decode(u8.subarray(nameStart, nameStart + nameLen));
        if (name.startsWith('Payload/') && name.includes('.app/')) {
          out.isIOS = true;
        } else if (name === 'AndroidManifest.xml') {
          out.isAndroid = true;
          manifestEntry = { compMethod, compSize, uncompSize, localHdrOff };
        } else if (name === 'classes.dex') {
          out.isAndroid = true;
          out.hasDex = true;
        } else if (name.toLowerCase().endsWith('.apk') && !name.endsWith('/')) {
          innerApkCount++;
        }
      }
      pos = nameStart + nameLen + extraLen + commLen;
    }
    if (!manifestEntry && innerApkCount > 0) {
      out.isAndroid = true;
      out.isBundle = true;
      return out;
    }
    if (!manifestEntry) return out;

    // Extract AndroidManifest.xml bytes
    try {
      const lo = manifestEntry.localHdrOff;
      if (lo + 30 > u8.byteLength || dv.getUint32(lo, true) !== 0x04034b50) return out;
      const fnLen = dv.getUint16(lo + 26, true);
      const exLen = dv.getUint16(lo + 28, true);
      const dataStart = lo + 30 + fnLen + exLen;
      if (dataStart + manifestEntry.compSize > u8.byteLength) return out;
      const compSlice = u8.subarray(dataStart, dataStart + manifestEntry.compSize);
      let axml = null;
      if (manifestEntry.compMethod === 0) {
        axml = compSlice;
      } else if (manifestEntry.compMethod === 8 && typeof DecompressionStream === 'function') {
        const ds = new DecompressionStream('deflate-raw');
        const ab = await new Response(new Blob([compSlice]).stream().pipeThrough(ds)).arrayBuffer();
        axml = new Uint8Array(ab);
      }
      if (!axml || axml.byteLength < 16) return out;
      const adv = new DataView(axml.buffer, axml.byteOffset, axml.byteLength);
      if (adv.getUint16(0, true) !== 0x0003) return out; // RES_XML_TYPE
      let off = adv.getUint16(2, true);
      const strings = [];
      const u16Dec = new TextDecoder('utf-16le');
      while (off + 8 <= axml.byteLength) {
        const ctype = adv.getUint16(off, true);
        const chdr = adv.getUint16(off + 2, true);
        const csize = adv.getUint32(off + 4, true);
        if (csize < 8 || off + csize > axml.byteLength) break;
        if (ctype === 0x0001) { // RES_STRING_POOL_TYPE
          const strCount = adv.getUint32(off + 8, true);
          const flags = adv.getUint32(off + 16, true);
          const strStart = off + adv.getUint32(off + 20, true);
          const isUtf8 = (flags & (1 << 8)) !== 0;
          for (let i = 0; i < strCount; i++) {
            const relOff = adv.getUint32(off + chdr + i * 4, true);
            let p = strStart + relOff;
            if (p >= off + csize) { strings.push(''); continue; }
            if (isUtf8) {
              // Skip char len (1-2 bytes) + read byte len (1-2 bytes)
              if ((axml[p] & 0x80) !== 0) p += 2; else p += 1;
              let blen = axml[p++];
              if ((blen & 0x80) !== 0) blen = ((blen & 0x7f) << 8) | axml[p++];
              strings.push(dec.decode(axml.subarray(p, Math.min(off + csize, p + blen))));
            } else {
              let clen = adv.getUint16(p, true); p += 2;
              if ((clen & 0x8000) !== 0) { clen = ((clen & 0x7fff) << 16) | adv.getUint16(p, true); p += 2; }
              strings.push(u16Dec.decode(axml.subarray(p, Math.min(off + csize, p + clen * 2))));
            }
          }
        } else if (ctype === 0x0102) { // RES_XML_START_ELEMENT_TYPE
          const nameIdx = adv.getUint32(off + 20, true);
          const tagName = strings[nameIdx] || '';
          if (tagName === 'manifest') {
            const attrStart = adv.getUint16(off + 24, true);
            const attrSize = adv.getUint16(off + 26, true);
            const attrCount = adv.getUint16(off + 28, true);
            const baseAttrOff = off + chdr + attrStart;
            for (let i = 0; i < attrCount; i++) {
              const ao = baseAttrOff + i * attrSize;
              if (ao + 20 > off + csize) break;
              const aName = strings[adv.getUint32(ao + 4, true)] || '';
              const rawValIdx = adv.getUint32(ao + 8, true);
              const valType = axml[ao + 15];
              const valData = adv.getUint32(ao + 16, true);
              let val = '';
              if (rawValIdx !== 0xffffffff && rawValIdx < strings.length) val = strings[rawValIdx];
              else if (valType === 0x03 && valData < strings.length) val = strings[valData];
              if (aName === 'package' && val) out.pkg = val;
              else if (aName === 'split' && val) out.split = val;
            }
            break;
          }
        }
        off += csize;
      }
    } catch (_) {}
    return out;
  }

  async function findAppsByBundleId(bundleId) {
    if (!bundleId) return [];
    const apps = await listInstalledApps();
    return apps.filter((a) => a.bundleId && a.bundleId === bundleId);
  }

  // ---- Generic APK / IPA App Icon Extractor (ARSC + AXML + Apple CgBI PNG) ----
  function parseZipCentralDirectory(u8) {
    const entries = [];
    if (!u8 || u8.byteLength < 22) return entries;
    const dv = new DataView(u8.buffer, u8.byteOffset, u8.byteLength);
    let eocd = -1;
    const minPos = Math.max(0, u8.byteLength - 65557);
    for (let i = u8.byteLength - 22; i >= minPos; i--) {
      if (dv.getUint32(i, true) === 0x06054b50) { eocd = i; break; }
    }
    if (eocd < 0) return entries;
    const cdSize = dv.getUint32(eocd + 12, true);
    const cdOff = dv.getUint32(eocd + 16, true);
    const cdEnd = Math.min(u8.byteLength, cdOff + cdSize);
    const dec = new TextDecoder('utf-8');
    let pos = cdOff;
    while (pos + 46 <= cdEnd && dv.getUint32(pos, true) === 0x02014b50) {
      const compMethod = dv.getUint16(pos + 10, true);
      const compSize = dv.getUint32(pos + 20, true);
      const uncompSize = dv.getUint32(pos + 24, true);
      const nameLen = dv.getUint16(pos + 28, true);
      const extraLen = dv.getUint16(pos + 30, true);
      const commLen = dv.getUint16(pos + 32, true);
      const localHdrOff = dv.getUint32(pos + 42, true);
      const nameStart = pos + 46;
      if (nameStart + nameLen <= u8.byteLength) {
        entries.push({
          name: dec.decode(u8.subarray(nameStart, nameStart + nameLen)),
          compMethod, compSize, uncompSize, localHdrOff, crc: dv.getUint32(pos + 16, true),
        });
      }
      pos = nameStart + nameLen + extraLen + commLen;
    }
    return entries;
  }

  // The UI already owns the immutable APK bytes. Loading a WebView must not
  // wait for a busy guest VM to finish its current native callback.
  const assetIndexes = new WeakMap();
  const crcTable = Uint32Array.from({ length: 256 }, (_, n) => {
    for (let bit = 0; bit < 8; bit++) n = (n >>> 1) ^ ((n & 1) ? 0xedb88320 : 0);
    return n;
  });

  async function readAPKWebAsset(spec, rawURL) {
    const url = new URL(rawURL);
    if (url.protocol !== 'file:' || url.host || !url.pathname.startsWith('/android_asset/')) return null;
    let name;
    try { name = decodeURIComponent(url.pathname.slice('/android_asset/'.length)); }
    catch { return null; }
    if (!name || name.includes('\0') || name.includes('\\') || name.split('/').some(s => !s || s === '.' || s === '..')) return null;
    const packages = [spec.bytes, ...(spec.splits || []).map(sp => sp?.bytes)];
    // The last split shadows earlier packages, including when it is corrupt.
    for (let i = packages.length - 1; i >= 0; i--) {
      const pkg = packages[i];
      if (!pkg) continue;
      const bytes = pkg instanceof Uint8Array ? pkg : new Uint8Array(pkg);
      let index = assetIndexes.get(pkg);
      if (!index) {
        index = new Map();
        for (const entry of parseZipCentralDirectory(bytes)) {
          if (entry.name.startsWith('assets/')) index.set(entry.name.slice(7), entry);
        }
        assetIndexes.set(pkg, index);
      }
      const entry = index.get(name);
      if (!entry) continue;
      if (entry.uncompSize > 32 << 20 || entry.compSize > 33 << 20) return null;
      try {
        const data = await extractZipEntryBytes(bytes, entry, true);
        if (!data || data.length !== entry.uncompSize) return null;
        let crc = -1;
        for (let start = 0; start < data.length; start += 1 << 20) {
          if (start) await new Promise(resolve => setTimeout(resolve, 0));
          const end = Math.min(start + (1 << 20), data.length);
          for (let j = start; j < end; j++) crc = crcTable[(crc ^ data[j]) & 255] ^ (crc >>> 8);
        }
        return (~crc >>> 0) === entry.crc ? data : null;
      } catch { return null; }
    }
    return null;
  }

  async function extractZipEntryBytes(u8, entry, bounded = false) {
    if (!u8 || !entry) return null;
    const dv = new DataView(u8.buffer, u8.byteOffset, u8.byteLength);
    const lo = entry.localHdrOff;
    if (lo + 30 > u8.byteLength || dv.getUint32(lo, true) !== 0x04034b50) return null;
    const fnLen = dv.getUint16(lo + 26, true);
    const exLen = dv.getUint16(lo + 28, true);
    const dataStart = lo + 30 + fnLen + exLen;
    if (dataStart + entry.compSize > u8.byteLength) return null;
    const compSlice = u8.subarray(dataStart, dataStart + entry.compSize);
    if (entry.compMethod === 0) return compSlice;
    if (entry.compMethod === 8 && typeof DecompressionStream === 'function') {
      const ds = new DecompressionStream('deflate-raw');
      const stream = new Blob([compSlice]).stream().pipeThrough(ds);
      if (!bounded) return new Uint8Array(await new Response(stream).arrayBuffer());
      const reader = stream.getReader();
      const bytes = new Uint8Array(entry.uncompSize);
      let offset = 0;
      while (true) {
        const { value, done } = await reader.read();
        if (done) return offset === bytes.length ? bytes : null;
        if (value.length > bytes.length - offset) {
          await reader.cancel();
          return null;
        }
        bytes.set(value, offset);
        offset += value.length;
      }
    }
    return null;
  }

  function parseResStringPool(buf, off, csize, chdr) {
    const dv = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
    const strCount = dv.getUint32(off + 8, true);
    const flags = dv.getUint32(off + 16, true);
    const strStart = off + dv.getUint32(off + 20, true);
    const isUtf8 = (flags & (1 << 8)) !== 0;
    const dec = new TextDecoder('utf-8');
    const u16Dec = new TextDecoder('utf-16le');
    const strings = new Array(strCount);
    for (let i = 0; i < strCount; i++) {
      const relOff = dv.getUint32(off + chdr + i * 4, true);
      let p = strStart + relOff;
      if (p >= off + csize) { strings[i] = ''; continue; }
      if (isUtf8) {
        if ((buf[p] & 0x80) !== 0) p += 2; else p += 1;
        let blen = buf[p++];
        if ((blen & 0x80) !== 0) blen = ((blen & 0x7f) << 8) | buf[p++];
        strings[i] = dec.decode(buf.subarray(p, Math.min(off + csize, p + blen)));
      } else {
        let clen = dv.getUint16(p, true); p += 2;
        if ((clen & 0x8000) !== 0) { clen = ((clen & 0x7fff) << 16) | dv.getUint16(p, true); p += 2; }
        strings[i] = u16Dec.decode(buf.subarray(p, Math.min(off + csize, p + clen * 2)));
      }
    }
    return strings;
  }

  function extractAxmlAttrResIds(axml, wantTags, wantAttrs) {
    const found = [];
    if (!axml || axml.byteLength < 16) return found;
    const dv = new DataView(axml.buffer, axml.byteOffset, axml.byteLength);
    if (dv.getUint16(0, true) !== 0x0003) return found;
    let off = dv.getUint16(2, true);
    let strings = [];
    while (off + 8 <= axml.byteLength) {
      const ctype = dv.getUint16(off, true);
      const chdr = dv.getUint16(off + 2, true);
      const csize = dv.getUint32(off + 4, true);
      if (csize < 8 || off + csize > axml.byteLength) break;
      if (ctype === 0x0001) {
        strings = parseResStringPool(axml, off, csize, chdr);
      } else if (ctype === 0x0102) {
        const nameIdx = dv.getUint32(off + 20, true);
        const tagName = strings[nameIdx] || '';
        if (!wantTags || wantTags.includes(tagName)) {
          const attrStart = dv.getUint16(off + 24, true);
          const attrSize = dv.getUint16(off + 26, true);
          const attrCount = dv.getUint16(off + 28, true);
          const baseAttrOff = off + chdr + attrStart;
          for (let i = 0; i < attrCount; i++) {
            const ao = baseAttrOff + i * attrSize;
            if (ao + 20 > off + csize) break;
            const aName = strings[dv.getUint32(ao + 4, true)] || '';
            const valType = axml[ao + 15];
            const valData = dv.getUint32(ao + 16, true);
            if (wantAttrs.includes(aName)) {
              if (valType === 0x01 && valData !== 0) found.push({ tag: tagName, attr: aName, resId: valData });
              else if (valType === 0x03 && valData < strings.length) found.push({ tag: tagName, attr: aName, str: strings[valData] });
            }
          }
        }
      }
      off += csize;
    }
    return found;
  }

  function resolveArscPathsForResIds(arsc, targetResIds) {
    const results = [];
    if (!arsc || arsc.byteLength < 12 || !targetResIds.length) return results;
    const dv = new DataView(arsc.buffer, arsc.byteOffset, arsc.byteLength);
    if (dv.getUint16(0, true) !== 0x0002) return results; // RES_TABLE_TYPE
    const wantSet = new Set(targetResIds);
    let off = dv.getUint16(2, true);
    let globalStrings = [];
    while (off + 8 <= arsc.byteLength) {
      const ctype = dv.getUint16(off, true);
      const chdr = dv.getUint16(off + 2, true);
      const csize = dv.getUint32(off + 4, true);
      if (csize < 8 || off + csize > arsc.byteLength) break;
      if (ctype === 0x0001 && !globalStrings.length) {
        globalStrings = parseResStringPool(arsc, off, csize, chdr);
      } else if (ctype === 0x0200) { // RES_TABLE_PACKAGE_TYPE
        const pkgId = dv.getUint32(off + 8, true) & 0xff;
        let sub = off + chdr;
        const pkgEnd = off + csize;
        while (sub + 8 <= pkgEnd) {
          const stype = dv.getUint16(sub, true);
          const shdr = dv.getUint16(sub + 2, true);
          const ssize = dv.getUint32(sub + 4, true);
          if (ssize < 8 || sub + ssize > pkgEnd) break;
          if (stype === 0x0201 && ssize >= 20) { // RES_TABLE_TYPE_TYPE
            const typeId = arsc[sub + 8];
            const flags = arsc[sub + 9];
            const isSparse = (flags & 0x01) !== 0;
            const isOffset16 = (flags & 0x02) !== 0;
            const entryCount = dv.getUint32(sub + 12, true);
            const entriesStart = dv.getUint32(sub + 16, true);
            const density = shdr >= 38 ? dv.getUint16(sub + 36, true) : 0;
            for (const rid of wantSet) {
              if (((rid >>> 24) & 0xff) !== pkgId || ((rid >>> 16) & 0xff) !== typeId) continue;
              const entryIdx = rid & 0xffff;
              let rel = 0xffffffff;
              if (isSparse) {
                for (let k = 0; k < entryCount; k++) {
                  const ko = sub + shdr + k * 4;
                  if (ko + 4 > sub + ssize) break;
                  if (dv.getUint16(ko, true) === entryIdx) { rel = dv.getUint16(ko + 2, true) * 4; break; }
                }
              } else if (entryIdx < entryCount) {
                if (isOffset16) {
                  const raw = dv.getUint16(sub + shdr + entryIdx * 2, true);
                  rel = raw === 0xffff ? 0xffffffff : raw * 4;
                } else {
                  rel = dv.getUint32(sub + shdr + entryIdx * 4, true);
                }
              }
              if (rel === 0xffffffff) continue;
              const eo = sub + entriesStart + rel;
              if (eo + 16 > sub + ssize) continue;
              const eSize = dv.getUint16(eo, true);
              const eFlags = dv.getUint16(eo + 2, true);
              if ((eFlags & 0x0001) !== 0) continue; // complex bag
              const vo = eo + eSize;
              if (vo + 8 > sub + ssize) continue;
              const valType = arsc[vo + 3];
              const valData = dv.getUint32(vo + 4, true);
              if (valType === 0x03 && valData < globalStrings.length) {
                results.push({ resId: rid, path: globalStrings[valData], density });
              }
            }
          }
          sub += ssize;
        }
      }
      off += csize;
    }
    return results;
  }

  function bytesToBase64(u8) {
    let bin = '';
    const chunk = 0x8000;
    for (let i = 0; i < u8.length; i += chunk) {
      bin += String.fromCharCode.apply(null, u8.subarray(i, i + chunk));
    }
    return btoa(bin);
  }

  async function decodeAppleCgBIToDataUrl(pngBytes) {
    if (!pngBytes || pngBytes.byteLength < 33) return '';
    const dv = new DataView(pngBytes.buffer, pngBytes.byteOffset, pngBytes.byteLength);
    // Check PNG signature + CgBI chunk at offset 12
    const isCgBI = pngBytes[12] === 0x43 && pngBytes[13] === 0x67 && pngBytes[14] === 0x42 && pngBytes[15] === 0x49;
    if (!isCgBI) return '';
    let w = 0, h = 0, bitDepth = 8, colorType = 6;
    const idats = [];
    let pos = 8;
    while (pos + 12 <= pngBytes.byteLength) {
      const len = dv.getUint32(pos, false);
      const t0 = pngBytes[pos + 4], t1 = pngBytes[pos + 5], t2 = pngBytes[pos + 6], t3 = pngBytes[pos + 7];
      const tag = String.fromCharCode(t0, t1, t2, t3);
      const dataStart = pos + 8;
      if (dataStart + len > pngBytes.byteLength) break;
      if (tag === 'IHDR' && len >= 13) {
        w = dv.getUint32(dataStart, false);
        h = dv.getUint32(dataStart + 4, false);
        bitDepth = pngBytes[dataStart + 8];
        colorType = pngBytes[dataStart + 9];
      } else if (tag === 'IDAT') {
        idats.push(pngBytes.subarray(dataStart, dataStart + len));
      } else if (tag === 'IEND') {
        break;
      }
      pos += 12 + len;
    }
    if (!w || !h || w > 2048 || h > 2048 || bitDepth !== 8 || (colorType !== 6 && colorType !== 2)) return '';
    if (typeof DecompressionStream !== 'function' || typeof document === 'undefined') return '';
    const totalLen = idats.reduce((a, b) => a + b.byteLength, 0);
    const merged = new Uint8Array(totalLen);
    let o = 0;
    for (const c of idats) { merged.set(c, o); o += c.byteLength; }
    const ds = new DecompressionStream('deflate-raw');
    const raw = new Uint8Array(await new Response(new Blob([merged]).stream().pipeThrough(ds)).arrayBuffer());
    const bpp = colorType === 6 ? 4 : 3;
    const stride = w * bpp;
    if (raw.byteLength < h * (stride + 1)) return '';
    const recon = new Uint8Array(h * stride);
    const paeth = (a, b, c) => {
      const p = a + b - c;
      const pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c);
      return (pa <= pb && pa <= pc) ? a : (pb <= pc ? b : c);
    };
    for (let y = 0; y < h; y++) {
      const f = raw[y * (stride + 1)];
      const srcOff = y * (stride + 1) + 1;
      const dstOff = y * stride;
      for (let x = 0; x < stride; x++) {
        const cur = raw[srcOff + x];
        const left = x >= bpp ? recon[dstOff + x - bpp] : 0;
        const up = y > 0 ? recon[dstOff - stride + x] : 0;
        const upLeft = (x >= bpp && y > 0) ? recon[dstOff - stride + x - bpp] : 0;
        let v = cur;
        if (f === 1) v = (cur + left) & 0xff;
        else if (f === 2) v = (cur + up) & 0xff;
        else if (f === 3) v = (cur + ((left + up) >> 1)) & 0xff;
        else if (f === 4) v = (cur + paeth(left, up, upLeft)) & 0xff;
        recon[dstOff + x] = v;
      }
    }
    const canvas = document.createElement('canvas');
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext('2d');
    if (!ctx) return '';
    const img = ctx.createImageData(w, h);
    const dst = img.data;
    for (let i = 0, j = 0; i < w * h; i++, j += 4) {
      const si = i * bpp;
      const b = recon[si], g = recon[si + 1], r = recon[si + 2];
      const a = bpp === 4 ? recon[si + 3] : 255;
      if (a > 0 && a < 255) {
        dst[j] = Math.min(255, Math.round((r * 255) / a));
        dst[j + 1] = Math.min(255, Math.round((g * 255) / a));
        dst[j + 2] = Math.min(255, Math.round((b * 255) / a));
      } else {
        dst[j] = r; dst[j + 1] = g; dst[j + 2] = b;
      }
      dst[j + 3] = a;
    }
    ctx.putImageData(img, 0, 0);
    return canvas.toDataURL('image/png');
  }

  async function imageBytesToIconDataUrl(bytes, name) {
    if (!bytes || bytes.byteLength < 16) return '';
    const lo = (name || '').toLowerCase();
    // Handle Apple CgBI-optimized PNGs
    if (bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[12] === 0x43 && bytes[13] === 0x67 && bytes[14] === 0x42 && bytes[15] === 0x49) {
      try {
        const decoded = await decodeAppleCgBIToDataUrl(bytes);
        if (decoded) return decoded;
      } catch (_) {}
    }
    let mime = 'image/png';
    if (lo.endsWith('.webp') || (bytes[0] === 0x52 && bytes[1] === 0x49 && bytes[8] === 0x57 && bytes[9] === 0x45)) mime = 'image/webp';
    else if (lo.endsWith('.jpg') || lo.endsWith('.jpeg') || (bytes[0] === 0xff && bytes[1] === 0xd8)) mime = 'image/jpeg';
    // Resize large icons cleanly to <=128px PNG so IndexedDB metadata stays tiny
    if (bytes.byteLength > 48 * 1024 && typeof createImageBitmap === 'function' && typeof document !== 'undefined') {
      try {
        const bmp = await createImageBitmap(new Blob([bytes], { type: mime }));
        const size = Math.min(128, Math.max(bmp.width, bmp.height) || 128);
        const c = document.createElement('canvas');
        c.width = size; c.height = size;
        const ctx = c.getContext('2d');
        if (ctx) {
          ctx.drawImage(bmp, 0, 0, size, size);
          bmp.close && bmp.close();
          return c.toDataURL('image/png');
        }
        bmp.close && bmp.close();
      } catch (_) {}
    }
    return `data:${mime};base64,${bytesToBase64(bytes)}`;
  }

  async function extractAppIconDataUrl(pkgBytes, platform, splits = []) {
    try {
      const archives = [{ u8: pkgBytes, entries: parseZipCentralDirectory(pkgBytes) }];
      for (const sp of (splits || [])) {
        if (sp && sp.bytes) {
          const su8 = sp.bytes instanceof Uint8Array ? sp.bytes : new Uint8Array(sp.bytes);
          archives.push({ u8: su8, entries: parseZipCentralDirectory(su8) });
        }
      }

      if (platform === 'ios') {
        let best = null;
        let bestScore = -1;
        for (const arch of archives) {
          for (const e of arch.entries) {
            const lo = e.name.toLowerCase();
            if (!lo.startsWith('payload/') || !lo.endsWith('.png') || lo.includes('/_codesignature/')) continue;
            const parts = e.name.split('/');
            if (parts.length !== 3) continue; // top-level Payload/<App>.app/<file>.png
            const base = parts[2].toLowerCase();
            if (!base.includes('icon')) continue;
            let score = 20;
            if (base.startsWith('appicon')) score += 60;
            if (base.includes('60x60@3x') || base.includes('180')) score += 45;
            else if (base.includes('76x76@2x') || base.includes('83.5x83.5@2x') || base.includes('120') || base.includes('@3x')) score += 38;
            else if (base.includes('60x60@2x') || base.includes('@2x')) score += 30;
            if (base.includes('light') || base.includes('flatlight')) score += 10;
            if (base.includes('dark') || base.includes('tinted')) score -= 18;
            if (base.includes('small') || base.includes('20x20') || base.includes('29x29')) score -= 25;
            score += Math.min(20, Math.floor((e.uncompSize || 0) / 2048));
            if (score > bestScore) { bestScore = score; best = { u8: arch.u8, entry: e }; }
          }
        }
        if (best) {
          const raw = await extractZipEntryBytes(best.u8, best.entry);
          if (raw) return await imageBytesToIconDataUrl(raw, best.entry.name);
        }
        return '';
      }

      if (platform === 'harmony') {
        // HAP / HPA: resources/base/media/app_icon.(png|webp) inside HAP or nested inner .hap
        const innerArchives = [];
        for (const arch of archives) {
          const innerHap = arch.entries.find((e) => /\.hap$/i.test(e.name));
          if (innerHap) {
            const ib = await extractZipEntryBytes(arch.u8, innerHap);
            if (ib) innerArchives.push({ u8: ib, entries: parseZipCentralDirectory(ib) });
          }
        }
        const hapArchives = innerArchives.length ? innerArchives : archives;
        const wanted = [
          'resources/base/media/app_icon.png',
          'resources/base/media/icon.png',
          'resources/base/media/startIcon.png',
        ];
        for (const want of wanted) {
          for (const arch of hapArchives) {
            const e = arch.entries.find((x) => x.name.toLowerCase() === want.toLowerCase());
            if (e) {
              const raw = await extractZipEntryBytes(arch.u8, e);
              if (raw) return await imageBytesToIconDataUrl(raw, e.name);
            }
          }
        }
        for (const arch of hapArchives) {
          for (const e of arch.entries) {
            const lo = e.name.toLowerCase();
            if (!lo.startsWith('resources/base/media/') || !/\.(png|webp)$/.test(lo)) continue;
            const raw = await extractZipEntryBytes(arch.u8, e);
            if (raw) return await imageBytesToIconDataUrl(raw, e.name);
          }
        }
        return '';
      }

      // Android: 1) Authoritative AndroidManifest.xml <application android:icon/roundIcon> -> resources.arsc lookup
      const entryMap = new Map();
      for (const arch of archives) {
        for (const e of arch.entries) {
          if (!entryMap.has(e.name)) entryMap.set(e.name, { u8: arch.u8, entry: e });
        }
      }
      const manifestRec = entryMap.get('AndroidManifest.xml');
      const arscRec = entryMap.get('resources.arsc');
      if (manifestRec && arscRec) {
        const axml = await extractZipEntryBytes(manifestRec.u8, manifestRec.entry);
        const iconAttrs = extractAxmlAttrResIds(axml, ['application'], ['icon', 'roundIcon']);
        const resIds = iconAttrs.filter((x) => x.resId).map((x) => x.resId);
        if (resIds.length > 0) {
          const arsc = await extractZipEntryBytes(arscRec.u8, arscRec.entry);
          let candidates = resolveArscPathsForResIds(arsc, resIds);
          // Also check splits' resources.arsc if any
          for (let i = 1; i < archives.length; i++) {
            const spArsc = archives[i].entries.find((e) => e.name === 'resources.arsc');
            if (spArsc) {
              const spArscBytes = await extractZipEntryBytes(archives[i].u8, spArsc);
              candidates = candidates.concat(resolveArscPathsForResIds(spArscBytes, resIds));
            }
          }
          const isRaster = (p) => /\.(png|webp|jpg|jpeg)$/i.test(p || '');
          let rasterCands = candidates.filter((c) => isRaster(c.path) && entryMap.has(c.path));
          // If only adaptive-icon XML exists, follow its <foreground android:drawable="@0x7f..."/>
          if (!rasterCands.length) {
            const xmlCands = candidates.filter((c) => /\.xml$/i.test(c.path || '') && entryMap.has(c.path));
            const fgIds = [];
            for (const xc of xmlCands) {
              const xRec = entryMap.get(xc.path);
              const xBytes = await extractZipEntryBytes(xRec.u8, xRec.entry);
              const fgAttrs = extractAxmlAttrResIds(xBytes, ['foreground'], ['drawable']);
              for (const fa of fgAttrs) if (fa.resId) fgIds.push(fa.resId);
            }
            if (fgIds.length) {
              const fgCands = resolveArscPathsForResIds(arsc, fgIds);
              rasterCands = fgCands.filter((c) => isRaster(c.path) && entryMap.has(c.path));
            }
          }
          if (rasterCands.length) {
            rasterCands.sort((a, b) => {
              const score = (c) => {
                const lo = c.path.toLowerCase();
                let s = (c.density && c.density < 65000) ? c.density : 0;
                if (lo.includes('xxxhdpi')) s += 640;
                else if (lo.includes('xxhdpi')) s += 480;
                else if (lo.includes('xhdpi')) s += 320;
                else if (lo.includes('hdpi')) s += 240;
                if (lo.endsWith('.png') || lo.endsWith('.webp')) s += 50;
                return s;
              };
              return score(b) - score(a);
            });
            const pick = entryMap.get(rasterCands[0].path);
            const raw = await extractZipEntryBytes(pick.u8, pick.entry);
            if (raw) {
              const url = await imageBytesToIconDataUrl(raw, pick.entry.name);
              if (url) return url;
            }
          }
        }
      }

      // 2) Fallback filename scoring (ic_launcher / app_icon across mipmap/drawable)
      let best = null;
      let bestScore = -1;
      for (const arch of archives) {
        for (const e of arch.entries) {
          const lo = e.name.toLowerCase();
          if (!/\.(png|webp|jpg|jpeg)$/.test(lo) || !lo.startsWith('res/')) continue;
          const base = lo.slice(lo.lastIndexOf('/') + 1);
          if (/(background|monochrome|notif|status|badge|splash|banner|edit_mode)/.test(base)) continue;
          let score = 0;
          if (/^ic_launcher(_round)?\.(png|webp|jpg)$/.test(base)) score += 120;
          else if (base.includes('ic_launcher')) score += 90;
          else if (base.includes('app_icon') || base.includes('ic_app') || base.includes('icon_app')) score += 75;
          else if (base.includes('launcher')) score += 50;
          else continue;
          if (lo.includes('mipmap')) score += 25;
          if (lo.includes('xxxhdpi')) score += 40;
          else if (lo.includes('xxhdpi')) score += 35;
          else if (lo.includes('xhdpi')) score += 25;
          else if (lo.includes('hdpi')) score += 15;
          if (score > bestScore) { bestScore = score; best = { u8: arch.u8, entry: e }; }
        }
      }
      if (best) {
        const raw = await extractZipEntryBytes(best.u8, best.entry);
        if (raw) return await imageBytesToIconDataUrl(raw, best.entry.name);
      }
    } catch (_) {}
    return '';
  }

  const iconUrlCache = new Map(); // path -> { mtime, dataUrl }

  function dataUrlToBytesAndExt(dataUrl) {
    const m = /^data:(image\/[a-zA-Z0-9.+-]+);base64,(.+)$/.exec(String(dataUrl || ''));
    if (!m) return null;
    const mime = m[1].toLowerCase();
    const ext = mime === 'image/webp' ? 'webp'
      : (mime === 'image/jpeg' || mime === 'image/jpg') ? 'jpg'
      : mime === 'image/svg+xml' ? 'svg'
      : 'png';
    try {
      const bin = atob(m[2]);
      const u8 = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
      return { bytes: u8, ext, mime };
    } catch (_) {
      return null;
    }
  }

  async function saveAppIconFile(appDir, dataUrl) {
    if (!appDir || !dataUrl) return '';
    const parsed = dataUrlToBytesAndExt(dataUrl);
    if (!parsed || !parsed.bytes.byteLength) return '';
    const nDir = normPath(appDir);
    const iconPath = `${nDir}/icon.${parsed.ext}`;
    const now = Date.now();
    await dbPut({ path: iconPath, isDir: false, bytes: parsed.bytes, mtime: now });
    iconUrlCache.set(iconPath, { mtime: now, dataUrl });
    return iconPath;
  }

  async function readCachedAppIconUrl(appDir, meta) {
    const nDir = normPath(appDir);
    const candidates = [];
    if (meta && meta.iconPath) candidates.push(normPath(meta.iconPath));
    candidates.push(`${nDir}/icon.png`, `${nDir}/icon.webp`, `${nDir}/icon.jpg`, `${nDir}/icon.svg`);
    const seen = new Set();
    for (const p of candidates) {
      if (!p || seen.has(p)) continue;
      seen.add(p);
      const node = memNodes.get(p);
      if (!node || node.isDir) continue;
      const hit = iconUrlCache.get(p);
      if (hit && hit.mtime === node.mtime) return hit.dataUrl;
      const bytes = await osReadFile(p);
      if (!bytes || !bytes.byteLength) continue;
      const mime = p.endsWith('.webp') ? 'image/webp'
        : (p.endsWith('.jpg') || p.endsWith('.jpeg')) ? 'image/jpeg'
        : p.endsWith('.svg') ? 'image/svg+xml'
        : 'image/png';
      const dataUrl = `data:${mime};base64,${bytesToBase64(bytes)}`;
      iconUrlCache.set(p, { mtime: node.mtime, dataUrl });
      if (meta && !meta.iconPath) meta.iconPath = p;
      return dataUrl;
    }
    // Migrate legacy inline iconDataUrl in app.json into a standalone icon file
    if (meta && meta.iconDataUrl) {
      const savedPath = await saveAppIconFile(nDir, meta.iconDataUrl);
      if (savedPath) {
        meta.iconPath = savedPath;
        const persisted = { ...meta };
        delete persisted.iconDataUrl;
        await dbPut({
          path: nDir + '/app.json',
          isDir: false,
          bytes: new TextEncoder().encode(JSON.stringify(persisted, null, 2)),
          mtime: Date.now(),
        });
      }
      return meta.iconDataUrl;
    }
    return '';
  }

  async function ensureAppIcon(meta) {
    if (!meta || !meta.appDir) return '';
    if (meta.iconDataUrl) return meta.iconDataUrl;
    const cached = await readCachedAppIconUrl(meta.appDir, meta);
    if (cached) {
      meta.iconDataUrl = cached;
      return cached;
    }
    if (meta.iconChecked) return '';
    try {
      const loaded = await loadInstalledAppBytes(meta.appDir);
      if (!loaded || !loaded.bytes) return '';
      const iconDataUrl = await extractAppIconDataUrl(loaded.bytes, loaded.meta.platform, loaded.splits || []);
      const iconPath = iconDataUrl ? await saveAppIconFile(meta.appDir, iconDataUrl) : '';
      loaded.meta.iconPath = iconPath;
      delete loaded.meta.iconDataUrl;
      loaded.meta.iconChecked = true;
      await dbPut({
        path: normPath(meta.appDir) + '/app.json',
        isDir: false,
        bytes: new TextEncoder().encode(JSON.stringify(loaded.meta, null, 2)),
        mtime: Date.now(),
      });
      if (iconDataUrl) emitInstalledAppsChanged();
      return iconDataUrl;
    } catch (_) {
      return '';
    }
  }

  async function installApp({ name, originalName, platform, bundleId, hash, bytes, splits = [], isClone = false, cloneIndex = 0 }) {
    await ensureFSReady();
    const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
    const finalName = await uniqueAppName(name || deriveDisplayName(originalName));
    const appDir = normPath('/Applications/' + finalName);
    const plat = (platform === 'ios' || platform === 'android' || platform === 'harmony' || platform === 'linux' || platform === 'win32') ? platform : 'android';
    let ext = 'apk';
    if (plat === 'ios') ext = 'ipa';
    else if (plat === 'harmony') ext = /\.hpa$/i.test(String(originalName || '')) ? 'hpa' : 'hap';
    const pkgPath = `${appDir}/package.${ext}`;
    const splitsMeta = [];
    let totalSize = u8.byteLength;
    await osMkdir(appDir);
    await osMkdir(`${appDir}/data`);
    if (Array.isArray(splits) && splits.length > 0) {
      await osMkdir(`${appDir}/splits`);
      for (const sp of splits) {
        if (!sp || !sp.bytes) continue;
        const su8 = sp.bytes instanceof Uint8Array ? sp.bytes : new Uint8Array(sp.bytes);
        const sname = sanitizeAppFolderName(sp.name || 'split.apk') || 'split.apk';
        const spPath = `${appDir}/splits/${sname}`;
        await dbPut({ path: spPath, isDir: false, bytes: su8, mtime: Date.now() });
        splitsMeta.push({ name: sname, path: spPath, size: su8.byteLength });
        totalSize += su8.byteLength;
      }
    }
    const iconDataUrl = await extractAppIconDataUrl(u8, plat, splits);
    const iconPath = iconDataUrl ? await saveAppIconFile(appDir, iconDataUrl) : '';
    const meta = {
      id: 'app_' + Date.now() + '_' + Math.random().toString(36).slice(2, 7),
      name: finalName,
      originalName: originalName || `${finalName}.${ext}`,
      platform: plat,
      bundleId: bundleId || '',
      hash: hash || (await sha256Hex(u8)),
      size: totalSize,
      appDir,
      pkgPath,
      dataDir: `${appDir}/data`,
      splits: splitsMeta,
      iconPath: iconPath || '',
      iconChecked: true,
      installedAt: Date.now(),
      isClone: !!isClone,
      cloneIndex: cloneIndex || 0,
      userRenamed: false,
    };
    await dbPut({ path: pkgPath, isDir: false, bytes: u8, mtime: Date.now() });
    await dbPut({ path: `${appDir}/app.json`, isDir: false, bytes: new TextEncoder().encode(JSON.stringify(meta, null, 2)), mtime: Date.now() });
    emitInstalledAppsChanged();
    return { ...meta, iconDataUrl: iconDataUrl || '' };
  }

  async function mergeSplitsIntoApp(appDir, splitItems) {
    await ensureFSReady();
    const nDir = normPath(appDir);
    const metaBytes = await osReadFile(nDir + '/app.json');
    if (!metaBytes) return null;
    const meta = JSON.parse(new TextDecoder().decode(metaBytes));
    if (!Array.isArray(meta.splits)) meta.splits = [];
    await osMkdir(`${nDir}/splits`);
    for (const sp of (splitItems || [])) {
      if (!sp || !sp.bytes) continue;
      const su8 = sp.bytes instanceof Uint8Array ? sp.bytes : new Uint8Array(sp.bytes);
      const sname = sanitizeAppFolderName(sp.name || 'split.apk') || 'split.apk';
      const spPath = `${nDir}/splits/${sname}`;
      await dbPut({ path: spPath, isDir: false, bytes: su8, mtime: Date.now() });
      const idx = meta.splits.findIndex((x) => x.name === sname);
      const entry = { name: sname, path: spPath, size: su8.byteLength };
      if (idx >= 0) meta.splits[idx] = entry;
      else meta.splits.push(entry);
    }
    const baseNode = memNodes.get(meta.pkgPath);
    let totalSize = baseNode ? (baseNode.size || (baseNode.bytes ? baseNode.bytes.byteLength : 0)) : 0;
    for (const s of meta.splits) totalSize += s.size || 0;
    if (totalSize > 0) meta.size = totalSize;
    let iconDataUrl = await readCachedAppIconUrl(nDir, meta);
    if (!iconDataUrl) {
      const baseBytes = await osReadFile(meta.pkgPath);
      if (baseBytes) {
        const allSplits = [];
        for (const s of meta.splits) {
          const sb = await osReadFile(s.path);
          if (sb) allSplits.push({ name: s.name, bytes: sb });
        }
        const extracted = await extractAppIconDataUrl(baseBytes, meta.platform, allSplits);
        if (extracted) {
          iconDataUrl = extracted;
          meta.iconPath = await saveAppIconFile(nDir, extracted);
          delete meta.iconDataUrl;
          meta.iconChecked = true;
        }
      }
    }
    await dbPut({ path: `${nDir}/app.json`, isDir: false, bytes: new TextEncoder().encode(JSON.stringify(meta, null, 2)), mtime: Date.now() });
    emitInstalledAppsChanged();
    return { ...meta, iconDataUrl: iconDataUrl || '' };
  }

  // Serialize file and preference writes with directory moves and removal. A running
  // Worker only supplies values, never the path of the installation.
  const installationDirs = new Map();
  let appDataQueue = Promise.resolve();

  function withAppData(fn) {
    const result = appDataQueue.then(fn);
    appDataQueue = result.catch(() => {});
    return result;
  }

  function readPreferences(id) {
    return withAppData(async () => {
      const dir = installationDirs.get(id);
      if (!dir) return '';
      const bytes = await osReadFile(dir + '/data/preferences.json');
      return bytes ? new TextDecoder().decode(bytes) : '';
    });
  }

  function savePreferences(id, edits) {
    return withAppData(async () => {
      const dir = installationDirs.get(id);
      if (!dir) return;
      const meta = await osReadFile(dir + '/app.json');
      if (!meta || JSON.parse(new TextDecoder().decode(meta)).id !== id) return;
      const path = dir + '/data/preferences.json';
      const bytes = await osReadFile(path);
      const prior = bytes ? JSON.parse(new TextDecoder().decode(bytes)) : {};
      const data = Object.assign(Object.create(null), prior);
      for (const raw of edits) {
        const edit = JSON.parse(raw);
        const values = Object.assign(Object.create(null), edit.clear ? null : data[edit.scope]);
        for (const [key, value] of Object.entries(edit.values)) {
          if (value === null) delete values[key];
          else values[key] = value;
        }
        data[edit.scope] = values;
      }
      await dbPut({ path, isDir: false, bytes: new TextEncoder().encode(JSON.stringify(data)), mtime: Date.now() }, true);
    });
  }

  const MAX_WEBSTORAGE_BYTES = 5 * 1024 * 1024;
  const MAX_WEBSTORAGE_KEYS = 1024;
  const MAX_WEBSTORAGE_ORIGINS = 32;
  const DEFAULT_WEBSTORAGE_ORIGIN = 'http://tauri.localhost';
  const pendingWebStoragePayloads = new Map();

  function sanitizeWebStorageOriginsMap(raw) {
    const origins = Object.create(null);
    if (!raw || typeof raw !== 'object') return origins;
    const enc = new TextEncoder();
    let totalKeys = 0;
    let totalBytes = 0;
    let originCount = 0;
    const addEntry = (origKey, k, v) => {
      if (!origKey || typeof k !== 'string' || k === '') return;
      const normOrig = String(origKey).trim().toLowerCase();
      if (!normOrig || normOrig === 'null') return;
      const sv = String(v ?? '');
      let bucket = origins[normOrig];
      const hasBucket = !!bucket;
      if (!hasBucket) {
        if (originCount >= MAX_WEBSTORAGE_ORIGINS) return;
        bucket = Object.create(null);
      }
      const exists = Object.prototype.hasOwnProperty.call(bucket, k);
      const oldBytes = exists ? (enc.encode(k).byteLength + enc.encode(bucket[k]).byteLength) : 0;
      const nextBytes = totalBytes - oldBytes + enc.encode(k).byteLength + enc.encode(sv).byteLength;
      const nextKeys = exists ? totalKeys : totalKeys + 1;
      if (nextKeys > MAX_WEBSTORAGE_KEYS || nextBytes > MAX_WEBSTORAGE_BYTES) return;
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
          addEntry(orig, k, bucket[k]);
        }
      }
    } else {
      for (const k of Object.keys(raw)) {
        if (k === '' || k === '__v' || k === 'origins') continue;
        if (typeof raw[k] === 'string') {
          addEntry(DEFAULT_WEBSTORAGE_ORIGIN, k, raw[k]);
        }
      }
    }
    return origins;
  }

  function readWebStorage(id) {
    return withAppData(async () => {
      const dir = installationDirs.get(id);
      if (!dir) return { __v: 2, origins: Object.create(null) };
      const bytes = await osReadFile(dir + '/data/webstorage.json');
      if (!bytes) return { __v: 2, origins: Object.create(null) };
      try {
        const parsed = JSON.parse(new TextDecoder().decode(bytes));
        return { __v: 2, origins: sanitizeWebStorageOriginsMap(parsed) };
      } catch (_) {
        return { __v: 2, origins: Object.create(null) };
      }
    });
  }

  function saveWebStorage(id, snapshotOrEdits) {
    if (!id || !snapshotOrEdits) return Promise.resolve();
    const existing = pendingWebStoragePayloads.get(id);
    if (existing) {
      if (!Array.isArray(snapshotOrEdits) && snapshotOrEdits.__v === 2) {
        existing.snapshot = snapshotOrEdits;
        existing.edits = null;
      } else if (Array.isArray(snapshotOrEdits)) {
        if (existing.snapshot) {
          const origins = sanitizeWebStorageOriginsMap(existing.snapshot);
          applyWebStorageEditsToOrigins(origins, snapshotOrEdits);
          existing.snapshot = { __v: 2, origins };
        } else {
          existing.edits = (existing.edits || []).concat(snapshotOrEdits);
        }
      }
      return existing.promise;
    }
    const entry = {
      snapshot: (!Array.isArray(snapshotOrEdits) && snapshotOrEdits.__v === 2) ? snapshotOrEdits : null,
      edits: Array.isArray(snapshotOrEdits) ? snapshotOrEdits.slice() : null,
      promise: null,
    };
    entry.promise = withAppData(async () => {
      pendingWebStoragePayloads.delete(id);
      const dir = installationDirs.get(id);
      if (!dir) return;
      const meta = await osReadFile(dir + '/app.json');
      if (!meta || JSON.parse(new TextDecoder().decode(meta)).id !== id) return;
      const path = dir + '/data/webstorage.json';
      let origins;
      if (entry.snapshot) {
        origins = sanitizeWebStorageOriginsMap(entry.snapshot);
      } else if (entry.edits && entry.edits.length) {
        let prior = null;
        const bytes = await osReadFile(path);
        if (bytes) {
          try { prior = JSON.parse(new TextDecoder().decode(bytes)); } catch (_) {}
        }
        origins = sanitizeWebStorageOriginsMap(prior);
        applyWebStorageEditsToOrigins(origins, entry.edits);
      } else {
        return;
      }
      const payload = Object.assign(Object.create(null), { __v: 2, origins });
      const encoded = new TextEncoder().encode(JSON.stringify(payload));
      await dbPut({ path, isDir: false, bytes: encoded, mtime: Date.now() }, true);
    });
    pendingWebStoragePayloads.set(id, entry);
    return entry.promise;
  }

  function applyWebStorageEditsToOrigins(origins, edits) {
    if (!Array.isArray(edits)) return;
    const enc = new TextEncoder();
    let totalKeys = 0;
    let totalBytes = 0;
    let originCount = 0;
    for (const orig of Object.keys(origins)) {
      originCount++;
      const b = origins[orig];
      for (const k of Object.keys(b)) {
        totalKeys++;
        totalBytes += enc.encode(k).byteLength + enc.encode(b[k]).byteLength;
      }
    }
    for (const edit of edits) {
      if (!edit || typeof edit !== 'object') continue;
      const orig = String(edit.origin || DEFAULT_WEBSTORAGE_ORIGIN).trim().toLowerCase();
      if (!orig || orig === 'null') continue;
      if (edit.op === 'clear') {
        const b = origins[orig];
        if (!b) continue;
        for (const k of Object.keys(b)) {
          totalKeys--;
          totalBytes -= (enc.encode(k).byteLength + enc.encode(b[k]).byteLength);
        }
        delete origins[orig];
        originCount--;
      } else if (edit.op === 'remove' && typeof edit.key === 'string' && edit.key !== '') {
        const b = origins[orig];
        if (!b || !Object.prototype.hasOwnProperty.call(b, edit.key)) continue;
        totalKeys--;
        totalBytes -= (enc.encode(edit.key).byteLength + enc.encode(b[edit.key]).byteLength);
        delete b[edit.key];
        if (Object.keys(b).length === 0) {
          delete origins[orig];
          originCount--;
        }
      } else if (edit.op === 'set' && typeof edit.key === 'string' && edit.key !== '') {
        const sv = String(edit.value ?? '');
        let b = origins[orig];
        const hasB = !!b;
        if (!hasB) {
          if (originCount >= MAX_WEBSTORAGE_ORIGINS) continue;
          b = Object.create(null);
        }
        const exists = Object.prototype.hasOwnProperty.call(b, edit.key);
        const oldBytes = exists ? (enc.encode(edit.key).byteLength + enc.encode(b[edit.key]).byteLength) : 0;
        const nextBytes = totalBytes - oldBytes + enc.encode(edit.key).byteLength + enc.encode(sv).byteLength;
        const nextKeys = exists ? totalKeys : totalKeys + 1;
        if (nextKeys > MAX_WEBSTORAGE_KEYS || nextBytes > MAX_WEBSTORAGE_BYTES) continue;
        if (!hasB) {
          origins[orig] = b;
          originCount++;
        }
        b[edit.key] = sv;
        totalKeys = nextKeys;
        totalBytes = nextBytes;
      }
    }
  }

  async function loadInstalledAppBytes(metaOrDir) {
    await ensureFSReady();
    const appDir = typeof metaOrDir === 'string' ? normPath(metaOrDir) : metaOrDir.appDir;
    const metaBytes = await osReadFile(appDir + '/app.json');
    if (!metaBytes) return null;
    const meta = JSON.parse(new TextDecoder().decode(metaBytes));
    const pkgBytes = await osReadFile(meta.pkgPath);
    if (!pkgBytes) return null;
    const splits = [];
    for (const sp of (meta.splits || [])) {
      const sb = await osReadFile(sp.path);
      if (sb) splits.push({ name: sp.name, bytes: sb });
    }
    if (meta.id) installationDirs.set(meta.id, appDir);
    return { meta, bytes: pkgBytes, splits };
  }

  async function updateInstalledAppMeta(appDir, patch) {
    if (!appDir) return null;
    await ensureFSReady();
    const nDir = normPath(appDir);
    const metaBytes = await osReadFile(nDir + '/app.json');
    if (!metaBytes) return null;
    const meta = JSON.parse(new TextDecoder().decode(metaBytes));
    let changed = false;
    if (patch.bundleId && patch.bundleId !== meta.bundleId) {
      meta.bundleId = patch.bundleId;
      changed = true;
    }
    if (patch.displayName && !meta.userRenamed && !meta.isClone && patch.displayName !== meta.name) {
      // Only auto-rename if clean display name differs and no collision
      const clean = sanitizeAppFolderName(patch.displayName);
      const targetDir = normPath('/Applications/' + clean);
      if (clean && targetDir !== nDir && !memNodes.has(targetDir)) {
        return await renameInstalledApp(nDir, clean, false);
      }
    }
    if (changed) {
      await dbPut({ path: nDir + '/app.json', isDir: false, bytes: new TextEncoder().encode(JSON.stringify(meta, null, 2)), mtime: Date.now() });
      emitInstalledAppsChanged();
    }
    return meta;
  }

  function renameInstalledApp(oldAppDir, newName, markUserRenamed = true) {
    return withAppData(() => moveInstalledApp(oldAppDir, newName, markUserRenamed));
  }

  async function moveInstalledApp(oldAppDir, newName, markUserRenamed) {
    await ensureFSReady();
    const oldDir = normPath(oldAppDir);
    const clean = sanitizeAppFolderName(newName);
    if (!clean) return null;
    const newDir = normPath('/Applications/' + clean);
    const metaBytes = await osReadFile(oldDir + '/app.json');
    if (!metaBytes) return null;
    const meta = JSON.parse(new TextDecoder().decode(metaBytes));
    if (newDir === oldDir) {
      meta.name = clean;
      if (markUserRenamed) meta.userRenamed = true;
      await dbPut({ path: oldDir + '/app.json', isDir: false, bytes: new TextEncoder().encode(JSON.stringify(meta, null, 2)), mtime: Date.now() });
      emitInstalledAppsChanged();
      return meta;
    }
    if (memNodes.has(newDir)) {
      throw new Error('An application with that name already exists');
    }
    // Move all nodes under oldDir -> newDir
    const prefix = oldDir + '/';
    const toMove = [];
    for (const [k, node] of memNodes.entries()) {
      if (k === oldDir || k.startsWith(prefix)) toMove.push(node);
    }
    for (const node of toMove) {
      const nextPath = node.path === oldDir ? newDir : (newDir + node.path.slice(oldDir.length));
      await dbPut({ ...node, path: nextPath, mtime: Date.now() });
    }
    for (const node of toMove) {
      await dbDelete(node.path);
    }
    const extMatch = /\.([a-z0-9]+)$/i.exec(meta.pkgPath || '');
    const ext = extMatch ? extMatch[1] : (meta.platform === 'ios' ? 'ipa' : meta.platform === 'harmony' ? (/\.hpa$/i.test(meta.originalName || '') ? 'hpa' : 'hap') : 'apk');
    meta.name = clean;
    meta.appDir = newDir;
    if (meta.id) installationDirs.set(meta.id, newDir);
    meta.pkgPath = `${newDir}/package.${ext}`;
    meta.dataDir = `${newDir}/data`;
    if (meta.iconPath && meta.iconPath.startsWith(oldDir + '/')) {
      meta.iconPath = newDir + meta.iconPath.slice(oldDir.length);
    }
    if (Array.isArray(meta.splits)) {
      meta.splits = meta.splits.map((s) => ({ ...s, path: `${newDir}/splits/${s.name}` }));
    }
    if (markUserRenamed) meta.userRenamed = true;
    await dbPut({ path: newDir + '/app.json', isDir: false, bytes: new TextEncoder().encode(JSON.stringify(meta, null, 2)), mtime: Date.now() });
    emitInstalledAppsChanged();
    return meta;
  }

  async function uninstallApp(appDir) {
    await withAppData(async () => {
      await osDelete(appDir);
      for (const [id, dir] of installationDirs) {
        if (dir === normPath(appDir)) installationDirs.delete(id);
      }
    });
    emitInstalledAppsChanged();
  }

  function downloadBytes(name, bytes) {
    const blob = new Blob([bytes], { type: mimeForName(name) });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 4000);
  }

  // ---- Standalone File Viewer / Text Editor OS Window ----
  let viewerSeq = 1;
  function openFileViewer({ name, path, bytes, scope, activeInst, onSaved }) {
    const desk = document.getElementById('osDesktop');
    if (!desk || !window.__wasmanyWM) return;
    const vid = 'os-viewer-' + (viewerSeq++);
    const kind = classifyFile(name, bytes);
    const isTextual = kind === 'markdown' || kind === 'json' || kind === 'yaml' || kind === 'html' || kind === 'text';
    let curBytes = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
    let curText = isTextual ? new TextDecoder('utf-8', { fatal: false }).decode(curBytes) : '';
    let viewMode = (kind === 'markdown') ? 'split' : ((kind === 'json' || kind === 'yaml' || kind === 'html') ? 'preview' : 'edit');
    let imgZoom = 1;
    let blobUrl = '';
    const ensureBlobUrl = () => {
      if (!blobUrl) blobUrl = URL.createObjectURL(new Blob([curBytes], { type: mimeForName(name) }));
      return blobUrl;
    };

    const win = document.createElement('div');
    win.className = 'os-tool-win os-viewer-win';
    win.innerHTML = `
      <div class="os-win-titlebar">
        <div class="os-win-title-group">
          <span>${fileIcon({ name, isDir: false })}</span>
          <span class="os-win-title" title="${escHtml(path || name)}">${escHtml(name)}</span>
          <span class="os-viewer-meta">${fmtSize(curBytes.byteLength)}</span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-vw="min" title="${escHtml(ft('winMin'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.min : '−'}</button>
          <button class="os-win-btn" data-vw="max" title="${escHtml(ft('winMax'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.max : '□'}</button>
          <button class="os-win-btn os-win-btn-close" data-vw="close" title="${escHtml(ft('winClose'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.close : '&times;'}</button>
        </div>
      </div>
      <div class="os-viewer-toolbar" data-vw="toolbar"></div>
      <div class="os-viewer-body" data-vw="body"></div>
    `;
    desk.appendChild(win);

    const wW = kind === 'pdf' || kind === 'markdown' ? 840 : (kind === 'video' || kind === 'image' ? 740 : 720);
    const wH = kind === 'pdf' ? 620 : 540;
    window.__wasmanyWM.registerWindow({
      id: vid,
      el: win,
      title: name,
      platform: 'tool',
      width: wW,
      height: wH,
      minWidth: 420,
      minHeight: 300,
    });

    const closeViewer = () => {
      if (blobUrl) { URL.revokeObjectURL(blobUrl); blobUrl = ''; }
      window.__wasmanyWM.unregisterWindow(vid);
      win.remove();
    };
    win.querySelector('[data-vw="min"]').onclick = () => window.__wasmanyWM.minimizeWindow(vid);
    win.querySelector('[data-vw="max"]').onclick = () => window.__wasmanyWM.toggleMaximize(vid);
    win.querySelector('[data-vw="close"]').onclick = closeViewer;

    const tb = win.querySelector('[data-vw="toolbar"]');
    const body = win.querySelector('[data-vw="body"]');
    const metaEl = win.querySelector('.os-viewer-meta');

    const saveCurrentText = async (btnEl) => {
      const enc = new TextEncoder().encode(curText);
      curBytes = enc;
      if (blobUrl) { URL.revokeObjectURL(blobUrl); blobUrl = ''; }
      if (metaEl) metaEl.textContent = fmtSize(curBytes.byteLength);
      if (scope && scope.type === 'shared' && path) {
        await osWriteFile(path, enc);
      } else if (scope && scope.type === 'net' && scope.mountId && path) {
        await writeNetFile(scope.mountId, path, enc);
      } else if (scope && scope.type === 'app' && activeInst && path) {
        const cp = new Uint8Array(enc);
        await activeInst.callWorker('writeVfsFile', { path, bytes: cp.buffer }, [cp.buffer]);
        await handleAppVFSChange(activeInst, 'write', path, enc);
      }
      if (typeof onSaved === 'function') onSaved();
      if (btnEl) {
        const orig = btnEl.textContent;
        btnEl.textContent = '✓ ' + ft('viewerSaved');
        setTimeout(() => { btnEl.textContent = orig; }, 1400);
      }
    };

    const renderViewer = () => {
      if (isTextual) {
        const canRender = kind === 'markdown' || kind === 'json' || kind === 'yaml' || kind === 'html' || kind === 'text';
        const jsonStatus = kind === 'json' ? highlightJSON(curText) : null;
        tb.innerHTML = `
          <div style="display:flex;align-items:center;gap:5px;flex-wrap:wrap;">
            <button class="btn btn-sm ${viewMode === 'edit' ? 'btn-active' : ''}" data-vmode="edit">${escHtml(ft('viewerModeEdit'))}</button>
            ${canRender ? `<button class="btn btn-sm ${viewMode === 'preview' ? 'btn-active' : ''}" data-vmode="preview">${escHtml(ft('viewerModePreview'))}</button>` : ''}
            ${(kind === 'markdown' || kind === 'json' || kind === 'yaml' || kind === 'html') ? `<button class="btn btn-sm ${viewMode === 'split' ? 'btn-active' : ''}" data-vmode="split">${escHtml(ft('viewerModeSplit'))}</button>` : ''}
            ${kind === 'json' ? `<button class="btn btn-sm" data-vact="fmtJson">${escHtml(ft('viewerFormatJson'))}</button>` : ''}
            ${jsonStatus ? `<span style="font-size:11px;color:${jsonStatus.valid ? '#34d399' : '#f87171'};">${escHtml(jsonStatus.valid ? ft('viewerJsonValid') : ft('viewerJsonInvalid'))}</span>` : ''}
          </div>
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-primary btn-sm" data-vact="save">💾 ${escHtml(ft('viewerSave'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        tb.querySelectorAll('[data-vmode]').forEach((b) => {
          b.onclick = () => { viewMode = b.dataset.vmode; renderViewer(); };
        });
        const fmtBtn = tb.querySelector('[data-vact="fmtJson"]');
        if (fmtBtn) {
          fmtBtn.onclick = () => {
            try { curText = JSON.stringify(JSON.parse(curText), null, 2); renderViewer(); } catch (_) {}
          };
        }
        const saveBtn = tb.querySelector('[data-vact="save"]');
        if (saveBtn) saveBtn.onclick = () => saveCurrentText(saveBtn);
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, new TextEncoder().encode(curText));

        const buildPreviewEl = () => {
          const pane = document.createElement('div');
          pane.className = 'os-viewer-rendered';
          if (kind === 'markdown') {
            pane.classList.add('md-body');
            pane.innerHTML = renderMarkdownHtml(curText);
          } else if (kind === 'json') {
            const j = highlightJSON(curText);
            pane.innerHTML = `<pre class="syn-pre">${j.html}</pre>`;
          } else if (kind === 'yaml') {
            pane.innerHTML = `<pre class="syn-pre">${highlightYAML(curText)}</pre>`;
          } else if (kind === 'html') {
            const ifr = document.createElement('iframe');
            ifr.setAttribute('sandbox', 'allow-scripts');
            ifr.style.cssText = 'width:100%;height:100%;border:none;background:#fff;border-radius:6px;';
            ifr.srcdoc = curText;
            pane.style.padding = '0';
            pane.appendChild(ifr);
          } else {
            pane.innerHTML = `<div class="code-view">${renderNumberedCode(curText)}</div>`;
          }
          return pane;
        };

        body.innerHTML = '';
        body.className = 'os-viewer-body' + (viewMode === 'split' ? ' split' : '');
        if (viewMode === 'edit' || viewMode === 'split') {
          const ta = document.createElement('textarea');
          ta.className = 'os-viewer-editor';
          ta.spellcheck = false;
          ta.value = curText;
          ta.oninput = () => {
            curText = ta.value;
            if (viewMode === 'split') {
              const oldP = body.querySelector('.os-viewer-rendered');
              if (oldP) oldP.replaceWith(buildPreviewEl());
            }
          };
          ta.onkeydown = (ev) => {
            if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === 's') {
              ev.preventDefault();
              saveCurrentText(tb.querySelector('[data-vact="save"]'));
            }
          };
          body.appendChild(ta);
        }
        if (viewMode === 'preview' || viewMode === 'split') {
          body.appendChild(buildPreviewEl());
        }
      } else if (kind === 'image') {
        const url = ensureBlobUrl();
        tb.innerHTML = `
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-sm" data-zoom="out">−</button>
            <button class="btn btn-sm" data-zoom="fit">${escHtml(ft('viewerZoomFit'))}</button>
            <button class="btn btn-sm" data-zoom="100">100%</button>
            <button class="btn btn-sm" data-zoom="in">+</button>
            <span data-vw="imgDim" style="font-size:11px;color:#94a3b8;font-family:var(--mono);"></span>
          </div>
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-sm" data-vact="openTab">↗ ${escHtml(ft('viewerOpenTab'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        body.className = 'os-viewer-body media-center';
        body.innerHTML = `<img src="${url}" class="os-viewer-img" />`;
        const img = body.querySelector('img');
        const dimEl = tb.querySelector('[data-vw="imgDim"]');
        img.onload = () => { if (dimEl) dimEl.textContent = `${img.naturalWidth} × ${img.naturalHeight}`; };
        const applyZoom = (mode) => {
          if (mode === 'fit') { img.style.maxWidth = '100%'; img.style.maxHeight = '100%'; img.style.width = ''; imgZoom = 1; return; }
          if (mode === '100') imgZoom = 1;
          else if (mode === 'in') imgZoom = Math.min(4, imgZoom * 1.25);
          else if (mode === 'out') imgZoom = Math.max(0.25, imgZoom / 1.25);
          img.style.maxWidth = 'none';
          img.style.maxHeight = 'none';
          img.style.width = Math.round((img.naturalWidth || 400) * imgZoom) + 'px';
        };
        tb.querySelectorAll('[data-zoom]').forEach((b) => { b.onclick = () => applyZoom(b.dataset.zoom); });
        tb.querySelector('[data-vact="openTab"]').onclick = () => window.open(url, '_blank', 'noopener');
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, curBytes);
      } else if (kind === 'video') {
        const url = ensureBlobUrl();
        tb.innerHTML = `
          <div style="display:flex;align-items:center;gap:6px;">
            <select class="os-res-select" data-vw="vspeed">
              <option value="0.5">0.5×</option>
              <option value="1" selected>1.0×</option>
              <option value="1.5">1.5×</option>
              <option value="2">2.0×</option>
            </select>
          </div>
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-sm" data-vact="openTab">↗ ${escHtml(ft('viewerOpenTab'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        body.className = 'os-viewer-body media-center';
        body.innerHTML = `<video src="${url}" controls autoplay playsinline style="max-width:100%;max-height:100%;border-radius:8px;background:#000;"></video>`;
        const vid = body.querySelector('video');
        tb.querySelector('[data-vw="vspeed"]').onchange = (e) => { vid.playbackRate = Number(e.target.value) || 1; };
        tb.querySelector('[data-vact="openTab"]').onclick = () => window.open(url, '_blank', 'noopener');
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, curBytes);
      } else if (kind === 'audio') {
        const url = ensureBlobUrl();
        tb.innerHTML = `
          <span style="font-size:11.5px;color:#94a3b8;">${escHtml(mimeForName(name))}</span>
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-sm" data-vact="openTab">↗ ${escHtml(ft('viewerOpenTab'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        body.className = 'os-viewer-body media-center';
        body.innerHTML = `
          <div class="os-audio-card">
            <div style="font-size:42px;">🎵</div>
            <div style="font-weight:700;font-size:14px;">${escHtml(name)}</div>
            <div style="font-size:11.5px;color:#94a3b8;">${fmtSize(curBytes.byteLength)}</div>
            <audio src="${url}" controls autoplay style="width:100%;margin-top:8px;"></audio>
          </div>
        `;
        tb.querySelector('[data-vact="openTab"]').onclick = () => window.open(url, '_blank', 'noopener');
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, curBytes);
      } else if (kind === 'pdf') {
        const url = ensureBlobUrl();
        tb.innerHTML = `
          <span style="font-size:11.5px;color:#94a3b8;">📕 PDF · ${escHtml(ft('viewerPdfHint'))}</span>
          <div style="display:flex;align-items:center;gap:6px;flex-shrink:0;">
            <button class="btn btn-primary btn-sm" data-vact="openTab">↗ ${escHtml(ft('viewerOpenTab'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        body.className = 'os-viewer-body';
        body.innerHTML = `<iframe src="${url}" class="os-pdf-frame" title="${escHtml(name)}"></iframe>`;
        tb.querySelector('[data-vact="openTab"]').onclick = () => window.open(url, '_blank', 'noopener');
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, curBytes);
      } else {
        const url = ensureBlobUrl();
        tb.innerHTML = `
          <span style="font-size:11.5px;color:#94a3b8;">${escHtml(mimeForName(name))} · ${fmtSize(curBytes.byteLength)}</span>
          <div style="display:flex;align-items:center;gap:6px;">
            <button class="btn btn-primary btn-sm" data-vact="openTab">↗ ${escHtml(ft('viewerOpenTab'))}</button>
            <button class="btn btn-sm" data-vact="dl">${escHtml(ft('actDownload'))}</button>
          </div>
        `;
        body.className = 'os-viewer-body media-center';
        const headHex = Array.from(curBytes.subarray(0, 128), (b) => b.toString(16).padStart(2, '0')).join(' ');
        body.innerHTML = `
          <div class="os-audio-card" style="max-width:460px;">
            <div style="font-size:40px;">${fileIcon({ name, isDir: false })}</div>
            <div style="font-weight:700;font-size:14px;">${escHtml(name)}</div>
            <div style="font-size:12px;color:#94a3b8;line-height:1.5;text-align:center;">${escHtml(ft('viewerDocHint'))}</div>
            <pre style="width:100%;max-height:100px;overflow:auto;font-family:var(--mono);font-size:10.5px;color:#64748b;background:#020617;padding:8px;border-radius:8px;white-space:pre-wrap;word-break:break-all;">${escHtml(headHex)}</pre>
          </div>
        `;
        tb.querySelector('[data-vact="openTab"]').onclick = () => window.open(url, '_blank', 'noopener');
        tb.querySelector('[data-vact="dl"]').onclick = () => downloadBytes(name, curBytes);
      }
    };

    renderViewer();
    return vid;
  }

  function showPreview(name, bytes, meta) {
    openFileViewer({ name, bytes, ...(meta || {}) });
  }

  // ---- Network Filesystems (SMB / NFS via wasmany-server /api/netfs/*) ----
  let netMountsCache = [];
  let netFsStatusMsg = '';
  let netFsStatusKind = 'info';

  function netApiURL(p) {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.apiURL === 'function') {
      return window.__wasmanyStudio.apiURL(p);
    }
    return '';
  }
  function netAuthHeaders() {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.authHeaders === 'function') {
      return window.__wasmanyStudio.authHeaders();
    }
    return {};
  }

  async function listNetMounts() {
    const u = netApiURL('/api/netfs/mounts');
    if (!u) { netMountsCache = []; return []; }
    try {
      const r = await fetch(u, { headers: netAuthHeaders(), cache: 'no-store' });
      if (!r.ok) return netMountsCache;
      const data = await r.json();
      netMountsCache = Array.isArray(data.mounts) ? data.mounts : [];
      return netMountsCache;
    } catch (_) {
      return netMountsCache;
    }
  }

  async function addNetMount(cfg) {
    const u = netApiURL('/api/netfs/mounts');
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, {
      method: 'POST',
      headers: Object.assign({ 'Content-Type': 'application/json' }, netAuthHeaders()),
      body: JSON.stringify(cfg),
    });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
    const saved = await r.json();
    await listNetMounts();
    return saved;
  }

  async function removeNetMount(id) {
    const u = netApiURL('/api/netfs/mounts?id=' + encodeURIComponent(id));
    if (!u) return;
    await fetch(u, { method: 'DELETE', headers: netAuthHeaders() });
    await listNetMounts();
  }

  async function testNetMount(cfg) {
    const u = netApiURL('/api/netfs/test');
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, {
      method: 'POST',
      headers: Object.assign({ 'Content-Type': 'application/json' }, netAuthHeaders()),
      body: JSON.stringify(cfg),
    });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
    return await r.json();
  }

  async function listNetDir(mountId, p) {
    const u = netApiURL('/api/netfs/list?id=' + encodeURIComponent(mountId) + '&path=' + encodeURIComponent(p || '/'));
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, { headers: netAuthHeaders(), cache: 'no-store' });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
    const data = await r.json();
    return Array.isArray(data.entries) ? data.entries : [];
  }

  async function readNetFile(mountId, p) {
    const u = netApiURL('/api/netfs/read?id=' + encodeURIComponent(mountId) + '&path=' + encodeURIComponent(p));
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, { headers: netAuthHeaders(), cache: 'no-store' });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
    return new Uint8Array(await r.arrayBuffer());
  }

  async function writeNetFile(mountId, p, bytes) {
    const u = netApiURL('/api/netfs/write?id=' + encodeURIComponent(mountId) + '&path=' + encodeURIComponent(p));
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, {
      method: 'POST',
      headers: Object.assign({ 'Content-Type': 'application/octet-stream' }, netAuthHeaders()),
      body: bytes,
    });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
  }

  async function mkdirNet(mountId, p) {
    const u = netApiURL('/api/netfs/mkdir?id=' + encodeURIComponent(mountId) + '&path=' + encodeURIComponent(p));
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, { method: 'POST', headers: netAuthHeaders() });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
  }

  async function deleteNet(mountId, p) {
    const u = netApiURL('/api/netfs/delete?id=' + encodeURIComponent(mountId) + '&path=' + encodeURIComponent(p));
    if (!u) throw new Error(ft('netNoBackend'));
    const r = await fetch(u, { method: 'DELETE', headers: netAuthHeaders() });
    if (!r.ok) throw new Error((await r.text()) || ('HTTP ' + r.status));
  }

  async function renderFileManager() {
    if (!fmWinEl) return;
    await ensureFSReady();
    await listNetMounts();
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
      if (t === 'net') return fmScope.mountId === id;
      return true;
    };

    nav.innerHTML = `
      <div class="fm-nav-sec">${escHtml(ft('secShared'))}</div>
      <button class="fm-nav-item ${isNavActive('shared', '/Home') ? 'active' : ''}" data-go="shared:/Home">🏠 Home (~)</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Home/.agents') ? 'active' : ''}" data-go="shared:/Home/.agents">🤖 ~/.agents</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Applications') ? 'active' : ''}" data-go="shared:/Applications">📦 ${escHtml(ft('navApplications'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Downloads') ? 'active' : ''}" data-go="shared:/Shared/Downloads">📥 ${escHtml(ft('navDownloads'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Files') ? 'active' : ''}" data-go="shared:/Shared/Files">📂 ${escHtml(ft('navFiles'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Documents') ? 'active' : ''}" data-go="shared:/Shared/Documents">📄 ${escHtml(ft('navDocuments'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared/Pictures') ? 'active' : ''}" data-go="shared:/Shared/Pictures">🖼 ${escHtml(ft('navPictures'))}</button>
      <button class="fm-nav-item ${isNavActive('shared', '/Shared') ? 'active' : ''}" data-go="shared:/Shared">💾 ${escHtml(ft('navSharedRoot'))}</button>

      <div class="fm-nav-sec">${escHtml(ft('secNetFS'))}</div>
      ${netMountsCache.map((m) => `
        <button class="fm-nav-item ${isNavActive('net', null, m.id) ? 'active' : ''}" data-netmount="${escHtml(m.id)}">
          <span>🌐</span>
          <span class="fm-nav-ellipsis">${escHtml(m.name)} (${escHtml(String(m.protocol || '').toUpperCase())})</span>
        </button>
      `).join('')}
      <button class="fm-nav-item ${isNavActive('netmounts') ? 'active' : ''}" data-go="netmounts">➕ ${escHtml(ft('navNetMount'))}</button>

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
        else if (val === 'netmounts') fmScope = { type: 'netmounts', path: '/' };
        else fmScope = { type: 'shared', path: val.replace(/^shared:/, '') };
        renderFileManager();
      };
    });
    nav.querySelectorAll('[data-netmount]').forEach((b) => {
      b.onclick = () => {
        const m = netMountsCache.find((x) => x.id === b.dataset.netmount);
        if (!m) return;
        fmScope = { type: 'net', mountId: m.id, mountName: m.name, protocol: m.protocol, path: '/' };
        renderFileManager();
      };
    });
    nav.querySelectorAll('[data-app]').forEach((b) => {
      b.onclick = () => {
        const id = Number(b.dataset.app);
        const info = appVfsInfo.get(getRunningInstances().find(inst => inst.id === id)?.worker);
        fmScope = { type: 'app', instanceId: id, path: (info && info.dataDir) || '/' };
        renderFileManager();
      };
    });

    // --- SMB / NFS Network Mounts Manager View ---
    if (fmScope.type === 'netmounts') {
      const hasBackend = Boolean(netApiURL('/api/netfs/mounts'));
      main.innerHTML = `
        <div class="fm-mounts-wrap">
          <div style="font-size:13.5px;font-weight:700;margin-bottom:4px;">🌐 ${escHtml(ft('netMountsTitle'))}</div>
          <div style="font-size:12px;color:#94a3b8;line-height:1.5;margin-bottom:10px;">${escHtml(ft('netMountsDesc'))}</div>
          ${!hasBackend ? `
            <div class="ts-banner warn" style="margin-bottom:10px;">
              <span>${escHtml(ft('netNoBackend'))}</span>
              <button class="btn btn-sm btn-primary" id="fmNetOpenBackend">${escHtml(ft('netOpenBackend'))}</button>
            </div>
          ` : ''}
          ${netFsStatusMsg ? `<div class="ts-notice ${escHtml(netFsStatusKind)}" style="margin:0 0 10px;">${escHtml(netFsStatusMsg)}</div>` : ''}
          ${netMountsCache.length > 0 ? `
            <div class="fm-mount-list" style="margin-bottom:12px;">
              ${netMountsCache.map((m) => `
                <div class="fm-mount-row">
                  <div style="min-width:0;flex:1;">
                    <div style="font-family:var(--mono);font-size:12px;">
                      <span class="ts-badge ok">${escHtml(String(m.protocol || '').toUpperCase())}</span>
                      <strong style="margin-left:6px;">/mnt/${escHtml(m.name)}</strong>
                      <span style="color:#64748b;"> → </span>
                      <span style="color:#38bdf8;">${escHtml(m.host)}:${escHtml(m.port)}/${escHtml(String(m.share || '').replace(/^\/+/, ''))}</span>
                    </div>
                  </div>
                  <button class="btn btn-sm btn-primary" data-netopen="${escHtml(m.id)}">${escHtml(ft('netOpenShare'))}</button>
                  <button class="btn btn-sm btn-danger" data-netdel="${escHtml(m.id)}">${escHtml(ft('netUnmount'))}</button>
                </div>
              `).join('')}
            </div>
          ` : ''}
          <div class="fm-net-form">
            <div class="fm-net-grid">
              <label class="ts-field"><span>${escHtml(ft('netProto'))}</span>
                <select class="hw-select" id="fmNetProto">
                  <option value="smb">SMB / Samba (TCP 445)</option>
                  <option value="nfs">NFS v3 (TCP 2049)</option>
                </select>
              </label>
              <label class="ts-field"><span>${escHtml(ft('netName'))}</span><input class="hw-input" id="fmNetName" placeholder="nas" /></label>
              <label class="ts-field"><span>${escHtml(ft('netHost'))}</span><input class="hw-input" id="fmNetHost" placeholder="192.168.1.10 or 100.x.y.z" /></label>
              <label class="ts-field"><span>${escHtml(ft('netPort'))}</span><input class="hw-input" id="fmNetPort" type="number" placeholder="445 / 2049" /></label>
              <label class="ts-field" style="grid-column:1/-1;"><span>${escHtml(ft('netShare'))}</span><input class="hw-input" id="fmNetShare" placeholder="public  or  /export/media" /></label>
              <label class="ts-field" data-net-smb="1"><span>${escHtml(ft('netUser'))}</span><input class="hw-input" id="fmNetUser" placeholder="guest" /></label>
              <label class="ts-field" data-net-smb="1"><span>${escHtml(ft('netPass'))}</span><input class="hw-input" id="fmNetPass" type="password" /></label>
              <label class="ts-field" data-net-smb="1"><span>${escHtml(ft('netDomain'))}</span><input class="hw-input" id="fmNetDomain" placeholder="WORKGROUP" /></label>
              <label class="ts-field" data-net-nfs="1" style="display:none;grid-column:1/-1;"><span>${escHtml(ft('netMountPort'))}</span><input class="hw-input" id="fmNetMountPort" type="number" placeholder="auto (portmap 111)" /></label>
            </div>
            <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:8px;">
              <button class="btn btn-sm" id="fmNetTestBtn">${escHtml(ft('netTestBtn'))}</button>
              <button class="btn btn-sm btn-primary" id="fmNetAddBtn">${escHtml(ft('netMountBtn'))}</button>
            </div>
          </div>
          ${netMountsCache.length === 0 ? `<div class="fm-mount-list" style="margin-top:10px;"><div class="fm-empty" style="padding:14px;">${escHtml(ft('netEmptyMounts'))}</div></div>` : ''}
        </div>
      `;
      const openBe = main.querySelector('#fmNetOpenBackend');
      if (openBe) openBe.onclick = () => window.__wasmanyStudio && window.__wasmanyStudio.openBackendModal && window.__wasmanyStudio.openBackendModal();
      const protoSel = main.querySelector('#fmNetProto');
      const syncProtoUI = () => {
        const isNfs = protoSel.value === 'nfs';
        main.querySelectorAll('[data-net-smb]').forEach((el) => { el.style.display = isNfs ? 'none' : ''; });
        main.querySelectorAll('[data-net-nfs]').forEach((el) => { el.style.display = isNfs ? '' : 'none'; });
      };
      if (protoSel) { protoSel.onchange = syncProtoUI; syncProtoUI(); }
      const readForm = () => ({
        protocol: main.querySelector('#fmNetProto').value,
        name: main.querySelector('#fmNetName').value.trim(),
        host: main.querySelector('#fmNetHost').value.trim(),
        port: Number(main.querySelector('#fmNetPort').value) || 0,
        share: main.querySelector('#fmNetShare').value.trim(),
        username: main.querySelector('#fmNetUser').value.trim(),
        password: main.querySelector('#fmNetPass').value,
        domain: main.querySelector('#fmNetDomain').value.trim(),
        mountPort: Number(main.querySelector('#fmNetMountPort').value) || 0,
      });
      const testBtn = main.querySelector('#fmNetTestBtn');
      if (testBtn) {
        testBtn.onclick = async () => {
          netFsStatusKind = 'info'; netFsStatusMsg = 'Testing…'; renderFileManager();
          try {
            const res = await testNetMount(readForm());
            netFsStatusKind = res.ok ? 'ok' : 'err';
            netFsStatusMsg = res.ok ? `✓ ${res.detail} (${res.rttMs}ms)` : `✗ ${res.error || 'Failed'}`;
          } catch (e) {
            netFsStatusKind = 'err'; netFsStatusMsg = ft('netErrPrefix') + ((e && e.message) || e);
          }
          renderFileManager();
        };
      }
      const addNetBtn = main.querySelector('#fmNetAddBtn');
      if (addNetBtn) {
        addNetBtn.onclick = async () => {
          try {
            const saved = await addNetMount(readForm());
            netFsStatusKind = 'ok';
            netFsStatusMsg = `✓ Mounted /mnt/${saved.name}`;
          } catch (e) {
            netFsStatusKind = 'err';
            netFsStatusMsg = ft('netErrPrefix') + ((e && e.message) || e);
          }
          renderFileManager();
        };
      }
      main.querySelectorAll('[data-netopen]').forEach((b) => {
        b.onclick = () => {
          const m = netMountsCache.find((x) => x.id === b.dataset.netopen);
          if (!m) return;
          fmScope = { type: 'net', mountId: m.id, mountName: m.name, protocol: m.protocol, path: '/' };
          renderFileManager();
        };
      });
      main.querySelectorAll('[data-netdel]').forEach((b) => {
        b.onclick = async () => {
          await removeNetMount(b.dataset.netdel);
          renderFileManager();
        };
      });
      return;
    }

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
              const info = appVfsInfo.get(inst.worker);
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
            const info = appVfsInfo.get(inst.worker);
            if (mountAppliesToApp(nm, inst, info)) await pushMountIntoApp(inst, nm, info);
          }
          renderFileManager();
        };
      }
      return;
    }

    // --- Shared, NetFS, or App Sandbox Directory View ---
    let entries = [];
    let activeInst = null;
    let netErr = '';
    if (fmScope.type === 'shared') {
      entries = await osListDir(fmScope.path);
    } else if (fmScope.type === 'net') {
      try {
        entries = await listNetDir(fmScope.mountId, fmScope.path);
      } catch (e) {
        netErr = ft('netErrPrefix') + ((e && e.message) || e);
        entries = [];
      }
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

    const bannerText = fmScope.type === 'app'
      ? ft('sandboxBanner')
      : (fmScope.type === 'net'
          ? `${ft('netBanner')} — /mnt/${fmScope.mountName} (${String(fmScope.protocol || '').toUpperCase()})`
          : (fmScope.path.startsWith('/Applications') ? ft('appsBanner') : ft('sharedBanner')));
    const curPath = normPath(fmScope.path);
    const displayPath = fmScope.type === 'net' ? `/mnt/${fmScope.mountName}${curPath === '/' ? '' : curPath}` : curPath;

    main.innerHTML = `
      <div class="fm-toolbar">
        <button class="btn btn-sm" data-fmact="up">↑ ${escHtml(ft('btnUp'))}</button>
        <div class="fm-path" title="${escHtml(displayPath)}">${escHtml(displayPath)}</div>
        <label class="btn btn-primary btn-sm" style="cursor:pointer;">
          <span>↑</span><span>${escHtml(ft('btnUpload'))}</span>
          <input type="file" multiple id="fmUploadInput" hidden />
        </label>
        <button class="btn btn-sm" data-fmact="mkdir">+ ${escHtml(ft('btnNewFolder'))}</button>
        <button class="btn btn-sm" data-fmact="newfile">+ ${escHtml(ft('btnNewFile'))}</button>
        <button class="btn btn-sm btn-ghost" data-fmact="refresh" title="${escHtml(ft('btnRefresh'))}">↻</button>
      </div>
      <div class="fm-banner ${fmScope.type === 'app' ? 'sandbox' : 'shared'}">${escHtml(bannerText)}</div>
      ${netErr ? `<div class="ts-banner err" style="margin:6px 10px 0;">${escHtml(netErr)}</div>` : ''}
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
                ${(!ent.isDir && (fmScope.type === 'app' || fmScope.type === 'net')) ? `<button class="btn btn-sm btn-ghost" data-copy="${idx}">${escHtml(ft('actCopyShared'))}</button>` : ''}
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
      else if (fmScope.type === 'net') await mkdirNet(fmScope.mountId, target);
      else if (activeInst) {
        await activeInst.callWorker('mkdirVfs', { path: target });
        await handleAppVFSChange(activeInst, 'mkdir', target, null);
      }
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
      } else if (fmScope.type === 'net') {
        await writeNetFile(fmScope.mountId, target, bytes);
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
          } else if (fmScope.type === 'net') {
            await writeNetFile(fmScope.mountId, target, u8);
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
      if (fmScope.type === 'net') return await readNetFile(fmScope.mountId, ent.path);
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
          if (bytes) openFileViewer({ name: ent.name, path: ent.path, bytes, scope: { ...fmScope }, activeInst, onSaved: () => renderFileManager() });
        }
      };
    });
    main.querySelectorAll('[data-preview]').forEach((b) => {
      b.onclick = async () => {
        const ent = entries[Number(b.dataset.preview)];
        if (!ent) return;
        const bytes = await readEntryBytes(ent);
        if (bytes) openFileViewer({ name: ent.name, path: ent.path, bytes, scope: { ...fmScope }, activeInst, onSaved: () => renderFileManager() });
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
        } else if (fmScope.type === 'net') {
          await deleteNet(fmScope.mountId, ent.path);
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
          <button class="os-win-btn" data-fmw="min" title="${escHtml(ft('winMin'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.min : '−'}</button>
          <button class="os-win-btn" data-fmw="max" title="${escHtml(ft('winMax'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.max : '□'}</button>
          <button class="os-win-btn os-win-btn-close" data-fmw="close" title="${escHtml(ft('winClose'))}">${window.__wasmanyWM ? window.__wasmanyWM.icons.close : '&times;'}</button>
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
    osRmdir,
    osStat,
    osExists,
    osTouch,
    osChmod,
    osTruncate,
    osSymlink,
    osReadlink,
    osRealpath,
    osCopy,
    osRename,
    osFlock,
    osFlockRelease,
    osFlockList,
    osWriteFile,
    osDelete,
    osListDir,
    osReadFile,
    loadAppFiles,
    syncAppOnBoot,
    handleAppVFSChanges,
    handleAppVFSChange,
    openFileManager,
    openFileViewer,
    sha256Hex,
    deriveDisplayName,
    listInstalledApps,
    findAppsByHash,
    findAppsByBundleId,
    inspectAPKMetadata,
    nextCloneName,
    installApp,
    parseZipCentralDirectory,
    extractZipEntryBytes,
    readAPKWebAsset,
    mergeSplitsIntoApp,
    extractAppIconDataUrl,
    ensureAppIcon,
    loadInstalledAppBytes,
    readPreferences,
    savePreferences,
    readWebStorage,
    saveWebStorage,
    updateInstalledAppMeta,
    renameInstalledApp,
    uninstallApp,
    onInstalledAppsChange: (fn) => { appStoreListeners.add(fn); return () => appStoreListeners.delete(fn); },
    getMounts: () => JSON.parse(JSON.stringify(mounts)),
    notifyAppsChanged: () => refreshFMIfOpen(),
    listNetMounts,
    addNetMount,
    removeNetMount,
    testNetMount,
    listNetDir,
    readNetFile,
    writeNetFile,
    mkdirNet,
    deleteNet,
  };

  ensureFSReady();
})();
