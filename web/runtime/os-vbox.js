// WasmAny Browser OS — Oracle VM VirtualBox Appliance Manager & Ring-0 x86 Graphical Linux LiveCD Hypervisor
(function () {
  'use strict';

  const WIN_ID = 'os-vbox';
  let winEl = null;
  let v86ScriptPromise = null;
  let emulator = null;
  let vmRunning = false;
  let vmPaused = false;
  let selectedISO = {
    name: 'TinyCore Linux Graphical LiveCD (X11 / FLWM)',
    url: '/samples/vbox/TinyCore-current.iso',
    buffer: null,
    ramMB: 256,
    vramMB: 16,
    autoEnterBoot: true,
  };

  let vboxAssetPaths = null;
  async function resolveVBoxAssetPaths() {
    if (vboxAssetPaths) return vboxAssetPaths;
    try {
      const probe = await fetch('./runtime/vbox/v86.wasm', { method: 'HEAD' });
      if (probe.ok && !(probe.headers.get('content-type') || '').includes('text/html')) {
        vboxAssetPaths = {
          script: './runtime/vbox/libv86.js',
          wasm: './runtime/vbox/v86.wasm',
          bios: './runtime/vbox/seabios.bin',
          vgaBios: './runtime/vbox/vgabios.bin',
        };
        return vboxAssetPaths;
      }
    } catch (_) {}
    vboxAssetPaths = {
      script: 'https://unpkg.com/v86@0.5.494/build/libv86.js',
      wasm: 'https://unpkg.com/v86@0.5.494/build/v86.wasm',
      bios: 'https://cdn.jsdelivr.net/gh/copy/v86@master/bios/seabios.bin',
      vgaBios: 'https://cdn.jsdelivr.net/gh/copy/v86@master/bios/vgabios.bin',
    };
    return vboxAssetPaths;
  }

  async function ensureV86ScriptLoaded() {
    if (typeof window.V86 === 'function') return window.V86;
    if (v86ScriptPromise) return v86ScriptPromise;
    const assets = await resolveVBoxAssetPaths();
    v86ScriptPromise = new Promise((resolve, reject) => {
      const s = document.createElement('script');
      s.src = assets.script;
      s.onload = () => {
        if (typeof window.V86 === 'function') resolve(window.V86);
        else reject(new Error('libv86.js loaded without window.V86 constructor'));
      };
      s.onerror = () => reject(new Error('Failed to load ' + assets.script));
      document.head.appendChild(s);
    });
    return v86ScriptPromise;
  }

  function updateVBoxStatus(text) {
    if (!winEl) return;
    const el = winEl.querySelector('#vboxStatusText');
    if (el) el.textContent = text;
  }

  function destroyEmulator() {
    if (emulator) {
      try { emulator.destroy(); } catch (_) {}
      emulator = null;
    }
    vmRunning = false;
    vmPaused = false;
    if (winEl) {
      const sc = winEl.querySelector('#vboxScreenContainer');
      if (sc) {
        sc.innerHTML = `
          <div id="vboxTextScreen" style="white-space:pre;font:13px/14px monospace;color:#e2e8f0;"></div>
          <canvas id="vboxVgaCanvas" style="display:none;max-width:100%;max-height:100%;object-fit:contain;"></canvas>
        `;
      }
    }
  }

  function sendEnterKey() {
    if (!emulator) return;
    try {
      // PS/2 Enter make (0x1C) + break (0x9C)
      emulator.keyboard_send_scancodes([0x1c, 0x9c]);
      updateVBoxStatus('已向虚拟机发送 ⏎ Enter 键，正在引导 Linux 内核与 X11 图形桌面…');
    } catch (_) {}
  }

  async function bootSelectedVM() {
    ensureVBoxWindow();
    destroyEmulator();
    const ramSel = winEl.querySelector('#vboxRamSelect');
    const ramMB = ramSel ? ( parseInt(ramSel.value, 10) || 256 ) : (selectedISO.ramMB || 256);

    updateVBoxStatus('正在加载 WasmAny VirtualBox Ring-0 x86 Hypervisor (SeaBIOS + Bochs SVGA)…');
    try {
      const V86Ctor = await ensureV86ScriptLoaded();
      const sc = winEl.querySelector('#vboxScreenContainer');
      const placeholder = winEl.querySelector('#vboxIdleOverlay');
      if (placeholder) placeholder.style.display = 'none';

      const assets = await resolveVBoxAssetPaths();
      const cfg = {
        wasm_path: assets.wasm,
        memory_size: ramMB * 1024 * 1024,
        vga_memory_size: 16 * 1024 * 1024,
        screen_container: sc,
        bios: { url: assets.bios },
        vga_bios: { url: assets.vgaBios },
        acpi: true,
        boot_order: 0x123,
        autostart: true,
      };

      if (selectedISO.buffer) {
        const isHDD = /\.(vdi|img|raw)$/i.test(selectedISO.name);
        if (isHDD) {
          cfg.hda = { buffer: selectedISO.buffer };
        } else {
          cfg.cdrom = { buffer: selectedISO.buffer };
        }
      } else if (selectedISO.url) {
        // Fetch full ISO into ArrayBuffer so booting works smoothly even without chunked range size guessing
        updateVBoxStatus(`正在加载 LiveCD 镜像: ${selectedISO.name} …`);
        const resp = await fetch(selectedISO.url);
        if (!resp.ok) throw new Error(`HTTP ${resp.status} loading ${selectedISO.url} (也可点击「导入 ISO/VDI」从本地选择镜像)`);
        const ab = await resp.arrayBuffer();
        cfg.cdrom = { buffer: ab };
      } else {
        throw new Error('请先选择或导入一个 .iso / .vdi 镜像');
      }

      emulator = new V86Ctor(cfg);
      vmRunning = true;
      vmPaused = false;
      updateVBoxStatus(`运行中: ${selectedISO.name} (${ramMB} MB RAM · SeaBIOS + VBE SVGA)`);

      emulator.add_listener('screen-set-mode', (isGraphical) => {
        if (isGraphical) {
          updateVBoxStatus(`✓ X11 图形显示模式已激活 (SVGA Framebuffer) — ${selectedISO.name}`);
        }
      });

      // Automatically press Enter once ISOLINUX boot menu appears (~2.2s) so LiveCD boots straight to GUI desktop!
      if (selectedISO.autoEnterBoot) {
        setTimeout(() => { if (vmRunning && emulator) sendEnterKey(); }, 2200);
        setTimeout(() => { if (vmRunning && emulator) sendEnterKey(); }, 4200);
      }
    } catch (err) {
      updateVBoxStatus('启动失败: ' + String(err.message || err));
    }
  }

  async function importLocalAppliance(file, optBytes) {
    const u8 = optBytes || new Uint8Array(await file.arrayBuffer());
    const lower = file.name.toLowerCase();
    ensureVBoxWindow();

    if (lower.endsWith('.vbox') || lower.endsWith('.ovf')) {
      const xmlText = new TextDecoder().decode(u8);
      const nameM = xmlText.match(/<Machine[^>]*name="([^"]+)"/i);
      const osM = xmlText.match(/OSType="([^"]+)"/i);
      const ramM = xmlText.match(/RAMSize="(\d+)"/i);
      const dvdM = xmlText.match(/DVDImages[\s\S]*?location="([^"]+)"/i);
      const parsedName = (nameM && nameM[1]) || file.name;
      const parsedRAM = ramM ? parseInt(ramM[1], 10) : 256;
      const ramSel = winEl.querySelector('#vboxRamSelect');
      if (ramSel && [128, 256, 512].includes(parsedRAM)) ramSel.value = String(parsedRAM);
      winEl.querySelector('#vboxMachineMeta').textContent =
        `已解析 VirtualBox 配置: ${parsedName} · OS=${(osM && osM[1]) || 'Linux'} · RAM=${parsedRAM}MB` +
        (dvdM ? ` · 挂载镜像=${dvdM[1]}` : '');
      updateVBoxStatus(`✓ 已加载 .vbox 虚拟机定义「${parsedName}」，点击「▶ 启动 LiveCD」即可引导`);
      return;
    }

    selectedISO = {
      name: file.name,
      url: '',
      buffer: u8.buffer.slice(u8.byteOffset, u8.byteOffset + u8.byteLength),
      ramMB: 256,
      vramMB: 16,
      autoEnterBoot: lower.endsWith('.iso'),
    };
    const mb = (u8.byteLength / (1024 * 1024)).toFixed(1);
    winEl.querySelector('#vboxMachineMeta').textContent = `当前挂载介质: ${file.name} (${mb} MB)`;
    updateVBoxStatus(`已挂载 ${file.name} (${mb} MB)，正在启动虚拟机…`);
    await bootSelectedVM();
  }

  function ensureVBoxWindow() {
    if (winEl) return winEl;
    winEl = document.createElement('div');
    winEl.id = 'osVBoxWindow';
    winEl.className = 'os-window os-tool-window';
    winEl.style.cssText = 'display:none;width:920px;height:650px;left:110px;top:46px;';
    winEl.innerHTML = `
      <div class="os-win-titlebar" data-drag-handle="1">
        <div class="os-win-title-group">
          <span>📦</span>
          <span class="os-win-title">Oracle VM VirtualBox Manager — Ring-0 x86 Graphical Linux LiveCD</span>
        </div>
        <div class="os-win-controls">
          <button class="os-win-btn" id="btnMinVBox" title="Minimize">−</button>
          <button class="os-win-btn" id="btnMaxVBox" title="Maximize">□</button>
          <button class="os-win-btn os-win-btn-close" id="btnCloseVBox" title="Close">&times;</button>
        </div>
      </div>
      <div class="os-tool-body" style="display:flex;flex-direction:column;gap:8px;padding:10px 12px;height:calc(100% - 38px);overflow:hidden;">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;padding:7px 10px;border-radius:9px;background:rgba(15,23,42,0.68);border:1px solid rgba(148,163,184,0.2);">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
            <button class="btn btn-primary btn-sm" id="btnVBoxStart">▶ 启动图形 Linux LiveCD</button>
            <button class="btn btn-sm" id="btnVBoxEnter" title="向 ISOLINUX 发送回车立即引导">⏎ 发送回车</button>
            <button class="btn btn-sm" id="btnVBoxPause">⏸ 暂停/继续</button>
            <button class="btn btn-sm" id="btnVBoxReset">↻ 重置</button>
            <button class="btn btn-sm btn-ghost" id="btnVBoxImport">📂 导入 .vbox / .iso / .vdi</button>
            <input id="vboxFileInput" type="file" accept=".vbox,.ova,.ovf,.vdi,.iso,.img" hidden />
          </div>
          <div style="display:flex;align-items:center;gap:6px;">
            <span style="font-size:11.5px;color:#94a3b8;">内存:</span>
            <select id="vboxRamSelect" class="ts-input" style="width:92px;padding:4px 6px;font-size:11.5px;">
              <option value="128">128 MB</option>
              <option value="256" selected>256 MB</option>
              <option value="512">512 MB</option>
            </select>
          </div>
        </div>

        <div style="display:flex;align-items:center;justify-content:space-between;font-size:11.5px;color:#94a3b8;padding:0 2px;">
          <span id="vboxMachineMeta">预设虚拟机: TinyCore Linux Graphical LiveCD (Xvesa X11 + FLWM 图形桌面 · 24 MB ISO)</span>
          <span id="vboxStatusText" style="color:#38bdf8;">就绪 — 点击「▶ 启动图形 Linux LiveCD」引导桌面</span>
        </div>

        <div style="position:relative;flex:1;background:#000;border-radius:9px;border:1px solid rgba(148,163,184,0.25);overflow:hidden;display:flex;align-items:center;justify-content:center;">
          <div id="vboxIdleOverlay" style="position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;padding:24px;text-align:center;color:#cbd5e1;z-index:2;background:radial-gradient(circle at center,rgba(15,23,42,0.88),rgba(2,6,23,0.97));">
            <div style="font-size:34px;">🐧</div>
            <div style="font-size:15px;font-weight:700;color:#f8fafc;">Oracle VM VirtualBox 兼容全系统 x86 虚拟化引擎</div>
            <div style="font-size:12px;color:#94a3b8;max-width:560px;line-height:1.55;">
              支持解析 VirtualBox <code>.vbox</code> / <code>.ova</code> / <code>.vdi</code> 与 El Torito <code>.iso</code>，通过纯浏览器 WebAssembly JIT 全系统虚拟化（SeaBIOS + IDE CD-ROM + Bochs VBE SVGA + PS/2 键鼠）直接启动带 X11 窗口管理器的 Linux LiveCD 图形桌面。
            </div>
          </div>
          <div id="vboxScreenContainer" tabindex="0" style="width:100%;height:100%;display:flex;align-items:center;justify-content:center;outline:none;">
            <div id="vboxTextScreen" style="white-space:pre;font:13px/14px monospace;color:#e2e8f0;"></div>
            <canvas id="vboxVgaCanvas" style="display:none;max-width:100%;max-height:100%;object-fit:contain;"></canvas>
          </div>
        </div>
      </div>
    `;
    document.body.appendChild(winEl);

    winEl.querySelector('#btnVBoxStart').onclick = () => bootSelectedVM();
    winEl.querySelector('#btnVBoxEnter').onclick = () => sendEnterKey();
    winEl.querySelector('#btnVBoxPause').onclick = () => {
      if (!emulator) return;
      if (vmPaused) {
        emulator.run();
        vmPaused = false;
        updateVBoxStatus('虚拟机已恢复运行');
      } else {
        emulator.stop();
        vmPaused = true;
        updateVBoxStatus('虚拟机已暂停');
      }
    };
    winEl.querySelector('#btnVBoxReset').onclick = () => {
      if (emulator) emulator.restart();
    };
    const fInput = winEl.querySelector('#vboxFileInput');
    winEl.querySelector('#btnVBoxImport').onclick = () => fInput.click();
    fInput.onchange = async () => {
      if (fInput.files && fInput.files[0]) {
        await importLocalAppliance(fInput.files[0]);
        fInput.value = '';
      }
    };

    winEl.querySelector('#btnCloseVBox').onclick = () => closeVBox();
    winEl.querySelector('#btnMinVBox').onclick = () => {
      if (window.__wasmanyWM) window.__wasmanyWM.minimizeWindow(WIN_ID);
    };
    winEl.querySelector('#btnMaxVBox').onclick = () => {
      if (window.__wasmanyWM) window.__wasmanyWM.toggleMaximize(WIN_ID);
    };
    return winEl;
  }

  function openVBox() {
    const el = ensureVBoxWindow();
    el.style.display = 'flex';
    if (window.__wasmanyWM) {
      window.__wasmanyWM.registerWindow({
        id: WIN_ID,
        el,
        title: 'Oracle VM VirtualBox',
        kind: 'tool',
        icon: '📦',
        defaultWidth: 920,
        defaultHeight: 650,
        onClose: () => closeVBox(),
      });
      window.__wasmanyWM.restoreWindow(WIN_ID);
      window.__wasmanyWM.focusWindow(WIN_ID);
    }
  }

  function closeVBox() {
    destroyEmulator();
    if (!winEl) return;
    winEl.style.display = 'none';
    if (window.__wasmanyWM) window.__wasmanyWM.unregisterWindow(WIN_ID);
  }

  const deskBtn = document.getElementById('deskIconVBox');
  if (deskBtn) deskBtn.addEventListener('click', openVBox);

  window.__wasmanyVBox = {
    open: openVBox,
    close: closeVBox,
    bootSelectedVM,
    sendEnterKey,
    openWithFile: async (file, bytes) => {
      openVBox();
      await importLocalAppliance(file, bytes);
    },
    getEmulator: () => emulator,
  };
})();
