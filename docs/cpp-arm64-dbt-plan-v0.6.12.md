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

### 2.2 现状（读码确认）

- 三个引擎都没有 FPCR/FPSR 状态。`MRS` 对未知系统寄存器返回 0，`MSR` 静默丢弃（`arm64_interp.cpp:1197-1237`）：guest 写 FPCR 无效，读 FPSR 恒为 0。
- Tier-2 的标量 `FMAXNM`/`FMINNM` 用 `select(rn, rm, rn==rn)` 把任何 NaN 都当作「输」（`arm64_dbt_simd.inc:851-856`）；Tier-1 的 `fp_maxnm`（`arm64_interp.cpp:171-180`）在转成 double 之后才判断，单精度与半精度的 sNaN 在转换时已被 quiet。
- 乘加用「double 里算乘积再修正」（`fp_fused`，`249-257`）或软件 `fp_fma64`（`184-244`）；NaN 输入时直接落到宿主的 `a*b + c`（`187`、`250-251`），优先级是「乘积的 NaN」，ARM 是「加数优先、sNaN 优先」。
- 未映射读返回 0、写被丢弃，两层与 Go 一致（`arm64_interp.cpp:901-936`，`pkg/ios/mem/mem.go:968-984`、`1054-1073`）。`WASMANY_EXIT_MEM_MISS` 已定义但从不产生；只有取指失败或指令字为 0 才报 `EXIT_FAULT`（`3903-3926`）。
- 对 guest 通告的特性：Android `AT_HWCAP = 0x3`（仅 FP、ASIMD，`elfjni/bionic.go:2582`）；iOS 的 `sysctlbyname("hw.optional.*")` 返回 -1（`frameworks/libsystem.go:1375-1398`）。做运行时检测的库因此不会走 FP16、DotProd、BF16 等路径，只有静态编译进这些指令的代码才会执行到。
- 本机 M3 的相关特性（`sysctl hw.optional.arm.*`）：`FEAT_AFP=1`、`FEAT_BF16=1`、`FEAT_EBF16=0`、`FEAT_FP16=1`、`FEAT_FCMA=1`、`FEAT_FRINTTS=1`。

### 2.3 设计

**(a) NaN 规则统一成一个按位 helper（解决 A、B 两类和被容忍的差异）。**

- `arm64_interp.cpp` 新增 `fp_nan2(a_bits, b_bits, width)`、`fp_nan3(addend, a, b, width)`（即 Arm 伪代码的 `FPProcessNaNs`/`FPProcessNaNs3`：sNaN 优先并 quiet，其次按操作数顺序取 qNaN；乘加里加数排第一；`Inf×0 + qNaN` 给默认 NaN）与 `fp_default_nan(width)`（符号为 0）。`FPCR.DN=1` 时一律默认 NaN。全部在**原始位宽**上判断，不经过 double 转换。
- `FMAXNM`/`FMINNM` 系列：恰有一个操作数是 qNaN 时取另一个；否则任何 NaN 走 `fp_nan2`。
- 所有浮点运算的结果路径改为「先按现在的方式算；结果是 NaN 时（冷路径）丢弃宿主给的位模式，用 helper 从操作数重算」。`FCMLA`/`FCADD` 按伪代码先对元素做 `FPNeg`（会翻转 NaN 的符号）再进 `FPMulAdd`；`FMLAL`/`FMLSL` 的半精度操作数按 `FPConvertNaN` 扩展。
- Tier-1 与 Go 解释器（`pkg/ios/arm64/fp.go`）无条件这样做。这同时消除 x86-64 宿主（cgo、桌面浏览器里的 core.wasm）与 ARM 宿主的差异，见第 7 节。
- Tier-2 的代价控制：
  - 乘加族、`FCMLA`、`FMULX`、`FMLAL`、`FMAXNM` 族：快路径后加一次「结果或操作数是否含 NaN」的判断（标量 `x != x`，向量 `v128.any_true(fNxM.ne(r, r))`），为真则走 `emit_via_tier1` 让 Tier-1 重做这条指令。这些指令本来就不是单条 Wasm 指令，多一次比较的相对代价小。
  - 普通 `FADD/FSUB/FMUL/FDIV/FSQRT`：Wasm 规范不规定 NaN 位模式，实际取决于宿主指令。引擎初始化时做一次宿主探测（`Inf−Inf` 的符号位、双 qNaN 时传播哪一个、sNaN 是否被 quiet 并优先），结果作为编译选项传给 `wasmany_dbt_compile`。宿主与 ARM 一致时（Apple Silicon、Android、iOS）这些指令保持裸发射，**零代价**；不一致时（x86）加同样的 NaN 检查。被容忍样本里的 `FSUB`（向量）与按元素 `FMUL` 共 11 例发生在 ARM 宿主上，原因未查明（假设：发射时交换了操作数或用了取负再加），实现时逐例对照。
- 预算：`b9_float` 与 `b8_neon` 在 M3 上对 v0.6.11 的配对比值 ≥ 0.97。

**(b) FPCR。**

