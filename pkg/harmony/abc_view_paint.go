package harmony

import (
	"reflect"
	"slices"
)

type arkViewPaint struct {
	fields     []arkPaintField
	handlers   []arkPaintHandler
	nodes      []HarmonyNode
	theme      string
	elements   int
	firstElem  int
	actions    int
	parentLast bool
}

type arkPaintField struct {
	key      string
	value    pandaVal
	ref      reflect.Value
	observed bool
}

type arkPaintHandler struct {
	action string
	fn     pandaVal
}

type arkPaintCapture struct {
	owner    uintptr
	fields   []arkPaintField
	excluded bool
	depth    int
	first    int
}

// Restrict reuse to declarative leaf builds. Constructors, module evaluation,
// async code, even guest writes to a fresh object take the regular VM path.
func safePaintOpcode(op byte) bool {
	switch op {
	case 0, 1, 2, 3, 4, 0x64, 0x65, 0x6a, 0x6b, 0x6f, 0xd5,
		0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1f, 0x20, 0x21, 0x22, 0x23, 0x24, 0x27, 0x28,
		0x3e, 0x3f, 0x41, 0x8c, 0x42, 0x49, 0x90, 0x93, 0x33, 0x74,
		0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f, 0x30, 0x31, 0x73,
		0x44, 0x45, 0x60, 0x61, 0x62, 0x63,
		0x4d, 0x4e, 0x98, 0x4f, 0x50, 0x9a, 0x51, 0x9b, 0x9c, 0x58, 0x59:
		return true
	}
	return false
}

func (p *arkPaintCapture) observeProperty(receiver pandaVal, key string) {
	if p.excluded || receiver.kind <= pvStr || receiver.kind == pvArkComp {
		return
	}
	if receiver.kind != pvObj || receiver.identity() != p.owner {
		if key != "get" || !p.ownsObservedProperty(receiver) {
			p.excluded = true
		}
		return
	}
	for _, field := range p.fields {
		if field.key == key {
			return
		}
	}
	value := receiver.props[key]
	field := arkPaintField{key: key}
	switch {
	case value.kind <= pvStr:
		field.value = value
	case value.kind == pvAccessor:
		// Invoke the getter normally. Its reads are tracked recursively.
		field.ref, field.value.kind = reflect.ValueOf(value.props), pvAccessor
	case value.kind == pvObj && value.s == "property":
		field.value = readObservedProperty(value)
		if field.value.kind > pvStr {
			p.excluded = true
			return
		}
		field.ref, field.observed = reflect.ValueOf(value.props), true
	default:
		p.excluded = true
		return
	}
	if p.fields == nil {
		p.fields = make([]arkPaintField, 0, 4)
	}
	p.fields = append(p.fields, field)
}

func (p *arkPaintCapture) ownsObservedProperty(receiver pandaVal) bool {
	if receiver.kind != pvObj || receiver.s != "property" {
		return false
	}
	id := reflect.ValueOf(receiver.props)
	for _, field := range p.fields {
		if field.observed && field.ref == id {
			return true
		}
	}
	return false
}

func (p *arkPaintCapture) safeCall(callee, receiver pandaVal, args []pandaVal) bool {
	if callee.kind == pvUndef && len(args) == 0 && p.ownsObservedProperty(receiver) {
		return true
	}
	if callee.kind == pvFunc || callee.kind == pvBuiltin && receiver.kind == pvStr {
		return true
	}
	if callee.kind != pvArkComp {
		return false
	}
	switch callee.s {
	case "ViewPU.observeComponentCreation", "ViewPU.observeComponentCreation2", "ViewPU.ifElseBranchUpdateFunction",
		"Column.create", "Column.pop", "Row.create", "Row.pop", "Stack.create", "Stack.pop", "Flex.create", "Flex.pop",
		"Text.create", "Text.pop", "Text.fontSize", "Text.fontColor", "Text.fontWeight",
		"Span.create", "Span.pop", "Span.fontSize", "Span.fontColor", "Span.fontWeight",
		"Image.create", "Image.pop", "Divider.create", "Divider.pop", "Button.createWithLabel",
		"Button.createWithChild", "Button.pop", "Button.onClick", "Button.backgroundColor":
		return true
	}
	return false
}

