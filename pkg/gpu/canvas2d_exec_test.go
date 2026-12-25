//go:build !js

package gpu

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type batchSink struct{ buf []byte }

func (s *batchSink) Flush2D(b []byte) { s.buf = append(s.buf, b...) }

// The renderer must decode exactly what the encoder writes: every operation is
// followed by another one, so a wrong operand size derails the rest.
func TestCanvas2DRendererDecodesBatch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	sink := &batchSink{}
	c := NewCanvas2D(sink, 100, 50)
	pic := c.NewRecorder(10, 10)
	pic.Restore() // underflow: must not reach the target canvas
	pic.Save()
	pic.SetStroke(1, 2, 4)
	pic.DrawLine(0, 0, 1, 1, 0xff000000, 2) // the save stays open

	c.SetStroke(0, 0, 4) // the default: nothing to send
	c.SetStroke(0, 0, 8)
	c.Concat([6]float64{1, 2, 3, 4, 5, 6})
	c.ClipPath([]PathVerb{{Op: 0, Args: [6]float32{1, 2}}, {Op: 2, Args: [6]float32{3, 4, 5, 6}}, {Op: 4}}, true)
	c.Play(pic.Recording())
	c.Translate(7, 8)
	c.Present()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "batch"), sink.buf, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `
globalThis.self = globalThis;
const fs = require('fs'), log = [];
const ctx = new Proxy({}, {
  get: (t, k) => (...a) => { log.push(k + '(' + a + ')'); },
  set: (t, k, v) => { log.push(k + '=' + v); return true; },
});
(0, eval)(fs.readFileSync(process.argv[1], 'utf8'));
const r = new globalThis.WasmAnyCanvas2D({ width: 100, height: 50, getContext: () => ctx });
const b = new Uint8Array(fs.readFileSync(process.argv[2]));
r.executeBatch(b, b.byteOffset, b.length);
log.push('frames=' + r.frameCount);
console.log(log.join('\n'));`
	out, err := exec.Command(node, "-e", script, "../../web/runtime/gpu-canvas2d.js", filepath.Join(dir, "batch")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := `lineCap=butt
lineJoin=miter
miterLimit=8
transform(1,2,3,4,5,6)
beginPath()
moveTo(1,2)
quadraticCurveTo(3,4,5,6)
closePath()
clip(evenodd)
save()
lineCap=butt
lineJoin=miter
miterLimit=4
save()
lineCap=round
lineJoin=bevel
miterLimit=4`
	got := strings.TrimSpace(string(out))
	if !strings.HasPrefix(got, want+"\n") {
		t.Fatalf("got\n%s\nwant prefix\n%s", got, want)
	}
	if tail := "restore()\nrestore()\ntranslate(7,8)\nframes=1"; !strings.HasSuffix(got, tail) {
		t.Fatalf("got\n%s\nwant suffix\n%s", got, tail)
	}
}

func TestCanvas2DState(t *testing.T) {
	c := NewCanvas2D(nil, 100, 50)
	c.Save()
	c.Translate(10, 5)
	c.Scale(2, 2)
	c.ClipRect(0, 0, 10, 10)
	if l, t0, r, b := c.ClipBounds(); [4]float64{l, t0, r, b} != [4]float64{0, 0, 10, 10} {
		t.Errorf("clip = %v %v %v %v", l, t0, r, b)
	}
	c.ClipRect(20, 20, 5, 5)
	if l, _, r, _ := c.ClipBounds(); l != r {
		t.Errorf("disjoint clip is not empty: %v..%v", l, r)
	}
	if m := c.Matrix(); m != [6]float64{2, 0, 0, 2, 10, 5} {
		t.Errorf("matrix = %v", m)
	}
	c.Restore()
	if l, t0, r, b := c.ClipBounds(); c.SaveCount() != 1 || [4]float64{l, t0, r, b} != [4]float64{0, 0, 100, 50} {
		t.Errorf("after restore: count %d, clip %v %v %v %v", c.SaveCount(), l, t0, r, b)
	}
}