- `WasmAnyCPUState` 末尾追加 `uint32_t fpcr`（`0x380`）、`uint32_t fpsr`（`0x384`）；`types.go` 镜像、`dbt_test.go` 偏移检查、Go `CPU` 结构与 `syncToCpp/syncFromCpp` 同步增加。`MRS`/`MSR` 的 `FPCR`（`0x5a20`）、`FPSR`（`0x5a21`）读写这两个字段。新线程的初值：Darwin 为默认值，Linux `clone` 继承父线程；池化的 JNIEnv worker CPU 复用时必须重置。
- 建模的位：`RMode[23:22]`、`FZ[24]`、`DN[25]`、`FZ16[19]`。不建模并规定为「写入忽略、读回 0」：陷阱使能位 `[15:8]`、`AHP[26]`、`AH/FIZ/NEP[2:0]`（M3 有 `FEAT_AFP`，但引擎不向 guest 通告，guest 没有理由置位）、`EBF[13]`（M3 无 `FEAT_EBF16`）。这是文档化的边界。
- 快路径不变：`fpcr` 的建模位全 0 时，所有现有代码路径原样执行。
- 非默认时：
  - Tier-1 与 Go：浮点指令走慢路径。`DN`：NaN 结果换默认 NaN。`FZ`：输入的非规格化数当 0，舍入前为 tiny 的结果冲成带符号 0。`RMode`：加/减/乘/除/开方/乘加用无误差变换（`TwoSum`，以及基于现有 `fp_fma64` 的乘、除、开方余项）得到误差项的符号，再把最近舍入的结果调到指定方向；`FRINTI`、`FRINTX`、`SCVTF`/`UCVTF`、`FCVT`（缩窄）也受 `RMode` 控制。
  - Tier-2 **不为非默认 FPCR 生成代码**。`WasmAnyProfileFlags` 增加一位 `FP_SENSITIVE`，编译时区域内出现任何受 FPCR 影响的指令即置位（`wasmany_dbt_compile` 的元数据多带一个标志，`wasmany_profile_mark` 写入）。分发器 `wasmany_arm64_exec` 在 `fpcr` 非默认时跳过带该位的区域，改用 Tier-1；纯整数区域照常运行。`MSR FPCR` 在 Tier-2 里翻译成「经 `exec_one` 执行后以 `EXIT_CONTINUE` 结束区域」，保证模式切换一定经过分发器。
  - 代价：默认 FPCR 下为零（分发器只在已有的慢路径上多读一个字段）。设了 `FZ` 的线程（音频代码常见）其浮点区域退回 Tier-1；为 `FZ`/`DN` 生成专用 Tier-2 代码留到下一轮，前提是第 5 节的样本里确实出现。

**(c) FPSR。**

- 位：`IOC`、`DZC`、`OFC`、`UFC`、`IXC`、`IDC` 与 `QC`，全部是粘滞位。
- 无条件精确跟踪 `IXC` 与 `QC` 的代价不可接受（每条浮点指令要算误差项；Wasm 的饱和指令不报告是否饱和）。策略是**按可观察性开启**：
  - 映像加载和每次 Tier-2 翻译时扫描可执行段中的 `MRS Xt, FPSR`（`0xd53b4420 | rt`）；绑定导入时检查 `fetestexcept`、`fegetexceptflag`、`feholdexcept`、`feupdateenv`、`fegetenv`、`feraiseexcept` 等符号。两者都没有时 FPSR 不可观察，不做任何跟踪。
  - 一旦发现，该地址空间进入「精确标志」模式：浮点与饱和指令都算作 `FP_SENSITIVE`，在 Tier-1 执行并置位。`IOC/DZC/OFC/UFC/IDC` 由操作数与结果的分类得出，`IXC` 由 (b) 中同一套误差项得出，`QC` 在 Tier-1 的饱和路径里置位。
  - 相应的 Go handler（`fetestexcept` 等）改为读写 `cpu.fpsr`/`cpu.fpcr`。
- `MRS FPSR` 出现在数据里或运行时生成的代码里而未被扫描到的情形：翻译时再扫一次，Tier-1 执行到 `MRS FPSR` 时若模式未开则开启并记一条日志；此前累积的标志丢失，这是文档化的边界。

**(d) BF16。**

- 实现 `BFDOT`（向量、按元素）、`BFMMLA`、`BFMLALB/T`（向量、按元素）、`BFCVT`、`BFCVTN/BFCVTN2`，只在 Tier-1（`arm64_simd_ext.inc`）；Tier-2 经现有的 `exec_one` 回退执行。Go 解释器不实现（见第 3 节的边界）。
- 语义按 Arm 伪代码的 `BFDotAdd`/`BFMatMulAdd`/`BFMulAddH`，取 `EBF=0` 的分支（M3 无 `FEAT_EBF16`）。BF16 是单精度的高 16 位，扩展是精确的；两个乘积在 double 里精确，求和复用 `fp_fused` 的 round-to-odd 手法后再舍入到单精度。NaN 与舍入模式在 `EBF=0` 下的固定行为逐条对照伪代码，以真机结果为准。
- 优先级低于 (a)(b)：不向 guest 通告 BF16，真实应用几乎不会执行到。做它的理由是 fuzzer 里 21.7/20,000 的「未处理」，以及补全硬件向量。

