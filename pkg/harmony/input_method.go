package harmony

import (
	"slices"
	"strconv"
	"strings"
)

// Each self-drawn editor attaches its own input session. Events from a
// previous browser snapshot must never reach a newly attached editor.
type inputController struct {
	attached, visible bool
	session           uint64
	listeners         map[string][]pandaVal
}

func (c *inputController) visibleSession() uint64 {
	if c.attached && c.visible {
		return c.session
	}
	return 0
}

func (ctx *pandaExecCtx) inputMethod(comp, method string, args []pandaVal) pandaVal {
	if comp == "inputMethod" && method == "getController" && len(args) == 0 {
		return pandaVal{kind: pvArkComp, s: "InputMethodController"}
	}
	invalid := func() pandaVal { ctx.unsupported = "unsupported " + comp + "." + method; return pandaVal{} }
	if comp != "InputMethodController" || ctx.rt == nil {
		return invalid()
	}
	c := &ctx.rt.ime
	if method == "on" || method == "off" {
		if len(args) < 1 || len(args) > 2 || args[0].kind != pvStr {
			return invalid()
		}
		event := args[0].s
		switch event {
		case "insertText", "deleteLeft", "deleteRight":
		default:
			ctx.unsupported = "unsupported input event " + event
			return pandaVal{}
		}
		if method == "off" && (len(args) == 1 || args[1].kind == pvUndef) {
			delete(c.listeners, event)
			return pandaVal{}
		}
		if len(args) != 2 || args[1].kind != pvFunc || args[1].fn == nil || args[1].identity() == 0 {
			return invalid()
		}
		list := c.listeners[event]
		idx := slices.IndexFunc(list, func(v pandaVal) bool { return v.identity() == args[1].identity() })
		if method == "off" {
			if idx >= 0 {
				c.listeners[event] = slices.Delete(list, idx, idx+1)
			}
		} else if idx < 0 {
			if !c.attached || len(list) >= 256 {
				return invalid()
			}
			if c.listeners == nil {
				c.listeners = make(map[string][]pandaVal)
			}
			c.listeners[event] = append(list, args[1])
		}
		return pandaVal{}
	}
	var callback pandaVal
	if n := len(args); n > 0 && args[n-1].kind == pvFunc {
		callback = args[n-1]
		args = args[:n-1]
		if callback.fn == nil || len(ctx.jobs) >= 256 {
			return invalid()
		}
	}
	if method != "attach" && len(args) != 0 {
		return invalid()
	}
	var err pandaVal
	switch method {
	case "attach":
		if len(args) != 2 || args[0].kind != pvBool || args[1].kind != pvObj {
			return invalid()
		}
		if c.attached {
			c.listeners = nil
		}
		c.attached, c.visible = true, args[0].i != 0
		c.session++
	case "detach":
		c.attached, c.visible, c.listeners = false, false, nil
	case "showTextInput", "hideTextInput":
		if !c.attached {
			err = pandaVal{kind: pvObj, props: map[string]pandaVal{"code": {kind: pvInt, i: 12800009}, "message": {kind: pvStr, s: "input method client detached"}}}
		} else {
			if !c.visible && method == "showTextInput" {
				c.session++
			}
			c.visible = method == "showTextInput"
		}
	default:
		return invalid()
	}
	if callback.kind == pvFunc {
		ctx.jobs = append(ctx.jobs, &arkContinuation{receiver: callback, args: []pandaVal{err}, moduleDepth: ctx.moduleDepth})
		return pandaVal{}
	}
	p := newPromise()
	ctx.settlePromise(p, err, err.kind != pvUndef)
	return p
}

func (rt *Runtime) inputEvent(action, value string) {
	id, event, ok := strings.Cut(strings.TrimPrefix(action, "ime:"), ":")
	session := rt.visibleInputSession()
	if !ok || session == 0 || id != strconv.FormatUint(session, 10) {
		return
	}
	arg := pandaVal{kind: pvStr, s: value}
	switch event {
	case "insertText":
		if value == "" {
			return
		}
	case "deleteLeft", "deleteRight":
		arg = pandaVal{kind: pvInt, i: 1}
	default:
		return
	}
	ctx := &pandaExecCtx{rt: rt}
	if rt.activePage != nil {
		ctx.closures = rt.activePage.closures
	}
	for _, fn := range slices.Clone(rt.ime.listeners[event]) {
		if rt.ime.visibleSession() != session {
			break
		}
		ctx.pf = fn.fn.module
		ctx.invoke(fn, 0, arg)
		if ctx.unsupported != "" {
			rt.actionDiagnostic = ctx.unsupported
			break
		}
	}
}
