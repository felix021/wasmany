package harmony

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestHiLogPrivacyAndFormatting(t *testing.T) {
	memory := mem.NewModule()
	cpu := arm64.New(memory, nil)
	privatePtr := uint64(0xffffffffffffff00)
	publicPtr := memory.Malloc(32)
	if !memory.WriteBytes(publicPtr, []byte("abcdef\x00")) {
		t.Fatal("could not prepare string")
	}
	cpu.X[5], cpu.X[6], cpu.X[7] = privatePtr, 5, publicPtr
	// The invalid private pointer must never be dereferenced.
	args := hiLogArgs{cpu: cpu, gp: 5, stack: memory.StackTop()}
	out, ok := formatHiLog([]byte("private=%s public=%{public}.*s"), &args)
	if !ok || string(out) != "private=<private> public=abcde" {
		t.Fatalf("formatted log = %q, success %v", out, ok)
	}
	cpu.X[5], cpu.X[6], cpu.X[7] = 0xff, 0xffff, 1234
	args = hiLogArgs{cpu: cpu, gp: 5}
	out, ok = formatHiLog([]byte("%{public}hhd/%{public}hu/%{public}010d"), &args)
	if !ok || string(out) != "-1/65535/0000001234" {
		t.Fatalf("formatted integer = %q, success %v", out, ok)
	}
	args = hiLogArgs{cpu: cpu, gp: 5}
	out, ok = formatHiLog([]byte("%{public}9999999999999999d"), &args)
	if !ok || len(out) != maxHiLogField {
		t.Fatalf("field width exceeded the cap: %d bytes, success %v", len(out), ok)
	}
	args = hiLogArgs{cpu: cpu, gp: 5}
	for _, malformed := range []string{"broken %{private", "%{public}1$s", "%{public}n", "unmatched %"} {
		if data, ok := formatHiLog([]byte(malformed), &args); ok || data != nil {
			t.Fatalf("accepted unsupported format %q", malformed)
		}
	}
	if data, ok := formatHiLog(bytes.Repeat([]byte("x"), 2*maxHiLogMessage), &args); !ok || len(data) != maxHiLogMessage {
		t.Fatalf("message cap = %d bytes, success %v", len(data), ok)
	}
}

func TestHiLogRateLimit(t *testing.T) {
	var state, other nativeHiLogState
	now := time.Unix(100, 0)
	state.refresh(now)
	other.refresh(now)
	for range hiLogBurst {
		if !state.allow() {
			t.Fatal("burst allowance ended early")
		}
	}
	if state.allow() || !other.allow() {
		t.Fatal("rate window must be instance-local")
	}
	state.refresh(now.Add(time.Second))
	if !state.allow() {
		t.Fatal("burst allowance did not recover after one second")
	}
}

type hiLogEvent struct{ level, tag, message string }

