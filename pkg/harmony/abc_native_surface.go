package harmony

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strconv"
	"strings"
)

const maxArkNativeSurfaces = 16

type arkNativeSurface struct {
	id         uint64
	controller pandaVal
	destroy    pandaVal
	producer   *nativeWindow
	consumer   *nativeImageConsumer
	frame      *image.NRGBA
	src        string
	loaded     bool
	component  *nativeXComponent
	imageReceiver *arkImageReceiver
}

func (ctx *pandaExecCtx) xcomponentCall(method string, args []pandaVal, depth int) {
	if ctx.rt == nil || ctx.rt.activePage == nil {
		ctx.unsupported = "XComponent requires an active page"
		return
	}
	switch method {
	case "create":
		if len(args) != 1 || args[0].kind != pvObj {
			ctx.unsupported = "invalid XComponent options"
			return
		}
		opts := args[0].props
		kind, controller := opts["type"], opts["controller"]
		if kind.s != "surface" && kind.s != "XComponentType.SURFACE" && (kind.kind != pvInt || kind.i != 0) {
			ctx.unsupported = "unsupported XComponent type"
			return
		}
		library := opts["libraryname"]
		if library.kind == pvUndef {
			library = opts["libraryName"]
		}
		if library.kind == pvStr && library.s == "" {
			library = pandaVal{}
		}
		id := opts["id"]
		if library.kind != pvUndef && (library.kind != pvStr || !validXComponentLibrary(library.s) ||
			id.kind != pvStr || len(id.s) == 0 || len(id.s) > 128 || strings.ContainsRune(id.s, 0)) {
			ctx.unsupported = "invalid XComponent library or id"
			return
		}
		validController := controller.s == "XComponentController" && controller.members != nil
		if !validController && (controller.kind != pvUndef || library.kind == pvUndef) {
			ctx.unsupported = "XComponent requires a controller or native library"
			return
		}
		ctx.mountNativeSurface(controller, id.s, library.s)
	case "onLoad", "onDestroy", "width", "height":
		if ctx.lastCreated == nil || ctx.lastCreated.nativeSurface == 0 || len(args) != 1 {
			ctx.unsupported = "invalid XComponent." + method
			return
		}
		surface := ctx.rt.nativeSurfaces[ctx.lastCreated.nativeSurface]
		if method == "width" || method == "height" {
			if layout := ctx.xcomponentLayouts[surface.id]; layout != nil {
				if n, ok := arkNumber(args[0], windowMaxBytes/4); ok && n > 0 {
					if method == "width" {
						layout.width = n
					} else {
						layout.height = n
					}
				}
			}
			return
		}
		if args[0].fn == nil {
			ctx.unsupported = "invalid XComponent." + method
			return
		}
		if method == "onDestroy" {
			surface.destroy = args[0]
		} else if surface.component != nil {
			ctx.xcomponentLayouts[surface.id].load = args[0]
		} else if !surface.loaded {
			surface.loaded = true
			tracking := ctx.trackViewWrites
			ctx.trackViewWrites = true
			ctx.invoke(args[0], depth, pandaVal{})
			ctx.trackViewWrites = tracking
		}
	}
}

func validXComponentLibrary(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return name != "." && name != ".."
}

func (ctx *pandaExecCtx) mountNativeSurface(controller pandaVal, name, library string) {
	rt, page := ctx.rt, ctx.rt.activePage
	controllerID := uint64(controller.members["surface"].i)
	id := controllerID
	surface := rt.nativeSurfaces[id]
	if surface == nil && library != "" {
		for _, candidate := range page.nativeSurfaces {
			if candidate.component != nil && candidate.component.name == name {
				id, surface = candidate.id, candidate
				break
			}
		}
	}
	if surface != nil {
		if page.nativeSurfaces[id] != surface || ctx.seenNativeSurfaces[id] {
			ctx.unsupported = "XComponent id or controller already owns a surface"
			return
		}
		if surface.component != nil && (surface.component.library != library || surface.component.name != name) ||
			surface.component == nil && library != "" ||
			(surface.controller.members != nil || controller.members != nil) && controllerID != id {
			ctx.unsupported = "XComponent surface binding changed while mounted"
			return
		}
	}
	if surface == nil {
		if len(rt.nativeSurfaces) >= maxArkNativeSurfaces {
			ctx.unsupported = "XComponent surface limit"
			return
		}
		rt.nextNativeSurface++
		id = rt.nextNativeSurface
		surface = &arkNativeSurface{id: id, controller: controller}
		if library != "" {
			surface.component = &nativeXComponent{name: name, library: library}
		}
		if rt.nativeSurfaces == nil {
			rt.nativeSurfaces = make(map[uint64]*arkNativeSurface)
		}
		if page.nativeSurfaces == nil {
			page.nativeSurfaces = make(map[uint64]*arkNativeSurface)
		}
		rt.nativeSurfaces[id], page.nativeSurfaces[id] = surface, surface
		if controller.members != nil {
			controller.members["surface"] = pandaVal{kind: pvInt, i: int64(id)}
		}
		ctx.newNativeSurfaces = append(ctx.newNativeSurfaces, id)
	}
	if ctx.seenNativeSurfaces == nil {
		ctx.seenNativeSurfaces = make(map[uint64]bool)
	}
	ctx.seenNativeSurfaces[id] = true
	if surface.component != nil {
		if ctx.xcomponentLayouts == nil {
			ctx.xcomponentLayouts = make(map[uint64]*xcomponentLayout)
		}
		ctx.xcomponentLayouts[id] = &xcomponentLayout{}
		ctx.xcomponentOrder = append(ctx.xcomponentOrder, surface)
	}
	ctx.appendLeaf(HarmonyNode{Type: "Column", nativeSurface: id})
}

