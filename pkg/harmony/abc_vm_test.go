package harmony

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

// buildMinimalCompiledABC constructs a valid PANDA\0\0\0 .abc binary containing a Stage-model
// page class (Lpages/Index;) with constructor + initialRender() + onClick() Panda bytecode
// (and zero .ets source files) to verify native Panda bytecode execution.
func buildMinimalCompiledABC() []byte { return buildPageABC("button") }
func buildPageABC(page string) []byte {
	var buf bytes.Buffer
	buf.Write(make([]byte, 60)) // header placeholder

	writeStr := func(s string) uint32 {
		off := uint32(buf.Len())
		// ULEB128 utf16_len<<1 | 1 (ASCII flag)
		v := uint32(len(s)<<1) | 1
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if v != 0 {
				buf.WriteByte(b | 0x80)
			} else {
				buf.WriteByte(b)
				break
			}
		}
		buf.WriteString(s)
		buf.WriteByte(0)
		return off
	}

	sCls := writeStr("Lpages/Index;")
	sCtor := writeStr("func_main_0")
	sRender := writeStr("#~@0>#initialRender")
	sClick := writeStr("onBtnClick")
	sCol := writeStr("Column")
	sCreate := writeStr("create")
	sPop := writeStr("pop")
	sText := writeStr("Text")
	sBtn := writeStr("Button")
	sCreateLbl := writeStr("createWithLabel")
	sOnClick := writeStr("onClick")
	sCount := writeStr("count")
	sTitle := writeStr("Panda Bytecode Count: ")
	sBtnTxt := writeStr("+1 via Panda ABC")

	// Entity table (index 0..11) -> will be populated after method headers are written
	entityTable := []uint32{
		sCol,       // 0
		sCreate,    // 1
		sPop,       // 2
		sText,      // 3
		sBtn,       // 4
		sCreateLbl, // 5
		sOnClick,   // 6
		sCount,     // 7
		sTitle,     // 8
		sBtnTxt,    // 9
		0,          // 10 -> onBtnClick method offset!
	}

	if page == "gesture" {
		entityTable = append(entityTable, writeStr("PanGesture"), writeStr("onActionEnd"), writeStr("offsetX"), writeStr("TapGesture"), writeStr("onAction"), writeStr("onActionUpdate"))
	}
	if page == "list" {
		name := writeStr("forEachUpdateFunction")
		off := uint32(buf.Len())
		// Each integer literal contributes one type tag and one payload.
		binary.Write(&buf, binary.LittleEndian, uint32(1000))
		for i := 0; i < 500; i++ {
			buf.WriteByte(2)
			binary.Write(&buf, binary.LittleEndian, uint32(i+1000))
		}
		entityTable = append(entityTable, name, off)
	}
	if page == "preferences" {
		entityTable[8] = writeStr("Launch ")
		entityTable = append(entityTable, writeStr("PersistentStorage"), writeStr("persistProp"), writeStr("AppStorage"), writeStr("get"), writeStr("set"))
	}
	if page == "native" {
		entityTable[8] = writeStr("Native count: ")
		entityTable[9] = writeStr("Add two")
		entityTable = append(entityTable, writeStr("next"))
	}
	if page == "drawing" {
		entityTable = append(entityTable, writeStr("render"), writeStr("Image"))
	}
	if page == "ime" {
		entityTable = append(entityTable, writeStr("getController"), writeStr("attach"), writeStr("on"), writeStr("insertText"), writeStr("deleteLeft"), writeStr("deleteRight"))
		entityTable[8] = writeStr("Input event: ")
	}
	// Bytecode for constructor: this.count = 10
	// ldai 10; stobjbyname ic=0, id=7(count), v0; returnundefined
	ctorCodeOff := uint32(buf.Len())
	ctorIns := []byte{
		0x62, 10, 0, 0, 0, // ldai 10
		0x4a, 0, 7, 0, // stthisbyname count
		0x65, // returnundefined
	}
	if page == "preferences" {
		// PersistentStorage.persistProp("count",0)
		// this.count = AppStorage.get("count")+1
		// AppStorage.set("count",this.count)
		ctorIns = []byte{
			0x3e, 7, 0, 0x61, 1, 0x62, 0, 0, 0, 0, 0x61, 2,
			0x3f, 0, 11, 0, 0x61, 0, 0x42, 0, 12, 0, 0x2f, 0, 0, 1, 2,
			0x3f, 0, 13, 0, 0x61, 0, 0x42, 0, 14, 0, 0x2e, 0, 0, 1,
			0x21, 0, 0x61, 2, 0x4a, 0, 7, 0,
			0x60, 0, 0x42, 0, 15, 0, 0x2f, 0, 0, 1, 2, 0x65,
		}
	}
	if page == "ime" {
		// controller.attach(true, {}), then subscribe to three edit events.
		ctorIns = []byte{0xfb, 0x15, 0, 0x61, 0, 0x42, 0, 11, 0, 0x2d, 0, 0, 0x61, 0,
			2, 0x61, 1, 4, 0x61, 2, 0x60, 0, 0x42, 0, 12, 0, 0x2f, 0, 0, 1, 2,
			0x33, 0, 10, 0, 1, 0x61, 2}
		for _, event := range []byte{14, 15, 16} {
			ctorIns = append(ctorIns, 0x3e, event, 0, 0x61, 1, 0x60, 0, 0x42, 0, 13, 0, 0x2f, 0, 0, 1, 2)
		}
		ctorIns = append(ctorIns, 0x65)
	}
	if page == "modules" {
		// this.count = Counter.next()
		ctorIns = []byte{0xfb, 0x15, 0, 0x61, 0, 0x42, 0, 11, 0, 0x2d, 0, 0, 0x4a, 0, 7, 0, 0x65}
	}
	if page == "route" {
		// Define a ViewPU class, install the two halves of count, and register
		// a route factory that closes over the class in lexical slot zero.
		ctorIns = []byte{
			9, 1, 0x3f, 0, 11, 0, 0x61, 0, 0x35, 0, 12, 0, 13, 0, 0, 0, 0, 0x3d, 0,
			0x42, 0, 14, 0, 0x61, 0, 0x3e, 7, 0, 0x61, 1,
			0x60, 0, 0x34, 0, 15, 0, 0, 0x61, 2, 0x03, 0xbc, 0, 1, 2, 3,
			0x60, 0, 0x34, 0, 16, 0, 1, 0x61, 2, 0x03, 0xbc, 0, 1, 3, 2,
			0x33, 0, 17, 0, 0, 0x61, 0, 0x3f, 0, 18, 0, 0x2a, 0, 0, 0x65,
		}
	}
	nativeStep := func(step byte) []byte {
		// this.count = counter.next(step)
		return []byte{0x62, step, 0, 0, 0, 0x61, 1, 0xfb, 0x15, 0, 0x61, 0, 0x42, 0, 11, 0, 0x2e, 0, 0, 1, 0x4a, 0, 7, 0, 0x65}
	}
	if page == "native" {
		ctorIns = nativeStep(1)
	}
	if page == "drawing" {
		// this.count = drawing.render()
		ctorIns = []byte{0xfb, 0x15, 0, 0x61, 0, 0x42, 0, 11, 0, 0x2d, 0, 0, 0x4a, 0, 7, 0, 0x65}
	}
	buf.Write([]byte{4, 1, byte(len(ctorIns)), 0})
	buf.Write(ctorIns)

	// Bytecode for onBtnClick: this.count = this.count + 1
	clickCodeOff := uint32(buf.Len())
	clickIns := []byte{
		0x49, 0, 7, 0, // ldthisbyname id=7 (count)
		0x61, 1, // sta v1
		0x62, 1, 0, 0, 0, // ldai 1
		0x0a, 0, 1, // add2 v1 + acc
		0x4a, 0, 7, 0, // stthisbyname count
		0x65, // returnundefined
	}
	if page == "modules" {
		clickIns = []byte{0xfd, 0x11, 0, 0, 0x61, 0, 0x42, 0, 11, 0, 0x2d, 0, 0, 0x4a, 0, 7, 0, 0x65}
	}
	if page == "ime" {
		clickIns = []byte{0x60, 7, 0x4a, 0, 7, 0, 0x65}
	}
	if page == "gesture" {
		// this.count = event.offsetX
		clickIns = []byte{0x60, 7, 0x42, 0, 13, 0, 0x4a, 0, 7, 0, 0x65}
	}
	if page == "list" {
		// The item builder receives the value in v7 and calls Text.create(value).
		clickIns = []byte{0x3f, 0, 3, 0, 0x61, 1, 0x42, 0, 1, 0, 0x2e, 0, 1, 7, 0x65}
	}
	if page == "native" {
		clickIns = nativeStep(2)
	}
	buf.Write([]byte{4, 4, byte(len(clickIns)), 0})
	buf.Write(clickIns)

	// Bytecode for initialRender:
	// Column.create();
	// Text.create("Panda Bytecode Count: " + this.count);
	// Button.createWithLabel("+1 via Panda ABC");
	// Button.onClick(definefunc #10);
	// Column.pop();
	renderCodeOff := uint32(buf.Len())
	renderIns := []byte{
		0x3f, 0, 0, 0, // tryldglobalbyname Column (id=0)
		0x61, 1, // sta v1
		0x42, 0, 1, 0, // ldobjbyname create (id=1)
		0x2d, 0, 1, // callthis0 v1

		0x3e, 8, 0, // lda.str "Panda Bytecode Count: " (id=8)
		0x61, 2, // sta v2
		0x49, 0, 7, 0, // ldthisbyname count (id=7)
		0x0a, 0, 2, // add2 v2 + acc
		0x61, 3, // sta v3
		0x3f, 0, 3, 0, // tryldglobalbyname Text (id=3)
		0x61, 1, // sta v1
		0x42, 0, 1, 0, // ldobjbyname create (id=1)
		0x2e, 0, 1, 3, // callthis1 v1, v3

		0x3e, 9, 0, // lda.str "+1 via Panda ABC" (id=9)
		0x61, 3, // sta v3
		0x3f, 0, 4, 0, // tryldglobalbyname Button (id=4)
		0x61, 1, // sta v1
		0x42, 0, 5, 0, // ldobjbyname createWithLabel (id=5)
		0x2e, 0, 1, 3, // callthis1 v1, v3

		0x33, 0, 10, 0, 0, // definefunc method id=10
		0x61, 4, // sta v4
		0x3f, 0, 4, 0, // tryldglobalbyname Button (id=4)
		0x61, 1, // sta v1
		0x42, 0, 6, 0, // ldobjbyname onClick (id=6)
		0x2e, 0, 1, 4, // callthis1 v1, v4

		0x3f, 0, 0, 0, // tryldglobalbyname Column (id=0)
		0x61, 1, // sta v1
		0x42, 0, 2, 0, // ldobjbyname pop (id=2)
		0x2d, 0, 1, // callthis0 v1
		0x65, // returnundefined
	}
	if page == "gesture" {
		// Attach a pan recognizer to Column before creating its Text child.
		call := func(comp, method byte, callback bool) []byte {
			code := []byte{0x3f, 0, comp, 0, 0x61, 1, 0x42, 0, method, 0}
			if callback {
				return append(code, 0x2e, 0, 1, 4)
			}
			return append(code, 0x2d, 0, 1)
		}
		gestures := []byte{0x33, 0, 10, 0, 1, 0x61, 4}
		gestures = append(gestures, call(11, 1, false)...)
		gestures = append(gestures, call(11, 16, true)...)
		gestures = append(gestures, call(11, 12, true)...)
		gestures = append(gestures, call(11, 2, false)...)
		text := renderIns[13:bytes.Index(renderIns, []byte{0x3e, 9, 0})]
		renderIns = append(renderIns[:13:13], gestures...)
		renderIns = append(renderIns, text...)
		renderIns = append(renderIns, call(14, 1, false)...)
		renderIns = append(renderIns, call(14, 15, true)...)
		renderIns = append(renderIns, call(14, 2, false)...)
		renderIns = append(renderIns, call(0, 2, false)...)
		renderIns = append(renderIns, 0x65)
	}
	if page == "list" {
		// this.forEachUpdateFunction(elementId, literalArray, itemBuilder)
		renderIns = []byte{0x06, 0, 12, 0, 0x61, 1, 0x33, 0, 10, 0, 1, 0x61, 2, 0x49, 0, 11, 0, 0x30, 0, 10, 0, 1, 2, 0x65}
	}
	if page == "drawing" {
		// Column.create(); Image.create(this.count); Column.pop().
		renderIns = []byte{
			0x3f, 0, 0, 0, 0x61, 1, 0x42, 0, 1, 0, 0x2d, 0, 1,
			0x49, 0, 7, 0, 0x61, 2,
			0x3f, 0, 12, 0, 0x61, 1, 0x42, 0, 1, 0, 0x2e, 0, 1, 2,
			0x3f, 0, 0, 0, 0x61, 1, 0x42, 0, 2, 0, 0x2d, 0, 1, 0x65,
		}
	}
	buf.Write([]byte{8, 1})
	if len(renderIns) >= 128 {
		buf.Write([]byte{byte(len(renderIns)) | 128, byte(len(renderIns) >> 7)})
	} else {
		buf.WriteByte(byte(len(renderIns)))
	}
	buf.WriteByte(0)
	buf.Write(renderIns)

	// Class definition at sCls? Wait: Panda class starts WITH its class name MUTF-8 string!
	var moduleOff, record, field uint32
	if page == "modules" {
		field = writeStr("moduleRecordIdx")
		moduleOff, record = writeCounterModule(&buf, writeStr, field, &entityTable)
	}
	if page == "ime" || page == "native" || page == "drawing" {
		field = writeStr("moduleRecordIdx")
		source, key, local := writeStr("@ohos:inputMethod"), writeStr("default"), writeStr("inputMethod")
		if page == "native" {
			source, local = writeStr("@app:org.example/entry/counter"), writeStr("counter")
		}
		if page == "drawing" {
			source, local = writeStr("@app:org.example/entry/drawing"), writeStr("drawing")
		}
		record = uint32(buf.Len())
		binary.Write(&buf, binary.LittleEndian, []uint32{0, 1, source, 1, local, key})
		buf.Write(make([]byte, 18))
	}
	var routeMethods [][2]uint32
	var renderKey, appearKey uint32
	if page == "route" {
		entityTable = append(entityTable, writeStr("ViewPU"), 0, 0, writeStr("prototype"), 0, 0, 0, writeStr("registerNamedRoute"), writeStr("__count"))
		renderKey, appearKey = writeStr("initialRender"), writeStr("aboutToAppear")
		method := func(name string, ins ...byte) {
			nameOff := writeStr(name)
			routeMethods = append(routeMethods, [2]uint32{nameOff, uint32(buf.Len())})
			buf.Write([]byte{2, 4, byte(len(ins)), 0})
			buf.Write(ins)
		}
		method("Index", 0x32, 0, 0, 0, 0x62, 70, 0, 0, 0, 0x4a, 0, 19, 0, 0x65)
		method("readCount", 0x49, 0, 19, 0, 0x64)
		method("writeCount", 0x60, 5, 0x4a, 0, 19, 0, 0x65)
		moduleOff = writeStageAbility(&buf, writeStr, &entityTable)
		method("open", 0x3c, 0, 0x61, 0, 0x08, 0, 1, 0, 0x64)
	}
	clsOff := writeStr("Lpages/Index;")
	_ = sCls
	var u32 [4]byte
	buf.Write(u32[:]) // super_class_off = 0
	buf.Write([]byte{1, 1, byte(3 + len(routeMethods))})
	buf.Write([]byte{2, 4, 0}) // source language
	if page == "modules" || page == "ime" || page == "native" || page == "drawing" {
		writeModuleField(&buf, field, record)
	} else {
		buf.Write(make([]byte, 8))
		buf.Write([]byte{0, 1, 0x80, 1, 0}) // integer field with a multibyte value
	}

	writeMethod := func(nameOff, codeOff uint32) uint32 {
		mOff := uint32(buf.Len())
		buf.Write(u32[:]) // class_idx + proto_idx
		binary.LittleEndian.PutUint32(u32[:], nameOff)
		buf.Write(u32[:])
		buf.WriteByte(1) // access_flags
		buf.WriteByte(1) // tag 1 = CODE
		binary.LittleEndian.PutUint32(u32[:], codeOff)
		buf.Write(u32[:])
		buf.Write([]byte{2, 4, 5, 0, 0, 0, 0, 6, 0, 0, 0, 0, 0}) // language, debug info, annotation, end
		return mOff
	}
	_ = writeMethod(sCtor, ctorCodeOff)
	clickMethodOff := writeMethod(sClick, clickCodeOff)
	renderOff := writeMethod(sRender, renderCodeOff)
	if page == "route" {
		for i, slot := range []int{12, 15, 16, 17} {
			entityTable[slot] = writeMethod(routeMethods[i][0], routeMethods[i][1])
		}
		entityTable[13] = uint32(buf.Len())
		word := func(n uint32) { binary.Write(&buf, binary.LittleEndian, n) }
		word(14)
		for _, pair := range [][2]uint32{{renderKey, renderOff}, {appearKey, clickMethodOff}} {
			buf.WriteByte(5)
			word(pair[0])
			buf.WriteByte(6)
			word(pair[1])
			buf.Write([]byte{9, 0, 0})
		}
		buf.WriteByte(2)
		word(2)
	}
	entityTable[10] = clickMethodOff

	classIdxOff := uint32(buf.Len())
	binary.LittleEndian.PutUint32(u32[:], clsOff)
	buf.Write(u32[:])

	classCount := uint32(1)
	if moduleOff != 0 {
		binary.Write(&buf, binary.LittleEndian, moduleOff)
		classCount++
	}
	methodIdxOff := uint32(buf.Len())
	for _, ent := range entityTable {
		binary.LittleEndian.PutUint32(u32[:], ent)
		buf.Write(u32[:])
	}

	indexSecOff := uint32(buf.Len())
	var idxHdr [40]byte
	binary.LittleEndian.PutUint32(idxHdr[0:4], 0)
	binary.LittleEndian.PutUint32(idxHdr[4:8], uint32(buf.Len()+64))
	binary.LittleEndian.PutUint32(idxHdr[8:12], classCount)
	binary.LittleEndian.PutUint32(idxHdr[12:16], classIdxOff)
	binary.LittleEndian.PutUint32(idxHdr[16:20], uint32(len(entityTable)))
	binary.LittleEndian.PutUint32(idxHdr[20:24], methodIdxOff)
	buf.Write(idxHdr[:])

	out := buf.Bytes()
	copy(out[0:8], "PANDA\x00\x00\x00")
	copy(out[12:16], []byte{12, 0, 2, 0})
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[28:32], classCount)
	binary.LittleEndian.PutUint32(out[32:36], classIdxOff)
	binary.LittleEndian.PutUint32(out[52:56], 1)
	binary.LittleEndian.PutUint32(out[56:60], indexSecOff)
	return out
}

