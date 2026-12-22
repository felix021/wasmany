// WasmAny Browser OS — Built-in Multi-Window & Multi-Tab Web Browser
(function () {
  'use strict';

  const BR_I18N = {
    zh: {
      appTitle: '浏览器',
      newTab: '新标签页',
      newTabTitle: '新建标签页',
      newWinTitle: '新建浏览器窗口',
      back: '后退',
      forward: '前进',
      reload: '刷新',
      home: '主页',
      more: '更多操作',
      addrPh: '输入网址（支持 https://、域名、100.x Tailnet IP）或搜索词…',
      modeRelay: '代理',
      modeDirect: '直连',
      modeRelayTitle: '通过 wasmany-server /api/fetch 中继（绕过 X-Frame-Options，支持 Tailnet 内网）',
      modeDirectTitle: '浏览器 iframe 直接加载（无需后端）',
      menuReload: '↻ 刷新当前页',
      menuCopy: '📋 拷贝地址',
      menuNewWin: '🪟 新建浏览器窗口',
      menuOpenHost: '↗ 在宿主浏览器中打开',
      copied: '✓ 已拷贝地址',
      loading: '正在加载页面…',
      welcomeTitle: 'WasmAny OS 内置浏览器',
      welcomeSub: '支持多窗口与多标签页浏览；连接自建后端与 Tailscale 后，可直接访问 Tailnet 内网服务（100.x.y.z / *.ts.net）。',
      searchBtn: '前往 / 搜索',
      quickLinks: '快捷入口',
      errTitle: '无法在内嵌视图中加载此页面',
      errHint: '目标站点禁止被 iframe 嵌入（X-Frame-Options / CSP）。可连接网络后端使用中继模式，或在外部浏览器新标签页打开。',
      errNoBackendFrame: '未开启网络后端，目标站点禁止 iframe 直接嵌入。建议直接从外部浏览器标签页打开，或先配置自建网络后端启用中继模式。',
      btnConfigBackend: '⚙ 配置网络后端',
      btnSwitchRelay: '切换代理重试',
      btnSwitchDirect: '切换直连重试',
      btnOpenHost: '↗ 在外部浏览器打开',
    },
    en: {
      appTitle: 'Browser',
      newTab: 'New Tab',
      newTabTitle: 'New Tab',
      newWinTitle: 'New Browser Window',
      back: 'Back',
      forward: 'Forward',
      reload: 'Reload',
      home: 'Home',
      more: 'More Actions',
      addrPh: 'Enter URL (https://, domain, 100.x Tailnet IP) or search…',
      modeRelay: 'Relay',
      modeDirect: 'Direct',
      modeRelayTitle: 'Load via wasmany-server /api/fetch (bypasses X-Frame-Options & routes Tailnet)',
      modeDirectTitle: 'Load directly in iframe (no backend needed)',
      menuReload: '↻ Reload Page',
      menuCopy: '📋 Copy URL',
      menuNewWin: '🪟 New Browser Window',
      menuOpenHost: '↗ Open in Host Browser',
      copied: '✓ URL Copied',
      loading: 'Loading page…',
      welcomeTitle: 'WasmAny OS Browser',
      welcomeSub: 'Multi-window, multi-tab browser. Connect a self-hosted backend and Tailscale to browse private Tailnet services (100.x.y.z / *.ts.net).',
      searchBtn: 'Go / Search',
      quickLinks: 'Quick Links',
      errTitle: 'Could not load page in embedded view',
      errHint: 'This site blocks iframe embedding (X-Frame-Options / CSP). Connect a backend for Relay mode, or open it in an external browser tab.',
      errNoBackendFrame: 'No network backend is active, and this site blocks direct iframe embedding. Open it in an external browser tab or configure a self-hosted backend.',
      btnConfigBackend: '⚙ Configure Backend',
      btnSwitchRelay: 'Retry via Relay',
      btnSwitchDirect: 'Retry Direct',
      btnOpenHost: '↗ Open in External Tab',
    },
    fr: {
      appTitle: 'Navigateur',
      newTab: 'Nouvel onglet',
      newTabTitle: 'Nouvel onglet',
      newWinTitle: 'Nouvelle fenêtre navigateur',
      back: 'Précédent',
      forward: 'Suivant',
      reload: 'Recharger',
      home: 'Accueil',
      more: 'Plus d’actions',
      addrPh: 'Entrez une URL (https://, domaine, IP Tailnet 100.x) ou recherchez…',
      modeRelay: 'Relais',
      modeDirect: 'Direct',
      modeRelayTitle: 'Charger via wasmany-server /api/fetch (contourne X-Frame-Options & route Tailnet)',
      modeDirectTitle: 'Charger directement dans l’iframe (sans serveur)',
      menuReload: '↻ Recharger la page',
      menuCopy: '📋 Copier l’URL',
      menuNewWin: '🪟 Nouvelle fenêtre',
      menuOpenHost: '↗ Ouvrir dans le navigateur hôte',
      copied: '✓ URL copiée',
      loading: 'Chargement…',
      welcomeTitle: 'Navigateur WasmAny OS',
      welcomeSub: 'Navigateur multi-fenêtres et multi-onglets. Connectez wasmany-server et Tailscale pour accéder aux services Tailnet.',
      searchBtn: 'Aller / Chercher',
      quickLinks: 'Liens rapides',
      errTitle: 'Impossible de charger la page',
      errHint: 'Le site bloque peut-être l’iframe (X-Frame-Options) ou nécessite un serveur relais.',
      errNoBackendFrame: 'Aucun backend réseau actif et ce site bloque les iframes directes. Ouvrez-le dans un onglet externe ou configurez un backend.',
      btnConfigBackend: '⚙ Configurer le backend',
      btnSwitchRelay: 'Réessayer en relais',
      btnSwitchDirect: 'Réessayer en direct',
      btnOpenHost: '↗ Ouvrir dans un onglet externe',
    },
    es: {
      appTitle: 'Navegador',
      newTab: 'Nueva pestaña',
      newTabTitle: 'Nueva pestaña',
      newWinTitle: 'Nueva ventana del navegador',
      back: 'Atrás',
      forward: 'Adelante',
      reload: 'Recargar',
      home: 'Inicio',
      more: 'Más acciones',
      addrPh: 'Introduce URL (https://, dominio, IP Tailnet 100.x) o busca…',
      modeRelay: 'Relay',
      modeDirect: 'Directo',
      modeRelayTitle: 'Cargar mediante wasmany-server /api/fetch (omite X-Frame-Options y enruta Tailnet)',
      modeDirectTitle: 'Cargar directamente en iframe (sin backend)',
      menuReload: '↻ Recargar página',
      menuCopy: '📋 Copiar URL',
      menuNewWin: '🪟 Nueva ventana',
      menuOpenHost: '↗ Abrir en navegador principal',
      copied: '✓ URL copiada',
      loading: 'Cargando…',
      welcomeTitle: 'Navegador WasmAny OS',
      welcomeSub: 'Navegador multiventana con pestañas. Conecta un backend y Tailscale para navegar por servicios privados Tailnet.',
      searchBtn: 'Ir / Buscar',
      quickLinks: 'Accesos rápidos',
      errTitle: 'No se pudo cargar la página',
      errHint: 'El sitio puede bloquear iframes (X-Frame-Options) o requerir un backend conectado.',
      errNoBackendFrame: 'No hay un backend de red activo y este sitio bloquea iframes directos. Ábrelo en una pestaña externa o configura un backend.',
      btnConfigBackend: '⚙ Configurar backend',
      btnSwitchRelay: 'Reintentar con Relay',
      btnSwitchDirect: 'Reintentar Directo',
      btnOpenHost: '↗ Abrir en pestaña externa',
    },
    ru: {
      appTitle: 'Браузер',
      newTab: 'Новая вкладка',
      newTabTitle: 'Новая вкладка',
      newWinTitle: 'Новое окно браузера',
      back: 'Назад',
      forward: 'Вперёд',
      reload: 'Обновить',
      home: 'Домой',
      more: 'Ещё',
      addrPh: 'Введите URL (https://, домен, Tailnet IP 100.x) или запрос…',
      modeRelay: 'Реле',
      modeDirect: 'Прямой',
      modeRelayTitle: 'Через wasmany-server /api/fetch (обход X-Frame-Options и доступ к Tailnet)',
      modeDirectTitle: 'Напрямую в iframe (без бэкенда)',
      menuReload: '↻ Обновить страницу',
      menuCopy: '📋 Копировать URL',
      menuNewWin: '🪟 Новое окно',
      menuOpenHost: '↗ Открыть в браузере ОС',
      copied: '✓ URL скопирован',
      loading: 'Загрузка…',
      welcomeTitle: 'Браузер WasmAny OS',
      welcomeSub: 'Многооконный браузер с вкладками. Подключите wasmany-server и Tailscale для доступа к сервисам Tailnet.',
      searchBtn: 'Перейти / Поиск',
      quickLinks: 'Быстрые ссылки',
      errTitle: 'Не удалось загрузить страницу',
      errHint: 'Сайт запрещает встраивание в iframe (X-Frame-Options) или требуется бэкенд.',
      errNoBackendFrame: 'Сетевой бэкенд не подключён, а сайт блокирует прямой iframe. Откройте во внешней вкладке или настройте бэкенд.',
      btnConfigBackend: '⚙ Настроить бэкенд',
      btnSwitchRelay: 'Повторить через реле',
      btnSwitchDirect: 'Повторить напрямую',
      btnOpenHost: '↗ Открыть во внешней вкладке',
    },
  };

  const bt = (k) => {
    const l = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'zh';
    return (BR_I18N[l] || BR_I18N.en)[k] || k;
  };

  function esc(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function hasBackend() {
    return Boolean(window.__wasmanyStudio && typeof window.__wasmanyStudio.apiURL === 'function' && window.__wasmanyStudio.apiURL('/api/fetch'));
  }

  function proxyFetchURL(u) {
    if (!window.__wasmanyStudio || typeof window.__wasmanyStudio.apiURL !== 'function') return '';
    const base = window.__wasmanyStudio.apiURL('/api/fetch');
    if (!base) return '';
    return base + '?url=' + encodeURIComponent(u);
  }

  function authHeaders() {
    if (window.__wasmanyStudio && typeof window.__wasmanyStudio.authHeaders === 'function') {
      return window.__wasmanyStudio.authHeaders();
    }
    return {};
  }

  function normalizeAddress(raw) {
    const s = String(raw || '').trim();
    if (!s || s === 'about:newtab' || s === 'about:blank') return 'about:newtab';
    if (/^https?:\/\//i.test(s)) return s;
    // Domain, localhost, or IPv4(:port)
    if (!/\s/.test(s) && (/^(localhost|\d{1,3}(\.\d{1,3}){3})(:\d+)?(\/.*)?$/i.test(s) || /^[a-z0-9-]+(\.[a-z0-9-]+)+(:\d+)?(\/.*)?$/i.test(s))) {
      const proto = /^(localhost|127\.|10\.|192\.168\.|100\.)/i.test(s) ? 'http://' : 'https://';
      return proto + s;
    }
    return 'https://duckduckgo.com/?q=' + encodeURIComponent(s);
  }

  const KNOWN_FRAME_BLOCKED_HOSTS = [
    'github.com', 'gist.github.com', 'gitlab.com',
    'google.com', 'www.google.com', 'youtube.com', 'www.youtube.com',
    'x.com', 'twitter.com', 'reddit.com', 'www.reddit.com',
    'notion.so', 'www.notion.so', 'figma.com', 'www.figma.com',
    'tailscale.com', 'login.tailscale.com', 'stackoverflow.com',
    'apple.com', 'www.apple.com', 'developer.apple.com',
  ];

  function isKnownFrameBlockedHost(url) {
    try {
      const h = new URL(url).hostname.toLowerCase();
      return KNOWN_FRAME_BLOCKED_HOSTS.some((d) => h === d || h.endsWith('.' + d));
    } catch (_) {
      return false;
    }
  }

  function hostLabel(url) {
    if (!url || url === 'about:newtab') return bt('newTab');
    try { return new URL(url).hostname || url; } catch (_) { return url; }
  }

  function buildRelayedHTML(html, baseUrl, winId, tabId) {
    const mode = window.__wasmanyTheme ? window.__wasmanyTheme.getTheme() : 'dark';
    const baseTag = `<base href="${esc(baseUrl)}" target="_self">`;
    const shim = `<meta name="color-scheme" content="${mode}"><script>(function(){
      var W=${JSON.stringify(winId)}, T=${JSON.stringify(tabId)}, B=${JSON.stringify(baseUrl)}, NativeURL=window.URL;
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
        var origPush=window.history.pushState,origRep=window.history.replaceState,vState=null,useVState=false;
        var origStateDesc=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(window.history)||{},'state')||Object.getOwnPropertyDescriptor(window.history,'state');
        if(typeof origPush==='function')window.history.pushState=function(st,ti,u){vState=st;try{return origPush.call(this,st,ti,u);}catch(_){useVState=true;}};
        if(typeof origRep==='function')window.history.replaceState=function(st,ti,u){vState=st;try{return origRep.call(this,st,ti,u);}catch(_){useVState=true;}};
        try{Object.defineProperty(window.history,'state',{configurable:true,get:function(){if(useVState)return vState;if(origStateDesc&&typeof origStateDesc.get==='function'){try{return origStateDesc.get.call(this);}catch(_){useVState=true;return vState;}}return vState;}});}catch(__){}
      }
      function nav(u, nt){ try { var abs=new NativeURL(u, B).href; parent.postMessage({__wasmanyBrowserNav:{winId:W,tabId:T,url:abs,newTab:!!nt}}, '*'); } catch(e){} }
      document.addEventListener('click', function(e){
        var a = e.target && e.target.closest ? e.target.closest('a[href]') : null;
        if (!a) return;
        var h = a.getAttribute('href') || '';
        if (!h || h.startsWith('#') || /^javascript:/i.test(h)) return;
        e.preventDefault();
        nav(h, a.target === '_blank' || e.metaKey || e.ctrlKey);
      }, true);
      window.open = function(u){ if (u) nav(u, true); return null; };
    })();</script>`;
    const inject = baseTag + shim;
    if (/<head[^>]*>/i.test(html)) return html.replace(/<head[^>]*>/i, (m) => m + inject);
    if (/<html[^>]*>/i.test(html)) return html.replace(/<html[^>]*>/i, (m) => m + '<head>' + inject + '</head>');
    return inject + html;
  }

  let winSeq = 1;
  let tabSeq = 1;
  const browserWindows = new Map();
  let lastFocusedWinId = null;

  // Listen for in-iframe link navigation events (strictly bound to owning BrowserWindow iframe via ev.source)
  window.addEventListener('message', (ev) => {
    const d = ev.data && ev.data.__wasmanyBrowserNav;
    if (!d || !d.url || !ev.source) return;
    let matchedBW = null;
    let matchedTab = null;
    for (const bw of browserWindows.values()) {
      for (const tab of bw.tabs) {
        const ifr = tab.pane && tab.pane.querySelector('iframe.br-iframe');
        if (ifr && ifr.contentWindow === ev.source) {
          matchedBW = bw;
          matchedTab = tab;
          break;
        }
      }
      if (matchedBW) break;
    }
    if (!matchedBW || !matchedTab) return;
    if (d.newTab) {
      matchedBW.createTab(d.url, true);
    } else {
      matchedBW.navigateTab(matchedTab.id, d.url, true);
    }
  });

  class BrowserWindow {
    constructor(initialUrl) {
      this.id = 'os-browser-' + winSeq++;
      this.tabs = [];
      this.activeTabId = null;
      this.menuOpen = false;
      this.el = this.buildDOM();
      const grid = document.getElementById('devicesGrid');
      if (grid) grid.appendChild(this.el);

      const offset = ((winSeq - 2) % 5) * 28;
      const w = Math.min(920, Math.max(540, window.innerWidth - 180));
      const h = Math.min(680, Math.max(440, window.innerHeight - 104));
      if (window.__wasmanyWM) {
        window.__wasmanyWM.registerWindow({
          id: this.id,
          el: this.el,
          title: bt('appTitle'),
          platform: 'tool',
          dragHandle: this.el.querySelector('[data-br="drag"]'),
          width: w,
          height: h,
          minWidth: 420,
          minHeight: 340,
          x: Math.max(112, Math.round((window.innerWidth - w) / 2) + offset),
          y: Math.max(20, Math.round((window.innerHeight - h - 52) / 2) + offset),
          onFocus: () => { lastFocusedWinId = this.id; },
        });
      }
      browserWindows.set(this.id, this);
      lastFocusedWinId = this.id;
      this.createTab(initialUrl || 'about:newtab', true);
    }

    buildDOM() {
      const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
      const el = document.createElement('div');
      el.className = 'os-window os-tool-window os-browser-window';
      el.id = this.id;
      el.innerHTML = `
        <div class="os-win-titlebar br-tabbar" data-br="drag">
          <div class="br-tabs-scroll" data-br="tabs"></div>
          <button class="os-win-btn br-newtab-btn" data-br="newTab" title="${esc(bt('newTabTitle'))}">+</button>
          <div class="os-win-controls" style="margin-left:auto;">
            <button class="os-win-btn" data-br="newWin" title="${esc(bt('newWinTitle'))}">
              <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.35" aria-hidden="true"><rect x="1.5" y="3" width="6.5" height="6.5" rx="1"/><path d="M4 3V2a.8.8 0 01.8-.8H10a.8.8 0 01.8.8v5.2a.8.8 0 01-.8.8H8"/></svg>
            </button>
            <button class="os-win-btn" data-br="min" title="Minimize">${icons.min}</button>
            <button class="os-win-btn" data-br="max" title="Maximize">${icons.max}</button>
            <button class="os-win-btn os-win-btn-close" data-br="close" title="Close">${icons.close}</button>
          </div>
        </div>
        <div class="br-navbar">
          <button class="br-nav-btn" data-br="back" disabled title="${esc(bt('back'))}">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 18 9 12 15 6"/></svg>
          </button>
          <button class="br-nav-btn" data-br="fwd" disabled title="${esc(bt('forward'))}">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"/></svg>
          </button>
          <button class="br-nav-btn" data-br="reload" title="${esc(bt('reload'))}">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polyline points="23 4 23 10 17 10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/></svg>
          </button>
          <button class="br-nav-btn" data-br="home" title="${esc(bt('home'))}">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10.5L12 3l9 7.5"/><path d="M5 9.5V20h14V9.5"/></svg>
          </button>
          <input class="br-addr-input" data-br="addr" type="text" autocomplete="off" spellcheck="false" placeholder="${esc(bt('addrPh'))}" />
          <button class="br-mode-btn" data-br="mode"></button>
          <div class="br-more-wrap">
            <button class="br-nav-btn" data-br="more" title="${esc(bt('more'))}">
              <svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/></svg>
            </button>
            <div class="br-more-menu" data-br="moreMenu" style="display:none;"></div>
          </div>
        </div>
        <div class="br-progress" data-br="progress"></div>
        <div class="br-viewport" data-br="viewport"></div>
      `;

      el.querySelector('[data-br="newTab"]').onclick = () => this.createTab('about:newtab', true);
      el.querySelector('[data-br="newWin"]').onclick = () => openNewWindow('about:newtab');
      el.querySelector('[data-br="min"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.minimizeWindow(this.id);
      el.querySelector('[data-br="max"]').onclick = () => window.__wasmanyWM && window.__wasmanyWM.toggleMaximize(this.id);
      el.querySelector('[data-br="close"]').onclick = () => this.close();

      el.querySelector('[data-br="back"]').onclick = () => this.goBack();
      el.querySelector('[data-br="fwd"]').onclick = () => this.goForward();
      el.querySelector('[data-br="reload"]').onclick = () => this.reloadActive();
      el.querySelector('[data-br="home"]').onclick = () => this.navigateTab(this.activeTabId, 'about:newtab', true);

      const addrInp = el.querySelector('[data-br="addr"]');
      let addrComposing = false;
      addrInp.addEventListener('compositionstart', () => { addrComposing = true; });
      addrInp.addEventListener('compositionend', () => { addrComposing = false; });
      addrInp.addEventListener('keydown', (e) => {
        if (e.isComposing || e.keyCode === 229 || addrComposing) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          const url = normalizeAddress(addrInp.value);
          this.navigateTab(this.activeTabId, url, true);
          addrInp.blur();
        }
      });
      addrInp.addEventListener('focus', () => addrInp.select());

      el.querySelector('[data-br="mode"]').onclick = () => {
        const tab = this.getActiveTab();
        if (!tab) return;
        tab.mode = tab.mode === 'relay' ? 'direct' : 'relay';
        this.syncNavBar();
        if (tab.url && tab.url !== 'about:newtab') this.navigateTab(tab.id, tab.url, false);
      };

      const moreBtn = el.querySelector('[data-br="more"]');
      moreBtn.onclick = (e) => {
        e.stopPropagation();
        this.toggleMenu(!this.menuOpen);
      };
      el.addEventListener('click', () => { if (this.menuOpen) this.toggleMenu(false); });

      return el;
    }

    toggleMenu(open) {
      this.menuOpen = !!open;
      const menu = this.el.querySelector('[data-br="moreMenu"]');
      if (!menu) return;
      if (!this.menuOpen) { menu.style.display = 'none'; return; }
      const tab = this.getActiveTab();
      const curUrl = (tab && tab.url && tab.url !== 'about:newtab') ? tab.url : '';
      menu.innerHTML = `
        <button class="br-menu-item" data-bm="reload">${esc(bt('menuReload'))}</button>
        <button class="br-menu-item" data-bm="copy" ${curUrl ? '' : 'disabled'}>${esc(bt('menuCopy'))}</button>
        <button class="br-menu-item" data-bm="newwin">${esc(bt('menuNewWin'))}</button>
        <button class="br-menu-item" data-bm="host" ${curUrl ? '' : 'disabled'}>${esc(bt('menuOpenHost'))}</button>
      `;
      menu.querySelector('[data-bm="reload"]').onclick = (e) => { e.stopPropagation(); this.toggleMenu(false); this.reloadActive(); };
      menu.querySelector('[data-bm="copy"]').onclick = (e) => {
        e.stopPropagation();
        if (curUrl && navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(curUrl).catch(() => {});
        const b = e.currentTarget;
        b.textContent = bt('copied');
        setTimeout(() => this.toggleMenu(false), 700);
      };
      menu.querySelector('[data-bm="newwin"]').onclick = (e) => { e.stopPropagation(); this.toggleMenu(false); openNewWindow(curUrl || 'about:newtab'); };
      menu.querySelector('[data-bm="host"]').onclick = (e) => {
        e.stopPropagation();
        this.toggleMenu(false);
        if (curUrl) window.open(curUrl, '_blank', 'noopener');
      };
      menu.style.display = 'flex';
    }

    getActiveTab() {
      return this.tabs.find((t) => t.id === this.activeTabId) || null;
    }

    createTab(url, activate = true) {
      const id = 'tab-' + tabSeq++;
      const pane = document.createElement('div');
      pane.className = 'br-tab-pane';
      pane.dataset.tabId = id;
      this.el.querySelector('[data-br="viewport"]').appendChild(pane);

      const tab = {
        id,
        title: bt('newTab'),
        url: 'about:newtab',
        history: [],
        histIdx: -1,
        loading: false,
        mode: hasBackend() ? 'relay' : 'direct',
        pane,
      };
      this.tabs.push(tab);
      if (activate) this.switchTab(id);
      this.navigateTab(id, url || 'about:newtab', true);
      return tab;
    }

    closeTab(tabId) {
      const idx = this.tabs.findIndex((t) => t.id === tabId);
      if (idx < 0) return;
      const [removed] = this.tabs.splice(idx, 1);
      if (removed && removed.pane) removed.pane.remove();
      if (this.tabs.length === 0) {
        this.close();
        return;
      }
      if (this.activeTabId === tabId) {
        const next = this.tabs[Math.max(0, idx - 1)];
        this.switchTab(next.id);
      } else {
        this.renderTabs();
      }
    }

    switchTab(tabId) {
      this.activeTabId = tabId;
      for (const t of this.tabs) {
        t.pane.classList.toggle('active', t.id === tabId);
      }
      this.renderTabs();
      this.syncNavBar();
      const active = this.getActiveTab();
      if (active && window.__wasmanyWM) {
        window.__wasmanyWM.updateWindowTitle(this.id, `${active.title || bt('appTitle')} — ${bt('appTitle')}`, 'tool');
      }
    }

    renderTabs() {
      const wrap = this.el.querySelector('[data-br="tabs"]');
      if (!wrap) return;
      wrap.innerHTML = '';
      for (const t of this.tabs) {
        const chip = document.createElement('div');
        chip.className = 'br-tab' + (t.id === this.activeTabId ? ' active' : '');
        chip.title = t.url === 'about:newtab' ? bt('newTab') : `${t.title}\n${t.url}`;
        chip.innerHTML = `
          <span class="br-tab-ico">${t.loading ? '◌' : '🌐'}</span>
          <span class="br-tab-title">${esc(t.title || hostLabel(t.url))}</span>
          <button class="br-tab-x" title="Close">&times;</button>
        `;
        chip.onclick = (e) => {
          if (e.target && e.target.closest('.br-tab-x')) return;
          this.switchTab(t.id);
        };
        chip.querySelector('.br-tab-x').onclick = (e) => {
          e.stopPropagation();
          this.closeTab(t.id);
        };
        wrap.appendChild(chip);
      }
    }

    syncNavBar() {
      const tab = this.getActiveTab();
      const backBtn = this.el.querySelector('[data-br="back"]');
      const fwdBtn = this.el.querySelector('[data-br="fwd"]');
      const addrInp = this.el.querySelector('[data-br="addr"]');
      const modeBtn = this.el.querySelector('[data-br="mode"]');
      const prog = this.el.querySelector('[data-br="progress"]');
      if (!tab) return;
      if (backBtn) backBtn.disabled = tab.histIdx <= 0;
      if (fwdBtn) fwdBtn.disabled = tab.histIdx >= tab.history.length - 1;
      if (addrInp && document.activeElement !== addrInp) {
        addrInp.value = tab.url === 'about:newtab' ? '' : tab.url;
        addrInp.placeholder = bt('addrPh');
      }
      if (modeBtn) {
        const isRelay = tab.mode === 'relay';
        modeBtn.textContent = isRelay ? ('⚡ ' + bt('modeRelay')) : ('🔗 ' + bt('modeDirect'));
        modeBtn.title = isRelay ? bt('modeRelayTitle') : bt('modeDirectTitle');
        modeBtn.classList.toggle('relay', isRelay);
      }
      if (prog) prog.classList.toggle('loading', !!tab.loading);
      if (window.__wasmanyWM && window.__wasmanyWM.updateWindowTitle) {
        window.__wasmanyWM.updateWindowTitle(this.id, `${tab.title || bt('newTab')} — ${bt('appTitle')}`, 'tool');
      }
    }

    goBack() {
      const tab = this.getActiveTab();
      if (!tab || tab.histIdx <= 0) return;
      tab.histIdx -= 1;
      this.navigateTab(tab.id, tab.history[tab.histIdx], false);
    }

    goForward() {
      const tab = this.getActiveTab();
      if (!tab || tab.histIdx >= tab.history.length - 1) return;
      tab.histIdx += 1;
      this.navigateTab(tab.id, tab.history[tab.histIdx], false);
    }

    reloadActive() {
      const tab = this.getActiveTab();
      if (!tab) return;
      this.navigateTab(tab.id, tab.url, false);
    }

    renderNewTabPage(tab) {
      tab.title = bt('newTab');
      tab.loading = false;
      tab.pane.innerHTML = `
        <div class="br-home">
          <div class="br-home-hero">
            <div class="br-home-logo">🧭</div>
            <h2>${esc(bt('welcomeTitle'))}</h2>
            <p>${esc(bt('welcomeSub'))}</p>
            <form class="br-home-search" data-br="homeForm">
              <input class="ts-input" type="text" data-br="homeInput" placeholder="${esc(bt('addrPh'))}" />
              <button class="btn btn-primary btn-sm" type="submit">${esc(bt('searchBtn'))}</button>
            </form>
          </div>
          <div class="br-home-sec">${esc(bt('quickLinks'))}</div>
          <div class="br-bookmarks">
            <button class="br-bm" data-bmurl="https://example.com"><span>🌍</span><strong>Example.com</strong><code>example.com</code></button>
            <button class="br-bm" data-bmurl="https://github.com/felix021/wasmany"><span>📦</span><strong>WasmAny GitHub</strong><code>github.com/felix021/wasmany</code></button>
            <button class="br-bm" data-bmurl="https://tailscale.com/kb"><span>🔗</span><strong>Tailscale Docs</strong><code>tailscale.com/kb</code></button>
            <button class="br-bm" data-bmurl="https://httpbin.org/anything"><span>🧪</span><strong>HTTPBin Test</strong><code>httpbin.org/anything</code></button>
          </div>
        </div>
      `;
      const form = tab.pane.querySelector('[data-br="homeForm"]');
      const inp = tab.pane.querySelector('[data-br="homeInput"]');
      if (form && inp) {
        form.onsubmit = (e) => {
          e.preventDefault();
          const u = normalizeAddress(inp.value);
          if (u !== 'about:newtab') this.navigateTab(tab.id, u, true);
        };
      }
      tab.pane.querySelectorAll('[data-bmurl]').forEach((b) => {
        b.onclick = () => this.navigateTab(tab.id, b.dataset.bmurl, true);
      });
      this.renderTabs();
      this.syncNavBar();
    }

    renderErrorPage(tab, url, reason, opts = {}) {
      tab.loading = false;
      const showBackendBtn = !!opts.suggestBackend || !hasBackend();
      const showSwitchBtn = !opts.hideSwitch && (tab.mode === 'relay' || hasBackend());
      tab.pane.innerHTML = `
        <div class="br-err-card">
          <h3>${esc(bt('errTitle'))}</h3>
          <code class="br-err-url">${esc(url)}</code>
          <p style="white-space:pre-wrap;word-break:break-word;">${esc(reason || bt('errHint'))}</p>
          <div style="display:flex;gap:8px;flex-wrap:wrap;justify-content:center;">
            <button class="btn btn-sm btn-primary" data-brerr="host">${esc(bt('btnOpenHost'))}</button>
            ${showSwitchBtn
              ? (tab.mode === 'relay'
                ? `<button class="btn btn-sm" data-brerr="direct">${esc(bt('btnSwitchDirect'))}</button>`
                : `<button class="btn btn-sm" data-brerr="relay">${esc(bt('btnSwitchRelay'))}</button>`)
              : ''}
            ${showBackendBtn ? `<button class="btn btn-sm" data-brerr="backend">${esc(bt('btnConfigBackend'))}</button>` : ''}
          </div>
        </div>
      `;
      const sw = tab.pane.querySelector('[data-brerr="direct"], [data-brerr="relay"]');
      if (sw) {
        sw.onclick = () => {
          tab.mode = sw.dataset.brerr;
          this.navigateTab(tab.id, url, false);
        };
      }
      const beBtn = tab.pane.querySelector('[data-brerr="backend"]');
      if (beBtn) {
        beBtn.onclick = () => {
          if (window.__wasmanyStudio && window.__wasmanyStudio.openBackendModal) {
            window.__wasmanyStudio.openBackendModal();
          }
        };
      }
      const hb = tab.pane.querySelector('[data-brerr="host"]');
      if (hb) hb.onclick = () => window.open(url, '_blank', 'noopener');
      this.renderTabs();
      this.syncNavBar();
    }

    async navigateTab(tabId, rawUrl, pushHistory = true) {
      const tab = this.tabs.find((t) => t.id === tabId);
      if (!tab) return;
      const url = normalizeAddress(rawUrl);
      tab.url = url;
      if (pushHistory) {
        tab.history = tab.history.slice(0, tab.histIdx + 1);
        if (tab.history[tab.histIdx] !== url) {
          tab.history.push(url);
          tab.histIdx = tab.history.length - 1;
        }
      }

      if (url === 'about:newtab') {
        this.renderNewTabPage(tab);
        if (tab.id === this.activeTabId && window.__wasmanyWM) {
          window.__wasmanyWM.updateWindowTitle(this.id, bt('appTitle'), 'tool');
        }
        return;
      }

      tab.loading = true;
      tab.title = hostLabel(url);
      this.renderTabs();
      this.syncNavBar();

      // Use backend /api/fetch relay when enabled & backend is connected
      const pUrl = tab.mode === 'relay' ? proxyFetchURL(url) : '';
      if (pUrl) {
        tab.pane.innerHTML = `<div class="br-loading"><div class="spinner"></div><span>${esc(bt('loading'))}</span></div>`;
        try {
          const resp = await fetch(pUrl, { headers: authHeaders() });
          const finalUrl = resp.headers.get('X-Final-URL') || url;
          const ct = (resp.headers.get('Content-Type') || '').toLowerCase();
          tab.url = finalUrl;
          if (!resp.ok) {
            let detail = '';
            try { detail = (await resp.text()).trim().slice(0, 320); } catch (_) {}
            this.renderErrorPage(tab, finalUrl, `HTTP ${resp.status} ${resp.statusText}${detail ? '\n' + detail : ''}`);
            return;
          }
          if (ct.includes('text/html') || ct.includes('application/xhtml') || ct === '') {
            const html = await resp.text();
            const tm = html.match(/<title[^>]*>([^<]{1,120})<\/title>/i);
            tab.title = tm ? tm[1].trim() : hostLabel(finalUrl);
            const ifr = document.createElement('iframe');
            ifr.className = 'br-iframe';
            ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-popups');
            ifr.srcdoc = buildRelayedHTML(html, finalUrl, this.id, tab.id);
            tab.pane.innerHTML = '';
            tab.pane.appendChild(ifr);
          } else if (ct.startsWith('image/')) {
            const blobUrl = URL.createObjectURL(await resp.blob());
            tab.pane.innerHTML = `<div class="br-media"><img src="${blobUrl}" style="max-width:100%;max-height:100%;object-fit:contain;" /></div>`;
          } else {
            const txt = await resp.text();
            tab.pane.innerHTML = `<pre class="br-raw-pre">${esc(txt.slice(0, 120000))}</pre>`;
          }
          tab.loading = false;
          this.renderTabs();
          this.syncNavBar();
          if (tab.id === this.activeTabId && window.__wasmanyWM) {
            window.__wasmanyWM.updateWindowTitle(this.id, `${tab.title} — ${bt('appTitle')}`, 'tool');
          }
          return;
        } catch (err) {
          this.renderErrorPage(tab, url, String((err && err.message) || err));
          return;
        }
      }

      // Direct iframe mode (pure browser without backend, or user toggled Direct)
      if (!hasBackend() && isKnownFrameBlockedHost(url)) {
        this.renderErrorPage(tab, url, bt('errNoBackendFrame'), { suggestBackend: true, hideSwitch: true });
        return;
      }
      const ifr = document.createElement('iframe');
      ifr.className = 'br-iframe';
      ifr.setAttribute('sandbox', 'allow-scripts allow-forms allow-popups');
      ifr.src = url;
      ifr.onload = () => {
        tab.loading = false;
        try {
          if (ifr.contentDocument && ifr.contentDocument.title) tab.title = ifr.contentDocument.title;
        } catch (_) {}
        this.renderTabs();
        this.syncNavBar();
      };
      ifr.onerror = () => this.renderErrorPage(tab, url, bt('errHint'));
      tab.pane.innerHTML = '';
      tab.pane.appendChild(ifr);
      setTimeout(() => {
        if (tab.loading) { tab.loading = false; this.renderTabs(); this.syncNavBar(); }
      }, 2800);
    }

    refreshI18n() {
      this.renderTabs();
      this.syncNavBar();
      const tab = this.getActiveTab();
      if (tab && tab.url === 'about:newtab') this.renderNewTabPage(tab);
      if (window.__wasmanyWM) {
        window.__wasmanyWM.updateWindowTitle(this.id, tab && tab.url !== 'about:newtab' ? `${tab.title} — ${bt('appTitle')}` : bt('appTitle'), 'tool');
      }
    }

    close() {
      browserWindows.delete(this.id);
      if (lastFocusedWinId === this.id) {
        lastFocusedWinId = [...browserWindows.keys()].pop() || null;
      }
      if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow(this.id);
      this.el.remove();
    }
  }

  function openNewWindow(url) {
    return new BrowserWindow(url || 'about:newtab');
  }

  function open(url, opts = {}) {
    if (opts.newWindow || browserWindows.size === 0) {
      return openNewWindow(url || 'about:newtab');
    }
    const targetWin = (lastFocusedWinId && browserWindows.get(lastFocusedWinId)) || [...browserWindows.values()][0];
    if (window.__wasmanyWM) window.__wasmanyWM.restoreWindow(targetWin.id);
    if (url) targetWin.createTab(url, true);
    return targetWin;
  }

  function openSmart(url, opts = {}) {
    if (!url) return open(url, opts);
    if (!hasBackend()) {
      window.open(url, '_blank', 'noopener');
      return null;
    }
    return open(url, opts);
  }

  if (window.__wasmanyI18n) {
    window.__wasmanyI18n.onLangChange(() => {
      for (const bw of browserWindows.values()) bw.refreshI18n();
    });
  }

  window.__wasmanyBrowser = {
    open,
    openSmart,
    openNewWindow,
    hasBackend,
    getWindows: () => [...browserWindows.values()],
    closeAll: () => { for (const bw of [...browserWindows.values()]) bw.close(); },
  };
})();
