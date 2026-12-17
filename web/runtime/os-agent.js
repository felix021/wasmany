// WasmAny Browser OS — Wabo Built-in Agent (Zero-npm Pi-Style Agent Loop)
// Supports OpenAI-compatible & Anthropic-compatible multi-provider presets (default: DeepSeek),
// standard ~/.agents/{AGENTS.md,skills} discovery, OS automation, and live Android/iOS app debugging.
(function () {
  'use strict';

  const STORAGE_PROVIDERS_KEY = 'wasmany_wabo_providers_v1';
  const STORAGE_ACTIVE_SESSION_KEY = 'wasmany_wabo_session_v1';
  const AGENTS_DIR = '/Home/.agents';
  const AGENTS_MD_PATH = '/Home/.agents/AGENTS.md';
  const SKILLS_DIR = '/Home/.agents/skills';
  const SESSIONS_DIR = '/Home/.agents/sessions';

  // ==================== 1. i18n (zh / en / fr / es / ru) ====================
  const WABO_I18N = {
    zh: {
      appTitle: 'Wabo 助手',
      subtitle: 'WasmAny OS 智能体 · 自动化与 App 排障',
      btnProviders: '模型设置',
      btnSkills: '~/.agents',
      btnNewChat: '新对话',
      btnSessions: '历史',
      btnSend: '发送',
      btnStop: '停止',
      inputPh: '告诉 Wabo 要做什么（例如：排查当前 App 报错、打开终端、修改设备定位、创建技能）…',
      needKeyBanner: '默认使用 DeepSeek，只需填入 API Key 即可开始使用：',
      keyPh: '粘贴 API Key (sk-...)',
      btnSaveKey: '保存并启用',
      btnMoreProviders: '切换/添加模型',
      welcomeTitle: '你好，我是 Wabo',
      welcomeDesc: 'WasmAny OS 原生智能体（零依赖精简内核），支持读写 OS 文件系统、执行终端命令、操控桌面与设备环境，以及实时诊断正在运行的 Android / iOS App。',
      chipDebug: '诊断当前运行的 App',
      chipOS: '巡检 OS 状态与已装应用',
      chipSkills: '查看 ~/.agents 规则与技能',
      chipFS: '验证目录操作与 flock 锁',
      provTitle: 'AI Provider 设置（支持 OpenAI / Anthropic 兼容协议）',
      provSearchPh: '搜索预设（DeepSeek / OpenAI / Claude / Gemini / 智谱 / Kimi / 百炼…）',
      provAddCustom: '自定义 Provider',
      provSavedList: '已配置 Provider',
      provPresetList: '快速添加预设',
      provKeySet: '已配置 Key',
      provKeyMissing: '未填 Key',
      provPresetHint: '按需添加常用服务',
      provName: '名称',
      provProto: '协议',
      provBaseUrl: 'Base URL',
      provApiKey: 'API Key',
      provModels: '模型列表（逗号分隔）',
      provProxy: '网络路由',
      provProxyAuto: '自动（直连优先，遇 CORS 自动走后端代理）',
      provProxyDirect: '仅浏览器直连',
      provProxyBackend: '强制走 wasmany-server 代理',
      provTest: '测试连接',
      provSave: '保存配置',
      provDelete: '删除',
      provUse: '设为当前',
      provActive: '当前使用',
      provBack: '返回对话',
      skillsTitle: '~/.agents 规范与知识库',
      skillsAgentsMd: '系统指令 (AGENTS.md)',
      skillsListTitle: '已发现技能 (skills/*/SKILL.md)',
      skillsEditBtn: '在编辑器打开',
      skillsRefresh: '重新扫描',
      thinking: '思考中…',
      runningTool: '调用工具',
      toolDone: '完成',
      toolErr: '失败',
      aborted: '已停止生成。',
      noKeyErr: '请先在上方或「模型设置」中填写当前 Provider 的 API Key。',
      corsHint: '提示：浏览器直连遇到 CORS 限制。请连接自建 wasmany-server（自动启用 /api/ai/proxy 代理），或改用支持浏览器直连的 Provider（如 DeepSeek / OpenAI / OpenRouter）。',
      sessionsEmpty: '暂无已保存会话',
      clearDone: '已开启新会话。',
    },
    en: {
      appTitle: 'Wabo Agent',
      subtitle: 'WasmAny OS Agent · Automation & App Debugging',
      btnProviders: 'Providers',
      btnSkills: '~/.agents',
      btnNewChat: 'New Chat',
      btnSessions: 'History',
      btnSend: 'Send',
      btnStop: 'Stop',
      inputPh: 'Ask Wabo anything (debug running apps, automate OS windows, run bash, edit ~/.agents)…',
      needKeyBanner: 'Default provider is DeepSeek — paste an API key to start immediately:',
      keyPh: 'Paste API Key (sk-...)',
      btnSaveKey: 'Save & Enable',
      btnMoreProviders: 'Switch / Add Provider',
      welcomeTitle: 'Hi, I am Wabo',
      welcomeDesc: 'Native WasmAny OS Agent (zero-npm lightweight loop). I can operate OS files & terminal, automate windows/device profiles, and diagnose live Android/iOS apps.',
      chipDebug: 'Diagnose running apps',
      chipOS: 'Inspect OS & installed apps',
      chipSkills: 'Inspect ~/.agents & skills',
      chipFS: 'Verify VFS & flock primitives',
      provTitle: 'AI Provider Settings (OpenAI & Anthropic Compatible)',
      provSearchPh: 'Search presets (DeepSeek / OpenAI / Claude / Gemini / GLM / Kimi / Qwen…)',
      provAddCustom: 'Custom Provider',
      provSavedList: 'Configured Providers',
      provPresetList: 'Quick Add Presets',
      provKeySet: 'Key set',
      provKeyMissing: 'No key',
      provPresetHint: 'Add common providers on demand',
      provName: 'Name',
      provProto: 'Protocol',
      provBaseUrl: 'Base URL',
      provApiKey: 'API Key',
      provModels: 'Models (comma-separated)',
      provProxy: 'Network Route',
      provProxyAuto: 'Auto (Direct first, fallback to backend proxy on CORS)',
      provProxyDirect: 'Browser Direct Only',
      provProxyBackend: 'Force wasmany-server Proxy',
      provTest: 'Test Connection',
      provSave: 'Save Provider',
      provDelete: 'Delete',
      provUse: 'Use Active',
      provActive: 'Active',
      provBack: 'Back to Chat',
      skillsTitle: '~/.agents Standard & Knowledge Base',
      skillsAgentsMd: 'System Rules (AGENTS.md)',
      skillsListTitle: 'Discovered Skills (skills/*/SKILL.md)',
      skillsEditBtn: 'Open in Editor',
      skillsRefresh: 'Rescan',
      thinking: 'Thinking…',
      runningTool: 'Running tool',
      toolDone: 'Done',
      toolErr: 'Error',
      aborted: 'Generation stopped.',
      noKeyErr: 'Please enter an API Key for the active provider first.',
      corsHint: 'Hint: Browser CORS blocked direct request. Connect wasmany-server (auto uses /api/ai/proxy) or pick a CORS-enabled provider (e.g. DeepSeek / OpenAI / OpenRouter).',
      sessionsEmpty: 'No saved sessions yet',
      clearDone: 'Started a new conversation.',
    },
    fr: {
      appTitle: 'Agent Wabo',
      subtitle: 'Agent WasmAny OS · Automatisation & Débogage',
      btnProviders: 'Fournisseurs',
      btnSkills: '~/.agents',
      btnNewChat: 'Nouveau',
      btnSessions: 'Historique',
      btnSend: 'Envoyer',
      btnStop: 'Arrêter',
      inputPh: 'Demandez à Wabo (déboguer une app, automatiser l’OS, lancer bash)…',
      needKeyBanner: 'DeepSeek est sélectionné par défaut — collez votre clé API pour démarrer :',
      keyPh: 'Clé API (sk-...)',
      btnSaveKey: 'Enregistrer',
      btnMoreProviders: 'Autres fournisseurs',
      welcomeTitle: 'Bonjour, je suis Wabo',
      welcomeDesc: 'Agent natif WasmAny OS (sans npm). Automatisation du système, fichiers/terminal et diagnostic des apps Android/iOS.',
      chipDebug: 'Diagnostiquer les apps actives',
      chipOS: 'Inspecter l’OS et les apps',
      chipSkills: 'Voir ~/.agents et compétences',
      chipFS: 'Tester VFS et flock',
      provTitle: 'Paramètres des fournisseurs IA (OpenAI / Anthropic)',
      provSearchPh: 'Rechercher un préréglage…',
      provAddCustom: 'Personnalisé',
      provSavedList: 'Fournisseurs configurés',
      provPresetList: 'Préréglages rapides',
      provKeySet: 'Clé configurée',
      provKeyMissing: 'Sans clé',
      provPresetHint: 'Ajouter des fournisseurs courants',
      provName: 'Nom',
      provProto: 'Protocole',
      provBaseUrl: 'URL de base',
      provApiKey: 'Clé API',
      provModels: 'Modèles (séparés par virgule)',
      provProxy: 'Routage réseau',
      provProxyAuto: 'Auto (Direct, puis proxy backend si CORS)',
      provProxyDirect: 'Direct uniquement',
      provProxyBackend: 'Proxy wasmany-server',
      provTest: 'Tester',
      provSave: 'Enregistrer',
      provDelete: 'Supprimer',
      provUse: 'Activer',
      provActive: 'Actif',
      provBack: 'Retour',
      skillsTitle: '~/.agents & Base de connaissances',
      skillsAgentsMd: 'Règles (AGENTS.md)',
      skillsListTitle: 'Compétences (skills/*/SKILL.md)',
      skillsEditBtn: 'Éditer',
      skillsRefresh: 'Actualiser',
      thinking: 'Réflexion…',
      runningTool: 'Outil',
      toolDone: 'OK',
      toolErr: 'Erreur',
      aborted: 'Arrêté.',
      noKeyErr: 'Veuillez saisir une clé API pour le fournisseur actif.',
      corsHint: 'Astuce : blocage CORS. Connectez wasmany-server (/api/ai/proxy) ou utilisez DeepSeek/OpenAI.',
      sessionsEmpty: 'Aucune session enregistrée',
      clearDone: 'Nouvelle conversation.',
    },
    es: {
      appTitle: 'Agente Wabo',
      subtitle: 'Agente WasmAny OS · Automatización y Depuración',
      btnProviders: 'Proveedores',
      btnSkills: '~/.agents',
      btnNewChat: 'Nuevo',
      btnSessions: 'Historial',
      btnSend: 'Enviar',
      btnStop: 'Detener',
      inputPh: 'Pide a Wabo lo que necesites (depurar apps, automatizar OS, ejecutar bash)…',
      needKeyBanner: 'DeepSeek es el proveedor predeterminado: pega tu API Key para empezar:',
      keyPh: 'API Key (sk-...)',
      btnSaveKey: 'Guardar',
      btnMoreProviders: 'Cambiar proveedor',
      welcomeTitle: 'Hola, soy Wabo',
      welcomeDesc: 'Agente nativo de WasmAny OS (sin npm). Automatización del sistema, archivos/terminal y diagnóstico de apps Android/iOS.',
      chipDebug: 'Diagnosticar apps en ejecución',
      chipOS: 'Inspeccionar OS y apps',
      chipSkills: 'Ver ~/.agents y habilidades',
      chipFS: 'Probar VFS y flock',
      provTitle: 'Proveedores de IA (OpenAI / Anthropic)',
      provSearchPh: 'Buscar preset…',
      provAddCustom: 'Personalizado',
      provSavedList: 'Proveedores configurados',
      provPresetList: 'Añadir preset rápido',
      provKeySet: 'Clave configurada',
      provKeyMissing: 'Sin clave',
      provPresetHint: 'Añadir proveedores comunes',
      provName: 'Nombre',
      provProto: 'Protocolo',
      provBaseUrl: 'Base URL',
      provApiKey: 'API Key',
      provModels: 'Modelos (separados por coma)',
      provProxy: 'Ruta de red',
      provProxyAuto: 'Auto (Directo, proxy backend si hay CORS)',
      provProxyDirect: 'Solo directo',
      provProxyBackend: 'Proxy wasmany-server',
      provTest: 'Probar',
      provSave: 'Guardar',
      provDelete: 'Eliminar',
      provUse: 'Activar',
      provActive: 'Activo',
      provBack: 'Volver',
      skillsTitle: '~/.agents y Base de Conocimiento',
      skillsAgentsMd: 'Reglas (AGENTS.md)',
      skillsListTitle: 'Habilidades (skills/*/SKILL.md)',
      skillsEditBtn: 'Abrir editor',
      skillsRefresh: 'Reescanear',
      thinking: 'Pensando…',
      runningTool: 'Herramienta',
      toolDone: 'Listo',
      toolErr: 'Error',
      aborted: 'Detenido.',
      noKeyErr: 'Introduce una API Key para el proveedor activo.',
      corsHint: 'Sugerencia: error CORS. Conecta wasmany-server (/api/ai/proxy) o usa DeepSeek/OpenAI.',
      sessionsEmpty: 'Sin sesiones guardadas',
      clearDone: 'Nueva conversación iniciada.',
    },
    ru: {
      appTitle: 'Агент Wabo',
      subtitle: 'Агент WasmAny OS · Автоматизация и отладка',
      btnProviders: 'Провайдеры',
      btnSkills: '~/.agents',
      btnNewChat: 'Новый чат',
      btnSessions: 'История',
      btnSend: 'Отправить',
      btnStop: 'Стоп',
      inputPh: 'Напишите Wabo (отладка приложений, автоматизация ОС, bash)…',
      needKeyBanner: 'По умолчанию выбран DeepSeek — вставьте API Key для начала работы:',
      keyPh: 'API Key (sk-...)',
      btnSaveKey: 'Сохранить',
      btnMoreProviders: 'Другие провайдеры',
      welcomeTitle: 'Привет, я Wabo',
      welcomeDesc: 'Встроенный агент WasmAny OS (без npm). Управление файлами, терминалом, окнами ОС и диагностика Android/iOS приложений.',
      chipDebug: 'Диагностика запущенных приложений',
      chipOS: 'Проверить состояние ОС',
      chipSkills: 'Показать ~/.agents и навыки',
      chipFS: 'Проверить VFS и flock',
      provTitle: 'Настройки AI провайдеров (OpenAI / Anthropic)',
      provSearchPh: 'Поиск провайдера…',
      provAddCustom: 'Свой провайдер',
      provSavedList: 'Настроенные провайдеры',
      provPresetList: 'Быстрые пресеты',
      provKeySet: 'Ключ задан',
      provKeyMissing: 'Нет ключа',
      provPresetHint: 'Добавляйте провайдеров по мере необходимости',
      provName: 'Название',
      provProto: 'Протокол',
      provBaseUrl: 'Base URL',
      provApiKey: 'API Key',
      provModels: 'Модели (через запятую)',
      provProxy: 'Маршрут сети',
      provProxyAuto: 'Авто (прямой, при CORS через бэкенд)',
      provProxyDirect: 'Только напрямую',
      provProxyBackend: 'Через wasmany-server proxy',
      provTest: 'Проверить',
      provSave: 'Сохранить',
      provDelete: 'Удалить',
      provUse: 'Выбрать',
      provActive: 'Активен',
      provBack: 'Назад',
      skillsTitle: '~/.agents и база знаний',
      skillsAgentsMd: 'Инструкции (AGENTS.md)',
      skillsListTitle: 'Навыки (skills/*/SKILL.md)',
      skillsEditBtn: 'Редактировать',
      skillsRefresh: 'Обновить',
      thinking: 'Думаю…',
      runningTool: 'Инструмент',
      toolDone: 'Готово',
      toolErr: 'Ошибка',
      aborted: 'Остановлено.',
      noKeyErr: 'Сначала укажите API Key для активного провайдера.',
      corsHint: 'Подсказка: блокировка CORS. Подключите wasmany-server (/api/ai/proxy) или выберите DeepSeek/OpenAI.',
      sessionsEmpty: 'Нет сохранённых сессий',
      clearDone: 'Начат новый диалог.',
    },
  };

  const wt = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (WABO_I18N[l] || WABO_I18N.en)[k] || k;
  };

  function escHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  // ==================== 2. Provider Presets (podic-inspired, Default: DeepSeek) ====================
  const PROVIDER_PRESETS = [
    {
      id: 'deepseek',
      label: 'DeepSeek',
      protocol: 'openai',
      baseUrl: 'https://api.deepseek.com',
      models: ['deepseek-chat', 'deepseek-reasoner'],
      alias: 'deepseek 深度求索',
    },
    {
      id: 'openai',
      label: 'OpenAI',
      protocol: 'openai',
      baseUrl: 'https://api.openai.com/v1',
      models: ['gpt-4.1', 'gpt-4.1-mini', 'o4-mini'],
      alias: 'openai gpt',
    },
    {
      id: 'anthropic',
      label: 'Anthropic Claude',
      protocol: 'anthropic',
      baseUrl: 'https://api.anthropic.com',
      models: ['claude-sonnet-4-5', 'claude-haiku-4-5'],
      alias: 'claude anthropic 克劳德',
    },
    {
      id: 'gemini',
      label: 'Google Gemini',
      protocol: 'openai',
      baseUrl: 'https://generativelanguage.googleapis.com/v1beta/openai',
      models: ['gemini-2.5-flash', 'gemini-2.5-pro'],
      alias: 'gemini google 谷歌',
    },
    {
      id: 'openrouter',
      label: 'OpenRouter',
      protocol: 'openai',
      baseUrl: 'https://openrouter.ai/api/v1',
      models: ['deepseek/deepseek-chat-v3-0324', 'anthropic/claude-sonnet-4', 'openai/gpt-4.1'],
      alias: 'openrouter 聚合',
    },
    {
      id: 'zhipu',
      label: '智谱 BigModel (GLM)',
      protocol: 'openai',
      baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
      models: ['glm-4.5', 'glm-4.5-air'],
      alias: 'zhipu 智谱 glm bigmodel',
    },
    {
      id: 'zhipu-coding',
      label: '智谱 Coding Plan',
      protocol: 'openai',
      baseUrl: 'https://open.bigmodel.cn/api/coding/paas/v4',
      models: ['glm-4.5', 'glm-4.5-flash'],
      alias: 'zhipu 智谱 coding glm',
    },
    {
      id: 'kimi',
      label: 'Kimi (Moonshot)',
      protocol: 'openai',
      baseUrl: 'https://api.moonshot.cn/v1',
      models: ['kimi-k2-0905-preview', 'moonshot-v1-auto'],
      alias: 'kimi moonshot 月之暗面',
    },
    {
      id: 'minimax',
      label: 'MiniMax (Anthropic)',
      protocol: 'anthropic',
      baseUrl: 'https://api.minimax.cn/anthropic/v1',
      models: ['MiniMax-M2', 'MiniMax-Text-01'],
      alias: 'minimax 海螺',
    },
    {
      id: 'dashscope',
      label: '阿里云百炼 (Qwen)',
      protocol: 'openai',
      baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
      models: ['qwen-plus', 'qwen3-coder-plus', 'qwen-max'],
      alias: 'dashscope qwen 通义 阿里',
    },
    {
      id: 'volcengine',
      label: '字节火山方舟 (豆包)',
      protocol: 'openai',
      baseUrl: 'https://ark.cn-beijing.volces.com/api/v3',
      models: ['doubao-seed-1-6', 'deepseek-v3-250324'],
      alias: 'volcengine 火山 豆包 doubao 字节',
    },
    {
      id: 'tencent',
      label: '腾讯云 TokenHub',
      protocol: 'openai',
      baseUrl: 'https://tokenhub.tencentmaas.com/v1',
      models: ['hunyuan-turbos', 'hunyuan-t1'],
      alias: 'tencent 腾讯 混元 hunyuan',
    },
    {
      id: 'siliconflow',
      label: 'SiliconFlow 硅基流动',
      protocol: 'openai',
      baseUrl: 'https://api.siliconflow.cn/v1',
      models: ['deepseek-ai/DeepSeek-V3', 'Qwen/Qwen3-Coder-30B-A3B-Instruct'],
      alias: 'siliconflow 硅基 聚合',
    },
    {
      id: 'xai',
      label: 'xAI Grok',
      protocol: 'openai',
      baseUrl: 'https://api.x.ai/v1',
      models: ['grok-3', 'grok-3-mini'],
      alias: 'grok xai 马斯克',
    },
    {
      id: 'groq',
      label: 'Groq',
      protocol: 'openai',
      baseUrl: 'https://api.groq.com/openai/v1',
      models: ['llama-3.3-70b-versatile'],
      alias: 'groq',
    },
    {
      id: 'mistral',
      label: 'Mistral',
      protocol: 'openai',
      baseUrl: 'https://api.mistral.ai/v1',
      models: ['mistral-large-latest'],
      alias: 'mistral',
    },
    {
      id: 'ollama',
      label: 'Ollama Local',
      protocol: 'openai',
      baseUrl: 'http://127.0.0.1:11434/v1',
      models: ['qwen2.5-coder:14b', 'llama3.3'],
      alias: 'ollama local 本地',
    },
  ];

  function defaultProviderStore() {
    return {
      activeProviderId: 'deepseek-default',
      activeModel: 'deepseek-chat',
      providers: [
        {
          id: 'deepseek-default',
          name: 'DeepSeek',
          protocol: 'openai',
          baseUrl: 'https://api.deepseek.com',
          apiKey: '',
          models: ['deepseek-chat', 'deepseek-reasoner'],
          proxyMode: 'auto',
        },
      ],
    };
  }

  function loadProviderStore() {
    try {
      const raw = localStorage.getItem(STORAGE_PROVIDERS_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && Array.isArray(parsed.providers) && parsed.providers.length > 0) {
          return parsed;
        }
      }
    } catch (_) {}
    return defaultProviderStore();
  }

  let providerStore = loadProviderStore();

  function saveProviderStore() {
    try {
      localStorage.setItem(STORAGE_PROVIDERS_KEY, JSON.stringify(providerStore));
    } catch (_) {}
  }

  function getActiveProvider() {
    let p = providerStore.providers.find((x) => x.id === providerStore.activeProviderId);
    if (!p) {
      p = providerStore.providers[0];
      if (p) providerStore.activeProviderId = p.id;
    }
    return p || null;
  }

  function getActiveModel() {
    const p = getActiveProvider();
    if (!p) return '';
    if (providerStore.activeModel && Array.isArray(p.models) && p.models.includes(providerStore.activeModel)) {
      return providerStore.activeModel;
    }
    const first = (p.models && p.models[0]) || '';
    providerStore.activeModel = first;
    return first;
  }

  // ==================== 3. Standard ~/.agents/{AGENTS.md,skills} Knowledge Base ====================
  const DEFAULT_AGENTS_MD = `# Wabo — WasmAny Browser OS Agent

You are **Wabo**, the built-in intelligent agent of **WasmAny Browser OS** (a WebAssembly desktop running unmodified Android \`.apk\` and iOS \`.ipa\` apps directly in the browser).

## Core Principles
1. **First-Principles Troubleshooting**: Always inspect real diagnostics, logs, UI trees, exceptions, and VFS state before drawing conclusions. Identify the root cause (missing POSIX/Android/iOS primitive, anti-tamper mismatch, layout/resource issue, network/CORS error) rather than guessing.
2. **Tool-Driven Verification**: Verify every action with tools (e.g. check \`os_get_state\`, \`app_get_diagnostics\`, \`list_dir\`, \`run_bash\`) and report concise, actionable findings.
3. **Filesystem Layout**:
   - \`~\` / \`/Home\`: User home directory.
   - \`~/.agents/AGENTS.md\`: Your persistent system instructions (editable by user or yourself).
   - \`~/.agents/skills/<name>/SKILL.md\`: Standard modular skills with YAML frontmatter (\`name\`, \`description\`). Load relevant skills on demand with \`read_skill\`.
   - \`/Shared\`: Shared folder automatically mounted into Android (\`/sdcard/Download\`) and iOS (\`$HOME/Documents/Downloads\`).
   - \`/Applications\`: Installed \`.apk\` / \`.ipa\` bundles & metadata.
   - \`/tmp\`: Temporary files & advisory \`flock\` lock files.
   - \`/mnt/<name>\`: Mounted SMB/NFS shares (when custom \`wasmany-server\` backend is connected).
4. **Language**: Respond in the user's language (default Chinese when the user writes in Chinese). Keep responses clear, structured, and free of fluff.
`;

  const DEFAULT_SKILLS = [
    {
      dir: 'app-debugger',
      content: `---
name: app-debugger
description: Diagnose and troubleshoot running Android (.apk) and iOS (.ipa) apps inside WasmAny OS — inspect diagnostics, exceptions, [UNIMPL]/[elf-unimpl]/[UNIMPL-SYM] gaps, anti-tamper checks, live UI trees, and app sandbox VFS.
---

# WasmAny App Debugger Playbook

When asked to debug or troubleshoot an app:

1. **Discover running instances**: Call \`os_get_state\` (or \`app_get_diagnostics\` directly if instanceId is known).
2. **Collect full diagnostics**: Call \`app_get_diagnostics(instanceId)\` to inspect:
   - \`bootError\`: fatal boot crash (e.g. \`BRK #0x1\`, \`PC=0x0\`, OOM).
   - \`exceptions\`: captured Dalvik Java exceptions, JNI errors, ObjC traps, or background thread exits.
   - \`topUnimpl\`: ranked missing APIs:
     - \`[UNIMPL] L...;\` -> Missing Android/JDK Java method in \`pkg/android/rt\`.
     - \`[elf-unimpl] <sym>\` -> Missing Android Bionic/Linux C symbol in \`pkg/android/elfjni\`.
     - \`[UNIMPL-SYM] _<sym>\` -> Missing iOS Darwin/Swift/ObjC symbol in \`pkg/ios/frameworks\`.
   - \`runtimeStats\`: Dalvik/ARM64 steps, engine mode (\`dbt\` vs \`interp\`), DEX count.
3. **Inspect logs in detail**: Call \`app_get_logs(instanceId, filter, tail)\` to trace:
   - \`[activity] startActivity(...)\` -> Did it land on an error/antifraud screen (e.g. \`FraudActivity\`, root check)?
   - \`[net]\` -> Did HTTPS requests fail due to offline mode / missing backend / TLS / 503?
   - \`[jni-invoke]\` / \`[jni-err]\` -> Which native \`.so\` function failed?
4. **Inspect live UI & VFS**:
   - Call \`app_get_ui_tree(instanceId)\` to verify whether native views exist or if the screen is blank/covered by an overlay.
   - Call \`app_vfs_inspect(instanceId, path)\` to check \`/data/user/0/<pkg>/files\`, \`shared_prefs\`, \`databases\` (Android) or app container \`Documents\`/\`Library\` (iOS).
5. **Interactive verification**:
   - Use \`app_interact(instanceId, action='tap_text', text='...')\` to dismiss dialogs, tap buttons, or enter text, then re-read \`app_get_ui_tree\` and \`app_get_logs\`.
6. **Report**: Summarize (a) observed symptom, (b) exact root cause with evidence from logs/UI, (c) immediate workaround in OS (e.g. Device Manager clean profile / backend proxy / interactive tap), and (d) exact runtime fix needed if it's a missing WasmAny API.
`,
    },
    {
      dir: 'os-automation',
      content: `---
name: os-automation
description: Automate WasmAny OS desktop windows, launch/install apps, configure Device Manager (clean Android/iOS templates, GPS coordinates, sensors), switch light/dark theme, and open Browser/Terminal/File Manager.
---

# WasmAny OS Automation Guide

Use these tools to control WasmAny Browser OS:

- \`os_get_state\`: Inspect open windows, installed apps in \`/Applications\`, running app instances, active theme, language, backend connection, and Device Manager config.
- \`os_window_action\`:
  - \`action: "open"\`, \`target\`: \`"terminal" | "files" | "browser" | "devices" | "install" | "tailscale" | "backend" | "wallpaper" | "help"\` (with optional \`url\` for browser or \`command\` for terminal).
  - \`action: "focus" | "minimize" | "maximize" | "close"\`, \`windowId\`.
  - \`action: "tile" | "cascade"\` to neatly arrange all open windows.
- \`os_launch_app\`: Launch an installed app by \`name\` or \`bundleId\`, or install and launch from a direct \`url\` (\`.apk\`/\`.ipa\`).
- \`os_device_config\`:
  - Switch OS theme (\`theme: "dark" | "light"\`).
  - Randomize clean anti-detection hardware fingerprint (\`randomize: "all" | "android" | "ios"\`).
  - Apply device template (\`androidTemplate\` / \`iosTemplate\`, e.g. \`"pixel8pro"\`, \`"iphone16pro"\`).
  - Set GPS coordinates (\`lat\`, \`lon\`, \`city\`).
`,
    },
    {
      dir: 'vfs-shell',
      content: `---
name: vfs-shell
description: Operate WasmAny OS Unix VFS and WebAssembly shell (BusyBox 1.37 / Bash 5.3 / Zsh 5.9), including mkdir, symlinks, flock advisory locks, /Shared app mounts, and /mnt SMB/NFS shares.
---

# WasmAny VFS & Unix Shell Guide

- Use \`read_file\`, \`write_file\`, \`edit_file\`, \`list_dir\`, \`find_files\`, \`grep_files\`, and \`fs_manage\` for fast structured file operations.
- Use \`run_bash\` to run shell pipelines, BusyBox applets, GNU Bash / Zsh scripts, or \`flock\` commands:
  - Example: \`mkdir -p ~/notes && flock -x /tmp/notes.lock -c "echo ok > ~/notes/a.txt"\`
  - Inspect active locks: \`flock --list\`
- Persistent roots synced to IndexedDB: \`/Home\` (\`~\`), \`/Shared\`, \`/Applications\`, \`/tmp\`, and mounted \`/mnt/<name>\`.
`,
    },
  ];

  let agentsSeeded = false;
  async function ensureAgentsHome() {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return;
    await fsApi.ensureFSReady();
    await fsApi.osMkdir(AGENTS_DIR);
    await fsApi.osMkdir(SKILLS_DIR);
    await fsApi.osMkdir(SESSIONS_DIR);
    if (!agentsSeeded) {
      agentsSeeded = true;
      if (!(await fsApi.osExists(AGENTS_MD_PATH))) {
        await fsApi.osWriteFile(AGENTS_MD_PATH, new TextEncoder().encode(DEFAULT_AGENTS_MD), true);
      }
      for (const sk of DEFAULT_SKILLS) {
        const skDir = `${SKILLS_DIR}/${sk.dir}`;
        const skPath = `${skDir}/SKILL.md`;
        await fsApi.osMkdir(skDir);
        if (!(await fsApi.osExists(skPath))) {
          await fsApi.osWriteFile(skPath, new TextEncoder().encode(sk.content), true);
        }
      }
    }
  }

  function parseSkillFrontmatter(mdText, fallbackName) {
    const res = { name: fallbackName, description: '', body: mdText };
    const m = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/.exec(String(mdText || ''));
    if (!m) return res;
    const fm = m[1];
    res.body = m[2] || '';
    for (const line of fm.split(/\r?\n/)) {
      const kv = /^([a-zA-Z0-9_-]+)\s*:\s*(.*)$/.exec(line.trim());
      if (!kv) continue;
      const k = kv[1].toLowerCase();
      const v = kv[2].trim().replace(/^["']|["']$/g, '');
      if (k === 'name' && v) res.name = v;
      if (k === 'description' && v) res.description = v;
    }
    return res;
  }

  async function readAgentsMd() {
    await ensureAgentsHome();
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return DEFAULT_AGENTS_MD;
    const raw = await fsApi.osReadFile(AGENTS_MD_PATH);
    return raw ? new TextDecoder('utf-8').decode(raw) : DEFAULT_AGENTS_MD;
  }

  async function listSkills() {
    await ensureAgentsHome();
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return [];
    const dirs = await fsApi.osListDir(SKILLS_DIR);
    const out = [];
    for (const ent of (dirs || [])) {
      if (!ent.isDir) continue;
      const p = `${SKILLS_DIR}/${ent.name}/SKILL.md`;
      const raw = await fsApi.osReadFile(p);
      if (!raw) continue;
      const txt = new TextDecoder('utf-8').decode(raw);
      const parsed = parseSkillFrontmatter(txt, ent.name);
      out.push({
        id: ent.name,
        name: parsed.name,
        description: parsed.description || '(no description)',
        path: p,
        content: txt,
      });
    }
    return out.sort((a, b) => a.name.localeCompare(b.name));
  }

  // ==================== 4. Wabo Tool Definitions & Execution ====================
  function normVfsPath(p) {
    let s = String(p || '').trim();
    if (!s || s === '~') return '/Home';
    if (s.startsWith('~/')) s = '/Home/' + s.slice(2);
    if (!s.startsWith('/')) s = '/Home/' + s;
    const parts = s.split('/').filter((x) => x && x !== '.');
    const out = [];
    for (const part of parts) {
      if (part === '..') out.pop();
      else out.push(part);
    }
    return '/' + out.join('/');
  }

  function findInstanceById(id) {
    const insts = (window.__wasmanyStudio && window.__wasmanyStudio.getInstances) ? window.__wasmanyStudio.getInstances() : [];
    if (id === undefined || id === null || id === '') return insts[0] || null;
    const num = Number(id);
    return insts.find((x) => x.id === num || x.bundleId === String(id) || (x.spec && x.spec.name === String(id))) || null;
  }

  function summarizeUiNode(node, depth = 0, maxDepth = 6) {
    if (!node || depth > maxDepth) return null;
    const out = {
      id: node.id,
      tag: node.tag || node.class || node.type || 'View',
    };
    if (node.resName) out.resName = node.resName;
    if (node.text) out.text = String(node.text).slice(0, 120);
    if (node.hint) out.hint = String(node.hint).slice(0, 80);
    if (node.title) out.title = String(node.title).slice(0, 80);
    if (node.visibility !== undefined && node.visibility !== 0) out.visibility = node.visibility;
    if (node.hidden) out.hidden = true;
    if (node.clickable) out.clickable = true;
    if (node.srcImage) out.hasSrcImage = true;
    if (node.bgImage) out.hasBgImage = true;
    const kids = node.children || node.subviews || [];
    if (Array.isArray(kids) && kids.length > 0) {
      out.children = kids.slice(0, 30).map((c) => summarizeUiNode(c, depth + 1, maxDepth)).filter(Boolean);
      if (kids.length > 30) out.truncatedChildren = kids.length - 30;
    }
    return out;
  }

  const WABO_TOOLS = [
    {
      name: 'read_file',
      description: 'Read a text file from WasmAny OS VFS (~, /Home, /Shared, /Applications, /tmp, /mnt/*). Supports optional 1-based line range.',
      parameters: {
        type: 'object',
        properties: {
          path: { type: 'string', description: 'File path (supports ~ prefix, e.g. ~/.agents/AGENTS.md)' },
          start_line: { type: 'integer', description: 'Optional 1-based start line' },
          end_line: { type: 'integer', description: 'Optional 1-based end line (inclusive)' },
        },
        required: ['path'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const p = normVfsPath(args.path);
        const bytes = await fsApi.osReadFile(p);
        if (!bytes) return { error: `File not found: ${p}` };
        const text = new TextDecoder('utf-8').decode(bytes);
        const lines = text.split('\n');
        const start = Math.max(1, Number(args.start_line) || 1);
        const end = Math.min(lines.length, Number(args.end_line) || Math.min(lines.length, start + 249));
        const slice = lines.slice(start - 1, end).map((ln, idx) => `${start + idx}: ${ln}`).join('\n');
        return { path: p, totalLines: lines.length, range: `${start}-${end}`, content: slice.slice(0, 14000) };
      },
    },
    {
      name: 'write_file',
      description: 'Create or overwrite a text file in WasmAny OS VFS (creates parent directories automatically).',
      parameters: {
        type: 'object',
        properties: {
          path: { type: 'string', description: 'Destination path (e.g. ~/.agents/skills/my-skill/SKILL.md)' },
          content: { type: 'string', description: 'Full text content to write' },
        },
        required: ['path', 'content'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const p = normVfsPath(args.path);
        const bytes = new TextEncoder().encode(String(args.content ?? ''));
        await fsApi.osWriteFile(p, bytes);
        return { ok: true, path: p, bytes: bytes.byteLength };
      },
    },
    {
      name: 'edit_file',
      description: 'Replace an exact substring in an existing OS VFS text file.',
      parameters: {
        type: 'object',
        properties: {
          path: { type: 'string' },
          target: { type: 'string', description: 'Exact existing text to replace' },
          replacement: { type: 'string', description: 'Replacement text' },
        },
        required: ['path', 'target', 'replacement'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const p = normVfsPath(args.path);
        const bytes = await fsApi.osReadFile(p);
        if (!bytes) return { error: `File not found: ${p}` };
        const text = new TextDecoder('utf-8').decode(bytes);
        if (!text.includes(args.target)) return { error: 'Target substring not found in file' };
        const next = text.replace(args.target, String(args.replacement ?? ''));
        await fsApi.osWriteFile(p, new TextEncoder().encode(next));
        return { ok: true, path: p, bytes: next.length };
      },
    },
    {
      name: 'list_dir',
      description: 'List directory entries in WasmAny OS VFS.',
      parameters: {
        type: 'object',
        properties: {
          path: { type: 'string', description: 'Directory path (default /Home)' },
        },
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const p = normVfsPath(args.path || '/Home');
        const entries = await fsApi.osListDir(p);
        return {
          path: p,
          entries: (entries || []).slice(0, 120).map((e) => ({ name: e.name, isDir: !!e.isDir, size: e.size || 0 })),
        };
      },
    },
    {
      name: 'find_files',
      description: 'Recursively search for files/directories by name substring under a VFS root.',
      parameters: {
        type: 'object',
        properties: {
          root: { type: 'string', description: 'Root directory (default /Home)' },
          pattern: { type: 'string', description: 'Case-insensitive substring match' },
        },
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const root = normVfsPath(args.root || '/Home');
        const q = String(args.pattern || '').toLowerCase();
        const hits = [];
        const walk = async (dir, depth) => {
          if (depth > 8 || hits.length >= 100) return;
          const ents = await fsApi.osListDir(dir);
          for (const e of (ents || [])) {
            if (hits.length >= 100) break;
            if (!q || e.name.toLowerCase().includes(q) || e.path.toLowerCase().includes(q)) {
              hits.push({ path: e.path, isDir: !!e.isDir, size: e.size || 0 });
            }
            if (e.isDir) await walk(e.path, depth + 1);
          }
        };
        await walk(root, 0);
        return { root, matches: hits };
      },
    },
    {
      name: 'grep_files',
      description: 'Search text or regex pattern across files under a VFS directory.',
      parameters: {
        type: 'object',
        properties: {
          root: { type: 'string', description: 'Directory to search (default /Home)' },
          pattern: { type: 'string', description: 'Search text or regex' },
        },
        required: ['pattern'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const root = normVfsPath(args.root || '/Home');
        let rx;
        try { rx = new RegExp(args.pattern, 'i'); }
        catch (_) { rx = new RegExp(String(args.pattern).replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'i'); }
        const matches = [];
        const dec = new TextDecoder('utf-8');
        const walk = async (dir, depth) => {
          if (depth > 6 || matches.length >= 50) return;
          const ents = await fsApi.osListDir(dir);
          for (const e of (ents || [])) {
            if (matches.length >= 50) break;
            if (e.isDir) { await walk(e.path, depth + 1); continue; }
            if (e.size > 512 * 1024) continue;
            const raw = await fsApi.osReadFile(e.path);
            if (!raw) continue;
            const lines = dec.decode(raw).split('\n');
            for (let i = 0; i < lines.length && matches.length < 50; i++) {
              if (rx.test(lines[i])) matches.push({ path: e.path, line: i + 1, text: lines[i].slice(0, 180) });
            }
          }
        };
        await walk(root, 0);
        return { root, pattern: args.pattern, matches };
      },
    },
    {
      name: 'fs_manage',
      description: 'Execute POSIX filesystem primitives: mkdir, rmdir, rm, cp, mv, touch, ln_s, stat, chmod, flock, flock_list.',
      parameters: {
        type: 'object',
        properties: {
          op: { type: 'string', enum: ['mkdir', 'rmdir', 'rm', 'cp', 'mv', 'touch', 'ln_s', 'stat', 'chmod', 'flock', 'flock_list'] },
          path: { type: 'string' },
          dest: { type: 'string', description: 'Destination path for cp/mv or link target for ln_s' },
          mode: { type: 'string', description: 'Octal mode for chmod (e.g. 755) or lock op for flock (ex|sh|ex-nb|sh-nb|un)' },
        },
        required: ['op'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const op = args.op;
        if (op === 'flock_list') return { locks: fsApi.osFlockList ? fsApi.osFlockList() : [] };
        const p = normVfsPath(args.path);
        try {
          if (op === 'mkdir') return { ok: true, path: await fsApi.osMkdir(p) };
          if (op === 'rmdir') return { ok: await fsApi.osRmdir(p), path: p };
          if (op === 'rm') return { ok: await fsApi.osDelete(p), path: p };
          if (op === 'touch') return { ok: true, path: await fsApi.osTouch(p) };
          if (op === 'stat') return (await fsApi.osStat(p)) || { error: `ENOENT: ${p}` };
          if (op === 'chmod') return { ok: true, path: await fsApi.osChmod(p, parseInt(String(args.mode || '644'), 8)) };
          if (op === 'cp') return { ok: true, dest: await fsApi.osCopy(p, normVfsPath(args.dest), true) };
          if (op === 'mv') return { ok: true, dest: await fsApi.osRename(p, normVfsPath(args.dest)) };
          if (op === 'ln_s') return { ok: true, link: await fsApi.osSymlink(String(args.dest || ''), p) };
          if (op === 'flock') return await fsApi.osFlock(p, args.mode || 'ex-nb', 'wabo-agent');
          return { error: `Unknown op: ${op}` };
        } catch (e) {
          return { error: (e && e.message) || String(e) };
        }
      },
    },
    {
      name: 'run_bash',
      description: 'Run a Unix shell command in WasmAny OS Terminal (supports BusyBox, Bash, Zsh, pipes, redirections, mkdir, flock, etc.).',
      parameters: {
        type: 'object',
        properties: {
          command: { type: 'string', description: 'Shell command line to run' },
          cwd: { type: 'string', description: 'Optional working directory (default /Home)' },
          shell: { type: 'string', enum: ['bash', 'zsh', 'busybox'], description: 'Optional shell (default bash)' },
        },
        required: ['command'],
      },
      async run(args) {
        const term = window.__wasmanyTerminal;
        if (!term || typeof term.execHeadless !== 'function') return { error: 'Terminal engine unavailable' };
        const res = await term.execHeadless(args.command, { cwd: args.cwd || '/Home', shell: args.shell || 'bash' });
        return {
          code: res.code,
          cwd: res.cwd,
          stdout: String(res.stdout || '').slice(0, 10000),
          stderr: String(res.stderr || '').slice(0, 4000),
        };
      },
    },
    {
      name: 'read_skill',
      description: 'Load the full instructions of a skill from ~/.agents/skills/<name>/SKILL.md.',
      parameters: {
        type: 'object',
        properties: {
          name: { type: 'string', description: 'Skill name or directory id (e.g. app-debugger)' },
        },
        required: ['name'],
      },
      async run(args) {
        const skills = await listSkills();
        const q = String(args.name || '').toLowerCase();
        const found = skills.find((s) => s.id.toLowerCase() === q || s.name.toLowerCase() === q);
        if (!found) return { error: `Skill not found: ${args.name}`, available: skills.map((s) => s.name) };
        return { name: found.name, path: found.path, content: found.content };
      },
    },
    {
      name: 'os_get_state',
      description: 'Get live snapshot of WasmAny OS: running app instances, open windows, installed apps, theme, language, backend status, and Device Manager config.',
      parameters: { type: 'object', properties: {} },
      async run() {
        const studio = window.__wasmanyStudio || {};
        const insts = studio.getInstances ? studio.getInstances() : [];
        const wm = window.__wasmanyWM;
        const fsApi = window.__wasmanyFS;
        const hw = window.__wasmanyHWPanel;
        const installed = fsApi && fsApi.listInstalledApps ? await fsApi.listInstalledApps() : [];
        return {
          build: window.__WASMANY_BUILD__ || {},
          theme: document.body.classList.contains('theme-light') ? 'light' : 'dark',
          lang: window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh',
          backendMode: studio.getBackendMode ? studio.getBackendMode() : 'unknown',
          runningInstances: insts.map((i) => ({
            id: i.id,
            platform: i.platform,
            name: i.displayName || (i.spec && i.spec.name) || ('App #' + i.id),
            bundleId: i.bundleId || '',
            bootCompleted: !!i.bootCompleted,
            bootError: i.bootError || '',
            exceptionsCount: (i.exceptions || []).length,
            hasVisibleUI: typeof i.hasVisibleUI === 'function' ? i.hasVisibleUI() : false,
            runtimeStats: i.runtimeStats || {},
          })),
          installedApps: installed.map((a) => ({
            id: a.id,
            name: a.name,
            platform: a.platform,
            bundleId: a.bundleId || '',
            version: a.version || '',
          })),
          windows: wm && wm.getWindows ? wm.getWindows().map((w) => ({
            id: w.id,
            title: w.title,
            minimized: !!w.minimized,
            maximized: !!w.maximized,
            x: w.x, y: w.y, width: w.width, height: w.height,
          })) : [],
          deviceConfig: hw && hw.getConfig ? {
            android: hw.getConfig().device && hw.getConfig().device.android,
            ios: hw.getConfig().device && hw.getConfig().device.ios,
            gps: hw.getConfig().gps,
          } : null,
        };
      },
    },
    {
      name: 'os_window_action',
      description: 'Open an OS tool window (terminal/files/browser/devices/install/tailscale/backend/wallpaper/help) or manipulate/arrange existing windows.',
      parameters: {
        type: 'object',
        properties: {
          action: { type: 'string', enum: ['open', 'focus', 'minimize', 'maximize', 'close', 'tile', 'cascade'] },
          target: { type: 'string', description: 'For action=open: terminal|files|browser|devices|install|tailscale|backend|wallpaper|help' },
          windowId: { type: 'string', description: 'Target window ID for focus/minimize/maximize/close' },
          url: { type: 'string', description: 'Optional URL when opening browser' },
          command: { type: 'string', description: 'Optional command when opening terminal' },
        },
        required: ['action'],
      },
      async run(args) {
        const wm = window.__wasmanyWM;
        const a = args.action;
        if (a === 'tile' && wm && wm.arrangeTile) { wm.arrangeTile(); return { ok: true, action: 'tile' }; }
        if (a === 'cascade' && wm && wm.arrangeCascade) { wm.arrangeCascade(); return { ok: true, action: 'cascade' }; }
        if (a === 'focus' && wm && args.windowId) { wm.restoreWindow(args.windowId); return { ok: true }; }
        if (a === 'minimize' && wm && args.windowId) { wm.minimizeWindow(args.windowId); return { ok: true }; }
        if (a === 'maximize' && wm && args.windowId) { wm.toggleMaximize(args.windowId); return { ok: true }; }
        if (a === 'close' && args.windowId) {
          const btn = document.querySelector(`#win_${CSS.escape(args.windowId)} .os-win-btn-close`);
          if (btn) btn.click();
          else if (wm) wm.unregisterWindow(args.windowId);
          return { ok: true };
        }
        if (a === 'open') {
          const tgt = String(args.target || '').toLowerCase();
          if (tgt === 'terminal') { window.__wasmanyTerminal && window.__wasmanyTerminal.open({ command: args.command }); return { ok: true, opened: 'terminal' }; }
          if (tgt === 'files') { window.__wasmanyFS && window.__wasmanyFS.openFileManager(); return { ok: true, opened: 'files' }; }
          if (tgt === 'browser') { window.__wasmanyBrowser && window.__wasmanyBrowser.open(args.url ? { url: args.url } : {}); return { ok: true, opened: 'browser' }; }
          if (tgt === 'devices') { window.__wasmanyHWPanel && window.__wasmanyHWPanel.open(); return { ok: true, opened: 'devices' }; }
          if (tgt === 'tailscale') { window.__wasmanyTailscale && window.__wasmanyTailscale.open(); return { ok: true, opened: 'tailscale' }; }
          if (tgt === 'help') { window.__wasmanyHelp && window.__wasmanyHelp.open(); return { ok: true, opened: 'help' }; }
          if (tgt === 'install') { const b = document.getElementById('deskIconInstall'); if (b) b.click(); return { ok: true, opened: 'install' }; }
          if (tgt === 'backend') { const b = document.getElementById('deskIconBackend'); if (b) b.click(); return { ok: true, opened: 'backend' }; }
          if (tgt === 'wallpaper') { const b = document.getElementById('deskIconWallpaper'); if (b) b.click(); return { ok: true, opened: 'wallpaper' }; }
          return { error: `Unknown target: ${tgt}` };
        }
        return { error: `Unsupported action: ${a}` };
      },
    },
    {
      name: 'os_launch_app',
      description: 'Launch an installed app from /Applications (by name or bundleId) or install & launch from an .apk/.ipa URL.',
      parameters: {
        type: 'object',
        properties: {
          query: { type: 'string', description: 'Installed app name or bundleId substring' },
          url: { type: 'string', description: 'Optional direct .apk or .ipa URL to launch' },
        },
      },
      async run(args) {
        if (args.url && window.__wasmanyOpenLocalURL) {
          const fname = args.url.split('/').pop().split('?')[0] || 'app.apk';
          window.__wasmanyOpenLocalURL(args.url, fname);
          return { ok: true, launchedUrl: args.url, name: fname };
        }
        const fsApi = window.__wasmanyFS;
        if (!fsApi || !fsApi.listInstalledApps) return { error: 'App store unavailable' };
        const apps = await fsApi.listInstalledApps();
        const q = String(args.query || '').toLowerCase();
        const found = apps.find((a) => (a.name || '').toLowerCase().includes(q) || (a.bundleId || '').toLowerCase().includes(q));
        if (!found) return { error: `Installed app not found matching "${args.query}"`, installed: apps.map((a) => ({ name: a.name, bundleId: a.bundleId })) };
        if (window.__wasmanyStudio && window.__wasmanyStudio.launchInstalledApp) {
          await window.__wasmanyStudio.launchInstalledApp(found);
          return { ok: true, launched: found.name, bundleId: found.bundleId };
        }
        return { error: 'launchInstalledApp hook unavailable' };
      },
    },
    {
      name: 'os_device_config',
      description: 'Update OS theme (dark/light), randomize clean Android/iOS device profile, apply device template, or set GPS coordinates.',
      parameters: {
        type: 'object',
        properties: {
          theme: { type: 'string', enum: ['dark', 'light'] },
          randomize: { type: 'string', enum: ['all', 'android', 'ios'] },
          androidTemplate: { type: 'string' },
          iosTemplate: { type: 'string' },
          gpsLat: { type: 'number' },
          gpsLon: { type: 'number' },
        },
      },
      async run(args) {
        const applied = {};
        if (args.theme && window.__wasmanyTheme && window.__wasmanyTheme.setTheme) {
          window.__wasmanyTheme.setTheme(args.theme);
          applied.theme = args.theme;
        }
        const hw = window.__wasmanyHWPanel;
        if (hw) {
          if (args.androidTemplate && hw.applyAndroidTemplate) { hw.applyAndroidTemplate(args.androidTemplate); applied.androidTemplate = args.androidTemplate; }
          if (args.iosTemplate && hw.applyIOSTemplate) { hw.applyIOSTemplate(args.iosTemplate); applied.iosTemplate = args.iosTemplate; }
          if (args.randomize && hw.randomizeCleanDevice) { hw.randomizeCleanDevice(args.randomize); applied.randomize = args.randomize; }
          if (typeof args.gpsLat === 'number' && typeof args.gpsLon === 'number' && hw.getConfig && hw.setConfig) {
            const cfg = hw.getConfig();
            cfg.gps = { ...(cfg.gps || {}), lat: args.gpsLat, lon: args.gpsLon, enabled: true };
            hw.setConfig(cfg);
            applied.gps = { lat: args.gpsLat, lon: args.gpsLon };
          }
        }
        return { ok: true, applied };
      },
    },
    {
      name: 'app_get_diagnostics',
      description: 'Get full diagnostics for a running Android/iOS app instance: bootError, exceptions, topUnimpl APIs, runtimeStats, UI state, overlay, and last 60 logs.',
      parameters: {
        type: 'object',
        properties: {
          instanceId: { type: 'integer', description: 'Running app instance ID (omit to use first running app)' },
        },
      },
      async run(args) {
        const inst = findInstanceById(args.instanceId);
        if (!inst) return { error: 'No running app instance found' };
        const diag = typeof inst.buildDiagnostics === 'function' ? inst.buildDiagnostics() : {
          instanceId: inst.id,
          platform: inst.platform,
          bundleId: inst.bundleId,
          bootError: inst.bootError,
          exceptions: inst.exceptions,
          runtimeStats: inst.runtimeStats,
        };
        const tailLogs = (inst.logs || []).slice(-60);
        return { diagnostics: diag, recentLogs: tailLogs };
      },
    },
    {
      name: 'app_get_logs',
      description: 'Filter and tail runtime logs of a running app instance.',
      parameters: {
        type: 'object',
        properties: {
          instanceId: { type: 'integer' },
          filter: { type: 'string', description: 'Optional regex or substring filter (e.g. UNIMPL|exc|activity|net|jni)' },
          tail: { type: 'integer', description: 'Max lines to return (default 80, max 200)' },
        },
      },
      async run(args) {
        const inst = findInstanceById(args.instanceId);
        if (!inst) return { error: 'No running app instance found' };
        let logs = inst.logs || [];
        if (args.filter) {
          let rx;
          try { rx = new RegExp(args.filter, 'i'); }
          catch (_) { rx = new RegExp(String(args.filter).replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'i'); }
          logs = logs.filter((l) => rx.test(l));
        }
        const n = Math.min(200, Math.max(1, Number(args.tail) || 80));
        return { instanceId: inst.id, totalMatched: logs.length, lines: logs.slice(-n) };
      },
    },
    {
      name: 'app_get_ui_tree',
      description: 'Inspect the live native UI tree and WebView/overlay state of a running Android/iOS app instance.',
      parameters: {
        type: 'object',
        properties: {
          instanceId: { type: 'integer' },
        },
      },
      async run(args) {
        const inst = findInstanceById(args.instanceId);
        if (!inst) return { error: 'No running app instance found' };
        const s = inst.snapshot || {};
        if (inst.platform === 'android' && s.android) {
          return {
            instanceId: inst.id,
            platform: 'android',
            hasVisibleUI: inst.hasVisibleUI(),
            overlay: s.android.overlay || null,
            webView: s.android.webView ? { url: s.android.webView.url, htmlLen: (s.android.webView.html || '').length } : null,
            root: summarizeUiNode(s.android.root, 0, 7),
          };
        }
        if (inst.platform === 'ios' && s.ios) {
          return {
            instanceId: inst.id,
            platform: 'ios',
            hasVisibleUI: inst.hasVisibleUI(),
            overlay: s.ios.overlay || null,
            root: summarizeUiNode(s.ios.root, 0, 7),
          };
        }
        return { instanceId: inst.id, platform: inst.platform, snapshot: null };
      },
    },
    {
      name: 'app_interact',
      description: 'Interact with a running app: tap_text (click visible UI element by text), back, reload, or stop.',
      parameters: {
        type: 'object',
        properties: {
          instanceId: { type: 'integer' },
          action: { type: 'string', enum: ['tap_text', 'back', 'reload', 'stop'] },
          text: { type: 'string', description: 'Text substring to match when action=tap_text' },
        },
        required: ['action'],
      },
      async run(args) {
        const inst = findInstanceById(args.instanceId);
        if (!inst) return { error: 'No running app instance found' };
        if (args.action === 'stop') {
          if (typeof inst.destroy === 'function') inst.destroy();
          return { ok: true, stopped: inst.id };
        }
        if (args.action === 'reload') {
          if (typeof inst.reload === 'function') { inst.reload(); return { ok: true, reloaded: inst.id }; }
          const btn = inst.elCard && inst.elCard.querySelector('[data-act="reload"]');
          if (btn) { btn.click(); return { ok: true, reloaded: inst.id }; }
          return { error: 'Reload control not found' };
        }
        if (args.action === 'back') {
          if (inst.callWorker) {
            await inst.callWorker('back', {});
            return { ok: true, action: 'back' };
          }
          return { error: 'Worker not ready' };
        }
        if (args.action === 'tap_text') {
          const q = String(args.text || '').toLowerCase();
          if (!q || !inst.elScreen) return { error: 'Missing text or screen element' };
          const candidates = [...inst.elScreen.querySelectorAll('button, [role="button"], .and-btn, .ios-btn, .and-text, .ios-label, input, a, div')];
          const hit = candidates.find((el) => el.childElementCount === 0 && (el.textContent || '').trim().toLowerCase().includes(q))
            || candidates.find((el) => (el.textContent || '').trim().toLowerCase().includes(q));
          if (!hit) return { error: `No rendered UI element containing "${args.text}"` };
          hit.click();
          return { ok: true, clickedText: (hit.textContent || '').trim().slice(0, 80) };
        }
        return { error: `Unknown action: ${args.action}` };
      },
    },
    {
      name: 'app_vfs_inspect',
      description: 'List directory or read a file inside a running app’s isolated sandbox VFS (Android /data/user/0/<pkg> or iOS container).',
      parameters: {
        type: 'object',
        properties: {
          instanceId: { type: 'integer' },
          op: { type: 'string', enum: ['list', 'read'] },
          path: { type: 'string', description: 'Guest VFS path inside the app sandbox' },
        },
        required: ['op', 'path'],
      },
      async run(args) {
        const inst = findInstanceById(args.instanceId);
        if (!inst || !inst.callWorker) return { error: 'No running app instance with active worker' };
        try {
          if (args.op === 'list') {
            const entries = await inst.callWorker('listVfs', { path: args.path });
            return { instanceId: inst.id, path: args.path, entries: (entries || []).slice(0, 120) };
          }
          if (args.op === 'read') {
            const raw = await inst.callWorker('readVfs', { path: args.path });
            if (!raw) return { error: `File not found in app VFS: ${args.path}` };
            const u8 = raw instanceof Uint8Array ? raw : new Uint8Array(raw);
            const text = new TextDecoder('utf-8').decode(u8.subarray(0, 16384));
            return { instanceId: inst.id, path: args.path, size: u8.byteLength, preview: text };
          }
          return { error: `Unknown op: ${args.op}` };
        } catch (e) {
          return { error: (e && e.message) || String(e) };
        }
      },
    },
    {
      name: 'ask_question',
      description: 'Ask the user one or more structured multiple-choice questions (with optional custom input) and pause until they submit an answer.',
      parameters: {
        type: 'object',
        properties: {
          questions: {
            type: 'array',
            items: {
              type: 'object',
              properties: {
                question: { type: 'string', description: 'The question to ask the user' },
                options: { type: 'array', items: { type: 'string' }, description: 'List of options (prefix recommended option with (Recommended))' },
                multi_select: { type: 'boolean', description: 'Allow selecting multiple options' },
              },
              required: ['question', 'options'],
            },
          },
        },
        required: ['questions'],
      },
      async run(args, ctx) {
        const rawQs = Array.isArray(args.questions)
          ? args.questions
          : (args.question && Array.isArray(args.options) ? [args] : []);
        const questions = rawQs
          .map((q) => ({
            question: String(q.question || q.prompt || '').trim(),
            options: Array.isArray(q.options) ? q.options.map((o) => String(o)) : [],
            multi_select: Boolean(q.multi_select || q.is_multi_select),
          }))
          .filter((q) => q.question && q.options.length > 0);
        if (!questions.length) return { error: 'ask_question requires at least one question with options' };
        if (!ctx || typeof ctx.askUser !== 'function') {
          return { answers: questions.map((q) => ({ question: q.question, selected: [q.options[0]] })) };
        }
        return await ctx.askUser(questions);
      },
    },
  ];

  const TOOL_MAP = new Map(WABO_TOOLS.map((t) => [t.name, t]));

  // ==================== 5. Dual-Protocol Streaming LLM Client (OpenAI + Anthropic) ====================
  function buildEndpointUrl(provider) {
    const base = String(provider.baseUrl || '').trim().replace(/\/+$/, '');
    if (provider.protocol === 'anthropic') {
      if (base.endsWith('/v1/messages')) return base;
      if (base.endsWith('/v1')) return base + '/messages';
      return base + '/v1/messages';
    }
    if (base.endsWith('/chat/completions')) return base;
    if (base.endsWith('/v1') || /\/v\d+$/.test(base) || base.includes('/compatible-mode/v1')) {
      return base + '/chat/completions';
    }
    return base + '/v1/chat/completions';
  }

  function getBackendProxyEndpoint() {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.apiURL === 'function') {
      return window.__wasmanyStudio.apiURL('/api/ai/proxy') || '';
    }
    return '';
  }

  async function fetchLLMWithRoute(provider, url, headers, bodyObj, signal) {
    const mode = provider.proxyMode || 'auto';
    const proxyUrl = getBackendProxyEndpoint();
    const callProxy = async () => {
      if (!proxyUrl) throw new Error('Backend proxy not connected');
      const authHdrs = (window.__wasmanyStudio && window.__wasmanyStudio.authHeaders) ? window.__wasmanyStudio.authHeaders() : {};
      return await fetch(proxyUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authHdrs },
        body: JSON.stringify({ url, method: 'POST', headers, body: bodyObj }),
        signal,
      });
    };
    const callDirect = async () => fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...headers },
      body: JSON.stringify(bodyObj),
      signal,
    });

    if (mode === 'proxy') return await callProxy();
    try {
      return await callDirect();
    } catch (err) {
      if (signal && signal.aborted) throw err;
      if (mode === 'auto' && proxyUrl) {
        return await callProxy();
      }
      const msg = (err && err.message) || String(err);
      if (/failed to fetch|networkerror|cors/i.test(msg)) {
        throw new Error(`${msg}\n${wt('corsHint')}`);
      }
      throw err;
    }
  }

  function toOpenAIMessages(systemPrompt, history) {
    const msgs = [{ role: 'system', content: systemPrompt }];
    for (const m of history) {
      if (m.role === 'user') {
        msgs.push({ role: 'user', content: m.content });
      } else if (m.role === 'assistant') {
        const obj = { role: 'assistant', content: m.content || '' };
        if (m.toolCalls && m.toolCalls.length > 0) {
          obj.tool_calls = m.toolCalls.map((tc) => ({
            id: tc.id,
            type: 'function',
            function: {
              name: tc.name,
              arguments: typeof tc.arguments === 'string' ? tc.arguments : JSON.stringify(tc.arguments || {}),
            },
          }));
        }
        msgs.push(obj);
      } else if (m.role === 'tool') {
        msgs.push({
          role: 'tool',
          tool_call_id: m.toolCallId,
          content: typeof m.content === 'string' ? m.content : JSON.stringify(m.content),
        });
      }
    }
    return msgs;
  }

  function toAnthropicMessages(history) {
    const msgs = [];
    let i = 0;
    while (i < history.length) {
      const m = history[i];
      if (m.role === 'user') {
        msgs.push({ role: 'user', content: m.content });
        i++;
      } else if (m.role === 'assistant') {
        const blocks = [];
        if (m.content) blocks.push({ type: 'text', text: m.content });
        if (m.toolCalls && m.toolCalls.length) {
          for (const tc of m.toolCalls) {
            let inputObj = {};
            try { inputObj = typeof tc.arguments === 'string' ? JSON.parse(tc.arguments || '{}') : (tc.arguments || {}); } catch (_) {}
            blocks.push({ type: 'tool_use', id: tc.id, name: tc.name, input: inputObj });
          }
        }
        msgs.push({ role: 'assistant', content: blocks.length ? blocks : [{ type: 'text', text: '' }] });
        i++;
      } else if (m.role === 'tool') {
        // Group consecutive tool results into one user message (Anthropic spec)
        const results = [];
        while (i < history.length && history[i].role === 'tool') {
          const tm = history[i];
          results.push({
            type: 'tool_result',
            tool_use_id: tm.toolCallId,
            content: typeof tm.content === 'string' ? tm.content : JSON.stringify(tm.content),
          });
          i++;
        }
        msgs.push({ role: 'user', content: results });
      } else {
        i++;
      }
    }
    return msgs;
  }

  async function callLLMStream(provider, model, systemPrompt, history, onDelta, signal) {
    const url = buildEndpointUrl(provider);
    const isAnthropic = provider.protocol === 'anthropic';
    const headers = {};
    let bodyObj;

    if (isAnthropic) {
      headers['x-api-key'] = provider.apiKey || '';
      headers['anthropic-version'] = '2023-06-01';
      headers['anthropic-dangerous-direct-browser-access'] = 'true';
      bodyObj = {
        model,
        max_tokens: 4096,
        stream: true,
        system: systemPrompt,
        messages: toAnthropicMessages(history),
        tools: WABO_TOOLS.map((t) => ({
          name: t.name,
          description: t.description,
          input_schema: t.parameters,
        })),
      };
    } else {
      if (provider.apiKey) headers['Authorization'] = `Bearer ${provider.apiKey}`;
      bodyObj = {
        model,
        stream: true,
        messages: toOpenAIMessages(systemPrompt, history),
        tools: WABO_TOOLS.map((t) => ({
          type: 'function',
          function: {
            name: t.name,
            description: t.description,
            parameters: t.parameters,
          },
        })),
        tool_choice: 'auto',
      };
    }

    const resp = await fetchLLMWithRoute(provider, url, headers, bodyObj, signal);
    if (!resp.ok) {
      const errTxt = await resp.text().catch(() => '');
      throw new Error(`HTTP ${resp.status}: ${errTxt.slice(0, 400) || resp.statusText}`);
    }

    const ct = (resp.headers.get('content-type') || '').toLowerCase();
    // Non-streaming JSON fallback
    if (!ct.includes('text/event-stream') && !ct.includes('octet-stream')) {
      const data = await resp.json();
      if (isAnthropic) {
        let text = '';
        let thinking = '';
        const toolCalls = [];
        for (const blk of (data.content || [])) {
          if (blk.type === 'text') text += blk.text || '';
          else if (blk.type === 'thinking') thinking += blk.thinking || '';
          else if (blk.type === 'tool_use') {
            toolCalls.push({ id: blk.id, name: blk.name, arguments: JSON.stringify(blk.input || {}) });
          }
        }
        if (thinking) onDelta({ thinking });
        if (text) onDelta({ text });
        return { content: text, thinking, toolCalls };
      } else {
        const msg = (data.choices && data.choices[0] && data.choices[0].message) || {};
        const text = msg.content || '';
        const thinking = msg.reasoning_content || '';
        const toolCalls = (msg.tool_calls || []).map((tc) => ({
          id: tc.id || ('call_' + Math.random().toString(36).slice(2, 10)),
          name: tc.function && tc.function.name,
          arguments: (tc.function && tc.function.arguments) || '{}',
        }));
        if (thinking) onDelta({ thinking });
        if (text) onDelta({ text });
        return { content: text, thinking, toolCalls };
      }
    }

    // Streaming SSE parser
    const reader = resp.body.getReader();
    const dec = new TextDecoder('utf-8');
    let buf = '';
    let content = '';
    let thinking = '';
    const tcByIdx = new Map();
    const anthBlocks = new Map();

    const processLine = (line) => {
      const trimmed = line.trim();
      if (!trimmed || !trimmed.startsWith('data:')) return;
      const payload = trimmed.slice(5).trim();
      if (!payload || payload === '[DONE]') return;
      let ev;
      try { ev = JSON.parse(payload); } catch (_) { return; }

      if (isAnthropic) {
        if (ev.type === 'content_block_start' && ev.content_block) {
          const blk = ev.content_block;
          if (blk.type === 'tool_use') {
            anthBlocks.set(ev.index, { id: blk.id, name: blk.name, json: '' });
          }
        } else if (ev.type === 'content_block_delta' && ev.delta) {
          if (ev.delta.type === 'text_delta' && ev.delta.text) {
            content += ev.delta.text;
            onDelta({ text: ev.delta.text });
          } else if (ev.delta.type === 'thinking_delta' && ev.delta.thinking) {
            thinking += ev.delta.thinking;
            onDelta({ thinking: ev.delta.thinking });
          } else if (ev.delta.type === 'input_json_delta' && ev.delta.partial_json) {
            const b = anthBlocks.get(ev.index);
            if (b) b.json += ev.delta.partial_json;
          }
        }
      } else {
        const delta = ev.choices && ev.choices[0] && ev.choices[0].delta;
        if (!delta) return;
        if (delta.reasoning_content) {
          thinking += delta.reasoning_content;
          onDelta({ thinking: delta.reasoning_content });
        }
        if (delta.content) {
          content += delta.content;
          onDelta({ text: delta.content });
        }
        if (Array.isArray(delta.tool_calls)) {
          for (const d of delta.tool_calls) {
            const idx = typeof d.index === 'number' ? d.index : 0;
            let slot = tcByIdx.get(idx);
            if (!slot) {
              slot = { id: d.id || ('call_' + idx + '_' + Date.now()), name: '', arguments: '' };
              tcByIdx.set(idx, slot);
            }
            if (d.id) slot.id = d.id;
            if (d.function && d.function.name) slot.name += d.function.name;
            if (d.function && d.function.arguments) slot.arguments += d.function.arguments;
          }
        }
      }
    };

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, nl);
        buf = buf.slice(nl + 1);
        processLine(line);
      }
    }
    if (buf.trim()) processLine(buf);

    const toolCalls = isAnthropic
      ? [...anthBlocks.values()].map((b) => ({ id: b.id, name: b.name, arguments: b.json || '{}' }))
      : [...tcByIdx.entries()].sort((a, b) => a[0] - b[0]).map(([, v]) => v).filter((v) => v.name);

    return { content, thinking, toolCalls };
  }

  // ==================== 6. Lightweight Markdown Renderer ====================
  function renderMarkdown(md) {
    let s = escHtml(String(md || ''));
    const codeBlocks = [];
    s = s.replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (_, lang, code) => {
      const idx = codeBlocks.length;
      codeBlocks.push(`<pre class="wabo-pre"><code>${code}</code></pre>`);
      return `\u0000CODE${idx}\u0000`;
    });
    s = s.replace(/`([^`\n]+)`/g, '<code class="wabo-icode">$1</code>');
    s = s.replace(/^### (.+)$/gm, '<div class="wabo-h3">$1</div>');
    s = s.replace(/^## (.+)$/gm, '<div class="wabo-h2">$1</div>');
    s = s.replace(/^# (.+)$/gm, '<div class="wabo-h1">$1</div>');
    s = s.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
    s = s.replace(/^\s*[-*] (.+)$/gm, '<div class="wabo-li">• $1</div>');
    s = s.replace(/^\s*(\d+)\. (.+)$/gm, '<div class="wabo-li">$1. $2</div>');
    s = s.replace(/\n/g, '<br/>');
    s = s.replace(/\u0000CODE(\d+)\u0000/g, (_, i) => codeBlocks[Number(i)] || '');
    return s;
  }

  // ==================== 7. Core Pi-Style Agent Session & Loop ====================
  let currentSession = {
    id: 'wabo-' + Date.now(),
    title: 'New Chat',
    messages: [], // { role: 'user'|'assistant'|'tool', content, thinking?, toolCalls?, toolCallId?, toolName?, toolArgs?, toolStatus? }
    updatedAt: Date.now(),
  };

  async function saveCurrentSession() {
    const fsApi = window.__wasmanyFS;
    if (!fsApi || currentSession.messages.length === 0) return;
    try {
      await ensureAgentsHome();
      currentSession.updatedAt = Date.now();
      const firstUser = currentSession.messages.find((m) => m.role === 'user');
      if (firstUser) currentSession.title = String(firstUser.content || 'Chat').slice(0, 48);
      const p = `${SESSIONS_DIR}/${currentSession.id}.json`;
      await fsApi.osWriteFile(p, new TextEncoder().encode(JSON.stringify(currentSession, null, 2)), true);
      try { localStorage.setItem(STORAGE_ACTIVE_SESSION_KEY, currentSession.id); } catch (_) {}
    } catch (_) {}
  }

  async function listSavedSessions() {
    await ensureAgentsHome();
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return [];
    const ents = await fsApi.osListDir(SESSIONS_DIR);
    const out = [];
    for (const e of (ents || [])) {
      if (e.isDir || !e.name.endsWith('.json')) continue;
      try {
        const raw = await fsApi.osReadFile(e.path);
        if (!raw) continue;
        const s = JSON.parse(new TextDecoder('utf-8').decode(raw));
        if (s && s.id) out.push(s);
      } catch (_) {}
    }
    return out.sort((a, b) => (b.updatedAt || 0) - (a.updatedAt || 0));
  }

  async function buildDynamicSystemPrompt() {
    const agentsMd = await readAgentsMd();
    const skills = await listSkills();
    const studio = window.__wasmanyStudio || {};
    const insts = studio.getInstances ? studio.getInstances() : [];
    const runningSummary = insts.length
      ? insts.map((i) => `- #${i.id} [${i.platform}] ${i.displayName || (i.spec && i.spec.name) || 'App'} (${i.bundleId || 'unknown'}) · exc=${(i.exceptions || []).length} · ui=${i.hasVisibleUI && i.hasVisibleUI() ? 'visible' : 'blank'}${i.bootError ? ` · bootError=${i.bootError}` : ''}`).join('\n')
      : '(none currently running)';
    const skillsCatalog = skills.length
      ? skills.map((s) => `- **${s.name}** (\`${s.path}\`): ${s.description}`).join('\n')
      : '(no skills found)';

    return [
      agentsMd.trim(),
      '',
      '## Available Skills (~/.agents/skills)',
      'Call `read_skill(name)` when a task matches one of these skills:',
      skillsCatalog,
      '',
      '## Live WasmAny OS Context',
      `- Build: ${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.version) || 'dev'} (${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || 'local'})`,
      `- Theme: ${document.documentElement.dataset.theme || 'dark'} · Language: ${window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh'}`,
      `- Running App Instances:\n${runningSummary}`,
    ].join('\n');
  }

  let activeAbort = null;
  let agentBusy = false;

  async function runAgentTurn(userText, uiHooks) {
    const text = String(userText || '').trim();
    if (!text) return;

    // Built-in local slash commands (zero token cost)
    if (text === '/clear' || text === '/new') {
      currentSession = { id: 'wabo-' + Date.now(), title: 'New Chat', messages: [], updatedAt: Date.now() };
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text === '/skills' || text === '/agents') {
      if (uiHooks && uiHooks.openSkillsView) uiHooks.openSkillsView();
      return;
    }
    if (text === '/providers' || text === '/model') {
      if (uiHooks && uiHooks.openProvidersView) uiHooks.openProvidersView();
      return;
    }
    if (text === '/help') {
      currentSession.messages.push({ role: 'user', content: text });
      currentSession.messages.push({
        role: 'assistant',
        content: [
          '### Wabo Slash Commands',
          '- `/debug [id]` — Diagnose running Android/iOS app instance',
          '- `/providers` — Configure OpenAI / Anthropic compatible providers',
          '- `/skills` — View & edit `~/.agents/AGENTS.md` and skills',
          '- `/clear` — Start a new session',
          '- `/help` — Show this help',
        ].join('\n'),
      });
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }

    let prompt = text;
    if (text.startsWith('/debug')) {
      const arg = text.slice(6).trim();
      prompt = arg
        ? `Please load the app-debugger skill and perform a thorough diagnostic of running app instance ${arg}.`
        : 'Please load the app-debugger skill, inspect all running app instances, diagnose any errors/exceptions/blank UI, and report root causes with actionable fixes.';
    }

    const provider = getActiveProvider();
    const model = getActiveModel();
    if (!provider || (!provider.apiKey && !String(provider.baseUrl || '').includes('127.0.0.1') && !String(provider.baseUrl || '').includes('localhost'))) {
      currentSession.messages.push({ role: 'user', content: prompt });
      currentSession.messages.push({ role: 'assistant', content: `⚠️ ${wt('noKeyErr')}` });
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }

    currentSession.messages.push({ role: 'user', content: prompt });
    agentBusy = true;
    activeAbort = new AbortController();
    if (uiHooks && uiHooks.render) uiHooks.render();

    const maxSteps = 16;
    try {
      const systemPrompt = await buildDynamicSystemPrompt();
      for (let step = 0; step < maxSteps; step++) {
        if (activeAbort.signal.aborted) break;
        const assistantMsg = { role: 'assistant', content: '', thinking: '', toolCalls: [], streaming: true };
        currentSession.messages.push(assistantMsg);
        if (uiHooks && uiHooks.render) uiHooks.render();

        const res = await callLLMStream(
          provider,
          model,
          systemPrompt,
          currentSession.messages.slice(0, -1),
          (delta) => {
            if (delta.text) assistantMsg.content += delta.text;
            if (delta.thinking) assistantMsg.thinking += delta.thinking;
            if (uiHooks && uiHooks.renderStreaming) uiHooks.renderStreaming();
          },
          activeAbort.signal,
        );

        assistantMsg.content = res.content || assistantMsg.content;
        assistantMsg.thinking = res.thinking || assistantMsg.thinking;
        assistantMsg.toolCalls = res.toolCalls || [];
        assistantMsg.streaming = false;
        if (uiHooks && uiHooks.render) uiHooks.render();

        if (!assistantMsg.toolCalls.length) break;

        // Execute requested tools and append tool results
        for (const tc of assistantMsg.toolCalls) {
          if (activeAbort.signal.aborted) break;
          let parsedArgs = {};
          try { parsedArgs = typeof tc.arguments === 'string' ? JSON.parse(tc.arguments || '{}') : (tc.arguments || {}); } catch (_) {}
          const toolMsg = {
            role: 'tool',
            toolCallId: tc.id,
            toolName: tc.name,
            toolArgs: parsedArgs,
            toolStatus: 'running',
            startedAt: Date.now(),
            durationMs: 0,
            content: '',
          };
          currentSession.messages.push(toolMsg);
          if (uiHooks && uiHooks.render) uiHooks.render();

          const tool = TOOL_MAP.get(tc.name);
          let result;
          if (!tool) {
            result = { error: `Unknown tool: ${tc.name}` };
            toolMsg.toolStatus = 'error';
          } else {
            try {
              const ctx = {
                signal: activeAbort.signal,
                askUser: (questions) => new Promise((resolve) => {
                  toolMsg.questionData = { questions, submitted: false, answers: null };
                  pendingQuestionResolvers.set(toolMsg.toolCallId, (ans) => {
                    pendingQuestionResolvers.delete(toolMsg.toolCallId);
                    toolMsg.questionData.submitted = true;
                    toolMsg.questionData.answers = ans;
                    resolve(ans);
                  });
                  if (activeAbort && activeAbort.signal) {
                    activeAbort.signal.addEventListener('abort', () => {
                      const fn = pendingQuestionResolvers.get(toolMsg.toolCallId);
                      if (fn) fn({ cancelled: true });
                    }, { once: true });
                  }
                  if (uiHooks && uiHooks.render) uiHooks.render();
                }),
              };
              result = await tool.run(parsedArgs, ctx);
              toolMsg.toolStatus = (result && result.error) ? 'error' : 'done';
            } catch (e) {
              result = { error: (e && e.message) || String(e) };
              toolMsg.toolStatus = 'error';
            }
          }
          toolMsg.durationMs = Math.max(1, Date.now() - toolMsg.startedAt);
          toolMsg.content = JSON.stringify(result);
          if (uiHooks && uiHooks.render) uiHooks.render();
        }
      }
    } catch (err) {
      const msg = (activeAbort && activeAbort.signal.aborted)
        ? wt('aborted')
        : `⚠️ ${(err && err.message) || String(err)}`;
      const last = currentSession.messages[currentSession.messages.length - 1];
      if (last && last.role === 'assistant' && last.streaming) {
        last.streaming = false;
        last.content = (last.content ? last.content + '\n\n' : '') + msg;
      } else {
        currentSession.messages.push({ role: 'assistant', content: msg });
      }
    } finally {
      agentBusy = false;
      activeAbort = null;
      await saveCurrentSession();
      if (uiHooks && uiHooks.render) uiHooks.render();
    }
  }

  // ==================== 8. Wabo OS Window UI (oh-my-term ACP-inspired) ====================
  let winEl = null;
  let currentView = 'chat'; // 'chat' | 'providers' | 'skills' | 'sessions'
  let editingProviderId = null;
  let presetFilter = '';
  let presetPanelOpen = false;
  let provTestResult = '';
  const expandedFoldGroups = new Set(); // foldKey -> expanded boolean
  const pendingQuestionResolvers = new Map(); // toolCallId -> resolve(answers)
  const questionDrafts = new Map(); // toolCallId -> { selected: Map<qIdx, Set<string>>, custom: Map<qIdx, string> }
  const SLASH_COMMANDS = [
    { cmd: '/debug', desc: 'Diagnose running Android / iOS app instances' },
    { cmd: '/providers', desc: 'Configure OpenAI / Anthropic AI providers' },
    { cmd: '/skills', desc: 'Inspect & edit ~/.agents/AGENTS.md and skills' },
    { cmd: '/clear', desc: 'Start a fresh conversation' },
    { cmd: '/help', desc: 'Show Wabo slash commands' },
  ];

  function open(opts) {
    ensureAgentsHome().catch(() => {});
    if (winEl && document.body.contains(winEl)) {
      if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow('os-wabo');
      if (opts && opts.view) { currentView = opts.view; renderWindow(); }
      if (opts && opts.prompt) {
        currentView = 'chat';
        renderWindow();
        runAgentTurn(opts.prompt, makeUIHooks());
      }
      return winEl;
    }

    const grid = document.getElementById('devicesGrid');
    if (!grid) return null;

    const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
    winEl = document.createElement('div');
    winEl.className = 'os-window os-tool-window os-wabo-window';
    winEl.id = 'win_os-wabo';
    winEl.innerHTML = `
      <div class="os-win-titlebar" data-drag-handle="1">
        <div class="os-win-title">
          <span class="wabo-logo-mark" aria-hidden="true">${waboLogoSvg()}</span>
          <span data-wabo="title">${escHtml(wt('appTitle'))}</span>
          <span class="wabo-sub-badge" data-wabo="activeModelPill"></span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" data-wabo-win="min" title="Minimize">${icons.min}</button>
          <button class="os-win-btn" data-wabo-win="max" title="Maximize">${icons.max}</button>
          <button class="os-win-btn os-win-btn-close" data-wabo-win="close" title="Close">${icons.close}</button>
        </div>
      </div>
      <div class="wabo-toolbar" data-wabo="toolbar"></div>
      <div class="wabo-body" data-wabo="body"></div>
    `;
    grid.appendChild(winEl);

    const w = Math.min(760, Math.max(460, window.innerWidth - 160));
    const h = Math.min(620, Math.max(420, window.innerHeight - 120));
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: 'os-wabo',
        el: winEl,
        title: wt('appTitle'),
        platform: 'tool',
        width: w,
        height: h,
        minWidth: 400,
        minHeight: 360,
        x: Math.max(80, Math.round((window.innerWidth - w) / 2) + 30),
        y: Math.max(20, Math.round((window.innerHeight - h - 52) / 2)),
      });
    }

    winEl.querySelector('[data-wabo-win="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow('os-wabo');
    winEl.querySelector('[data-wabo-win="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize('os-wabo');
    winEl.querySelector('[data-wabo-win="close"]').onclick = () => {
      if (activeAbort) { try { activeAbort.abort(); } catch (_) {} }
      if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow('os-wabo');
      winEl.remove();
      winEl = null;
    };

    if (opts && opts.view) currentView = opts.view;
    else currentView = 'chat';
    renderWindow();

    if (opts && opts.prompt) {
      setTimeout(() => runAgentTurn(opts.prompt, makeUIHooks()), 50);
    }
    return winEl;
  }

  let streamRaf = 0;
  function makeUIHooks() {
    return {
      render: () => renderWindow(),
      renderStreaming: () => {
        if (streamRaf) return;
        streamRaf = requestAnimationFrame(() => {
          streamRaf = 0;
          if (currentView === 'chat') renderChatMessages();
        });
      },
      openSkillsView: () => { currentView = 'skills'; renderWindow(); },
      openProvidersView: () => { currentView = 'providers'; renderWindow(); },
    };
  }

  function waboLogoSvg() {
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4.5 8.5L8 17l4-8.5L16 17l3.5-8.5"/><path d="M4 19h16"/></svg>';
  }

  function waboIco(kind) {
    const p = (body) => `<svg class="wabo-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
    switch (kind) {
      case 'providers': return p('<path d="M4 7h10M18 7h2M4 17h2M10 17h10"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="17" r="2"/>');
      case 'skills': return p('<path d="M4 6.5A2.5 2.5 0 0 1 6.5 4H20v16H6.5A2.5 2.5 0 0 1 4 17.5z"/><path d="M4 17.5A2.5 2.5 0 0 1 6.5 15H20"/>');
      case 'sessions': return p('<circle cx="12" cy="12" r="8"/><path d="M12 7v5l3 2"/>');
      case 'newchat': return p('<path d="M12 5v14M5 12h14"/>');
      case 'back': return p('<path d="M15 18l-6-6 6-6"/>');
      case 'refresh': return p('<path d="M20 11a8 8 0 0 0-14.9-3M4 5v3h3M4 13a8 8 0 0 0 14.9 3M20 19v-3h-3"/>');
      case 'send': return p('<path d="M12 19V5M6 11l6-6 6 6"/>');
      case 'stop': return p('<rect x="7" y="7" width="10" height="10" rx="2"/>');
      case 'key': return p('<circle cx="8" cy="15" r="3"/><path d="M11 13l8-8M16 6l2 2M14 8l2 2"/>');
      case 'chevron': return p('<path d="M9 6l6 6-6 6"/>');
      case 'tool': return p('<path d="M14.5 6.5a3.5 3.5 0 0 0-4.9 4.9L4 17v3h3l5.6-5.6a3.5 3.5 0 0 0 4.9-4.9l-2.1 2.1-1.4-1.4-1.4-1.4 2.1-2.1z"/>');
      case 'file': return p('<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 16h6"/>');
      case 'edit': return p('<path d="M4 20h4l10-10-4-4L4 16z"/><path d="M13 7l4 4"/>');
      case 'close': return p('<path d="M6 6l12 12M18 6L6 18"/>');
      default: return p('<circle cx="12" cy="12" r="7"/>');
    }
  }

  function renderToolbar() {
    if (!winEl) return;
    const tb = winEl.querySelector('[data-wabo="toolbar"]');
    const titleEl = winEl.querySelector('[data-wabo="title"]');
    const pillEl = winEl.querySelector('[data-wabo="activeModelPill"]');
    if (titleEl) titleEl.textContent = wt('appTitle');
    const prov = getActiveProvider();
    const model = getActiveModel();
    if (pillEl) pillEl.textContent = prov ? `${prov.name} · ${model}` : '';

    tb.innerHTML = `
      <div class="wabo-tb-left">
        <span class="wabo-tb-sub">${escHtml(wt('subtitle'))}</span>
      </div>
      <div class="wabo-tb-actions">
        <button class="wabo-tb-btn ${currentView === 'providers' ? 'active' : ''}" data-wabo-act="providers">${waboIco('providers')}<span>${escHtml(wt('btnProviders'))}</span></button>
        <button class="wabo-tb-btn ${currentView === 'skills' ? 'active' : ''}" data-wabo-act="skills">${waboIco('skills')}<span>${escHtml(wt('btnSkills'))}</span></button>
        <button class="wabo-tb-btn ${currentView === 'sessions' ? 'active' : ''}" data-wabo-act="sessions">${waboIco('sessions')}<span>${escHtml(wt('btnSessions'))}</span></button>
        <button class="wabo-tb-btn wabo-tb-new" data-wabo-act="newchat">${waboIco('newchat')}<span>${escHtml(wt('btnNewChat'))}</span></button>
      </div>
    `;

    tb.querySelector('[data-wabo-act="providers"]').onclick = () => {
      currentView = currentView === 'providers' ? 'chat' : 'providers';
      editingProviderId = providerStore.activeProviderId;
      provTestResult = '';
      renderWindow();
    };
    tb.querySelector('[data-wabo-act="skills"]').onclick = () => {
      currentView = currentView === 'skills' ? 'chat' : 'skills';
      renderWindow();
    };
    tb.querySelector('[data-wabo-act="sessions"]').onclick = () => {
      currentView = currentView === 'sessions' ? 'chat' : 'sessions';
      renderWindow();
    };
    tb.querySelector('[data-wabo-act="newchat"]').onclick = () => {
      currentSession = { id: 'wabo-' + Date.now(), title: 'New Chat', messages: [], updatedAt: Date.now() };
      expandedFoldGroups.clear();
      currentView = 'chat';
      renderWindow();
    };
  }

  function renderQuestionCardHtml(m) {
    const qd = m.questionData || { questions: [], submitted: true, answers: null };
    const tcid = m.toolCallId || 'q';
    if (qd.submitted) {
      let summary = '';
      if (qd.answers && Array.isArray(qd.answers.answers)) {
        summary = qd.answers.answers.map((a) => `${a.question}: ${(a.selected || []).join(', ')}${a.custom ? ` (${a.custom})` : ''}`).join(' · ');
      } else if (qd.answers && qd.answers.cancelled) {
        summary = '(skipped)';
      } else {
        summary = m.content ? String(m.content).slice(0, 120) : 'OK';
      }
      return `
        <div class="wabo-q-wizard is-submitted" data-qid="${escHtml(tcid)}">
          <div class="wabo-q-done-row">
            <span class="wabo-fold-status done">✓</span>
            <span class="wabo-q-done-txt">${escHtml(summary)}</span>
          </div>
        </div>
      `;
    }
    let draft = questionDrafts.get(tcid);
    if (!draft) {
      draft = { selected: new Map(), custom: new Map() };
      questionDrafts.set(tcid, draft);
    }
    const qsHtml = (qd.questions || []).map((q, qIdx) => {
      const selSet = draft.selected.get(qIdx) || new Set();
      const customVal = draft.custom.get(qIdx) || '';
      const optsHtml = (q.options || []).map((opt, oIdx) => {
        const isSel = selSet.has(opt);
        const isRec = /^\(recommended\)/i.test(opt.trim()) || opt.includes('推荐');
        return `
          <button type="button" class="wabo-q-opt ${isSel ? 'selected' : ''} ${isRec ? 'recommended' : ''}" data-q-opt="${escHtml(tcid)}" data-qi="${qIdx}" data-oi="${oIdx}">
            <span class="wabo-q-num">${q.multi_select ? (isSel ? '✓' : '') : (oIdx + 1)}</span>
            <span class="wabo-q-opt-txt">${escHtml(opt)}</span>
          </button>
        `;
      }).join('');
      return `
        <div class="wabo-q-block">
          <div class="wabo-q-title">${escHtml(q.question)}${q.multi_select ? ' <span class="wabo-q-hint">(multi-select)</span>' : ''}</div>
          <div class="wabo-q-opts">${optsHtml}</div>
          <input class="wabo-input wabo-q-custom" type="text" data-q-custom="${escHtml(tcid)}" data-qi="${qIdx}" value="${escHtml(customVal)}" placeholder="Other / 自定义补充…" />
        </div>
      `;
    }).join('');
    return `
      <div class="wabo-q-wizard" data-qid="${escHtml(tcid)}">
        <div class="wabo-q-hdr"><span class="wabo-q-badge">?</span><span>Wabo Question</span></div>
        ${qsHtml}
        <div class="wabo-q-foot">
          <button type="button" class="wabo-btn ghost" data-q-skip="${escHtml(tcid)}">Skip</button>
          <button type="button" class="wabo-btn primary" data-q-submit="${escHtml(tcid)}">Submit</button>
        </div>
      </div>
    `;
  }

  function bindChatMessageEvents(listEl) {
    listEl.querySelectorAll('[data-fold-toggle]').forEach((btn) => {
      btn.onclick = () => {
        const key = btn.dataset.foldToggle;
        if (expandedFoldGroups.has(key)) expandedFoldGroups.delete(key);
        else expandedFoldGroups.add(key);
        renderChatMessages();
      };
    });
    listEl.querySelectorAll('[data-q-opt]').forEach((btn) => {
      btn.onclick = () => {
        const tcid = btn.dataset.qOpt;
        const qi = Number(btn.dataset.qi);
        const oi = Number(btn.dataset.oi);
        const msg = currentSession.messages.find((x) => x.toolCallId === tcid);
        const q = msg && msg.questionData && msg.questionData.questions[qi];
        if (!q) return;
        const opt = q.options[oi];
        let draft = questionDrafts.get(tcid);
        if (!draft) { draft = { selected: new Map(), custom: new Map() }; questionDrafts.set(tcid, draft); }
        let set = draft.selected.get(qi);
        if (!set) { set = new Set(); draft.selected.set(qi, set); }
        if (q.multi_select) {
          if (set.has(opt)) set.delete(opt); else set.add(opt);
        } else {
          set.clear();
          set.add(opt);
        }
        renderChatMessages();
      };
    });
    listEl.querySelectorAll('[data-q-custom]').forEach((inp) => {
      inp.oninput = () => {
        const tcid = inp.dataset.qCustom;
        const qi = Number(inp.dataset.qi);
        let draft = questionDrafts.get(tcid);
        if (!draft) { draft = { selected: new Map(), custom: new Map() }; questionDrafts.set(tcid, draft); }
        draft.custom.set(qi, inp.value);
      };
    });
    listEl.querySelectorAll('[data-q-submit]').forEach((btn) => {
      btn.onclick = () => {
        const tcid = btn.dataset.qSubmit;
        const msg = currentSession.messages.find((x) => x.toolCallId === tcid);
        const resolve = pendingQuestionResolvers.get(tcid);
        if (!msg || !msg.questionData || !resolve) return;
        const draft = questionDrafts.get(tcid) || { selected: new Map(), custom: new Map() };
        const answers = msg.questionData.questions.map((q, qi) => {
          const sel = [...(draft.selected.get(qi) || new Set())];
          const custom = (draft.custom.get(qi) || '').trim();
          if (!sel.length && !custom && q.options.length) sel.push(q.options[0]);
          return { question: q.question, selected: sel, custom };
        });
        questionDrafts.delete(tcid);
        resolve({ answers });
      };
    });
    listEl.querySelectorAll('[data-q-skip]').forEach((btn) => {
      btn.onclick = () => {
        const tcid = btn.dataset.qSkip;
        const resolve = pendingQuestionResolvers.get(tcid);
        questionDrafts.delete(tcid);
        if (resolve) resolve({ cancelled: true });
      };
    });
  }

  function renderChatMessages() {
    if (!winEl) return;
    const listEl = winEl.querySelector('[data-wabo="msgList"]');
    if (!listEl) return;
    if (currentSession.messages.length === 0) {
      listEl.innerHTML = `
        <div class="wabo-welcome">
          <div class="wabo-welcome-mark">${waboLogoSvg()}</div>
          <div class="wabo-welcome-title">${escHtml(wt('welcomeTitle'))}</div>
          <div class="wabo-welcome-desc">${escHtml(wt('welcomeDesc'))}</div>
          <div class="wabo-chips">
            <button class="wabo-chip" data-chip="debug">${escHtml(wt('chipDebug'))}</button>
            <button class="wabo-chip" data-chip="os">${escHtml(wt('chipOS'))}</button>
            <button class="wabo-chip" data-chip="skills">${escHtml(wt('chipSkills'))}</button>
            <button class="wabo-chip" data-chip="fs">${escHtml(wt('chipFS'))}</button>
          </div>
        </div>
      `;
      const chipPrompts = {
        debug: '/debug',
        os: '请调用 os_get_state 检查当前 WasmAny OS 的运行状态、已安装应用与窗口布局，并给出简明摘要。',
        skills: '请列出 ~/.agents/AGENTS.md 与 ~/.agents/skills 下已加载的所有技能，并说明它们的能力。',
        fs: '请用 run_bash 测试在 ~/wabo-selftest 下执行 mkdir -p、touch、flock -x 锁测试与 stat，然后清理临时目录并汇报结果。',
      };
      listEl.querySelectorAll('[data-chip]').forEach((btn) => {
        btn.onclick = () => runAgentTurn(chipPrompts[btn.dataset.chip], makeUIHooks());
      });
      return;
    }

    const htmlParts = [];
    const msgs = currentSession.messages;
    let i = 0;
    while (i < msgs.length) {
      const m = msgs[i];
      if (m.role === 'user') {
        htmlParts.push(`<div class="wabo-msg wabo-msg-user"><div class="wabo-bubble wabo-bubble-user">${escHtml(m.content).replace(/\n/g, '<br/>')}</div></div>`);
        i++;
        continue;
      }
      if (m.role === 'tool' && (m.toolName === 'ask_question' || m.questionData)) {
        htmlParts.push(renderQuestionCardHtml(m));
        i++;
        continue;
      }
      if (m.role === 'tool') {
        const groupStart = i;
        const groupItems = [];
        while (i < msgs.length) {
          const cur = msgs[i];
          if (cur.role === 'tool' && cur.toolName !== 'ask_question' && !cur.questionData) {
            groupItems.push(cur);
            i++;
          } else if (cur.role === 'assistant' && !cur.content && !cur.streaming && cur.toolCalls && cur.toolCalls.length > 0) {
            if (cur.thinking) groupItems.push({ role: 'thought', content: cur.thinking });
            i++;
          } else {
            break;
          }
        }
        const foldKey = `fg-${groupStart}-${groupItems[0].toolCallId || groupStart}`;
        const expanded = expandedFoldGroups.has(foldKey);
        const tools = groupItems.filter((x) => x.role === 'tool');
        const hasRunning = tools.some((x) => x.toolStatus === 'running');
        const hasFailed = tools.some((x) => x.toolStatus === 'error');
        const lastTool = tools[tools.length - 1];
        const totalMs = tools.reduce((acc, x) => acc + (x.durationMs || 0), 0);
        const leadTxt = hasRunning ? wt('runningTool') : (tools.length === 1 ? tools[0].toolName : `${tools.length} tools`);
        const detailTxt = lastTool
          ? `${tools.length > 1 ? lastTool.toolName + ' · ' : ''}${totalMs > 0 ? (totalMs >= 1000 ? (totalMs / 1000).toFixed(1) + 's' : totalMs + 'ms') : ''}`
          : '';
        const statusCls = hasFailed ? 'failed' : (hasRunning ? 'running' : 'done');
        const statusGlyph = hasFailed ? '✕' : (hasRunning ? '⋯' : '✓');

        const innerHtml = expanded ? `
          <div class="wabo-fold-body">
            ${groupItems.map((it) => {
              if (it.role === 'thought') {
                return `<div class="wabo-fold-thought">${escHtml(it.content).slice(0, 500)}</div>`;
              }
              const bCls = it.toolStatus === 'error' ? 'err' : (it.toolStatus === 'done' ? 'ok' : 'run');
              const bTxt = it.toolStatus === 'error' ? wt('toolErr') : (it.toolStatus === 'done' ? wt('toolDone') : wt('runningTool'));
              const argStr = JSON.stringify(it.toolArgs || {});
              const outPreview = String(it.content || '').slice(0, 1200);
              return `
                <details class="wabo-tool-card">
                  <summary class="wabo-tool-sum">
                    <span class="wabo-tool-ico">${waboIco('tool')}</span>
                    <span class="wabo-tool-name">${escHtml(it.toolName || 'tool')}</span>
                    <span class="wabo-tool-args">${escHtml(argStr.slice(0, 72))}</span>
                    <span class="wabo-tool-badge ${bCls}">${escHtml(bTxt)}</span>
                  </summary>
                  <div class="wabo-tool-body">
                    <div class="wabo-tool-sec">Args</div>
                    <pre class="wabo-pre"><code>${escHtml(JSON.stringify(it.toolArgs || {}, null, 2))}</code></pre>
                    <div class="wabo-tool-sec">Result</div>
                    <pre class="wabo-pre"><code>${escHtml(outPreview)}</code></pre>
                  </div>
                </details>
              `;
            }).join('')}
            <div class="wabo-fold-foot">
              <button type="button" class="wabo-fold-collapse-btn" data-fold-toggle="${escHtml(foldKey)}">Collapse</button>
            </div>
          </div>
        ` : '';

        htmlParts.push(`
          <div class="wabo-fold-group ${expanded ? 'expanded' : ''}" data-fold-key="${escHtml(foldKey)}">
            <button type="button" class="wabo-fold-toggle" data-fold-toggle="${escHtml(foldKey)}" aria-expanded="${expanded ? 'true' : 'false'}">
              <span class="wabo-fold-caret">${expanded ? '▾' : '▸'}</span>
              <span class="wabo-fold-lead">${escHtml(leadTxt)}</span>
              <span class="wabo-fold-detail">${escHtml(detailTxt)}</span>
              <span class="wabo-fold-status ${statusCls}">${statusGlyph}</span>
            </button>
            ${innerHtml}
          </div>
        `);
        continue;
      }
      const thinkHtml = m.thinking
        ? `<details class="wabo-think"><summary>${escHtml(wt('thinking'))}</summary><div class="wabo-think-body">${escHtml(m.thinking).replace(/\n/g, '<br/>')}</div></details>`
        : '';
      const bodyHtml = m.content
        ? renderMarkdown(m.content)
        : (m.streaming ? `<span class="wabo-typing">${escHtml(wt('thinking'))}</span>` : '');
      if (thinkHtml || bodyHtml) {
        htmlParts.push(`<div class="wabo-msg wabo-msg-ai"><div class="wabo-bubble wabo-bubble-ai">${thinkHtml}${bodyHtml}</div></div>`);
      }
      i++;
    }
    listEl.innerHTML = htmlParts.join('');
    bindChatMessageEvents(listEl);
    listEl.scrollTop = listEl.scrollHeight;
  }

  function renderChatView(body) {
    const prov = getActiveProvider();
    const model = getActiveModel();
    const needsKey = prov && !prov.apiKey && !String(prov.baseUrl || '').includes('127.0.0.1') && !String(prov.baseUrl || '').includes('localhost');
    const provOpts = providerStore.providers.map((p) =>
      `<option value="${escHtml(p.id)}" ${p.id === providerStore.activeProviderId ? 'selected' : ''}>${escHtml(p.name)}</option>`
    ).join('');
    const modelOpts = ((prov && prov.models) || []).map((m) =>
      `<option value="${escHtml(m)}" ${m === model ? 'selected' : ''}>${escHtml(m)}</option>`
    ).join('');

    body.innerHTML = `
      ${needsKey ? `
        <div class="wabo-key-banner">
          <div class="wabo-key-banner-txt"><span class="wabo-key-banner-ico">${waboIco('key')}</span><span>${escHtml(wt('needKeyBanner'))}</span></div>
          <div class="wabo-key-banner-row">
            <input class="wabo-input" type="password" data-wabo="quickKey" placeholder="${escHtml(wt('keyPh'))}" />
            <button class="wabo-btn primary" data-wabo="saveQuickKey">${escHtml(wt('btnSaveKey'))}</button>
            <button class="wabo-btn ghost" data-wabo="openMoreProv">${escHtml(wt('btnMoreProviders'))}</button>
          </div>
        </div>
      ` : ''}
      <div class="wabo-msg-list" data-wabo="msgList"></div>
      <div class="wabo-composer">
        <div class="wabo-slash-pop" data-wabo="slashPop" style="display:none;"></div>
        <div class="wabo-composer-box">
          <textarea class="wabo-composer-input" data-wabo="promptInput" rows="1" placeholder="${escHtml(wt('inputPh'))}"></textarea>
          <div class="wabo-composer-footer">
            <div class="wabo-composer-meta">
              <button type="button" class="wabo-composer-icon-btn" data-wabo="slashBtn" title="Slash Commands">/</button>
              <select class="wabo-sel wabo-sel-compact" data-wabo-act="selProv" title="Provider">${provOpts}</select>
              <select class="wabo-sel wabo-sel-compact" data-wabo-act="selModel" title="Model">${modelOpts}</select>
            </div>
            <div class="wabo-composer-acts">
              <span class="wabo-key-hint">Enter ↵</span>
              ${agentBusy
                ? `<button type="button" class="wabo-send-btn stop" data-wabo="stopBtn" title="${escHtml(wt('btnStop'))}">${waboIco('stop')}</button>`
                : `<button type="button" class="wabo-send-btn" data-wabo="sendBtn" title="${escHtml(wt('btnSend'))}">${waboIco('send')}</button>`
              }
            </div>
          </div>
        </div>
      </div>
    `;

    body.querySelector('[data-wabo-act="selProv"]').onchange = (e) => {
      providerStore.activeProviderId = e.target.value;
      const np = getActiveProvider();
      providerStore.activeModel = (np && np.models && np.models[0]) || '';
      saveProviderStore();
      renderWindow();
    };
    body.querySelector('[data-wabo-act="selModel"]').onchange = (e) => {
      providerStore.activeModel = e.target.value;
      saveProviderStore();
      renderToolbar();
    };

    if (needsKey) {
      const saveBtn = body.querySelector('[data-wabo="saveQuickKey"]');
      const keyInp = body.querySelector('[data-wabo="quickKey"]');
      const doSave = () => {
        const k = keyInp.value.trim();
        if (!k) return;
        prov.apiKey = k;
        saveProviderStore();
        renderWindow();
      };
      saveBtn.onclick = doSave;
      keyInp.onkeydown = (e) => { if (e.key === 'Enter') doSave(); };
      body.querySelector('[data-wabo="openMoreProv"]').onclick = () => {
        currentView = 'providers';
        editingProviderId = prov.id;
        renderWindow();
      };
    }

    const ta = body.querySelector('[data-wabo="promptInput"]');
    const slashPop = body.querySelector('[data-wabo="slashPop"]');
    const slashBtn = body.querySelector('[data-wabo="slashBtn"]');
    const autoResize = () => {
      ta.style.height = 'auto';
      ta.style.height = Math.min(140, Math.max(38, ta.scrollHeight)) + 'px';
    };
    const updateSlashPop = () => {
      const v = ta.value;
      if (!v.startsWith('/') || v.includes(' ')) {
        slashPop.style.display = 'none';
        return;
      }
      const q = v.toLowerCase();
      const hits = SLASH_COMMANDS.filter((c) => c.cmd.startsWith(q));
      if (!hits.length) { slashPop.style.display = 'none'; return; }
      slashPop.innerHTML = hits.map((c) => `
        <button type="button" class="wabo-slash-item" data-pick-slash="${escHtml(c.cmd)}">
          <span class="wabo-slash-cmd">${escHtml(c.cmd)}</span>
          <span class="wabo-slash-desc">${escHtml(c.desc)}</span>
        </button>
      `).join('');
      slashPop.style.display = 'flex';
      slashPop.querySelectorAll('[data-pick-slash]').forEach((b) => {
        b.onclick = () => {
          ta.value = b.dataset.pickSlash;
          slashPop.style.display = 'none';
          doSend();
        };
      });
    };
    slashBtn.onclick = () => {
      if (slashPop.style.display === 'flex') { slashPop.style.display = 'none'; return; }
      ta.value = '/';
      ta.focus();
      updateSlashPop();
    };
    ta.addEventListener('input', () => { autoResize(); updateSlashPop(); });

    let imeComposing = false;
    ta.addEventListener('compositionstart', () => { imeComposing = true; });
    ta.addEventListener('compositionend', () => { imeComposing = false; });
    const doSend = () => {
      if (agentBusy) return;
      const val = ta.value.trim();
      if (!val) return;
      ta.value = '';
      slashPop.style.display = 'none';
      autoResize();
      runAgentTurn(val, makeUIHooks());
    };
    ta.onkeydown = (e) => {
      if (e.isComposing || e.keyCode === 229 || imeComposing) return;
      if (e.key === 'Escape') { slashPop.style.display = 'none'; return; }
      if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        doSend();
      }
    };
    const sendBtn = body.querySelector('[data-wabo="sendBtn"]');
    if (sendBtn) sendBtn.onclick = doSend;
    const stopBtn = body.querySelector('[data-wabo="stopBtn"]');
    if (stopBtn) stopBtn.onclick = () => { if (activeAbort) activeAbort.abort(); };

    renderChatMessages();
  }

  function renderProvidersView(body) {
    const editing = providerStore.providers.find((p) => p.id === editingProviderId) || providerStore.providers[0];
    if (editing) editingProviderId = editing.id;
    const q = presetFilter.trim().toLowerCase();
    const filteredPresets = PROVIDER_PRESETS.filter((p) => {
      if (!q) return true;
      return `${p.label} ${p.alias || ''} ${p.baseUrl}`.toLowerCase().includes(q);
    });
    const groups = {};
    for (const pr of filteredPresets) {
      const k = pr.protocol || 'openai';
      (groups[k] = groups[k] || []).push(pr);
    }

    body.innerHTML = `
      <div class="wabo-pane-hdr">
        <button class="wabo-btn ghost wabo-back-btn" data-wabo-p="back">${waboIco('back')}<span>${escHtml(wt('provBack'))}</span></button>
        <span class="wabo-pane-title">${escHtml(wt('btnProviders'))}</span>
        <span class="wabo-pane-spacer"></span>
        <button class="wabo-btn primary" data-wabo-p="addCustom">${waboIco('newchat')}<span>${escHtml(wt('provAddCustom'))}</span></button>
      </div>
      <div class="wabo-prov-layout">
        <div class="wabo-prov-sidebar">
          <div class="wabo-sec-lbl">${escHtml(wt('provSavedList'))}</div>
          <div class="wabo-prov-list">
            ${providerStore.providers.map((p) => `
              <button type="button" class="wabo-prov-item ${p.id === editingProviderId ? 'active' : ''}" data-edit-pid="${escHtml(p.id)}">
                <span class="wabo-prov-avatar">${escHtml(String(p.name || '?').trim().slice(0, 1).toUpperCase())}</span>
                <span class="wabo-prov-info">
                  <span class="wabo-prov-name">${escHtml(p.name)}</span>
                  <span class="wabo-prov-meta"><span class="wabo-prov-dot ${p.apiKey ? 'ok' : ''}"></span>${p.apiKey ? escHtml(wt('provKeySet')) : escHtml(wt('provKeyMissing'))} · ${escHtml(p.protocol || 'openai')}</span>
                </span>
                ${p.id === providerStore.activeProviderId ? `<span class="wabo-active-tag">${escHtml(wt('provActive'))}</span>` : ''}
              </button>
            `).join('')}
          </div>
          <div class="wabo-disclosure ${presetPanelOpen ? 'open' : ''}">
            <button type="button" class="wabo-disclosure-toggle" data-wabo-p="togglePresets" aria-expanded="${presetPanelOpen ? 'true' : 'false'}">
              <span class="wabo-disclosure-title">${escHtml(wt('provPresetList'))}</span>
              <span class="wabo-count">${PROVIDER_PRESETS.length}</span>
              <span class="wabo-disclosure-caret">${waboIco('chevron')}</span>
            </button>
            ${presetPanelOpen ? `
              <div class="wabo-disclosure-body">
                <div class="wabo-preset-hint">${escHtml(wt('provPresetHint'))}</div>
                <input class="wabo-input wabo-preset-search" data-wabo-p="search" value="${escHtml(presetFilter)}" placeholder="${escHtml(wt('provSearchPh'))}" />
                ${filteredPresets.length ? Object.keys(groups).map((proto) => `
                  <div class="wabo-preset-group">
                    <div class="wabo-preset-group-title">${escHtml(proto === 'anthropic' ? 'Anthropic' : 'OpenAI')} · ${groups[proto].length}</div>
                    <div class="wabo-preset-list">
                      ${groups[proto].map((pr) => `
                        <button type="button" class="wabo-preset-btn" data-add-preset="${escHtml(pr.id)}">
                          <span class="wabo-preset-name">${escHtml(pr.label)}</span>
                          <span class="wabo-preset-proto">${escHtml(pr.protocol)}</span>
                        </button>
                      `).join('')}
                    </div>
                  </div>
                `).join('') : `<div class="wabo-empty">—</div>`}
              </div>
            ` : ''}
          </div>
        </div>
        <div class="wabo-prov-editor">
          ${editing ? `
            <div class="wabo-editor-head">
              <div class="wabo-editor-title">${escHtml(editing.name || 'Provider')}</div>
              <div class="wabo-editor-sub">${editing.id === providerStore.activeProviderId ? escHtml(wt('provActive')) + ' · ' : ''}${escHtml(editing.protocol || 'openai')} · ${(editing.models || []).length} models</div>
            </div>
            <div class="wabo-form-grid">
              <label class="wabo-field"><span>${escHtml(wt('provName'))}</span><input class="wabo-input" id="waboProvName" value="${escHtml(editing.name)}" /></label>
              <label class="wabo-field"><span>${escHtml(wt('provProto'))}</span>
                <select class="wabo-select" id="waboProvProto">
                  <option value="openai" ${editing.protocol === 'openai' ? 'selected' : ''}>OpenAI Compatible (/chat/completions)</option>
                  <option value="anthropic" ${editing.protocol === 'anthropic' ? 'selected' : ''}>Anthropic Compatible (/v1/messages)</option>
                </select>
              </label>
              <label class="wabo-field full"><span>${escHtml(wt('provBaseUrl'))}</span><input class="wabo-input" id="waboProvUrl" value="${escHtml(editing.baseUrl)}" /></label>
              <label class="wabo-field full"><span>${escHtml(wt('provApiKey'))}</span><input class="wabo-input" id="waboProvKey" type="password" value="${escHtml(editing.apiKey || '')}" placeholder="sk-..." /></label>
              <label class="wabo-field full"><span>${escHtml(wt('provModels'))}</span><input class="wabo-input" id="waboProvModels" value="${escHtml((editing.models || []).join(', '))}" /></label>
              <label class="wabo-field full"><span>${escHtml(wt('provProxy'))}</span>
                <select class="wabo-select" id="waboProvProxy">
                  <option value="auto" ${(editing.proxyMode || 'auto') === 'auto' ? 'selected' : ''}>${escHtml(wt('provProxyAuto'))}</option>
                  <option value="direct" ${editing.proxyMode === 'direct' ? 'selected' : ''}>${escHtml(wt('provProxyDirect'))}</option>
                  <option value="proxy" ${editing.proxyMode === 'proxy' ? 'selected' : ''}>${escHtml(wt('provProxyBackend'))}</option>
                </select>
              </label>
            </div>
            <div class="wabo-actions">
              <button class="wabo-btn primary" data-wabo-p="save">${escHtml(wt('provSave'))}</button>
              <button class="wabo-btn" data-wabo-p="use">${escHtml(wt('provUse'))}</button>
              <button class="wabo-btn" data-wabo-p="test">${escHtml(wt('provTest'))}</button>
              ${providerStore.providers.length > 1 ? `<button class="wabo-btn danger push" data-wabo-p="del">${escHtml(wt('provDelete'))}</button>` : ''}
            </div>
            ${provTestResult ? `<div class="wabo-test-res ${provTestResult.startsWith('✗') || provTestResult.startsWith('Error') ? 'err' : ''}">${escHtml(provTestResult)}</div>` : ''}
          ` : `<div class="wabo-empty">—</div>`}
        </div>
      </div>
    `;

    body.querySelector('[data-wabo-p="back"]').onclick = () => { currentView = 'chat'; renderWindow(); };
    body.querySelector('[data-wabo-p="addCustom"]').onclick = () => {
      const id = 'custom-' + Date.now();
      providerStore.providers.push({
        id, name: 'Custom Provider', protocol: 'openai', baseUrl: 'https://api.openai.com/v1', apiKey: '', models: ['gpt-4.1-mini'], proxyMode: 'auto',
      });
      editingProviderId = id;
      presetPanelOpen = false;
      saveProviderStore();
      renderWindow();
    };
    body.querySelectorAll('[data-edit-pid]').forEach((el) => {
      el.onclick = () => { editingProviderId = el.dataset.editPid; provTestResult = ''; renderProvidersView(body); };
    });
    const toggleEl = body.querySelector('[data-wabo-p="togglePresets"]');
    if (toggleEl) {
      toggleEl.onclick = () => {
        presetPanelOpen = !presetPanelOpen;
        renderProvidersView(body);
      };
    }
    const searchEl = body.querySelector('[data-wabo-p="search"]');
    if (searchEl) {
      searchEl.oninput = (e) => {
        presetFilter = e.target.value;
        renderProvidersView(body);
        const again = body.querySelector('[data-wabo-p="search"]');
        if (again) { again.focus(); again.setSelectionRange(again.value.length, again.value.length); }
      };
    }
    body.querySelectorAll('[data-add-preset]').forEach((btn) => {
      btn.onclick = () => {
        const pr = PROVIDER_PRESETS.find((x) => x.id === btn.dataset.addPreset);
        if (!pr) return;
        const id = pr.id + '-' + Date.now().toString(36);
        providerStore.providers.push({
          id, name: pr.label, protocol: pr.protocol, baseUrl: pr.baseUrl, apiKey: '', models: [...pr.models], proxyMode: 'auto',
        });
        editingProviderId = id;
        presetPanelOpen = false;
        saveProviderStore();
        renderWindow();
      };
    });

    const readFormInto = (target) => {
      const gv = (sel, fallback) => {
        const el = body.querySelector(sel);
        return el ? el.value : fallback;
      };
      target.name = (gv('#waboProvName', '') || '').trim() || target.name;
      target.protocol = gv('#waboProvProto', target.protocol || 'openai');
      target.baseUrl = (gv('#waboProvUrl', '') || '').trim();
      target.apiKey = (gv('#waboProvKey', '') || '').trim();
      target.models = (gv('#waboProvModels', '') || '').split(',').map((s) => s.trim()).filter(Boolean);
      if (!target.models.length) target.models = ['deepseek-chat'];
      target.proxyMode = gv('#waboProvProxy', target.proxyMode || 'auto');
    };

    const saveBtn = body.querySelector('[data-wabo-p="save"]');
    if (saveBtn && editing) {
      saveBtn.onclick = () => {
        readFormInto(editing);
        saveProviderStore();
        provTestResult = '✓ Saved.';
        renderProvidersView(body);
      };
    }
    const useBtn = body.querySelector('[data-wabo-p="use"]');
    if (useBtn && editing) {
      useBtn.onclick = () => {
        readFormInto(editing);
        providerStore.activeProviderId = editing.id;
        providerStore.activeModel = editing.models[0] || '';
        saveProviderStore();
        currentView = 'chat';
        renderWindow();
      };
    }
    const delBtn = body.querySelector('[data-wabo-p="del"]');
    if (delBtn && editing) {
      delBtn.onclick = () => {
        providerStore.providers = providerStore.providers.filter((x) => x.id !== editing.id);
        if (providerStore.activeProviderId === editing.id && providerStore.providers[0]) {
          providerStore.activeProviderId = providerStore.providers[0].id;
          providerStore.activeModel = providerStore.providers[0].models[0] || '';
        }
        editingProviderId = providerStore.providers[0] ? providerStore.providers[0].id : null;
        saveProviderStore();
        renderWindow();
      };
    }
    const testBtn = body.querySelector('[data-wabo-p="test"]');
    if (testBtn && editing) {
      testBtn.onclick = async () => {
        readFormInto(editing);
        saveProviderStore();
        provTestResult = 'Testing…';
        renderProvidersView(body);
        try {
          const url = buildEndpointUrl(editing);
          const hdrs = editing.protocol === 'anthropic'
            ? { 'x-api-key': editing.apiKey || '', 'anthropic-version': '2023-06-01', 'anthropic-dangerous-direct-browser-access': 'true' }
            : (editing.apiKey ? { Authorization: `Bearer ${editing.apiKey}` } : {});
          const payload = editing.protocol === 'anthropic'
            ? { model: editing.models[0], max_tokens: 8, messages: [{ role: 'user', content: 'ping' }] }
            : { model: editing.models[0], max_tokens: 8, messages: [{ role: 'user', content: 'ping' }] };
          const r = await fetchLLMWithRoute(editing, url, hdrs, payload);
          const txt = await r.text().catch(() => '');
          provTestResult = r.ok ? `✓ Connected (HTTP ${r.status})` : `✗ HTTP ${r.status}: ${txt.slice(0, 160)}`;
        } catch (e) {
          provTestResult = `✗ ${(e && e.message) || e}`;
        }
        renderProvidersView(body);
      };
    }
  }

  async function renderSkillsView(body) {
    const agentsMd = await readAgentsMd();
    const skills = await listSkills();
    if (!winEl || currentView !== 'skills') return;
    body.innerHTML = `
      <div class="wabo-pane-hdr">
        <button class="wabo-btn ghost wabo-back-btn" data-wabo-s="back">${waboIco('back')}<span>${escHtml(wt('provBack'))}</span></button>
        <span class="wabo-pane-title">${escHtml(wt('skillsTitle'))}</span>
        <span class="wabo-pane-spacer"></span>
        <button class="wabo-btn ghost" data-wabo-s="refresh">${waboIco('refresh')}<span>${escHtml(wt('skillsRefresh'))}</span></button>
      </div>
      <div class="wabo-skills-wrap">
        <div class="wabo-skill-card">
          <div class="wabo-skill-hdr">
            <strong class="wabo-skill-name">${waboIco('file')}<span>${escHtml(wt('skillsAgentsMd'))}</span></strong>
            <button class="wabo-btn" data-edit-file="${escHtml(AGENTS_MD_PATH)}">${escHtml(wt('skillsEditBtn'))}</button>
          </div>
          <pre class="wabo-pre"><code>${escHtml(agentsMd.slice(0, 1400))}</code></pre>
        </div>
        <div class="wabo-sec-lbl">${escHtml(wt('skillsListTitle'))} · ${skills.length}</div>
        ${skills.length ? skills.map((sk) => `
          <div class="wabo-skill-card">
            <div class="wabo-skill-hdr">
              <div class="wabo-skill-info">
                <strong class="wabo-skill-name">${escHtml(sk.name)}</strong>
                <span class="wabo-skill-path">${escHtml(sk.path)}</span>
              </div>
              <button class="wabo-btn" data-edit-file="${escHtml(sk.path)}">${escHtml(wt('skillsEditBtn'))}</button>
            </div>
            <div class="wabo-skill-desc">${escHtml(sk.description)}</div>
          </div>
        `).join('') : `<div class="wabo-empty">—</div>`}
      </div>
    `;
    body.querySelector('[data-wabo-s="back"]').onclick = () => { currentView = 'chat'; renderWindow(); };
    body.querySelector('[data-wabo-s="refresh"]').onclick = () => renderSkillsView(body);
    body.querySelectorAll('[data-edit-file]').forEach((btn) => {
      btn.onclick = async () => {
        const p = btn.dataset.editFile;
        const fsApi = window.__wasmanyFS;
        if (!fsApi || !fsApi.openFileViewer) return;
        const bytes = await fsApi.osReadFile(p);
        if (bytes) {
          fsApi.openFileViewer({ name: p.split('/').pop(), path: p, bytes, scope: { type: 'shared', path: p } });
        }
      };
    });
  }

  async function renderSessionsView(body) {
    const sessions = await listSavedSessions();
    if (!winEl || currentView !== 'sessions') return;
    body.innerHTML = `
      <div class="wabo-pane-hdr">
        <button class="wabo-btn ghost wabo-back-btn" data-wabo-h="back">${waboIco('back')}<span>${escHtml(wt('provBack'))}</span></button>
        <span class="wabo-pane-title">${escHtml(wt('btnSessions'))} · ${sessions.length}</span>
      </div>
      <div class="wabo-skills-wrap">
        ${sessions.length === 0 ? `<div class="wabo-empty">${escHtml(wt('sessionsEmpty'))}</div>` : sessions.map((s) => `
          <div class="wabo-skill-card wabo-sess-row" data-open-sid="${escHtml(s.id)}">
            <div class="wabo-sess-info">
              <strong class="wabo-skill-name">${escHtml(s.title || s.id)}</strong>
              <div class="wabo-sess-meta">${(s.messages || []).length} msgs · ${new Date(s.updatedAt || Date.now()).toLocaleString()}</div>
            </div>
            <button class="wabo-btn danger" data-del-sid="${escHtml(s.id)}" title="${escHtml(wt('provDelete'))}">${waboIco('close')}</button>
          </div>
        `).join('')}
      </div>
    `;
    body.querySelector('[data-wabo-h="back"]').onclick = () => { currentView = 'chat'; renderWindow(); };
    body.querySelectorAll('[data-open-sid]').forEach((row) => {
      row.onclick = (e) => {
        if (e.target.closest('[data-del-sid]')) return;
        const found = sessions.find((x) => x.id === row.dataset.openSid);
        if (found) { currentSession = found; currentView = 'chat'; renderWindow(); }
      };
    });
    body.querySelectorAll('[data-del-sid]').forEach((btn) => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        if (window.__wasmanyFS) await window.__wasmanyFS.osDelete(`${SESSIONS_DIR}/${btn.dataset.delSid}.json`);
        renderSessionsView(body);
      };
    });
  }

  function renderWindow() {
    if (!winEl) return;
    renderToolbar();
    const body = winEl.querySelector('[data-wabo="body"]');
    if (!body) return;
    if (currentView === 'providers') renderProvidersView(body);
    else if (currentView === 'skills') renderSkillsView(body);
    else if (currentView === 'sessions') renderSessionsView(body);
    else renderChatView(body);
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => { if (winEl) renderWindow(); });
  }

  // Seed ~/.agents on OS boot
  setTimeout(() => { ensureAgentsHome().catch(() => {}); }, 200);

  window.__wasmanyAgent = {
    name: 'Wabo',
    open,
    debugInstance: (instanceId) => open({
      prompt: `/debug ${instanceId || ''}`.trim(),
    }),
    runPrompt: (text) => {
      if (!winEl) open({});
      return runAgentTurn(text, makeUIHooks());
    },
    getProviders: () => JSON.parse(JSON.stringify(providerStore)),
    setProviders: (next) => {
      if (next && Array.isArray(next.providers) && next.providers.length) {
        providerStore = next;
        saveProviderStore();
        if (winEl) renderWindow();
      }
    },
    getPresets: () => PROVIDER_PRESETS,
    ensureAgentsHome,
    listSkills,
    readAgentsMd,
    listTools: () => WABO_TOOLS.map((t) => ({ name: t.name, description: t.description })),
    executeTool: async (name, args) => {
      const t = TOOL_MAP.get(name);
      if (!t) throw new Error('Unknown tool: ' + name);
      return await t.run(args || {});
    },
  };
})();