// A modifier must affect a node owned by this paint. Before the first child
// or after a container pop, lastCreated can still point at the caller.
func (ctx *pandaExecCtx) paintOwnsLast(callee pandaVal, p *arkPaintCapture) bool {
	switch callee.s {
	case "Text.fontSize", "Text.fontColor", "Text.fontWeight", "Span.fontSize", "Span.fontColor",
		"Span.fontWeight", "Button.onClick", "Button.backgroundColor":
		depth := len(ctx.stack)
		if depth > p.depth {
			return true
		}
		if depth < p.depth {
			return false
		}
		nodes := ctx.outputAt(depth)
		return len(nodes) > p.first && ctx.lastCreated == &nodes[len(nodes)-1]
	default:
		return true
	}
}

func (p *arkViewPaint) reusable(props map[string]pandaVal, theme string, elements int) bool {
	if p == nil || p.theme != theme || (p.elements != 0 && p.firstElem != elements) {
		return false
	}
	for _, field := range p.fields {
		current := props[field.key]
		if field.ref.IsValid() && reflect.ValueOf(current.props) != field.ref {
			return false
		}
		if field.observed {
			if current.kind != pvObj || current.s != "property" {
				return false
			}
			current = readObservedProperty(current)
		} else if field.value.kind == pvAccessor {
			if current.kind != pvAccessor {
				return false
			}
			continue
		}
		if !sameComponentScalar(field.value, current) {
			return false
		}
	}
	return true
}

func (ctx *pandaExecCtx) outputAt(depth int) []HarmonyNode {
	if depth == 0 {
		return ctx.rootKids
	}
	return ctx.stack[depth-1].node.Children
}

func (ctx *pandaExecCtx) paintComponent(child pandaVal, index, depth int) {
	if ctx.rt == nil || ctx.rt.activePage == nil || index < 0 || ctx.enclosingWindow() != nil {
		ctx.execPandaMethod(child.fn, depth+1)
		return
	}
	theme := ctx.rt.ThemePrimary
	if paint := ctx.children[index].paint; paint.reusable(child.props, theme, ctx.elements) {
		for _, node := range paint.nodes {
			ctx.appendLeaf(node)
		}
		for _, handler := range paint.handlers {
			ctx.closures[handler.action] = handler.fn
		}
		ctx.elements += paint.elements
		ctx.nextAction += paint.actions
		if paint.parentLast && len(ctx.stack) > 0 {
			ctx.lastCreated = &ctx.stack[len(ctx.stack)-1].node
		}
		return
	}
	ctx.children[index].paint = nil
	stackDepth := len(ctx.stack)
	firstNode := len(ctx.outputAt(stackDepth))
	firstElem, firstAction := ctx.elements, ctx.nextAction
	parent := ctx.paint
	capture := &arkPaintCapture{owner: child.identity(), depth: stackDepth, first: firstNode}
	ctx.paint = capture
	ctx.execPandaMethod(child.fn, depth+1)
	ctx.paint = parent
	if capture.excluded || ctx.unsupported != "" || len(ctx.stack) != stackDepth {
		return
	}
	output := ctx.outputAt(stackDepth)
	if len(output) <= firstNode {
		return
	}
	fragment := &arkViewPaint{
		fields: capture.fields, nodes: slices.Clone(output[firstNode:]), theme: theme, firstElem: firstElem,
		elements: ctx.elements - firstElem, actions: ctx.nextAction - firstAction,
		parentLast: stackDepth > 0 && ctx.lastCreated == &ctx.stack[stackDepth-1].node,
	}
	fragment.copyHandlers(fragment.nodes, ctx.closures)
	ctx.children[index].paint = fragment
}

func (p *arkViewPaint) copyHandlers(nodes []HarmonyNode, closures map[string]pandaVal) {
	for _, node := range nodes {
		if fn, ok := closures[node.Action]; ok {
			p.handlers = append(p.handlers, arkPaintHandler{action: node.Action, fn: fn})
		}
		p.copyHandlers(node.Children, closures)
	}
}
