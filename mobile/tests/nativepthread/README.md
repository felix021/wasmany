# OpenHarmony pthread 回归

测试包包含 OpenHarmony SDK 编译的 ARM64 模块和一个组装的 ArkTS ABC 页面。页面通过 N-API 启动原生测试。

```sh
export OHOS_NATIVE_SDK=/path/to/openharmony/native
out=/path/to/test-output
bash mobile/tests/nativepthread/build.sh "$out"
export WASMANY_NATIVE_PTHREAD_HAP="$out/native-pthread.hap"
go test -race ./pkg/harmony -run 'NativePthread'
node mobile/tests/nativepthread/browser.cjs "$WASMANY_NATIVE_PTHREAD_HAP"
```

浏览器脚本接受 `WASMANY_URL`、`CHROMIUM_PATH` 和 `WASMANY_SHOTS`。点 **Run joined threads** 后应显示 **Joined: 201**。该操作也验证读写锁的写者排队，以及 `pthread_once` 回调等待同伴、正常完成和提前退出后重试。点 **Start detached thread** 后应显示 **Async: 3**，由子线程通过 `uv_async_send` 通知主事件循环。**Park thread** 和 **Wake thread** 用于验证条件变量等待和唤醒。

调度使用独立的 ARM64 寄存器、栈和 TLS，各线程共享模块内存。每实例最多保留 16 个线程记录，同步等待、宿主帧和单线程总指令数都有上限。子线程可调用已实现的 libc 和 pthread，以及 `uv_async_send`，直接进入 N-API 会报错。超时等待、内核信号、ELF 静态 TLS、取消、进程间共享锁和真正并行执行仍未实现。
