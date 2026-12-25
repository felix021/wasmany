# ARM64 引擎第二轮计划（v0.6.12）

基线：v0.6.11（`43c9fda`）。本文只是计划，不含代码改动。各节状态：`未完成` 表示尚未写入；「已验证」表示本轮实测或读码确认，「假设」表示未验证的推断。

## 0. 结论摘要

未完成

## 1. 近堆 `hash` 内核回退

### 1.1 根因

测量方法（本节专用）：同一 Node 进程内同时加载两套引擎，预热 4 次后按 ABBA 交替跑 30 次，取「逐次配对比值的中位数」。这样机器的快/慢两种状态（实测同一内核在 ~2000 与 ~4900 MIPS 间整体切换，与引擎无关）对两边同时生效，比值稳定到 ±0.5%。跨进程的 `runk.js` 单次读数不能用来判断 10% 以内的差异。

已验证：

1. **热路径的 Wasm 完全相同。** 导出 `b4_hash` 主循环区域（guest `0x10000032c`–`0x100000388`，6 个基本块）在 v0.6.10 与 v0.6.11 下的模块并反汇编对比：`br_table` 分发、三次内存访问的第一级 heap 探测、`cmp x10,x9` 的完整 NZCV 物化、步数累加，逐条一致。差异只在冷路径和出口：
   - 出口：v0.6.10 在每个出口内联写回并 `return`；v0.6.11 把 `loc_pc`/`loc_reason` 设成局部变量后 `br` 到统一 epilogue（`arm64_dbt.cpp:1115-1121`、`1142-1160`，`emit_module` 的 exit label 在 `2826`）。
   - 慢路径：v0.6.11 的第三级探测从 `cpu->tlb_*` 读内存，helper 之后多一次 `call refill`（`arm64_dbt.cpp:1209-1227`、`1265`、`1308`）；v0.6.10 的 store 只有两级探测加一次 helper 调用。
2. **回退只出现在旧 V8。** 配对比值 v0.6.11 / v0.6.10，近堆 hash：Node 18.20.8（V8 10.2）0.922–0.934（5 次）；Node 22.22.0 为 1.004；Node 24.20.0 为 1.013–1.017。评审的 0.90x 是 Node 18 的数字，可复现；Node 22/24 上不存在回退。
3. **原因是统一出口，不是 TLB 探测。** 在临时目录用同一工具链构建的变体（Node 18，近堆 hash，对 v0.6.10 的配对比值，各 2 次）：

   | 变体 | 比值 |
   |---|---|
   | v0：v0.6.11 源码原样重建 | 0.922 / 0.927 |
   | A：去掉 TLB 探测和 `refill` 调用 | 0.959 / 0.966 |
   | B：只去掉 `refill` 调用 | 0.958 / 0.958 |
   | C：每个出口内联 epilogue + `return`（v0.6.10 的形状） | 0.994 / 0.969 / 0.996 / 0.988 |
   | G：出口用块结果传值（`pc \| reason<<56`），保留统一 epilogue | 0.996 / 0.993 |
   | D：C + 去掉 `refill` | 0.932 / 0.933 |
   | H：G + 去掉 `refill` | 0.966 / 0.966 |

   A 与 B 相同，说明探测本身不花钱；C 与 G 都回到 ≥0.99，说明主因是 `loc_pc`/`loc_reason` 这两个在循环内被赋值、在循环外被读取的局部变量。D、H 比 C、G 更差，说明各项不可叠加：V8 10.2 的寄存器分配对循环内冷路径的形状很敏感。Node 24 上 v0/C/G/D/H 对 v0.6.10 的比值为 1.014–1.021，互相无差别。
4. **该内核不受 JIT 代码质量限制。** Node 24 下 `--liftoff --no-wasm-tier-up`（只用基线编译器）近堆 hash 为 4641–4836 MIPS，与默认配置同一时段的 4232–4936 重合。

假设（未验证）：V8 10.2 的 TurboFan 为循环内赋值的局部变量在循环头建 phi，`loc_pc`/`loc_reason` 因而在整个循环内占用寄存器并在回边产生移动；Turboshaft（Node 22 起）消掉了它们。没有看 V8 生成的机器码。

### 1.2 改动

