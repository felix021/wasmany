package harmony

import (
	"encoding/binary"
	"strings"
)

type moduleLink struct {
	source string
	name   string
}

// A module record starts with a request table, then counted arrays of
// regular imports, namespace imports, local exports and indirect exports.
type moduleRecord struct {
	requests []byte
	imports  []byte
	local    []byte
	indirect []byte
	stars    []byte
}

func (pf *PandaFile) readModule(record uint32) moduleRecord {
	if record == 0 || uint64(record)+8 > uint64(len(pf.RawData)) {
		return moduleRecord{}
	}
	b := pf.RawData[record+4:]
	u32 := binary.LittleEndian.Uint32
	table := func(stride int) []byte {
		if len(b) < 4 {
			return nil
		}
		count := uint64(u32(b))
		b = b[4:]
		if count*uint64(stride) > uint64(len(b)) {
			b = nil
			return nil
		}
		n := int(count) * stride
		block := b[:n]
		b = b[n:]
		return block
	}
	r := moduleRecord{requests: table(4), imports: table(10)}
	table(6)
	r.local = table(8)
	r.indirect = table(10)
	r.stars = table(2)
	return r
}

func (pf *PandaFile) moduleName(row []byte) string {
	s, _ := readPandaString(pf.RawData, int(binary.LittleEndian.Uint32(row)))
	return s
}
func (pf *PandaFile) request(r moduleRecord, ref []byte, name string) moduleLink {
	off := int(binary.LittleEndian.Uint16(ref)) * 4
	if off+4 > len(r.requests) {
		return moduleLink{}
	}
	source := pf.moduleName(r.requests[off:])
	source = strings.TrimPrefix(strings.TrimPrefix(source, "@bundle:"), "@package:")
	return moduleLink{source, name}
}

type moduleExport struct {
	owner   *PandaClass
	slot    int
	render  *PandaMethod
	name    string
	builtin string
	native  string
}

func (pf *PandaFile) resolveImport(pm *PandaMethod, index int) (*moduleExport, string) {
	if pm.classIndex < 0 || pm.classIndex >= len(pf.Classes) {
		return nil, ""
	}
	r := pf.readModule(pf.Classes[pm.classIndex].moduleRecord)
	if index < 0 || index >= len(r.imports)/10 {
		return nil, ""
	}
	row := r.imports[index*10:]
	entry := pf.request(r, row[8:], pf.moduleName(row[4:]))
	return pf.resolveExport(entry)
}

func (pf *PandaFile) resolveExport(entry moduleLink) (*moduleExport, string) {
	visited := map[moduleLink]bool{}
	var resolve func(moduleLink, int) *moduleExport
	resolve = func(link moduleLink, depth int) *moduleExport {
		if link.source == "" || link.name == "" || depth > 12 || len(visited) >= 256 || visited[link] {
			return nil
		}
		visited[link] = true
		if (link.source == "@kit:ArkUI" || link.source == "@ohos:router") && link.name == "router" {
			return &moduleExport{builtin: "router"}
		}
		if link.source == "@ohos:arkui.node" && link.name == "NodeController" {
			return &moduleExport{builtin: link.name}
		}
		if (link.source == "@kit:ArkData" && link.name == "preferences") ||
			(link.source == "@ohos:data.preferences" && link.name == "default") {
			return &moduleExport{builtin: "preferences"}
		}
		if (link.source == "@kit:CoreFileKit" && link.name == "fileIo") ||
			(link.source == "@ohos:file.fs" && link.name == "default") {
			return &moduleExport{builtin: "fileIo"}
		}
		if link.name == "default" {
			switch link.source {
			case "@ohos:router":
				return &moduleExport{builtin: "router"}
			case "@ohos:inputMethod":
				return &moduleExport{builtin: "inputMethod"}
			case "@ohos:hilog":
				return &moduleExport{builtin: "hilog"}
			case "@ohos:app.ability.UIAbility":
				return &moduleExport{builtin: "UIAbility"}
			case "@ohos:app.ability.ChildProcess":
				return &moduleExport{builtin: "ChildProcess"}
			case "@ohos:util.HashMap", "@ohos:util.List", "@ohos:util.ArrayList":
				return &moduleExport{builtin: strings.TrimPrefix(link.source, "@ohos:util.")}
			}
		}
		i, ok := pf.classesByName[link.source]
		if !ok && strings.HasPrefix(link.source, "@app:") {
			return &moduleExport{native: link.source, name: link.name}
		}
		if !ok || pf.decodeClass(i) != nil {
			return nil
		}
		cls := &pf.Classes[i]
		rec := pf.readModule(cls.moduleRecord)
		// Aliases of the same local binding share a module slot.
		slots := map[string]int{}
		for b := rec.local; len(b) > 0; b = b[8:] {
			local := pf.moduleName(b)
			slot, exists := slots[local]
			if !exists {
				slot = len(slots)
				slots[local] = slot
			}
			if pf.moduleName(b[4:]) != link.name {
				continue
			}
			var render *PandaMethod
			for j := range cls.Methods {
				m := &cls.Methods[j]
				if m.Name == "initialRender" || strings.HasSuffix(m.Name, "#initialRender") {
					if render != nil {
						return nil
					}
					render = m
				}
			}
			return &moduleExport{owner: cls, slot: slot, render: render, name: local}
		}
		for b := rec.indirect; len(b) > 0; b = b[10:] {
			if pf.moduleName(b) == link.name {
				return resolve(pf.request(rec, b[8:], pf.moduleName(b[4:])), depth+1)
			}
		}
		if link.name == "default" {
			return nil
		}
		var found *moduleExport
		for b := rec.stars; len(b) > 0; b = b[2:] {
			if m := resolve(pf.request(rec, b, link.name), depth+1); m != nil {
				if found != nil && *found != *m {
					return nil
				}
				found = m
			}
		}
		return found
	}
	binding := resolve(entry, 0)
	if binding == nil {
		return nil, entry.source + "." + entry.name
	}
	return binding, entry.name
}

