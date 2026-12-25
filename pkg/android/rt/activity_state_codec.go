package rt

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	activityStateMaxBytes    = 1 << 20
	activityStateMaxDepth    = 64
	activityStateMaxItems    = 32 << 10
	activityStateIntentClass = "Landroid/content/Intent;"
)

type activityStateValue struct {
	Type    string                        `json:"t"`
	Class   string                        `json:"c,omitempty"`
	Number  int64                         `json:"n,omitempty"`
	Text    string                        `json:"s,omitempty"`
	Bytes   []byte                        `json:"b,omitempty"`
	Numbers []int64                       `json:"a,omitempty"`
	List    []activityStateValue          `json:"l,omitempty"`
	Bundle  map[string]activityStateValue `json:"m,omitempty"`
	Sparse  map[int32]activityStateValue  `json:"p,omitempty"`
	Intent  *activityStateIntent          `json:"i,omitempty"`
}

type activityStateIntent struct {
	Action       string             `json:"action,omitempty"`
	Component    string             `json:"component,omitempty"`
	ComponentPkg string             `json:"componentPkg,omitempty"`
	URI          string             `json:"uri,omitempty"`
	MIMEType     string             `json:"mimeType,omitempty"`
	Flags        int32              `json:"flags,omitempty"`
	Categories   []string           `json:"categories,omitempty"`
	Extras       activityStateValue `json:"extras"`
}

type activityStateCodec struct {
	e      *Env
	active map[*vm.Object]bool
	items  int
	bytes  int
}

func (c *activityStateCodec) visit(depth, size int) error {
	c.items++
	c.bytes += size
	if depth > activityStateMaxDepth || c.items > activityStateMaxItems || c.bytes > activityStateMaxBytes {
		return fmt.Errorf("activity state exceeds its size or nesting limit")
	}
	return nil
}

