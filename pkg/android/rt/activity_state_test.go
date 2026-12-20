package rt

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestActivityStateAPK(t *testing.T) {
	path := os.Getenv("WASMANY_ACTIVITY_STATE_APK")
	if path == "" {
		t.Skip("set WASMANY_ACTIVITY_STATE_APK to the APK built by mobile/tests/activity-state")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mount := func(t *testing.T) *Env {
		t.Helper()
		v := vm.New()
		v.LogFunc = func(line string) { t.Log(line) }
		e := NewEnv(v, NewVFS(t.TempDir()))
		e.SurfaceWidth = 380
		if err := e.MountAPK(apk); err != nil {
			t.Fatal(err)
		}
		return e
	}
	boot := func(t *testing.T) *Env {
		t.Helper()
		e := mount(t)
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	var find func(*UINodeSnap, func(*UINodeSnap) bool) *UINodeSnap
	find = func(n *UINodeSnap, match func(*UINodeSnap) bool) *UINodeSnap {
		if n == nil || match(n) {
			return n
		}
		for _, child := range n.Children {
			if out := find(child, match); out != nil {
				return out
			}
		}
		return nil
	}
	requireLabel := func(t *testing.T, e *Env, text string) *UINodeSnap {
		t.Helper()
		n := find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Text == text })
		if n == nil {
			t.Fatalf("label %q missing", text)
		}
		return n
	}
	edit := func(t *testing.T, e *Env) *UINodeSnap {
		t.Helper()
		n := find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Hint == "Draft text" })
		if n == nil {
			t.Fatal("EditText missing")
		}
		return n
	}
	tap := func(t *testing.T, e *Env, text string) {
		t.Helper()
		n := requireLabel(t, e, text)
		if !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("could not click %q", text)
		}
		e.LayoutIfNeeded()
	}
	write := func(t *testing.T, e *Env, text string) {
		t.Helper()
		if !e.SetViewTextWithRowToken(edit(t, e).ID, text, 0) {
			t.Fatal("could not set draft")
		}
	}
	const draft = "Unsaved draft 草稿"
	t.Run("same-process-versus-new-process", func(t *testing.T) {
		source := boot(t)
		requireLabel(t, source, "Count 0 instance 1 fresh")
		write(t, source, draft)
		tap(t, source, "Increment")
		act := source.TopAct
		snapshot, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		if source.TopAct != act || act.GetField("_stopped").Bool() {
			t.Fatal("saving changed the live Activity")
		}
		tap(t, source, "Recreate")
		requireLabel(t, source, "Restored 1 instance 2 retained")
		if source.TopAct == act || edit(t, source).Text != draft {
			t.Fatalf("same-process recreate kept the old Activity or lost %q", edit(t, source).Text)
		}
		write(t, source, "Changed after saving")
		target := mount(t)
		if err := target.BootWithActivityState(snapshot); err != nil {
			t.Fatal(err)
		}
		requireLabel(t, target, "Restored 1 instance 1 fresh")
		if target.VM == source.VM || target.TopAct == source.TopAct || edit(t, target).Text != draft {
			t.Fatalf("restored process shared state or lost draft, got %q", edit(t, target).Text)
		}
		write(t, target, "Other process")
		if edit(t, source).Text != "Changed after saving" {
			t.Fatal("writing to restored Env changed the source")
		}
		cold := boot(t)
		requireLabel(t, cold, "Count 0 instance 1 fresh")
		if edit(t, cold).Text != "" {
			t.Fatal("ordinary cold boot restored a draft")
		}
		if err := target.BootWithActivityState(snapshot); err == nil {
			t.Fatal("restoration accepted an already running Env")
		}
	})
	t.Run("legacy-parcel-slots", func(t *testing.T) {
		source := boot(t)
		write(t, source, draft)
		raw, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		var saved activityStateSnapshot
		if err = json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		state := saved.Stack[0].Bundle.Bundle
		item := state["draft"]
		if len(item.List) != 1 || len(item.Numbers) != 1 || len(item.Bytes) == 0 {
			t.Fatal("expected inline fields and one nested bundle")
		}
		item.Numbers[0] = int64(len(item.Bytes))
		bad, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		if err = mount(t).BootWithActivityState(bad); err == nil {
			t.Fatal("accepted an out-of-range reference")
		}
		item.Numbers = nil
		item.Bytes = nil
		item.List = []activityStateValue{
			{Type: "parcel-string", Text: "round trip"},
			{Type: "parcel-long", Number: -1<<63 + 7},
			item.List[0],
		}
		state["draft"] = item
		legacy, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		target := mount(t)
		if err = target.BootWithActivityState(legacy); err != nil {
			t.Fatal(err)
		}
		requireLabel(t, target, "Restored 0 instance 1 fresh")
		if edit(t, target).Text != draft {
			t.Fatal("legacy restoration lost text")
		}
	})
	t.Run("failed-save-keeps-source", func(t *testing.T) {
		source := boot(t)
		write(t, source, draft)
		tap(t, source, "Toggle save error")
		old := source.TopAct
		if data, err := source.SaveActivityState(); len(data) != 0 || err == nil || !strings.Contains(err.Error(), "Requested save error") {
			t.Fatalf("save returned %d bytes and %v", len(data), err)
		}
		tap(t, source, "Recreate")
		requireLabel(t, source, "Count 0 instance 1 fresh save error")
		if source.TopAct != old || old.GetField("_stopped").Bool() || edit(t, source).Text != draft {
			t.Fatal("failed recreate disrupted the original Activity")
		}
		tap(t, source, "Toggle save error")
		if _, err := source.SaveActivityState(); err != nil {
			t.Fatalf("save after fixing error: %v", err)
		}
	})
	t.Run("invalid-state-keeps-target-unstarted", func(t *testing.T) {
		source := boot(t)
		snapshot, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		for _, mutation := range []struct {
			name   string
			change func(*Env, []byte) []byte
		}{
			{"corrupt", func(e *Env, b []byte) []byte { return []byte("{") }},
			{"oversize", func(e *Env, b []byte) []byte { return make([]byte, activityStateMaxBytes+1) }},
			{"version", func(e *Env, b []byte) []byte { e.VersionCode++; return b }},
			{"package", func(e *Env, b []byte) []byte { e.PkgName = "org.example.other"; return b }},
			{"different APK", func(e *Env, b []byte) []byte {
				e.VFS.MountReadOnly("/data/app/"+e.PkgName+"/base.apk", append(bytes.Clone(apk), 0))
				return b
			}},
			{"missing Parcelable type", func(e *Env, b []byte) []byte {
				return bytes.ReplaceAll(b, []byte("Lorg/example/state/Main$Draft;"), []byte("Lorg/example/state/Missing;"))
			}},
		} {
			t.Run(mutation.name, func(t *testing.T) {
				target := mount(t)
				if err := target.BootWithActivityState(mutation.change(target, snapshot)); err == nil ||
					target.AppObj != nil || target.TopAct != nil {
					t.Fatalf("invalid state reached Activity startup: err=%v", err)
				}
			})
		}
	})
}

func TestActivityStateCodecRejectsInvalidGraphs(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	root := v.NewObjectWithData(bundleClass, make(map[string]vm.Val))
	codec := &activityStateCodec{e: e, active: make(map[*vm.Object]bool)}
	bundleValues(root)["cycle"] = vm.RefVal(root)
	if _, err := codec.save(vm.RefVal(root), 0); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("cycle: %v", err)
	}
	clear(bundleValues(root))
	bundleValues(root)["unsupported"] = vm.RefVal(v.NewObject("Ljava/lang/Object;"))
	if _, err := codec.save(vm.RefVal(root), 0); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("unsupported value: %v", err)
	}
}
