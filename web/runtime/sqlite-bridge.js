// Browser SQLite C-API bridge for WasmAny (backed by sql.js).
// Works identically in Web Workers (self) and Window contexts.
(function (global) {
  const enc = new TextEncoder();

  function parseSQLParams(sql) {
    let count = 0;
    const named = Object.create(null);
    let inSingle = false;
    let inDouble = false;
    for (let i = 0; i < sql.length; i++) {
      const ch = sql[i];
      if (ch === "'" && !inDouble) {
        if (inSingle && sql[i + 1] === "'") {
          i++;
          continue;
        }
        inSingle = !inSingle;
        continue;
      }
      if (ch === '"' && !inSingle) {
        inDouble = !inDouble;
        continue;
      }
      if (inSingle || inDouble) continue;
      if (ch === '?') {
        count++;
        let j = i + 1;
        while (j < sql.length && sql[j] >= '0' && sql[j] <= '9') j++;
        if (j > i + 1) {
          const idx = parseInt(sql.slice(i + 1, j), 10);
          if (idx > count) count = idx;
          i = j - 1;
        }
      } else if (ch === ':' || ch === '@' || ch === '$') {
        let j = i + 1;
        while (j < sql.length && /[A-Za-z0-9_]/.test(sql[j])) j++;
        if (j > i + 1) {
          const name = sql.slice(i, j);
          if (!named[name]) {
            count++;
            named[name] = count;
          }
          i = j - 1;
        }
      }
    }
    return { count, named };
  }

  function createBridge(SQL) {
    const dbsByPath = new Map();
    const handles = new Map();
    const stmts = new Map();
    let nextHandle = 1;
    let nextStmt = 1;

    function normPath(p) {
      return String(p || ':memory:').replace(/\/+/g, '/');
    }
    function getDB(h) { return handles.get(h); }
    function getStmt(s) { return stmts.get(s); }

    return {
      resetAll() {
        for (const s of stmts.values()) {
          try { s.stmt.free(); } catch (_) {}
        }
        stmts.clear();
        for (const entry of dbsByPath.values()) {
          try { entry.db.close(); } catch (_) {}
        }
        dbsByPath.clear();
        handles.clear();
      },
      open(path) {
        const key = normPath(path);
        let entry = dbsByPath.get(key);
        if (!entry) {
          entry = { db: new SQL.Database(), lastErr: '' };
          dbsByPath.set(key, entry);
        }
        const h = nextHandle++;
        handles.set(h, entry);
        return { handle: h, rc: 0 };
      },
      close(h) {
        handles.delete(h);
        return 0;
      },
      exec(h, sql) {
        const entry = getDB(h);
        if (!entry) return 1;
        try {
          entry.db.run(sql);
          entry.lastErr = '';
          return 0;
        } catch (err) {
          entry.lastErr = String((err && err.message) || err);
          return 1;
        }
      },
      prepare(h, sql) {
        const entry = getDB(h);
        if (!entry) return { stmt: 0, rc: 1 };
        try {
          const stmt = entry.db.prepare(sql);
          const { count, named } = parseSQLParams(sql);
          let colNames = [];
          try { colNames = stmt.getColumnNames() || []; } catch (_) {}
          const id = nextStmt++;
          stmts.set(id, {
            entry, stmt, sql, paramCount: count, named,
            params: Object.create(null), bound: false, row: null, colNames,
          });
          entry.lastErr = '';
          return { stmt: id, rc: 0 };
        } catch (err) {
          entry.lastErr = String((err && err.message) || err);
          return { stmt: 0, rc: 1 };
        }
      },
      step(id) {
        const s = getStmt(id);
        if (!s) return 1;
        try {
          if (!s.bound) {
            const keys = Object.keys(s.params);
            if (keys.length > 0 || s.paramCount > 0) {
              let maxIdx = s.paramCount;
              for (const k of keys) {
                const n = Number(k);
                if (n > maxIdx) maxIdx = n;
              }
              if (maxIdx > 0) {
                const arr = new Array(maxIdx).fill(null);
                for (const k of keys) {
                  const n = Number(k);
                  if (n >= 1) arr[n - 1] = s.params[k];
                }
                s.stmt.bind(arr);
              }
            }
            s.bound = true;
          }
          const hasRow = s.stmt.step();
          if (hasRow) {
            s.row = s.stmt.get();
            if (!s.colNames.length) {
              try { s.colNames = s.stmt.getColumnNames() || []; } catch (_) {}
            }
            return 100;
          }
          s.row = null;
          return 101;
        } catch (err) {
          s.entry.lastErr = String((err && err.message) || err);
          s.row = null;
          return 1;
        }
      },
      reset(id) {
        const s = getStmt(id);
        if (!s) return 1;
        try {
          s.stmt.reset();
          s.bound = false;
          s.row = null;
          return 0;
        } catch (err) {
          s.entry.lastErr = String((err && err.message) || err);
          return 1;
        }
      },
      finalize(id) {
        const s = getStmt(id);
        if (!s) return 0;
        try { s.stmt.free(); } catch (_) {}
        stmts.delete(id);
        return 0;
      },
      bindNull(id, idx) { const s = getStmt(id); if (!s) return 1; s.params[idx] = null; s.bound = false; return 0; },
      bindInt(id, idx, v) { const s = getStmt(id); if (!s) return 1; s.params[idx] = v | 0; s.bound = false; return 0; },
      bindDouble(id, idx, v) { const s = getStmt(id); if (!s) return 1; s.params[idx] = Number(v); s.bound = false; return 0; },
      bindText(id, idx, v) { const s = getStmt(id); if (!s) return 1; s.params[idx] = String(v); s.bound = false; return 0; },
      bindBlob(id, idx, u8) {
        const s = getStmt(id); if (!s) return 1;
        s.params[idx] = u8 instanceof Uint8Array ? u8 : new Uint8Array(u8);
        s.bound = false;
        return 0;
      },
      bindParamCount(id) { const s = getStmt(id); return s ? s.paramCount : 0; },
      bindParamIndex(id, name) { const s = getStmt(id); return s ? (s.named[name] || 0) : 0; },
      colCount(id) { const s = getStmt(id); if (!s) return 0; return s.row ? s.row.length : s.colNames.length; },
      colName(id, idx) { const s = getStmt(id); return s ? (s.colNames[idx] || '') : ''; },
      colType(id, idx) {
        const s = getStmt(id);
        if (!s || !s.row || idx < 0 || idx >= s.row.length) return 5;
        const v = s.row[idx];
        if (v === null || v === undefined) return 5;
        if (typeof v === 'number') return Number.isInteger(v) ? 1 : 2;
        if (typeof v === 'string') return 3;
        if (v instanceof Uint8Array) return 4;
        return 3;
      },
      colInt(id, idx) { const s = getStmt(id); if (!s || !s.row || s.row[idx] == null) return 0; return Number(s.row[idx]) | 0; },
      colDouble(id, idx) {
        const s = getStmt(id);
        if (!s || !s.row || s.row[idx] == null) return 0;
        const n = Number(s.row[idx]);
        return Number.isFinite(n) ? n : 0;
      },
      colText(id, idx) {
        const s = getStmt(id);
        if (!s || !s.row || s.row[idx] == null) return null;
        const v = s.row[idx];
        return v instanceof Uint8Array ? new TextDecoder().decode(v) : String(v);
      },
      colBlob(id, idx) {
        const s = getStmt(id);
        if (!s || !s.row || s.row[idx] == null) return null;
        const v = s.row[idx];
        return v instanceof Uint8Array ? v : enc.encode(String(v));
      },
      colBytes(id, idx) {
        const s = getStmt(id);
        if (!s || !s.row || s.row[idx] == null) return 0;
        const v = s.row[idx];
        return v instanceof Uint8Array ? v.byteLength : enc.encode(String(v)).byteLength;
      },
      changes(h) {
        const entry = getDB(h);
        if (!entry) return 0;
        try { return entry.db.getRowsModified(); } catch (_) { return 0; }
      },
      lastInsertRowid(h) {
        const entry = getDB(h);
        if (!entry) return 0;
        try {
          const r = entry.db.exec('SELECT last_insert_rowid()');
          return r && r[0] && r[0].values[0] ? Number(r[0].values[0][0]) : 0;
        } catch (_) {
          return 0;
        }
      },
      errmsg(h) {
        const entry = getDB(h);
        return (entry && entry.lastErr) ? entry.lastErr : 'not an error';
      },
    };
  }

  global.createWasmAnySQLiteBridge = createBridge;
})(typeof globalThis !== 'undefined' ? globalThis : self);
