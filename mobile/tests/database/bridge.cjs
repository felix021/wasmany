// Run directly under Node against the same sql.js binary loaded by the Worker.
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { gunzipSync } = require('node:zlib');
const initSqlJs = require('../../../web/runtime/sql-wasm.js');
require('../../../web/runtime/sqlite-bridge.js');

async function test() {
  const wasmBinary = gunzipSync(readFileSync(require.resolve('../../../web/runtime/sql-wasm.wasm.gz')));
  const SQL = await initSqlJs({ wasmBinary });
  assert.throws(
    () => globalThis.createWasmAnySQLiteBridge({ Database: function FakeDB() {} }),
    /missing wasmAnyFileView/
  );
  const bridge = globalThis.createWasmAnySQLiteBridge(SQL);
  const query = (h, text) => {
    const { stmt, rc } = bridge.prepare(h, text);
    assert.equal(rc, 0, bridge.errmsg(h));
    assert.equal(bridge.step(stmt), 100, bridge.errmsg(h));
    const value = bridge.colText(stmt, 0);
    assert.equal(bridge.finalize(stmt), 0);
    return value;
  };
  const exec = (h, text) => assert.equal(bridge.exec(h, text), 0, bridge.errmsg(h));
  const journalModes = ['delete', 'truncate', 'persist', 'memory', 'wal'];
  for (const mode of journalModes) {
    const images = [];
    const path = '/private/app/test.db';
    const { handle: h, isNew } = bridge.open(path, null, data => images.push(data));
    assert.equal(isNew, true);
    assert.equal(query(h, 'PRAGMA journal_mode=' + mode), mode);
    exec(h, 'CREATE TABLE item(id INTEGER PRIMARY KEY, data BLOB)');
    const initial = images.length;
    assert.ok(initial > 0);
    const { stmt } = bridge.prepare(h, 'INSERT INTO item(data) VALUES(?)');
    assert.equal(bridge.close(h), 5);
    const write = n => {
      assert.equal(bridge.bindBlob(stmt, 1, Uint8Array.of(0, n, 255)), 0);
      assert.equal(bridge.step(stmt), 101, bridge.errmsg(h));
      assert.equal(bridge.reset(stmt), 0);
    };
    exec(h, 'BEGIN IMMEDIATE');
    for (let i = 0; i < 100; i++) write(i);
    assert.equal(images.length, initial, 'dirty data published');
    exec(h, 'SAVEPOINT inner_write');
    write(222);
    exec(h, 'ROLLBACK TO inner_write; RELEASE inner_write');
    assert.equal(images.length, initial);
    exec(h, 'COMMIT');
    assert.equal(images.length, initial + 1);
    assert.equal(bridge.lastInsertRowid(h), 101);
    assert.equal(bridge.changes(h), 1);
    assert.equal(query(h, 'SELECT count(*) FROM item'), '100');
    assert.equal(images.length, initial + 1);
    write(170);
    assert.equal(images.length, initial + 2);
    exec(h, 'BEGIN; DELETE FROM item; ROLLBACK');
    assert.equal(images.length, initial + 2);
    assert.equal(bridge.finalize(stmt), 0);
    assert.equal(bridge.exec(h, 'PRAGMA user_version=7; INSERT INTO missing VALUES(0)'), 1);
    assert.equal(images.length, initial + 3);
    exec(h, 'BEGIN; DELETE FROM item');
    assert.equal(bridge.close(h), 0);
    assert.equal(images.length, initial + 3);
    bridge.resetAll();
    const saved = images.at(-1);
    const { handle: reopened, isNew: fresh } = bridge.open(path, saved, data => images.push(data));
    assert.equal(fresh, false);
    assert.equal(query(reopened, 'PRAGMA user_version'), '7');
    assert.equal(query(reopened, 'SELECT count(*) FROM item'), '101');
    assert.equal(query(reopened, 'SELECT hex(data) FROM item WHERE id=101'), '00AAFF');
    assert.equal(bridge.close(reopened), 0);
    const ro = bridge.open(path, saved, null, 1).handle;
    assert.equal(bridge.exec(ro, 'DELETE FROM item'), 8);
    const del = bridge.prepare(ro, 'DELETE FROM item').stmt;
    assert.equal(bridge.step(del), 8);
    bridge.finalize(del);
    assert.equal(bridge.close(ro), 0);
    console.log(mode, 'transaction, savepoint, rollback, statement reuse, reload passed');
  }
  for (const mode of journalModes) {
    const path = '/private/app/combined-' + mode + '.db';
    let saved;
    const { handle: h } = bridge.open(path, null, image => { saved = image; });
    exec(h, 'PRAGMA page_size=512; PRAGMA cache_size=4');
    assert.equal(query(h, 'PRAGMA journal_mode=' + mode), mode);
    exec(h, 'CREATE TABLE item(flag, pad); '
      + 'WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<100) '
      + 'INSERT INTO item SELECT 0, zeroblob(400) FROM n');
    // The first statement commits. The last statement dirties enough pages
    // to spill to disk but leaves the second transaction open.
    exec(h, 'UPDATE item SET flag=1 WHERE rowid=1; BEGIN; UPDATE item SET flag=99 WHERE rowid>1');
    const sum = "SELECT sum(flag) || ',' || sum(flag=99) FROM item";
    assert.equal(query(h, sum), '9802,99', mode + ' live transaction');
    const reader = bridge.open(path, saved, null, 1).handle;
    assert.equal(query(reader, sum), '1,0', mode + ' persisted image included dirty pages or dropped the first commit');
    assert.equal(bridge.close(reader), 0);
    bridge.resetAll();

    const restored = bridge.open(path, saved, null, 1).handle;
    assert.equal(query(restored, sum), '1,0', mode + ' reset lost the first commit');
    assert.equal(bridge.close(restored), 0);
  }

  {
    const path = '/private/app/wal-reader.db';
    let saved;
    const { handle: h } = bridge.open(path, null, image => { saved = image; });
    exec(h, 'CREATE TABLE item(value); INSERT INTO item VALUES(1),(2)');
    assert.equal(query(h, 'PRAGMA journal_mode=wal'), 'wal');
    const { stmt: cursor, rc } = bridge.prepare(h, 'SELECT value FROM item ORDER BY rowid');
    assert.equal(rc, 0);
    assert.equal(bridge.step(cursor), 100);
    assert.equal(bridge.colInt(cursor, 0), 1);

    exec(h, 'BEGIN; INSERT INTO item VALUES(3); COMMIT');
    const reader = bridge.open(path, saved, null, 1).handle;
    assert.equal(query(reader, 'SELECT count(*) FROM item'), '3', 'WAL commit waited for the live cursor');
    assert.equal(bridge.close(reader), 0);
    assert.equal(bridge.colInt(cursor, 0), 1, 'snapshot invalidated the live cursor');
    bridge.resetAll();

    const restored = bridge.open(path, saved, null, 1).handle;
    assert.equal(query(restored, 'SELECT count(*) FROM item'), '3', 'reset with a live WAL cursor dropped a commit');
    assert.equal(bridge.close(restored), 0);
  }
  console.log('mixed committed and pending statements in five journal modes, and WAL reset with live cursor passed');

  {
    let saved;
    const path = '/private/app/spill.db';
    const h = bridge.open(path, null, image => { saved = image; }).handle;
    exec(h, 'PRAGMA page_size=512; PRAGMA cache_size=4; PRAGMA journal_mode=WAL; CREATE TABLE item(data)');
    exec(h, 'BEGIN; WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<100) '
      + 'INSERT INTO item SELECT zeroblob(400) FROM n; ROLLBACK');
    exec(h, 'INSERT INTO item VALUES(1)');
    bridge.resetAll();
    const reader = bridge.open(path, saved, null, 1).handle;
    assert.equal(query(reader, 'SELECT count(*) FROM item'), '1', 'short commit after WAL spill');
    bridge.close(reader);
  }
  const first = bridge.open(':memory:').handle;
  const second = bridge.open(':memory:').handle;
  exec(first, 'CREATE TABLE t(a)');
  assert.equal(bridge.exec(second, 'SELECT * FROM t'), 1);
  bridge.resetAll();
  const writes = [];
  const a = bridge.open('/a', null, () => writes.push('a')).handle;
  const b = bridge.open('/a', null, () => writes.push('b')).handle;
  exec(a, 'CREATE TABLE t(a)');
  assert.equal(bridge.close(a), 0);
  exec(b, 'INSERT INTO t VALUES(1)');
  assert.deepEqual(writes, ['a', 'b']);
  bridge.resetAll();
}
test().catch(error => { console.error(error); process.exitCode = 1; });
