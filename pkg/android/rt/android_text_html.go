package rt

import (
	"html"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type spanRecord struct {
	span  *vm.Object
	start int32
	end   int32
	flags int32
}

type spanTable struct {
	items []spanRecord
}

func getSpanTable(v *vm.VM, obj *vm.Object, create bool) *spanTable {
	if obj == nil {
		return nil
	}
	holder := obj.GetField("_spanHolder").Ref
	if holder != nil {
		if st, ok := holder.Data.(*spanTable); ok && st != nil {
			return st
		}
	}
	if !create {
		return nil
	}
	st := &spanTable{}
	h := v.NewObjectWithData("Ljava/lang/Object;", st)
	obj.SetField("_spanHolder", vm.RefVal(h))
	return st
}

func copySpansFrom(v *vm.VM, dst, src *vm.Object, srcStart, srcEnd, dstOffset int32) {
	st := getSpanTable(v, src, false)
	if st == nil || len(st.items) == 0 {
		return
	}
	dstTbl := getSpanTable(v, dst, true)
	for _, rec := range st.items {
		if rec.end < srcStart || rec.start > srcEnd {
			continue
		}
		ns := rec.start - srcStart + dstOffset
		ne := rec.end - srcStart + dstOffset
		if ns < dstOffset {
			ns = dstOffset
		}
		maxEnd := dstOffset + (srcEnd - srcStart)
		if ne > maxEnd {
			ne = maxEnd
		}
		dstTbl.items = append(dstTbl.items, spanRecord{
			span:  rec.span,
			start: ns,
			end:   ne,
			flags: rec.flags,
		})
	}
}

func parseSimpleHTMLToSpannable(v *vm.VM, raw string) *vm.Object {
	var out strings.Builder
	type pendingAnchor struct {
		href  string
		start int32
	}
	var anchors []pendingAnchor
	var completed []pendingAnchor
	var completedEnds []int32

	runeCount := int32(0)
	writeText := func(seg string) {
		if seg == "" {
			return
		}
		unesc := html.UnescapeString(seg)
		out.WriteString(unesc)
		runeCount += int32(len([]rune(unesc)))
	}

	i := 0
	for i < len(raw) {
		lt := strings.IndexByte(raw[i:], '<')
		if lt < 0 {
			writeText(raw[i:])
			break
		}
		if lt > 0 {
			writeText(raw[i : i+lt])
		}
		gt := strings.IndexByte(raw[i+lt:], '>')
		if gt < 0 {
			writeText(raw[i+lt:])
			break
		}
		tagContent := strings.TrimSpace(raw[i+lt+1 : i+lt+gt])
		i = i + lt + gt + 1
		if tagContent == "" {
			continue
		}
		lowerBytes := make([]byte, len(tagContent))
		for bi := 0; bi < len(tagContent); bi++ {
			c := tagContent[bi]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			lowerBytes[bi] = c
		}
		lowerTag := string(lowerBytes)
		isHTMLSpace := func(b byte) bool {
			return b == ' ' || b == '\t' || b == '\r' || b == '\n'
		}
		switch {
		case lowerTag == "br" || lowerTag == "br/" || (len(lowerTag) > 2 && lowerTag[:2] == "br" && isHTMLSpace(lowerTag[2])):
			out.WriteByte('\n')
			runeCount++
		case lowerTag == "/p" || lowerTag == "/div" || lowerTag == "/li":
			if runeCount > 0 {
				out.WriteByte('\n')
				runeCount++
			}
		case lowerTag == "a" || (len(lowerTag) > 1 && lowerTag[0] == 'a' && isHTMLSpace(lowerTag[1])):
			href := ""
			pos := 1
			for pos < len(lowerTag) {
				for pos < len(lowerTag) && isHTMLSpace(lowerTag[pos]) {
					pos++
				}
				if pos >= len(lowerTag) || lowerTag[pos] == '/' {
					break
				}
				nameStart := pos
				for pos < len(lowerTag) && !isHTMLSpace(lowerTag[pos]) && lowerTag[pos] != '=' && lowerTag[pos] != '/' {
					pos++
				}
				attrName := lowerTag[nameStart:pos]
				for pos < len(lowerTag) && isHTMLSpace(lowerTag[pos]) {
					pos++
				}
				if pos >= len(lowerTag) || lowerTag[pos] != '=' {
					continue
				}
				pos++ // skip '='
				for pos < len(lowerTag) && isHTMLSpace(lowerTag[pos]) {
					pos++
				}
				var rawVal string
				if pos < len(tagContent) && (tagContent[pos] == '"' || tagContent[pos] == '\'') {
					q := tagContent[pos]
					pos++
					valStart := pos
					for pos < len(tagContent) && tagContent[pos] != q {
						pos++
					}
					rawVal = tagContent[valStart:pos]
					if pos < len(tagContent) && tagContent[pos] == q {
						pos++
					}
				} else {
					valStart := pos
					for pos < len(tagContent) && !isHTMLSpace(tagContent[pos]) && tagContent[pos] != '>' {
						pos++
					}
					rawVal = tagContent[valStart:pos]
				}
				if attrName == "href" {
					href = html.UnescapeString(rawVal)
				}
			}
			anchors = append(anchors, pendingAnchor{href: href, start: runeCount})
		case lowerTag == "/a":
			if len(anchors) > 0 {
				top := anchors[len(anchors)-1]
				anchors = anchors[:len(anchors)-1]
				completed = append(completed, top)
				completedEnds = append(completedEnds, runeCount)
			}
		}
	}

	ss := v.NewObjectWithData("Landroid/text/SpannableString;", out.String())
	if len(completed) > 0 {
		tbl := getSpanTable(v, ss, true)
		for idx, a := range completed {
			us := v.NewObject("Landroid/text/style/URLSpan;")
			us.SetField("mURL", vm.RefVal(v.NewString(a.href)))
			tbl.items = append(tbl.items, spanRecord{
				span:  us,
				start: a.start,
				end:   completedEnds[idx],
				flags: 33, // SPAN_EXCLUSIVE_EXCLUSIVE
			})
		}
	}
	return ss
}

func (e *Env) registerTextSpansAndAnimations() {
	v := e.VM

	v.RegisterHostInterface("Landroid/text/Spanned;", "Ljava/lang/CharSequence;")
	v.RegisterHostInterface("Landroid/text/Spannable;", "Landroid/text/Spanned;")
	v.RegisterHostInterface("Landroid/text/Editable;", "Landroid/text/Spannable;", "Ljava/lang/CharSequence;", "Ljava/lang/Appendable;")
	v.RegisterHostClass("Landroid/text/SpannableString;", "Ljava/lang/Object;", "Landroid/text/Spannable;", "Landroid/text/Spanned;", "Ljava/lang/CharSequence;")
	v.RegisterHostClass("Landroid/text/SpannableStringBuilder;", "Ljava/lang/Object;", "Landroid/text/Editable;", "Landroid/text/Spannable;", "Landroid/text/Spanned;", "Ljava/lang/CharSequence;", "Ljava/lang/Appendable;")

	v.RegisterHostClass("Landroid/text/style/CharacterStyle;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/text/style/MetricAffectingSpan;", "Landroid/text/style/CharacterStyle;")
	v.RegisterHostClass("Landroid/text/style/ClickableSpan;", "Landroid/text/style/CharacterStyle;")
	v.RegisterHostClass("Landroid/text/style/URLSpan;", "Landroid/text/style/ClickableSpan;")
	v.RegisterNative("Landroid/text/style/URLSpan;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("mURL", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/style/URLSpan;", "getURL", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if u := self.GetField("mURL").Ref; u != nil {
			return vm.RefVal(u), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/text/style/URLSpan;", "onClick", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		urlStr := v.GoString(self.GetField("mURL").Ref)
		if urlStr != "" && e.OnOpenURL != nil {
			e.OnOpenURL(urlStr)
		}
		return vm.NullVal(), nil
	})

	ssbText := func(self *vm.Object) string {
		if self == nil {
			return ""
		}
		if vn, ok := self.Data.(*ViewNode); ok && vn != nil {
			return vn.Text
		}
		s, _ := self.Data.(string)
		return s
	}
	setSSBText := func(self *vm.Object, s string) {
		if self == nil {
			return
		}
		if vn, ok := self.Data.(*ViewNode); ok && vn != nil {
			vn.Text = s
			return
		}
		self.Data = s
	}

	v.RegisterNative("Landroid/text/SpannableString;", "<init>", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			s := v.GoString(args[0].Ref)
			self.Data = s
			copySpansFrom(v, self, args[0].Ref, 0, int32(len([]rune(s))), 0)
		} else {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.Data == nil {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "<init>", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			s := v.GoString(args[0].Ref)
			setSSBText(self, s)
			copySpansFrom(v, self, args[0].Ref, 0, int32(len([]rune(s))), 0)
		} else if self.Data == nil {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "<init>", "(Ljava/lang/CharSequence;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 3 && args[0].Ref != nil {
			rs := []rune(v.GoString(args[0].Ref))
			st, en := int(args[1].Int()), int(args[2].Int())
			if st < 0 {
				st = 0
			}
			if en > len(rs) {
				en = len(rs)
			}
			if st > en {
				st = en
			}
			setSSBText(self, string(rs[st:en]))
			copySpansFrom(v, self, args[0].Ref, int32(st), int32(en), 0)
		} else if self.Data == nil {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "valueOf", "(Ljava/lang/CharSequence;)Landroid/text/SpannableStringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil && args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "Landroid/text/SpannableStringBuilder;" {
			return args[0], nil
		}
		o := v.NewObject("Landroid/text/SpannableStringBuilder;")
		if len(args) > 0 && args[0].Ref != nil {
			s := v.GoString(args[0].Ref)
			o.Data = s
			copySpansFrom(v, o, args[0].Ref, 0, int32(len([]rune(s))), 0)
		} else {
			o.Data = ""
		}
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "charAt", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		rs := []rune(ssbText(self))
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(rs) {
			return vm.IntVal(int32(rs[idx])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "subSequence", "(II)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		rs := []rune(ssbText(self))
		st, en := int(args[0].Int()), int(args[1].Int())
		if st < 0 {
			st = 0
		}
		if en > len(rs) {
			en = len(rs)
		}
		if st > en {
			st = en
		}
		sub := v.NewObjectWithData("Landroid/text/SpannableStringBuilder;", string(rs[st:en]))
		copySpansFrom(v, sub, self, int32(st), int32(en), 0)
		return vm.RefVal(sub), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		setSSBText(self, "")
		if tbl := getSpanTable(v, self, false); tbl != nil {
			tbl.items = nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "clearSpans", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tbl := getSpanTable(v, self, false); tbl != nil {
			tbl.items = nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "replace", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 3 {
			rs := []rune(ssbText(self))
			st, en := int(args[0].Int()), int(args[1].Int())
			if st < 0 {
				st = 0
			}
			if en > len(rs) {
				en = len(rs)
			}
			if st > en {
				st = en
			}
			rep := []rune(v.GoString(args[2].Ref))
			if len(args) >= 5 {
				rst, ren := int(args[3].Int()), int(args[4].Int())
				if rst >= 0 && ren >= rst && ren <= len(rep) {
					rep = rep[rst:ren]
				}
			}
			next := string(rs[:st]) + string(rep) + string(rs[en:])
			setSSBText(self, next)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "insert", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			where := args[0].Int()
			return v.CallVirtual(self, "replace", "(IILjava/lang/CharSequence;)Landroid/text/SpannableStringBuilder;", vm.IntVal(where), vm.IntVal(where), args[1])
		}
		return vm.RefVal(self), nil
	})

	for _, spCls := range []string{"Landroid/text/SpannableString;", "Landroid/text/SpannableStringBuilder;"} {
		v.RegisterNative(spCls, "setSpan", "(Ljava/lang/Object;III)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			what := args[0].Ref
			if what == nil {
				return vm.NullVal(), nil
			}
			st, en, fl := args[1].Int(), args[2].Int(), args[3].Int()
			tbl := getSpanTable(v, self, true)
			for i := range tbl.items {
				if tbl.items[i].span == what {
					tbl.items[i].start = st
					tbl.items[i].end = en
					tbl.items[i].flags = fl
					return vm.NullVal(), nil
				}
			}
			tbl.items = append(tbl.items, spanRecord{span: what, start: st, end: en, flags: fl})
			return vm.NullVal(), nil
		})
		v.RegisterNative(spCls, "removeSpan", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			tbl := getSpanTable(v, self, false)
			if tbl == nil || args[0].Ref == nil {
				return vm.NullVal(), nil
			}
			out := tbl.items[:0]
			for _, rec := range tbl.items {
				if rec.span != args[0].Ref {
					out = append(out, rec)
				}
			}
			tbl.items = out
			return vm.NullVal(), nil
		})
		v.RegisterNative(spCls, "getSpanStart", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if tbl := getSpanTable(v, self, false); tbl != nil {
				for _, rec := range tbl.items {
					if rec.span == args[0].Ref {
						return vm.IntVal(rec.start), nil
					}
				}
			}
			return vm.IntVal(-1), nil
		})
		v.RegisterNative(spCls, "getSpanEnd", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if tbl := getSpanTable(v, self, false); tbl != nil {
				for _, rec := range tbl.items {
					if rec.span == args[0].Ref {
						return vm.IntVal(rec.end), nil
					}
				}
			}
			return vm.IntVal(-1), nil
		})
		v.RegisterNative(spCls, "getSpanFlags", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if tbl := getSpanTable(v, self, false); tbl != nil {
				for _, rec := range tbl.items {
					if rec.span == args[0].Ref {
						return vm.IntVal(rec.flags), nil
					}
				}
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(spCls, "getSpans", "(IILjava/lang/Class;)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			qStart, qEnd := args[0].Int(), args[1].Int()
			elemCls := v.ResolveClass("Ljava/lang/Object;")
			if args[2].Ref != nil {
				if c, ok := args[2].Ref.Data.(*vm.Class); ok && c != nil {
					elemCls = c
				}
			}
			arrDesc := "[" + elemCls.Descriptor
			tbl := getSpanTable(v, self, false)
			if tbl == nil || len(tbl.items) == 0 {
				return vm.RefVal(v.NewArray(arrDesc, 0)), nil
			}
			var matched []*vm.Object
			for _, rec := range tbl.items {
				if rec.span == nil || rec.span.Class == nil {
					continue
				}
				if rec.start > qEnd || rec.end < qStart {
					continue
				}
				if rec.start != rec.end && qStart != qEnd {
					if rec.start == qEnd || rec.end == qStart {
						continue
					}
				}
				if v.IsAssignableFrom(rec.span.Class, elemCls) {
					matched = append(matched, rec.span)
				}
			}
			arr := v.NewArray(arrDesc, len(matched))
			copy(arr.Refs(), matched)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(spCls, "nextSpanTransition", "(IILjava/lang/Class;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			limit := args[1].Int()
			qStart := args[0].Int()
			elemCls := v.ResolveClass("Ljava/lang/Object;")
			if args[2].Ref != nil {
				if c, ok := args[2].Ref.Data.(*vm.Class); ok && c != nil {
					elemCls = c
				}
			}
			if tbl := getSpanTable(v, self, false); tbl != nil {
				for _, rec := range tbl.items {
					if rec.span != nil && rec.span.Class != nil && v.IsAssignableFrom(rec.span.Class, elemCls) {
						if rec.start > qStart && rec.start < limit {
							limit = rec.start
						}
						if rec.end > qStart && rec.end < limit {
							limit = rec.end
						}
					}
				}
			}
			return vm.IntVal(limit), nil
		})
	}

	v.RegisterHostClass("Landroid/text/Html;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/text/Html;", "fromHtml", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw := ""
		if len(args) > 0 && args[0].Ref != nil {
			raw = v.GoString(args[0].Ref)
		}
		return vm.RefVal(parseSimpleHTMLToSpannable(v, raw)), nil
	})
	v.RegisterNative("Landroid/text/Html;", "escapeHtml", "(Ljava/lang/CharSequence;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(html.EscapeString(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Landroid/text/Html;", "toHtml", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			return vm.RefVal(v.NewString(html.EscapeString(v.GoString(args[0].Ref)))), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})

	// android.view.animation.Animation & AnimationUtils
	v.RegisterHostInterface("Landroid/view/animation/Interpolator;")
	v.RegisterHostInterface("Landroid/view/animation/Animation$AnimationListener;")
	v.RegisterHostClass("Landroid/view/animation/Animation;", "Ljava/lang/Object;")
	for _, subAnim := range []string{
		"Landroid/view/animation/AlphaAnimation;",
		"Landroid/view/animation/ScaleAnimation;",
		"Landroid/view/animation/TranslateAnimation;",
		"Landroid/view/animation/RotateAnimation;",
		"Landroid/view/animation/AnimationSet;",
	} {
		v.RegisterHostClass(subAnim, "Landroid/view/animation/Animation;")
		v.RegisterNative(subAnim, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/animation/AnimationSet;", "addAnimation", "(Landroid/view/animation/Animation;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, animNoop := range []string{"setDuration", "setStartOffset", "setRepeatCount", "setRepeatMode", "setFillAfter", "setFillBefore", "setFillEnabled", "setInterpolator", "start", "startNow", "cancel", "reset"} {
		v.RegisterNative("Landroid/view/animation/Animation;", animNoop, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/animation/Animation;", "setAnimationListener", "(Landroid/view/animation/Animation$AnimationListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_listener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/animation/Animation;", "getDuration", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(200), nil
	})
	v.RegisterNative("Landroid/view/animation/Animation;", "hasEnded", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/animation/Animation;", "hasStarted", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterHostClass("Landroid/view/animation/LinearInterpolator;", "Ljava/lang/Object;", "Landroid/view/animation/Interpolator;")
	v.RegisterNative("Landroid/view/animation/LinearInterpolator;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/animation/LinearInterpolator;", "getInterpolation", "(F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })

	v.RegisterHostClass("Landroid/view/animation/AnimationUtils;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/animation/AnimationUtils;", "loadAnimation", "(Landroid/content/Context;I)Landroid/view/animation/Animation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/animation/AlphaAnimation;")), nil
	})
	v.RegisterNative("Landroid/view/animation/AnimationUtils;", "loadInterpolator", "(Landroid/content/Context;I)Landroid/view/animation/Interpolator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/animation/LinearInterpolator;")), nil
	})
	v.RegisterNative("Landroid/view/animation/AnimationUtils;", "currentAnimationTimeMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Milliseconds() + 60_000), nil
	})

	v.RegisterNative("Landroid/view/View;", "startAnimation", "(Landroid/view/animation/Animation;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		anim := args[0].Ref
		self.SetField("_anim", args[0])
		if anim != nil {
			if l := anim.GetField("_listener").Ref; l != nil {
				_, _ = v.CallVirtual(l, "onAnimationStart", "(Landroid/view/animation/Animation;)V", vm.RefVal(anim))
				v.PostMain(0, func() {
					_, _ = v.CallVirtual(l, "onAnimationEnd", "(Landroid/view/animation/Animation;)V", vm.RefVal(anim))
				})
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setAnimation", "(Landroid/view/animation/Animation;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_anim", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getAnimation", "()Landroid/view/animation/Animation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_anim"), nil
	})
	v.RegisterNative("Landroid/view/View;", "clearAnimation", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_anim", vm.NullVal())
		return vm.NullVal(), nil
	})

	// android.os.Binder static utilities
	v.RegisterNative("Landroid/os/Binder;", "flushPendingCommands", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "getCallingPid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1234), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "getCallingUid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(10123), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "clearCallingIdentity", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal((10123 << 32) | 1234), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "restoreCallingIdentity", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
}
