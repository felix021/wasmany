package rt

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestTextRangeAPK(t *testing.T) {
	path := os.Getenv("WASMANY_TEXT_RANGE_APK")
	if path == "" {
		t.Skip("build mobile/tests/text-range and set WASMANY_TEXT_RANGE_APK")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEnv(vm.New(), NewVFS(""))
	if err = e.MountAPK(data); err != nil {
		t.Fatal(err)
	}
	if err = e.Boot(); err != nil {
		t.Fatal(err)
	}
	find := func(label string) *UINodeSnap {
		t.Helper()
		root := e.ExportUI().Root
		if root != nil {
			for _, c := range root.Children {
				if c.Text == label {
					return c
				}
			}
		}
		t.Fatalf("missing %q", label)
		return nil
	}
	find("UTF-16 ranges passed")
	if !e.TapView(find("Measure").ID) {
		t.Fatal("Measure tap rejected")
	}
	find("Dimensions passed")
}

func TestTextRangeSearch(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const cls = "Landroid/text/TextUtils;"
	const seq = "Ljava/lang/CharSequence;"
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	s := str("a🙂中🙂a")
	check := func(name, desc string, want int32, args ...vm.Val) {
		t.Helper()
		got, ex := v.CallStatic(cls, name, "("+seq+desc, args...)
		if ex != nil || got.Int() != want {
			t.Errorf("%s %s got %d %v, want %d", name, desc, got.Int(), ex, want)
		}
	}
	i := vm.IntVal
	for _, tc := range []struct {
		suffix           string
		bounds           []vm.Val
		first, last, sub int32
	}{
		{"", nil, 0, 6, 1}, {"I", []vm.Val{i(3)}, 6, 0, 4}, {"II", []vm.Val{i(1), i(6)}, -1, 6, 1},
		{"II", []vm.Val{i(5), i(2)}, -1, -1, -1}, {"II", []vm.Val{i(-1), i(99)}, 0, 6, 1},
	} {
		args := append([]vm.Val{s, i('a')}, tc.bounds...)
		check("indexOf", "C"+tc.suffix+")I", tc.first, args...)
		check("lastIndexOf", "C"+tc.suffix+")I", tc.last, args...)
		args[1] = str("🙂")
		check("indexOf", seq+tc.suffix+")I", tc.sub, args...)
	}
	check("indexOf", seq+"II)I", 2, s, str(""), i(2), i(2))
	check("getOffsetAfter", "I)I", 7, s, i(7))
	check("getOffsetBefore", "I)I", 0, s, i(0))
	check("isDigitsOnly", ")Z", 1, str("٩𝟙"))
	check("isDigitsOnly", ")Z", 0, str("1a"))
	check("isEmpty", ")Z", 1, vm.NullVal())
	raw := v.NewObject("Ljava/lang/String;")
	raw.SetUTF16([]uint16{0xd800, 'x', 'y'})
	check("indexOf", "C)I", 0, vm.RefVal(raw), i(0xd800))
	check("equals", seq+")Z", 0, vm.RefVal(raw), str("�xy"))
	check("regionMatches", "I"+seq+"II)Z", 0, s, i(1), s, i(2), i(2147483647))
	for _, name := range []string{"getOffsetAfter", "getOffsetBefore"} {
		if _, ex := v.CallStatic(cls, name, "("+seq+"I)I", s, i(-1)); ex == nil {
			t.Error("invalid offset accepted")
		}
	}
	if len(mirrorChars) != 428 {
		t.Fatal(len(mirrorChars))
	}
	for a, b := range mirrorChars {
		if mirrorChars[b] != a {
			t.Fatalf("asymmetric %x", a)
		}
	}
	array := v.NewArray("[C", 2)
	array.Ints()[1] = '('
	if _, ex := v.CallStatic("Landroid/text/AndroidCharacter;", "mirror", "([CII)Z", vm.RefVal(array), i(1), i(2147483647)); ex == nil || array.Ints()[1] != '(' {
		t.Error("invalid mirror range")
	}
}

func TestTextRangeBoundaries(t *testing.T) {
	v := vm.New()
	for _, s := range []string{"", "a中🙂a🙂", "🙂🙂文", "abcabc"} {
		raw := readText16(v, v.NewString(s))
		for _, term := range []string{"", "a", "中", "🙂", "🙂文", "abc"} {
			sub := readText16(v, v.NewString(term))
			for start := 0; start <= raw.size()+1; start++ {
				for end := start; end <= raw.size()+1; end++ {
					want := -1
					if start <= raw.size() {
						want = raw.index(sub, start, min(end, raw.size()))
					}
					if got := boundedTextIndex(s, term, start, end, false); got != want {
						t.Fatalf("%q %q [%d,%d) got %d want %d", s, term, start, end, got, want)
					}
				}
			}
		}
	}
}

func BenchmarkTextRange(b *testing.B) {
	for _, prefix := range []string{"a", "文"} {
		b.Run("full/"+prefix, func(b *testing.B) {
			hay := strings.Repeat(prefix, 8192) + "z"
			needle := strings.Repeat(prefix, 64) + "z"
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				if fullTextIndex(hay, needle, false) != 8128 {
					b.Fatal("wrong offset")
				}
			}
		})
		b.Run("bounded/"+prefix, func(b *testing.B) {
			hay := strings.Repeat(prefix, 8192) + "z"
			needle := strings.Repeat(prefix, 64) + "z"
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				if boundedTextIndex(hay, needle, 1, 8193, false) != 8128 {
					b.Fatal("wrong offset")
				}
			}
		})
	}
}