func TestCompiledNativeHiLog(t *testing.T) {
	file := os.Getenv("WASMANY_HILOG_HAP")
	if file == "" {
		t.Skip("set WASMANY_HILOG_HAP to a HAP produced by mobile/tests/nativehilog/build.sh")
	}
	contents, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	newRuntime := func() *Runtime {
		t.Helper()
		rt, err := NewRuntime(contents, "native-hilog.hap")
		if err != nil {
			t.Fatal(err)
		}
		return rt
	}
	expectUI := func(rt *Runtime, name string) {
		t.Helper()
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || findTaskNode(&ui.Root, "Text", name) == nil {
			t.Fatalf("expected %q, got %s %q %+v", name, ui.RenderMode, ui.Diagnostic, ui.Root)
		}
	}
	rt := newRuntime()
	var events []hiLogEvent
	rt.OnHiLog = func(level, tag, message string) {
		events = append(events, hiLogEvent{level, tag, message})
	}
	expectUI(rt, "Native HiLog: 42")
	want := []hiLogEvent{
		{"info", "HilogSDK", "ready=yes token=<private> fallback=<private> value=4294967311 percent=%"},
		{"warn", "HilogSDK", "hex=0x2a width=  abc int=-32 fp=1.25 tail=9"},
		{"debug", "HilogSDK", "fp=1.0,2.0,3.0,4.0,5.0,6.0,7.0,8.0,9.0 ints=10,11,12,13"},
		{"error", "HilogSDK", "plain message"},
		{"fatal", "pre", "abc"},
	}
	if !slices.Equal(events, want) {
		// Report the record count without copying an unexpected private
		// value into the test log if formatting regresses.
		t.Fatalf("HiLog did not produce the expected sanitized %d records, got %d", len(want), len(events))
	}

	const moduleName = "libhilog_demo.so"
	call := func(rt *Runtime, name string) int64 {
		t.Helper()
		m := rt.native[moduleName]
		ctx := &pandaExecCtx{rt: rt}
		v := ctx.callNative(m.exports.props[name], m.exports, nil, 0)
		if ctx.unsupported != "" || v.kind != pvInt {
			t.Fatalf("native %s result kind %v, error %q", name, v.kind, ctx.unsupported)
		}
		return v.i
	}
	if got := call(rt, "filter"); got != 1 || len(events) != len(want) {
		t.Fatalf("log level policy failed: result %d, record count %d", got, len(events))
	}
	quiet := newRuntime()
	expectUI(quiet, "Native HiLog: 1")
	if quiet.nativeHiLog.count != 0 {
		t.Fatal("logging without a sink consumed the rate limit")
	}

	other := newRuntime()
	var isolated []hiLogEvent
	other.OnHiLog = func(level, tag, message string) {
		isolated = append(isolated, hiLogEvent{level, tag, message})
	}
	expectUI(other, "Native HiLog: 42")
	if rt.nativeHiLog.minLevel != 6 || other.nativeHiLog.minLevel != 0 || !slices.Equal(isolated, want) {
		t.Fatal("native log filters crossed runtime instances")
	}

	// Hold the rate window open to make the SDK stress case independent of
	// runner speed. The reset is tested against a synthetic clock above.
	rt.nativeHiLog.until = time.Now().Add(time.Hour)
	rt.nativeHiLog.count = 0
	if got := call(rt, "burst"); got != hiLogBurst || len(events) != len(want)+hiLogBurst || len(isolated) != len(want) {
		t.Fatalf("native burst returned %d with %d/%d events", got, len(events), len(isolated))
	}
	if got := call(rt, "burst"); got != 0 || len(events) != len(want)+hiLogBurst {
		t.Fatal("excess logs continued reaching the host callback")
	}

	module := rt.Files["libs/arm64-v8a/"+moduleName]
	replaced := make([]byte, len(nativeHiLogLibrary))
	copy(replaced, "libc.so")
	if _, err := linkNative(bytes.ReplaceAll(module, []byte(nativeHiLogLibrary), replaced), maxNativeBytes); err == nil ||
		!strings.Contains(err.Error(), "requires "+nativeHiLogLibrary) {
		t.Fatalf("native log import without its declared library: %v", err)
	}
	unsupported := bytes.ReplaceAll(module, []byte("OH_LOG_VPrint\x00"), []byte("OH_LOG_XPrint\x00"))
	if _, err := linkNative(unsupported, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "unavailable "+nativeHiLogLibrary+" symbol") {
		t.Fatalf("unimplemented HiLog import: %v", err)
	}
}

func BenchmarkHiLogPrint(b *testing.B) {
	memory := mem.NewModule()
	cpu := arm64.New(memory, nil)
	tag, format, public := memory.Malloc(16), memory.Malloc(64), memory.Malloc(16)
	memory.WriteBytes(tag, []byte("bench\x00"))
	memory.WriteBytes(format, []byte("value=%{public}d private=%s str=%{public}s\x00"))
	memory.WriteBytes(public, []byte("word\x00"))
	base := cpu.X
	base[1], base[3], base[4], base[5], base[6], base[7] = 4, tag, format, 42, 0xdeadbeef, public
	for _, name := range []string{"disabled", "emitted", "rate_limited", "first_in_call"} {
		b.Run(name, func(b *testing.B) {
			rt := &Runtime{}
			if name != "disabled" {
				rt.OnHiLog = func(string, string, string) {}
				rt.nativeHiLog.until = time.Now().Add(time.Hour)
			}
			if name == "rate_limited" {
				rt.nativeHiLog.count = hiLogBurst
			}
			module := nativeModule{rt: rt, hiLogClockChecked: true}
			b.ReportAllocs()
			for b.Loop() {
				cpu.X = base
				if name == "emitted" || name == "first_in_call" {
					rt.nativeHiLog.count = 0
				}
				if name == "first_in_call" {
					module.hiLogClockChecked = false
				}
				module.hiLog("OH_LOG_Print", cpu)
			}
		})
	}
}
