// WasmAny Device, Sensors, GPS, Camera & Microphone Control Panel + Dockable Fixed Sidebar + Full i18n
(function () {
  'use strict';

  const STORAGE_KEY = 'wasmany_hw_config_v1';
  const OPEN_KEY = 'wasmany_hw_open_v1';
  const DOCK_KEY = 'wasmany_hw_docked_v1';

  const HW_I18N = {
    zh: {
      btnLabel: '设备管理器',
      btnTitle: '设备信息、防 Root 检测、GPS、陀螺仪、摄像头与麦克风控制面板',
      panelTitle: '设备与传感器管理器',
      dockBtn: '固定侧栏',
      floatBtn: '切换悬浮',
      closeBtn: '关闭',
      tabSensors: '传感器',
      tabGps: 'GPS 定位',
      tabMedia: '音视频输入',
      tabDevice: '设备信息',
      accelLbl: '加速度(m/s²)',
      gyroLbl: '陀螺仪(rad/s)',
      magLbl: '磁力计(µT)',
      sampling: '采样中…',
      posePresets: '握持姿态预设',
      shakeBtn: '⚡ 摇一摇',
      posePortrait: '手持竖屏',
      poseLandscape: '横屏游戏',
      poseDesk: '平放桌面',
      poseUpside: '倒扣桌面',
      pitchLbl: '俯仰角 Pitch（前后倾斜）',
      rollLbl: '横滚角 Roll（左右倾斜）',
      yawLbl: '方位角 Yaw（指南针）',
      handJitter: '真实人手微抖动模拟',
      ampLbl: '强度',
      lightLbl: '环境光 (lux)',
      proxNear: '距离传感器贴近 (0 cm)',
      sensorPass: '透传物理硬件传感器（浏览器 / 移动端壳）',
      locPresets: '常用地点预设',
      locSG: '新加坡（滨海湾）',
      locSF: '旧金山',
      locTokyo: '东京（涩谷）',
      locBeijing: '北京',
      locLondon: '伦敦',
      locNYC: '纽约',
      latLbl: '纬度 Latitude',
      lngLbl: '经度 Longitude',
      altLbl: '海拔 Altitude (m)',
      accLbl: '精度 Accuracy (m)',
      spdLbl: '速度 Speed (m/s)',
      brgLbl: '航向 Bearing (°)',
      gpsDrift: '真实手持 GPS 微漂移 (~1.5m)',
      gpsPass: '透传真实物理 GPS（Geolocation / 移动端壳）',
      camSource: '摄像头输入源',
      camSim: '模拟动态测试画面（彩条 + 标识）',
      camPhys: '物理摄像头（Webcam / 手机真机）',
      camCustom: '自定义视频流（.mp4 / .webm）',
      camBack: '后置摄像头',
      camFront: '前置摄像头',
      camReady: '摄像头就绪',
      camSimStatus: '模拟动态测试画面 (640×480)',
      camPhysStatus: '物理摄像头已开启',
      camPickVideo: '请选择本地视频文件 (.mp4/.webm) 作为虚拟摄像头',
      camCustomStatus: '正在将自定义视频作为虚拟摄像头输入',
      camFallback: '摄像头已回退到模拟模式：',
      micSource: '麦克风输入源',
      micSim: '模拟调制音频流 (PCM16)',
      micPhys: '物理麦克风 (getUserMedia)',
      micCustom: '自定义音频文件 (.wav / .mp3)',
      micTone: '基准频率',
      micReady: '麦克风就绪',
      micSimStatus: '模拟调制 PCM16 音频',
      micPhysStatus: '物理麦克风已开启 (16kHz PCM16)',
      micPickAudio: '请选择音频文件 (.wav/.mp3) 作为虚拟麦克风',
      micCustomStatus: '正在将自定义音频作为虚拟麦克风输入',
      micFallback: '麦克风已回退到模拟模式：',
      hideRoot: '纯净真机环境（隐藏 Root / 模拟器特征 / release-keys）',
      andModel: 'Android 机型',
      andVer: 'Android 系统版本',
      iosMach: 'iOS 硬件标识',
      iosVer: 'iOS 系统版本',
      wifiSsid: 'Wi-Fi 名称 (SSID)',
      carrier: '运营商',
      andId: 'Android ID',
      imei: 'IMEI',
      idfa: 'IDFA (iOS)',
      idfv: 'IDFV (iOS)',
      battery: '电量',
      charging: '充电中',
    },
    en: {
      btnLabel: 'Devices',
      btnTitle: 'Device Profile, Anti-Root, GPS, Gyroscope, Camera & Microphone Panel',
      panelTitle: 'Device & Sensor Manager',
      dockBtn: 'Dock Sidebar',
      floatBtn: 'Float Panel',
      closeBtn: 'Close',
      tabSensors: 'Sensors',
      tabGps: 'GPS',
      tabMedia: 'Cam & Mic',
      tabDevice: 'Device ID',
      accelLbl: 'Accel(m/s²)',
      gyroLbl: 'Gyro(rad/s)',
      magLbl: 'Mag(µT)',
      sampling: 'sampling…',
      posePresets: 'Pose Presets',
      shakeBtn: '⚡ Shake Device',
      posePortrait: 'Handheld Portrait',
      poseLandscape: 'Landscape Game',
      poseDesk: 'Flat on Desk',
      poseUpside: 'Face Down',
      pitchLbl: 'Pitch (Tilt Front/Back)',
      rollLbl: 'Roll (Tilt Left/Right)',
      yawLbl: 'Yaw (Compass Azimuth)',
      handJitter: 'Realistic Human-Hand Tremor',
      ampLbl: 'Amp',
      lightLbl: 'Light (lux)',
      proxNear: 'Proximity Near (0 cm)',
      sensorPass: 'Physical Sensor Passthrough (Browser / Mobile Shell)',
      locPresets: 'Location Presets',
      locSG: 'Singapore (Marina Bay)',
      locSF: 'San Francisco',
      locTokyo: 'Tokyo (Shibuya)',
      locBeijing: 'Beijing',
      locLondon: 'London',
      locNYC: 'New York',
      latLbl: 'Latitude',
      lngLbl: 'Longitude',
      altLbl: 'Altitude (m)',
      accLbl: 'Accuracy (m)',
      spdLbl: 'Speed (m/s)',
      brgLbl: 'Bearing (°)',
      gpsDrift: 'Realistic Handheld GPS Micro-Drift (~1.5m)',
      gpsPass: 'Physical GPS Passthrough (Geolocation / Mobile Shell)',
      camSource: 'Camera Input Source',
      camSim: 'Simulated Dynamic Test Pattern',
      camPhys: 'Physical Webcam / Mobile Camera',
      camCustom: 'Custom Video Stream (.mp4 / .webm)',
      camBack: 'Back Camera',
      camFront: 'Front Camera',
      camReady: 'Camera ready',
      camSimStatus: 'Simulated dynamic test pattern (640×480)',
      camPhysStatus: 'Live physical webcam active',
      camPickVideo: 'Select a video file (.mp4/.webm) to stream as camera input',
      camCustomStatus: 'Streaming custom video file as virtual camera',
      camFallback: 'Camera fallback to simulated: ',
      micSource: 'Microphone Input Source',
      micSim: 'Simulated Modulated Audio (PCM16)',
      micPhys: 'Physical Microphone (getUserMedia)',
      micCustom: 'Custom Audio File (.wav / .mp3)',
      micTone: 'Tone',
      micReady: 'Microphone ready',
      micSimStatus: 'Simulated modulated PCM16',
      micPhysStatus: 'Live physical microphone active (16kHz PCM16)',
      micPickAudio: 'Select an audio file (.wav/.mp3) to stream as mic input',
      micCustomStatus: 'Streaming custom audio file as virtual microphone',
      micFallback: 'Mic fallback to simulated: ',
      hideRoot: 'Clean Physical Device (Anti-Root / Anti-Emulator / release-keys)',
      andModel: 'Android Model',
      andVer: 'Android OS Version',
      iosMach: 'iOS Machine',
      iosVer: 'iOS Version',
      wifiSsid: 'Wi-Fi SSID',
      carrier: 'Carrier / Operator',
      andId: 'Android ID',
      imei: 'IMEI',
      idfa: 'IDFA (iOS)',
      idfv: 'IDFV (iOS)',
      battery: 'Battery',
      charging: 'Charging',
    },
  };

  function ht(k) {
    const lang = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'en';
    return (HW_I18N[lang] || HW_I18N.en)[k] || k;
  }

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

  const GPS_PRESETS = [
    { key: 'locSG', lat: 1.2834, lng: 103.8607, alt: 15 },
    { key: 'locSF', lat: 37.7749, lng: -122.4194, alt: 24 },
    { key: 'locTokyo', lat: 35.6595, lng: 139.7004, alt: 32 },
    { key: 'locBeijing', lat: 39.9042, lng: 116.4074, alt: 45 },
    { key: 'locLondon', lat: 51.5074, lng: -0.1278, alt: 18 },
    { key: 'locNYC', lat: 40.7128, lng: -74.006, alt: 14 },
  ];

  const POSE_PRESETS = [
    { key: 'posePortrait', pitch: 58, roll: -1.8, yaw: 124 },
    { key: 'poseLandscape', pitch: 12, roll: -68, yaw: 45 },
    { key: 'poseDesk', pitch: 0.4, roll: 0.2, yaw: 0 },
    { key: 'poseUpside', pitch: 178, roll: 0, yaw: 180 },
  ];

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
  let drawerOpen = (() => {
    try { return localStorage.getItem(OPEN_KEY) === '1'; } catch (_) { return false; }
  })();
  let isDocked = (() => {
    try {
      const v = localStorage.getItem(DOCK_KEY);
      if (v === '0') return false;
      if (v === '1') return true;
    } catch (_) {}
    return window.innerWidth >= 1080;
  })();
  let activeTab = 'sensors';
  let telemetryTimer = null;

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
      if (status) status.textContent = ht('camSimStatus');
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
          throw new Error('getUserMedia unavailable');
        }
        camStream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: cfg.media.cameraFacing === 'front' ? 'user' : 'environment', width: 640, height: 480 },
          audio: false,
        });
        camVideoEl.srcObject = camStream;
        await camVideoEl.play();
        if (status) status.textContent = ht('camPhysStatus');
      } else if (cfg.media.cameraMode === 'custom') {
        if (customFile) {
          if (camCustomUrl) URL.revokeObjectURL(camCustomUrl);
          camCustomUrl = URL.createObjectURL(customFile);
        }
        if (!camCustomUrl) {
          if (status) status.textContent = ht('camPickVideo');
          return;
        }
        camVideoEl.src = camCustomUrl;
        await camVideoEl.play();
        if (status) status.textContent = ht('camCustomStatus');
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
      if (status) status.textContent = ht('camFallback') + ((err && err.message) || err);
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
      if (status) status.textContent = ht('micSimStatus') + ' (' + cfg.media.micToneHz + ' Hz)';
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
        if (status) status.textContent = ht('micPhysStatus');
      } else if (cfg.media.micMode === 'custom') {
        if (customFile) {
          if (micCustomUrl) URL.revokeObjectURL(micCustomUrl);
          micCustomUrl = URL.createObjectURL(customFile);
        }
        if (!micCustomUrl) {
          if (status) status.textContent = ht('micPickAudio');
          return;
        }
        if (!micAudioEl) {
          micAudioEl = document.createElement('audio');
          micAudioEl.loop = true;
        }
        micAudioEl.src = micCustomUrl;
        sourceNode = micCtx.createMediaElementSource(micAudioEl);
        await micAudioEl.play();
        if (status) status.textContent = ht('micCustomStatus');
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
      if (status) status.textContent = ht('micFallback') + ((err && err.message) || err);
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
        position: fixed; top: 54px; right: 12px; width: 360px; max-width: calc(100vw - 24px);
        max-height: calc(100vh - 68px); background: rgba(15, 23, 42, 0.96);
        border: 1px solid rgba(148, 163, 184, 0.28); border-radius: 14px;
        box-shadow: 0 24px 64px rgba(0, 0, 0, 0.65); z-index: 950;
        display: none; flex-direction: column; overflow: hidden; backdrop-filter: blur(16px);
        color: #e2e8f0; font-size: 12px;
      }
      .hw-drawer.open { display: flex; }
      .hw-drawer.open.docked {
        position: relative; top: auto; right: auto;
        width: 348px; min-width: 310px; max-width: 40vw;
        height: 100%; max-height: none; flex-shrink: 0;
        border-radius: 0; border: none; border-left: 1px solid rgba(148, 163, 184, 0.18);
        box-shadow: -8px 0 30px rgba(0, 0, 0, 0.35); z-index: 30;
        background: rgba(11, 18, 34, 0.94);
      }
      .hw-head { display:flex; align-items:center; justify-content:space-between; gap:8px; padding:10px 12px; border-bottom:1px solid rgba(148,163,184,0.16); background:rgba(2,6,23,0.6); }
      .hw-head-acts { display:flex; align-items:center; gap:4px; flex-shrink:0; }
      .hw-tabs { display:flex; gap:4px; padding:8px 10px 6px; border-bottom:1px solid rgba(148,163,184,0.14); background:rgba(2,6,23,0.35); }
      .hw-tab { flex:1; padding:6px 4px; border-radius:8px; border:1px solid transparent; background:transparent; color:#94a3b8; cursor:pointer; font-size:11.5px; font-weight:600; white-space:nowrap; }
      .hw-tab.active { background:rgba(56,189,248,0.16); border-color:rgba(56,189,248,0.4); color:#38bdf8; }
      .hw-body { padding:12px 14px; overflow-y:auto; display:flex; flex-direction:column; gap:10px; flex:1; }
      .hw-row { display:flex; flex-direction:column; gap:4px; }
      .hw-row-inline { display:flex; align-items:center; justify-content:space-between; gap:8px; }
      .hw-grid2 { display:grid; grid-template-columns:1fr 1fr; gap:8px; }
      .hw-label { font-size:11px; color:#94a3b8; font-weight:600; display:flex; justify-content:space-between; align-items:center; }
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

  function applyDrawerState() {
    const dr = document.getElementById('hwDrawer');
    const btn = document.getElementById('btnHWPanel');
    const dockBtn = document.getElementById('btnDockHW');
    const effectiveDock = isDocked && window.innerWidth >= 820;
    if (dr) {
      dr.classList.toggle('open', drawerOpen);
      dr.classList.toggle('docked', effectiveDock);
    }
    if (btn) btn.classList.toggle('btn-active', drawerOpen);
    if (dockBtn) {
      dockBtn.textContent = effectiveDock ? ('🪟 ' + ht('floatBtn')) : ('📌 ' + ht('dockBtn'));
      dockBtn.title = effectiveDock ? ht('floatBtn') : ht('dockBtn');
    }
    try {
      localStorage.setItem(OPEN_KEY, drawerOpen ? '1' : '0');
      localStorage.setItem(DOCK_KEY, isDocked ? '1' : '0');
    } catch (_) {}
    if (drawerOpen) {
      renderActiveTab();
      startTelemetryLoop();
    } else {
      stopTelemetryLoop();
    }
    if (window.__wasmanyWM && window.__wasmanyWM.refreshLayout) {
      setTimeout(() => window.__wasmanyWM.refreshLayout(), 30);
    }
  }

  function refreshStaticChrome() {
    const btn = document.getElementById('btnHWPanel');
    if (btn) {
      btn.textContent = '🎛 ' + ht('btnLabel');
      btn.title = ht('btnTitle');
    }
    const title = document.getElementById('hwPanelTitle');
    if (title) title.textContent = '🎛 ' + ht('panelTitle');
    const dockBtn = document.getElementById('btnDockHW');
    const effectiveDock = isDocked && window.innerWidth >= 820;
    if (dockBtn) {
      dockBtn.textContent = effectiveDock ? ('🪟 ' + ht('floatBtn')) : ('📌 ' + ht('dockBtn'));
    }
    const closeBtn = document.getElementById('btnCloseHW');
    if (closeBtn) closeBtn.title = ht('closeBtn');
    const tabMap = { sensors: 'tabSensors', gps: 'tabGps', media: 'tabMedia', device: 'tabDevice' };
    document.querySelectorAll('#hwDrawer .hw-tab').forEach((tb) => {
      const key = tabMap[tb.dataset.hwtab];
      if (key) tb.textContent = ht(key);
    });
  }

  function buildUI() {
    injectStyles();
    const toolbar = document.getElementById('osRightToolbar') || document.querySelector('.topbar .toolbar');
    if (toolbar && !document.getElementById('btnHWPanel')) {
      const btn = document.createElement('button');
      btn.className = 'btn btn-sm';
      btn.id = 'btnHWPanel';
      btn.addEventListener('click', () => {
        drawerOpen = !drawerOpen;
        applyDrawerState();
      });
      const langBtn = document.getElementById('btnLang');
      if (langBtn && langBtn.parentElement === toolbar) toolbar.insertBefore(btn, langBtn);
      else toolbar.appendChild(btn);
    }

    if (!document.getElementById('hwDrawer')) {
      const dr = document.createElement('aside');
      dr.id = 'hwDrawer';
      dr.className = 'hw-drawer';
      dr.innerHTML = `
        <div class="hw-head">
          <strong id="hwPanelTitle" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis;"></strong>
          <div class="hw-head-acts">
            <button class="btn btn-sm btn-ghost" id="btnDockHW"></button>
            <button class="btn btn-sm btn-ghost" id="btnCloseHW">&times;</button>
          </div>
        </div>
        <div class="hw-tabs">
          <button class="hw-tab active" data-hwtab="sensors"></button>
          <button class="hw-tab" data-hwtab="gps"></button>
          <button class="hw-tab" data-hwtab="media"></button>
          <button class="hw-tab" data-hwtab="device"></button>
        </div>
        <div class="hw-body" id="hwBody"></div>
      `;
      const host = document.getElementById('osWorkspace') || document.body;
      host.appendChild(dr);

      document.getElementById('btnDockHW').addEventListener('click', () => {
        isDocked = !isDocked;
        applyDrawerState();
      });
      document.getElementById('btnCloseHW').addEventListener('click', () => {
        drawerOpen = false;
        applyDrawerState();
      });
      dr.querySelectorAll('.hw-tab').forEach((tb) => {
        tb.addEventListener('click', () => {
          activeTab = tb.dataset.hwtab;
          dr.querySelectorAll('.hw-tab').forEach((x) => x.classList.toggle('active', x === tb));
          renderActiveTab();
        });
      });
    }

    refreshStaticChrome();
    applyDrawerState();

    if (window.__wasmanyI18n) {
      window.__wasmanyI18n.onLangChange(() => {
        refreshStaticChrome();
        if (drawerOpen) renderActiveTab();
      });
    }
  }

  function renderActiveTab() {
    const body = document.getElementById('hwBody');
    if (!body) return;

    if (activeTab === 'sensors') {
      body.innerHTML = `
        <div class="hw-telemetry" id="hwTelemetryBox">
          ${ht('accelLbl')}: ${ht('sampling')}<br/>${ht('gyroLbl')}: ${ht('sampling')}<br/>${ht('magLbl')}: ${ht('sampling')}
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>${ht('posePresets')}</span><button class="hw-chip" id="hwShakeBtn">${ht('shakeBtn')}</button></div>
          <div class="hw-presets" id="hwPoseChips"></div>
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>${ht('pitchLbl')}</span><span id="hwPitchVal">${cfg.motion.pitchDeg.toFixed(1)}°</span></div>
          <input type="range" min="-180" max="180" step="0.5" value="${cfg.motion.pitchDeg}" id="hwPitch" />
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>${ht('rollLbl')}</span><span id="hwRollVal">${cfg.motion.rollDeg.toFixed(1)}°</span></div>
          <input type="range" min="-180" max="180" step="0.5" value="${cfg.motion.rollDeg}" id="hwRoll" />
        </div>
        <div class="hw-row">
          <div class="hw-label"><span>${ht('yawLbl')}</span><span id="hwYawVal">${cfg.motion.yawDeg.toFixed(0)}°</span></div>
          <input type="range" min="0" max="360" step="1" value="${cfg.motion.yawDeg}" id="hwYaw" />
        </div>
        <div class="hw-row-inline">
          <label><input type="checkbox" id="hwHandJitter" ${cfg.motion.handJitter ? 'checked' : ''} /> ${ht('handJitter')}</label>
          <span style="color:#94a3b8;font-size:11px;">${ht('ampLbl')}: <span id="hwAmpVal">${cfg.motion.jitterAmplitude.toFixed(1)}x</span></span>
        </div>
        <input type="range" min="0" max="3" step="0.1" value="${cfg.motion.jitterAmplitude}" id="hwJitterAmp" />
        <div class="hw-grid2">
          <div class="hw-row">
            <div class="hw-label"><span>${ht('lightLbl')}</span></div>
            <input class="hw-input" type="number" id="hwLux" value="${cfg.motion.lightLux}" />
          </div>
          <div class="hw-row" style="justify-content:flex-end;">
            <label style="padding-top:16px;"><input type="checkbox" id="hwProx" ${cfg.motion.proximityNear ? 'checked' : ''} /> ${ht('proxNear')}</label>
          </div>
        </div>
        <label class="hw-row-inline" style="padding:6px 8px;border-radius:8px;background:rgba(56,189,248,0.08);border:1px solid rgba(56,189,248,0.2);">
          <span><input type="checkbox" id="hwSensorPass" ${cfg.motion.passthrough ? 'checked' : ''} /> ${ht('sensorPass')}</span>
        </label>
      `;
      const chips = document.getElementById('hwPoseChips');
      POSE_PRESETS.forEach((p) => {
        const b = document.createElement('button');
        b.className = 'hw-chip';
        b.textContent = ht(p.key);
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
          <div class="hw-label"><span>${ht('locPresets')}</span></div>
          <div class="hw-presets" id="hwGpsChips"></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('latLbl')}</span></div><input class="hw-input" type="number" step="0.0001" id="hwLat" value="${cfg.location.latitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('lngLbl')}</span></div><input class="hw-input" type="number" step="0.0001" id="hwLng" value="${cfg.location.longitude}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('altLbl')}</span></div><input class="hw-input" type="number" id="hwAlt" value="${cfg.location.altitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('accLbl')}</span></div><input class="hw-input" type="number" id="hwAcc" value="${cfg.location.accuracy}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('spdLbl')}</span></div><input class="hw-input" type="number" step="0.5" id="hwSpd" value="${cfg.location.speed}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('brgLbl')}</span></div><input class="hw-input" type="number" id="hwBrg" value="${cfg.location.bearing}" /></div>
        </div>
        <label><input type="checkbox" id="hwGpsDrift" ${cfg.location.enableGpsDrift ? 'checked' : ''} /> ${ht('gpsDrift')}</label>
        <label style="padding:6px 8px;border-radius:8px;background:rgba(56,189,248,0.08);border:1px solid rgba(56,189,248,0.2);">
          <input type="checkbox" id="hwGpsPass" ${cfg.location.passthrough ? 'checked' : ''} /> ${ht('gpsPass')}
        </label>
      `;
      const chips = document.getElementById('hwGpsChips');
      GPS_PRESETS.forEach((p) => {
        const b = document.createElement('button');
        b.className = 'hw-chip';
        b.textContent = ht(p.key);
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
          <div class="hw-label"><span>${ht('camSource')}</span></div>
          <select class="hw-select" id="hwCamMode">
            <option value="simulated" ${cfg.media.cameraMode === 'simulated' ? 'selected' : ''}>${ht('camSim')}</option>
            <option value="physical" ${cfg.media.cameraMode === 'physical' ? 'selected' : ''}>${ht('camPhys')}</option>
            <option value="custom" ${cfg.media.cameraMode === 'custom' ? 'selected' : ''}>${ht('camCustom')}</option>
          </select>
        </div>
        <div class="hw-row-inline">
          <select class="hw-select" id="hwCamFacing" style="width:48%;">
            <option value="back" ${cfg.media.cameraFacing === 'back' ? 'selected' : ''}>${ht('camBack')}</option>
            <option value="front" ${cfg.media.cameraFacing === 'front' ? 'selected' : ''}>${ht('camFront')}</option>
          </select>
          <input type="file" id="hwCamFile" accept="video/*" style="width:50%;font-size:10.5px;" />
        </div>
        <canvas id="hwCamPreview" width="320" height="140" style="width:100%;height:110px;border-radius:8px;background:#020617;border:1px solid rgba(148,163,184,0.2);"></canvas>
        <div id="hwCamStatus" style="font-size:11px;color:#94a3b8;">${ht('camReady')}</div>

        <hr style="border:none;border-top:1px solid rgba(148,163,184,0.14);margin:2px 0;" />

        <div class="hw-row">
          <div class="hw-label"><span>${ht('micSource')}</span></div>
          <select class="hw-select" id="hwMicMode">
            <option value="simulated" ${cfg.media.micMode === 'simulated' ? 'selected' : ''}>${ht('micSim')}</option>
            <option value="physical" ${cfg.media.micMode === 'physical' ? 'selected' : ''}>${ht('micPhys')}</option>
            <option value="custom" ${cfg.media.micMode === 'custom' ? 'selected' : ''}>${ht('micCustom')}</option>
          </select>
        </div>
        <div class="hw-row-inline">
          <span style="font-size:11px;color:#94a3b8;">${ht('micTone')}: <span id="hwToneVal">${cfg.media.micToneHz} Hz</span></span>
          <input type="file" id="hwMicFile" accept="audio/*" style="width:56%;font-size:10.5px;" />
        </div>
        <input type="range" min="150" max="1200" step="10" value="${cfg.media.micToneHz}" id="hwMicTone" />
        <div class="hw-vu"><div class="hw-vu-bar" id="hwVuBar"></div></div>
        <div id="hwMicStatus" style="font-size:11px;color:#94a3b8;">${ht('micReady')}</div>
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
          <input type="checkbox" id="hwHideRoot" ${d.hideRootAndEmulator ? 'checked' : ''} /> ${ht('hideRoot')}
        </label>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('andModel')}</span></div><input class="hw-input" id="hwModel" value="${d.model}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('andVer')}</span></div><input class="hw-input" id="hwAndVer" value="${d.androidVersion}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('iosMach')}</span></div><input class="hw-input" id="hwIosMach" value="${d.iosMachine}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('iosVer')}</span></div><input class="hw-input" id="hwIosVer" value="${d.iosVersion}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('wifiSsid')}</span></div><input class="hw-input" id="hwWifi" value="${d.wifiSsid}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('carrier')}</span></div><input class="hw-input" id="hwCarrier" value="${d.carrierName}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('andId')}</span></div><input class="hw-input" id="hwAndId" value="${d.androidId}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('imei')}</span></div><input class="hw-input" id="hwImei" value="${d.imei}" /></div>
        </div>
        <div class="hw-row"><div class="hw-label"><span>${ht('idfa')}</span></div><input class="hw-input" id="hwIdfa" value="${d.idfa}" /></div>
        <div class="hw-row"><div class="hw-label"><span>${ht('idfv')}</span></div><input class="hw-input" id="hwIdfv" value="${d.idfv}" /></div>
        <div class="hw-row-inline">
          <span>${ht('battery')}: <strong id="hwBatVal">${d.batteryPct}%</strong></span>
          <input type="range" min="5" max="100" value="${d.batteryPct}" id="hwBat" style="width:45%;" />
          <label><input type="checkbox" id="hwChg" ${d.charging ? 'checked' : ''} /> ${ht('charging')}</label>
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
          `${ht('accelLbl')}: [${fmt(s.accel)}]<br/>` +
          `${ht('gyroLbl')}:  [${fmt(s.gyro)}]<br/>` +
          `${ht('magLbl')}:   [${fmt(s.magnet)}]`;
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

  setInterval(() => {
    for (const inst of getInstances()) {
      if (inst && inst.worker && !syncedWorkers.has(inst.worker)) {
        syncedWorkers.add(inst.worker);
        inst.callWorker('setHWConfig', { config: cfg }).catch(() => {});
      }
    }
  }, 1000);

  window.addEventListener('resize', () => {
    if (drawerOpen) applyDrawerState();
  });

  window.__wasmanyHWPanel = {
    getConfig: () => JSON.parse(JSON.stringify(cfg)),
    setConfig: (next) => { cfg = { ...cfg, ...next }; broadcastConfig(); renderActiveTab(); },
    open: (dock) => {
      if (typeof dock === 'boolean') isDocked = dock;
      drawerOpen = true;
      applyDrawerState();
    },
    close: () => {
      drawerOpen = false;
      applyDrawerState();
    },
    toggle: () => {
      drawerOpen = !drawerOpen;
      applyDrawerState();
    },
    setDocked: (dock) => {
      isDocked = !!dock;
      applyDrawerState();
    },
    isDocked: () => isDocked,
    isOpen: () => drawerOpen,
  };

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', buildUI);
  } else {
    buildUI();
  }
})();
