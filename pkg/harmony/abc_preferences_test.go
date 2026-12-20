package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/preferences"
)

func TestCompiledArkDataPreferences(t *testing.T) {
	file := os.Getenv("WASMANY_ARKDATA_PREFS_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the ArkData preferences HAP")
		}
		file = filepath.Join(t.TempDir(), "arkprefs.hap")
		if out, err := exec.Command(python, "../../mobile/tests/preferences/harmony/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("assemble ArkData preferences HAP: %v %s", err, out)
		}
	}
	hap, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data := preferences.Snapshot{}
	var edits []preferences.Edit
	boot := func(snapshot preferences.Snapshot) *Runtime {
		t.Helper()
		rt, err := NewRuntime(hap, "arkprefs.hap")
		if err != nil {
			t.Fatal(err)
		}
		rt.RestorePreferences(snapshot)
		rt.SavePreferences = func(edit preferences.Edit) {
			edits = append(edits, edit)
			if edit.Clear || data[edit.Scope] == nil {
				data[edit.Scope] = make(map[string]string)
			}
			for key, value := range edit.Values {
				if value == nil {
					delete(data[edit.Scope], key)
				} else {
					data[edit.Scope][key] = *value
				}
			}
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
			t.Fatalf("missing button %q in %s: %s", label, ui.RenderMode, ui.Diagnostic)
		}
		return rt.DispatchAction(button.Action, "")
	}
	edit := func(rt *Runtime, ui UIExport, value string) UIExport {
		t.Helper()
		input := findTaskNode(&ui.Root, "TextInput", "")
		if input == nil {
			t.Fatal("missing preference editor")
		}
		return rt.DispatchAction(input.Action, value)
	}

	rt := boot(data)
	ui := rt.ExportUI()
	check(ui, "Primary: Empty", "Secondary: Empty")
	props := rt.activePage.props
	if main := props["profile"].identity(); main == 0 || main != props["profileReader"].identity() || main == props["secondary"].identity() {
		t.Fatal("opening a store returned the wrong cached instance")
	}
	ui = press(rt, edit(rt, ui, "Discard me"), "Stage")
	check(ui, "Primary: Discard me", "Staged: Discard me")
	if len(edits) != 0 {
		t.Fatal("guest write persisted before flush")
	}
	rt = boot(data)
	ui = rt.ExportUI()
	check(ui, "Primary: Empty")
	ui = press(rt, edit(rt, ui, "Saved value"), "Stage")
	ui = press(rt, ui, "Flush")
	check(ui, "Primary: Saved value", "Flushed")
	if len(edits) != 1 || edits[0].Scope != "preferences:profile" || data["preferences:profile"]["name"] != `"Saved value"` {
		t.Fatalf("unexpected flush: %#v", data)
	}
	ui = press(rt, ui, "Flush")
	ui = press(rt, ui, "Invalid key")
	check(ui, "Error 401", "Primary: Saved value")
	if len(edits) != 1 {
		t.Fatal("clean flush or invalid write published an edit")
	}
	ui = press(rt, edit(rt, ui, "Other value"), "Save secondary")
	check(ui, "Primary: Saved value", "Secondary: Other value")
	check(boot(nil).ExportUI(), "Primary: Empty", "Secondary: Empty")
	rt = boot(data)
	ui = rt.ExportUI()
	check(ui, "Primary: Saved value", "Secondary: Other value")
	ui = press(rt, ui, "Delete")
	check(ui, "Primary: Empty", "Secondary: Other value")
	if len(edits) != 3 || edits[2].Scope != "preferences:profile" || len(data["preferences:profile"]) != 0 {
		t.Fatalf("delete edit: %#v", edits)
	}
	if value, deleted := edits[2].Values["name"]; !deleted || value != nil || edits[2].Clear {
		t.Fatal("delete must emit a key tombstone")
	}
	press(rt, ui, "Clear")
	if len(edits) != 4 || !edits[3].Clear || edits[3].Scope != "preferences:secondary" {
		t.Fatalf("clear edit: %#v", edits)
	}
	check(boot(data).ExportUI(), "Primary: Empty", "Secondary: Empty")
}

func TestArkDataPreferenceValues(t *testing.T) {
	rt := &Runtime{}
	ctx := &pandaExecCtx{rt: rt}
	str := func(s string) pandaVal { return pandaVal{kind: pvStr, s: s} }
	key := str("item")
	store := ctx.preferencesModule("getPreferencesSync", []pandaVal{rt.applicationContext(), str("settings")})
	if ctx.unsupported != "" || store.kind != pvObj {
		t.Fatalf("getPreferencesSync: %s", ctx.unsupported)
	}
	values := emptyArray()
	values.storeIndex(0, pandaFloat(3.5))
	values.storeIndex(1, pandaVal{kind: pvInt, i: 5})
	value := pandaVal{kind: pvObj, props: map[string]pandaVal{"array": values, "flag": pandaBool(true)}}
	ctx.preferencesCall(store, "putSync", []pandaVal{key, value})
	values.storeIndex(0, pandaBool(false))
	read := func() pandaVal {
		return ctx.preferencesCall(store, "getSync", []pandaVal{key, pandaVal{kind: pvObj}})
	}
	first := read()
	if first.props["array"].props["0"].floatValue() != 3.5 || !first.props["flag"].truthy() {
		t.Fatalf("stored object aliased caller's data: %+v", first)
	}
	first.props["array"].storeIndex(0, pandaBool(false))
	if read().props["array"].props["0"].floatValue() != 3.5 {
		t.Fatal("read object aliased storage")
	}
	fallback := ctx.preferencesCall(store, "getSync", []pandaVal{key, str("fallback")})
	all := ctx.preferencesCall(store, "getAllSync", nil)
	if ctx.unsupported != "" || fallback.s != "fallback" || !all.props["item"].props["flag"].truthy() ||
		!ctx.preferencesCall(store, "hasSync", []pandaVal{key}).truthy() {
		t.Fatalf("unexpected typed default or values: %s %v %v", ctx.unsupported, fallback, all)
	}
	var writes int
	rt.SavePreferences = func(preferences.Edit) { writes++ }
	ctx.preferencesCall(store, "flushSync", nil)
	original := read()
	ctx.preferencesCall(store, "clearSync", nil)
	ctx.preferencesCall(store, "putSync", []pandaVal{key, original})
	ctx.preferencesCall(store, "flushSync", nil)
	if ctx.unsupported != "" || writes != 1 || rt.preferenceBytes != rt.preferenceStores["settings"].committedBytes {
		t.Fatalf("net unchanged write or leaked deferred bytes: %s %d %d", ctx.unsupported, writes, rt.preferenceBytes)
	}
}