- `pkg/cpu/arm64cpp/arm64_dbt.cpp`：采用变体 G。exit label 的块类型改为 `i64`；`emit_exit`/`emit_exit_static`/`emit_budget_check`/`emit_via_tier1` 在 `br` 前把 `pc | (uint64(reason) << 56)` 压栈；epilogue 开头 `local.set` 到一个临时量，写回 `pc & 0x00ffffffffffffff`，返回 `>> 56`。删除 `loc_reason` 及 prologue 里对它的初始化。统一 epilogue 保留，代码体积不回涨（C 方案每个出口多 10 条 store）。
- `refill` 调用保持不变（去掉它在 G 上反而变慢，且远堆依赖它）。
- 不为 Node 18 再做别的形状调整：Node 18 已停止维护，浏览器目标的 V8 远新于 10.2。

### 1.3 风险

- guest PC 必须 < 2^56：三个平台的地址都 < 2^48，`wasmany_dbt_compile` 入口加一条 `start_pc >> 56` 则拒绝编译的检查。
- 块结果类型要求所有出口路径栈高度一致；`emit_via_tier1` 的 `br` 在 `if` 内，需逐个出口点过 `WebAssembly.validate`（现有 `engine_tiers_test.go` 的随机循环测试会覆盖）。
- 1.1x 的延伸目标大概率达不到：见 1.1 第 4 点，瓶颈不在生成的代码。不为它安排工作；若要试，唯一候选是把 `cmp`…`b.eq` 之间隔了 3 条指令时的完整 NZCV 物化改为延迟求值（见第 9 节）。

### 1.4 验收

- Node 18 与 Node 24，近堆 `b4_hash`，进程内配对比值（30 次）对 v0.6.10 ≥ 0.98（Node 18）且 ≥ 1.00（Node 24）。
- 其余 9 个内核，近堆与远堆，对 v0.6.11 的配对比值 ≥ 0.97。
- `engine_tiers_test.go`、`hwvectors_test.go`、`go_js_engine_exec.cjs`（dbt 与 tier1 两种模式）全过；`fuzz.js mix 20000 <seed> 8` 的 Tier-1/Tier-2 差异（`MIN=1`）不增加。

其余内核在变体 G 下的回归检查：未完成。

## 2. 与 M3 硬件的残余差异（FPCR/FPSR、BF16、sNaN、NaN payload、未映射访问）

### 2.1 实测分类

fuzzer 比较什么（读 `fuzz.js`/`native.c` 确认）：

- `mix` 每个用例 8 条指令，从 int/simd/mem 三类生成器抽取，且只保留在本机单独执行不触发信号的指令。内存类指令的基址固定为 X15，指向 4096 字节窗口的中点。
- 比较 X0–X28（跳过 X18）、NZCV 高 4 位、V0–V31 全 128 位、4096 字节内存窗口。
- **不比较** FPSR、FPCR、SP、X29/X30；生成器不产生 `MSR`/`MRS`，FPCR 始终是默认值。因此 FPCR/FPSR 的缺失**不可能**出现在这些残差里。
- **视为相等**：V 寄存器的某个 64 位半区，只要按 f64、2×f32 或 4×f16 任一种划分后「NaN 的位置相同、非 NaN 的通道逐位相同」即算相等。NaN 的符号、quiet 位、payload 全部忽略。内存和通用寄存器逐位比较。
- BF16 被生成器过滤（`bf()`），但过滤表漏了 `BFMLALB/BFMLALT` 的向量形式（`0x2ec0fc00`/`0x6ec0fc00`）。
- 引擎返回非 1（未处理指令等）计入 `un1/un2`，不计入 `bad`。

样本：种子 101–112，共 240,000 个序列（v0.6.11 核心）。每个失败用例对真机逐条删除指令做最小化（临时脚本，不入库）。

| 类别 | 数量 | 每 20,000 | 最小化后的形态 |
|---|---:|---:|---|
| A. `FMAXNM`/`FMINNM`/`FMAXNMP`/`FMINNMP`/`FMAXNMV` 遇到 sNaN | 90 | 7.5 | 单条指令（87 例）或加一条取数（3 例）。硬件返回被 quiet 的 sNaN，引擎返回另一个操作数。标量、向量、成对、FP16 都有 |
| B. 乘加类指令产生的 NaN 位模式不对，再被整数/存储指令观察到 | 60 | 5.0 | 两条指令：`FCMLA`（37）、`FMADD/FMSUB/FNMADD/FNMSUB`（9）、`FMLA/FMLS`（7）、`FMLAL/FMLSL(2)`（7），后接 `STR/STP/STNP` 或整数 SIMD 指令 |
| 结果错误合计（`bad1`） | 150 | 12.5 | 每个种子 6–17 |
| U. 未处理指令 `BFMLALB/T` 向量形式 | 260 | 21.7 | Tier-1 返回 `EXIT_UNHANDLED_INS`；fuzzer 过滤表的漏洞让它进了样本 |

