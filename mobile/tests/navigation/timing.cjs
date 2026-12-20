// Pass a page-local function to each batch so the timer excludes Playwright IPC.
// Resolve on the expected DOM change, before paint.
function clickTimer(page) {
  return page.evaluateHandle(() => {
    const app = window.__wasmanyStudio.getInstances()[0];
    return (button, ready) => new Promise((resolve, reject) => {
      if (!button) {
        reject(new Error('navigation button missing'));
        return;
      }
      const timer = setTimeout(() => {
        observer.disconnect();
        reject(new Error('navigation timed out'));
      }, 5000);
      const observer = new MutationObserver(() => {
        if (!ready()) return;
        const elapsed = performance.now() - start;
        observer.disconnect();
        clearTimeout(timer);
        resolve(elapsed);
      });
      observer.observe(app.elScreen, { childList: true, subtree: true });
      const start = performance.now();
      button.click();
    });
  });
}

function navigationTimings(values) {
  values.sort((a, b) => a - b);
  const middle = Math.floor(values.length / 2);
  const medianMs = values.length % 2 ? values[middle] : (values[middle - 1] + values[middle]) / 2;
  return { medianMs, p95Ms: values[Math.ceil(values.length * 0.95) - 1], maxMs: values.at(-1) };
}

module.exports = { clickTimer, navigationTimings };