**(e) 未映射访问的 fault。**

- 兼容性风险是实在的：框架 shim 返回 0 或未背书内存的宿主对象地址时，guest 读到 0 后「恰好」继续运行；改成 fault 会把这些被掩盖的缺口变成崩溃。有多少应用依赖这一点目前没有数据。
- 三档策略，放在 `WasmAnyMemMap` 的一个新字段 `fault_mode`，由 Go 按运行时设置：
  - `0` 兼容（本轮默认）：行为与现在完全相同。
  - `1` 审计：行为同 0，但在已有的解析失败慢路径上计数，并把前 N 条（PC、地址、大小、读/写）记入 Go 分配的环形缓冲区（`MemMap` 里放指针）。快路径零代价。CLI 摘要与 `arm64Stats` 输出计数。第 5 节的样本一律在审计档下跑。
  - `2` 严格：访问失败时不产生任何副作用（含基址回写），PC 停在该指令，`cpu->fault_addr` 记录地址，返回 `WASMANY_EXIT_MEM_MISS`。Go 侧：guest 注册了 `SIGSEGV`/`SIGBUS` 处理函数则投递，否则终止并输出诊断。Tier-2 的做法：helper 置 `cpu->fault_pending`，helper 调用之后的冷分支检查它并以 `MEM_MISS` 退出区域；检查只在冷路径上。前提是区域内「访问先于回写」的发射顺序成立（假设，实现时核对 `emit_insn` 的各寻址模式）。
- 默认档的切换不在本轮决定。规则：样本集在审计档下 `[0, 0x1000)` 之外的未映射访问计数为 0 的平台，下一轮可把默认档改为「空指针页严格、其余兼容」；否则先补 shim。
- 严格档本轮用于测试与 fuzz，并通过 `-fault=strict`（CLI）和 Worker 启动参数提供给使用者。

### 2.4 文件级改动

| 文件 | 改动 |
|---|---|
| `pkg/cpu/arm64cpp/arm64_abi.h`、`types.go`、`web/runtime/arm64-engine.js` | `fpcr`/`fpsr`/`fault_addr`/`fault_pending` 字段，`fault_mode` 与审计缓冲区指针，`FP_SENSITIVE` 标志，编译选项里的宿主 NaN 类型 |
| `arm64_interp.cpp`、`arm64_simd_ext.inc` | NaN helper 及全部浮点结果路径；`MRS/MSR FPCR/FPSR`；非默认 FPCR 的慢路径；精确标志模式；BF16；严格档 fault |
| `arm64_dbt.cpp`、`arm64_dbt_simd.inc` | 乘加族与 `FMAXNM` 族的 NaN 检查；宿主非 ARM 时普通运算的 NaN 检查；`FP_SENSITIVE` 标记；`MSR FPCR` 结束区域；helper 之后的 `fault_pending` 检查 |
| `pkg/ios/arm64/cpu.go`、`fp.go`、`isa_ext.go` | 同样的 NaN 规则、FPCR/FPSR 状态与同步、严格档 fault |
| `pkg/ios/mem`、`pkg/ios/frameworks`、`pkg/android/elfjni` | `fault_mode` 的设置与审计输出；fenv 系列 handler 读写 `fpcr`/`fpsr`；线程创建时的 FPCR 初值 |
| `pkg/ios/arm64/testdata/hwvectors.c` 与 `.bin` | 新增「结果为 NaN」、非默认 FPCR、FPSR、BF16 的向量（在 M3 上重新生成） |
| fuzz 工具（仓库外） | 修正 `bf()` 过滤表或直接去掉；新增严格 NaN 比较开关；新增 `fpcr` 类（随机 `RMode/FZ/DN`，比较 FPSR）与 `fault` 类 |

### 2.5 风险

- NaN helper 改动面覆盖所有浮点指令，容易在非 NaN 路径引入回归：靠 hwvectors（2,490 个）和 `int`/`simd`/`mem` 三类单指令 fuzz 守住。
- 宿主探测若误判（例如某浏览器的 Wasm 后端对标量与 SIMD 行为不同），ARM 宿主上会残留差异：探测同时覆盖标量 f32/f64 与 `f32x4`/`f64x2`，任何一项不符即按「不一致」处理。
- `RMode` 的无误差变换在溢出、下溢边界容易出错：新增向量必须覆盖最大有限数、最小规格化数、非规格化数附近。
- 「按可观察性开启 FPSR」依赖扫描；见 (c) 的边界。
- `FP_SENSITIVE` 让设置了 `FZ` 的线程变慢，可能是用户可见的性能回退：在第 5 节样本上统计 `MSR FPCR` 的出现次数和非默认 FPCR 下执行的步数占比。

### 2.6 验收

