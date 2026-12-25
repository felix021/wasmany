package frameworks

import (
	"bytes"
	"path"
	"slices"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/nib"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

type uiNib struct {
	name    string
	bundle  uint64
	archive *nib.Archive
	checked bool
}

func (e *Env) registerUINib() {
	rt := e.RT
	rt.Mem.Write64(rt.AllocDataSymbol("_UINibExternalObjects", 8), rt.MakeNSString("UINibExternalObjects"))
	for _, sel := range []string{"nibWithNibName:bundle:", "nibWithData:bundle:"} {
		rt.AddClassMethod("UINib", sel, func(rt *objc.Runtime, self uint64, sel string) {
			n := &uiNib{bundle: rt.CPU.X[3]}
			if sel == "nibWithData:bundle:" {
				n.archive, _ = nib.Decode(bytes.Clone(e.ReadNSData(rt.CPU.X[2])))
				n.checked = true
			} else {
				n.name = rt.GoString(rt.CPU.X[2])
			}
			rt.CPU.X[0] = rt.AllocInstance(rt.ClassByAddr[self])
			rt.GetHostObj(rt.CPU.X[0]).Data = n
		})
	}
	rt.AddMethod("UINib", "instantiateWithOwner:options:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.MakeNSArray(e.instantiateNib(self, rt.CPU.X[2], rt.CPU.X[3]))
	})
	rt.AddMethod("NSBundle", "loadNibNamed:owner:options:", func(rt *objc.Runtime, self uint64, _ string) {
		name, owner, options := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		nibObject := rt.CallObjC(rt.Classes["UINib"].Addr, "nibWithNibName:bundle:", name, self)
		rt.CPU.X[0] = rt.CallObjC(nibObject, "instantiateWithOwner:options:", owner, options)
	})
	rt.AddMethod("NSObject", "awakeFromNib", func(rt *objc.Runtime, self uint64, _ string) {})
	e.registerNibCoder()
	e.registerNibViews()
	e.registerStoryboards()
}

func (e *Env) nibArchive(ptr uint64) *nib.Archive {
	obj := e.RT.GetHostObj(ptr)
	if obj == nil {
		return nil
	}
	n, ok := obj.Data.(*uiNib)
	if !ok {
		return nil
	}
	if !n.checked {
		n.checked = true
		n.archive, _ = nib.Decode(e.readNibResource(n.name, n.bundle))
	}
	return n.archive
}

func (e *Env) readNibResource(name string, bundle uint64) []byte {
	if name == "" || strings.HasPrefix(name, "/") || path.Clean(name) == ".." || strings.HasPrefix(path.Clean(name), "../") {
		return nil
	}
	root := e.VFS.BundleDir
	if bundle != 0 {
		if directory := e.RT.GoString(e.RT.CallObjC(bundle, "resourcePath")); directory != "" {
			root = directory
		}
	}
	if !strings.HasSuffix(name, ".nib") {
		name += ".nib"
	}
	for _, folder := range []string{"", "Base.lproj", "en.lproj"} {
		file := path.Join(root, folder, name)
		if data, ok := e.VFS.ReadFile(file); ok {
			return data
		}
		if _, dir := e.VFS.Exists(file); !dir {
			continue
		}
		// Compiled bundles can ship several layouts with minimum OS versions.
		// Compare numeric fields so 12.10 sorts after 12.9.
		_, current := e.systemVersion()
		var best iosVersion
		var variant string
		var keyedFallback string
		for _, entry := range e.VFS.ListDir(file) {
			if strings.HasPrefix(entry, "keyedobjects-") && strings.HasSuffix(entry, ".nib") {
				if keyedFallback == "" || entry > keyedFallback {
					keyedFallback = entry
				}
			}
			base, ok := strings.CutPrefix(entry, "objects-")
			if !ok || !strings.HasSuffix(base, "+.nib") {
				continue
			}
			version, ok := parseIOSVersion(strings.TrimSuffix(base, "+.nib"))
			if ok && slices.Compare(version[:], current[:]) <= 0 && (variant == "" || slices.Compare(version[:], best[:]) > 0) {
				variant, best = entry, version
			}
		}
		if variant != "" {
			if data, ok := e.VFS.ReadFile(path.Join(file, variant)); ok {
				return data
			}
		}
		for _, entry := range []string{"runtime.nib", "objects.nib", "keyedobjects.nib", keyedFallback} {
			if entry == "" {
				continue
			}
			if data, ok := e.VFS.ReadFile(path.Join(file, entry)); ok {
				return data
			}
		}
	}
	return nil
}

