package rt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

func testPathRect(l, t, r, b float32) *pathData {
	p := &pathData{}
	p.addPathRect(l, t, r, b, false)
	return p
}

func testPathPolygon(points [][2]float32) *pathData {
	p := &pathData{}
	for i, point := range points {
		p.Verbs = append(p.Verbs, gpu.PathVerb{Op: uint8(min(i, 1)), Args: [6]float32{point[0], point[1]}})
	}
	return p
}

func pathTestContains(edges []pathFloatEdge, x, y float64) bool {
	winding := 0
	for _, edge := range edges {
		if min(edge.a.y, edge.b.y) <= y && y < max(edge.a.y, edge.b.y) {
			xCross := edge.a.x + (y-edge.a.y)*(edge.b.x-edge.a.x)/(edge.b.y-edge.a.y)
			if xCross > x {
				if edge.a.y < edge.b.y {
					winding++
				} else {
					winding--
				}
			}
		}
	}
	return winding != 0
}

func testPathContains(t *testing.T, verbs []gpu.PathVerb, x, y float64) bool {
	t.Helper()
	edges, ok := appendFlatPath(nil, &pathData{Verbs: verbs}, 0)
	if !ok {
		t.Fatal("cannot read the output outline")
	}
	return pathTestContains(edges, x, y)
}

func TestPathBooleanOperations(t *testing.T) {
	a, b := testPathRect(-2, -1, 8, 9), testPathRect(3, 3, 13, 11)
	for _, tt := range []struct {
		name string
		op   int
		want [4]bool
		area float64
	}{
		{"difference", pathDifference, [4]bool{true, false, false, false}, 70},
		{"intersection", pathIntersect, [4]bool{false, true, false, false}, 30},
		{"union", pathUnion, [4]bool{true, true, true, false}, 150},
		{"xor", pathXor, [4]bool{true, false, true, false}, 120},
		{"reverse difference", pathReverseDifference, [4]bool{false, false, true, false}, 50},
	} {
		t.Run(tt.name, func(t *testing.T) {
			verbs, ok := booleanPath(a, b, tt.op)
			if !ok {
				t.Fatal("boolean operation rejected simple overlapping rectangles")
			}
			points := [4][2]float64{{0, 0}, {5, 5}, {10, 5}, {12, 0}}
			for i, p := range points {
				if got := testPathContains(t, verbs, p[0], p[1]); got != tt.want[i] {
					t.Errorf("contains(%g, %g) = %v, want %v", p[0], p[1], got, tt.want[i])
				}
			}
			edges, _ := appendFlatPath(nil, &pathData{Verbs: verbs}, 0)
			var area float64
			for _, e := range edges {
				area += (e.a.x*e.b.y - e.b.x*e.a.y) / 2
			}
			if math.Abs(area-tt.area) > 1e-4 {
				t.Errorf("oriented contour area %g, want %g", area, tt.area)
			}
			repeated, ok := booleanPath(a, b, tt.op)
			if !ok || !slices.Equal(verbs, repeated) {
				t.Fatal("output contour order is nondeterministic")
			}
		})
	}
}

func TestPathBooleanContours(t *testing.T) {
	outer := testPathRect(0, 0, 30, 30)
	inner := testPathRect(8, 8, 22, 22)
	touch := testPathRect(30, 30, 40, 40)
	empty := &pathData{}
	donut := testPathRect(0, 0, 30, 30)
	donut.Verbs = append(donut.Verbs, inner.Verbs...)
	donut.fillType = pathEvenOdd
	retraced := testPathPolygon([][2]float32{{0, 0}, {10, 0}, {10, 10}, {10, 0}, {0, 0}})
	openTriangle := testPathPolygon([][2]float32{{0, 0}, {10, 0}, {5, 10}})
	bowtie := testPathPolygon([][2]float32{{0, 0}, {10, 10}, {0, 10}, {10, 0}})
	for _, tt := range []struct {
		name    string
		a, b    *pathData
		op      int
		in, out [][2]float64
	}{
		{"hole", outer, inner, pathDifference, [][2]float64{{2, 2}}, [][2]float64{{15, 15}}},
		{"parity", donut, empty, pathUnion, [][2]float64{{2, 2}}, [][2]float64{{15, 15}}},
		{"corner touch", outer, touch, pathUnion, [][2]float64{{12, 12}, {34, 34}}, [][2]float64{{22, 34}}},
		{"touch intersection", outer, touch, pathIntersect, nil, [][2]float64{{12, 12}, {34, 34}}},
		{"coincident edges", outer, outer, pathXor, nil, [][2]float64{{12, 12}, {34, 34}}},
		{"retrace", retraced, empty, pathUnion, nil, [][2]float64{{4, 4}}},
		{"implicit close", openTriangle, empty, pathUnion, [][2]float64{{5, 3}}, [][2]float64{{8, 8}}},
		{"self crossing", bowtie, empty, pathUnion, [][2]float64{{5, 1}, {5, 9}}, [][2]float64{{1, 5}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			verbs, ok := booleanPath(tt.a, tt.b, tt.op)
			if !ok {
				t.Fatal("path operation failed")
			}
			for _, p := range tt.in {
				if !testPathContains(t, verbs, p[0], p[1]) {
					t.Errorf("expected %v inside", p)
				}
			}
			for _, p := range tt.out {
				if testPathContains(t, verbs, p[0], p[1]) {
					t.Errorf("expected %v outside", p)
				}
			}
			if tt.in == nil && len(verbs) != 0 {
				t.Errorf("expected empty output, got %d verbs", len(verbs))
			}
		})
	}
}

