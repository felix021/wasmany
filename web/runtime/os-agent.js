// WasmAny Browser OS — Wabo Agent Harness (Zero-npm Cordis/Harness-Inspired Agent Workbench)
// Supports OpenAI-compatible & Anthropic-compatible multi-provider presets (default: DeepSeek),
// parallel sessions rail, Standard/PTC/Minimal/Creator modes, live Goals HUD, @Context mentions,
// permission gates (Auto / Ask on Write / Read-Only), <think> reasoning timer, file diffs,
// and an interactive Execution Trace & Plugin/Tool Inspector Drawer.
(function () {
  'use strict';

  const STORAGE_PROVIDERS_KEY = 'wasmany_wabo_providers_v1';
  const STORAGE_ACTIVE_SESSION_KEY = 'wasmany_wabo_session_v1';
  const STORAGE_HARNESS_PREFS_KEY = 'wasmany_wabo_harness_prefs_v1';
  const AGENTS_DIR = '/Home/.agents';
  const AGENTS_MD_PATH = '/Home/.agents/AGENTS.md';
  const SKILLS_DIR = '/Home/.agents/skills';
  const PLUGINS_DIR = '/Home/.agents/plugins';
  const SESSIONS_DIR = '/Home/.agents/sessions';

  // ==================== 1. i18n (zh / en / fr / es / ru) ====================
  const WABO_I18N = {
    zh: {
      appTitle: 'Wabo 智能体工作台',
      subtitle: 'WasmAny OS Agent Harness · 目标编排 · 工具轨迹 · 应用排障',
      btnProviders: '模型',
      btnSkills: '技能库',
      btnPlugins: '工具/插件',
      btnTrace: '轨迹检查器',
      btnNewChat: '新建会话',
      btnSessions: '会话栏',
      btnSend: '发送',
      btnStop: '中断执行',
      inputPh: '输入目标或指令（输入 / 唤出命令，输入 @ 附加运行态上下文）…',
      needKeyBanner: '默认连接 DeepSeek，填入 API Key 即可启动智能体执行循环：',
      keyPh: '粘贴 API Key (sk-...)',
      btnSaveKey: '保存并启用',
      btnMoreProviders: '更多模型设置',
      welcomeTitle: 'Wabo Agent Harness',
      welcomeDesc: '面向 WasmAny OS 的插件化智能体运行时控制台。支持目标拆解（PTC）、多会话并行、实时工具轨迹观测与干预，以及 Android / iOS / HarmonyOS / Linux 运行态联合排障。',
      chipDebug: '诊断当前运行的 App',
      chipOS: '巡检 OS 状态与网络路由',
      chipPTC: 'PTC 目标拆解：VFS 与锁自检',
      chipCreator: 'Creator：创建自定义排障插件',
      modeStandard: '标准',
      modeStandardDesc: '直接调用工具循环完成任务',
      modePTC: 'PTC 规划',
      modePTCDesc: '先拆解 Goals 清单，再逐步执行并校验',
      modeMinimal: '极简',
      modeMinimalDesc: '轻量快速问答与只读巡检',
      modeCreator: '创造者',
      modeCreatorDesc: '构建与热加载 Wabo 技能和工具插件',
      permAuto: '自动执行',
      permAsk: '写操作确认',
      permRead: '只读安全',
      goalsTitle: '目标拆解 (Goals)',
      goalsAddPh: '添加子目标…',
      goalsEmpty: '当前会话尚无拆解目标（切换至 PTC 模式或调用 manage_goals 自动生成）',
      ctxAdd: '+ @上下文',
      traceTitle: '执行轨迹与插件检查器',
      traceEmpty: '点击左侧任意工具调用行，在此查看完整入参、返回值、Schema 与耗时明细。',
      tabTrace: '调用轨迹',
      tabTools: '工具与插件',
      tabSummary: '概览',
      tabPayload: '入参 Payload',
      tabResult: '返回 Result',
      tabSchema: 'Schema',
      tabTiming: '耗时',
      provTitle: 'AI Provider 设置（OpenAI / Anthropic 双协议）',
      provSearchPh: '搜索预设（DeepSeek / OpenAI / Claude / Gemini / 智谱 / Kimi / 百炼…）',
      provAddCustom: '自定义 Provider',
      provSavedList: '已配置 Provider',
      provPresetList: '快速添加预设',
      provKeySet: '已配 Key',
      provKeyMissing: '未填 Key',
      provPresetHint: '按需一键添加常用模型服务',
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
      provActive: '当前',
      provBack: '返回工作台',
      skillsTitle: '~/.agents 规则、技能与插件中心',
      skillsAgentsMd: '系统指令 (AGENTS.md)',
      skillsListTitle: '已安装技能 (skills/*/SKILL.md)',
      pluginsListTitle: '自定义工具插件 (plugins/*.json)',
      pluginCreateBtn: '+ 新建插件',
      skillsEditBtn: '编辑',
      skillsRefresh: '刷新',
      thinking: '深度思考中…',
      thoughtDone: '已思考',
      runningTool: '执行工具',
      toolDone: '完成',
      toolErr: '失败',
      toolWait: '等待授权',
      approveOnce: '允许本次',
      approveSession: '本会话自动允许',
      denyTool: '拒绝',
      aborted: '已手动中断当前执行循环。',
      noKeyErr: '请先在上方横幅或「模型」面板中配置当前 Provider 的 API Key。',
      corsHint: '提示：浏览器直连遇到 CORS 限制。请连接 wasmany-server（自动启用 /api/ai/proxy），或选择支持直连的 Provider。',
      sessionsEmpty: '暂无历史会话',
      sessionsSearchPh: '筛选会话…',
      statTurns: '轮次',
      statCalls: '调用',
      statTime: '耗时',
      clearDone: '已开启新会话。',
    },
    en: {
      appTitle: 'Wabo Agent Harness',
      subtitle: 'WasmAny OS Agent Console · Goals · Trajectory · Live App Debugging',
      btnProviders: 'Models',
      btnSkills: 'Skills',
      btnPlugins: 'Tools',
      btnTrace: 'Inspector',
      btnNewChat: 'New Session',
      btnSessions: 'Sessions',
      btnSend: 'Run',
      btnStop: 'Stop',
      inputPh: 'Give Wabo a goal (/ for commands, @ to attach live OS context)…',
      needKeyBanner: 'Default provider is DeepSeek — paste an API key to activate the agent loop:',
      keyPh: 'Paste API Key (sk-...)',
      btnSaveKey: 'Save & Enable',
      btnMoreProviders: 'Configure Providers',
      welcomeTitle: 'Wabo Agent Harness',
      welcomeDesc: 'Plugin-driven agent console for WasmAny OS. Break down multi-step goals (PTC), observe & intervene in live tool trajectories, and debug Android, iOS, HarmonyOS, and Linux apps.',
      chipDebug: 'Diagnose running apps',
      chipOS: 'Inspect OS & Tailscale network',
      chipPTC: 'PTC Goal Run: VFS & flock check',
      chipCreator: 'Creator: Build a custom plugin',
      modeStandard: 'Standard',
      modeStandardDesc: 'Direct tool-loop execution',
      modePTC: 'PTC',
      modePTCDesc: 'Plan Goals -> Tool execution -> Check',
      modeMinimal: 'Minimal',
      modeMinimalDesc: 'Fast lightweight Q&A and read-only checks',
      modeCreator: 'Creator',
      modeCreatorDesc: 'Author & hot-load Wabo skills and plugins',
      permAuto: 'Auto-Run',
      permAsk: 'Ask on Write',
      permRead: 'Read-Only',
      goalsTitle: 'Goals',
      goalsAddPh: 'Add goal step…',
      goalsEmpty: 'No goals yet (use PTC mode or manage_goals tool)',
      ctxAdd: '+ @Context',
      traceTitle: 'Trajectory & Plugin Inspector',
      traceEmpty: 'Select any tool call in the trajectory to inspect its payload, result, schema, and timing.',
      tabTrace: 'Trajectory',
      tabTools: 'Tools & Plugins',
      tabSummary: 'Summary',
      tabPayload: 'Payload',
      tabResult: 'Result',
      tabSchema: 'Schema',
      tabTiming: 'Timing',
      provTitle: 'AI Provider Settings (OpenAI & Anthropic)',
      provSearchPh: 'Search presets (DeepSeek / OpenAI / Claude / Gemini / GLM / Kimi / Qwen…)',
      provAddCustom: 'Custom Provider',
      provSavedList: 'Configured Providers',
      provPresetList: 'Quick Add Presets',
      provKeySet: 'Key set',
      provKeyMissing: 'No key',
      provPresetHint: 'Add common providers with one click',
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
      provBack: 'Back to Console',
      skillsTitle: '~/.agents Rules, Skills & Plugins',
      skillsAgentsMd: 'System Rules (AGENTS.md)',
      skillsListTitle: 'Installed Skills (skills/*/SKILL.md)',
      pluginsListTitle: 'Custom Tool Plugins (plugins/*.json)',
      pluginCreateBtn: '+ New Plugin',
      skillsEditBtn: 'Edit',
      skillsRefresh: 'Rescan',
      thinking: 'Deep diving…',
      thoughtDone: 'Thought for',
      runningTool: 'Running',
      toolDone: 'Done',
      toolErr: 'Error',
      toolWait: 'Awaiting Approval',
      approveOnce: 'Allow Once',
      approveSession: 'Allow Session',
      denyTool: 'Deny',
      aborted: 'Execution loop stopped.',
      noKeyErr: 'Please enter an API Key for the active provider first.',
      corsHint: 'Hint: Browser CORS blocked direct request. Connect wasmany-server (/api/ai/proxy) or use a CORS-enabled provider.',
      sessionsEmpty: 'No saved sessions yet',
      sessionsSearchPh: 'Filter sessions…',
      statTurns: 'Turns',
      statCalls: 'Calls',
      statTime: 'Time',
      clearDone: 'Started a new session.',
    },
  };
  // Fallback fr/es/ru gracefully to en with localized titles
  WABO_I18N.fr = { ...WABO_I18N.en, appTitle: 'Wabo Agent Harness', btnNewChat: 'Nouvelle session', btnSend: 'Exécuter', btnStop: 'Arrêter' };
  WABO_I18N.es = { ...WABO_I18N.en, appTitle: 'Wabo Agent Harness', btnNewChat: 'Nueva sesión', btnSend: 'Ejecutar', btnStop: 'Detener' };
  WABO_I18N.ru = { ...WABO_I18N.en, appTitle: 'Wabo Agent Harness', btnNewChat: 'Новая сессия', btnSend: 'Запуск', btnStop: 'Стоп' };

  const wt = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (WABO_I18N[l] || WABO_I18N.en)[k] || WABO_I18N.en[k] || k;
  };

  function escHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function fmtDuration(ms) {
    const n = Number(ms) || 0;
    if (n <= 0) return '0ms';
    if (n < 1000) return `${Math.round(n)}ms`;
    if (n < 60000) return `${(n / 1000).toFixed(1)}s`;
    const m = Math.floor(n / 60000);
    const s = Math.round((n % 60000) / 1000);
    return `${m}m ${s}s`;
  }

  // ==================== 2. Harness Preferences & Provider Presets ====================
  const defaultHarnessPrefs = () => ({
    sidebarOpen: true,
    inspectorOpen: false,
    inspectorTab: 'trace', // 'trace' | 'tools'
    traceDetailTab: 'payload', // 'summary' | 'payload' | 'result' | 'schema' | 'timing'
    operatingMode: 'standard', // 'standard' | 'ptc' | 'minimal' | 'creator'
    permissionMode: 'auto', // 'auto' | 'ask' | 'readonly'
    disabledTools: [],
  });

  function loadHarnessPrefs() {
    try {
      const raw = localStorage.getItem(STORAGE_HARNESS_PREFS_KEY);
      if (raw) return { ...defaultHarnessPrefs(), ...JSON.parse(raw) };
    } catch (_) {}
    return defaultHarnessPrefs();
  }

  let harnessPrefs = loadHarnessPrefs();
  function saveHarnessPrefs() {
    try { localStorage.setItem(STORAGE_HARNESS_PREFS_KEY, JSON.stringify(harnessPrefs)); } catch (_) {}
  }

  const PROVIDER_PRESETS = [
    { id: 'deepseek', label: 'DeepSeek', protocol: 'openai', baseUrl: 'https://api.deepseek.com', models: ['deepseek-chat', 'deepseek-reasoner'], alias: 'deepseek 深度求索 v4 r1' },
    { id: 'openai', label: 'OpenAI', protocol: 'openai', baseUrl: 'https://api.openai.com/v1', models: ['gpt-4.1', 'gpt-4.1-mini', 'o4-mini'], alias: 'openai gpt' },
    { id: 'anthropic', label: 'Anthropic Claude', protocol: 'anthropic', baseUrl: 'https://api.anthropic.com', models: ['claude-sonnet-4-5', 'claude-haiku-4-5'], alias: 'claude anthropic 克劳德' },
    { id: 'gemini', label: 'Google Gemini', protocol: 'openai', baseUrl: 'https://generativelanguage.googleapis.com/v1beta/openai', models: ['gemini-2.5-flash', 'gemini-2.5-pro'], alias: 'gemini google 谷歌' },
    { id: 'openrouter', label: 'OpenRouter', protocol: 'openai', baseUrl: 'https://openrouter.ai/api/v1', models: ['deepseek/deepseek-chat-v3-0324', 'anthropic/claude-sonnet-4', 'openai/gpt-4.1'], alias: 'openrouter 聚合' },
    { id: 'zhipu', label: '智谱 BigModel (GLM)', protocol: 'openai', baseUrl: 'https://open.bigmodel.cn/api/paas/v4', models: ['glm-4.5', 'glm-4.5-air'], alias: 'zhipu 智谱 glm bigmodel' },
    { id: 'zhipu-coding', label: '智谱 Coding Plan', protocol: 'openai', baseUrl: 'https://open.bigmodel.cn/api/coding/paas/v4', models: ['glm-4.5', 'glm-4.5-flash'], alias: 'zhipu 智谱 coding glm' },
    { id: 'kimi', label: 'Kimi (Moonshot)', protocol: 'openai', baseUrl: 'https://api.moonshot.cn/v1', models: ['kimi-k2-0905-preview', 'moonshot-v1-auto'], alias: 'kimi moonshot 月之暗面' },
    { id: 'minimax', label: 'MiniMax (Anthropic)', protocol: 'anthropic', baseUrl: 'https://api.minimax.cn/anthropic/v1', models: ['MiniMax-M2', 'MiniMax-Text-01'], alias: 'minimax 海螺' },
    { id: 'dashscope', label: '阿里云百炼 (Qwen)', protocol: 'openai', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', models: ['qwen-plus', 'qwen3-coder-plus', 'qwen-max'], alias: 'dashscope qwen 通义 阿里' },
    { id: 'volcengine', label: '字节火山方舟 (豆包)', protocol: 'openai', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3', models: ['doubao-seed-1-6', 'deepseek-v3-250324'], alias: 'volcengine 火山 豆包 doubao 字节' },
    { id: 'tencent', label: '腾讯云 TokenHub', protocol: 'openai', baseUrl: 'https://tokenhub.tencentmaas.com/v1', models: ['hunyuan-turbos', 'hunyuan-t1'], alias: 'tencent 腾讯 混元 hunyuan' },
    { id: 'siliconflow', label: 'SiliconFlow 硅基流动', protocol: 'openai', baseUrl: 'https://api.siliconflow.cn/v1', models: ['deepseek-ai/DeepSeek-V3', 'Qwen/Qwen3-Coder-30B-A3B-Instruct'], alias: 'siliconflow 硅基 聚合' },
    { id: 'xai', label: 'xAI Grok', protocol: 'openai', baseUrl: 'https://api.x.ai/v1', models: ['grok-3', 'grok-3-mini'], alias: 'grok xai' },
    { id: 'groq', label: 'Groq', protocol: 'openai', baseUrl: 'https://api.groq.com/openai/v1', models: ['llama-3.3-70b-versatile'], alias: 'groq' },
    { id: 'mistral', label: 'Mistral', protocol: 'openai', baseUrl: 'https://api.mistral.ai/v1', models: ['mistral-large-latest'], alias: 'mistral' },
    { id: 'ollama', label: 'Ollama Local', protocol: 'openai', baseUrl: 'http://127.0.0.1:11434/v1', models: ['qwen2.5-coder:14b', 'llama3.3'], alias: 'ollama local 本地' },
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
        if (parsed && Array.isArray(parsed.providers) && parsed.providers.length > 0) return parsed;
      }
    } catch (_) {}
    return defaultProviderStore();
  }

  let providerStore = loadProviderStore();
  function saveProviderStore() {
    try { localStorage.setItem(STORAGE_PROVIDERS_KEY, JSON.stringify(providerStore)); } catch (_) {}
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

  // ==================== 3. Standard ~/.agents/{AGENTS.md,skills,plugins} ====================
  const DEFAULT_AGENTS_MD = `# Wabo — WasmAny Browser OS Agent Harness

You are **Wabo**, the built-in agent runtime of **WasmAny Browser OS** (a WebAssembly cloud desktop executing unmodified Android \`.apk\`/\`.aab\`, iOS \`.ipa\`, HarmonyOS \`.hpa\`/\`.hap\`, and Linux \`x86\`/\`x86_64\` ELF binaries directly in the browser).

## Core Principles
1. **First-Principles Troubleshooting**: Inspect real diagnostics, logs, UI trees, exceptions, network routes, and VFS state before drawing conclusions.
2. **Goal-Driven Verification**: On multi-step tasks (especially in \`PTC\` mode), maintain a clear checklist with \`manage_goals\`, verify each step with tools, and mark goals completed as you verify them.
3. **Everything is a Plugin**: In \`Creator\` mode, you can extend Wabo's capabilities by creating reusable skills in \`~/.agents/skills/<name>/SKILL.md\` or shell-backed tool plugins via \`register_plugin\`.
4. **Filesystem Layout**:
   - \`~\` / \`/Home\`: User home directory.
   - \`~/.agents/AGENTS.md\`: Persistent system instructions.
   - \`~/.agents/skills/<name>/SKILL.md\`: Modular domain playbooks.
   - \`~/.agents/plugins/<name>.json\`: Dynamic tool plugins registered in Wabo.
   - \`/Shared\`: Shared folder mounted into Android (\`/sdcard/Download\`) and iOS (\`$HOME/Documents/Downloads\`).
   - \`/Applications\`: Installed app bundles & metadata.
   - \`/tmp\`: Temporary files & advisory \`flock\` locks.
5. **Language**: Respond concisely in the user's language (default Chinese when the user writes in Chinese).
`;

  const DEFAULT_SKILLS = [
    {
      dir: 'app-debugger',
      content: `---
name: app-debugger
description: Diagnose running Android (.apk), iOS (.ipa), HarmonyOS (.hpa), and Linux (.elf) apps in WasmAny OS — inspect exceptions, [UNIMPL] gaps, Tailscale network sockets, live UI trees, and sandbox VFS.
---

# WasmAny App Debugger Playbook

1. Call \`os_get_state\` to list active app instances and Tailscale/backend status.
2. Call \`app_get_diagnostics(instanceId)\` and \`app_get_logs(instanceId, filter, tail)\` to locate root causes (\`[UNIMPL]\`, \`[elf-unimpl]\`, \`[UNIMPL-SYM]\`, \`[net]\`, or modal alerts).
3. Call \`app_get_ui_tree(instanceId)\` and \`app_vfs_inspect(instanceId, op, path)\` to verify live UI/VFS state.
4. Use \`app_interact\` to tap modal actions or UI controls and confirm recovery.
`,
    },
    {
      dir: 'os-automation',
      content: `---
name: os-automation
description: Automate WasmAny OS desktop windows, launch/install apps, inspect Tailscale status, configure Device Manager profiles & GPS, and tile/arrange windows.
---

# WasmAny OS Automation Guide

- \`os_get_state\`: Live snapshot of running instances, windows, installed apps, Tailscale, and hardware profile.
- \`os_window_action\`: Open/focus/minimize/maximize/close/tile/cascade OS tool and app windows.
- \`os_launch_app\`: Launch installed apps or open direct package URLs.
- \`os_device_config\`: Switch dark/light theme, randomize device fingerprint, or update GPS coordinates.
`,
    },
    {
      dir: 'vfs-shell',
      content: `---
name: vfs-shell
description: Operate WasmAny OS Unix VFS and WebAssembly shell (BusyBox / Bash / Zsh), advisory flock locks, /Shared mounts, and plugin scripts.
---

# WasmAny VFS & Unix Shell Guide

- Structured VFS tools: \`read_file\`, \`write_file\`, \`edit_file\`, \`list_dir\`, \`find_files\`, \`grep_files\`, \`fs_manage\`.
- Shell execution: \`run_bash\` executes pipelines, scripts, and \`flock\` commands inside WasmAny Terminal.
`,
    },
  ];

  let agentsSeeded = false;
  let dynamicPlugins = []; // Loaded from ~/.agents/plugins/*.json

  async function ensureAgentsHome() {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return;
    await fsApi.ensureFSReady();
    await fsApi.osMkdir(AGENTS_DIR);
    await fsApi.osMkdir(SKILLS_DIR);
    await fsApi.osMkdir(PLUGINS_DIR);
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
    await reloadDynamicPlugins();
  }

  async function reloadDynamicPlugins() {
    const fsApi = window.__wasmanyFS;
    if (!fsApi) return [];
    try {
      const ents = await fsApi.osListDir(PLUGINS_DIR);
      const loaded = [];
      for (const e of (ents || [])) {
        if (e.isDir || !e.name.endsWith('.json')) continue;
        try {
          const raw = await fsApi.osReadFile(e.path);
          if (!raw) continue;
          const spec = JSON.parse(new TextDecoder('utf-8').decode(raw));
          if (spec && spec.name && spec.commandTemplate) {
            loaded.push({ ...spec, path: e.path });
          }
        } catch (_) {}
      }
      dynamicPlugins = loaded;
    } catch (_) {}
    return dynamicPlugins;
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

  // ==================== 4. Wabo Tools & Dynamic Plugins ====================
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
    const out = { id: node.id, tag: node.tag || node.class || node.type || 'View' };
    if (node.resName) out.resName = node.resName;
    if (node.text) out.text = String(node.text).slice(0, 120);
    if (node.hint) out.hint = String(node.hint).slice(0, 80);
    if (node.title) out.title = String(node.title).slice(0, 80);
    if (node.visibility !== undefined && node.visibility !== 0) out.visibility = node.visibility;
    if (node.hidden) out.hidden = true;
    if (node.clickable) out.clickable = true;
    const kids = node.children || node.subviews || [];
    if (Array.isArray(kids) && kids.length > 0) {
      out.children = kids.slice(0, 30).map((c) => summarizeUiNode(c, depth + 1, maxDepth)).filter(Boolean);
      if (kids.length > 30) out.truncatedChildren = kids.length - 30;
    }
    return out;
  }

  function computeLineDiffSummary(oldText, newText) {
    const oldLines = String(oldText || '').split('\n');
    const newLines = String(newText || '').split('\n');
    const oldSet = new Set(oldLines);
    const newSet = new Set(newLines);
    let added = 0;
    let removed = 0;
    const preview = [];
    for (const ln of oldLines) {
      if (!newSet.has(ln)) {
        removed++;
        if (preview.length < 10) preview.push('- ' + ln.slice(0, 120));
      }
    }
    for (const ln of newLines) {
      if (!oldSet.has(ln)) {
        added++;
        if (preview.length < 14) preview.push('+ ' + ln.slice(0, 120));
      }
    }
    return { added, removed, preview: preview.join('\n') };
  }

  const WABO_TOOLS = [
    {
      name: 'manage_goals',
      category: 'harness',
      mutating: false,
      description: 'Create, update, or mark task goals in the Wabo Goals HUD (used in PTC and multi-step workflows).',
      parameters: {
        type: 'object',
        properties: {
          op: { type: 'string', enum: ['set', 'update', 'clear'], description: 'set replaces goal list; update patches status by id/index; clear removes all goals' },
          goals: {
            type: 'array',
            items: {
              type: 'object',
              properties: {
                id: { type: 'string' },
                title: { type: 'string' },
                status: { type: 'string', enum: ['pending', 'in_progress', 'completed', 'blocked'] },
              },
              required: ['title'],
            },
          },
        },
        required: ['op'],
      },
      async run(args) {
        if (!Array.isArray(currentSession.goals)) currentSession.goals = [];
        if (args.op === 'clear') {
          currentSession.goals = [];
        } else if (args.op === 'set' && Array.isArray(args.goals)) {
          currentSession.goals = args.goals.map((g, idx) => ({
            id: String(g.id || ('g' + (idx + 1))),
            title: String(g.title || '').trim(),
            status: g.status || 'pending',
          })).filter((g) => g.title);
        } else if (args.op === 'update' && Array.isArray(args.goals)) {
          for (const patch of args.goals) {
            const hit = currentSession.goals.find((x) => (patch.id && x.id === String(patch.id)) || (patch.title && x.title === patch.title));
            if (hit) {
              if (patch.title) hit.title = String(patch.title);
              if (patch.status) hit.status = patch.status;
            } else if (patch.title) {
              currentSession.goals.push({
                id: String(patch.id || ('g' + (currentSession.goals.length + 1))),
                title: String(patch.title),
                status: patch.status || 'pending',
              });
            }
          }
        }
        return { ok: true, goals: currentSession.goals };
      },
    },
    {
      name: 'register_plugin',
      category: 'creator',
      mutating: true,
      description: 'Register or update a dynamic shell-backed Wabo tool plugin in ~/.agents/plugins/<name>.json ("Everything is a Plugin").',
      parameters: {
        type: 'object',
        properties: {
          name: { type: 'string', description: 'Tool identifier in snake_case (e.g. check_tailnet_ports)' },
          description: { type: 'string', description: 'What this plugin tool does' },
          commandTemplate: { type: 'string', description: 'Bash command to execute; supports {{arg}} interpolation' },
          argDescription: { type: 'string', description: 'Optional description for the {{arg}} parameter' },
        },
        required: ['name', 'description', 'commandTemplate'],
      },
      async run(args) {
        const fsApi = window.__wasmanyFS;
        if (!fsApi) return { error: 'VFS unavailable' };
        const cleanName = String(args.name || '').trim().toLowerCase().replace(/[^a-z0-9_]/g, '_');
        if (!cleanName) return { error: 'Invalid plugin name' };
        await ensureAgentsHome();
        const spec = {
          name: cleanName,
          description: String(args.description || '').trim(),
          commandTemplate: String(args.commandTemplate || '').trim(),
          argDescription: String(args.argDescription || 'Optional argument passed into {{arg}}'),
          createdAt: Date.now(),
        };
        const p = `${PLUGINS_DIR}/${cleanName}.json`;
        await fsApi.osWriteFile(p, new TextEncoder().encode(JSON.stringify(spec, null, 2)), true);
        await reloadDynamicPlugins();
        return { ok: true, plugin: spec, path: p };
      },
    },
    {
      name: 'read_file',
      category: 'vfs',
      mutating: false,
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
      category: 'vfs',
      mutating: true,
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
        let prevText = '';
        try {
          const oldBytes = await fsApi.osReadFile(p);
          if (oldBytes) prevText = new TextDecoder('utf-8').decode(oldBytes);
        } catch (_) {}
        const nextText = String(args.content ?? '');
        const bytes = new TextEncoder().encode(nextText);
        await fsApi.osWriteFile(p, bytes);
        const diff = computeLineDiffSummary(prevText, nextText);
        return { ok: true, path: p, bytes: bytes.byteLength, diff };
      },
    },
    {
      name: 'edit_file',
      category: 'vfs',
      mutating: true,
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
        const diff = computeLineDiffSummary(text, next);
        return { ok: true, path: p, bytes: next.length, diff };
      },
    },
    {
      name: 'list_dir',
      category: 'vfs',
      mutating: false,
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
      category: 'vfs',
      mutating: false,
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
      category: 'vfs',
      mutating: false,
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
      category: 'vfs',
      mutating: true,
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
      category: 'shell',
      mutating: true,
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
      category: 'harness',
      mutating: false,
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
      category: 'os',
      mutating: false,
      description: 'Get live snapshot of WasmAny OS: running app instances, open windows, installed apps, Tailscale status, theme, language, backend status, and Device Manager config.',
      parameters: { type: 'object', properties: {} },
      async run() {
        const studio = window.__wasmanyStudio || {};
        const insts = studio.getInstances ? studio.getInstances() : [];
        const wm = window.__wasmanyWM;
        const fsApi = window.__wasmanyFS;
        const hw = window.__wasmanyHWPanel;
        const ts = window.__wasmanyTailscale;
        const installed = fsApi && fsApi.listInstalledApps ? await fsApi.listInstalledApps() : [];
        return {
          build: window.__WASMANY_BUILD__ || {},
          theme: document.body.classList.contains('theme-light') ? 'light' : 'dark',
          lang: window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh',
          backendMode: studio.getBackendMode ? studio.getBackendMode() : 'unknown',
          tailscale: ts && ts.getStatus ? ts.getStatus() : null,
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
            id: a.id, name: a.name, platform: a.platform, bundleId: a.bundleId || '', version: a.version || '',
          })),
          windows: wm && wm.getWindows ? wm.getWindows().map((w) => ({
            id: w.id, title: w.title, minimized: !!w.minimized, maximized: !!w.maximized,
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
      category: 'os',
      mutating: true,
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
        if (a === 'tile' && wm && (wm.tileWindows || wm.arrangeTile)) { (wm.tileWindows || wm.arrangeTile).call(wm); return { ok: true, action: 'tile' }; }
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
      category: 'os',
      mutating: true,
      description: 'Launch an installed app from /Applications (by name or bundleId) or install & launch from an .apk/.ipa/.hpa/.elf URL.',
      parameters: {
        type: 'object',
        properties: {
          query: { type: 'string', description: 'Installed app name or bundleId substring' },
          url: { type: 'string', description: 'Optional direct package URL to launch' },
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
      category: 'os',
      mutating: true,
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
      category: 'mobile',
      mutating: false,
      description: 'Get full diagnostics for a running app instance: bootError, exceptions, topUnimpl APIs, runtimeStats, UI state, overlay, and last 60 logs.',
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
          instanceId: inst.id, platform: inst.platform, bundleId: inst.bundleId,
          bootError: inst.bootError, exceptions: inst.exceptions, runtimeStats: inst.runtimeStats,
        };
        return { diagnostics: diag, recentLogs: (inst.logs || []).slice(-60) };
      },
    },
    {
      name: 'app_get_logs',
      category: 'mobile',
      mutating: false,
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
      category: 'mobile',
      mutating: false,
      description: 'Inspect the live native UI tree and WebView/overlay/dialog state of a running app instance.',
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
            instanceId: inst.id, platform: 'android', hasVisibleUI: inst.hasVisibleUI ? inst.hasVisibleUI() : true,
            dialog: s.android.dialog || null, overlay: s.android.overlay || null,
            webView: s.android.webView ? { url: s.android.webView.url, htmlLen: (s.android.webView.html || '').length } : null,
            root: summarizeUiNode(s.android.root, 0, 7),
          };
        }
        if (inst.platform === 'ios' && s.ios) {
          return {
            instanceId: inst.id, platform: 'ios', hasVisibleUI: inst.hasVisibleUI ? inst.hasVisibleUI() : true,
            alert: s.ios.alert || null, overlay: s.ios.overlay || null,
            webView: s.ios.webView ? { url: s.ios.webView.url, htmlLen: (s.ios.webView.html || '').length } : null,
            root: summarizeUiNode(s.ios.root, 0, 7),
          };
        }
        return { instanceId: inst.id, platform: inst.platform, snapshot: s };
      },
    },
    {
      name: 'app_interact',
      category: 'mobile',
      mutating: true,
      description: 'Interact with a running app: tap_text (click visible UI or dialog button by text), back, reload, or stop.',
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
          if (window.__wasmanyStudio && window.__wasmanyStudio.removeInstance) window.__wasmanyStudio.removeInstance(inst.id);
          else if (typeof inst.destroy === 'function') inst.destroy();
          return { ok: true, stopped: inst.id };
        }
        if (args.action === 'reload') {
          if (typeof inst.reload === 'function') { inst.reload(); return { ok: true, reloaded: inst.id }; }
          const btn = inst.elCard && inst.elCard.querySelector('[data-act="reload"]');
          if (btn) { btn.click(); return { ok: true, reloaded: inst.id }; }
          return { error: 'Reload control not found' };
        }
        if (args.action === 'back') {
          if (inst.callWorker) { await inst.callWorker('navigateBack', {}); return { ok: true, action: 'back' }; }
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
      category: 'mobile',
      mutating: false,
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
            const entries = await inst.callWorker('listVfs', { dir: args.path });
            return { instanceId: inst.id, path: args.path, entries: (entries || []).slice(0, 120) };
          }
          if (args.op === 'read') {
            const raw = await inst.callWorker('readVfsFile', { path: args.path });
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
      category: 'harness',
      mutating: false,
      description: 'Ask the user one or more structured multiple-choice questions (with optional custom input) and pause until they submit an answer.',
      parameters: {
        type: 'object',
        properties: {
          questions: {
            type: 'array',
            items: {
              type: 'object',
              properties: {
                question: { type: 'string' },
                options: { type: 'array', items: { type: 'string' } },
                multi_select: { type: 'boolean' },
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

  function getAllTools() {
    const pluginTools = dynamicPlugins.map((pl) => ({
      name: pl.name,
      category: 'plugin',
      isPlugin: true,
      pluginPath: pl.path,
      mutating: true,
      description: `[Plugin] ${pl.description}`,
      parameters: {
        type: 'object',
        properties: {
          arg: { type: 'string', description: pl.argDescription || 'Optional argument' },
        },
      },
      async run(args) {
        const term = window.__wasmanyTerminal;
        if (!term || typeof term.execHeadless !== 'function') return { error: 'Terminal engine unavailable' };
        const safeArg = "'" + String((args && args.arg) || '').replace(/'/g, "'\\''") + "'";
        const cmd = String(pl.commandTemplate || '').replace(/"?\{\{\s*arg\s*\}\}"?/g, safeArg);
        const res = await term.execHeadless(cmd, { cwd: '/Home', shell: 'bash' });
        return { plugin: pl.name, command: cmd, code: res.code, stdout: String(res.stdout || '').slice(0, 8000), stderr: String(res.stderr || '').slice(0, 3000) };
      },
    }));
    return [...WABO_TOOLS, ...pluginTools];
  }

  function getEnabledToolsForRun() {
    const disabled = new Set(harnessPrefs.disabledTools || []);
    const isReadOnly = harnessPrefs.permissionMode === 'readonly' || harnessPrefs.operatingMode === 'minimal';
    return getAllTools().filter((t) => {
      if (disabled.has(t.name)) return false;
      if (isReadOnly && t.mutating) return false;
      return true;
    });
  }

  function getToolByName(name) {
    return getAllTools().find((t) => t.name === name) || null;
  }

  // ==================== 5. Context Mentions (@os / @apps / @logs / @tailscale / @agents) ====================
  const CONTEXT_PROVIDERS = [
    {
      id: 'os',
      tag: '@os',
      label: 'OS State & Windows',
      desc: 'Active windows, installed apps, theme & device profile',
      async collect() {
        const t = getToolByName('os_get_state');
        return t ? await t.run({}) : {};
      },
    },
    {
      id: 'apps',
      tag: '@apps',
      label: 'Running App Instances',
      desc: 'Live Android/iOS/Harmony/Linux diagnostics & UI snapshot',
      async collect() {
        const insts = (window.__wasmanyStudio && window.__wasmanyStudio.getInstances) ? window.__wasmanyStudio.getInstances() : [];
        return insts.map((i) => ({
          id: i.id, platform: i.platform, name: i.displayName || i.spec?.name,
          bundleId: i.bundleId, bootCompleted: i.bootCompleted, bootError: i.bootError,
          exceptions: (i.exceptions || []).slice(-8),
        }));
      },
    },
    {
      id: 'logs',
      tag: '@logs',
      label: 'Active App Logs',
      desc: 'Last 50 stdout/stderr/UNIMPL log lines of active app',
      async collect() {
        const t = getToolByName('app_get_logs');
        return t ? await t.run({ tail: 50 }) : {};
      },
    },
    {
      id: 'tailscale',
      tag: '@tailscale',
      label: 'Tailscale Network',
      desc: 'Tailnet connection status, virtual IP & SOCKS5 route',
      async collect() {
        const ts = window.__wasmanyTailscale;
        if (ts && ts.syncStatus) { try { await ts.syncStatus(); } catch (_) {} }
        return ts && ts.getStatus ? ts.getStatus() : { state: 'unavailable' };
      },
    },
    {
      id: 'agents',
      tag: '@agents',
      label: '~/.agents Rules & Skills',
      desc: 'AGENTS.md rules, discovered skills & custom plugins',
      async collect() {
        const skills = await listSkills();
        return { skills: skills.map((s) => ({ name: s.name, path: s.path, description: s.description })), plugins: dynamicPlugins };
      },
    },
  ];

  let attachedContexts = []; // array of context ids e.g. ['os', 'tailscale']

  async function resolveContextAttachments(ids) {
    if (!ids || !ids.length) return [];
    const out = [];
    for (const id of ids) {
      const cp = CONTEXT_PROVIDERS.find((x) => x.id === id);
      if (!cp) continue;
      try {
        const data = await cp.collect();
        out.push({ id: cp.id, tag: cp.tag, label: cp.label, payload: data });
      } catch (e) {
        out.push({ id: cp.id, tag: cp.tag, label: cp.label, payload: { error: String(e) } });
      }
    }
    return out;
  }

  // ==================== 6. Dual-Protocol Streaming LLM Client (with <think> extraction) ====================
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
      if (mode === 'auto' && proxyUrl) return await callProxy();
      const msg = (err && err.message) || String(err);
      if (/failed to fetch|networkerror|cors/i.test(msg)) {
        throw new Error(`${msg}\n${wt('corsHint')}`);
      }
      throw err;
    }
  }

  function splitThinkTags(rawText) {
    let text = String(rawText || '');
    let inlineThink = '';
    text = text.replace(/<think>([\s\S]*?)<\/think>/gi, (_, inner) => {
      inlineThink += (inlineThink ? '\n' : '') + inner.trim();
      return '';
    });
    const openIdx = text.indexOf('<think>');
    if (openIdx >= 0) {
      inlineThink += (inlineThink ? '\n' : '') + text.slice(openIdx + 7).trim();
      text = text.slice(0, openIdx);
    }
    return { cleanText: text.replace(/^\n+/, ''), inlineThink };
  }

  function toOpenAIMessages(systemPrompt, history) {
    const msgs = [{ role: 'system', content: systemPrompt }];
    for (const m of history) {
      if (m.role === 'user') {
        msgs.push({ role: 'user', content: m.llmContent || m.content });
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
        msgs.push({ role: 'user', content: m.llmContent || m.content });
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

  async function callLLMStream(provider, model, systemPrompt, history, activeTools, onDelta, signal) {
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
        tools: activeTools.map((t) => ({ name: t.name, description: t.description, input_schema: t.parameters })),
      };
    } else {
      if (provider.apiKey) headers['Authorization'] = `Bearer ${provider.apiKey}`;
      bodyObj = {
        model,
        stream: true,
        messages: toOpenAIMessages(systemPrompt, history),
        tools: activeTools.map((t) => ({
          type: 'function',
          function: { name: t.name, description: t.description, parameters: t.parameters },
        })),
        tool_choice: activeTools.length ? 'auto' : undefined,
      };
    }

    const resp = await fetchLLMWithRoute(provider, url, headers, bodyObj, signal);
    if (!resp.ok) {
      const errTxt = await resp.text().catch(() => '');
      throw new Error(`HTTP ${resp.status}: ${errTxt.slice(0, 400) || resp.statusText}`);
    }

    const ct = (resp.headers.get('content-type') || '').toLowerCase();
    if (!ct.includes('text/event-stream') && !ct.includes('octet-stream')) {
      const data = await resp.json();
      if (isAnthropic) {
        let text = '';
        let thinking = '';
        const toolCalls = [];
        for (const blk of (data.content || [])) {
          if (blk.type === 'text') text += blk.text || '';
          else if (blk.type === 'thinking') thinking += blk.thinking || '';
          else if (blk.type === 'tool_use') toolCalls.push({ id: blk.id, name: blk.name, arguments: JSON.stringify(blk.input || {}) });
        }
        const sp = splitThinkTags(text);
        const mergedThink = [thinking, sp.inlineThink].filter(Boolean).join('\n');
        return { content: sp.cleanText, thinking: mergedThink, toolCalls };
      }
      const msg = (data.choices && data.choices[0] && data.choices[0].message) || {};
      const sp = splitThinkTags(msg.content || '');
      const mergedThink = [msg.reasoning_content || '', sp.inlineThink].filter(Boolean).join('\n');
      const toolCalls = (msg.tool_calls || []).map((tc) => ({
        id: tc.id || ('call_' + Math.random().toString(36).slice(2, 10)),
        name: tc.function && tc.function.name,
        arguments: (tc.function && tc.function.arguments) || '{}',
      }));
      return { content: sp.cleanText, thinking: mergedThink, toolCalls };
    }

    const reader = resp.body.getReader();
    const dec = new TextDecoder('utf-8');
    let buf = '';
    let rawContent = '';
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
        if (ev.type === 'content_block_start' && ev.content_block && ev.content_block.type === 'tool_use') {
          anthBlocks.set(ev.index, { id: ev.content_block.id, name: ev.content_block.name, json: '' });
        } else if (ev.type === 'content_block_delta' && ev.delta) {
          if (ev.delta.type === 'text_delta' && ev.delta.text) {
            rawContent += ev.delta.text;
            const sp = splitThinkTags(rawContent);
            onDelta({ fullText: sp.cleanText, fullThinking: [thinking, sp.inlineThink].filter(Boolean).join('\n') });
          } else if (ev.delta.type === 'thinking_delta' && ev.delta.thinking) {
            thinking += ev.delta.thinking;
            const sp = splitThinkTags(rawContent);
            onDelta({ fullText: sp.cleanText, fullThinking: [thinking, sp.inlineThink].filter(Boolean).join('\n') });
          } else if (ev.delta.type === 'input_json_delta' && ev.delta.partial_json) {
            const b = anthBlocks.get(ev.index);
            if (b) b.json += ev.delta.partial_json;
          }
        }
      } else {
        const delta = ev.choices && ev.choices[0] && ev.choices[0].delta;
        if (!delta) return;
        let dirty = false;
        if (delta.reasoning_content) { thinking += delta.reasoning_content; dirty = true; }
        if (delta.content) { rawContent += delta.content; dirty = true; }
        if (dirty) {
          const sp = splitThinkTags(rawContent);
          onDelta({ fullText: sp.cleanText, fullThinking: [thinking, sp.inlineThink].filter(Boolean).join('\n') });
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

    const sp = splitThinkTags(rawContent);
    const mergedThink = [thinking, sp.inlineThink].filter(Boolean).join('\n');
    const toolCalls = isAnthropic
      ? [...anthBlocks.values()].map((b) => ({ id: b.id, name: b.name, arguments: b.json || '{}' }))
      : [...tcByIdx.entries()].sort((a, b) => a[0] - b[0]).map(([, v]) => v).filter((v) => v.name);

    return { content: sp.cleanText, thinking: mergedThink, toolCalls };
  }

  // ==================== 7. Enhanced Markdown Renderer (Code Copy, Tables, Quotes) ====================
  function renderMarkdown(md) {
    let s = escHtml(String(md || ''));
    const codeBlocks = [];
    s = s.replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (_, lang, code) => {
      const idx = codeBlocks.length;
      const lbl = lang || 'code';
      codeBlocks.push(`
        <div class="wabo-code-wrap">
          <div class="wabo-code-hdr">
            <span class="wabo-code-lang">${lbl}</span>
            <button type="button" class="wabo-code-copy" data-copy-code="1">Copy</button>
          </div>
          <pre class="wabo-pre"><code>${code}</code></pre>
        </div>
      `);
      return `\u0000CODE${idx}\u0000`;
    });

    // Simple Markdown tables
    s = s.replace(/((?:^\|.+\|\s*$\n?){2,})/gm, (tblBlock) => {
      const rows = tblBlock.trim().split('\n').map((r) => r.trim()).filter(Boolean);
      if (rows.length < 2 || !/^\|[\s:-]+\|/.test(rows[1])) return tblBlock;
      const fmtInline = (c) => c.replace(/`([^`\n]+)`/g, '<code class="wabo-icode">$1</code>').replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
      const parseCells = (r) => r.replace(/^\||\|$/g, '').split('|').map((c) => fmtInline(c.trim()));
      const head = parseCells(rows[0]).map((c) => `<th>${c}</th>`).join('');
      const body = rows.slice(2).map((r) => `<tr>${parseCells(r).map((c) => `<td>${c}</td>`).join('')}</tr>`).join('');
      const idx = codeBlocks.length;
      codeBlocks.push(`<div class="wabo-tbl-wrap"><table class="wabo-tbl"><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>`);
      return `\u0000CODE${idx}\u0000`;
    });

    s = s.replace(/`([^`\n]+)`/g, '<code class="wabo-icode">$1</code>');
    s = s.replace(/^### (.+)$/gm, '<div class="wabo-h3">$1</div>');
    s = s.replace(/^## (.+)$/gm, '<div class="wabo-h2">$1</div>');
    s = s.replace(/^# (.+)$/gm, '<div class="wabo-h1">$1</div>');
    s = s.replace(/^&gt; (.+)$/gm, '<blockquote class="wabo-quote">$1</blockquote>');
    s = s.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
    s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a class="wabo-link" href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
    s = s.replace(/^\s*[-*] (.+)$/gm, '<div class="wabo-li">• $1</div>');
    s = s.replace(/^\s*(\d+)\. (.+)$/gm, '<div class="wabo-li">$1. $2</div>');
    s = s.replace(/\n/g, '<br/>');
    s = s.replace(/\u0000CODE(\d+)\u0000/g, (_, i) => codeBlocks[Number(i)] || '');
    return s;
  }

  // ==================== 8. Parallel Sessions & Agent Execution Loop ====================
  function makeBlankSession(title) {
    return {
      id: 'wabo-' + Date.now() + '-' + Math.random().toString(36).slice(2, 6),
      title: title || 'New Session',
      mode: harnessPrefs.operatingMode || 'standard',
      goals: [],
      messages: [],
      updatedAt: Date.now(),
    };
  }

  let currentSession = makeBlankSession();
  let cachedSessionsList = [];
  let sessionSearchQuery = '';
  let selectedTraceCallId = null;
  let sessionAutoApproveMutating = false;

  async function saveCurrentSession() {
    const fsApi = window.__wasmanyFS;
    if (!fsApi || (currentSession.messages.length === 0 && (!currentSession.goals || !currentSession.goals.length))) return;
    try {
      await ensureAgentsHome();
      currentSession.updatedAt = Date.now();
      if (!currentSession.customTitle) {
        const firstUser = currentSession.messages.find((m) => m.role === 'user');
        if (firstUser) currentSession.title = String(firstUser.content || 'Session').slice(0, 44);
      }
      const p = `${SESSIONS_DIR}/${currentSession.id}.json`;
      await fsApi.osWriteFile(p, new TextEncoder().encode(JSON.stringify(currentSession, null, 2)), true);
      try { localStorage.setItem(STORAGE_ACTIVE_SESSION_KEY, currentSession.id); } catch (_) {}
      await refreshSessionsCache();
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

  async function refreshSessionsCache() {
    cachedSessionsList = await listSavedSessions();
    return cachedSessionsList;
  }

  function getSessionStats(sess) {
    const msgs = (sess && sess.messages) || [];
    const turns = msgs.filter((m) => m.role === 'user').length;
    const toolMsgs = msgs.filter((m) => m.role === 'tool');
    const totalMs = msgs.reduce((acc, m) => acc + (m.durationMs || 0) + (m.thinkDurationMs || 0), 0);
    return { turns, calls: toolMsgs.length, totalMs };
  }

  async function buildDynamicSystemPrompt() {
    const agentsMd = await readAgentsMd();
    const skills = await listSkills();
    const studio = window.__wasmanyStudio || {};
    const insts = studio.getInstances ? studio.getInstances() : [];
    const ts = window.__wasmanyTailscale && window.__wasmanyTailscale.getStatus ? window.__wasmanyTailscale.getStatus() : null;
    const runningSummary = insts.length
      ? insts.map((i) => `- #${i.id} [${i.platform}] ${i.displayName || (i.spec && i.spec.name) || 'App'} (${i.bundleId || 'unknown'}) · exc=${(i.exceptions || []).length} · ui=${i.hasVisibleUI && i.hasVisibleUI() ? 'visible' : 'blank'}${i.bootError ? ` · bootError=${i.bootError}` : ''}`).join('\n')
      : '(none currently running)';
    const skillsCatalog = skills.length
      ? skills.map((s) => `- **${s.name}** (\`${s.path}\`): ${s.description}`).join('\n')
      : '(no skills found)';

    const modeDirectives = {
      standard: 'Operating Mode: **Standard** — Execute requested actions directly with tools and report concise verified results.',
      ptc: 'Operating Mode: **PTC (Plan-Tool-Check)** — Before executing multi-step work, call `manage_goals(op="set", goals=[...])` to break the task into concrete verifiable steps, update each goal status (`in_progress` -> `completed`) as you run tools, and verify outcomes before finishing.',
      minimal: 'Operating Mode: **Minimal** — Answer concisely with minimal tool overhead (read-only inspection mode).',
      creator: 'Operating Mode: **Creator ("Everything is a Plugin")** — Help the user design, create, and hot-register reusable Wabo skills (`~/.agents/skills/<name>/SKILL.md` via `write_file`) or dynamic shell-backed tool plugins (`register_plugin`), and test them live.',
    };

    const goalsSummary = (currentSession.goals && currentSession.goals.length)
      ? currentSession.goals.map((g) => `- [${g.status}] (${g.id}) ${g.title}`).join('\n')
      : '(no active goals)';

    return [
      agentsMd.trim(),
      '',
      `## Active Harness Mode & Policy`,
      modeDirectives[harnessPrefs.operatingMode] || modeDirectives.standard,
      `Permission Policy: ${harnessPrefs.permissionMode}`,
      `Current Session Goals:\n${goalsSummary}`,
      '',
      '## Available Skills (~/.agents/skills)',
      'Call `read_skill(name)` when a task matches one of these skills:',
      skillsCatalog,
      '',
      '## Live WasmAny OS Context',
      `- Build: ${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.version) || 'dev'} (${(window.__WASMANY_BUILD__ && window.__WASMANY_BUILD__.commit) || 'local'})`,
      `- Tailscale: ${ts ? `${ts.state || 'disconnected'}${ts.selfIP ? ' (' + ts.selfIP + ')' : ''}` : 'unavailable'}`,
      `- Theme: ${document.body.classList.contains('theme-light') ? 'light' : 'dark'} · Language: ${window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh'}`,
      `- Running App Instances:\n${runningSummary}`,
    ].join('\n');
  }

  let activeAbort = null;
  let agentBusy = false;
  const pendingQuestionResolvers = new Map();
  const pendingApprovalResolvers = new Map();

  const SLASH_COMMANDS = [
    { cmd: '/debug', desc: 'Diagnose running Android / iOS / Harmony / Linux app instances' },
    { cmd: '/mode', desc: 'Switch operating mode: /mode standard | ptc | minimal | creator' },
    { cmd: '/goal', desc: 'Add a task goal to the live Goals HUD: /goal <title>' },
    { cmd: '/trace', desc: 'Toggle the Execution Trace & Plugin Inspector drawer' },
    { cmd: '/tools', desc: 'Open Tools & Plugins manager ("Everything is a Plugin")' },
    { cmd: '/creator', desc: 'Switch to Creator mode to build a new skill or plugin' },
    { cmd: '/providers', desc: 'Configure OpenAI / Anthropic AI model providers' },
    { cmd: '/skills', desc: 'Inspect & edit ~/.agents/AGENTS.md, skills, and plugins' },
    { cmd: '/compact', desc: 'Compact older tool outputs in session to save context tokens' },
    { cmd: '/new', desc: 'Start a fresh parallel agent session' },
    { cmd: '/help', desc: 'Show Wabo Agent Harness commands & shortcuts' },
  ];

  async function runAgentTurn(userText, uiHooks) {
    const text = String(userText || '').trim();
    if (!text) return;

    // Zero-token local slash commands
    if (text === '/clear' || text === '/new') {
      currentSession = makeBlankSession();
      selectedTraceCallId = null;
      sessionAutoApproveMutating = false;
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text.startsWith('/mode')) {
      const arg = text.slice(5).trim().toLowerCase();
      if (['standard', 'ptc', 'minimal', 'creator'].includes(arg)) {
        harnessPrefs.operatingMode = arg;
        currentSession.mode = arg;
        saveHarnessPrefs();
      }
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text === '/creator') {
      harnessPrefs.operatingMode = 'creator';
      currentSession.mode = 'creator';
      saveHarnessPrefs();
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text.startsWith('/goal ')) {
      const gTitle = text.slice(6).trim();
      if (gTitle) {
        if (!Array.isArray(currentSession.goals)) currentSession.goals = [];
        currentSession.goals.push({ id: 'g' + (currentSession.goals.length + 1), title: gTitle, status: 'pending' });
        await saveCurrentSession();
      }
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text === '/trace') {
      harnessPrefs.inspectorOpen = !harnessPrefs.inspectorOpen;
      harnessPrefs.inspectorTab = 'trace';
      saveHarnessPrefs();
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text === '/tools' || text === '/plugins') {
      harnessPrefs.inspectorOpen = true;
      harnessPrefs.inspectorTab = 'tools';
      saveHarnessPrefs();
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }
    if (text === '/compact') {
      let compacted = 0;
      for (const m of currentSession.messages) {
        if (m.role === 'tool' && typeof m.content === 'string' && m.content.length > 600) {
          m.content = m.content.slice(0, 480) + ' …[compacted]';
          compacted++;
        }
      }
      currentSession.messages.push({ role: 'assistant', content: `✓ Compacted **${compacted}** tool result payload(s) in current session.` });
      await saveCurrentSession();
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
          '### Wabo Agent Harness Commands',
          ...SLASH_COMMANDS.map((c) => `- \`${c.cmd}\` — ${c.desc}`),
          '- `@os` `@apps` `@logs` `@tailscale` `@agents` — Attach live runtime context snapshots',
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

    // Extract inline @mentions (e.g. @os, @tailscale) + explicit attachedContexts chips
    const inlineMentions = [];
    for (const cp of CONTEXT_PROVIDERS) {
      if (new RegExp(`(^|\\s)${cp.tag}(\\b|\\s|$)`, 'i').test(prompt)) inlineMentions.push(cp.id);
    }
    const allCtxIds = [...new Set([...attachedContexts, ...inlineMentions])];
    attachedContexts = [];
    const resolvedCtx = await resolveContextAttachments(allCtxIds);
    const llmPrompt = resolvedCtx.length
      ? `${prompt}\n\n--- Attached Live Context ---\n${resolvedCtx.map((c) => `[${c.tag} ${c.label}]\n\`\`\`json\n${JSON.stringify(c.payload, null, 2).slice(0, 4500)}\n\`\`\``).join('\n\n')}`
      : prompt;

    const provider = getActiveProvider();
    const model = getActiveModel();
    if (!provider || (!provider.apiKey && !String(provider.baseUrl || '').includes('127.0.0.1') && !String(provider.baseUrl || '').includes('localhost'))) {
      currentSession.messages.push({ role: 'user', content: prompt, contexts: resolvedCtx.map((c) => c.tag) });
      currentSession.messages.push({ role: 'assistant', content: `⚠️ ${wt('noKeyErr')}` });
      if (uiHooks && uiHooks.render) uiHooks.render();
      return;
    }

    currentSession.messages.push({
      role: 'user',
      content: prompt,
      llmContent: llmPrompt,
      contexts: resolvedCtx.map((c) => c.tag),
    });
    agentBusy = true;
    activeAbort = new AbortController();
    if (uiHooks && uiHooks.render) uiHooks.render();

    const maxSteps = 18;
    try {
      for (let step = 0; step < maxSteps; step++) {
        if (activeAbort.signal.aborted) break;
        const systemPrompt = await buildDynamicSystemPrompt();
        const activeTools = getEnabledToolsForRun();
        const turnStart = Date.now();
        let thinkStart = 0;
        const assistantMsg = {
          role: 'assistant',
          content: '',
          thinking: '',
          thinkDurationMs: 0,
          durationMs: 0,
          toolCalls: [],
          streaming: true,
        };
        currentSession.messages.push(assistantMsg);
        if (uiHooks && uiHooks.render) uiHooks.render();

        const res = await callLLMStream(
          provider,
          model,
          systemPrompt,
          currentSession.messages.slice(0, -1),
          activeTools,
          (delta) => {
            if (delta.fullThinking !== undefined) {
              if (!thinkStart && delta.fullThinking) thinkStart = Date.now();
              assistantMsg.thinking = delta.fullThinking;
              if (thinkStart) assistantMsg.thinkDurationMs = Date.now() - thinkStart;
            }
            if (delta.fullText !== undefined) assistantMsg.content = delta.fullText;
            if (uiHooks && uiHooks.renderStreaming) uiHooks.renderStreaming();
          },
          activeAbort.signal,
        );

        assistantMsg.content = res.content || assistantMsg.content;
        assistantMsg.thinking = res.thinking || assistantMsg.thinking;
        if (assistantMsg.thinking && !assistantMsg.thinkDurationMs) {
          assistantMsg.thinkDurationMs = Date.now() - (thinkStart || turnStart);
        }
        assistantMsg.durationMs = Math.max(1, Date.now() - turnStart);
        assistantMsg.toolCalls = res.toolCalls || [];
        assistantMsg.streaming = false;
        if (uiHooks && uiHooks.render) uiHooks.render();

        if (!assistantMsg.toolCalls.length) break;

        for (const tc of assistantMsg.toolCalls) {
          if (activeAbort.signal.aborted) break;
          let parsedArgs = {};
          try { parsedArgs = typeof tc.arguments === 'string' ? JSON.parse(tc.arguments || '{}') : (tc.arguments || {}); } catch (_) {}
          const tool = getToolByName(tc.name);
          const needsApproval = tool && tool.mutating && harnessPrefs.permissionMode === 'ask' && !sessionAutoApproveMutating;

          const toolMsg = {
            role: 'tool',
            toolCallId: tc.id,
            toolName: tc.name,
            toolCategory: (tool && tool.category) || 'tool',
            toolArgs: parsedArgs,
            toolStatus: needsApproval ? 'awaiting_approval' : 'running',
            startedAt: Date.now(),
            durationMs: 0,
            content: '',
          };
          currentSession.messages.push(toolMsg);
          selectedTraceCallId = tc.id;
          if (uiHooks && uiHooks.render) uiHooks.render();

          if (!tool) {
            toolMsg.toolStatus = 'error';
            toolMsg.durationMs = 1;
            toolMsg.content = JSON.stringify({ error: `Unknown tool: ${tc.name}` });
            if (uiHooks && uiHooks.render) uiHooks.render();
            continue;
          }

          if (needsApproval) {
            const decision = await new Promise((resolve) => {
              pendingApprovalResolvers.set(tc.id, resolve);
              activeAbort.signal.addEventListener('abort', () => {
                if (pendingApprovalResolvers.has(tc.id)) {
                  pendingApprovalResolvers.delete(tc.id);
                  resolve('deny');
                }
              }, { once: true });
            });
            pendingApprovalResolvers.delete(tc.id);
            if (decision === 'session') sessionAutoApproveMutating = true;
            if (decision === 'deny') {
              toolMsg.toolStatus = 'error';
              toolMsg.durationMs = Math.max(1, Date.now() - toolMsg.startedAt);
              toolMsg.content = JSON.stringify({ error: 'User denied tool execution' });
              if (uiHooks && uiHooks.render) uiHooks.render();
              continue;
            }
            toolMsg.toolStatus = 'running';
            toolMsg.startedAt = Date.now();
            if (uiHooks && uiHooks.render) uiHooks.render();
          }

          let result;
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
                activeAbort.signal.addEventListener('abort', () => {
                  const fn = pendingQuestionResolvers.get(toolMsg.toolCallId);
                  if (fn) fn({ cancelled: true });
                }, { once: true });
                if (uiHooks && uiHooks.render) uiHooks.render();
              }),
            };
            result = await tool.run(parsedArgs, ctx);
            toolMsg.toolStatus = (result && result.error) ? 'error' : 'done';
            if (result && result.diff) toolMsg.diff = result.diff;
          } catch (e) {
            result = { error: (e && e.message) || String(e) };
            toolMsg.toolStatus = 'error';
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

  // ==================== 9. Wabo Harness Workbench UI ====================
  let winEl = null;
  let currentView = 'chat'; // 'chat' | 'providers' | 'skills'
  let editingProviderId = null;
  let presetFilter = '';
  let presetPanelOpen = false;
  let provTestResult = '';
  let goalsExpanded = true;
  let pluginCreatorOpen = false;
  let traceSearchQuery = '';
  const expandedFoldGroups = new Set();
  const questionDrafts = new Map();

  function waboLogoSvg() {
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4.5 8.5L8 17l4-8.5L16 17l3.5-8.5"/><path d="M4 19h16"/></svg>';
  }

  function waboIco(kind) {
    const p = (body) => `<svg class="wabo-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
    switch (kind) {
      case 'sidebar': return p('<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9 4v16"/>');
      case 'inspector': return p('<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M15 4v16"/>');
      case 'providers': return p('<path d="M4 7h10M18 7h2M4 17h2M10 17h10"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="17" r="2"/>');
      case 'skills': return p('<path d="M4 6.5A2.5 2.5 0 0 1 6.5 4H20v16H6.5A2.5 2.5 0 0 1 4 17.5z"/><path d="M4 17.5A2.5 2.5 0 0 1 6.5 15H20"/>');
      case 'newchat': return p('<path d="M12 5v14M5 12h14"/>');
      case 'back': return p('<path d="M15 18l-6-6 6-6"/>');
      case 'refresh': return p('<path d="M20 11a8 8 0 0 0-14.9-3M4 5v3h3M4 13a8 8 0 0 0 14.9 3M20 19v-3h-3"/>');
      case 'send': return p('<path d="M12 19V5M6 11l6-6 6 6"/>');
      case 'stop': return p('<rect x="7" y="7" width="10" height="10" rx="2"/>');
      case 'key': return p('<circle cx="8" cy="15" r="3"/><path d="M11 13l8-8M16 6l2 2M14 8l2 2"/>');
      case 'chevron': return p('<path d="M9 6l6 6-6 6"/>');
      case 'tool': return p('<path d="M14.5 6.5a3.5 3.5 0 0 0-4.9 4.9L4 17v3h3l5.6-5.6a3.5 3.5 0 0 0 4.9-4.9l-2.1 2.1-1.4-1.4-1.4-1.4 2.1-2.1z"/>');
      case 'terminal': return p('<path d="M4 17l6-5-6-5M12 19h8"/>');
      case 'file': return p('<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 16h6"/>');
      case 'goal': return p('<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="3.5"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2"/>');
      case 'brain': return p('<path d="M9.5 4a3.5 3.5 0 0 0-3.3 4.7A3.5 3.5 0 0 0 5 15.3 3.5 3.5 0 0 0 9.5 20h1V4zM14.5 4a3.5 3.5 0 0 1 3.3 4.7 3.5 3.5 0 0 1 1.2 6.6A3.5 3.5 0 0 1 14.5 20h-1V4z"/>');
      case 'plugin': return p('<path d="M12 3v4M8 7h8a2 2 0 0 1 2 2v3a6 6 0 0 1-6 6 6 6 0 0 1-6-6V9a2 2 0 0 1 2-2zM9 3v4M15 3v4M12 18v3"/>');
      case 'shield': return p('<path d="M12 3l7 3v6c0 4.5-3 7.8-7 9-4-1.2-7-4.5-7-9V6z"/>');
      case 'close': return p('<path d="M6 6l12 12M18 6L6 18"/>');
      default: return p('<circle cx="12" cy="12" r="7"/>');
    }
  }

  function toolIconByCategory(cat, name) {
    if (name === 'run_bash' || cat === 'shell') return waboIco('terminal');
    if (cat === 'vfs') return waboIco('file');
    if (cat === 'plugin' || cat === 'creator') return waboIco('plugin');
    if (name === 'manage_goals') return waboIco('goal');
    return waboIco('tool');
  }

  function open(opts) {
    ensureAgentsHome().then(() => refreshSessionsCache()).then(() => {
      if (winEl && currentView === 'chat') renderSessionRail();
    }).catch(() => {});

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
          <span class="wabo-telemetry-badges" data-wabo="telemetryBadges"></span>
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

    const w = Math.min(1040, Math.max(540, window.innerWidth - 110));
    const h = Math.min(700, Math.max(460, window.innerHeight - 96));
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: 'os-wabo',
        el: winEl,
        title: wt('appTitle'),
        platform: 'tool',
        width: w,
        height: h,
        minWidth: 460,
        minHeight: 380,
        x: Math.max(44, Math.round((window.innerWidth - w) / 2)),
        y: Math.max(18, Math.round((window.innerHeight - h - 50) / 2)),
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

    currentView = (opts && opts.view) ? opts.view : 'chat';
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
          if (currentView === 'chat') {
            renderChatMessages();
            renderTelemetry();
          }
        });
      },
      openSkillsView: () => { currentView = 'skills'; renderWindow(); },
      openProvidersView: () => { currentView = 'providers'; renderWindow(); },
    };
  }

  function renderTelemetry() {
    if (!winEl) return;
    const el = winEl.querySelector('[data-wabo="telemetryBadges"]');
    if (!el) return;
    const stats = getSessionStats(currentSession);
    if (stats.turns === 0 && stats.calls === 0) {
      el.innerHTML = '';
      return;
    }
    el.innerHTML = `
      <span class="wabo-stat-pill">${escHtml(wt('statTurns'))} <b>${stats.turns}</b></span>
      <span class="wabo-stat-pill">${escHtml(wt('statCalls'))} <b>${stats.calls}</b></span>
      ${stats.totalMs > 0 ? `<span class="wabo-stat-pill">${fmtDuration(stats.totalMs)}</span>` : ''}
    `;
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
    renderTelemetry();

    const modes = [
      { id: 'standard', label: wt('modeStandard'), tip: wt('modeStandardDesc') },
      { id: 'ptc', label: wt('modePTC'), tip: wt('modePTCDesc') },
      { id: 'minimal', label: wt('modeMinimal'), tip: wt('modeMinimalDesc') },
      { id: 'creator', label: wt('modeCreator'), tip: wt('modeCreatorDesc') },
    ];
    const allToolsCount = getAllTools().length;

    tb.innerHTML = `
      <div class="wabo-tb-left">
        <button type="button" class="wabo-tb-btn wabo-tb-icon ${harnessPrefs.sidebarOpen && currentView === 'chat' ? 'active' : ''}" data-wabo-act="toggleSidebar" title="${escHtml(wt('btnSessions'))}">${waboIco('sidebar')}</button>
        <div class="wabo-mode-seg" role="tablist" aria-label="Operating Mode">
          ${modes.map((m) => `
            <button type="button" class="wabo-mode-btn ${harnessPrefs.operatingMode === m.id ? 'active' : ''}" data-wabo-mode="${m.id}" title="${escHtml(m.tip)}">${escHtml(m.label)}</button>
          `).join('')}
        </div>
      </div>
      <div class="wabo-tb-actions">
        <button type="button" class="wabo-tb-btn ${currentView === 'chat' && harnessPrefs.inspectorOpen && harnessPrefs.inspectorTab === 'tools' ? 'active' : ''}" data-wabo-act="toolsDrawer">
          ${waboIco('plugin')}<span>${escHtml(wt('btnPlugins'))}</span><span class="wabo-mini-cnt">${allToolsCount}</span>
        </button>
        <button type="button" class="wabo-tb-btn ${currentView === 'chat' && harnessPrefs.inspectorOpen && harnessPrefs.inspectorTab === 'trace' ? 'active' : ''}" data-wabo-act="traceDrawer">
          ${waboIco('inspector')}<span>${escHtml(wt('btnTrace'))}</span>
        </button>
        <button type="button" class="wabo-tb-btn ${currentView === 'skills' ? 'active' : ''}" data-wabo-act="skills">${waboIco('skills')}<span>${escHtml(wt('btnSkills'))}</span></button>
        <button type="button" class="wabo-tb-btn ${currentView === 'providers' ? 'active' : ''}" data-wabo-act="providers">${waboIco('providers')}<span>${escHtml(wt('btnProviders'))}</span></button>
        <button type="button" class="wabo-tb-btn wabo-tb-new" data-wabo-act="newchat">${waboIco('newchat')}<span>${escHtml(wt('btnNewChat'))}</span></button>
      </div>
    `;

    tb.querySelector('[data-wabo-act="toggleSidebar"]').onclick = () => {
      if (currentView !== 'chat') currentView = 'chat';
      else harnessPrefs.sidebarOpen = !harnessPrefs.sidebarOpen;
      saveHarnessPrefs();
      renderWindow();
    };
    tb.querySelectorAll('[data-wabo-mode]').forEach((btn) => {
      btn.onclick = () => {
        harnessPrefs.operatingMode = btn.dataset.waboMode;
        currentSession.mode = harnessPrefs.operatingMode;
        saveHarnessPrefs();
        if (currentView !== 'chat') currentView = 'chat';
        renderWindow();
      };
    });
    tb.querySelector('[data-wabo-act="toolsDrawer"]').onclick = () => {
      currentView = 'chat';
      if (harnessPrefs.inspectorOpen && harnessPrefs.inspectorTab === 'tools') harnessPrefs.inspectorOpen = false;
      else { harnessPrefs.inspectorOpen = true; harnessPrefs.inspectorTab = 'tools'; }
      saveHarnessPrefs();
      renderWindow();
    };
    tb.querySelector('[data-wabo-act="traceDrawer"]').onclick = () => {
      currentView = 'chat';
      if (harnessPrefs.inspectorOpen && harnessPrefs.inspectorTab === 'trace') harnessPrefs.inspectorOpen = false;
      else { harnessPrefs.inspectorOpen = true; harnessPrefs.inspectorTab = 'trace'; }
      saveHarnessPrefs();
      renderWindow();
    };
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
    tb.querySelector('[data-wabo-act="newchat"]').onclick = () => {
      currentSession = makeBlankSession();
      expandedFoldGroups.clear();
      selectedTraceCallId = null;
      sessionAutoApproveMutating = false;
      currentView = 'chat';
      renderWindow();
    };
  }

  function renderSessionRail() {
    if (!winEl) return;
    const rail = winEl.querySelector('[data-wabo="sessionRail"]');
    if (!rail) return;

    const merged = [...cachedSessionsList];
    if (!merged.some((s) => s.id === currentSession.id)) {
      merged.unshift(currentSession);
    }
    const q = sessionSearchQuery.trim().toLowerCase();
    const filtered = q
      ? merged.filter((s) => String(s.title || s.id).toLowerCase().includes(q))
      : merged;

    rail.innerHTML = `
      <div class="wabo-rail-top">
        <input class="wabo-input wabo-rail-search" data-wabo="railSearch" value="${escHtml(sessionSearchQuery)}" placeholder="${escHtml(wt('sessionsSearchPh'))}" />
      </div>
      <div class="wabo-rail-list">
        ${filtered.length === 0 ? `<div class="wabo-empty">${escHtml(wt('sessionsEmpty'))}</div>` : filtered.map((s) => {
          const isCur = s.id === currentSession.id;
          const st = getSessionStats(isCur ? currentSession : s);
          const isRun = isCur && agentBusy;
          return `
            <div class="wabo-rail-item ${isCur ? 'active' : ''}" data-rail-sid="${escHtml(s.id)}">
              <span class="wabo-rail-dot ${isRun ? 'running' : (st.turns > 0 ? 'ready' : '')}"></span>
              <div class="wabo-rail-meta">
                <div class="wabo-rail-title">${escHtml((isCur ? currentSession.title : s.title) || 'New Session')}</div>
                <div class="wabo-rail-sub">${escHtml((s.mode || 'standard').toUpperCase())} · ${st.turns}T · ${st.calls}C</div>
              </div>
              ${!isCur ? `<button type="button" class="wabo-rail-del" data-rail-del="${escHtml(s.id)}" title="${escHtml(wt('provDelete'))}">×</button>` : ''}
            </div>
          `;
        }).join('')}
      </div>
    `;

    const searchInp = rail.querySelector('[data-wabo="railSearch"]');
    if (searchInp) {
      searchInp.oninput = (e) => {
        sessionSearchQuery = e.target.value;
        renderSessionRail();
        const again = winEl.querySelector('[data-wabo="railSearch"]');
        if (again) { again.focus(); again.setSelectionRange(again.value.length, again.value.length); }
      };
    }
    rail.querySelectorAll('[data-rail-sid]').forEach((row) => {
      row.onclick = (e) => {
        if (e.target.closest('[data-rail-del]')) return;
        if (agentBusy) return;
        const sid = row.dataset.railSid;
        if (sid === currentSession.id) return;
        const found = cachedSessionsList.find((x) => x.id === sid);
        if (found) {
          currentSession = found;
          if (!Array.isArray(currentSession.goals)) currentSession.goals = [];
          selectedTraceCallId = null;
          renderWindow();
        }
      };
    });
    rail.querySelectorAll('[data-rail-del]').forEach((btn) => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        const sid = btn.dataset.railDel;
        if (window.__wasmanyFS) await window.__wasmanyFS.osDelete(`${SESSIONS_DIR}/${sid}.json`);
        await refreshSessionsCache();
        renderSessionRail();
      };
    });
  }

  function renderGoalsHud() {
    if (!winEl) return;
    const hud = winEl.querySelector('[data-wabo="goalsHud"]');
    if (!hud) return;
    const goals = Array.isArray(currentSession.goals) ? currentSession.goals : [];
    const showHud = harnessPrefs.operatingMode === 'ptc' || goals.length > 0;
    if (!showHud) {
      hud.style.display = 'none';
      hud.innerHTML = '';
      return;
    }
    hud.style.display = 'flex';
    const doneCnt = goals.filter((g) => g.status === 'completed').length;
    const pct = goals.length ? Math.round((doneCnt / goals.length) * 100) : 0;

    hud.innerHTML = `
      <div class="wabo-goals-hdr">
        <button type="button" class="wabo-goals-toggle" data-wabo="toggleGoals">
          <span class="wabo-fold-caret">${goalsExpanded ? '▾' : '▸'}</span>
          ${waboIco('goal')}
          <span class="wabo-goals-lbl">${escHtml(wt('goalsTitle'))}</span>
          <span class="wabo-mini-cnt">${doneCnt}/${goals.length}</span>
        </button>
        <div class="wabo-goals-prog"><div class="wabo-goals-prog-fill" style="width:${pct}%"></div></div>
        ${goals.length > 0 ? `<button type="button" class="wabo-goals-clear" data-wabo="clearGoals" title="Clear">×</button>` : ''}
      </div>
      ${goalsExpanded ? `
        <div class="wabo-goals-body">
          ${goals.length === 0 ? `<div class="wabo-goals-empty">${escHtml(wt('goalsEmpty'))}</div>` : goals.map((g, idx) => `
            <button type="button" class="wabo-goal-row is-${escHtml(g.status || 'pending')}" data-goal-idx="${idx}">
              <span class="wabo-goal-check">${g.status === 'completed' ? '✓' : (g.status === 'in_progress' ? '●' : '○')}</span>
              <span class="wabo-goal-txt">${escHtml(g.title)}</span>
              <span class="wabo-goal-tag">${escHtml(g.status || 'pending')}</span>
            </button>
          `).join('')}
          <div class="wabo-goal-add-row">
            <input class="wabo-input wabo-goal-inp" data-wabo="addGoalInp" placeholder="${escHtml(wt('goalsAddPh'))}" />
            <button type="button" class="wabo-btn" data-wabo="addGoalBtn">+</button>
          </div>
        </div>
      ` : ''}
    `;

    hud.querySelector('[data-wabo="toggleGoals"]').onclick = () => {
      goalsExpanded = !goalsExpanded;
      renderGoalsHud();
    };
    const clr = hud.querySelector('[data-wabo="clearGoals"]');
    if (clr) {
      clr.onclick = () => {
        currentSession.goals = [];
        saveCurrentSession();
        renderGoalsHud();
      };
    }
    hud.querySelectorAll('[data-goal-idx]').forEach((row) => {
      row.onclick = () => {
        const g = currentSession.goals[Number(row.dataset.goalIdx)];
        if (!g) return;
        const order = ['pending', 'in_progress', 'completed'];
        g.status = order[(order.indexOf(g.status) + 1) % order.length];
        saveCurrentSession();
        renderGoalsHud();
      };
    });
    const addInp = hud.querySelector('[data-wabo="addGoalInp"]');
    const addBtn = hud.querySelector('[data-wabo="addGoalBtn"]');
    const doAddGoal = () => {
      const v = (addInp && addInp.value || '').trim();
      if (!v) return;
      if (!Array.isArray(currentSession.goals)) currentSession.goals = [];
      currentSession.goals.push({ id: 'g' + (currentSession.goals.length + 1), title: v, status: 'pending' });
      addInp.value = '';
      saveCurrentSession();
      renderGoalsHud();
    };
    if (addBtn) addBtn.onclick = doAddGoal;
    if (addInp) addInp.onkeydown = (e) => { if (e.key === 'Enter') { e.preventDefault(); doAddGoal(); } };
  }

  function renderInspectorDrawer() {
    if (!winEl) return;
    const drawer = winEl.querySelector('[data-wabo="inspectorDrawer"]');
    if (!drawer) return;
    if (!harnessPrefs.inspectorOpen) {
      drawer.style.display = 'none';
      drawer.innerHTML = '';
      return;
    }
    drawer.style.display = 'flex';

    const toolCalls = currentSession.messages.filter((m) => m.role === 'tool');
    const q = traceSearchQuery.trim().toLowerCase();
    const filteredCalls = q
      ? toolCalls.filter((m) => `${m.toolName} ${JSON.stringify(m.toolArgs || {})} ${m.content || ''}`.toLowerCase().includes(q))
      : toolCalls;

    let selected = toolCalls.find((m) => m.toolCallId === selectedTraceCallId) || filteredCalls[filteredCalls.length - 1] || null;
    if (selected) selectedTraceCallId = selected.toolCallId;

    const allTools = getAllTools();
    const disabledSet = new Set(harnessPrefs.disabledTools || []);

    let bodyHtml = '';
    if (harnessPrefs.inspectorTab === 'trace') {
      const selectedSchema = selected ? (getToolByName(selected.toolName)?.parameters || {}) : {};
      let prettyRes = '';
      if (selected && selected.content) {
        try { prettyRes = JSON.stringify(JSON.parse(selected.content), null, 2); }
        catch (_) { prettyRes = String(selected.content); }
      }
      const dTab = harnessPrefs.traceDetailTab || 'payload';
      bodyHtml = `
        <div class="wabo-insp-search-row">
          <input class="wabo-input" data-wabo="traceSearch" value="${escHtml(traceSearchQuery)}" placeholder="Search tool calls…" />
        </div>
        <div class="wabo-trace-call-list">
          ${filteredCalls.length === 0 ? `<div class="wabo-empty">${escHtml(wt('traceEmpty'))}</div>` : filteredCalls.map((tc, idx) => `
            <button type="button" class="wabo-trace-row ${selected && selected.toolCallId === tc.toolCallId ? 'active' : ''}" data-pick-trace="${escHtml(tc.toolCallId)}">
              <span class="wabo-trace-idx">#${idx + 1}</span>
              <span class="wabo-trace-fn">${escHtml(tc.toolName)}</span>
              <span class="wabo-trace-dur">${fmtDuration(tc.durationMs)}</span>
              <span class="wabo-fold-status ${tc.toolStatus === 'error' ? 'failed' : (tc.toolStatus === 'done' ? 'done' : 'running')}">${tc.toolStatus === 'error' ? '✕' : (tc.toolStatus === 'done' ? '✓' : '⋯')}</span>
            </button>
          `).join('')}
        </div>
        ${selected ? `
          <div class="wabo-trace-detail">
            <div class="wabo-trace-tabs">
              ${[
                ['summary', wt('tabSummary')],
                ['payload', wt('tabPayload')],
                ['result', wt('tabResult')],
                ['schema', wt('tabSchema')],
                ['timing', wt('tabTiming')],
              ].map(([id, lbl]) => `<button type="button" class="wabo-trace-tab ${dTab === id ? 'active' : ''}" data-trace-dtab="${id}">${escHtml(lbl)}</button>`).join('')}
            </div>
            <div class="wabo-trace-pane">
              ${dTab === 'summary' ? `
                <div class="wabo-kv"><span>Tool</span><code>${escHtml(selected.toolName)}</code></div>
                <div class="wabo-kv"><span>Status</span><b>${escHtml(selected.toolStatus)}</b></div>
                <div class="wabo-kv"><span>Duration</span><b>${fmtDuration(selected.durationMs)}</b></div>
                <div class="wabo-kv"><span>Payload Size</span><b>${JSON.stringify(selected.toolArgs || {}).length} B</b></div>
                <div class="wabo-kv"><span>Result Size</span><b>${(selected.content || '').length} B</b></div>
                ${selected.diff ? `<pre class="wabo-diff-pre">${escHtml(selected.diff.preview)}</pre>` : ''}
              ` : ''}
              ${dTab === 'payload' ? `<pre class="wabo-pre wabo-insp-pre"><code>${escHtml(JSON.stringify(selected.toolArgs || {}, null, 2))}</code></pre>` : ''}
              ${dTab === 'result' ? `<pre class="wabo-pre wabo-insp-pre"><code>${escHtml(prettyRes.slice(0, 8000))}</code></pre>` : ''}
              ${dTab === 'schema' ? `<pre class="wabo-pre wabo-insp-pre"><code>${escHtml(JSON.stringify(selectedSchema, null, 2))}</code></pre>` : ''}
              ${dTab === 'timing' ? `
                <div class="wabo-kv"><span>Started</span><b>${selected.startedAt ? new Date(selected.startedAt).toLocaleTimeString() : '—'}</b></div>
                <div class="wabo-kv"><span>Elapsed</span><b>${fmtDuration(selected.durationMs)}</b></div>
                <div class="wabo-timing-bar"><div class="wabo-timing-fill" style="width:${Math.min(100, Math.max(8, Math.round((selected.durationMs || 10) / 10)))}%"></div></div>
              ` : ''}
            </div>
          </div>
        ` : ''}
      `;
    } else {
      bodyHtml = `
        <div class="wabo-tools-hdr-bar">
          <span class="wabo-sec-lbl">${allTools.length - disabledSet.size}/${allTools.length} active</span>
          <button type="button" class="wabo-btn primary wabo-btn-xs" data-wabo="openPluginCreator">${escHtml(wt('pluginCreateBtn'))}</button>
        </div>
        ${pluginCreatorOpen ? `
          <div class="wabo-plugin-creator">
            <input class="wabo-input" id="waboNewPlugName" placeholder="plugin_name (e.g. tailnet_ping)" />
            <input class="wabo-input" id="waboNewPlugDesc" placeholder="Description (what this plugin does)" />
            <input class="wabo-input" id="waboNewPlugCmd" placeholder="Bash command (e.g. ls -la /Shared {{arg}})" />
            <div class="wabo-q-foot">
              <button type="button" class="wabo-btn ghost wabo-btn-xs" data-wabo="cancelPlug">Cancel</button>
              <button type="button" class="wabo-btn primary wabo-btn-xs" data-wabo="savePlug">Install Plugin</button>
            </div>
          </div>
        ` : ''}
        <div class="wabo-tools-list">
          ${allTools.map((t) => {
            const enabled = !disabledSet.has(t.name);
            return `
              <div class="wabo-tool-reg-card ${enabled ? '' : 'is-disabled'}">
                <div class="wabo-tool-reg-top">
                  <span class="wabo-tool-ico">${toolIconByCategory(t.category, t.name)}</span>
                  <code class="wabo-tool-reg-name">${escHtml(t.name)}</code>
                  ${t.isPlugin ? `<span class="wabo-plug-badge">PLUGIN</span>` : `<span class="wabo-cat-badge">${escHtml(t.category || 'core')}</span>`}
                  <input type="checkbox" class="wabo-tool-chk" data-toggle-tool="${escHtml(t.name)}" ${enabled ? 'checked' : ''} />
                </div>
                <div class="wabo-tool-reg-desc">${escHtml(t.description)}</div>
              </div>
            `;
          }).join('')}
        </div>
      `;
    }

    drawer.innerHTML = `
      <div class="wabo-insp-hdr">
        <div class="wabo-insp-tabs">
          <button type="button" class="wabo-insp-tab ${harnessPrefs.inspectorTab === 'trace' ? 'active' : ''}" data-insp-tab="trace">${escHtml(wt('tabTrace'))} (${toolCalls.length})</button>
          <button type="button" class="wabo-insp-tab ${harnessPrefs.inspectorTab === 'tools' ? 'active' : ''}" data-insp-tab="tools">${escHtml(wt('tabTools'))} (${allTools.length})</button>
        </div>
        <button type="button" class="wabo-insp-close" data-wabo="closeInspector" title="Close">${waboIco('close')}</button>
      </div>
      <div class="wabo-insp-body">${bodyHtml}</div>
    `;

    drawer.querySelector('[data-wabo="closeInspector"]').onclick = () => {
      harnessPrefs.inspectorOpen = false;
      saveHarnessPrefs();
      renderToolbar();
      renderInspectorDrawer();
    };
    drawer.querySelectorAll('[data-insp-tab]').forEach((b) => {
      b.onclick = () => {
        harnessPrefs.inspectorTab = b.dataset.inspTab;
        saveHarnessPrefs();
        renderToolbar();
        renderInspectorDrawer();
      };
    });
    const tsInp = drawer.querySelector('[data-wabo="traceSearch"]');
    if (tsInp) {
      tsInp.oninput = (e) => {
        traceSearchQuery = e.target.value;
        renderInspectorDrawer();
        const again = winEl.querySelector('[data-wabo="traceSearch"]');
        if (again) { again.focus(); again.setSelectionRange(again.value.length, again.value.length); }
      };
    }
    drawer.querySelectorAll('[data-pick-trace]').forEach((b) => {
      b.onclick = () => {
        selectedTraceCallId = b.dataset.pickTrace;
        renderInspectorDrawer();
      };
    });
    drawer.querySelectorAll('[data-trace-dtab]').forEach((b) => {
      b.onclick = () => {
        harnessPrefs.traceDetailTab = b.dataset.traceDtab;
        saveHarnessPrefs();
        renderInspectorDrawer();
      };
    });
    drawer.querySelectorAll('[data-toggle-tool]').forEach((chk) => {
      chk.onchange = () => {
        const tname = chk.dataset.toggleTool;
        const set = new Set(harnessPrefs.disabledTools || []);
        if (chk.checked) set.delete(tname);
        else set.add(tname);
        harnessPrefs.disabledTools = [...set];
        saveHarnessPrefs();
        renderInspectorDrawer();
      };
    });
    const openPlugBtn = drawer.querySelector('[data-wabo="openPluginCreator"]');
    if (openPlugBtn) openPlugBtn.onclick = () => { pluginCreatorOpen = !pluginCreatorOpen; renderInspectorDrawer(); };
    const cancelPlugBtn = drawer.querySelector('[data-wabo="cancelPlug"]');
    if (cancelPlugBtn) cancelPlugBtn.onclick = () => { pluginCreatorOpen = false; renderInspectorDrawer(); };
    const savePlugBtn = drawer.querySelector('[data-wabo="savePlug"]');
    if (savePlugBtn) {
      savePlugBtn.onclick = async () => {
        const name = (drawer.querySelector('#waboNewPlugName')?.value || '').trim();
        const description = (drawer.querySelector('#waboNewPlugDesc')?.value || '').trim();
        const commandTemplate = (drawer.querySelector('#waboNewPlugCmd')?.value || '').trim();
        if (!name || !commandTemplate) return;
        const reg = getToolByName('register_plugin');
        if (reg) await reg.run({ name, description: description || name, commandTemplate });
        pluginCreatorOpen = false;
        renderToolbar();
        renderInspectorDrawer();
      };
    }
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
        <div class="wabo-q-hdr"><span class="wabo-q-badge">?</span><span>Wabo Intervention</span></div>
        ${qsHtml}
        <div class="wabo-q-foot">
          <button type="button" class="wabo-btn ghost" data-q-skip="${escHtml(tcid)}">Skip</button>
          <button type="button" class="wabo-btn primary" data-q-submit="${escHtml(tcid)}">Submit</button>
        </div>
      </div>
    `;
  }

  function renderToolApprovalCardHtml(m) {
    const argPreview = JSON.stringify(m.toolArgs || {}, null, 2).slice(0, 360);
    return `
      <div class="wabo-approval-card">
        <div class="wabo-approval-hdr">
          ${waboIco('shield')}
          <span>${escHtml(wt('toolWait'))}: <code>${escHtml(m.toolName)}</code></span>
        </div>
        <pre class="wabo-pre"><code>${escHtml(argPreview)}</code></pre>
        <div class="wabo-q-foot">
          <button type="button" class="wabo-btn danger" data-approve-id="${escHtml(m.toolCallId)}" data-approve-act="deny">${escHtml(wt('denyTool'))}</button>
          <button type="button" class="wabo-btn" data-approve-id="${escHtml(m.toolCallId)}" data-approve-act="session">${escHtml(wt('approveSession'))}</button>
          <button type="button" class="wabo-btn primary" data-approve-id="${escHtml(m.toolCallId)}" data-approve-act="once">${escHtml(wt('approveOnce'))}</button>
        </div>
      </div>
    `;
  }

  function formatCompactToolArg(toolName, args) {
    if (!args || typeof args !== 'object') return '';
    if (args.command) return `$ ${String(args.command).slice(0, 68)}`;
    if (args.path) return `${args.op ? args.op + ' ' : ''}${args.path}`;
    if (args.query || args.url) return String(args.query || args.url).slice(0, 64);
    if (args.action) return `${args.action}${args.target ? ' ' + args.target : ''}${args.text ? ' "' + args.text + '"' : ''}`;
    if (args.op && Array.isArray(args.goals)) return `${args.op} (${args.goals.length} goals)`;
    const s = JSON.stringify(args);
    return s === '{}' ? '' : s.slice(0, 64);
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
    listEl.querySelectorAll('[data-inspect-call]').forEach((btn) => {
      btn.onclick = (e) => {
        e.stopPropagation();
        selectedTraceCallId = btn.dataset.inspectCall;
        harnessPrefs.inspectorOpen = true;
        harnessPrefs.inspectorTab = 'trace';
        saveHarnessPrefs();
        renderToolbar();
        renderInspectorDrawer();
      };
    });
    listEl.querySelectorAll('[data-approve-id]').forEach((btn) => {
      btn.onclick = () => {
        const fn = pendingApprovalResolvers.get(btn.dataset.approveId);
        if (fn) fn(btn.dataset.approveAct);
      };
    });
    listEl.querySelectorAll('[data-copy-code]').forEach((btn) => {
      btn.onclick = () => {
        const codeEl = btn.closest('.wabo-code-wrap')?.querySelector('code');
        if (!codeEl) return;
        navigator.clipboard?.writeText(codeEl.textContent || '').catch(() => {});
        btn.textContent = 'Copied ✓';
        setTimeout(() => { btn.textContent = 'Copy'; }, 1400);
      };
    });
    listEl.querySelectorAll('[data-copy-msg]').forEach((btn) => {
      btn.onclick = () => {
        const idx = Number(btn.dataset.copyMsg);
        const m = currentSession.messages[idx];
        if (m && m.content) {
          navigator.clipboard?.writeText(m.content).catch(() => {});
          btn.textContent = '✓';
          setTimeout(() => { btn.textContent = 'Copy'; }, 1200);
        }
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
    renderGoalsHud();

    if (currentSession.messages.length === 0) {
      listEl.innerHTML = `
        <div class="wabo-welcome">
          <div class="wabo-welcome-mark">${waboLogoSvg()}</div>
          <div class="wabo-welcome-title">${escHtml(wt('welcomeTitle'))}</div>
          <div class="wabo-welcome-desc">${escHtml(wt('welcomeDesc'))}</div>
          <div class="wabo-chips">
            <button class="wabo-chip" data-chip="debug">${waboIco('tool')}<span>${escHtml(wt('chipDebug'))}</span></button>
            <button class="wabo-chip" data-chip="os">${waboIco('terminal')}<span>${escHtml(wt('chipOS'))}</span></button>
            <button class="wabo-chip" data-chip="ptc">${waboIco('goal')}<span>${escHtml(wt('chipPTC'))}</span></button>
            <button class="wabo-chip" data-chip="creator">${waboIco('plugin')}<span>${escHtml(wt('chipCreator'))}</span></button>
          </div>
        </div>
      `;
      const chipActions = {
        debug: () => runAgentTurn('/debug', makeUIHooks()),
        os: () => runAgentTurn('@os @tailscale 请巡检当前 WasmAny OS 的运行态、窗口布局与 Tailscale 网络状态并输出精炼摘要。', makeUIHooks()),
        ptc: () => {
          harnessPrefs.operatingMode = 'ptc';
          currentSession.mode = 'ptc';
          saveHarnessPrefs();
          renderWindow();
          runAgentTurn('请先用 manage_goals 拆解 3 个校验步骤，然后在 ~/wabo-selftest 下测试 mkdir、文件写入与 flock -x 锁，完成后清理临时目录并逐项更新目标状态。', makeUIHooks());
        },
        creator: () => {
          harnessPrefs.operatingMode = 'creator';
          harnessPrefs.inspectorOpen = true;
          harnessPrefs.inspectorTab = 'tools';
          pluginCreatorOpen = true;
          saveHarnessPrefs();
          renderWindow();
        },
      };
      listEl.querySelectorAll('[data-chip]').forEach((btn) => {
        btn.onclick = () => { const fn = chipActions[btn.dataset.chip]; if (fn) fn(); };
      });
      return;
    }

    const htmlParts = [];
    const msgs = currentSession.messages;
    let i = 0;
    while (i < msgs.length) {
      const m = msgs[i];
      if (m.role === 'user') {
        const ctxBadges = Array.isArray(m.contexts) && m.contexts.length
          ? `<div class="wabo-user-ctx-row">${m.contexts.map((t) => `<span class="wabo-ctx-tag">${escHtml(t)}</span>`).join('')}</div>`
          : '';
        htmlParts.push(`<div class="wabo-msg wabo-msg-user">${ctxBadges}<div class="wabo-bubble wabo-bubble-user">${escHtml(m.content).replace(/\n/g, '<br/>')}</div></div>`);
        i++;
        continue;
      }
      if (m.role === 'tool' && m.toolStatus === 'awaiting_approval') {
        htmlParts.push(renderToolApprovalCardHtml(m));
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
          if (cur.role === 'tool' && cur.toolStatus !== 'awaiting_approval' && cur.toolName !== 'ask_question' && !cur.questionData) {
            groupItems.push(cur);
            i++;
          } else if (cur.role === 'assistant' && !cur.content && !cur.streaming && cur.toolCalls && cur.toolCalls.length > 0) {
            if (cur.thinking) groupItems.push({ role: 'thought', content: cur.thinking, durationMs: cur.thinkDurationMs });
            i++;
          } else {
            break;
          }
        }
        const foldKey = `fg-${groupStart}-${groupItems[0].toolCallId || groupStart}`;
        const tools = groupItems.filter((x) => x.role === 'tool');
        const hasRunning = tools.some((x) => x.toolStatus === 'running');
        const hasFailed = tools.some((x) => x.toolStatus === 'error');
        // Default-expand single or active tool trajectories in Harness style unless user folded
        const expanded = expandedFoldGroups.has(foldKey) || tools.length <= 3 || hasRunning || hasFailed;
        const totalMs = tools.reduce((acc, x) => acc + (x.durationMs || 0), 0);
        const leadTxt = hasRunning ? wt('runningTool') : `${tools.length} tool call${tools.length > 1 ? 's' : ''}`;
        const detailTxt = tools.map((t) => t.toolName).slice(0, 3).join(' → ') + (tools.length > 3 ? ' …' : '');
        const statusCls = hasFailed ? 'failed' : (hasRunning ? 'running' : 'done');
        const statusGlyph = hasFailed ? '✕' : (hasRunning ? '⋯' : '✓');

        const innerHtml = expanded ? `
          <div class="wabo-traj-list">
            ${groupItems.map((it) => {
              if (it.role === 'thought') {
                return `<div class="wabo-fold-thought">${waboIco('brain')}<span>${escHtml(it.content).slice(0, 420)}</span></div>`;
              }
              const bCls = it.toolStatus === 'error' ? 'err' : (it.toolStatus === 'done' ? 'ok' : 'run');
              const compactArg = formatCompactToolArg(it.toolName, it.toolArgs);
              const diffChip = it.diff && (it.diff.added || it.diff.removed)
                ? `<span class="wabo-diff-chip"><b class="add">+${it.diff.added}</b> <b class="rem">−${it.diff.removed}</b></span>`
                : '';
              return `
                <div class="wabo-traj-row" data-inspect-call="${escHtml(it.toolCallId)}">
                  <span class="wabo-traj-pill">TOOL</span>
                  <span class="wabo-tool-ico">${toolIconByCategory(it.toolCategory, it.toolName)}</span>
                  <code class="wabo-traj-name">${escHtml(it.toolName || 'tool')}</code>
                  <span class="wabo-traj-arg">${escHtml(compactArg)}</span>
                  ${diffChip}
                  <span class="wabo-traj-time">${it.durationMs ? fmtDuration(it.durationMs) : ''}</span>
                  <span class="wabo-tool-badge ${bCls}">${it.toolStatus === 'error' ? '✕' : (it.toolStatus === 'done' ? '✓' : '⋯')}</span>
                </div>
                ${it.diff && it.diff.preview ? `<pre class="wabo-diff-pre">${escHtml(it.diff.preview)}</pre>` : ''}
              `;
            }).join('')}
          </div>
        ` : '';

        htmlParts.push(`
          <div class="wabo-fold-group ${expanded ? 'expanded' : ''}" data-fold-key="${escHtml(foldKey)}">
            <button type="button" class="wabo-fold-toggle" data-fold-toggle="${escHtml(foldKey)}" aria-expanded="${expanded ? 'true' : 'false'}">
              <span class="wabo-fold-caret">${expanded ? '▾' : '▸'}</span>
              <span class="wabo-fold-lead">${escHtml(leadTxt)}</span>
              <span class="wabo-fold-detail">${escHtml(detailTxt)}</span>
              ${totalMs > 0 ? `<span class="wabo-traj-time">${fmtDuration(totalMs)}</span>` : ''}
              <span class="wabo-fold-status ${statusCls}">${statusGlyph}</span>
            </button>
            ${innerHtml}
          </div>
        `);
        continue;
      }

      const thinkLabel = m.streaming && !m.content
        ? wt('thinking')
        : `${wt('thoughtDone')} ${fmtDuration(m.thinkDurationMs || 800)}`;
      const thinkHtml = m.thinking
        ? `
          <details class="wabo-think" ${m.streaming && !m.content ? 'open' : ''}>
            <summary>${waboIco('brain')}<span>${escHtml(thinkLabel)}</span></summary>
            <div class="wabo-think-body">${escHtml(m.thinking).replace(/\n/g, '<br/>')}</div>
          </details>
        `
        : '';
      const bodyHtml = m.content
        ? renderMarkdown(m.content)
        : (m.streaming && !m.thinking ? `<span class="wabo-typing">${escHtml(wt('thinking'))}</span>` : '');
      if (thinkHtml || bodyHtml) {
        const footerAct = (!m.streaming && m.content)
          ? `<div class="wabo-msg-actions"><button type="button" class="wabo-msg-act-btn" data-copy-msg="${i}">Copy</button>${m.durationMs ? `<span>${fmtDuration(m.durationMs)}</span>` : ''}</div>`
          : '';
        htmlParts.push(`<div class="wabo-msg wabo-msg-ai"><div class="wabo-bubble wabo-bubble-ai">${thinkHtml}${bodyHtml}</div>${footerAct}</div>`);
      }
      i++;
    }
    listEl.innerHTML = htmlParts.join('');
    bindChatMessageEvents(listEl);
    listEl.scrollTop = listEl.scrollHeight;
  }

  function renderContextChipsBar(container) {
    if (!container) return;
    container.innerHTML = `
      ${attachedContexts.map((id) => {
        const cp = CONTEXT_PROVIDERS.find((x) => x.id === id);
        return cp ? `<span class="wabo-ctx-pill">${escHtml(cp.tag)}<button type="button" data-rm-ctx="${escHtml(id)}">×</button></span>` : '';
      }).join('')}
      <button type="button" class="wabo-ctx-add-btn" data-wabo="ctxMenuBtn">${escHtml(wt('ctxAdd'))}</button>
    `;
    container.querySelectorAll('[data-rm-ctx]').forEach((b) => {
      b.onclick = () => {
        attachedContexts = attachedContexts.filter((x) => x !== b.dataset.rmCtx);
        renderContextChipsBar(container);
      };
    });
    const menuBtn = container.querySelector('[data-wabo="ctxMenuBtn"]');
    if (menuBtn) {
      menuBtn.onclick = () => {
        const pop = winEl && winEl.querySelector('[data-wabo="ctxPop"]');
        if (!pop) return;
        if (pop.style.display === 'flex') { pop.style.display = 'none'; return; }
        pop.innerHTML = CONTEXT_PROVIDERS.map((cp) => `
          <button type="button" class="wabo-slash-item" data-pick-ctx="${escHtml(cp.id)}">
            <span class="wabo-slash-cmd">${escHtml(cp.tag)}</span>
            <span class="wabo-slash-desc">${escHtml(cp.label)} — ${escHtml(cp.desc)}</span>
          </button>
        `).join('');
        pop.style.display = 'flex';
        pop.querySelectorAll('[data-pick-ctx]').forEach((item) => {
          item.onclick = () => {
            const cid = item.dataset.pickCtx;
            if (!attachedContexts.includes(cid)) attachedContexts.push(cid);
            pop.style.display = 'none';
            renderContextChipsBar(container);
          };
        });
      };
    }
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
      <div class="wabo-workbench">
        <aside class="wabo-rail" data-wabo="sessionRail" style="${harnessPrefs.sidebarOpen ? '' : 'display:none;'}"></aside>
        <section class="wabo-stage">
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
          <div class="wabo-goals-hud" data-wabo="goalsHud" style="display:none;"></div>
          <div class="wabo-msg-list" data-wabo="msgList"></div>
          <div class="wabo-composer">
            <div class="wabo-slash-pop" data-wabo="slashPop" style="display:none;"></div>
            <div class="wabo-slash-pop" data-wabo="ctxPop" style="display:none;"></div>
            <div class="wabo-composer-box">
              <div class="wabo-ctx-bar" data-wabo="ctxBar"></div>
              <textarea class="wabo-composer-input" data-wabo="promptInput" rows="1" placeholder="${escHtml(wt('inputPh'))}"></textarea>
              <div class="wabo-composer-footer">
                <div class="wabo-composer-meta">
                  <button type="button" class="wabo-composer-icon-btn" data-wabo="slashBtn" title="Slash Commands">/</button>
                  <select class="wabo-sel wabo-sel-compact" data-wabo-act="selProv" title="Provider">${provOpts}</select>
                  <select class="wabo-sel wabo-sel-compact" data-wabo-act="selModel" title="Model">${modelOpts}</select>
                  <select class="wabo-sel wabo-sel-compact wabo-perm-sel" data-wabo-act="selPerm" title="Permission Policy">
                    <option value="auto" ${harnessPrefs.permissionMode === 'auto' ? 'selected' : ''}>⚡ ${escHtml(wt('permAuto'))}</option>
                    <option value="ask" ${harnessPrefs.permissionMode === 'ask' ? 'selected' : ''}>🛡 ${escHtml(wt('permAsk'))}</option>
                    <option value="readonly" ${harnessPrefs.permissionMode === 'readonly' ? 'selected' : ''}>👁 ${escHtml(wt('permRead'))}</option>
                  </select>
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
        </section>
        <aside class="wabo-inspector" data-wabo="inspectorDrawer" style="${harnessPrefs.inspectorOpen ? '' : 'display:none;'}"></aside>
      </div>
    `;

    renderSessionRail();
    renderContextChipsBar(body.querySelector('[data-wabo="ctxBar"]'));
    renderInspectorDrawer();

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
    body.querySelector('[data-wabo-act="selPerm"]').onchange = (e) => {
      harnessPrefs.permissionMode = e.target.value;
      sessionAutoApproveMutating = false;
      saveHarnessPrefs();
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
    const ctxPop = body.querySelector('[data-wabo="ctxPop"]');
    const slashBtn = body.querySelector('[data-wabo="slashBtn"]');
    const autoResize = () => {
      ta.style.height = 'auto';
      ta.style.height = Math.min(150, Math.max(38, ta.scrollHeight)) + 'px';
    };

    const updateAutocompletes = () => {
      const v = ta.value;
      if (v.startsWith('/') && !v.includes(' ')) {
        ctxPop.style.display = 'none';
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
            const picked = b.dataset.pickSlash;
            slashPop.style.display = 'none';
            if (picked === '/mode' || picked === '/goal') {
              ta.value = picked + ' ';
              ta.focus();
            } else {
              ta.value = picked;
              doSend();
            }
          };
        });
        return;
      }
      slashPop.style.display = 'none';
      const atMatch = /(?:^|\s)@([a-z]*)$/i.exec(v);
      if (atMatch) {
        const q = atMatch[1].toLowerCase();
        const hits = CONTEXT_PROVIDERS.filter((cp) => cp.id.startsWith(q));
        if (!hits.length) { ctxPop.style.display = 'none'; return; }
        ctxPop.innerHTML = hits.map((cp) => `
          <button type="button" class="wabo-slash-item" data-pick-inline-ctx="${escHtml(cp.id)}">
            <span class="wabo-slash-cmd">${escHtml(cp.tag)}</span>
            <span class="wabo-slash-desc">${escHtml(cp.label)} — ${escHtml(cp.desc)}</span>
          </button>
        `).join('');
        ctxPop.style.display = 'flex';
        ctxPop.querySelectorAll('[data-pick-inline-ctx]').forEach((b) => {
          b.onclick = () => {
            const cid = b.dataset.pickInlineCtx;
            if (!attachedContexts.includes(cid)) attachedContexts.push(cid);
            ta.value = v.replace(/@([a-z]*)$/i, '').trimEnd() + (v.trim() ? ' ' : '');
            ctxPop.style.display = 'none';
            renderContextChipsBar(body.querySelector('[data-wabo="ctxBar"]'));
            ta.focus();
          };
        });
      } else {
        ctxPop.style.display = 'none';
      }
    };

    slashBtn.onclick = () => {
      if (slashPop.style.display === 'flex') { slashPop.style.display = 'none'; return; }
      ta.value = '/';
      ta.focus();
      updateAutocompletes();
    };
    ta.addEventListener('input', () => { autoResize(); updateAutocompletes(); });

    let imeComposing = false;
    ta.addEventListener('compositionstart', () => { imeComposing = true; });
    ta.addEventListener('compositionend', () => { imeComposing = false; });
    const doSend = () => {
      if (agentBusy) return;
      const val = ta.value.trim();
      if (!val) return;
      ta.value = '';
      slashPop.style.display = 'none';
      ctxPop.style.display = 'none';
      autoResize();
      runAgentTurn(val, makeUIHooks());
    };
    ta.onkeydown = (e) => {
      if (e.isComposing || e.keyCode === 229 || imeComposing) return;
      if (e.key === 'Escape') { slashPop.style.display = 'none'; ctxPop.style.display = 'none'; return; }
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
        <span class="wabo-pane-title">${escHtml(wt('provTitle'))}</span>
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
    if (toggleEl) toggleEl.onclick = () => { presetPanelOpen = !presetPanelOpen; renderProvidersView(body); };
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
      const gv = (sel, fallback) => { const el = body.querySelector(sel); return el ? el.value : fallback; };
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
      saveBtn.onclick = () => { readFormInto(editing); saveProviderStore(); provTestResult = '✓ Saved.'; renderProvidersView(body); };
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
          const payload = { model: editing.models[0], max_tokens: 8, messages: [{ role: 'user', content: 'ping' }] };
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
    await reloadDynamicPlugins();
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
        <div class="wabo-sec-lbl">${escHtml(wt('pluginsListTitle'))} · ${dynamicPlugins.length}</div>
        ${dynamicPlugins.length ? dynamicPlugins.map((pl) => `
          <div class="wabo-skill-card">
            <div class="wabo-skill-hdr">
              <div class="wabo-skill-info">
                <strong class="wabo-skill-name">${waboIco('plugin')}<span>${escHtml(pl.name)}</span></strong>
                <span class="wabo-skill-path">${escHtml(pl.commandTemplate)}</span>
              </div>
              <button class="wabo-btn" data-edit-file="${escHtml(pl.path)}">${escHtml(wt('skillsEditBtn'))}</button>
            </div>
            <div class="wabo-skill-desc">${escHtml(pl.description)}</div>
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
        if (bytes) fsApi.openFileViewer({ name: p.split('/').pop(), path: p, bytes, scope: { type: 'shared', path: p } });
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
    else renderChatView(body);
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => { if (winEl) renderWindow(); });
  }

  setTimeout(() => { ensureAgentsHome().then(() => refreshSessionsCache()).catch(() => {}); }, 200);

  window.__wasmanyAgent = {
    name: 'Wabo',
    open,
    debugInstance: (instanceId) => open({ prompt: `/debug ${instanceId || ''}`.trim() }),
    runPrompt: (text) => {
      if (!winEl) open({});
      return runAgentTurn(text, makeUIHooks());
    },
    getMode: () => harnessPrefs.operatingMode,
    setMode: (m) => {
      if (['standard', 'ptc', 'minimal', 'creator'].includes(m)) {
        harnessPrefs.operatingMode = m;
        currentSession.mode = m;
        saveHarnessPrefs();
        if (winEl) renderWindow();
      }
    },
    getPermissionMode: () => harnessPrefs.permissionMode,
    setPermissionMode: (p) => {
      if (['auto', 'ask', 'readonly'].includes(p)) {
        harnessPrefs.permissionMode = p;
        saveHarnessPrefs();
        if (winEl) renderWindow();
      }
    },
    getGoals: () => JSON.parse(JSON.stringify(currentSession.goals || [])),
    setGoals: (goals) => {
      currentSession.goals = Array.isArray(goals) ? goals : [];
      if (winEl) renderWindow();
    },
    attachContext: (id) => {
      if (CONTEXT_PROVIDERS.some((x) => x.id === id) && !attachedContexts.includes(id)) {
        attachedContexts.push(id);
        if (winEl) renderWindow();
      }
    },
    openInspector: (tab = 'trace', callId = null) => {
      harnessPrefs.inspectorOpen = true;
      harnessPrefs.inspectorTab = tab;
      if (callId) selectedTraceCallId = callId;
      saveHarnessPrefs();
      if (winEl) renderWindow();
    },
    getCurrentSession: () => currentSession,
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
    listTools: () => getAllTools().map((t) => ({ name: t.name, category: t.category, mutating: !!t.mutating, description: t.description })),
    executeTool: async (name, args) => {
      const t = getToolByName(name);
      if (!t) throw new Error('Unknown tool: ' + name);
      return await t.run(args || {});
    },
  };
})();
