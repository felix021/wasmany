package harmony

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompiledArkFileIO(t *testing.T) {
	file := os.Getenv("WASMANY_ARKFILES_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the ArkTS files HAP")
		}
		file = filepath.Join(t.TempDir(), "arkfiles.hap")
		if out, err := exec.Command(python, "../../mobile/tests/files/harmony/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("assemble ArkTS files HAP: %v %s", err, out)
		}
	}
	hap, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const dir = arkFilesDir + "/io-demo/nested"
	const dataFile = dir + "/bytes.bin"
	want := []byte{0, 255, 128, 65}
	// This simulates the existing host protocol, including delayed consumption
	// of event data and hostile mutation of the received slice.
	stored := make(map[string][]byte)
	dirs := make(map[string]bool)
	var changes int
	boot := func() *Runtime {
		t.Helper()
		rt, err := NewRuntime(hap, "arkfiles.hap")
		if err != nil {
			t.Fatal(err)
		}
		rt.OnFileChange = func(op, path string, data []byte) {
			changes++
			switch op {
			case "mkdir":
				dirs[path] = true
			case "write":
				stored[path] = bytes.Clone(data)
				if current, ok := rt.ReadFile(path); !ok || !bytes.Equal(current, data) {
					t.Fatal("write notification did not match the committed file")
				}
				clear(data)
			case "remove":
				delete(dirs, path)
				for p := range stored {
					if p == path || strings.HasPrefix(p, path+"/") {
						delete(stored, p)
					}
				}
			default:
				t.Fatalf("unexpected file change %q", op)
			}
		}
		prior := changes
		for p := range dirs {
			if !rt.MkdirAllSilent(p) {
				t.Fatalf("restore directory %s", p)
			}
		}
		for p, data := range stored {
			if !rt.WriteFileSilent(p, data) {
				t.Fatalf("restore file %s", p)
			}
		}
		if changes != prior || rt.activePage.method != nil {
			t.Fatal("restore executed guest code or echoed file notifications")
		}
		return rt
	}
	check := func(ui UIExport, labels ...string) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("rendered %s: %s", ui.RenderMode, ui.Diagnostic)
		}
		for _, label := range labels {
			if findTaskNode(&ui.Root, "Text", label) == nil {
				t.Fatalf("missing %q in view with state %v", label, ui.State)
			}
		}
	}
	press := func(rt *Runtime, ui UIExport, label string) UIExport {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", label)
		if button == nil {
			t.Fatalf("missing %q in %s: %s", label, ui.RenderMode, ui.Diagnostic)
		}
		return rt.DispatchAction(button.Action, "")
	}

	rt := boot()
	ui := rt.ExportUI()
	check(ui, "Missing", "Files: 0")
	ui = press(rt, ui, "Save binary")
	check(ui, "Bytes: 0,255,128,65", "Files: 2")
	if !bytes.Equal(stored[dataFile], want) || len(stored) != 2 {
		t.Fatalf("unexpected saved files: %v", stored)
	}
	if b, ok := stored[dir+"/empty"]; !ok || len(b) != 0 {
		t.Fatal("lost the empty file")
	}
	if len(rt.files.fds) != 0 {
		t.Fatal("guest did not close its file descriptors")
	}
	ui = press(rt, ui, "Probe closed")
	check(ui, "File error: 13900008")
	ui = press(rt, ui, "Probe missing")
	check(ui, "File error: 13900002")
	rt = boot()
	ui = rt.ExportUI()
	check(ui, "Bytes: 0,255,128,65", "Files: 2")
	if got, ok := rt.ReadFile(dataFile); !ok || !bytes.Equal(got, want) {
		t.Fatalf("wrong restored bytes %v", got)
	}
	ui = press(rt, ui, "Delete files")
	check(ui, "Missing", "Files: 0")
	if len(stored) != 0 || len(dirs) != 0 {
		t.Fatalf("removed subtree retained host entries: %v %v", stored, dirs)
	}
	check(boot().ExportUI(), "Missing", "Files: 0")
}