func TestPathBooleanConcavePolygons(t *testing.T) {
	rng := rand.New(rand.NewPCG(2718, 3141))
	polygon := func(dx float64) *pathData {
		points := make([][2]float32, 9)
		for i := range points {
			angle := 2 * math.Pi * float64(i) / float64(len(points))
			radius := 3 + rng.Float64()*7
			points[i] = [2]float32{float32(dx + radius*math.Cos(angle)), float32(radius * math.Sin(angle))}
		}
		return testPathPolygon(points)
	}
	for pair := 0; pair < 36; pair++ {
		a, b := polygon(0), polygon(5)
		aa, _ := appendFlatPath(nil, a, 0)
		bb, _ := appendFlatPath(nil, b, 1)
		for op := pathDifference; op <= pathReverseDifference; op++ {
			out, ok := booleanPath(a, b, op)
			if !ok {
				t.Fatalf("pair %d operation %d: rejected finite simple polygons", pair, op)
			}
			edges, ok := appendFlatPath(nil, &pathData{Verbs: out}, 0)
			if !ok {
				t.Fatal("output could not be read")
			}
			for i := 0; i < 30; i++ {
				x, y := rng.Float64()*29-12, rng.Float64()*24-12
				inA, inB := pathTestContains(aa, x, y), pathTestContains(bb, x, y)
				want := [...]bool{inA && !inB, inA && inB, inA || inB, inA != inB, inB && !inA}[op]
				if got := pathTestContains(edges, x, y); got != want {
					t.Fatalf("pair %d operation %d contains(%g,%g) = %v, want %v", pair, op, x, y, got, want)
				}
			}
		}
	}
}

func TestPathBooleanSDKLimitsLeaveReceiverUnchanged(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	makePath := func(p *pathData) *vm.Object { return v.NewObjectWithData(androidPath, p) }
	receiver := testPathRect(0, 0, 10, 10)
	ref := makePath(receiver)
	before := slices.Clone(receiver.Verbs)
	const op = "Landroid/graphics/Path$Op;"
	intersect := v.GetStaticField(op, "INTERSECT")
	badCoordinate := testPathRect(0, 0, 1, 1)
	badCoordinate.Verbs[0].Args[0] = float32(math.NaN())
	inverse := testPathRect(0, 0, 1, 1)
	inverse.fillType = pathInverseWinding
	tooManyVerbs := &pathData{Verbs: make([]gpu.PathVerb, pathOpMaxVerbs+1)}
	crossing := &pathData{}
	for i := 0; i < 28; i++ {
		d := float32(i * 3)
		crossing.addPathRect(d, -2, d+1, 90, false)
		crossing.addPathRect(-2, d, 90, d+1, false)
	}
	for _, operand := range []*pathData{badCoordinate, inverse, tooManyVerbs, crossing} {
		result, ex := v.CallVirtual(ref, "op", "("+androidPath+op+")Z", vm.RefVal(makePath(operand)), intersect)
		if result.Bool() || ex != nil || !slices.Equal(receiver.Verbs, before) {
			t.Fatalf("unsupported operand unexpectedly changed destination: %v %v", result, ex)
		}
	}
}

type pathDraw struct {
	color uint32
	verbs []gpu.PathVerb
}

