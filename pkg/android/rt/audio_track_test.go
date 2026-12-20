package rt

import (
	"math"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAudioTrackPCM(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const cls = "Landroid/media/AudioTrack;"
	for name, want := range map[string]float32{"getMinVolume": 0, "getMaxVolume": 1} {
		value, ex := v.CallStatic(cls, name, "()F")
		if ex != nil || value.Float() != want {
			t.Fatalf("%s %v %v", name, value, ex)
		}
	}
	track := v.NewObject(cls)
	call := func(name, desc string, a ...vm.Val) int32 {
		t.Helper()
		got, ex := v.CallVirtual(track, name, desc, a...)
		if ex != nil {
			t.Fatal(name, ex)
		}
		return got.Int()
	}
	i := vm.IntVal
	call("<init>", "(IIIIII)V", i(3), i(48000), i(12), i(2), i(2048), i(1))
	var out []int16
	e.Audio.SetSink(func(rate, ch int, samples []int16) {
		if rate != 48000 || ch != 2 {
			t.Fatal(rate, ch)
		}
		out = append(out, samples...)
	})
	call("play", "()V")
	call("setStereoVolume", "(FF)I", vm.FloatVal(0.5), vm.FloatVal(2))
	data := v.NewArray("[B", 7)
	copy(data.Bytes(), []byte{7, 0, 128, 255, 127, 1, 2})
	bb, ex := v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([BII)Ljava/nio/ByteBuffer;", vm.RefVal(data), i(1), i(6))
	if ex != nil {
		t.Fatal(ex)
	}
	const writeBuf = "(Ljava/nio/ByteBuffer;II)I"
	if call("write", writeBuf, bb, i(7), i(0)) != -2 || call("write", writeBuf, bb, i(6), i(0)) != 4 || bb.Ref.Data.(*byteBuf).pos != 5 {
		t.Fatal("buffer position")
	}
	if call("write", "([BIII)I", vm.RefVal(data), i(1), i(4), i(1)) != 4 {
		t.Fatal("bytes")
	}
	if call("write", "([BII)I", vm.RefVal(data), i(2147483647), i(2)) != -2 {
		t.Fatal("overflow")
	}
	shorts := v.NewArray("[S", 2)
	shorts.Ints()[0] = 128
	shorts.Ints()[1] = -34
	call("write", "([SII)I", vm.RefVal(shorts), i(0), i(2))
	call("setVolume", "(F)I", vm.FloatVal(1))
	floats := v.NewArray("[F", 2)
	floats.Ints()[0] = int64(math.Float32bits(1.5))
	floats.Ints()[1] = int64(math.Float32bits(-0.5))
	track.Data.(*audioTrackCfg).encoding = 4
	call("write", "([FIII)I", vm.RefVal(floats), i(0), i(2), i(0))
	track.Data.(*audioTrackCfg).encoding = 3
	direct := &nioTypedBuf{raw: []byte{0, 255}, lim: 2, cap: 2, elemSz: 1}
	call("write", writeBuf, vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", direct)), i(2), i(0))
	if !slices.Equal(out, []int16{-16384, 32767, -16384, 32767, 64, -34, 32767, -16384, -32768, 32512}) || direct.pos != 2 || call("getPlaybackHeadPosition", "()I") != 5 {
		t.Fatal(out, direct.pos)
	}
}

func BenchmarkAudioTrack(b *testing.B) {
	e := NewEnv(vm.New(), NewVFS(""))
	cfg := newTrack(48000, 2, 2)
	cfg.state = trackPlaying
	raw := make([]byte, 4096)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.trackBytes(cfg, raw)
	}
}

func TestAudioTrackQueueAndJNIBuffer(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	track := v.NewObject("Landroid/media/AudioTrack;")
	i := vm.IntVal
	call := func(obj *vm.Object, name, sig string, args ...vm.Val) int32 {
		t.Helper()
		result, ex := v.CallVirtual(obj, name, sig, args...)
		if ex != nil {
			t.Fatalf("%s%s: %v", name, sig, ex)
		}
		return result.Int()
	}
	call(track, "<init>", "(IIIIII)V", i(3), i(48000), i(12), i(2), i(4), i(1))
	var out []int16
	e.Audio.SetSink(func(_, _ int, pcm []int16) { out = append(out, pcm...) })
	raw := []byte{1, 0, 2, 0, 3, 0, 4, 0}
	// Match the representation created by JNI NewDirectByteBuffer, before a Java buffer call.
	direct := v.NewObjectWithData("Ljava/nio/DirectByteBuffer;", raw)
	direct.SetField("_cap", vm.LongVal(int64(len(raw))))
	directRef := vm.RefVal(direct)
	const write = "(Ljava/nio/ByteBuffer;II)I"
	if got := call(track, "write", write, directRef, i(8), i(0)); got != 4 {
		t.Fatalf("pre-play JNI write accepted %d bytes, want 4", got)
	}
	if got := call(track, "write", write, directRef, i(4), i(1)); got != 0 || len(out) != 0 {
		t.Fatalf("full pre-play buffer accepted %d bytes with %v emitted", got, out)
	}
	if pos := call(direct, "position", "()I"); pos != 4 {
		t.Fatalf("JNI buffer position is %d, want 4", pos)
	}
	call(track, "play", "()V")
	if !slices.Equal(out, []int16{1, 2}) {
		t.Fatalf("queued samples after play: %v", out)
	}
	const writeTimestamped = "(Ljava/nio/ByteBuffer;IIJ)I"
	if got := call(track, "write", writeTimestamped, directRef, i(4), i(1), vm.LongVal(123)); got != 4 {
		t.Fatalf("timestamped JNI write accepted %d bytes, want 4", got)
	}
	call(track, "pause", "()V")
	if state := call(track, "getPlayState", "()I"); state != trackPaused {
		t.Fatalf("paused state is %d", state)
	}
	call(direct, "rewind", "()Ljava/nio/ByteBuffer;")
	if got := call(track, "write", write, directRef, i(4), i(1)); got != 4 {
		t.Fatalf("paused write accepted %d bytes, want 4", got)
	}
	if !slices.Equal(out, []int16{1, 2, 3, 4}) {
		t.Fatalf("samples reached sink while paused: %v", out)
	}
	call(track, "flush", "()V")
	call(track, "play", "()V")
	if head := call(track, "getPlaybackHeadPosition", "()I"); head != 0 || len(out) != 4 {
		t.Fatalf("flush left head at %d with %v emitted", head, out)
	}
	call(track, "release", "()V")
	if got := call(track, "write", write, directRef, i(4), i(1)); got != -3 {
		t.Fatalf("released track write returned %d, want -3", got)
	}
	if got := call(track, "getState", "()I"); got != 0 {
		t.Fatalf("released track state is %d", got)
	}
}