func (c *activityStateCodec) save(val vm.Val, depth int) (out activityStateValue, err error) {
	if err := c.visit(depth, 0); err != nil {
		return out, err
	}
	obj := val.Ref
	if obj == nil {
		out.Type, out.Number = "raw", val.I
		return out, nil
	}
	if obj == bundleNullSentinel {
		out.Type = "null"
		return out, nil
	}
	if c.active[obj] {
		return out, fmt.Errorf("cyclic activity state")
	}
	c.active[obj] = true
	defer delete(c.active, obj)
	v := c.e.VM
	class := obj.Class.Descriptor
	switch class {
	case activityStateIntentClass:
		intent, ok := obj.Data.(*intentData)
		if !ok || intent == nil {
			return out, fmt.Errorf("invalid activity state Intent")
		}
		out.Type = "intent"
		out.Intent, err = c.saveIntent(intent, depth)
		return out, err
	case "Ljava/lang/String;":
		out.Type, out.Text = "string", v.GoString(obj)
		return out, c.visit(depth, len(out.Text))
	case "Landroid/app/PendingIntent;":
		out.Type, out.Text = "pending-intent", v.GoString(obj.GetField("_creatorPkg").Ref)
		return out, c.visit(depth, len(out.Text))
	case bundleClass, "Landroid/os/PersistableBundle;":
		entries := bundleValues(obj)
		if len(entries) > activityStateMaxItems-c.items {
			return out, fmt.Errorf("too many activity state Bundle entries")
		}
		out.Type, out.Class = "bundle", class
		out.Bundle = make(map[string]activityStateValue, len(entries))
		for key, x := range entries {
			if err := c.visit(depth, len(key)); err != nil {
				return out, err
			}
			item, err := c.save(x, depth+1)
			if err != nil {
				return out, fmt.Errorf("Bundle key %q: %w", key, err)
			}
			out.Bundle[key] = item
		}
		return out, nil
	case "Ljava/util/ArrayList;":
		if list, ok := obj.Data.(*javaList); ok && list != nil {
			list.mu.RLock()
			if len(list.items) > activityStateMaxItems-c.items {
				list.mu.RUnlock()
				return out, fmt.Errorf("too many activity state list items")
			}
			items := append([]*vm.Object(nil), list.items...)
			list.mu.RUnlock()
			out.Type = "list"
			out.List, err = c.saveRefs(items, depth)
			return out, err
		}
		if obj.Data == nil {
			out.Type = "list"
			return out, nil
		}
	case javaRandomClass:
		if state := javaRandomOf(obj); state != nil {
			state.mu.Lock()
			out.Type, out.Number = "random-state", int64(state.seed)
			if state.hasGaussian {
				out.Numbers = []int64{int64(math.Float64bits(state.gaussian))}
			}
			state.mu.Unlock()
			return out, nil
		}
		if obj.Data == nil {
			out.Type = "random"
			return out, nil
		}
	case "Landroid/util/SparseArray;":
		entries, _ := obj.Data.(map[int32]*vm.Object)
		if len(entries) > activityStateMaxItems-c.items {
			return out, fmt.Errorf("too many activity state SparseArray entries")
		}
		out.Type = "sparse"
		out.Sparse = make(map[int32]activityStateValue, len(entries))
		for key, x := range entries {
			item, err := c.save(vm.RefVal(x), depth+1)
			if err != nil {
				return out, fmt.Errorf("SparseArray key %d: %w", key, err)
			}
			out.Sparse[key] = item
		}
		return out, nil
	case "[B":
		if err := c.visit(depth, len(obj.Bytes())); err != nil {
			return out, err
		}
		out.Type, out.Bytes = "bytes", append([]byte(nil), obj.Bytes()...)
		return out, nil
	}
	if kind := bundlePrimitiveKind(class); kind != "" {
		out.Type, out.Class = "boxed", class
		out.Number = vm.UnboxValue(kind, obj).I
		return out, nil
	}
	if obj.Class.IsArray {
		out.Type, out.Class = "array", class
		if len(class) == 2 {
			if len(obj.Ints()) > activityStateMaxItems-c.items {
				return out, fmt.Errorf("too many activity state array elements")
			}
			out.Numbers = append([]int64(nil), obj.Ints()...)
			c.items += len(out.Numbers)
		} else {
			out.List, err = c.saveRefs(obj.Refs(), depth)
		}
		return out, err
	}
	if !v.IsAssignableFrom(obj.Class, v.ResolveClass("Landroid/os/Parcelable;")) {
		return out, fmt.Errorf("activity state does not support %s", class)
	}
	return c.saveParcelable(obj, depth)
}

func (c *activityStateCodec) saveRefs(refs []*vm.Object, depth int) ([]activityStateValue, error) {
	if len(refs) > activityStateMaxItems-c.items {
		return nil, fmt.Errorf("too many activity state array or list elements")
	}
	items := make([]activityStateValue, len(refs))
	for i, ref := range refs {
		value, err := c.save(vm.RefVal(ref), depth+1)
		if err != nil {
			return nil, err
		}
		items[i] = value
	}
	return items, nil
}

func (c *activityStateCodec) saveParcelable(obj *vm.Object, depth int) (activityStateValue, error) {
	v := c.e.VM
	class := obj.Class.Descriptor
	out := activityStateValue{Type: "parcelable", Class: class}
	method := v.LookupVirtual(obj.Class, "writeToParcel", "(Landroid/os/Parcel;I)V")
	if method == nil {
		return out, fmt.Errorf("Parcelable %s has no writeToParcel", class)
	}
	buf := &parcelBuf{}
	parcel := v.NewObjectWithData(parcelClass, buf)
	if _, ex := v.ExecMethod(method, obj, []vm.Val{vm.RefVal(parcel), vm.IntVal(0)}); ex != nil {
		return out, fmt.Errorf("Parcelable %s writeToParcel: %s", class, v.FormatException(ex))
	}
	if err := c.visit(depth, len(buf.data)); err != nil {
		return out, err
	}
	out.Bytes = slices.Clone(buf.data)
	if len(buf.refs) > activityStateMaxItems-c.items {
		return out, fmt.Errorf("too many Parcel references")
	}
	for offset := range buf.refs {
		out.Numbers = append(out.Numbers, int64(offset))
	}
	slices.Sort(out.Numbers)
	for _, offset := range out.Numbers {
		x, err := c.save(vm.RefVal(buf.refs[int(offset)]), depth+1)
		if err != nil {
			return out, err
		}
		out.List = append(out.List, x)
	}
	return out, nil
}

