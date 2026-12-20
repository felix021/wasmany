package frameworks

import (
	"os"
	"reflect"
	"testing"
)

func TestCopyDirectory(t *testing.T) {
	for _, backend := range []string{"memory", "disk"} {
		t.Run(backend, func(t *testing.T) {
			e, _, _, _ := layoutScene()
			if backend == "disk" {
				e.VFS = NewVFS(t.TempDir())
			}
			v, rt := e.VFS, e.RT
			src, dst := v.BundleDir+"/site #1", v.HomeDir+"/Documents/site"
			v.WriteFile(src+"/index.html", []byte("page"))
			v.WriteFile(src+"/styles/a.css", []byte("style"))
			v.MkdirAll(src + "/empty")
			want := "page"
			if backend == "disk" {
				want = "native edit"
				if err := os.WriteFile(v.HostPath(src+"/index.html"), []byte(want), 0644); err != nil {
					t.Fatal(err)
				}
			}
			var changes []string
			v.OnChange = func(op, p string, data []byte) {
				changes = append(changes, op+" "+p)
				if ok, _ := v.Exists(p); !ok {
					t.Error("unpublished path")
				}
			}
			fm := rt.CallObjC(rt.Classes["NSFileManager"].Addr, "defaultManager")
			url := func(p string) uint64 { return rt.AllocHostObj("NSURL", e.fileURLForPath(p, true)) }
			call := func(to string) uint64 { return rt.CallObjC(fm, "copyItemAtURL:toURL:error:", url(src), url(to), 0) }
			if call(src+"/child") != 0 || call(dst) != 1 || call(dst) != 0 {
				t.Fatal("directory copy did not respect destination rules")
			}
			if !reflect.DeepEqual(changes, []string{"mkdir " + dst, "mkdir " + dst + "/empty", "write " + dst + "/index.html", "mkdir " + dst + "/styles", "write " + dst + "/styles/a.css"}) {
				t.Fatalf("events %v", changes)
			}
			v.OnChange = nil
			v.WriteFile(src+"/index.html", []byte("changed"))
			if got, ok := v.ReadFile(dst + "/index.html"); !ok || string(got) != want {
				t.Fatal("source mutation changed destination")
			}
			if !v.Remove(src) {
				t.Fatal("remove source")
			}
			if got, ok := v.ReadFile(dst + "/styles/a.css"); !ok || string(got) != "style" {
				t.Fatal("nested data not preserved")
			}
			if ok, dir := v.Exists(dst + "/empty"); !ok || !dir {
				t.Fatal("empty dir missing")
			}
		})
	}
}
