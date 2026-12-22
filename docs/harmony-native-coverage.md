# 鸿蒙原生库兼容进度

WasmAny 在加载 ARM64 原生模块时先检查 ELF 的直接动态库依赖，再逐个检查模块实际引用的符号。一个库进入支持范围后，未实现的符号仍会在加载时明确报错。独立 HAP 验收包含 guest 执行、可见输出及资源释放。

## 依赖分组

以下 14 项来自同一次离线预检，按公开 SDK 接口归纳。

| 组件族 | 动态库 | 验收重点 |
| --- | --- | --- |
| ArkUI 原生组件 | `libace_ndk.z.so` | 已验证通过 N-API 绑定 `OH_NativeXComponent`、创建/调整/销毁 surface、分发单点触摸。原生组件树与其他输入类型待补。 |
| 窗口缓冲区与图像 | `libnative_buffer.so`、`libnative_image.so`、`libimage_ndk.z.so`、`libimage_receiver_ndk.z.so`、`libpixelmap_ndk.z.so`、`libpixelmap.so`、`libimage_source.so` | 已验证 NativeBuffer、ImageSource、PixelMap 以及 `ImageReceiver` 交付的 `ImageNative` 组件映射与独立释放生命周期。硬件 DMA 与多平面相机纹理仍待实现。 |
| 图形上下文与渲染 | `libEGL.so`、`libGLESv3.so` | 已验证软件渲染的窗口和离屏 surface、裁剪、清屏、读回和交换缓冲区。纹理、着色器和三角形绘制仍待实现。 |
| 事件循环与调度 | `libuv.so`、`libqos.so` | 已验证异步通知、`uv_timer_*` 定时器（含后台暂停与漏周期合并）、受限虚拟描述符上的 `uv_poll_*` 以及 `libqos.so` 按线程跟踪 `0..5` 等级（无宿主线程优先级副作用）。 |
| 包内资源 | `librawfile.z.so` | 已验证从主 HAP 枚举 rawfile 目录、读取二进制内容、定位、32/64 位 `RawFileDescriptor` 以及受限于资源区间的只读虚拟描述符 `read`/`pread`/`lseek`/`fstat`/`close`。 |
| 日志与追踪 | `libhilog_ndk.z.so`、`libhitrace_ndk.z.so` | 有界的实例内日志，定义追踪区间和配对规则，避免把 guest 数据送往宿主服务。 |

## 已验证的 NativeBuffer 路径

