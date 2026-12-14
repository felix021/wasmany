package gpu

import (
	"encoding/binary"
	"strings"
	"testing"
)

type sliceMem struct {
	base uint64
	data []byte
}

func (m *sliceMem) ReadBytes(addr uint64, n int) ([]byte, error) {
	off := int(addr - m.base)
	return m.data[off : off+n], nil
}

func TestSanitizeGLSL(t *testing.T) {
	src := `#version 320 es
#extension GL_OES_EGL_image_external : require
#extension GL_OES_standard_derivatives : enable
uniform samplerExternalOES uTex;
in vec2 vUV;
out vec4 fragColor;
void main() { fragColor = texture(uTex, vUV); }`
	out := SanitizeGLSL(src, GL_FRAGMENT_SHADER)
	if !strings.HasPrefix(out, "#version 300 es\n") {
		t.Fatalf("expected #version 300 es, got:\n%s", out)
	}
	if !strings.Contains(out, "precision highp float;") {
		t.Fatalf("expected precision injection, got:\n%s", out)
	}
	if strings.Contains(out, "samplerExternalOES") {
		t.Fatalf("expected samplerExternalOES rewrite, got:\n%s", out)
	}
	if strings.Contains(out, "GL_OES_standard_derivatives") {
		t.Fatalf("expected unsupported extension stripped, got:\n%s", out)
	}
}

func TestTranspileMSLToGLSL(t *testing.T) {
	msl := `
#include <metal_stdlib>
using namespace metal;

struct VertexIn {
    float3 position [[attribute(0)]];
    float2 uv [[attribute(1)]];
};

struct VertexOut {
    float4 position [[position]];
    float2 uv;
};

struct Uniforms {
    float4x4 mvp;
    float4 tint;
};

vertex VertexOut main_vs(VertexIn in [[stage_in]], constant Uniforms &u [[buffer(1)]]) {
    VertexOut out;
    out.position = u.mvp * float4(in.position, 1.0f);
    out.uv = in.uv;
    return out;
}

fragment float4 main_fs(VertexOut in [[stage_in]], constant Uniforms &u [[buffer(1)]],
                        texture2d<float> tex [[texture(0)]], sampler smp [[sampler(0)]]) {
    float4 c = tex.sample(smp, in.uv);
    return saturate(c * u.tint);
}
`
	vs, err := TranspileMSLToGLSL(msl, "main_vs")
	if err != nil {
		t.Fatalf("transpile vs: %v", err)
	}
	if !strings.Contains(vs.GLSL, "layout(location=0) in vec3 _in_position;") ||
		!strings.Contains(vs.GLSL, "uniform mat4 _ub1_mvp;") ||
		!strings.Contains(vs.GLSL, "gl_Position = _ret.position;") ||
		!strings.Contains(vs.GLSL, "_v_uv = _ret.uv;") {
		t.Fatalf("unexpected VS GLSL:\n%s", vs.GLSL)
	}
	if len(vs.UniformFields) != 2 || vs.UniformFields[0].ByteOffset != 0 || vs.UniformFields[1].ByteOffset != 64 {
		t.Fatalf("unexpected uniform layout: %+v", vs.UniformFields)
	}

	fs, err := TranspileMSLToGLSL(msl, "main_fs")
	if err != nil {
		t.Fatalf("transpile fs: %v", err)
	}
	if !strings.Contains(fs.GLSL, "in vec2 _v_uv;") ||
		!strings.Contains(fs.GLSL, "texture(tex, _v_uv)") ||
		!strings.Contains(fs.GLSL, "clamp(c * _ub1_tint, 0.0, 1.0)") ||
		!strings.Contains(fs.GLSL, "out vec4 _fragColor;") {
		t.Fatalf("unexpected FS GLSL:\n%s", fs.GLSL)
	}
}

