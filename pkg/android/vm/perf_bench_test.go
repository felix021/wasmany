package vm

import (
	"runtime"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// buildBenchVM constructs an in-memory DEX class hierarchy with real Dalvik bytecode:
//   - BaseNode: fields `id` (I), `weight` (I); virtual method `eval()I` returning id + weight
//   - SubNode extends BaseNode: fields `next` (Lbench/SubNode;), `tag` (Ljava/lang/String;), `extra` (J);
//     static field `TOTAL` (I);
//     `<init>(IILbench/SubNode;Ljava/lang/String;)V`
//     virtual override `eval()I` returning super.id + weight + int(extra)
//     static `runBench(I)I`: allocates N SubNode objects in a linked chain, updates static TOTAL,
//     checks `instance-of` + `check-cast`, and traverses the chain calling virtual `eval()I`.
func buildBenchVM() (*VM, *Method) {
	v := New()
	df := &dex.File{
		Strings: []string{
			"Lbench/BaseNode;",
			"Lbench/SubNode;",
			"Ljava/lang/Object;",
			"Ljava/lang/String;",
			"id",
			"weight",
			"next",
			"tag",
			"extra",
			"TOTAL",
			"<init>",
			"eval",
			"runBench",
			"node-tag-alpha",
		},
		Types: []string{
			"Lbench/BaseNode;",   // 0
			"Lbench/SubNode;",    // 1
			"Ljava/lang/Object;", // 2
			"Ljava/lang/String;", // 3
			"I",                  // 4
			"J",                  // 5
			"V",                  // 6
		},
		Fields: []dex.FieldID{
			{Class: "Lbench/BaseNode;", Type: "I", Name: "id"},                  // 0
			{Class: "Lbench/BaseNode;", Type: "I", Name: "weight"},              // 1
			{Class: "Lbench/SubNode;", Type: "Lbench/SubNode;", Name: "next"},   // 2
			{Class: "Lbench/SubNode;", Type: "Ljava/lang/String;", Name: "tag"}, // 3
			{Class: "Lbench/SubNode;", Type: "J", Name: "extra"},                // 4
			{Class: "Lbench/SubNode;", Type: "I", Name: "TOTAL"},                // 5
		},
		Methods: []dex.MethodID{
			{
				Class:      "Lbench/BaseNode;",
				Name:       "<init>",
				Descriptor: "(II)V",
				Proto:      dex.Proto{ReturnType: "V", Params: []string{"I", "I"}},
			}, // 0
			{
				Class:      "Lbench/BaseNode;",
				Name:       "eval",
				Descriptor: "()I",
				Proto:      dex.Proto{ReturnType: "I", Params: nil},
			}, // 1
			{
				Class:      "Lbench/SubNode;",
				Name:       "<init>",
				Descriptor: "(IILbench/SubNode;Ljava/lang/String;)V",
				Proto:      dex.Proto{ReturnType: "V", Params: []string{"I", "I", "Lbench/SubNode;", "Ljava/lang/String;"}},
			}, // 2
			{
				Class:      "Lbench/SubNode;",
				Name:       "eval",
				Descriptor: "()I",
				Proto:      dex.Proto{ReturnType: "I", Params: nil},
			}, // 3
			{
				Class:      "Lbench/SubNode;",
				Name:       "runBench",
				Descriptor: "(I)I",
				Proto:      dex.Proto{ReturnType: "I", Params: []string{"I"}},
			}, // 4
		},
	}

	baseInitCode := &dex.CodeItem{
		RegistersSize: 3,
		InsSize:       3,
		Insns:         []uint16{0x0159, 0x0000, 0x0259, 0x0001, 0x000e},
	}
	baseEvalCode := &dex.CodeItem{
		RegistersSize: 3,
		InsSize:       1,
		Insns:         []uint16{0x2052, 0x0000, 0x2152, 0x0001, 0x10b0, 0x000f},
	}
	subInitCode := &dex.CodeItem{
		RegistersSize: 7,
		InsSize:       5,
		Insns: []uint16{
			0x3070, 0x0000, 0x0432,
			0x255b, 0x0002,
			0x265b, 0x0003,
			0x3081,
			0x205a, 0x0004,
			0x000e,
		},
	}
	subEvalCode := &dex.CodeItem{
		RegistersSize: 4,
		InsSize:       1,
		Insns: []uint16{
			0x3052, 0x0000,
			0x3152, 0x0001,
			0x10b0,
			0x3153, 0x0004,
			0x1184,
			0x10b0,
			0x000f,
		},
	}
	runBenchCode := &dex.CodeItem{
		RegistersSize: 8,
		InsSize:       1,
		Insns: []uint16{
			0x0012,
			0x0112,
			0x0212,
			0x7135, 0x0011,
			0x051a, 0x000d,
			0x04d8, 0x0301,
			0x0322, 0x0001,
			0x5570, 0x0002, 0x0413,
			0x3007,
			0x01d8, 0x0101,
			0x0167, 0x0005,
			0xf028,
			0x0038, 0x000e,
			0x001f, 0x0000,
			0x0620, 0x0001,
			0x106e, 0x0001, 0x0000,
			0x060a,
			0x62b0,
			0x0054, 0x0002,
			0xf328,
			0x0660, 0x0005,
			0x62b0,
			0x020f,
		},
	}

	df.Classes = []*dex.ClassDef{
		{
			Descriptor: "Lbench/BaseNode;",
			SuperClass: "Ljava/lang/Object;",
			InstanceFields: []dex.EncodedField{
				{ID: df.Fields[0], AccessFlags: dex.AccPublic},
				{ID: df.Fields[1], AccessFlags: dex.AccPublic},
			},
			DirectMethods: []dex.EncodedMethod{
				{ID: df.Methods[0], AccessFlags: dex.AccPublic | dex.AccConstructor, Code: baseInitCode, Dex: df},
			},
			VirtualMethods: []dex.EncodedMethod{
				{ID: df.Methods[1], AccessFlags: dex.AccPublic, Code: baseEvalCode, Dex: df},
			},
		},
		{
			Descriptor: "Lbench/SubNode;",
			SuperClass: "Lbench/BaseNode;",
			StaticFields: []dex.EncodedField{
				{ID: df.Fields[5], AccessFlags: dex.AccPublic | dex.AccStatic},
			},
			InstanceFields: []dex.EncodedField{
				{ID: df.Fields[2], AccessFlags: dex.AccPublic},
				{ID: df.Fields[3], AccessFlags: dex.AccPublic},
				{ID: df.Fields[4], AccessFlags: dex.AccPublic},
			},
			DirectMethods: []dex.EncodedMethod{
				{ID: df.Methods[2], AccessFlags: dex.AccPublic | dex.AccConstructor, Code: subInitCode, Dex: df},
				{ID: df.Methods[4], AccessFlags: dex.AccPublic | dex.AccStatic, Code: runBenchCode, Dex: df},
			},
			VirtualMethods: []dex.EncodedMethod{
				{ID: df.Methods[3], AccessFlags: dex.AccPublic, Code: subEvalCode, Dex: df},
			},
		},
	}

	v.LoadDex(df)
	v.MaxSteps = 0
	v.DisableCpp = true // measure pure Go Java Object & Dalvik OOP interpreter directly
	m := v.LookupDirectOrStatic("Lbench/SubNode;", "runBench", "(I)I")
	return v, m
}

func TestDalvikOOPBenchCorrectness(t *testing.T) {
	v, m := buildBenchVM()
	if m == nil {
		t.Fatal("runBench method not found")
	}
	res, exc := v.ExecMethod(m, nil, []Val{IntVal(100)})
	if exc != nil {
		t.Fatalf("unexpected exception: %s", v.FormatException(exc))
	}
	if res.Int() != 15250 {
		t.Fatalf("expected 15250, got %d", res.Int())
	}
}

func BenchmarkObjectAllocAndFieldRW(b *testing.B) {
	v, _ := buildBenchVM()
	b.ReportAllocs()
	b.ResetTimer()
	var sink int32
	for i := 0; i < b.N; i++ {
		obj := v.NewObject("Lbench/SubNode;")
		obj.SetField("Lbench/BaseNode;.id", IntVal(int32(i)))
		obj.SetField("Lbench/BaseNode;.weight", IntVal(42))
		obj.SetField("Lbench/SubNode;.extra", LongVal(7))
		sink += obj.GetField("Lbench/BaseNode;.id").Int() +
			obj.GetField("Lbench/BaseNode;.weight").Int() +
			int32(obj.GetField("Lbench/SubNode;.extra").Long())
	}
	if sink == 0x7fffffff {
		b.Log(sink)
	}
}

func BenchmarkDalvikOOPGraph200(b *testing.B) {
	v, m := buildBenchVM()
	args := []Val{IntVal(200)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, exc := v.ExecMethod(m, nil, args)
		if exc != nil || res.Int() != 60500 {
			b.Fatalf("bad result=%d exc=%v", res.Int(), exc)
		}
	}
}

func TestMeasureLiveHeapPerObject(t *testing.T) {
	v, _ := buildBenchVM()
	const count = 50000
	objs := make([]*Object, count)
	runtime.GC()
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	for i := 0; i < count; i++ {
		o := v.NewObject("Lbench/SubNode;")
		o.SetField("Lbench/BaseNode;.id", IntVal(int32(i)))
		o.SetField("Lbench/BaseNode;.weight", IntVal(int32(i+1)))
		o.SetField("Lbench/SubNode;.extra", LongVal(int64(i)))
		objs[i] = o
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m1)
	liveBytes := int64(m1.HeapAlloc) - int64(m0.HeapAlloc)
	totalAllocBytes := int64(m1.TotalAlloc - m0.TotalAlloc)
	mallocs := int64(m1.Mallocs - m0.Mallocs)
	t.Logf("50,000 SubNode objects: TotalAlloc=%d B (%.1f B/obj), LiveHeap=%d B (%.1f B/obj), Mallocs=%d (%.2f allocs/obj)",
		totalAllocBytes, float64(totalAllocBytes)/count,
		liveBytes, float64(liveBytes)/count,
		mallocs, float64(mallocs)/count)
	runtime.KeepAlive(objs)
}