type nibInstance struct {
	env         *Env
	archive     *nib.Archive
	objects     []uint64
	seen        []bool
	depth       int
	coder       uint64
	current     int
	owner       uint64
	externals   uint64
	constraints []*layoutConstraint
	storyboard  uint64 // set while decoding a storyboard scene
}

func (e *Env) instantiateNib(ptr, owner, options uint64) []uint64 {
	return e.instantiateNibArchive(e.nibArchive(ptr), owner, options)
}

func (e *Env) loadControllerNib(owner uint64, vc *UIVCData) {
	data := e.readNibResource(vc.nibName, vc.nibBundle)
	if data == nil {
		e.RT.Log("[nib] UIViewController nib %q was not found", vc.nibName)
		return
	}
	archive, err := nib.Decode(data)
	if err != nil {
		e.RT.Log("[nib] UIViewController could not load %q: %v", vc.nibName, err)
		return
	}
	// The controller's view outlet supplies its root view. Other top-level
	// views can be connected to separate outlets and must not replace it.
	n := e.newNibInstance(archive, owner, vc.viewExternals)
	n.storyboard = vc.storyboard
	n.instantiate()
	if vc.View == 0 {
		e.RT.Log("[nib] UIViewController nib %q did not connect the view outlet", vc.nibName)
	}
}

func (e *Env) instantiateNibArchive(archive *nib.Archive, owner, options uint64) []uint64 {
	if archive == nil {
		return nil
	}
	var externals uint64
	if options != 0 {
		externals = e.RT.CallObjC(options, "objectForKey:", e.RT.MakeNSString("UINibExternalObjects"))
	}
	return e.newNibInstance(archive, owner, externals).instantiate()
}

func (e *Env) newNibInstance(archive *nib.Archive, owner, externals uint64) *nibInstance {
	return &nibInstance{env: e, archive: archive, current: -1, owner: owner, externals: externals,
		objects: make([]uint64, len(archive.Objects)), seen: make([]bool, len(archive.Objects))}
}

func (instance *nibInstance) instantiate() []uint64 {
	e, archive, rt := instance.env, instance.archive, instance.env.RT
	instance.coder = rt.AllocHostObj("NSCoder", instance)
	// The coder is only valid during decoding. Do not keep the graph rooted
	// through a stale NSCoder after the guest returns from initWithCoder:.
	defer func() { rt.GetHostObj(instance.coder).Data = nil }()
	root := archive.Objects[0]
	var top []uint64
	if topIndex, ok := root.Value("UINibTopLevelObjectsKey").Object(); ok {
		for _, field := range archive.Objects[topIndex].Values {
			if i, ok := nibArrayItem(field); ok && archive.Objects[i].Class != "UIProxyObject" {
				if p := instance.decode(i); p != 0 {
					top = append(top, p)
				}
			}
		}
	}
	if all, ok := root.Value("UINibObjectsKey").Object(); ok {
		for _, field := range archive.Objects[all].Values {
			if i, ok := nibArrayItem(field); ok {
				instance.decode(i)
			}
		}
	}
	for _, c := range instance.constraints {
		e.setConstraint(c, true)
	}
	instance.connect(root.Value("UINibConnectionsKey"))
	base := rt.LookupMethod(rt.Classes["NSObject"], "awakeFromNib")
	awakened := make(map[uint64]bool)
	for i, p := range instance.objects {
		if p != 0 && archive.Objects[i].Class != "UIProxyObject" && !awakened[p] {
			if method := rt.LookupMethod(rt.GetObjectClass(p), "awakeFromNib"); method != nil && method != base {
				awakened[p] = true
				rt.CallObjC(p, "awakeFromNib")
			}
		}
	}
	return top
}

