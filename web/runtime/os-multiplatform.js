// WasmAny Browser OS — Multi-Platform Runtime Extension
// Extends WasmAny Studio & Virtual FS to natively install and render:
//   - Android App Bundles (.aab)
//   - Standard x86 / x86_64 POSIX Linux ELF binaries (.elf, .tar.gz)
//   - Win32 / Win64 PE executables & DirectX 9–12 3D games (.exe, .zip)
//   - HarmonyOS NEXT Stage & FA packages (.hap, .hpa)
//   - Oracle VM VirtualBox appliances & LiveCD ISOs (.vbox, .ova, .ovf, .vdi, .iso)
(function () {
  'use strict';

  const EXTRA_PLATFORMS = ['linux', 'win32', 'harmony'];

  function detectBinaryFormat(bytes, fileName) {
    const lower = String(fileName || '').toLowerCase();
    const out = {
      isAAB: lower.endsWith('.aab'),
      isHarmony: /\.(hap|hpa)$/i.test(lower),
      isLinux: /\.(elf|tar\.gz|tgz)$/i.test(lower),
      isWindows: lower.endsWith('.exe'),
      isVBox: /\.(vbox|ova|ovf|vdi|iso)$/i.test(lower),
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
    // VirtualBox VDI (0xBEDA107F @ 0x40) or ISO9660 ('CD001' @ 0x8001) or .vbox XML
    if (u8.byteLength >= 0x44 && u8[0x40] === 0x7f && u8[0x41] === 0x10 && u8[0x42] === 0xda && u8[0x43] === 0xbe) {
      out.isVBox = true;
      return out;
    }
    if (u8.byteLength >= 0x8006 && u8[0x8001] === 0x43 && u8[0x8002] === 0x44 && u8[0x8003] === 0x30 && u8[0x8004] === 0x30 && u8[0x8005] === 0x31) {
      out.isVBox = true;
      return out;
    }
    if (u8[0] === 0x3c) {
      const head = new TextDecoder().decode(u8.subarray(0, Math.min(1024, u8.byteLength)));
      if (head.includes('<VirtualBox') || head.includes('<Envelope')) {
        out.isVBox = true;
        return out;
      }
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
      const cleaned = String(fileName || 'App').replace(/\.(aab|hap|hpa|exe|elf|zip|tar\.gz|tgz|vbox|ova|ovf|vdi|iso)$/i, '');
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
          if (meta.appDir && typeof fs.writeFile === 'function' && typeof fs.readFile === 'function') {
            try {
              const raw = await fs.readFile(meta.appDir + '/app.json');
              if (raw) {
                const parsed = JSON.parse(new TextDecoder().decode(raw));
                parsed.platform = desiredPlat;
                await fs.writeFile(meta.appDir + '/app.json', new TextEncoder().encode(JSON.stringify(parsed, null, 2)));
              }
            } catch (_) {}
          }
        }
        return meta;
      };
    }
  }

  // 2. Renderers for Linux POSIX, Win32/Win64 DirectX 9–12, and HarmonyOS NEXT ArkUI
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
    const combined = stripAnsi(snap.stdout || '') + (snap.stderr ? ('\n[stderr]\n' + stripAnsi(snap.stderr)) : '');
    pre.textContent = combined || '(Process completed with empty stdout)';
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
    hdr.innerHTML = `
      <div style="display:flex;align-items:center;gap:7px;min-width:0;">
        <span>🪟</span>
        <strong style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${snap.windowTitle || 'Windows App'}</strong>
        <span style="font-size:10px;padding:1px 6px;border-radius:5px;background:rgba(56,189,248,0.2);color:#38bdf8;font-weight:800;">${(snap.arch || 'win64').toUpperCase()} · ${apiBadge}</span>
      </div>
      <div style="display:flex;align-items:center;gap:8px;flex-shrink:0;color:#94a3b8;font-family:var(--mono,monospace);font-size:11px;">
        <span>${snap.width || 640}×${snap.height || 480}</span>
        <span>F:${snap.frameCount || 0}</span>
        <button class="btn btn-sm win32-step-btn" style="font-size:10.5px;padding:2px 8px;">▶ Step Frame</button>
      </div>
    `;
    hdr.querySelector('.win32-step-btn').onclick = () => {
      inst.callWorker('tickTimers').then((sj) => inst.applySnapshotJSON(sj, true)).catch(() => {});
    };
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

  function renderHarmonyNative(inst, snap) {
    inst.elScreen.innerHTML = '';
    const primary = snap.themePrimary || '#0A59F7';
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
    bar.innerHTML = `
      <div style="display:flex;align-items:center;gap:10px;min-width:0;">
        ${snap.iconDataUri
          ? `<img src="${snap.iconDataUri}" alt="" style="width:34px;height:34px;border-radius:9px;object-fit:cover;flex-shrink:0;" />`
          : `<div style="width:34px;height:34px;border-radius:9px;background:${primary};color:#fff;display:flex;align-items:center;justify-content:center;font-weight:800;font-size:14px;">HM</div>`}
        <div style="min-width:0;">
          <div style="font-size:14.5px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${snap.appName || 'HarmonyOS App'}</div>
          <div style="font-size:10.5px;color:${fgSub};overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${(snap.packageFormat || 'hap').toUpperCase()} · ${snap.arkVmVersion || 'ArkTS'} · ${snap.bundleName || ''}</div>
        </div>
      </div>
      <span style="font-size:10px;padding:2px 7px;border-radius:999px;background:rgba(10,89,247,0.12);color:${primary};font-weight:700;flex-shrink:0;">HarmonyOS</span>
    `;
    wrap.appendChild(bar);

    const body = document.createElement('div');
    body.style.cssText = 'flex:1;overflow-y:auto;padding:12px;display:flex;flex-direction:column;gap:10px;';

    const dispatchArk = (action, value) => {
      inst.callWorker('harmonyAction', { action, value: value || '' })
        .then((sj) => inst.applySnapshotJSON(sj, true))
        .catch(() => {});
    };

    const renderNode = (node) => {
      if (!node) return document.createElement('span');
      switch (node.type) {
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
          inp.value = node.value || '';
          inp.style.cssText = `flex:1;width:100%;padding:8px 11px;border-radius:10px;border:1px solid rgba(148,163,184,0.3);background:${isDark ? '#0F172A' : '#F8FAFC'};color:${fgText};font-size:13px;outline:none;`;
          inp.onchange = () => dispatchArk(node.action, inp.value);
          inp.onkeydown = (e) => { if (e.key === 'Enter') dispatchArk(node.action, inp.value); };
          return inp;
        }
        case 'Button': {
          const btn = document.createElement('button');
          btn.className = 'harmony-action-btn';
          btn.textContent = node.text || 'Button';
          btn.style.cssText = `border:none;cursor:pointer;padding:8px 14px;border-radius:999px;font-size:12.5px;font-weight:700;background:${node.bgColor || primary};color:${node.color || '#FFFFFF'};align-self:flex-start;`;
          btn.onclick = () => {
            const pendingInp = body.querySelector('input.harmony-text-input');
            if (pendingInp && pendingInp.value) {
              inst.callWorker('harmonyAction', { action: 'input:draftText', value: pendingInp.value })
                .then(() => inst.callWorker('harmonyAction', { action: node.action, value: '' }))
                .then((sj) => inst.applySnapshotJSON(sj, true))
                .catch(() => {});
            } else {
              dispatchArk(node.action, '');
            }
          };
          return btn;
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

    const origHasVisibleUI = proto.hasVisibleUI;
    proto.hasVisibleUI = function () {
      const s = this.snapshot;
      if (s && ((s.platform === 'linux' && s.linux) || (s.platform === 'win32' && s.win32) || (s.platform === 'harmony' && s.harmony) || (s.platform === 'vbox' && s.vbox))) {
        return true;
      }
      return origHasVisibleUI.call(this);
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
        else if (us.platform === 'harmony' && us.harmony) renderHarmonyNative(this, us.harmony);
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
    if (fmt.isVBox) {
      if (window.__wasmanyVBox && typeof window.__wasmanyVBox.openWithFile === 'function') {
        await window.__wasmanyVBox.openWithFile(file, bytes);
      }
      return null;
    }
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
      return studio.addInstance({
        name: meta.name,
        displayName: meta.name,
        originalName: meta.originalName || file.name,
        platform,
        appDir: meta.appDir,
        bytes,
      });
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
    if (!studio || studio.__multiPlatformPatched) return;
    studio.__multiPlatformPatched = true;

    const origAdd = studio.addInstance;
    studio.addInstance = function (spec) {
      const inst = origAdd.call(this, spec);
      ensureInstancePatched(inst);
      return inst;
    };

    // If any instance was already auto-launched before this script ran, patch its prototype now
    const existing = studio.getInstances ? studio.getInstances() : [];
    if (existing.length > 0) ensureInstancePatched(existing[0]);

    const origHandleFiles = studio.handleIncomingPackageFiles
      ? studio.handleIncomingPackageFiles.bind(studio)
      : async () => [];

    studio.handleIncomingPackageFiles = async function (rawFiles, opts = {}) {
      const all = Array.from(rawFiles || []).filter((f) => Boolean(f && f.size > 0));
      const nativeMobile = [];
      const out = [];
      for (const f of all) {
        const l = (f.name || '').toLowerCase();
        if (/\.(ipa|apk|apks|xapk|apkm)$/i.test(l)) {
          nativeMobile.push(f);
        } else {
          out.push(await handleMultiPlatformFile(f, studio, origHandleFiles, opts));
        }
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

    window.addEventListener('drop', async (ev) => {
      const dt = ev.dataTransfer;
      if (!dt || !dt.files || dt.files.length === 0) return;
      const dropped = Array.from(dt.files);
      const hasExtra = dropped.some((f) => !/\.(ipa|apk|apks|xapk|apkm)$/i.test(f.name || ''));
      if (hasExtra) {
        ev.preventDefault();
        ev.stopImmediatePropagation();
        await studio.handleIncomingPackageFiles(dropped);
      }
    }, true);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', patchStudio);
  } else {
    patchStudio();
  }
})();