func (ctx *pandaExecCtx) xcomponentControllerCall(method string, receiver pandaVal, args []pandaVal) pandaVal {
	if method != "getXComponentSurfaceId" || receiver.s != "XComponentController" || len(args) != 0 {
		ctx.unsupported = "unsupported XComponentController." + method
		return pandaVal{}
	}
	if id := receiver.members["surface"].i; id > 0 {
		return pandaVal{kind: pvStr, s: strconv.FormatInt(id, 10)}
	}
	return pandaVal{kind: pvStr}
}

func (rt *Runtime) closeNativeSurface(page *arkPage, id uint64) bool {
	surface := page.nativeSurfaces[id]
	if surface == nil {
		return false
	}
	changed := false
	if component := surface.component; component != nil {
		ctx := &pandaExecCtx{rt: rt, trackViewWrites: true}
		surface.closeXComponent(ctx)
		changed = ctx.viewDirty
		if ctx.unsupported != "" {
			rt.actionDiagnostic = ctx.unsupported
		}
	}
	delete(rt.nativeSurfaces, id)
	delete(page.nativeSurfaces, id)
	delete(surface.controller.members, "surface")
	if surface.destroy.fn != nil {
		ctx := &pandaExecCtx{rt: rt, trackViewWrites: true}
		ctx.invoke(surface.destroy, 0)
		changed = changed || ctx.viewDirty
		if ctx.unsupported != "" {
			rt.actionDiagnostic = ctx.unsupported
		}
	}
	if producer := surface.producer; producer != nil {
		producer.module.dropWindow(producer)
	}
	for _, module := range rt.native {
		for _, buffer := range module.window.buffers {
			if buffer.surfaceID == id {
				module.freeWindowBuffer(buffer)
			}
		}
	}
	if surface.frame != nil {
		rt.nativeBytes -= uint64(len(surface.frame.Pix)) + uint64(len(surface.src))
	}
	return changed
}

func (rt *Runtime) paintNativeSurfaces(nodes []HarmonyNode) error {
	for i := range nodes {
		node := &nodes[i]
		if surface := rt.nativeSurfaces[node.nativeSurface]; surface != nil {
			if component := surface.component; component != nil && component.callbacks[xcomponentTouch] != 0 {
				node.Action = "abc_xcomponent:" + strconv.FormatUint(surface.id, 10)
				node.Gestures = map[string]string{"tap": node.Action + ":tap"}
			}
			if surface.frame == nil {
				continue
			}
			if surface.src == "" {
				var uri strings.Builder
				uri.WriteString("data:image/png;base64,")
				writer := base64.NewEncoder(base64.StdEncoding, &uri)
				encoder := png.Encoder{CompressionLevel: png.BestSpeed}
				if err := encoder.Encode(writer, surface.frame); err != nil {
					return err
				}
				if err := writer.Close(); err != nil {
					return err
				}
				if uint64(uri.Len()) > maxNativeBytes-rt.nativeBytes {
					return fmt.Errorf("native window frame URI exceeds memory limit")
				}
				surface.src = uri.String()
				rt.nativeBytes += uint64(len(surface.src))
			}
			node.Type, node.Src = "Image", surface.src
		}
		if err := rt.paintNativeSurfaces(node.Children); err != nil {
			return err
		}
	}
	return nil
}
