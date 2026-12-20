# Android 虚拟机对象布局与性能演进

## v0.7.0 导航时的对象回收

此前多个 Java 对象共用一块 Go 内存。只要有一个对象仍被引用，Go 就会保留整块内存和其中其他对象引用的页面。现在每个对象独立分配，小对象将字段与对象头放在同一次分配里。页面退出后，应用仍持有的引用继续有效，无引用的邻近对象可以独立回收。

[导航回归方法](mobile-compatibility-review.md#长时间导航后的存活对象)同时记录存活堆和 Wasm 容量。下文保留早期共享分配方案及其基准数据，不能用于推断当前版本的加速比。

## 1. 背景与性能瓶颈剖析

在 `v0.5.0` / `3c01583` 基线实现中，`pkg/android/vm` 的 Java 对象与 Dalvik 字节码解释器存在三类核心开销：

1. **`vm.Object` 单对象内存膨胀（约 20–30 倍于标准 JVM 对象头）与高频堆分配**：
   - 基线 `vm.Object` 结构体包含独立的 `sync.RWMutex`（24 B）、`Fields map[string]Val`（每实例初始化 `make(map[string]Val)` 桶结构约 320 B）、以及冗余的三套切片头（`ArrByte []byte`、`ArrInt []int64`、`ArrRef []*Object` 共 72 B）与 `UTF16 []uint16`（24 B）。
   - 单个 5 字段对象（3 个基本类型字段 + 2 个引用字段）实测占用 **`512.0 B/obj`**，每次 `NewObject` 触发 **3 次独立 Go 堆分配**，并导致 Go GC 在标记阶段扫描大量 `map` 哈希桶指针。
2. **字段读写锁竞争与字符串拼接哈希查找**：
   - 每次 `iget*` / `iput*` / `GetField` / `SetField` 都要加解锁每对象 `RWMutex`，并执行 `"Lpkg/Cls;.field"` 字符串查找与二次回退查找。
3. **解释器每帧分配与堆上 `Val` 写屏障开销**：
   - 每次方法调用分配 `[]Val` 寄存器切片（每槽位 16 B 且含 `*Object` 指针），导致纯整数算术运算也会触发寄存器槽位清零与 Go GC 指针写屏障；虚方法调用、类型检查（`check-cast` / `instance-of`）及 `java.lang.String` 常用方法（每次调用 `utf16.Encode([]rune(s))` 分配两份切片）进一步放大了分配与分发成本。

---

## 2. 核心架构设计

### 2.1 紧凑无锁 `vm.Object` 对象头（64 位 48 B / `wasm32` 32 B）

- **移除每对象 `sync.RWMutex` 与 `map[string]Val`**：同步语义统一由虚拟机可重入 GIL（单线程阶段零原子快路径，`SpawnThread` / `YieldGIL` 后粘性切换并发模式）与按对象 ID 懒加载的 `monitors map[uint64]*objMonitor` 承担。
- **多态复用 `Data any` 承载数组与宿主负载**：`[B`、`[I`/`[J`、`[Ljava/lang/Object;`、`java.lang.String` 统一复用单字段 `Data any` + `arrLen int32`（代理对字符串仅在存在 UTF-16 Surrogate 时将 `arrLen` 置为 `-1` 并存入稀疏表 `surrogateUTF16`），通过 `.Bytes()`、`.Ints()`、`.Refs()`、`.Len()` 提供类型安全访问。
- **相对字节偏移寻址（零内部指针）**：对象头仅保存 `primDelta uint32`、`refDelta uint32`、`fastPrimCap uint16`、`refCap uint16`，通过 `unsafe.Add(unsafe.Pointer(o), uintptr(o.primDelta)+slot*8)` 单条 `LEA` 指令直接读写字段，避免指向同块内部的 Go 指针。

```text
+-------------------+-------------------+------------+------------+
| Class *Class (8B) |   Data any (16B)  | ID uint32  | arrLen i32 |  0..31 B
+-------------------+-------------------+------------+------------+
| primDelta u32(4B) | refDelta u32 (4B) |fastPrim u16| refCap u16 | 32..47 B
+-------------------+-------------------+------------+------------+
  (在 GOARCH=wasm 32 位线性内存中总大小自动收缩至 32 Bytes)
```

### 2.2 32 KB `mcache` 同块分区的 `objChunk` Arena 与尾部 `noscan` 布局

```go
type objChunk struct {
    objs  [364]Object   // 17,472 B
    refs  [728]*Object  //  5,824 B (GC 精确扫描引用槽位)
    prims [1182]int64   //  9,456 B (位于 typ.PtrBytes 之后，Go GC 完全跳过扫描!)
} // Total = 32,752 B (+ 8B Go 1.24 mallocHeader = 32,760 B <= 32,768 B per-P mcache class 67)
```

- **适配 Go 1.24 `allocheaders` 无锁 `mcache` 上限**：含指针对象在 Go 1.24 中附带 8 字节 `mallocHeader`，将 `objChunk` 精确控制在 `32,752 B`（`32,752 + 8 = 32,760 B <= 32,768 B`），100% 命中 per-P 无锁 `mcache`，消除 `runtime.mallocgcLarge` 与 `systemstack` 切换。
- **GC `PtrBytes` 截断**：`prims [1182]int64` 置于结构体最尾部，位于最后一个指针字段 `refs` 之后，Go 运行时 `typ.PtrBytes` 自动在 `refs` 末尾截断，所有 Java `int`/`long`/`float`/`double`/`boolean` 字段对 Go GC 而言均为 **零扫描（`noscan`）内存**。

### 2.3 类静态布局表（`slotTable`）、64 路指针身份缓存与静态字段永久 `*Val` 单元

- **类继承链定长槽位编号**：`Class.ensureLayout()` 在类加载/初始化时递归汇总父类实例字段，将基本类型字段与引用字段分别紧凑编号为 `0..numPrims-1` 与 `0..numRefs-1`；未声明的宿主动态字段按需通过 COW `assignDynamicSlot` 扩展并溢出到稀疏表，兼容全部反射与宿主注入场景。
- **64 路 Fibonacci 指针哈希缓存（`Class.ptrCache` / `VM.clsPtrCache`）**：针对 Go 字符串字面量数据指针 `unsafe.StringData(name)` 建立 `[64]atomic.Pointer[ptrCacheItem]` 缓存，并用单次无符号比较 `it.fastPrim < o.fastPrimCap` 同时完成字段类型校验、越界检查与内联存储确认。
- **静态字段 `*Val` 单元化（`StaticCells`）**：将 `Class.StaticFields map[string]Val` 升级为地址永久稳定的 `*Val` 单元并缓存在 `dexCache` 中，使 Dalvik `sget*`/`sput*` 直接解引用指针，同时在写入基本类型静态字段时跳过 `Ref == nil` 的冗余指针赋值以规避 GC 写屏障。

### 2.4 双层（Tier-1 / Tier-2）Dalvik 执行引擎与栈上零写屏障寄存器帧

- **Tier-1 预解码无指针指令流与双轨寄存器池**：
  - 将变长 DEX `[]uint16` 预解码为 16 字节无指针 `fastInsn` 数组，分支偏移提前转换为指令索引 `ip`。
  - 复用 `frameArena` 中的双轨寄存器组（`regI` `int64` + `regR` `*Object`）与 64 层迭代调用栈 `[64]dexCallFrame`，消除递归 Go 栈帧与 `[]Val` 堆分配。
- **Tier-2 热点编译（`execCount == 2` 触发）与 `runTier2Hot` 零调用叶循环**：
  - **字段与分配指令快捷化（Quickening & Superinstructions）**：将 `iget*`/`iput*`/`new-instance` 编译为直接带槽位号的 `opIGetPrimQuick`、`opIPutPrimQuick`、`opIGetRefQuick`、`opIPutRefQuick`、`opNewInstanceFast`，并将同对象连续读写融合为双槽位超指令 `opIGetPrimQuick2`、`opIPutPrimQuick2`、`opIPutRefQuick2`。
  - **两层零拷贝参数代换内联（2-Level Zero-Copy Inlining）**：对无分支且不修改入参寄存器的构造器、Getter/Setter 与虚方法（由单态内联缓存 `opVirtGuardSubst` 守护），直接将调用方实参寄存器代换进被调方指令流，消除参数拷贝、`return` 与 `move-result`，并跨层传播 `new-instance` 非空证明以省去冗余 `null` 检查。
  - **投机类型守卫提升（Speculative Type-Guard Hoisting）**：当同一接收者寄存器在 `opVirtGuardSubst` 前紧邻 `check-cast` 与 `instance-of` 时，在编译期静态证明子类型关系并折叠进单次 `rcv.Class == guardCls` 指针比较，同时在 `fallbackIP` 完整保留原始指令以确保多态或 `null` 退化路径的异常栈与步数 100% 一致。
  - **纯栈 `[32]int64` / `[32]*Object` 寄存器帧与回边步数检查**：对于 `nRegs <= 32` 的热点方法，`runTier2Hot` 直接在当前 Go 栈帧上维护 `ri [32]int64` 与 `rr [32]*Object`，使所有引用寄存器写入 **100% 免除 Go GC 堆写屏障**；同时预计算 `maxLinearSteps`，仅在循环回边检查 `MaxSteps` 配额与 GIL 协作让出。
- **`java.lang.String` 零分配 UTF-8 / ASCII 快路径**：重写 `String.length()`、`isEmpty()`、`charAt(I)`、`hashCode()`，彻底消除常规 UTF-8/ASCII 字符串上的 `utf16.Encode([]rune(s))` 切片分配。

---

## 3. 实测性能与内存对比（Intel Xeon Platinum 8481C，`go1.24.4 linux/amd64`）

复现命令：

```bash
go test -race ./pkg/android/vm
go test -v -run='TestMeasureLiveHeapPerObject|TestDalvikOOPBenchCorrectness' -bench='BenchmarkObjectAllocAndFieldRW|BenchmarkDalvikOOPGraph200' -benchmem -count=5 ./pkg/android/vm
go test -bench=BenchmarkJavaStringOps -benchmem -count=3 ./pkg/android/rt
```

| 基准测试 / 指标 | 优化前基线 (`3c01583`) | 优化后 (`v0.6.0`) | 提升倍数 / 优化幅度 |
| --- | --- | --- | --- |
| **`vm.Object` 结构体头大小 (64-bit / `wasm32`)** | `168 B` + `320 B map` (`~488–512 B`) | **`48 B` (64-bit) / `32 B` (`wasm32`)** | **对象头缩小 `10.67x`（Wasm 下 `15.25x`）** |
| **50,000 个存活 `SubNode`（5 字段）实测堆占用** | `25,593,744 B` (`511.9 B/obj`, `150,001` mallocs) | **`4,479,880 B` (`89.6 B/obj`, `148` mallocs)** | **存活堆降低 `5.71x`，堆分配次数减少 `1,013x`** |
| **`BenchmarkObjectAllocAndFieldRW`（分配 + 6 次字段读写）** | `289.7 ns/op` \| `512 B/op` \| `3 allocs/op` | **`27.29–27.65 ns/op` \| `90 B/op` \| `0 allocs/op`** | **`10.48x–10.62x` 提速，单次 `0` 堆分配** |
| **`BenchmarkDalvikOOPGraph200`（200 节点构造 + 类型检查 + 多态遍历）** | `265,972 ns/op` \| `243,328 B/op` \| `2,801 allocs/op` | **`24,036–25,780 ns/op` \| `18,009 B/op` \| `0 allocs/op`** | **`10.32x–11.07x` 提速，内存降低 `13.51x`，`2,801 -> 0` 分配** |
| **`BenchmarkJavaStringOps`（`length`+`charAt`+`hashCode`+`equals`）** | `~1,260 ns/op` \| `1,152 B/op` \| `6 allocs/op` | **`93.92 ns/op` \| `0 B/op` \| `0 allocs/op`** | **`~13.4x` 提速，`100%` 零分配** |