func nibArrayItem(v nib.Value) (int, bool) {
	if v.Key == "UINibEncoderEmptyKey" || v.Key == "" {
		return v.Object()
	}
	return 0, false
}

func (n *nibInstance) ref(v nib.Value) uint64 {
	if i, ok := v.Object(); ok {
		return n.decode(i)
	}
	return 0
}

func (n *nibInstance) field(obj nib.Object, key string) uint64 {
	return n.ref(obj.Value(key))
}

func (n *nibInstance) text(obj nib.Object, key string) string {
	return n.env.RT.GoString(n.field(obj, key))
}

func nibNumber(obj nib.Object, key string, fallback float64) float64 {
	if v := obj.Value(key); v.Kind != nib.Nil {
		return v.Number()
	}
	return fallback
}

func (n *nibInstance) decode(i int) uint64 {
	if n.seen[i] || n.depth >= 256 {
		return n.objects[i]
	}
	n.seen[i] = true
	n.depth++
	defer func() { n.depth-- }()
	e, rt := n.env, n.env.RT
	obj := n.archive.Objects[i]
	class := obj.Class
	var ptr uint64
	switch class {
	case "UIProxyObject":
		id := n.field(obj, "UIProxiedObjectIdentifier")
		name := rt.GoString(id)
		if name == "IBFilesOwner" {
			ptr = n.owner
		} else if name == "UIStoryboardPlaceholder" {
			ptr = n.storyboard
		} else if name != "IBFirstResponder" && n.externals != 0 {
			ptr = rt.CallObjC(n.externals, "objectForKey:", id)
		}
	case "NSString", "NSMutableString":
		ptr = rt.MakeNSString(string(obj.Value("NS.bytes").Data))
	case "NSData", "NSMutableData":
		ptr = e.MakeNSData(obj.Value("NS.bytes").Data)
	case "NSArray", "NSMutableArray", "NSSet", "NSMutableSet":
		array := &nsArrayData{}
		ptr = rt.AllocHostObj(class, array)
		n.objects[i] = ptr
		for _, value := range obj.Values {
			if index, ok := nibArrayItem(value); ok {
				array.Items = append(array.Items, n.decode(index))
			}
		}
	case "NSDictionary", "NSMutableDictionary":
		dict := newNSDictData()
		ptr = rt.AllocHostObj(class, dict)
		n.objects[i] = ptr
		var key uint64
		for _, value := range obj.Values {
			if index, ok := nibArrayItem(value); ok {
				if key == 0 {
					key = n.decode(index)
				} else {
					dict.Set(rt.GoString(key), key, n.decode(index))
					key = 0
				}
			}
		}
	case "NSNumber":
		for _, value := range obj.Values {
			if value.Key == "NS.intval" || value.Key == "NS.dblval" || value.Key == "NS.boolval" {
				ptr = n.decodedObject(value)
				break
			}
		}
	case "UIColor":
		alpha := nibNumber(obj, "UIAlpha", 1)
		white := nibNumber(obj, "UIWhite", 0)
		ptr = rt.AllocHostObj(class, &CGColorVal{
			nibNumber(obj, "UIRed", white), nibNumber(obj, "UIGreen", white), nibNumber(obj, "UIBlue", white), alpha,
		})
	case "UIFont":
		ptr = rt.AllocHostObj(class, &UIFontVal{Name: n.text(obj, "UIFontName"), Size: nibNumber(obj, "UIFontPointSize", 17)})
	case "NSLayoutConstraint", "NSContentSizeLayoutConstraint":
		ptr = n.decodeConstraint(obj)
	default:
		if class == "UIClassSwapper" {
			class = n.text(obj, "UIClassName")
			if rt.Classes[class] == nil {
				class = n.text(obj, "UIOriginalClassName")
			}
		}
		if cls := rt.Classes[class]; cls != nil {
			ptr = rt.AllocInstance(cls)
			n.objects[i] = ptr
			old := n.current
			n.current = i
			ptr = rt.CallObjC(ptr, "initWithCoder:", n.coder)
			n.current = old
		}
	}
	n.objects[i] = ptr
	return ptr
}

