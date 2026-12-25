package rt

import (
	"html"
	"io"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type xmlSerState struct {
	out     io.Writer
	writer  *vm.Object
	buf     strings.Builder
	tagOpen bool
	stack   []string
}

func (s *xmlSerState) flushBuf(v *vm.VM) {
	if s.buf.Len() == 0 {
		return
	}
	chunk := s.buf.String()
	s.buf.Reset()
	if s.out != nil {
		_, _ = io.WriteString(s.out, chunk)
	} else if s.writer != nil {
		_, _ = v.CallVirtual(s.writer, "write", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(chunk)))
	}
}

func (s *xmlSerState) closeOpenTag() {
	if s.tagOpen {
		s.buf.WriteByte('>')
		s.tagOpen = false
	}
}

func (e *Env) registerXMLSerializerAndShortcutExtras() {
	v := e.VM

	// ShortcutManager: getShortcuts(int) + removeLongLivedShortcuts + removeDynamicShortcuts + disable/enable
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getShortcuts", "(I)Ljava/util/List;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	for _, smVoid := range []string{"removeLongLivedShortcuts", "removeDynamicShortcuts", "enableShortcuts", "disableShortcuts"} {
		v.RegisterNative("Landroid/content/pm/ShortcutManager;", smVoid, "", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getIconMaxWidth", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(192), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getIconMaxHeight", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(192), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "isRateLimitingActive", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutInfo$Builder;", "build", "()Landroid/content/pm/ShortcutInfo;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/content/pm/ShortcutInfo;")), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutInfo;", "getId", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if id := self.GetField("_id").Ref; id != nil {
			return vm.RefVal(id), nil
		}
		return vm.RefVal(v.NewString("shortcut")), nil
	})

	// org.xmlpull.v1.XmlSerializer + Xml.newSerializer() + XmlPullParserFactory.newSerializer()
	v.RegisterHostClass("Lorg/xmlpull/v1/XmlSerializer;", "Ljava/lang/Object;")
	newSer := func() *vm.Object {
		return v.NewObjectWithData("Lorg/xmlpull/v1/XmlSerializer;", &xmlSerState{})
	}
	getSer := func(self *vm.Object) *xmlSerState {
		st, ok := self.Data.(*xmlSerState)
		if !ok || st == nil {
			st = &xmlSerState{}
			self.Data = st
		}
		return st
	}
	v.RegisterNative("Landroid/util/Xml;", "newSerializer", "()Lorg/xmlpull/v1/XmlSerializer;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newSer()), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParserFactory;", "newSerializer", "()Lorg/xmlpull/v1/XmlSerializer;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newSer()), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "setFeature", "(Ljava/lang/String;Z)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "setProperty", "(Ljava/lang/String;Ljava/lang/Object;)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "setPrefix", "(Ljava/lang/String;Ljava/lang/String;)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "setOutput", "(Ljava/io/OutputStream;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.buf.Reset()
		st.tagOpen = false
		st.stack = nil
		st.out = nil
		st.writer = nil
		if args[0].Ref != nil {
			if w, ok := args[0].Ref.Data.(io.Writer); ok {
				st.out = w
			} else {
				// Delegate bytes via OutputStream.write([B)V on flush
				st.out = &javaOutputStreamWriter{v: v, stream: args[0].Ref}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "setOutput", "(Ljava/io/Writer;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.buf.Reset()
		st.tagOpen = false
		st.stack = nil
		st.out = nil
		st.writer = args[0].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "startDocument", "(Ljava/lang/String;Ljava/lang/Boolean;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		enc := "UTF-8"
		if args[0].Ref != nil {
			if s := v.GoString(args[0].Ref); s != "" {
				enc = s
			}
		}
		st.buf.WriteString("<?xml version='1.0' encoding='" + enc + "'")
		if len(args) > 1 && args[1].Ref != nil {
			if vm.UnboxValue("Z", args[1].Ref).Bool() {
				st.buf.WriteString(" standalone='yes'")
			} else {
				st.buf.WriteString(" standalone='no'")
			}
		}
		st.buf.WriteString(" ?>\n")
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "endDocument", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.closeOpenTag()
		for len(st.stack) > 0 {
			top := st.stack[len(st.stack)-1]
			st.stack = st.stack[:len(st.stack)-1]
			st.buf.WriteString("</" + top + ">")
		}
		st.flushBuf(v)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "startTag", "(Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.closeOpenTag()
		name := v.GoString(args[1].Ref)
		st.buf.WriteByte('<')
		st.buf.WriteString(name)
		st.tagOpen = true
		st.stack = append(st.stack, name)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "attribute", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		if !st.tagOpen {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "attribute() called without an open startTag")
		}
		name := v.GoString(args[1].Ref)
		rawVal := v.GoString(args[2].Ref)
		st.buf.WriteByte(' ')
		st.buf.WriteString(name)
		st.buf.WriteString(`="`)
		for i := 0; i < len(rawVal); i++ {
			switch rawVal[i] {
			case '&':
				st.buf.WriteString("&amp;")
			case '<':
				st.buf.WriteString("&lt;")
			case '>':
				st.buf.WriteString("&gt;")
			case '"':
				st.buf.WriteString("&quot;")
			case '\n':
				st.buf.WriteString("&#10;")
			case '\r':
				st.buf.WriteString("&#13;")
			case '\t':
				st.buf.WriteString("&#9;")
			default:
				st.buf.WriteByte(rawVal[i])
			}
		}
		st.buf.WriteByte('"')
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "text", "(Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.closeOpenTag()
		st.buf.WriteString(html.EscapeString(v.GoString(args[0].Ref)))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "text", "([CII)Lorg/xmlpull/v1/XmlSerializer;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.closeOpenTag()
		if args[0].Ref != nil {
			cs := args[0].Ref.Ints()
			off, cnt := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && cnt > 0 && off+cnt <= len(cs) {
				rs := make([]rune, cnt)
				for i := 0; i < cnt; i++ {
					rs[i] = rune(uint16(cs[off+i]))
				}
				st.buf.WriteString(html.EscapeString(string(rs)))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "endTag", "(Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		name := v.GoString(args[1].Ref)
		if len(st.stack) > 0 {
			st.stack = st.stack[:len(st.stack)-1]
		}
		if st.tagOpen {
			st.buf.WriteString(" />")
			st.tagOpen = false
		} else {
			st.buf.WriteString("</" + name + ">")
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "flush", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getSer(self)
		st.flushBuf(v)
		if st.out != nil {
			if js, ok := st.out.(*javaOutputStreamWriter); ok && js.stream != nil {
				_, _ = v.CallVirtual(js.stream, "flush", "()V")
			}
		} else if st.writer != nil {
			_, _ = v.CallVirtual(st.writer, "flush", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlSerializer;", "getDepth", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getSer(self).stack))), nil
	})

	// AttributeSet index-based getters
	orderedAttrs := func(self *vm.Object) []dex.XMLAttr {
		attrs := currentAttributes(self)
		if len(attrs) == 0 {
			return nil
		}
		out := make([]dex.XMLAttr, 0, len(attrs))
		for _, a := range attrs {
			out = append(out, a)
		}
		// Match attrOrdered deterministic sort (ResID, Name)
		for i := 1; i < len(out); i++ {
			cur := out[i]
			j := i - 1
			for j >= 0 && (out[j].ResID > cur.ResID || (out[j].ResID == cur.ResID && out[j].Name > cur.Name)) {
				out[j+1] = out[j]
				j--
			}
			out[j+1] = cur
		}
		return out
	}
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeBooleanValue", "(IZ)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := orderedAttrs(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			return vm.BoolVal(list[idx].Data != 0 || strings.EqualFold(list[idx].RawValue, "true")), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeIntValue", "(II)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := orderedAttrs(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			return vm.IntVal(int32(list[idx].Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeUnsignedIntValue", "(II)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := orderedAttrs(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			return vm.IntVal(int32(list[idx].Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeResourceValue", "(II)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := orderedAttrs(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) && list[idx].Data != 0 {
			return vm.IntVal(int32(list[idx].Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getIdAttribute", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs["id"]; ok && a.RawValue != "" {
			return vm.RefVal(v.NewString(a.RawValue)), nil
		}
		return vm.NullVal(), nil
	})

	// android.util.StateSet
	v.RegisterHostClass("Landroid/util/StateSet;", "Ljava/lang/Object;")
	wildArr := v.NewArray("[I", 0)
	nothingArr := v.NewArray("[I", 1)
	nothingArr.Ints()[0] = 0
	v.RegisterStaticField("Landroid/util/StateSet;", "WILD_CARD", "[I", vm.RefVal(wildArr))
	v.RegisterStaticField("Landroid/util/StateSet;", "NOTHING", "[I", vm.RefVal(nothingArr))
	v.RegisterNative("Landroid/util/StateSet;", "trimStateSet", "([II)[I", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := args[0].Ref
		newSize := int(args[1].Int())
		if src == nil || src.Len() == newSize {
			return args[0], nil
		}
		if newSize < 0 {
			newSize = 0
		}
		if newSize > src.Len() {
			newSize = src.Len()
		}
		dst := v.NewArray("[I", newSize)
		copy(dst.Ints(), src.Ints()[:newSize])
		return vm.RefVal(dst), nil
	})
	v.RegisterNative("Landroid/util/StateSet;", "isWildCard", "([I)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		return vm.BoolVal(arr == nil || arr.Len() == 0 || arr.Ints()[0] == 0), nil
	})
	v.RegisterNative("Landroid/util/StateSet;", "stateSetMatches", "([I[I)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		specObj, stateObj := args[0].Ref, args[1].Ref
		if stateObj == nil {
			return vm.BoolVal(specObj == nil || specObj.Len() == 0 || specObj.Ints()[0] == 0), nil
		}
		if specObj == nil {
			return vm.BoolVal(true), nil
		}
		specs := specObj.Ints()
		states := stateObj.Ints()
		for _, s := range specs {
			if s == 0 {
				return vm.BoolVal(true), nil
			}
			mustMatch := s > 0
			want := s
			if !mustMatch {
				want = -s
			}
			found := false
			for _, st := range states {
				if st == 0 {
					break
				}
				if st == want {
					found = true
					break
				}
			}
			if mustMatch && !found {
				return vm.BoolVal(false), nil
			}
			if !mustMatch && found {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/util/StateSet;", "stateSetMatches", "([II)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		specObj := args[0].Ref
		state := int64(args[1].Int())
		if specObj == nil {
			return vm.BoolVal(true), nil
		}
		for _, s := range specObj.Ints() {
			if s == 0 {
				return vm.BoolVal(true), nil
			}
			if s > 0 && state != s {
				return vm.BoolVal(false), nil
			}
			if s < 0 && state == -s {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})

	// ViewGroup.setTouchscreenBlocksFocus, Drawable layoutDirection/autoMirrored, View OnLayoutChangeListener
	v.RegisterNative("Landroid/view/ViewGroup;", "setTouchscreenBlocksFocus", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tsBlocksFocus", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getTouchscreenBlocksFocus", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_tsBlocksFocus"), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "isAutoMirrored", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_autoMirrored"), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setAutoMirrored", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_autoMirrored", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setLayoutDirection", "(I)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prev := self.GetField("_layoutDir").Int()
		self.SetField("_layoutDir", args[0])
		return vm.BoolVal(prev != args[0].Int()), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getLayoutDirection", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_layoutDir"), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getTypeface", "()Landroid/graphics/Typeface;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if tf := self.GetField("_typeface").Ref; tf != nil {
			return vm.RefVal(tf), nil
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "sans-serif")), nil
	})
	v.RegisterHostInterface("Landroid/view/View$OnLayoutChangeListener;")
	v.RegisterNative("Landroid/view/View;", "addOnLayoutChangeListener", "(Landroid/view/View$OnLayoutChangeListener;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			n := e.getViewNode(self)
			for _, ex := range n.layoutListeners {
				if ex == args[0].Ref {
					return vm.NullVal(), nil
				}
			}
			n.layoutListeners = append(n.layoutListeners, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "removeOnLayoutChangeListener", "(Landroid/view/View$OnLayoutChangeListener;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			n := e.getViewNode(self)
			out := n.layoutListeners[:0]
			for _, ex := range n.layoutListeners {
				if ex != args[0].Ref {
					out = append(out, ex)
				}
			}
			n.layoutListeners = out
		}
		return vm.NullVal(), nil
	})
}

type javaOutputStreamWriter struct {
	v      *vm.VM
	stream *vm.Object
}

func (w *javaOutputStreamWriter) Write(p []byte) (int, error) {
	if w == nil || w.v == nil || w.stream == nil || len(p) == 0 {
		return len(p), nil
	}
	ba := w.v.NewByteArray(p)
	_, _ = w.v.CallVirtual(w.stream, "write", "([B)V", vm.RefVal(ba))
	return len(p), nil
}
