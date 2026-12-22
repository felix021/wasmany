# v0.6.3 移动应用兼容性审查

目前适合验证传统控件、部分混合应用和受支持的指令片段。尚不能承诺普通商店应用普遍可用。最大的缺口是 Android 复杂布局与列表、iOS 约束布局和数据源、鸿蒙编译后的 ArkTS。两个已知 Android 启动失败样本暂列为已知问题，继续计入失败。

## 当前合入范围和待办

这一版仍有真实应用在启动页停住。以下按已能复现的行为划分范围。各专题的 SDK 构建、样例和测试命令见下文。

| 平台 | 已验证的使用路径 | 接下来需要验证或补齐 |
| --- | --- | --- |
| Android | 多 DEX 与按 ClassLoader 隔离同名类多版本并发运行、RelativeLayout 双遍水平/垂直/RTL/基线求解、TreeSet 范围视图、SharedPreferences XML 导入与变更监听、RFC 6265 子域 Cookie、WebView HTML meta 字符集嗅探 | 复杂 Compose 重组、跨进程服务与 JNI 底层线程异常。两个大型离线样本仍需继续核对动态产物与原生线程入口 |
| iOS | UIKit 常用约束、导航栏与标签栏遮挡下的安全区与 adjustedContentInset、UITableView 区头区尾复用、FlowLayout 分区独立边距与间距、旧式 bplist00 NSKeyedArchiver nib、Swift 非空 Set 与标量/对象 Array 双向桥接、RFC 6265 子域 Cookie | Swift 通用泛型与结构化并发、动态框架、回弹与缩放滚动动画。安装包仍需签名和真机验证 |
| 鸿蒙 | 编译后的 ABC 页面、@Watch 与 @ObjectLink 响应式属性通知、Slider 全模式（Begin/Moving/End/Click）与竖向/反向/自定义样式、N-API DataView、libqos.so、libimage_ndk.z.so、librawfile 描述符虚拟 FD 以及 libuv 定时器与受限轮询 | 复杂 ArkTS 模块装饰器、完整 GLES 着色器管线与系统服务。外部重度引擎包仍需补齐剩余图形与平台符号后验证业务首屏 |

下一步优先用可调试样例核对动态文件的生成及关闭时机、原生线程入口和网页资源交付。离线提示不能单独用来判断联网失败原因。性能复测应同时保留普通构建的交互耗时和诊断构建回收后的存活堆，避免把 Wasm 已分配容量当作实际占用。

## 怎样判定一个应用可用

每个用例分别记录以下阶段，前一阶段成功不能替代后一阶段。无真实页面的包信息展示归到第一级。应用自带的网页与原生页面分组统计。

1. 识别包、资源、入口和目标架构。畸形包须明确报错。
2. 执行入口并显示应用自己的首屏。断言关键控件、可见区域和文本，排除空白页、错误页与检查页。
3. 完成可验证的操作。至少覆盖一次输入、提交或点击，再检查业务状态。对多页应用还要验证返回后状态和焦点。
4. 覆盖数据读写、进程重建、后台恢复、断网重试、拒绝权限、多实例隔离以及关闭后的回调。
5. 用相同构建和设备重复冷启动、热启动、滚动和交互，记录首屏及可操作时间、输入到绘制延迟、峰值内存和关闭后的保留量。分别报告中位数与 P95，记录样本量、网络和引擎模式。

## 源码与行为审查

