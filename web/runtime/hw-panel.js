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
      locPresets: '全球主要城市预设',
      locSearchPh: '搜索城市（如 新加坡 / Paris / Tokyo）…',
      locCityOffset: '按环境种子在城内随机偏移（刷新保持一致）',
      locReroll: '🎲 城内微调',
      locMapHint: '拖动地图平移 / 点击落点 / 滚轮缩放',
      locOpenGoogle: 'Google Maps ↗',
      locOpenBaidu: '百度地图 ↗',
      locMapCarto: '标准',
      locMapOsm: 'OSM',
      locMapAmap: '高德',
      locSG: '新加坡', locBJ: '北京', locSH: '上海', locSZ: '深圳', locHK: '香港', locTW: '台北',
      locTokyo: '东京', locSeoul: '首尔', locBKK: '曼谷', locDubai: '迪拜', locMumbai: '孟买', locJKT: '雅加达',
      locSF: '旧金山', locNYC: '纽约', locLA: '洛杉矶', locSEA: '西雅图', locTOR: '多伦多', locSAO: '圣保罗',
      locLondon: '伦敦', locParis: '巴黎', locBerlin: '柏林', locMadrid: '马德里', locAMS: '阿姆斯特丹', locMoscow: '莫斯科',
      locSydney: '悉尼',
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
      devSubAndroid: 'Android',
      devSubIos: 'iPhone / iOS',
      devSubNet: '网络 / 电量',
      tplAndroid: 'Android 机型模板（独立生效）',
      tplIos: 'iPhone / iPad 机型模板（独立生效）',
      randAll: '🎲 一键随机整套纯净真机',
      randAndroid: '🎲 随机 Android 指纹',
      randIos: '🎲 随机 iPhone 指纹',
      randNet: '🎲 随机 Wi-Fi / 电量',
      andBrand: '品牌 / 厂商',
      andModel: 'Android 机型',
      andVer: 'Android 版本 / API',
      andFp: 'Build Fingerprint',
      gaid: 'GAID (广告 ID)',
      iosName: '设备名称',
      iosMach: 'iOS 硬件标识',
      iosVer: 'iOS 系统版本',
      wifiSsid: 'Wi-Fi 名称 (SSID)',
      wifiBssid: 'Wi-Fi BSSID',
      carrier: '运营商',
      andId: 'Android ID',
      imei: 'IMEI (Luhn 合法)',
      imsi: 'IMSI',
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
      locPresets: 'Global Major Cities',
      locSearchPh: 'Filter cities (e.g. Singapore / Paris / Tokyo)…',
      locCityOffset: 'Seeded random urban offset (stable per environment)',
      locReroll: '🎲 Reroll',
      locMapHint: 'Drag to pan · Click to pin · Scroll to zoom',
      locOpenGoogle: 'Google Maps ↗',
      locOpenBaidu: 'Baidu Maps ↗',
      locMapCarto: 'Voyager',
      locMapOsm: 'OSM',
      locMapAmap: 'AMap',
      locSG: 'Singapore', locBJ: 'Beijing', locSH: 'Shanghai', locSZ: 'Shenzhen', locHK: 'Hong Kong', locTW: 'Taipei',
      locTokyo: 'Tokyo', locSeoul: 'Seoul', locBKK: 'Bangkok', locDubai: 'Dubai', locMumbai: 'Mumbai', locJKT: 'Jakarta',
      locSF: 'San Francisco', locNYC: 'New York', locLA: 'Los Angeles', locSEA: 'Seattle', locTOR: 'Toronto', locSAO: 'São Paulo',
      locLondon: 'London', locParis: 'Paris', locBerlin: 'Berlin', locMadrid: 'Madrid', locAMS: 'Amsterdam', locMoscow: 'Moscow',
      locSydney: 'Sydney',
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
      devSubAndroid: 'Android',
      devSubIos: 'iPhone / iOS',
      devSubNet: 'Net / Power',
      tplAndroid: 'Android Templates (Applied to Android Apps)',
      tplIos: 'iPhone / iPad Templates (Applied to iOS Apps)',
      randAll: '🎲 Randomize Full Clean Device',
      randAndroid: '🎲 Randomize Android',
      randIos: '🎲 Randomize iPhone',
      randNet: '🎲 Randomize Wi-Fi / Battery',
      andBrand: 'Brand / Maker',
      andModel: 'Android Model',
      andVer: 'Android Ver / API',
      andFp: 'Build Fingerprint',
      gaid: 'GAID',
      iosName: 'Device Name',
      iosMach: 'iOS Machine ID',
      iosVer: 'iOS Version',
      wifiSsid: 'Wi-Fi SSID',
      wifiBssid: 'Wi-Fi BSSID',
      carrier: 'Carrier',
      andId: 'Android ID',
      imei: 'IMEI (Luhn Valid)',
      imsi: 'IMSI',
      idfa: 'IDFA (iOS)',
      idfv: 'IDFV (iOS)',
      battery: 'Battery',
      charging: 'Charging',
    },
    fr: {
      btnLabel: 'Appareils', btnTitle: 'Profil matériel, anti-root, GPS, capteurs, caméra et micro',
      panelTitle: 'Gestionnaire d\'appareils et capteurs', dockBtn: 'Ancrer', floatBtn: 'Flottant', closeBtn: 'Fermer',
      tabSensors: 'Capteurs', tabGps: 'GPS', tabMedia: 'Cam / Micro', tabDevice: 'Appareil',
      accelLbl: 'Accél.(m/s²)', gyroLbl: 'Gyro(rad/s)', magLbl: 'Mag(µT)', sampling: 'mesure…',
      posePresets: 'Positions', shakeBtn: '⚡ Secouer', posePortrait: 'Portrait', poseLandscape: 'Paysage', poseDesk: 'Sur bureau', poseUpside: 'Face vers bas',
      pitchLbl: 'Tangage (Pitch)', rollLbl: 'Roulis (Roll)', yawLbl: 'Azimut (Yaw)', handJitter: 'Micro-tremblement naturel', ampLbl: 'Amp',
      lightLbl: 'Luminosité (lux)', proxNear: 'Proximité proche (0 cm)', sensorPass: 'Capteurs physiques directs',
      locPresets: 'Grandes villes mondiales', locSearchPh: 'Filtrer les villes…',
      locCityOffset: 'Décalage urbain aléatoire (graine persistante)', locReroll: '🎲 Ajuster',
      locMapHint: 'Glisser · Cliquer · Molette pour zoomer', locOpenGoogle: 'Google Maps ↗', locOpenBaidu: 'Baidu Maps ↗',
      locMapCarto: 'Standard', locMapOsm: 'OSM', locMapAmap: 'AMap',
      locSG: 'Singapour', locBJ: 'Pékin', locSH: 'Shanghai', locSZ: 'Shenzhen', locHK: 'Hong Kong', locTW: 'Taipei',
      locTokyo: 'Tokyo', locSeoul: 'Séoul', locBKK: 'Bangkok', locDubai: 'Dubaï', locMumbai: 'Mumbai', locJKT: 'Jakarta',
      locSF: 'San Francisco', locNYC: 'New York', locLA: 'Los Angeles', locSEA: 'Seattle', locTOR: 'Toronto', locSAO: 'São Paulo',
      locLondon: 'Londres', locParis: 'Paris', locBerlin: 'Berlin', locMadrid: 'Madrid', locAMS: 'Amsterdam', locMoscow: 'Moscou', locSydney: 'Sydney',
      latLbl: 'Latitude', lngLbl: 'Longitude', altLbl: 'Altitude (m)', accLbl: 'Précision (m)', spdLbl: 'Vitesse (m/s)', brgLbl: 'Cap (°)',
      gpsDrift: 'Dérive GPS réaliste (~1,5 m)', gpsPass: 'GPS physique direct',
      camSource: 'Source caméra', camSim: 'Mire dynamique simulée', camPhys: 'Webcam physique', camCustom: 'Vidéo personnalisée (.mp4/.webm)',
      camBack: 'Caméra arrière', camFront: 'Caméra avant', camReady: 'Caméra prête', camSimStatus: 'Mire simulée (640×480)', camPhysStatus: 'Webcam active',
      camPickVideo: 'Choisir une vidéo (.mp4/.webm)', camCustomStatus: 'Flux vidéo personnalisé actif', camFallback: 'Repli caméra simulée : ',
      micSource: 'Source micro', micSim: 'Audio modulé simulé (PCM16)', micPhys: 'Micro physique', micCustom: 'Fichier audio (.wav/.mp3)',
      micTone: 'Fréquence', micReady: 'Micro prêt', micSimStatus: 'PCM16 simulé', micPhysStatus: 'Micro actif (16kHz)',
      micPickAudio: 'Choisir un fichier audio', micCustomStatus: 'Flux audio personnalisé actif', micFallback: 'Repli micro simulé : ',
      hideRoot: 'Environnement réel propre (Anti-Root / Anti-Émulateur)', devSubAndroid: 'Android', devSubIos: 'iPhone / iOS', devSubNet: 'Réseau / Batterie',
      tplAndroid: 'Modèles Android', tplIos: 'Modèles iPhone / iPad',
      randAll: '🎲 Tout randomiser', randAndroid: '🎲 Aléatoire Android', randIos: '🎲 Aléatoire iPhone', randNet: '🎲 Wi-Fi / Batterie',
      andBrand: 'Marque', andModel: 'Modèle Android', andVer: 'Version / API', andFp: 'Empreinte Build', gaid: 'GAID',
      iosName: 'Nom appareil', iosMach: 'Identifiant iOS', iosVer: 'Version iOS', wifiSsid: 'SSID Wi-Fi', wifiBssid: 'BSSID Wi-Fi',
      carrier: 'Opérateur', andId: 'Android ID', imei: 'IMEI', imsi: 'IMSI', idfa: 'IDFA', idfv: 'IDFV', battery: 'Batterie', charging: 'En charge',
    },
    es: {
      btnLabel: 'Dispositivos', btnTitle: 'Perfil de dispositivo, anti-root, GPS, sensores, cámara y micrófono',
      panelTitle: 'Gestor de Dispositivos y Sensores', dockBtn: 'Fijar', floatBtn: 'Flotante', closeBtn: 'Cerrar',
      tabSensors: 'Sensores', tabGps: 'GPS', tabMedia: 'Cám / Mic', tabDevice: 'Dispositivo',
      accelLbl: 'Acel.(m/s²)', gyroLbl: 'Giro(rad/s)', magLbl: 'Mag(µT)', sampling: 'muestreando…',
      posePresets: 'Posturas', shakeBtn: '⚡ Agitar', posePortrait: 'Vertical', poseLandscape: 'Horizontal', poseDesk: 'En mesa', poseUpside: 'Boca abajo',
      pitchLbl: 'Inclinación (Pitch)', rollLbl: 'Alabeo (Roll)', yawLbl: 'Rumbo (Yaw)', handJitter: 'Temblor natural de mano', ampLbl: 'Amp',
      lightLbl: 'Luz (lux)', proxNear: 'Proximidad cerca (0 cm)', sensorPass: 'Sensores físicos directos',
      locPresets: 'Principales ciudades', locSearchPh: 'Buscar ciudades…',
      locCityOffset: 'Desplazamiento urbano aleatorio (semilla fija)', locReroll: '🎲 Reajustar',
      locMapHint: 'Arrastra · Haz clic · Rueda para zoom', locOpenGoogle: 'Google Maps ↗', locOpenBaidu: 'Baidu Maps ↗',
      locMapCarto: 'Estándar', locMapOsm: 'OSM', locMapAmap: 'AMap',
      locSG: 'Singapur', locBJ: 'Pekín', locSH: 'Shanghái', locSZ: 'Shenzhen', locHK: 'Hong Kong', locTW: 'Taipéi',
      locTokyo: 'Tokio', locSeoul: 'Seúl', locBKK: 'Bangkok', locDubai: 'Dubái', locMumbai: 'Bombay', locJKT: 'Yakarta',
      locSF: 'San Francisco', locNYC: 'Nueva York', locLA: 'Los Ángeles', locSEA: 'Seattle', locTOR: 'Toronto', locSAO: 'São Paulo',
      locLondon: 'Londres', locParis: 'París', locBerlin: 'Berlín', locMadrid: 'Madrid', locAMS: 'Ámsterdam', locMoscow: 'Moscú', locSydney: 'Sídney',
      latLbl: 'Latitud', lngLbl: 'Longitud', altLbl: 'Altitud (m)', accLbl: 'Precisión (m)', spdLbl: 'Velocidad (m/s)', brgLbl: 'Dirección (°)',
      gpsDrift: 'Deriva GPS realista (~1.5m)', gpsPass: 'GPS físico directo',
      camSource: 'Fuente de cámara', camSim: 'Patrón de prueba simulado', camPhys: 'Cámara web física', camCustom: 'Vídeo personalizado (.mp4/.webm)',
      camBack: 'Cámara trasera', camFront: 'Cámara frontal', camReady: 'Cámara lista', camSimStatus: 'Patrón simulado (640×480)', camPhysStatus: 'Webcam activa',
      camPickVideo: 'Seleccionar vídeo (.mp4/.webm)', camCustomStatus: 'Vídeo personalizado activo', camFallback: 'Respaldo simulado: ',
      micSource: 'Fuente de micrófono', micSim: 'Audio modulado simulado (PCM16)', micPhys: 'Micrófono físico', micCustom: 'Archivo de audio (.wav/.mp3)',
      micTone: 'Tono', micReady: 'Micrófono listo', micSimStatus: 'PCM16 simulado', micPhysStatus: 'Micrófono activo (16kHz)',
      micPickAudio: 'Seleccionar archivo de audio', micCustomStatus: 'Audio personalizado activo', micFallback: 'Respaldo simulado: ',
      hideRoot: 'Entorno real limpio (Anti-Root / Anti-Emulador)', devSubAndroid: 'Android', devSubIos: 'iPhone / iOS', devSubNet: 'Red / Batería',
      tplAndroid: 'Plantillas Android', tplIos: 'Plantillas iPhone / iPad',
      randAll: '🎲 Aleatorizar todo', randAndroid: '🎲 Aleatorio Android', randIos: '🎲 Aleatorio iPhone', randNet: '🎲 Wi-Fi / Batería',
      andBrand: 'Marca', andModel: 'Modelo Android', andVer: 'Versión / API', andFp: 'Huella Build', gaid: 'GAID',
      iosName: 'Nombre', iosMach: 'ID hardware iOS', iosVer: 'Versión iOS', wifiSsid: 'SSID Wi-Fi', wifiBssid: 'BSSID Wi-Fi',
      carrier: 'Operador', andId: 'Android ID', imei: 'IMEI', imsi: 'IMSI', idfa: 'IDFA', idfv: 'IDFV', battery: 'Batería', charging: 'Cargando',
    },
    ru: {
      btnLabel: 'Устройства', btnTitle: 'Профиль устройства, анти-рут, GPS, датчики, камера и микрофон',
      panelTitle: 'Диспетчер устройств и датчиков', dockBtn: 'Закрепить', floatBtn: 'Окно', closeBtn: 'Закрыть',
      tabSensors: 'Датчики', tabGps: 'GPS', tabMedia: 'Камера / Мик', tabDevice: 'Устройство',
      accelLbl: 'Ускор.(м/с²)', gyroLbl: 'Гиро(рад/с)', magLbl: 'Магн.(мкТл)', sampling: 'замер…',
      posePresets: 'Положение', shakeBtn: '⚡ Встряхнуть', posePortrait: 'Портрет', poseLandscape: 'Альбом', poseDesk: 'На столе', poseUpside: 'Экраном вниз',
      pitchLbl: 'Тангаж (Pitch)', rollLbl: 'Крен (Roll)', yawLbl: 'Курс (Yaw)', handJitter: 'Естественное дрожание рук', ampLbl: 'Ампл.',
      lightLbl: 'Свет (лк)', proxNear: 'Приближение (0 см)', sensorPass: 'Физические датчики устройства',
      locPresets: 'Крупные города мира', locSearchPh: 'Поиск города…',
      locCityOffset: 'Случайный сдвиг по городу (зерно среды)', locReroll: '🎲 Сдвинуть',
      locMapHint: 'Перетаскивание · Клик · Колесо зума', locOpenGoogle: 'Google Карты ↗', locOpenBaidu: 'Baidu Карты ↗',
      locMapCarto: 'Стандарт', locMapOsm: 'OSM', locMapAmap: 'AMap',
      locSG: 'Сингапур', locBJ: 'Пекин', locSH: 'Шанхай', locSZ: 'Шэньчжэнь', locHK: 'Гонконг', locTW: 'Тайбэй',
      locTokyo: 'Токио', locSeoul: 'Сеул', locBKK: 'Бангкок', locDubai: 'Дубай', locMumbai: 'Мумбаи', locJKT: 'Джакарта',
      locSF: 'Сан-Франциско', locNYC: 'Нью-Йорк', locLA: 'Лос-Анджелес', locSEA: 'Сиэтл', locTOR: 'Торонто', locSAO: 'Сан-Паулу',
      locLondon: 'Лондон', locParis: 'Париж', locBerlin: 'Берлин', locMadrid: 'Мадрид', locAMS: 'Амстердам', locMoscow: 'Москва', locSydney: 'Сидней',
      latLbl: 'Широта', lngLbl: 'Долгота', altLbl: 'Высота (м)', accLbl: 'Точность (м)', spdLbl: 'Скорость (м/с)', brgLbl: 'Азимут (°)',
      gpsDrift: 'Реалистичный дрейф GPS (~1.5 м)', gpsPass: 'Физический GPS устройства',
      camSource: 'Источник камеры', camSim: 'Тестовый сигнал камеры', camPhys: 'Физическая вебкамера', camCustom: 'Видеофайл (.mp4/.webm)',
      camBack: 'Основная', camFront: 'Фронтальная', camReady: 'Камера готова', camSimStatus: 'Симуляция (640×480)', camPhysStatus: 'Вебкамера активна',
      camPickVideo: 'Выберите видеофайл', camCustomStatus: 'Видеопоток активен', camFallback: 'Откат на симуляцию: ',
      micSource: 'Источник микрофона', micSim: 'Симуляция аудио (PCM16)', micPhys: 'Физический микрофон', micCustom: 'Аудиофайл (.wav/.mp3)',
      micTone: 'Тон', micReady: 'Микрофон готов', micSimStatus: 'Симуляция PCM16', micPhysStatus: 'Микрофон активен (16кГц)',
      micPickAudio: 'Выберите аудиофайл', micCustomStatus: 'Аудиопоток активен', micFallback: 'Откат на симуляцию: ',
      hideRoot: 'Чистое реальное устройство (Anti-Root / Anti-Emulator)', devSubAndroid: 'Android', devSubIos: 'iPhone / iOS', devSubNet: 'Сеть / Заряд',
      tplAndroid: 'Шаблоны Android', tplIos: 'Шаблоны iPhone / iPad',
      randAll: '🎲 Случайный профиль', randAndroid: '🎲 Случайный Android', randIos: '🎲 Случайный iPhone', randNet: '🎲 Wi-Fi / Заряд',
      andBrand: 'Бренд', andModel: 'Модель Android', andVer: 'Версия / API', andFp: 'Build Fingerprint', gaid: 'GAID',
      iosName: 'Имя устройства', iosMach: 'Модель iOS', iosVer: 'Версия iOS', wifiSsid: 'Wi-Fi SSID', wifiBssid: 'Wi-Fi BSSID',
      carrier: 'Оператор', andId: 'Android ID', imei: 'IMEI', imsi: 'IMSI', idfa: 'IDFA', idfv: 'IDFV', battery: 'Заряд', charging: 'Зарядка',
    },
  };

  function ht(k) {
    const lang = window.__wasmanyI18n ? window.__wasmanyI18n.getLang() : 'en';
    return (HW_I18N[lang] || HW_I18N.en)[k] || k;
  }

  const ANDROID_TEMPLATES = {
    pixel8pro: {
      label: 'Pixel 8 Pro (14)', tac: '35824005',
      brand: 'google', manufacturer: 'Google', model: 'Pixel 8 Pro', device: 'husky', product: 'husky',
      hardware: 'husky', board: 'husky',
      fingerprint: 'google/husky/husky:14/AP2A.240805.005/12025142:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'AP2A.240805.005',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-05',
      bootloader: 'ripcurrent-14.4-11805411', radioVersion: 'g5300q-240308-240528-B-11898727',
    },
    pixel9pro: {
      label: 'Pixel 9 Pro (15)', tac: '35912480',
      brand: 'google', manufacturer: 'Google', model: 'Pixel 9 Pro', device: 'caiman', product: 'caiman',
      hardware: 'caiman', board: 'caiman',
      fingerprint: 'google/caiman/caiman:15/AP3A.241105.008/12485168:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'AP3A.241105.008',
      androidVersion: '15', sdkInt: 35, securityPatch: '2024-11-05',
      bootloader: 'caiman-15.1-12399104', radioVersion: 'g5400c-240918-241011-B-12451120',
    },
    s24ultra: {
      label: 'Galaxy S24 Ultra', tac: '35478291',
      brand: 'samsung', manufacturer: 'samsung', model: 'SM-S928B', device: 'e3q', product: 'e3qxxx',
      hardware: 'qcom', board: 'pineapple',
      fingerprint: 'samsung/e3qxxx/e3q:14/UP1A.231005.007/S928BXXU3AXFE:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'UP1A.231005.007',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-09-01',
      bootloader: 'S928BXXU3AXFE', radioVersion: 'S928BXXU3AXFE',
    },
    oneplus12: {
      label: 'OnePlus 12 (14)', tac: '86942106',
      brand: 'OnePlus', manufacturer: 'OnePlus', model: 'CPH2581', device: 'OP5929L1', product: 'CPH2581',
      hardware: 'qcom', board: 'pineapple',
      fingerprint: 'OnePlus/CPH2581/OP5929L1:14/UKQ1.230924.001/U.19d2b57-1:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'UKQ1.230924.001',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-05',
      bootloader: 'unknown', radioVersion: 'Q_V1_P14',
    },
    xiaomi14ultra: {
      label: 'Xiaomi 14 Ultra', tac: '86731207',
      brand: 'Xiaomi', manufacturer: 'Xiaomi', model: '24030PN60G', device: 'aurora', product: 'aurora_global',
      hardware: 'qcom', board: 'pineapple',
      fingerprint: 'Xiaomi/aurora_global/aurora:14/UKQ1.231003.002/V816.0.9.0.UNAMIXM:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'UKQ1.231003.002',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-01',
      bootloader: 'unknown', radioVersion: 'MPSS.DE.5.0-00381',
    },
    xperia1vi: {
      label: 'Xperia 1 VI', tac: '35521874',
      brand: 'Sony', manufacturer: 'Sony', model: 'XQ-EC72', device: 'XQ-EC72', product: 'XQ-EC72_SEA',
      hardware: 'qcom', board: 'pineapple',
      fingerprint: 'Sony/XQ-EC72_SEA/XQ-EC72:14/69.0.A.2.44/069000A002004400:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: '69.0.A.2.44',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-07-01',
      bootloader: 's1boot', radioVersion: '69.0.A.2.44',
    },
    nothing2a: {
      label: 'Nothing Phone (2a)', tac: '35648912',
      brand: 'Nothing', manufacturer: 'Nothing', model: 'A142', device: 'Pacman', product: 'Pacman',
      hardware: 'mt6886', board: 'Pacman',
      fingerprint: 'Nothing/Pacman/Pacman:14/UP1A.231005.007/2408281906:user/release-keys',
      buildTags: 'release-keys', buildType: 'user', buildId: 'UP1A.231005.007',
      androidVersion: '14', sdkInt: 34, securityPatch: '2024-08-01',
      bootloader: 'unknown', radioVersion: 'MOLY.NR16.R1',
    },
  };

  const IOS_TEMPLATES = {
    iphoneduo: {
      label: 'iPhone Duo (iOS 27)',
      iosModel: 'iPhone', iosMachine: 'iPhone19,4', iosVersion: '27.0', iosDeviceName: 'iPhone Duo',
    },
    iphone16pro: {
      label: 'iPhone 16 Pro (18.2)',
      iosModel: 'iPhone', iosMachine: 'iPhone17,1', iosVersion: '18.2', iosDeviceName: 'iPhone 16 Pro',
    },
    iphone16promax: {
      label: 'iPhone 16 Pro Max',
      iosModel: 'iPhone', iosMachine: 'iPhone17,2', iosVersion: '18.2', iosDeviceName: 'iPhone 16 Pro Max',
    },
    iphone15promax: {
      label: 'iPhone 15 Pro Max',
      iosModel: 'iPhone', iosMachine: 'iPhone16,2', iosVersion: '17.6.1', iosDeviceName: 'iPhone 15 Pro Max',
    },
    iphone15pro: {
      label: 'iPhone 15 Pro (17.6)',
      iosModel: 'iPhone', iosMachine: 'iPhone16,1', iosVersion: '17.6.1', iosDeviceName: 'iPhone 15 Pro',
    },
    iphone14pro: {
      label: 'iPhone 14 Pro (17.5)',
      iosModel: 'iPhone', iosMachine: 'iPhone15,2', iosVersion: '17.5.1', iosDeviceName: 'iPhone 14 Pro',
    },
    iphone13: {
      label: 'iPhone 13 (17.4)',
      iosModel: 'iPhone', iosMachine: 'iPhone14,5', iosVersion: '17.4.1', iosDeviceName: 'iPhone 13',
    },
    ipadprom4: {
      label: 'iPad Pro M4 (18.1)',
      iosModel: 'iPad', iosMachine: 'iPad16,3', iosVersion: '18.1', iosDeviceName: 'iPad Pro',
    },
  };

  const CARRIER_PRESETS = [
    { name: 'Singtel', op: '52501', mcc: '525', mnc: '01', iso: 'sg', lang: 'en-SG', tz: 'Asia/Singapore' },
    { name: 'StarHub', op: '52505', mcc: '525', mnc: '05', iso: 'sg', lang: 'en-SG', tz: 'Asia/Singapore' },
    { name: 'T-Mobile', op: '310260', mcc: '310', mnc: '260', iso: 'us', lang: 'en-US', tz: 'America/Los_Angeles' },
    { name: 'AT&T', op: '310410', mcc: '310', mnc: '410', iso: 'us', lang: 'en-US', tz: 'America/New_York' },
    { name: 'SoftBank', op: '44020', mcc: '440', mnc: '20', iso: 'jp', lang: 'ja-JP', tz: 'Asia/Tokyo' },
    { name: 'Vodafone UK', op: '23415', mcc: '234', mnc: '15', iso: 'gb', lang: 'en-GB', tz: 'Europe/London' },
    { name: 'China Mobile', op: '46000', mcc: '460', mnc: '00', iso: 'cn', lang: 'zh-CN', tz: 'Asia/Shanghai' },
  ];

  const WIFI_PREFIXES = ['Home-5G-', 'TP-Link_5G_', 'ASUS_RT_', 'Orbi_Mesh_', 'UniFi-', 'FiberNet_', 'Linksys-'];
  const IOS_OWNER_NAMES = ['iPhone', "Alex's iPhone", "Sam's iPhone", "Chris's iPhone", "Taylor's iPhone", "Jordan's iPhone"];

  function randBytes(n) {
    const a = new Uint8Array(n);
    if (window.crypto && crypto.getRandomValues) crypto.getRandomValues(a);
    else for (let i = 0; i < n; i++) a[i] = Math.floor(Math.random() * 256);
    return a;
  }
  function randInt(min, max) {
    const b = randBytes(4);
    const v = ((b[0] << 24) | (b[1] << 16) | (b[2] << 8) | b[3]) >>> 0;
    return min + (v % (max - min + 1));
  }
  function randPick(arr) { return arr[randInt(0, arr.length - 1)]; }
  function randHex(len) {
    const b = randBytes(Math.ceil(len / 2));
    return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('').slice(0, len);
  }
  function randUUID(upper) {
    const b = randBytes(16);
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
    const u = `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20, 32)}`;
    return upper ? u.toUpperCase() : u;
  }
  function randLuhnIMEI(tac) {
    const base = (tac || '35824005').slice(0, 8);
    let digits = base;
    while (digits.length < 14) digits += String(randInt(0, 9));
    let sum = 0;
    for (let i = 0; i < 14; i++) {
      let d = Number(digits[i]);
      if (i % 2 === 1) { d *= 2; if (d > 9) d -= 9; }
      sum += d;
    }
    const check = (10 - (sum % 10)) % 10;
    return digits + String(check);
  }
  function randBSSID() {
    const b = randBytes(6);
    b[0] = (b[0] & 0xfe) | 0x02; // unicast, locally administered
    return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join(':');
  }
  function applyAndroidTemplate(key) {
    const tpl = ANDROID_TEMPLATES[key];
    if (!tpl) return;
    const { label, tac, ...fields } = tpl;
    Object.assign(cfg.device, fields);
    cfg.device.androidTemplate = key;
    cfg.device.hideRootAndEmulator = true;
  }
  function applyIOSTemplate(key) {
    const tpl = IOS_TEMPLATES[key];
    if (!tpl) return;
    const { label, ...fields } = tpl;
    Object.assign(cfg.device, fields);
    cfg.device.iosTemplate = key;
    cfg.device.hideRootAndEmulator = true;
  }
  function randomizeAndroid(pickNewTemplate) {
    const keys = Object.keys(ANDROID_TEMPLATES);
    const key = pickNewTemplate ? randPick(keys) : (cfg.device.androidTemplate && ANDROID_TEMPLATES[cfg.device.androidTemplate] ? cfg.device.androidTemplate : randPick(keys));
    applyAndroidTemplate(key);
    const tpl = ANDROID_TEMPLATES[key];
    const car = randPick(CARRIER_PRESETS);
    cfg.device.androidId = randHex(16);
    cfg.device.imei = randLuhnIMEI(tpl.tac);
    cfg.device.imsi = car.op + String(randInt(100000000, 999999999)).slice(0, 15 - car.op.length);
    cfg.device.gaid = randUUID(false);
    cfg.device.carrierName = car.name;
    cfg.device.simOperator = car.op;
    cfg.device.countryIso = car.iso;
    cfg.device.language = car.lang;
    cfg.device.timezone = car.tz;
    cfg.device.hideRootAndEmulator = true;
  }
  function randomizeIOS(pickNewTemplate) {
    const keys = Object.keys(IOS_TEMPLATES);
    const key = pickNewTemplate ? randPick(keys) : (cfg.device.iosTemplate && IOS_TEMPLATES[cfg.device.iosTemplate] ? cfg.device.iosTemplate : randPick(keys));
    applyIOSTemplate(key);
    const car = randPick(CARRIER_PRESETS);
    cfg.device.idfa = randUUID(true);
    cfg.device.idfv = randUUID(true);
    cfg.device.iosCarrier = car.name;
    cfg.device.iosMcc = car.mcc;
    cfg.device.iosMnc = car.mnc;
    if (cfg.device.iosModel === 'iPhone') {
      cfg.device.iosDeviceName = randPick(IOS_OWNER_NAMES);
    }
    cfg.device.hideRootAndEmulator = true;
  }
  function randomizeNetwork() {
    cfg.device.wifiSsid = randPick(WIFI_PREFIXES) + randHex(4).toUpperCase();
    cfg.device.wifiBssid = randBSSID();
    cfg.device.wifiIp = `192.168.${randInt(0, 31)}.${randInt(20, 230)}`;
    cfg.device.wifiLinkSpeed = randPick([433, 585, 866, 1200]);
    cfg.device.wifiRssi = -randInt(42, 66);
    cfg.device.batteryPct = randInt(52, 96);
    cfg.device.charging = false;
  }
  function randomizeAllCleanEnv() {
    randomizeAndroid(true);
    randomizeIOS(true);
    randomizeNetwork();
  }

  const GPS_PRESETS = [
    { key: 'locSG', lat: 1.2834, lng: 103.8607, alt: 15, r: 3.2 },
    { key: 'locBJ', lat: 39.9042, lng: 116.4074, alt: 45, r: 5.5 },
    { key: 'locSH', lat: 31.2304, lng: 121.4737, alt: 12, r: 5.0 },
    { key: 'locSZ', lat: 22.5431, lng: 114.0579, alt: 18, r: 4.0 },
    { key: 'locHK', lat: 22.3193, lng: 114.1694, alt: 24, r: 2.6 },
    { key: 'locTW', lat: 25.0330, lng: 121.5654, alt: 20, r: 3.5 },
    { key: 'locTokyo', lat: 35.6595, lng: 139.7004, alt: 32, r: 4.5 },
    { key: 'locSeoul', lat: 37.5665, lng: 126.9780, alt: 38, r: 4.2 },
    { key: 'locBKK', lat: 13.7563, lng: 100.5018, alt: 8, r: 4.0 },
    { key: 'locDubai', lat: 25.2048, lng: 55.2708, alt: 10, r: 3.8 },
    { key: 'locMumbai', lat: 19.0760, lng: 72.8777, alt: 14, r: 4.0 },
    { key: 'locJKT', lat: -6.2088, lng: 106.8456, alt: 12, r: 4.2 },
    { key: 'locSF', lat: 37.7749, lng: -122.4194, alt: 24, r: 3.2 },
    { key: 'locNYC', lat: 40.7128, lng: -74.0060, alt: 14, r: 4.0 },
    { key: 'locLA', lat: 34.0522, lng: -118.2437, alt: 89, r: 5.5 },
    { key: 'locSEA', lat: 47.6062, lng: -122.3321, alt: 56, r: 3.5 },
    { key: 'locTOR', lat: 43.6532, lng: -79.3832, alt: 76, r: 4.0 },
    { key: 'locSAO', lat: -23.5505, lng: -46.6333, alt: 760, r: 4.8 },
    { key: 'locLondon', lat: 51.5074, lng: -0.1278, alt: 18, r: 4.5 },
    { key: 'locParis', lat: 48.8566, lng: 2.3522, alt: 35, r: 3.8 },
    { key: 'locBerlin', lat: 52.5200, lng: 13.4050, alt: 34, r: 4.5 },
    { key: 'locMadrid', lat: 40.4168, lng: -3.7038, alt: 650, r: 4.0 },
    { key: 'locAMS', lat: 52.3676, lng: 4.9041, alt: 2, r: 2.8 },
    { key: 'locMoscow', lat: 55.7558, lng: 37.6173, alt: 156, r: 5.5 },
    { key: 'locSydney', lat: -33.8688, lng: 151.2093, alt: 19, r: 3.8 },
  ];

  function hashSeedStr(s) {
    let h = 2166136261 >>> 0;
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 16777619) >>> 0;
    }
    return h >>> 0;
  }

  function mulberry32(a) {
    return function () {
      let t = (a += 0x6D2B79F5) >>> 0;
      t = Math.imul(t ^ (t >>> 15), t | 1);
      t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }

  function newCitySeed() {
    if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
      const u = new Uint32Array(1);
      crypto.getRandomValues(u);
      return u[0] >>> 0;
    }
    return (Math.floor(Math.random() * 0xffffffff) >>> 0) || 1337;
  }

  function computeCityCoords(preset, seed, enableOffset) {
    if (!enableOffset) return { lat: preset.lat, lng: preset.lng };
    const rng = mulberry32((hashSeedStr(preset.key) ^ (Number(seed) >>> 0)) >>> 0);
    const radiusKm = (preset.r || 3.5) * Math.sqrt(rng());
    const angle = rng() * Math.PI * 2;
    const dLat = (radiusKm * Math.cos(angle)) / 111.32;
    const cosLat = Math.max(0.15, Math.cos((preset.lat * Math.PI) / 180));
    const dLng = (radiusKm * Math.sin(angle)) / (111.32 * cosLat);
    return {
      lat: Number((preset.lat + dLat).toFixed(6)),
      lng: Number((preset.lng + dLng).toFixed(6)),
    };
  }

  const POSE_PRESETS = [
    { key: 'posePortrait', pitch: 58, roll: -1.8, yaw: 124 },
    { key: 'poseLandscape', pitch: 12, roll: -68, yaw: 45 },
    { key: 'poseDesk', pitch: 0.4, roll: 0.2, yaw: 0 },
    { key: 'poseUpside', pitch: 178, roll: 0, yaw: 180 },
  ];

  function defaultConfig() {
    const { label: _al, tac: _tac, ...andDef } = ANDROID_TEMPLATES.pixel8pro;
    const { label: _il, ...iosDef } = IOS_TEMPLATES.iphone16pro;
    return {
      device: {
        ...andDef,
        ...iosDef,
        androidTemplate: 'pixel8pro',
        iosTemplate: 'iphone16pro',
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
        colorScheme: window.__wasmanyTheme ? window.__wasmanyTheme.getTheme() : 'dark',
      },
      location: (() => {
        const seed = newCitySeed();
        const sg = GPS_PRESETS[0];
        const pt = computeCityCoords(sg, seed, true);
        return {
          cityKey: sg.key,
          citySeed: seed,
          enableCityOffset: true,
          mapSource: 'osm',
          mapZoom: 13,
          latitude: pt.lat,
          longitude: pt.lng,
          altitude: sg.alt,
          accuracy: 6.5,
          speed: 0,
          bearing: 0,
          enableGpsDrift: true,
          passthrough: false,
        };
      })(),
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
          video: { facingMode: cfg.media.cameraFacing === 'front' ? 'user' : 'environment', width: { ideal: 1280 }, height: { ideal: 720 } },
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
      capCanvas.height = 180;
      const ctx = capCanvas.getContext('2d');
      let lastVW = 0, lastVH = 0;
      const baseStatus = cfg.media.cameraMode === 'physical' ? ht('camPhysStatus') : ht('camCustomStatus');
      const syncAspect = (vw, vh, targetPreview) => {
        if (!vw || !vh) return;
        const maxSide = 360;
        const cw = vw >= vh ? maxSide : Math.max(16, Math.round(maxSide * vw / vh));
        const ch = vw >= vh ? Math.max(16, Math.round(maxSide * vh / vw)) : maxSide;
        if (capCanvas.width !== cw || capCanvas.height !== ch) {
          capCanvas.width = cw;
          capCanvas.height = ch;
        }
        if (targetPreview) {
          if (targetPreview.width !== cw || targetPreview.height !== ch) {
            targetPreview.width = cw;
            targetPreview.height = ch;
          }
          targetPreview.style.aspectRatio = `${vw} / ${vh}`;
          if (vh > vw) {
            targetPreview.style.width = 'auto';
            targetPreview.style.height = '260px';
          } else {
            targetPreview.style.width = '100%';
            targetPreview.style.height = 'auto';
          }
        }
        if (vw !== lastVW || vh !== lastVH) {
          lastVW = vw;
          lastVH = vh;
          const stEl = document.getElementById('hwCamStatus');
          if (stEl) stEl.textContent = `${baseStatus} · ${vw}×${vh}`;
        }
      };
      camFrameTimer = setInterval(() => {
        if (!camVideoEl || camVideoEl.readyState < 2) return;
        const vw = camVideoEl.videoWidth || 640;
        const vh = camVideoEl.videoHeight || 360;
        const curPreview = document.getElementById('hwCamPreview');
        syncAspect(vw, vh, curPreview);
        ctx.drawImage(camVideoEl, 0, 0, capCanvas.width, capCanvas.height);
        if (curPreview) {
          const pctx = curPreview.getContext('2d');
          pctx.drawImage(capCanvas, 0, 0, curPreview.width, curPreview.height);
        }
        capCanvas.toBlob(async (blob) => {
          if (!blob) return;
          const ab = await blob.arrayBuffer();
          broadcastCameraFrame(new Uint8Array(ab), capCanvas.width, capCanvas.height);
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
    canvas.width = 320;
    canvas.height = 180;
    canvas.style.aspectRatio = '16 / 9';
    canvas.style.width = '100%';
    canvas.style.height = 'auto';
    const ctx = canvas.getContext('2d');
    const w = canvas.width, h = canvas.height;
    const bars = ['#ebebeb', '#ebeb10', '#10ebeb', '#10eb10', '#eb10eb', '#eb1010', '#1010eb'];
    const bw = w / bars.length;
    bars.forEach((c, i) => { ctx.fillStyle = c; ctx.fillRect(i * bw, 0, bw + 1, h); });
    ctx.strokeStyle = '#fff';
    ctx.lineWidth = 2;
    ctx.beginPath(); ctx.arc(w / 2, h / 2, 22, 0, Math.PI * 2); ctx.stroke();
    ctx.fillStyle = 'rgba(2,6,23,0.72)';
    ctx.fillRect(6, h - 22, 134, 17);
    ctx.fillStyle = '#38bdf8';
    ctx.font = '10px monospace';
    ctx.fillText('SIM CAM ' + cfg.media.cameraFacing.toUpperCase() + ' 16:9', 10, h - 10);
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
        position: fixed; top: 12px; bottom: 60px; right: 12px; width: 360px; max-width: calc(100vw - 24px);
        max-height: calc(100vh - 72px); background: rgba(15, 23, 42, 0.96);
        border: 1px solid rgba(148, 163, 184, 0.28); border-radius: 14px;
        box-shadow: 0 24px 64px rgba(0, 0, 0, 0.65); z-index: 950;
        display: none; flex-direction: column; overflow: hidden; backdrop-filter: blur(16px);
        color: #e2e8f0; font-size: 12px;
      }
      .hw-drawer.open { display: flex; }
      .hw-drawer.open.os-window {
        position: absolute; bottom: auto; right: auto;
        max-width: none; max-height: none;
        border-radius: 14px;
      }
      .hw-drawer.open.docked {
        position: relative; top: auto; bottom: auto; right: auto;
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
      .hw-chip { padding:4px 8px; border-radius:999px; border:1px solid rgba(148,163,184,0.28); background:rgba(30,41,59,0.7); color:#cbd5e1; cursor:pointer; font-size:11px; white-space:nowrap; }
      .hw-chip:hover { border-color:#38bdf8; color:#38bdf8; }
      .hw-chip.active { background:rgba(56,189,248,0.2); border-color:rgba(56,189,248,0.65); color:#e0f2fe; font-weight:700; }
      .hw-telemetry { background:#020617; border:1px solid rgba(56,189,248,0.22); border-radius:8px; padding:8px 10px; font-family:var(--mono, monospace); font-size:11px; line-height:1.55; color:#7dd3fc; }
      .hw-vu { height:8px; background:#020617; border-radius:999px; overflow:hidden; border:1px solid rgba(148,163,184,0.2); }
      .hw-vu-bar { height:100%; width:12%; background:linear-gradient(90deg,#22c55e,#eab308,#ef4444); transition:width 0.1s; }
      .hw-map-wrap { position:relative; width:100%; height:196px; border-radius:10px; overflow:hidden; border:1px solid rgba(148,163,184,0.26); background:#0b1222; cursor:grab; user-select:none; touch-action:none; }
      .hw-map-wrap:active { cursor:grabbing; }
      .hw-map-canvas { width:100%; height:100%; display:block; }
      .hw-map-pin { position:absolute; left:50%; top:50%; transform:translate(-50%,-100%); pointer-events:none; filter:drop-shadow(0 2px 4px rgba(0,0,0,0.55)); }
      .hw-map-bar { position:absolute; top:6px; left:6px; right:6px; display:flex; justify-content:space-between; align-items:center; gap:4px; pointer-events:none; }
      .hw-map-bar > * { pointer-events:auto; }
      .hw-map-pill { display:inline-flex; gap:2px; padding:2px; border-radius:7px; background:rgba(15,23,42,0.82); backdrop-filter:blur(6px); border:1px solid rgba(148,163,184,0.28); flex-shrink:0; }
      .hw-map-btn { border:none; background:transparent; color:#e2e8f0; font-size:10.5px; font-weight:700; padding:3px 6px; border-radius:5px; cursor:pointer; text-decoration:none; white-space:nowrap; display:inline-flex; align-items:center; gap:2px; }
      .hw-map-btn:hover { background:rgba(56,189,248,0.24); color:#fff; }
      .hw-map-btn.active { background:#2563eb; color:#fff; }
      .hw-map-zoom { position:absolute; right:6px; bottom:24px; display:flex; flex-direction:column; gap:3px; }
      .hw-map-zbtn { width:24px; height:24px; border-radius:6px; border:1px solid rgba(148,163,184,0.3); background:rgba(15,23,42,0.86); color:#f8fafc; font-weight:700; cursor:pointer; display:grid; place-items:center; }
      .hw-map-zbtn:hover { background:#2563eb; }
      .hw-map-foot { position:absolute; left:6px; right:6px; bottom:4px; display:flex; justify-content:space-between; align-items:center; font-size:10px; color:#e2e8f0; pointer-events:none; }
      .hw-map-badge { background:rgba(15,23,42,0.8); padding:2px 6px; border-radius:5px; font-family:var(--mono, monospace); }
      .hw-city-scroll { max-height:92px; overflow-y:auto; padding-right:2px; }
    `;
    document.head.appendChild(style);
  }

  let hwWinRegistered = false;

  function applyDrawerState() {
    const dr = document.getElementById('hwDrawer');
    const btn = document.getElementById('btnHWPanel');
    const dockBtn = document.getElementById('btnDockHW');
    const minBtn = document.getElementById('btnMinHW');
    const maxBtn = document.getElementById('btnMaxHW');
    const effectiveDock = isDocked && window.innerWidth >= 820;

    if (dr) {
      if (drawerOpen && !effectiveDock && window.__wasmanyWM) {
        // Floating mode => standard draggable & 8-way resizable OS window
        const grid = document.getElementById('devicesGrid');
        if (grid && dr.parentElement !== grid) grid.appendChild(dr);
        dr.classList.remove('docked');
        dr.classList.add('open');
        if (!hwWinRegistered) {
          hwWinRegistered = true;
          const w = 440;
          const h = Math.min(660, Math.max(440, window.innerHeight - 96));
          window.__wasmanyWM.registerWindow({
            id: 'os-hw-panel',
            el: dr,
            title: ht('panelTitle'),
            platform: 'tool',
            dragHandle: dr.querySelector('.hw-head'),
            width: w,
            height: h,
            minWidth: 340,
            minHeight: 380,
            x: Math.max(116, window.innerWidth - w - 24),
            y: 22,
          });
        } else {
          window.__wasmanyWM.restoreWindow('os-hw-panel');
        }
      } else {
        // Docked sidebar OR closed => unregister floating OS window cleanly
        if (hwWinRegistered && window.__wasmanyWM) {
          window.__wasmanyWM.unregisterWindow('os-hw-panel');
          hwWinRegistered = false;
        }
        dr.classList.remove('os-window', 'os-focused', 'os-minimized', 'os-maximized');
        dr.querySelectorAll(':scope > .os-resize-handle').forEach((n) => n.remove());
        dr.style.left = '';
        dr.style.top = '';
        dr.style.width = '';
        dr.style.height = '';
        dr.style.zIndex = '';
        const ws = document.getElementById('osWorkspace') || document.body;
        if (dr.parentElement !== ws) ws.appendChild(dr);
        dr.classList.toggle('open', drawerOpen);
        dr.classList.toggle('docked', drawerOpen && effectiveDock);
      }
    }
    if (minBtn) minBtn.style.display = (drawerOpen && !effectiveDock) ? 'grid' : 'none';
    if (maxBtn) maxBtn.style.display = (drawerOpen && !effectiveDock) ? 'grid' : 'none';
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
    if (hwWinRegistered && window.__wasmanyWM) {
      window.__wasmanyWM.updateWindowTitle('os-hw-panel', ht('panelTitle'), 'tool');
    }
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
    if (!document.getElementById('hwDrawer')) {
      const dr = document.createElement('aside');
      dr.id = 'hwDrawer';
      dr.className = 'hw-drawer';
      const icons = window.__wasmanyWM ? window.__wasmanyWM.icons : { min: '−', max: '□', close: '&times;' };
      dr.innerHTML = `
        <div class="hw-head">
          <strong id="hwPanelTitle" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis;"></strong>
          <div class="hw-head-acts">
            <button class="btn btn-sm btn-ghost" id="btnDockHW"></button>
            <button class="os-win-btn" id="btnMinHW" style="display:none;" title="Minimize">${icons.min}</button>
            <button class="os-win-btn" id="btnMaxHW" style="display:none;" title="Maximize">${icons.max}</button>
            <button class="os-win-btn os-win-btn-close" id="btnCloseHW">${icons.close}</button>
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
      document.getElementById('btnMinHW').addEventListener('click', () => {
        if (hwWinRegistered && window.__wasmanyWM) window.__wasmanyWM.minimizeWindow('os-hw-panel');
      });
      document.getElementById('btnMaxHW').addEventListener('click', () => {
        if (hwWinRegistered && window.__wasmanyWM) window.__wasmanyWM.toggleMaximize('os-hw-panel');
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
      const loc = cfg.location;
      const gUrl = `https://www.google.com/maps?q=${loc.latitude},${loc.longitude}`;
      const bUrl = `https://api.map.baidu.com/marker?location=${loc.latitude},${loc.longitude}&title=WasmAny&output=html`;
      const activeSrc = (loc.mapSource && loc.mapSource !== 'carto') ? loc.mapSource : 'osm';
      body.innerHTML = `
        <div class="hw-map-wrap" id="hwGpsMapWrap">
          <canvas class="hw-map-canvas" id="hwGpsMapCanvas"></canvas>
          <div class="hw-map-pin">
            <svg width="24" height="30" viewBox="0 0 24 30" fill="none"><path d="M12 1C6.2 1 1.5 5.7 1.5 11.5C1.5 19.2 12 29 12 29C12 29 22.5 19.2 22.5 11.5C22.5 5.7 17.8 1 12 1Z" fill="#ef4444" stroke="#ffffff" stroke-width="2"/><circle cx="12" cy="11.5" r="3.6" fill="#ffffff"/></svg>
          </div>
          <div class="hw-map-bar">
            <div class="hw-map-pill">
              <button class="hw-map-btn ${activeSrc === 'osm' ? 'active' : ''}" data-mapsrc="osm">${ht('locMapOsm')}</button>
              <button class="hw-map-btn ${activeSrc === 'amap' ? 'active' : ''}" data-mapsrc="amap">${ht('locMapAmap')}</button>
              <button class="hw-map-btn ${activeSrc === 'esri' ? 'active' : ''}" data-mapsrc="esri">Esri</button>
            </div>
            <div class="hw-map-pill">
              <a class="hw-map-btn" id="hwOpenGoogleMap" href="${gUrl}" target="_blank" rel="noopener">Google ↗</a>
              <a class="hw-map-btn" id="hwOpenBaiduMap" href="${bUrl}" target="_blank" rel="noopener">Baidu ↗</a>
            </div>
          </div>
          <div class="hw-map-zoom">
            <button class="hw-map-zbtn" id="hwMapZoomIn">+</button>
            <button class="hw-map-zbtn" id="hwMapZoomOut">−</button>
          </div>
          <div class="hw-map-foot">
            <span class="hw-map-badge">${ht('locMapHint')}</span>
            <span class="hw-map-badge" id="hwMapCoordLbl">${loc.latitude.toFixed(5)}, ${loc.longitude.toFixed(5)}</span>
          </div>
        </div>

        <div class="hw-row">
          <div class="hw-label">
            <span>${ht('locPresets')} (${GPS_PRESETS.length})</span>
            <button class="hw-chip" id="hwCityReroll">${ht('locReroll')}</button>
          </div>
          <input class="hw-input" id="hwCityFilter" type="text" placeholder="${ht('locSearchPh')}" style="padding:5px 8px;font-family:inherit;" />
          <div class="hw-presets hw-city-scroll" id="hwGpsChips"></div>
          <label style="font-size:11px;display:flex;align-items:center;gap:6px;margin-top:2px;">
            <input type="checkbox" id="hwCityOffsetChk" ${loc.enableCityOffset !== false ? 'checked' : ''} />
            <span>${ht('locCityOffset')}</span>
          </label>
        </div>

        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('latLbl')}</span></div><input class="hw-input" type="number" step="0.0001" id="hwLat" value="${loc.latitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('lngLbl')}</span></div><input class="hw-input" type="number" step="0.0001" id="hwLng" value="${loc.longitude}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('altLbl')}</span></div><input class="hw-input" type="number" id="hwAlt" value="${loc.altitude}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('accLbl')}</span></div><input class="hw-input" type="number" id="hwAcc" value="${loc.accuracy}" /></div>
        </div>
        <div class="hw-grid2">
          <div class="hw-row"><div class="hw-label"><span>${ht('spdLbl')}</span></div><input class="hw-input" type="number" step="0.5" id="hwSpd" value="${loc.speed}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('brgLbl')}</span></div><input class="hw-input" type="number" id="hwBrg" value="${loc.bearing}" /></div>
        </div>
        <label><input type="checkbox" id="hwGpsDrift" ${loc.enableGpsDrift ? 'checked' : ''} /> ${ht('gpsDrift')}</label>
        <label style="padding:6px 8px;border-radius:8px;background:rgba(56,189,248,0.08);border:1px solid rgba(56,189,248,0.2);">
          <input type="checkbox" id="hwGpsPass" ${loc.passthrough ? 'checked' : ''} /> ${ht('gpsPass')}
        </label>
      `;

      // Interactive Slippy Tile Map (Web Mercator 3857, zero API key, drag to pan, click to pin, wheel/buttons to zoom)
      const tileCache = window.__wasmanyMapTiles || (window.__wasmanyMapTiles = new Map());
      const mapWrap = document.getElementById('hwGpsMapWrap');
      const mapCanvas = document.getElementById('hwGpsMapCanvas');
      const coordLbl = document.getElementById('hwMapCoordLbl');
      const gLink = document.getElementById('hwOpenGoogleMap');
      const bLink = document.getElementById('hwOpenBaiduMap');

      const lat2y = (lat, z) => {
        const rad = (Math.max(-85, Math.min(85, lat)) * Math.PI) / 180;
        return ((1 - Math.log(Math.tan(rad) + 1 / Math.cos(rad)) / Math.PI) / 2) * Math.pow(2, z) * 256;
      };
      const lng2x = (lng, z) => ((lng + 180) / 360) * Math.pow(2, z) * 256;
      const x2lng = (x, z) => (x / (Math.pow(2, z) * 256)) * 360 - 180;
      const y2lat = (y, z) => {
        const n = Math.PI - (2 * Math.PI * y) / (Math.pow(2, z) * 256);
        return (180 / Math.PI) * Math.atan(0.5 * (Math.exp(n) - Math.exp(-n)));
      };
      const tileURL = (src, z, x, y) => {
        const n = Math.pow(2, z);
        const wx = ((x % n) + n) % n;
        if (src === 'amap') return `https://webrd02.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x=${wx}&y=${y}&z=${z}`;
        if (src === 'esri') return `https://server.arcgisonline.com/ArcGIS/rest/services/World_Street_Map/MapServer/tile/${z}/${y}/${wx}`;
        return `https://tile.openstreetmap.org/${z}/${wx}/${y}.png`;
      };

      const syncCoordUI = () => {
        const lat = cfg.location.latitude;
        const lng = cfg.location.longitude;
        const latEl = document.getElementById('hwLat');
        const lngEl = document.getElementById('hwLng');
        if (latEl && document.activeElement !== latEl) latEl.value = String(lat);
        if (lngEl && document.activeElement !== lngEl) lngEl.value = String(lng);
        if (coordLbl) coordLbl.textContent = `${lat.toFixed(5)}, ${lng.toFixed(5)}`;
        if (gLink) gLink.href = `https://www.google.com/maps?q=${lat},${lng}`;
        if (bLink) bLink.href = `https://api.map.baidu.com/marker?location=${lat},${lng}&title=WasmAny&output=html`;
      };

      const drawMap = () => {
        if (!mapCanvas || !mapWrap) return;
        const cw = Math.max(240, mapWrap.clientWidth || 320);
        const ch = Math.max(160, mapWrap.clientHeight || 196);
        if (mapCanvas.width !== cw || mapCanvas.height !== ch) {
          mapCanvas.width = cw;
          mapCanvas.height = ch;
        }
        const ctx = mapCanvas.getContext('2d');
        ctx.fillStyle = '#0f172a';
        ctx.fillRect(0, 0, cw, ch);
        // Subtle offline fallback grid
        ctx.strokeStyle = 'rgba(148,163,184,0.12)';
        ctx.lineWidth = 1;
        for (let gx = 0; gx < cw; gx += 32) { ctx.beginPath(); ctx.moveTo(gx, 0); ctx.lineTo(gx, ch); ctx.stroke(); }
        for (let gy = 0; gy < ch; gy += 32) { ctx.beginPath(); ctx.moveTo(0, gy); ctx.lineTo(cw, gy); ctx.stroke(); }

        const z = Math.max(3, Math.min(17, Math.round(cfg.location.mapZoom || 13)));
        const src = (cfg.location.mapSource && cfg.location.mapSource !== 'carto') ? cfg.location.mapSource : 'osm';
        const cx = lng2x(cfg.location.longitude, z);
        const cy = lat2y(cfg.location.latitude, z);
        const left = cx - cw / 2;
        const top = cy - ch / 2;
        const x0 = Math.floor(left / 256);
        const y0 = Math.floor(top / 256);
        const x1 = Math.floor((left + cw) / 256);
        const y1 = Math.floor((top + ch) / 256);
        const maxT = Math.pow(2, z);

        for (let tx = x0; tx <= x1; tx++) {
          for (let ty = y0; ty <= y1; ty++) {
            if (ty < 0 || ty >= maxT) continue;
            const key = `${src}:${z}:${((tx % maxT) + maxT) % maxT}:${ty}`;
            let entry = tileCache.get(key);
            if (!entry) {
              const img = new Image();
              img.crossOrigin = 'anonymous';
              entry = { img, loaded: false };
              tileCache.set(key, entry);
              if (tileCache.size > 220) tileCache.delete(tileCache.keys().next().value);
              img.onload = () => { entry.loaded = true; drawMap(); };
              img.src = tileURL(src, z, tx, ty);
            }
            if (entry.loaded && entry.img.complete && entry.img.naturalWidth > 0) {
              ctx.drawImage(entry.img, Math.round(tx * 256 - left), Math.round(ty * 256 - top), 256, 256);
            }
          }
        }
      };

      if (mapCanvas) {
        let dragging = false, moved = false, sx = 0, sy = 0, origX = 0, origY = 0, mapBroadcastTimer = null;
        const scheduleBroadcast = () => {
          if (mapBroadcastTimer) clearTimeout(mapBroadcastTimer);
          mapBroadcastTimer = setTimeout(() => { broadcastConfig(); }, 150);
        };
        mapCanvas.addEventListener('pointerdown', (ev) => {
          if (ev.button !== 0) return;
          dragging = true; moved = false;
          sx = ev.clientX; sy = ev.clientY;
          const z = Math.max(3, Math.min(17, Math.round(cfg.location.mapZoom || 13)));
          origX = lng2x(cfg.location.longitude, z);
          origY = lat2y(cfg.location.latitude, z);
          const onMove = (me) => {
            if (!dragging) return;
            const dx = me.clientX - sx;
            const dy = me.clientY - sy;
            if (Math.abs(dx) > 3 || Math.abs(dy) > 3) moved = true;
            const zNow = Math.max(3, Math.min(17, Math.round(cfg.location.mapZoom || 13)));
            cfg.location.longitude = Number(x2lng(origX - dx, zNow).toFixed(6));
            cfg.location.latitude = Number(Math.max(-85, Math.min(85, y2lat(origY - dy, zNow))).toFixed(6));
            cfg.location.passthrough = false;
            syncCoordUI();
            drawMap();
            scheduleBroadcast();
          };
          const onUp = (ue) => {
            if (dragging && !moved) {
              // Single click moves pin to clicked map point
              const rect = mapCanvas.getBoundingClientRect();
              const dx = ue.clientX - (rect.left + rect.width / 2);
              const dy = ue.clientY - (rect.top + rect.height / 2);
              const zNow = Math.max(3, Math.min(17, Math.round(cfg.location.mapZoom || 13)));
              cfg.location.longitude = Number(x2lng(origX + dx, zNow).toFixed(6));
              cfg.location.latitude = Number(Math.max(-85, Math.min(85, y2lat(origY + dy, zNow))).toFixed(6));
              cfg.location.passthrough = false;
              syncCoordUI();
              drawMap();
              broadcastConfig();
            }
            dragging = false;
            window.removeEventListener('pointermove', onMove);
            window.removeEventListener('pointerup', onUp);
          };
          window.addEventListener('pointermove', onMove);
          window.addEventListener('pointerup', onUp);
        });
        mapCanvas.addEventListener('wheel', (ev) => {
          ev.preventDefault();
          const cur = Math.round(cfg.location.mapZoom || 13);
          cfg.location.mapZoom = Math.max(3, Math.min(17, cur + (ev.deltaY < 0 ? 1 : -1)));
          saveConfig();
          drawMap();
        }, { passive: false });
        setTimeout(drawMap, 20);
      }

      document.getElementById('hwMapZoomIn').onclick = () => {
        cfg.location.mapZoom = Math.min(17, Math.round(cfg.location.mapZoom || 13) + 1);
        saveConfig(); drawMap();
      };
      document.getElementById('hwMapZoomOut').onclick = () => {
        cfg.location.mapZoom = Math.max(3, Math.round(cfg.location.mapZoom || 13) - 1);
        saveConfig(); drawMap();
      };
      body.querySelectorAll('[data-mapsrc]').forEach((b) => {
        b.onclick = () => {
          cfg.location.mapSource = b.dataset.mapsrc;
          saveConfig();
          body.querySelectorAll('[data-mapsrc]').forEach((x) => x.classList.toggle('active', x === b));
          drawMap();
        };
      });

      const selectCity = (preset, rerollSeed = false) => {
        if (!preset) return;
        cfg.location.cityKey = preset.key;
        if (rerollSeed || !cfg.location.citySeed) cfg.location.citySeed = newCitySeed();
        const pt = computeCityCoords(preset, cfg.location.citySeed, cfg.location.enableCityOffset !== false);
        cfg.location.latitude = pt.lat;
        cfg.location.longitude = pt.lng;
        cfg.location.altitude = preset.alt;
        cfg.location.passthrough = false;
        updateGeolocationWatch();
        broadcastConfig();
        syncCoordUI();
        drawMap();
        renderCityChips(document.getElementById('hwCityFilter')?.value || '');
      };

      const renderCityChips = (q = '') => {
        const chips = document.getElementById('hwGpsChips');
        if (!chips) return;
        const ql = q.trim().toLowerCase();
        chips.innerHTML = '';
        GPS_PRESETS.forEach((p) => {
          const label = ht(p.key);
          const enLabel = (HW_I18N.en[p.key] || '').toLowerCase();
          if (ql && !label.toLowerCase().includes(ql) && !enLabel.includes(ql)) return;
          const b = document.createElement('button');
          b.className = 'hw-chip' + (cfg.location.cityKey === p.key ? ' active' : '');
          b.textContent = label;
          b.onclick = () => selectCity(p, false);
          chips.appendChild(b);
        });
      };
      renderCityChips('');
      const filterInp = document.getElementById('hwCityFilter');
      if (filterInp) filterInp.oninput = () => renderCityChips(filterInp.value);

      document.getElementById('hwCityReroll').onclick = () => {
        const cur = GPS_PRESETS.find((p) => p.key === cfg.location.cityKey) || GPS_PRESETS[0];
        cfg.location.enableCityOffset = true;
        const chk = document.getElementById('hwCityOffsetChk');
        if (chk) chk.checked = true;
        selectCity(cur, true);
      };
      document.getElementById('hwCityOffsetChk').onchange = (e) => {
        cfg.location.enableCityOffset = e.target.checked;
        const cur = GPS_PRESETS.find((p) => p.key === cfg.location.cityKey);
        if (cur) selectCity(cur, false);
        else broadcastConfig();
      };

      [['hwLat', 'latitude'], ['hwLng', 'longitude'], ['hwAlt', 'altitude'], ['hwAcc', 'accuracy'], ['hwSpd', 'speed'], ['hwBrg', 'bearing']].forEach(([id, k]) => {
        document.getElementById(id).onchange = (e) => {
          cfg.location[k] = Number(e.target.value) || 0;
          broadcastConfig();
          if (k === 'latitude' || k === 'longitude') { syncCoordUI(); drawMap(); }
        };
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
        <div style="display:flex;justify-content:center;align-items:center;background:#020617;border-radius:8px;border:1px solid rgba(148,163,184,0.2);overflow:hidden;">
          <canvas id="hwCamPreview" width="320" height="180" style="width:100%;max-width:100%;height:auto;max-height:280px;aspect-ratio:16/9;display:block;object-fit:contain;"></canvas>
        </div>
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
      if (cfg.media.cameraMode === 'simulated' || !camStream) {
        drawSimulatedPreview(document.getElementById('hwCamPreview'));
      }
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
      if (!cfg._devSubTab) cfg._devSubTab = 'android';
      const sub = cfg._devSubTab;
      const esc = (s) => String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');

      let subHtml = '';
      if (sub === 'android') {
        subHtml = `
          <div class="hw-row">
            <div class="hw-label"><span>${ht('tplAndroid')}</span><button class="hw-chip" id="hwRandAndBtn" style="color:#86efac;border-color:rgba(34,197,94,0.35);">${ht('randAndroid')}</button></div>
            <div class="hw-presets" id="hwAndChips">
              ${Object.entries(ANDROID_TEMPLATES).map(([k, v]) => `<button class="hw-chip ${d.androidTemplate === k ? 'active' : ''}" data-andtpl="${k}">${v.label}</button>`).join('')}
            </div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('andBrand')}</span></div><input class="hw-input" id="hwBrand" value="${esc(d.brand)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('andModel')}</span></div><input class="hw-input" id="hwModel" value="${esc(d.model)}" /></div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('andVer')}</span></div><input class="hw-input" id="hwAndVer" value="${esc(d.androidVersion)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('carrier')}</span></div><input class="hw-input" id="hwCarrier" value="${esc(d.carrierName)}" /></div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('andId')}</span></div><input class="hw-input" id="hwAndId" value="${esc(d.androidId)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('imei')}</span></div><input class="hw-input" id="hwImei" value="${esc(d.imei)}" /></div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('imsi')}</span></div><input class="hw-input" id="hwImsi" value="${esc(d.imsi)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('gaid')}</span></div><input class="hw-input" id="hwGaid" value="${esc(d.gaid)}" /></div>
          </div>
          <div class="hw-row"><div class="hw-label"><span>${ht('andFp')}</span></div><input class="hw-input" id="hwFp" value="${esc(d.fingerprint)}" /></div>
        `;
      } else if (sub === 'ios') {
        subHtml = `
          <div class="hw-row">
            <div class="hw-label"><span>${ht('tplIos')}</span><button class="hw-chip" id="hwRandIosBtn" style="color:#7dd3fc;border-color:rgba(56,189,248,0.35);">${ht('randIos')}</button></div>
            <div class="hw-presets" id="hwIosChips">
              ${Object.entries(IOS_TEMPLATES).map(([k, v]) => `<button class="hw-chip ${d.iosTemplate === k ? 'active' : ''}" data-iostpl="${k}">${v.label}</button>`).join('')}
            </div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('iosName')}</span></div><input class="hw-input" id="hwIosName" value="${esc(d.iosDeviceName)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('iosMach')}</span></div><input class="hw-input" id="hwIosMach" value="${esc(d.iosMachine)}" /></div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('iosVer')}</span></div><input class="hw-input" id="hwIosVer" value="${esc(d.iosVersion)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('carrier')}</span></div><input class="hw-input" id="hwIosCarrier" value="${esc(d.iosCarrier)}" /></div>
          </div>
          <div class="hw-row"><div class="hw-label"><span>${ht('idfa')}</span></div><input class="hw-input" id="hwIdfa" value="${esc(d.idfa)}" /></div>
          <div class="hw-row"><div class="hw-label"><span>${ht('idfv')}</span></div><input class="hw-input" id="hwIdfv" value="${esc(d.idfv)}" /></div>
        `;
      } else {
        subHtml = `
          <div class="hw-row">
            <div class="hw-label"><span>${ht('devSubNet')}</span><button class="hw-chip" id="hwRandNetBtn">${ht('randNet')}</button></div>
          </div>
          <div class="hw-grid2">
            <div class="hw-row"><div class="hw-label"><span>${ht('wifiSsid')}</span></div><input class="hw-input" id="hwWifi" value="${esc(d.wifiSsid)}" /></div>
            <div class="hw-row"><div class="hw-label"><span>${ht('wifiBssid')}</span></div><input class="hw-input" id="hwBssid" value="${esc(d.wifiBssid)}" /></div>
          </div>
          <div class="hw-row-inline">
            <span>${ht('battery')}: <strong id="hwBatVal">${d.batteryPct}%</strong></span>
            <input type="range" min="5" max="100" value="${d.batteryPct}" id="hwBat" style="width:45%;" />
            <label><input type="checkbox" id="hwChg" ${d.charging ? 'checked' : ''} /> ${ht('charging')}</label>
          </div>
        `;
      }

      body.innerHTML = `
        <div style="display:flex;flex-direction:column;gap:8px;">
          <label style="padding:6px 8px;border-radius:8px;background:rgba(34,197,94,0.1);border:1px solid rgba(34,197,94,0.28);color:#86efac;">
            <input type="checkbox" id="hwHideRoot" ${d.hideRootAndEmulator ? 'checked' : ''} /> ${ht('hideRoot')}
          </label>
          <button class="hw-chip" id="hwRandAllBtn" style="width:100%;padding:7px 10px;text-align:center;font-weight:700;background:linear-gradient(135deg,rgba(59,130,246,0.2),rgba(16,185,129,0.2));border-color:rgba(96,165,250,0.45);color:#e0f2fe;">${ht('randAll')}</button>
          <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:4px;">
            <button class="hw-chip ${sub === 'android' ? 'active' : ''}" data-devsub="android" style="text-align:center;">🤖 ${ht('devSubAndroid')}</button>
            <button class="hw-chip ${sub === 'ios' ? 'active' : ''}" data-devsub="ios" style="text-align:center;">🍎 ${ht('devSubIos')}</button>
            <button class="hw-chip ${sub === 'net' ? 'active' : ''}" data-devsub="net" style="text-align:center;">📶 ${ht('devSubNet')}</button>
          </div>
        </div>
        ${subHtml}
      `;
      document.getElementById('hwHideRoot').onchange = (e) => { cfg.device.hideRootAndEmulator = e.target.checked; broadcastConfig(); };
      document.getElementById('hwRandAllBtn').onclick = () => { randomizeAllCleanEnv(); broadcastConfig(); renderActiveTab(); };
      body.querySelectorAll('[data-devsub]').forEach((b) => {
        b.onclick = () => { cfg._devSubTab = b.dataset.devsub; renderActiveTab(); };
      });
      if (sub === 'android') {
        document.getElementById('hwRandAndBtn').onclick = () => { randomizeAndroid(true); broadcastConfig(); renderActiveTab(); };
        body.querySelectorAll('[data-andtpl]').forEach((b) => {
          b.onclick = () => { applyAndroidTemplate(b.dataset.andtpl); broadcastConfig(); renderActiveTab(); };
        });
        [['hwBrand', 'brand'], ['hwModel', 'model'], ['hwAndVer', 'androidVersion'], ['hwCarrier', 'carrierName'],
         ['hwAndId', 'androidId'], ['hwImei', 'imei'], ['hwImsi', 'imsi'], ['hwGaid', 'gaid'], ['hwFp', 'fingerprint']].forEach(([id, k]) => {
          const el = document.getElementById(id);
          if (el) el.onchange = (e) => { cfg.device[k] = e.target.value.trim(); broadcastConfig(); };
        });
      } else if (sub === 'ios') {
        document.getElementById('hwRandIosBtn').onclick = () => { randomizeIOS(true); broadcastConfig(); renderActiveTab(); };
        body.querySelectorAll('[data-iostpl]').forEach((b) => {
          b.onclick = () => { applyIOSTemplate(b.dataset.iostpl); broadcastConfig(); renderActiveTab(); };
        });
        [['hwIosName', 'iosDeviceName'], ['hwIosMach', 'iosMachine'], ['hwIosVer', 'iosVersion'],
         ['hwIosCarrier', 'iosCarrier'], ['hwIdfa', 'idfa'], ['hwIdfv', 'idfv']].forEach(([id, k]) => {
          const el = document.getElementById(id);
          if (el) el.onchange = (e) => { cfg.device[k] = e.target.value.trim(); broadcastConfig(); };
        });
      } else {
        document.getElementById('hwRandNetBtn').onclick = () => { randomizeNetwork(); broadcastConfig(); renderActiveTab(); };
        [['hwWifi', 'wifiSsid'], ['hwBssid', 'wifiBssid']].forEach(([id, k]) => {
          const el = document.getElementById(id);
          if (el) el.onchange = (e) => { cfg.device[k] = e.target.value.trim(); broadcastConfig(); };
        });
        document.getElementById('hwBat').oninput = (e) => {
          cfg.device.batteryPct = Number(e.target.value);
          document.getElementById('hwBatVal').textContent = cfg.device.batteryPct + '%';
          broadcastConfig();
        };
        document.getElementById('hwChg').onchange = (e) => { cfg.device.charging = e.target.checked; broadcastConfig(); };
      }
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

  if (window.__wasmanyTheme) {
    cfg.device.colorScheme = window.__wasmanyTheme.getTheme();
    window.__wasmanyTheme.onThemeChange((mode) => {
      cfg.device.colorScheme = mode === 'light' ? 'light' : 'dark';
      broadcastConfig();
    });
  }

  window.addEventListener('resize', () => {
    if (drawerOpen) applyDrawerState();
  });

  window.__wasmanyHWPanel = {
    getConfig: () => JSON.parse(JSON.stringify(cfg)),
    setConfig: (next) => { cfg = { ...cfg, ...next }; broadcastConfig(); renderActiveTab(); },
    randomizeCleanDevice: (scope = 'all') => {
      if (scope === 'android') randomizeAndroid(true);
      else if (scope === 'ios') randomizeIOS(true);
      else if (scope === 'net') randomizeNetwork();
      else randomizeAllCleanEnv();
      broadcastConfig();
      renderActiveTab();
      return JSON.parse(JSON.stringify(cfg.device));
    },
    applyAndroidTemplate: (key) => { applyAndroidTemplate(key); broadcastConfig(); renderActiveTab(); },
    applyIOSTemplate: (key) => { applyIOSTemplate(key); broadcastConfig(); renderActiveTab(); },
    listTemplates: () => ({ android: Object.keys(ANDROID_TEMPLATES), ios: Object.keys(IOS_TEMPLATES) }),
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
