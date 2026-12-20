const assert = require('node:assert/strict');

module.exports = async ({ page, card, launch, id, click, capture }) => {
  const external = [];
  page.on('request', req => {
    if (req.url().includes('docs.example.invalid') || /\/(boot\.js|color\.css|data\?v=1)/.test(req.url())) {
      external.push(req.url());
    }
  });
  await launch(id);
  const check = async (frame, name) => {
    const text = frame.getByText(name + ' 201 ' + name + ' 内容', { exact: true });
    await text.waitFor({ timeout: 8000 });
    await frame.locator('body[data-cookie="ok"]').waitFor({ timeout: 5000 });
    assert.equal(await text.evaluate(el => getComputedStyle(el).color), 'rgb(15, 84, 97)');
    assert.equal(await text.evaluate(async () => (await fetch('./missing')).status), 404);
  };
  try {
    const inline = card.frameLocator('iframe.webview-frame');
    await check(inline.nth(0), 'Legacy');
    await check(inline.nth(1), 'Modern');
    const owners = ['Left', 'Right'];
    for (const [i, owner] of owners.entries()) {
      assert.equal(await inline.nth(i).locator('body').evaluate((body, name) => {
        window.clientBridge.save(name);
        return body.dataset.owner;
      }, owner), owner);
    }
    const ids = await page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances()[0];
      return app.snapshot.android.root.children.filter(n => n.webHtml).map(n => [n.id, n.webRevision]);
    });
    assert.equal(ids.length, 2);
    await page.waitForFunction(async ({ ids, owners }) => {
      const app = window.__wasmanyStudio.getInstances()[0];
      for (const [i, [viewId, revision]] of ids.entries()) {
        const value = await app.callWorker('webCallJSInterface', {
          viewId, revision, iface: 'clientBridge', method: 'read', argsJSON: '[""]',
        });
        if (value !== owners[i]) return false;
      }
      return true;
    }, { ids, owners }, { timeout: 5000 });
    for (const [i, owner] of owners.entries()) {
      await inline.nth(i).locator('body[data-reply="' + owner + '"]').waitFor({ timeout: 5000 });
    }
    await capture('web-client');
    await click('Full document');
    await check(card.frameLocator('iframe.webview-full-frame'), 'Modern');
    const full = card.frameLocator('iframe.webview-full-frame');
    assert.equal(await full.locator('p').evaluate(() => {
      if (window.removed) return 'still attached';
      window.clientBridge.save('updated');
      return window.clientBridge.label();
    }), 'Attached');
    await page.waitForFunction(async () => {
      const app = window.__wasmanyStudio.getInstances()[0];
      return (await app.callWorker('webCallJSInterface', {
        iface: 'clientBridge', method: 'read', argsJSON: '[""]',
      })) === 'updated';
    }, null, { timeout: 5000 });
    await full.locator('body[data-reply="Attached"]').waitFor({ timeout: 5000 });
    assert.deepEqual(external, []);
    console.log('Two WebView clients, per-document JSON evaluation callbacks, full page, relative scripts, CSS imports, headers, status and session cookies passed');
  } catch (err) {
    console.error('External requests', external, await page.evaluate(() =>
      window.__wasmanyStudio.getInstances()[0]?.logs.slice(-15)));
    for (const frame of page.frames().slice(1)) {
      console.error(await frame.evaluate(() => document.body?.innerText.slice(0, 150)).catch(() => 'detached'));
    }
    throw err;
  }
};