| 路径 | 本轮落实或已有能力 | 仍然影响普通应用的缺口和验收用例 |
| --- | --- | --- |
| Android 包与 VM | APK、拆分包、AAB 转换、DEX 和 ARM64 JNI 有独立路径。根据模拟设备 SDK 选择无其他限定符的资源版本。布局 XML 在单个应用内复用，每次创建独立 View。溢出字段和 UTF-16 数据随对象保存，不同 VM 可以使用相同对象编号 | 资源配置切换、动态模块、混淆后的反射、异步异常和 JNI 线程交互仍需组合验证。用同一应用的单包和拆分包对照首屏与返回值 |
| Android 界面 | LinearLayout 按方向、位置、权重和固定尺寸分配空间，跳过 GONE。支持尺寸资源、内外边距和文本换行测量，弹窗等待期间减少重复快照。混合使用 DEX 与宿主控件时按实际 onLayout 调用布局子树。支持按坐标显示多页视图、定时滚动、纵向嵌套滚动和裁剪。已验证 AndroidX 日夜切换与 Material 按钮附窗、点击和变色 | wrap_content 的内在尺寸仍是近似值。RecyclerView 已验证纵向固定和可变行高、批量增删、移动、回收和过期事件拒绝。ListView 已验证两种行类型的复用、刷新和跳转。已验证 AndroidX 约束偏移、辅助线、权重链和布局方向切换。已验证 GridLayoutManager 多列混合跨度。复杂权重、嵌套约束和 Compose 重组仍缺少完整链路。测试长文本换行、键盘挤压、千行滚动和点击行号 |
| iOS 装载与 ABI | Mach-O、ObjC 调用和部分 Swift 桥接。支持现代 Clang 的 objc_claimAutoreleasedReturnValue。IPA 挂载校验读取错误，减少拷贝和 Worker 消息 | Swift 泛型、并发任务、动态框架和系统类替代实现仍需验证。对照 Swift 与 ObjC 的同一流程，检测未解析符号及回调顺序 |
| iOS 界面 | UIStackView 支持排列、移除、换父视图、隐藏、间距和常用分布。父子、兄弟和有公共祖先的嵌套视图支持常用锚点、尺寸比例、等式、简单上下界、常量更新和撤销。未变化的布局复用结果。支持表格固定行高、代理行高、按内容计算行高和固定尺寸、代理指定尺寸或根据内容测量的集合视图，验证分区、复用和点击。支持应用自定义单轴集合布局、区头区尾、复用和吸附 | 三维变换、复杂约束冲突、基线、等中心距、完整文本测量、复杂嵌套单元格、集合视图装饰视图、SwiftUI 均缺少完整支持。已验证嵌套旋转视图的重排和触摸，继续验证旋转后的行复用 |
| 鸿蒙装载 | HAP、HPA、APP 的入口识别、命名路由配置、部分资源索引和 Panda 方法解析。支持部分 ARM64 N-API 模块。移动包带统一 Wasm | 多模块同名路径、配置变体和动态加载需覆盖。按需解码导入的组件，解析器限制为 65536 个类，每个选中类最多读取 4096 个方法，方法体上限 64 KiB |
| 鸿蒙执行 | 分开报告 web、ets、abc、inspector。支持部分源模板、字节码、表单和页面状态。遇到未知渲染指令显示位置 | ETS 模板匹配仅覆盖有限语法。已按照 [Ark 动态指令定义](https://github.com/openharmony/arkcompiler_runtime_core/blob/master/isa/isa.yaml) 修正 v12 操作码，支持部分词法闭包、组件创建、分支、模块导入和再导出。模块初始化、构造器、响应式更新、手势和原生绘制仍不完整，再验证路由栈、Ability 生命周期、系统服务和原生扩展 |
| 生命周期和调度 | 启动弹窗在所属会话处理。关闭网络回调时清理 JS 绑定。三端窗口进入后台和恢复前台时通知应用并暂停或恢复显示同步 | 连续弹窗、定时器风暴、重入、进程重建和多实例竞争要联合测试。检测长任务、失效回调、重复事件和 goroutine 残留 |
| 数据与网络 | 有 VFS、SQLite、安装实例偏好存储、WebView 桥和网络策略。三端支持启动前恢复私有文件，Android 和 iOS 的 SQLite 已验证跨启动恢复和分身隔离，鸿蒙支持命名偏好库提交 | 验证大数据库连续提交、异常终止、Cookie、重定向、文件选择和离线错误传播。用本地受控响应验证成功路径，不携带真实账户数据 |
| 图形、媒体和设备 | 已有部分 Canvas、图形和媒体桥接 | 部分图形上下文与音频接口仍是占位实现。返回成功不能证明绘制或播放。用像素、时间轴与暂停恢复验证，摄像头、定位和通知分别测试授权和拒绝 |

## 复现与性能

从仓库根目录运行。浏览器用例需要 Python 3、Node 可加载的 Playwright 和 Chromium。可通过 CHROMIUM_PATH 选择浏览器，通过 WASMANY_URL 指向本地服务。

```sh
go test ./...
go vet ./...
go test -race ./pkg/harmony ./pkg/android/dex ./pkg/android/vm ./pkg/android/rt ./pkg/ios/frameworks
go test -p 1 -cpu 1 -run '^$' -bench 'Benchmark(InflateRow|LayoutUnchanged|MountIPA|PandaMethodLookup)$' -benchtime=200ms -count=3 -benchmem ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
make build-wasm build-server
./bin/wasmany-server -addr 127.0.0.1:8080 -web ./web
# 在另一个终端执行
node mobile/tests/forms.cjs
```

同机原生 Go 单核微基准，三轮中位数。基线为优化前初始实现（v0.6.1 基线）加相同基准代码。改后数据来自首轮加载与布局热路径优化构建。数据只代表所测操作，耗时受负载影响。

| 场景 | 操作耗时，改前 → 改后 | 每次分配，改前 → 改后 |
| --- | --- | --- |
| Android 重复创建 12 个文本控件的一行 | 8.80 → 7.46 μs | 9242 → 8106 B，77 → 43 次 |
| iOS 两个子视图约束未变化时重复布局 | 新用例 21.59 ns | 0 B，0 次 |
| iOS 挂载含单个 2 MiB 未压缩文件的 IPA | 805 → 249 μs | 10497592 → 2117688 B，130 → 116 次 |
| 鸿蒙 8192 个方法中按偏移重复查询 | 1689 → 4.76 ns | 两者均为 0 B，索引首次构建与常驻内存另计 |

移动端增加统一 Wasm 带来约 6 MiB 的安装包开销。浏览器冷启动、真机内存、帧率以及耗电仍未建立可比较的基线。

本地无头 Chromium 每轮新启浏览器，运行 5 次合成双字段 ETS 表单。文件输入事件到控件出现在 DOM 的中位数为 339.2 ms（范围 320.3–351.3 ms），提交点击到 DOM 更新的中位数为 9.1 ms（范围 8.8–9.3 ms）。计时从工作台已加载后开始，不包含屏幕合成，也不能外推到实际原生包。

回归结果为 Android 样本可以点击启动弹窗并进入主界面，iOS 样本显示首屏但离线素材加载失败，鸿蒙表单通过清空、提交、切页和返回测试。两个真实原生 HAP 仍未显示应用首屏。此前分别停在 NodeContainer.create 和 Gesture.create，补上子组件构造和生命周期后暴露出更早的模块依赖，详见下文。另一个混合包识别到网页入口，未验证完整业务操作。APK 通过 v2/v3 签名校验，IPA 未签名。两种宿主包的 9 个 Wasm 压缩文件与网页构建一致，未做真机安装验证。

## 编译真实格式的测试应用

以下命令需要本机 Android SDK、JDK 和 iOS 交叉编译工具链。将 ANDROID_SDK_ROOT 指向 Android SDK，脚本默认使用 API 35 和 Build Tools 36.1.0。Linux 下 iOS 脚本使用 Swift Darwin SDK，可通过 CLANG_BIN、IOS_SDK 和 LD64_LLD 选择工具。浏览器用例使用上文的本地服务。

```sh
work=$(mktemp -d)
mobile/tests/layout/build.sh "$work/layout.apk"
mobile/tests/anchors.sh "$work/anchors.ipa"
node mobile/tests/layout/browser.cjs "$work/layout.apk" "$work/anchors.ipa"
```

Android 样本保留 aapt2 生成的默认和 v1 两份布局，验证带有 ID 的版本、中文换行、按钮权重和点击。自定义 ViewGroup 内嵌两个 FrameLayout，使用 Scroller 和 computeScroll 双向翻页。浏览器分别检查初始页、切换和返回后只有当前页可操作。iOS 样本直接编译 UIKit 代码，检查修改顶部约束后标签在 390 × 844 窗口内的位置 (100, 67) 和尺寸 190 × 44。该用例可发现纯 Go 测试覆盖不到的 ObjC 符号和参数传递问题。

## Android 普通应用的补充验证

Android 离线应用首屏摸底阶段使用四个离线 APK。初始版本的四个进程均返回 0，但均有生命周期异常。补齐主题继承、菜单属性、Drawable 类型与边界、LayoutInflater 工厂、前台窗口归属和部分日期接口后，启动页不再覆盖后续页面。另一个问题发生在后台，Appendable 缺少按 UTF-16 区间追加文本的实现，序列化时丢掉了字段名。现已补上该重载，并在检查中加入后台线程和 Handler 的异常。

下表记录该阶段四个离线 APK 的基线。

| 应用类别 | 三轮 CLI 指令数中位数 | 峰值 RSS 中位数 | Chromium 实测与未通过项 |
| --- | ---: | ---: | --- |
| 日历 | 511,259 | 182 MiB | 菜单可见，月视图为空 |
| 时钟 | 336,617 | 297 MiB | 标签可见，多个分页同时显示，工具按钮缺图标 |
| 图库 | 409,488 | 223 MiB | 菜单可见，未验证真实媒体读取、缩略图和滚动 |
| 短信 | 175,819 | 173 MiB | 搜索输入框可见，仍出现错误提示，默认短信应用角色和会话读写未通过 |

以上四个应用均未计入完整业务通过。浏览器检查只验证指定文字或输入提示在屏幕上可见、中心点未被遮挡、启动日志无已知异常。它无法证明页面内容完整或功能正常。未识别的系统角色、缺失的自定义绘制和业务错误提示需要额外断言。

CLI 每轮新进程，禁用外网，启动后等待 500 ms，使用系统 time 记录进程最大常驻内存。测量期间有并行构建，样本量不足以估计 P95。图库修复前一次观测为 80,510,984 条指令和 448 MiB。采样定位到 ReferenceQueue.remove(1000) 立即返回导致的后台空转。现在等待时释放 VM 锁，显式入队、超时或 VM 关闭均可解除等待。尚未实现宿主垃圾回收触发的弱引用自动入队。栈跟踪只覆盖当前解释器可见的调用帧，内联帧、跨执行栈和源码行号仍不完整。

以下检查适用于标准 Android 视图。使用可信的本地样本和隔离网络的运行环境。CLI 需合并标准输出与错误输出，浏览器脚本拦截对外请求。将 APK、日志位置和预期界面文字作为参数传入。输入提示用 hint 替换 text。

```sh
./bin/wasmany-cli -app "$apk" -ui -wait 500 >"$log" 2>&1 &&
  python3 mobile/tests/check_android.py "$log"
node mobile/tests/android-screen.cjs "$apk" text "$expected"
```

## Android 自定义布局与滚动

自定义容器与视口裁剪阶段修正了三个会相互叠加的问题。XML 的 merge 子节点和单独加载的布局根节点需要使用实际父容器的参数类型。应用代码调用父类 onLayout 时需要继续布局内层宿主容器。应用随后调用子控件 layout 指定的坐标需要保留到浏览器。对于已有有效尺寸和偏移的多子项自定义布局，快照按滚动位置裁剪屏幕外子树，应用内仍持有所有预加载页。

| 应用类别 | 三轮 CLI 指令数中位数 | 峰值 RSS 中位数 | 可见节点数 | 结果与缺口 |
| --- | ---: | ---: | ---: | --- |
| 日历 | 2,177,528 | 189 MiB | 70 | 当前月 42 个日期格按 7 列排列，跨年翻页和返回已验证。文字来自可访问性描述，自绘样式和事件编辑仍未验证 |
| 时钟 | 515,809 | 169 MiB | 33 | 快照只保留当前分页和四个标签。时钟绘制、闹铃和计时仍未通过完整验证 |
| 图库 | 414,085 | 226 MiB | 17 | 未验证媒体读取和缩略图 |
| 短信 | 236,509 | 154 MiB | 21 | 搜索可见，业务错误提示仍在 |

使用同一日历和相同等待时间，单独关闭屏幕外裁剪，首屏由 70 个节点增至 168 个。将两份快照重新编码为紧凑 UTF-8 JSON，裁剪使大小从 40,542 字节降至 17,429 字节，减少约 57%。该对照不衡量实际帧率。此前月份为空，恢复布局后执行的指令明显增加，需继续分析预加载和重复测量。三轮均在并行构建期间运行，RSS 不宜用于判断小幅变化。

Scroller 和 OverScroller 的 startScroll 路径按经过时间插值。浏览器按待执行的 computeScroll、属性动画和帧回调追加动画帧。尚未覆盖自定义插值器、惯性滑动、回弹和触摸速度，也未验证所有单子项、重叠或零尺寸布局。

## AndroidX 列表与视图生命周期

RecyclerView 接入阶段使用 Android SDK 35 和 RecyclerView 1.3.2 构建一万行的测试 APK。应用内的 LinearLayoutManager、Adapter 和回收池运行原版 AndroidX 字节码。运行时负责传递滚动距离、测量和绘制，按签名区分 addView 的宽高与插入索引。布局中的临时分离保留窗口状态，永久移除调用离开窗口的回调。新增透明度、平移和动画开始、取消与结束事件，按帧处理延迟任务。

此前宽高参数丢失，1000 像素高的列表只显示 5 行。跳转时旧控件未移除，动画对象为空，随后出现重复分离异常。现在 CLI 分别跳转到第 5000 和 9999 项时得到 4991–5000 和 9990–9999，删除首项后得到 1–10。编号从 0 开始。浏览器测试包含滚轮、拖动、跳转、读取当前绑定位置、回到首行、删除和检查首行位置。

随后在 Gravity 与纵向 RelativeLayout 补齐阶段修正了普通应用回归中发现的两处布局问题。悬浮按钮原先覆盖短信搜索框。现在容器从 XML 生成自己的布局参数，Gravity.apply 使用控件尺寸、边距和布局方向计算位置。时钟应用的分页原先挤掉了底部标签。现在 RelativeLayout 能处理垂直方向的前向引用、顶部和底部对齐、居中以及上下相邻关系。时钟页面在 760 × 1448 的窗口内为标签保留了 178 像素。水平约束、基线和复杂冲突尚未覆盖。窗口挂载时创建和回收触摸取消事件的路径另有测试。

使用 Gradle 8.14.3 和本地 Android SDK，在浏览器脚本运行前启动本地服务。如已准备好 RecyclerView 及其依赖的 AAR、JAR，可在 Gradle 命令中添加 `--offline -PlocalLibs="$libs"`。本轮使用本地依赖目录构建，未测试在线下载。

```sh
gradle -p mobile/tests/recycler assembleDebug
node mobile/tests/layout/browser.cjs --recycler mobile/tests/recycler/build/outputs/apk/debug/ListTest-debug.apk
go test ./pkg/android/rt -run 'TemporaryDetach|ViewAnimation|Viewport'
```

优化版 Chromium 测试中，跳转往返后累计创建了 33 个行控件，绑定 49 次，回收 37 次。再连续滚动 20 次，绑定增至 80 次、回收增至 67 次，创建数保持 33。以上计数来自应用的 Adapter 回调，不代表进程总内存。

该路径只验证纵向固定行高和一次删除。多类型网格、可变高度、拖拽排序、惯性、复杂动画插值和无障碍焦点仍需独立验证。尚未测量真机持续滚动帧率。

## Android 原生 ListView

ListView 复用阶段支持 BaseAdapter、常用 ArrayAdapter 构造方式、数据变更通知和按类型复用行。每次重新绑定时生成新标识。浏览器从最近的列表行取出标识，运行时在同一把锁内检查标识并执行操作。这样即使控件编号相同，滚动前发出的点击和延迟输入也不会落到新行。普通控件仍可省略标识。

```sh
ANDROID_SDK_ROOT=/opt/android-sdk bash mobile/tests/listview/build.sh "$work/listview.apk"
node mobile/tests/layout/browser.cjs --listview "$work/listview.apk"
go test ./pkg/android/rt -run '^TestListView' -count=1
```

SDK 编译的 APK 有一万行，交替使用 TextView 和从 XML 加载的 LinearLayout，行高不同。首屏 8 行，点击第 1 项返回编号 10001。滚轮滚动后检查至少两个控件重新绑定，向已复用控件重放过期输入，再验证新行能点击。刷新后跳转到第 6000 项，点击返回编号 16000。后续边界收敛构建限制 setSelectionFromTop 的极端偏移。测试视口设为 200×100，传入最小和最大有符号 32 位整数时每次最多绑定 8 行。极端负偏移按锚点行高截断。尚未覆盖吸顶分组、列表头尾、完整多选、快速滚动条和嵌套滚动。

## AndroidX 约束布局

ConstraintLayout 首次接入阶段使用实际编译进 APK 的 ConstraintLayout 2.1.0 和约束求解器。原先 AndroidX 已进入 onMeasure，但新加入的子控件都报告无需布局，父容器没有收到 onViewAdded，导致 updateHierarchy 跳过建图。TypedArray 读取浮点数和尺寸时还会直接返回默认值。现在子控件会请求布局，父容器收到增删通知，方向和起止边距随布局参数解析，修改参数时重新执行父容器的 requestLayout。浏览器保留自定义容器声明的固定宽度。

测试包的容器为 300 × 240 dp，对应 825 × 660 个模拟设备像素。标题的水平偏移比例从 0.25 改为 0.75 后，左边界从 138 移至 413。横跨容器的文字在扣除两侧边距后宽 715，起始位置随方向从 44 变为 66。辅助线位于宽度的 40%，底部两项按 1∶2 分配宽度。切换到从右向左布局后，两项顺序反转。测试未覆盖按语言自动选择方向、复杂文本基线、嵌套自适应高度、MotionLayout 和所有约束组合。

```sh
gradle -p mobile/tests/constraints assembleDebug
apk=mobile/tests/constraints/build/outputs/apk/debug/Constraints-debug.apk
./bin/wasmany-cli -app "$apk" -ui -wait 500 -tap-text Move
node mobile/tests/layout/browser.cjs --constraints "$apk"
go test ./pkg/android/rt -run 'RelativeMargins|TypedArrayNumbers|LayoutSurface|SurfaceCallback' \
  -bench '^BenchmarkLayoutUnchanged$' -benchmem -benchtime=200ms -count=3
```

本轮通过 Gradle 8.14.3 的 --offline 和 -PlocalLibs 指向本地 AAR、JAR 目录。CLI 分别等待 100 ms 和 1500 ms，跟踪两次独立启动，每次只调用一次 ConstraintLayout.onMeasure，均执行 87,274 条 Dalvik 指令。交互触发重算后总计约 17 万条。四个开源应用通过离线 CLI 首屏检查，业务覆盖范围见前文。

无布局变化且没有待处理的绘图回调时，LayoutIfNeeded 跳过 VM 锁和协程编号查询。Go 微基准三轮中位数从约 5 μs、96 B、两次分配降到约 2 ns、零分配，只衡量提前返回路径。SurfaceHolder 与 TextureView 单测覆盖移除、重复注册和回调中更换监听器，不代表图形渲染性能。尚未验证真机 GPU 负载和完整的表面销毁重建流程。

### 真实页面的重复测量

仅检查空队列还会漏掉持续请求重新布局的应用。日历和时钟中的悬浮按钮每次测量都会调用 setPadding，之前即使四边没有变化也会再安排一次布局。重复测量收敛阶段改为按实际变化请求更新，同时支持从 XML 和 setPaddingRelative 设置随方向变化的内边距。

对照版本为 ConstraintLayout 初版接入与 setPadding 收敛优化构建。每组启动三个独立 CLI 进程，使用同一离线 APK 和参数 `-ui -wait 1500 -trace-filter ConstraintLayout`。统计日志中 ConstraintLayout.onMeasure 的调用次数和退出前 Dalvik 总指令数。时钟的后台回调存在波动。

| 应用类别 | 测量次数范围 | Dalvik 指令中位数 | 可见节点 |
| --- | ---: | ---: | ---: |
| 日历 | 31 → 2 | 3,584,897 → 2,245,788 | 70 |
| 时钟 | 65 → 7～9 | 5,130,768 → 2,253,658 | 33 |

三轮逐节点比对，标签类型、资源名、位置、视口、点击标记、文字和输入提示均相同。另用优化版 Wasm 在 Chromium 检查约束布局的实际元素边界和点击更新，以及真实日历的翻月操作。指令数下降只说明减少了这段时间内重复执行的代码，首次求解复杂约束的成本仍需单独测量。

## iOS 表格与滚动

iOS 固定行高表格阶段增加 UITableView 和 UITableViewController 的固定行高路径。数据源按分区报告行数，运行时只对可见区及上下各两行调用单元格创建方法。离开窗口的单元格按复用标识分类，再次取出时调用 prepareForReuse。浏览器在 Worker 返回之前合并滚动请求。点击携带显示时的 NSIndexPath，单元格已换行时忽略旧事件。

测试包是用 UIKit 编译的 ARM64 程序。两个分区共一万行，窗口高 240 点，行高 48 点。首屏请求 7 行，跳到第二分区后保留 9 行。检查选中行回调及其对外部标签的修改、重绘后保留滚动位置、跳到最后一行再回到第一行。Go 测试另覆盖空分区、单行滚动只更换一行、数据量缩小和数据源移除。

```sh
IOS_GUEST=table mobile/tests/anchors.sh "$work/table.ipa"
node mobile/tests/layout/browser.cjs --table "$work/table.ipa"
go test ./pkg/ios/frameworks -run TestTable -bench BenchmarkTableScroll -benchmem -benchtime=150ms -count=10
```

原生 Go 微基准十轮中位数约 574 ns，每次 0 次分配。测量的是预热后在两个相邻位置反复移动一行，使用 Go 注册的数据源。首次访问新行仍需创建索引对象，索引缓存随访问过的行数增长。该数字不含 ARM64 客户代码、快照序列化、Worker 传输或浏览器绘制。尚未验证真实商店应用的表格流程。分区标题、批量增删、滑动操作和完整的无障碍交互仍需覆盖。

### 代理指定行高

iOS 代理可变行高阶段支持 tableView:heightForRowAtIndexPath:。运行时在恢复 ARM64 调用现场之前读取 D0 中的浮点结果。未测量的行先使用 estimatedRowHeight 或默认行高，用稀疏树状数组累计实测值和估算值的差。远距离滚动时只测量目标窗口附近的行，修正前面行的高度后保持首个可见行的位置。滚至底部时从最后一行向前测量。重载数据、更换代理或改变宽度会清除测量缓存。

```sh
IOS_GUEST=variable bash mobile/tests/anchors.sh "$work/variable.ipa"
node mobile/tests/layout/browser.cjs --variable "$work/variable.ipa"
go test ./pkg/ios/frameworks -run TestTable -bench BenchmarkTable -benchmem -benchtime=200ms -count=3
```

一万行 SDK 应用交替返回 32 和 64 点，估算值为 44 点。首屏 240 点只创建 8 行。跳到第二分区时，前两行从估算的 88 点变为 96 点，Chromium 保留原滚动容器，偏移由 220032 修正为 220040。测试同时检查末行贴底、点击和返回。Go 回归另覆盖零高度、小数、主动跳转的三种对齐、移除代理和清空数据。

相邻行预热后往返三轮，每次约 1.14–1.78 µs，零分配，测试范围与上面的固定行高基准相同。测量结果和索引缓存会随访问的行数增长。显式关闭估算时，最多对 65536 行同步计算完整高度，超过时仍按需计算。每个窗口最多处理 2048 行。

### 按内容计算行高

iOS 自适应行高阶段支持 UITableViewAutomaticDimension，并将其设为表格默认行高。代理可为部分行返回自动高度，其他行仍按指定的非负值处理。运行时只为目标窗口配置单元格。先求出标签可用宽度，再按换行结果及 contentView 的上下约束推导行高。文本、字体、行数上限和约束变化会触发重新测量。复用时保留输入未变的约束结果，宽度变化时重新估算并尽量保留首个可见行。

```sh
IOS_GUEST=automatic bash mobile/tests/anchors.sh "$work/automatic.ipa"
node mobile/tests/layout/browser.cjs --automatic "$work/automatic.ipa"
go test ./pkg/ios/frameworks -run TestTable -bench BenchmarkTableAutomaticScroll -benchmem -benchtime=300ms -count=5
```

测试应用由 iOS SDK 编译，两个分区共一万行。高度为 240 点的窗口首屏请求 7 行，16 点字体加上下各 8 点边距，单行和三行分别高 36 和 76 点。跳到第二分区时，预取的前两行合计从估算的 100 点改为 112 点，滚动偏移从 250022 修正为 250034。浏览器检查了三行文字可完整显示、第二分区点击、末行贴底和返回首行。Go 测试另覆盖中文按宽度换行、可见文本修改、行数上限、跳转居中、关闭估算时混合自动和指定行高。

原生 Go 测试使用相同内容的复用单元格，在两个相邻位置之间滚动。每轮 300 ms，5 轮中位数约 2.25 µs，每次零堆分配。该结果只覆盖预热后的布局和复用，不含首次测量、客户程序的 ARM64 代码、快照或浏览器绘制。

文字宽度按字符类型估算，不能保证和系统字体排版一致。复杂嵌套、多个相互竞争的纵向约束链及富文本仍需覆盖。关闭估算时，自动行继续按需测量，整表高度会随滚动修正。测试仅验证运行时内的 SDK 示例，未在真机上验证。

## iOS 网格与横向滚动

iOS 网格视图阶段增加 UICollectionView、UICollectionViewController 和固定尺寸的 UICollectionViewFlowLayout。表格和网格共用复用池逻辑、滚动事件和点击校验。运行时按分区记录起点，按需计算单元格位置。每侧额外保留两行或两列，窗口最多容纳 2048 项。若单屏就超过该上限，仍可能显示不全。

```sh
IOS_GUEST=collection bash mobile/tests/anchors.sh "$work/collection.ipa"
node mobile/tests/layout/browser.cjs --collection "$work/collection.ipa"
go test ./pkg/ios/frameworks -run 'Test(Collection|Table)' -bench 'Benchmark(Collection|Table)Scroll' -benchmem
```

SDK 编译的 ARM64 应用有两个非空分区，各 5000 项，中间插入一个空分区。纵向每行 3 项，首屏创建 18 个自定义 Cell。跳到后一分区并点击第三项时，应用统计到 18 次 prepareForReuse。点击末项后切换为横向每列 4 项，验证内容宽度、跨分区点击、选中后滚动位置和返回起点。Go 测试另覆盖数据缩减、改变窗口尺寸和丢弃过期点击。

Go 数据源预热后在相邻两列间反复滚动，三轮每次约 1.38–2.04 µs，零分配。该结果不含首次索引分配、ARM64 执行和浏览器绘制。尚未验证商店应用的网格业务流程。后续已补充单轴自定义布局。区头区尾见下文补充视图阶段的验证，多选和批量动画仍待补齐。

### 代理逐项指定尺寸

iOS 网格逐项尺寸阶段支持从 ARM64 的 D0、D1 寄存器取得 CGSize。首次布局、重载和布局失效时计算每项尺寸并缓存行边界。行内按最大高度居中，横向布局按最大宽度居中。滚动时对行边界二分查找。首次开销和缓存占用随总项数增长。

```sh
bash mobile/tests/grid/check.sh "$work/variable-grid.ipa"
node mobile/tests/layout/browser.cjs --grid "$work/variable-grid.ipa"
go test ./pkg/ios/frameworks -run '^$' -bench BenchmarkCollectionVariableSizeScroll -benchmem -count 5 -cpu 1
```

SDK 应用有三个分区，分别为 5000、0、5000 项。首次调用尺寸代理一万次，创建 8 个 Cell。浏览器检查前 3 项的小数坐标、跨空分区点击和复用、点击末项切换方向、横向滚到末尾。纵向总高 421679，横向总宽 755006。单核 Go 基准预热后滚动 5 轮中位数约 1.17 µs，每步零堆分配，不含首次布局、ARM64 应用和浏览器开销。尚未支持自动估算尺寸和分区独立间距。

## 鸿蒙字节码、页面事件与列表

鸿蒙子组件生命周期阶段在导入的子组件中执行同名构造方法和首次 aboutToAppear。再次生成快照时，位置、元素编号和渲染方法一致的子组件复用原来的属性，并调用已有的 updateStateVars。支持部分状态对象、数组字面量、按下标读写，以及 ForEach 的数据、元素和索引回调。动态重排时按业务键保持组件身份、完整的属性监听和页面退出回调尚未验证。

浏览器将多击、长按和拖动传给 ABC 闭包。手势捕获保留在设备屏幕上，子树重绘时继续接收移动事件。等待 Worker 回应时，连续的位移更新只保留最新值。方向和距离参考 [OpenHarmony PanGesture 文档](https://gitee.com/openharmony/docs/blob/OpenHarmony-5.1.0-Release/en/application-dev/reference/apis-arkui/arkui-ts/ts-basic-gestures-pangesture.md)。指针数可配置，尚未在多点触屏上验证。复杂手势竞争和完整事件字段仍待补齐。

以下命令构造五份只含 ABC 字节码的 HAP 和一份含 ARM64 动态库的 HAP，使用上文的本地服务器和 Playwright。第六份需要 Clang、ld.lld 和 Node 的 N-API 头文件，默认从 /usr/include/node 读取，也可通过 NODE_INCLUDE 指定。它们覆盖指定指令和界面行为，不能替代真实 SDK 应用验收。

```sh
work=$(mktemp -d)
WASMANY_GESTURE_HAP="$work/gesture.hap" WASMANY_LIST_HAP="$work/list.hap" \
  WASMANY_MODULE_HAP="$work/module.hap" WASMANY_ROUTE_HAP="$work/route.hap" \
  WASMANY_IME_HAP="$work/ime.hap" go test -count=1 -run 'TestCompiled(Gestures|List|Modules|Route|InputMethod)$' ./pkg/harmony
bash mobile/tests/napi/build.sh "$work"
node mobile/tests/forms.cjs "$work/gesture.hap" "$work/list.hap" "$work/module.hap" "$work/route.hap" "$work/ime.hap" "$work/native.hap"
go test -run '^$' -bench '(ForEach500|ModuleImport|NativeCall)' -benchmem -benchtime=250ms -count=3 ./pkg/harmony
```

优化版 Wasm 在 Chromium 中通过表单切页、拖动至 30 像素后重绘、继续拖动到 95 像素、松手和轻触归零。列表检查 500 行、首尾文字和滚动后末行的命中位置。两次从选择文件到末行检查结束约为 955 ms 和 392 ms，包含应用启动和测试工具开销，前一次与打包并行。此列表一次生成全部行，仍需虚拟化和持续滚动测试。

原生 Go 生成 500 行的基准中，缓存循环中重复使用的符号、预分配子节点并减少字符串拆分后，每次耗时从 284–290 µs 降到 182–193 µs，分配从约 370 KB、4810 次降到约 226 KB、2301 次。该基准不含 JSON、Worker 和 DOM。

### 普通模块与类

鸿蒙模块初始化阶段开始执行按需导入的普通模块入口 func_main_0。模块变量、导入解析结果和初始化失败记录按运行实例隔离。支持部分默认和具名导出、命名空间读取、延迟导入、静态及实例方法、父类构造和方法装饰器。集合操作覆盖部分数组回调和 Map、HashMap、List 方法。调用深度上限从 8 调整到 32，每次执行仍限制在 8192 条指令内。调用链超限、未知指令和显式抛错分别报告。

双模块 HAP 在构造页面时通过延迟导入调用计数器类的静态方法。点击两次后通过宽索引导入访问同一模块，依次检查 41、42、43。优化版 Wasm 在 Chromium 连续两轮通过上述点击流程。Go 测试另覆盖两个运行实例共享解析结果时的状态隔离、失败模块重复读取、未初始化的循环引用、父类方法、参数转发和对象键。

三轮 Go 基准中，预热后的模块读取约 23 ns，零分配，不含首次解析和初始化。增加函数属性后，500 行 ForEach 的每次分配一度升至约 242 KB。整数和浮点值改用同一存储位置后回到约 226 KB、2301 次，耗时约 178–182 µs。

鸿蒙 Stage 入口生命周期阶段根据清单的 mainElement 和 srcEntry 查找 Stage 入口，执行默认导出类的构造、onCreate、onWindowStageCreate 和 onForeground。第四份 HAP 在清单中把 Other 排在 Index 前面，实际通过 WindowStage.loadContent 打开 Index。测试检查 await 恢复后生命周期顺序、路由工厂、访问器和 aboutToAppear。Chromium 验证计数从 71 依次变为 72 和 73。另有单元测试覆盖元数据隔离、应用和页面存储、异步返回值及 UTF-16 索引。

### 输入法、异步调用与原生模块

鸿蒙 Want 与异步容器补齐阶段将冷启动的 Want 同时交给 onCreate、launchWant 和 lastRequestWant。补充了 ArrayList 的基本读写、Set 去重与顺序遍历、Promise 构造、resolve、reject、then、catch 和链式返回。仅 await 暂停时保存寄存器。未完成的外部 Promise 仍会报告诊断，尚未实现完整的异常处理、后台切换和页面销毁。

第五份 HAP 通过 [OpenHarmony 输入法接口](https://github.com/openharmony/interface_sdk-js/blob/master/api/@ohos.inputMethod.d.ts) 获取控制器，连接自绘编辑器，订阅插入和左右删除。浏览器提供独立输入框，保留焦点和组词过程，组词结束才发送文本。优化版 Wasm 在 Chromium 通过中文组词、Emoji、删除和连续按键测试，Go 测试另查回调、取消订阅、重复订阅、重连和实例隔离。尚未处理光标定位、选区同步、密码输入配置和原生软键盘布局。

两份外部 HAP 均执行清单指定的入口，仍停在 inspector，不能计作成功启动。

- Web 引擎样本的 libadapter.so 是 132 字节的 Git LFS 指针，包中没有实际二进制文件。需要完整的样本才能验证原生初始化。
- Flutter 样本通过输入法控制器和启动参数读取，在预加载字体时请求 libflutter.so。包内有 ARM64 ELF 文件，readelf 检出 43 个未定义的 napi_ 符号，另依赖窗口、绘制和图形库。鸿蒙 ELF 动态库加载器实际解析依赖表后在 libnative_window.so 停止。窗口、绘图和 Flutter 引擎所需的其余接口均未验证。

### ARM64 原生模块

鸿蒙原生 N-API 加载阶段支持从包内 libs/arm64-v8a 加载部分自包含动态库。ELF 程序头解析与 Android 共用，执行使用已有的 ARM64 解释器。解析 PT_DYNAMIC、常用 RELA 重定位和初始化函数后，执行原生构造器，通过 napi_module_register 注册模块。N-API 负责 ArkTS 与原生代码间的参数、返回值和回调传递。缺少依赖、必需符号或未支持的重定位时，加载器在执行构造器前返回诊断。

每个运行实例按需加载，最多 8 个模块，映像合计上限 64 MiB。单个模块使用独立的 2 MiB 堆和 2 MiB 栈。仅允许已实现的函数，系统调用会中止执行。模块在同一运行实例内复用，临时值随调用结束释放，显式强引用保留到删除或实例结束。尚未覆盖弱引用、完整异常传播、异步任务、TypedArray、跨库链接、线程和完整图形接口。

第六份测试 HAP 使用手工构造的 ABC 页面，原生库由 Clang 交叉编译，启用栈保护。优化版 Wasm 在 Chromium 中通过计数器测试。构造页面时调用 C 计数器，点击按钮两次，依次显示 41、43、45。Go 测试另检查两个实例的静态变量隔离、含零字节与多字节字符的 UTF-8 字符串、浮点参数、嵌套数组、强引用、C 调回 ArkTS、嵌套原生调用、异常诊断和加载边界。未安装工具链时 Go 测试可跳过，显式运行 build.sh 要求编译和执行均成功。

本机运行 BenchmarkNativeCall，每轮 400 ms，5 轮中位数约 394 ns，每次调用零堆分配。该基准测量已加载的 ARM64 计数器函数，包括参数读取、整数转换和返回值，不含 ELF 装载、页面解释、Worker 通信和绘制。

### ARM64 离屏绘图

鸿蒙原生绘图阶段接入 libnative_drawing.so 的部分位图、画布、画刷和矩形接口。支持 RGBA8888 与 BGRA8888，每张位图最多 16 MiB，位图像素和 ELF 映像合计每应用最多 64 MiB。每个模块最多 512 个绘图对象，单次调用按像素字节数限制绘图工作量。未知依赖与符号仍会报告错误。

```sh
bash mobile/tests/drawing/build.sh "$work/drawing"
node mobile/tests/forms.cjs "$work/gesture.hap" "$work/list.hap" "$work/module.hap" "$work/route.hap" "$work/ime.hap" "$work/native.hap" "$work/drawing/drawing.hap"
```

第七个测试 HAP 使用手工构造的 ABC 页面。真实 ARM64 C 模块创建 96×72 位图并画两个矩形，读取像素后自行编码 PNG，交给 ArkUI Image。浏览器解码后核对背景、实色、抗锯齿、半透明叠色和右侧裁剪的五个像素。构建脚本可用 DRAWING_INCLUDE 指定 OpenHarmony 绘图头文件目录。未接通 PixelMap、XComponent、GPU 和通用路径绘制。

### HAP 加载性能

当可用的未压缩条目超过包大小的一半时，运行时直接引用这些条目的字节，检查边界、长度和 CRC32。调用方需保持包和 Files 内容只读。压缩条目仍通过 ZIP 解压读取。

对同一份约 46 MiB 的 Flutter HAP，以相同代码分别关闭和开启直接引用，交替离线运行 CLI 各 5 次，逐次比较输出一致。用 GNU time 记录进程峰值常驻内存和耗时，中位数从 150656 KiB 降至 60800 KiB，从 90 ms 降至 40 ms。两组均在同一个原生模块请求处停止。数据仅覆盖 CLI 加载至该处，不能外推浏览器首屏或业务运行性能。

### 启动快照与多应用回归

前端快照去重与语言切换重绘收敛阶段修正启动阶段的两次重复绘制。Worker 先通过 onUIUpdate 发出界面快照，再返回启动请求的结果。若两份数据相同，浏览器保留第一次绘制的节点。启动后更新窗口标题和按钮文字也曾触发应用重绘。现在仅在切换语言时随标签更新重绘应用。鸿蒙浏览器测试只记录表单首次提交的时间，避免随后打开的计数器应用覆盖计时起点。

列表局部更新阶段修复滚动期间的另一种重复绘制。iOS 定时器可能先于滚动响应推送同一份界面。两条路径现在共用局部更新逻辑，只有列表内容、长度和偏移发生变化时保留容器。动态行高测试在节点首次出现时记录对象，检查启动完成和滚动后仍使用该节点。测试主动把推送安排在滚动响应之前，连续三轮通过。空闲时生成快照的问题另见下节。

### iOS 定时器与空闲开销

iOS 定时器到期调度阶段修正了 NSTimer 与延迟队列的执行时间。过去每 30 ms 处理事件时都会触发全部不超过 10 秒的有效定时器，超过 10 秒的定时器始终没有执行。现在按到期时间处理，错过多个周期的重复定时器只触发一次并保留原来的节奏。dispatch_after 和 performSelector 延迟调用也按到期时间出队。CLI 的 -wait 期间会驱动 iOS 事件循环。

用同一个万行动态行高 IPA，在 Chromium 里等首屏加载完成后静置 600 ms，统计 Worker 发来的 ui 消息。修改前为 20 次，修改后为 0 次。Go 单测在没有线程工作、到期定时器和队列任务时测得每轮 0 次分配。这组数据不包括浏览器每两秒主动请求的快照，也不代表有活跃线程或动画时的开销。Worker 仍每 30 ms 检查一次任务。尚未实现不同 RunLoop 模式的独立调度。

新测试用 iOS SDK 编译 ARM64 程序，分别由 500 ms 的 NSTimer 和 750 ms 的 dispatch_after 修改两个标签。CLI 在等待 0 ms 和 1000 ms 时分别检查初始与最终文字。Chromium 测试关闭宿主两秒轮询，确认回调可以主动更新界面。前一节的 --variable 用例同时检查空闲消息数和后续滚动。

```sh
IOS_GUEST=timers bash mobile/tests/anchors.sh "$work/timers.ipa"
node mobile/tests/layout/browser.cjs --timers "$work/timers.ipa"
go test ./pkg/ios/frameworks ./pkg/ios/objc -run 'Timer|DispatchDeadlines'
```

## 已安装应用的偏好保存与恢复

实例级偏好持久化阶段为三个运行时增加安装实例级的偏好存储。宿主通过 IndexedDB 保存安装目录中的 data/preferences.json。改名时数据随目录移动，同一个包的克隆使用独立目录。来宾应用只能传递偏好名称、键和值，不能通过偏好名指定路径。普通重启会等待宿主收到的写入完成。卸载后忽略旧实例发来的写入。

| 平台 | 已覆盖的路径 | 边界 |
| --- | --- | --- |
| Android | SharedPreferences 按文件名隔离。编辑器在 apply 或 commit 后才发布修改，支持 clear、remove、字符串、集合、布尔、整数、长整数和浮点数 | 不读取已有 Android XML 偏好文件。未覆盖所有自定义 Set 类型和偏好变更监听器 |
| iOS | 标准 NSUserDefaults 保存字符串、数字、日期、二进制数据及嵌套数组和字典，注册默认值只在本次运行中生效 | 未验证独立 suite、共享应用组和 iCloud |
| 鸿蒙 | ABC 的 PersistentStorage.persistProp 和 deleteProp 处理字符串、布尔和数字，AppStorage 及双向链接可更新已注册的值 | 尚未覆盖复杂对象、持久化 API 的全部版本与系统偏好服务 |

复现时先启动本地服务器，使用上文相同的 SDK 和 Playwright 环境。Android 和 iOS 分别编译启动计数程序，鸿蒙由 Go 测试生成 ABC 字节码。

```sh
ANDROID_GUEST=preferences bash mobile/tests/layout/build.sh "$work/prefs.apk"
IOS_GUEST=preferences bash mobile/tests/anchors.sh "$work/prefs.ipa"
WASMANY_PREFS_HAP="$work/prefs.hap" go test -count=1 -run TestCompiledPreferences ./pkg/harmony
node mobile/tests/preferences/browser.cjs "$work/prefs.apk" "$work/prefs.ipa" "$work/prefs.hap"
```

偏好持久化阶段的优化版 Wasm 在 Chromium 通过三端验证。浏览器测试先检查首屏计数 1，立即重启后检查 2，克隆从 1 开始。改名并重新加载页面后，原应用显示 3。卸载后模拟迟到写入，再安装同一个包显示 1，原克隆继续显示 2。测试还覆盖从安装列表首次打开鸿蒙应用时的界面渲染。

这条链路仅覆盖安装应用的偏好数据。CLI 没有自动跨进程保存，临时启动的应用没有安装目录。持久化异步进行，commit 或 synchronize 返回时不能保证 IndexedDB 已落盘。尚未验证强制结束浏览器、多标签页同时编辑、SQLite 和任意沙箱文件的跨重启恢复。偏好文件没有加密，不能用来代替系统密钥存储。

真实应用回归中，日历有一次等待 500 ms 后少了切换视图菜单。对照重复测量收敛版与偏好持久化版，交替各跑 5 次、同样等待 500 ms，菜单均出现。新版另跑 3 次等待 700 ms 也均出现。暂未确认原因，尚不能保证首屏菜单每次都在固定时间内就绪。

## 一万项列表的浏览器滚动开销

列表滚动基准版优化 Wasm 在本机 Chromium 中加载前述 APK 和 IPA。关闭定时刷新，预热 5 次后各采集 50 次。Android 在起点和向下 750 像素之间往返，iOS 在起点和跨分区位置 210855 之间往返。每次检查返回的 JSON 是否符合目标窗口。两端的移动距离和行内容不同，数据仅用于各自后续回归。

```sh
node mobile/tests/layout/browser.cjs --scroll-perf "$work/listview.apk" "$work/variable-grid.ipa"
```

| 应用 | Worker 往返中位数 | P95 | 快照字节数 |
| --- | ---: | ---: | ---: |
| Android ListView | 1.2 ms | 2.1 ms | 3199–3217 |
| iOS UICollectionView | 1.1 ms | 2.2 ms | 3815–5111 |

计时包含 Worker 消息、应用回调、滚动布局和快照返回，不含 DOM 更新、绘制及首次加载。浏览器负载会影响结果。此轮 APK 通过 v2、v3 签名检查，IPA 未签名。两个包内的 9 份 Wasm 压缩资源和版本文件均与浏览器构建一致。尚未验证真机帧率。

## 从列表到详情，再保存并重新打开

三端统一任务应用验收阶段在三端使用同一个操作流程。先安装应用，从 1000 条任务中跳转至第 500 项附近。打开第 501 项，修改草稿并返回，检查原文和位置。再次打开，清空文本框、连续输入并在最后一个字符后立即保存。要求名称已更新，列表仍停在原位置。等偏好文件写入后重新加载浏览器页面，从安装列表启动应用，再次进入详情并检查新名称。对列表项额外检查控件中心点能否命中，防止控件在屏幕外但被自动化工具滚入视口后误判为通过。

```sh
mkdir -p "$work/tasks"
bash mobile/tests/tasks/android/build.sh "$work/tasks/tasks.apk"
bash mobile/tests/tasks/ios/build.sh "$work/tasks/tasks.ipa"
bash mobile/tests/tasks/harmony/build.sh "$work/tasks"
WASMANY_TASKS_APK="$work/tasks/tasks.apk" WASMANY_TASKS_IPA="$work/tasks/tasks.ipa" \
  WASMANY_TASKS_HAP="$work/tasks/tasks.hap" go test -count=1 ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony \
  -run 'TestAndroidTasksAPK|TestSDKTaskEditor|TestCompiledTasks'
WASMANY_NAV_PERF=1 WASMANY_SHOTS="$work/tasks" node mobile/tests/tasks/browser.cjs \
  "$work/tasks/tasks.apk" "$work/tasks/tasks.ipa" "$work/tasks/tasks.hap"
```

- Android 用 SDK 构建 APK。ListView 按稳定 ID 保留首行和行内偏移，测试头插、删除和不改数据直接返回。重新寻找锚点最多检查 64 个相邻位置，并设 8 ms 查询预算。单次应用回调仍可能超时，超出搜索范围不能保证找到原项。原生 Activity 栈恢复已有页面，另测显式启动子页面并在恢复前接收结果。尚未覆盖完整的任务栈标志和进程重建。
- iOS 用 UIKit SDK 编译 ARM64 程序。UINavigationController 切换可见控制器，UITextField 支持焦点、UTF-16 替换范围、输入代理和编辑事件。详情页包含两层约束，按回车收起编辑，再聚焦并保存。窗口返回按钮只处理根导航栈，尚不覆盖自定义转场、富文本和完整输入法代理协议。
- 鸿蒙测试包使用手工生成的 Panda ABC。支持部分页面生命周期、路由参数、返回拦截和持久化对象。使用 Scroller 的测试列表按每行 48 像素布局，最多构建 28 行。浏览器验证从中间滚到末尾再恢复带 5 像素偏移的位置，容器保持挂载。返回时先提交输入并执行 onBackPress，页面可拦截并保留草稿。读取已有快照复用本次渲染的事件编号。测试覆盖固定高度列表，尚未验证复杂 ArkTS 商店应用的生命周期、可变行高和原生窗口。

### 三端页面切换实测

在本机 Chromium 使用三端任务应用验收阶段的优化版 Wasm。预热 3 次后连续打开第 501 项并返回 20 次。每次从浏览器触发点击计时到新页面的目标控件进入 DOM，包含 Worker 往返、应用代码、快照和 DOM 更新，不包含最后的屏幕绘制。两侧分别报告中位数和 P95。

| 平台 | 打开详情 ms | 返回列表 ms | 列表 / 详情快照字节 | 循环前后 Wasm 线性内存容量 |
| --- | ---: | ---: | ---: | ---: |
| Android | 1.20 / 2.40 | 1.55 / 3.00 | 2617 / 564 | 176 → 176 MiB |
| iOS | 2.20 / 3.70 | 2.40 / 4.30 | 7096 / 1194 | 164 → 164 MiB |
| 鸿蒙 | 1.55 / 4.20 | 4.15 / 6.90 | 4352 / 777 | 20 → 20 MiB |

容量包含未使用的空间。两次读取相同只能证明循环中没有扩大线性内存，不能证明对象全部释放。该版本即使是纯 Java 应用也会创建 ELF/JNI 运行时。它和 iOS 默认均在初始化时分配 128 MiB 客户堆及 16 MiB 栈。下文给出改为按需分配后的对照结果。

### 默认短信应用请求

Activity.finish 与角色权限补齐阶段修正 Activity.finish 后，先前的短信样本暴露出角色检查失败时退出页面的问题。现在解析清单中一组过滤器下的多个 action，区分角色是否可用、应用是否满足条件及用户是否已同意。在不同的离线浏览器实例中分别验证允许和拒绝。允许后会话列表完成加载并显示空状态，拒绝时应用未取得角色。查询黑名单需要沙箱内的相应授权，返回带列定义的空游标。未接入宿主机数据，也没有验证真实短信收发、附件或会话同步。

```sh
node mobile/tests/android-screen.cjs "$sms" sms-allow-hint Search "$sms" sms-deny-hint Search
```

设置 WASMANY_SMS_READY 可额外断言授权后空列表的提示文本。当前角色只在本次应用运行实例中有效。

## 多实例、按需加载与大列表

同一安装目录的并发启动共用一次包读取和一个 Worker。关闭或重启窗口时中止旧下载，忽略已经发起的本地文件读取结果。先前两种问题均已在旧版重现，连续打开会产生两个实例，关闭后才读完的文件会留下一个 Worker 和一个待处理请求。测试还会依次关闭三个正在运行的窗口，等待各自的 Worker 退出，检查剩余实例的列表位置。

- Android 首次加载 ELF 时才创建 ARM64 机器。此前创建的 Java 直接缓冲区仍可供原生代码读写。用 SDK 和 NDK 构建测试包，先调用缺失的 JNI 方法，检查原生机器仍未启动，再载入库并通过 JNI_OnLoad 注册方法，验证计算结果 42 和缓冲区回写值 43。分别测试完整包、主包运行后只补装原生库分包，以及再次同时导入主包和分包。后两种操作会重新启动应用，未保存的页面状态可能丢失。
- iOS 和 Android 的 64 位运行时按 4 MiB 分段分配原有 128 MiB 堆。大块和超出该范围的分配走独立映射。用 iOS SDK 编译的测试程序同时持有 280 块 512 KiB 内存，检查初始零值、写入首尾、扩容部分块、复读并释放。在 Go、C++ 解释器和动态翻译模式下分别检查。动态翻译模式额外断言 iOS 确实执行过编译后的代码。短小的 Android 原生方法只触发了解释器。
- 鸿蒙用手工生成的 Panda ABC 验证 LazyForEach 直接放在固定行高的 List 下。测试数据源有 20000 行，浏览器检查交换前两项、跳到第 16000 项和末尾、回到顶部、隐藏和重新显示并再次交换。每次最多挂载 28 项，跳转时保留原滚动容器。该样例不覆盖任意嵌套列表和可变行高。

复用上面的三个任务包，在启动本地服务后执行以下命令。设置 ANDROID_SDK_ROOT，安装对应的 NDK 和 iOS SDK，并确保 Node 可以加载 Playwright。

```sh
mkdir -p "$work/memory"
IOS_GUEST=heap bash mobile/tests/anchors.sh "$work/memory/heap.ipa"
bash mobile/tests/lazyjni/build.sh "$work/memory/lazy.apk" "$work/memory/splits"
bash mobile/tests/arklists/build.sh "$work/memory"
node mobile/tests/memory/browser.cjs "$work/tasks/tasks.apk" "$work/tasks/tasks.ipa" "$work/tasks/tasks.hap"
node mobile/tests/memory/native.cjs "$work/memory/heap.ipa" "$work/memory/lazy.apk" "$work/memory/splits/base.apk"
node mobile/tests/memory/ark.cjs "$work/memory/arklists.hap"
```

### 鸿蒙列表执行开销

复用同一个 1000 行任务 HAP，原生 Go 使用一个逻辑处理器，每组 5 次取中位数。连续滚动时，窗口仍覆盖可见行就复用之前的结果。跨窗口跳转时重建行，解释器复用同步调用的寄存器空间。浏览器另行验证连续滚动 4 行后首行 DOM 节点仍保持挂载。下表只测原生 Go 处理列表事件和导出界面的开销，不含浏览器通信与绘制。

| 操作 | 每次耗时 | 每次分配字节 | 每次分配次数 |
| --- | ---: | ---: | ---: |
| 连续滚动 | 145.2 → 17.5 μs | 625606 → 21210 | 844 → 139 |
| 跨窗口跳转 | 144.9 → 83.2 μs | 625609 → 99574 | 846 → 676 |

```sh
WASMANY_TASKS_HAP="$work/tasks/tasks.hap" go test ./pkg/harmony -run '^$' -bench '^BenchmarkArkListScroll1000$' -benchmem -cpu=1 -count=5
```

### 堆内存开销与边界

原生 Go 单核运行，创建 64 位地址空间的总分配量从 153158352 B 降到 23135232 B，约少 124 MiB。首段 64 位写入再读回从 2.15 变为 2.13 ns，第二段从 2.11 增至 5.11 ns。两处都没有堆分配。访问后续段增加了定位成本，原生 CPU 首次映射新堆段还需等待当前批次的指令执行结束。已分配的堆段在本次实例中保留，释放小块供后续复用，不能据此推断大应用的峰值内存会下降。

JNI 初始化前的 Java 直接缓冲区与 DEX 元数据共享按需分配的存储区。原生回归先分配 1000 个小缓冲区，只需两个映射区，再加载 ARM64 库并验证 JNI 读写。ARM64 加速器为后续堆段单独保留 31 个槽位，原有的 256 个普通映射槽仍有上限。跨段测试覆盖 2、4、8 字节读写，以及一侧未映射时不得部分写入。

### 实际 Android 应用的首屏

本机 Chromium 离线加载同一批 APK，每个应用单独开页，在页面目标控件出现并等待 800 ms 后读取 Worker 的 Wasm 线性内存容量。用 WASMANY_SCREEN_MEMORY=1 运行 mobile/tests/android-screen.cjs 可输出数据。每个场景各测一次，内存增长以页为单位，受运行时回收时机影响。新版四个样本在采样时均未初始化 ARM64 机器。表中数据不含浏览器自身、渲染和 GPU 的内存。

| 场景 | 分段前基线 | 按需分段后 |
| --- | ---: | ---: |
| 日历 | 316.25 MiB | 172 MiB |
| 时钟 | 356 MiB | 184 MiB |
| 图库 | 404.5 MiB | 232 MiB |
| 短信，允许和拒绝各测一次 | 均为 304 MiB | 均为 148 MiB |

### 三端并开与交互

每轮新开 Chromium，依次打开 Android、iOS 和鸿蒙任务应用，保持三个 Worker 同时运行。启动从创建实例开始计时，到启动完成并在 DOM 中找到首项为止，不计文件读取和最终屏幕绘制。对照组使用分段前基线的 Wasm 和修复窗口关闭问题后的网页启动代码。两组各运行 5 轮，线性内存合计分别稳定在 360 MiB 和 88 MiB，减少 75.6%。启动时间列为中位数和 P95，样本较少，P95 即最大观测值。运行顺序固定，后两个应用可能复用浏览器缓存。

| 平台 | 线性内存 | 对照启动 ms | 按需分段后启动 ms |
| --- | ---: | ---: | ---: |
| Android | 176 → 28 MiB | 800.8 / 1006.8 | 769.9 / 847.5 |
| iOS | 164 → 40 MiB | 382.3 / 408.4 | 355.3 / 373.2 |
| 鸿蒙 | 20 → 20 MiB | 409.4 / 442.6 | 403.4 / 404.3 |

按前述方法单独复测每端 20 次详情页往返，三端线性内存容量均保持不变。下表同样为中位数和 P95。iOS 返回的中位数较上轮增加 0.15 ms，Android 打开的 P95 增加 0.5 ms，仍需更多轮次判断稳定性。

| 平台 | 打开 ms | 返回 ms |
| --- | ---: | ---: |
| Android | 1.15 / 2.90 | 1.30 / 2.80 |
| iOS | 2.15 / 3.90 | 2.55 / 4.60 |
| 鸿蒙 | 1.25 / 3.90 | 3.80 / 5.40 |

## 前后台切换与复杂列表

### 窗口和页面生命周期

浏览器按实例合并窗口最小化和标签页隐藏两种状态，按顺序通知 Worker。窗口被其他应用遮挡时仍可运行。进入后台会停止该窗口的显示同步请求、网页端定时轮询和 iOS 的 30 ms 定时器轮询。恢复时检查逾期任务并刷新界面。单独验证了隐藏 950 ms 时，原定 500 ms 和 750 ms 的两个回调都没有提前更新界面，恢复后两者都能运行。Android 原生 I/O 和 WebView 内部任务没有统一暂停。

- Android 仅通知栈顶 Activity。最小化时依次暂停和停止，恢复时调用 onRestart、onStart、onResume 和 onPostResume。在后台结束子页面时，等恢复后再启动父页面。冷启动和二级页面共用启动逻辑，首次 onStart 后调用 onPostCreate，恢复不重复调用。
- iOS 区分应用代理和场景代理。用 UIApplicationMain 运行任务应用，检查进入后台和激活时的 applicationState。单场景测试另外核对场景代理和两组通知的先后顺序。尚未覆盖多个场景同时切换。
- 鸿蒙隐藏前提交未保存的表单输入。页面先接收 onPageHide，随后 Ability 接收 onBackground。恢复先通知 Ability，再通知页面。手工生成的 ABC 样例另测条件组件移除和重建、参数变化、按行键重排和详情页退栈。组件移除后清理订阅，旧事件不能访问已删除的组件。相同参数下重复导出快照，不再触发 3 次多余的 updateStateVars 调用。

三端任务应用都在第 501 项填入未保存的草稿，连续最小化两次再恢复两次，检查只收到一对状态通知，草稿仍在。返回列表后检查草稿未写入，再编辑、保存并从安装目录重开。另测连续四轮快速切换后，其他窗口没有跟随进入后台。以上覆盖当前进程内的窗口恢复与已保存偏好的重开，尚未覆盖进程终止后的完整界面状态恢复。

### Android 嵌套滚动

用 SDK 编译同一个界面，分别使用系统 ScrollView 和 AndroidX Core 1.13.1 的 NestedScrollView。里面有一个可独立滚动的 ListView 和 120 个普通文本项。原版本把全部 123 个子节点发给浏览器，当前样例每次只输出约 4 至 6 个。内层还剩 75 像素时滚动 220 像素，外层只移动 145 像素。浏览器实际滚轮测试会点击第 39 项，进入详情后返回，检查内外两层的位置，再滚到最末端。带内边距的部分可见控件按裁剪范围显示，移出视口后不能再接收旧点击。仍需验证多轴手势、复杂 CoordinatorLayout 和折叠工具栏。

### iOS 集合视图按内容测量

用 SDK 构建两列共一万项的 UICollectionView，中间有一个空分区。首屏创建并拟合 12 个单元格，支持约束计算和应用自行实现 preferredLayoutAttributesFittingAttributes:。浏览器逐项检查首四格的坐标和高度，点第一项使文字扩为四行，高度从 36 更新到 96 点。跨分区跳转后点击复用的格子，再滚到底部并选中最后一格。普通布局仅修正已测量的行。应用自行修改横向占用宽度时，需要重新估计换行位置，仍按需创建单元格。尚未覆盖全自定义布局和任意嵌套约束。

### 复现

重新编译上述三个任务包，使用本地服务和 Playwright。Android 构建需要 Android SDK，若 Gradle 缓存没有对应依赖，则设置 ANDROIDX_CORE_AAR 指向已有的 AAR。iOS 构建使用本地 SDK 和 ld64.lld。

```sh
bash mobile/tests/nested/build.sh "$work/nested.apk"
bash mobile/tests/selfsizing/build.sh "$work/selfsizing.ipa"
bash mobile/tests/arklife/build.sh "$work"
IOS_GUEST=timers bash mobile/tests/anchors.sh "$work/timers.ipa"
WASMANY_NESTED_APK="$work/nested.apk" WASMANY_SELFSIZING_IPA="$work/selfsizing.ipa" \
  WASMANY_ARKLIFE_HAP="$work/arklife.hap" go test -count=1 ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
node mobile/tests/layout/browser.cjs --nested "$work/nested.apk"
node mobile/tests/layout/browser.cjs --selfsizing "$work/selfsizing.ipa"
node mobile/tests/layout/browser.cjs --suspend "$work/timers.ipa"
node mobile/tests/memory/ark.cjs "$work/arklife.hap" --lifecycle
WASMANY_NAV_PERF=1 node mobile/tests/tasks/browser.cjs "$work/tasks/tasks.apk" "$work/tasks/tasks.ipa" "$work/tasks/tasks.hap"
```

### 前后台与列表性能复测

使用多页导航与偏好落盘加固后的优化版 Wasm，在浏览器任务列表预热 3 轮后测 20 轮。计时从点击到目标 DOM 出现，不含绘制。三端同时打开时，连续 3 次测得 Worker 的 Wasm 线性内存合计 88 MiB，与上一轮一致。这个值不含浏览器进程和 JS 堆。

| 平台 | 打开详情中位数 / P95（ms） | 返回列表中位数 / P95（ms） | 线性内存（MiB） |
| --- | --- | --- | --- |
| Android | 1.20 / 2.30 | 1.30 / 2.20 | 28 |
| iOS | 1.80 / 4.70 | 2.50 / 3.70 | 40 |
| 鸿蒙 | 1.05 / 3.70 | 3.15 / 6.10 | 20 |

相比按需分段版本，iOS 打开详情和鸿蒙返回列表的 P95 分别增加 0.8 和 0.7 ms。样本量小，需重复测量才能判断是否持续变慢。随后的界面样式校对构建仅修改按钮样式和浏览器断言，重新打包后验证了按钮可读性和两个安装包内的资源。

原生 Go 基准固定单核运行 5 次，取中位数。测试期间还有浏览器任务，耗时仅供参考。各平台测试的操作不同。

- Android 滚动并生成快照，120 行耗时 49.231 µs，2400 行耗时 109.523 µs，每次均分配 162 次，约 12.7 KB。行数增加仍会影响耗时。
- iOS 集合视图在尺寸缓存预热后滚动耗时 2.579 µs，每次分配 0 字节。
- 鸿蒙静态页面导出快照耗时 50.154 µs，未重复执行更新动作，每次仍分配 99,004 字节，共 313 次。

```sh
WASMANY_ARKLIFE_HAP="$work/arklife.hap" taskset -c 3 go test -p=1 -cpu=1 -run '^$' \
  -bench '^(BenchmarkAndroidScrollViewSnapshot|BenchmarkCollectionFittingWarmScroll|BenchmarkArkLifecycleSnapshot)$' \
  -count=5 -benchtime=350ms -benchmem ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
```

## 线程回收、页面重建与跨容器布局

### Android

- 进程内 Activity 重建使用应用返回的非配置实例和已保存的 Bundle。启动、跳转、重建共用同一初始化顺序。在绑定上下文后、进入 onCreate 前调用应用的 setTheme，优先选择 Activity 的主题，缺省时使用应用主题。一次实际应用复测中，缺少这个回调会让 onResume 中的主题比较持续失败，继而反复重建，耗尽两亿步预算。
- 在 AndroidX Fragment 1.3.6 中，返回键回调注册需要 ArrayDeque 的逆序迭代器。此前的空返回导致 FragmentManager 只完成部分初始化。公开 APK 现在覆盖父子同步提交、页面覆盖与返回、替换子页面后重建、XML FragmentContainerView 和 AppCompat 日夜模式切换。XML 构造时可读取控件 ID，代码创建控件也支持空 AttributeSet。这里只验证同一进程内的重建。切换到夜间配置后模式值为 32、创建次数为 2，当时浏览器背景仍为浅色。下文日夜主题与控件补齐阶段的回归覆盖深色背景和前景色。
- 给 Canvas 路径增加仿射矩阵、逆变换、点数组映射、矩形、椭圆弧和控制点边界计算。椭圆弧以不超过 90 度的三次贝塞尔曲线分段近似。透视矩阵、路径布尔运算和完整的 Material 绘制仍需补齐。
- NDK 构建的 ARM64 共享库连续创建并等待 128 个线程，逐次核对 128 KiB 栈、返回值和线程局部存储析构次数。独立测试覆盖退出前后分离线程、外部提供的栈、TLS 寄存器变更、C++ 析构顺序和重复设置键的析构上限。已退出的可等待线程在 join 或 detach 时回收。关闭运行时后拒绝再次进入宿主调用，阻止被唤醒的事件循环持续重试。
- 两个历史启动样本仍未通过。第一个仍停在本地启动页，当时诊断日志有 20 次无效释放，线程 2000 在 0xa90 执行零指令。另一次复测还观察到线程 2002 在空地址退出。第二个的 Fragment 启动空指针和反复重建已消失，本轮离线复测也未再观察到按钮附窗异常，页面依然显示连接错误。两者均不计入成功率。

### iOS

不同容器里的锚点由最近公共祖先统一求解。重新挂载时移除失效的约束，坐标转换和快照考虑祖先的 bounds 原点。UIKit 示例先显示位于 (180, 112)、宽 170 点的输入框，编辑后改变容器位置、间距和内部坐标原点，输入框移动到 (200, 130)、宽 150 点。浏览器检查应用报告的坐标、实际 DOM 位置和编辑内容。

### 鸿蒙

使用自行构建的 ABC 示例测试。稳定 ABC 页复用执行结果，每次返回的节点、手势参数和滚动位置独立。嵌套子组件仅在依赖可跟踪且绘制没有外部副作用时复用。测试覆盖更新一行、交换行、重命名、切到后台、路由返回，以及移除和重新挂载组件。

### 性能与代价

同机固定单核运行 5 次，取中位数。复测期间也有其他构建任务，微基准只用于观察量级。时间不含浏览器绘制。

| 操作 | 上一版 | 本轮 | 每次分配字节数变化 |
| --- | ---: | ---: | ---: |
| 鸿蒙静态页面重复导出 | 42.98 µs | 0.78 µs | 99,004 → 3,152 |
| 鸿蒙嵌套行点击 | 66.67 µs | 47.12 µs | 178,184 → 34,197 |
| 鸿蒙千行列表相邻滚动 | 20.37 µs | 21.77 µs | 21,232 → 29,956 |
| 鸿蒙千行列表远距离跳转 | 93.13 µs | 83.94 µs | 99,692 → 78,671 |

相邻滚动增加了复制开销，原先调用方可以通过返回的子节点改写缓存。后续优化须保留所有权测试。iOS 八视图表单已有布局命中缓存耗时 0.10 µs、零分配，更改约束常量并重排耗时 7.88 µs、6,720 字节。

Fragment 与主题切换合入后的浏览器实测中，三端同时运行的 Wasm 线性内存连续三次为 88 MiB。各测 20 次，打开详情和返回列表的 P95 分别为 Android 3.30 / 2.60 ms、iOS 3.50 / 6.30 ms、鸿蒙 3.10 / 5.80 ms。iOS 返回列表的 P95 高于上轮的 3.70 ms。两轮测试的并发负载不同，需在空闲机器上复测。

### 日夜资源、Material 按钮、自定义集合布局和鸿蒙滚动

本轮组件与主题综合验收覆盖下列组件和交互。

- Android 在资源表中分别保留默认、日间和夜间配置，按当前 Resources 选择字符串、主题和颜色。两个配置上下文可交替读取同一资源。AndroidX 示例从日间切到夜间后，浏览器核对页面、文字和按钮的实际颜色。语言、方向、密度等组合条件仍需进一步匹配。
- Material 1.13.0 的按钮在附窗时会逐层访问 RippleDrawable、InsetDrawable 和 LayerDrawable。此前缺少中间图层，导致取到空对象。公开 APK 现在验证了附窗、点击时调用子类的 performClick、选中状态传递、Canvas 圆角填充和描边。浏览器核对背景由 #274EA1 变为 #19834C。水波纹动画和 Path.op 路径布尔运算尚未实现。
- iOS 的一万项集合使用应用提供的 UICollectionViewLayout。改动前应用未收到布局回调，首屏创建 36 个单元格。改动后准备和可见区域查询各执行一次，首屏只创建 8 个。浏览器验证非均匀排列、跳到第 6000 号卡片、复用后点选 6001、切换布局和滚到底部。SDK 测试另查视口宽度变化和 NSIndexPath 字典缓存。浏览器一次支持一个滚动方向，自定义补充视图和装饰视图尚未覆盖。
- 鸿蒙 Worker 在锁内直接编码界面。公开 Go 快照仍可由调用者独立修改。应用保存偏好时同步读取界面可得到上一次完整结果，动作结束后读取新结果。两份 HAP 还验证旧行点击失效、保存后恢复列表位置和换序。

在 Chromium 中用相同输入交替运行鸿蒙列表惰性渲染优化前基线和本轮鸿蒙实现，各测 5 轮，每轮滚动 500 次。下表为各轮平均耗时的中位数，单位为微秒。前三列操作在 Worker 内计时，最后一列含消息往返，均不含 DOM 绘制。

| 行数 | 相邻滚动 | 跨窗口跳转 | 空闲读取界面 | 相邻滚动消息往返 |
| --- | ---: | ---: | ---: | ---: |
| 1,000 | 476 → 488 | 610 → 614 | 132 → 49 | 652 → 662 |
| 20,000 | 551 → 470 | 518 → 469 | 112 → 44 | 607 → 540 |

千行滚动稍慢，两万行滚动有所改善。两组保留的 Wasm 线性内存均为 20 MiB。js/wasm 基准中，相邻滚动每次分配的字节数在千行场景从 34,721 降到 13,189，在两万行场景从 30,136 降到 10,372。分配量下降不等于线性内存缩小。

用相同工具链构建两版统一 Wasm 后，可运行以下对照测试。两个 HAP 使用前文的任务列表和两万行列表样例。

```sh
ARK_SCROLL_RUNS=5 ARK_SCROLL_STEPS=500 node mobile/tests/arkscroll/browser.cjs \
  "$work/before.wasm" "$work/after.wasm" "$work/tasks.hap" "$work/arklists.hap"
```

三端任务应用并行启动三次，预留的 Wasm 线性内存合计每次均为 88 MiB。各测 20 次，打开详情和返回列表的 P95 分别为 Android 3.2 / 3.2 ms、iOS 5.0 / 6.1 ms、鸿蒙 3.5 / 4.7 ms。这个场景包含界面更新，与上表的 Worker 计时范围不同。

### 原生内存、文件流和三端列表交互

补充视图（区头区尾与装饰视图）阶段的回归覆盖以下场景。

- Android NDK 的 strdup、strndup 和调用方未提供缓冲区时的 realpath 曾返回共享的只读字符串池地址。相同内容会被重复释放，另一个仍在使用的结果也可能被覆盖。三个接口现在返回独立、可写、可释放的内存。iOS 补充了 strdup 和 strndup，同样验证释放后源字符串保持不变。地址查询结果中的地址和名称随 freeaddrinfo 一起释放。
- 原生文件流测试验证了部分元素读取、EOF、越界定位、只读写入报错、追加写和关闭回收。以每项 2 字节读取 5 字节为例，返回 2 项，流位置前进到 5 并设置 EOF。此前只消耗 4 字节。写入使用内存文件，限制单个缓冲区扩展到 256 MiB，尚不支持大规模稀疏文件。
- 不会回调应用的高频原生函数可以直接调用，无需每次解析 Go 调用栈。JNI 嵌套回调仍跟踪并恢复原来的 CPU。原生 Go 基准以已打开的内存文件为输入，每次从 ARM64 陷入处理入口读 4 字节。三轮中位数由 2,280 ns 降到约 50 ns，分配从每次 64 字节降到 0。这是单次宿主调用开销，不包含 ARM64 执行和应用加载。
- 两个历史应用继续离线复测。第一个应用的无效释放由 20 次降为 0 次，仍停在本地启动页。相同原生工作线程用 Go 和 C++ 两种解释器均在 0xa90 退出，Go 记录显示跳转前栈指针及返回地址已清零。当前证据不能把启动停滞归因于这次退出。第二个应用仍显示连接错误，未复现按钮附窗异常。两个业务流程均未计入通过。
- AndroidX RecyclerView 万行样例使用两种行类型。保留锚点控件和 −25 px 偏移，批量插入三项、删除两项并移动两次。旧版把第 1 项的延迟点击交给了复用控件的第 11 项。现在点击和文本输入都检查绑定标识。浏览器向 Worker 重放过期点击后核对选择未变，再用当前标识验证正常点击。五轮各滚动 500 次，耗时中位数 237.5 → 241.5 ms，两版均无新建、500 次绑定、500 次回收，执行 10,716,373 条 VM 指令。
- iOS UICollectionView 支持横向和纵向分区页头、页尾、吸附及按种类复用。真实 IPA 包含 4、0 和 5,000 项的三个分区，浏览器核对空分区、跳转后页头位置、点击、末尾和返回后的复用。自定义布局也支持应用自定义的补充视图种类。后续补充的展示回调和装饰视图见下文，尚未支持 Nib 注册。
- 鸿蒙 ABC 样例包含独立的千行列表，以及 5,000 行外层列表，每行另有 1,000 项。旧版首屏超过 ArkTS 指令上限。新版只读取外层 14 行、内层合计 70 行、独立列表 8 行。浏览器验证两个列表同时滚动、编辑与点击、移除重挂、滚动位置和事件失效。在同一份内层 4 行的对照输入上，含应用执行和 JSON 编码的相邻滚动中位数从 91.2 降至 49.0 µs，跨窗口从 663.2 降至 356.1 µs。内层千行样例新版分别为 54.4 和 449.3 µs，跨窗口仍需执行当前窗口的组件树。

三端任务应用各测 20 次，打开详情和返回列表的 P95 分别为 Android 2.8 / 3.0 ms、iOS 3.2 / 4.7 ms、鸿蒙 3.2 / 4.9 ms。三端同时运行的 Wasm 线性内存连续三次为 88 MiB。各轮机器负载可能不同，以上数值用于回归观察。

### 复现

先按仓库说明构建 Web 运行时并启动本地服务。以下命令从仓库根目录运行，需要 Android SDK、NDK、Gradle 8.12、iOS SDK、Python 3 和带 Chromium 的 Playwright。work 使用可写的绝对路径。脚本缺少任一测试包时立即报错，避免环境变量缺失时 Go 跳过对应检查。

```sh
mkdir -p "$work"
gradle -p mobile/tests/fragment -PfixtureOut="$work/fragment" assembleDebug
export WASMANY_FRAGMENT_APK="$work/fragment/outputs/apk/debug/FragmentFixture-debug.apk"
gradle -p mobile/tests/recycler -PfixtureOut="$work/recycler" assembleDebug
export WASMANY_RECYCLER_APK="$work/recycler/outputs/apk/debug/ListTest-debug.apk"
export WASMANY_SUPPLEMENTARY_IPA="$work/supplementary.ipa"
bash mobile/tests/supplementary/build.sh "$WASMANY_SUPPLEMENTARY_IPA"
export WASMANY_ARKNESTED_HAP="$work/arknested.hap"
python3 mobile/tests/arknested/build_hap.py "$WASMANY_ARKNESTED_HAP"
gradle -p mobile/tests/material -PfixtureOut="$work/material" assembleDebug
export WASMANY_MATERIAL_APK="$work/material/outputs/apk/debug/MaterialFixture-debug.apk"
export WASMANY_CUSTOM_LAYOUT_IPA="$work/custom-layout.ipa"
bash mobile/tests/custom-layout/build.sh "$WASMANY_CUSTOM_LAYOUT_IPA"
export WASMANY_NESTED_APK="$work/nested.apk"
export WASMANY_PTHREAD_SO="$work/worker.so"
export WASMANY_CROSS_LAYOUT_IPA="$work/form.ipa"
export WASMANY_ARKPERF_HAP="$work/arkperf.hap"
export WASMANY_ARKLIFE_HAP="$work/arklife.hap"
bash mobile/tests/nested/build.sh "$WASMANY_NESTED_APK"
"$ANDROID_NDK_ROOT/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android26-clang" \
  -shared -fPIC -O2 -Wall -Werror mobile/tests/pthread/worker.c -o "$WASMANY_PTHREAD_SO"
bash mobile/tests/cross-layout/build.sh "$WASMANY_CROSS_LAYOUT_IPA"
python3 mobile/tests/arkperf/build_hap.py "$WASMANY_ARKPERF_HAP"
bash mobile/tests/arklife/build.sh "$work"
bash mobile/tests/check-lifecycle.sh
go test ./pkg/android/elfjni -run '^$' -bench NativeStream -benchmem -benchtime=300ms -count=3
go test ./pkg/harmony -run '^$' -bench CompiledNestedListScroll -benchmem -count=5
taskset -c 3 go test -cpu=1 -p=1 -count=5 -run '^$' -benchmem -benchtime=350ms \
  -bench '^(BenchmarkCrossHierarchyLayout|BenchmarkArkLifecycleSnapshot|BenchmarkArkNestedAction|BenchmarkArkListScroll1000)$' \
  ./pkg/ios/frameworks ./pkg/harmony
```

## 跨进程状态、文件恢复和本地网页

Android 的 `SaveActivityState` 会保存当前任务中各个 Activity 的状态，序列化 Bundle、常用数组、列表、部分 Parcelable 和带 ID 的输入控件。宿主通过 `recreateProcess()` 把状态交给用相同 APK 和分包创建的新 Worker。显式重建恢复输入，普通重启从空白页面开始。保存失败会保留旧 Worker。新 Worker 开始启动后旧 Worker 已结束，启动失败时不会自动切回。单个快照最大 1 MiB。已验证 AndroidX 子 Fragment 在新 VM 中恢复，NativeActivity 和任意 Serializable 对象仍未覆盖。

已安装的 Android 和 iOS 应用在执行入口之前恢复自己的文件及已启用的共享目录。重叠挂载以最具体的路径为准。Android 排除 cache、code_cache，iOS 排除 tmp 和 Library/Caches。iOS 的 Documents 默认指向共享目录，私有文件样例使用 Library/Application Support。验证了空目录、二进制、改名、删除、分身隔离和卸载后迟到的写入。Worker 在刷新界面前发出文件变更，同一批操作写入一个 IndexedDB 事务。后续启动等待排队的写入。浏览器崩溃或关闭标签时，未交给宿主的写入仍可能丢失。启动时需要载入匹配目录的内容，大目录的峰值内存还需持续跟踪。

鸿蒙 ABC 样例使用 ArkData 命名偏好库。put、delete 和 clear 修改当前缓存，flush 或 flushSync 提交给宿主。已验证未提交的修改在重开后丢弃，不同库和分身互不干扰。现有保存通道不回传 IndexedDB 写入确认。测试覆盖默认存储模式及 JSON 值。

Android WebView 对本地 URL 只解码一次路径，保留查询参数和片段。测试覆盖同地址等长正文替换、文件丢失后清除旧正文、旧导航回调取消、内嵌和全屏页面执行 APK 内脚本及样式。按需展开大包中跳过的资产，单个 Web 资源上限为 32 MiB。现已支持相对样式表的 CSS 引用，动态模块导入和页面完成回调与浏览器首帧的精确同步仍需验证。

性能核对使用同一批 128 个 4 KiB 文件，浏览器断言只有一个 IndexedDB 写事务，重启后检查最后一个文件的长度和尾字节。沙箱文件批量同步构建的单独文件回归中 Android 和 iOS 两次宿主提交分别耗时 28.3 和 26.2 毫秒。并行编译和浏览器回归时还测到 41.7 和 94.4 毫秒。该计时从主线程收到整批数据开始，不包含应用写入和跨线程传输。单核 Go 五轮测试中，iOS 内存文件系统写入 16 KiB 的中位数为 1.96 微秒，改名 1 MiB 文件的中位数为 0.44 微秒，每次改名分配 384 字节。

在前述 SDK 环境和本地服务已就绪时执行以下命令。Playwright 使用 WASMANY_URL 指定的服务，默认地址为本机 8080 端口。

```sh
work="$HOME/tmp/wasmany-files"
mkdir -p "$work"
export TMPDIR="$work"
export WASMANY_FILE_STORE_APK="$work/files.apk" WASMANY_FILE_STORE_IPA="$work/files.ipa"
export WASMANY_ACTIVITY_STATE_APK="$work/state.apk" WASMANY_ARKDATA_PREFS_HAP="$work/prefs.hap"
export WASMANY_WEBVIEW_APK="$work/web.apk"
ANDROID_GUEST=files bash mobile/tests/layout/build.sh "$WASMANY_FILE_STORE_APK"
ANDROID_GUEST=webview bash mobile/tests/layout/build.sh "$WASMANY_WEBVIEW_APK"
bash mobile/tests/files/build.sh "$WASMANY_FILE_STORE_IPA"
bash mobile/tests/activity-state/build.sh "$WASMANY_ACTIVITY_STATE_APK"
python3 mobile/tests/preferences/harmony/build_hap.py "$WASMANY_ARKDATA_PREFS_HAP"
go test -count=1 ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
go test -cpu 1 -count 5 -run '^$' -bench '^(BenchmarkVFSAtomicWrite|BenchmarkVFSFileMove)$' -benchmem -benchtime=300ms ./pkg/ios/frameworks
node mobile/tests/preferences/browser.cjs --files "$WASMANY_FILE_STORE_APK" "$WASMANY_FILE_STORE_IPA"
node mobile/tests/preferences/browser.cjs --activity "$WASMANY_ACTIVITY_STATE_APK"
node mobile/tests/preferences/browser.cjs --webview "$WASMANY_WEBVIEW_APK"
node mobile/tests/preferences/harmony/browser.cjs "$WASMANY_ARKDATA_PREFS_HAP"
```

## Android 默认运行环境验收

旧版兼容代码曾在启动时覆盖已有实现，单独测试数据库或界面模块无法发现这类错误。回归现在先构建应用实际使用的 `NewEnv`，再从 Java 调用入口验证非独占事务、系统对话框按钮、URI 拼接、系统类加载器的 DEX 路径和短信角色服务。数据库被另一个 Java 线程占用时，等待者释放虚拟机执行锁，让事务拥有者能继续提交或回滚。

原生事件循环按目标线程接收唤醒通知，零超时轮询也能取走待处理通知。浏览器在启动完成后会在阻塞式轮询之间交还执行权。Java 后台线程和原生线程的定时休眠会等待浏览器唤醒，避免多个线程轮流执行时长期占据 Worker。浏览器能从持有的 APK 和分包直接读取静态脚本、样式与图片，逐项验证大小和 CRC，单项上限 32 MiB。网页挂载后还需要检查脚本异常、可见内容和交互结果。

## SQLite 和鸿蒙文件恢复

Android 的 SQLiteOpenHelper 在同一事务里迁移表结构和写入版本号，升级失败会回滚。iOS 的 SQLite C 接口支持从虚拟文件系统恢复数据库、只读打开和延迟关闭。两端 SDK 测试包都覆盖了提交、回滚、冷启动、刷新和分身隔离。浏览器用例还会用 Python 的 sqlite3 独立检查数据库完整性和实际记录。

浏览器里的同路径可写句柄共用一个连接，只读句柄读取打开时的快照。每次发布都复制完整数据库，大库频繁单条提交的成本仍高。使用预写日志（WAL）时，若活跃读者阻止合并日志，会在单独的数据库副本中恢复提交，额外占用内存。宿主异步写入 IndexedDB，提交返回后立即强制关页仍可能丢失尚未送达的写入。

鸿蒙支持通过 CoreFileKit 和 `@ohos.file.fs` 操作应用私有目录 `/data/storage/el2/base`。缓存和临时目录不跨启动恢复。单文件上限 64 MiB，总量 128 MiB，最多 8192 个条目和 256 个文件描述符。HAP 用例覆盖二进制、空文件、重启、刷新、分身隔离、删除和异步错误码。同步异常目前仅记录诊断。

浏览器用例需要本地服务、Playwright、Chromium 和支持 `sqlite3.Connection.deserialize` 的 Python。测试包源码在 `mobile/tests/database/` 和 `mobile/tests/files/harmony/`。设置下列三个包路径后，`mobile/tests/check-lifecycle.sh` 也会执行这些用例。

```bash
node mobile/tests/database/bridge.cjs
node mobile/tests/preferences/browser.cjs --database "$WASMANY_DATABASE_APK" "$WASMANY_IOS_SQLITE_IPA"
node mobile/tests/files/harmony/browser.cjs "$WASMANY_ARKFILES_HAP"
```

## 可变行高、旋转视图和手势

- AndroidX RecyclerView 样例有 1000 行和两种视图类型。行根用 LinearLayout 包裹内容，初始三种高度为 90、131、172 像素。修复前行高为零，首屏创建了全部 1000 行。修复后同一视口只创建 8 行。浏览器检查行高变化、连续 12 批增删改和移动、滚动锚点、首尾跳转、复用和过期点击。测量正确后，去掉 LayoutManager 已处理的重复布局，同一用例滚动 300 次从 5,028,503 条 VM 指令降到 1,057,517 条，两次都没有新建行视图。
- iOS SDK 样例用两层方向相反的 90 度变换，Auto Layout 仍使用变换前的尺寸。跨层约束修改后，窗口中的目标从 (142,172) 移到 (162,172)。两次点击中心都得到局部坐标 (40,24)。拖出目标后仍能收到移动和结束事件。当前覆盖二维仿射变换，未覆盖三维图层和完整的手势识别器。
- 鸿蒙样例用 ABC 汇编器生成 HAP，在浏览器中通过 Wasm 运行。鼠标回归覆盖双击间隔、长按重复、结束和取消、水平拖动阈值及方向。测试检查来源、偏移、手指数和取消后回调停止，未覆盖真机多指手势和 GestureGroup。

在 Android SDK、Gradle、iOS 交叉编译工具和本地服务就绪后，可用以下命令独立复测。三个环境变量也会启用组合脚本 `mobile/tests/check-lifecycle.sh` 的相应用例。

```sh
work=$(mktemp -d)
export TMPDIR="$work"
export WASMANY_VARIABLE_RECYCLER_APK="$work/rows/outputs/apk/debug/VariableRows-debug.apk"
export WASMANY_IOS_TRANSFORMS_IPA="$work/transforms.ipa"
export WASMANY_GESTURES_HAP="$work/gestures.hap"
gradle -p mobile/tests/recycler/variable -PfixtureOut="$work/rows" assembleDebug
bash mobile/tests/transforms/ios/build.sh "$WASMANY_IOS_TRANSFORMS_IPA"
python3 mobile/tests/gestures/harmony/build_hap.py "$WASMANY_GESTURES_HAP"
node mobile/tests/recycler/variable/browser.cjs "$WASMANY_VARIABLE_RECYCLER_APK"
node mobile/tests/layout/browser.cjs --transforms "$WASMANY_IOS_TRANSFORMS_IPA"
node mobile/tests/gestures/harmony/browser.cjs "$WASMANY_GESTURES_HAP"
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./internal/guesttime
```

## 页面栈、输入和前后台切换

- Android 使用 SDK 编译包含三个 Activity 的 APK。进程重建时先创建栈顶，用户返回时再创建被覆盖的页面。验证输入草稿、Intent 参数、结果码、排队中的返回结果和取消。第四版快照中所有任务合计最多包含 128 个 Activity，总大小上限仍为 1 MiB。保留前三版快照的读取支持。
- iOS 使用 UIKit 编译 ARM64 IPA。检查导航栏按钮、全屏模态内的导航、第二层模态、返回后的输入和计数。宿主将底层页面设为不可交互，运行时拒绝来自已退出页面的迟到事件。测试范围为代码创建的控制器和文字按钮。
- 鸿蒙使用仓库中的汇编器生成三页 ABC HAP。验证重复打开同一地址、按索引返回、带参数返回、替换页面、返回拦截、清空历史及前后台恢复。这个样例不衡量 ArkTS 编译器的语法覆盖率。
- 三端任务列表用例连续提交八次前后台切换，检查通知顺序和最后一次恢复时的渲染次数。窗口最小化时取消正在进行的手势，恢复后松手不能再次触发原操作。Android 还验证并发重建请求只保存一次，以及恢复数据损坏时原会话已释放、同一个 Worker 可以重新启动。

在已配置 SDK、Playwright 和本地服务器的环境中，将以下三个变量加入生命周期回归。输出目录由调用者指定。

```bash
export WASMANY_ACTIVITY_STACK_APK="$out/activity-stack.apk"
export WASMANY_IOS_NAVIGATION_IPA="$out/navigation.ipa"
export WASMANY_ARK_NAVIGATION_HAP="$out/ark-navigation.hap"
bash mobile/tests/activity-stack/build.sh "$WASMANY_ACTIVITY_STACK_APK"
bash mobile/tests/navigation/ios/build.sh "$WASMANY_IOS_NAVIGATION_IPA"
python3 mobile/tests/navigation/harmony/build_hap.py "$WASMANY_ARK_NAVIGATION_HAP"
go test -count=1 ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
bash mobile/tests/check-lifecycle.sh
```

### iOS 页面对象和长时间导航

对同一个 SDK 任务列表连续执行打开详情、返回。仅检查列表复用池会漏掉一种增长来源。每次编辑页退出后，运行时的 Objective-C 对象表仍持有页面、控件、约束和临时字符串。未启用页面对象回收的旧构建运行 1,024 轮后增加 93,184 个对象。启用导航退栈对象回收后的构建预热 32 轮后为 355 个对象，再运行 1,024 轮仍为 355 个。另一个用例让应用通过关联数组持有旧编辑页，经过 40 次其他页面往返后再次打开，原输入框和草稿仍可使用。

浏览器长测在预热 3 次后采集 Wasm 线性内存容量。以下命令使用上文的任务列表 IPA 和本地服务器。增长上限用于捕获同一测试包的回归。内存容量包含分配器余量，不能直接当作存活对象占用。

```bash
WASMANY_TASKS_IPA="$work/tasks/tasks.ipa" go test -count=1 -run '^TestSDKTask' ./pkg/ios/frameworks
WASMANY_NAV_CYCLES=2300 WASMANY_NAV_MAX_GROWTH_MIB=24 node mobile/tests/tasks/browser.cjs "$work/tasks/tasks.ipa"
WASMANY_NAV_CYCLES=10000 WASMANY_NAV_MAX_GROWTH_MIB=32 node mobile/tests/tasks/browser.cjs "$work/tasks/tasks.ipa"
```

同一份浏览器用例中，旧版 2,300 轮从 40 增至 120–128 MiB，新版两次均从 40 增至 52 MiB。串行复测时两版打开页面的中位耗时均为 1.40 ms，返回中位耗时分别为 2.10 和 2.00 ms。打开和返回的 P95 分别为 3.50 和 3.80 ms，两版一致。新版独立运行 10,000 轮，从第 500 轮开始每隔 500 轮采样均为 52 MiB，之后编辑、保存和重新加载仍通过。

回收只处理已识别的 UIKit 和 Foundation 对象。应用持有的控制器需要保留。遇到额外线程、无法追踪的宿主回调或未知的对象关系时会跳过，尚未覆盖完整 ARC。为避免迟到的输入作用于新页面，界面对象地址退出后不再复用，仍消耗少量客体地址空间。后续需验证含异步工作、复杂集合视图和原生线程的应用。

### 页面复用、独立导航栈和窗口故障

- Android 在同一任务内处理清单中的 `singleTop`、Intent 的 `SINGLE_TOP`、`CLEAR_TOP` 和 `REORDER_TO_FRONT`。覆盖重复实例、标准页替换、复用时的 `onNewIntent` 和应用主动调用 `setIntent`。第三版快照保留重排后的结果接收者、空 Intent 和后台等待投递的 Intent。同一 APK 实例内的跨任务验证见下文。
- iOS 的 `UITabBarController` 支持文字、徽标、禁用和应用拒绝切换。两个标签页各有独立的导航栈和输入内容。底栏预留 49 点，详情页可以隐藏它。已验证全屏模态页关闭和前后台切换，尚未验证自定义标签图标和非全屏弹窗。
- 鸿蒙使用手工生成的 ABC 测试包验证单个整页 `Navigation`。应用通过构建函数创建 `NavDestination`，同名页面分别保存输入。`NavPathStack` 支持入栈、带结果返回、拦截系统返回和清栈，最多 32 项。分栏、命名路由表和原生转场仍未接入。
- Android 和 iOS 的窗口隐藏后，迟到的输入和返回操作不会改变后台页面。三窗口测试在一个窗口模拟 Go 运行时退出，检查两个未完成请求都收到错误、计时器停止，随后只重启故障窗口。

设置前文生命周期测试的依赖和本地服务器后，可以加入以下三组测试。最后一条单独执行 5,000 次标签切换，每次检查选中项和草稿，每 500 次采样一次 Wasm 线性内存。计时从点击处理函数入口到 DOM 更新完成，不含绘制。

```bash
export WASMANY_ACTIVITY_LAUNCH_APK="$out/launch.apk"
export WASMANY_IOS_TABS_IPA="$out/tabs.ipa"
export WASMANY_ARK_STACK_HAP="$out/stack.hap"
bash mobile/tests/activity-launch/build.sh "$WASMANY_ACTIVITY_LAUNCH_APK"
bash mobile/tests/tabs/ios/build.sh "$WASMANY_IOS_TABS_IPA"
python3 mobile/tests/navigation/stack/build_hap.py "$WASMANY_ARK_STACK_HAP"
bash mobile/tests/check-lifecycle.sh
WASMANY_TAB_PERF=1 node mobile/tests/tabs/ios/browser.cjs "$WASMANY_IOS_TABS_IPA"
```

本机 Chromium 单独运行优化版时，标签切换中位耗时 1.3 ms，P95 为 2.7 ms。和构建及其他浏览器用例并发时分别为 6.6 ms 和 24.7 ms。两次测试的线性内存都从 40 MiB 增至 52 MiB，第 1,500 次到第 5,000 次的采样均为 52 MiB。三窗口启动后 Android、iOS、鸿蒙分别占用 28、40、20 MiB 线性内存，未统计浏览器进程总内存。

## 多任务、集合视图、窗口入口和离线网页

- Android 在同一 APK 实例内按基础清单的 `taskAffinity` 和 `singleTask`、Intent 的 `NEW_TASK` 和 `MULTIPLE_TASK` 选择任务。第四版快照保存任务顺序、每个栈和结果接收者。测试在两个任务的三个页面输入不同草稿，切换后重建 Worker，逐层返回并核对内容。另测清顶和跨任务结果取消。跨 APK、文档任务和系统最近任务列表尚未实现。
- iOS 自定义 `UICollectionViewLayout` 支持用类注册装饰视图，按 zIndex 绘制并复用。展示和离屏回调覆盖单元格和补充视图，局部刷新保留其他分区的单元格。12,000 项 SDK 样例跳区 96 次，装饰视图创建不超过 3 个。Flow Layout 子类的后续验证见下文。
- 鸿蒙 Stage 模型可以同步或异步取得同一主窗口，使用回调或 Promise 加载页面。手工生成的 ABC 测试包此前停在 `getMainWindowSync`，现能显示指定首页并处理无效地址。两个独立原生 HAP 均未到达首屏。一个包的适配库只有 Git LFS 指针，另一个当时缺少 `libnative_window.so` 等依赖。缺失依赖清单可用于确定下一步的实现范围。
- Android WebView 支持每个视图独立的前进、返回、跳转、刷新、清空和历史副本。URL 页面重访时重新读取，内联页保留正文。历史最多 50 项，累计字符串按 32 MiB 控制，当前页始终保留。清空历史不会移除当前页。未持久化跨进程浏览历史。
- 内嵌和全屏本地网页支持 CSS 导入、相对各样式表的图片和字体 URL、行内样式、SVG 片段和本地 fetch 的 GET、HEAD。导入链限制为 32 层，循环边会断开。独立测试用两张互相引用的样式表和 2,000 个图片引用，共读取 18 个不同的资源地址，同时解压最多 8 个。页面退出后释放 Blob URL。未验证不同字体格式实际排版，未接通本地 XMLHttpRequest。

本机 Chromium 单独执行 2,000 次 Android 任务切换，中位耗时 1.0 ms，P95 为 2.1 ms，Wasm 线性内存从 28 增至 32 MiB。与其他浏览器用例并行时分别为 9.4 ms 和 23.9 ms。每次都核对当前任务和草稿，计时从点击开始到 DOM 更新，不含最后绘制。

本轮两份大型 Android 样本均未通过离线启动。第一份的原生线程异常仍在，原包内两个脚本包含大量无效 UTF-8 字节，页面没有可用内容。第二份在并发回归中再次出现子 Fragment 的生命周期空指针，随后单独复测三次未重现，三次均显示连接错误。单次没有报错不足以证明生命周期问题已解决。

在上文环境中重新构建 WebView 示例并设置三个额外测试包。

```bash
export WASMANY_ACTIVITY_MULTITASK_APK="$out/multitask.apk"
export WASMANY_IOS_DECORATION_IPA="$out/decoration.ipa"
export WASMANY_ARK_ENTRY_HAP="$out/window-entry.hap"
export WASMANY_WEBVIEW_APK="$out/web.apk"
bash mobile/tests/activity-multitask/build.sh "$WASMANY_ACTIVITY_MULTITASK_APK"
bash mobile/tests/decoration/ios/build.sh "$WASMANY_IOS_DECORATION_IPA"
python3 mobile/tests/arkentry/build_hap.py "$WASMANY_ARK_ENTRY_HAP"
ANDROID_GUEST=webview bash mobile/tests/layout/build.sh "$WASMANY_WEBVIEW_APK"
bash mobile/tests/check-lifecycle.sh
WASMANY_MULTITASK_PERF=1 node mobile/tests/activity-multitask/browser.cjs "$WASMANY_ACTIVITY_MULTITASK_APK"
```

## 连续弹窗、主线程调度和原生绘图（v0.6.2 候选阶段一）

- Android 和 iOS 为每次弹窗分配独立编号，支持多个输入框、密码遮盖、清空和连续提交。浏览器检查同名弹窗、重复点击、迟到的回复、前后台切换和重绘后的草稿。Android 还检查显示、取消、关闭回调，iOS 检查禁用操作。旧客户端如果不回传编号，无法识别跨弹窗的旧回复。
- AndroidX 样例可复现子 FragmentManager 尚未完成初始化时主线程重入引起的空指针。主线程 sleep 和常规等待锁存器时只推进后台队列。另修正了不同调用方复用 invoke-super 分派结果的问题。真实应用在离线复测时仍显示连接错误，尚不能确认其偶发空指针已消除。
- Android 队列在取出任务时清空引用，连续取队首时避免反复搬移数组，只有检查定时任务才读取时钟。本机 Go 基准 BenchmarkTaskBurst 每批 500 个立即回调，中位耗时从约 5.37 毫秒降到 17 微秒，分配从 502 次降到 2 次。读时钟成本受宿主环境影响，不能据此推算应用提速。
- iOS 的 UICollectionViewFlowLayout 子类可以调用父类取得布局属性，再修改位置并插入装饰视图。SDK 样例包含一万项，验证跳到第八个分区、移动单元格、点击、页眉页脚和返回。纯 Go 可见范围查询在一万项和一百万项下均无堆分配，应用自定义回调仍有分配。
- 鸿蒙 XComponent 可显示原生窗口提交的 RGBA 和 BGRA 像素。每个生产者最多持有三个缓冲区，单个上限 16 MiB，原生窗口总预算 64 MiB。测试覆盖局部更新、放弃提交、缓冲区耗尽、销毁重建和实例隔离。重复提交相同的 96×64 帧时，复用 PNG 使本机含快照的测试中位耗时从约 1.30 毫秒降到 0.33 毫秒。持续变化的画面仍需编码。GPU、同步文件描述符和外部缓冲区导入尚未支持。
- 此时真实 Flutter HAP 有 16 个未支持的动态库，首先报告 libnative_vsync.so。另一个 HAP 的 libadapter.so 为 Git LFS 指针。两个包均未显示业务首屏。

### 合并验收

该阶段优化构建通过 75 项构建和回归命令，含专项与重复运行。Go 全量测试、vet、三端相关包的竞态检测与 Chromium 生命周期套件均通过。APK 的 v2 和 v3 签名有效，IPA 未签名，两个包内的 9 份 Wasm 压缩文件分别与网页构建一致。未验证宿主真机安装。

本机 Chromium 串行测试结果如下。容量指 Wasm 线性内存，包含已分配但可复用的空间。延迟为测试脚本测得的切换耗时。

| 操作 | 次数 | 中位耗时 | P95 | 起止容量 |
| --- | ---: | ---: | ---: | ---: |
| Android 任务切换 | 2,000 | 1.0 ms | 2.2 ms | 28 → 32 MiB |
| iOS 标签切换 | 5,000 | 1.3 ms | 2.7 ms | 40 → 52 MiB |

另一次 iOS 页面进退测试执行 2,300 轮，末尾容量稳定在 52 MiB。以上检查不包含离线实包的业务首屏。大型 APK 在并行验收期间点击启动弹窗后发生 Go Wasm 内存不足，已用 4,248,010,752 字节，无法再申请 12 MiB。单独复测也在同一阶段耗尽地址空间，堆栈指向 buildClassSnapshot。

注解代理去重构建修复 Android 反射重复注册注解代理类的问题。旧实现每次创建注解对象都会追加接口并重建全量类表。现在同种注解共用代理类，动态类通过加锁的类表查询，各对象独立持有注解数据。本机 BenchmarkAnnotationProxyLargeDex 构造 5.1 万个类，预热后运行 5 次，每次平均分配量由 12,233,537 字节降至 56 字节。运行 1,000 次时平均分配 121 字节。该基准仅覆盖代理对象创建。

仅复用注解代理后，大型 APK 仍触发内存不足。按需类表索引构建将改动扩展到宿主类和原生方法注册。批量加载 DEX 时刷新完整索引，零散注册期间按类数量翻倍重建。快照未命中时查询加锁的类表，修改父类时清除指针缓存。

按需类表索引构建重新通过 Go 全量测试、vet、Android VM、运行时和 JNI 的竞态检测，以及优化构建、双端打包、签名与资源核对、弹窗、Fragment 和原生内存专项。Android 内存样例五种运行模式在 Java 页面就绪时的 Wasm 容量均从 28 MiB 降至 20.5 MiB，调用原生代码后两版均在 48 至 52 MiB 之间。命令行离线运行两个大型 APK，分别停在启动页和连接错误页。前者仍有原生线程在地址 0xa90 执行零指令，后者未再次出现 Fragment 空指针。

### Android ZIP 遍历与读取

按需类表索引构建在浏览器复测时仍耗尽内存。即时采集的异常堆栈定位到 ZipInputStream.getNextEntry。应用只枚举文件名时，旧实现也会完整解压每个文件。随后的流式 ZIP 条目读取构建将目录遍历和内容读取分开。第一次读取才打开条目，切换条目或关闭流时释放解压器。虚拟文件和字节流直接复用剩余范围，其他无法随机访问的输入流仍需缓存整个压缩包以读取中央目录。

本机使用四个各含 8 MiB 零字节的 Deflate 条目，仅枚举目录，连续执行 5 次。每轮平均分配量从 167,051,576 字节降至 68,428 字节，平均耗时从 73.4 毫秒降至 37.4 微秒。这组数据不能推算完整解压的吞吐量。

流式 ZIP 条目读取构建重新通过全量 Go 测试、vet、Android 相关包竞态检测、优化构建、双端打包、APK 签名校验、资源一致性、弹窗、Fragment 和原生内存专项。该版本未重跑前述全部 75 项。大型 APK 本次封网复测未再次耗尽内存，WebView 恢复挂载，但两个脚本出现语法错误，正文为空，线程仍在 0xa90 退出。另一个 APK 仍显示连接错误。两个应用都未通过业务首屏验收。

在已有 Android、iOS 工具链和 OpenHarmony 原生 SDK 的环境中，设置 OHOS_NATIVE_SDK 指向原生 SDK 根目录，按上文启动测试服务器，追加以下测试包。

```bash
export WASMANY_DIALOG_APK="$out/dialogs.apk" WASMANY_DIALOG_IPA="$out/dialogs.ipa"
export WASMANY_IOS_FLOW_IPA="$out/flow.ipa" WASMANY_NATIVE_WINDOW_HAP="$out/native-window.hap"
ANDROID_GUEST=dialogs bash mobile/tests/layout/build.sh "$WASMANY_DIALOG_APK"
bash mobile/tests/dialogs/build-ios.sh "$WASMANY_DIALOG_IPA"
bash mobile/tests/flow/ios/build.sh "$WASMANY_IOS_FLOW_IPA"
bash mobile/tests/nativewindow/build.sh "$out"
bash mobile/tests/check-lifecycle.sh
```

## WebView、Parcel、编译界面和帧调度（v0.6.2 发版前收口阶段）

### Android

- WebViewClient 可接收 HTTP(S) 主文档请求，默认实现将新版请求转发给旧式字符串回调。对于应用提供的页面，浏览器按各自的视图编号和页面版本读取同源脚本、CSS、图片和 fetch 响应。资源以二进制传输，单条响应上限 32 MiB。切页、销毁或更换客户端后忽略过期回复。两个内嵌 WebView 访问同一地址时分别取得自己的正文和响应头。APK 内置资源继续使用独立文件路径。跨域资源、动态创建的脚本标签和完整浏览器网络行为尚未覆盖。
- JavaScript 接口按视图注册，下次加载文档时应用增删。只调度带 JavascriptInterface 注解的公开 Java 方法。全屏页面的同步返回值在首次导出该文档时采样，重复快照不再反复调用应用方法。依赖每次调用实时取值的页面仍有限制。
- Parcel 的标量、UTF-16 字符串、字节范围和常用数组按小端字节布局读写，支持位置回填、marshall 和 unmarshall。测试用固定字节串核对填充、代理对、负数及 64 位值。Activity 状态可恢复旧版逐项记录的 Parcelable。Bundle 和复杂 Parcelable 的进程内引用另行保存，直接调用 marshall 导出这些引用会报错。尚未验证原生 Binder 互通。
- 使用普通 NDK 动态库验证 pthread_once 初始化器和 qsort 比较器内的 pthread_exit、清理函数、线程局部数据析构和直接系统调用退出。整段 munmap 按原分配地址释放，部分区间解除映射尚未完整实现。上述用例没有证明真实应用的低地址线程异常已经解决。
- Byte 和 Short 补充了数字解析、进制、装箱缓存、类型转换、格式化和比较。溢出、空串、非法数字、全角字符和正负边界与本机 OpenJDK 21 对照。

### iOS

现代 NIBArchive 由运行时读取。UINib 可注册表格单元格，以及集合单元格、补充视图和装饰视图。实例化时调用 initWithCoder，连接 IBOutlet 后调用 awakeFromNib。重新注册会移除过期复用池。测试包包含带许可和校验值的[编译界面资源](../mobile/tests/nib/ios/fixtures/README.md)。两个一万项列表同时跳转 60 次，表格最多创建 9 个实例，集合最多创建 17 个。旧式 NSKeyedArchiver nib、表格区头区尾仍需实现。

### 鸿蒙

libnative_vsync.so 支持创建、请求帧、同帧多回调、周期读取和销毁。单回调重复请求保留最后一次。进入后台暂停投递，恢复后按需续帧。每个运行时最多 64 个实例和 256 个待处理回调。浏览器检查原生窗口像素、30 帧动画、运行中销毁及空闲期停止请求。请求发出后销毁可能产生一次空返回。窗口关联、DVSync 和指定刷新率范围尚未实现。

### 合并验收

在 v0.6.2 发版前收口构建上，82 项构建、检查和测试命令通过，包含三端样例、Go 测试、竞态检查和打包资源校验。真实应用另外记录，不能用命令通过率推算应用兼容率。

本机 Chromium 分开运行以下测试。耗时按单次操作统计，内存为 Wasm 线性内存容量，未包含浏览器进程或 GPU 内存。

| 场景 | 次数 | 中位耗时 | P95 | 初始和结束容量 |
| --- | ---: | ---: | ---: | ---: |
| Android 任务切换 | 2,000 | 1.3 ms | 4.1 ms | 28 → 32 MiB |
| iOS 标签切换 | 5,000 | 1.5 ms | 3.5 ms | 40 → 52 MiB |

离线首屏检查要求指定文字或控件可见，支持原生页面和内嵌网页。单独出现 WebView 节点或加载提示无法证明页面可用。一个真实 IPA 从设备列表点开添加表单，另一个在 Swift 读取空 Set 和 URL 数组时触发两处断点。真实 Flutter HAP 仍缺设备信息库，两个真实 APK 尚未验证完整业务流程。

### 复测

沿用上文的工具链、输出目录和本机服务器，设置 ANDROID_NDK_ROOT 指向 NDK 根目录、OHOS_NATIVE_SDK 指向 OpenHarmony 原生 SDK。下列命令单独验证新增功能。完整生命周期脚本还需要前文列出的其他测试包。

```bash
export WASMANY_WEBCLIENT_APK="$out/webclient.apk" WASMANY_ACTIVITY_STATE_APK="$out/state.apk"
export WASMANY_ELF_THREAD_SO="$out/libworker.so" WASMANY_IOS_NIB_IPA="$out/nib.ipa"
export WASMANY_NATIVE_VSYNC_HAP="$out/native-vsync.hap"
ANDROID_GUEST=webclient bash mobile/tests/layout/build.sh "$WASMANY_WEBCLIENT_APK"
bash mobile/tests/activity-state/build.sh "$WASMANY_ACTIVITY_STATE_APK"
bash mobile/tests/elf-thread/build.sh "$WASMANY_ELF_THREAD_SO"
bash mobile/tests/nib/ios/build.sh "$WASMANY_IOS_NIB_IPA"
bash mobile/tests/nativevsync/build.sh "$out"
go test -count=1 ./pkg/android/rt ./pkg/android/elfjni ./pkg/ios/nib ./pkg/ios/frameworks ./pkg/harmony
node mobile/tests/offline-screen.cjs "$WASMANY_IOS_NIB_IPA" --click Jump --text 'Jumped with nib reuse'
node mobile/tests/offline-screen.cjs "$WASMANY_WEBCLIENT_APK" --text 'Modern 201 Modern 内容'
node mobile/tests/preferences/browser.cjs --webclient "$WASMANY_WEBCLIENT_APK"
node mobile/tests/preferences/browser.cjs --activity "$WASMANY_ACTIVITY_STATE_APK"
node mobile/tests/nib/ios/browser.cjs "$WASMANY_IOS_NIB_IPA"
node mobile/tests/nativevsync/browser.cjs "$WASMANY_NATIVE_VSYNC_HAP"
```

## 原生运行环境与本地通信复核

### Android 应用路径与内存

挂载 APK 后统一更新 Context、ActivityThread、PackageManager 中的应用信息、DEX 路径和分包路径。ClassLoader 从实际挂载的虚拟目录查找 ARM64 库。独立测试覆盖搜索顺序、目录误命中、反射、分包补装和同时安装。一次进程内 Go 微基准中，读取 ApplicationInfo 从 709 ns、999 B、12 次分配降至 72 ns、64 B、1 次分配。浏览器验证了两种分包安装方式和三种 ARM64 执行模式。

独占的 mmap 可解除中间页并在原地址重新映射零页。共享堆中的小映射按存活区间计数，最后一段消失时回收。小映射的空洞对 CPU 仍可见，独占区剩余切片会保留原数组。NDK 验收包含 300 个小映射、跨区解除、相邻 malloc 数据和并发处理。

### iOS 库与 Swift

默认 malloc 区支持直接调用及函数指针调用，分配大小按实际记录查询。SDK 样例检查对齐、扩容和数据保持，再分别用三种执行模式校验 140 MiB 活跃数据。未实现自定义分配区和完整的 malloc 内省。

Swift 样例覆盖空 Set、String 与 URL 数组、含空格和井号的路径、UTF-8 C 字符串以及主线程执行器。主队列和后台队列、原生线程分开判断。Data 支持短字节串和带范围的 NSData 桥接，读取缺失文件会抛出错误。URLRequest 的 URL、超时和缓存策略可在 Swift 和 Objective-C 之间传递。非空 Set、通用异步任务调度和任意泛型集合仍未覆盖。

NSFileManager 可复制包含子目录和空目录的资源树。内存后端共享不可变数据，任一副本写入后彼此独立。Darwin pread、pwrite、writev 和普通描述符读写共用 VFS 内容，关闭较早打开的描述符不会覆盖新数据。mmap 读取映射当时的文件内容，尚未实现 MAP_SHARED 写回。

真实 Swift 应用已在封网 Chromium 中启动本地 HTTP 服务，加载网页和静态资源，切换语言、查词、打开设置和阅读页后可返回。测试包只有空的占位词库，未验证有效词条、在线服务和持久化导入。

### 鸿蒙原生模块

虚拟设备档案、CPU 可读写的 NativeBuffer、软件窗口互操作和 XComponent 生命周期均通过 SDK 测试。详见[鸿蒙原生库分组与验证记录](harmony-native-coverage.md)。加载器仍会拒绝依赖未实现接口的模块。

### 浏览器本地通信

TCP 测试覆盖接收方延迟读取、阻塞唤醒、监听关闭、临时端口回绕及多个 Worker。Android 与 iOS 在内嵌和全屏 WebView 分别加载本地页面、脚本和二进制 POST，验证无宿主请求。测试服务为独立的 BroadcastChannel 端点，未覆盖完整应用服务器的业务逻辑。旧协议端点没有流控，接收超限会关闭连接。

```bash
export WASMANY_IOS_HEAP_IPA="$out/heap.ipa" WASMANY_LAZYJNI_SPLITS="$out/splits"
export WASMANY_LAZYJNI_APK="$out/lazy.apk" WASMANY_IOS_SWIFT_BRIDGE_IPA="$out/swift-bridge.ipa"
export WASMANY_IOS_SWIFT_EXECUTOR_IPA="$out/swift-executor.ipa" WASMANY_IOS_SWIFT_REQUEST_IPA="$out/swift-request.ipa"
IOS_GUEST=heap bash mobile/tests/anchors.sh "$WASMANY_IOS_HEAP_IPA"
bash mobile/tests/lazyjni/build.sh "$WASMANY_LAZYJNI_APK" "$WASMANY_LAZYJNI_SPLITS"
bash mobile/tests/swift-bridge/ios/build.sh "$WASMANY_IOS_SWIFT_BRIDGE_IPA"
bash mobile/tests/swift-executor/ios/build.sh "$WASMANY_IOS_SWIFT_EXECUTOR_IPA"
bash mobile/tests/swift-request/ios/build.sh "$WASMANY_IOS_SWIFT_REQUEST_IPA"
go test -count=1 ./pkg/android/rt ./pkg/android/elfjni ./pkg/ios/frameworks
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./pkg/netbus ./cmd/wasmany-wasm
GOOS=js GOARCH=wasm go test -c -o "$out/netbus.test.wasm" ./pkg/netbus
node pkg/netbus/browser.cjs "$out/netbus.test.wasm" "$(go env GOROOT)/lib/wasm/wasm_exec.js"
node mobile/tests/loopback-http.cjs "$WASMANY_LAZYJNI_APK" "$WASMANY_IOS_NIB_IPA"
```

## 后续实施顺序

1. 优先补执行和布局语义。鸿蒙继续验证原生窗口和复杂组件嵌套，iOS 扩展三维变换、旧式 nib 和动态尺寸布局，Android 继续处理跨应用任务、复杂列表嵌套、路径布尔运算和原生线程异常。每项均需独立输入、最小失败用例和实际应用交叉验证。
2. 在三端千行列表用例中继续验证进程重建、强制关闭、数据库和文件读写。分别记录未支持的 API、首个异常和页面状态，空实现不能计入通过。
3. 在相同设备和固定输入上测首屏、滚动和内存。跟踪快照大小、Worker 消息数量和每次布局访问的节点数，再决定是否需要局部快照、列表虚拟化或更细的缓存。

## 嵌套列表、页面资源和网络请求验证

Android 的嵌套 RecyclerView 使用 onScrollChanged 上报的实际位移。横向列表不再吞掉纵向滚动，内层到达边界后把余量交给外层。没有位移回调和滚动指标的自定义容器仍按原有逻辑接收事件。SDK 样例在千行、三种视图类型下连续滚动 300 次，新增一个 ViewHolder，绑定和回收各 300 次。浏览器检查内层消费 37 像素后，外层接收剩余的 55 像素。

iOS 的 UIDevice、NSProcessInfo 和编译器版本检查共用模拟设备配置。UIViewController 支持按指定 Bundle 延迟加载 nib，先连接根视图和其他 outlet，再进入 viewDidLoad。多个 objects-版本号+.nib 同时存在时，按数字比较，选取不超过模拟系统版本的最新布局。SDK 样例包含旧、当前和未来三个版本，点击后检查视图是否复用。Storyboard 自动启动和 segue 仍未覆盖。

Android 和 iOS 的本地 HTTP 页面支持同源跳转、按最终 URL 解析 CSS 引用、相对 Request 和异步 XMLHttpRequest。浏览器测试覆盖二进制 POST、超时、取消后复用、拒绝跨端口和循环跳转。每个网页请求最多跟随 20 次跳转。运行时通过属性或 setAttribute 添加的 script、link 和 img 也会从应用读取资源。浏览器回归检查非异步脚本顺序、样式表重定向、图片 decode、取消和跨端口拦截。尚未覆盖 innerHTML 中动态插入的资源、srcset、同步请求和分段上传进度。

将下列环境变量指向各自样例，再运行本文前面的 check-lifecycle.sh，可同时验证浏览器和 Go 执行路径。鸿蒙日志默认关闭，浏览器检查关闭状态下的启动，Go 用例单独开启接收函数检查内容、隐私标记、限流和实例隔离。

| 环境变量 | 样例目录 |
| --- | --- |
| WASMANY_NESTED_RECYCLER_APK | mobile/tests/recycler/nested |
| WASMANY_IOS_NIB_CONTROLLER_IPA | mobile/tests/nib-controller/ios |
| WASMANY_NATIVE_RAWFILE_HAP | mobile/tests/nativerawfile |
| WASMANY_HILOG_HAP | mobile/tests/nativehilog |

## 多列列表和布局优先级

- Android 使用 AndroidX 的 GridLayoutManager，4,000 行数据包含三种跨列宽度和不同高度。测试滚动到第 2,400 项和末尾，检查视图回收、稳定 ID 和旧点击事件。跨度缓存使用有序的 SparseIntArray，按索引访问不再重新排序。
- iOS 测试两个标签在普通约束行和 UIStackView.fill 中的宽度分配。空间富余时先拉伸抗拉伸优先级较低的标签，空间不足时先压缩抗压缩优先级较低的标签。改变内容、互换优先级和提高显式宽度约束后，检查两组控件的实际尺寸。尚未覆盖所有分布方式和复杂约束冲突。
- 将 `WASMANY_GRID_RECYCLER_APK` 指向 `mobile/tests/recycler/grid` 编译出的 APK，将 `WASMANY_IOS_LAYOUT_PRIORITY_IPA` 指向 `mobile/tests/layout-priority/ios` 构建的 IPA，即可随 `mobile/tests/check-lifecycle.sh` 复测。鸿蒙图形与原生回调样例见[原生库兼容进度](harmony-native-coverage.md)。

## Android 字符集、反射和文件权限

String 的字节构造和 getBytes、StandardCharsets、Charset.forName、NIO 编码器和解码器共用六种标准字符集名称。UTF-8、ISO-8859-1、US-ASCII、UTF-16、UTF-16LE 和 UTF-16BE 各自验证字节序、错误替换或往返转换。旧版高字节构造按 Java 的 16 位字符组合字节。未安装其他字符集提供器。

Class.getResource 从类所在包解析相对名称，ClassLoader 从 APK 根目录查找。返回的 jar URL 只允许读取本实例已挂载的资源。合并后的同名资源只返回一个条目。BufferedInputStream 等流的有参和带容量构造方法可通过反射查找。

对普通文件调用 File.setReadOnly 后，重新打开写入流、追加和可写随机访问均会失败。测试还检查只读通道、恢复写入和改名失败时的源文件。权限由实例内虚拟文件系统维护，未模拟多用户、目录权限或权限跨重启持久化。

## 长时间导航后的存活对象

先按上文构建 Web 运行时、服务端和 Tasks 三端样例。在仓库根目录执行以下命令，目标目录必须尚未创建。

```bash
mobile/tests/tasks/build-heap-probe.sh "$work/heap-site"
./bin/wasmany-server -addr 127.0.0.1:18080 -web "$work/heap-site"
```

在另一终端用同一个 work 路径运行测试。以下例子要求每个平台最后一次采样的存活堆比预热后最多增加 1 MiB。

```bash
WASMANY_URL=http://127.0.0.1:18080 WASMANY_NAV_CYCLES=2400 WASMANY_NAV_MAX_RETAINED_MIB=1 \
  node mobile/tests/tasks/browser.cjs "$work/tasks/tasks.apk" "$work/tasks/tasks.ipa" "$work/tasks/tasks.hap"
```

只记录数据时可用 WASMANY_NAV_HEAP=1 替换上限。预热三轮后首次采样，之后分最多 20 批采样。每次采样主动执行两轮 Go 垃圾回收，减少临时对象池的影响。日志中的 heap samples 记录存活字节、对象数、累计分配量、goroutine 数和 Wasm 容量。每轮平均分配量包含采样开销，比较时应保持轮数一致。

该诊断会改变对象池和运行时行为。耗时请使用常规发布构建另测。WASMANY_NAV_MAX_GROWTH_MIB 检查 Wasm 线性内存容量，其中包括已释放可复用的空间。两种检查均未统计浏览器 DOM 和进程的总内存。

## SDK 样例的页面回收、文字对齐和图片显示

下列变量指向构建产物后运行 `bash mobile/tests/check-lifecycle.sh`。可单独运行表中命令，浏览器脚本使用已启动的本地 Web 服务。

|样例与环境变量|单项复查|验收内容|
|---|---|---|
|mobile/tests/tasks/android · WASMANY_TASKS_APK| `go test -count=1 ./pkg/android/rt -run TestAndroidLongTaskNavigationCollectsFinishedActivities` |保持列表页存活，进入编辑页并取消 1,200 次。通过弱引用检查旧 Activity 和根视图均可释放。|
|mobile/tests/layout-baseline · WASMANY_IOS_LAYOUT_BASELINE_IPA| `node mobile/tests/layout-baseline/browser.cjs "$WASMANY_IOS_LAYOUT_BASELINE_IPA"` |检查输入框和按钮的对齐，以及改变文本、字号和宽度后的首行和末行基线。|
|mobile/tests/nativepixelmap · WASMANY_NATIVE_PIXELMAP_HAP| `node mobile/tests/nativepixelmap/browser.cjs "$WASMANY_NATIVE_PIXELMAP_HAP"` |检查窗口中的 PNG 透明区域、切换后的 JPEG 颜色和窗口销毁回调。|

iOS 使用运行时的估算字形度量。测试验证控件之间的相对位置与重排，未和真机逐像素比较。

## 键盘分派、堆栈基线和图片共享

设置下表中的环境变量并运行 `bash mobile/tests/check-lifecycle.sh`。浏览器测试与 Go 测试共用同一批 SDK 构建产物。

|环境变量|样例目录|验证范围|
|---|---|---|
|WASMANY_INPUT_EVENTS_APK|mobile/tests/input-events|浏览器实体键码到 Android 键码、Shift 和 Ctrl、长按重复计数、失焦释放、View 消费、Activity 回退以及监听器移除。|
|WASMANY_IOS_STACK_BASELINE_IPA|mobile/tests/stack-baseline|横向 UIStackView 首末基线、自定义视图转发、换行、字号、隐藏和重新排列。|
|WASMANY_NATIVE_PIXEL_BRIDGE_HAP|mobile/tests/nativepixelbridge|在两个 ARM64 模块间经 ArkTS 传递 PixelMap，检查共享写入、图像宽度和释放结果。|

Android 文本框继续使用浏览器输入和输入法合成事件。普通视图中的 Escape 用于返回，Tab 保留浏览器焦点切换。NDK 输入队列另用 `go test ./pkg/android/elfjni -run TestNativeKeyQueueMetadata` 验证按键来源、修饰位、重复次数和已释放句柄。

iOS 标签的行框在可用高度内垂直居中，内容溢出时从顶部显示。layout-baseline 样例用行内零高度元素测量浏览器实际排版基线，覆盖四种状态。字形度量仍依赖宿主字体，尚未验证真机逐像素一致性。纵向堆栈由下方独立样例覆盖。

## 文字、绘图、纵向布局和原生线程

构建下列样例后，导出对应的文件路径并运行 `bash mobile/tests/check-lifecycle.sh`。脚本沿用已有的本地站点、Chromium 和 Playwright 配置。缺少环境变量时只跳过对应的样例，验收时应核实四个包均已加载。

|环境变量|样例目录|浏览器断言|
|---|---|---|
|WASMANY_TEXT_RANGE_APK|mobile/tests/text-range|首屏检测中文、emoji 和镜像字符，点击 Measure 检查屏幕密度、文字缩放和两种百分比资源。|
|WASMANY_PATH_OPS_APK|mobile/tests/path-ops|在 Canvas 读取九处像素，检查并集、圆角交集、差集和奇偶填充的空洞。|
|WASMANY_IOS_STACK_SPACING_IPA|mobile/tests/stack-spacing/ios|切换边缘和基线间距、改变宽度、隐藏和重排，逐步核对标签和容器位置。|
|WASMANY_NATIVE_PTHREAD_HAP|mobile/tests/nativepthread|等待子线程完成，再从分离线程经 libuv 回到界面，分别核对 201 和 3。|

Android 使用 UTF-16 单元计数。完整字符的查找可以直接定位 UTF-8 字节区间，孤立代理项按原始单元处理。尚未覆盖 ReplacementSpan 跨越规则。Path 布尔运算按 0.125 像素容差将曲线展开为线段。单次上限包括 640 条展开边、2,048 个切分事件和 768 条有效线段。逆向填充、非有限坐标和超限输入返回失败，目标路径保持不变。

`go test ./pkg/android/rt -run TestAudioTrackPCM` 在宿主音频接口检查实际 PCM 样本、左右声道增益、缓冲区位置和帧数。支持单声道和双声道的 8 位无符号、16 位有符号和 32 位浮点 PCM。播放头按已交给宿主的帧数估算，尚未测量扬声器延迟、暂停后的排队行为或压缩音频直通。

iOS 的自定义间距跟随视图，隐藏时不参与计算，重排时保留，从 arrangedSubviews 移除后清除。系统间距暂按 8 点边缘间距估算。鸿蒙调度限制见[原生线程说明](harmony-native-coverage.md#原生线程)。

## 帧调度、线程计时与有序集合

用 Android SDK 35 编译 `mobile/tests/frame-callbacks/build.sh "$work/frames.apk"`，导出 `WASMANY_FRAME_CALLBACKS_APK="$work/frames.apk"`。执行 `go test ./pkg/android/rt -run 'TestFrame|TestThreadClock|TestTreeSet|TestJavaRandom|TestSecureRandom'` 和 `node mobile/tests/frame-callbacks/browser.cjs`。浏览器检查立即和延迟回调、撤销、页面退到后台后的恢复、空闲期间的消息数量和监听器移除。只有 Java 帧回调的页面按需请求刷新。原生绘图表面仍可持续刷新。

- FrameMetrics 记录运行时侧的动画、测量布局和绘图时间。GPU 与合成器阶段不可测时返回 -1。帧时间线按 60 Hz 估算，应用同时注册多个回调时共享该帧时间。每个窗口监听器最多保留一次未送达通知，后续遗漏次数随通知传递。Handler 沿用运行时现有队列。
- `SystemClock.currentThreadTimeMillis` 和 `Debug.threadCpuTimeNanos` 按逻辑 Java 线程累加持有解释器锁的时间。切换线程或让锁时停止计时。宿主调度和持锁期间的系统调用会影响估计值，无法代替内核的 CPU 计数器。
- TreeSet 通过比较器维护有序切片，邻近元素查找使用二分查找。反向视图共享底层集合，中间插入和删除需要移动元素。尚未覆盖范围视图。
- 普通 Random 以实例为单位保留序列和已缓存的高斯值，Activity 状态恢复时可继续取值。SecureRandom 使用宿主安全随机源。

## IPA 子目录资源和 SQLite

`go test ./pkg/ios/frameworks -run TestSQLiteCopyPackagedDatabase` 将带记录的 SQLite 数据库放进 IPA 子目录，通过 NSBundle 的路径与文件 URL 查找，再复制到 Documents。原件和副本都以只读方式打开并核对记录。Wasm 复查使用下列命令。

```bash
WASMANY_SQLITE_RUNTIME_DIR="$PWD/web/runtime" GOOS=js GOARCH=wasm \
  go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" \
  -run TestSQLiteCopyPackagedDatabase ./pkg/ios/frameworks
```

### Android local services

Explicit intents can start and bind enabled services declared in the same app.
Callbacks run on the main queue. Clients sharing an intent filter share the
binder. The last release runs onUnbind before destruction, including when
stopSelfResult and activity teardown occur in the same queue turn. This does
not cover cross-process IPC, external services or foreground notifications.

Set `WASMANY_LOCAL_SERVICE_APK` to the APK built from `mobile/tests/local-service`
for the Go and browser lifecycle checks. The browser binds twice, checking
the binder value and that the service is recreated after release.

## Android 网页编码和反射、鸿蒙图像队列

- Android 的 String、NIO 和 WebView 文档共用 GB2312、GBK 映射。可使用 OpenJDK 21 在 pkg/android/rt 下执行 `go generate charset_gb.go` 重建映射。WebView 支持 data URL、loadData 和响应声明的编码。网页样例用无字节序标记的 UTF-16LE 传输主文档、脚本和嵌套样式表，核对内嵌、全屏和两个独立客户端。fetch 读取原始字节。文件页面尚无完整的 HTML 编码探测。
- 反射测试使用 Android SDK 编译的 DEX，区分公开和声明构造器，检查数组、基本类型拓宽、异常包装及初始化。还没有按实际调用方身份检查所有访问权限。
- 鸿蒙 NativeImage 支持同一原生模块内的软件窗口和 EGL 提交。回归覆盖帧监听、队列满时暂停接收、归还缓冲区和销毁。尚不支持外部 GPU 纹理、真实同步文件描述符及跨模块生产者。

复测前重新构建 mobile/tests/nativewindow 和 mobile/tests/webclient 的样例，分别设置 WASMANY_NATIVE_WINDOW_HAP 和 WASMANY_WEBCLIENT_APK。将 pkg/android/rt/testdata/ReflectConstructors.java 用 javac 和 d8 编译，设置 WASMANY_REFLECT_CONSTRUCTORS_DEX 指向 classes.dex。

```bash
go test -count=1 -run 'Test(GBCharset|WebView|WebResource|SDKReflectConstructors|CompiledNativeImageConsumer|NativeImageEGL)' ./pkg/android/rt ./pkg/harmony
node mobile/tests/preferences/browser.cjs --webclient "$WASMANY_WEBCLIENT_APK"
node mobile/tests/nativewindow/browser.cjs "$WASMANY_NATIVE_WINDOW_HAP"
```

当页面只含多个 WebView 时，最后加载的文档应保留其他可见窗口。用 `ANDROID_GUEST=webdata bash mobile/tests/layout/build.sh "$WASMANY_WEBDATA_APK"` 构建三窗口样例，运行 `node mobile/tests/preferences/browser.cjs --webdata "$WASMANY_WEBDATA_APK"`，检查 GB2312、Base64、GBK 纯文本分别显示。

## 多窗口通信、动态类、双轴滚动和 GIF

- Android 网页调用 Java 时按窗口编号和文档版本取接口。多个窗口可以同时注册同名对象。更新注册表从下一次导航生效。Java 的 evaluateJavascript 和 javascript URL 也按文档路由。零参数同步返回值仍取自首次快照，浏览器中的 evaluateJavascript 会把脚本结果转成 JSON 字符串并在主线程回调。无法序列化、执行异常、没有执行引擎或单个窗口待处理回调超过 128 个时返回字符串 null。导航换页和销毁会取消旧回调。重新构建 webclient 样例，验证两个同名接口分别保存状态，并核对包含中文标题和数组的 JSON 结果。
- Java 反射查找只接受已定义类及有效数组类型。将 pkg/android/rt/testdata 下 LoaderProbe.java 和 DynamicTarget.java **分别**用 javac 和 d8 编译，设置 WASMANY_LOADER_PROBE_DEX 与 WASMANY_LOADER_PAYLOAD_DEX。测试会先查询尚未注册的类，再从内存加载第二份 DEX。不同加载器暂时共享类命名空间。
- 普通 UIScrollView 接收浏览器双轴滚动，支持内容偏移、可见区域和滚动委托。表格和集合继续使用各自的虚拟列表。四边内容边距、负偏移和可见范围会同步到浏览器。自动调整按模拟窗口安全区计算，尚未覆盖导航栏、标签栏遮挡和布局变化时的边距回调。动画立即到达目标，尚未覆盖回弹和缩放。设置 WASMANY_IOS_SCROLL_VIEW_IPA 为 mobile/tests/scroll-view/ios 构建的 IPA，运行 mobile/tests/check-lifecycle.sh。
- 鸿蒙原生图片源支持 GIF 帧数、毫秒延迟和按索引合成。帧数上限为 1024，还会检查元数据、解码内存和工作量。可从足以覆盖画面的不透明帧重新开始合成。重新构建 nativepixelmap HAP，设置 WASMANY_NATIVE_PIXELMAP_HAP 后验证像素与延迟。尚未实现自动播放及 WebP、APNG 动图。

## 文件类加载与原生跟踪

- Android 在应用虚拟文件系统中按顺序查找 DEX、APK、JAR。文件加载器保留已有定义，父加载器优先。归档解析失败时不注册其中的部分 DEX。各加载器仍共享 VM 的类型表，不能同时运行同名类的多个版本。分别编译 `pkg/android/rt/testdata/loaderfiles` 下的目录，把 `WASMANY_LOADERFILES_DIR` 设为含各子目录的输出目录，每份 DEX 存在对应的 `dex/classes.dex` 中。运行 `go test ./pkg/android/rt -run 'Test(SDKFileClassLoaders|DexClassPath)'`。
- 鸿蒙 HiTrace 将同步区间和异步任务写入宿主 Go 执行跟踪。同步区间按虚拟线程嵌套，最多 32 层。异步任务按名称和任务号配对，每个运行时最多同时保留 128 项。未开启跟踪时不会创建任务。用本机 SDK 重建 nativepthread 样例并设置 `WASMANY_NATIVE_PTHREAD_HAP`，运行 `go test ./pkg/harmony -run NativeHiTrace` 核对记录和清理。未覆盖系统跟踪服务和线程优先级调度。

## 会话 Cookie 与鸿蒙滑块

Android 与 iOS 各应用实例使用独立内存存储，每个主机最多 128 条，整个实例最多 1024 条。按路径、Secure、过期时间和创建顺序选择。显式 Domain 只接受当前主机，暂不跨子域共享，不支持分区 Cookie、完整的跨站策略或跨重启持久化。

- Android WebView 仅向来宾应用的请求拦截器提供 Cookie。禁用凭据的 fetch 不会发送或保存 Cookie。应用返回的 Set-Cookie 不交给宿主浏览器。CookieManager 的 flush 不写磁盘。
- iOS 支持共享与临时会话、手动请求头、拒绝策略与多条 Set-Cookie。原生 HTTP 客户端在重定向时剥离原 Cookie，只处理最终响应。浏览器转发路径无法可靠确认最终地址，因此关闭自动收发。
- 鸿蒙 Slider 支持数值范围、步长、禁用、无障碍标签、触摸和键盘。拖动时控件实时预览，松手提交 End，点击和键盘提交 Click。未实现 Begin、Moving、竖向与自定义样式。样例使用 SDK 将 ArkUI 调用编译成 ABC。

用本机 SDK 构建 `mobile/tests/webclient`、`mobile/tests/ios-cookies`、`mobile/tests/arkslider` 样例后，分别将 APK、IPA 和 HAP 路径设为下面的环境变量。未指定路径且没有适用 SDK 时，部分测试会跳过。

```sh
ANDROID_GUEST=webclient bash mobile/tests/layout/build.sh "$WASMANY_WEBCLIENT_APK"
bash mobile/tests/ios-cookies/build.sh "$WASMANY_IOS_COOKIES_IPA"
bash mobile/tests/arkslider/build.sh "$(dirname "$WASMANY_ARKSLIDER_HAP")"  # 输出 arkslider.hap
go test -race ./internal/guestcookie
go test -v ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony -run 'Test(WebCookie|SDKWebClientCookies|SDKIOSCookies|IOS.*Cookie|CompiledArkSlider)'
go test ./internal/guestcookie -run '^$' -bench BenchmarkSessionHeader -benchmem -cpu 1 -count=3
node mobile/tests/arkslider/browser.cjs web/runtime/wasmany.wasm "$WASMANY_ARKSLIDER_HAP"
# 启动本地服务后运行
node mobile/tests/preferences/browser.cjs --webclient "$WASMANY_WEBCLIENT_APK"
```

## 类加载隔离、安全区列表、响应式状态与原生扩展补齐

### Android

- `DexClassLoader`、`PathClassLoader` 与 `InMemoryDexClassLoader` 使用独立的 `ClassScope` 命名空间，遵循双亲委派。两个兄弟加载器可同时加载并并发执行同名类的不同字节码版本，实例方法分派、`Class.forName(name, init, loader)`、`Class.getClassLoader()` 和 `IsAssignableFrom` 均按定义加载器隔离，动态类加载不再触发全局 `buildClassSnapshot` 重建。
- `RelativeLayout` 扩展为水平与垂直双遍有向无环图求解，支持全部 22 种布局规则、RTL 方向下的 `Start`/`End` 映射、`ALIGN_BASELINE` 基线对齐以及 XML 属性解析。出现循环依赖时按确定性顺序断开回边并继续布局其余控件。
- `SharedPreferences` 支持读取预设的 Android `shared_prefs/<name>.xml` 文件、遍历应用自定义 `java.util.Set` 实现，并在 `commit`/`apply` 实际修改键值或 `clear` 时按变更顺序回调 `OnSharedPreferenceChangeListener`。`TreeSet` 与 `ConcurrentSkipListSet` 支持共享底层存储的 `subSet`、`headSet`、`tailSet` 范围视图、边界检查与反向视图。WebView 本地文件与二进制响应增加前 1024 字节 HTML `<meta charset>` 与 `Content-Type` 嗅探。

### iOS

- `UIView` 与 `UIScrollView` 根据当前挂载的 `UINavigationController`（44 点半透明导航栏遮挡、不透明导航栏子视图下移与隐藏切换）、`UITabBarController`（49 点底部遮挡与 `hidesBottomBarWhenPushed`）以及 `additionalSafeAreaInsets` 动态重算 `safeAreaInsets` 与 `adjustedContentInset`，在边距变化时保持顶部贴靠偏移并触发 `viewSafeAreaInsetsDidChange`、`safeAreaInsetsDidChange` 和 `scrollViewDidChangeAdjustedContentInset:`。
- `UITableView` 支持 `UITableViewHeaderFooterView` 类与 `UINib` 注册复用、分区标题与自定义头尾视图、代理高度、`plain` 吸顶与 `grouped` 随内容滚动定位，以及展示和离屏回调。`UICollectionViewFlowLayout` 支持通过 `D0..D3` 读取 `insetForSectionAtIndex:` 并按分区应用独立边距、行距与项间距。`pkg/ios/nib` 新增 `bplist00` 格式 `NSKeyedArchiver`（`keyedobjects.nib`）解码，与现代 `NIBArchive` 共用视图实例化与 `IBOutlet` 连接链路。预热后的 7 项表格与集合滚动微基准均保持 `0 B/op, 0 allocs/op`。
- Swift 运行时补齐非空 `Set` 与 `NSSet` 双向桥接（`__RawSetStorage` 头字段、`_HashTable` 位图、`nextBucket` 探测与哈希分桶）、`NSArray`/`NSSet`/`NSDictionary` 的 `NSEnumerator` 遍历，以及标量类型（布尔、8 至 64 位有符号/无符号整数、单双精度浮点数）和 Objective-C 对象的 `Array` 桥接。`internal/guestcookie` 支持 RFC 6265 显式 `Domain` 跨子域共享，同时拒绝公共后缀和父域越权写入。

### 鸿蒙

- 原生加载器新增 `libqos.so`（主线程与 `pthread` 子线程独立记录 `0..5` 等级，不改动宿主线程优先级）和 `libimage_ndk.z.so` / `libimage_receiver_ndk.z.so`（`ImageReceiver` 表面帧入队、回调通知、`ReadNextImage`/`ReadLatestImage` 以及独立于 `PixelMap` 生命周期的 `ImageNative` 组件内存映射与释放）。
- `librawfile.z.so` 支持 32/64 位 `RawFileDescriptor` 获取与释放；`libc.so` 为其分配只读虚拟文件描述符，支持严格限制在资源字节区间内的 `read`、`pread`、`pread64`、`lseek`、`lseek64`、`fstat` 和 `close`，关闭 `RawFile` 句柄不会提前释放仍由虚拟描述符引用的按需解压数据。
- `libuv.so` 支持 `uv_timer_*`、`uv_now`、`uv_update_time` 与 `uv_poll_*`。托管事件循环上的定时器随宿主帧时钟推进，进入后台时暂停触发，恢复前台后将逾期重复周期合并为单次回调；`uv_poll_*` 支持监听打开的 rawfile 虚拟描述符可读状态。
- ArkUI `Slider` 支持 `Begin`、`Moving`、`End`、`Click` 四种变更模式、`Axis.Vertical` 纵向拖动、`reverse` 反向以及轨道和滑块颜色、厚度、步进刻度与提示属性。编译后的 ArkTS 组件支持 `@Watch` 属性变更回调（含重入深度上限保护）、`@ObjectLink`（`SynchedPropertyNesedObjectPU`）嵌套对象字段变更监听，以及与 N-API `napi_create_dataview`、`napi_is_dataview`、`napi_get_dataview_info` 零拷贝共享的 `DataView`。

```sh
go test -race ./internal/guestcookie ./pkg/android/vm ./pkg/android/rt ./pkg/ios/nib ./pkg/ios/objc ./pkg/ios/frameworks ./pkg/harmony
go test -p 1 -cpu 1 -run '^$' -bench 'Benchmark(Table|Collection).*Scroll$' -benchmem ./pkg/ios/frameworks
```
