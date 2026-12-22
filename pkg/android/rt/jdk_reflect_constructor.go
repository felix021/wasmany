package rt

import (
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func isPublicReflectConstructor(m *vm.Method) bool {
	// Host registrations omit access flags for public framework methods.
	return m.AccessFlags&dex.AccPublic != 0 || (m.Class.IsHost && m.AccessFlags == 0)
}

func reflectConstructorArg(v *vm.VM, scope *vm.ClassScope, target string, arg *vm.Object) (vm.Val, bool) {
	if len(target) != 1 {
		if arg == nil {
			return vm.NullVal(), true
		}
		actual := arg.Class.Descriptor
		expected := target
		for strings.HasPrefix(actual, "[") && strings.HasPrefix(expected, "[") {
			actual, expected = actual[1:], expected[1:]
		}
		if len(actual) == 1 || len(expected) == 1 {
			return vm.RefVal(arg), actual == expected
		}
		return vm.RefVal(arg), v.IsAssignableFrom(arg.Class, v.ResolveClassInScope(scope, target))
	}
	if arg == nil {
		return vm.NullVal(), false
	}
	var allowed string
	switch arg.Class.Descriptor {
	case "Ljava/lang/Boolean;":
		allowed = "Z"
	case "Ljava/lang/Byte;":
		allowed = "BSIJFD"
	case "Ljava/lang/Short;":
		allowed = "SIJFD"
	case "Ljava/lang/Character;":
		allowed = "CIJFD"
	case "Ljava/lang/Integer;":
		allowed = "IJFD"
	case "Ljava/lang/Long;":
		allowed = "JFD"
	case "Ljava/lang/Float;":
		allowed = "FD"
	case "Ljava/lang/Double;":
		allowed = "D"
	}
	if !strings.Contains(allowed, target) {
		return vm.NullVal(), false
	}
	// Decode the source float as float32 before widening it to float64.
	if target == "D" && allowed == "FD" {
		return vm.DoubleVal(float64(vm.UnboxValue("F", arg).Float())), true
	}
	return vm.UnboxValue(target, arg), true
}
