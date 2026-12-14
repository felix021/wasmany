# WasmAny Rendering & Graphics Acceleration Architecture

## Goals

Enable mainstream 2D and 3D mobile games and graphics engines (**OpenGL ES 2.0/3.0**, **iOS Metal**, **Android `GLSurfaceView` / `Canvas` / `NativeActivity`**, **iOS `MTKView` / `GLKView` / `CALayer` / `CoreGraphics`**) to run smoothly at 60 FPS inside desktop browsers as well as modern Android (`WebView`) and iOS (`WKWebView`) devices.

Target engine compatibility:
- **OpenGL ES 2.0 / 3.0 path**: Unity (GLES3), Godot 3 & 4 (Compatibility GLES3), Cocos2d-x / Cocos Creator, SDL2, Raylib, LibGDX, Flutter/Skia GLES, ImGui, and custom NDK C/C++/Rust `NativeActivity` games.
- **iOS Metal path**: `MTLDevice`, `CAMetalLayer`, `MTKView`, `MTLRenderCommandEncoder`, `MTLBuffer`, `MTLTexture`, and MSL → GLSL ES 3.00 shader transpilation.
- **2D Canvas / CoreGraphics path**: Android `Canvas` / `SurfaceView` / `BitmapFactory` and iOS `CGContext` / `UIImage`.

---

## Architecture Overview

```
Guest App (Android .apk or iOS .ipa)
  ├── Android NDK: libEGL.so / libGLESv2.so / libGLESv3.so / libandroid.so / libOpenSLES.so
  ├── Android Java: GLES20 / GLES30 / EGL14 / GLSurfaceView / SurfaceView / Canvas / AudioTrack
  ├── iOS OpenGL ES: EAGLContext / CAEAGLLayer / GLKView / OpenGLES.framework (_gl*)
  ├── iOS Metal: MTLDevice / CAMetalLayer / MTKView / MTLCommandBuffer / MSL Shaders
  └── iOS 2D/Loop: CADisplayLink / CGContext / UITouch
         │
         ▼
  pkg/gpu (Platform-Agnostic Go Engine)
  ├── GLESContext: full GLES 2.0/3.0 state machine, client-side IDs, client-array streaming VBO/IBO,
  │                glMapBufferRange shadow memory, GLSL sanitizer, ETC1/ETC2 software fallback
  ├── MSL2GLSL:    clean-room Metal Shading Language -> GLSL ES 3.00 transpiler
  ├── Canvas2D:    compact binary 2D drawing command encoder
  └── AudioOut:    PCM ring buffer -> Web Audio API bridge
         │
         │  (1 binary flush per eglSwapBuffers / presentDrawable — zero per-call JS overhead!)
         ▼
  Web Worker (web/worker.js)
  ├── Primary path: OffscreenCanvas transferred from main thread -> direct Worker WebGL2 / 2D GPU
  │                 decoding straight from Go's WebAssembly.Memory (zero copy, zero main-thread jank)
  └── Fallback path: detached ArrayBuffer transfer to main thread <canvas> WebGL2 / 2D
         │
         ▼
  Main Thread (web/app.js)
  ├── GPU <canvas> inside phone bezel (DPR-aware)
  ├── requestAnimationFrame VSync pacing -> Worker { type: 'vsync', ts }
  ├── Pointer / Multi-Touch / Keyboard input -> Worker { type: 'input', ... }
  ├── Web Audio API PCM output (AudioContext + mute toggle)
  └── Live Performance HUD (FPS, frame ms, draw calls, triangles, backend)
```

---

## Key Design Decisions

1. **Zero-Copy Batched Binary GPU Command Stream (`pkg/gpu/cmdbuf.go`)**:
   - Calling `syscall/js` per GL call costs ~1–3 µs (2–6 ms/frame for 2,000 calls).
   - Instead, `pkg/gpu` allocates all GL object IDs client-side (`1, 2, 3, ...`) and appends binary opcodes + inline payloads into a flat `[]byte` buffer in Wasm linear memory.
   - During the 60 FPS render loop, only **one** Wasm→JS call occurs per frame (`SwapBuffers`). Synchronous queries (`glGetUniformLocation`, `glGetShaderiv`, `glCheckFramebufferStatus`, `glReadPixels`) flush on demand and occur only during load/init.

2. **Worker-Side `OffscreenCanvas` WebGL2 + Automatic Main-Thread Fallback**:
   - Modern Chrome, Android WebView, and iOS Safari/WKWebView (iOS 16.4+) support `canvas.transferControlToOffscreen()` + WebGL2 in a Web Worker.
   - Running WebGL2 inside the Worker avoids per-frame `postMessage` serialization and guarantees the browser UI thread never blocks game rendering.
   - If `OffscreenCanvas` WebGL2 is unavailable, the identical `WasmAnyWebGL2` decoder runs on the main thread using transferred `ArrayBuffer` batches.

3. **Real Engine Compatibility Pitfalls Solved Up Front**:
   - **Vulkan fallback**: `dlopen("libvulkan.so")` returns `NULL` so Unity / Godot 4 / SDL2 cleanly select their OpenGL ES 3.0 renderer.
   - **Dynamic GL loader**: `eglGetProcAddress` and `dlsym` dynamically resolve all ~180 GLES 2.0/3.0 & EGL entry points (required by GLAD, GLEW, Unity, Godot, SDL2, Raylib).
   - **Client-side vertex/index arrays**: WebGL2 forbids CPU memory pointers in `glVertexAttribPointer` / `glDrawElements`. `pkg/gpu` detects `vbo == 0` / `ebo == 0` on draw calls, reads the active guest vertex/index range, uploads to dedicated internal streaming buffers, draws, and restores bindings.
   - **GLSL normalization**: Normalizes `#version 310/320 es` → `#version 300 es`, rewrites `samplerExternalOES` → `sampler2D`, strips unsupported `#extension` lines, and injects `precision highp float;` when missing.
   - **ETC1 / ETC2 texture fallback**: Software-decodes ETC1/ETC2 RGB8 textures into RGBA8 whenever the host WebGL2 GPU does not advertise `WEBGL_compressed_texture_etc`.
   - **`glMapBufferRange` / `MTLBuffer.contents`**: Allocates shadow regions in guest virtual memory so ARM64 code can `memcpy` vertices/uniforms directly, syncing dirty ranges on unmap/draw.

4. **Tier-2 ARM64 DBT Game Math Extensions (`pkg/cpu/arm64cpp/arm64_dbt.cpp`)**:
   - Adds native Wasm codegen for `FCVTZS`/`FCVTZU`, `FMIN`/`FMAX`/`FMINNM`/`FMAXNM`, and NEON floating-point vector math (`FADD`/`FSUB`/`FMUL`/`FDIV`/`FMLA`/`FMLS` 2S/4S/2D + indexed element multiply-add) so 3D transforms, physics, and particle updates run at near-native JIT speed.
