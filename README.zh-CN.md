<p align="center">
  <img src="web/logo.png" alt="WasmAny Logo" width="128" height="128" />
</p>

<h1 align="center">WasmAny</h1>

<p align="center">
  <a href="README.md">English</a> |
  <a href="README.zh-CN.md">简体中文</a> |
  <a href="https://wasmany.felix021.com">在线无后端 Demo (<code>wasmany.felix021.com</code>)</a> |
  <a href="docs/self-host-backend.md">自建后端文档</a>
</p>

**WasmAny** 是一个轻量级、纯自研的 WebAssembly 运行时，可以直接在浏览器里原生运行 **iOS（`.ipa`）和 Android（`.apk`）应用**，支持在同一页面同时打开多个应用实例，不需要下载几百 MB 的虚拟机镜像，也不依赖云端真机推流。

- **单一引擎约 ~4.0 MB（gzip）+ ~33 KB C++ ARM64 DBT 核心**，同时覆盖双端原生执行：
  - **iOS**：ARM64 Mach-O + Objective-C 运行时 + UIKit / WebKit / AVFoundation + **Metal（`MTKView` + MSL→GLSL ES 3.00）/ OpenGL ES / `CADisplayLink` / CoreGraphics**。
  - **Android**：Multi-DEX Dalvik 虚拟机 + **64 位 ARM64 ELF `.so` / JNI / `ANativeActivity` / `libEGL` / `libGLESv2`/`v3` / `libOpenSLES` / 多线程 `pthread` / `futex` / `epoll` / `ALooper`** + Java `GLSurfaceView`/`GLES20`/`Canvas` + AppCompat + 全屏交互式 WebView 双向 IPC。
- **硬件加速 3D/2D 图形与音频**：零拷贝二进制 GPU 命令流直连 Web Worker 内的 **WebGL2（`OffscreenCanvas`）**、**2D Canvas** 与 **Web Audio API**，配合 VSync 节拍、NEON 浮点 SIMD 动态二进制翻译与多点触控转发，桌面与移动端均可稳定 60 FPS 流畅运行 3D/2D 游戏；同时支持原生 GPU `<video>` 解码和同源交互式 WebView。
- **真实 TCP + UDP 网络、浏览器内回环总线与可配置安全策略**：
  - 应用访问回环地址（`127.0.0.0/8`、`::1`、`localhost`）时**绝不经由后端代理**，直接在同一浏览器内通过内存管道或跨 Worker 的 `BroadcastChannel("wasmany-loopback-v1")` 互通。
  - 外部 HTTP(S)（`/api/fetch`）与原生 TCP / UDP（`/api/net?proto=tcp|udp`）通过零第三方依赖的 Go 后端（`cmd/wasmany-server`）转发，统一受防 DNS 重绑定的 `NetPolicy` 安全策略管控（默认禁止回环、云元数据与局域网私网段，支持按 CIDR、域名、端口、HTTP 方法按需放行或拦截）。

---

## 整体架构

```
浏览器主线程（60 fps UI + GPU <video> + 同源交互式 WebView <iframe>）
  │
  ├── 实例 #1（iOS .ipa）     ──► 独立 Web Worker
  │                                └── wasmany.wasm（ARM64 + Mach-O + ObjC + UIKit + WebKit + AVFoundation）
  │                                    + sql.js SQLite + 内存 VFS
  │
  └── 实例 #2（Android .apk） ──► 独立 Web Worker
                                   └── wasmany.wasm（Multi-DEX Dalvik + ARM64 ELF/JNI + bionic/pthread/epoll + WebView IPC）
                                       + sql.js SQLite + 内存 VFS
        ▲                                    ▲
        └── BroadcastChannel("wasmany-loopback-v1") ──┘ （127.0.0.0/8、::1、localhost 仅在浏览器内部互通）
  │
  ▼
wasmany-server（零第三方依赖 Go HTTP / WebSocket 服务）
  ├── 静态资源与 .wasm.gz 透明压缩分发
  ├── 统一 NetPolicy 安全策略引擎（-net-policy policy.json / 命令行参数 / GET /api/net-policy）
  ├── 可选 OAuth2 / OIDC 鉴权与转发白名单（-auth-config auth.json，/api/auth/*）
  ├── /api/fetch?url=...            （受策略 + Bearer 白名单管控的 HTTP(S) 跨域转发）
  ├── /api/net?proto=tcp|udp&...    （受策略 + Bearer 白名单管控的真实 TCP 流与 UDP 中继）
  ├── /api/paste & /p/:id           （可选内存短链存储）
  └── /api/catalog                  （可选外部 JSON 目录，挂载预置应用）
```