1. 现有口径（`fuzz.js <dir> mix 20000 <seed> 8`，种子 101–112）：每个种子 `bad1`、`bad2` ≤ 2，`un1`、`un2` = 0（去掉 BF16 过滤后）。
2. 严格 NaN 口径（NaN 也逐位比较，ARM 宿主）：同样 12 个种子，每个种子 Tier-1 与 Tier-2 的差异 ≤ 2；剩余的每一例最小化后写入文档并归因。
3. 新增 `fpcr` 类（随机 `RMode/FZ/DN`，比较 FPSR 的 7 个标志位）：Tier-1 每 20,000 个序列 ≤ 2；Tier-2 与 Tier-1 零差异。
4. 新增 `fault` 类（严格档）：真机收到 `SIGSEGV/SIGBUS` 的用例，引擎必须返回 `MEM_MISS` 且寄存器与内存和执行前一致；反之亦然。
5. hwvectors：新增向量在 `native`、`tier1`、`dbt` 三种模式下全过；Go 解释器对它支持的指令全过。
6. 性能：默认 FPCR、ARM 宿主下，10 个内核对 v0.6.11 的配对比值 ≥ 0.97。
7. 兼容档下，第 5 节样本的 UI 树与步数与改动前一致。

## 3. Go 回退解释器不支持的 535 个硬件向量

### 3.1 分类

方法（已验证）：在仓库副本里加一个临时测试，对 2,490 个向量逐个调用 `c.exec`，收集返回错误的指令字（恰好 535 个），反汇编后按指令类归并。12 类之和为 535。

| # | 指令类 | 数量 | 架构扩展 | 真实应用中出现的可能性 | 本轮 |
|---|---|---:|---|---|---|
| 1 | 饱和/舍入移位：`SQSHL`/`UQSHL`/`SQSHLU`（立即数与寄存器）、`SQRSHL`/`UQRSHL`、标量 `SRSHL`/`URSHL` | 89 | ARMv8.0 | 高：编解码器、图像缩放、定点 DSP | 实现 |
| 2 | 饱和/舍入缩窄移位：`SQSHRN`/`SQSHRUN`/`SQRSHRN`/`SQRSHRUN`/`UQSHRN`/`UQRSHRN`/`RSHRN`（含 `2` 形式与标量） | 70 | ARMv8.0 | 高：libjpeg-turbo、libwebp、libyuv、音频重采样 | 实现 |
| 3 | 饱和倍乘：`SQDMULH`/`SQRDMULH`（标量与按元素）、`SQDMULL`/`SQDMLAL`/`SQDMLSL`（含 `2`）、`SQRDMLAH`/`SQRDMLSH` | 68 | ARMv8.0；后两个为 v8.1 RDM（36 个） | 高（定点乘：Opus、WebRTC、量化推理）；RDM 部分中 | 实现（共用一个 helper） |
| 4 | 定点转换：带 `#fbits` 的 `SCVTF`/`UCVTF`/`FCVTZS`/`FCVTZU`（标量 SIMD 与向量） | 63 | ARMv8.0（其中 `.4h/.8h/h` 形式属 FP16） | 高：音频采样格式转换、定点与浮点互转 | 实现非 FP16 的形式 |
| 5 | 高半部缩窄算术：`ADDHN`/`SUBHN`/`RADDHN`/`RSUBHN`（含 `2`） | 24 | ARMv8.0 | 中高：libyuv、libwebp、alpha 混合 | 实现 |
| 6 | `TBX`（1–4 表） | 16 | ARMv8.0 | 中高：查表、字符分类、字节重排 | 实现 |
| 7 | 按元素的标量/向量浮点：`FMUL`/`FMLA`/`FMLS`/`FMULX` 的 `s`/`d`/`.2s`/`.4s` 按元素形式 | 8 | ARMv8.0 | 高：编译器对矩阵、向量数学的常规输出 | 实现 |
| 8 | 点积与矩阵乘：`SDOT`/`UDOT`、`USDOT`/`SUDOT`、`SMMLA`/`UMMLA`/`USMMLA` | 16 | v8.2 DotProd、v8.6 I8MM | 中（DotProd，推理库）；低（I8MM）。都靠运行时检测，而引擎不通告 | 实现 `SDOT`/`UDOT`（2 个）；其余 14 个列为边界 |
| 9 | 半精度算术（标量、向量、按元素；含 `FRINT*`、`FCVT*` 的 `h` 形式、`FMOV` 立即数 `.4h/.8h`） | 132 | v8.2 FP16 | 低：只在显式用 `_Float16` 或推理库的检测路径里 | 边界 |
| 10 | 复数：`FCADD`、`FCMLA` | 25 | v8.3 FCMA | 低 | 边界 |
| 11 | `FMLAL`/`FMLSL`（含 `2`，向量与按元素） | 16 | v8.2 FP16FML | 低 | 边界 |
| 12 | `FRINT32X/Z`、`FRINT64X/Z` | 8 | v8.5 FRINTTS | 低 | 边界 |

