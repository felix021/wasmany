package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/hwsim"
)

func TestConfiguredIOSVersion(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	device := rt.CallObjC(rt.Classes["UIDevice"].Addr, "currentDevice")
	info := rt.CallObjC(rt.Classes["NSProcessInfo"].Addr, "processInfo")
	required := rt.Mem.Calloc(3, 8)
	rt.Mem.Write64(required, 16)
	rt.Mem.Write64(required+8, 10)
	rt.Mem.Write64(required+16, 1)
	dir := e.VFS.BundleDir + "/Panel.nib/"
	for _, name := range []string{"runtime.nib", "objects-16.9+.nib", "objects-16.10+.nib", "objects-16.10.1+.nib", "objects-16.10.bad+.nib", "objects-99+.nib"} {
		e.VFS.WriteFile(dir+name, []byte(name))
	}
	for _, tc := range []struct {
		config, want, layout string
		atLeast              uint64
	}{
		{"15", "15", "runtime.nib", 0},
		{"16.9.9", "16.9.9", "objects-16.9+.nib", 0},
		{"16.10", "16.10", "objects-16.10+.nib", 0},
		{"16.10.1", "16.10.1", "objects-16.10.1+.nib", 1},
		{"17.0", "17.0", "objects-16.10.1+.nib", 1},
		{"invalid", hwsim.DefaultConfig().Device.IOSVersion, "objects-16.10.1+.nib", 1},
	} {
		cfg := e.HW.GetConfig()
		cfg.Device.IOSVersion = tc.config
		e.HW.SetConfig(cfg)
		if got := rt.GoString(rt.CallObjC(device, "systemVersion")); got != tc.want {
			t.Errorf("UIDevice for %q returned %q", tc.config, got)
		}
		if got := rt.GoString(rt.CallObjC(info, "operatingSystemVersionString")); got != "Version "+tc.want {
			t.Errorf("NSProcessInfo for %q returned %q", tc.config, got)
		}
		if got := rt.CallObjC(info, "isOperatingSystemAtLeastVersion:", required); got != tc.atLeast {
			t.Errorf("version %q compared to 16.10.1 returned %d", tc.config, got)
		}
		if got := string(e.readNibResource("Panel", 0)); got != tc.layout {
			t.Errorf("layout for %q = %q, want %q", tc.config, got, tc.layout)
		}
	}
}
