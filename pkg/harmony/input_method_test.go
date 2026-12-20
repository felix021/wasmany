package harmony

import (
	"os"
	"testing"
)

func TestCompiledInputMethod(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("ime")})
	if path := os.Getenv("WASMANY_IME_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := NewRuntime(hap, "ime.hap")
	if err != nil {
		t.Fatal(err)
	}
	if ui := rt.ExportUI(); ui.InputSession != 1 || ui.RenderMode != "abc" {
		t.Fatalf("start %s %d %s", ui.RenderMode, ui.InputSession, ui.Diagnostic)
	}
	check := func(action, value, want string) {
		t.Helper()
		ui := rt.DispatchAction(action, value)
		if ui.Diagnostic != "" || ui.Root.Children[0].Children[0].Children[0].Text != "Input event: "+want {
			t.Fatalf("unexpected input %s %+v", ui.Diagnostic, ui.Root)
		}
	}
	check("ime:1:insertText", "中文👋", "中文👋")
	check("ime:1:deleteRight", "", "1")
	c := &pandaExecCtx{rt: rt}
	call := func(name string, args ...pandaVal) pandaVal {
		return c.inputMethod("InputMethodController", name, args)
	}
	call("hideTextInput")
	check("ime:1:insertText", "hidden", "1")
	call("showTextInput")
	check("ime:1:insertText", "stale", "1")
	check("ime:2:insertText", "new", "new")
	key := pandaVal{kind: pvStr, s: "insertText"}
	fn := rt.ime.listeners[key.s][0]
	call("on", key, fn)
	if len(rt.ime.listeners[key.s]) != 1 {
		t.Fatal("duplicate listener")
	}
	call("off", key, fn)
	check("ime:2:insertText", "ignored", "new")
	call("detach")
	if rt.ExportUI().InputSession != 0 || len(rt.ime.listeners) != 0 || call("showTextInput").props["result"].props["code"].i != 12800009 || c.unsupported != "" {
		t.Fatal("detach", c.unsupported)
	}
}

func TestInputCallbackIsolation(t *testing.T) {
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	ctx := &pandaExecCtx{rt: &Runtime{}, pf: pf, running: true}
	// Increment a counter to distinguish asynchronous delivery from a synchronous call.
	props := map[string]pandaVal{"count": {kind: pvInt, i: 1}}
	fn := pandaVal{kind: pvFunc, props: props, members: map[string]pandaVal{}, fn: &PandaMethod{module: pf, Code: []byte{0x49, 0, 7, 0, 0x21, 0, 0x4a, 0, 7, 0, 0x65}}}
	call := func(method string, args ...pandaVal) { ctx.inputMethod("InputMethodController", method, args) }
	call("attach", pandaBool(true), emptyArray(), fn)
	if props["count"].i != 1 || len(ctx.jobs) != 1 {
		t.Fatal("expected deferred completion")
	}
	ctx.drainJobs()
	if props["count"].asString() != "2" {
		t.Fatal("callback missing", ctx.unsupported)
	}
	call("on", pandaVal{kind: pvStr, s: "insertText"}, fn)
	other := Runtime{}
	other.inputEvent("ime:1:insertText", "x")
	call("attach", pandaBool(true), emptyArray())
	ctx.rt.inputEvent("ime:2:insertText", "x")
	if props["count"].asString() != "2" || ctx.unsupported != "" {
		t.Fatal("editor leaked", ctx.unsupported)
	}
}
