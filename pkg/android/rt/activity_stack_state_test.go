package rt

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestActivityStackStateAPK(t *testing.T) {
	path := os.Getenv("WASMANY_ACTIVITY_STACK_APK")
	if path == "" {
		t.Skip("set WASMANY_ACTIVITY_STACK_APK to the APK built by mobile/tests/activity-stack")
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
	var find func(*UINodeSnap, string, string) *UINodeSnap
	find = func(node *UINodeSnap, text, hint string) *UINodeSnap {
		if node == nil || (hint != "" && node.Hint == hint) || (text != "" && node.Text == text) {
			return node
		}
		for _, child := range node.Children {
			if match := find(child, text, hint); match != nil {
				return match
			}
		}
		return nil
	}
	label := func(t *testing.T, e *Env, text string) *UINodeSnap {
		t.Helper()
		node := find(e.ExportUI().Root, text, "")
		if node == nil {
			t.Fatalf("label %q missing", text)
		}
		return node
	}
	input := func(t *testing.T, e *Env, hint string) *UINodeSnap {
		t.Helper()
		node := find(e.ExportUI().Root, "", hint)
		if node == nil {
			t.Fatalf("input %q missing", hint)
		}
		return node
	}
	write := func(t *testing.T, e *Env, hint, text string) {
		t.Helper()
		if !e.SetViewTextWithRowToken(input(t, e, hint).ID, text, 0) {
			t.Fatalf("input %q update failed", hint)
		}
	}
	read := func(t *testing.T, e *Env, hint, text string) {
		t.Helper()
		if got := input(t, e, hint).Text; got != text {
			t.Fatalf("input %q: got %q, want %q", hint, got, text)
		}
	}
	tap := func(t *testing.T, e *Env, text string) {
		t.Helper()
		node := label(t, e, text)
		if !e.TapViewWithRowToken(node.ID, node.RowToken) {
			t.Fatalf("click %q failed", text)
		}
	}
	back := func(t *testing.T, e *Env) {
		t.Helper()
		if !e.ExportUI().CanGoBack || !e.Back() {
			t.Fatal("task has no back action")
		}
	}
	save := func(t *testing.T, e *Env) []byte {
		t.Helper()
		state, err := e.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	restore := func(t *testing.T, state []byte) *Env {
		t.Helper()
		e := mount(t)
		if err := e.BootWithActivityState(state); err != nil {
			t.Fatal(err)
		}
		return e
	}
	const rootDraft, editorDraft, reviewDraft = "Root 草稿", "Editor 草稿", "Review 草稿"
	setup := func(t *testing.T, button, mode string) *Env {
		t.Helper()
		e := mount(t)
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		label(t, e, "Root fresh")
		write(t, e, "Root draft", rootDraft)
		tap(t, e, "Open editor")
		label(t, e, "Editor 501")
		write(t, e, "Editor draft", editorDraft)
		tap(t, e, button)
		label(t, e, "Review "+mode)
		write(t, e, "Review draft", reviewDraft)
		return e
	}
	t.Run("restore-drafts-intents-and-result", func(t *testing.T) {
		source := setup(t, "Open review", "direct")
		tap(t, source, "Prepare result")
		state := save(t, source)
		write(t, source, "Review draft", "Changed after saving")
		target := restore(t, state)
		label(t, target, "Review restored 0/0")
		label(t, target, "Review direct")
		label(t, target, "Prepared")
		read(t, target, "Review draft", reviewDraft)
		read(t, source, "Review draft", "Changed after saving")

		// A second checkpoint before the covered pages run their constructors
		// must retain their original state and their pending results.
		target = restore(t, save(t, target))
		label(t, target, "Review restored 0/0")
		back(t, target)
		label(t, target, "Editor 501")
		label(t, target, "Editor restored")
		label(t, target, "42/-1 "+reviewDraft+" with "+editorDraft)
		read(t, target, "Editor draft", editorDraft)
		tap(t, target, "Send editor result")
		label(t, target, "Root restored")
		label(t, target, "41/-1 "+editorDraft+" with "+rootDraft)
		read(t, target, "Root draft", rootDraft)
		if target.ExportUI().CanGoBack || target.Back() {
			t.Fatal("restored task continued below its root")
		}
	})
	t.Run("restore-queued-and-canceled-results", func(t *testing.T) {
		source := setup(t, "Queue two results", "covered")
		target := restore(t, save(t, source))
		back(t, target)
		events := "43/-1 first with " + editorDraft + " then 45/-1 second with " + editorDraft
		label(t, target, events)
		tap(t, target, "Open review")
		target = restore(t, save(t, target))
		back(t, target)
		label(t, target, events+" then 42/0 (none) with "+editorDraft)
	})
	t.Run("finished-launcher-not-restored", func(t *testing.T) {
		source := mount(t)
		if err := source.Boot(); err != nil {
			t.Fatal(err)
		}
		tap(t, source, "Open editor as root")
		label(t, source, "Editor 501")
		write(t, source, "Editor draft", editorDraft)
		tap(t, source, "Open review")
		target := restore(t, save(t, source))
		back(t, target)
		label(t, target, "Editor restored")
		read(t, target, "Editor draft", editorDraft)
		if target.TopAct != target.MainAct || target.ExportUI().CanGoBack {
			t.Fatal("launched Activity was not restored as the task root")
		}
	})
	t.Run("covered-save-failure-keeps-source", func(t *testing.T) {
		source := setup(t, "Open review", "direct")
		back(t, source)
		write(t, source, "Editor draft", "reject snapshot")
		tap(t, source, "Open review")
		before := source.TopAct
		state, err := source.SaveActivityState()
		if len(state) != 0 || err == nil || !strings.Contains(err.Error(), "Editor declined snapshot") {
			t.Fatalf("expected covered save error, got %d bytes and %v", len(state), err)
		}
		label(t, source, "Review direct")
		if source.TopAct != before || len(source.activityStack) != 2 {
			t.Fatal("failed save changed the running stack")
		}
		back(t, source)
		write(t, source, "Editor draft", editorDraft)
		save(t, source)
	})

	t.Run("distinct-instances-of-the-same-class", func(t *testing.T) {
		source := setup(t, "Open review", "direct")
		tap(t, source, "Open nested review")
		label(t, source, "Review nested")
		write(t, source, "Review draft", "Nested")
		tap(t, source, "Prepare result")
		target := restore(t, save(t, source))
		label(t, target, "Review nested")
		read(t, target, "Review draft", "Nested")
		back(t, target)
		label(t, target, "Review direct")
		read(t, target, "Review draft", reviewDraft)
		label(t, target, "44/-1 Nested with "+reviewDraft)
		back(t, target)
		label(t, target, "42/0 (none) with "+editorDraft)
	})
	t.Run("v1-and-v2-launcher-snapshots", func(t *testing.T) {
		source := mount(t)
		if err := source.Boot(); err != nil {
			t.Fatal(err)
		}
		write(t, source, "Root draft", rootDraft)
		var state activityStateSnapshot
		if err := json.Unmarshal(save(t, source), &state); err != nil {
			t.Fatal(err)
		}
		state.Format = 2
		for _, format := range []int{2, 1} {
			if format == 1 {
				state.Format, state.Bundle, state.Stack = 1, &state.Stack[0].Bundle, nil
			}
			snapshot, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			target := restore(t, snapshot)
			label(t, target, "Root restored")
			read(t, target, "Root draft", rootDraft)
			if target.Back() {
				t.Fatalf("v%d launcher restore created a stack", format)
			}
		}
	})
	t.Run("invalid-stack-keeps-target-unstarted", func(t *testing.T) {
		source := setup(t, "Open review", "direct")
		snapshot := save(t, source)
		for _, mutation := range []struct {
			name   string
			change func(*activityStateSnapshot)
		}{
			{"empty", func(state *activityStateSnapshot) { state.Stack = nil }},
			{"oversize", func(state *activityStateSnapshot) {
				initial := state.Stack[0]
				state.Stack = make([]activityStateEntry, activityStateMaxActivities+1)
				for i := range state.Stack {
					state.Stack[i] = initial
				}
			}},
			{"missing activity", func(state *activityStateSnapshot) { state.Stack[1].Activity = "Lorg/example/stack/Missing;" }},
			{"not an activity", func(state *activityStateSnapshot) { state.Stack[1].Activity = "Ljava/lang/String;" }},
			{"result target outside stack", func(state *activityStateSnapshot) { state.Stack[1].ResultTarget = 4 }},
			{"result target cycle", func(state *activityStateSnapshot) { state.Stack[1].ResultTarget = 3 }},
			{"legacy result target forward", func(state *activityStateSnapshot) {
				state.Format = 2
				state.Stack[0].ResultTarget = 2
				state.Stack[1].ResultTarget = 0
				state.Stack[1].Result = activityStateResult{}
			}},
			{"result target self", func(state *activityStateSnapshot) { state.Stack[1].ResultTarget = 2 }},
			{"result target negative", func(state *activityStateSnapshot) { state.Stack[1].ResultTarget = -1 }},
			{"malformed launch Intent", func(state *activityStateSnapshot) {
				state.Stack[1].Intent.Intent.Extras.Class = "Ljava/lang/String;"
			}},
			{"malformed queued result", func(state *activityStateSnapshot) {
				state.Stack[1].Pending = []activityStateResult{{Request: 42, Intent: &activityStateValue{Type: "string"}}}
			}},
			{"malformed covered state", func(state *activityStateSnapshot) {
				state.Stack[0].Bundle.Bundle["result"] = activityStateValue{Type: "bogus"}
			}},
		} {
			t.Run(mutation.name, func(t *testing.T) {
				var state activityStateSnapshot
				if err := json.Unmarshal(snapshot, &state); err != nil {
					t.Fatal(err)
				}
				mutation.change(&state)
				data, err := json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
				target := mount(t)
				if err := target.BootWithActivityState(data); err == nil || target.AppObj != nil || target.TopAct != nil {
					t.Fatalf("invalid task reached startup: %v", err)
				}
			})
		}
		label(t, source, "Review direct")
		read(t, source, "Review draft", reviewDraft)
	})

}

func BenchmarkActivityStackStateAPK(b *testing.B) {
	path := os.Getenv("WASMANY_ACTIVITY_STACK_APK")
	if path == "" {
		b.Skip("set WASMANY_ACTIVITY_STACK_APK to the APK built by mobile/tests/activity-stack")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	mount := func(b *testing.B) *Env {
		b.Helper()
		v := vm.New()
		v.LogFunc = func(line string) {
			if strings.HasPrefix(line, "[activity]") {
				b.Error(line)
			}
		}
		e := NewEnv(v, NewVFS(""))
		e.SurfaceWidth = 380
		if err := e.MountAPK(apk); err != nil {
			b.Fatal(err)
		}
		return e
	}
	source := mount(b)
	if err := source.Boot(); err != nil {
		b.Fatal(err)
	}
	var click func(*UINodeSnap, string) bool
	click = func(node *UINodeSnap, text string) bool {
		if node == nil {
			return false
		}
		if node.Text == text {
			return source.TapViewWithRowToken(node.ID, node.RowToken)
		}
		for _, child := range node.Children {
			if click(child, text) {
				return true
			}
		}
		return false
	}
	for _, action := range []string{"Open editor", "Open review", "Prepare result"} {
		if !click(source.ExportUI().Root, action) {
			b.Fatalf("click %q failed", action)
		}
	}
	state, err := source.SaveActivityState()
	if err != nil || len(source.activityStack) != 2 {
		b.Fatalf("save three Activity instances: %v", err)
	}
	b.Run("save-three-activities", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := source.SaveActivityState(); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(len(state)), "snapshot-B")
	})
	b.Run("restore-top-activity", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			e := mount(b)
			b.StartTimer()
			if err := e.BootWithActivityState(state); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("restore-and-reveal-all", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			e := mount(b)
			b.StartTimer()
			if err := e.BootWithActivityState(state); err != nil {
				b.Fatal(err)
			}
			if !e.Back() || !e.Back() || len(e.activityStack) != 0 {
				b.Fatal("could not reveal the two covered Activities")
			}
		}
	})
}
