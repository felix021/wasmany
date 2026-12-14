//go:build js && wasm

package main

import (
	"runtime"
	"syscall/js"
	"unsafe"
)

// jsGPUSink bridges pkg/gpu binary WebGL2 & Canvas2D command buffers directly into
// the Web Worker's __wasmanyGPU executor with zero memory copies (reading straight
// out of Go's WebAssembly.Memory).
type jsGPUSink struct{}

func newJSGPUSink() *jsGPUSink { return &jsGPUSink{} }

func (s *jsGPUSink) Flush(cmdBytes []byte, syncOp uint16, syncArgs []int32, syncStr string) (int32, []byte) {
	gpuObj := js.Global().Get("__wasmanyGPU")
	if gpuObj.Type() != js.TypeObject {
		return 0, nil
	}
	var ptr uintptr
	n := len(cmdBytes)
	if n > 0 {
		ptr = uintptr(unsafe.Pointer(&cmdBytes[0]))
	}
	var jsArgs any = js.Null()
	if len(syncArgs) > 0 {
		arr := js.Global().Get("Array").New(len(syncArgs))
		for i, a := range syncArgs {
			arr.SetIndex(i, int(a))
		}
		jsArgs = arr
	}
	res := gpuObj.Call("flushGL", uint64(ptr), n, int(syncOp), jsArgs, syncStr)
	runtime.KeepAlive(cmdBytes)
	if res.Type() != js.TypeObject {
		return 0, nil
	}
	ret := int32(res.Get("ret").Int())
	dataVal := res.Get("data")
	if dataVal.Type() == js.TypeObject && !dataVal.IsNull() && !dataVal.IsUndefined() {
		bl := dataVal.Get("byteLength").Int()
		if bl > 0 {
			out := make([]byte, bl)
			js.CopyBytesToGo(out, dataVal)
			return ret, out
		}
	}
	return ret, nil
}

func (s *jsGPUSink) Flush2D(cmdBytes []byte) {
	if len(cmdBytes) == 0 {
		return
	}
	gpuObj := js.Global().Get("__wasmanyGPU")
	if gpuObj.Type() != js.TypeObject {
		return
	}
	ptr := uintptr(unsafe.Pointer(&cmdBytes[0]))
	gpuObj.Call("flush2D", uint64(ptr), len(cmdBytes))
	runtime.KeepAlive(cmdBytes)
}

func jsWriteAudioPCM16(sampleRate, channels int, pcm []int16) {
	if len(pcm) == 0 {
		return
	}
	gpuObj := js.Global().Get("__wasmanyGPU")
	if gpuObj.Type() != js.TypeObject {
		return
	}
	ptr := uintptr(unsafe.Pointer(&pcm[0]))
	gpuObj.Call("writeAudio", sampleRate, channels, uint64(ptr), len(pcm))
	runtime.KeepAlive(pcm)
}