- 本轮实现：第 1–7 类全部（338 个中扣除第 4 类里的 FP16 形式）加 `SDOT`/`UDOT`。**第 4 类中 FP16 形式的确切个数未单独清点**，实现后以测试日志的「不支持」计数为准；预期从 535 降到约 200。
- 列为边界：FP16、FCMA、FP16FML、FRINTTS、I8MM，以及第 2 节的 BF16。理由：引擎不向 guest 通告这些扩展（Android `AT_HWCAP=0x3`，iOS `hw.optional.*` 返回 -1），C++ 核心已全部支持（BF16 在本轮补上），Go 解释器只在没有 C++ 核心时使用。
- 需要注意的不一致（已验证存在，影响未评估）：`pkg/hwsim/hwsim.go:957` 的 `/proc/cpuinfo` 文本通告了 `fphp asimdhp asimdrdm asimddp`，与 `AT_HWCAP=0x3` 矛盾。读 `/proc/cpuinfo` 做检测的库会在 Go 解释器下走到不支持的指令。改动：把该文本的特性行收敛到三个引擎共同支持的集合，并加一个测试断言「通告的特性 ⊆ Go 解释器支持的特性」。

### 3.2 改动

- `pkg/ios/arm64/isa_ext.go`（或新文件 `simd_sat.go`）：按「元素宽度 + 有无符号 + 舍入 + 饱和」参数化的通用 helper，覆盖第 1、2、3、5 类；`TBX`、定点转换、按元素浮点放进 `cpu.go`/`fp.go` 现有的解码分支。饱和时置 `FPSR.QC`（与第 2 节的字段一起落地）。
- `hwvectors_test.go`：`go` 子测试把「不支持」的指令字按类输出，并对计数设上限（实现后的实际值），防止回退。
- `docs/cpp-arm64-dbt-design.md` 7.3 节：把「Go 解释器缺更多扩展」改成上表的边界清单。

### 3.3 风险与验收

- 风险：饱和与舍入的边界（移位量为 0、等于或超过元素宽度、负移位量）最容易错；每个 helper 用现有硬件向量和 `simd` 类单指令 fuzz（对 Go 解释器跑，需要给 fuzz 工具加一个 Go 引擎入口，或在 Go 测试里读同一批用例）验证。
- 验收：`TestHardwareVectors/go` 报告的不支持数 ≤ 205，且所有剩余项都属于上表的边界类（测试里断言）；Go 解释器执行的向量 0 个与硬件不符；`cpp_diff_test.go` 的 lockstep 对新指令 0 差异。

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

### 5.1 入口选择

| 入口 | 覆盖的引擎 | 用途 |
|---|---|---|
| `wasmany-cli -app <pkg> -ui -wait <ms>` | cgo Tier-1（默认）或 Go 解释器（`WASMANY_ENGINE=go`）。**从不执行 Tier-2**（`bridge_cgo.go:53` 的 `CompileDBT` 只产出字节） | 功能回归的主入口：快、无浏览器、日志可计数 |
| 浏览器 Worker + Playwright（`mobile/tests/offline-screen.cjs`、`android-screen.cjs`） | 真实的 Tier-1 + Tier-2（`web/worker.js:456` 默认 `dbt`） | Tier-2 在真实应用上的唯一入口；每个样本跑一次 `dbt`、一次 `tier1` |
| `go test`（`engine_tiers_test.go` 等） | 引擎本身 | 不加载应用，不能替代上面两项 |

每个样本三次运行：CLI + Go 解释器、CLI + cgo Tier-1、浏览器 `dbt`。前两者的 UI 树与步数应一致；浏览器结果与 CLI 的 UI 树比较首屏文本。

CLI 现状的限制（读码确认）：

- `.hap` 只做 `NewRuntime` + `ExportUI`，没有事件循环，`-wait` 与点击参数被忽略（`cmd/wasmany-cli/main.go:243-257`）。
- 退出码不反映 guest 异常、缺失 API 或点击未命中。没有整体超时，需外部 `timeout` 包裹。
- iOS 的 `[UNIMPL-SYM]`/`[UNIMPL-SEL]` 在 CLI 下**不输出**：`rt.LogFunc` 只在 `cmd/wasmany-wasm` 里设置。计数用的 `MissingSymLogged`/`MissingSelLogged` 已存在。

建议的最小改动（`cmd/wasmany-cli/main.go`）：设置 iOS 的 `LogFunc`；增加 `-summary-json <file>`，写出下面 5.2 的字段；增加 `-fail-on-guest-error`，guest 异常或步数超限时退出码非 0。

### 5.2 每次运行记录

- 样本：文件名、SHA-256、版本、许可证、来源 URL（来源清单放仓库外）。
- 引擎与模式、提交号、退出码、墙钟时间、是否超时。
- ARM64 步数、Dalvik 步数；浏览器下另记 `arm64Stats` 的 `tier1Steps`、`tier2Steps`、`compiledBlocks`、`blacklistedBlocks`、`compileErrors`、`invalidations`（证明 Tier-2 确实运行）。
- 去重后的缺失项计数与列表：`[UNIMPL]`、`[UNIMPL-SYM]`、`[UNIMPL-SEL]`、`[elf-unimpl]`、`[jni-unimpl]`、`[svc-unimpl]`、`[arm64-unimpl]`。
- 第一个 guest 异常或 fault（类型、PC、最近的导入符号）。
- UI 树：节点数、首屏可见文本的哈希；浏览器下加一张截图。
- 按 `docs/mobile-compatibility-review.md:17-25` 的五级标准给出到达的级别。

