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

  function verifyPatchedSQL(SQL) {
    if (!SQL || typeof SQL.Database !== 'function') {
      throw new Error('WasmAny SQLite bridge: invalid sql.js module');
    }
    if (SQL.__wasmAnyVerified) return;
    const proto = SQL.Database.prototype;
    if (typeof proto.wasmAnyFileView !== 'function' || typeof proto.wasmAnyRestoreWAL !== 'function') {
      throw new Error('WasmAny SQLite bridge: sql-wasm.js is missing wasmAnyFileView / wasmAnyRestoreWAL patches');
    }
    const probe = new SQL.Database();
    let recovery = null;
    try {
      probe.exec('CREATE TABLE __wasmany_probe(v INTEGER); PRAGMA journal_mode=WAL; INSERT INTO __wasmany_probe VALUES (42);');
      const mainView = probe.wasmAnyFileView();
      const walView = probe.wasmAnyFileView('-wal');
      if (!(mainView instanceof Uint8Array) || mainView.byteLength < 100 || mainView[18] !== 2) {
        throw new Error('WasmAny SQLite bridge: wasmAnyFileView() failed WAL header smoke check');
      }
      if (!(walView instanceof Uint8Array) || walView.byteLength <= 32) {
        throw new Error('WasmAny SQLite bridge: wasmAnyFileView("-wal") failed sidecar smoke check');
      }
      recovery = new SQL.Database(mainView.slice());
      recovery.wasmAnyRestoreWAL(walView);
      const rows = recovery.exec('SELECT v FROM __wasmany_probe');
      if (rows[0]?.values?.[0]?.[0] !== 42) {
        throw new Error('WasmAny SQLite bridge: wasmAnyRestoreWAL() failed WAL recovery smoke check');
      }
    } finally {
      if (recovery) {
        try { recovery.close(); } catch (_) {}
      }
      try { probe.close(); } catch (_) {}
    }
    Object.defineProperty(SQL, '__wasmAnyVerified', { value: true, configurable: true });
  }

  function createBridge(SQL) {
    verifyPatchedSQL(SQL);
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

    // SQLite changes the big-endian file change counter on a rollback-journal
    // commit. No SQL parsing, cloning, or statement invalidation on reads.
    function changeCounter(bytes) {
      return bytes.length < 100 ? null : (bytes[24] << 24) | (bytes[25] << 16) | (bytes[26] << 8) | bytes[27];
    }

    // A live cursor can prevent a checkpoint even after COMMIT succeeded.
    // Let SQLite recover a private copy, ignoring uncommitted trailing frames.
    function snapshotWAL(image, wal) {
      const copy = new SQL.Database(image);
      try {
        copy.wasmAnyRestoreWAL(wal);
        copy.exec('PRAGMA schema_version');
        const result = copy.exec('PRAGMA main.wal_checkpoint(TRUNCATE)');
        if (result[0]?.values[0][0] !== 0) throw new Error('WAL recovery failed');
        return copy.wasmAnyFileView().slice();
      } finally { copy.close(); }
    }

    function publish(entry) {
      if (!entry.sinks.size) return;
      const db = entry.db;
      let image = db.wasmAnyFileView();
      if (image.length < 100) return;
      if (image[18] !== 2) {
        if (changeCounter(image) === entry.version) return;
        const journal = db.wasmAnyFileView('-journal');
        if (journal?.length && journal[0]) return;
      }
      let checkpointed = false;
      // WAL commits can leave the page-1 counter unchanged.
      const wal = image[18] === 2 && db.wasmAnyFileView('-wal');
      if (wal?.length > 32) {
        const view = new DataView(wal.buffer, wal.byteOffset, wal.length);
        const pageSize = view.getUint32(8);
        const frameSize = pageSize >= 512 ? 24 + pageSize : 0;
        const salt1 = view.getUint32(16);
        const salt2 = view.getUint32(20);
        // Rollback or a non-truncating checkpoint may leave stale frames beyond
        // the latest commit. Match both WAL header salts and align to frame size.
        let last = frameSize ? 32 + Math.floor((wal.length - 32) / frameSize) * frameSize - frameSize : -1;
        while (last >= 32) {
          if (view.getUint32(last + 8) === salt1 && view.getUint32(last + 12) === salt2 && view.getUint32(last + 4)) {
            break;
          }
          last -= frameSize;
        }
        const stamp = last >= 32 && [salt1, salt2, last, view.getUint32(last + 16), view.getUint32(last + 20)].join(':');
        let busy = false;
        try {
          const result = db.exec('PRAGMA main.wal_checkpoint(TRUNCATE)');
          busy = result[0]?.values[0][0] !== 0;
        } catch (err) {
          if (!/locked|busy/i.test(err.message)) throw err;
          busy = true;
        }
        if (busy) {
          if (!stamp || entry.savedWAL === stamp) return;
          const recovered = snapshotWAL(image, wal);
          entry.sinks.values().next().value(recovered);
          entry.savedWAL = stamp;
          entry.version = changeCounter(recovered);
          return;
        }
        image = db.wasmAnyFileView();
        checkpointed = entry.savedWAL !== stamp;
        entry.savedWAL = 0;
      }
      const version = changeCounter(image);
      if (!checkpointed && version === entry.version) return;
      // All handles for this path point to the same VFS in this Worker.
      const save = entry.sinks.values().next().value;
      save(image.slice());
      entry.version = version;
    }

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
      open(path, bytes, onCommit, flags = 6) {
        const name = normPath(path);
        const memory = name === ':memory:';
        const readOnly = (flags & 1) !== 0;
        const key = memory || readOnly ? Symbol(name) : name;
        let entry = dbsByPath.get(key);
        const isNew = !entry && (memory || !bytes?.length);
        if (!entry) {
          let db;
          try {
            db = new SQL.Database(memory ? undefined : bytes || undefined);
            if (readOnly) db.run('PRAGMA query_only=ON');
            entry = { db, key, lastErr: '', refs: 0, sinks: new Map(),
              version: changeCounter(db.wasmAnyFileView()), legacy: !memory && arguments.length === 1 };
            dbsByPath.set(key, entry);
          } catch (err) {
            db?.close();
            return { handle: 0, rc: 14, isNew: false };
          }
        }
        const h = nextHandle++;
        if (!memory && !readOnly && typeof onCommit === 'function') entry.sinks.set(h, onCommit);
        entry.refs++;
        handles.set(h, entry);
        return { handle: h, rc: 0, isNew };
      },
      close(h) {
        const entry = getDB(h);
        if (!entry) return 0;
        for (const stmt of stmts.values()) {
          if (stmt.handle === h) {
            entry.lastErr = 'unable to close due to unfinalized statements';
            return 5;
          }
        }
        if (entry.refs === 1 && !entry.legacy) {
          entry.db.close();
          dbsByPath.delete(entry.key);
        }
        entry.refs--;
        entry.sinks.delete(h);
        handles.delete(h);
        return 0;
      },
      exec(h, sql) {
        const entry = getDB(h);
        if (!entry) return 1;
        try {
          // A batch can commit and start spilling another transaction before
          // returning. Use SQLite's own statement boundaries, including triggers.
          if (entry.sinks.size && /;\s*\S/.test(sql)) {
            for (const statement of entry.db.iterateStatements(sql)) {
              while (statement.step()) { /* exec discards rows */ }
              publish(entry);
            }
          } else {
            entry.db.run(sql);
            publish(entry);
          }
          entry.lastErr = '';
          return 0;
        } catch (err) {
          entry.lastErr = String((err && err.message) || err);
          return /readonly/i.test(entry.lastErr) ? 8 : 1;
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
            entry, handle: h, stmt, sql, paramCount: count, named,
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
          s.entry.lastErr = '';
          if (hasRow) {
            s.row = s.stmt.get();
            if (!s.colNames.length) {
              try { s.colNames = s.stmt.getColumnNames() || []; } catch (_) {}
            }
            return 100;
          }
          s.row = null;
          publish(s.entry);
          return 101;
        } catch (err) {
          s.entry.lastErr = String((err && err.message) || err);
          s.row = null;
          return /readonly/i.test(s.entry.lastErr) ? 8 : 1;
        }
      },
      reset(id) {
        const s = getStmt(id);
        if (!s) return 1;
        try {
          s.stmt.reset();
          if (s.row) publish(s.entry);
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
        if (s.row) {
          try { publish(s.entry); } catch (err) {
            s.entry.lastErr = String((err && err.message) || err);
          }
        }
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
