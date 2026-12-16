package rt

import (
	"fmt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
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
		v.DrainQueues(0)
		return vm.NullVal(), nil
	})

	// java.lang.String
	v.RegisterHostClass("Ljava/lang/String;", "Ljava/lang/Object;", "Ljava/lang/CharSequence;", "Ljava/lang/Comparable;", "Ljava/io/Serializable;")
	v.RegisterNative("Ljava/lang/String;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = ""
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = string(args[0].Ref.Bytes())
		} else {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([BLjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = string(args[0].Ref.Bytes())
		} else {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([BLjava/nio/charset/Charset;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = string(args[0].Ref.Bytes())
		} else {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off < 0 {
				off = 0
			}
			if off+ln > len(b) {
				ln = len(b) - off
			}
			if ln > 0 {
				self.Data = string(b[off : off+ln])
			} else {
				self.Data = ""
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([BIILjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				self.Data = string(b[off : off+ln])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([BIILjava/nio/charset/Charset;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				self.Data = string(b[off : off+ln])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([C)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			u := make([]uint16, args[0].Ref.Len())
			hasSurr := false
			for i := 0; i < args[0].Ref.Len(); i++ {
				u[i] = uint16(args[0].Ref.Ints()[i])
				if u[i] >= 0xD800 && u[i] <= 0xDFFF {
					hasSurr = true
				}
			}
			self.Data = string(utf16.Decode(u))
			if hasSurr {
				self.SetUTF16(u)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "<init>", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= args[0].Ref.Len() {
				u := make([]uint16, ln)
				hasSurr := false
				for i := 0; i < ln; i++ {
					u[i] = uint16(args[0].Ref.Ints()[off+i])
					if u[i] >= 0xD800 && u[i] <= 0xDFFF {
						hasSurr = true
					}
				}
				self.Data = string(utf16.Decode(u))
				if hasSurr {
					self.SetUTF16(u)
				}
			}
		}
		return vm.NullVal(), nil
	})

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
	v.RegisterNative("Ljava/lang/String;", "getChars", "(II[CI)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		sb, se, dst, db := int(args[0].Int()), int(args[1].Int()), args[2].Ref, int(args[3].Int())
		if dst != nil && sb >= 0 && se <= len(u) && sb <= se {
			for i := sb; i < se && db+(i-sb) < dst.Len(); i++ {
				dst.Ints()[db+(i-sb)] = int64(u[i])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/String;", "toCharArray", "()[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := u16OfObj(self)
		arr := v.NewArray("[C", len(u))
		for i, c := range u {
			arr.Ints()[i] = int64(c)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/String;", "getBytes", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray([]byte(strOf(self)))), nil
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
		th.SetField("_alive", vm.BoolVal(true))
		runThread := func() {
			prev := e.ActiveThread
			e.ActiveThread = th
			defer func() {
				e.ActiveThread = prev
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
		// Short polling sleep (e.g. 300ms waiting for DAO init): drain pending queue tasks first!
		v.DrainQueues(0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "isAlive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_alive"), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getStackTrace", "()[Ljava/lang/StackTraceElement;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/StackTraceElement;", 1)
		ste := v.NewObject("Ljava/lang/StackTraceElement;")
		ste.SetField("declaringClass", vm.RefVal(v.NewString("android.app.ActivityThread")))
		ste.SetField("methodName", vm.RefVal(v.NewString("main")))
		ste.SetField("fileName", vm.RefVal(v.NewString("ActivityThread.java")))
		ste.SetField("lineNumber", vm.IntVal(1))
		arr.Refs()[0] = ste
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "join", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
	})
	for _, m := range []string{"setDaemon", "setName", "setPriority", "interrupt", "isInterrupted", "interrupted", "getContextClassLoader", "setContextClassLoader"} {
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
	v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "park", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return doPark(v, 0)
	})
	v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "parkNanos", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
	})
	v.RegisterNative("Ljava/util/concurrent/locks/LockSupport;", "parkUntil", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var deadline int64
		if len(args) > 0 {
			deadline = args[len(args)-1].Long()
		}
		ms := deadline - time.Now().UnixMilli()
		if ms <= 0 {
			return vm.NullVal(), nil
		}
		return doPark(v, ms)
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
		return vm.RefVal(v.NewObjectWithData("Ljava/time/Instant;", args[0].Long())), nil
	})
	v.RegisterNative("Ljava/time/Instant;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.RefVal(v.NewString(time.UnixMilli(ms).UTC().Format(time.RFC3339))), nil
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
				return v.GetStaticField(cls.Descriptor, v.GoString(args[1].Ref)), nil
			}
		}
		return vm.NullVal(), nil
	})

	// Reference / WeakReference / SoftReference / PhantomReference / ReferenceQueue
	v.RegisterHostClass("Ljava/lang/ref/ReferenceQueue;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "poll", "()Ljava/lang/ref/Reference;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "remove", "()Ljava/lang/ref/Reference;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "ReferenceQueue.remove")
	})
	v.RegisterNative("Ljava/lang/ref/ReferenceQueue;", "remove", "(J)Ljava/lang/ref/Reference;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/lang/ref/Reference;", "Ljava/lang/Object;")
	for _, rcls := range []string{"Ljava/lang/ref/WeakReference;", "Ljava/lang/ref/SoftReference;", "Ljava/lang/ref/PhantomReference;"} {
		v.RegisterHostClass(rcls, "Ljava/lang/ref/Reference;")
	}
	for _, rcls := range []string{"Ljava/lang/ref/Reference;", "Ljava/lang/ref/WeakReference;", "Ljava/lang/ref/SoftReference;", "Ljava/lang/ref/PhantomReference;"} {
		v.RegisterNative(rcls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) > 0 {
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
		v.RegisterNative(rcls, "enqueue", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
		v.RegisterNative(rcls, "isEnqueued", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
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
	v.RegisterNative("Ljava/lang/Throwable;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("detailMessage", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "<init>", "(Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("cause", args[0])
		if args[0].Ref != nil {
			self.SetField("detailMessage", vm.RefVal(v.NewString(v.GoString(args[0].Ref))))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "<init>", "(Ljava/lang/String;Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("detailMessage", args[0])
		self.SetField("cause", args[1])
		return vm.NullVal(), nil
	})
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
		return vm.RefVal(v.NewArray("[Ljava/lang/StackTraceElement;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "fillInStackTrace", "()Ljava/lang/Throwable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})

	// java.lang.Class + java.lang.reflect.{Field, Method, Constructor, Array, Modifier}
	e.registerReflection()
}
