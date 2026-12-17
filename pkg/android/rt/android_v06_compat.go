package rt

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// RegisterAndroidV06Compat fills in common Android framework APIs needed by
// modern Compose / AppCompat / Fossify / game APKs that are outside the core
// surface covered by RegisterAndroidCore / UIMedia / Graphics.
func (e *Env) RegisterAndroidV06Compat() {
	v := e.VM

	resEntry := func(id uint32) (dex.ResEntry, bool) {
		if e.ResTable == nil || id == 0 {
			return dex.ResEntry{}, false
		}
		ent, ok := e.ResTable.ByID[id]
		if !ok {
			return dex.ResEntry{}, false
		}
		for depth := 0; depth < 4 && ent.DataType == 0x01 && ent.Data != 0 && ent.Data != id; depth++ {
			next, ok2 := e.ResTable.ByID[ent.Data]
			if !ok2 {
				break
			}
			ent = next
			id = ent.ID
		}
		return ent, true
	}
	resStr := func(id uint32) string {
		if ent, ok := resEntry(id); ok {
			return ent.StrVal
		}
		return ""
	}
	resColorState := func(id uint32) *vm.Object {
		c := int32(-1)
		if ent, ok := resEntry(id); ok {
			if ent.DataType >= 0x1c && ent.DataType <= 0x1f {
				c = int32(ent.Data)
			} else if ent.Data != 0 {
				c = int32(ent.Data)
			}
		}
		o := v.NewObject("Landroid/content/res/ColorStateList;")
		o.SetField("_color", vm.IntVal(c))
		return o
	}

	// Resources arrays / integers / ColorStateList / layout parser
	resObj := v.NewObject("Landroid/content/res/Resources;")
	v.RegisterNative("Landroid/content/res/Resources;", "getIntArray", "(I)[I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(v.NewArray("[I", 0)), nil
		}
		ent, ok := resEntry(uint32(args[0].Int()))
		if !ok || len(ent.Array) == 0 {
			return vm.RefVal(v.NewArray("[I", 0)), nil
		}
		arr := v.NewArray("[I", len(ent.Array))
		ints := arr.Ints()
		for i, it := range ent.Array {
			val := it.Data
			if it.DataType == 0x01 {
				if r, ok2 := resEntry(it.Data); ok2 {
					if r.StrVal != "" {
						if iv, err := strconv.ParseInt(strings.TrimSpace(r.StrVal), 0, 32); err == nil {
							val = uint32(int32(iv))
						} else {
							val = r.Data
						}
					} else {
						val = r.Data
					}
				}
			} else if it.StrVal != "" {
				if iv, err := strconv.ParseInt(strings.TrimSpace(it.StrVal), 0, 32); err == nil {
					val = uint32(int32(iv))
				}
			}
			ints[i] = int64(int32(val))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getStringArray", "(I)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/String;", 0)), nil
		}
		ent, ok := resEntry(uint32(args[0].Int()))
		if !ok || len(ent.Array) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/String;", 0)), nil
		}
		arr := v.NewArray("[Ljava/lang/String;", len(ent.Array))
		refs := arr.Refs()
		for i, it := range ent.Array {
			s := it.StrVal
			if s == "" && it.DataType == 0x01 {
				if r, ok2 := resEntry(it.Data); ok2 {
					s = r.StrVal
				}
			}
			refs[i] = v.NewString(s)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getTextArray", "(I)[Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/CharSequence;", 0)), nil
		}
		ent, ok := resEntry(uint32(args[0].Int()))
		if !ok || len(ent.Array) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/CharSequence;", 0)), nil
		}
		arr := v.NewArray("[Ljava/lang/CharSequence;", len(ent.Array))
		refs := arr.Refs()
		for i, it := range ent.Array {
			s := it.StrVal
			if s == "" && it.DataType == 0x01 {
				if r, ok2 := resEntry(it.Data); ok2 {
					s = r.StrVal
				}
			}
			refs[i] = v.NewString(s)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getInteger", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.IntVal(0), nil
		}
		if ent, ok := resEntry(uint32(args[0].Int())); ok {
			if ent.StrVal != "" {
				if iv, err := strconv.ParseInt(strings.TrimSpace(ent.StrVal), 0, 32); err == nil {
					return vm.IntVal(int32(iv)), nil
				}
			}
			return vm.IntVal(int32(ent.Data)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getColorStateList", "(I)Landroid/content/res/ColorStateList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(resColorState(0)), nil
		}
		return vm.RefVal(resColorState(uint32(args[0].Int()))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getQuantityString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := uint32(0)
		var fmtArgs *vm.Object
		if len(args) >= 1 {
			id = uint32(args[0].Int())
		}
		if len(args) >= 3 {
			fmtArgs = args[2].Ref
		}
		s := resStr(id)
		if fmtArgs != nil {
			return vm.RefVal(v.NewString(javaFormat(v, s, fmtArgs))), nil
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getQuantityText", "(II)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(resStr(uint32(args[0].Int())))), nil
	})
	v.RegisterHostClass("Landroid/content/res/XmlResourceParser;", "Lorg/xmlpull/v1/XmlPullParser;")
	xmlResParser := func(path string) *vm.Object {
		st := &xmlPullState{events: []xmlEvent{{kind: 0}, {kind: 1}}, pos: 0}
		if b, ok := e.APKFiles[path]; ok {
			if root, err := dex.ParseAXML(b); err == nil && root != nil {
				var evs []xmlEvent
				evs = append(evs, xmlEvent{kind: 0})
				var walk func(n *dex.XMLNode)
				walk = func(n *dex.XMLNode) {
					attrs := make(map[string]string, len(n.Attrs))
					for k, a := range n.Attrs {
						val := a.RawValue
						if val == "" && a.DataType == 0x01 {
							val = resStr(a.Data)
						}
						if val == "" && a.Data != 0 && (a.DataType >= 0x10 && a.DataType <= 0x1f) {
							val = fmt.Sprintf("%d", int32(a.Data))
						}
						attrs[k] = val
					}
					evs = append(evs, xmlEvent{kind: 2, name: n.Tag, attrs: attrs})
					for _, ch := range n.Children {
						walk(ch)
					}
					evs = append(evs, xmlEvent{kind: 3, name: n.Tag})
				}
				walk(root)
				evs = append(evs, xmlEvent{kind: 1})
				st.events = evs
			}
		}
		return v.NewObjectWithData("Landroid/content/res/XmlResourceParser;", st)
	}
	getLayoutParser := func(id uint32) *vm.Object {
		path := ""
		if ent, ok := resEntry(id); ok {
			if ent.StrVal != "" {
				path = ent.StrVal
			} else if ent.Name != "" {
				for _, prefix := range []string{"res/layout/", "res/xml/", "res/menu/"} {
					for k := range e.APKFiles {
						if strings.HasPrefix(k, prefix) && strings.HasSuffix(k, "/"+ent.Name+".xml") {
							path = k
							break
						}
						if k == prefix+ent.Name+".xml" {
							path = k
							break
						}
					}
					if path != "" {
						break
					}
				}
			}
		}
		return xmlResParser(path)
	}
	v.RegisterNative("Landroid/content/res/Resources;", "getLayout", "(I)Landroid/content/res/XmlResourceParser;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(getLayoutParser(0)), nil
		}
		return vm.RefVal(getLayoutParser(uint32(args[0].Int()))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getXml", "(I)Landroid/content/res/XmlResourceParser;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.RefVal(getLayoutParser(0)), nil
		}
		return vm.RefVal(getLayoutParser(uint32(args[0].Int()))), nil
	})
	// restore Resources.getSystem binding (RegisterNative created resObj safely)
	_ = resObj

	// Xml.asAttributeSet + XmlResourceParser common getters
	v.RegisterNative("Landroid/util/Xml;", "asAttributeSet", "(Lorg/xmlpull/v1/XmlPullParser;)Landroid/util/AttributeSet;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		amap := map[string]dex.XMLAttr{}
		if len(args) > 0 && args[0].Ref != nil {
			if st, ok := args[0].Ref.Data.(*xmlPullState); ok && st != nil && st.pos < len(st.events) {
				for k, val := range st.events[st.pos].attrs {
					amap[k] = dex.XMLAttr{Name: k, RawValue: val}
				}
			}
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/util/AttributeSet;", amap)), nil
	})
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "next", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil {
			return vm.IntVal(1), nil
		}
		if st.pos+1 < len(st.events) {
			st.pos++
		}
		return vm.IntVal(st.events[st.pos].kind), nil
	})
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "getEventType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(st.events[st.pos].kind), nil
	})
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(st.events[st.pos].name)), nil
	})
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "getAttributeValue", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.NullVal(), nil
		}
		if val, ok := st.events[st.pos].attrs[v.GoString(args[1].Ref)]; ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/XmlResourceParser;", "getDepth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })

	// AssetManager.openFd / AssetFileDescriptor
	v.RegisterHostClass("Landroid/content/res/AssetFileDescriptor;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	v.RegisterNative("Landroid/content/res/AssetFileDescriptor;", "getLength", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fd, ok := self.Data.(*assetFDState); ok && fd != nil {
			return vm.LongVal(int64(len(fd.data))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/content/res/AssetFileDescriptor;", "getStartOffset", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(0), nil })
	v.RegisterNative("Landroid/content/res/AssetFileDescriptor;", "getDeclaredLength", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fd, ok := self.Data.(*assetFDState); ok && fd != nil {
			return vm.LongVal(int64(len(fd.data))), nil
		}
		return vm.LongVal(-1), nil
	})
	v.RegisterNative("Landroid/content/res/AssetFileDescriptor;", "createInputStream", "()Ljava/io/FileInputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var data []byte
		if fd, ok := self.Data.(*assetFDState); ok && fd != nil {
			data = fd.data
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/io/FileInputStream;", &ioInStream{r: bytes.NewReader(data)})), nil
	})
	v.RegisterNative("Landroid/content/res/AssetFileDescriptor;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	openAssetFD := func(name string) *vm.Object {
		p := "assets/" + strings.TrimLeft(name, "/")
		b, ok := e.APKFiles[p]
		if !ok {
			// Try without assets/ prefix (raw file path)
			if b2, ok2 := e.APKFiles[strings.TrimLeft(name, "/")]; ok2 {
				b, ok = b2, true
			}
		}
		return v.NewObjectWithData("Landroid/content/res/AssetFileDescriptor;", &assetFDState{data: b, exist: ok})
	}
	v.RegisterNative("Landroid/content/res/AssetManager;", "openFd", "(Ljava/lang/String;)Landroid/content/res/AssetFileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(openAssetFD(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "openRawResourceFd", "(I)Landroid/content/res/AssetFileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		path := ""
		if len(args) > 0 {
			if ent, ok := resEntry(uint32(args[0].Int())); ok {
				path = ent.StrVal
				if path == "" && ent.Name != "" {
					for k := range e.APKFiles {
						if strings.HasPrefix(k, "res/raw/") && (k == "res/raw/"+ent.Name || strings.HasPrefix(k, "res/raw/"+ent.Name+".")) {
							path = k
							break
						}
					}
				}
			}
		}
		b := e.APKFiles[path]
		return vm.RefVal(v.NewObjectWithData("Landroid/content/res/AssetFileDescriptor;", &assetFDState{data: b, exist: path != ""})), nil
	})

	// Drawable hierarchy & common methods
	for _, cls := range []string{
		"Landroid/graphics/drawable/Drawable;",
		"Landroid/graphics/drawable/ColorDrawable;",
		"Landroid/graphics/drawable/ShapeDrawable;",
		"Landroid/graphics/drawable/GradientDrawable;",
		"Landroid/graphics/drawable/BitmapDrawable;",
		"Landroid/graphics/drawable/LayerDrawable;",
		"Landroid/graphics/drawable/StateListDrawable;",
		"Landroid/graphics/drawable/InsetDrawable;",
		"Landroid/graphics/drawable/RippleDrawable;",
		"Landroid/graphics/drawable/AnimationDrawable;",
		"Landroid/graphics/drawable/shapes/Shape;",
		"Landroid/graphics/drawable/shapes/RoundRectShape;",
		"Landroid/graphics/drawable/shapes/RectShape;",
		"Landroid/graphics/drawable/shapes/OvalShape;",
	} {
		v.RegisterHostClass(cls, "Landroid/graphics/drawable/Drawable;")
	}
	v.RegisterHostClass("Landroid/graphics/drawable/Drawable;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "mutate", "()Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	for _, m := range []string{"setTint", "setAlpha", "setColorFilter", "clearColorFilter", "setState", "jumpToCurrentState", "invalidateSelf", "setHotspot", "setHotspotBounds"} {
		v.RegisterNative("Landroid/graphics/drawable/Drawable;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setTintList", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getIntrinsicWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(24), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getIntrinsicHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(24), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getMinimumWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getMinimumHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setBounds", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getPadding", "(Landroid/graphics/Rect;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/graphics/drawable/ColorDrawable;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_color", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/ColorDrawable;", "getColor", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_color"), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/ColorDrawable;", "setColor", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_color", args[0])
		return vm.NullVal(), nil
	})
	getDPaint := func(self *vm.Object) *vm.Object {
		if p := self.GetField("_paint").Ref; p != nil {
			return p
		}
		p := v.NewObject("Landroid/graphics/Paint;")
		self.SetField("_paint", vm.RefVal(p))
		return p
	}
	v.RegisterNative("Landroid/graphics/drawable/ShapeDrawable;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/ShapeDrawable;", "getPaint", "()Landroid/graphics/Paint;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getDPaint(self)), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/ShapeDrawable;", "setIntrinsicWidth", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/ShapeDrawable;", "setIntrinsicHeight", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/ShapeDrawable;", "setPadding", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/GradientDrawable;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, m := range []string{"setColor", "setCornerRadius", "setStroke", "setShape", "setGradientType", "setCornerRadii", "setSize", "setGradientRadius", "setGradientCenter", "setOrientation", "setPadding"} {
		v.RegisterNative("Landroid/graphics/drawable/GradientDrawable;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Landroid/graphics/drawable/GradientDrawable;", "setColors", "([I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/BitmapDrawable;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/BitmapDrawable;", "getBitmap", "()Landroid/graphics/Bitmap;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/LayerDrawable;", "addLayer", "(Landroid/graphics/drawable/Drawable;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/graphics/drawable/LayerDrawable;", "setLayerInset", "(IIIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/RippleDrawable;", "setColor", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/AnimationDrawable;", "addFrame", "(Landroid/graphics/drawable/Drawable;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/AnimationDrawable;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/drawable/AnimationDrawable;", "stop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })

	// Paint common methods
	for _, m := range []string{"setDither", "setFilterBitmap", "setAntiAlias", "setSubpixelText", "setLinearText", "setFakeBoldText", "setUnderlineText", "setStrikeThruText", "setShadowLayer"} {
		v.RegisterNative("Landroid/graphics/Paint;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Landroid/graphics/Paint;", "setShader", "(Landroid/graphics/Shader;)Landroid/graphics/Shader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })
	v.RegisterNative("Landroid/graphics/Paint;", "setXfermode", "(Landroid/graphics/Xfermode;)Landroid/graphics/Xfermode;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })
	v.RegisterNative("Landroid/graphics/Paint;", "setColorFilter", "(Landroid/graphics/ColorFilter;)Landroid/graphics/ColorFilter;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })
	v.RegisterNative("Landroid/graphics/Paint;", "setPathEffect", "(Landroid/graphics/PathEffect;)Landroid/graphics/PathEffect;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })
	v.RegisterNative("Landroid/graphics/Paint;", "getColor", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ps, ok := self.Data.(*paintState); ok && ps != nil {
			return vm.IntVal(int32(ps.Color)), nil
		}
		return vm.IntVal(-16777216), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getAlpha", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ps, ok := self.Data.(*paintState); ok && ps != nil {
			return vm.IntVal(int32(ps.Alpha)), nil
		}
		return vm.IntVal(255), nil
	})

	// View missing methods
	registerViewAlias := func(cls, name, desc string, fn vm.NativeFunc) {
		v.RegisterNative(cls, name, desc, fn)
	}
	zfn := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil }
	registerViewAlias("Landroid/view/View;", "getFitsSystemWindows", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterHostClass("Landroid/view/ViewOutlineProvider;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/View;", "getOutlineProvider", "()Landroid/view/ViewOutlineProvider;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/ViewOutlineProvider;")), nil
	})
	registerViewAlias("Landroid/view/View;", "setOutlineProvider", "(Landroid/view/ViewOutlineProvider;)V", zfn)
	registerViewAlias("Landroid/view/View;", "measure", "(II)V", zfn)
	registerViewAlias("Landroid/view/View;", "setTooltipText", "(Ljava/lang/CharSequence;)V", zfn)
	registerViewAlias("Landroid/view/View;", "setLongClickable", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "setHorizontalScrollBarEnabled", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "onFinishInflate", "()V", zfn)
	registerViewAlias("Landroid/view/View;", "cancelPendingInputEvents", "()V", zfn)
	registerViewAlias("Landroid/view/View;", "saveHierarchyState", "(Landroid/util/SparseArray;)V", zfn)
	registerViewAlias("Landroid/view/View;", "restoreHierarchyState", "(Landroid/util/SparseArray;)V", zfn)
	registerViewAlias("Landroid/view/View;", "setLayerType", "(ILandroid/graphics/Paint;)V", zfn)
	registerViewAlias("Landroid/view/View;", "setSelected", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_selected", args[0])
		return vm.NullVal(), nil
	})
	registerViewAlias("Landroid/view/View;", "isSelected", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_selected").Bool()), nil
	})
	registerViewAlias("Landroid/view/View;", "setPressed", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "setActivated", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "setHovered", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "requestFocus", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	registerViewAlias("Landroid/view/View;", "setOnKeyListener", "(Landroid/view/View$OnKeyListener;)V", zfn)
	registerViewAlias("Landroid/view/View;", "setOnGenericMotionListener", "(Landroid/view/View$OnGenericMotionListener;)V", zfn)
	registerViewAlias("Landroid/view/View;", "findOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/window/OnBackInvokedDispatcher;")), nil
	})
	registerViewAlias("Landroid/view/View;", "getRootWindowInsets", "()Landroid/view/WindowInsets;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/WindowInsets;")), nil
	})
	registerViewAlias("Landroid/view/View;", "getLayoutDirection", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	registerViewAlias("Landroid/view/View;", "isLayoutRtl", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	for _, m := range []string{"setTranslationX", "setTranslationY", "setScaleX", "setScaleY", "setRotation", "setPivotX", "setPivotY", "setMinimumWidth", "setMinimumHeight", "setMaxWidth", "setMaxHeight", "setPaddingRelative", "setLeft", "setTop", "setRight", "setBottom", "setTextAlignment", "setLayoutDirection", "setFocusable", "setFocusableInTouchMode", "setNestedScrollingEnabled"} {
		registerViewAlias("Landroid/view/View;", m, "", zfn)
	}
	registerViewAlias("Landroid/view/View;", "getMinimumWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	registerViewAlias("Landroid/view/View;", "getMinimumHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	registerViewAlias("Landroid/view/View;", "setBackgroundTintList", "(Landroid/content/res/ColorStateList;)V", zfn)
	registerViewAlias("Landroid/view/View;", "setClipToOutline", "(Z)V", zfn)
	registerViewAlias("Landroid/view/View;", "isInTouchMode", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	registerViewAlias("Landroid/view/View;", "isAttachedToWindow", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	registerViewAlias("Landroid/view/View;", "getDisplay", "()Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})
	// ViewGroup
	v.RegisterNative("Landroid/view/ViewGroup;", "checkLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildDrawingOrder", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/view/ViewGroup;", "generateDefaultLayoutParams", "()Landroid/view/ViewGroup$LayoutParams;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/ViewGroup$LayoutParams;")), nil
	})
	// ViewConfiguration
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getTapTimeout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(100), nil })
	v.RegisterNative("Landroid/view/ViewConfiguration;", "shouldShowMenuShortcutsWhenKeyboardPresent", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getJumpTapTimeout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(500), nil })
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getPressedStateDuration", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(64), nil })
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getDoubleTapTimeout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(300), nil })
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getScrollBarSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(12), nil })
	// TextView / Button missing
	for _, m := range []string{"setTextIsSelectable", "setAllCaps", "setMinWidth", "setMinHeight", "setMaxWidth", "setMaxHeight", "setCompoundDrawables", "setCompoundDrawablesRelative", "setCompoundDrawablesWithIntrinsicBounds", "setLineSpacing", "setLetterSpacing", "setShadowLayer", "setIncludeFontPadding", "setBreakStrategy", "setHyphenationFrequency", "setJustificationMode", "setElegantTextHeight", "setFontFeatureSettings", "setAutoSizeTextTypeUniformWithConfiguration", "setAutoSizeTextTypeUniformWithPresetSizes"} {
		v.RegisterNative("Landroid/widget/TextView;", m, "", zfn)
	}
	v.RegisterNative("Landroid/widget/TextView;", "setTextSize", "(IF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).TextSizeSp = float64(args[1].Float())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/Button;", "setBackgroundTintList", "(Landroid/content/res/ColorStateList;)V", zfn)
	v.RegisterNative("Landroid/widget/Button;", "setMinWidth", "(I)V", zfn)
	// Activity / Context
	v.RegisterNative("Landroid/app/Activity;", "getString", "(I[Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := resStr(uint32(args[0].Int()))
		if len(args) >= 2 && args[1].Ref != nil {
			return vm.RefVal(v.NewString(javaFormat(v, s, args[1].Ref))), nil
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getString", "(I[Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := resStr(uint32(args[0].Int()))
		if len(args) >= 2 && args[1].Ref != nil {
			return vm.RefVal(v.NewString(javaFormat(v, s, args[1].Ref))), nil
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getText", "(I)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(resStr(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getText", "(I)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(resStr(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getColorStateList", "(I)Landroid/content/res/ColorStateList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(resColorState(uint32(args[0].Int()))), nil
	})
	registerViewAlias("Landroid/app/Activity;", "setVolumeControlStream", "(I)V", zfn)
	registerViewAlias("Landroid/app/Activity;", "isInMultiWindowMode", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	registerViewAlias("Landroid/app/Activity;", "setRequestedOrientation", "(I)V", zfn)
	registerViewAlias("Landroid/app/Activity;", "overridePendingTransition", "(II)V", zfn)

	// AlertDialog.Builder overloads
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setTitle", "(I)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Title = resStr(uint32(args[0].Int()))
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setMessage", "(I)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Message = resStr(uint32(args[0].Int()))
		}
		return vm.RefVal(self), nil
	})
	dialogBtn := func(which int32, labelIdx, listenerIdx int) vm.NativeFunc {
		return func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if ds, ok := self.Data.(*DialogState); ok {
				label := ""
				if len(args) > labelIdx {
					label = resStr(uint32(args[labelIdx].Int()))
				}
				var l *vm.Object
				if len(args) > listenerIdx {
					l = args[listenerIdx].Ref
				}
				ds.Actions = append(ds.Actions, DialogAction{Label: label, Which: which, Listener: l})
			}
			return vm.RefVal(self), nil
		}
	}
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setPositiveButton", "(ILandroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", dialogBtn(-1, 0, 1))
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNegativeButton", "(ILandroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", dialogBtn(-2, 0, 1))
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNeutralButton", "(ILandroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", dialogBtn(-3, 0, 1))
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNeutralButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -3, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	registerViewAlias("Landroid/app/AlertDialog$Builder;", "setOnCancelListener", "(Landroid/content/DialogInterface$OnCancelListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(self), nil })
	registerViewAlias("Landroid/app/AlertDialog$Builder;", "setOnDismissListener", "(Landroid/content/DialogInterface$OnDismissListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(self), nil })
	registerViewAlias("Landroid/app/AlertDialog$Builder;", "setCancelable", "(Z)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(self), nil })

	// PendingIntent
	v.RegisterHostClass("Landroid/app/PendingIntent;", "Ljava/lang/Object;")
	for _, nm := range []string{"getBroadcast", "getActivity", "getService", "getForegroundService"} {
		v.RegisterNative("Landroid/app/PendingIntent;", nm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObject("Landroid/app/PendingIntent;")), nil
		})
	}
	registerViewAlias("Landroid/app/PendingIntent;", "send", "", zfn)
	registerViewAlias("Landroid/app/PendingIntent;", "cancel", "()V", zfn)
	for _, f := range []struct {
		n string
		v int32
	}{{"FLAG_UPDATE_CURRENT", 0x08000000}, {"FLAG_IMMUTABLE", 0x04000000}, {"FLAG_MUTABLE", 0x02000000}, {"FLAG_ONE_SHOT", 0x40000000}, {"FLAG_CANCEL_CURRENT", 0x10000000}, {"FLAG_NO_CREATE", 0x20000000}} {
		v.RegisterStaticField("Landroid/app/PendingIntent;", f.n, "I", vm.IntVal(f.v))
	}

	// PackageManager.getReceiverInfo / getServiceInfo
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getReceiverInfo", "(Landroid/content/ComponentName;I)Landroid/content/pm/ActivityInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ai := v.NewObject("Landroid/content/pm/ActivityInfo;")
		ai.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		ai.SetField("enabled", vm.BoolVal(true))
		return vm.RefVal(ai), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getActivityInfo", "(Landroid/content/ComponentName;Landroid/content/pm/PackageManager$ComponentInfoFlags;)Landroid/content/pm/ActivityInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ai := v.NewObject("Landroid/content/pm/ActivityInfo;")
		ai.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		ai.SetField("enabled", vm.BoolVal(true))
		return vm.RefVal(ai), nil
	})

	// System.getenv
	v.RegisterNative("Ljava/lang/System;", "getenv", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "getenv", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/util/HashMap;")), nil
	})
	// Appendable.append(char)
	v.RegisterNative("Ljava/lang/Appendable;", "append", "(C)Ljava/lang/Appendable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := string(rune(uint16(args[0].Int())))
		if self != nil {
			if b, ok := self.Data.(*strings.Builder); ok && b != nil {
				b.WriteString(s)
			} else if cur, ok := self.Data.(string); ok {
				self.Data = cur + s
			} else if vn, ok := self.Data.(*ViewNode); ok && vn != nil {
				vn.Text += s
			} else if _, ok := self.Data.(*vm.Object); ok {
				// wrapped CharSequence receiver; best effort
			}
		}
		return vm.RefVal(self), nil
	})

	// ArrayList helpers
	for _, cls := range []string{"Ljava/util/ArrayList;", "Ljava/util/Vector;"} {
		v.RegisterNative(cls, "trimToSize", "()V", zfn)
		v.RegisterNative(cls, "ensureCapacity", "(I)V", zfn)
	}

	// SQLiteDatabase transaction alias
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "beginTransactionNonExclusive", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_inTx", vm.BoolVal(true))
		return vm.NullVal(), nil
	})

	// ActivityManager.getMemoryClass
	v.RegisterNative("Landroid/app/ActivityManager;", "getMemoryClass", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(256), nil })
	v.RegisterNative("Landroid/app/ActivityManager;", "getLargeMemoryClass", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(512), nil })

	// NotificationChannel / MediaScannerConnection / ContentResolver observer
	v.RegisterHostClass("Landroid/app/NotificationChannel;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/NotificationChannel;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, m := range []string{"setDescription", "setLockscreenVisibility", "setShowBadge", "enableLights", "enableVibration"} {
		registerViewAlias("Landroid/app/NotificationChannel;", m, "", zfn)
	}
	v.RegisterNative("Landroid/app/NotificationManager;", "getNotificationChannel", "(Ljava/lang/String;)Landroid/app/NotificationChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ch := v.NewObject("Landroid/app/NotificationChannel;")
		ch.SetField("id", args[0])
		return vm.RefVal(ch), nil
	})
	v.RegisterHostClass("Landroid/media/MediaScannerConnection;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaScannerConnection;", "scanFile", "", zfn)
	v.RegisterNative("Landroid/content/ContentResolver;", "registerContentObserver", "(Landroid/net/Uri;ZLandroid/database/ContentObserver;)V", zfn)
	v.RegisterNative("Landroid/content/ContentResolver;", "unregisterContentObserver", "(Landroid/database/ContentObserver;)V", zfn)

	// Character.UnicodeScript
	v.RegisterHostClass("Ljava/lang/Character$UnicodeScript;", "Ljava/lang/Enum;")
	uniScriptObj := v.NewObject("Ljava/lang/Character$UnicodeScript;")
	uniScriptObj.SetField("name", vm.RefVal(v.NewString("LATIN")))
	v.RegisterStaticField("Ljava/lang/Character$UnicodeScript;", "LATIN", "Ljava/lang/Character$UnicodeScript;", vm.RefVal(uniScriptObj))
	v.RegisterStaticField("Ljava/lang/Character$UnicodeScript;", "COMMON", "Ljava/lang/Character$UnicodeScript;", vm.RefVal(uniScriptObj))
	v.RegisterStaticField("Ljava/lang/Character$UnicodeScript;", "UNKNOWN", "Ljava/lang/Character$UnicodeScript;", vm.RefVal(uniScriptObj))
	v.RegisterNative("Ljava/lang/Character$UnicodeScript;", "of", "(I)Ljava/lang/Character$UnicodeScript;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/lang/Character$UnicodeScript;")), nil
	})
	v.RegisterNative("Ljava/lang/Character$UnicodeScript;", "forName", "(Ljava/lang/String;)Ljava/lang/Character$UnicodeScript;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/lang/Character$UnicodeScript;")), nil
	})
}

type assetFDState struct {
	data  []byte
	exist bool
}