---

## 快速开始

### 环境要求

- **Go 1.24+**（纯标准库构建，无任何外部 Go 依赖）

### 编译与启动

```bash
git clone https://github.com/felix021/wasmany.git
cd wasmany

# 编译统一 Wasm 运行时（约 3.9 MB gzip）、Go 服务端与命令行工具
make all

# 启动本地工作台 http://localhost:8080
./bin/wasmany-server -addr :8080 -web ./web
```

浏览器打开 `http://localhost:8080`，直接拖入本地 `.ipa` 或 `.apk` 即可运行，也可以连续拖入多个文件实现同页多开。

### 命令行无头验证（CLI）

无需浏览器，直接在终端启动 `.ipa` 或 `.apk` 并导出 UI 树快照：

```bash
./bin/wasmany-cli -app /path/to/MyApp.ipa -ui
./bin/wasmany-cli -app /path/to/MyApp.apk -ui
```

### 独立移动端 App（Android `.apk` 与 iOS `.ipa`）

WasmAny 提供内置 Go 本地引擎（`pkg/server`）与统一 `wasmany.wasm.gz` 的离线移动端安装包，**安卓版可直接运行 `.ipa` 和 `.apk`，iOS 版也可直接运行 `.apk` 和 `.ipa`**，无需依赖外部中继服务器：

```bash
# 构建已签名的 Android APK（含 arm64-v8a + x86_64）-> dist/wasmany-android.apk
make build-android

# 构建未签名可重签的 iOS IPA（ARM64 Mach-O，支持在 Linux 上通过 xtool 直接编译，也支持 macOS）-> dist/wasmany-ios.ipa
make build-ios
```

- **Android 版（`mobile/android/`）**：内置 Go 原生本地服务（`libwasmany_server.so`），零解压直接从 `base.apk` 提供 `assets/web/`，全屏 `WebView` 支持原生文件多选及系统「用 WasmAny 打开」`.ipa`/`.apk`。
- **iOS 版（`mobile/ios/`）**：通过 Go `c-archive` 静态链接 `libwasmany_ios.a` 到 ARM64 UIKit + `WKWebView` 原生二进制（仅放行 `NSAllowsLocalNetworking`），支持 iOS「文件」选择与 `.apk`/`.ipa` 关联打开；可通过 `xtool install`、AltStore、SideStore、TrollStore 或 `rcodesign` 签名安装。

### 网络安全策略配置（`NetPolicy`）

`wasmany-server` 对 `/api/fetch`（HTTP）和 `/api/net`（TCP / UDP）实施统一的出站安全策略，默认拒绝：
- 服务端回环地址（`127.0.0.0/8`、`::1`、`localhost`）
- 云元数据与链路本地地址（`169.254.0.0/16`、`fe80::/10`、`fd00:ec2::/32`、`metadata.google.internal`）
- 局域网与私网地址（`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`100.64.0.0/10`、`fc00::/7`）

可通过 JSON 策略文件（参考 [`docs/net-policy.example.json`](docs/net-policy.example.json)）或命令行参数按需配置：

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -net-policy ./docs/net-policy.example.json \
  -allow-cidr 10.20.0.10/32 \
  -deny-port 25,3306,6379
```

