const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');

module.exports = async function checkDatabase({ page, platform, id, open, install, launch, restart, expect, click, capture }) {
  const ios = platform === 'ios';
  const fresh = ios ? 'Fresh database' : 'V1 rows 0 creates 1 upgrades 0';
  const restored = ios ? 'Restored 1 record: café' : 'V2 rows 1 creates 1 upgrades 1';
  await launch(id);
  await expect(fresh);
  if (ios) {
    await click('Save records');
    await expect('Saved 1 record, rollback OK');
  } else {
    await click('Commit');
    await expect('V1 rows 1 creates 1 upgrades 0');
    await click('Memory');
    await expect('Memory isolated. V1 rows 1 creates 1 upgrades 0');
    await click('Rollback');
    await expect('V1 rows 1 creates 1 upgrades 0');
    await click('Upgrade');
    await expect(restored);
    await click('Fail upgrade');
    await expect('Failure rolled back. ' + restored);
    await click('Reopen');
    await expect(restored);
  }
  await restart();
  await expect(restored);
  await capture('database-reopened');
  const snapshot = await page.evaluate(async ({ id, ios }) => {
    const fs = window.__wasmanyFS;
    const app = (await fs.listInstalledApps()).find(a => a.id === id);
    const file = ios ? 'Library/Application Support/records.sqlite' : 'databases/journal.db';
    const bytes = await fs.osReadFile(app.appDir + '/data/sandbox/' + file);
    if (!bytes) throw new Error('No saved database at ' + file);
    return Array.from(bytes);
  }, { id, ios });
  // Decode the stored image independently from the engine that created it.
  execFileSync('python3', ['-c', `
import sqlite3, sys
db = sqlite3.connect(':memory:')
db.deserialize(sys.stdin.buffer.read())
assert db.execute('PRAGMA integrity_check').fetchall() == [('ok',)]
if sys.argv[1] == 'ios':
    assert db.execute('SELECT id, name, hex(payload) FROM records').fetchall() == [(1, 'café', '00FF410081')]
else:
    assert db.execute('PRAGMA user_version').fetchone() == (2,)
    assert db.execute('SELECT body, reviewed FROM records').fetchall() == [('saved', 0)]
    assert db.execute('SELECT kind FROM events ORDER BY rowid').fetchall() == [('create',), ('upgrade',)]
`, platform], { input: Buffer.from(snapshot) });
  const clone = await install(true);
  assert.notEqual(clone, id);
  await launch(clone);
  await expect(fresh);
  await open();
  await launch(id);
  await expect(restored);
  console.log(platform, 'SQLite commit, rollback, restart, integrity, clone and reload passed', snapshot.length, 'bytes');
};

if (require.main === module) {
  require('./bridge.cjs');
}
