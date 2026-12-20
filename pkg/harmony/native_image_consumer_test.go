package harmony

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompiledNativeImageConsumer(t *testing.T) {
	rt, err := NewRuntime(nativeWindowHAP(t), "native-window.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" {
		t.Fatalf("start: %s %s", ui.RenderMode, ui.Diagnostic)
	}
	module := rt.native["libsurface_demo.so"]
	so := rt.Files["libs/arm64-v8a/libsurface_demo.so"]
	bad := bytes.ReplaceAll(so, []byte("libnative_image.so"), []byte("libc.so\x00unused____"))
	if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libnative_image.so") {
		t.Fatalf("NativeImage import dependency: %v", err)
	}
	baseBytes, baseSurfaces, baseWindows, baseBuffers := rt.nativeBytes, len(rt.nativeSurfaces), len(module.window.windows), len(module.window.buffers)
	for range 2 {
		ctx := &pandaExecCtx{rt: rt}
		result := ctx.callNative(module.exports.props["probeImage"], module.exports, nil, 0)
		if result.i != 3 || ctx.unsupported != "" {
			t.Fatalf("NativeImage queue and callback probe: %d %s", result.i, ctx.unsupported)
		}
		if rt.nativeBytes != baseBytes || len(rt.nativeSurfaces) != baseSurfaces || len(module.window.windows) != baseWindows ||
			len(module.window.buffers) != baseBuffers || len(module.nativeConsumers) != 0 {
			t.Fatal("destroying the image did not reclaim its surface and buffers")
		}
	}
}

func TestNativeImageEGLOutputQueue(t *testing.T) {
	m, out, _ := newNapiRefModule(t)
	c := m.cpu
	handle := m.createNativeImageConsumer()
	if handle == 0 {
		t.Fatal("create consumer")
	}
	consumer := m.nativeConsumers[handle]
	win := consumer.surface.producer
	win.config = nativeWindowConfig{width: 1, height: 1, format: windowBGRA}
	pixels := []byte{1, 2, 3, 255}
	if !m.queueNativeImageEGLFrame(win, pixels, c) {
		t.Fatal("queue EGL pixels")
	}
	pixels[0] = 7 // The next render can change the EGL back buffer without affecting consumer storage.
	c.X[0], c.X[1], c.X[2] = handle, out, out+8
	m.nativeImageConsumerCall("OH_NativeImage_AcquireNativeWindowBuffer", c)
	buffer := m.window.buffers[c.Mem.Read64(out)]
	if c.X[0] != 0 || c.Mem.Read32(out+8) != ^uint32(0) || buffer == nil ||
		!bytes.Equal(buffer.pixels, []byte{3, 2, 1, 255}) || consumer.surface.frame != nil {
		t.Fatalf("EGL frame did not reach the offscreen consumer queue: %d, %v", c.X[0], buffer)
	}
	m.destroyNativeImageConsumer(consumer)
	if _, mapped := c.Mem.Slice(buffer.addr, 8); mapped || len(m.window.storage) != 0 || m.rt.nativeBytes != 0 {
		t.Fatal("destroying an image with acquired EGL output retained its mapping or storage")
	}
}
