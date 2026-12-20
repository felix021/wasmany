package rt

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/preferences"
)

func TestPreferenceEdits(t *testing.T) {
	e := rowLayout()
	v := e.VM
	const prefs = "Landroid/content/SharedPreferences;"
	const editor = "Landroid/content/SharedPreferences$Editor;"
	obj := v.NewObjectWithData(prefs, "p")
	e.Prefs["p"] = map[string]any{"old": "keep"}
	var edits []preferences.Edit
	e.SavePreferences = func(edit preferences.Edit) { edits = append(edits, edit) }
	ed, _ := v.CallVirtual(obj, "edit", "()"+editor)
	put := func(name, typ, key string, value vm.Val) {
		t.Helper()
		got, ex := v.CallVirtual(ed.Ref, name, "(Ljava/lang/String;"+typ+")"+editor, vm.RefVal(v.NewString(key)), value)
		if ex != nil || got.Ref != ed.Ref {
			t.Fatalf("bad editor %s", name)
		}
	}
	put("putLong", "J", "big", vm.LongVal(math.MaxInt64))
	put("putFloat", "F", "negative", vm.FloatVal(-1.25))
	put("putInt", "I", "number", vm.IntVal(-9))
	put("putString", "Ljava/lang/String;", "text", vm.RefVal(v.NewString("你好😀")))
	put("putBoolean", "Z", "off", vm.BoolVal(false))
	set := e.stringSet([]string{"a", "b"})
	put("putStringSet", "Ljava/util/Set;", "items", vm.RefVal(set))
	v.CallVirtual(set, "clear", "()V")
	v.CallVirtual(ed.Ref, "clear", "()"+editor)
	if len(edits) != 0 || len(e.Prefs["p"]) != 1 {
		t.Fatal("staged changes became visible")
	}
	v.CallVirtual(ed.Ref, "apply", "()V")
	if len(edits) != 1 || !edits[0].Clear || len(edits[0].Values) != 6 || len(e.Prefs["p"]) != 6 {
		t.Fatal("clear must precede puts", edits)
	}
	data := preferences.Snapshot{"p": {}}
	for k, s := range edits[0].Values {
		data["p"][k] = *s
	}
	other := rowLayout()
	other.RestorePreferences(data)
	got := other.Prefs["p"]
	if got["big"] != int64(math.MaxInt64) || got["number"] != int32(-9) || got["negative"] != float32(-1.25) || got["text"] != "你好😀" || got["off"] != false || len(got["items"].([]string)) != 2 {
		t.Fatal(got)
	}
	put("putString", "Ljava/lang/String;", "text", vm.NullVal())
	v.CallVirtual(ed.Ref, "remove", "(Ljava/lang/String;)"+editor, vm.RefVal(v.NewString("number")))
	result, _ := v.CallVirtual(ed.Ref, "commit", "()Z")
	if !result.Bool() || len(edits) != 2 || edits[1].Clear || len(edits[1].Values) != 2 || len(e.Prefs["p"]) != 4 {
		t.Fatal("editor reuse", edits)
	}
}
