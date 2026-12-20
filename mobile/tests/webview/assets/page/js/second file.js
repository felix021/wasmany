document.getElementById("status").textContent = globalThis.message + " scripts ready";
globalThis.configReady = fetch('./data/app%20config.json?tag=test#item')
  .then(response => response.json()).then(data => data.title, () => 'not loaded');
