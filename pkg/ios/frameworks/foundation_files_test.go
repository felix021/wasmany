package frameworks

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestSDKFileStoreReopen(t *testing.T) {
	ipa := os.Getenv("WASMANY_FILE_STORE_IPA")
	if ipa == "" {
		t.Skip("set WASMANY_FILE_STORE_IPA to the IPA built by mobile/tests/files/build.sh")
	}
	app, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("host-backed", func(t *testing.T) {
		root := t.TempDir()
		exerciseSDKFileStore(t, func() *Env {
			return bootSDKIPAWithVFS(t, app, nil, NewVFS(root))
		})
	})
	t.Run("host-events", func(t *testing.T) {
		files := make(map[string][]byte)
		dirs := make(map[string]bool)
		exerciseSDKFileStore(t, func() *Env {
			vfs := NewVFS("")
			for p := range dirs {
				vfs.MkdirAllSilent(p)
			}
			for p, data := range files {
				vfs.WriteFileSilent(p, data)
			}
			vfs.OnChange = func(op, p string, data []byte) {
				if !strings.HasPrefix(p, vfs.HomeDir+"/Library/Application Support/") {
					t.Fatalf("unexpected persistence event for %s %s", op, p)
				}
				switch op {
				case "write":
					files[p] = bytes.Clone(data)
				case "mkdir":
					dirs[p] = true
				case "remove":
					for f := range files {
						if f == p || strings.HasPrefix(f, p+"/") {
							delete(files, f)
						}
					}
					for d := range dirs {
						if d == p || strings.HasPrefix(d, p+"/") {
							delete(dirs, d)
						}
					}
				default:
					t.Fatalf("unexpected operation %q", op)
				}
			}
			return bootSDKIPAWithVFS(t, app, nil, vfs)
		})
		if len(files) != 0 || len(dirs) != 0 {
			t.Fatalf("deleted store still has persisted state: files=%v dirs=%v", files, dirs)
		}
	})
}

func exerciseSDKFileStore(t *testing.T, restart func() *Env) {
	t.Helper()
	status := func(e *Env, want string) {
		t.Helper()
		if got := e.ExportUI().Root.Children[0].Text; got != want {
			t.Fatalf("store status %q, want %q", got, want)
		}
	}
	click := func(e *Env, title string) {
		t.Helper()
		root := e.ExportUI().Root
		button, _ := findTaskNode(root, "UIButton", title)
		if button == nil || !e.TapView(button.Ptr) {
			t.Fatalf("failed to tap %q", title)
		}
	}
	first := restart()
	status(first, "Fresh store")
	click(first, "Save files")
	status(first, "Saved notes and data")
	second := restart()
	status(second, "Restored notes and data")
	root := second.VFS.HomeDir + "/Library/Application Support/FileStore"
	entries := second.VFS.ListEntries(root)
	if len(entries) != 3 || entries[0].Name != "Empty" || !entries[0].IsDir ||
		entries[1].Name != "notes.txt" || entries[1].Size != len("Notes café ✓") ||
		entries[2].Name != "payload.bin" || entries[2].Size != 6 {
		t.Fatalf("restored entries: %+v", entries)
	}
	click(second, "Delete files")
	status(second, "Deleted files")
	status(restart(), "Fresh store")
}

func TestFoundationFileOperations(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	fm := rt.CallObjC(rt.Classes["NSFileManager"].Addr, "defaultManager")
	NSString := rt.Classes["NSString"].Addr
	NSData := rt.Classes["NSData"].Addr
	errOut := rt.Mem.Calloc(1, 8)
	expectError := func(result, code uint64) {
		t.Helper()
		err := rt.Mem.Read64(errOut)
		if result != 0 || err == 0 || rt.CallObjC(err, "code") != code ||
			rt.GoString(rt.CallObjC(err, "domain")) != "NSCocoaErrorDomain" {
			t.Fatalf("operation returned %d, error %#x; want code %d", result, err, code)
		}
		rt.Mem.Write64(errOut, 0)
	}
	unmade := rt.MakeNSString("Documents/new/notes.txt")
	text := rt.MakeNSString("Café €")
	expectError(rt.CallObjC(text, "writeToFile:atomically:encoding:error:", unmade, 1, 4, errOut), 4)
	missing := rt.MakeNSString("Documents/new/nested")
	mkdir := "createDirectoryAtPath:withIntermediateDirectories:attributes:error:"
	expectError(rt.CallObjC(fm, mkdir, missing, 0, 0, errOut), 4)
	if rt.CallObjC(fm, mkdir, missing, 1, 0, errOut) != 1 || rt.Mem.Read64(errOut) != 0 {
		t.Fatal("mkdir with intermediate directories failed")
	}
	if rt.CallObjC(text, "writeToFile:atomically:encoding:error:", unmade, 1, 10, errOut) != 1 {
		t.Fatal("UTF-16 atomic write failed")
	}
	if b, _ := e.VFS.ReadFile("Documents/new/notes.txt"); !bytes.Equal(b, []byte{0xff, 0xfe, 'C', 0, 'a', 0, 'f', 0, 0xe9, 0, ' ', 0, 0xac, 0x20}) {
		t.Fatalf("UTF-16 encoding got %x", b)
	}
	read := rt.CallObjC(NSString, "stringWithContentsOfFile:encoding:error:", unmade, 10, errOut)
	if rt.GoString(read) != "Café €" {
		t.Fatalf("UTF-16 read got %q", rt.GoString(read))
	}
	expectError(rt.CallObjC(text, "writeToFile:atomically:encoding:error:", unmade, 1, 1, errOut), 517)
	expectError(rt.CallObjC(NSString, "stringWithContentsOfFile:encoding:error:", unmade, 4, errOut), 261)
	expectError(rt.CallObjC(e.MakeNSData([]byte("new value")), "writeToFile:options:error:", unmade, 3, errOut), 516)
	if old := e.ReadNSData(rt.CallObjC(NSData, "dataWithContentsOfFile:options:error:", unmade, 0, errOut)); len(old) == 0 || old[0] != 0xff {
		t.Fatal("failed write replaced the destination")
	}
	expectError(rt.CallObjC(fm, "removeItemAtPath:error:", rt.MakeNSString("Documents/absent"), errOut), 4)
	expectError(rt.CallObjC(fm, "contentsOfDirectoryAtPath:error:", rt.MakeNSString("Documents/absent"), errOut), 260)
	expectError(rt.CallObjC(fm, "moveItemAtPath:toPath:error:", unmade, unmade, errOut), 516)
}