func TestCompiledPandaABCExecutionInHPA(t *testing.T) {
	var innerHAP bytes.Buffer
	zw := zip.NewWriter(&innerHAP)
	f1, _ := zw.Create("module.json")
	_, _ = f1.Write([]byte(`{"app":{"bundleName":"com.wasmany.abc.demo","versionName":"1.0.0","versionCode":1,"targetAPIVersion":12,"label":"Panda ABC App"},"module":{"name":"entry","type":"entry","mainElement":"EntryAbility","virtualMachine":"ark12.0.2.0"}}`))
	f2, _ := zw.Create("ets/modules.abc")
	_, _ = f2.Write(buildMinimalCompiledABC())
	_ = zw.Close()

	var outerHPA bytes.Buffer
	oz := zip.NewWriter(&outerHPA)
	p1, _ := oz.Create("pack.info")
	_, _ = p1.Write([]byte(`{"summary":{"app":{"bundleName":"com.wasmany.abc.demo"}}}`))
	p2, _ := oz.Create("entry.hap")
	_, _ = p2.Write(innerHAP.Bytes())
	_ = oz.Close()

	rt, err := NewRuntime(outerHPA.Bytes(), "demo.hpa")
	if err != nil {
		t.Fatalf("NewRuntime(.hpa): %v", err)
	}
	snap := rt.ExportUI()
	if snap.PackageFormat != "hpa" || snap.ABCClassCount != 1 {
		t.Fatalf("unexpected HPA metadata: fmt=%s classes=%d", snap.PackageFormat, snap.ABCClassCount)
	}
	// Verify constructor + initialRender produced "Panda Bytecode Count: 10" and a Button
	var foundText string
	var btnAction string
	var walk func(n HarmonyNode)
	walk = func(n HarmonyNode) {
		if n.Type == "Text" && foundText == "" {
			foundText = n.Text
		}
		if n.Type == "Button" && btnAction == "" {
			btnAction = n.Action
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(snap.Root)
	if foundText != "Panda Bytecode Count: 10" {
		t.Fatalf("expected initialRender text 'Panda Bytecode Count: 10', got %q", foundText)
	}
	if btnAction == "" {
		t.Fatalf("expected Button action from Panda .abc initialRender")
	}

	// Click button -> executes Panda .abc closure onBtnClick (this.count = 10 + 1 = 11)
	snap2 := rt.DispatchAction(btnAction, "")
	foundText = ""
	walk(snap2.Root)
	if foundText != "Panda Bytecode Count: 11" {
		t.Fatalf("expected post-click text 'Panda Bytecode Count: 11', got %q", foundText)
	}
}

func BenchmarkPandaMethodLookup(b *testing.B) {
	pf := &PandaFile{Classes: make([]PandaClass, 256)}
	for i := range pf.Classes {
		methods := make([]PandaMethod, 32)
		for j := range methods {
			methods[j].MethodOff = uint32(i*32 + j + 1)
		}
		pf.Classes[i].Methods = methods
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if pf.findMethodByOffset(uint32(i%8192+1)) == nil {
			b.Fatal("missing method")
		}
	}
}

func TestArkLexicalCaptureAndBranch(t *testing.T) {
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	m := &pf.Classes[0].Methods[1]
	m.Code = []byte{
		0x3c, 0x10, // slot 1 of defining scope
		0x61, 0, // sta v0
		0x60, 7, // first explicit argument (4 locals + 3 hidden)
		0x0a, 0, 0,
		0x3d, 0x10,
		0x64,
	}
	ctx := &pandaExecCtx{pf: pf, thisProps: map[string]pandaVal{}}
	factory := &PandaMethod{Code: []byte{
		0xb6, 2, 0, 0,
		0x62, 20, 0, 0, 0,
		0x3d, 0x10,
		0x33, 0, 10, 0, 1,
		0x64,
	}}
	fn := ctx.execPandaMethod(factory, 0)
	second := ctx.execPandaMethod(factory, 0)
	for i, f := range []pandaVal{fn, fn, second} {
		got := ctx.invoke(f, 0, pandaVal{kind: pvInt, i: 2})
		if got.i != []int64{22, 24, 22}[i] || ctx.unsupported != "" {
			t.Fatalf("capture %d got %+v %s", i, got, ctx.unsupported)
		}
	}
	branch := &PandaMethod{Code: []byte{3, 0x50, 4, 0, 0xff, 0x62, 9, 0, 0, 0, 0x61, 1, 0x44, 0x12, 0x60, 2, 0x64}}
	if v := ctx.execPandaMethod(branch, 0); v.i != 9 || ctx.unsupported != "" {
		t.Fatalf("branch %+v %s", v, ctx.unsupported)
	}
}

func TestArkOperandBoundaries(t *testing.T) {
	for _, ins := range [][]byte{{0x33, 1}, {0x4e, 1}, {0x63, 1}, {0x3c, 0}, {0x31, 0, 3, 255}, {0x4d, 0}} {
		ctx := pandaExecCtx{}
		ctx.execPandaMethod(&PandaMethod{Code: ins}, 0)
		if ctx.unsupported == "" {
			t.Fatalf("accepted %x", ins)
		}
	}
	// The immediate includes bytes that resemble a string load.
	_, ops := scanArkTSBytecode([]byte{0, 7, 'R', 'o', 'w', 0}, []byte{0x62, 0x3e, 0, 0, 0, 0x65}, 0, func(uint32, uint16) uint32 { return 1 })
	if len(ops) != 0 {
		t.Fatalf("interpreted immediate as opcode: %v", ops)
	}
}

func TestModuleReexports(t *testing.T) {
	var data bytes.Buffer
	data.WriteByte(0)
	str := func(s string) uint32 {
		off := uint32(data.Len())
		data.WriteByte(byte(len(s)*2 + 1))
		data.WriteString(s)
		data.WriteByte(0)
		return off
	}
	word := func(v ...uint32) {
		for _, n := range v {
			binary.Write(&data, binary.LittleEndian, n)
		}
	}
	half := func(v uint16) { binary.Write(&data, binary.LittleEndian, v) }
	pkg, lib, widget, key := str("@package:pkg"), str("@bundle:lib"), str("widget"), str("Label")
	main := uint32(data.Len())
	word(0, 1, pkg, 1, key, key)
	half(0)
	word(0, 0, 0, 0)
	indirect := uint32(data.Len())
	word(0, 1, lib, 0, 0, 0, 1, key, key)
	half(0)
	word(0)
	star := uint32(data.Len())
	word(0, 2, widget, pkg, 0, 0, 0, 0, 2)
	half(1)
	half(0)
	local := uint32(data.Len())
	word(0, 0, 0, 0, 1, key, key, 0, 0)
	pf := &PandaFile{RawData: data.Bytes(), classesByName: map[string]int{"pkg": 1, "lib": 2, "widget": 3},
		Classes: []PandaClass{{moduleRecord: main, decoded: true}, {moduleRecord: indirect, decoded: true}, {moduleRecord: star, decoded: true}, {moduleRecord: local, decoded: true, Methods: []PandaMethod{{Name: "initialRender", Code: []byte{0x65}}}}}}
	m, name := pf.resolveImport(&PandaMethod{}, 0)
	if m == nil || m.render != &pf.Classes[3].Methods[0] || name != "Label" {
		t.Fatalf("unresolved module %v %q", m, name)
	}
	pf.RawData = pf.RawData[:local+5]
	if m, _ := pf.resolveImport(&PandaMethod{}, 0); m != nil {
		t.Fatal("accepted truncated record")
	}
}

func TestCompiledGestures(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("gesture")})
	if path := os.Getenv("WASMANY_GESTURE_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := NewRuntime(hap, "gesture.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" {
		t.Fatal(ui.Diagnostic)
	}
	col := ui.Root.Children[0].Children[0]
	if len(col.Children) != 1 || col.Gestures["end"] == "" || col.Gestures["update"] == "" || col.Children[0].Gestures["tap"] == "" {
		t.Fatalf("%+v", col)
	}
	for _, step := range []struct{ action, payload, expected string }{
		{col.Gestures["update"], `{"offsetX":21.5}`, "21.5"},
		{col.Gestures["end"], `{"offsetX":-18}`, "-18"},
		{col.Gestures["end"], `{"offsetX":"bad"}`, "-18"},
		{col.Children[0].Gestures["tap"], `{"x":10}`, "0"},
	} {
		ui = rt.DispatchAction(step.action, step.payload)
		if ui.State["count"] != step.expected || ui.Diagnostic != "" {
			t.Fatalf("%+v", ui)
		}
	}
}

func TestCompiledList(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("list")})
	if path := os.Getenv("WASMANY_LIST_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := NewRuntime(hap, "list.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || len(ui.Root.Children) != 1 {
		t.Fatal(ui.Diagnostic)
	}
	rows := ui.Root.Children[0].Children
	if len(rows) != 500 || rows[0].Text != "1000" || rows[499].Text != "1499" {
		t.Fatalf("unexpected list with %d rows", len(rows))
	}
}