### 5.3 好样本的标准

- 许可证允许再分发（GPL/MIT/BSD/Apache），发布页提供预编译包并可固定到具体版本与哈希。
- 含 arm64 原生代码（`.ipa` 必然；`.apk` 要有 `lib/arm64-v8a/*.so`），启动路径不依赖登录、网络、Google 服务或 DRM。
- 首屏在几秒内出现且内容确定（可用文本断言），最好还有一个确定的交互（点一下得到可验证的变化）。
- 至少一个计算密集的原生路径（模拟器内核、象棋引擎、解谜生成器），这样 Tier-2 有东西可编译。
- 体积小（< 50 MB），UI 技术栈各不相同（UIKit、SwiftUI、View、Compose、NDK 自绘）。
- `.hap`：目前没有样本；需要一个带 `libs/arm64-v8a` 的开源 ArkTS 应用的预编译包，否则只能用 `mobile/tests` 里自建的包。

### 5.4 已有样本的基线（用户提供的观察，原因均未证实）

| 样本 | CLI 下的现象 |
|---|---|
| Mini vMac 2.6 `.ipa` | 日志报缺失 `+[UIStoryboard storyboardWithName:bundle:]`，之后 guest 执行 `BRK`；两者是否有因果关系未证实 |
| iSH build 813 `.ipa` | UI 根为空；原因未证实 |
| DroidFish 1.90 `.apk` | `initUI` 中 `ClassCastException`（`android.view.View` → `MoveListView`）；原因未证实 |
| Simon Tatham's Puzzles 149 `.apk` | `View.getHandler` 未实现导致 NPE；Compose 测量失败 |

这四项都是框架层缺口，不是引擎问题；本轮引擎工作不以修复它们为目标，只要求三种引擎模式下现象一致（同一缺失项、同一异常点）。任何只在某个模式下出现的差异按引擎缺陷处理。

## 6. pkg/harmony 遗留问题

### 6.1 步数上限

- 已验证：`native_test.go:111` 已改用 `maxNativeSteps`（`native.go:57`，50,000,000）；`maxArkSteps` 为 2,000,000（`abc_vm.go:269`）。
- **仍有遗留**：`native_pthread.go:28` 的 `pthreadMaxSteps = 2_000_000`。它是线程整个生命周期的累计上限（`c.Steps` 在时间片之间不清零，`411-432`），是主调用预算的 1/25。命中后线程被终止并报 `pthread exceeded 2000000 instructions`（`425`）；若在 `waitForPthread`（`393`）里命中且线程已分离，则没有任何诊断。它还限制 TLS 析构（`native_pthread_tls.go:164`）。
- 改动：`pthreadMaxSteps = maxNativeSteps`（或显式写成其分数并注释原因）；`waitForPthread` 路径补上诊断；`native_pthread_test.go:190` 的循环改成读常量。`pthreadQuantum`/`pthreadFrameSteps`/`pthreadWaitSteps` 是调度片，保持独立。是否故意保留 2M 没有找到说明，需维护者确认。
- 验收：`grep -n "2_000_000" pkg/harmony` 只剩 `maxArkSteps` 的定义；新增测试让一个 pthread 跑过 2M 步并正常结束。

### 6.2 池化的 ArkTS 帧

已验证：

- `pandaVal` 72 字节，`arkRegisterFrame` 为 `regs [256]` + `argv [3]`，共 18,648 字节（`abc_vm.go:41-51`、`102-105`）。帧按调用深度取槽，最外层退出时才还给 `sync.Pool`（`284-288`、`308-313`）。
- e9cab62 把 `clear(frame.regs[:used])` 改成全清是**正确的修复**：寄存器写指令的操作数是未检查的字节（`0x45` 在 `972`、`0x61` 在 `976`），可以写 0–255 任意寄存器，旧的 `NumVRegs+3+len(args)` 上界不成立。
- 没有发现任何在调用返回后仍指向 `frame.regs` 的切片：await 整份复制（`saved := *regs`，`383-384`），闭包和 promise 存的是 `pandaVal` 副本，词法环境自己分配槽（`499`），参数切片只在调用者存活期间别名调用者的帧。
- 代价：每次调用固定清 18,648 字节；改动前 10 个寄存器、2 个参数的方法只清约 1,296 字节，即约 14 倍。实际耗时未测。
- 次要的引用滞留：`drainJobs` 用 `append` 删除后尾部留有旧指针（`abc_async.go:28`），`popContainer` 截断 `ctx.stack` 不清零；两者寿命等于 ctx，ctx 不入池。每个挂起的 await 持有一份 18 KB 的寄存器副本，256 个作业上限下最多约 4.7 MB。

改动（`abc_vm.go`）：按帧记录寄存器写入的高水位（在 `0x44`/`0x45`/`0x61` 及其它写寄存器的路径上更新一个 `maxReg`），返回时 `clear(frame.regs[:maxReg+1])`；或者在方法加载时一次性校验所有寄存器操作数并算出每个方法的上界。前者改动小。`drainJobs`/`popContainer` 顺手清零尾部。