- 150 例全部归入 A 或 B，没有第三类。Tier-1 与 Tier-2 的 `bad` 在 12 个种子里只差 2 例（均为 B 类的 NaN 符号）。
- 发布说明里的归因有三项不成立：没有任何一例来自 FPCR/FPSR（fuzzer 不比较也不设置）；没有任何一例来自未映射读（所有访问都落在映射内）；BF16 只表现为「未处理」，不是结果错误。
- **被容忍掉的差异比报告的大一个数量级。** 每 20,000 个序列有 134–182 个只在 NaN 位模式上不同（`nan1`）。对种子 101、102 的 311 例做同样的最小化：`FCMLA` 181（58%），`FMADD` 族 52，`FMLA/FMLS` 25，`FMLAL/FMLSL` 22，`FMULX` 7，`FMUL`（按元素）5，`FSUB`（向量）6，其它两条指令组合 13。B 类就是这批差异流到内存或整数指令后的可见部分。
- 差异的三种具体形态（均来自最小化输出）：默认 NaN 的符号反了（要 `7fc00000` 得 `ffc00000`，或相反）；应传播某个输入 NaN 却给了另一个输入或默认 NaN；FP16→FP32 扩展时 payload 位置不同（要 `ffffffff` 得 `ffffe000`）。

设计部分（FPCR/FPSR、BF16、sNaN、NaN 传播、缺页策略）：未完成。

## 3. Go 回退解释器不支持的 535 个硬件向量

未完成

## 4. Go 调用边界（EXIT_TRAMPOLINE -> Go -> handler）

### 4.1 现状（读码确认，未测耗时）

公共路径（iOS 与 Android 共用 `pkg/ios/arm64/cpu.go:266-353` 的 `runUntilCpp`）：

1. Tier-1 每条指令前检查 `pc >= tramp`（`arm64_interp.cpp:3891`），分发器 `wasmany_arm64_exec` 在 `4198` 检查。Tier-2 没有自己的 trampoline 出口：跳出区域时以 `EXIT_CONTINUE` 回到分发器（`arm64_dbt.cpp:1563`、`2040`），由分发器返回 2。
2. `arm64-engine.js:245-246` 对 HOT_PC/IC_IVAU 之外的原因直接返回 Go。
3. Go 侧 `syncFromCpp`（`cpu.go:225-245`）**整份复制** X[31]、SP、PC、V[32][2]、NZCV、独占监视器、步数；调用 `c.OnTrap`（`280-285`）；handler 未改 PC 则 `PC = X30`（`288`）；每 1024 次 trap 或一个步数量子调一次 `guesttime.Yield`；然后 `syncToCpp`（`188-223`）再整份复制一次，`bridge_wasm.go:66-88` 做一次 6 参数的 `jsRunFn.Invoke`。
4. 每次「返回 guest」的宿主调用固定成本：2 次全量状态复制（X+V 即 760 字节）、1 次 Go→JS `Invoke`、1 次 JS→core 调用、JS 侧 1 次 Map 查找与 6 次 `readU64`。

iOS（`pkg/ios/objc/runtime.go`）：

