package harmony

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/preferences"
)

func TestCompiledPreferences(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("preferences")})
	if path := os.Getenv("WASMANY_PREFS_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := preferences.Snapshot{"persistent": {}}
	for _, want := range []string{"1", "2", "3"} {
		rt, err := NewRuntime(hap, "preferences.hap")
		if err != nil {
			t.Fatal(err)
		}
		rt.RestorePreferences(data)
		rt.SavePreferences = func(edit preferences.Edit) {
			for k, v := range edit.Values {
				data[edit.Scope][k] = *v
			}
		}
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || ui.Root.Children[0].Children[0].Children[0].Text != "Launch "+want || data["persistent"]["count"] != want {
			t.Fatalf("want %s got %+v %v", want, ui, data)
		}
	}
}

func TestPersistentLinkScope(t *testing.T) {
	rt := &Runtime{CurrentPage: "Index"}
	ctx := &pandaExecCtx{rt: rt}
	var writes int
	rt.SavePreferences = func(edit preferences.Edit) { writes++ }
	key := pandaVal{kind: pvStr, s: "x"}
	args := []pandaVal{key, {kind: pvInt, i: 10}}
	ctx.appStorage("setOrCreate", args)
	if writes != 0 {
		t.Fatal("implicit persistence")
	}
	ctx.persistentStorage("persistProp", args)
	ctx.writeStorageValue(ctx.storageProperty("createLocalStorageLink", args), pandaVal{kind: pvInt, i: 11})
	ctx.writeStorageValue(ctx.storageProperty("createStorageLink", args), pandaVal{kind: pvInt, i: 12})
	if writes != 2 || rt.savedProperties["x"] != "12" {
		t.Fatal(writes, rt.savedProperties)
	}
	ctx.persistentStorage("deleteProp", args[:1])
	ctx.appStorage("set", args)
	if writes != 3 || len(rt.savedProperties) != 0 || ctx.unsupported != "" {
		t.Fatal(writes, ctx.unsupported)
	}
}