验收：新增 benchmark（深度 1 的小方法调用 10^6 次）显示每次调用清零字节数回到与寄存器数成正比；新增测试用一个写高位寄存器（> `NumVRegs+3+argc`）的方法验证下一次复用该槽的调用读到的是 undefined；现有 `pkg/harmony` 测试全过。

### 6.3 4096 步一次的 `guesttime.Yield`

已验证：

- `ctx.steps++` 只有一处（`abc_vm.go:334`），紧跟 `&4095` 判断，不会跳过。计数器按 ctx，每个动作或渲染新建 ctx；小于 4096 步的工作永不让出（无害）。
- js 上 `Yield` 距上次宿主回合不足 12 ms 时只是 `Gosched`，否则 `hostTurn()`：投递一个事件循环任务并阻塞在 `<-ready`（`internal/guesttime/yield_js.go`）。e9cab62 之后只保留一个待处理投递，回调一次唤醒所有等待者。
- 让出时持有的锁：`Runtime.mu`（`runtime.go:817`、`825`、`950`，`abc_snapshot.go:27`，`native_vsync.go:158`，`abc_ability.go:141`）与 `appSession.mu`（`cmd/wasmany-wasm/main.go:957`、`1342`、`1583`）。
- 重入：会执行 guest 代码的 Harmony RPC 都经 `makePromise` 起 goroutine 再等 `s.mu`（`main.go:114-129`），JS 处理函数立即返回，事件循环不被阻塞，让出的 goroutine 能恢复。第二个 goroutine 因此到不了同一个 ctx。保护来自这把互斥锁，ctx 自身没有重入检查。

风险（推断，未在浏览器复现）：在 `js.FuncOf` 处理函数里**同步**等锁或执行 VM 会卡死 Worker，因为让出的 goroutine 在等一个事件循环回调，而事件循环被这个处理函数占着。

1. `setClipboard` 在处理函数内直接 `sess.mu.Lock()`（`main.go:870-872`）。它若在某次 `hostTurn` 期间到达即死锁。Harmony 应用是否走得到这条路径未确定。
2. `getUI` 用 `TryLock`（`session_extra_impl.go:200-208`），动作进行中是安全的；但锁空闲且 `harmonyDirty` 为真时，它在处理函数内同步渲染 ArkTS，其中的让出会阻塞在 `<-ready`。`setBackgrounded(true)` 会留下这种状态（`main.go:965-968`）。`web/app.js` 里没有找到 `getUI` 的调用者。

e9cab62 之前纯 ArkTS 从不让出，所以这次提交把两个风险都放大了。

改动：

- `cmd/wasmany-wasm/main.go`：`setClipboard` 改走 `makePromise`（或 `TryLock` 失败时排队）；`getUI` 在需要渲染时也走异步路径。
- `internal/guesttime`：增加「同步处理函数深度」计数，`js.FuncOf` 的同步入口进入时加一；`hostTurn` 发现深度 > 0 时退化为 `Gosched` 并不阻塞。这是兜底，防止以后新增的同步处理函数再踩同一个坑。
- `pkg/harmony`：`pandaExecCtx` 加一个 `running` 标志，重入时直接报错，把现在隐含的互斥假设变成显式检查。

验收：新增 js/wasm 测试（经 `go_js_engine_exec.cjs`）：一个超过 12 ms 的 ArkTS 循环运行期间，从 JS 同步调用 `setClipboard` 与 `getUI`，测试在超时内完成且 UI 结果正确；`-race` 下 `pkg/harmony`、`internal/guesttime` 通过。

原生路径补充：`pthread` 时间片是 32K 步，C++ 引擎 50 万步的让出量子在其中永不触发；`waitForPthread` 可连续跑约 26 万步不让出。量级在毫秒内，本轮不改，只记录。

## 7. GCC 与 Linux

### 7.1 已知状态

- 用户提供：arm64 Ubuntu 24.04 上 GCC 13.3 基线通过 `pkg/ios/...`、`pkg/android/elfjni`、`pkg/harmony`（含需要 `aarch64-linux-gnu-gcc` 的测试）；Clang 18 通过 `ios/arm64`、`elfjni`、`harmony`。**x86-64 GCC 与 UBSan 尚未测试。**`pkg/linux` 的 `TestStaticMuslX86_64AndDynamicX86_64AndI386` 在 arm64 主机上失败，因为它假定宿主 `gcc` 产出 x86 代码。
- CI（`.github/workflows/ci.yml`）在 `ubuntu-latest`（x86-64）上跑，没有指定编译器，也没有 UBSan/ASan；cgo 核心因此是用 runner 默认的 g++ 构建的，需要交叉编译器的测试大概率被跳过（推断）。

### 7.2 可能的问题（读码确认位置；后果为推断，除非注明）