- C 导入：`id = (pc - ImportBase)/4` → `rt.Img.ImportByID[id]`（map）→ `rt.SymbolHandlers[sym.Name]`（**按名字字符串查 map**）→ `fn(rt)`（`1089-1097`）。ID 从 0 起稠密，已有平行切片 `img.Imports`（`pkg/ios/macho/loader.go:342-363`）。分发器内无锁、无 defer、无分配、无 watchdog。
- `objc_msgSend`（`dispatchMsgSend`，`1121-1203`）：选择子经 `SelByAddr[selPtr]` 缓存；类按「`ClassByAddr` → `HostObjs[ptr].Class` → guest isa」的顺序取，**Go 表优先于 guest 内存里的 isa**（`750-779`）；`LookupMethod` 沿 `Super` 逐级查 `Methods[sel]`（字符串键）。没有方法缓存。guest IMP 是尾跳（`PC = m.GuestIMP`，`1199`），宿主方法是直接 Go 调用。
- 会改变分发结果的点：`class_addMethod`/`class_replaceMethod`（`1625`/`1641`）、`method_setImplementation`/`method_exchangeImplementations`（`1874`/`1887`，原地改 `*MethodEntry`）、`objc_allocateClassPair`/`registerClassPair`/`disposeClassPair`（`1581`/`1609`/`1620`）、`AddMethod`/`AddClassMethod`（`290`/`303`）、`EnsureClassForMetadata`（`716`）、`HostObjs` 的增删（含地址复用，`navigation_memory.go:193`）、`+initialize` 状态。未实现 `object_setClass` 与 KVO isa-swizzling。
- 分配器与引用计数都是 Go 状态：`mem.Memory` 的 `allocs map[ptr]size`、`freeList map[size][]ptr`、bump 指针，受 `mu` 保护（`pkg/ios/mem/mem.go:44-76`、`292-371`、`423`）；`retain`/`release` 只改 `HostObj.Retains`（`runtime.go:2490-2500`）；`objc_autorelease*`、`objc_retainAutoreleased*`、`objc_opt_self`、`swift_retain/release` 是只保留 X0 的空操作。
- `memcpy`/`memmove` 走 `ReadBytes`（**克隆 n 字节**）+ `WriteBytes`；`memcmp` 克隆两次；`memset`/`bzero` 跨堆段时静默不做；`strncmp` 逐字节 `Read8`（`frameworks/libsystem.go:76-109`、`cstring_search.go:17-25`、`bsd_net.go:1466`）。

Android（`pkg/android/elfjni`）：

- 按地址分发：`onTrap`（`runtime.go:489-577`）先 `isClosed()`、`threadActivity.Add(1)`、`trapMu.RLock`、`traps[pc]`。叶子路径（`leafTraps[pc]`，含 malloc/calloc/realloc/memcpy/memmove/memset/memcmp/memchr/strlen/strcmp/strncmp）直接调用；非叶子路径（含 **`free`**、`operator new/delete`、`pthread_mutex_*`）每次做一次 `runtime.Stack` 文本解析取 goroutine ID、两对互斥锁和一个 defer；JNI 函数再加 GIL，共三次 `runtime.Stack`。
- trap 地址不是单一稠密区间：合成 `libc.so` 在 `0x7f80000000` 另有一组（`syself.go:320-357`）。应用自带的 libc 符号可以胜过宿主实现（`elf.go:588-670`）。
- `TraceTraps` 打开时叶子路径关闭。

### 4.2 本轮增量：核内叶子例程 + 整数 handler 表

选这一项的理由：它不触碰任何 Go 拥有的状态，却能把最频繁的一类宿主调用（内存/字符串例程和空操作）的整个往返（两次全量复制、两次跨语言边界）消掉。另两个候选本轮不做，原因见 4.5。

设计：

1. **种类表。** `WasmAnyMemMap` 增加 `tramp_kind_ptr`/`tramp_kind_len`：Go 分配的字节数组，下标 `(pc - tramp_base) / 4`，值为例程编号，0 表示「回 Go」。Android 只覆盖主 trampoline 区间，合成 libc 区间保持 0。
2. **核内执行。** `run_tier1` 与 `wasmany_arm64_exec` 在 `pc >= tramp` 处先查表。非 0 时在 C++ 内执行并令 `pc = x30`，不退出。首批例程：`memcpy`/`memmove`（一律按 memmove 语义）、`memset`/`bzero`、`memcmp`、`memchr`、`strlen`、`strcmp`/`strncmp`，以及「保留 X0 直接返回」的空操作类（iOS 的 `objc_autorelease*`、`objc_retainAutoreleased*`、`objc_opt_self`、`swift_retain`/`swift_release`）。Tier-2 不用改：它本来就经分发器出区域。
3. **回退规则。** 例程开始前用 `MemMap` 把源、目的整段解析成宿主指针；任何一段不在同一区域内、未映射、落在只读前缀内、或长度超过上限（建议 1 MiB），就不做任何修改，照旧返回 `EXIT_TRAMPOLINE` 由 Go handler 处理。这样跨段 `memset` 的静默行为、Android `memcpy` 不查只读的行为都由原 handler 保持。
4. **步数。** 每次例程计 `1 + n/16` 步并计入预算，长拷贝不会饿死 `guesttime.Yield`。
5. **整数 handler 表（Go 侧）。** iOS 在 `AttachImage` 后建 `handlersByID []func(*Runtime)`，`handleTrap` 用下标取代两次 map 查找；`SymbolHandlers` 的写入统一经一个 setter，同时更新切片和种类表。