常用参数：
- `-net-policy <file>`：加载 JSON 策略文件（支持 `enable_http`、`enable_tcp`、`enable_udp`、`allow_private`、`allow_loopback`、`allow_cidrs`、`deny_cidrs`、`allow_hosts`、`deny_hosts`、`allow_ports`、`deny_ports`、`http_allow_methods`）。
- `-allow-private` / `-allow-loopback`：显式放行内网私网段或服务端回环地址（默认均关闭；浏览器沙箱内访问 `127.0.0.1` 会走同浏览器 `BroadcastChannel`，无需开启服务端回环）。
- `-allow-cidr`、`-deny-cidr`、`-allow-host`、`-deny-host`、`-allow-port`、`-deny-port`：逗号分隔的细粒度白名单 / 黑名单。
- `-disable-http`、`-disable-tcp`、`-disable-udp`：按协议关闭对应代理通道。
- 访问 `GET /api/net-policy` 可随时查看当前生效的安全策略摘要。

### 可选 OAuth2 / OIDC 鉴权与网络转发白名单

在多人共享或公网部署场景下，可通过 `-auth-config` 开启可选 OAuth2 / OIDC 登录鉴权与后端网络转发白名单：

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -auth-config ./docs/auth-config.example.json
```

内置支持以下登录方式（纯 Go 标准库实现，零第三方依赖）：
- **标准 OIDC（`oidc`）**：自动拉取 `/.well-known/openid-configuration`、支持 PKCE (`S256`)、`id_token` 与 `userinfo`（兼容 Casdoor、Keycloak、Auth0、Okta、Entra ID、GitLab 等）。
- **常用第三方预设**：**钉钉 v2**（`dingtalk`）、**飞书 / Lark**（`feishu` / `lark`）、**Google**（`google`）、**GitHub**（`github`）以及自定义 **`oauth2`**。

鉴权流程：
1. 用户通过 OAuth / OIDC 授权成功后，后端签发 HMAC-SHA256 签名的无状态 **Bearer Token** 返回给前端，并实时同步到所有运行中的应用 Web Worker（`/api/fetch` 走 `Authorization: Bearer <token>`，`/api/net` 走 `Sec-WebSocket-Protocol: wasmany-v1, bearer.<token>`，不把 token 暴露在 URL 中）。
2. 所有后端转发接口（`/api/fetch`、`/api/proxy-fetch`、`/api/net`）均校验 Bearer Token（未登录或无效返回 `401`）及后端 `relay_whitelist` 白名单（支持邮箱精确/通配 `*@domain`、`provider:union_id`/`sub`、用户名、指定 provider 或显式 `allow_all_authenticated: true`，默认 fail-closed，不在白名单返回 `403`）。
3. 未传 `-auth-config`（或 `enabled: false`）时完全关闭鉴权，前端不显示任何登录入口。

### 外部应用目录与静态挂载

通过 `-catalog` 和 `-mount` 参数可以挂载外部应用包，无需将任何私有配置写进代码仓：

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -catalog /path/to/catalog.json \
  -mount /apps=/path/to/packages
```

`catalog.json` 示例：

```json
{
  "autoLaunch": "dual",
  "apps": [
    {
      "name": "示例 iOS",
      "label": "iOS 应用",
      "platform": "ios",
      "url": "/apps/demo.ipa"
    },
    {
      "name": "示例 Android",
      "label": "Android 应用",
      "platform": "android",
      "url": "/apps/demo.apk"
    }
  ],
  "rewrites": []
}
```

---

## 技术文档

- [系统架构与网络安全模型](docs/architecture.md)
- [iOS ARM64 运行时实现](docs/ios-runtime.md)
- [Android Multi-DEX / Dalvik 与 ARM64 ELF/JNI 运行时实现](docs/android-runtime.md)
- [Web Worker 通信与 UI 快照协议](docs/worker-protocol.md)
- [网络安全策略配置示例](docs/net-policy.example.json)
- [OAuth2 / OIDC 鉴权与白名单配置示例](docs/auth-config.example.json)
- [路线图与里程碑](docs/roadmap.md)

---

## 开源协议

[MIT](LICENSE)
