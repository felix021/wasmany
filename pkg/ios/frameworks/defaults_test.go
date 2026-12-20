package frameworks

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/preferences"
)

func TestDefaultsRestorePropertyList(t *testing.T) {
	e, _, _, _ := layoutScene()
	data := preferences.Snapshot{"standard": {}}
	e.SavePreferences = func(edit preferences.Edit) {
		for k, v := range edit.Values {
			if v == nil {
				delete(data[edit.Scope], k)
			} else {
				data[edit.Scope][k] = *v
			}
		}
	}
	d := newNSDictData()
	values := []uint64{e.MakeNSNumberInt(math.MaxInt64), e.MakeNSNumberBool(true), e.MakeNSNumberFloat(-1.75), e.RT.MakeNSString("中文😀"), e.MakeNSData([]byte{0, 255}), e.RT.AllocHostObj("NSDate", time.Unix(123, 456).UTC())}
	d.Set("items", e.RT.MakeNSString("items"), e.MakeNSArray(values))
	ptr := e.RT.AllocHostObj("NSDictionary", d)
	defaults := e.RT.CallObjC(e.RT.Classes["NSUserDefaults"].Addr, "standardUserDefaults")
	key := e.RT.MakeNSString("data")
	e.RT.CallObjC(defaults, "setObject:forKey:", ptr, key)
	other, _, _, _ := layoutScene()
	other.RestorePreferences(data)
	defaults2 := other.RT.CallObjC(other.RT.Classes["NSUserDefaults"].Addr, "standardUserDefaults")
	copy := other.RT.CallObjC(defaults2, "dictionaryForKey:", other.RT.MakeNSString("data"))
	before, ok := e.encodeDefault(ptr, 0)
	after, ok2 := other.encodeDefault(copy, 0)
	if !ok || !ok2 || !reflect.DeepEqual(before, after) || len(after.Fields["items"].Items) != len(values) {
		t.Fatalf("before %+v after %+v", before, after)
	}
	if v := other.RT.CallObjC(defaults2, "arrayForKey:", other.RT.MakeNSString("data")); v != 0 {
		t.Fatal("wrong type returned")
	}
	e.RT.CallObjC(defaults, "removeObjectForKey:", key)
	if len(data["standard"]) != 0 {
		t.Fatal("removal not persisted")
	}
}

func TestRegisteredDefaultsAndFloatingPointKeys(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	defaults := rt.CallObjC(rt.Classes["NSUserDefaults"].Addr, "standardUserDefaults")
	key := rt.MakeNSString("fraction")
	var changes int
	e.SavePreferences = func(edit preferences.Edit) {
		changes++
		if _, ok := edit.Values["fraction"]; !ok {
			t.Fatal("wrong preference key")
		}
	}
	rt.CallObjC(defaults, "registerDefaults:", e.MakeNSDictionary(map[string]uint64{"fraction": e.MakeNSNumberInt(8)}))
	if changes != 0 || rt.CallObjC(defaults, "integerForKey:", key) != 8 {
		t.Fatal("registration domain")
	}
	rt.CPU.SetD(0, 1.75)
	rt.CallObjC(defaults, "setDouble:forKey:", key)
	if changes != 1 {
		t.Fatal(changes)
	}
	ptr := rt.CallObjC(defaults, "objectForKey:", key)
	if n, ok := e.ReadNSNumber(ptr); !ok || n.FltVal != 1.75 {
		t.Fatal(n)
	}
	rt.CallObjC(defaults, "removeObjectForKey:", key)
	if changes != 2 || rt.CallObjC(defaults, "integerForKey:", key) != 8 {
		t.Fatal("registered fallback")
	}
}