func (n *nibInstance) connect(connections nib.Value) {
	i, ok := connections.Object()
	if !ok {
		return
	}
	rt := n.env.RT
	type outlet struct {
		ptr   uint64
		label string
	}
	var collections map[outlet][]uint64
	for _, value := range n.archive.Objects[i].Values {
		idx, ok := nibArrayItem(value)
		if !ok {
			continue
		}
		conn := n.archive.Objects[idx]
		source, target := n.field(conn, "UISource"), n.field(conn, "UIDestination")
		label := n.field(conn, "UILabel")
		if source == 0 || label == 0 {
			continue
		}
		switch conn.Class {
		case "UIRuntimeOutletConnection":
			if target != 0 {
				rt.CallObjC(source, "setValue:forKey:", target, label)
			}
		case "UIRuntimeOutletCollectionConnection":
			if target != 0 {
				if collections == nil {
					collections = make(map[outlet][]uint64)
				}
				key := outlet{source, rt.GoString(label)}
				collections[key] = append(collections[key], target)
			}
		case "UIRuntimeEventConnection":
			if rt.LookupMethod(rt.GetObjectClass(source), "addTarget:action:forControlEvents:") != nil {
				rt.CallObjC(source, "addTarget:action:forControlEvents:", target,
					rt.RegisterSelector(rt.GoString(label)), uint64(conn.Value("UIEventMask").Int()))
			}
		}
	}
	for key, values := range collections {
		rt.CallObjC(key.ptr, "setValue:forKey:", n.env.MakeNSArray(values), rt.MakeNSString(key.label))
	}
}

// Dequeue uses the parsed archive only to create new graph instances. Pooled
// instances retain their own outlets and receive prepareForReuse as usual.
func (e *Env) instantiateReusableNib(nibObject uint64, expected string) uint64 {
	views := e.instantiateNib(nibObject, 0, 0)
	if len(views) != 1 || !e.RT.IsKindOfClass(views[0], e.RT.Classes[expected]) {
		return 0
	}
	return views[0]
}

func (e *Env) checkNibClass(name string, fallback string) {
	if e.RT.Classes[name] == nil {
		e.RT.RegisterHostClass(name, fallback)
	}
}

func (n *nibInstance) decodeConstraint(obj nib.Object) uint64 {
	e, rt := n.env, n.env.RT
	first, second := n.field(obj, "NSFirstItem"), n.field(obj, "NSSecondItem")
	_, hasSecond := obj.Value("NSSecondItem").Object()
	if !rt.IsKindOfClass(first, rt.Classes["UIView"]) ||
		(hasSecond && !rt.IsKindOfClass(second, rt.Classes["UIView"])) {
		return 0
	}
	c := &layoutConstraint{
		first:      e.anchor(first, int(nibNumber(obj, "NSFirstAttribute", obj.Value("NSFirstAttributeV2").Number()))),
		second:     e.anchor(second, int(nibNumber(obj, "NSSecondAttribute", obj.Value("NSSecondAttributeV2").Number()))),
		relation:   int(obj.Value("NSRelation").Int()),
		multiplier: nibNumber(obj, "NSMultiplier", 1),
		constant:   nibNumber(obj, "NSConstant", obj.Value("NSConstantV2").Number()),
		priority:   float32(nibNumber(obj, "NSPriority", 1000)),
	}
	c.ptr = rt.AllocHostObj("NSLayoutConstraint", c)
	return c.ptr
}

func (n *nibInstance) constraintsOn(obj nib.Object, key string) {
	for _, ptr := range n.env.ReadNSArray(n.field(obj, key)) {
		if ho := n.env.RT.GetHostObj(ptr); ho != nil {
			if c, ok := ho.Data.(*layoutConstraint); ok && !slices.Contains(n.constraints, c) {
				n.constraints = append(n.constraints, c)
			}
		}
	}
}