func TestArkFileHandlesAndOffsets(t *testing.T) {
	rt := &Runtime{}
	ctx := &pandaExecCtx{rt: rt}
	str := func(s string) pandaVal { return pandaVal{kind: pvStr, s: s} }
	opts := func(offset, length int) pandaVal {
		return pandaVal{kind: pvObj, props: map[string]pandaVal{"offset": arkInt(offset), "length": arkInt(length)}}
	}
	call := func(op string, args ...pandaVal) pandaVal {
		t.Helper()
		ret := ctx.fileIO(op, args)
		if ctx.unsupported != "" {
			t.Fatalf("%s: %s", op, ctx.unsupported)
		}
		return ret
	}
	path := arkFilesDir + "/one/two/file"
	if rt.WriteFileSilent(DataDir+"/../../etc/smoke", []byte{1}) || rt.MkdirAllSilent(DataDir+"/..\\outside") ||
		rt.MkdirAllSilent("file://"+DataDir+"/%2e%2e/outside") || rt.MkdirAllSilent("file://remote"+DataDir) || rt.RemoveSilent(DataDir) {
		t.Fatal("host path escaped the app sandbox")
	}
	if p, err := arkFilePath("file://" + arkFilesDir + "/one%20two"); err != arkFileOK || p != arkFilesDir+"/one two" {
		t.Fatal("local file URI lost its encoded name")
	}
	data := []byte{1, 2, 3}
	if !rt.WriteFileSilent(path, data) || len(rt.ListFiles(arkFilesDir+"/one/two")) != 1 {
		t.Fatal("silent restore did not install file and its parents")
	}
	data[0] = 10
	old := call("openSync", str(path), arkInt(arkReadWrite))
	fd := old.props["fd"]
	buffer := ctx.newByteBuffer("ArrayBuffer", []pandaVal{arkInt(4)})
	read := call("readSync", fd, buffer, opts(1, 1))
	if read.i != 1 || buffer.byteBuffer().data[0] != 2 {
		t.Fatal("wrong positional read")
	}
	read = call("readSync", fd, buffer, pandaVal{kind: pvObj, props: map[string]pandaVal{"length": arkInt(1)}})
	if read.i != 1 || buffer.byteBuffer().data[0] != 1 {
		t.Fatal("positional read moved sequential cursor or restore borrowed bytes")
	}
	call("lseek", fd, arkInt(6))
	call("writeSync", fd, str("A"))
	if b, _ := rt.ReadFile(path); !bytes.Equal(b, []byte{1, 2, 3, 0, 0, 0, 'A'}) {
		t.Fatalf("short file after sparse write %v", b)
	}
	call("truncateSync", fd, arkInt(3))
	call("truncateSync", fd, arkInt(5))
	if b, _ := rt.ReadFile(path); !bytes.Equal(b, []byte{1, 2, 3, 0, 0}) {
		t.Fatalf("truncation leaked old bytes %v", b)
	}
	stat := call("statSync", fd)
	if stat.props["size"].i != 5 || !ctx.dispatchArkCall(stat.props["isFile"], stat, nil, 0).truthy() {
		t.Fatal("stat reported wrong size or file type")
	}
	call("unlinkSync", str(path))
	if _, exists := rt.ReadFile(path); exists {
		t.Fatal("unlink retained the pathname")
	}
	fresh := call("openSync", str(path), arkInt(arkWriteOnly|arkCreate|arkAppend))
	freshFD := fresh.props["fd"]
	call("writeSync", freshFD, str("one"))
	call("lseek", freshFD, arkInt(0))
	call("writeSync", freshFD, str("two"))
	call("writeSync", fd, str("old"), opts(0, 3))
	if b, _ := rt.ReadFile(path); string(b) != "onetwo" {
		t.Fatalf("open unlinked handle modified its replacement %q", b)
	}
	call("closeSync", old)
	call("closeSync", freshFD)
	if !rt.RemoveSilent(path) || rt.files.bytes != 0 || len(rt.files.fds) != 0 {
		t.Fatal("closed handles or removed data are still retained")
	}
}

func TestArkFileDescriptorLimit(t *testing.T) {
	rt := &Runtime{}
	ctx := &pandaExecCtx{rt: rt}
	name := pandaVal{kind: pvStr, s: arkFilesDir + "/file"}
	if !rt.WriteFileSilent(name.s, nil) {
		t.Fatal("could not create sandbox file")
	}
	for i := 0; i < maxArkFDs; i++ {
		if file := ctx.fileIO("openSync", []pandaVal{name}); file.kind != pvObj || ctx.unsupported != "" {
			t.Fatalf("open before descriptor limit: %s", ctx.unsupported)
		}
	}
	result := ctx.fileIO("open", []pandaVal{name})
	if result.props["status"].i != 2 || result.props["result"].props["code"].i != int64(arkFileTooMany) {
		t.Fatal("descriptor ceiling did not reject open")
	}
	for fd := range rt.files.fds {
		ctx.fileIO("closeSync", []pandaVal{{kind: pvInt, i: fd}})
	}
	if len(rt.files.fds) != 0 || ctx.unsupported != "" {
		t.Fatal("descriptors were not reclaimed")
	}
}

func TestArkByteBufferSharing(t *testing.T) {
	ctx := &pandaExecCtx{}
	buffer := ctx.newByteBuffer("ArrayBuffer", []pandaVal{arkInt(4)})
	view := ctx.newByteBuffer("Uint8Array", []pandaVal{buffer, arkInt(1), arkInt(2)})
	view.storeIndex(0, arkInt(299))
	view.storeIndex(1, arkInt(-1))
	if ctx.unsupported != "" || !bytes.Equal(buffer.byteBuffer().data, []byte{0, 43, 255, 0}) {
		t.Fatalf("view did not update backing buffer: %s %v", ctx.unsupported, buffer.byteBuffer().data)
	}
	if got := ctx.newByteBuffer("ArrayBuffer", []pandaVal{arkInt(maxArkBufferBytes + 1)}); ctx.unsupported == "" || got.byteBuffer() != nil {
		t.Fatal("accepted an oversized guest buffer")
	}
}