func (c *activityStateCodec) restore(in activityStateValue, depth int) (vm.Val, error) {
	if err := c.visit(depth, len(in.Text)+len(in.Bytes)); err != nil {
		return vm.NullVal(), err
	}
	v := c.e.VM
	switch in.Type {
	case "intent":
		return c.restoreIntent(in.Intent, depth)
	case "null":
		return vm.NullVal(), nil
	case "raw":
		return vm.LongVal(in.Number), nil
	case "string":
		return vm.RefVal(v.NewString(in.Text)), nil
	case "pending-intent":
		pi := v.NewObject("Landroid/app/PendingIntent;")
		pkg := in.Text
		if pkg == "" {
			pkg = c.e.PkgName
		}
		if pkg != "" {
			pi.SetField("_creatorPkg", vm.RefVal(v.NewString(pkg)))
		}
		return vm.RefVal(pi), nil
	case "random":
		// Legacy snapshots carried the class without its sequence state.
		obj := v.NewObject(javaRandomClass)
		if _, exc := v.CallVirtual(obj, "<init>", "()V"); exc != nil {
			return vm.NullVal(), fmt.Errorf("initialize saved Random: %s", v.FormatException(exc))
		}
		return vm.RefVal(obj), nil
	case "random-state":
		if in.Number < 0 || uint64(in.Number) > javaRandomMask || len(in.Numbers) > 1 {
			return vm.NullVal(), fmt.Errorf("invalid saved Random state")
		}
		state := &javaRandomState{seed: uint64(in.Number)}
		if len(in.Numbers) == 1 {
			state.gaussian = math.Float64frombits(uint64(in.Numbers[0]))
			if math.IsNaN(state.gaussian) || math.IsInf(state.gaussian, 0) {
				return vm.NullVal(), fmt.Errorf("invalid saved Random Gaussian")
			}
			state.hasGaussian = true
		}
		return vm.RefVal(v.NewObjectWithData(javaRandomClass, state)), nil
	case "bytes":
		return vm.RefVal(v.NewByteArray(in.Bytes)), nil
	case "bundle":
		if in.Class != bundleClass && in.Class != "Landroid/os/PersistableBundle;" {
			return vm.NullVal(), fmt.Errorf("invalid activity state Bundle type")
		}
		if len(in.Bundle) > activityStateMaxItems-c.items {
			return vm.NullVal(), fmt.Errorf("too many activity state Bundle entries")
		}
		out := make(map[string]vm.Val, len(in.Bundle))
		for key, x := range in.Bundle {
			if err := c.visit(depth, len(key)); err != nil {
				return vm.NullVal(), err
			}
			item, err := c.restore(x, depth+1)
			if err != nil {
				return vm.NullVal(), fmt.Errorf("Bundle key %q: %w", key, err)
			}
			if x.Type != "raw" {
				item = bundleWrapRef(item)
			}
			out[key] = item
		}
		return vm.RefVal(v.NewObjectWithData(in.Class, out)), nil
	case "list", "array":
		return c.restoreArrayOrList(in, depth)
	case "sparse":
		if len(in.Sparse) > activityStateMaxItems-c.items {
			return vm.NullVal(), fmt.Errorf("too many activity state SparseArray entries")
		}
		out := make(map[int32]*vm.Object, len(in.Sparse))
		for key, x := range in.Sparse {
			item, err := c.restore(x, depth+1)
			if err != nil {
				return vm.NullVal(), err
			}
			out[key] = item.Ref
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/util/SparseArray;", out)), nil
	case "boxed":
		kind := bundlePrimitiveKind(in.Class)
		if kind != "" {
			return vm.RefVal(vm.BoxValue(v, kind, vm.LongVal(in.Number))), nil
		}
	case "parcelable":
		return c.restoreParcelable(in, depth)
	}
	return vm.NullVal(), fmt.Errorf("unknown activity state value type %q", in.Type)
}

func (c *activityStateCodec) restoreArrayOrList(in activityStateValue, depth int) (vm.Val, error) {
	v := c.e.VM
	var arrayClass *vm.Class
	if in.Type == "array" {
		if len(in.Class) < 2 || in.Class[0] != '[' || len(in.Class) > 1024 {
			return vm.NullVal(), fmt.Errorf("invalid activity state array type")
		}
		arrayClass = v.ResolveClass(in.Class)
		element := arrayClass.ElemType
		if len(element) == 1 && strings.Contains("ZSCIJFD", element) {
			if len(in.Numbers) > activityStateMaxItems-c.items {
				return vm.NullVal(), fmt.Errorf("too many activity state array elements")
			}
			c.items += len(in.Numbers)
			arr := v.NewArray(in.Class, len(in.Numbers))
			copy(arr.Ints(), in.Numbers)
			return vm.RefVal(arr), nil
		}
		if !strings.HasPrefix(element, "[") && !(strings.HasPrefix(element, "L") && strings.HasSuffix(element, ";")) {
			return vm.NullVal(), fmt.Errorf("invalid activity state reference array type")
		}
	}
	if len(in.List) > activityStateMaxItems-c.items {
		return vm.NullVal(), fmt.Errorf("too many activity state list items")
	}
	out := make([]*vm.Object, len(in.List))
	var element *vm.Class
	if arrayClass != nil {
		element = v.ResolveClass(arrayClass.ElemType)
	}
	for i, x := range in.List {
		val, err := c.restore(x, depth+1)
		if err != nil {
			return vm.NullVal(), err
		}
		if val.Ref != nil && element != nil && !v.IsAssignableFrom(val.Ref.Class, element) {
			return vm.NullVal(), fmt.Errorf("wrong activity state array element type")
		}
		out[i] = val.Ref
	}
	if arrayClass == nil {
		return vm.RefVal(c.e.NewJavaList(out)), nil
	}
	arr := v.NewArray(in.Class, len(out))
	copy(arr.Refs(), out)
	return vm.RefVal(arr), nil
}

func (c *activityStateCodec) restoreParcelable(in activityStateValue, depth int) (vm.Val, error) {
	v := c.e.VM
	if len(in.Class) < 3 || len(in.Class) > 1024 || in.Class[0] != 'L' || in.Class[len(in.Class)-1] != ';' {
		return vm.NullVal(), fmt.Errorf("invalid activity state Parcelable type")
	}
	class := v.ResolveClass(in.Class)
	if class.IsStub || !v.IsAssignableFrom(class, v.ResolveClass("Landroid/os/Parcelable;")) {
		return vm.NullVal(), fmt.Errorf("invalid activity state Parcelable %q", in.Class)
	}
	if len(in.List) > activityStateMaxItems-c.items {
		return vm.NullVal(), fmt.Errorf("too many activity state Parcel slots")
	}
	buf := &parcelBuf{data: slices.Clone(in.Bytes)}
	if len(in.Bytes) != 0 || len(in.Numbers) != 0 {
		if len(in.Numbers) != len(in.List) {
			return vm.NullVal(), fmt.Errorf("invalid Parcel references")
		}
		for i, offset := range in.Numbers {
			if offset < 0 || offset > int64(len(buf.data))-4 || (i > 0 && offset < in.Numbers[i-1]+4) {
				return vm.NullVal(), fmt.Errorf("invalid Parcel reference offset")
			}
			x, err := c.restore(in.List[i], depth+1)
			if err != nil {
				return vm.NullVal(), err
			}
			if buf.refs == nil {
				buf.refs = make(map[int]*vm.Object)
			}
			buf.refs[int(offset)] = x.Ref
		}
	} else {
		// Previously saved activities used one typed slot per write.
		for _, item := range in.List {
			if err := c.visit(depth, len(item.Text)); err != nil {
				return vm.NullVal(), err
			}
			switch item.Type {
			case "parcel-int", "parcel-float":
				buf.put32(int32(item.Number))
			case "parcel-long", "parcel-double":
				buf.put64(item.Number)
			case "parcel-string":
				buf.putString(v, v.NewString(item.Text))
			case "raw":
				buf.put32(-1)
			default:
				x, err := c.restore(item, depth+1)
				if err != nil {
					return vm.NullVal(), err
				}
				buf.putRef(x.Ref)
			}
		}
		buf.pos = 0
	}
	if ex := v.EnsureInit(class); ex != nil {
		return vm.NullVal(), fmt.Errorf("Parcelable %s initialization: %s", in.Class, v.FormatException(ex))
	}
	creator := v.GetStaticField(in.Class, "CREATOR").Ref
	if creator == nil {
		return vm.NullVal(), fmt.Errorf("Parcelable %s has no CREATOR", in.Class)
	}
	method := v.LookupVirtual(creator.Class, "createFromParcel", "(Landroid/os/Parcel;)Ljava/lang/Object;")
	if method == nil {
		return vm.NullVal(), fmt.Errorf("Parcelable %s CREATOR has no createFromParcel", in.Class)
	}
	parcel := vm.RefVal(v.NewObjectWithData(parcelClass, buf))
	result, ex := v.ExecMethod(method, creator, []vm.Val{parcel})
	if ex != nil {
		return vm.NullVal(), fmt.Errorf("Parcelable %s createFromParcel: %s", in.Class, v.FormatException(ex))
	}
	if result.Ref == nil || !v.IsAssignableFrom(result.Ref.Class, class) {
		return vm.NullVal(), fmt.Errorf("Parcelable %s CREATOR returned an incompatible object", in.Class)
	}
	return result, nil
}

func (c *activityStateCodec) saveOptionalIntent(val vm.Val) (*activityStateValue, error) {
	if val.Ref == nil {
		return nil, nil
	}
	if val.Ref.Class.Descriptor != activityStateIntentClass {
		return nil, fmt.Errorf("invalid activity state Intent type")
	}
	out, err := c.save(val, 0)
	return &out, err
}

func (c *activityStateCodec) restoreOptionalIntent(in *activityStateValue) (vm.Val, error) {
	if in == nil {
		return vm.NullVal(), nil
	}
	if in.Type != "intent" {
		return vm.NullVal(), fmt.Errorf("invalid activity state Intent type")
	}
	return c.restore(*in, 0)
}

func (c *activityStateCodec) saveIntent(data *intentData, depth int) (*activityStateIntent, error) {
	out := &activityStateIntent{
		Action: data.action, Component: data.comp, ComponentPkg: data.componentPkg, URI: data.data, MIMEType: data.mimeType,
		Flags: data.flags, Categories: data.categories,
	}
	if err := c.visitIntent(out, depth); err != nil {
		return nil, err
	}
	out.Categories = append([]string(nil), data.categories...)
	extras, err := c.save(vm.RefVal(c.e.VM.NewObjectWithData(bundleClass, data.extras)), depth+1)
	if err != nil {
		return nil, err
	}
	out.Extras = extras
	return out, nil
}

func (c *activityStateCodec) restoreIntent(in *activityStateIntent, depth int) (vm.Val, error) {
	if in == nil || in.Extras.Type != "bundle" || in.Extras.Class != bundleClass {
		return vm.NullVal(), fmt.Errorf("invalid activity state Intent extras")
	}
	if err := c.visitIntent(in, depth); err != nil {
		return vm.NullVal(), err
	}
	extras, err := c.restore(in.Extras, depth+1)
	if err != nil {
		return vm.NullVal(), err
	}
	return vm.RefVal(c.e.VM.NewObjectWithData(activityStateIntentClass, &intentData{
		action: in.Action, comp: in.Component, componentPkg: in.ComponentPkg, data: in.URI, mimeType: in.MIMEType, flags: in.Flags,
		categories: append([]string(nil), in.Categories...), extras: bundleValues(extras.Ref),
	})), nil
}

func (c *activityStateCodec) visitIntent(intent *activityStateIntent, depth int) error {
	if err := c.visit(depth, len(intent.Action)+len(intent.Component)+len(intent.ComponentPkg)+len(intent.URI)+len(intent.MIMEType)); err != nil {
		return err
	}
	for _, category := range intent.Categories {
		if err := c.visit(depth, len(category)); err != nil {
			return err
		}
	}
	return nil
}
