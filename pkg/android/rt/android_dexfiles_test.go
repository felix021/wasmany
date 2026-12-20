package rt

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type testDexArchiveEntry struct {
	name string
	data []byte
}

func makeTestDexArchive(t *testing.T, entries []testDexArchiveEntry) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, entry := range entries {
		f, err := z.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDexClassPathArchiveLimitsAndOrder(t *testing.T) {
	emptyDex := make([]byte, 112)
	copy(emptyDex, "dex\n035\x00")
	binary.LittleEndian.PutUint32(emptyDex[32:], uint32(len(emptyDex)))
	binary.LittleEndian.PutUint32(emptyDex[36:], 112)
	binary.LittleEndian.PutUint32(emptyDex[40:], 0x12345678)
	archive := makeTestDexArchive(t, []testDexArchiveEntry{
		{"assets/payload.dex", []byte("ignored")},
		{"classes10.dex", emptyDex},
		{"classes2.dex", emptyDex},
		{"classes.dex", emptyDex},
	})
	files, err := parseDexClassPathFile("bundle.apk", archive)
	if err != nil || len(files) != 3 {
		t.Fatalf("archive = %v, %v", files, err)
	}
	for i, name := range []string{"classes.dex", "classes2.dex", "classes10.dex"} {
		if files[i].Name != "bundle.apk:"+name {
			t.Fatalf("file %d = %s, want %s", i, files[i].Name, name)
		}
	}
	for _, entries := range [][]testDexArchiveEntry{
		{{"assets/classes.dex", emptyDex}},
		{{"classes.dex", emptyDex}, {"classes.dex", emptyDex}},
		{{"classes.dex", emptyDex}, {"classes2.dex", []byte("truncated")}},
	} {
		if files, err := parseDexClassPathFile("invalid.jar", makeTestDexArchive(t, entries)); err == nil || files != nil {
			t.Errorf("invalid archive returned %v, %v", files, err)
		}
	}
	var oversized bytes.Buffer
	z := zip.NewWriter(&oversized)
	if _, err := z.CreateRaw(&zip.FileHeader{
		Name: "classes.dex", Method: zip.Deflate, UncompressedSize64: maxDexEntryBytes + 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := parseDexClassPathFile("oversized.jar", oversized.Bytes()); err == nil || !strings.Contains(err.Error(), "expanded size") {
		t.Fatalf("oversized archive error = %v", err)
	}
	if _, err := readBoundedDexBytes(strings.NewReader("abcd"), 3); err == nil {
		t.Fatal("limited read accepted more than the limit")
	}
}

func TestDexClassPathVFSRejectsHostEscape(t *testing.T) {
	host := t.TempDir()
	vfs := NewVFS(t.TempDir())
	filename := filepath.Join(host, "outside.dex")
	if err := os.WriteFile(filename, []byte("host file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filename, vfs.HostPath("/test.dex")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readVFSClassPathFile(vfs, "/test.dex"); err == nil {
		t.Fatal("class path followed a symlink outside the VFS root")
	}
	if _, err := readVFSClassPathFile(NewVFS(""), filename); err == nil {
		t.Fatal("in-memory VFS read a host file")
	}
	guest := vfs.HostPath("/inside.dex")
	if err := os.WriteFile(guest, []byte("VFS backing file"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readVFSClassPathFile(vfs, "/inside.dex"); err != nil || string(got) != "VFS backing file" {
		t.Fatalf("VFS backing file: %q, %v", got, err)
	}
}

// Compile each directory under testdata/loaderfiles separately with javac
// --release 8 and the SDK android.jar, then d8. Set WASMANY_LOADERFILES_DIR
// to the directory containing parent/dex/classes.dex, primary/dex/classes.dex,
// secondary/dex/classes.dex, extra/dex/classes.dex and driver/dex/classes.dex.
func readLoaderDex(t *testing.T, part string) []byte {
	t.Helper()
	dir := os.Getenv("WASMANY_LOADERFILES_DIR")
	if dir == "" {
		t.Skip("set WASMANY_LOADERFILES_DIR")
	}
	data, err := os.ReadFile(filepath.Join(dir, part, "dex", "classes.dex"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSDKFileClassLoaders(t *testing.T) {
	read := func(part string) []byte { return readLoaderDex(t, part) }
	archive := makeTestDexArchive(t, []testDexArchiveEntry{
		{"classes2.dex", read("secondary")}, {"classes.dex", read("primary")},
	})
	broken := makeTestDexArchive(t, []testDexArchiveEntry{
		{"classes.dex", read("primary")}, {"classes2.dex", []byte("corrupt DEX")},
	})
	v := vm.New()
	defer v.Close()
	env := NewEnv(v, NewVFS(t.TempDir()))
	env.VFS.MountReadOnly("dex files/bundle.jar", archive)
	env.VFS.MountReadOnly("dex files/broken.apk", broken)
	env.VFS.MountReadOnly("dex files/bad.dex", []byte("not a DEX"))
	env.VFS.MountReadOnly("dex files/parent.dex", read("parent"))
	persisted := env.VFS.HostPath("dex files/extra.dex")
	if err := os.WriteFile(persisted, read("extra"), 0600); err != nil {
		t.Fatal(err)
	}
	if env.LoadDynamicDexBytes("driver.dex", read("driver")) == 0 {
		t.Fatal("failed to load SDK driver")
	}
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	const dexFile = "Ldalvik/system/DexFile;"
	if result, exc := v.CallStatic(dexFile, "loadDex", "(Ljava/lang/String;Ljava/lang/String;I)"+dexFile,
		str("dex files/broken.apk"), str("ignored"), vm.IntVal(0)); exc == nil || exc.Class.Descriptor != "Ljava/io/IOException;" {
		t.Fatalf("broken archive partially returned %v, %v", result, exc)
	}
	if v.FindDefinedClass("Lorg/example/loaderfiles/Primary;") != nil {
		t.Fatal("partially parsed archive registered its first DEX")
	}
	const driver = "Lorg/example/loaderfiles/PathLoaderProbe;"
	if result, exc := v.CallStatic(driver, "run", "()I"); exc != nil || result.Int() != 42 {
		t.Fatalf("SDK path loader returned %d, exception %s", result.Int(), v.FormatException(exc))
	}
}

func TestSDKFileClassLoadersAfterWrite(t *testing.T) {
	driver, target := readLoaderDex(t, "driver"), readLoaderDex(t, "parent")
	for mode, name := range []string{"direct", "buffered", "random-access", "append"} {
		t.Run(name, func(t *testing.T) {
			v := vm.New()
			defer v.Close()
			e := NewEnv(v, NewVFS(""))
			e.LoadDynamicDexBytes("driver.dex", driver)
			path := e.VFS.DataDir + "/cache/test file.dex"
			result, exc := v.CallStatic("Lorg/example/loaderfiles/WriteProbe;", "run", "([BLjava/lang/String;I)I", vm.RefVal(v.NewByteArray(bytes.Clone(target))), vm.RefVal(v.NewString(path)), vm.IntVal(int32(mode)))
			data, _ := e.VFS.ReadFile(path)
			if !bytes.Equal(data, target) {
				t.Errorf("written DEX differs from input (got %d bytes, want %d)", len(data), len(target))
			}
			if exc != nil || result.Int() != 7 {
				t.Fatalf("class returned %d, exception %s", result.Int(), v.FormatException(exc))
			}
		})
	}
}