1. **浮点收缩。** cgo 标志是 `-std=c++17 -O3 -fno-exceptions -fno-rtti`（`bridge_cgo.go:6`），没有 `-ffp-contract=off`。防线只有 `arm64_interp.cpp:15-17` 的 `#pragma GCC optimize("fp-contract=off")`。GCC 对 C++ 默认 `fp-contract=fast`，而 `fp_fused`（`249-257`）的 `p = a*b; r = p + c` 一旦被收缩就算错。arm64 Linux 有硬件 FMA，是暴露面；x86-64 基线没有 FMA 指令，除非加 `-march=x86-64-v3`。改动：CXXFLAGS 显式加 `-ffp-contract=off`，pragma 保留。
2. **x86-64 的 NaN。** SSE 产生的默认 NaN 符号位为 1（ARM 为 0）；两个 NaN 操作数时 SSE 传播第一个操作数，ARM 优先 signalling NaN；GCC 还可能交换可交换运算的操作数。核心在这些位置直接用宿主算术且不规范化：标量 `2126-2134`，sqrt `2020`/`2038`/`3246`/`3270`，向量 `2851-2853`/`2873-2875`，按元素 `3300`/`3318`，FMA `187-188`/`250-251`，以及 `arm64_simd_ext.inc` 的 `55`、`178-185`、`253`、`387`、`510`、`569-570`。`hwvectors` 的向量刻意避开 NaN 结果，**抓不到**这一类。修复与第 2 节的 NaN 规范化是同一件事：做完 2.4 之后宿主差异自然消失。
3. **有符号 UB（e9cab62 同类的遗留）。** 负数左移：`arm64_interp.cpp:988`、`1131`、`1143`、`1154`、`1161`、`1533`，`arm64_dbt.cpp:263`、`276`、`286`、`296`、`1748`、`2143`、`2170`（GCC 有定义，UBSan 会报）。真正的 UB：`SMADDL`/`SMSUBL` 的有符号溢出（`1789-1790`），对 `INT64_MIN` 取负（`2781`、`2782`、`3459`）。全部改成先转无符号再运算。
4. **libm 回退。** x86-64 基线没有 SSE4.1 的舍入指令，`__builtin_ceil/floor/trunc/rint` 可能变成 libm 调用；结果应一致，只是慢。bridge 没有 LDFLAGS，若链接失败需加 `-lm`。
5. **非 GCC 特有的疑似缺陷（未运行验证）：** 向量 `FABS` 用 `f < 0.0 ? -f : f`（`arm64_interp.cpp:3244`、`3268`），-0.0 与负 NaN 不会被清符号位；应改为按位清除。放进 hwvectors 的补充向量里验证。
6. 未发现的问题：没有 `__attribute__`、向量扩展、`musttail`、计算 goto；内存访问与类型双关都走 `__builtin_memcpy`；没有对普通 `char` 的算术；只假定小端。`__int128` 在 `198` 与 `arm64_simd_ext.inc:9`/`140` 使用，GCC 的 64 位目标都支持。

### 7.3 验证步骤（在用户提供的 Linux VM 上）

1. x86-64 + GCC：`CC=gcc CXX=g++ go test -count=1 ./pkg/ios/... ./pkg/android/elfjni ./pkg/harmony ./pkg/cpu/...`，重点 `cpp_diff_test.go`、`hwvectors_test.go` 的 `native` 模式、`v066_isa_parity_test.go` 的 lockstep 用例。
2. UBSan：`CGO_CXXFLAGS="-fsanitize=undefined -fno-sanitize-recover=undefined -fno-omit-frame-pointer" CGO_LDFLAGS="-fsanitize=undefined"` 重跑第 1 步，GCC 与 Clang 各一次；期望 0 报告。
3. 收缩探测：`CGO_CXXFLAGS="-O3 -march=native"`（arm64 Linux）与 `-march=x86-64-v3`（x86-64）各跑一次 `hwvectors` 的 FMA 向量，结果必须与默认标志逐位相同。
4. NaN 专项：新增一组「结果为 NaN」的硬件向量（由 `testdata/hwvectors.c` 在 M3 上生成：Inf−Inf、0×Inf、0/0、sqrt(−1)、双 NaN 操作数、sNaN 操作数，标量与向量各一份），x86-64 上 `native` 模式必须逐位匹配。第 2 节完成前此项预期失败，作为第 2 节的验收之一。
5. `pkg/linux` 的那个测试：改成探测 `gcc -dumpmachine`，宿主不是 x86 时改用 `x86_64-linux-gnu-gcc`，找不到则 `t.Skip`。
6. CI：增加一个 `ubuntu-24.04-arm` 任务和一个 x86-64 UBSan 任务，把 `make build-arm64-core` 后的 `.wasm.gz` 与提交的文件比较（或至少在 C++ 改动时强制重建），因为 Node 侧测试加载的是已提交的核心。

验收：第 1–3 步在 x86-64 GCC、arm64 GCC、arm64 Clang 三种组合下全部通过且 UBSan 0 报告；第 4 步在第 2 节合入后通过。

## 8. 性能目标与测量方法

未完成

## 9. 本轮可做的其它引擎优化（至多三项）

未完成

## 10. 实施顺序与关卡

未完成

## 11. 本轮明确不做

未完成