ArkTS 页面通过 `XComponentController.getXComponentSurfaceId()` 将 surface ID 传给 N-API 模块。ARM64 C 调用 SDK 的分配、引用、配置查询、序列号、映射和解除映射接口。模块既能把自己分配的缓冲区转为 NativeWindowBuffer 后附加和提交，也能把窗口申请的缓冲区转回 NativeBuffer 并写入。两种句柄共享一份像素存储。解除映射、释放窗口包装对象和销毁窗口各自回收相应资源。现有 XComponent 将提交后的帧作为 PNG 显示，解绑后清理显示资源。 [NativeBuffer 接口](https://github.com/openharmony/docs/blob/master/zh-cn/application-dev/reference/apis-arkgraphics2d/capi-native-buffer-h.md)、[NativeWindow 接口](https://github.com/openharmony/docs/blob/master/en/application-dev/reference/apis-arkgraphics2d/capi-external-window-h.md)

本轮支持 CPU 读写、紧凑的 RGBA8888 与 BGRA8888、软件窗口队列和同步呈现。单缓冲区上限为 16 MiB，并受每个实例的原生内存总额约束。GPU、原生文件描述符、硬件栅栏和多平面格式仍待实现。范围以 ELF 符号检查和 SDK 回归为准。

```sh
export OHOS_NATIVE_SDK=/path/to/openharmony/native
bash mobile/tests/nativebuffer/build.sh /tmp/wasmany-nativebuffer
WASMANY_NATIVE_BUFFER_HAP=/tmp/wasmany-nativebuffer/native-buffer.hap \
  go test -run TestCompiledNativeBuffer -v ./pkg/harmony
```

样例首帧为 `#d47924`，点击 **Present requested buffer** 后变为 `#9b5e23`。测试校验颜色、配置布局、共享存储、失效句柄、预算、重挂载和实例隔离。

## 已验证的 Native XComponent 路径

ABC 页面通过 `XComponent({ id, type: 'surface', libraryname })` 加载应用内 ARM64 模块。SDK 的 `napi_unwrap` 取得当前组件对象，`OH_NativeXComponent_RegisterCallback` 注册创建、尺寸变化、销毁和触摸回调。创建回调收到可提交像素的 NativeWindow，销毁回调仍可以访问窗口。回调结束后释放组件句柄和窗口缓冲区。触摸字段通过 SDK 结构体读回，屏幕坐标以应用视口为参考。 [OpenHarmony 的 NativeWindow 与 XComponent 指南](https://github.com/openharmony/docs/blob/master/en/application-dev/graphics/native-window-guidelines.md)

软件 surface 支持显式数字宽高和单点触摸。浏览器沿用现有的点击动作发送 DOWN/UP。Runtime 也可接收单点拖动和取消，页面切换到后台或销毁时会取消未结束的触摸。鼠标专用回调、键盘、多点触摸、NativeNode 和无障碍接口仍待实现。预检可以继续检查其余动态库，模块实际引用的其他 `libace_ndk.z.so` 符号仍受检查。

```sh
export OHOS_NATIVE_SDK=/path/to/openharmony/native
bash mobile/tests/nativexcomponent/build.sh /tmp/wasmany-xcomponent
WASMANY_NATIVE_XCOMPONENT_HAP=/tmp/wasmany-xcomponent/native-xcomponent.hap \
  go test -run TestCompiledNativeXComponent -v ./pkg/harmony
WASMANY_URL=http://127.0.0.1:8080 node mobile/tests/nativexcomponent/browser.cjs \
  /tmp/wasmany-xcomponent/native-xcomponent.hap
```

样例首帧由创建回调绘成蓝色。点击左半部后变为橙色，点击 **Resize surface** 后变为绿色。点击 **Toggle surface** 移除 surface，再点击 **Read counters** 会显示 `11120`，对应一次创建、一次尺寸变化、一次销毁和两次触摸回调。

## 已验证的 Native Rawfile 路径

ABC 页面把 `getContext().resourceManager` 传给 N-API 模块，SDK 的 `OH_ResourceManager_InitNativeResourceManager` 取得当前主 HAP 的资源管理器。模块可检查或打开 `resources/rawfile/` 下的目录，按顺序枚举该目录内的文件名，并将名称直接用于打开文件。常规和 64 位接口均支持读取、定位、剩余长度查询与关闭。 [OpenHarmony Rawfile 接口](https://github.com/openharmony/docs/blob/master/en/application-dev/reference/apis-localization-kit/capi-raw-file-manager-h.md)

文件名按 rawfile 根目录解析。Go 启动时跳过预加载的资源由 native 模块按需加载，大文件的多个打开句柄共享一份内容，各自维护读取位置，最后一个关闭后释放。按需加载受原生实例内存预算限制；32/64 位 `RawFileDescriptor` 通过受限只读虚拟文件描述符提供 `read`/`pread`/`lseek`/`fstat`/`close`。宿主文件、应用数据和其他 HAP 的资源不在本轮支持范围。

```sh
export OHOS_NATIVE_SDK=/path/to/openharmony/native
bash mobile/tests/nativerawfile/build.sh /tmp/wasmany-rawfile
WASMANY_NATIVE_RAWFILE_HAP=/tmp/wasmany-rawfile/native-rawfile.hap \
  go test -run TestCompiledNativeRawFile -v ./pkg/harmony
```

样例显示 `Rawfile marker: 42`。点击 **Read rawfiles** 会重新枚举资源和读取一个超过 8 MiB 的压缩文件，画面继续显示从文件尾部读出的标记。测试同时检查二进制数据、错误路径、主 HAP 隔离及资源释放。

## 后续顺序

1. 按实际导入补齐事件循环的套接字/管道监听与剩余 N-API 类型和 ABI。
2. 根据实际导入完善 XComponent 的鼠标、键盘、无障碍和原生组件树。用可见帧、物理输入、前后台切换和销毁验证。
3. 补齐 GLES 纹理、着色器、几何绘制、同步以及多平面相机纹理 / 硬件 DMA 适配。

## 批量检查原生依赖

运行 `./bin/wasmany-cli -app sample.hap -harmony-imports`，可以在执行应用前列出每个 ARM64 模块的依赖。外层应用包中同名的模块按所属 HAP 区分。检查复用加载器的重定位解析逻辑，即使有缺失的动态库，也会继续列出缺失的函数。

- `required` 和 `matched` 按重定位引用的强符号索引统计。弱引用单列在 `weak` 中。
- `missingLibraries` 和 `missing` 分别列出缺失的动态库和符号。遇到 Git LFS 指针或损坏的 ELF，查看对应模块的 `error`。
- 全部匹配只说明入口已注册。函数参数、返回值、回调和界面效果还需要运行应用验证。

## 原生调用回归

用下列目录的 `build.sh` 生成 HAP，将对应环境变量指向产物，然后运行 `go test -count=1 ./pkg/harmony`。启动 Web 服务后，使用同一组变量运行 `bash mobile/tests/check-lifecycle.sh` 可复查浏览器中的可见结果。

| mobile/tests 下的目录 | 环境变量 | 已验证的行为 |
| --- | --- | --- |
| nativemath | WASMANY_MATH_HAP | ARM64 标量数学函数、混合整数和浮点参数、指针输出。与 Android 和 iOS 共享计算实现，按平台处理特殊值。 |
| nativelibc | WASMANY_NATIVE_LIBC_HAP | 分配和释放内存、调整大小、字符串操作及缓冲区边界检查。 |
| napi-binary | WASMANY_NAPI_BINARY_HAP | ArkTS 与原生模块共享 ArrayBuffer，TypedArray 与 DataView（含大端/小端读写）双向零拷贝共享及 BigInt 转换。尚未支持外部缓冲区、detach 和 ArkTS 大整数算术运算。 |
| nativeuv | WASMANY_NATIVE_UV_HAP | 点击后合并异步通知、单次与周期 `uv_timer_*`（后台挂起、恢复后合并逾期周期）以及 rawfile 虚拟描述符上的 `uv_poll_*`。尚未支持任意宿主套接字或管道描述符监听。 |
| nativeegl | WASMANY_NATIVE_EGL_HAP | EGL 窗口和离屏缓冲区分别读回 RGBA8 像素。XComponent 验证初次绘制、点击后重绘、窗口尺寸变更和销毁。 |
| napiscope | WASMANY_NATIVE_SCOPE_HAP | 作用域内创建并释放 9,600 个临时句柄，允许一个值传回父作用域，检查错误关闭顺序和异常清除。 |

## ImageSource 与 PixelMap

`libimage_source.so` 从内存读取单帧 PNG、JPEG 以及多帧 GIF 动画（含帧数、帧延迟与按帧解码），支持读取尺寸、按目标宽高缩放和解码到 SDR。解码前检查图像尺寸、临时工作区和目标缓冲区的预算。`libpixelmap.so` 与 `libpixelmap_ndk.z.so` 提供 RGBA8888、BGRA8888、预乘透明度、像素读回、访问与解除访问、NativeBuffer 共享、JS/原生 PixelMap 桥接及释放。使用软件缓冲区，未验证 HDR 与硬件 DMA。

使用 OHOS_NATIVE_SDK 指向原生 SDK 目录，执行 `bash mobile/tests/nativepixelmap/build.sh "$work/pixel"`。设置 `WASMANY_NATIVE_PIXELMAP_HAP="$work/pixel/native-pixelmap.hap"` 并导出变量，再执行 `go test -count=1 ./pkg/harmony -run TestCompiledNativePixelMap` 和[浏览器回归](mobile-compatibility-review.md#sdk-样例的页面回收文字对齐和图片显示)。

## ArkTS 和原生 PixelMap 共享

现代 `libpixelmap.so` 的 N-API 转换和旧版 `libpixelmap_ndk.z.so` 的像素访问可以共享同一块存储。不同模块各自管理映射地址，释放借用句柄后，独立持有的现代 PixelMap 仍可使用。用 `WASMANY_NATIVE_PIXEL_BRIDGE_HAP` 指向 mobile/tests/nativepixelbridge 的产物，运行 `go test ./pkg/harmony -run 'TestCompiledNativePixelBridge|TestPixelMapBridge'` 复查跨模块写入、地址有效期和内存预算。

`libimage_ndk.z.so`（及 `libimage_receiver_ndk.z.so`）处理 `ImageReceiver` 交付的 `ImageNative`。接收器创建独立软件生产者 surface，满容量时回收最旧未读帧，`OH_Image_GetComponent` 映射的组件内存随 `OH_Image_Release` 独立解除映射，不与 `OH_Image_Receiver_Release` 或 `PixelMap` 混用生命周期。

## 原生线程

ARM64 模块可创建、等待和分离 pthread，使用独立的栈、线程局部存储、互斥锁与条件变量。各线程在同一 Worker 内分时执行，不提供多核并行。子线程不能直接调用 N-API 操作界面，应通过 libuv 把通知送回主线程。条件未满足时挂起等待，应用进入后台时暂停推进。

每个运行时最多保留 16 个子线程，包括已结束但仍待 join 的线程。默认栈为 256 KiB，可配置范围为 16 KiB 到 1 MiB。单个线程最多执行 200 万条指令。主线程同步等待有独立预算，超限时可以返回 EAGAIN。条件变量定时等待、信号屏蔽及完整线程属性尚未覆盖。

将 `OHOS_NATIVE_SDK` 指向 OpenHarmony 原生 SDK，执行 `bash mobile/tests/nativepthread/build.sh "$work/pthread"`。导出 `WASMANY_NATIVE_PTHREAD_HAP="$work/pthread/native-pthread.hap"` 后运行 `go test -count=1 ./pkg/harmony -run Pthread`。编译样例检查线程返回值、同步、析构和跨线程通知。额外的运行时测试检查无限循环、等待期间的空转以及栈和线程局部存储的回收。

读写锁允许并发读取，写者依次获取锁，后来请求的读者等待排队中的写者。pthread_once 支持工作线程执行初始化期间挂起和恢复，初始化提前退出后可由其他线程重试。重新构建上述 SDK 样例可检查这些行为。各模块轮流使用每帧共享的普通指令预算，线程局部存储析构另有预算。