func decodePathFrame(encoded []byte) ([]pathDraw, error) {
	pos := 0
	take := func(n int) []byte {
		if n < 0 || n > len(encoded)-pos {
			pos = len(encoded)
			return nil
		}
		start := pos
		pos += n
		return encoded[start:pos]
	}
	var draws []pathDraw
	for pos < len(encoded) {
		raw := take(2)
		if raw == nil {
			return nil, errors.New("truncated Canvas opcode")
		}
		switch op := binary.LittleEndian.Uint16(raw); op {
		case gpu.C2DResize:
			take(8)
		case gpu.C2DClear:
			take(4)
		case gpu.C2DDrawText:
			data := take(22)
			if data == nil || take(int(binary.LittleEndian.Uint32(data[18:22]))) == nil {
				return nil, errors.New("truncated Canvas text")
			}
		case gpu.C2DDrawPath:
			data := take(13)
			if data == nil || data[4] != 0 {
				return nil, errors.New("truncated or non-fill Canvas Path")
			}
			draw := pathDraw{color: binary.LittleEndian.Uint32(data)}
			n := binary.LittleEndian.Uint32(data[9:])
			for i := uint32(0); i < n; i++ {
				opcode := take(1)
				if opcode == nil || opcode[0] > 4 {
					return nil, errors.New("bad Canvas Path verb")
				}
				verb := gpu.PathVerb{Op: opcode[0]}
				for j := 0; j < pathCoordCount(verb.Op); j++ {
					value := take(4)
					if value == nil {
						return nil, errors.New("truncated Canvas Path vertex")
					}
					verb.Args[j] = math.Float32frombits(binary.LittleEndian.Uint32(value))
				}
				draw.verbs = append(draw.verbs, verb)
			}
			draws = append(draws, draw)
		case gpu.C2DPresent:
		default:
			return nil, fmt.Errorf("unexpected Canvas opcode %d", op)
		}
	}
	return draws, nil
}

func TestPathOperationsAPK(t *testing.T) {
	path := os.Getenv("WASMANY_PATH_OPS_APK")
	if path == "" {
		t.Skip("set WASMANY_PATH_OPS_APK to the APK built by mobile/tests/path-ops")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	v.LogFunc = func(line string) { t.Log(line) }
	sink := &materialCanvasSink{}
	e.Canvas2D.SetSink(sink)
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	root := e.ExportUI().Root
	if root == nil || len(root.Children) == 0 || root.Children[0].Text != "Path ops passed" {
		t.Fatalf("SDK Path checks failed: %+v", root)
	}
	draws, err := decodePathFrame(sink.commands)
	if err != nil {
		t.Fatal(err)
	}
	if len(draws) != 4 {
		t.Fatalf("Canvas got %d path fills, want 4", len(draws))
	}
	for _, tt := range []struct {
		x, y  float64
		pixel uint32
	}{
		{26, 90, 0xff2563eb}, {117, 145, 0xff2563eb}, {117, 86, 0xffffffff},
		{231, 124, 0xff16a34a}, {155, 83, 0xffffffff}, {30, 245, 0xffdc2626},
		{77, 246, 0xffffffff}, {168, 207, 0xff9333ea}, {220, 246, 0xffffffff},
	} {
		pixel := uint32(0xffffffff)
		for _, draw := range draws {
			if testPathContains(t, draw.verbs, tt.x+0.5, tt.y+0.5) {
				pixel = draw.color
			}
		}
		if pixel != tt.pixel {
			t.Errorf("Canvas color at %v,%v = %#x, want %#x", tt.x, tt.y, pixel, tt.pixel)
		}
	}
}

func BenchmarkPathBoolean(b *testing.B) {
	rect, rect2 := testPathRect(0, 0, 108, 80), testPathRect(24, 12, 124, 84)
	curve := &pathData{}
	curve.addPathRoundRect(24, 12, 124, 84, [8]float32{26, 26, 26, 26, 26, 26, 26, 26}, false)
	limit := &pathData{}
	for i := 0; i < 62; i++ {
		x := float32(i * 3)
		limit.addPathRect(x, 1, x+2, 12, false)
	}
	limitProbe := testPathRect(4, 3, 190, 11)
	for _, tt := range []struct {
		name string
		a, b *pathData
		op   int
	}{
		{"rectangles", rect, rect2, pathUnion}, {"rounded", rect, curve, pathIntersect}, {"large", limit, limitProbe, pathIntersect},
	} {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if verbs, ok := booleanPath(tt.a, tt.b, tt.op); !ok || len(verbs) == 0 {
					b.Fatal("benchmark path not supported")
				}
			}
		})
	}
}
