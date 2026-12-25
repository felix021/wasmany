// WasmAny Browser OS — Multi-Platform Runtime Extension
// Extends WasmAny Studio & Virtual FS to natively install and render:
//   - Android App Bundles (.aab)
//   - Standard x86 / x86_64 POSIX Linux ELF binaries (.elf, .tar.gz)
//   - Win32 / Win64 PE executables & DirectX 9–12 3D games (.exe, .zip)
//   - HarmonyOS NEXT Stage & FA packages (.hap, .hpa)
(function () {
  'use strict';

  const EXTRA_PLATFORMS = ['linux', 'win32', 'harmony'];

  function detectBinaryFormat(bytes, fileName) {
    const lower = String(fileName || '').toLowerCase();
    const out = {
      isAAB: lower.endsWith('.aab'),
      isHarmony: /\.(hap|hpa|app)$/i.test(lower),
      isLinux: /\.(elf|tar\.gz|tgz)$/i.test(lower),
      isWindows: lower.endsWith('.exe'),
    };
    if (!bytes || bytes.byteLength < 4) return out;
    const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);

    // Raw ELF (\x7fELF) or gzipped tarball (.tar.gz)
    if (u8[0] === 0x7f && u8[1] === 0x45 && u8[2] === 0x4c && u8[3] === 0x46) {
      out.isLinux = true;
      return out;
    }
    if (u8[0] === 0x1f && u8[1] === 0x8b) {
      out.isLinux = true;
      return out;
    }
    // Raw Win32/Win64 PE ('MZ')
    if (u8[0] === 0x4d && u8[1] === 0x5a) {
      out.isWindows = true;
      return out;
    }
    // ZIP container inspection (.aab, .hap, .hpa, Windows .zip with .exe)
    if (u8[0] === 0x50 && u8[1] === 0x4b && u8.byteLength >= 22) {
      const dv = new DataView(u8.buffer, u8.byteOffset, u8.byteLength);
      const minPos = Math.max(0, u8.byteLength - 65557);
      let eocd = -1;
      for (let i = u8.byteLength - 22; i >= minPos; i--) {
        if (dv.getUint32(i, true) === 0x06054b50) { eocd = i; break; }
      }
      if (eocd >= 0) {
        const cdSize = dv.getUint32(eocd + 12, true);
        const cdOff = dv.getUint32(eocd + 16, true);
        const cdEnd = Math.min(u8.byteLength, cdOff + cdSize);
        const dec = new TextDecoder('utf-8');
        let pos = cdOff;
        while (pos + 46 <= cdEnd && dv.getUint32(pos, true) === 0x02014b50) {
          const nameLen = dv.getUint16(pos + 28, true);
          const extraLen = dv.getUint16(pos + 30, true);
          const commLen = dv.getUint16(pos + 32, true);
          const nameStart = pos + 46;
          if (nameStart + nameLen <= u8.byteLength) {
            const entry = dec.decode(u8.subarray(nameStart, nameStart + nameLen));
            const elow = entry.toLowerCase();
            if (entry === 'BundleConfig.pb' || entry === 'base/manifest/AndroidManifest.xml') {
              out.isAAB = true;
            } else if (entry === 'module.json' || entry === 'module.json5' || entry === 'pack.info' || elow.endsWith('.abc') || elow.endsWith('.hap')) {
              out.isHarmony = true;
            } else if (elow.endsWith('.exe') && !entry.endsWith('/')) {
              out.isWindows = true;
            }
          }
          pos = nameStart + nameLen + extraLen + commLen;
        }
      }
    }
    return out;
  }

  // 1. Hook Virtual File System (__wasmanyFS)
  function patchFS() {
    const fs = window.__wasmanyFS;
    if (!fs || fs.__multiPlatformPatched) return;
    fs.__multiPlatformPatched = true;

    const origDerive = fs.deriveDisplayName;
    fs.deriveDisplayName = function (fileName) {
      const cleaned = String(fileName || 'App').replace(/\.(aab|hap|hpa|app|exe|elf|zip|tar\.gz|tgz)$/i, '');
      return origDerive ? origDerive.call(this, cleaned) : cleaned;
    };

    const origInspect = fs.inspectAPKMetadata;
    if (typeof origInspect === 'function') {
      fs.inspectAPKMetadata = async function (bytes) {
        const base = await origInspect.call(this, bytes);
        const ext = detectBinaryFormat(bytes, '');
        if (ext.isAAB) {
          base.isAndroid = true;
          base.isAAB = true;
          base.isBundle = true;
        }
        Object.assign(base, ext);
        return base;
      };
    }

    const origInstall = fs.installApp;
    if (typeof origInstall === 'function') {
      fs.installApp = async function (spec) {
        const desiredPlat = spec && spec.platform;
        const meta = await origInstall.call(this, spec);
        if (meta && EXTRA_PLATFORMS.includes(desiredPlat)) {
          meta.platform = desiredPlat;
        }
        return meta;
      };
    }
  }

  // 2. Renderers for Linux POSIX, Win32/Win64 DirectX 9–12, and HarmonyOS NEXT ArkUI
  function renderAnsiToFragment(raw) {
    const frag = document.createDocumentFragment();
    const text = String(raw || '');
    const fgMap = {
      30:'#475569',31:'#f87171',32:'#4ade80',33:'#facc15',34:'#60a5fa',35:'#c084fc',36:'#22d3ee',37:'#e2e8f0',
      90:'#64748b',91:'#fca5a5',92:'#86efac',93:'#fde047',94:'#93c5fd',95:'#d8b4fe',96:'#67e8f9',97:'#ffffff'
    };
    let color = '';
    let bold = false;
    let last = 0;
    const re = /\x1b\[([0-9;]*)m/g;
    let m;
    const pushSeg = (seg) => {
      if (!seg) return;
      if (!color && !bold) {
        frag.appendChild(document.createTextNode(seg));
        return;
      }
      const sp = document.createElement('span');
      if (color) sp.style.color = color;
      if (bold) sp.style.fontWeight = '700';
      sp.textContent = seg;
      frag.appendChild(sp);
    };
    while ((m = re.exec(text)) !== null) {
      pushSeg(text.slice(last, m.index));
      last = re.lastIndex;
      const codes = (m[1] || '0').split(';').map((x) => parseInt(x || '0', 10));
      for (const c of codes) {
        if (c === 0) { color = ''; bold = false; }
        else if (c === 1) bold = true;
        else if (c === 22) bold = false;
        else if (fgMap[c]) color = fgMap[c];
        else if (c === 39) color = '';
      }
    }
    pushSeg(text.slice(last));
    return frag;
  }

  function stripAnsi(s) {
    return String(s || '').replace(/\x1b\[[0-9;]*[a-zA-Z]/g, '');
  }

  function renderLinuxNative(inst, snap) {
    inst.elScreen.innerHTML = '';
    const wrap = document.createElement('div');
    wrap.className = 'linux-runtime-view';
    wrap.style.cssText = 'position:absolute;inset:0;display:flex;flex-direction:column;background:#090d16;color:#e2e8f0;font-family:var(--mono,monospace);overflow:hidden;';

    const hdr = document.createElement('div');
    hdr.style.cssText = 'display:flex;align-items:center;justify-content:space-between;padding:8px 12px;background:#111827;border-bottom:1px solid rgba(148,163,184,0.2);font-size:11.5px;flex-shrink:0;';
    const statusBadge = snap.exited
      ? `<span style="color:${snap.exitCode === 0 ? '#4ade80' : '#f87171'};font-weight:700;">EXIT ${snap.exitCode}</span>`
      : `<span style="color:#38bdf8;font-weight:700;">RUNNING</span>`;
    hdr.innerHTML = `
      <div style="display:flex;align-items:center;gap:8px;">
        <span>🐧</span>
        <strong style="color:#f8fafc;">Linux POSIX (${(snap.arch || 'x86_64').toUpperCase()} ELF)</strong>
      </div>
      <div style="display:flex;align-items:center;gap:10px;color:#94a3b8;">
        <span>${Number(snap.steps || 0).toLocaleString()} steps</span>
        ${statusBadge}
      </div>
    `;
    wrap.appendChild(hdr);

    const argsBar = document.createElement('form');
    argsBar.className = 'linux-args-bar';
    argsBar.style.cssText = 'display:flex;align-items:center;gap:6px;padding:6px 10px;background:#0d1322;border-bottom:1px solid rgba(148,163,184,0.16);font-size:11.5px;flex-shrink:0;';
    const curArgs = Array.isArray(snap.args) && snap.args.length > 1 ? snap.args.slice(1).join(' ') : '';
    argsBar.innerHTML = `
      <span style="color:#94a3b8;white-space:nowrap;">argv:</span>
      <input type="text" class="linux-args-input" value="${curArgs.replace(/"/g, '&quot;')}" placeholder="命令行参数 (如 --help 或 host port)" style="flex:1;background:#020617;border:1px solid rgba(148,163,184,0.24);border-radius:6px;color:#e2e8f0;padding:4px 8px;font-family:inherit;font-size:11.5px;outline:none;" />
      <button class="btn btn-sm linux-rerun-btn" type="submit" style="font-size:11px;padding:3px 9px;">↻ 重新运行</button>
      <button class="btn btn-sm btn-ghost linux-copy-btn" type="button" title="复制终端输出" style="font-size:11px;padding:3px 7px;">📋</button>
    `;
    argsBar.onsubmit = (e) => {
      e.preventDefault();
      const rawArgs = argsBar.querySelector('.linux-args-input').value || '';
      inst.callWorker('sendStdin', { text: '\x00RERUN:' + rawArgs + '\n' })
        .then((sj) => inst.applySnapshotJSON(sj, true))
        .catch(() => {});
    };
    const copyBtn = argsBar.querySelector('.linux-copy-btn');
    if (copyBtn) {
      copyBtn.onclick = () => {
        const plain = stripAnsi((snap.stdout || '') + (snap.stderr ? '\n' + snap.stderr : ''));
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(plain).then(() => { copyBtn.textContent = '✓'; setTimeout(() => { copyBtn.textContent = '📋'; }, 1200); }).catch(() => {});
        }
      };
    }
    wrap.appendChild(argsBar);

    if (snap.hasFramebuffer && snap.frameDataUri) {
      const imgBox = document.createElement('div');
      imgBox.style.cssText = 'padding:8px;background:#020617;display:flex;justify-content:center;border-bottom:1px solid rgba(148,163,184,0.16);max-height:55%;';
      const img = document.createElement('img');
      img.src = snap.frameDataUri;
      img.style.cssText = 'max-width:100%;max-height:100%;object-fit:contain;border-radius:4px;';
      imgBox.appendChild(img);
      wrap.appendChild(imgBox);
    }

    const pre = document.createElement('pre');
    pre.className = 'linux-stdout-box';
    pre.style.cssText = 'flex:1;margin:0;padding:12px;overflow:auto;font-size:12.5px;line-height:1.5;white-space:pre-wrap;word-break:break-word;color:#d1fae5;';
    const rawCombined = (snap.stdout || '') + (snap.stderr ? ('\n\x1b[31m[stderr]\x1b[0m\n' + snap.stderr) : '');
    if (rawCombined) {
      pre.textContent = '';
      pre.appendChild(renderAnsiToFragment(rawCombined));
    } else {
      pre.textContent = '(Process completed with empty stdout)';
    }
    wrap.appendChild(pre);

    const inputBar = document.createElement('form');
    inputBar.style.cssText = 'display:flex;gap:6px;padding:8px 10px;background:#0f172a;border-top:1px solid rgba(148,163,184,0.18);flex-shrink:0;';
    inputBar.innerHTML = `
      <span style="color:#4ade80;font-weight:700;align-self:center;">$</span>
      <input type="text" placeholder="向标准输入 (stdin) 发送数据并回车…" style="flex:1;background:#020617;border:1px solid rgba(148,163,184,0.25);border-radius:6px;color:#f8fafc;padding:5px 8px;font-family:inherit;font-size:12px;outline:none;" />
      <button class="btn btn-sm btn-primary" type="submit" style="font-size:11px;padding:4px 10px;">发送</button>
    `;
    inputBar.onsubmit = (e) => {
      e.preventDefault();
      const inp = inputBar.querySelector('input');
      const txt = inp.value;
      if (!txt) return;
      inp.value = '';
      inst.callWorker('sendStdin', { text: txt + '\n' }).then((sj) => inst.applySnapshotJSON(sj, true)).catch(() => {});
    };
    wrap.appendChild(inputBar);
    inst.elScreen.appendChild(wrap);
  }

  function renderWin32Native(inst, snap) {
    inst.elScreen.innerHTML = '';
    const wrap = document.createElement('div');
    wrap.className = 'win32-runtime-view';
    wrap.tabIndex = 0;
    wrap.style.cssText = 'position:absolute;inset:0;display:flex;flex-direction:column;background:#0b1120;color:#f8fafc;outline:none;overflow:hidden;';

    const apiBadge = (snap.graphicsApi || snap.subsystem || 'win32').toUpperCase();
    const hdr = document.createElement('div');
    hdr.style.cssText = 'display:flex;align-items:center;justify-content:space-between;padding:7px 11px;background:linear-gradient(90deg,#0f172a,#1e293b);border-bottom:1px solid rgba(148,163,184,0.22);font-size:11.5px;flex-shrink:0;gap:8px;';
    const left = document.createElement('div');
    left.style.cssText = 'display:flex;align-items:center;gap:7px;min-width:0;';
    const winIcon = document.createElement('span');
    winIcon.textContent = '🪟';
    const titleEl = document.createElement('strong');
    titleEl.style.cssText = 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
    titleEl.textContent = snap.windowTitle || 'Windows App';
    const badgeEl = document.createElement('span');
    badgeEl.style.cssText = 'font-size:10px;padding:1px 6px;border-radius:5px;background:rgba(56,189,248,0.2);color:#38bdf8;font-weight:800;';
    badgeEl.textContent = `${(snap.arch || 'win64').toUpperCase()} · ${apiBadge}`;
    left.append(winIcon, titleEl, badgeEl);
    const right = document.createElement('div');
    right.style.cssText = 'display:flex;align-items:center;gap:8px;flex-shrink:0;color:#94a3b8;font-family:var(--mono,monospace);font-size:11px;';
    const dimEl = document.createElement('span');
    dimEl.textContent = `${Number(snap.width) || 640}×${Number(snap.height) || 480}`;
    const frameEl = document.createElement('span');
    frameEl.textContent = `F:${Number(snap.frameCount) || 0}`;
    const stepBtn = document.createElement('button');
    stepBtn.className = 'btn btn-sm win32-step-btn';
    stepBtn.style.cssText = 'font-size:10.5px;padding:2px 8px;';
    stepBtn.textContent = '▶ Step Frame';
    stepBtn.onclick = () => {
      inst.callWorker('tickTimers').then((sj) => inst.applySnapshotJSON(sj, true)).catch(() => {});
    };
    right.append(dimEl, frameEl, stepBtn);
    hdr.append(left, right);
    wrap.appendChild(hdr);

    if (snap.subsystem === 'console') {
      const pre = document.createElement('pre');
      pre.className = 'win32-console-stdout';
      pre.style.cssText = 'flex:1;margin:0;padding:12px;overflow:auto;font-family:var(--mono,monospace);font-size:12.5px;line-height:1.5;color:#fde68a;background:#020617;white-space:pre-wrap;';
      pre.textContent = stripAnsi(snap.stdout || '') + (snap.stderr ? ('\n[stderr]\n' + stripAnsi(snap.stderr)) : '');
      wrap.appendChild(pre);
    } else {
      const stage = document.createElement('div');
      stage.style.cssText = 'position:relative;flex:1;display:flex;align-items:center;justify-content:center;background:#020617;overflow:hidden;';

      if (snap.frameDataUri) {
        const canvas = document.createElement('canvas');
        canvas.className = 'win32-dx-canvas';
        canvas.width = snap.width || 640;
        canvas.height = snap.height || 480;
        canvas.style.cssText = 'max-width:100%;max-height:100%;object-fit:contain;box-shadow:0 8px 28px rgba(0,0,0,0.55);cursor:crosshair;';
        const ctx2d = canvas.getContext('2d');
        const img = new Image();
        img.onload = () => { ctx2d.drawImage(img, 0, 0); };
        img.src = snap.frameDataUri;
        canvas.addEventListener('pointerdown', (ev) => {
          wrap.focus();
          const r = canvas.getBoundingClientRect();
          const x = ((ev.clientX - r.left) / Math.max(1, r.width)) * canvas.width;
          const y = ((ev.clientY - r.top) / Math.max(1, r.height)) * canvas.height;
          inst.callWorker('touch', { action: 0, pointerId: 0, x, y }).catch(() => {});
        });
        canvas.addEventListener('pointerup', (ev) => {
          const r = canvas.getBoundingClientRect();
          const x = ((ev.clientX - r.left) / Math.max(1, r.width)) * canvas.width;
          const y = ((ev.clientY - r.top) / Math.max(1, r.height)) * canvas.height;
          inst.callWorker('touch', { action: 1, pointerId: 0, x, y }).catch(() => {});
        });
        stage.appendChild(canvas);
      }

      if (Array.isArray(snap.controls) && snap.controls.length > 0) {
        const ctrlLayer = document.createElement('div');
        ctrlLayer.style.cssText = 'position:absolute;inset:0;pointer-events:none;';
        const sw = Math.max(1, snap.width || 640);
        const sh = Math.max(1, snap.height || 480);
        snap.controls.forEach((c) => {
          if (!c.visible) return;
          const el = document.createElement(c.class === 'BUTTON' ? 'button' : 'div');
          el.style.cssText = `position:absolute;left:${(c.x / sw) * 100}%;top:${(c.y / sh) * 100}%;width:${(c.w / sw) * 100}%;height:${(c.h / sh) * 100}%;pointer-events:auto;font-size:12px;`;
          el.textContent = c.text || '';
          if (c.class === 'BUTTON') {
            el.className = 'btn btn-sm btn-primary';
            el.onclick = () => inst.callWorker('tapView', { id: c.hwnd }).then((sj) => inst.applySnapshotJSON(sj, true));
          }
          ctrlLayer.appendChild(el);
        });
        stage.appendChild(ctrlLayer);
      }

      if (snap.messageBox) {
        const mb = document.createElement('div');
        mb.style.cssText = 'position:absolute;inset:0;background:rgba(2,6,23,0.72);display:flex;align-items:center;justify-content:center;z-index:5;';
        mb.innerHTML = `
          <div style="background:#1e293b;border:1px solid rgba(148,163,184,0.35);border-radius:10px;padding:16px 18px;max-width:320px;box-shadow:0 12px 32px rgba(0,0,0,0.6);">
            <strong style="font-size:13.5px;display:block;margin-bottom:6px;">${snap.messageBox.title || 'Windows'}</strong>
            <div style="font-size:12.5px;color:#cbd5e1;margin-bottom:12px;white-space:pre-wrap;">${snap.messageBox.message || ''}</div>
            <button class="btn btn-primary btn-sm" style="width:100%;">确定 (OK)</button>
          </div>
        `;
        mb.querySelector('button').onclick = () => inst.callWorker('tapView', { id: 0xFFFFFFFF }).then((sj) => inst.applySnapshotJSON(sj, true));
        stage.appendChild(mb);
      }
      wrap.appendChild(stage);
    }

    wrap.addEventListener('keydown', (ev) => {
      inst.callWorker('key', { action: 0, keyCode: ev.keyCode || 0 }).catch(() => {});
    });
    wrap.addEventListener('keyup', (ev) => {
      inst.callWorker('key', { action: 1, keyCode: ev.keyCode || 0 }).catch(() => {});
    });
    inst.elScreen.appendChild(wrap);
  }

  // A tap on a child and a pan on its parent can start from the same
  // pointerdown. The first recognized drag or hold suppresses the tap.
  const claimedArkPresses = new WeakSet();

  function bindArkGestures(inst, el, node, dispatch) {
    const { gestures: actions, tap, longPress, pan } = node;
    const screen = inst.elScreen;
    const hasPan = !!(actions.start || actions.update || actions.end || actions.cancel);
    const direction = pan?.direction ?? 15;
    if (hasPan) el.style.touchAction = !(direction & 12) ? 'pan-y' : !(direction & 3) ? 'pan-x' : 'none';
    else if (actions.longPress || tap?.fingers > 1) el.style.touchAction = 'none';
    else el.style.touchAction = 'manipulation';
    el.style.userSelect = 'none';
    if (actions.tap) {
      el.style.cursor = 'pointer';
      el.dataset.arkTap = '';
    }
    if (actions.longPress) el.oncontextmenu = e => e.preventDefault();

    let session, taps = 0, lastTap;
    el.addEventListener('pointerdown', down => {
      if (down.button !== 0) return;
      const control = down.target.closest('button,input,textarea,a');
      if (control && control !== el && el.contains(control)) return;
      if (hasPan) down.stopPropagation();
      const tapTarget = down.target.closest('[data-ark-tap]');
      if (!hasPan && !actions.longPress && tapTarget !== el) return;
      if (session) {
        session.add(down);
        return;
      }
      const worker = inst.worker;
      const box = el.getBoundingClientRect(), viewport = screen.getBoundingClientRect();
      if (!viewport.width || !viewport.height) return;
      const sx = screen.offsetWidth / viewport.width, sy = screen.offsetHeight / viewport.height;
      const listeners = new AbortController();
      const points = new Map();
      let origin, previous, mode = 'pending', timer, moved = false;
      let count = 0, draining;
      const queue = [];
      const flush = async () => {
        while (queue.length && inst.worker === worker && screen.isConnected) {
          const { phase, data } = queue.shift();
          await dispatch(actions[phase], data);
        }
        draining = null;
      };
      const center = () => {
        let x = 0, y = 0;
        for (const e of points.values()) { x += e.clientX; y += e.clientY; }
        return { x: x / points.size, y: y / points.size, time: performance.now() };
      };
      const send = (phase, pos, repeat = false) => {
        if (!actions[phase]) return;
        const dt = Math.max(1, pos.time - previous.time);
        const fingerList = Array.from(points.values(), e => ({
          id: e.pointerId, localX: (e.clientX - box.left) * sx, localY: (e.clientY - box.top) * sy,
          globalX: (e.clientX - viewport.left) * sx, globalY: (e.clientY - viewport.top) * sy,
          displayX: e.screenX, displayY: e.screenY,
        }));
        const data = JSON.stringify({
          offsetX: (pos.x - origin.x) * sx, offsetY: (pos.y - origin.y) * sy,
          x: (pos.x - box.left) * sx, y: (pos.y - box.top) * sy,
          windowX: (pos.x - viewport.left) * sx, windowY: (pos.y - viewport.top) * sy,
          displayX: fingerList[0].displayX, displayY: fingerList[0].displayY,
          velocityX: (pos.x - previous.x) * sx * 1000 / dt, velocityY: (pos.y - previous.y) * sy * 1000 / dt,
          timestamp: Math.round(pos.time * 1e6), repeat, fingerList, pressure: points.values().next().value.pressure,
          source: down.pointerType === 'mouse' ? 1 : 2,
          sourceTool: down.pointerType === 'mouse' ? 7 : down.pointerType === 'pen' ? 2 : 1,
        });
        if ((phase === 'update' || repeat) && queue.at(-1)?.phase === phase && queue.at(-1).repeat === repeat) queue.pop();
        queue.push({ phase, data, repeat });
        if (!draining) draining = flush();
      };
      const capture = id => {
        if (screen.hasPointerCapture(id)) return;
        try { screen.setPointerCapture(id); } catch { /* A pointer can end before the timer runs. */ }
      };
      const stop = () => {
        clearTimeout(timer);
        listeners.abort();
        inst.pointerCancels.delete(cancel);
        for (const id of points.keys()) {
          if (screen.hasPointerCapture(id)) screen.releasePointerCapture(id);
        }
        session = null;
      };
      const hold = () => {
        if (!screen.isConnected || inst.worker !== worker || document.hidden) return stop();
        const repeat = mode === 'hold';
        if (!repeat && claimedArkPresses.has(down)) return stop();
        claimedArkPresses.add(down);
        mode = 'hold';
        for (const id of points.keys()) capture(id);
        send('longPress', center(), repeat);
        if (longPress?.repeat) timer = setTimeout(hold, longPress.duration || 500);
      };
      const add = e => {
        if (mode !== 'pending' || moved) return;
        points.set(e.pointerId, e);
        count = points.size;
        origin = previous = center();
        clearTimeout(timer);
        if (actions.longPress && count === (longPress?.fingers || 1)) timer = setTimeout(hold, longPress?.duration || 500);
      };
      const move = e => {
        if (!points.has(e.pointerId)) return;
        points.set(e.pointerId, e);
        const pos = center();
        const dx = (pos.x - origin.x) * sx, dy = (pos.y - origin.y) * sy;
        const distance = Math.hypot(dx, dy);
        if (mode === 'pending') {
          if (distance > (tap?.distanceThreshold ?? 10)) moved = true;
          if (distance > 10) clearTimeout(timer);
          if (!hasPan || count !== (pan?.fingers || 1) || distance < (pan?.distance ?? 5)) return;
          const axis = Math.abs(dx) > Math.abs(dy) ? (dx < 0 ? 1 : 2) : (dy < 0 ? 4 : 8);
          if (!(direction & axis) || claimedArkPresses.has(down)) return;
          claimedArkPresses.add(down);
          clearTimeout(timer);
          for (const id of points.keys()) capture(id);
          mode = 'pan';
          send('start', pos);
        }
        if (mode === 'pan') send('update', pos);
        previous = pos;
      };
      const finish = e => {
        if (e.pointerId != null && !points.has(e.pointerId)) return;
        const up = e.type === 'pointerup';
        if (up) points.set(e.pointerId, e);
        const pos = center();
        if (mode === 'pan') send(up ? 'end' : 'cancel', pos);
        else if (mode === 'hold') send(up ? 'longPressEnd' : 'longPressCancel', pos);
        else if (up && !moved && actions.tap && tapTarget === el && !claimedArkPresses.has(down) && count === (tap?.fingers || 1) &&
            Math.hypot((pos.x - origin.x) * sx, (pos.y - origin.y) * sy) <= (tap?.distanceThreshold ?? 10)) {
          if (!lastTap || pos.time - lastTap.time > 300 || Math.hypot((pos.x - lastTap.x) * sx, (pos.y - lastTap.y) * sy) > 30) taps = 0;
          lastTap = pos;
          if (++taps >= (tap?.count || 1)) {
            taps = 0;
            send('tap', pos);
          }
        } else taps = 0;
        stop();
      };
      // Redrawing a page replaces its nodes. Listen on the document until the
      // sequence ends, and keep capture on the stable device screen.
      const cancel = () => {
        queue.length = 0;
        finish({ type: 'pointercancel' });
        return draining;
      };
      inst.pointerCancels.add(cancel);
      session = { add };
      add(down);
      const options = { signal: listeners.signal, capture: true };
      document.addEventListener('pointermove', move, options);
      document.addEventListener('pointerup', finish, options);
      document.addEventListener('pointercancel', finish, options);
      window.addEventListener('blur', finish, options);
    });
  }

  function renderHarmonyNative(inst, snap) {
    inst.btnBack.style.display = snap.canGoBack ? '' : 'none';
    if (inst.arkListPatch?.(snap)) return;
    const restoreLists = [];
    const focused = document.activeElement;
    const activeSlider = inst.elScreen.contains(focused) && focused.classList.contains('harmony-slider')
      ? focused.dataset.action : null;
    let restoreSlider;
    // Serialize scroll responses per rendered screen. A second list must
    // compare against the last accepted window, even during simultaneous input.
    let scrollTail = Promise.resolve();
    const restoreWindows = () => {
      for (const restore of restoreLists.splice(0)) restore();
    };
    // Keep the composition target mounted while an earlier edit is being
    // rendered. Recreating it per snapshot interrupts IMEs and loses focus.
    const editor = inst.elScreen.querySelector(':scope > .harmony-ime');
    const reuse = editor && snap.inputSession && editor.dataset.session === String(snap.inputSession);
    if (reuse) inst.elScreen.querySelector(':scope > .harmony-arkui-view')?.remove();
    else inst.elScreen.replaceChildren();
    const rawPrimary = String(snap.themePrimary || '').trim();
    const primary = /^#[0-9a-fA-F]{3,8}$|^rgba?\(\s*[0-9.,%\s]+\)$/.test(rawPrimary) ? rawPrimary : '#0A59F7';
    const isDark = snap.state && snap.state.darkMode === 'true';
    const bgMain = isDark ? '#0B0F17' : '#F3F5F9';
    const bgCard = isDark ? '#161D2A' : '#FFFFFF';
    const fgText = isDark ? '#F8FAFC' : '#0F172A';
    const fgSub = isDark ? '#94A3B8' : '#64748B';

    const wrap = document.createElement('div');
    wrap.className = 'harmony-arkui-view';
    wrap.style.cssText = `position:absolute;inset:0;display:flex;flex-direction:column;background:${bgMain};color:${fgText};font-family:-apple-system,BlinkMacSystemFont,"HarmonyOS Sans","PingFang SC",sans-serif;overflow:hidden;`;

    const bar = document.createElement('div');
    bar.style.cssText = `display:flex;align-items:center;justify-content:space-between;gap:10px;padding:12px 14px;background:${bgCard};border-bottom:1px solid rgba(148,163,184,0.18);flex-shrink:0;`;
    const barLeft = document.createElement('div');
    barLeft.style.cssText = 'display:flex;align-items:center;gap:10px;min-width:0;';
    const iconUri = typeof snap.iconDataUri === 'string' && /^data:image\/(png|jpeg|jpg|webp|gif);base64,[A-Za-z0-9+/=]+$/i.test(snap.iconDataUri)
      ? snap.iconDataUri : '';
    if (iconUri) {
      const img = document.createElement('img');
      img.src = iconUri;
      img.alt = '';
      img.style.cssText = 'width:34px;height:34px;border-radius:9px;object-fit:cover;flex-shrink:0;';
      barLeft.appendChild(img);
    } else {
      const hm = document.createElement('div');
      hm.style.cssText = `width:34px;height:34px;border-radius:9px;background:${primary};color:#fff;display:flex;align-items:center;justify-content:center;font-weight:800;font-size:14px;`;
      hm.textContent = 'HM';
      barLeft.appendChild(hm);
    }
    const barInfo = document.createElement('div');
    barInfo.style.cssText = 'min-width:0;';
    const appLabelEl = document.createElement('div');
    appLabelEl.dataset.appLabel = '';
    appLabelEl.style.cssText = 'font-size:14.5px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
    appLabelEl.textContent = snap.appName || 'HarmonyOS App';
    const appMetaEl = document.createElement('div');
    appMetaEl.dataset.appMeta = '';
    appMetaEl.style.cssText = `font-size:10.5px;color:${fgSub};overflow:hidden;text-overflow:ellipsis;white-space:nowrap;`;
    appMetaEl.textContent = [(snap.packageFormat || 'hap').toUpperCase(), snap.arkVmVersion, snap.bundleName].filter(Boolean).join(' · ');
    barInfo.append(appLabelEl, appMetaEl);
    barLeft.appendChild(barInfo);
    const barTag = document.createElement('span');
    barTag.style.cssText = `font-size:10px;padding:2px 7px;border-radius:999px;background:rgba(10,89,247,0.12);color:${primary};font-weight:700;flex-shrink:0;`;
    barTag.textContent = 'HarmonyOS';
    bar.append(barLeft, barTag);
    wrap.appendChild(bar);

    const body = document.createElement('div');
    body.style.cssText = 'flex:1;overflow-y:auto;padding:12px;display:flex;flex-direction:column;gap:10px;';

    // Commit edited fields in DOM order before the action. Replacing the
    // tree on blur would remove the clicked button before click fires.
    const worker = inst.worker;
    const dispatchArk = async (action, value) => {
      if (worker !== inst.worker) return;
      try {
        const edits = [];
        for (const input of body.querySelectorAll('input.harmony-text-input')) {
          if (input.dataset.action === action || input.value === input.defaultValue) continue;
          edits.push([input.dataset.action, input.value]);
        }
        const sj = await inst.callWorker('harmonyAction', { action, value: value || '', edits });
        if (worker === inst.worker) inst.applySnapshotJSON(sj, true);
      } catch (err) {
        if (worker === inst.worker) inst.appendLog('[harmony] ' + String(err));
      }
    };

    inst.arkBack = snap.canGoBack ? () => dispatchArk('router:back', '') : null;

    if (inst.arkSliderWorker !== worker) {
      inst.arkSliderWorker = worker;
      inst.arkSliderJobs = new Map();
    }
    const sliderJobs = inst.arkSliderJobs;
    const enqueueSliderEvent = (action, input, dispatch, mode, value) => {
      let job = sliderJobs.get(action);
      if (!job) {
        job = { input, dispatch, queue: [] };
        sliderJobs.set(action, job);
      } else {
        job.input = input;
        job.dispatch = dispatch;
      }
      const q = job.queue;
      const last = q.length ? q[q.length - 1] : null;
      // Coalesce consecutive Moving or Click edits within the same animation frame
      // while preserving distinct Begin -> Moving -> End lifecycle transitions.
      if (last && last.mode === mode && (mode === 1 || mode === 3)) {
        last.value = value;
      } else if (last && last.mode === mode && last.value === value) {
        return;
      } else if (!last && job.sending && job.sending.mode === mode && job.sending.value === value) {
        return;
      } else {
        q.push({ mode, value });
      }
      scheduleSlider(action, job);
    };
    const scheduleSlider = (action, job) => {
      if (job.frame || job.sending) return;
      job.frame = requestAnimationFrame(async () => {
        job.frame = 0;
        if (worker !== inst.worker || !job.input.isConnected || !job.queue.length) {
          sliderJobs.delete(action);
          return;
        }
        job.sending = job.queue.shift();
        await job.dispatch(action, job.sending.mode + ':' + job.sending.value);
        job.sending = null;
        if (job.queue.length) scheduleSlider(action, job);
        else sliderJobs.delete(action);
      });
    };

    const renderNode = node => {
      const el = renderElement(node);
      if (node?.gestures) bindArkGestures(inst, el, node, dispatchArk);
      return el;
    };
    const renderElement = (node) => {
      if (!node) return document.createElement('span');
      switch (node.type) {
        case 'List': {
          const list = document.createElement('div');
          list.className = 'harmony-list';
          list.dataset.action = node.action;
          list.style.cssText = 'overflow-y:auto;overflow-anchor:none;max-height:100%;min-height:0;flex:1 1 auto;';
          if (node.height > 0) {
            list.style.height = node.height + 'px';
            list.style.flex = 'none';
          }
          const content = document.createElement('div');
          list.appendChild(content);
          const size = node.itemExtent;
          const paint = next => {
            content.style.height = next.totalItems * size + 'px';
            content.style.boxSizing = 'border-box';
            content.style.paddingTop = (next.firstIndex || 0) * size + 'px';
            content.replaceChildren(...(next.children || []).map(child => {
              const row = renderNode(child);
              if (row.classList.contains('harmony-card')) row.style.paddingBlock = '4px';
              row.style.height = size + 'px';
              row.style.boxSizing = 'border-box';
              return row;
            }));
          };
          paint(node);
          let painted = node;
          const index = () => Math.floor(list.scrollTop / size);
          let sent = node.scrollIndex || 0;
          restoreLists.push(() => {
            // A nested flex item's automatic minimum would expand every card
            // to the full scroll height and leave the list itself unscrollable.
            for (let p = list.parentElement; !node.height && p && p !== body && !p.classList.contains('harmony-list'); p = p.parentElement) {
              p.style.minHeight = '0';
              p.style.flex = '1 1 0';
            }
            list.scrollTop = sent * size;
          });
          let pending = false;
          const sendWindow = async () => {
            if (!list.isConnected || index() === sent) return;
            sent = index();
            // Keep the scroll container mounted while swapping its row window.
            // A change elsewhere on the page still needs a full render.
            const withoutRows = (tree, visit) => JSON.stringify(tree, (_, child) => {
              if (child?.type !== 'List' || child.action !== node.action) return child;
              visit?.(child);
              const { children, firstIndex, scrollIndex, ...rest } = child;
              return rest;
            });
            const outside = withoutRows(snap);
            const patch = next => {
              let rows;
              if (!list.isConnected || withoutRows(next, n => { rows = n; }) !== outside ||
                  !rows || (rows.scrollIndex || 0) !== sent) return false;
              // Small scrolls can reuse the guest window. Compare the actual
              // contents too, since a pending edit can change the same rows.
              if (rows.firstIndex !== painted.firstIndex ||
                  JSON.stringify(rows.children) !== JSON.stringify(painted.children)) {
                paint(rows);
                painted = rows;
                restoreWindows();
              }
              snap = next;
              return true;
            };
            inst.arkListPatch = patch;
            try {
              await dispatchArk(node.action, String(sent));
            } finally {
              if (inst.arkListPatch === patch) inst.arkListPatch = null;
            }
          };
          const update = () => {
            if (pending || !list.isConnected || index() === sent) return;
            pending = true;
            scrollTail = scrollTail.then(sendWindow).catch(err => {
              inst.appendLog('[harmony] ' + String(err));
            }).finally(() => {
              pending = false;
              if (list.isConnected && index() !== sent) requestAnimationFrame(update);
            });
          };
          list.onscroll = () => { if (!pending) requestAnimationFrame(update); };
          return list;
        }
        case 'Tabs': {
          const row = document.createElement('div');
          row.style.cssText = 'display:flex;gap:6px;overflow-x:auto;padding-bottom:2px;flex-shrink:0;';
          (node.children || []).forEach((tb) => {
            const b = document.createElement('button');
            b.className = 'harmony-tab-btn';
            b.textContent = tb.text || '';
            b.style.cssText = `border:none;cursor:pointer;padding:6px 11px;border-radius:999px;font-size:12px;font-weight:600;white-space:nowrap;background:${tb.active ? primary : (isDark ? '#1E293B' : '#E2E8F0')};color:${tb.active ? '#FFFFFF' : fgText};`;
            b.onclick = () => dispatchArk(tb.action, '');
            row.appendChild(b);
          });
          return row;
        }
        case 'Card': {
          const card = document.createElement('div');
          card.className = 'harmony-card';
          card.style.cssText = `background:${bgCard};border-radius:14px;padding:13px 14px;display:flex;flex-direction:column;gap:8px;box-shadow:0 2px 10px rgba(15,23,42,0.06);border:1px solid rgba(148,163,184,0.14);`;
          (node.children || []).forEach((ch) => card.appendChild(renderNode(ch)));
          return card;
        }
        case 'Row': {
          const row = document.createElement('div');
          row.style.cssText = 'display:flex;align-items:center;gap:8px;';
          (node.children || []).forEach((ch) => row.appendChild(renderNode(ch)));
          return row;
        }
        case 'Text': {
          const t = document.createElement('div');
          t.textContent = node.text || '';
          t.style.cssText = `font-size:${node.fontSize || 14}px;font-weight:${node.bold ? '700' : '400'};color:${node.color || fgText};line-height:1.48;`;
          return t;
        }
        case 'TextInput': {
          const inp = document.createElement('input');
          inp.type = 'text';
          inp.className = 'harmony-text-input';
          inp.placeholder = node.placeholder || '';
          inp.defaultValue = node.value || '';
          inp.dataset.action = node.action;
          inp.style.cssText = `flex:1;width:100%;padding:8px 11px;border-radius:10px;border:1px solid rgba(148,163,184,0.3);background:${isDark ? '#0F172A' : '#F8FAFC'};color:${fgText};font-size:13px;outline:none;`;
          inp.onchange = () => {
            // Focus changes between form controls are committed on submit.
            if (!body.querySelector('button, input[type="checkbox"], [data-ark-tap]')) dispatchArk(node.action, inp.value);
          };
          inp.onkeydown = (e) => { if (e.key === 'Enter') dispatchArk(node.action, inp.value); };
          return inp;
        }
        case 'Button': {
          const btn = document.createElement('button');
          btn.className = 'harmony-action-btn';
          btn.textContent = node.text || 'Button';
          btn.style.cssText = `border:none;cursor:pointer;padding:8px 14px;border-radius:999px;font-size:12.5px;font-weight:700;background:${node.bgColor || primary};color:${node.color || '#FFFFFF'};align-self:flex-start;`;
          btn.onclick = () => dispatchArk(node.action, '');
          return btn;
        }
        case 'Slider': {
          const slider = node.slider;
          const input = document.createElement('input');
          input.type = 'range';
          input.className = 'harmony-slider';
          input.dataset.action = node.action;
          if (slider.vertical) input.dataset.vertical = 'true';
          if (slider.reverse) input.dataset.reverse = 'true';
          if (slider.style) input.dataset.sliderStyle = slider.style;
          input.min = slider.min;
          input.max = slider.max;
          input.step = slider.step;
          input.value = slider.value;
          input.disabled = Boolean(slider.disabled);
          input.setAttribute('aria-label', slider.label || '滑块');
          if (slider.vertical) input.setAttribute('aria-orientation', 'vertical');
          const accent = slider.selectedColor || slider.blockColor || primary;
          const thickness = slider.trackThickness > 0 ? Math.min(32, Math.max(2, slider.trackThickness)) : 0;
          let css = `margin:0;box-sizing:border-box;accent-color:${accent};`;
          if (slider.vertical) {
            css += `writing-mode:vertical-lr;width:36px;height:140px;touch-action:pan-x;`;
            if (!slider.reverse) css += 'direction:rtl;';
          } else {
            css += `width:100%;height:${Math.max(36, thickness + 16)}px;touch-action:pan-y;`;
            if (slider.reverse) css += 'direction:rtl;';
          }
          if (slider.trackColor) css += `--ark-track-color:${slider.trackColor};`;
          if (slider.blockColor) css += `--ark-block-color:${slider.blockColor};`;
          if (thickness) css += `--ark-track-thickness:${thickness}px;`;
          if (slider.showTips) input.title = slider.tipText || `${slider.value}`;
          input.style.cssText = css;
          const existing = sliderJobs.get(node.action);
          if (existing) {
            existing.input = input;
            existing.dispatch = dispatchArk;
            if (existing.queue.length) input.value = existing.queue[existing.queue.length - 1].value;
          }
          if (activeSlider === node.action) restoreSlider = input;
          let pointerStart = null, dragged = false, began = false;
          const coord = e => (slider.vertical ? e.clientY : e.clientX);
          input.onpointerdown = e => {
            if (input.disabled) return;
            pointerStart = coord(e);
            dragged = false;
            began = false;
          };
          input.onpointermove = e => {
            if (pointerStart != null && Math.abs(coord(e) - pointerStart) > 4) {
              if (!dragged && !began) {
                began = true;
                enqueueSliderEvent(node.action, input, dispatchArk, 0, String(slider.value));
              }
              dragged = true;
            }
          };
          input.onkeydown = () => { pointerStart = null; dragged = false; began = false; };
          input.oninput = () => {
            if (slider.showTips && !slider.tipText) input.title = input.value;
            if (pointerStart != null && dragged) {
              if (!began) {
                began = true;
                enqueueSliderEvent(node.action, input, dispatchArk, 0, String(slider.value));
              }
              enqueueSliderEvent(node.action, input, dispatchArk, 1, input.value);
            }
          };
          input.onchange = () => {
            const value = input.value;
            const wasDrag = pointerStart != null && dragged;
            pointerStart = null;
            dragged = false;
            if (wasDrag) {
              if (!began) enqueueSliderEvent(node.action, input, dispatchArk, 0, String(slider.value));
              began = false;
              enqueueSliderEvent(node.action, input, dispatchArk, 2, value);
              return;
            }
            began = false;
            if (!sliderJobs.get(node.action) && Number(value) === slider.value) return;
            enqueueSliderEvent(node.action, input, dispatchArk, 3, value);
          };
          return input;
        }
        case 'Toggle': {
          const row = document.createElement('label');
          row.style.cssText = 'display:inline-flex;align-items:center;gap:8px;cursor:pointer;font-size:13px;font-weight:600;';
          const cb = document.createElement('input');
          cb.type = 'checkbox';
          cb.checked = Boolean(node.active);
          cb.onchange = () => dispatchArk(node.action, cb.checked ? 'true' : 'false');
          row.appendChild(cb);
          const sp = document.createElement('span');
          sp.textContent = node.text || '开关';
          row.appendChild(sp);
          return row;
        }
        case 'Divider': {
          const hr = document.createElement('div');
          hr.style.cssText = 'height:1px;background:rgba(148,163,184,0.22);margin:4px 0;';
          return hr;
        }
        case 'Image': {
          const im = document.createElement('img');
          im.src = node.src || '';
          im.style.cssText = 'max-width:100%;max-height:160px;border-radius:10px;object-fit:contain;';
          return im;
        }
        default: {
          const col = document.createElement('div');
          col.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
          (node.children || []).forEach((ch) => col.appendChild(renderNode(ch)));
          return col;
        }
      }
    };

    body.appendChild(renderNode(snap.root));
    wrap.appendChild(body);

    if (snap.toast) {
      const toast = document.createElement('div');
      toast.className = 'harmony-toast';
      toast.textContent = snap.toast;
      toast.style.cssText = 'position:absolute;bottom:16px;left:50%;transform:translateX(-50%);background:rgba(15,23,42,0.92);color:#f8fafc;padding:7px 14px;border-radius:999px;font-size:12px;font-weight:600;box-shadow:0 6px 20px rgba(0,0,0,0.35);pointer-events:none;';
      wrap.appendChild(toast);
    }

    inst.elScreen.appendChild(wrap);
    restoreWindows();
    restoreSlider?.focus({ preventScroll: true });
    if (snap.inputSession) {
      wrap.style.bottom = '44px';
      const input = reuse ? editor : document.createElement('input');
      if (!reuse) {
        input.className = 'harmony-ime';
        input.dataset.session = String(snap.inputSession);
        input.placeholder = '输入文字';
        input.autocomplete = 'off';
        input.style.cssText = 'position:absolute;bottom:4px;left:3%;width:94%;height:36px;box-sizing:border-box';
        let composing = false;
        const commit = () => {
          if (composing || !input.value) return;
          const text = input.value;
          input.value = '';
          input.sendEdit('insertText', text);
        };
        input.addEventListener('compositionstart', () => { composing = true; });
        input.addEventListener('compositionend', () => {
          composing = false;
          queueMicrotask(commit);
        });
        input.oninput = e => { if (!e.isComposing) commit(); };
        input.onbeforeinput = e => {
          if (composing || e.isComposing) return;
          if (e.inputType === 'deleteContentBackward' || e.inputType === 'deleteContentForward') {
            e.preventDefault();
            input.sendEdit(e.inputType === 'deleteContentBackward' ? 'deleteLeft' : 'deleteRight');
          }
        };
        inst.elScreen.appendChild(input);
      }
      input.sendEdit = (event, text) => dispatchArk('ime:' + snap.inputSession + ':' + event, text);
    }
  }

  function hasHarmonyVisibleNode(node) {
    if (!node || node.type === 'Tabs') return false;
    if (node.type === 'Text' && node.text?.trim()) return true;
    if (node.type === 'Image' && node.src) return true;
    if (node.type === 'Button' || node.type === 'TextInput' || node.type === 'Slider' || node.type === 'Toggle' || node.type === 'Divider') return true;
    return (node.children || []).some(hasHarmonyVisibleNode);
  }

  // 3. Patch AppInstance prototype lazily via __wasmanyStudio.addInstance
  let protoPatched = false;
  function ensureInstancePatched(inst) {
    if (!inst) return;
    const proto = Object.getPrototypeOf(inst);
    if (!proto || protoPatched) return;
    protoPatched = true;

    const origCallWorker = proto.callWorker;
    proto.callWorker = function (cmd, payload = {}, transfers = []) {
      if (cmd === 'boot' && payload && !payload.fileName) {
        payload.fileName = (this.spec && (this.spec.originalName || this.spec.name)) || '';
      }
      return origCallWorker.call(this, cmd, payload, transfers);
    };

    const origClassifySnapshotVisibility = proto.classifySnapshotVisibility;
    proto.classifySnapshotVisibility = function (snapshot, visibility) {
      if ((snapshot?.platform === 'linux' && snapshot.linux) || (snapshot?.platform === 'win32' && snapshot.win32)) {
        visibility.visible = true;
        return;
      }
      const harmony = snapshot?.platform === 'harmony' && snapshot.harmony;
      if (harmony) {
        if (harmony.renderMode === 'abc' || harmony.renderMode === 'ets') {
          visibility.visible = hasHarmonyVisibleNode(harmony.root);
        } else if (harmony.renderMode === 'web' && harmony.webApp && harmony.webEntry && !harmony.diagnostic) {
          visibility.visible = true;
        }
        return;
      }
      origClassifySnapshotVisibility.call(this, snapshot, visibility);
    };

    const origRenderSnapshot = proto.renderSnapshot;
    proto.renderSnapshot = function (us) {
      if (us && (us.platform === 'linux' || us.platform === 'win32' || us.platform === 'harmony')) {
        if (!this._desktopSized && (us.platform === 'win32' || us.platform === 'linux')) {
          this._desktopSized = true;
          if (window.__wasmanyWM && typeof window.__wasmanyWM.resizeWindowTo === 'function') {
            window.__wasmanyWM.resizeWindowTo('app-' + this.id, 680, 540);
          }
        }
        if (us.platform === 'linux' && us.linux) renderLinuxNative(this, us.linux);
        else if (us.platform === 'win32' && us.win32) renderWin32Native(this, us.win32);
        else if (us.platform === 'harmony' && us.harmony) {
          if (us.harmony.webApp && window.__wasmanyHarmonyWeb) {
            if (!this._hwSized) {
              this._hwSized = true;
              if (window.__wasmanyWM && typeof window.__wasmanyWM.resizeWindowTo === 'function') {
                window.__wasmanyWM.resizeWindowTo('app-' + this.id, 860, 740);
              }
            }
            if (this.elScreen) this.elScreen.classList.add('screen-full-webview');
            window.__wasmanyHarmonyWeb.render(this, us.harmony);
          } else {
            if (this.elScreen) this.elScreen.classList.remove('screen-full-webview');
            renderHarmonyNative(this, us.harmony);
          }
        }
        if (this.bootCompleted) this.updateAnomalyUI(false);
        return;
      }
      return origRenderSnapshot.call(this, us);
    };
  }

  // 4. Multi-platform file installer & interceptor
  async function handleMultiPlatformFile(file, studio, origHandleFiles, opts = {}) {
    const bytes = new Uint8Array(await file.arrayBuffer());
    const fmt = detectBinaryFormat(bytes, file.name);
    if (!fmt.isAAB && !fmt.isHarmony && !fmt.isLinux && !fmt.isWindows) {
      const r = await origHandleFiles([file], opts);
      return (r && r[0]) || null;
    }
    const platform = fmt.isHarmony ? 'harmony' : fmt.isWindows ? 'win32' : fmt.isLinux ? 'linux' : 'android';
    const fs = window.__wasmanyFS;
    if (fs && typeof fs.installApp === 'function' && typeof fs.sha256Hex === 'function') {
      const hash = await fs.sha256Hex(bytes);
      const existing = typeof fs.findAppsByHash === 'function' ? await fs.findAppsByHash(hash) : [];
      let meta = existing[0] || null;
      if (!meta) {
        meta = await fs.installApp({
          name: fs.deriveDisplayName ? fs.deriveDisplayName(file.name) : file.name,
          originalName: file.name,
          platform,
          bundleId: '',
          hash,
          bytes,
          splits: [],
        });
      }
      return studio.launchInstalledApp(meta);
    }
    return studio.addInstance({
      name: file.name,
      originalName: file.name,
      platform,
      bytes,
    });
  }

  function patchStudio() {
    patchFS();
    const studio = window.__wasmanyStudio;
    if (!studio || typeof studio.handleIncomingPackageFiles !== 'function') {
      setTimeout(patchStudio, 120);
      return;
    }
    if (studio.__multiPlatformPatched) return;
    studio.__multiPlatformPatched = true;

    // All launch paths, including installed applications, pass through
    // the internal addInstance before the first boot RPC.
    studio.prepareInstance = ensureInstancePatched;

    // If any instance was already auto-launched before this script ran, patch its prototype now
    const existing = studio.getInstances ? studio.getInstances() : [];
    if (existing.length > 0) ensureInstancePatched(existing[0]);

    const origHandleFiles = studio.handleIncomingPackageFiles
      ? studio.handleIncomingPackageFiles.bind(studio)
      : async () => [];

    const fileRootFolder = (f) => {
      if (!f) return '';
      if (f.__parentFolder) return String(f.__parentFolder);
      if (f.webkitRelativePath) {
        const seg = String(f.webkitRelativePath).split('/')[0];
        return seg || '';
      }
      return '';
    };

    studio.handleIncomingPackageFiles = async function (rawFiles, opts = {}) {
      const all = Array.from(rawFiles || []).filter((f) => Boolean(f && f.size > 0));
      const nativeMobile = [];
      const mobileFolders = new Set();
      const nonMobile = [];
      for (const f of all) {
        const l = (f.name || '').toLowerCase();
        if (/\.(ipa|apk|apks|xapk|apkm)$/i.test(l)) {
          nativeMobile.push(f);
          const folder = fileRootFolder(f);
          if (folder) mobileFolders.add(folder);
        } else {
          nonMobile.push(f);
        }
      }
      const out = [];
      for (const f of nonMobile) {
        const folder = fileRootFolder(f);
        // When a directory or split-APK selection contains mobile packages, skip sibling native libs / assets (.so, .gz, .obb, .idsig, etc.).
        if (nativeMobile.length > 0) {
          if (folder && mobileFolders.has(folder)) continue;
          const l = (f.name || '').toLowerCase();
          if (/\.(so|obb|idsig|dex|vdex|odex|art|prof|profm|dm|sig|gz|json|txt|xml|properties|ds_store)$/i.test(l) || l === '.ds_store') {
            continue;
          }
        }
        out.push(await handleMultiPlatformFile(f, studio, origHandleFiles, opts));
      }
      if (nativeMobile.length > 0) {
        const res = await origHandleFiles(nativeMobile, opts);
        if (Array.isArray(res)) out.push(...res);
      }
      return out;
    };

    studio.handleIncomingPackageFile = async function (file, opts = {}) {
      const res = await studio.handleIncomingPackageFiles([file], opts);
      return (res && res[0]) || null;
    };

    // Intercept #fileInput and window drag-and-drop for non-.ipa/.apk extensions
    const fileInput = document.getElementById('fileInput');
    if (fileInput) {
      fileInput.addEventListener('change', async (ev) => {
        const picked = Array.from(fileInput.files || []);
        const hasExtra = picked.some((f) => !/\.(ipa|apk|apks|xapk|apkm)$/i.test(f.name || ''));
        if (hasExtra) {
          ev.stopImmediatePropagation();
          fileInput.value = '';
          await studio.handleIncomingPackageFiles(picked);
        }
      }, true);
    }

    const clearDropOverlays = () => {
      if (document.body) document.body.classList.remove('drag-active');
      document.querySelectorAll('#osInstallDropzone.over, .os-install-dropzone.over').forEach((el) => el.classList.remove('over'));
    };

    window.addEventListener('drop', async (ev) => {
      const dt = ev.dataTransfer;
      if (!dt || !dt.files || dt.files.length === 0) return;
      const hasDirEntry = dt.items && Array.from(dt.items).some((it) => {
        try {
          const ent = typeof it.webkitGetAsEntry === 'function' ? it.webkitGetAsEntry() : null;
          return Boolean(ent && ent.isDirectory);
        } catch (_) {
          return false;
        }
      });
      if (hasDirEntry) return;
      const dropped = Array.from(dt.files);
      const hasExtra = dropped.some((f) => !/\.(ipa|apk|apks|xapk|apkm)$/i.test(f.name || ''));
      if (hasExtra) {
        ev.preventDefault();
        ev.stopImmediatePropagation();
        clearDropOverlays();
        await studio.handleIncomingPackageFiles(dropped);
      }
    }, true);
  }



  // Live Tailscale bottom-bar pill + Aero Edge-Snap + Global Desktop Shortcuts
  function setupDesktopEnhancements() {
    const pill = document.getElementById('osTailscaleTrayPill');
    const dot = document.getElementById('osTsTrayDot');
    const txt = document.getElementById('osTsTrayText');
    if (pill) {
      pill.onclick = () => {
        if (window.__wasmanyTailscale && typeof window.__wasmanyTailscale.toggle === 'function') {
          window.__wasmanyTailscale.toggle();
        }
      };
      const syncPill = () => {
        const ts = window.__wasmanyTailscale;
        if (!ts || typeof ts.getStatus !== 'function') return;
        const st = ts.getStatus() || {};
        const connected = st.state === 'connected';
        const connecting = st.state === 'connecting' || st.state === 'needs_login';
        pill.classList.toggle('is-connected', connected);
        pill.classList.toggle('is-connecting', connecting);
        if (txt) {
          txt.textContent = connected ? (st.selfIp || 'Tailnet') : (connecting ? 'TS…' : 'Tailscale');
        }
        if (dot) {
          dot.dataset.state = st.state || 'disconnected';
        }
      };
      syncPill();
      setInterval(syncPill, 1800);
    }

    // Aero Window Edge-Snap (Left 50%, Right 50%, Top Maximize)
    let snapPreview = document.getElementById('osSnapPreview');
    if (!snapPreview) {
      snapPreview = document.createElement('div');
      snapPreview.id = 'osSnapPreview';
      snapPreview.className = 'os-snap-preview';
      document.body.appendChild(snapPreview);
    }
    let draggingWinId = null;
    let snapZone = '';
    const detectZone = (cx, cy) => {
      const vw = window.innerWidth;
      if (cy <= 8) return 'top';
      if (cx <= 14) return 'left';
      if (cx >= vw - 14) return 'right';
      return '';
    };
    const showSnapZone = (zone) => {
      snapZone = zone;
      if (!zone) {
        snapPreview.classList.remove('visible');
        return;
      }
      const desk = document.getElementById('osDesktop');
      const r = desk ? desk.getBoundingClientRect() : { left: 0, top: 0, width: window.innerWidth, height: window.innerHeight - 48 };
      snapPreview.classList.add('visible');
      if (zone === 'top') {
        snapPreview.style.cssText = `left:${r.left + 6}px;top:${r.top + 6}px;width:${r.width - 12}px;height:${r.height - 12}px;`;
      } else if (zone === 'left') {
        snapPreview.style.cssText = `left:${r.left + 6}px;top:${r.top + 6}px;width:${Math.floor(r.width / 2) - 9}px;height:${r.height - 12}px;`;
      } else if (zone === 'right') {
        const hw = Math.floor(r.width / 2);
        snapPreview.style.cssText = `left:${r.left + hw + 3}px;top:${r.top + 6}px;width:${r.width - hw - 9}px;height:${r.height - 12}px;`;
      }
    };
    window.addEventListener('pointerdown', (ev) => {
      const tb = ev.target && ev.target.closest && ev.target.closest('.os-win-titlebar');
      if (!tb || ev.target.closest('button, input, select, a')) return;
      const winEl = tb.closest('.os-window, .device-card');
      if (winEl && winEl.dataset && winEl.dataset.wmId) {
        draggingWinId = winEl.dataset.wmId;
      } else if (winEl && winEl.id === 'osTailscaleWindow') {
        draggingWinId = 'os-tailscale';
      }
    }, true);
    window.addEventListener('pointermove', (ev) => {
      if (!draggingWinId) return;
      showSnapZone(detectZone(ev.clientX, ev.clientY));
    }, true);
    window.addEventListener('pointerup', () => {
      if (draggingWinId && snapZone && window.__wasmanyWM) {
        const wm = window.__wasmanyWM;
        const desk = document.getElementById('osDesktop');
        const r = desk ? desk.getBoundingClientRect() : { width: window.innerWidth, height: window.innerHeight - 48 };
        if (snapZone === 'top' && typeof wm.toggleMaximize === 'function') {
          wm.toggleMaximize(draggingWinId);
        } else if ((snapZone === 'left' || snapZone === 'right') && typeof wm.resizeWindowTo === 'function') {
          const hw = Math.floor((r.width - 18) / 2);
          wm.resizeWindowTo(draggingWinId, hw, r.height - 16);
          const targetWin = document.querySelector(`[data-wm-id="${draggingWinId}"]`);
          if (targetWin) {
            targetWin.style.left = (snapZone === 'left' ? 6 : hw + 12) + 'px';
            targetWin.style.top = '8px';
          }
        }
      }
      draggingWinId = null;
      showSnapZone('');
    }, true);

    // Keyboard shortcuts: Alt+Space toggles Launchpad, Alt+T tiles windows
    window.addEventListener('keydown', (ev) => {
      if (ev.altKey && ev.code === 'Space') {
        ev.preventDefault();
        const lpBtn = document.getElementById('btnOsLauncher');
        if (lpBtn) lpBtn.click();
      } else if (ev.altKey && (ev.key === 't' || ev.key === 'T')) {
        const tag = (document.activeElement && document.activeElement.tagName) || '';
        if (tag !== 'INPUT' && tag !== 'TEXTAREA') {
          ev.preventDefault();
          const tileBtn = document.getElementById('btnArrangeTile');
          if (tileBtn) tileBtn.click();
        }
      }
    });
  }
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', setupDesktopEnhancements);
  } else {
    setupDesktopEnhancements();
  }

  // Universal iframe pointer shield during window drag / resize so mouse movement over WebView iframes never stalls
  window.addEventListener('pointerdown', (ev) => {
    const t = ev.target;
    if (t && t.closest && (t.closest('.os-win-titlebar') || t.closest('.os-win-resize') || t.closest('.win-resize-handle'))) {
      if (!t.closest('button, input, select, a')) {
        document.body.classList.add('wm-pointer-active');
      }
    }
  }, true);
  const clearPointerShield = () => document.body.classList.remove('wm-pointer-active');
  window.addEventListener('pointerup', clearPointerShield, true);
  window.addEventListener('pointercancel', clearPointerShield, true);
  window.addEventListener('blur', clearPointerShield);

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', patchStudio);
  } else {
    patchStudio();
  }
})();
