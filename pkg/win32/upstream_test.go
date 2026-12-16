package win32

import (
	"os"
	"strings"
	"testing"
)

func TestUpstreamOpenSourceWindowsAppsAndDXGames(t *testing.T) {
	cases := []struct {
		name      string
		path      string
		args      []string
		isGUI     bool
		expectAPI string
		expectOut string
	}{
		{"jq-windows-amd64", "/tmp/test_apps/jq-windows-amd64.exe", []string{"-n", `[10,20,30] | add`}, false, "", "60"},
		{"jq-windows-i386", "/tmp/test_apps/jq-windows-i386.exe", []string{"-n", `{"os":"win32","ok":true}.os`}, false, "", `"win32"`},
		{"ms-d3d9-vertices-win32", "/tmp/test_apps/ms_d3d9_vertices_win32.exe", nil, true, "d3d9", ""},
		{"mmozeiko-d3d11-win64", "/tmp/test_apps/mmozeiko_d3d11_win64.exe", nil, true, "d3d11", ""},
		{"kevinmoran-d3d11-3dcube", "/tmp/test_apps/d3d11_3dcube_bundle.zip", nil, true, "d3d11", ""},
		{"kevinmoran-d3d11-objmesh", "/tmp/test_apps/d3d11_objmesh_bundle.zip", nil, true, "d3d11", ""},
		{"rdunnington-d3d12-triangle", "/tmp/test_apps/d3d12_triangle_win64.exe", nil, true, "d3d12", ""},
	}

	for _, tc := range cases {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Skipf("optional upstream test binary %s not present: %v", tc.path, err)
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			rt, err := NewRuntime(data, tc.name, tc.args)
			if err != nil {
				t.Fatalf("NewRuntime(%s): %v", tc.name, err)
			}
			if err := rt.Boot(); err != nil {
				t.Fatalf("Boot(%s): %v", tc.name, err)
			}
			ui := rt.ExportUI()
			if !tc.isGUI {
				if ui.ExitCode != 0 || !strings.Contains(ui.Stdout, tc.expectOut) {
					t.Fatalf("expected exit=0 and %q in stdout, got exit=%d stdout=%q", tc.expectOut, ui.ExitCode, ui.Stdout)
				}
				return
			}
			nonBg := 0
			bgR, bgG, bgB := rt.Framebuffer[0], rt.Framebuffer[1], rt.Framebuffer[2]
			for i := 0; i+3 < len(rt.Framebuffer); i += 4 {
				dr := int(rt.Framebuffer[i]) - int(bgR)
				dg := int(rt.Framebuffer[i+1]) - int(bgG)
				db := int(rt.Framebuffer[i+2]) - int(bgB)
				if dr*dr+dg*dg+db*db > 100 {
					nonBg++
				}
			}
			if ui.GraphicsAPI != tc.expectAPI || nonBg < 10000 {
				t.Fatalf("expected api=%s and >=10000 rendered pixels, got api=%s pixels=%d", tc.expectAPI, ui.GraphicsAPI, nonBg)
			}
		})
	}
}
