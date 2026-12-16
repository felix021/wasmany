package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func BenchmarkJavaStringOps(b *testing.B) {
	e := NewEnv(vm.New(), NewVFS("com.wasmany.bench"))
	v := e.VM
	s1 := v.NewString("com.wasmany.runtime.performance.ObjectSlabLayoutBenchmark_2026")
	s2 := v.NewString("com.wasmany.runtime.performance.ObjectSlabLayoutBenchmark_2026")
	strCls := v.ResolveClass("Ljava/lang/String;")
	mLen := v.LookupVirtual(strCls, "length", "()I")
	mCharAt := v.LookupVirtual(strCls, "charAt", "(I)C")
	mHash := v.LookupVirtual(strCls, "hashCode", "()I")
	mEq := v.LookupVirtual(strCls, "equals", "(Ljava/lang/Object;)Z")
	idxArg := []vm.Val{vm.IntVal(32)}
	eqArg := []vm.Val{vm.RefVal(s2)}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r1, _ := mLen.Native(v, s1, nil)
		r2, _ := mCharAt.Native(v, s1, idxArg)
		r3, _ := mHash.Native(v, s1, nil)
		r4, _ := mEq.Native(v, s1, eqArg)
		if r1.Int() != 62 || r2.Int() != 'O' || r3.Int() == 0 || !r4.Bool() {
			b.Fatalf("unexpected string op result: len=%d ch=%d hash=%d eq=%v", r1.Int(), r2.Int(), r3.Int(), r4.Bool())
		}
	}
}