func TestVFSDirectoryMoveChanges(t *testing.T) {
	v := NewVFS("")
	var got []string
	v.OnChange = func(op, p string, b []byte) {
		got = append(got, op+" "+strings.TrimPrefix(p, v.HomeDir+"/")+" "+string(b))
	}
	v.MkdirAllSilent("Library/Silent")
	v.MkdirAll("Library/Stage/Empty")
	v.MkdirAll("Library/Stage/Empty")
	v.WriteFile("Library/Stage/nested/data", []byte("new"))
	v.WriteFileSilent("Library/Stage/zero", nil)
	if err := v.moveItem("Library/Stage", "Library/Stage/sub"); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("move into its own tree returned %v", err)
	}
	if err := v.moveItem("Library/Stage", "Library/StageCopy"); err != nil {
		t.Fatal(err)
	}
	if err := v.removeItem("Library/StageCopy", true); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"mkdir Library/Stage/Empty ",
		"write Library/Stage/nested/data new",
		"mkdir Library/StageCopy ",
		"mkdir Library/StageCopy/Empty ",
		"mkdir Library/StageCopy/nested ",
		"write Library/StageCopy/nested/data new",
		"write Library/StageCopy/zero ",
		"remove Library/Stage ",
		"remove Library/StageCopy ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes %q, want %q", got, want)
	}
}

func TestVFSAtomicWriteConcurrentReaders(t *testing.T) {
	for _, native := range []bool{false, true} {
		name, root := "memory", ""
		if native {
			name, root = "native", t.TempDir()
		}
		t.Run(name, func(t *testing.T) {
			v := NewVFS(root)
			p := path.Join(v.HomeDir, "Documents", "large")
			a := bytes.Repeat([]byte{'a'}, 128<<10)
			b := bytes.Repeat([]byte{'b'}, 256<<10)
			options := fileWriteOptions{atomic: true}
			if err := v.storeFile(p, a, options); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 60 {
					got, ok := v.ReadFile(p)
					if !ok || (!bytes.Equal(got, a) && !bytes.Equal(got, b)) {
						t.Errorf("reader saw incomplete atomic replacement: %d bytes", len(got))
						return
					}
				}
			}()
			for i := range 60 {
				data := a
				if i%2 != 0 {
					data = b
				}
				if err := v.storeFile(p, data, options); err != nil {
					t.Error(err)
					break
				}
			}
			wg.Wait()
			if names := v.ListDir("Documents"); !reflect.DeepEqual(names, []string{"Downloads", "large"}) {
				t.Fatalf("atomic write left staging files: %q", names)
			}
		})
	}
}

func BenchmarkVFSAtomicWrite(b *testing.B) {
	for _, native := range []bool{false, true} {
		name, root := "memory", ""
		if native {
			name, root = "native", b.TempDir()
		}
		b.Run(name, func(b *testing.B) {
			v := NewVFS(root)
			p := path.Join(v.HomeDir, "Documents", "notes")
			data := bytes.Repeat([]byte{'a'}, 16<<10)
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for range b.N {
				if err := v.storeFile(p, bytes.Clone(data), fileWriteOptions{atomic: true}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVFSFileMove(b *testing.B) {
	v := NewVFS("")
	v.WriteFile("Documents/one", make([]byte, 1<<20))
	v.OnChange = func(string, string, []byte) {}
	src, dst := "Documents/one", "Documents/two"
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := v.moveItem(src, dst); err != nil {
			b.Fatal(err)
		}
		src, dst = dst, src
	}
}
