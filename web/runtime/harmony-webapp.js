// WasmAny Browser OS — HarmonyOS Embedded Web App Runtime
// Runs HAP/HPA packages that bundle a web front-end under resources/rawfile/web/
// (e.g. Podic Dictionary) inside a sandboxed iframe with a native bridge that
// serves the offline Podic HTTP API directly from bundled SQLite dictionary packs.
(function () {
  'use strict';

  const WEB_ROOT = 'resources/rawfile/web/';
  const PACKS_ROOT = 'resources/rawfile/packs/';

  // ==================== Script injected into the iframe ====================
  // Must stay self-contained: serialized with Function.prototype.toString().
  function podicPreScript() {
    (function () {
      function makeMemStorage() {
        var store = Object.create(null);
        var api = {
          get length() { return Object.keys(store).length; },
          key: function (i) { var ks = Object.keys(store); return i >= 0 && i < ks.length ? ks[i] : null; },
          getItem: function (k) { var s = String(k); return Object.prototype.hasOwnProperty.call(store, s) ? store[s] : null; },
          setItem: function (k, v) { store[String(k)] = String(v); },
          removeItem: function (k) { delete store[String(k)]; },
          clear: function () { store = Object.create(null); }
        };
        if (typeof Proxy !== 'function') return api;
        return new Proxy(api, {
          get: function (t, p, r) {
            if (typeof p === 'string' && !(p in t)) return Object.prototype.hasOwnProperty.call(store, p) ? store[p] : undefined;
            var v = Reflect.get(t, p, r);
            return typeof v === 'function' ? v.bind(t) : v;
          },
          set: function (t, p, v) {
            if (typeof p === 'string' && !(p in t)) { store[p] = String(v); return true; }
            return Reflect.set(t, p, v);
          },
          deleteProperty: function (t, p) {
            if (typeof p === 'string' && !(p in t)) { delete store[p]; return true; }
            return true;
          },
          has: function (t, p) {
            return (p in t) || (typeof p === 'string' && Object.prototype.hasOwnProperty.call(store, p));
          },
          ownKeys: function () { return Object.keys(store); },
          getOwnPropertyDescriptor: function (t, p) {
            if (typeof p === 'string' && Object.prototype.hasOwnProperty.call(store, p)) {
              return { value: store[p], writable: true, enumerable: true, configurable: true };
            }
            return Object.getOwnPropertyDescriptor(t, p);
          }
        });
      }
      try { void window.localStorage.length; } catch (_) {
        try { Object.defineProperty(window, 'localStorage', { value: makeMemStorage(), configurable: true }); } catch (__) {}
      }
      try { void window.sessionStorage.length; } catch (_) {
        try { Object.defineProperty(window, 'sessionStorage', { value: makeMemStorage(), configurable: true }); } catch (__) {}
      }
      try { void document.cookie; } catch (_) {
        var cookieJar = Object.create(null);
        try {
          Object.defineProperty(document, 'cookie', {
            configurable: true,
            get: function () {
              return Object.keys(cookieJar).map(function (k) { return k + '=' + cookieJar[k]; }).join('; ');
            },
            set: function (v) {
              var parts = String(v || '').split(';');
              var eq = parts[0].indexOf('=');
              if (eq <= 0) return;
              var name = parts[0].slice(0, eq).trim();
              var val = parts[0].slice(eq + 1).trim();
              var expired = false;
              for (var i = 1; i < parts.length; i++) {
                var attr = parts[i].trim();
                var aeq = attr.indexOf('=');
                var ak = (aeq > 0 ? attr.slice(0, aeq) : attr).trim().toLowerCase();
                var av = aeq > 0 ? attr.slice(aeq + 1).trim() : '';
                if (ak === 'max-age' && Number(av) <= 0) expired = true;
                if (ak === 'expires' && Date.parse(av) <= Date.now()) expired = true;
              }
              if (expired) delete cookieJar[name];
              else cookieJar[name] = val;
            }
          });
        } catch (__) {}
      }
      if (window.history) {
        var origPush = window.history.pushState, origRep = window.history.replaceState, vState = null, useVState = false;
        var origStateDesc = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(window.history) || {}, 'state') || Object.getOwnPropertyDescriptor(window.history, 'state');
        if (typeof origPush === 'function') window.history.pushState = function (st, ti, u) { vState = st; try { return origPush.call(this, st, ti, u); } catch (_) { useVState = true; } };
        if (typeof origRep === 'function') window.history.replaceState = function (st, ti, u) { vState = st; try { return origRep.call(this, st, ti, u); } catch (_) { useVState = true; } };
        try { Object.defineProperty(window.history, 'state', { configurable: true, get: function () { if (useVState) return vState; if (origStateDesc && typeof origStateDesc.get === 'function') { try { return origStateDesc.get.call(this); } catch (_) { useVState = true; return vState; } } return vState; } }); } catch (__) {}
      }
    })();
    var seq = 0;
    var pending = new Map();
    window.PodicHarmony = {
      setCanGoBack: function (v) {
        try { parent.postMessage({ __wasmanyHarmonyBridge: true, kind: 'canGoBack', value: !!v }, '*'); } catch (_) {}
      }
    };
    window.PodicAndroid = {
      setCanGoBack: function (v) {
        try { window.PodicHarmony.setCanGoBack(v); } catch (_) {}
      }
    };
    window.addEventListener('message', function (ev) {
      var d = ev.data;
      if (!d || d.__wasmanyPodicResp !== true) return;
      var p = pending.get(d.id);
      if (!p) return;
      pending.delete(d.id);
      if (d.error) { p.reject(new Error(String(d.error))); return; }
      try {
        p.resolve(new Response(d.body == null ? '' : String(d.body), {
          status: d.status || 200,
          headers: { 'Content-Type': d.contentType || 'application/json' }
        }));
      } catch (e) {
        p.reject(e);
      }
    });
    function toB64(u8) {
      var parts = [];
      var CH = 0x8000;
      for (var i = 0; i < u8.length; i += CH) {
        parts.push(String.fromCharCode.apply(null, u8.subarray(i, Math.min(u8.length, i + CH))));
      }
      return btoa(parts.join(''));
    }
    function encodeBody(body) {
      if (body == null) return Promise.resolve(null);
      if (typeof body === 'string') return Promise.resolve({ kind: 'text', text: body });
      if (typeof FormData !== 'undefined' && body instanceof FormData) {
        var entries = [];
        var ps = [];
        body.forEach(function (v, k) {
          if (typeof v === 'string') {
            entries.push({ name: k, text: v });
          } else if (v && typeof v.arrayBuffer === 'function') {
            ps.push(v.arrayBuffer().then(function (ab) {
              entries.push({
                name: k,
                filename: v.name || '',
                type: v.type || '',
                dataBase64: toB64(new Uint8Array(ab))
              });
            }));
          } else {
            entries.push({ name: k, text: String(v) });
          }
        });
        return Promise.all(ps).then(function () { return { kind: 'formData', entries: entries }; });
      }
      if (typeof URLSearchParams !== 'undefined' && body instanceof URLSearchParams) {
        return Promise.resolve({ kind: 'text', text: body.toString() });
      }
      if (typeof ArrayBuffer !== 'undefined' && body instanceof ArrayBuffer) {
        return Promise.resolve({ kind: 'base64', dataBase64: toB64(new Uint8Array(body)) });
      }
      return Promise.resolve({ kind: 'text', text: String(body) });
    }
    var origFetch = window.fetch ? window.fetch.bind(window) : null;
    window.fetch = function (input, init) {
      init = init || {};
      var url = typeof input === 'string' ? input : (input && input.url) ? input.url : String(input);
      var method = String(init.method || (input && input.method) || 'GET').toUpperCase();
      var headers = {};
      try {
        new Headers(init.headers || (input && input.headers) || {}).forEach(function (v, k) { headers[k] = v; });
      } catch (_) {}
      var pathUrl = url;
      if (/^https?:\/\//i.test(pathUrl)) {
        try {
          var pu = new URL(pathUrl);
          if (pu.origin === location.origin) pathUrl = pu.pathname + pu.search + pu.hash;
        } catch (_) {}
      }
      var isApi = pathUrl === '/api' || pathUrl.indexOf('/api/') === 0 || pathUrl.indexOf('/api?') === 0;
      if (!isApi) {
        if (/^(blob:|data:)/i.test(url) && origFetch) return origFetch(input, init);
        return Promise.reject(new TypeError('Offline Harmony web app blocked network request: ' + url));
      }
      var id = ++seq;
      return new Promise(function (resolve, reject) {
        var settled = false;
        var signal = init.signal;
        if (signal && signal.aborted) {
          reject(new DOMException('The operation was aborted.', 'AbortError'));
          return;
        }
        function onAbort() {
          if (settled) return;
          settled = true;
          pending.delete(id);
          try { reject(new DOMException('The operation was aborted.', 'AbortError')); } catch (_) { reject(new Error('Aborted')); }
        }
        if (signal && typeof signal.addEventListener === 'function') {
          signal.addEventListener('abort', onAbort, { once: true });
        }
        pending.set(id, {
          resolve: function (resp) {
            if (settled) return;
            settled = true;
            if (signal && typeof signal.removeEventListener === 'function') {
              signal.removeEventListener('abort', onAbort);
            }
            resolve(resp);
          },
          reject: function (err) {
            if (settled) return;
            settled = true;
            reject(err);
          }
        });
        encodeBody(init.body).then(function (enc) {
          if (settled) return;
          try {
            parent.postMessage({
              __wasmanyPodicReq: true,
              id: id,
              method: method,
              url: pathUrl,
              headers: headers,
              body: enc
            }, '*');
          } catch (e) {
            pending.delete(id);
            settled = true;
            reject(new TypeError('Harmony bridge postMessage failed: ' + e));
          }
        }).catch(function (e) {
          pending.delete(id);
          if (!settled) { settled = true; reject(e); }
        });
      });
    };
  }

  // ==================== Utility helpers ====================
  function b64ToBytes(b64) {
    const bin = atob(String(b64 || ''));
    const u8 = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
    return u8;
  }

  function bytesToB64(u8) {
    const parts = [];
    const CH = 0x8000;
    for (let i = 0; i < u8.length; i += CH) {
      parts.push(String.fromCharCode.apply(null, u8.subarray(i, Math.min(u8.length, i + CH))));
    }
    return btoa(parts.join(''));
  }

  function nowSql() {
    return new Date().toISOString().slice(0, 19).replace('T', ' ');
  }

  function jsonResp(obj, status = 200) {
    return { status, body: JSON.stringify(obj), contentType: 'application/json; charset=utf-8' };
  }

  function textResp(status, msg) {
    return { status, body: String(msg == null ? '' : msg), contentType: 'text/plain; charset=utf-8' };
  }

  function sseEvent(obj) {
    return 'data: ' + JSON.stringify(obj) + '\n\n';
  }

  function escapeLike(s) {
    return String(s).replace(/[\\%_]/g, (m) => '\\' + m);
  }

  // ---- Podic normalization (matches podic-core/src/norm.rs) ----
  function podicBaseNorm(s) {
    return String(s == null ? '' : s).normalize('NFKC').toLowerCase().replace(/ß/g, 'ss')
      .trim().split(/\s+/).filter(Boolean).join(' ');
  }

  function kataToHira(s) {
    let out = '';
    for (const ch of String(s)) {
      const cp = ch.codePointAt(0);
      out += String.fromCodePoint(cp >= 0x30A1 && cp <= 0x30F6 ? cp - 0x60 : cp);
    }
    return out;
  }

  function podicNorm(s, lang) {
    let x = podicBaseNorm(s);
    if (lang === 'fr') x = x.normalize('NFKD').replace(/\p{M}/gu, '');
    else if (lang === 'ja') x = kataToHira(x);
    return x;
  }

  function zhTermNorm(t) {
    return String(t == null ? '' : t).normalize('NFKC').toLowerCase().replace(/ /g, '');
  }

  function answerKey(s) {
    return podicBaseNorm(s);
  }

  function parseJsonLoose(v) {
    if (v == null) return undefined;
    if (typeof v !== 'string') return v;
    try { return JSON.parse(v); } catch (_) { return undefined; }
  }

  // ---- sql.js bridge ----
  let sqlModulePromise = null;
  function getSqlModule() {
    if (!sqlModulePromise) {
      sqlModulePromise = (async () => {
        try {
          if (typeof window.initSqlJs !== 'function') {
            const base = new URL('./runtime/', location.href).href;
            await new Promise((resolve, reject) => {
              const s = document.createElement('script');
              s.src = base + 'sql-wasm.js';
              s.onload = () => resolve();
              s.onerror = () => reject(new Error('加载 sql-wasm.js 失败'));
              document.head.appendChild(s);
            });
          }
          let wasmBinary = null;
          try {
            const base = new URL('./runtime/', location.href).href;
            const resp = await fetch(base + 'sql-wasm.wasm.gz');
            if (resp.ok) {
              const rawBuf = await resp.arrayBuffer();
              if (rawBuf.byteLength >= 4) {
                const magic = new Uint8Array(rawBuf, 0, 4);
                if (magic[0] === 0x00 && magic[1] === 0x61 && magic[2] === 0x73 && magic[3] === 0x6d) {
                  // Already decompressed (e.g. server sent Content-Encoding: gzip).
                  wasmBinary = new Uint8Array(rawBuf);
                } else if (typeof DecompressionStream === 'function') {
                  try {
                    const ab = await new Response(new Blob([rawBuf]).stream().pipeThrough(new DecompressionStream('gzip'))).arrayBuffer();
                    if (ab.byteLength > 0) wasmBinary = new Uint8Array(ab);
                  } catch (_) {}
                }
              }
            }
          } catch (_) {}
          if (wasmBinary) return await window.initSqlJs({ wasmBinary });
          return await window.initSqlJs({ locateFile: (f) => new URL('./runtime/', location.href).href + f });
        } catch (err) {
          sqlModulePromise = null;
          throw err;
        }
      })();
    }
    return sqlModulePromise;
  }

  function sqlAll(db, sql, params) {
    const st = db.prepare(sql);
    try {
      if (params && params.length) st.bind(params);
      const rows = [];
      while (st.step()) rows.push(st.get());
      return rows;
    } finally {
      try { st.free(); } catch (_) {}
    }
  }

  // ==================== Pack metadata ====================
  const ENTRY_COLS = 'e.id, e.headword, e.reading, e.ipa, e.pos, e.gender, e.freq, e.senses, e.extra';

  function readPackInfo(db, fileName) {
    let rows;
    try {
      rows = sqlAll(db, 'SELECT key, value FROM meta');
    } catch (err) {
      throw new Error('非法词典包：缺少 meta 表 (' + String((err && err.message) || err) + ')');
    }
    const map = new Map();
    for (const r of rows) map.set(String(r[0]), String(r[1]));
    const get = (k) => {
      if (!map.has(k)) throw new Error('包缺少 meta.' + k);
      return map.get(k);
    };
    const svRaw = get('schema_version');
    const sv = Number(svRaw);
    if (!Number.isInteger(sv)) throw new Error('schema_version 非法');
    if (sv !== 1) throw new Error('包 schema 版本 ' + sv + ' 与应用支持的 1 不匹配');
    const lang = get('lang');
    if (!/^[a-z]{2,4}$/.test(lang)) throw new Error('包 lang 非法: ' + lang);
    const packId = get('pack_id');
    const version = get('version');
    const builtAt = get('built_at');
    let entryCount = 0;
    if (map.has('entry_count')) {
      const n = parseInt(map.get('entry_count'), 10);
      if (!Number.isNaN(n)) entryCount = n;
    }
    let sources = [];
    if (map.has('sources')) {
      try {
        const parsed = JSON.parse(map.get('sources'));
        if (parsed !== undefined) sources = parsed;
      } catch (_) { sources = []; }
    }
    return {
      lang, pack_id: packId, version, built_at: builtAt,
      entry_count: entryCount, sources, file_name: fileName || '',
    };
  }

  function providerView(p) {
    const out = {
      id: p.id, name: p.name, protocol: p.protocol, base_url: p.base_url,
      models: p.models || [], active_model: p.active_model || '',
    };
    if (p.labels && Object.keys(p.labels).length > 0) out.labels = p.labels;
    if (p.max_tokens !== undefined && p.max_tokens !== null) out.max_tokens = p.max_tokens;
    if (p.thinking) out.thinking = p.thinking;
    out.has_key = !!p._apiKey;
    return out;
  }

  function defaultLanguages() {
    return [
      { code: 'en', name: '英语', short: '英' },
      { code: 'fr', name: '法语', short: '法' },
      { code: 'ja', name: '日语', short: '日' },
      { code: 'de', name: '德语', short: '德' },
      { code: 'es', name: '西班牙语', short: '西' },
      { code: 'ru', name: '俄语', short: '俄' },
      { code: 'it', name: '意大利语', short: '意' },
      { code: 'pt', name: '葡萄牙语', short: '葡' },
    ];
  }

  // ==================== Podic in-memory app state ====================
  function createPodicState() {
    return {
      packs: new Map(), // lang -> { info, db, fileName }
      favorites: [],
      nextFavId: 1,
      reviews: new Map(),
      overlays: new Map(), // key lang\u0000headword\u0000kind -> { lang, headword, kind, content, model, created_at }
      articles: [],
      nextArticleId: 1,
      userDict: [],
      nextUdId: 1,
      userDictForms: [],
      wordStatus: new Map(), // lang -> Map
      vocabCache: new Map(), // lang -> Set
      settings: {
        providers: [],
        manifest_url: 'https://github.com/podic-dictionary/dict/releases/latest/download/',
        languages: defaultLanguages(),
        last_view: null,
        daily_sentence: null,
        tts: null,
        prompts: {},
      },
      aiSeq: 0,
    };
  }

  // ==================== Lookup / Suggest / Reverse / Examples ====================
  function matchLevel(mb) {
    switch (mb) {
      case 'exact': case 'reading': return 0;
      case 'form': return 1;
      case 'user': return 2;
      case 'fts': return 3;
      case 'prefix': return 4;
      case 'zh': return 5;
      default: return 6;
    }
  }

  function rowToEntry(lang, matchedBy, rule, row) {
    const e = { lang, entry_id: row[0], headword: row[1] };
    if (row[2] != null) e.reading = row[2];
    const ipa = parseJsonLoose(row[3]);
    if (ipa !== undefined) e.ipa = ipa;
    const pos = parseJsonLoose(row[4]);
    if (pos !== undefined) e.pos = pos;
    if (row[5] != null) e.gender = row[5];
    e.freq = Number(row[6]) || 0;
    const senses = parseJsonLoose(row[7]);
    if (senses !== undefined) e.senses = senses;
    const extra = parseJsonLoose(row[8]);
    if (extra !== undefined) e.extra = extra;
    e.matched_by = matchedBy;
    if (rule != null) e.rule = rule;
    return e;
  }

  function userEntry(ud) {
    const extra = { source: ud.source || 'ai' };
    if (ud.model != null) extra.model = ud.model;
    const e = { lang: ud.lang, entry_id: -ud.id, headword: ud.headword };
    if (ud.reading != null) e.reading = ud.reading;
    const pos = parseJsonLoose(ud.pos);
    if (pos !== undefined) e.pos = pos;
    e.freq = 0;
    const senses = parseJsonLoose(ud.senses);
    if (senses !== undefined) e.senses = senses;
    e.extra = extra;
    e.matched_by = 'user';
    return e;
  }

  function pushBest(out, idx, e) {
    const key = e.lang + '|' + e.entry_id;
    if (idx.has(key)) {
      const i = idx.get(key);
      if (matchLevel(e.matched_by) < matchLevel(out[i].matched_by)) out[i] = e;
    } else {
      idx.set(key, out.length);
      out.push(e);
    }
  }

  function packCovers(db, udNorm, cand) {
    const rows = sqlAll(db,
      'SELECT EXISTS(SELECT 1 FROM entry e WHERE e.norm = ?1 AND (e.norm = ?2 OR EXISTS(SELECT 1 FROM form f WHERE f.form_norm = ?2 AND f.entry_id = e.id)))',
      [udNorm, cand]);
    return !!(rows[0] && rows[0][0] === 1);
  }

  function userDictMatches(state, lang, cand) {
    const out = [];
    for (const ud of state.userDict) {
      if (ud.lang === lang && ud.norm === cand) out.push(ud);
    }
    for (const f of state.userDictForms) {
      if (f.form_norm === cand && f.lang === lang) {
        const ud = state.userDict.find((x) => x.id === f.ud_id);
        if (ud && ud.lang === lang) out.push(ud);
      }
    }
    return out;
  }

  function podicLookup(state, langs, query, limit, exactOnly) {
    const q = String(query == null ? '' : query).trim();
    if (!q) return [];
    limit = Math.max(1, Math.min(100, Number.isFinite(limit) ? limit : 20));
    const out = [];
    const idx = new Map();
    const hasCjk = /[\u4E00-\u9FFF\u3400-\u4DBF\uF900-\uFAFF\u3040-\u30FF]/u.test(q);
    const qLen = Array.from(q).length;

    for (const lang of langs) {
      if (!/^[a-z]+$/.test(lang)) {
        const err = new Error('非法 lang: ' + lang);
        err.status = 400;
        throw err;
      }
      const pack = state.packs.get(lang);
      const db = pack ? pack.db : null;
      const normQ = podicNorm(q, lang);
      let jaReading2 = false;
      if (lang === 'ja' && db) {
        const rows = sqlAll(db, "SELECT value FROM meta WHERE key = 'ja_reading_rules'");
        jaReading2 = !!(rows[0] && rows[0][0] === '2');
      }
      const candidates = (lang === 'ja' && normQ.includes('っ'))
        ? [[normQ, false], [normQ.replace(/っ/g, ''), true]]
        : [[normQ, false]];

      for (const [cand, approx] of candidates) {
        if (db) {
          // ① exact
          const rows = sqlAll(db,
            'SELECT ' + ENTRY_COLS + ' FROM entry e WHERE e.norm = ?1', [cand]);
          const mb = approx ? 'form' : 'exact';
          const rule = approx ? 'sokuon' : undefined;
          for (const r of rows) pushBest(out, idx, rowToEntry(lang, mb, rule, r));

          // ② form (inflection / reading)
          const frows = sqlAll(db,
            'SELECT ' + ENTRY_COLS + ', f.rule FROM form f JOIN entry e ON e.id = f.entry_id WHERE f.form_norm = ?1 ORDER BY e.freq DESC',
            [cand]);
          for (const r of frows) {
            const rawRule = r[9];
            let mb2 = 'form';
            let ruleOut = rawRule;
            if (approx) {
              mb2 = 'form';
              ruleOut = 'sokuon';
            } else if (lang === 'ja' && rawRule === 'reading') {
              const main = r[2] != null ? podicNorm(r[2], 'ja') : null;
              if (jaReading2 || main === cand) { mb2 = 'reading'; ruleOut = rawRule; }
              else { mb2 = 'form'; ruleOut = rawRule; }
            }
            pushBest(out, idx, rowToEntry(lang, mb2, ruleOut, r));
          }
        }
        // ②' user_dict
        for (const ud of userDictMatches(state, lang, cand)) {
          const key = lang + '|' + (-ud.id);
          if (idx.has(key)) continue;
          if (db && packCovers(db, ud.norm, cand)) continue;
          idx.set(key, out.length);
          out.push(userEntry(ud));
        }
      }
      if (!db) continue;
      // ③ FTS fallback approximated with LIKE across headword/reading/zh_text
      if (!exactOnly && qLen >= 2) {
        const tokens = q.split(/\s+/).filter(Boolean);
        if (tokens.length) {
          const where = [];
          const params = [];
          for (const tok of tokens) {
            const like = '%' + escapeLike(tok) + '%';
            params.push(like, like, like);
            where.push("(e.headword LIKE ? ESCAPE '\\' OR e.zh_text LIKE ? ESCAPE '\\' OR e.reading LIKE ? ESCAPE '\\')");
          }
          params.push(limit);
          const rows = sqlAll(db,
            'SELECT ' + ENTRY_COLS + ' FROM entry e WHERE ' + where.join(' AND ') +
            ' ORDER BY e.freq DESC LIMIT ?', params);
          for (const r of rows) pushBest(out, idx, rowToEntry(lang, 'fts', undefined, r));
        }
      }
      if (exactOnly) continue;
      // ④ prefix
      const upper = normQ + '\u{10FFFF}';
      const prows = sqlAll(db,
        'SELECT ' + ENTRY_COLS + ' FROM entry e WHERE e.norm >= ?1 AND e.norm < ?2 ORDER BY e.freq DESC LIMIT ?3',
        [normQ, upper, limit]);
      for (const r of prows) pushBest(out, idx, rowToEntry(lang, 'prefix', undefined, r));
      // ⑤ zh reverse index
      if (hasCjk) {
        const term = zhTermNorm(q);
        const zrows = sqlAll(db,
          'SELECT ' + ENTRY_COLS + ' FROM zh_index z JOIN entry e ON e.id = z.entry_id WHERE z.term_norm = ?1 ORDER BY e.freq DESC',
          [term]);
        for (const r of zrows) pushBest(out, idx, rowToEntry(lang, 'zh', undefined, r));
      }
    }

    out.sort((a, b) => {
      const lv = matchLevel(a.matched_by) - matchLevel(b.matched_by);
      if (lv !== 0) return lv;
      const fd = (Number(b.freq) || 0) - (Number(a.freq) || 0);
      if (fd !== 0) return fd;
      if (a.headword < b.headword) return -1;
      if (a.headword > b.headword) return 1;
      return (a.entry_id || 0) - (b.entry_id || 0);
    });
    return out.slice(0, limit);
  }

  function suggestItem(lang, headword, reading, gloss) {
    const o = { lang, headword };
    if (reading != null) o.reading = reading;
    if (gloss != null) o.gloss = gloss;
    return o;
  }

  function podicSuggest(state, langs, prefix, limit) {
    const p = String(prefix == null ? '' : prefix).trim();
    if (!p) return [];
    limit = Math.max(1, Math.min(20, Number.isFinite(limit) ? limit : 8));
    const out = [];
    const glossExpr = "COALESCE(json_extract(e.senses, '$[0].zh'), json_extract(e.senses, '$[0].fr'), json_extract(e.senses, '$[1].zh'))";
    for (const lang of langs) {
      if (!/^[a-z]+$/.test(lang)) {
        const err = new Error('非法 lang: ' + lang);
        err.status = 400;
        throw err;
      }
      const lower = podicNorm(p, lang);
      const upper = lower + '\u{10FFFF}';
      const pack = state.packs.get(lang);
      const db = pack ? pack.db : null;
      if (db) {
        if (lang === 'ja') {
          const prefixes = [lower];
          if (lower.includes('っ')) {
            const dropped = lower.replace(/っ/g, '');
            if (dropped) prefixes.push(dropped);
          }
          const seen = new Set();
          const hits = [];
          for (let pi = 0; pi < prefixes.length; pi++) {
            const pref = prefixes[pi];
            const pUpper = pref + '\u{10FFFF}';
            const rows1 = sqlAll(db,
              'SELECT e.id, e.headword, e.reading, ' + glossExpr + ' FROM entry e WHERE e.norm >= ?1 AND e.norm < ?2 ORDER BY e.freq DESC LIMIT ?3',
              [pref, pUpper, limit * 2]);
            for (const r of rows1) {
              const id = r[0];
              if (seen.has(id)) continue;
              seen.add(id);
              const item = suggestItem(lang, r[1], r[2], r[3]);
              const full = (r[1] === pref) || (podicNorm(r[1], 'ja') === pref);
              hits.push({ full, real: true, item, id });
            }
            const rows2 = sqlAll(db,
              'SELECT e.id, e.headword, e.reading, ' + glossExpr + ', MIN(f.form_norm = ?3), MAX(f.rule = \'reading\'), MAX(f.rule = \'reading-approx\') ' +
              'FROM form f JOIN entry e ON e.id = f.entry_id ' +
              "WHERE f.form_norm >= ?1 AND f.form_norm < ?2 AND f.rule IN ('reading','reading-approx') " +
              'GROUP BY e.id ORDER BY e.freq DESC LIMIT ?4',
              [pref, pUpper, pref, limit * 3]);
            for (const r of rows2) {
              const id = r[0];
              if (seen.has(id)) continue;
              seen.add(id);
              const item = suggestItem(lang, r[1], r[2], r[3]);
              const full = r[4] === 1;
              const real = (r[5] === 1) && pi === 0;
              hits.push({ full, real, item, id });
            }
          }
          hits.sort((a, b) => ((b.full ? 1 : 0) - (a.full ? 1 : 0)) || ((b.real ? 1 : 0) - (a.real ? 1 : 0)) || (a.id - b.id));
          for (const h of hits.slice(0, limit)) out.push(h.item);
        } else {
          const rows = sqlAll(db,
            'SELECT e.headword, e.reading, ' + glossExpr + ' FROM entry e WHERE e.norm >= ?1 AND e.norm < ?2 ORDER BY e.freq DESC LIMIT ?3',
            [lower, upper, limit]);
          for (const r of rows) out.push(suggestItem(lang, r[0], r[1], r[2]));
        }
      }
      // user_dict suggest (LIMIT 5 per lang in Rust)
      let udCount = 0;
      for (const ud of state.userDict) {
        if (udCount >= 5) break;
        if (ud.lang === lang && ud.norm >= lower && ud.norm < upper) {
          let gloss = null;
          const sp = parseJsonLoose(ud.senses);
          if (Array.isArray(sp)) {
            const s0 = sp[0] || {};
            const s1 = sp[1] || {};
            if (s0.zh != null) gloss = s0.zh;
            else if (s0.fr != null) gloss = s0.fr;
            else if (s1.zh != null) gloss = s1.zh;
          }
          out.push(suggestItem(lang, ud.headword, ud.reading, gloss));
          udCount++;
        }
      }
    }
    return out;
  }

  function podicReverse(state, langs, query, limit) {
    const q = String(query == null ? '' : query).trim();
    if (!q) return [];
    limit = Math.max(1, Math.min(100, Number.isFinite(limit) ? limit : 20));
    const out = [];
    const idx = new Map();
    const t = zhTermNorm(q);
    const like = '%' + escapeLike(q) + '%';
    for (const lang of langs) {
      if (!/^[a-z]+$/.test(lang)) {
        const err = new Error('非法 lang: ' + lang);
        err.status = 400;
        throw err;
      }
      const pack = state.packs.get(lang);
      const db = pack ? pack.db : null;
      if (!db) continue;
      const zrows = sqlAll(db,
        'SELECT ' + ENTRY_COLS + ' FROM zh_index z JOIN entry e ON e.id = z.entry_id WHERE z.term_norm = ?1 ORDER BY e.freq DESC LIMIT ?2',
        [t, limit]);
      for (const r of zrows) pushBest(out, idx, rowToEntry(lang, 'zh', undefined, r));
      const brows = sqlAll(db,
        'SELECT ' + ENTRY_COLS + " FROM entry e WHERE (e.zh_text LIKE ?1 ESCAPE '\\' OR e.headword LIKE ?1 ESCAPE '\\' OR e.reading LIKE ?1 ESCAPE '\\') ORDER BY e.freq DESC LIMIT ?2",
        [like, limit]);
      for (const r of brows) pushBest(out, idx, rowToEntry(lang, 'zh-fts', undefined, r));
    }
    out.sort((a, b) => ((a.matched_by === 'zh' ? 0 : 1) - (b.matched_by === 'zh' ? 0 : 1)) || ((Number(b.freq) || 0) - (Number(a.freq) || 0)));
    return out.slice(0, limit);
  }

  function podicExamples(state, lang, entryId, limit) {
    if (!/^[a-z]+$/.test(lang || '')) {
      const err = new Error('非法 lang: ' + (lang || ''));
      err.status = 400;
      throw err;
    }
    limit = Math.max(1, Math.min(20, Number.isFinite(limit) ? limit : 5));
    const pack = state.packs.get(lang);
    if (!pack || !pack.db) return [];
    const rows = sqlAll(pack.db,
      'SELECT s.id, s.text, s.translation FROM entry_sentence es JOIN sentence s ON s.id = es.sentence_id WHERE es.entry_id = ?1 ORDER BY es.score DESC LIMIT ?2',
      [entryId, limit]);
    const out = [];
    for (const r of rows) {
      let tr = parseJsonLoose(r[2]);
      if (!Array.isArray(tr)) tr = [];
      out.push({ id: r[0], text: r[1], translation: tr });
    }
    return out;
  }

  // ==================== Reader tokenizer (matches podic-core/src/reader.rs) ====================
  const CJK_RE = /[\u4E00-\u9FFF\u3400-\u4DBF\uF900-\uFAFF\u3040-\u30FF\uFF66-\uFF9D]/u;
  const LETTER_RE = /^\p{L}$/u;
  const ALNUM_RE = /^[\p{L}\p{N}]$/u;
  const LETTER_ANY_RE = /\p{L}/u;
  const WS_RE = /^\s$/u;

  function isCjk(ch) {
    return CJK_RE.test(ch);
  }
  function isAlphabetic(ch) {
    return LETTER_RE.test(ch);
  }
  function isAlnum(ch) {
    return ALNUM_RE.test(ch);
  }
  function isWhitespace(ch) {
    return WS_RE.test(ch);
  }
  function isWordish(s) {
    return LETTER_ANY_RE.test(s);
  }
  function foldChar(ch) {
    if (ch === '’' || ch === '‘') return "'";
    if (ch === '‐' || ch === '‑') return '-';
    return ch;
  }
  function wordNorm(t, lang) {
    if (!isWordish(t)) return '';
    return podicNorm(t, lang);
  }

  function getJaVocab(state) {
    if (state.vocabCache.has('ja')) return state.vocabCache.get('ja');
    const set = new Set();
    const pack = state.packs.get('ja');
    if (pack && pack.db) {
      try {
        const rows = sqlAll(pack.db,
          "SELECT norm FROM entry WHERE norm <> '' UNION SELECT form_norm FROM form WHERE form_norm <> ''");
        for (const r of rows) if (r[0]) set.add(String(r[0]));
      } catch (_) {}
    }
    for (const ud of state.userDict) {
      if (ud.lang === 'ja' && ud.norm) set.add(ud.norm);
    }
    state.vocabCache.set('ja', set);
    return set;
  }

  function tokenizePodic(lang, text, vocab) {
    const ja = lang === 'ja';
    const MAX = 16;
    const lines = String(text == null ? '' : text).split('\n');
    return lines.map((line) => {
      const cs = Array.from(line).map(foldChar);
      const toks = [];
      let i = 0;
      while (i < cs.length) {
        const c = cs[i];
        if (isWhitespace(c)) {
          if (toks.length > 0) toks[toks.length - 1].space_after = true;
          i++;
          continue;
        }
        if (ja) {
          const maxLen = Math.min(MAX, cs.length - i);
          let hit = null;
          for (let len = maxLen; len >= 1; len--) {
            const sub = cs.slice(i, i + len).join('');
            const n = podicNorm(sub, lang);
            if (vocab && vocab.has(n)) { hit = { len, n, t: sub }; break; }
          }
          if (hit) {
            toks.push({ t: hit.t, is_word: true, norm: hit.n, space_after: false });
            i += hit.len;
          } else {
            const t = cs[i];
            toks.push({
              t,
              is_word: isAlphabetic(t),
              norm: wordNorm(t, lang),
              space_after: false,
            });
            i++;
          }
          continue;
        }
        if (isCjk(c)) {
          let j = i + 1;
          while (j < cs.length && isCjk(cs[j])) j++;
          if (lang === 'zh') {
            for (let k = i; k < j; k++) {
              const t = cs[k];
              toks.push({
                t,
                is_word: isAlphabetic(t),
                norm: wordNorm(t, lang),
                space_after: false,
              });
            }
          } else {
            toks.push({ t: cs.slice(i, j).join(''), is_word: false, norm: '', space_after: false });
          }
          i = j;
          continue;
        }
        if (isAlnum(c)) {
          let j = i + 1;
          while (j < cs.length) {
            const x = cs[j];
            if (isAlnum(x) && !isCjk(x)) {
              j++;
            } else if ((x === "'" || x === '-') && j > i && j + 1 < cs.length &&
              isAlphabetic(cs[j - 1]) && isAlphabetic(cs[j + 1])) {
              j++;
            } else {
              break;
            }
          }
          const t = cs.slice(i, j).join('');
          toks.push({
            t,
            is_word: isWordish(t),
            norm: wordNorm(t, lang),
            space_after: false,
          });
          i = j;
          continue;
        }
        let j = i + 1;
        while (j < cs.length && !isAlnum(cs[j]) && !isWhitespace(cs[j]) && !isCjk(cs[j])) j++;
        toks.push({ t: cs.slice(i, j).join(''), is_word: false, norm: '', space_after: false });
        i = j;
      }
      return toks;
    });
  }

  function ensureLangRegistered(state, lang) {
    return state.settings.languages.some((l) => l.code === lang);
  }

  function tokenizeForState(state, lang, text) {
    if (!ensureLangRegistered(state, lang)) {
      const err = new Error('语种 ' + lang + ' 未在语言列表中（设置 → 语言 添加）');
      err.status = 400;
      throw err;
    }
    const vocab = lang === 'ja' ? getJaVocab(state) : null;
    return tokenizePodic(lang, text, vocab);
  }

  // ==================== Article extraction (simple Readability fallback) ====================
  function extractArticleFromHtml(html) {
    let src = String(html || '');
    if (src.includes('id="js_content"')) {
      src = src.replace('visibility: hidden; opacity: 0;', '');
    }
    const doc = new DOMParser().parseFromString(src, 'text/html');
    const titleEl = doc.querySelector('title') || doc.querySelector('h1');
    const title = (titleEl && titleEl.textContent ? titleEl.textContent : '').trim();
    const root = doc.querySelector('article') || doc.querySelector('main') || doc.body;
    if (!root) throw new Error('解析失败: 页面无正文节点');
    const junk = root.querySelectorAll('script,style,noscript,iframe,svg,canvas,nav,header,footer,aside,form,button');
    junk.forEach((el) => el.remove());
    const blockTags = new Set(['P', 'DIV', 'SECTION', 'ARTICLE', 'MAIN', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'LI', 'BLOCKQUOTE', 'PRE', 'TR', 'TABLE', 'UL', 'OL', 'DD', 'DT', 'FIGCAPTION']);
    const parts = [];
    const walk = (node) => {
      if (node.nodeType === 3) {
        parts.push(node.nodeValue || '');
        return;
      }
      if (node.nodeType !== 1) return;
      const tag = node.tagName;
      if (tag === 'BR') { parts.push('\n'); return; }
      const isBlock = blockTags.has(tag);
      if (isBlock) parts.push('\n');
      for (const ch of Array.from(node.childNodes)) walk(ch);
      if (isBlock) parts.push('\n');
    };
    walk(root);
    let text = parts.join(' ')
      .replace(/[ \t\f\v\u00a0]+/g, ' ')
      .replace(/ *\n */g, '\n')
      .replace(/\n{3,}/g, '\n\n')
      .trim();
    if (Array.from(text).length < 100) {
      const err = new Error('抓不到正文：页面可能需要 JS 渲染或需要登录，请手动复制粘贴');
      err.status = 422;
      throw err;
    }
    return { title, content: text, chars: Array.from(text).length };
  }

  // ==================== Request body helpers ====================
  function reqBodyText(body) {
    if (!body) return '';
    if (body.kind === 'text') return body.text == null ? '' : String(body.text);
    if (body.kind === 'base64') return b64ToBytes(body.dataBase64);
    return '';
  }

  function reqBodyTextStr(body) {
    if (!body) return '';
    if (body.kind === 'text') return body.text == null ? '' : String(body.text);
    return '';
  }

  function reqBodyJson(body) {
    const t = reqBodyTextStr(body);
    if (!t) return {};
    try {
      return JSON.parse(t);
    } catch (_) {
      const err = new Error('请求 JSON 解析失败');
      err.status = 400;
      throw err;
    }
  }

  // ==================== API routing ====================
  async function handlePodicRequest(state, req) {
    const method = String(req.method || 'GET').toUpperCase();
    const url = new URL(req.url || '/api/', 'http://podic.local');
    const fullPath = url.pathname || '/';
    const path = fullPath.startsWith('/api') ? fullPath.slice(4) || '/' : fullPath;
    const q = url.searchParams;

    const langsOf = () => {
      const raw = q.get('langs');
      if (raw != null && raw !== '') {
        return raw.split(',').map((x) => x.trim());
      }
      return state.settings.languages.map((l) => l.code);
    };

    try {
      // ---- health / packs ----
      if (method === 'GET' && path === '/health') {
        return jsonResp({ ok: true, langs: Array.from(state.packs.keys()).sort() });
      }
      if (method === 'GET' && path === '/packs') {
        const packs = Array.from(state.packs.values()).map((p) => p.info)
          .sort((a, b) => (a.lang < b.lang ? -1 : a.lang > b.lang ? 1 : 0));
        return jsonResp({ packs });
      }
      if (method === 'POST' && path === '/packs/import') {
        const b = req.body;
        let entries = [];
        if (b && b.kind === 'formData' && Array.isArray(b.entries)) entries = b.entries;
        const fileEntry = entries.find((e) => e && e.name === 'file');
        if (!fileEntry) return textResp(400, '缺少 file 字段');
        let bytes = null;
        if (fileEntry.dataBase64 != null) bytes = b64ToBytes(fileEntry.dataBase64);
        else if (fileEntry.text != null) bytes = new TextEncoder().encode(String(fileEntry.text));
        else if (fileEntry.bytes) bytes = new Uint8Array(fileEntry.bytes);
        if (!bytes) return textResp(400, '缺少 file 字段');
        const SQL = await getSqlModule();
        let db;
        try {
          db = new SQL.Database(bytes);
        } catch (err) {
          return textResp(400, String((err && err.message) || err));
        }
        let info;
        try {
          info = readPackInfo(db, '');
        } catch (err) {
          try { db.close(); } catch (_) {}
          return textResp(400, String((err && err.message) || err));
        }
        info.file_name = (info.pack_id || 'pack') + '-' + (info.version || '0') + '.db';
        state.packs.set(info.lang, { info, db, fileName: info.file_name });
        state.vocabCache.delete(info.lang);
        return jsonResp(info);
      }
      if (method === 'GET' && path === '/packs/updates') {
        return jsonResp({ updates: [] });
      }
      if (method === 'GET' && path === '/packs/catalog') {
        return jsonResp({ catalog: [] });
      }
      if (method === 'GET' && path === '/packs/speed-test') {
        return textResp(502, '源不可用: 浏览器内离线运行');
      }
      if (method === 'POST' && path === '/packs/install') {
        return {
          status: 200,
          body: sseEvent({ type: 'error', message: '浏览器内离线运行，暂不支持在线安装词典包' }),
          contentType: 'text/event-stream; charset=utf-8',
        };
      }
      const packDel = path.match(/^\/packs\/([^/]+)$/);
      if (method === 'DELETE' && packDel) {
        const lang = decodeURIComponent(packDel[1]);
        const old = state.packs.get(lang);
        if (old) {
          try { old.db.close(); } catch (_) {}
          state.packs.delete(lang);
          state.vocabCache.delete(lang);
        }
        return jsonResp({ ok: true });
      }

      // ---- lookup / suggest / reverse / examples / attributions ----
      if (method === 'GET' && (path === '/lookup' || path === '/suggest' || path === '/reverse' || path === '/examples')) {
        const langs = langsOf();
        const qText = q.get('q') || '';
        if (path === '/lookup') {
          const limitRaw = parseInt(q.get('limit') || '20', 10);
          const limit = Number.isNaN(limitRaw) ? 20 : limitRaw;
          const exact = q.get('exact') === '1';
          return jsonResp({ items: podicLookup(state, langs, qText, limit, exact) });
        }
        if (path === '/suggest') {
          const limitRaw = parseInt(q.get('limit') || '8', 10);
          const limit = Number.isNaN(limitRaw) ? 8 : limitRaw;
          return jsonResp({ items: podicSuggest(state, langs, qText, limit) });
        }
        if (path === '/reverse') {
          const limitRaw = parseInt(q.get('limit') || '20', 10);
          const limit = Number.isNaN(limitRaw) ? 20 : limitRaw;
          return jsonResp({ items: podicReverse(state, langs, qText, limit) });
        }
        // examples
        const lang = q.get('lang') || '';
        const idRaw = q.get('id');
        const id = parseInt(idRaw == null ? '' : idRaw, 10);
        if (Number.isNaN(id)) return textResp(400, 'id 参数非法');
        const limitRaw = parseInt(q.get('limit') || '5', 10);
        const limit = Number.isNaN(limitRaw) ? 5 : limitRaw;
        return jsonResp({ items: podicExamples(state, lang, id, limit) });
      }
      if (method === 'GET' && path === '/attributions') {
        const list = [];
        const packs = Array.from(state.packs.values()).map((p) => p.info)
          .sort((a, b) => (a.lang < b.lang ? -1 : a.lang > b.lang ? 1 : 0));
        for (const pack of packs) {
          let arr = pack.sources;
          if (typeof arr === 'string') { try { arr = JSON.parse(arr); } catch (_) { arr = []; } }
          if (!Array.isArray(arr)) continue;
          for (const s of arr) {
            if (s && typeof s === 'object') {
              list.push({ name: s.name != null ? String(s.name) : '', s });
            }
          }
        }
        list.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
        const dedup = [];
        for (const it of list) {
          if (dedup.length && dedup[dedup.length - 1].name === it.name) continue;
          dedup.push(it);
        }
        return jsonResp({ sources: dedup.map((x) => x.s) });
      }

      // ---- settings ----
      if (method === 'GET' && path === '/settings') {
        const s = state.settings;
        return jsonResp({
          providers: s.providers.map(providerView),
          manifest_url: s.manifest_url,
          languages: s.languages,
          last_view: s.last_view,
          daily_sentence: s.daily_sentence,
          tts: s.tts,
        });
      }
      if (method === 'POST' && path === '/settings') {
        const input = reqBodyJson(req.body);
        const cur = state.settings;
        const candidate = JSON.parse(JSON.stringify({
          providers: cur.providers.map((p) => ({
            id: p.id, name: p.name, protocol: p.protocol, base_url: p.base_url,
            models: p.models || [], active_model: p.active_model || '',
            labels: p.labels || {}, max_tokens: p.max_tokens === undefined ? null : p.max_tokens,
            thinking: p.thinking || '', _apiKey: p._apiKey || '',
          })),
          manifest_url: cur.manifest_url,
          languages: cur.languages,
          last_view: cur.last_view,
          daily_sentence: cur.daily_sentence,
          tts: cur.tts,
          prompts: cur.prompts,
        }));
        if (input.providers !== undefined && input.providers !== null) {
          if (!Array.isArray(input.providers)) return textResp(400, 'providers 必须是数组');
          const providers = [];
          for (const p of input.providers) {
            const old = cur.providers.find((o) => o.id === p.id);
            const oldKey = old ? (old._apiKey || '') : '';
            const incomingKey = p.api_key == null ? '' : String(p.api_key);
            const apiKey = (!incomingKey || incomingKey.includes('•')) ? oldKey : incomingKey;
            providers.push({
              id: String(p.id || ''),
              name: String(p.name || ''),
              protocol: p.protocol === 'anthropic' ? 'anthropic' : 'openai',
              base_url: String(p.base_url || ''),
              models: Array.isArray(p.models) ? p.models.map(String) : [],
              active_model: String(p.active_model || ''),
              labels: (p.labels && typeof p.labels === 'object') ? p.labels : {},
              max_tokens: p.max_tokens === undefined ? null : p.max_tokens,
              thinking: String(p.thinking || ''),
              _apiKey: apiKey,
            });
          }
          candidate.providers = providers;
        }
        if (input.manifest_url !== undefined && input.manifest_url !== null) candidate.manifest_url = String(input.manifest_url);
        if (input.languages !== undefined && input.languages !== null) {
          const langs = input.languages;
          if (!Array.isArray(langs)) return textResp(400, 'languages 必须是数组');
          if (langs.length === 0) return textResp(400, '至少保留一种语言');
          const seen = new Set();
          const out = [];
          for (const l of langs) {
            const code = String(l && l.code != null ? l.code : '').trim();
            const name = String(l && l.name != null ? l.name : '').trim();
            if (!/^[a-z]{2,4}$/.test(code)) return textResp(400, '语言码 "' + code + '" 不合法（2-4 位小写字母）');
            if (code === 'main' || code === 'temp' || code === 'auto') return textResp(400, '语言码 "' + code + '" 是保留名');
            if (!name) return textResp(400, '语言 "' + code + '" 缺少显示名');
            if (seen.has(code)) return textResp(400, '语言码 "' + code + '" 重复');
            seen.add(code);
            const shortRaw = l && l.short != null ? String(l.short).trim() : '';
            out.push({ code, name, short: shortRaw || null });
          }
          candidate.languages = out;
        }
        if (input.last_view !== undefined && input.last_view !== null) {
          candidate.last_view = String(input.last_view).trim();
        }
        if (input.daily_sentence !== undefined && input.daily_sentence !== null) candidate.daily_sentence = input.daily_sentence;
        if (input.tts !== undefined && input.tts !== null) candidate.tts = input.tts;
        if (input.prompts !== undefined && input.prompts !== null) candidate.prompts = input.prompts;
        state.settings = candidate;
        return jsonResp({ ok: true });
      }
      if (method === 'POST' && path === '/settings/test-provider') {
        const input = reqBodyJson(req.body);
        const found = state.settings.providers.some((p) => p.id === input.provider_id);
        if (!found) return textResp(400, '找不到 Provider');
        return jsonResp({ ok: false, error: '浏览器内离线运行，未配置外部 AI 服务' });
      }
      if (method === 'GET' && path === '/prompts') {
        return jsonResp({ tasks: [] });
      }

      // ---- favorites ----
      if (method === 'GET' && path === '/favorites') {
        return jsonResp({ items: state.favorites.slice().sort((a, b) => b.id - a.id) });
      }
      if (method === 'POST' && path === '/favorites') {
        const input = reqBodyJson(req.body);
        const lang = String(input.lang || '');
        const headword = String(input.headword || '');
        const norm = String(input.norm || '');
        let snapshot = null;
        if (input.snapshot !== undefined && input.snapshot !== null) {
          try { snapshot = JSON.stringify(input.snapshot); } catch (_) { snapshot = null; }
        }
        let existing = state.favorites.find((f) => f.lang === lang && f.norm === norm);
        if (existing) {
          return jsonResp({ id: existing.id, created: false, mastery: existing.mastery });
        }
        const id = state.nextFavId++;
        const fav = {
          id, lang, headword, norm, snapshot, note: null, mastery: 1, created_at: nowSql(),
        };
        state.favorites.push(fav);
        return jsonResp({ id, created: true, mastery: 1 });
      }
      const favReview = path.match(/^\/favorites\/(\d+)\/review$/);
      if (method === 'POST' && favReview) {
        const id = parseInt(favReview[1], 10);
        const input = reqBodyJson(req.body);
        const session = String(input.session_id || '').trim();
        if (!session || session.length > 64) return textResp(400, 'session_id 非法');
        const ans = input.answer || {};
        if (ans.text != null && String(ans.text).length > 128) return textResp(400, '答案过长');
        if (ans.selected_key != null && String(ans.selected_key).length > 128) return textResp(400, 'selected_key 非法');
        const retry = input.phase === 'retry';
        const fav = state.favorites.find((f) => f.id === id);
        if (!fav) return textResp(404, '生词不存在或已被移除');
        const kind = String(ans.kind || '');
        let correct;
        if (kind === 'choice') {
          correct = ans.selected_key != null && String(ans.selected_key) === ('favorite:' + id);
        } else if (kind === 'typed') {
          correct = ans.text != null && answerKey(String(ans.text)) === answerKey(fav.headword);
        } else if (kind === 'surrender') {
          correct = false;
        } else {
          return textResp(400, 'answer.kind 非法（choice/typed/surrender）');
        }
        const before = fav.mastery;
        if (retry) {
          return jsonResp({
            correct, expected_headword: fav.headword,
            mastery_before: before, mastery_after: before,
            applied: false, duplicate: false,
          });
        }
        const rkey = session + '\u0000' + id;
        if (state.reviews.has(rkey)) {
          const r = state.reviews.get(rkey);
          return jsonResp({
            correct: r.correct, expected_headword: fav.headword,
            mastery_before: r.before, mastery_after: r.after,
            applied: false, duplicate: true,
          });
        }
        const delta = correct ? (ans.hinted ? 0 : 1) : -1;
        const after = Math.max(1, Math.min(4, before + delta));
        fav.mastery = after;
        state.reviews.set(rkey, { correct, before, after });
        return jsonResp({
          correct, expected_headword: fav.headword,
          mastery_before: before, mastery_after: after,
          applied: true, duplicate: false,
        });
      }
      const favDel = path.match(/^\/favorites\/(\d+)$/);
      if (method === 'DELETE' && favDel) {
        const id = parseInt(favDel[1], 10);
        const i = state.favorites.findIndex((f) => f.id === id);
        if (i >= 0) state.favorites.splice(i, 1);
        return jsonResp({ ok: true });
      }

      // ---- overlays ----
      if (path === '/ai/overlay') {
        if (method === 'GET') {
          const lang = q.get('lang') || '';
          const headword = q.get('headword') || '';
          const overlays = {};
          for (const ov of state.overlays.values()) {
            if (ov.lang === lang && ov.headword === headword) {
              overlays[ov.kind] = { content: ov.content, created_at: ov.created_at };
            }
          }
          return jsonResp({ overlays });
        }
        if (method === 'POST') {
          const input = reqBodyJson(req.body);
          const lang = String(input.lang || '');
          const headword = String(input.headword || '');
          const kind = String(input.kind || '');
          const content = String(input.content == null ? '' : input.content);
          const model = String(input.model == null ? '' : input.model);
          const key = lang + '\u0000' + headword + '\u0000' + kind;
          state.overlays.set(key, {
            lang, headword, kind, content, model, created_at: nowSql(),
          });
          return jsonResp({ ok: true });
        }
        if (method === 'DELETE') {
          const lang = q.get('lang') || '';
          const headword = q.get('headword') || '';
          const kind = q.get('kind') || '';
          state.overlays.delete(lang + '\u0000' + headword + '\u0000' + kind);
          return jsonResp({ ok: true });
        }
      }

      // ---- AI ----
      if (method === 'POST' && path === '/ai/run') {
        const input = reqBodyJson(req.body);
        const provider = state.settings.providers.find((p) => p.id === input.provider_id);
        if (!provider) return textResp(400, '找不到 Provider ' + String(input.provider_id || ''));
        const model = (input.model && String(input.model)) || provider.active_model || '';
        if (!model) return textResp(400, '该 Provider 未配置模型');
        const taskId = 'ai-browser-' + (++state.aiSeq);
        return {
          status: 200,
          body: sseEvent({ type: 'start', task_id: taskId }) +
            sseEvent({ type: 'error', message: '浏览器内离线运行，暂不支持调用外部 AI 服务' }),
          contentType: 'text/event-stream; charset=utf-8',
        };
      }
      if (method === 'POST' && path === '/ai/cancel') {
        return jsonResp({ ok: true });
      }

      // ---- reader: tokenize / url fetch / extract ----
      if (method === 'POST' && path === '/reader/tokenize') {
        const input = reqBodyJson(req.body);
        const lang = String(input.lang || '');
        const text = String(input.text == null ? '' : input.text);
        if (Array.from(text).length > 200000) return textResp(400, '文章过长（上限 20 万字符）');
        const paragraphs = tokenizeForState(state, lang, text);
        return jsonResp({ paragraphs });
      }
      if (method === 'POST' && path === '/reader/fetch') {
        const input = reqBodyJson(req.body);
        const rawUrl = String(input.url == null ? '' : input.url).trim();
        if (!/^https?:\/\//i.test(rawUrl)) return textResp(400, '只支持 http/https 链接');
        let parsed;
        try { parsed = new URL(rawUrl); } catch (_) { return textResp(400, '链接格式不对'); }
        if (!parsed.hostname) return textResp(400, '链接缺少主机名');
        let resp;
        try {
          resp = await fetch(rawUrl, {
            headers: {
              accept: 'text/html,application/xhtml+xml',
              'accept-language': 'zh-CN,zh;q=0.9,en;q=0.8',
            },
          });
        } catch (err) {
          return textResp(502, '抓取失败: ' + String((err && err.message) || err));
        }
        if (!resp.ok) return textResp(502, '页面返回 ' + resp.status);
        let html;
        try {
          html = await resp.text();
        } catch (err) {
          return textResp(502, '读取失败: ' + String((err && err.message) || err));
        }
        if (new TextEncoder().encode(html).length > 8 * 1024 * 1024) return textResp(502, '页面过大（>8MB）');
        if (html.includes('wappoc_appmsgcaptcha')) {
          return textResp(422, '微信风控要求环境校验，直接抓取过不去。请手动复制粘贴');
        }
        try {
          const res = extractArticleFromHtml(html);
          return jsonResp(res);
        } catch (err) {
          return textResp(err.status || 422, String((err && err.message) || err));
        }
      }
      if (method === 'POST' && path === '/reader/extract') {
        const input = reqBodyJson(req.body);
        const rawUrl = String(input.url == null ? '' : input.url).trim();
        const html = String(input.html == null ? '' : input.html);
        if (!/^https?:\/\//i.test(rawUrl)) return textResp(400, '只支持 http/https 链接');
        if (Array.from(html).length > 4000000) return textResp(400, '页面内容过大');
        try {
          const res = extractArticleFromHtml(html);
          return jsonResp(res);
        } catch (err) {
          return textResp(err.status || 422, String((err && err.message) || err));
        }
      }

      // ---- articles ----
      const articlePayload = (a, paragraphs) => ({
        id: a.id, lang: a.lang, title: a.title,
        char_count: a.char_count, token_count: a.token_count, created_at: a.created_at,
        content: a.content, paragraphs,
      });
      if (method === 'GET' && path === '/articles') {
        const articles = state.articles.slice().sort((a, b) => b.id - a.id).map((a) => ({
          id: a.id, lang: a.lang, title: a.title,
          char_count: a.char_count, token_count: a.token_count, created_at: a.created_at,
        }));
        return jsonResp({ articles });
      }
      if (method === 'POST' && path === '/articles') {
        const input = reqBodyJson(req.body);
        const lang = String(input.lang || '');
        const title = String(input.title == null ? '' : input.title).trim();
        const content = String(input.content == null ? '' : input.content);
        if (Array.from(content).length > 200000) return textResp(400, '文章过长（上限 20 万字符）');
        const paragraphs = tokenizeForState(state, lang, content);
        const tokenCount = paragraphs.reduce((n, p) => n + p.length, 0);
        const a = {
          id: state.nextArticleId++,
          lang, title, content,
          tokens_json: JSON.stringify(paragraphs),
          char_count: Array.from(content).length,
          token_count: tokenCount,
          created_at: nowSql(),
        };
        state.articles.push(a);
        return jsonResp({ article: articlePayload(a, paragraphs) });
      }
      const artMatch = path.match(/^\/articles\/(\d+)$/);
      if (artMatch) {
        const id = parseInt(artMatch[1], 10);
        if (method === 'GET') {
          const a = state.articles.find((x) => x.id === id);
          if (!a) return textResp(404, '文章不存在');
          let paragraphs;
          try { paragraphs = JSON.parse(a.tokens_json); } catch (_) { paragraphs = tokenizeForState(state, a.lang, a.content); a.tokens_json = JSON.stringify(paragraphs); }
          return jsonResp({ article: articlePayload(a, paragraphs) });
        }
        if (method === 'PUT') {
          const a = state.articles.find((x) => x.id === id);
          if (!a) return textResp(404, '文章不存在');
          const input = reqBodyJson(req.body);
          const lang = String(input.lang || '');
          const title = String(input.title == null ? '' : input.title).trim();
          const content = String(input.content == null ? '' : input.content);
          if (Array.from(content).length > 200000) return textResp(400, '文章过长（上限 20 万字符）');
          const paragraphs = tokenizeForState(state, lang, content);
          a.lang = lang; a.title = title; a.content = content;
          a.tokens_json = JSON.stringify(paragraphs);
          a.char_count = Array.from(content).length;
          a.token_count = paragraphs.reduce((n, p) => n + p.length, 0);
          return jsonResp({ article: articlePayload(a, paragraphs) });
        }
        if (method === 'DELETE') {
          const i = state.articles.findIndex((x) => x.id === id);
          if (i >= 0) state.articles.splice(i, 1);
          return jsonResp({ ok: true });
        }
      }

      // ---- user dictionary ----
      if (method === 'GET' && path === '/user-dict') {
        const lang = q.has('lang') ? q.get('lang') : null;
        const qs = q.get('q') || '';
        const ql = qs.toLowerCase();
        const entries = state.userDict
          .filter((ud) => {
            if (lang !== null && ud.lang !== lang) return false;
            if (!qs) return true;
            const hw = String(ud.headword || '').toLowerCase();
            const nm = String(ud.norm || '').toLowerCase();
            return hw.includes(ql) || nm.includes(ql);
          })
          .slice()
          .sort((a, b) => b.id - a.id)
          .map((ud) => ({
            id: ud.id, lang: ud.lang, norm: ud.norm, headword: ud.headword,
            reading: ud.reading, pos: ud.pos, senses: ud.senses,
            source: ud.source, model: ud.model, cache_key: ud.cache_key,
            created_at: ud.created_at,
          }));
        return jsonResp({ entries });
      }
      if (method === 'POST' && path === '/user-dict') {
        const input = reqBodyJson(req.body);
        const senses = input.senses;
        if (!Array.isArray(senses)) return textResp(400, 'senses 必须是数组');
        for (const s of senses) {
          if (!s || typeof s !== 'object' || typeof s.zh !== 'string' || !s.zh.trim()) {
            return textResp(400, 'senses 每项必须含非空 zh 字段');
          }
        }
        const sensesStr = JSON.stringify(senses);
        const posArr = Array.isArray(input.pos) ? input.pos : null;
        const posStr = (posArr && posArr.length > 0) ? JSON.stringify(posArr) : null;
        const headword = String(input.headword == null ? '' : input.headword).trim();
        if (!headword) return textResp(400, 'headword 不能为空');
        const langRaw = String(input.lang || '');
        const norm = podicNorm(headword, langRaw);
        const readingRaw = input.reading == null ? '' : String(input.reading).trim();
        const reading = readingRaw || null;
        const source = input.source != null ? String(input.source) : 'ai';
        const model = input.model != null ? String(input.model) : null;
        const cacheKey = input.cache_key != null ? String(input.cache_key) : null;
        let existing = state.userDict.find((ud) => ud.lang === langRaw && ud.norm === norm);
        let id;
        let created;
        if (existing) {
          id = existing.id;
          created = false;
          existing.headword = headword;
          existing.reading = reading;
          existing.pos = posStr;
          existing.senses = sensesStr;
          existing.source = source;
          existing.model = model;
          existing.cache_key = cacheKey;
        } else {
          id = state.nextUdId++;
          created = true;
          state.userDict.push({
            id, lang: langRaw, norm, headword, reading: reading,
            pos: posStr, senses: sensesStr, source, model: model,
            cache_key: cacheKey, created_at: nowSql(),
          });
        }
        // alt_norm inflection mirror
        if (input.alt_norm != null) {
          const altTrim = String(input.alt_norm).trim();
          if (altTrim) {
            const altNorm = podicNorm(altTrim, langRaw);
            if (altNorm && altNorm !== norm) {
              const existsForm = state.userDictForms.some((f) => f.form_norm === altNorm && f.ud_id === id && f.lang === langRaw);
              if (!existsForm) state.userDictForms.push({ form_norm: altNorm, ud_id: id, lang: langRaw });
            }
          }
        }
        state.vocabCache.delete(langRaw);
        return jsonResp({ id, created });
      }
      const udDel = path.match(/^\/user-dict\/(\d+)$/);
      if (method === 'DELETE' && udDel) {
        const id = parseInt(udDel[1], 10);
        const i = state.userDict.findIndex((ud) => ud.id === id);
        if (i >= 0) {
          const lang = state.userDict[i].lang;
          state.userDict.splice(i, 1);
          state.userDictForms = state.userDictForms.filter((f) => f.ud_id !== id);
          state.vocabCache.delete(lang);
        }
        return jsonResp({ ok: true });
      }

      // ---- word status ----
      if (method === 'GET' && path === '/word-status') {
        if (!q.has('lang')) return textResp(400, '缺少 lang');
        const lang = q.get('lang') || '';
        const m = state.wordStatus.get(lang);
        const statuses = {};
        if (m) for (const [k, v] of m.entries()) statuses[k] = v;
        return jsonResp({ statuses });
      }
      if (method === 'POST' && path === '/word-status') {
        const input = reqBodyJson(req.body);
        const status = String(input.status || '');
        if (status !== 'known' && status !== 'new' && status !== 'none') {
          return textResp(400, 'status 只能是 known / new / none');
        }
        const norm = input.norm == null ? '' : String(input.norm);
        if (norm === '') return textResp(400, 'norm 不能为空');
        const lang = String(input.lang || '');
        if (!state.wordStatus.has(lang)) state.wordStatus.set(lang, new Map());
        const m = state.wordStatus.get(lang);
        if (status === 'none') m.delete(norm);
        else m.set(norm, status);
        return jsonResp({ ok: true });
      }

      return textResp(404, 'Not Found');
    } catch (err) {
      if (err && (err.status === 400 || err.status === 404 || err.status === 422)) {
        return textResp(err.status, String(err.message || err));
      }
      console.error('[harmony-web] API error', method, req && req.url, err);
      return textResp(500, String((err && err.message) || err));
    }
  }

  // ==================== Parent message bridge ====================
  function findInstanceBySource(source) {
    const studio = window.__wasmanyStudio;
    if (!studio || typeof studio.getInstances !== 'function') return null;
    const list = studio.getInstances();
    for (const inst of list) {
      if (inst && inst._hwIframe && inst._hwIframe.contentWindow === source) return inst;
    }
    return null;
  }

  if (!window.__wasmanyHarmonyWebBridgeInstalled) {
    window.__wasmanyHarmonyWebBridgeInstalled = true;
    window.addEventListener('message', (ev) => {
      const d = ev.data;
      if (!d || typeof d !== 'object') return;
      if (d.__wasmanyHarmonyBridge === true) {
        // Native-style canGoBack notification from the embedded web app
        return;
      }
      if (d.__wasmanyPodicReq !== true) return;
      const inst = findInstanceBySource(ev.source);
      if (!inst || !inst._hwState) return;
      const state = inst._hwState;
      const source = ev.source;
      const run = async () => {
        let resp;
        try {
          resp = await handlePodicRequest(state, d);
        } catch (err) {
          resp = textResp(500, String((err && err.message) || err));
        }
        try {
          source.postMessage({
            __wasmanyPodicResp: true,
            id: d.id,
            status: resp.status,
            body: resp.body,
            contentType: resp.contentType,
          }, '*');
        } catch (_) {}
      };
      state.reqChain = (state.reqChain || Promise.resolve()).then(run).catch(() => {});
    });
  }

  // ==================== HAP extraction & srcdoc assembly ====================
  function mimeForPath(p) {
    const lo = String(p || '').toLowerCase();
    if (lo.endsWith('.js')) return 'text/javascript';
    if (lo.endsWith('.css')) return 'text/css';
    if (lo.endsWith('.html')) return 'text/html';
    if (lo.endsWith('.json') || lo.endsWith('.webmanifest')) return 'application/json';
    if (lo.endsWith('.svg')) return 'image/svg+xml';
    if (lo.endsWith('.png')) return 'image/png';
    if (lo.endsWith('.webp')) return 'image/webp';
    if (lo.endsWith('.jpg') || lo.endsWith('.jpeg')) return 'image/jpeg';
    if (lo.endsWith('.ico')) return 'image/x-icon';
    if (lo.endsWith('.woff2')) return 'font/woff2';
    if (lo.endsWith('.woff')) return 'font/woff';
    if (lo.endsWith('.ttf')) return 'font/ttf';
    return 'application/octet-stream';
  }

  function dataUrlForBytes(u8, relPath) {
    return 'data:' + mimeForPath(relPath) + ';base64,' + bytesToB64(u8);
  }

  function normalizeAssetRef(ref) {
    let r = String(ref || '').trim();
    if (!r) return '';
    r = r.replace(/[?#].*$/, '');
    r = r.replace(/^\.\//, '');
    while (r.startsWith('/')) r = r.slice(1);
    return r;
  }

  function escapeScriptClose(s) {
    return String(s).replace(/<\/script/gi, '<\\/script');
  }
  function escapeStyleClose(s) {
    return String(s).replace(/<\/style/gi, '<\\/style');
  }

  function buildSrcdoc(html, webFiles) {
    const dec = new TextDecoder('utf-8');
    let out = String(html || '');

    // Inline stylesheet links
    out = out.replace(/<link\b([^>]*?)>/gi, (m, attrs) => {
      const rel = ((attrs.match(/\brel\s*=\s*["']?([^"'\s>]+)/i) || [])[1] || '').toLowerCase();
      const hrefMatch = attrs.match(/\bhref\s*=\s*["']([^"']+)["']/i) || attrs.match(/\bhref\s*=\s*([^\s>]+)/i);
      const href = hrefMatch ? hrefMatch[1] : '';
      const relPath = normalizeAssetRef(href);
      const bytes = relPath ? webFiles.get(relPath) : null;
      if (!bytes) return m;
      if (rel === 'stylesheet') {
        return '<style>' + escapeStyleClose(dec.decode(bytes)) + '</style>';
      }
      if (rel === 'icon' || rel === 'apple-touch-icon' || rel === 'shortcut icon' || rel === 'mask-icon') {
        const data = dataUrlForBytes(bytes, relPath);
        return '<link rel="' + rel + '" href="' + data + '">';
      }
      if (rel === 'manifest') {
        // Manifest references root-absolute icon paths; embedded app doesn't need PWA install metadata.
        return '';
      }
      return m;
    });

    // Inline module/classic scripts with src
    out = out.replace(/<script\b([^>]*?)\bsrc\s*=\s*["']([^"']+)["']([^>]*)><\/script>/gi, (m, pre, src, post) => {
      const relPath = normalizeAssetRef(src);
      const bytes = relPath ? webFiles.get(relPath) : null;
      if (!bytes) return m;
      const attrs = (pre + ' ' + post).replace(/\bcrossorigin(\s*=\s*["'][^"']*["'])?/gi, '').trim();
      const typeIsModule = /\btype\s*=\s*["']module["']/i.test(attrs);
      const code = escapeScriptClose(dec.decode(bytes));
      // The bundled app is self-contained; execute as classic inline script if module type is absent.
      return '<script' + (typeIsModule ? ' type="module"' : '') + '>\n' + code + '\n</script>';
    });

    // Inject bridge pre-script right after <head>
    const pre = '<script>(' + podicPreScript.toString() + ')();</script>';
    if (/<head\b[^>]*>/i.test(out)) {
      out = out.replace(/<head\b[^>]*>/i, (m) => m + pre);
    } else if (/<html\b[^>]*>/i.test(out)) {
      out = out.replace(/<html\b[^>]*>/i, (m) => m + '<head>' + pre + '</head>');
    } else {
      out = pre + out;
    }
    return out;
  }

  async function initHarmonyWeb(inst, snap) {
    const fsApi = window.__wasmanyFS;
    if (!fsApi || typeof fsApi.parseZipCentralDirectory !== 'function' || typeof fsApi.extractZipEntryBytes !== 'function') {
      throw new Error('文件系统 ZIP 解析能力不可用');
    }
    let bytes = inst.spec && inst.spec.bytes;
    if (!bytes && inst.spec && inst.spec.appDir && typeof fsApi.loadInstalledAppBytes === 'function') {
      const loaded = await fsApi.loadInstalledAppBytes(inst.spec.appDir);
      if (loaded && loaded.bytes) bytes = loaded.bytes;
    }
    if (!bytes) throw new Error('缺少 HAP/HPA 包数据');
    const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);

    // Resolve inner HAP for .hpa / .app bundles
    let baseU8 = u8;
    let entries = fsApi.parseZipCentralDirectory(u8);
    const innerHap = entries.find((e) => /^[^/]+\.hap$/i.test(e.name)) ||
      entries.find((e) => /\.hap$/i.test(e.name) && !String(e.name).includes('/'));
    if (innerHap) {
      try {
        const ib = await fsApi.extractZipEntryBytes(u8, innerHap);
        if (ib && ib.byteLength > 100) {
          // For STORED inner .hap this is a zero-copy subarray view into the outer HPA.
          baseU8 = ib;
          entries = fsApi.parseZipCentralDirectory(ib);
        }
      } catch (err) {
        console.warn('[harmony-web] inner HAP extract failed', err);
      }
    }

    // Load web assets (small) eagerly so HTML inlining is synchronous
    const webFiles = new Map();
    const packEntries = [];
    for (const e of entries) {
      const n = String(e.name || '');
      if (n.startsWith(WEB_ROOT)) {
        const rel = n.slice(WEB_ROOT.length);
        if ((e.uncompSize || 0) > 16 * 1024 * 1024) continue;
        try {
          const b = await fsApi.extractZipEntryBytes(baseU8, e);
          if (b) webFiles.set(rel, b);
        } catch (err) {
          console.warn('[harmony-web] failed to read web asset', n, err);
        }
      } else if (n.startsWith(PACKS_ROOT) && /\.db$/i.test(n)) {
        packEntries.push(e);
      }
    }
    const entryRel = snap.webEntry ? String(snap.webEntry).replace(/^\/+/, '').replace(/^resources\/rawfile\/web\//, '') : 'index.html';
    const htmlBytes = webFiles.get(entryRel) || webFiles.get('index.html');
    if (!htmlBytes) throw new Error('HAP 中缺少 Web 入口文件: ' + entryRel);

    // Open bundled dictionary packs via sql.js
    const state = createPodicState();
    if (packEntries.length > 0) {
      let SQL;
      try {
        SQL = await getSqlModule();
      } catch (err) {
        console.warn('[harmony-web] sql.js init failed', err);
      }
      if (SQL) {
        for (const e of packEntries) {
          try {
            const nb = await fsApi.extractZipEntryBytes(baseU8, e);
            if (!nb) continue;
            const db = new SQL.Database(nb);
            const fileName = String(e.name).split('/').pop();
            const info = readPackInfo(db, fileName);
            if (state.packs.has(info.lang)) {
              // Keep first/only per lang similar to attach order; skip duplicates.
              try { db.close(); } catch (_) {}
              continue;
            }
            state.packs.set(info.lang, { info, db, fileName });
          } catch (err) {
            console.warn('[harmony-web] skipped invalid pack', e.name, err);
          }
        }
      }
    }
    inst._hwState = state;

    const srcdoc = buildSrcdoc(new TextDecoder('utf-8').decode(htmlBytes), webFiles);
    inst._hwSrcdoc = srcdoc;
    if (inst._hwIframe) {
      inst._hwIframe.addEventListener('load', () => {
        if (inst._hwLoading) inst._hwLoading.style.display = 'none';
      }, { once: true });
      inst._hwIframe.srcdoc = srcdoc;
    }
  }

  // ==================== Renderer ====================
  function el(tag, styles, text) {
    const d = document.createElement(tag);
    if (styles) d.style.cssText = styles;
    if (text != null) d.textContent = text;
    return d;
  }

  function updateHeader(inst, snap) {
    const h = inst._hwHeader;
    if (!h) return;
    const isHpa = String(snap.packageFormat || 'hap').toLowerCase() === 'hpa';
    h.title.textContent = snap.appName || 'HarmonyOS Web App';
    h.sub.textContent = (isHpa ? 'HPA' : 'HAP') + ' · ' + (snap.arkVmVersion || 'ArkTS') + ' · ' + (snap.bundleName || '') + ' · Web';
    if (snap.iconDataUri && h.iconImg) {
      h.iconImg.src = snap.iconDataUri;
      h.iconImg.style.display = 'block';
      if (h.iconFallback) h.iconFallback.style.display = 'none';
    }
  }

  function render(inst, snap) {
    if (!inst || !inst.elScreen || !snap) return;
    const key = String(snap.webEntry || '') + '|' + String(snap.bundleName || '') + '|' +
      String(snap.appName || '') + '|' +
      String((inst.spec && (inst.spec.originalName || inst.spec.name || inst.spec.appDir)) || '');
    if (inst._hwKey === key && inst._hwWrap && inst.elScreen.contains(inst._hwWrap)) {
      updateHeader(inst, snap);
      return;
    }
    // Teardown previous web app instance if any
    if (inst._hwState) {
      for (const p of inst._hwState.packs.values()) {
        try { if (p && p.db) p.db.close(); } catch (_) {}
      }
      inst._hwState = null;
    }
    inst._hwKey = key;
    inst._hwIframe = null;
    inst._hwLoading = null;
    inst._hwHeader = null;
    inst.elScreen.innerHTML = '';

    const primary = snap.themePrimary || '#0A59F7';
    const wrap = el('div', 'position:absolute;inset:0;display:flex;flex-direction:column;background:#f7f9f4;overflow:hidden;font-family:-apple-system,BlinkMacSystemFont,"HarmonyOS Sans","PingFang SC",sans-serif;');
    wrap.className = 'harmony-webapp-view';

    const bar = el('div', 'display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 12px;background:#ffffff;border-bottom:1px solid rgba(148,163,184,0.22);flex-shrink:0;');
    const left = el('div', 'display:flex;align-items:center;gap:9px;min-width:0;');
    let iconImg = null;
    let iconFallback = null;
    if (snap.iconDataUri) {
      iconImg = document.createElement('img');
      iconImg.src = snap.iconDataUri;
      iconImg.alt = '';
      iconImg.style.cssText = 'width:30px;height:30px;border-radius:8px;object-fit:cover;flex-shrink:0;';
      left.appendChild(iconImg);
    } else {
      iconFallback = el('div', 'width:30px;height:30px;border-radius:8px;background:' + primary + ';color:#fff;display:flex;align-items:center;justify-content:center;font-weight:800;font-size:12px;flex-shrink:0;', 'HM');
      left.appendChild(iconFallback);
    }
    const titles = el('div', 'min-width:0;');
    const isHpa = String(snap.packageFormat || 'hap').toLowerCase() === 'hpa';
    const titleEl = el('div', 'font-size:13.5px;font-weight:700;color:#0f172a;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;', snap.appName || 'HarmonyOS Web App');
    const subEl = el('div', 'font-size:10.5px;color:#64748b;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;',
      (isHpa ? 'HPA' : 'HAP') + ' · ' + (snap.arkVmVersion || 'ArkTS') + ' · ' + (snap.bundleName || '') + ' · Web');
    titles.appendChild(titleEl);
    titles.appendChild(subEl);
    left.appendChild(titles);
    bar.appendChild(left);
    const pill = el('span', 'font-size:10px;padding:2px 7px;border-radius:999px;background:rgba(10,89,247,0.12);color:' + primary + ';font-weight:700;flex-shrink:0;', 'HarmonyOS Web');
    bar.appendChild(pill);
    wrap.appendChild(bar);

    const stage = el('div', 'position:relative;flex:1;min-height:0;background:#ffffff;overflow:hidden;');
    const iframe = document.createElement('iframe');
    iframe.className = 'harmony-webapp-frame';
    iframe.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock');
    iframe.title = snap.appName || 'HarmonyOS Web App';
    iframe.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;border:0;background:#f7f9f4;display:block;';
    stage.appendChild(iframe);

    const loading = el('div', 'position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;background:#f7f9f4;color:#334155;font-size:13px;font-weight:600;z-index:2;');
    const spin = document.createElement('div');
    spin.className = 'spinner';
    spin.style.cssText = 'width:26px;height:26px;border-radius:50%;border:3px solid rgba(148,163,184,0.3);border-top-color:#bf3a18;animation:spin 0.75s linear infinite;';
    loading.appendChild(spin);
    const loadText = el('div', '', '加载 HAP Web 应用…');
    loading.appendChild(loadText);
    stage.appendChild(loading);
    wrap.appendChild(stage);
    inst.elScreen.appendChild(wrap);

    inst._hwWrap = wrap;
    inst._hwIframe = iframe;
    inst._hwLoading = loading;
    inst._hwHeader = { title: titleEl, sub: subEl, iconImg, iconFallback };
    updateHeader(inst, snap);

    // Resolve package bytes asynchronously then inject srcdoc
    inst._hwInitPromise = initHarmonyWeb(inst, snap).catch((err) => {
      console.error('[harmony-web] init failed', err);
      loadText.textContent = 'HAP Web 应用加载失败: ' + String((err && err.message) || err);
      const sp = loading.querySelector('.spinner');
      if (sp) sp.style.display = 'none';
    });
  }

  window.__wasmanyHarmonyWeb = { render };
})();
