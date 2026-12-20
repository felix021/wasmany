package rt

import (
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Android CharSequence offsets count UTF-16 units. Keep ASCII searches on
// Go's string path and preserve lone surrogates supplied by the guest.
type text16 struct {
	ascii string
	units []uint16
}

func readText16(v *vm.VM, o *vm.Object) text16 {
	if units := o.GetUTF16(); units != nil {
		return text16{units: units}
	}
	s := v.GoString(o)
	for i := 0; i < len(s); i++ {
		if s[i] >= 128 {
			u := make([]uint16, 0, len(s))
			for _, r := range s {
				u = utf16.AppendRune(u, r)
			}
			return text16{units: u}
		}
	}
	return text16{ascii: s}
}

func (s text16) size() int { return len(s.ascii) + len(s.units) }
func (s text16) at(i int) uint16 {
	if s.units != nil {
		return s.units[i]
	}
	return uint16(s.ascii[i])
}

func (s text16) indexChar(c uint16, start, end int, reverse bool) int {
	if start >= end {
		return -1
	}
	if s.units == nil {
		if c >= 128 {
			return -1
		}
		search := strings.IndexByte
		if reverse {
			search = strings.LastIndexByte
		}
		if n := search(s.ascii[start:end], byte(c)); n >= 0 {
			return start + n
		}
	} else if reverse {
		for i := end - 1; i >= start; i-- {
			if s.units[i] == c {
				return i
			}
		}
	} else {
		for i := start; i < end; i++ {
			if s.units[i] == c {
				return i
			}
		}
	}
	return -1
}

func (s text16) index(sub text16, start, end int) int {
	n := sub.size()
	if n == 0 {
		return start
	}
	if n > end-start {
		return -1
	}
	if n == 1 {
		return s.indexChar(sub.at(0), start, end, false)
	}
	if s.units == nil && sub.units == nil {
		if i := strings.Index(s.ascii[start:end], sub.ascii); i >= 0 {
			return start + i
		}
		return -1
	}
	// Prefix lengths keep repeated partial matches linear even on long labels.
	var small [32]int
	prefix := small[:]
	if n > len(prefix) {
		prefix = make([]int, n)
	}
	for i, j := 1, 0; i < n; i++ {
		for j > 0 && sub.at(i) != sub.at(j) {
			j = prefix[j-1]
		}
		if sub.at(i) == sub.at(j) {
			j++
		}
		prefix[i] = j
	}
	for i, j := start, 0; i < end; i++ {
		for j > 0 && s.at(i) != sub.at(j) {
			j = prefix[j-1]
		}
		if s.at(i) == sub.at(j) {
			j++
		}
		if j == n {
			return i + 1 - n
		}
	}
	return -1
}

func (s text16) matches(start int, other text16, pos, n int) bool {
	if n < 0 || start < 0 || pos < 0 || n > s.size()-start || n > other.size()-pos {
		return false
	}
	for i := 0; i < n; i++ {
		if s.at(start+i) != other.at(pos+i) {
			return false
		}
	}
	return true
}

// A complete UTF-8 substring can be located directly. Translate only the
// matching prefix back to a guest offset, without allocating a UTF-16 copy.
func fullTextIndex(s, needle string, reverse bool) int {
	search := strings.Index
	if reverse {
		search = strings.LastIndex
	}
	pos := search(s, needle)
	if pos < 0 {
		return -1
	}
	units := 0
	for _, r := range s[:pos] {
		units++
		if r > 0xffff {
			units++
		}
	}
	return units
}

// For complete search terms, a boundary inside a surrogate pair excludes
// that code point. Raw surrogate searches use the unit-based path instead.
func boundedTextIndex(s, needle string, start, end int, reverse bool) int {
	if start > end {
		return -1
	}
	lo, hi, base := 0, len(s), 0
	units := 0
	for pos, r := range s {
		if units >= start && base < start {
			lo, base = pos, units
		}
		if units >= end || (needle != "" && r > 0xffff && units == end-1) {
			hi = pos
			break
		}
		units++
		if r > 0xffff {
			units++
		}
	}
	if needle == "" {
		if start <= units {
			return start
		}
		return -1
	}
	if base < start || lo >= hi {
		return -1
	}
	if pos := fullTextIndex(s[lo:hi], needle, reverse); pos >= 0 {
		return base + pos
	}
	return -1
}

func registerTextRanges(v *vm.VM) {
	const cls = "Landroid/text/TextUtils;"
	const seq = "Ljava/lang/CharSequence;"
	v.RegisterHostClass(cls, "Ljava/lang/Object;")
	null := func(v *vm.VM) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null CharSequence")
	}
	for _, spec := range []struct{ name, kind string }{{"indexOf", "C"}, {"indexOf", seq}, {"lastIndexOf", "C"}} {
		for _, extra := range []string{"", "I", "II"} {
			v.RegisterNative(cls, spec.name, "("+seq+spec.kind+extra+")I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
				if a[0].Ref == nil || spec.kind == seq && a[1].Ref == nil {
					return null(v)
				}
				const limit = 1<<31 - 1
				start, end := 0, limit
				reverse := spec.name == "lastIndexOf"
				if reverse {
					// lastIndexOf includes its upper bound.
					if len(a) > 2 {
						end = min(limit-1, int(a[len(a)-1].Int())) + 1
					}
					if len(a) > 3 {
						start = max(0, int(a[2].Int()))
					}
				} else {
					if len(a) > 2 {
						start = max(0, int(a[2].Int()))
					}
					if len(a) > 3 {
						end = int(a[3].Int())
					}
				}
				if a[0].Ref.GetUTF16() == nil {
					var needle string
					ok := false
					if spec.kind == seq {
						if a[1].Ref.GetUTF16() == nil {
							needle, ok = v.GoString(a[1].Ref), true
						}
					} else if c := rune(uint16(a[1].Int())); !utf16.IsSurrogate(c) {
						needle, ok = string(c), true
					}
					if ok {
						s := v.GoString(a[0].Ref)
						if start == 0 && end >= len(s) {
							return vm.IntVal(int32(fullTextIndex(s, needle, reverse))), nil
						}
						return vm.IntVal(int32(boundedTextIndex(s, needle, start, end, reverse))), nil
					}
				}
				s := readText16(v, a[0].Ref)
				end = min(end, s.size())
				if start > end {
					return vm.IntVal(-1), nil
				}
				if spec.kind == seq {
					return vm.IntVal(int32(s.index(readText16(v, a[1].Ref), start, end))), nil
				}
				return vm.IntVal(int32(s.indexChar(uint16(a[1].Int()), start, end, spec.name == "lastIndexOf"))), nil
			})
		}
	}
	v.RegisterNative(cls, "regionMatches", "("+seq+"I"+seq+"II)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil || a[2].Ref == nil {
			return null(v)
		}
		s, t := readText16(v, a[0].Ref), readText16(v, a[2].Ref)
		return vm.BoolVal(s.matches(int(a[1].Int()), t, int(a[3].Int()), int(a[4].Int()))), nil
	})
	v.RegisterNative(cls, "isEmpty", "("+seq+")Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(a[0].Ref == nil || len(v.GoString(a[0].Ref)) == 0), nil
	})
	v.RegisterNative(cls, "equals", "("+seq+seq+")Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		x, y := a[0].Ref, a[1].Ref
		if x == y || x == nil || y == nil {
			return vm.BoolVal(x == y), nil
		}
		if x.GetUTF16() == nil && y.GetUTF16() == nil {
			return vm.BoolVal(v.GoString(x) == v.GoString(y)), nil
		}
		s, t := readText16(v, x), readText16(v, y)
		return vm.BoolVal(s.size() == t.size() && s.matches(0, t, 0, s.size())), nil
	})
	v.RegisterNative(cls, "getTrimmedLength", "("+seq+")I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return null(v)
		}
		s := readText16(v, a[0].Ref)
		start, end := 0, s.size()
		for start < end && s.at(start) <= 0x20 {
			start++
		}
		for start < end && s.at(end-1) <= 0x20 {
			end--
		}
		return vm.IntVal(int32(end - start)), nil
	})
	v.RegisterNative(cls, "isDigitsOnly", "("+seq+")Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return null(v)
		}
		for _, r := range v.GoString(a[0].Ref) {
			if !unicode.IsDigit(r) {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	for _, name := range []string{"getOffsetBefore", "getOffsetAfter"} {
		v.RegisterNative(cls, name, "("+seq+"I)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return null(v)
			}
			s := readText16(v, a[0].Ref)
			i := int(a[1].Int())
			if i < 0 || i > s.size() {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "invalid offset")
			}
			if name == "getOffsetBefore" {
				i = max(0, i-1)
				if i > 0 && utf16.DecodeRune(rune(s.at(i-1)), rune(s.at(i))) != unicode.ReplacementChar {
					i--
				}
			} else {
				i = min(s.size(), i+1)
				if i < s.size() && utf16.DecodeRune(rune(s.at(i-1)), rune(s.at(i))) != unicode.ReplacementChar {
					i++
				}
			}
			return vm.IntVal(int32(i)), nil
		})
	}
	registerCharacterMirrors(v)
}
