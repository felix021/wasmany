package harmony

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativeTestLibrary(t testing.TB) []byte {
	t.Helper()
	return compiledNativeLibrary(t, "napi", "WASMANY_NAPI_SO", "libcounter.so")
}

func compiledNativeLibrary(t testing.TB, testDir, pathEnv, library string) []byte {
	t.Helper()
	path := os.Getenv(pathEnv)
	if path == "" {
		for _, tool := range []string{"clang", "ld.lld", "bash"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skip("N-API cross compilation requires " + tool)
			}
		}
		include := os.Getenv("NODE_INCLUDE")
		if include == "" {
			include = "/usr/include/node"
		}
		if _, err := os.Stat(filepath.Join(include, "node_api.h")); err != nil {
			t.Skip("set NODE_INCLUDE to the directory containing node_api.h")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", filepath.Join("..", "..", "mobile", "tests", testDir, "build.sh"), dir, "--library-only").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		path = filepath.Join(dir, library)
	}
	so, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return so
}

func TestCompiledNative(t *testing.T) {
	so := nativeTestLibrary(t)
	if _, err := linkNative(so, 1024); err == nil {
		t.Fatal("accepted over-budget module")
	}
	broken := bytes.ReplaceAll(so, []byte("napi_get_cb_info"), []byte("napi_no_such_fn_"))
	if _, err := linkNative(broken, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "unresolved native import") {
		t.Fatal("missing import", err)
	}
	broken = bytes.Clone(so)
	binary.LittleEndian.PutUint64(broken[32:], ^uint64(0))
	if _, err := linkNative(broken, maxNativeBytes); err == nil {
		t.Fatal("accepted invalid program table")
	}
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("native"), "libs/arm64-v8a/libcounter.so": so})
	if out := os.Getenv("WASMANY_NAPI_HAP"); out != "" {
		if err := os.WriteFile(out, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		rt, err := NewRuntime(hap, "native.hap")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"41", "43", "45"} {
			ui := rt.ExportUI()
			if ui.RenderMode != "abc" || ui.Diagnostic != "" {
				t.Fatal(ui.Diagnostic, ui.RenderMode)
			}
			rows := ui.Root.Children[0].Children[0].Children
			if rows[0].Text != "Native count: "+want {
				t.Fatal(rows[0].Text, want)
			}
			rt.ApplyAction(rows[1].Action, "")
		}
		ctx := &pandaExecCtx{rt: rt}
		fn := ctx.nativeExport(&moduleExport{native: "@app:org.example/entry/counter", name: "transform"})
		for _, input := range []string{"中文👋", "a\x00b", strings.Repeat("a", 62) + "👋"} {
			result := ctx.dispatchArkCall(fn, pandaVal{}, []pandaVal{{kind: pvStr, s: input}, pandaFloat(1.5)}, 0)
			values := result.props["values"].props
			if len(input) > 63 {
				input = input[:62]
			}
			if ctx.unsupported != "" || values["length"].i != 2 || values["0"].s != input || values["1"].floatValue() != 3.75 {
				t.Fatal(ctx.unsupported, values)
			}
		}
		exports := ctx.nativeExport(&moduleExport{native: "@app:org.example/entry/counter", name: "default"})
		inc := pandaVal{kind: pvFunc, fn: &PandaMethod{Code: []byte{0x60, 3, 0x21, 0, 0x64}}}
		for _, test := range []struct {
			fn   pandaVal
			want string
		}{{inc, "4"}, {exports.props["next"], "50"}} {
			ctx.callNative(exports.props["remember"], exports, []pandaVal{test.fn}, 0)
			got := ctx.callNative(exports.props["invoke"], exports, []pandaVal{{kind: pvInt, i: 3}}, 0)
			if got.asString() != test.want || ctx.unsupported != "" {
				t.Fatal("callback", got, ctx.unsupported)
			}
		}
		m := rt.native["libcounter.so"]
		if len(m.handles) != 0 || len(m.refs) != 0 || m.ctx != nil {
			t.Fatal("retained callback data")
		}
		ctx.nativeSteps = maxNativeSteps
		ctx.callNative(fn, pandaVal{}, nil, 0)
		if ctx.unsupported != "native execution limit" {
			t.Fatal("native budget", ctx.unsupported)
		}
		ctx.nativeSteps = 0
		ctx.unsupported = ""
		ctx.callNative(fn, pandaVal{}, nil, 0)
		if !strings.Contains(ctx.unsupported, "guest exception") {
			t.Fatal("missing exception", ctx.unsupported)
		}
	}
}

func BenchmarkNativeCall(b *testing.B) {
	rt := &Runtime{Files: map[string][]byte{"libs/arm64-v8a/libcounter.so": nativeTestLibrary(b)}}
	ctx := &pandaExecCtx{rt: rt}
	exports := ctx.nativeExport(&moduleExport{native: "@app:org.example/entry/counter", name: "default"})
	fn := exports.props["next"]
	step := []pandaVal{{kind: pvInt, i: 1}}
	if ctx.unsupported != "" {
		b.Fatal(ctx.unsupported)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		ctx.nativeSteps = 0
		if v := ctx.callNative(fn, exports, step, 0); v.i != int64(41+i) || ctx.unsupported != "" {
			b.Fatal(v, ctx.unsupported)
		}
	}
}