func TestGLESClientArraysAndBatching(t *testing.T) {
	hs := NewHeadlessSink()
	gl := NewGLESContext(hs, 640, 480)

	vs := gl.CreateShader(GL_VERTEX_SHADER)
	gl.ShaderSource(vs, "attribute vec3 aPos; void main() { gl_Position = vec4(aPos, 1.0); }", GL_VERTEX_SHADER)
	gl.CompileShader(vs)
	fs := gl.CreateShader(GL_FRAGMENT_SHADER)
	gl.ShaderSource(fs, "void main() { gl_FragColor = vec4(1.0); }", GL_FRAGMENT_SHADER)
	gl.CompileShader(fs)
	prog := gl.CreateProgram()
	gl.AttachShader(prog, vs)
	gl.AttachShader(prog, fs)
	gl.LinkProgram(prog)
	gl.UseProgram(prog)

	// Load-time uniform query flushes once and caches subsequent calls
	loc1 := gl.GetUniformLocation(prog, "uMVP")
	flushesAfterFirst := hs.Flushes
	loc2 := gl.GetUniformLocation(prog, "uMVP")
	if loc1 != loc2 || hs.Flushes != flushesAfterFirst {
		t.Fatalf("expected uniform cache hit: loc1=%d loc2=%d flushes=%d/%d", loc1, loc2, flushesAfterFirst, hs.Flushes)
	}

	// Client-side vertex & index arrays (VBO == 0, EBO == 0)
	memBuf := make([]byte, 256)
	binary.LittleEndian.PutUint16(memBuf[128:130], 0)
	binary.LittleEndian.PutUint16(memBuf[130:132], 1)
	binary.LittleEndian.PutUint16(memBuf[132:134], 2)
	gm := &sliceMem{base: 0x10000, data: memBuf}

	gl.EnableVertexAttribArray(0)
	gl.VertexAttribPointer(0, 3, GL_FLOAT, false, 12, 0x10000)
	gl.DrawElements(GL_TRIANGLES, 3, GL_UNSIGNED_SHORT, 0x10080, gm)
	gl.SwapBuffers()

	if hs.DrawCalls != 1 || hs.Swaps != 1 || gl.FrameCount != 1 || gl.TotalTriangles != 1 {
		t.Fatalf("unexpected telemetry: draws=%d swaps=%d frames=%d tris=%d", hs.DrawCalls, hs.Swaps, gl.FrameCount, gl.TotalTriangles)
	}
}

func TestDecodeETC1ToRGBA(t *testing.T) {
	// Single solid 4x4 block in individual mode (diff=0, flip=0)
	block := make([]byte, 8)
	// r0=0xF, r1=0xF, g0=0x8, g1=0x8, b0=0x0, b1=0x0, tbl0=0, tbl1=0, diff=0, flip=0
	binary.BigEndian.PutUint32(block[0:4], 0xFF880000)
	binary.BigEndian.PutUint32(block[4:8], 0x00000000)
	rgba := DecodeETC1ToRGBA(block, 4, 4)
	if len(rgba) != 4*4*4 {
		t.Fatalf("expected 64 bytes, got %d", len(rgba))
	}
	if rgba[0] != 255 || rgba[1] < 130 || rgba[2] > 10 || rgba[3] != 255 {
		t.Fatalf("unexpected decoded pixel: %v", rgba[:4])
	}
}

func TestCanvas2DStream(t *testing.T) {
	var flushed int
	c := NewCanvas2D(canvas2DFunc(func(b []byte) { flushed += len(b) }), 390, 734)
	c.Clear(0xFF112233)
	c.DrawRect(10, 20, 100, 50, 0xFFFF0000, false, 0)
	c.DrawCircle(50, 50, 25, 0xFF00FF00, true, 2)
	c.DrawText("SCORE 100", 20, 40, 18, 0xFFFFFFFF, 0, true)
	c.Present()
	if flushed == 0 || c.FrameCount != 1 || c.CommandCount != 4 {
		t.Fatalf("unexpected canvas2d state: flushed=%d frames=%d cmds=%d", flushed, c.FrameCount, c.CommandCount)
	}
}

type canvas2DFunc func([]byte)

func (f canvas2DFunc) Flush2D(b []byte) { f(b) }
