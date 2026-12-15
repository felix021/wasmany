// WasmAny Device, Sensors, GPS, Camera & Microphone Control Panel + Hardware Passthrough
(function () {
  'use strict';

  const STORAGE_KEY = 'wasmany_hw_config_v1';

  const DEVICE_PRESETS = {
    pixel8pro: {
      brand: 'google', manufacturer: 'Google', model: 'Pixel 8 Pro', device: 'husky', product: 'husky',
      hardware: 'husky', board: 'husky',
      fingerprint: 'google/husky/husky:14/AP2A.240805.005/12025142:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'AP2A.240805.005',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-05',
      bootloader: 'ripcurrent-14.4-11805411', radioVersion: 'g5300q-240308-240528-B-11898727',
      iosModel: 'iPhone', iosMachine: 'iPhone16,1', iosVersion: '17.6.1', iosDeviceName: 'iPhone',
    },
    s24ultra: {
      brand: 'samsung', manufacturer: 'samsung', model: 'SM-S928B', device: 'e3q', product: 'e3qxxx',
      hardware: 'qcom', board: 'pineapple',
      fingerprint: 'samsung/e3qxxx/e3q:14/UP1A.231005.007/S928BXXU3AXFE:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'UP1A.231005.007',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-07-01',
      bootloader: 'S928BXXU3AXFE', radioVersion: 'S928BXXU3AXFE',
      iosModel: 'iPhone', iosMachine: 'iPhone16,2', iosVersion: '17.6.1', iosDeviceName: 'iPhone 15 Pro Max',
    },
    iphone15pro: {
      brand: 'google', manufacturer: 'Google', model: 'Pixel 8 Pro', device: 'husky', product: 'husky',
      hardware: 'husky', board: 'husky',
      fingerprint: 'google/husky/husky:14/AP2A.240805.005/12025142:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'AP2A.240805.005',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-05',
      bootloader: 'ripcurrent-14.4-11805411', radioVersion: 'g5300q-240308-240528-B-11898727',
      iosModel: 'iPhone', iosMachine: 'iPhone16,1', iosVersion: '17.6.1', iosDeviceName: 'iPhone',
    },
  };

  const GPS_PRESETS = {
    sg: { label: 'Singapore (Marina Bay)', lat: 1.2834, lng: 103.8607, alt: 15 },
    sf: { label: 'San Francisco', lat: 37.7749, lng: -122.4194, alt: 24 },
    tokyo: { label: 'Tokyo (Shibuya)', lat: 35.6595, lng: 139.7004, alt: 32 },
    beijing: { label: 'Beijing', lat: 39.9042, lng: 116.4074, alt: 45 },
    london: { label: 'London', lat: 51.5074, lng: -0.1278, alt: 18 },
    nyc: { label: 'New York', lat: 40.7128, lng: -74.006, alt: 14 },
  };

  const POSE_PRESETS = {
    portrait: { label: 'Handheld Portrait', pitch: 58, roll: -1.8, yaw: 124 },
    landscape: { label: 'Landscape Game', pitch: 12, roll: -68, yaw: 45 },
    desk: { label: 'Flat on Desk', pitch: 0.4, roll: 0.2, yaw: 0 },
    upside: { label: 'Face Down', pitch: 178, roll: 0, yaw: 180 },
  };

  function defaultConfig() {
    return {
      device: {
        ...DEVICE_PRESETS.pixel8pro,
        androidId: '9f3a8c21e4b760d5',
        imei: '358240051111110',
        imsi: '525010123456789',
        gaid: '38400000-8cf0-11bd-b23e-10b96e40000d',
        carrierName: 'Singtel',
        simOperator: '52501',
        countryIso: 'sg',
        language: 'en-SG',
        timezone: 'Asia/Singapore',
        idfa: 'A1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D',
        idfv: '7E8F9A0B-1C2D-4E3F-9A8B-7C6D5E4F3A2B',
        iosCarrier: 'Singtel',
        iosMcc: '525',
        iosMnc: '01',
        wifiSsid: 'HomeWiFi-5G',
        wifiBssid: 'a4:2b:8c:19:4e:f2',
        wifiIp: '192.168.1.108',
        wifiLinkSpeed: 866,
        wifiRssi: -52,
        hideRootAndEmulator: true,
        batteryPct: 87,
        charging: false,
      },
      location: {
        latitude: 1.2834,
        longitude: 103.8607,
        altitude: 15,
        accuracy: 6.5,
        speed: 0,
        bearing: 0,
        enableGpsDrift: true,
        passthrough: false,
      },
      motion: {
        pitchDeg: 58,
        rollDeg: -1.8,
        yawDeg: 124,
        handJitter: true,
        jitterAmplitude: 1.0,
        lightLux: 320,
        proximityNear: false,
        passthrough: false,
        shakeUntilUnixMs: 0,
      },
      media: {
        cameraMode: 'simulated',
        micMode: 'simulated',
        cameraFacing: 'back',
        cameraWidth: 640,
        cameraHeight: 480,
        micSampleRate: 16000,
        micToneHz: 440,
      },
    };
  }

  function loadConfig() {
    const def = defaultConfig();
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (!raw) return def;
      const parsed = JSON.parse(raw);
      return {
        device: { ...def.device, ...(parsed.device || {}) },
        location: { ...def.location, ...(parsed.location || {}) },
        motion: { ...def.motion, ...(parsed.motion || {}) },
        media: { ...def.media, ...(parsed.media || {}) },
      };
    } catch (_) {
      return def;
    }
  }

  let cfg = loadConfig();
  const syncedWorkers = new WeakSet();
  let drawerOpen = false;
  let activeTab = 'sensors';
  let telemetryTimer = null;

  // Media capture state
  let camStream = null;
  let camVideoEl = null;
  let camFrameTimer = null;
  let camCustomUrl = null;
  let micStream = null;
  let micCtx = null;
  let micNode = null;
  let micAudioEl = null;
  let micCustomUrl = null;
  let micLevel = 0;
  let geoWatchId = null;
  let sensorListenersAttached = false;

  function saveConfig() {
    try { localStorage.setItem(STORAGE_KEY, JSON.stringify(cfg)); } catch (_) {}
  }

  function getInstances() {
    return (window.__wasmanyStudio && window.__wasmanyStudio.getInstances)
      ? window.__wasmanyStudio.getInstances()
      : [];
  }

  function broadcastConfig() {
    saveConfig();
    for (const inst of getInstances()) {
      if (inst && inst.worker && inst.callWorker) {
        inst.callWorker('setHWConfig', { config: cfg }).catch(() => {});
        syncedWorkers.add(inst.worker);
      }
    }
  }

  function broadcastSensor(sample) {
    for (const inst of getInstances()) {
      if (inst && inst.worker && inst.callWorker) {
        inst.callWorker('pushHardwareSensor', { sample }).catch(() => {});
      }
    }
  }

  function broadcastCameraFrame(u8, w, h) {
    for (const inst of getInstances()) {
      if (inst && inst.worker && inst.callWorker) {
        inst.callWorker('pushCameraFrame', { bytes: u8, width: w, height: h }).catch(() => {});
      }
    }
  }

  function broadcastMicPCM16(u8) {
    for (const inst of getInstances()) {
      if (inst && inst.worker && inst.callWorker) {
        inst.callWorker('pushMicPCM16', { bytes: u8 }).catch(() => {});
      }
    }
  }

  // Native mobile shell passthrough hooks (called by Android MainActivity / iOS WasmAnyViewController)
  window.__wasmanyNativeSensor = function (sample) {
    if (!sample || typeof sample !== 'object') return;
    if (!cfg.motion.passthrough) {
      cfg.motion.passthrough = true;
      broadcastConfig();
    }
    broadcastSensor(sample);
  };

  window.__wasmanyNativeLocation = function (loc) {
    if (!loc || typeof loc !== 'object') return;
    cfg.location.latitude = Number(loc.latitude) || cfg.location.latitude;
    cfg.location.longitude = Number(loc.longitude) || cfg.location.longitude;
    if (loc.altitude != null) cfg.location.altitude = Number(loc.altitude);
    if (loc.accuracy != null) cfg.location.accuracy = Number(loc.accuracy);
    if (loc.speed != null) cfg.location.speed = Number(loc.speed);
    if (loc.bearing != null) cfg.location.bearing = Number(loc.bearing);
    cfg.location.passthrough = true;
    broadcastConfig();
  };

  // Browser DeviceMotion / DeviceOrientation passthrough
  function attachBrowserSensors() {
    if (sensorListenersAttached) return;
    sensorListenersAttached = true;
    let lastOrient = [0, 58, 0];
    window.addEventListener('deviceorientation', (ev) => {
      if (!cfg.motion.passthrough) return;
      lastOrient = [ev.alpha || 0, ev.beta || 0, ev.gamma || 0];
    });
    window.addEventListener('devicemotion', (ev) => {
      if (!cfg.motion.passthrough) return;
      const ag = ev.accelerationIncludingGravity || {};
      const al = ev.acceleration || {};
      const rr = ev.rotationRate || {};
      const d2r = Math.PI / 180;
      broadcastSensor({
        timestampNs: Math.round(performance.now() * 1e6),
        accel: [ag.x || 0, ag.y || 9.81, ag.z || 0],
        gravity: [(ag.x || 0) - (al.x || 0), (ag.y || 9.81) - (al.y || 0), (ag.z || 0) - (al.z || 0)],
        linearAccel: [al.x || 0, al.y || 0, al.z || 0],
        gyro: [(rr.alpha || 0) * d2r, (rr.beta || 0) * d2r, (rr.gamma || 0) * d2r],
        magnet: [18, 25, -32],
        rotationVec: [0, 0, 0, 1],
        orientation: lastOrient,
        lightLux: cfg.motion.lightLux,
        proximityCm: cfg.motion.proximityNear ? 0 : 5,
        pressureHpa: 1013.25,
      });
    });
  }

  function updateGeolocationWatch() {
    if (geoWatchId != null && navigator.geolocation) {
      navigator.geolocation.clearWatch(geoWatchId);
      geoWatchId = null;
    }
    if (cfg.location.passthrough && navigator.geolocation) {
      geoWatchId = navigator.geolocation.watchPosition(
        (pos) => {
          cfg.location.latitude = pos.coords.latitude;
          cfg.location.longitude = pos.coords.longitude;
          if (pos.coords.altitude != null) cfg.location.altitude = pos.coords.altitude;
          if (pos.coords.accuracy != null) cfg.location.accuracy = pos.coords.accuracy;
          if (pos.coords.speed != null) cfg.location.speed = pos.coords.speed;
          if (pos.coords.heading != null) cfg.location.bearing = pos.coords.heading;
          broadcastConfig();
          renderActiveTab();
        },
        () => {},
        { enableHighAccuracy: true, maximumAge: 2000 }
      );
    }
  }

  function stopCameraCapture() {
    if (camFrameTimer) { clearInterval(camFrameTimer); camFrameTimer = null; }
    if (camStream) { camStream.getTracks().forEach((tr) => tr.stop()); camStream = null; }
    if (camVideoEl) { camVideoEl.pause(); camVideoEl.srcObject = null; camVideoEl.removeAttribute('src'); }
  }

  async function startCameraCapture(customFile) {
    stopCameraCapture();
    const preview = document.getElementById('hwCamPreview');
    const status = document.getElementById('hwCamStatus');
    if (cfg.media.cameraMode === 'simulated') {
      if (status) status.textContent = 'Simulated dynamic test pattern (640×480)';
      drawSimulatedPreview(preview);
      return;
    }
    if (!camVideoEl) {
      camVideoEl = document.createElement('video');
      camVideoEl.muted = true;
      camVideoEl.playsInline = true;
      camVideoEl.loop = true;
    }
    try {
      if (cfg.media.cameraMode === 'physical') {
        if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
          throw new Error('getUserMedia unavailable in this browser context');
        }
        camStream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: cfg.media.cameraFacing === 'front' ? 'user' : 'environment', width: 640, height: 480 },
          audio: false,
        });
        camVideoEl.srcObject = camStream;
        await camVideoEl.play();
        if (status) status.textContent = 'Live physical webcam active';
      } else if (cfg.media.cameraMode === 'custom') {
        if (customFile) {
          if (camCustomUrl) URL.revokeObjectURL(camCustomUrl);
          camCustomUrl = URL.createObjectURL(customFile);
        }
        if (!camCustomUrl) {
          if (status) status.textContent = 'Select a video file (.mp4/.webm) to stream as camera input';
          return;
        }
        camVideoEl.src = camCustomUrl;
        await camVideoEl.play();
        if (status) status.textContent = 'Streaming custom video file as virtual camera';
      }
      const capCanvas = document.createElement('canvas');
      capCanvas.width = 320;
      capCanvas.height = 240;
      const ctx = capCanvas.getContext('2d');
      camFrameTimer = setInterval(() => {
        if (!camVideoEl || camVideoEl.readyState < 2) return;
        ctx.drawImage(camVideoEl, 0, 0, 320, 240);
        if (preview) {
          const pctx = preview.getContext('2d');
          pctx.drawImage(capCanvas, 0, 0, preview.width, preview.height);
        }
        capCanvas.toBlob(async (blob) => {
          if (!blob) return;
          const ab = await blob.arrayBuffer();
          broadcastCameraFrame(new Uint8Array(ab), 320, 240);
        }, 'image/jpeg', 0.72);
      }, 220);
    } catch (err) {
      if (status) status.textContent = 'Camera fallback to simulated: ' + ((err && err.message) || err);
      cfg.media.cameraMode = 'simulated';
      broadcastConfig();
    }
  }

  function drawSimulatedPreview(canvas) {
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    const w = canvas.width, h = canvas.height;
    const bars = ['#ebebeb', '#ebeb10', '#10ebeb', '#10eb10', '#eb10eb', '#eb1010', '#1010eb'];
    const bw = w / bars.length;
    bars.forEach((c, i) => { ctx.fillStyle = c; ctx.fillRect(i * bw, 0, bw + 1, h); });
    ctx.strokeStyle = '#fff';
    ctx.lineWidth = 2;
    ctx.beginPath(); ctx.arc(w / 2, h / 2, 18, 0, Math.PI * 2); ctx.stroke();
    ctx.fillStyle = 'rgba(2,6,23,0.72)';
    ctx.fillRect(6, h - 22, 122, 17);
    ctx.fillStyle = '#38bdf8';
    ctx.font = '10px monospace';
    ctx.fillText('SIM CAM ' + cfg.media.cameraFacing.toUpperCase(), 10, h - 10);
  }

  function stopMicCapture() {
    if (micNode) { try { micNode.disconnect(); } catch (_) {} micNode = null; }
    if (micCtx) { try { micCtx.close(); } catch (_) {} micCtx = null; }
    if (micStream) { micStream.getTracks().forEach((tr) => tr.stop()); micStream = null; }
    if (micAudioEl) { micAudioEl.pause(); micAudioEl.removeAttribute('src'); }
    micLevel = 0;
  }

  async function startMicCapture(customFile) {
    stopMicCapture();
    const status = document.getElementById('hwMicStatus');
    if (cfg.media.micMode === 'simulated') {
      if (status) status.textContent = 'Simulated modulated PCM16 (' + cfg.media.micToneHz + ' Hz)';
      return;
    }
    try {
      const AC = window.AudioContext || window.webkitAudioContext;
      micCtx = new AC({ sampleRate: 16000 });
      let sourceNode = null;
      if (cfg.media.micMode === 'physical') {
        if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
          throw new Error('getUserMedia unavailable');
        }
        micStream = await navigator.mediaDevices.getUserMedia({ audio: true, video: false });
        sourceNode = micCtx.createMediaStreamSource(micStream);
        if (status) status.textContent = 'Live physical microphone active (16kHz PCM16)';
      } else if (cfg.media.micMode === 'custom') {
        if (customFile) {
          if (micCustomUrl) URL.revokeObjectURL(micCustomUrl);
          micCustomUrl = URL.createObjectURL(customFile);
        }
        if (!micCustomUrl) {
          if (status) status.textContent = 'Select an audio file (.wav/.mp3) to stream as mic input';
          return;
        }
        if (!micAudioEl) {
          micAudioEl = document.createElement('audio');
          micAudioEl.loop = true;
        }
        micAudioEl.src = micCustomUrl;
        sourceNode = micCtx.createMediaElementSource(micAudioEl);
        await micAudioEl.play();
        if (status) status.textContent = 'Streaming custom audio file as virtual microphone';
      }
      if (sourceNode && micCtx.createScriptProcessor) {
        micNode = micCtx.createScriptProcessor(2048, 1, 1);
        micNode.onaudioprocess = (ev) => {
          const ch = ev.inputBuffer.getChannelData(0);
          const buf = new ArrayBuffer(ch.length * 2);
          const dv = new DataView(buf);
          let peak = 0;
          for (let i = 0; i < ch.length; i++) {
            const v = Math.max(-1, Math.min(1, ch[i]));
            const a = Math.abs(v);
            if (a > peak) peak = a;
            dv.setInt16(i * 2, Math.round(v * 32767), true);
          }
          micLevel = peak;
          broadcastMicPCM16(new Uint8Array(buf));
        };
        sourceNode.connect(micNode);
        micNode.connect(micCtx.destination);
      }
    } catch (err) {
      if (status) status.textContent = 'Mic fallback to simulated: ' + ((err && err.message) || err);
      cfg.media.micMode = 'simulated';
      broadcastConfig();
    }
  }

  function injectStyles() {
    if (document.getElementById('hwPanelStyles')) return;
    const style = document.createElement('style');
    style.id = 'hwPanelStyles';
    style.textContent = `
      .hw-drawer {
        position: fixed; top: 58px; right: 12px; width: 370px; max-width: calc(100vw - 24px);
        max-height: calc(100vh - 76px); background: rgba(15, 23, 42, 0.97);
        border: 1px solid rgba(148, 163, 184, 0.28); border-radius: 14px;
        box-shadow: 0 24px 64px rgba(0, 0, 0, 0.65); z-index: 950;
        display: none; flex-direction: column; overflow: hidden; backdrop-filter: blur(14px);
        color: #e2e8f0; font-size: 12px;
      }
      .hw-drawer.open { display: flex; }
      .hw-head { display:flex; align-items:center; justify-content:space-between; padding:10px 14px; border-bottom:1px solid rgba(148,163,184,0.16); background:rgba(2,6,23,0.6); }
      .hw-tabs { display:flex; gap:4px; padding:8px 10px 6px; border-bottom:1px solid rgba(148,163,184,0.14); background:rgba(2,6,23,0.35); }
      .hw-tab { flex:1; padding:6px 4px; border-radius:8px; border:1px solid transparent; background:transparent; color:#94a3b8; cursor:pointer; font-size:11.5px; font-weight:600; }
      .hw-tab.active { background:rgba(56,189,248,0.16); border-color:rgba(56,189,248,0.4); color:#38bdf8; }
      .hw-body { padding:12px 14px; overflow-y:auto; display:flex; flex-direction:column; gap:10px; }
      .hw-row { display:flex; flex-direction:column; gap:4px; }
      .hw-row-inline { display:flex; align-items:center; justify-content:space-between; gap:8px; }
      .hw-grid2 { display:grid; grid-template-columns:1fr 1fr; gap:8px; }
      .hw-label { font-size:11px; color:#94a3b8; font-weight:600; display:flex; justify-content:space-between; }
      .hw-input, .hw-select { width:100%; padding:6px 8px; border-radius:7px; border:1px solid rgba(148,163,184,0.25); background:#020617; color:#f8fafc; font-size:11.5px; font-family:var(--mono, monospace); outline:none; }
      .hw-presets { display:flex; flex-wrap:wrap; gap:5px; }
      .hw-chip { padding:4px 8px; border-radius:999px; border:1px solid rgba(148,163,184,0.28); background:rgba(30,41,59,0.7); color:#cbd5e1; cursor:pointer; font-size:11px; }
      .hw-chip:hover { border-color:#38bdf8; color:#38bdf8; }
      .hw-telemetry { background:#020617; border:1px solid rgba(56,189,248,0.22); border-radius:8px; padding:8px 10px; font-family:var(--mono, monospace); font-size:11px; line-height:1.55; color:#7dd3fc; }
      .hw-vu { height:8px; background:#020617; border-radius:999px; overflow:hidden; border:1px solid rgba(148,163,184,0.2); }
      .hw-vu-bar { height:100%; width:12%; background:linear-gradient(90deg,#22c55e,#eab308,#ef4444); transition:width 0.1s; }
    `;
    document.head.appendChild(style);
  }

  function buildUI() {
    injectStyles();
    const toolbar = document.querySelector('.topbar .toolbar');
    if (toolbar && !document.getElementById('btnHWPanel')) {
      const btn = document.createElement('button');
      btn.className = 'btn';
      btn.id = 'btnHWPanel';
      btn.textContent = '🎛 设备/传感器';
      btn.title = 'Device Profile, Anti-Root, GPS, Gyroscope, Camera & Microphone';
      btn.addEventListener('click', () => {
        drawerOpen = !drawerOpen;
        const dr = document.getElementById('hwDrawer');
        if (dr) dr.classList.toggle('open', drawerOpen);
        if (drawerOpen) {
          renderActiveTab();
          startTelemetryLoop();
        } else {
          stopTelemetryLoop();
        }
      });
      const langBtn = document.getElementById('btnLang');
      if (langBtn) toolbar.insertBefore(btn, langBtn);
      else toolbar.appendChild(btn);
    }

    if (document.getElementById('hwDrawer')) return;
    const dr = document.createElement('aside');
    dr.id = 'hwDrawer';
    dr.className = 'hw-drawer';
    dr.innerHTML = `
      <div class="hw-head">
        <strong>🎛 Device &amp; Hardware Simulator</strong>
        <button class="btn btn-sm btn-ghost" id="btnCloseHW">&times;</button>
      </div>
      <div class="hw-tabs">
        <button class="hw-tab active" data-hwtab="sensors">Sensors</button>
        <button class="hw-tab" data-hwtab="gps">GPS</button>
        <button class="hw-tab" data-hwtab="media">Cam &amp; Mic</button>
        <button class="hw-tab" data-hwtab="device">Device ID</button>
      </div>
      <div class="hw-body" id="hwBody"></div>
    `;
    document.body.appendChild(dr);
    document.getElementById('btnCloseHW').addEventListener('click', () => {
      drawerOpen = false;
      dr.classList.remove('open');
      stopTelemetryLoop();
    });
    dr.querySelectorAll('.hw-tab').forEach((tb) => {
      tb.addEventListener('click', () => {
        activeTab = tb.dataset.hwtab;
        dr.querySelectorAll('.hw-tab').forEach((x) => x.classList.toggle('active', x === tb));
        renderActiveTab();
      });
    });
  }

  function renderActiveTab() {
    const body = document.getElementById('hwBody');
    if (!body) return;

    if (activeTab === 'sensors') {
      body.innerHTML = `
        <div class="hw-telemetry" id="hwTelemetryBox">
          Accel: sampling…<br/>Gyro:  sampling…<br/>Mag:   sampling…
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>Pose Presets</span><button class="hw-chip" id="hwShakeBtn">⚡ Shake Device</button></div>
          <div class="hw-presets" id="hwPoseChips"></div>
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>Pitch (Tilt Front/Back)</span><span id="hwPitchVal">${cfg.motion.pitchDeg.toFixed(1)}°</span></div>
          <input type="range" min="-180" max="180" step="0.5" value="${cfg.motion.pitchDeg}" id="hwPitch" />
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>Roll (Tilt Left/Right)</span><span id="hwRollVal">${cfg.motion.rollDeg.toFixed(1)}°</span></div>
          <input type="range" min="-180" max="180" step="0.5" value="${cfg.motion.rollDeg}" id="hwRoll" />
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>Yaw (Compass Azimuth)</span><span id="hwYawVal">${cfg.motion.yawDeg.toFixed(0)}°</span></div>
          <input type="range" min="0" max="360" step="1" value="${cfg.motion.yawDeg}" id="hwYaw" />
        </div>
        <div class="hw-row-inline">
          <label><input type="checkbox" id="hwHandJitter" ${cfg.motion.handJitter ? 'checked' : ''} /> Realistic Human-Hand Tremor</label>
          <span style="color:#94a3b8;font-size:11px;">Amp: <span id="hwAmpVal">${cfg.motion.jitterAmplitude.toFixed(1)}x</span></span>
        </div>
        <input type="range" min="0" max="3" step="0.1" value="${cfg.motion.jitterAmplitude}" id="hwJitterAmp" />
        <div class="hw-grid2">
          <div class="hw-row">
            <div class="hw-label"><span>Light (lux)</span></div>
            <input class="hw-input" type="number" id="hwLux" value="${cfg.motion.lightLux}" />
          </div>
          <div class="hw-row" style="justify-content:flex-end;">
            <label style="padding-top:16px;"><input type="checkbox" id="hwProx" ${cfg.motion.proximityNear ? 'checked' : ''} /> Proximity Near (0 cm)</label>
          </div>
        </div>
        <label class="hw-row-inline" style="padding:6px 8px;border-radius:8px;background:rgba(56,189,248,0.08);border:1px solid rgba(56,189,248,0.2);">
          <span><input type="checkbox" id="hwSensorPass" ${cfg.motion.passthrough ? 'checked' : ''} /> Physical Sensor Passthrough (Browser / Mobile Shell)</span>
        </label>
      `;
      const chips = document.getElementById('hwPoseChips');
      Object.values(POSE_PRESETS).forEach((p) => {
        const b = document.createElement('button');
        b.className = 'hw-chip';
        b.textContent = p.label;
        b.onclick = () => {
          cfg.motion.pitchDeg = p.pitch; cfg.motion.rollDeg = p.roll; cfg.motion.yawDeg = p.yaw;
          cfg.motion.passthrough = false;
          broadcastConfig(); renderActiveTab();
        };
        chips.appendChild(b);
      });
      document.getElementById('hwShakeBtn').onclick = () => {
        for (const inst of getInstances()) {
          if (inst.worker && inst.callWorker) inst.callWorker('triggerShake', {}).catch(() => {});
        }
      };
      const bindSlider = (id, key, valId, suffix) => {
        const el = document.getElementById(id);
        el.oninput = () => {
          cfg.motion[key] = Number(el.value);
          document.getElementById(valId).textContent = Number(el.value).toFixed(key === 'yawDeg' ? 0 : 1) + suffix;
          broadcastConfig();
        };
      };
      bindSlider('hwPitch', 'pitchDeg', 'hwPitchVal', '°');
      bindSlider('hwRoll', 'rollDeg', 'hwRollVal', '°');
      bindSlider('hwYaw', 'yawDeg', 'hwYawVal', '°');
      bindSlider('hwJitterAmp', 'jitterAmplitude', 'hwAmpVal', 'x');
      document.getElementById('hwHandJitter').onchange = (e) => { cfg.motion.handJitter = e.target.checked; broadcastConfig(); };
      document.getElementById('hwLux').onchange = (e) => { cfg.motion.lightLux = Number(e.target.value) || 320; broadcastConfig(); };
      document.getElementById('hwProx').onchange = (e) => { cfg.motion.proximityNear = e.target.checked; broadcastConfig(); };
      document.getElementById('hwSensorPass').onchange = async (e) => {
        cfg.motion.passthrough = e.target.checked;
        if (cfg.motion.passthrough) {
          if (typeof DeviceMotionEvent !== 'undefined' && typeof DeviceMotionEvent.requestPermission === 'function') {
            try { await DeviceMotionEvent.requestPermission(); } catch (_) {}
          }
          attachBrowserSensors();
        }
        broadcastConfig();
      };
    } else if (activeTab === 'gps') {
      body.innerHTML = `
        <div class="hw-row">
          <div class="hw-label"><span>Location Presets</span></div>
          <div class="hw-presets" id="hwGpsChips"></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>Latitude</span></div><input class="hw-input" type="number" step="0.0001" id="hwLat" value="${cfg.location.latitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>Longitude</span></div><input class="hw-input" type="number" step="0.0001" id="hwLng" value="${cfg.location.longitude}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>Altitude (m)</span></div><input class="hw-input" type="number" id="hwAlt" value="${cfg.location.altitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>Accuracy (m)</span></div><input class="hw-input" type="number" id="hwAcc" value="${cfg.location.accuracy}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>Speed (m/s)</span></div><input class="hw-input" type="number" step="0.5" id="hwSpd" value="${cfg.location.speed}" /></div>
          <div class="hw-row"><div class="hw-label"><span>Bearing (°)</span></div><input class="hw-input" type="number" id="hwBrg" value="${cfg.location.bearing}" /></div>
        </div>
        <label><input type="checkbox" id="hwGpsDrift" ${cfg.location.enableGpsDrift ? 'checked' : ''} /> Realistic Handheld GPS Micro-Drift (~1.5m)</label>
        <label style="padding:6px 8px;border-radius:8px;background:rgba(56,189,248,0.08);border:1px solid rgba(56,189,248,0.2);">
          <input type="checkbox" id="hwGpsPass" ${cfg.location.passthrough ? 'checked' : ''} /> Physical GPS Passthrough (Geolocation / Mobile Shell)
        </label>
      `;
      const chips = document.getElementById('hwGpsChips');
      Object.values(GPS_PRESETS).forEach((p) => {
        const b = document.createElement('button');
        b.className = 'hw-chip';
        b.textContent = p.label;
        b.onclick = () => {
          cfg.location.latitude = p.lat; cfg.location.longitude = p.lng; cfg.location.altitude = p.alt;
          cfg.location.passthrough = false;
          updateGeolocationWatch(); broadcastConfig(); renderActiveTab();
        };
        chips.appendChild(b);
      });
      [['hwLat', 'latitude'], ['hwLng', 'longitude'], ['hwAlt', 'altitude'], ['hwAcc', 'accuracy'], ['hwSpd', 'speed'], ['hwBrg', 'bearing']].forEach(([id, k]) => {
        document.getElementById(id).onchange = (e) => { cfg.location[k] = Number(e.target.value) || 0; broadcastConfig(); };
      });
      document.getElementById('hwGpsDrift').onchange = (e) => { cfg.location.enableGpsDrift = e.target.checked; broadcastConfig(); };
      document.getElementById('hwGpsPass').onchange = (e) => { cfg.location.passthrough = e.target.checked; updateGeolocationWatch(); broadcastConfig(); };
    } else if (activeTab === 'media') {
      body.innerHTML = `
        <div class="hw-row">
          <div class="hw-label"><span>Camera Input Source</span></div>
          <select class="hw-select" id="hwCamMode">
            <option value="simulated" ${cfg.media.cameraMode === 'simulated' ? 'selected' : ''}>Simulated Dynamic Test Pattern</option>
            <option value="physical" ${cfg.media.cameraMode === 'physical' ? 'selected' : ''}>Physical Webcam / Mobile Camera</option>
            <option value="custom" ${cfg.media.cameraMode === 'custom' ? 'selected' : ''}>Custom Video Stream (.mp4 / .webm)</option>
          </select>
        </div>
        <div class="hw-row-inline">
          <select class="hw-select" id="hwCamFacing" style="width:48%;">
            <option value="back" ${cfg.media.cameraFacing === 'back' ? 'selected' : ''}>Back Camera</option>
            <option value="front" ${cfg.media.cameraFacing === 'front' ? 'selected' : ''}>Front Camera</option>
          </select>
          <input type="file" id="hwCamFile" accept="video/*" style="width:50%;font-size:10.5px;" />
        </div>
        <canvas id="hwCamPreview" width="320" height="140" style="width:100%;height:110px;border-radius:8px;background:#020617;border:1px solid rgba(148,163,184,0.2);"></canvas>
        <div id="hwCamStatus" style="font-size:11px;color:#94a3b8;">Camera ready</div>

        <hr style="border:none;border-top:1px solid rgba(148,163,184,0.14);margin:2px 0;" />

        <div class="hw-row">
          <div class="hw-label"><span>Microphone Input Source</span></div>
          <select class="hw-select" id="hwMicMode">
            <option value="simulated" ${cfg.media.micMode === 'simulated' ? 'selected' : ''}>Simulated Modulated Audio (PCM16)</option>
            <option value="physical" ${cfg.media.micMode === 'physical' ? 'selected' : ''}>Physical Microphone (getUserMedia)</option>
            <option value="custom" ${cfg.media.micMode === 'custom' ? 'selected' : ''}>Custom Audio File (.wav / .mp3)</option>
          </select>
        </div>
        <div class="hw-row-inline">
          <span style="font-size:11px;color:#94a3b8;">Tone: <span id="hwToneVal">${cfg.media.micToneHz} Hz</span></span>
          <input type="file" id="hwMicFile" accept="audio/*" style="width:56%;font-size:10.5px;" />
        </div>
        <input type="range" min="150" max="1200" step="10" value="${cfg.media.micToneHz}" id="hwMicTone" />
        <div class="hw-vu"><div class="hw-vu-bar" id="hwVuBar"></div></div>
        <div id="hwMicStatus" style="font-size:11px;color:#94a3b8;">Microphone ready</div>
      `;
      drawSimulatedPreview(document.getElementById('hwCamPreview'));
      document.getElementById('hwCamMode').onchange = (e) => { cfg.media.cameraMode = e.target.value; broadcastConfig(); startCameraCapture(); };
      document.getElementById('hwCamFacing').onchange = (e) => { cfg.media.cameraFacing = e.target.value; broadcastConfig(); startCameraCapture(); };
      document.getElementById('hwCamFile').onchange = (e) => {
        if (e.target.files && e.target.files[0]) {
          cfg.media.cameraMode = 'custom';
          document.getElementById('hwCamMode').value = 'custom';
          broadcastConfig(); startCameraCapture(e.target.files[0]);
        }
      };
      document.getElementById('hwMicMode').onchange = (e) => { cfg.media.micMode = e.target.value; broadcastConfig(); startMicCapture(); };
      document.getElementById('hwMicTone').oninput = (e) => {
        cfg.media.micToneHz = Number(e.target.value);
        document.getElementById('hwToneVal').textContent = cfg.media.micToneHz + ' Hz';
        broadcastConfig();
      };
      document.getElementById('hwMicFile').onchange = (e) => {
        if (e.target.files && e.target.files[0]) {
          cfg.media.micMode = 'custom';
          document.getElementById('hwMicMode').value = 'custom';
          broadcastConfig(); startMicCapture(e.target.files[0]);
        }
      };
    } else if (activeTab === 'device') {
      const d = cfg.device;
      body.innerHTML = `
        <div class="hw-presets" id="hwDevChips">
          <button class="hw-chip" data-preset="pixel8pro">Pixel 8 Pro (Android 14)</button>
          <button class="hw-chip" data-preset="s24ultra">Galaxy S24 Ultra</button>
          <button class="hw-chip" data-preset="iphone15pro">iPhone 15 Pro (iOS 17.6)</button>
        </div>
        <label style="padding:6px 8px;border-radius:8px;background:rgba(34,197,94,0.1);border:1px solid rgba(34,197,94,0.28);color:#86efac;">
          <input type="checkbox" id="hwHideRoot" ${d.hideRootAndEmulator ? 'checked' : ''} /> Clean Physical Device (Anti-Root / Anti-Emulator / release-keys)
        </label>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>Android Model</span></div><input class="hw-input" id="hwModel" value="${d.model}" /></div>
          <div class="hw-row"><div class="hw-label"><span>Android OS / SDK</span></div><input class="hw-input" id="hwAndVer" value="${d.androidVersion}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>iOS Machine</span></div><input class="hw-input" id="hwIosMach" value="${d.iosMachine}" /></div>
          <div class="hw-row"><div class="hw-label"><span>iOS Version</span></div><input class="hw-input" id="hwIosVer" value="${d.iosVersion}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>WiFi SSID</span></div><input class="hw-input" id="hwWifi" value="${d.wifiSsid}" /></div>
          <div class="hw-row"><div class="hw-label"><span>Carrier / Operator</span></div><input class="hw-input" id="hwCarrier" value="${d.carrierName}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>Android ID</span></div><input class="hw-input" id="hwAndId" value="${d.androidId}" /></div>
          <div class="hw-row"><div class="hw-label"><span>IMEI</span></div><input class="hw-input" id="hwImei" value="${d.imei}" /></div>
        </div>
        <div class="hw-row"><div class="hw-label"><span>IDFA (iOS)</span></div><input class="hw-input" id="hwIdfa" value="${d.idfa}" /></div>
        <div class="hw-row"><div class="hw-label"><span>IDFV (iOS)</span></div><input class="hw-input" id="hwIdfv" value="${d.idfv}" /></div>
        <div class="hw-row-inline">
          <span>Battery: <strong id="hwBatVal">${d.batteryPct}%</strong></span>
          <input type="range" min="5" max="100" value="${d.batteryPct}" id="hwBat" style="width:45%;" />
          <label><input type="checkbox" id="hwChg" ${d.charging ? 'checked' : ''} /> Charging</label>
        </div>
      `;
      body.querySelectorAll('[data-preset]').forEach((b) => {
        b.onclick = () => {
          Object.assign(cfg.device, DEVICE_PRESETS[b.dataset.preset]);
          broadcastConfig(); renderActiveTab();
        };
      });
      [['hwModel', 'model'], ['hwAndVer', 'androidVersion'], ['hwIosMach', 'iosMachine'], ['hwIosVer', 'iosVersion'],
       ['hwWifi', 'wifiSsid'], ['hwCarrier', 'carrierName'], ['hwAndId', 'androidId'], ['hwImei', 'imei'],
       ['hwIdfa', 'idfa'], ['hwIdfv', 'idfv']].forEach(([id, k]) => {
        document.getElementById(id).onchange = (e) => { cfg.device[k] = e.target.value.trim(); broadcastConfig(); };
      });
      document.getElementById('hwHideRoot').onchange = (e) => { cfg.device.hideRootAndEmulator = e.target.checked; broadcastConfig(); };
      document.getElementById('hwBat').oninput = (e) => {
        cfg.device.batteryPct = Number(e.target.value);
        document.getElementById('hwBatVal').textContent = cfg.device.batteryPct + '%';
        broadcastConfig();
      };
      document.getElementById('hwChg').onchange = (e) => { cfg.device.charging = e.target.checked; broadcastConfig(); };
    }
  }

  function synthLocalPreview() {
    const t = performance.now() / 1000;
    const amp = cfg.motion.handJitter ? (cfg.motion.jitterAmplitude || 1) : 0;
    const p = (cfg.motion.pitchDeg + amp * (0.45 * Math.sin(t * 1.76) + 0.08 * Math.sin(t * 47.2))) * Math.PI / 180;
    const r = (cfg.motion.rollDeg + amp * (0.38 * Math.cos(t * 1.43) + 0.07 * Math.cos(t * 53.8))) * Math.PI / 180;
    const ax = -9.80665 * Math.sin(r) * Math.cos(p) + amp * 0.03 * Math.sin(t * 14.7);
    const ay = 9.80665 * Math.sin(p) + amp * 0.03 * Math.cos(t * 12.9);
    const az = 9.80665 * Math.cos(p) * Math.cos(r) + amp * 0.04 * Math.sin(t * 16.2);
    const gx = amp * (0.014 * Math.cos(t * 1.76) + 0.018 * Math.cos(t * 4.91));
    const gy = amp * (-0.012 * Math.sin(t * 1.43) + 0.016 * Math.cos(t * 5.63));
    const gz = amp * (0.009 * Math.cos(t * 1.12));
    return { accel: [ax, ay, az], gyro: [gx, gy, gz], magnet: [21.4, 29.1, -31.8] };
  }

  function startTelemetryLoop() {
    stopTelemetryLoop();
    telemetryTimer = setInterval(async () => {
      // Auto-sync any freshly spawned workers
      for (const inst of getInstances()) {
        if (inst && inst.worker && !syncedWorkers.has(inst.worker)) {
          syncedWorkers.add(inst.worker);
          inst.callWorker('setHWConfig', { config: cfg }).catch(() => {});
        }
      }
      const box = document.getElementById('hwTelemetryBox');
      if (box) {
        let s = null;
        const inst = getInstances().find((i) => i && i.worker);
        if (inst && inst.callWorker) {
          try {
            const res = await inst.callWorker('sampleSensors', {});
            if (res && res.sensor) s = res.sensor;
          } catch (_) {}
        }
        if (!s) s = synthLocalPreview();
        const fmt = (a) => a.map((v) => (v >= 0 ? ' ' : '') + Number(v).toFixed(3)).join(', ');
        box.innerHTML =
          `Accel(m/s²): [${fmt(s.accel)}]<br/>` +
          `Gyro(rad/s): [${fmt(s.gyro)}]<br/>` +
          `Mag(µT):     [${fmt(s.magnet)}]`;
      }
      const vu = document.getElementById('hwVuBar');
      if (vu) {
        const pct = cfg.media.micMode === 'simulated'
          ? 28 + Math.round(18 * Math.sin(performance.now() / 180))
          : Math.min(100, Math.round(micLevel * 180));
        vu.style.width = pct + '%';
      }
    }, 200);
  }

  function stopTelemetryLoop() {
    if (telemetryTimer) { clearInterval(telemetryTimer); telemetryTimer = null; }
  }

  // Background watcher so newly booted instances always receive current hwConfig even when drawer is closed
  setInterval(() => {
    for (const inst of getInstances()) {
      if (inst && inst.worker && !syncedWorkers.has(inst.worker)) {
        syncedWorkers.add(inst.worker);
        inst.callWorker('setHWConfig', { config: cfg }).catch(() => {});
      }
    }
  }, 1000);

  window.__wasmanyHWPanel = {
    getConfig: () => JSON.parse(JSON.stringify(cfg)),
    setConfig: (next) => { cfg = { ...cfg, ...next }; broadcastConfig(); renderActiveTab(); },
    open: () => {
      drawerOpen = true;
      const dr = document.getElementById('hwDrawer');
      if (dr) dr.classList.add('open');
      renderActiveTab();
      startTelemetryLoop();
    },
  };

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', buildUI);
  } else {
    buildUI();
  }
})();
