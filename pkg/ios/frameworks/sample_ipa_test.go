package frameworks

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

// TestSampleIPA boots a decrypted app given by path and reports how much
// native code it ran. Every string of WASMANY_SAMPLE_TEXT (separated by |)
// has to appear in the exported view tree.
func TestSampleIPA(t *testing.T) {
	path := os.Getenv("WASMANY_SAMPLE_IPA")
	if path == "" {
		t.Skip("set WASMANY_SAMPLE_IPA to a decrypted IPA")
	}
	ipa, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := mem.New()
	rt := objc.New(m)
	vfs := NewVFS(t.TempDir())
	image, name, err := vfs.MountIPA(ipa)
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnv(rt, vfs)
	img, err := macho.Load(image, m, rt.ResolveMachODataSymbol)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	rt.CPU.MaxSteps = 80_000_000
	if err := rt.RunInitAndLoad(); err != nil {
		t.Fatal(err)
	}
	argv := m.Calloc(2, 8)
	m.Write64(argv, m.AllocCString(vfs.BundleDir+"/"+name))
	if _, err := rt.CPU.Call(img.EntryPoint, 1, argv); err != nil {
		t.Fatal(err)
	}
	if env.RunLoopReady != nil {
		env.RunLoopReady()
	}
	for i := 0; i < 20; i++ {
		time.Sleep(10 * time.Millisecond)
		env.TickTimers()
	}
	ui, err := json.Marshal(env.ExportUI())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %v, %d classes, %d ARM64 steps, %d bytes of view tree", name, time.Since(start).Round(time.Millisecond), len(rt.Classes), rt.CPU.Steps, len(ui))
	for _, w := range strings.Split(os.Getenv("WASMANY_SAMPLE_TEXT"), "|") {
		if !strings.Contains(string(ui), w) {
			t.Errorf("%q is not in the view tree", w)
		}
	}
}