// A parsed file can be shared, but module slots and failures belong to the
// application. Installing the instance before running its entry also allows
// cyclic imports to read already initialized bindings.
type moduleInstance struct {
	slots   map[int]pandaVal
	imports map[int]*moduleExport
	failure string
	started bool
}

func (ctx *pandaExecCtx) module(cls *PandaClass) *moduleInstance {
	if ctx.rt.abcModules == nil {
		ctx.rt.abcModules = make(map[*PandaClass]*moduleInstance)
	}
	m := ctx.rt.abcModules[cls]
	if m == nil {
		m = &moduleInstance{slots: map[int]pandaVal{}, imports: map[int]*moduleExport{}}
		ctx.rt.abcModules[cls] = m
	}
	return m
}

func (ctx *pandaExecCtx) moduleValue(pm *PandaMethod, index, depth int, external bool) pandaVal {
	if ctx.rt == nil || ctx.pf == nil || pm.classIndex < 0 || pm.classIndex >= len(ctx.pf.Classes) {
		ctx.unsupported = "missing module context"
		return pandaVal{}
	}
	owner := &ctx.pf.Classes[pm.classIndex]
	if external {
		importer := ctx.module(owner)
		binding := importer.imports[index]
		if binding == nil {
			var name string
			binding, name = ctx.pf.resolveImport(pm, index)
			if binding == nil {
				ctx.unsupported = "unresolved external module " + name
				return pandaVal{}
			}
			importer.imports[index] = binding
		}
		return ctx.readExport(binding, depth)
	}
	return ctx.readSlot(owner, index, depth)
}

func (ctx *pandaExecCtx) readExport(binding *moduleExport, depth int) pandaVal {
	if binding.native != "" {
		return ctx.nativeExport(binding)
	}
	if binding.render != nil {
		for i := range binding.owner.Methods {
			if binding.owner.Methods[i].Name != "func_main_0" {
				continue
			}
			cls := ctx.readSlot(binding.owner, binding.slot, depth)
			if cls.kind != pvClass {
				return cls
			}
			render := cls.props["prototype"].props["initialRender"]
			if render.kind != pvFunc {
				return cls
			}
			return pandaVal{kind: pvComponent, fn: render.fn, s: binding.name, props: cls.props, env: render.env, members: map[string]pandaVal{"class": cls}}
		}
		return pandaVal{kind: pvComponent, fn: binding.render, s: binding.name}
	}
	if binding.builtin != "" {
		return pandaVal{kind: pvArkComp, s: binding.builtin}
	}
	return ctx.readSlot(binding.owner, binding.slot, depth)
}

func (ctx *pandaExecCtx) readSlot(owner *PandaClass, index, depth int) pandaVal {
	m := ctx.rt.abcModules[owner]
	if m == nil || !m.started {
		m = ctx.module(owner)
		m.started = true
		m.failure = "missing module entry"
		for i := range owner.Methods {
			entry := &owner.Methods[i]
			if entry.Name != "func_main_0" {
				continue
			}
			m.failure = ""
			ctx.invoke(pandaVal{kind: pvFunc, s: "method", fn: entry, props: map[string]pandaVal{}}, depth)
			if ctx.unsupported != "" {
				m.failure = owner.CleanName + " initialization: " + ctx.unsupported
			}
			break
		}
	}
	if m.failure != "" {
		ctx.unsupported = m.failure
		return pandaVal{}
	}
	value, ok := m.slots[index]
	if !ok {
		ctx.unsupported = "uninitialized module binding " + owner.CleanName
	}
	return value
}
