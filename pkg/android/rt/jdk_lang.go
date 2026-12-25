package rt

import (
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func (e *Env) RegisterJDKLang() {
	v := e.VM

	// java.lang.Object
	v.RegisterHostClass("Ljava/lang/Object;", "")
	v.RegisterNative("Ljava/lang/Object;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "getClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "getClass on null")
		}
		return vm.RefVal(v.ClassObject(self.Class)), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(self.ID)), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self == args[0].Ref), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(self.String())), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "clone", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.CloneObject(self)), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "notify", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			self.SetField("_waitCount", vm.IntVal(0))
			v.NotifyMonitor(self, false)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "notifyAll", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			self.SetField("_waitCount", vm.IntVal(0))
			v.NotifyMonitor(self, true)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Object;", "wait", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ms int64
		if len(args) > 0 {
			ms = args[0].Long()
		}
		if v.HasGIL() && self != nil {
			if v.WaitMonitor(self, ms) {
				return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
			}
			return vm.NullVal(), nil
		}
		cnt := int32(0)
		if self != nil {
			cnt = self.GetField("_waitCount").Int() + 1
			self.SetField("_waitCount", vm.IntVal(cnt))
		}
		if len(args) == 0 || ms == 0 || ms >= 100 || cnt > 2 {
			if self != nil {
				self.SetField("_waitCount", vm.IntVal(0))
			}
			return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "cooperative monitor wait yield")
		}
		v.DrainBackgroundQueue()
		return vm.NullVal(), nil
	})

	// java.lang.String
	v.RegisterHostClass("Ljava/lang/String;", "Ljava/lang/Object;", "Ljava/lang/CharSequence;", "Ljava/lang/Comparable;", "Ljava/io/Serializable;")
	v.RegisterNative("Ljava/lang/String;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = ""
		return vm.NullVal(), nil
	})
	for _, source := range []string{"String", "StringBuilder", "StringBuffer"} {
		v.RegisterNative("Ljava/lang/String;", "<init>", "(Ljava/lang/"+source+";)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null string source")
			}
			self.Data = v.GoString(args[0].Ref)
			if source == "String" {
				self.SetUTF16(args[0].Ref.GetUTF16())
			}
			return vm.NullVal(), nil
		})
	}
	registerStringArrays(v)

	u16Of := func(s string) []uint16 { return utf16.Encode([]rune(s)) }
	strOf := func(self *vm.Object) string {
		if self == nil {
			return ""
		}
		if s, ok := self.Data.(string); ok {
			return s
		}
		return ""
	}
	u16OfObj := func(self *vm.Object) []uint16 {
		if self != nil {
			if u := self.GetUTF16(); len(u) > 0 {
				return u
			}
		}
		return u16Of(strOf(self))
	}
	u16Len := func(self *vm.Object) int {
		if self == nil {
			return 0
		}
		if u := self.GetUTF16(); len(u) > 0 {
			return len(u)
		}
		s := strOf(self)
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				n := i
				for _, r := range s[i:] {
					if r > 0xFFFF {
						n += 2
					} else {
						n++
					}
				}
				return n
			}
		}
		return len(s)
	}
	javaHash := func(s string) int32 {
		var h int32
		for i := 0; i < len(s); i++ {
			b := s[i]
			if b >= 0x80 {
				for _, r := range s[i:] {
					if r <= 0xFFFF {
						h = 31*h + int32(r)
					} else {
						c1, c2 := utf16.EncodeRune(r)
						h = 31*(31*h+int32(c1)) + int32(c2)
					}
				}
				return h
			}
			h = 31*h + int32(b)
		}
		return h
	}

	v.RegisterNative("Ljava/lang/String;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(u16Len(self))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.BoolVal(true), nil
		}
		if u := self.GetUTF16(); len(u) > 0 {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(len(strOf(self)) == 0), nil
	})
	v.RegisterNative("Ljava/lang/String;", "charAt", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if idx < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d", idx))
		}
		if self != nil {
			if u := self.GetUTF16(); len(u) > 0 {
				if idx >= len(u) {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, len(u)))
				}
				return vm.IntVal(int32(u[idx])), nil
			}
		}
		s := strOf(self)
		// Fast ASCII prefix scan: while bytes are < 0x80, byte offset == UTF-16 code unit offset!
		uPos := 0
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				for _, r := range s[i:] {
					if r <= 0xFFFF {
						if uPos == idx {
							return vm.IntVal(int32(r)), nil
						}
						uPos++
					} else {
						c1, c2 := utf16.EncodeRune(r)
						if uPos == idx {
							return vm.IntVal(int32(c1)), nil
						}
						if uPos+1 == idx {
							return vm.IntVal(int32(c2)), nil
						}
						uPos += 2
					}
				}
				return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, uPos))
			}
			if uPos == idx {
				return vm.IntVal(int32(s[i])), nil
			}
			uPos++
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, len(s)))
	})
	v.RegisterNative("Ljava/lang/String;", "codePointAt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(u) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, len(u)))
		}
		c1 := u[idx]
		if c1 >= 0xD800 && c1 <= 0xDBFF && idx+1 < len(u) {
			c2 := u[idx+1]
			if c2 >= 0xDC00 && c2 <= 0xDFFF {
				return vm.IntVal(int32(utf16.DecodeRune(rune(c1), rune(c2)))), nil
			}
		}
		return vm.IntVal(int32(c1)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "codePointBefore", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		idx := int(args[0].Int()) - 1
		if idx < 0 || idx >= len(u) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, len(u)))
		}
		c2 := u[idx]
		if c2 >= 0xDC00 && c2 <= 0xDFFF && idx > 0 {
			c1 := u[idx-1]
			if c1 >= 0xD800 && c1 <= 0xDBFF {
				return vm.IntVal(int32(utf16.DecodeRune(rune(c1), rune(c2)))), nil
			}
		}
		return vm.IntVal(int32(c2)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "codePointCount", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		st, en := int(args[0].Int()), int(args[1].Int())
		if st < 0 || en > len(u) || st > en {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(utf16.Decode(u[st:en])))), nil
	})
	// Both range copies index UTF-16 code units. The deprecated getBytes
	// discards the high byte of each unit, even for an unpaired surrogate.
	for _, op := range []struct{ name, desc string }{{"getChars", "(II[CI)V"}, {"getBytes", "(II[BI)V"}} {
		v.RegisterNative("Ljava/lang/String;", op.name, op.desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			begin, end, dst, offset := int(args[0].Int()), int(args[1].Int()), args[2].Ref, int(args[3].Int())
			if begin < 0 || end < begin || end > u16Len(self) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", "invalid source range")
			}
			if dst == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null destination")
			}
			if offset < 0 || offset > dst.Len()-(end-begin) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "invalid destination range")
			}
			src := u16OfObj(self)[begin:end]
			if op.name == "getBytes" {
				out := dst.Bytes()[offset:]
				for i, c := range src {
					out[i] = byte(c)
				}
			} else {
				out := dst.Ints()[offset:]
				for i, c := range src {
					out[i] = int64(c)
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/lang/String;", "toCharArray", "()[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		arr := v.NewArray("[C", len(u))
		for i, c := range u {
			arr.Ints()[i] = int64(c)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/String;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		if o == nil || o.Class == nil || o.Class.Descriptor != "Ljava/lang/String;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(strOf(self) == strOf(o)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "equalsIgnoreCase", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(strings.EqualFold(strOf(self), strOf(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "contentEquals", "(Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(strOf(self) == v.GoString(args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if u := self.GetUTF16(); len(u) > 0 {
				var h int32
				for _, c := range u {
					h = 31*h + int32(c)
				}
				return vm.IntVal(h), nil
			}
		}
		return vm.IntVal(javaHash(strOf(self))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/lang/String;", "intern", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/lang/String;", "compareTo", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.Compare(strOf(self), strOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "compareTo", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.Compare(strOf(self), strOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "compareToIgnoreCase", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.Compare(strings.ToLower(strOf(self)), strings.ToLower(strOf(args[0].Ref))))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "startsWith", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasPrefix(strOf(self), strOf(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "startsWith", "(Ljava/lang/String;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		off := int(args[1].Int())
		if off < 0 || off > len(u) {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(strings.HasPrefix(string(utf16.Decode(u[off:])), strOf(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "endsWith", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasSuffix(strOf(self), strOf(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "regionMatches", "(ILjava/lang/String;II)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u1, u2 := u16Of(strOf(self)), u16Of(strOf(args[1].Ref))
		to, oo, ln := int(args[0].Int()), int(args[2].Int()), int(args[3].Int())
		if to < 0 || oo < 0 || to+ln > len(u1) || oo+ln > len(u2) {
			return vm.BoolVal(false), nil
		}
		for i := 0; i < ln; i++ {
			if u1[to+i] != u2[oo+i] {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/lang/String;", "regionMatches", "(ZILjava/lang/String;II)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ign := args[0].Bool()
		u1, u2 := u16Of(strOf(self)), u16Of(strOf(args[2].Ref))
		to, oo, ln := int(args[1].Int()), int(args[3].Int()), int(args[4].Int())
		if to < 0 || oo < 0 || to+ln > len(u1) || oo+ln > len(u2) {
			return vm.BoolVal(false), nil
		}
		for i := 0; i < ln; i++ {
			a, b := rune(u1[to+i]), rune(u2[oo+i])
			if ign {
				a, b = unicode.ToLower(a), unicode.ToLower(b)
			}
			if a != b {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/lang/String;", "contains", "(Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.Contains(strOf(self), v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "trim", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strings.TrimFunc(strOf(self), func(r rune) bool { return r <= ' ' }))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "toLowerCase", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strings.ToLower(strOf(self)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "toUpperCase", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strings.ToUpper(strOf(self)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "concat", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strOf(self) + strOf(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "substring", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		st := int(args[0].Int())
		if st < 0 || st > len(u) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", "substring")
		}
		return vm.RefVal(v.NewString(string(utf16.Decode(u[st:])))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "substring", "(II)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		st, en := int(args[0].Int()), int(args[1].Int())
		if st < 0 || en > len(u) || st > en {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", "substring")
		}
		return vm.RefVal(v.NewString(string(utf16.Decode(u[st:en])))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "subSequence", "(II)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		st, en := int(args[0].Int()), int(args[1].Int())
		if st < 0 || en > len(u) || st > en {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(string(utf16.Decode(u[st:en])))), nil
	})
	indexOfU16 := func(hay, needle []uint16, from int) int32 {
		if from < 0 {
			from = 0
		}
		if len(needle) == 0 {
			if from > len(hay) {
				return int32(len(hay))
			}
			return int32(from)
		}
		for i := from; i+len(needle) <= len(hay); i++ {
			ok := true
			for j := range needle {
				if hay[i+j] != needle[j] {
					ok = false
					break
				}
			}
			if ok {
				return int32(i)
			}
		}
		return -1
	}
	lastIndexOfU16 := func(hay, needle []uint16, from int) int32 {
		if from > len(hay)-len(needle) {
			from = len(hay) - len(needle)
		}
		if len(needle) == 0 {
			if from < 0 {
				return -1
			}
			return int32(from)
		}
		for i := from; i >= 0; i-- {
			ok := true
			for j := range needle {
				if hay[i+j] != needle[j] {
					ok = false
					break
				}
			}
			if ok {
				return int32(i)
			}
		}
		return -1
	}
	v.RegisterNative("Ljava/lang/String;", "indexOf", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(indexOfU16(u16Of(strOf(self)), []uint16{uint16(args[0].Int())}, 0)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "indexOf", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(indexOfU16(u16Of(strOf(self)), []uint16{uint16(args[0].Int())}, int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "indexOf", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(indexOfU16(u16Of(strOf(self)), u16Of(strOf(args[0].Ref)), 0)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "indexOf", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(indexOfU16(u16Of(strOf(self)), u16Of(strOf(args[0].Ref)), int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "lastIndexOf", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		return vm.IntVal(lastIndexOfU16(u, []uint16{uint16(args[0].Int())}, len(u))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "lastIndexOf", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(lastIndexOfU16(u16Of(strOf(self)), []uint16{uint16(args[0].Int())}, int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "lastIndexOf", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16Of(strOf(self))
		return vm.IntVal(lastIndexOfU16(u, u16Of(strOf(args[0].Ref)), len(u))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "lastIndexOf", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(lastIndexOfU16(u16Of(strOf(self)), u16Of(strOf(args[0].Ref)), int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "replace", "(CC)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strings.ReplaceAll(strOf(self), string(rune(uint16(args[0].Int()))), string(rune(uint16(args[1].Int())))))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "replace", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strings.ReplaceAll(strOf(self), v.GoString(args[0].Ref), v.GoString(args[1].Ref)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "replaceAll", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re, err := regexp.Compile(strOf(args[0].Ref))
		if err != nil {
			return vm.RefVal(self), nil
		}
		return vm.RefVal(v.NewString(re.ReplaceAllString(strOf(self), strOf(args[1].Ref)))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "replaceFirst", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := strOf(self)
		re, err := regexp.Compile(strOf(args[0].Ref))
		if err != nil {
			return vm.RefVal(self), nil
		}
		loc := re.FindStringIndex(s)
		if loc == nil {
			return vm.RefVal(self), nil
		}
		return vm.RefVal(v.NewString(s[:loc[0]] + strOf(args[1].Ref) + s[loc[1]:])), nil
	})
	v.RegisterNative("Ljava/lang/String;", "matches", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re, err := regexp.Compile("^(" + strOf(args[0].Ref) + ")$")
		if err != nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(re.MatchString(strOf(self))), nil
	})
	splitString := func(s, pat string, limit int) *vm.Object {
		var parts []string
		re, err := regexp.Compile(pat)
		if err != nil {
			parts = strings.Split(s, pat)
		} else {
			if limit > 0 {
				parts = re.Split(s, limit)
			} else {
				parts = re.Split(s, -1)
				if limit == 0 {
					for len(parts) > 0 && parts[len(parts)-1] == "" {
						parts = parts[:len(parts)-1]
					}
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/String;", len(parts))
		for i, p := range parts {
			arr.Refs()[i] = v.NewString(p)
		}
		return arr
	}
	v.RegisterNative("Ljava/lang/String;", "split", "(Ljava/lang/String;)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(splitString(strOf(self), strOf(args[0].Ref), 0)), nil
	})
	v.RegisterNative("Ljava/lang/String;", "split", "(Ljava/lang/String;I)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(splitString(strOf(self), strOf(args[0].Ref), int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		return vm.RefVal(v.NewString(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(args[0].Int()), 10))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(args[0].Long(), 10))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(F)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(float64(args[0].Float()), 'g', -1, 32))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(D)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(args[0].Double(), 'g', -1, 64))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(Z)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.RefVal(v.NewString("true")), nil
		}
		return vm.RefVal(v.NewString("false")), nil
	})
	v.RegisterNative("Ljava/lang/String;", "valueOf", "(C)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(string(rune(uint16(args[0].Int()))))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "format", "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(javaFormat(v, strOf(args[0].Ref), args[1].Ref))), nil
	})
	v.RegisterNative("Ljava/lang/String;", "format", "(Ljava/util/Locale;Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(javaFormat(v, strOf(args[1].Ref), args[2].Ref))), nil
	})

	// java.lang.StringBuilder & StringBuffer
	for _, cls := range []string{"Ljava/lang/StringBuilder;", "Ljava/lang/StringBuffer;"} {
		v.RegisterHostClass(cls, "Ljava/lang/Object;", "Ljava/lang/CharSequence;", "Ljava/lang/Appendable;")
		getSB := func(self *vm.Object) *strings.Builder {
			if sb, ok := self.Data.(*strings.Builder); ok {
				return sb
			}
			sb := &strings.Builder{}
			self.Data = sb
			return sb
		}
		v.RegisterNative(cls, "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.Data = &strings.Builder{}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.Data = &strings.Builder{}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			sb := &strings.Builder{}
			sb.WriteString(v.GoString(args[0].Ref))
			self.Data = sb
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "<init>", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			sb := &strings.Builder{}
			sb.WriteString(v.GoString(args[0].Ref))
			self.Data = sb
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "reverse", "()"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			sb := getSB(self)
			rest := sb.String()
			if len(rest) > 1 {
				// Reversing whole code points keeps Java surrogate pairs together.
				sb.Reset()
				sb.Grow(len(rest))
				for len(rest) > 0 {
					_, n := utf8.DecodeLastRuneInString(rest)
					sb.WriteString(rest[len(rest)-n:])
					rest = rest[:len(rest)-n]
				}
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "setCharAt", "(IC)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			idx := int(args[0].Int())
			ch := rune(args[1].Int() & 0xffff)
			sb := getSB(self)
			rs := []rune(sb.String())
			if idx >= 0 && idx < len(rs) {
				rs[idx] = ch
				sb.Reset()
				sb.WriteString(string(rs))
			}
			return vm.NullVal(), nil
		})
		for _, ret := range []string{cls, "Ljava/lang/Appendable;"} {
			v.RegisterNative(cls, "append", "(Ljava/lang/CharSequence;II)"+ret, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				s := "null"
				if args[0].Ref != nil {
					s = v.GoString(args[0].Ref)
				}
				start, end := int(args[1].Int()), int(args[2].Int())
				// Java indices count UTF-16 code units. Avoid allocating for ASCII.
				allASCII := true
				for i := 0; i < len(s); i++ {
					if s[i] >= 128 {
						allASCII = false
						break
					}
				}
				if allASCII && start >= 0 && end >= start && end <= len(s) {
					getSB(self).WriteString(s[start:end])
				} else {
					u := u16Of(s)
					if start < 0 || end < start || end > len(u) {
						return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "append range")
					}
					getSB(self).WriteString(string(utf16.Decode(u[start:end])))
				}
				return vm.RefVal(self), nil
			})
		}
		v.RegisterNative(cls, "append", "(Ljava/lang/String;)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				getSB(self).WriteString("null")
			} else {
				getSB(self).WriteString(v.GoString(args[0].Ref))
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(Ljava/lang/CharSequence;)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				getSB(self).WriteString("null")
			} else {
				getSB(self).WriteString(v.GoString(args[0].Ref))
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(Ljava/lang/Object;)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				getSB(self).WriteString("null")
			} else {
				getSB(self).WriteString(v.GoString(args[0].Ref))
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(I)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getSB(self).WriteString(strconv.FormatInt(int64(args[0].Int()), 10))
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(J)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getSB(self).WriteString(strconv.FormatInt(args[0].Long(), 10))
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(F)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getSB(self).WriteString(strconv.FormatFloat(float64(args[0].Float()), 'g', -1, 32))
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(D)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getSB(self).WriteString(strconv.FormatFloat(args[0].Double(), 'g', -1, 64))
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(Z)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Bool() {
				getSB(self).WriteString("true")
			} else {
				getSB(self).WriteString("false")
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "(C)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getSB(self).WriteRune(rune(uint16(args[0].Int())))
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "append", "([C)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if a := args[0].Ref; a != nil {
				u := make([]uint16, a.Len())
				for i := 0; i < a.Len(); i++ {
					u[i] = uint16(a.Ints()[i])
				}
				getSB(self).WriteString(string(utf16.Decode(u)))
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "indexOf", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(int32(strings.Index(getSB(self).String(), v.GoString(args[0].Ref)))), nil
		})
		v.RegisterNative(cls, "indexOf", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			s := getSB(self).String()
			from := int(args[1].Int())
			if from < 0 {
				from = 0
			}
			if from > len(s) {
				return vm.IntVal(-1), nil
			}
			idx := strings.Index(s[from:], v.GoString(args[0].Ref))
			if idx < 0 {
				return vm.IntVal(-1), nil
			}
			return vm.IntVal(int32(from + idx)), nil
		})
		v.RegisterNative(cls, "lastIndexOf", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(int32(strings.LastIndex(getSB(self).String(), v.GoString(args[0].Ref)))), nil
		})
		v.RegisterNative(cls, "lastIndexOf", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			s := getSB(self).String()
			sub := v.GoString(args[0].Ref)
			from := int(args[1].Int())
			if from < 0 {
				return vm.IntVal(-1), nil
			}
			end := from + len(sub)
			if end > len(s) {
				end = len(s)
			}
			return vm.IntVal(int32(strings.LastIndex(s[:end], sub))), nil
		})
		v.RegisterNative(cls, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewString(getSB(self).String())), nil
		})
		v.RegisterNative(cls, "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(int32(len(u16Of(getSB(self).String())))), nil
		})
		v.RegisterNative(cls, "setLength", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := int(args[0].Int())
			u := u16Of(getSB(self).String())
			sb := &strings.Builder{}
			if n > 0 && n < len(u) {
				sb.WriteString(string(utf16.Decode(u[:n])))
			} else if n >= len(u) {
				sb.WriteString(string(utf16.Decode(u)))
			}
			self.Data = sb
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "delete", "(II)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			st, en := int(args[0].Int()), int(args[1].Int())
			if st < 0 {
				st = 0
			}
			if en > len(u) {
				en = len(u)
			}
			if st < en {
				out := append(u[:st:st], u[en:]...)
				sb := &strings.Builder{}
				sb.WriteString(string(utf16.Decode(out)))
				self.Data = sb
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "deleteCharAt", "(I)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(u) {
				out := append(u[:idx:idx], u[idx+1:]...)
				sb := &strings.Builder{}
				sb.WriteString(string(utf16.Decode(out)))
				self.Data = sb
			}
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "charAt", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(u) {
				return vm.IntVal(int32(u[idx])), nil
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(cls, "substring", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			st := int(args[0].Int())
			if st < 0 || st > len(u) {
				return vm.RefVal(v.NewString("")), nil
			}
			return vm.RefVal(v.NewString(string(utf16.Decode(u[st:])))), nil
		})
		v.RegisterNative(cls, "substring", "(II)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			st, en := int(args[0].Int()), int(args[1].Int())
			if st < 0 || en > len(u) || st > en {
				return vm.RefVal(v.NewString("")), nil
			}
			return vm.RefVal(v.NewString(string(utf16.Decode(u[st:en])))), nil
		})
		v.RegisterNative(cls, "insert", "(ILjava/lang/String;)"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := u16Of(getSB(self).String())
			off := int(args[0].Int())
			ins := u16Of(v.GoString(args[1].Ref))
			if off < 0 {
				off = 0
			}
			if off > len(u) {
				off = len(u)
			}
			out := make([]uint16, 0, len(u)+len(ins))
			out = append(out, u[:off]...)
			out = append(out, ins...)
			out = append(out, u[off:]...)
			sb := &strings.Builder{}
			sb.WriteString(string(utf16.Decode(out)))
			self.Data = sb
			return vm.RefVal(self), nil
		})
		v.RegisterNative(cls, "indexOf", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(indexOfU16(u16Of(getSB(self).String()), u16Of(v.GoString(args[0].Ref)), 0)), nil
		})
	}

	// Boxed primitives (Number, Integer, Long, Float, Double, Boolean, Byte, Short, Character)
	v.RegisterHostClass("Ljava/lang/Number;", "Ljava/lang/Object;")
	e.registerPrimitives()

	// java.lang.Math
	v.RegisterHostClass("Ljava/lang/Math;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/Math;", "max", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Int(), args[1].Int()
		if a > b {
			return vm.IntVal(a), nil
		}
		return vm.IntVal(b), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "min", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Int(), args[1].Int()
		if a < b {
			return vm.IntVal(a), nil
		}
		return vm.IntVal(b), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "max", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Long(), args[1].Long()
		if a > b {
			return vm.LongVal(a), nil
		}
		return vm.LongVal(b), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "min", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Long(), args[1].Long()
		if a < b {
			return vm.LongVal(a), nil
		}
		return vm.LongVal(b), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "max", "(FF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(math.Max(float64(args[0].Float()), float64(args[1].Float())))), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "min", "(FF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(math.Min(float64(args[0].Float()), float64(args[1].Float())))), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "max", "(DD)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Max(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "min", "(DD)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Min(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "abs", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a := args[0].Int()
		if a < 0 {
			a = -a
		}
		return vm.IntVal(a), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "abs", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a := args[0].Long()
		if a < 0 {
			a = -a
		}
		return vm.LongVal(a), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "abs", "(F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(math.Abs(float64(args[0].Float())))), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "abs", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Abs(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "round", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Floor(float64(args[0].Float()) + 0.5))), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "round", "(D)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(math.Floor(args[0].Double() + 0.5))), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "floor", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Floor(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "ceil", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Ceil(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "pow", "(DD)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Pow(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "sqrt", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Sqrt(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "random", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(0.42), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "log", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Log(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "log10", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Log10(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "log1p", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Log1p(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "exp", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Exp(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "expm1", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Expm1(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "cbrt", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Cbrt(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "hypot", "(DD)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Hypot(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "sin", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Sin(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "cos", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Cos(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "tan", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Tan(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "asin", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Asin(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "acos", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Acos(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "atan", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Atan(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "atan2", "(DD)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Atan2(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "sinh", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Sinh(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "cosh", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Cosh(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "tanh", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Tanh(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "rint", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.RoundToEven(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "toRadians", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(args[0].Double() * math.Pi / 180.0), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "toDegrees", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(args[0].Double() * 180.0 / math.Pi), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "signum", "(D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Double()
		if x > 0 {
			return vm.DoubleVal(1), nil
		}
		if x < 0 {
			return vm.DoubleVal(-1), nil
		}
		return vm.DoubleVal(x), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "signum", "(F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Float()
		if x > 0 {
			return vm.FloatVal(1), nil
		}
		if x < 0 {
			return vm.FloatVal(-1), nil
		}
		return vm.FloatVal(x), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "floorDiv", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x, y := args[0].Long(), args[1].Long()
		if y == 0 {
			return vm.LongVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		r := x / y
		if (x^y) < 0 && r*y != x {
			r--
		}
		return vm.LongVal(r), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "floorDiv", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x, y := args[0].Int(), args[1].Int()
		if y == 0 {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		r := x / y
		if (x^y) < 0 && r*y != x {
			r--
		}
		return vm.IntVal(r), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "floorMod", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x, y := args[0].Long(), args[1].Long()
		if y == 0 {
			return vm.LongVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		r := x % y
		if (r^y) < 0 && r != 0 {
			r += y
		}
		return vm.LongVal(r), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "floorMod", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x, y := args[0].Int(), args[1].Int()
		if y == 0 {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		r := x % y
		if (r^y) < 0 && r != 0 {
			r += y
		}
		return vm.IntVal(r), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "addExact", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(args[0].Long() + args[1].Long()), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "addExact", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() + args[1].Int()), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "subtractExact", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(args[0].Long() - args[1].Long()), nil
	})
	v.RegisterNative("Ljava/lang/Math;", "multiplyExact", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(args[0].Long() * args[1].Long()), nil
	})

	// java.lang.System
	v.RegisterHostClass("Ljava/lang/System;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/System;", "currentTimeMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Now().UnixMilli()), nil
	})
	v.RegisterNative("Ljava/lang/System;", "nanoTime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Now().UnixNano()), nil
	})
	v.RegisterNative("Ljava/lang/System;", "identityHashCode", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(args[0].Ref.ID)), nil
	})
	v.RegisterNative("Ljava/lang/System;", "arraycopy", "(Ljava/lang/Object;ILjava/lang/Object;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src, sPos, dst, dPos, length := args[0].Ref, int(args[1].Int()), args[2].Ref, int(args[3].Int()), int(args[4].Int())
		if src == nil || dst == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "System.arraycopy null")
		}
		if length <= 0 {
			return vm.NullVal(), nil
		}
		if src.Bytes() != nil && dst.Bytes() != nil {
			if sPos < 0 || dPos < 0 || sPos+length > len(src.Bytes()) || dPos+length > len(dst.Bytes()) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("arraycopy byte src[%d..%d/%d] -> dst[%d..%d/%d]", sPos, sPos+length, len(src.Bytes()), dPos, dPos+length, len(dst.Bytes())))
			}
			copy(dst.Bytes()[dPos:dPos+length], src.Bytes()[sPos:sPos+length])
		} else if src.Ints() != nil && dst.Ints() != nil {
			if sPos < 0 || dPos < 0 || sPos+length > len(src.Ints()) || dPos+length > len(dst.Ints()) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("arraycopy int src[%d..%d/%d] -> dst[%d..%d/%d]", sPos, sPos+length, len(src.Ints()), dPos, dPos+length, len(dst.Ints())))
			}
			copy(dst.Ints()[dPos:dPos+length], src.Ints()[sPos:sPos+length])
		} else if src.Refs() != nil && dst.Refs() != nil {
			if sPos < 0 || dPos < 0 || sPos+length > len(src.Refs()) || dPos+length > len(dst.Refs()) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("arraycopy ref src[%d..%d/%d] -> dst[%d..%d/%d]", sPos, sPos+length, len(src.Refs()), dPos, dPos+length, len(dst.Refs())))
			}
			copy(dst.Refs()[dPos:dPos+length], src.Refs()[sPos:sPos+length])
		}
		return vm.NullVal(), nil
	})
	sysProps := map[string]string{}
	propsObj := v.NewObjectWithData("Ljava/util/Properties;", &javaMap{})
	v.RegisterNative("Ljava/lang/System;", "getProperties", "()Ljava/util/Properties;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := propsObj.Data.(*javaMap)
		if m != nil {
			for k, val := range sysProps {
				m.put(v, v.NewString(k), v.NewString(val))
			}
		}
		return vm.RefVal(propsObj), nil
	})
	v.RegisterNative("Ljava/lang/System;", "setProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k, val := v.GoString(args[0].Ref), v.GoString(args[1].Ref)
		prev, had := sysProps[k]
		sysProps[k] = val
		if !had {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(prev)), nil
	})
	v.RegisterNative("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if val, ok := sysProps[k]; ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		switch k {
		case "http.agent":
			d := e.HW.GetConfig().Device
			return vm.RefVal(v.NewString(fmt.Sprintf("Dalvik/2.1.0 (Linux; U; Android %s; %s Build/%s)", d.AndroidVersion, d.Model, d.BuildID))), nil
		case "java.vm.name":
			return vm.RefVal(v.NewString("Dalvik")), nil
		case "java.runtime.name":
			return vm.RefVal(v.NewString("Android Runtime")), nil
		case "java.vm.version":
			return vm.RefVal(v.NewString("2.1.0")), nil
		case "java.vm.vendor":
			return vm.RefVal(v.NewString("The Android Project")), nil
		case "java.version":
			return vm.RefVal(v.NewString("0")), nil
		case "java.specification.version":
			return vm.RefVal(v.NewString("0.9")), nil
		case "os.name":
			return vm.RefVal(v.NewString("Linux")), nil
		case "os.arch":
			return vm.RefVal(v.NewString("aarch64")), nil
		case "os.version":
			return vm.RefVal(v.NewString("6.1.75-android14-11-g7f3a2b1c")), nil
		case "line.separator":
			return vm.RefVal(v.NewString("\n")), nil
		case "file.separator":
			return vm.RefVal(v.NewString("/")), nil
		case "path.separator":
			return vm.RefVal(v.NewString(":")), nil
		case "file.encoding":
			return vm.RefVal(v.NewString("UTF-8")), nil
		case "user.language":
			return vm.RefVal(v.NewString("en")), nil
		case "user.region", "user.country":
			return vm.RefVal(v.NewString("US")), nil
		case "user.dir":
			return vm.RefVal(v.NewString("/")), nil
		case "java.io.tmpdir":
			return vm.RefVal(v.NewString(e.VFS.DataDir + "/cache")), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, _ := v.CallStatic("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", args[0])
		if res.Ref == nil {
			return args[1], nil
		}
		return res, nil
	})
	v.RegisterNative("Ljava/lang/System;", "gc", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "loadLibrary", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lib := v.GoString(args[0].Ref)
		v.Log("[jni] System.loadLibrary(%q)", lib)
		if e.LoadNativeLibrary != nil {
			if err := e.LoadNativeLibrary(lib); err != nil {
				v.Log("[jni] loadLibrary(%q) err: %v", lib, err)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "load", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		v.Log("[jni] System.load(%q)", p)
		if e.LoadNativeLibrary != nil {
			if err := e.LoadNativeLibrary(p); err != nil {
				v.Log("[jni] load(%q) err: %v", p, err)
			}
		}
		return vm.NullVal(), nil
	})
	// System.out / System.err
	outStream := v.NewObject("Ljava/io/PrintStream;")
	v.RegisterStaticField("Ljava/lang/System;", "out", "Ljava/io/PrintStream;", vm.RefVal(outStream))
	v.RegisterStaticField("Ljava/lang/System;", "err", "Ljava/io/PrintStream;", vm.RefVal(outStream))

	// java.lang.Runtime
	v.RegisterHostClass("Ljava/lang/Runtime;", "Ljava/lang/Object;")
	rtObj := v.NewObject("Ljava/lang/Runtime;")
	v.RegisterNative("Ljava/lang/Runtime;", "getRuntime", "()Ljava/lang/Runtime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(rtObj), nil
	})
	v.RegisterNative("Ljava/lang/Runtime;", "availableProcessors", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(4), nil
	})
	v.RegisterNative("Ljava/lang/Runtime;", "maxMemory", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(512 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/lang/Runtime;", "totalMemory", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(64 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/lang/Runtime;", "freeMemory", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(48 * 1024 * 1024), nil
	})

	// java.lang.Thread (cooperative queue execution so Wasm never deadlocks!)
	v.RegisterHostClass("Ljava/lang/Thread;", "Ljava/lang/Object;", "Ljava/lang/Runnable;")
	mainThread := v.NewObject("Ljava/lang/Thread;")
	mainThread.SetField("name", vm.RefVal(v.NewString("main")))
	mainThread.SetField("_alive", vm.BoolVal(true))
	mainThread.SetField("_started", vm.BoolVal(true))
	v.RegisterNative("Ljava/lang/Thread;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "<init>", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("target", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "<init>", "(Ljava/lang/Runnable;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("target", args[0])
		self.SetField("name", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("name", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "run", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if target := self.GetField("target").Ref; target != nil {
			return v.CallVirtual(target, "run", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		th := self
		th.SetField("_started", vm.BoolVal(true))
		th.SetField("_alive", vm.BoolVal(true))
		runThread := func() {
			prev := e.ActiveThread
			e.setActiveThread(th)
			defer func() {
				e.setActiveThread(prev)
				th.SetField("_alive", vm.BoolVal(false))
				v.NotifyMonitor(th, true)
			}()
			_, exc := v.CallVirtual(th, "run", "()V")
			if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
				v.Log("[thread-exc] %s: %s", th.Class.Descriptor, v.FormatException(exc))
			}
		}
		if !v.SpawnThread(runThread) {
			v.PostBg(0, runThread)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "currentThread", "()Ljava/lang/Thread;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ActiveThread != nil {
			return vm.RefVal(e.ActiveThread), nil
		}
		e.MainThread = mainThread
		return vm.RefVal(mainThread), nil
	})
	e.MainThread = mainThread
	var uncaughtHandler *vm.Object
	v.RegisterNative("Ljava/lang/Thread;", "getDefaultUncaughtExceptionHandler", "()Ljava/lang/Thread$UncaughtExceptionHandler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(uncaughtHandler), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "setDefaultUncaughtExceptionHandler", "(Ljava/lang/Thread$UncaughtExceptionHandler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		uncaughtHandler = args[0].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("name").Ref
		if n == nil {
			return vm.RefVal(v.NewString("Thread")), nil
		}
		return vm.RefVal(n), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getId", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(self.ID)), nil
	})
	sleepCount := 0
	sleepInterruptCount := 0
	v.RegisterNative("Ljava/lang/Thread;", "sleep", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms := args[0].Long()
		if v.HasGIL() && e.ActiveThread != nil && e.ActiveThread != e.MainThread {
			if v.SleepGIL(ms) {
				return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
			}
			return vm.NullVal(), nil
		}
		sleepCount++
		// Break out of infinite background polling / watchdog loops cleanly
		if ms >= 1000 || sleepCount > 6 {
			sleepCount = 0
			sleepInterruptCount++
			if sleepInterruptCount > 4 {
				sleepInterruptCount = 0
				return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "cooperative sleep yield")
			}
			return vm.NullVal(), v.NewThrowable("Ljava/lang/InterruptedException;", "cooperative sleep yield")
		}
		// A sleeping Java main thread cannot dispatch its Looper.
		v.DrainBackgroundQueue()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "isAlive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_alive"), nil
	})
	v.RegisterHostClass("Ljava/lang/StackTraceElement;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/StackTraceElement;", "getClassName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if s := self.GetField("declaringClass").Ref; s != nil {
				return vm.RefVal(s), nil
			}
		}
		return vm.RefVal(v.NewString("android.app.ActivityThread")), nil
	})
	v.RegisterNative("Ljava/lang/StackTraceElement;", "getMethodName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if s := self.GetField("methodName").Ref; s != nil {
				return vm.RefVal(s), nil
			}
		}
		return vm.RefVal(v.NewString("main")), nil
	})
	v.RegisterNative("Ljava/lang/StackTraceElement;", "getFileName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if s := self.GetField("fileName").Ref; s != nil {
				return vm.RefVal(s), nil
			}
		}
		return vm.RefVal(v.NewString("ActivityThread.java")), nil
	})
	v.RegisterNative("Ljava/lang/StackTraceElement;", "getLineNumber", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			return self.GetField("lineNumber"), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/lang/StackTraceElement;", "isNativeMethod", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/StackTraceElement;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("android.app.ActivityThread.main(ActivityThread.java:1)")), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getStackTrace", "()[Ljava/lang/StackTraceElement;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Ljava/lang/StackTraceElement;", 0)), nil
	})
	joinFn := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil || !self.GetField("_alive").Bool() {
			return vm.NullVal(), nil
		}
		var ms int64
		if len(args) > 0 {
			ms = args[0].Long()
		}
		if v.HasGIL() {
			if v.WaitMonitor(self, ms) {
				return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
			}
		}
		return vm.NullVal(), nil
	}
	for _, desc := range []string{"()V", "(J)V", "(JI)V"} {
		v.RegisterNative("Ljava/lang/Thread;", "join", desc, joinFn)
	}
	v.RegisterNative("Ljava/lang/Thread;", "getContextClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if cl := self.GetField("contextClassLoader").Ref; cl != nil {
				return vm.RefVal(cl), nil
			}
		}
		return v.CallStatic("Ljava/lang/ClassLoader;", "getSystemClassLoader", "()Ljava/lang/ClassLoader;")
	})
	v.RegisterNative("Ljava/lang/Thread;", "setContextClassLoader", "(Ljava/lang/ClassLoader;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 {
			self.SetField("contextClassLoader", args[0])
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setDaemon", "setName", "setPriority", "interrupt", "isInterrupted", "interrupted"} {
		v.RegisterNative("Ljava/lang/Thread;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// java.util.concurrent.locks.LockSupport (real per-thread permit park/unpark under VM GIL)
	v.RegisterHostClass("Lwasmany/internal/ParkYield;", "Ljava/lang/Error;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/LockSupport;", "Ljava/lang/Object;")
	var parkMu sync.Mutex
	parkPermits := make(map[*vm.Object]bool)
	curThreadObj := func() *vm.Object {
		if e.ActiveThread != nil {
			return e.ActiveThread
		}
		return mainThread
	}
	parkYieldCount := 0
	doPark := func(v *vm.VM, timeoutMs int64) (vm.Val, *vm.Object) {
		if v.HasGIL() {
			th := curThreadObj()
			parkMu.Lock()
			if parkPermits[th] {
				delete(parkPermits, th)
				parkMu.Unlock()
				return vm.NullVal(), nil
			}
			parkMu.Unlock()
			waitMs := timeoutMs
			if waitMs <= 0 {
				// Avoid permanent deadlock if an unpark came from a host/unemulated event; allow periodic re-check
				waitMs = 50
			} else if waitMs > 5000 {
				waitMs = 5000
			}
			if v.WaitMonitor(th, waitMs) {
				return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
			}
			parkMu.Lock()
			delete(parkPermits, th)
			parkMu.Unlock()
			return vm.NullVal(), nil
		}
		parkYieldCount++
		if parkYieldCount > 2 {
			parkYieldCount = 0
			return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "cooperative park yield")
		}
		return vm.NullVal(), nil
	}
	parkFn := func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return doPark(v, 0)
	}
	for _, desc := range []string{"()V", "(Ljava/lang/Object;)V"} {
		v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "park", desc, parkFn)
	}
	parkNanosFn := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ns int64
		if len(args) > 0 {
			ns = args[len(args)-1].Long()
		}
		if ns <= 0 {
			return vm.NullVal(), nil
		}
		var ms int64
		if ns > math.MaxInt64-999_999 {
			ms = 5000
		} else {
			ms = (ns + 999_999) / 1_000_000
		}
		return doPark(v, ms)
	}
	for _, desc := range []string{"(J)V", "(Ljava/lang/Object;J)V"} {
		v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "parkNanos", desc, parkNanosFn)
	}
	parkUntilFn := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var deadline int64
		if len(args) > 0 {
			deadline = args[len(args)-1].Long()
		}
		ms := deadline - time.Now().UnixMilli()
		if ms <= 0 {
			return vm.NullVal(), nil
		}
		return doPark(v, ms)
	}
	for _, desc := range []string{"(J)V", "(Ljava/lang/Object;J)V"} {
		v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "parkUntil", desc, parkUntilFn)
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "park", "(ZJ)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		isAbs := args[0].Bool()
		t := args[1].Long()
		if isAbs {
			ms := t - time.Now().UnixMilli()
			if ms <= 0 {
				return vm.NullVal(), nil
			}
			return doPark(v, ms)
		}
		if t == 0 {
			return doPark(v, 0)
		}
		if t < 0 {
			return vm.NullVal(), nil
		}
		var ms int64
		if t > math.MaxInt64-999_999 {
			ms = 5000
		} else {
			ms = (t + 999_999) / 1_000_000
		}
		return doPark(v, ms)
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "unpark", "(Ljava/lang/Object;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			th := args[0].Ref
			parkMu.Lock()
			parkPermits[th] = true
			parkMu.Unlock()
			v.NotifyMonitor(th, true)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "unpark", "(Ljava/lang/Thread;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			th := args[0].Ref
			parkMu.Lock()
			parkPermits[th] = true
			parkMu.Unlock()
			v.NotifyMonitor(th, true)
		}
		return vm.NullVal(), nil
	})

	// java.lang.ThreadLocal (per-thread map keyed by active Thread object)
	v.RegisterHostClass("Ljava/lang/ThreadLocal;", "Ljava/lang/Object;")
	getTLMap := func(self *vm.Object) map[*vm.Object]vm.Val {
		if m, ok := self.Data.(map[*vm.Object]vm.Val); ok && m != nil {
			return m
		}
		m := make(map[*vm.Object]vm.Val)
		self.Data = m
		return m
	}
	v.RegisterNative("Ljava/lang/ThreadLocal;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[*vm.Object]vm.Val)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/ThreadLocal;", "get", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		th := curThreadObj()
		m := getTLMap(self)
		if val, ok := m[th]; ok {
			return val, nil
		}
		val, exc := v.CallVirtual(self, "initialValue", "()Ljava/lang/Object;")
		if exc != nil {
			return vm.NullVal(), exc
		}
		getTLMap(self)[th] = val
		return val, nil
	})
	v.RegisterNative("Ljava/lang/ThreadLocal;", "set", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getTLMap(self)[curThreadObj()] = args[0]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/ThreadLocal;", "remove", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getTLMap(self), curThreadObj())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/ThreadLocal;", "initialValue", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if sup := self.GetField("_supplier").Ref; sup != nil {
			return v.CallVirtual(sup, "get", "()Ljava/lang/Object;")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/ThreadLocal;", "withInitial", "(Ljava/util/function/Supplier;)Ljava/lang/ThreadLocal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tl := v.NewObject("Ljava/lang/ThreadLocal;")
		tl.SetField("_supplier", args[0])
		return vm.RefVal(tl), nil
	})

	// java.util.concurrent.atomic.AtomicReferenceFieldUpdater
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "newUpdater", "(Ljava/lang/Class;Ljava/lang/Class;Ljava/lang/String;)Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[2].Ref)
		if args[0].Ref != nil {
			if cls, ok := args[0].Ref.Data.(*vm.Class); ok && cls != nil {
				name = v.ResolveInstanceFieldKey(cls.Descriptor, name)
			}
		}
		u := v.NewObjectWithData("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", name)
		return vm.RefVal(u), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return args[0].Ref.GetField(fn), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "set", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "lazySet", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "compareAndSet", "(Ljava/lang/Object;Ljava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		cur := args[0].Ref.GetField(fn)
		if cur.Ref == args[1].Ref {
			args[0].Ref.SetField(fn, args[2])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;", "getAndSet", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		prev := args[0].Ref.GetField(fn)
		args[0].Ref.SetField(fn, args[1])
		return prev, nil
	})

	// java.util.concurrent.atomic.AtomicLongFieldUpdater & AtomicIntegerFieldUpdater
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "newUpdater", "(Ljava/lang/Class;Ljava/lang/String;)Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[1].Ref)
		if args[0].Ref != nil {
			if cls, ok := args[0].Ref.Data.(*vm.Class); ok && cls != nil {
				name = v.ResolveInstanceFieldKey(cls.Descriptor, name)
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", name)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "get", "(Ljava/lang/Object;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		return vm.LongVal(args[0].Ref.GetField(fn).Long()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "set", "(Ljava/lang/Object;J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "compareAndSet", "(Ljava/lang/Object;JJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil && args[0].Ref.GetField(fn).Long() == args[1].Long() {
			args[0].Ref.SetField(fn, args[2])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "addAndGet", "(Ljava/lang/Object;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Long() + args[1].Long()
		args[0].Ref.SetField(fn, vm.LongVal(nv))
		return vm.LongVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "getAndAdd", "(Ljava/lang/Object;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Long()
		args[0].Ref.SetField(fn, vm.LongVal(old+args[1].Long()))
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "incrementAndGet", "(Ljava/lang/Object;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Long() + 1
		args[0].Ref.SetField(fn, vm.LongVal(nv))
		return vm.LongVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "getAndIncrement", "(Ljava/lang/Object;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Long()
		args[0].Ref.SetField(fn, vm.LongVal(old+1))
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "decrementAndGet", "(Ljava/lang/Object;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Long() - 1
		args[0].Ref.SetField(fn, vm.LongVal(nv))
		return vm.LongVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "getAndDecrement", "(Ljava/lang/Object;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Long()
		args[0].Ref.SetField(fn, vm.LongVal(old-1))
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "getAndSet", "(Ljava/lang/Object;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Long()
		args[0].Ref.SetField(fn, args[1])
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;", "lazySet", "(Ljava/lang/Object;J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "newUpdater", "(Ljava/lang/Class;Ljava/lang/String;)Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[1].Ref)
		if args[0].Ref != nil {
			if cls, ok := args[0].Ref.Data.(*vm.Class); ok && cls != nil {
				name = v.ResolveInstanceFieldKey(cls.Descriptor, name)
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", name)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "get", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(args[0].Ref.GetField(fn).Int()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "set", "(Ljava/lang/Object;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "lazySet", "(Ljava/lang/Object;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil {
			args[0].Ref.SetField(fn, args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "compareAndSet", "(Ljava/lang/Object;II)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref != nil && args[0].Ref.GetField(fn).Int() == args[1].Int() {
			args[0].Ref.SetField(fn, args[2])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "incrementAndGet", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() + 1
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "getAndIncrement", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Int()
		args[0].Ref.SetField(fn, vm.IntVal(old+1))
		return vm.IntVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "decrementAndGet", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() - 1
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "addAndGet", "(Ljava/lang/Object;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() + args[1].Int()
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "getAndSet", "(Ljava/lang/Object;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Int()
		args[0].Ref.SetField(fn, args[1])
		return vm.IntVal(old), nil
	})

	// java.util.concurrent.atomic.AtomicReferenceArray
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			n = 0
		}
		self.Data = make([]*vm.Object, n)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "<init>", "([Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := args[0].Ref
		if src == nil {
			self.Data = []*vm.Object{}
			return vm.NullVal(), nil
		}
		cp := make([]*vm.Object, src.Len())
		copy(cp, src.Refs())
		self.Data = cp
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		return vm.IntVal(int32(len(arr))), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "get", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(arr) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "AtomicReferenceArray.get")
		}
		return vm.RefVal(arr[idx]), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "set", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(arr) {
			arr[idx] = args[1].Ref
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "lazySet", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(arr) {
			arr[idx] = args[1].Ref
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "compareAndSet", "(ILjava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(arr) && arr[idx] == args[1].Ref {
			arr[idx] = args[2].Ref
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReferenceArray;", "getAndSet", "(ILjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, _ := self.Data.([]*vm.Object)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(arr) {
			return vm.NullVal(), nil
		}
		old := arr[idx]
		arr[idx] = args[1].Ref
		return vm.RefVal(old), nil
	})

	// java.lang.Throwable.setStackTrace
	v.RegisterNative("Ljava/lang/Throwable;", "setStackTrace", "([Ljava/lang/StackTraceElement;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// java.time.Instant
	v.RegisterHostClass("Ljava/time/Instant;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/time/Instant;", "ofEpochMilli", "(J)Ljava/time/Instant;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/time/Instant;", time.UnixMilli(args[0].Long()).UTC())), nil
	})
	v.RegisterNative("Ljava/time/Instant;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(extractJavaTimeInstant(self).Format(time.RFC3339Nano))), nil
	})

	// java.lang.Enum
	v.RegisterHostClass("Ljava/lang/Enum;", "Ljava/lang/Object;", "Ljava/lang/Comparable;")
	v.RegisterNative("Ljava/lang/Enum;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("name", args[0])
		self.SetField("ordinal", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "name", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("name"), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("name"), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "ordinal", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("ordinal"), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "compareTo", "(Ljava/lang/Enum;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "Enum.compareTo null")
		}
		return vm.IntVal(self.GetField("ordinal").Int() - args[0].Ref.GetField("ordinal").Int()), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "compareTo", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "Enum.compareTo null")
		}
		return vm.IntVal(self.GetField("ordinal").Int() - args[0].Ref.GetField("ordinal").Int()), nil
	})
	v.RegisterNative("Ljava/lang/Enum;", "valueOf", "(Ljava/lang/Class;Ljava/lang/String;)Ljava/lang/Enum;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if cls, ok := args[0].Ref.Data.(*vm.Class); ok {
				if exc := v.EnsureInit(cls); exc != nil {
					return vm.NullVal(), exc
				}
				return v.GetStaticField(cls.Descriptor, v.GoString(args[1].Ref)), nil
			}
		}
		return vm.NullVal(), nil
	})

	// Reference / WeakReference / SoftReference / PhantomReference / ReferenceQueue
	v.RegisterHostClass("Ljava/lang/ref/ReferenceQueue;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "poll", "()Ljava/lang/ref/Reference;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return queueFor(self).poll(), nil })
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "remove", "()Ljava/lang/ref/Reference;", removeReference)
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "remove", "(J)Ljava/lang/ref/Reference;", removeReference)
	v.RegisterHostClass("Ljava/lang/ref/Reference;", "Ljava/lang/Object;")
	for _, rcls := range []string{"Ljava/lang/ref/WeakReference;", "Ljava/lang/ref/SoftReference;", "Ljava/lang/ref/PhantomReference;"} {
		v.RegisterHostClass(rcls, "Ljava/lang/ref/Reference;")
	}
	for _, rcls := range []string{"Ljava/lang/ref/Reference;", "Ljava/lang/ref/WeakReference;", "Ljava/lang/ref/SoftReference;", "Ljava/lang/ref/PhantomReference;"} {
		v.RegisterNative(rcls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) > 0 {
				if len(args) > 1 {
					self.SetField("_queue", args[1])
				}
				self.SetField("referent", args[0])
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(rcls, "get", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("referent"), nil
		})
		v.RegisterNative(rcls, "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("referent", vm.NullVal())
			return vm.NullVal(), nil
		})
		v.RegisterNative(rcls, "enqueue", "()Z", enqueueReference)
		v.RegisterNative(rcls, "isEnqueued", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("_enqueued"), nil
		})
	}

	// Throwable & common Exception hierarchy
	excClasses := [][2]string{
		{"Ljava/lang/Throwable;", "Ljava/lang/Object;"},
		{"Ljava/lang/Error;", "Ljava/lang/Throwable;"},
		{"Ljava/lang/Exception;", "Ljava/lang/Throwable;"},
		{"Ljava/lang/RuntimeException;", "Ljava/lang/Exception;"},
		{"Ljava/lang/NullPointerException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/IllegalArgumentException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/IllegalStateException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/ClassCastException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/NumberFormatException;", "Ljava/lang/IllegalArgumentException;"},
		{"Ljava/security/GeneralSecurityException;", "Ljava/lang/Exception;"},
		{"Ljava/security/KeyException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljava/security/InvalidKeyException;", "Ljava/security/KeyException;"},
		{"Ljava/security/KeyStoreException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljava/security/NoSuchAlgorithmException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljavax/crypto/BadPaddingException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljavax/crypto/IllegalBlockSizeException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljava/lang/IndexOutOfBoundsException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/ArrayIndexOutOfBoundsException;", "Ljava/lang/IndexOutOfBoundsException;"},
		{"Ljava/lang/StringIndexOutOfBoundsException;", "Ljava/lang/IndexOutOfBoundsException;"},
		{"Ljava/lang/UnsupportedOperationException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/ArithmeticException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/SecurityException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/ReflectiveOperationException;", "Ljava/lang/Exception;"},
		{"Ljava/lang/ClassNotFoundException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/lang/NoSuchMethodException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/lang/NoSuchFieldException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/lang/IllegalAccessException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/lang/InstantiationException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/lang/InterruptedException;", "Ljava/lang/Exception;"},
		{"Ljava/lang/reflect/InvocationTargetException;", "Ljava/lang/ReflectiveOperationException;"},
		{"Ljava/io/IOException;", "Ljava/lang/Exception;"},
		{"Ljava/io/FileNotFoundException;", "Ljava/io/IOException;"},
		{"Ljava/io/UnsupportedEncodingException;", "Ljava/io/IOException;"},
		{"Ljava/io/EOFException;", "Ljava/io/IOException;"},
		{"Ljava/io/InterruptedIOException;", "Ljava/io/IOException;"},
		{"Ljava/net/SocketException;", "Ljava/io/IOException;"},
		{"Ljava/net/SocketTimeoutException;", "Ljava/io/InterruptedIOException;"},
		{"Ljava/net/UnknownHostException;", "Ljava/io/IOException;"},
		{"Ljavax/net/ssl/SSLException;", "Ljava/io/IOException;"},
		{"Ljava/util/concurrent/CancellationException;", "Ljava/lang/IllegalStateException;"},
		{"Ljava/util/concurrent/ExecutionException;", "Ljava/lang/Exception;"},
		{"Ljava/util/concurrent/TimeoutException;", "Ljava/lang/Exception;"},
		{"Ljava/util/NoSuchElementException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/util/ConcurrentModificationException;", "Ljava/lang/RuntimeException;"},
		{"Ljava/lang/AssertionError;", "Ljava/lang/Error;"},
		{"Ljava/lang/LinkageError;", "Ljava/lang/Error;"},
		{"Ljava/lang/NoClassDefFoundError;", "Ljava/lang/LinkageError;"},
		{"Ljava/lang/ExceptionInInitializerError;", "Ljava/lang/LinkageError;"},
		{"Ljava/lang/UnsatisfiedLinkError;", "Ljava/lang/LinkageError;"},
		{"Ljava/lang/NoSuchMethodError;", "Ljava/lang/LinkageError;"},
		{"Ljava/lang/OutOfMemoryError;", "Ljava/lang/Error;"},
		{"Lorg/json/JSONException;", "Ljava/lang/Exception;"},
		{"Landroid/database/SQLException;", "Ljava/lang/RuntimeException;"},
		{"Landroid/database/sqlite/SQLiteException;", "Landroid/database/SQLException;"},
	}
	for _, ec := range excClasses {
		v.RegisterHostClass(ec[0], ec[1])
	}
	// Constructors are declared on the concrete class, never inherited by
	// Class.getConstructor. These platform classes expose all four overloads.
	for _, class := range []string{
		"Ljava/lang/Throwable;", "Ljava/lang/Exception;", "Ljava/lang/RuntimeException;",
		"Ljava/lang/IllegalArgumentException;", "Ljava/lang/IllegalStateException;",
		"Ljava/lang/UnsupportedOperationException;", "Ljava/lang/SecurityException;",
		"Ljava/lang/Error;", "Ljava/io/IOException;",
	} {
		v.RegisterNative(class, "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
		v.RegisterNative(class, "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("detailMessage", args[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative(class, "<init>", "(Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("cause", args[0])
			if args[0].Ref != nil {
				self.SetField("detailMessage", vm.RefVal(v.NewString(v.GoString(args[0].Ref))))
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(class, "<init>", "(Ljava/lang/String;Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("detailMessage", args[0])
			self.SetField("cause", args[1])
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/lang/Throwable;", "getMessage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("detailMessage"), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "getLocalizedMessage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("detailMessage"), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "getCause", "()Ljava/lang/Throwable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("cause"), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := vm.DescriptorToClassName(self.Class.Descriptor)
		msg := v.GoString(self.GetField("detailMessage").Ref)
		if msg != "" {
			return vm.RefVal(v.NewString(name + ": " + msg)), nil
		}
		return vm.RefVal(v.NewString(name)), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "printStackTrace", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		formatted := v.FormatException(self)
		v.Log("[stacktrace] %s", formatted)
		if len(args) > 0 && args[0].Ref != nil {
			_, _ = v.CallVirtual(args[0].Ref, "println", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(formatted)))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "getStackTrace", "()[Ljava/lang/StackTraceElement;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/StackTraceElement;", 1)
		ste := v.NewObject("Ljava/lang/StackTraceElement;")
		ste.SetField("declaringClass", vm.RefVal(v.NewString("android.app.ActivityThread")))
		ste.SetField("methodName", vm.RefVal(v.NewString("main")))
		ste.SetField("fileName", vm.RefVal(v.NewString("ActivityThread.java")))
		ste.SetField("lineNumber", vm.IntVal(1))
		arr.Refs()[0] = ste
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "fillInStackTrace", "()Ljava/lang/Throwable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})

	// java.lang.Class + java.lang.reflect.{Field, Method, Constructor, Array, Modifier}
	e.registerReflection()
}

func (e *Env) registerPrimitives() {
	v := e.VM
	// Integer
	v.RegisterHostClass("Ljava/lang/Integer;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterNative("Ljava/lang/Integer;", "compareTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := vm.UnboxValue("I", self).Int(), vm.UnboxValue("I", args[0].Ref).Int()
		if a < b {
			return vm.IntVal(-1), nil
		} else if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterStaticField("Ljava/lang/Integer;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("I"))))
	v.RegisterStaticField("Ljava/lang/Integer;", "MAX_VALUE", "I", vm.IntVal(math.MaxInt32))
	v.RegisterStaticField("Ljava/lang/Integer;", "MIN_VALUE", "I", vm.IntVal(math.MinInt32))
	v.RegisterNative("Ljava/lang/Integer;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("value", args[0])
		self.Data = int64(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "valueOf", "(I)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "I", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(n)))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "getInteger", "(Ljava/lang/String;)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := v.CallStatic("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", args[0])
		if exc != nil || res.Ref == nil {
			return vm.NullVal(), nil
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(res.Ref)), 10, 32); err == nil {
			return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(n)))), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "getInteger", "(Ljava/lang/String;I)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := v.CallStatic("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", args[0])
		if exc == nil && res.Ref != nil {
			if n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(res.Ref)), 10, 32); err == nil {
				return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(n)))), nil
			}
		}
		return vm.RefVal(vm.BoxValue(v, "I", args[1])), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "getInteger", "(Ljava/lang/String;Ljava/lang/Integer;)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := v.CallStatic("Ljava/lang/System;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", args[0])
		if exc == nil && res.Ref != nil {
			if n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(res.Ref)), 10, 32); err == nil {
				return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(n)))), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "parseInt", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "parseInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), int(args[1].Int()), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(args[0].Int()), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "(II)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		radix := int(args[1].Int())
		if radix < 2 || radix > 36 {
			radix = 10
		}
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(args[0].Int()), radix))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toHexString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 16))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(vm.UnboxValue("I", self).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(vm.UnboxValue("I", self).Int()), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Integer;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("I", self).Int() == vm.UnboxValue("I", args[0].Ref).Int()), nil
	})
	v.RegisterHostClass("Ljava/lang/Class;", "Ljava/lang/Object;", "Ljava/lang/reflect/Type;", "Ljava/lang/reflect/GenericDeclaration;", "Ljava/lang/reflect/AnnotatedElement;", "Ljava/io/Serializable;")
	v.RegisterNative("Ljava/lang/Integer;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(vm.UnboxValue("I", self).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "hashCode", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/lang/Long;", "hashCode", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(args[0].Long())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "hashCode", "(Z)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.IntVal(1231), nil
		}
		return vm.IntVal(1237), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "hashCode", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "hashCode", "(D)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := math.Float64bits(args[0].Double())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterHostClass("Landroid/os/FileObserver;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/FileObserver;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/FileObserver;", "startWatching", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/FileObserver;", "stopWatching", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "numberOfLeadingZeros", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.LeadingZeros32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "numberOfTrailingZeros", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.TrailingZeros32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "bitCount", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.OnesCount32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "highestOneBit", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint32(args[0].Int())
		if x == 0 {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(uint32(1) << (31 - bits.LeadingZeros32(x)))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "lowestOneBit", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Int()
		return vm.IntVal(x & -x), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "rotateLeft", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.RotateLeft32(uint32(args[0].Int()), int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "rotateRight", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.RotateLeft32(uint32(args[0].Int()), -int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "reverseBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.ReverseBytes32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "reverse", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.Reverse32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "compare", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Int(), args[1].Int()
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "compareUnsigned", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := uint32(args[0].Int()), uint32(args[1].Int())
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "signum", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Int()
		if x < 0 {
			return vm.IntVal(-1), nil
		}
		if x > 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toBinaryString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 2))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toUnsignedString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 10))), nil
	})

	// Long
	v.RegisterHostClass("Ljava/lang/Long;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterNative("Ljava/lang/Long;", "compareTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := vm.UnboxValue("J", self).Long(), vm.UnboxValue("J", args[0].Ref).Long()
		if a < b {
			return vm.IntVal(-1), nil
		} else if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterStaticField("Ljava/lang/Long;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("J"))))
	v.RegisterStaticField("Ljava/lang/Long;", "MAX_VALUE", "J", vm.LongVal(math.MaxInt64))
	v.RegisterStaticField("Ljava/lang/Long;", "MIN_VALUE", "J", vm.LongVal(math.MinInt64))
	v.RegisterNative("Ljava/lang/Long;", "<init>", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("value", args[0])
		self.Data = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "valueOf", "(J)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "J", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "getLong", "(Ljava/lang/String;J)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "J", args[1])), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.RefVal(vm.BoxValue(v, "J", vm.LongVal(n))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "parseLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "parseLong", "(Ljava/lang/String;I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), int(args[1].Int()), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toHexString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(args[0].Long()), 16))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(args[0].Long(), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(vm.UnboxValue("J", self).Long()), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(vm.UnboxValue("J", self).Long())), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("J", self).Long())), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(vm.UnboxValue("J", self).Long(), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Long;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("J", self).Long() == vm.UnboxValue("J", args[0].Ref).Long()), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(vm.UnboxValue("J", self).Long())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "numberOfLeadingZeros", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.LeadingZeros64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "numberOfTrailingZeros", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.TrailingZeros64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "bitCount", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.OnesCount64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "highestOneBit", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(args[0].Long())
		if x == 0 {
			return vm.LongVal(0), nil
		}
		return vm.LongVal(int64(uint64(1) << (63 - bits.LeadingZeros64(x)))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "lowestOneBit", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Long()
		return vm.LongVal(x & -x), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "rotateLeft", "(JI)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.RotateLeft64(uint64(args[0].Long()), int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "rotateRight", "(JI)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.RotateLeft64(uint64(args[0].Long()), -int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "reverseBytes", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.ReverseBytes64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "reverse", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.Reverse64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "compare", "(JJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Long(), args[1].Long()
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "compareUnsigned", "(JJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := uint64(args[0].Long()), uint64(args[1].Long())
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "signum", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Long()
		if x < 0 {
			return vm.IntVal(-1), nil
		}
		if x > 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toBinaryString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(args[0].Long()), 2))), nil
	})

	// Float & Double
	v.RegisterHostClass("Ljava/lang/Float;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Float;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("F"))))
	v.RegisterNative("Ljava/lang/Float;", "valueOf", "(F)Ljava/lang/Float;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "F", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "parseFloat", "(Ljava/lang/String;)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v.GoString(args[0].Ref)), 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.FloatVal(float32(f)), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("F", self), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("F", self).Float())), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(float64(vm.UnboxValue("F", self).Float()), 'g', -1, 32))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "toString", "(F)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(float64(args[0].Float()), 'g', -1, 32))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "intBitsToFloat", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(math.Float32frombits(uint32(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatToIntBits", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatToRawIntBits", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "isNaN", "(F)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(float64(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "isInfinite", "(F)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(float64(args[0].Float()), 0)), nil
	})

	v.RegisterHostClass("Ljava/lang/Double;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Double;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("D"))))
	v.RegisterNative("Ljava/lang/Double;", "doubleToLongBits", "(D)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(math.Float64bits(args[0].Double()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "doubleToRawLongBits", "(D)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(math.Float64bits(args[0].Double()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "longBitsToDouble", "(J)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Float64frombits(uint64(args[0].Long()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "valueOf", "(D)Ljava/lang/Double;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "D", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "parseDouble", "(Ljava/lang/String;)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v.GoString(args[0].Ref)), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.DoubleVal(f), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("D", self), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(vm.UnboxValue("D", self).Double(), 'g', -1, 64))), nil
	})
	cmpDouble := func(a, b float64) int32 {
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		aNaN, bNaN := math.IsNaN(a), math.IsNaN(b)
		if aNaN && !bNaN {
			return 1
		}
		if !aNaN && bNaN {
			return -1
		}
		return 0
	}
	v.RegisterNative("Ljava/lang/Double;", "isNaN", "(D)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isNaN", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(self.GetField("value").Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isInfinite", "(D)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(args[0].Double(), 0)), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isInfinite", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(self.GetField("value").Double(), 0)), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compare", "(DD)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compareTo", "(Ljava/lang/Double;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(vm.UnboxValue("D", self).Double(), vm.UnboxValue("D", args[0].Ref).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compareTo", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(vm.UnboxValue("D", self).Double(), vm.UnboxValue("D", args[0].Ref).Double())), nil
	})

	// Boolean
	v.RegisterHostClass("Ljava/lang/Boolean;", "Ljava/lang/Object;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Boolean;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("Z"))))
	trueObj := vm.BoxValue(v, "Z", vm.BoolVal(true))
	falseObj := vm.BoxValue(v, "Z", vm.BoolVal(false))
	v.RegisterStaticField("Ljava/lang/Boolean;", "TRUE", "Ljava/lang/Boolean;", vm.RefVal(trueObj))
	v.RegisterStaticField("Ljava/lang/Boolean;", "FALSE", "Ljava/lang/Boolean;", vm.RefVal(falseObj))
	v.RegisterNative("Ljava/lang/Boolean;", "valueOf", "(Z)Ljava/lang/Boolean;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.RefVal(trueObj), nil
		}
		return vm.RefVal(falseObj), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "parseBoolean", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.EqualFold(v.GoString(args[0].Ref), "true")), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "booleanValue", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("Z", self), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Boolean;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("Z", self).Bool() == vm.UnboxValue("Z", args[0].Ref).Bool()), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vm.UnboxValue("Z", self).Bool() {
			return vm.IntVal(1231), nil
		}
		return vm.IntVal(1237), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "toString", "(Z)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.RefVal(v.NewString("true")), nil
		}
		return vm.RefVal(v.NewString("false")), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vm.UnboxValue("Z", self).Bool() {
			return vm.RefVal(v.NewString("true")), nil
		}
		return vm.RefVal(v.NewString("false")), nil
	})

	registerNarrowInteger(v, "Byte", "B", 8)
	registerNarrowInteger(v, "Short", "S", 16)

	v.RegisterHostClass("Ljava/lang/Character;", "Ljava/lang/Object;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Character;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("C"))))
	v.RegisterNative("Ljava/lang/Character;", "valueOf", "(C)Ljava/lang/Character;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "C", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "charValue", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(uint16(vm.UnboxValue("C", self).Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Character;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("C", self).Int() == vm.UnboxValue("C", args[0].Ref).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(uint16(vm.UnboxValue("C", self).Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(string(rune(uint16(vm.UnboxValue("C", self).Int()))))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isDigit", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsDigit(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isWhitespace", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsSpace(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isSpaceChar", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsSpace(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isJavaIdentifierPart", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := rune(uint16(args[0].Int()))
		return vm.BoolVal(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'), nil
	})
	charDigit := func(ch int32, radix int32) int32 {
		if radix < 2 || radix > 36 {
			return -1
		}
		var d int32 = -1
		switch {
		case ch >= '0' && ch <= '9':
			d = ch - '0'
		case ch >= 'a' && ch <= 'z':
			d = ch - 'a' + 10
		case ch >= 'A' && ch <= 'Z':
			d = ch - 'A' + 10
		}
		if d >= 0 && d < radix {
			return d
		}
		return -1
	}
	v.RegisterNative("Ljava/lang/Character;", "digit", "(CI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDigit(args[0].Int(), args[1].Int())), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "digit", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDigit(args[0].Int(), args[1].Int())), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "forDigit", "(II)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d, r := args[0].Int(), args[1].Int()
		if r < 2 || r > 36 || d < 0 || d >= r {
			return vm.IntVal(0), nil
		}
		if d < 10 {
			return vm.IntVal('0' + d), nil
		}
		return vm.IntVal('a' + d - 10), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "charCount", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() >= 0x10000 {
			return vm.IntVal(2), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toChars", "(I)[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := utf16.Encode([]rune{rune(args[0].Int())})
		arr := v.NewArray("[C", len(u))
		for i, c := range u {
			arr.Ints()[i] = int64(c)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isHighSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xD800 && c <= 0xDBFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLowSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xDC00 && c <= 0xDFFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xD800 && c <= 0xDFFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toCodePoint", "(CC)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(utf16.DecodeRune(rune(args[0].Int()), rune(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLetter", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsLetter(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLetterOrDigit", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := rune(args[0].Int())
		return vm.BoolVal(unicode.IsLetter(r) || unicode.IsDigit(r)), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isUpperCase", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsUpper(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLowerCase", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsLower(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toLowerCase", "(C)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToLower(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toUpperCase", "(C)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToUpper(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toLowerCase", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToLower(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toUpperCase", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToUpper(rune(args[0].Int())))), nil
	})
	v.RegisterHostClass("Ljava/lang/ProcessBuilder;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "redirectErrorStream", "(Z)Ljava/lang/ProcessBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "start", "()Ljava/lang/Process;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "process execution unsupported in sandbox")
	})
	v.RegisterHostClass("Ljava/lang/Void;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/lang/Void;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("V"))))
}

func (e *Env) registerReflection() {
	v := e.VM
	v.RegisterHostClass("Ljava/lang/reflect/AccessibleObject;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/Field;", "Ljava/lang/reflect/AccessibleObject;")
	v.RegisterHostClass("Ljava/lang/reflect/Proxy;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	var proxySeq int32
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "newProxyInstance", "(Ljava/lang/ClassLoader;[Ljava/lang/Class;Ljava/lang/reflect/InvocationHandler;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ifaces []string
		if args[1].Ref != nil {
			for _, co := range args[1].Ref.Refs() {
				if co != nil {
					if c, ok := co.Data.(*vm.Class); ok && c != nil {
						ifaces = append(ifaces, c.Descriptor)
					}
				}
			}
		}
		proxySeq++
		proxyDesc := fmt.Sprintf("L$Proxy%d;", proxySeq)
		v.RegisterHostClass(proxyDesc, "Ljava/lang/reflect/Proxy;", ifaces...)
		obj := v.NewObjectWithData(proxyDesc, args[2].Ref)
		obj.SetField("h", args[2])
		return vm.RefVal(obj), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "isProxyClass", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				return vm.BoolVal(c.SuperName == "Ljava/lang/reflect/Proxy;"), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "getInvocationHandler", "(Ljava/lang/Object;)Ljava/lang/reflect/InvocationHandler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			return args[0].Ref.GetField("h"), nil
		}
		return vm.NullVal(), nil
	})
	runtimeAnnsToArray := func(v *vm.VM, anns []dex.Annotation) *vm.Object {
		var vis []dex.Annotation
		for _, a := range anns {
			if a.Visibility == 1 { // VISIBILITY_RUNTIME
				vis = append(vis, a)
			}
		}
		arr := v.NewArray("[Ljava/lang/annotation/Annotation;", len(vis))
		for i, a := range vis {
			arr.Refs()[i] = v.NewAnnotationObject(a)
		}
		return arr
	}
	findRuntimeAnn := func(v *vm.VM, anns []dex.Annotation, targetClsObj *vm.Object) *vm.Object {
		if targetClsObj == nil {
			return nil
		}
		tc, _ := targetClsObj.Data.(*vm.Class)
		if tc == nil {
			return nil
		}
		for _, a := range anns {
			if a.Visibility == 1 && a.Type == tc.Descriptor {
				return v.NewAnnotationObject(a)
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/reflect/Method;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(findRuntimeAnn(v, m.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isDefault", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m != nil && m.Class != nil && (m.Class.AccessFlags&0x0200) != 0 && (m.Code != nil || m.Native != nil) {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x1000) != 0), nil
	})
	// Dalvik generic Signature -> java.lang.reflect.ParameterizedType & TypeVariable parser
	type paramTypeData struct {
		rawType *vm.Object
		args    []*vm.Object
		owner   *vm.Object
	}
	type typeVarData struct {
		name string
		decl *vm.Object
	}
	v.RegisterHostInterface("Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/ParameterizedType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/TypeVariable;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/WildcardType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/GenericArrayType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/annotation/Annotation;")
	v.RegisterHostInterface("Ljava/lang/CharSequence;")
	v.RegisterHostInterface("Ljava/lang/Comparable;")
	v.RegisterHostInterface("Ljava/io/Serializable;")
	v.RegisterHostInterface("Ljava/io/Closeable;")
	v.RegisterHostInterface("Ljava/lang/AutoCloseable;")
	v.RegisterHostInterface("Ljava/lang/Runnable;")
	v.RegisterHostInterface("Ljava/util/concurrent/Callable;")
	v.RegisterHostClass("Ljava/lang/reflect/WasmAnyTypeVariable;", "Ljava/lang/Object;", "Ljava/lang/reflect/TypeVariable;", "Ljava/lang/reflect/Type;")
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tv, ok := self.Data.(*typeVarData); ok && tv != nil {
			return vm.RefVal(v.NewString(tv.name)), nil
		}
		return vm.RefVal(v.NewString("T")), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getGenericDeclaration", "()Ljava/lang/reflect/GenericDeclaration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tv, ok := self.Data.(*typeVarData); ok && tv != nil {
			return vm.RefVal(tv.decl), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getBounds", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/reflect/Type;", 1)
		arr.Refs()[0] = v.ClassObject(v.ResolveClass("Ljava/lang/Object;"))
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := self.Data.(*typeVarData)
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		b, _ := args[0].Ref.Data.(*typeVarData)
		return vm.BoolVal(a != nil && b != nil && a.name == b.name && a.decl == b.decl), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if a, ok := self.Data.(*typeVarData); ok && a != nil {
			var h int32
			for _, ch := range a.name {
				h = h*31 + ch
			}
			return vm.IntVal(h), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterHostClass("Ljava/lang/reflect/WasmAnyParameterizedType;", "Ljava/lang/Object;", "Ljava/lang/reflect/ParameterizedType;", "Ljava/lang/reflect/Type;")
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getRawType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil {
			return vm.RefVal(pt.rawType), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getActualTypeArguments", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil {
			arr := v.NewArray("[Ljava/lang/reflect/Type;", len(pt.args))
			copy(arr.Refs(), pt.args)
			return vm.RefVal(arr), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getOwnerType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil && pt.owner != nil {
			return vm.RefVal(pt.owner), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == self {
			return vm.BoolVal(true), nil
		}
		a, _ := self.Data.(*paramTypeData)
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		b, _ := args[0].Ref.Data.(*paramTypeData)
		if a == nil || b == nil || a.rawType != b.rawType || len(a.args) != len(b.args) {
			return vm.BoolVal(false), nil
		}
		for i := range a.args {
			if a.args[i] != b.args[i] {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	extractDalvikSig := func(anns []dex.Annotation) string {
		for _, a := range anns {
			if a.Type == "Ldalvik/annotation/Signature;" && a.Elements != nil {
				if sl, ok := a.Elements["value"].([]any); ok {
					var sb strings.Builder
					for _, part := range sl {
						if s, ok2 := part.(string); ok2 {
							sb.WriteString(s)
						}
					}
					return sb.String()
				}
			}
		}
		return ""
	}
	var parseGenType func(sig string, pos int) (*vm.Object, int)
	parseGenType = func(sig string, pos int) (*vm.Object, int) {
		for pos < len(sig) && (sig[pos] == '+' || sig[pos] == '-') {
			pos++
		}
		if pos >= len(sig) {
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos
		}
		switch sig[pos] {
		case '*':
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos + 1
		case 'T':
			semi := strings.IndexByte(sig[pos:], ';')
			if semi < 0 {
				return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), len(sig)
			}
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos + semi + 1
		case '[':
			start := pos
			for pos < len(sig) && sig[pos] == '[' {
				pos++
			}
			if pos < len(sig) && sig[pos] == 'L' {
				_, end := parseGenType(sig, pos)
				// raw array class descriptor
				rawEnd := strings.IndexAny(sig[pos:], "<;")
				if rawEnd >= 0 {
					return v.ClassObject(v.ResolveClass(sig[start:pos+rawEnd] + ";")), end
				}
				return v.ClassObject(v.ResolveClass("[Ljava/lang/Object;")), end
			}
			if pos < len(sig) {
				return v.ClassObject(v.ResolveClass(sig[start : pos+1])), pos + 1
			}
			return v.ClassObject(v.ResolveClass("[Ljava/lang/Object;")), pos
		case 'L':
			start := pos
			pos++
			for pos < len(sig) && sig[pos] != '<' && sig[pos] != ';' {
				pos++
			}
			rawDesc := sig[start:pos] + ";"
			rawObj := v.ClassObject(v.ResolveClass(rawDesc))
			if pos < len(sig) && sig[pos] == ';' {
				return rawObj, pos + 1
			}
			if pos < len(sig) && sig[pos] == '<' {
				pos++ // skip '<'
				var targs []*vm.Object
				for pos < len(sig) && sig[pos] != '>' {
					var ta *vm.Object
					ta, pos = parseGenType(sig, pos)
					targs = append(targs, ta)
				}
				if pos < len(sig) && sig[pos] == '>' {
					pos++
				}
				// handle inner class suffix .Inner<...>;
				for pos < len(sig) && sig[pos] == '.' {
					pos++
					inStart := pos
					for pos < len(sig) && sig[pos] != '<' && sig[pos] != ';' {
						pos++
					}
					rawDesc = strings.TrimSuffix(rawDesc, ";") + "$" + sig[inStart:pos] + ";"
					rawObj = v.ClassObject(v.ResolveClass(rawDesc))
					if pos < len(sig) && sig[pos] == '<' {
						pos++
						targs = nil
						for pos < len(sig) && sig[pos] != '>' {
							var ta *vm.Object
							ta, pos = parseGenType(sig, pos)
							targs = append(targs, ta)
						}
						if pos < len(sig) && sig[pos] == '>' {
							pos++
						}
					}
				}
				if pos < len(sig) && sig[pos] == ';' {
					pos++
				}
				if len(targs) > 0 {
					return v.NewObjectWithData("Ljava/lang/reflect/WasmAnyParameterizedType;", &paramTypeData{rawType: rawObj, args: targs}), pos
				}
				return rawObj, pos
			}
			return rawObj, pos
		default:
			ch := sig[pos : pos+1]
			return v.ClassObject(v.ResolveClass(ch)), pos + 1
		}
	}
	v.RegisterNative("Ljava/lang/reflect/Method;", "getGenericReturnType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(m.ParsedAnnotations); sig != "" {
			if closeIdx := strings.IndexByte(sig, ')'); closeIdx >= 0 && closeIdx+1 < len(sig) {
				t, _ := parseGenType(sig, closeIdx+1)
				return vm.RefVal(t), nil
			}
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(m.ReturnType))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getGenericParameterTypes", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
		}
		if sig := extractDalvikSig(m.ParsedAnnotations); sig != "" {
			if openIdx := strings.IndexByte(sig, '('); openIdx >= 0 {
				if closeIdx := strings.IndexByte(sig[openIdx:], ')'); closeIdx >= 0 {
					var pts []*vm.Object
					pos := openIdx + 1
					end := openIdx + closeIdx
					for pos < end {
						var pt *vm.Object
						pt, pos = parseGenType(sig, pos)
						pts = append(pts, pt)
					}
					if len(pts) == len(m.Params) {
						arr := v.NewArray("[Ljava/lang/reflect/Type;", len(pts))
						copy(arr.Refs(), pts)
						return vm.RefVal(arr), nil
					}
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Type;", len(m.Params))
		for i, p := range m.Params {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(p))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isBridge", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x0040) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isVarArgs", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x0080) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getParameterCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(m.Params))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil || m.Class == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(vm.DescriptorToClassName(m.Class.Descriptor))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil || m.Class == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(m.Class)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil || m.AccessFlags == 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(int32(m.AccessFlags & 0xffff)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x1000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "isVarArgs", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x0080) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getParameterCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(m.Params))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getParameterTypes", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/Class;", 0)), nil
		}
		arr := v.NewArray("[Ljava/lang/Class;", len(m.Params))
		for i, pd := range m.Params {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(pd))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getGenericParameterTypes", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
		}
		if sig := extractDalvikSig(m.ParsedAnnotations); sig != "" {
			if openIdx := strings.IndexByte(sig, '('); openIdx >= 0 {
				if closeIdx := strings.IndexByte(sig[openIdx:], ')'); closeIdx >= 0 {
					var pts []*vm.Object
					pos := openIdx + 1
					end := openIdx + closeIdx
					for pos < end {
						var pt *vm.Object
						pt, pos = parseGenType(sig, pos)
						pts = append(pts, pt)
					}
					if len(pts) == len(m.Params) {
						arr := v.NewArray("[Ljava/lang/reflect/Type;", len(pts))
						copy(arr.Refs(), pts)
						return vm.RefVal(arr), nil
					}
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Type;", len(m.Params))
		for i, pd := range m.Params {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(pd))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getExceptionTypes", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Ljava/lang/Class;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getParameterAnnotations", "()[[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		n := 0
		if m != nil {
			n = len(m.Params)
		}
		arr := v.NewArray("[[Ljava/lang/annotation/Annotation;", n)
		for i := 0; i < n; i++ {
			if m != nil && i < len(m.ParamAnnotations) {
				arr.Refs()[i] = runtimeAnnsToArray(v, m.ParamAnnotations[i])
			} else {
				arr.Refs()[i] = v.NewArray("[Ljava/lang/annotation/Annotation;", 0)
			}
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterHostClass("Ljava/lang/reflect/AnnotatedElement;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/Member;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/GenericDeclaration;", "Ljava/lang/Object;", "Ljava/lang/reflect/AnnotatedElement;")
	v.RegisterHostClass("Ljava/lang/reflect/AccessibleObject;", "Ljava/lang/Object;", "Ljava/lang/reflect/AnnotatedElement;")
	v.RegisterHostClass("Ljava/lang/reflect/Executable;", "Ljava/lang/reflect/AccessibleObject;", "Ljava/lang/reflect/Member;", "Ljava/lang/reflect/GenericDeclaration;")
	v.RegisterHostClass("Ljava/lang/reflect/Method;", "Ljava/lang/reflect/Executable;", "Ljava/lang/reflect/Member;", "Ljava/lang/reflect/GenericDeclaration;", "Ljava/lang/reflect/AnnotatedElement;")
	v.RegisterHostClass("Ljava/lang/reflect/Constructor;", "Ljava/lang/reflect/Executable;", "Ljava/lang/reflect/Member;", "Ljava/lang/reflect/GenericDeclaration;", "Ljava/lang/reflect/AnnotatedElement;")
	v.RegisterHostClass("Ljava/lang/reflect/Field;", "Ljava/lang/reflect/AccessibleObject;", "Ljava/lang/reflect/Member;", "Ljava/lang/reflect/AnnotatedElement;")
	v.RegisterHostClass("Ljava/lang/reflect/Array;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/Modifier;", "Ljava/lang/Object;")

	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "setAccessible", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 {
			self.SetField("_accessible", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "isAccessible", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			return self.GetField("_accessible"), nil
		}
		return vm.BoolVal(false), nil
	})
	getClassFromObj := func(o *vm.Object) *vm.Class {
		if o == nil {
			return nil
		}
		c, _ := o.Data.(*vm.Class)
		return c
	}
	hasAnn := func(anns []string, want *vm.Class) bool {
		if want == nil {
			return false
		}
		for _, a := range anns {
			if a == want.Descriptor {
				return true
			}
		}
		return false
	}
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := getClassFromObj(args[0].Ref)
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.BoolVal(hasAnn(m.Annotations, want)), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := getClassFromObj(args[0].Ref)
		if m, ok := self.Data.(*vm.Method); ok && m != nil && hasAnn(m.Annotations, want) {
			return vm.RefVal(v.NewObject(want.Descriptor)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		want := getClassFromObj(args[0].Ref)
		return vm.BoolVal(c != nil && hasAnn(c.Annotations, want)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		want := getClassFromObj(args[0].Ref)
		if c != nil && hasAnn(c.Annotations, want) {
			return vm.RefVal(v.NewObject(want.Descriptor)), nil
		}
		return vm.NullVal(), nil
	})

	// java.lang.Class
	registerClassLookup(v)
	v.RegisterNative("Ljava/lang/Class;", "asSubclass", "(Ljava/lang/Class;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sub, sup := getClassFromObj(self), getClassFromObj(args[0].Ref)
		if sub != nil && sup != nil && v.IsAssignableFrom(sub, sup) {
			return vm.RefVal(self), nil
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassCastException;", "asSubclass")
	})
	v.RegisterNative("Ljava/lang/Class;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(vm.DescriptorToClassName(c.Descriptor))), nil
	})
	classInnerInfo := func(c *vm.Class) (innerName string, hasInnerAnn bool, innerNameNull bool, innerFlags int32, hasFlags bool, encClass string, encMethod *dex.MethodRef, hasEncMethod bool) {
		if c == nil {
			return
		}
		for i := range c.ParsedAnnotations {
			ann := &c.ParsedAnnotations[i]
			switch ann.Type {
			case "Ldalvik/annotation/InnerClass;":
				hasInnerAnn = true
				if rawName, exists := ann.Elements["name"]; exists {
					if rawName == nil {
						innerNameNull = true
					} else if s, ok := rawName.(string); ok {
						innerName = s
					}
				}
				if flags, ok := ann.Elements["accessFlags"].(int64); ok {
					innerFlags = int32(flags)
					hasFlags = true
				}
			case "Ldalvik/annotation/EnclosingClass;":
				if tr, ok := ann.Elements["value"].(dex.TypeRef); ok {
					encClass = string(tr)
				}
			case "Ldalvik/annotation/EnclosingMethod;":
				hasEncMethod = true
				if mr, ok := ann.Elements["value"].(dex.MethodRef); ok {
					mrCopy := mr
					encMethod = &mrCopy
					if encClass == "" {
						encClass = mr.Class
					}
				}
			}
		}
		return
	}
	isClassAnonymous := func(c *vm.Class) bool {
		if c == nil {
			return false
		}
		_, hasInner, nameNull, _, _, _, _, _ := classInnerInfo(c)
		if hasInner {
			return nameNull
		}
		if idx := strings.LastIndexByte(c.Descriptor, '$'); idx >= 0 && idx+1 < len(c.Descriptor)-1 {
			ch := c.Descriptor[idx+1]
			return ch >= '0' && ch <= '9'
		}
		return false
	}
	v.RegisterNative("Ljava/lang/Class;", "getSimpleName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		if strings.HasPrefix(c.Descriptor, "[") {
			comp := v.ResolveClassInScope(c.Scope, c.Descriptor[1:])
			res, _ := v.CallVirtual(v.ClassObject(comp), "getSimpleName", "()Ljava/lang/String;")
			return vm.RefVal(v.NewString(v.GoString(res.Ref) + "[]")), nil
		}
		innerName, hasInner, nameNull, _, _, _, _, _ := classInnerInfo(c)
		if hasInner {
			if nameNull {
				return vm.RefVal(v.NewString("")), nil
			}
			if innerName != "" {
				return vm.RefVal(v.NewString(innerName)), nil
			}
		}
		n := vm.DescriptorToClassName(c.Descriptor)
		if idx := strings.LastIndexAny(n, ".$"); idx >= 0 {
			n = n[idx+1:]
		}
		if len(n) > 0 && n[0] >= '0' && n[0] <= '9' {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(n)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getCanonicalName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), nil
		}
		_, _, _, _, _, _, _, hasEncMethod := classInnerInfo(c)
		if isClassAnonymous(c) || hasEncMethod {
			return vm.NullVal(), nil
		}
		n := strings.ReplaceAll(vm.DescriptorToClassName(c.Descriptor), "$", ".")
		return vm.RefVal(v.NewString(n)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && strings.HasPrefix(c.Descriptor, "[")), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getComponentType", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || !strings.HasPrefix(c.Descriptor, "[") {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClassInScope(c.Scope, c.Descriptor[1:]))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isPrimitive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && len(c.Descriptor) == 1), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isInterface", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && (c.AccessFlags&dex.AccInterface) != 0), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isEnum", "()Z", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.BoolVal(false), nil
		}
		if (c.AccessFlags & 0x4000) != 0 {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(c.Super != nil && c.Super.Descriptor == "Ljava/lang/Enum;"), nil
	})
	resolveDeclaredMemberClasses := func(c *vm.Class) []*vm.Class {
		if c == nil {
			return nil
		}
		for i := range c.ParsedAnnotations {
			ann := &c.ParsedAnnotations[i]
			if ann.Type == "Ldalvik/annotation/MemberClasses;" {
				items, _ := ann.Elements["value"].([]any)
				out := make([]*vm.Class, 0, len(items))
				for _, it := range items {
					if tr, ok := it.(dex.TypeRef); ok && tr != "" {
						mc := v.FindDefinedClassInScope(c.Scope, string(tr))
						if mc == nil {
							mc = v.FindDefinedClass(string(tr))
						}
						if mc != nil {
							out = append(out, mc)
						}
					}
				}
				return out
			}
		}
		return v.FindDeclaredMemberClasses(c)
	}
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredClasses", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		members := resolveDeclaredMemberClasses(getClassFromObj(self))
		arr := v.NewArray("[Ljava/lang/Class;", len(members))
		for i, mc := range members {
			arr.Refs()[i] = v.ClassObject(mc)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getClasses", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		var pub []*vm.Object
		seen := make(map[*vm.Class]bool)
		for cur := getClassFromObj(self); cur != nil; cur = cur.Super {
			for _, mc := range resolveDeclaredMemberClasses(cur) {
				if seen[mc] {
					continue
				}
				seen[mc] = true
				_, _, _, innerFlags, hasFlags, _, _, _ := classInnerInfo(mc)
				flags := int32(mc.AccessFlags)
				if hasFlags {
					flags = innerFlags
				}
				if (flags & int32(dex.AccPublic)) != 0 {
					pub = append(pub, v.ClassObject(mc))
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/Class;", len(pub))
		copy(arr.Refs(), pub)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isRecord", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getRecordComponents", "()[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/lang/ClassValue;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/ClassValue;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[*vm.Object]vm.Val)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/ClassValue;", "get", "(Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[*vm.Object]vm.Val)
		if m == nil {
			m = make(map[*vm.Object]vm.Val)
			self.Data = m
		}
		clsObj := args[0].Ref
		if val, ok := m[clsObj]; ok {
			return val, nil
		}
		val, exc := v.CallVirtual(self, "computeValue", "(Ljava/lang/Class;)Ljava/lang/Object;", args[0])
		if exc != nil {
			return vm.NullVal(), exc
		}
		m[clsObj] = val
		return val, nil
	})
	v.RegisterNative("Ljava/lang/ClassValue;", "remove", "(Ljava/lang/Class;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[*vm.Object]vm.Val); ok && m != nil {
			delete(m, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/sql/Date;", "Ljava/util/Date;")
	v.RegisterNative("Ljava/sql/Date;", "<init>", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = args[0].Long()
		self.SetField("_time", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ScheduledThreadPoolExecutor;", "setRemoveOnCancelPolicy", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnumConstants", "()[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), nil
		}
		m := v.LookupDirectOrStaticOfClass(c, "values", "()["+c.Descriptor)
		if m == nil {
			return vm.NullVal(), nil
		}
		if exc := v.EnsureInit(c); exc != nil {
			return vm.NullVal(), exc
		}
		return v.ExecMethod(m, nil, nil)
	})
	v.RegisterHostClass("Ljava/lang/ClassLoader;", "Ljava/lang/Object;")
	e.registerClassResources()
	defaultClassLoader := v.NewObject("Ljava/lang/ClassLoader;")
	v.RegisterNative("Ljava/lang/Class;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultClassLoader), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getSuperclass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || c.Super == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(c.Super)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAssignableFrom", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := getClassFromObj(self), getClassFromObj(args[0].Ref)
		return vm.BoolVal(v.IsAssignableFrom(b, a)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isInstance", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(v.IsAssignableFrom(args[0].Ref.Class, getClassFromObj(self))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "cast", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return args[0], nil
		}
		c := getClassFromObj(self)
		if c != nil && !v.IsAssignableFrom(args[0].Ref.Class, c) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassCastException;", fmt.Sprintf("Cannot cast %s to %s", vm.DescriptorToClassName(args[0].Ref.Class.Descriptor), vm.DescriptorToClassName(c.Descriptor)))
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/lang/Class;", "newInstance", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/InstantiationException;", "null class")
		}
		obj, exc := v.NewInstance(c)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if m := v.LookupDirectOrStaticOfClass(c, "<init>", "()V"); m != nil {
			if _, exc := v.ExecMethod(m, obj, nil); exc != nil {
				return vm.NullVal(), exc
			}
		}
		return vm.RefVal(obj), nil
	})

	findField := func(c *vm.Class, name string, declaredOnly bool) *vm.Field {
		for cur := c; cur != nil; cur = cur.Super {
			if f, ok := cur.FieldDefs[name]; ok {
				return f
			}
			if declaredOnly {
				break
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/Class;", "getField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		f := findField(c, name, false)
		if f == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchFieldException;", name)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Field;", f)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		f := findField(c, name, true)
		if f == nil {
			// Fallback to superclass search if obfuscated field moved up
			f = findField(c, name, false)
		}
		if f == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchFieldException;", name)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Field;", f)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.IntVal(1), nil // ACC_PUBLIC
		}
		// DEX class definitions omit member-only modifiers such as static;
		// the compiler records the source modifiers in InnerClass instead.
		for _, annotation := range c.ParsedAnnotations {
			if annotation.Type == "Ldalvik/annotation/InnerClass;" {
				if flags, ok := annotation.Elements["accessFlags"].(int64); ok {
					return vm.IntVal(int32(flags)), nil
				}
			}
		}
		if c.AccessFlags == 0 && c.IsHost {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(int32(c.AccessFlags)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getGenericSuperclass", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || c.Descriptor == "Ljava/lang/Object;" || c.SuperName == "" {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(c.ParsedAnnotations); sig != "" {
			pos := 0
			if strings.HasPrefix(sig, "<") {
				depth := 0
				for pos < len(sig) {
					if sig[pos] == '<' {
						depth++
					} else if sig[pos] == '>' {
						depth--
						if depth == 0 {
							pos++
							break
						}
					}
					pos++
				}
			}
			if pos < len(sig) && sig[pos] == 'L' {
				t, _ := parseGenType(sig, pos)
				return vm.RefVal(t), nil
			}
		}
		return vm.RefVal(v.ClassObject(v.ResolveClassInScope(c.Scope, c.SuperName))), nil
	})
	makeStdTypeVars := func(c *vm.Class) []*vm.Object {
		if c == nil {
			return nil
		}
		co := v.ClassObject(c)
		switch c.Descriptor {
		case "Ljava/util/Collection;", "Ljava/util/List;", "Ljava/util/Set;", "Ljava/util/Queue;", "Ljava/util/Deque;",
			"Ljava/util/ArrayList;", "Ljava/util/LinkedList;", "Ljava/util/HashSet;", "Ljava/util/LinkedHashSet;", "Ljava/util/TreeSet;",
			"Ljava/lang/Iterable;":
			return []*vm.Object{v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "E", decl: co})}
		case "Ljava/util/Map;", "Ljava/util/HashMap;", "Ljava/util/LinkedHashMap;", "Ljava/util/TreeMap;", "Ljava/util/concurrent/ConcurrentHashMap;":
			return []*vm.Object{
				v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "K", decl: co}),
				v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "V", decl: co}),
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/Class;", "getGenericInterfaces", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || len(c.Interfaces) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
		}
		tvs := makeStdTypeVars(c)
		arr := v.NewArray("[Ljava/lang/reflect/Type;", len(c.Interfaces))
		for i, iname := range c.Interfaces {
			ic := v.ResolveClassInScope(c.Scope, iname)
			ico := v.ClassObject(ic)
			if len(tvs) > 0 && (iname == "Ljava/util/Collection;" || iname == "Ljava/util/List;" || iname == "Ljava/util/Set;" || iname == "Ljava/lang/Iterable;" || iname == "Ljava/util/Map;") {
				arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/WasmAnyParameterizedType;", &paramTypeData{rawType: ico, args: tvs})
			} else {
				arr.Refs()[i] = ico
			}
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getTypeParameters", "()[Ljava/lang/reflect/TypeVariable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		tvs := makeStdTypeVars(c)
		arr := v.NewArray("[Ljava/lang/reflect/TypeVariable;", len(tvs))
		copy(arr.Refs(), tvs)
		return vm.RefVal(arr), nil
	})
	resolveEnclosingClass := func(c *vm.Class) *vm.Class {
		if c == nil {
			return nil
		}
		_, _, _, _, _, encClass, _, _ := classInnerInfo(c)
		if encClass != "" {
			if outer := v.FindDefinedClassInScope(c.Scope, encClass); outer != nil {
				return outer
			}
			if outer := v.FindDefinedClass(encClass); outer != nil {
				return outer
			}
		}
		if idx := strings.LastIndex(c.Descriptor, "$"); idx > 0 {
			if outer := v.FindDefinedClassInScope(c.Scope, c.Descriptor[:idx]+";"); outer != nil {
				return outer
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/Class;", "isAnonymousClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(isClassAnonymous(getClassFromObj(self))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isLocalClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.BoolVal(false), nil
		}
		_, _, _, _, _, _, _, hasEncMethod := classInnerInfo(c)
		return vm.BoolVal(hasEncMethod && !isClassAnonymous(c)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isMemberClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || isClassAnonymous(c) {
			return vm.BoolVal(false), nil
		}
		_, _, _, _, _, _, _, hasEncMethod := classInnerInfo(c)
		if hasEncMethod {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(resolveEnclosingClass(c) != nil), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.BoolVal(false), nil
		}
		_, _, _, innerFlags, hasFlags, _, _, _ := classInnerInfo(c)
		if hasFlags {
			return vm.BoolVal((innerFlags & 0x1000) != 0), nil
		}
		return vm.BoolVal((c.AccessFlags & 0x1000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnclosingClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if outer := resolveEnclosingClass(getClassFromObj(self)); outer != nil {
			return vm.RefVal(v.ClassObject(outer)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || isClassAnonymous(c) {
			return vm.NullVal(), nil
		}
		_, _, _, _, _, _, _, hasEncMethod := classInnerInfo(c)
		if hasEncMethod {
			return vm.NullVal(), nil
		}
		if outer := resolveEnclosingClass(c); outer != nil {
			return vm.RefVal(v.ClassObject(outer)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(runtimeAnnsToArray(v, c.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAnnotation", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && (c.AccessFlags&0x2000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnclosingMethod", "()Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		_, _, _, _, _, _, encMethod, _ := classInnerInfo(c)
		if encMethod != nil && encMethod.Name != "<init>" && encMethod.Name != "<clinit>" {
			if outer := v.FindDefinedClassInScope(c.Scope, encMethod.Class); outer != nil {
				if m := outer.Methods[encMethod.Name+encMethod.Descriptor]; m != nil {
					return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Method;", m)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnclosingConstructor", "()Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		_, _, _, _, _, _, encMethod, _ := classInnerInfo(c)
		if encMethod != nil && encMethod.Name == "<init>" {
			if outer := v.FindDefinedClassInScope(c.Scope, encMethod.Class); outer != nil {
				if m := outer.Methods[encMethod.Name+encMethod.Descriptor]; m != nil {
					return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(runtimeAnnsToArray(v, c.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(findRuntimeAnn(v, c.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredFields", "()[Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		arr := v.NewArray("[Ljava/lang/reflect/Field;", len(c.FieldOrder))
		for i, f := range c.FieldOrder {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Field;", f)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getFields", "()[Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var out []*vm.Object
		seen := map[string]bool{}
		for cur := getClassFromObj(self); cur != nil; cur = cur.Super {
			for _, f := range cur.FieldOrder {
				if seen[f.Name] {
					continue
				}
				seen[f.Name] = true
				out = append(out, v.NewObjectWithData("Ljava/lang/reflect/Field;", f))
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Field;", len(out))
		copy(arr.Refs(), out)
		return vm.RefVal(arr), nil
	})

	paramDescsFromClassArr := func(arr *vm.Object) []string {
		if arr == nil {
			return nil
		}
		out := make([]string, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			if c := getClassFromObj(arr.Refs()[i]); c != nil {
				out[i] = c.Descriptor
			}
		}
		return out
	}
	matchMethod := func(c *vm.Class, name string, pDescs []string, declaredOnly bool) *vm.Method {
		for cur := c; cur != nil; cur = cur.Super {
			for _, m := range cur.MethodList {
				if m.Name != name || len(m.Params) != len(pDescs) {
					continue
				}
				ok := true
				for i, pd := range pDescs {
					if m.Params[i] != pd {
						ok = false
						break
					}
				}
				if ok {
					return m
				}
			}
			if declaredOnly {
				break
			}
		}
		return nil
	}

	v.RegisterNative("Ljava/lang/Class;", "getMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		pDescs := paramDescsFromClassArr(args[1].Ref)
		m := matchMethod(c, name, pDescs, false)
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.%s(%v)", c.Descriptor, name, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Method;", m)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		pDescs := paramDescsFromClassArr(args[1].Ref)
		m := matchMethod(c, name, pDescs, true)
		if m == nil {
			m = matchMethod(c, name, pDescs, false)
		}
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.%s(%v)", c.Descriptor, name, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Method;", m)), nil
	})
	for _, name := range []string{"getConstructor", "getDeclaredConstructor"} {
		v.RegisterNative("Ljava/lang/Class;", name, "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			c := getClassFromObj(self)
			pDescs := paramDescsFromClassArr(args[0].Ref)
			var scope *vm.ClassScope
			if c != nil {
				scope = c.Scope
			}
			for _, desc := range pDescs {
				if desc != "" && v.FindDefinedClassInScope(scope, desc) == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NoClassDefFoundError;", vm.DescriptorToClassName(desc))
				}
			}
			if args[0].Ref != nil && c != nil {
				refs := args[0].Ref.Refs()
				for i, r := range refs {
					if pc := getClassFromObj(r); pc != nil && len(pc.Descriptor) > 1 {
						expected := v.ResolveClassInScope(scope, pDescs[i])
						if expected != nil && !v.IsAssignableFrom(pc, expected) && !v.IsAssignableFrom(expected, pc) {
							return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.<init>(%v)", c.Descriptor, pDescs))
						}
					}
				}
			}
			m := matchMethod(c, "<init>", pDescs, true)
			if m == nil || (name == "getConstructor" && !isPublicReflectConstructor(m)) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.<init>(%v)", c.Descriptor, pDescs))
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)), nil
		})
	}
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredConstructors", "()[Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		var cs []*vm.Method
		if c != nil {
			for _, m := range c.MethodList {
				if m.Name == "<init>" {
					cs = append(cs, m)
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Constructor;", len(cs))
		for i, m := range cs {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getConstructors", "()[Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		var cs []*vm.Method
		if c != nil {
			for _, m := range c.MethodList {
				if m.Name == "<init>" && isPublicReflectConstructor(m) {
					cs = append(cs, m)
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Constructor;", len(cs))
		for i, m := range cs {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredMethods", "()[Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		var ms []*vm.Method
		for _, m := range c.MethodList {
			if m.Name != "<init>" && m.Name != "<clinit>" {
				ms = append(ms, m)
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Method;", len(ms))
		for i, m := range ms {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Method;", m)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getMethods", "()[Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ms []*vm.Method
		seen := map[string]bool{}
		for cur := getClassFromObj(self); cur != nil; cur = cur.Super {
			for _, m := range cur.MethodList {
				if m.Name == "<init>" || m.Name == "<clinit>" {
					continue
				}
				key := m.Name + m.Descriptor
				if seen[key] {
					continue
				}
				seen[key] = true
				ms = append(ms, m)
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Method;", len(ms))
		for i, m := range ms {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Method;", m)
		}
		return vm.RefVal(arr), nil
	})

	// java.lang.reflect.Field
	v.RegisterNative("Ljava/lang/reflect/Field;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(f.Name)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getType", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		var scope *vm.ClassScope
		if f.Class != nil {
			scope = f.Class.Scope
		}
		return vm.RefVal(v.ClassObject(v.ResolveClassInScope(scope, f.Type))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getGenericType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(f.ParsedAnnotations); sig != "" {
			t, _ := parseGenType(sig, 0)
			return vm.RefVal(t), nil
		}
		var scope *vm.ClassScope
		if f.Class != nil {
			scope = f.Class.Scope
		}
		return vm.RefVal(v.ClassObject(v.ResolveClassInScope(scope, f.Type))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal((f.AccessFlags & 0x1000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "isEnumConstant", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal((f.AccessFlags & 0x4000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getDefaultValue", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil || m.Class == nil {
			return vm.NullVal(), nil
		}
		if raw, ok := v.LookupAnnotationDefault(m.Class.Descriptor, m.Name); ok {
			proxy := v.NewAnnotationObject(dex.Annotation{Visibility: 1, Type: m.Class.Descriptor, Elements: map[string]any{m.Name: raw}})
			val, _ := v.CallVirtual(proxy, m.Name, m.Descriptor)
			return vm.RefVal(vm.BoxValue(v, m.ReturnType, val)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.RefVal(v.NewString("class null")), nil
		}
		if len(c.Descriptor) == 1 {
			return vm.RefVal(v.NewString(vm.DescriptorToClassName(c.Descriptor))), nil
		}
		prefix := "class "
		if (c.AccessFlags & dex.AccInterface) != 0 {
			prefix = "interface "
		}
		return vm.RefVal(v.NewString(prefix + vm.DescriptorToClassName(c.Descriptor))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil || f.Class == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(f.Class)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.RefVal(findRuntimeAnn(v, f.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.BoolVal(findRuntimeAnn(v, f.ParsedAnnotations, args[0].Ref) != nil), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.RefVal(runtimeAnnsToArray(v, f.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.RefVal(runtimeAnnsToArray(v, f.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil && len(args) > 0 {
			return vm.RefVal(findRuntimeAnn(v, m.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "getParameterAnnotations", "()[[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		n := 0
		if m != nil {
			n = len(m.Params)
		}
		arr := v.NewArray("[[Ljava/lang/annotation/Annotation;", n)
		for i := 0; i < n; i++ {
			if m != nil && i < len(m.ParamAnnotations) {
				arr.Refs()[i] = runtimeAnnsToArray(v, m.ParamAnnotations[i])
			} else {
				arr.Refs()[i] = v.NewArray("[Ljava/lang/annotation/Annotation;", 0)
			}
		}
		return vm.RefVal(arr), nil
	})
	// java.lang.reflect.Modifier
	v.RegisterHostClass("Ljava/lang/reflect/Modifier;", "Ljava/lang/Object;")
	modBits := map[string]int32{
		"isPublic":       0x0001,
		"isPrivate":      0x0002,
		"isProtected":    0x0004,
		"isStatic":       0x0008,
		"isFinal":        0x0010,
		"isSynchronized": 0x0020,
		"isVolatile":     0x0040,
		"isTransient":    0x0080,
		"isNative":       0x0100,
		"isInterface":    0x0200,
		"isAbstract":     0x0400,
		"isStrict":       0x0800,
	}
	for mn, bit := range modBits {
		b := bit
		v.RegisterNative("Ljava/lang/reflect/Modifier;", mn, "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal((args[0].Int() & b) != 0), nil
		})
	}
	v.RegisterNative("Ljava/lang/reflect/Field;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(f.AccessFlags)), nil
	})
	readReflectStatic := func(v *vm.VM, f *vm.Field) (vm.Val, *vm.Object) {
		if exc := v.EnsureInit(f.Class); exc != nil {
			return vm.NullVal(), exc
		}
		return v.GetStaticFieldOfClass(f.Class, f.Name), nil
	}
	writeReflectStatic := func(v *vm.VM, f *vm.Field, value vm.Val) (vm.Val, *vm.Object) {
		if exc := v.EnsureInit(f.Class); exc != nil {
			return vm.NullVal(), exc
		}
		v.SetStaticFieldOfClass(f.Class, f.Name, value)
		return vm.NullVal(), nil
	}
	v.RegisterNative("Ljava/lang/reflect/Field;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		var val vm.Val
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			var exc *vm.Object
			val, exc = readReflectStatic(v, f)
			if exc != nil {
				return vm.NullVal(), exc
			}
		} else {
			val = args[0].Ref.GetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name))
		}
		return vm.RefVal(vm.BoxValue(v, f.Type, val)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "set", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		val := vm.UnboxValue(f.Type, args[1].Ref)
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			return writeReflectStatic(v, f, val)
		} else {
			args[0].Ref.SetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name), val)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "setBoolean", "(Ljava/lang/Object;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f != nil {
			if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
				return writeReflectStatic(v, f, args[1])
			} else {
				args[0].Ref.SetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name), args[1])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "setInt", "(Ljava/lang/Object;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f != nil {
			if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
				return writeReflectStatic(v, f, args[1])
			} else {
				args[0].Ref.SetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name), args[1])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getInt", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.IntVal(0), nil
		}
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			return readReflectStatic(v, f)
		}
		return args[0].Ref.GetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getBoolean", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.BoolVal(false), nil
		}
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			return readReflectStatic(v, f)
		}
		return args[0].Ref.GetField(v.ResolveInstanceFieldKeyOfClass(f.Class, f.Name)), nil
	})

	// java.lang.reflect.Method
	v.RegisterNative("Ljava/lang/reflect/Method;", "invoke", "(Ljava/lang/Object;[Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		target := args[0].Ref
		argArr := args[1].Ref
		callArgs := make([]vm.Val, len(m.Params))
		for i, pt := range m.Params {
			if argArr != nil && i < argArr.Len() {
				callArgs[i] = vm.UnboxValue(pt, argArr.Refs()[i])
			}
		}
		var execM *vm.Method
		if m.IsStatic() {
			if exc := v.EnsureInit(m.Class); exc != nil {
				return vm.NullVal(), exc
			}
			execM = m
			target = nil
		} else {
			if target != nil {
				if vmM := v.LookupVirtual(target.Class, m.Name, m.Descriptor); vmM != nil {
					execM = vmM
				} else {
					execM = m
				}
			} else {
				execM = m
			}
		}
		res, exc := v.ExecMethod(execM, target, callArgs)
		if exc != nil {
			v.Log("[reflect-exc] %s.%s: %s", execM.Class.Descriptor, execM.Name, v.FormatException(exc))
			ite := v.NewThrowable("Ljava/lang/reflect/InvocationTargetException;", v.GoString(exc))
			ite.SetField("cause", vm.RefVal(exc))
			return vm.NullVal(), ite
		}
		if m.ReturnType == "V" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(vm.BoxValue(v, m.ReturnType, res)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(m.Name)), nil
	})

	// java.lang.reflect.Constructor
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "newInstance", "([Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		if m.Class.AccessFlags&dex.AccAbstract != 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/InstantiationException;", m.Class.Descriptor)
		}
		var arguments []*vm.Object
		if arr := args[0].Ref; arr != nil {
			arguments = arr.Refs()
			if !arr.Class.IsArray || len(arr.Class.ElemType) == 1 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "expected argument array")
			}
		}
		if len(arguments) != len(m.Params) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "wrong number of constructor arguments")
		}
		callArgs := make([]vm.Val, len(m.Params))
		for i, pt := range m.Params {
			value, ok := reflectConstructorArg(v, m.Class.Scope, pt, arguments[i])
			if !ok {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", fmt.Sprintf("constructor argument %d must be %s", i, pt))
			}
			callArgs[i] = value
		}
		obj, exc := v.NewInstance(m.Class)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if _, exc := v.ExecMethod(m, obj, callArgs); exc != nil {
			ite := v.NewThrowable("Ljava/lang/reflect/InvocationTargetException;", v.GoString(exc))
			ite.SetField("cause", vm.RefVal(exc))
			return vm.NullVal(), ite
		}
		return vm.RefVal(obj), nil
	})

	v.RegisterNative("Ljava/lang/ExceptionInInitializerError;", "getException", "()Ljava/lang/Throwable;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("cause"), nil
	})
	v.RegisterNative("Ljava/lang/reflect/InvocationTargetException;", "getTargetException", "()Ljava/lang/Throwable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			return self.GetField("cause"), nil
		}
		return vm.NullVal(), nil
	})
	// java.lang.reflect.Array
	v.RegisterNative("Ljava/lang/reflect/Array;", "newInstance", "(Ljava/lang/Class;I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(args[0].Ref)
		if c == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/Object;", int(args[1].Int()))), nil
		}
		return vm.RefVal(v.NewArray("["+c.Descriptor, int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Array;", "getLength", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(args[0].Ref.Len())), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Array;", "get", "(Ljava/lang/Object;I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		idx := int(args[1].Int())
		if arr == nil || idx < 0 || idx >= arr.Len() {
			return vm.NullVal(), nil
		}
		if len(arr.Refs()) > idx {
			return vm.RefVal(arr.Refs()[idx]), nil
		}
		if len(arr.Bytes()) > idx {
			return vm.RefVal(vm.BoxValue(v, "B", vm.IntVal(int32(int8(arr.Bytes()[idx]))))), nil
		}
		if len(arr.Ints()) > idx {
			et := "I"
			if arr.Class != nil && arr.Class.ElemType != "" {
				et = arr.Class.ElemType
			}
			return vm.RefVal(vm.BoxValue(v, et, vm.Val{I: arr.Ints()[idx]})), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Modifier;", "isStatic", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal((uint32(args[0].Int()) & dex.AccStatic) != 0), nil
	})
}

func javaFormat(v *vm.VM, fmtStr string, arr *vm.Object) string {
	var args []any
	if arr != nil {
		for i := 0; i < arr.Len(); i++ {
			o := arr.Refs()[i]
			if o == nil {
				args = append(args, "null")
				continue
			}
			switch o.Class.Descriptor {
			case "Ljava/lang/Integer;", "Ljava/lang/Long;", "Ljava/lang/Short;", "Ljava/lang/Byte;":
				args = append(args, vm.UnboxValue("J", o).Long())
			case "Ljava/lang/Float;", "Ljava/lang/Double;":
				args = append(args, vm.UnboxValue("D", o).Double())
			case "Ljava/lang/Boolean;":
				args = append(args, vm.UnboxValue("Z", o).Bool())
			default:
				args = append(args, v.GoString(o))
			}
		}
	}
	var out strings.Builder
	ai := 0
	for i := 0; i < len(fmtStr); i++ {
		if fmtStr[i] != '%' || i+1 >= len(fmtStr) {
			out.WriteByte(fmtStr[i])
			continue
		}
		if fmtStr[i+1] == '%' {
			out.WriteByte('%')
			i++
			continue
		}
		start := i
		i++
		for i < len(fmtStr) && strings.ContainsRune("-+ #0,.", rune(fmtStr[i])) || (i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9') {
			i++
		}
		if i >= len(fmtStr) {
			out.WriteString(fmtStr[start:])
			break
		}
		spec := fmtStr[i]
		var val any
		if ai < len(args) {
			val = args[ai]
			ai++
		}
		if spec == 's' || spec == 'S' {
			s := fmt.Sprint(val)
			if spec == 'S' {
				s = strings.ToUpper(s)
			}
			out.WriteString(s)
		} else {
			out.WriteString(fmt.Sprintf(fmtStr[start:i+1], val))
		}
	}
	return out.String()
}
