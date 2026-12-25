package elfjni

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// TestSampleAPK boots an app given by path and reports how much native code it
// ran. It fails when onCreate does, or when a text from WASMANY_SAMPLE_TEXT
// (separated by |) is missing from the screen.
func TestSampleAPK(t *testing.T) {
	path := os.Getenv("WASMANY_SAMPLE_APK")
	if path == "" {
		t.Skip("set WASMANY_SAMPLE_APK to an APK")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	e := rt.NewEnv(v, rt.NewVFS(""))
	nat := NewLazy(v, e)
	defer nat.Close()
	e.LoadNativeLibrary = nat.LoadFromAPK
	v.NativeFallback = nat.InvokeJNI
	v.LogFunc = func(line string) {
		if strings.HasPrefix(line, "[activity]") || strings.HasPrefix(line, "[jni-invoke]") {
			t.Log(line)
		}
		if strings.HasPrefix(line, "[activity] onCreate:") {
			t.Fail()
		}
	}
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	var texts []string
	var walk func(*rt.UINodeSnap)
	walk = func(n *rt.UINodeSnap) {
		if n == nil {
			return
		}
		if n.Text != "" {
			texts = append(texts, n.Text)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(e.ExportUI().Root)
	screen := strings.Join(texts, " | ")
	t.Logf("boot %v, %d Dalvik steps, %d ARM64 steps; screen: %s", took.Round(time.Millisecond), v.Steps, nat.TotalARM64Steps(), screen)
	if want := os.Getenv("WASMANY_SAMPLE_TEXT"); want != "" {
		for _, w := range strings.Split(want, "|") {
			if !strings.Contains(screen, w) {
				t.Errorf("%q is not on the screen", w)
			}
		}
	}
}