### 4.3 失效与正确性规则

- 种类表项只在「该符号当前绑定的 Go handler 就是内置的那一个」时为非 0。任何对 `SymbolHandlers[name]`/`traps[addr]` 的后续注册（例如 `bsd_net.go` 后注册的 `strncmp` 覆盖前一个）都必须清零或重设对应项。实现上以函数身份比较为准，不以名字为准。
- Android 上若符号解析到应用自带的实现，本来就不经过 trampoline，表不受影响。
- 跟踪与钩子：`TraceTraps`、`-trace-filter`、`TraceObjC` 任一打开时整表清零。`progressSteps`（`cpu.go:283`）与 Android 的 `threadActivity`、`isClosed()` 由核内例程跳过：存活检测改为同时看步数增量；关闭检查推迟到下一次真实退出（步数预算保证有上限）。这两点要在实现时加测试。
- 方法调配、类变更与本增量无关（不缓存分发）。分配器状态不动：`malloc`/`free`/`calloc`/`realloc` 仍回 Go。
- 空操作类只收录 Go handler 体确实为空的符号；`objc_retain`/`objc_release` 会改 `HostObj.Retains`，不收录。

### 4.4 微基准与目标

- guest 侧：一个 C 文件（放 `pkg/ios/arm64/testdata`），每个循环调用一个导入符号 N 次：`strlen`（16 字节串）、`memcpy`（64 字节）、`memset`（256 字节）、`memcmp`（32 字节）、一个空操作符号、以及一个保持回 Go 的对照符号；另有一个不调用的空循环用于扣除循环开销。
- 宿主侧：Go benchmark，经 `web/tests/go_js_engine_exec.cjs` 以 js/wasm 运行（真实的 Go↔JS↔core 往返），报告「每次宿主调用纳秒数 =（有调用循环 − 空循环）/ N」。dbt 与 tier1 两种模式都跑，中位数取 7 次。
- 目标：核内命中的例程每次调用 ≤ 对照符号的 1/10，且 `strlen(16)` 绝对值 ≤ 100 ns；对照符号（回 Go 路径）因整数表不慢于基线。
- **基线未测量**：当前每次往返的纳秒数本计划没有实测值，上述 1/10 是按「两次 760 字节复制 + 一次 `Invoke`」估计的假设，第一步先把基线测出来再确认目标。

### 4.5 本轮不做的两个候选及其前提

- **核内 `objc_msgSend` 方法缓存。** 命中判断需要「接收者 → 类」，而现在 Go 表优先于 guest isa，核内看不到 `HostObjs`。要做必须先满足：缓存键用 guest 内存里的 isa 字与选择子指针；只在 Go 侧这次分发走的是「读 guest isa」分支、方法是 guest IMP、类已 `Initialized` 时填充；4.1 列出的每个变更点、以及任何「登记进 `HostObjs` 且其 `Class` 与内存 isa 不一致」的对象出现时，递增一个全局代数使整表失效。本轮只在 Go 侧加这个代数计数器并统计「若有缓存可命中的比例」，为下一轮提供数据。
- **核内 `malloc`/`free`。** 分配器状态是 Go map，要么搬进线性内存，要么双写；两者都改变 `mem.Memory` 的并发模型（`mu`、`heapMapMu`、`regionGen`）。不在本轮范围。

## 5. 真实 .ipa / .apk / .hap 测试

未完成

## 6. pkg/harmony 遗留问题

未完成

## 7. GCC 与 Linux

未完成

## 8. 性能目标与测量方法

未完成

## 9. 本轮可做的其它引擎优化（至多三项）

未完成

## 10. 实施顺序与关卡

未完成

## 11. 本轮明确不做

未完成
