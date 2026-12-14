// WasmAny Zero-Copy Binary WebGL2 Executor
// Decodes batched GLES 2.0 / 3.0 command buffers directly out of Go's WebAssembly.Memory
// on an OffscreenCanvas in the Web Worker (or main-thread <canvas> fallback).

(function (root) {
  'use strict';

  const TD = new TextDecoder('utf-8');
  const TE = new TextEncoder();

  class WasmAnyWebGL2 {
    constructor(canvas, opts = {}) {
      this.canvas = canvas;
      this.isOffscreen = Boolean(opts.offscreen);
      this.onActivated = opts.onActivated || null;
      this.onFrame = opts.onFrame || null;
      this.activated = false;

      const ctxAttrs = {
        alpha: false,
        depth: true,
        stencil: true,
        antialias: opts.antialias !== false,
        preserveDrawingBuffer: Boolean(opts.preserveDrawingBuffer),
        powerPreference: 'high-performance',
      };
      this.gl = canvas.getContext('webgl2', ctxAttrs);
      this.isWebGL2 = Boolean(this.gl);
      if (!this.gl) {
        this.gl = canvas.getContext('webgl', ctxAttrs) ||
          (typeof OffscreenCanvas !== 'undefined' && canvas instanceof OffscreenCanvas ? null : canvas.getContext('experimental-webgl', ctxAttrs));
      }
      if (!this.gl) {
        throw new Error('WebGL2/WebGL context creation failed');
      }

      this.buffers = new Map();
      this.textures = new Map();
      this.shaders = new Map();
      this.programs = new Map();
      this.vaos = new Map();
      this.fbos = new Map();
      this.rbos = new Map();
      this.samplers = new Map();
      this.uniformLocs = [null]; // 1-based integer IDs -> WebGLUniformLocation
      this.uniformLocCache = new Map(); // "progId:name" -> locId

      this._blit = null;

      // Performance telemetry
      this.frameCount = 0;
      this.totalDraws = 0;
      this.frameDraws = 0;
      this.lastFrameDraws = 0;
      this.fps = 0;
      this._fpsFrames = 0;
      this._fpsLastTs = performance.now();

      this._caps = this._detectCaps();
    }

    _detectCaps() {
      const gl = this.gl;
      const extETC = gl.getExtension('WEBGL_compressed_texture_etc') || gl.getExtension('WEBGL_compressed_texture_etc1');
      const extASTC = gl.getExtension('WEBGL_compressed_texture_astc');
      const extS3TC = gl.getExtension('WEBGL_compressed_texture_s3tc');
      gl.getExtension('EXT_color_buffer_float');
      gl.getExtension('OES_texture_float_linear');
      const dbg = gl.getExtension('WEBGL_debug_renderer_info');
      const renderer = dbg ? gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER);
      const vendor = dbg ? gl.getParameter(dbg.UNMASKED_VENDOR_WEBGL) : gl.getParameter(gl.VENDOR);
      const exts = [
        'GL_OES_element_index_uint',
        'GL_OES_standard_derivatives',
        'GL_OES_vertex_array_object',
        'GL_OES_texture_float',
        'GL_OES_texture_half_float',
        'GL_EXT_color_buffer_float',
        'GL_EXT_texture_filter_anisotropic',
      ];
      if (extETC) exts.push('GL_OES_compressed_ETC1_RGB8_texture');
      if (extASTC) exts.push('GL_KHR_texture_compression_astc_ldr');
      if (extS3TC) exts.push('GL_EXT_texture_compression_s3tc');
      return {
        maxTextureSize: gl.getParameter(gl.MAX_TEXTURE_SIZE) || 4096,
        maxCubeMapSize: gl.getParameter(gl.MAX_CUBE_MAP_TEXTURE_SIZE) || 4096,
        maxRenderbufferSize: gl.getParameter(gl.MAX_RENDERBUFFER_SIZE) || 4096,
        maxVertexAttribs: gl.getParameter(gl.MAX_VERTEX_ATTRIBS) || 16,
        maxTexImageUnits: gl.getParameter(gl.MAX_TEXTURE_IMAGE_UNITS) || 16,
        maxCombinedTexUnits: gl.getParameter(gl.MAX_COMBINED_TEXTURE_IMAGE_UNITS) || 32,
        maxDrawBuffers: this.isWebGL2 ? (gl.getParameter(gl.MAX_DRAW_BUFFERS) || 8) : 1,
        maxSamples: this.isWebGL2 ? (gl.getParameter(gl.MAX_SAMPLES) || 4) : 0,
        hasETC: Boolean(extETC),
        hasASTC: Boolean(extASTC),
        hasS3TC: Boolean(extS3TC),
        renderer: String(renderer || 'WebGL2'),
        vendor: String(vendor || 'WasmAny'),
        extensions: exts,
        offscreen: this.isOffscreen,
      };
    }

    _ensureActivated() {
      if (!this.activated) {
        this.activated = true;
        if (this.onActivated) this.onActivated('webgl2', this._caps);
      }
    }

    _ensureBlit() {
      if (this._blit) return this._blit;
      const gl = this.gl;
      const vsSrc = `#version 300 es
        const vec2 pos[4] = vec2[](vec2(-1,-1), vec2(1,-1), vec2(-1,1), vec2(1,1));
        const vec2 uv[4]  = vec2[](vec2(0,1), vec2(1,1), vec2(0,0), vec2(1,0));
        out vec2 vUV;
        void main() { vUV = uv[gl_VertexID]; gl_Position = vec4(pos[gl_VertexID], 0.0, 1.0); }`;
      const fsSrc = `#version 300 es
        precision mediump float;
        uniform sampler2D uTex;
        in vec2 vUV;
        out vec4 fragColor;
        void main() { fragColor = texture(uTex, vUV); }`;
      const vs = gl.createShader(gl.VERTEX_SHADER);
      gl.shaderSource(vs, vsSrc); gl.compileShader(vs);
      const fs = gl.createShader(gl.FRAGMENT_SHADER);
      gl.shaderSource(fs, fsSrc); gl.compileShader(fs);
      const prog = gl.createProgram();
      gl.attachShader(prog, vs); gl.attachShader(prog, fs); gl.linkProgram(prog);
      const tex = gl.createTexture();
      gl.bindTexture(gl.TEXTURE_2D, tex);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
      const vao = this.isWebGL2 ? gl.createVertexArray() : null;
      this._blit = { prog, tex, vao, uTex: gl.getUniformLocation(prog, 'uTex') };
      return this._blit;
    }

    _blitRGBA(w, h, pixels) {
      const gl = this.gl;
      const b = this._ensureBlit();
      if (this.canvas.width !== w || this.canvas.height !== h) {
        this.canvas.width = w;
        this.canvas.height = h;
      }
      const prevProg = gl.getParameter(gl.CURRENT_PROGRAM);
      const prevFBO = gl.getParameter(gl.FRAMEBUFFER_BINDING);
      const prevVAO = this.isWebGL2 ? gl.getParameter(gl.VERTEX_ARRAY_BINDING) : null;
      const prevDepth = gl.isEnabled(gl.DEPTH_TEST);
      const prevBlend = gl.isEnabled(gl.BLEND);
      const prevScissor = gl.isEnabled(gl.SCISSOR_TEST);

      gl.bindFramebuffer(gl.FRAMEBUFFER, null);
      gl.disable(gl.DEPTH_TEST);
      gl.disable(gl.BLEND);
      gl.disable(gl.SCISSOR_TEST);
      gl.viewport(0, 0, w, h);
      gl.useProgram(b.prog);
      if (b.vao) gl.bindVertexArray(b.vao);
      gl.activeTexture(gl.TEXTURE0);
      gl.bindTexture(gl.TEXTURE_2D, b.tex);
      gl.pixelStorei(gl.UNPACK_ALIGNMENT, 4);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, pixels);
      gl.uniform1i(b.uTex, 0);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);

      if (prevVAO) gl.bindVertexArray(prevVAO);
      gl.useProgram(prevProg);
      gl.bindFramebuffer(gl.FRAMEBUFFER, prevFBO);
      if (prevDepth) gl.enable(gl.DEPTH_TEST);
      if (prevBlend) gl.enable(gl.BLEND);
      if (prevScissor) gl.enable(gl.SCISSOR_TEST);
    }

    stats() {
      return {
        backend: this.isOffscreen ? 'webgl2-offscreen' : 'webgl2-main',
        renderer: this._caps.renderer,
        width: this.canvas.width,
        height: this.canvas.height,
        frames: this.frameCount,
        fps: Math.round(this.fps * 10) / 10,
        lastFrameDraws: this.lastFrameDraws,
        totalDraws: this.totalDraws,
      };
    }

    // Execute a binary command buffer slice (zero-copy over goMem.buffer!) and optional sync query.
    executeBatch(memBytes, byteOffset, byteLength, syncOp, syncArgs, syncStr) {
      const gl = this.gl;
      if (byteLength > 0) {
        this._runCommands(memBytes, byteOffset, byteLength);
      }
      if (!syncOp) {
        return { ret: 0, data: null };
      }
      return this._runSync(syncOp, syncArgs || [], syncStr || '');
    }

    _runSync(syncOp, args, str) {
      const gl = this.gl;
      switch (syncOp) {
        case 1: { // SyncGetUniformLocation
          const progId = args[0] >>> 0;
          const key = progId + ':' + str;
          if (this.uniformLocCache.has(key)) {
            return { ret: this.uniformLocCache.get(key), data: null };
          }
          const prog = this.programs.get(progId);
          if (!prog) return { ret: -1, data: null };
          const loc = gl.getUniformLocation(prog, str);
          if (loc === null || loc === undefined) {
            this.uniformLocCache.set(key, -1);
            return { ret: -1, data: null };
          }
          const id = this.uniformLocs.length;
          this.uniformLocs.push(loc);
          this.uniformLocCache.set(key, id);
          return { ret: id, data: null };
        }
        case 2: { // SyncGetAttribLocation
          const prog = this.programs.get(args[0] >>> 0);
          if (!prog) return { ret: -1, data: null };
          return { ret: gl.getAttribLocation(prog, str), data: null };
        }
        case 3: { // SyncGetUniformBlockIndex
          if (!this.isWebGL2) return { ret: -1, data: null };
          const prog = this.programs.get(args[0] >>> 0);
          if (!prog) return { ret: -1, data: null };
          const idx = gl.getUniformBlockIndex(prog, str);
          return { ret: idx === 0xFFFFFFFF ? -1 : idx, data: null };
        }
        case 4: { // SyncGetShaderiv
          const sh = this.shaders.get(args[0] >>> 0);
          if (!sh) return { ret: 0, data: null };
          const pname = args[1] >>> 0;
          if (pname === 0x8B84) { // GL_INFO_LOG_LENGTH
            const log = gl.getShaderInfoLog(sh) || '';
            return { ret: log.length > 0 ? log.length + 1 : 0, data: null };
          }
          const v = gl.getShaderParameter(sh, pname);
          return { ret: v ? (typeof v === 'number' ? v : 1) : 0, data: null };
        }
        case 5: { // SyncGetProgramiv
          const pr = this.programs.get(args[0] >>> 0);
          if (!pr) return { ret: 0, data: null };
          const pname = args[1] >>> 0;
          if (pname === 0x8B84) {
            const log = gl.getProgramInfoLog(pr) || '';
            return { ret: log.length > 0 ? log.length + 1 : 0, data: null };
          }
          const v = gl.getProgramParameter(pr, pname);
          return { ret: v ? (typeof v === 'number' ? v : 1) : 0, data: null };
        }
        case 6: { // SyncGetShaderInfoLog
          const sh = this.shaders.get(args[0] >>> 0);
          const log = sh ? (gl.getShaderInfoLog(sh) || '') : '';
          const bytes = TE.encode(log);
          return { ret: bytes.length, data: bytes };
        }
        case 7: { // SyncGetProgramInfoLog
          const pr = this.programs.get(args[0] >>> 0);
          const log = pr ? (gl.getProgramInfoLog(pr) || '') : '';
          const bytes = TE.encode(log);
          return { ret: bytes.length, data: bytes };
        }
        case 8: { // SyncCheckFramebufferStatus
          return { ret: gl.checkFramebufferStatus(args[0] >>> 0), data: null };
        }
        case 9: { // SyncGetError
          return { ret: gl.getError(), data: null };
        }
        case 10: { // SyncReadPixels
          const [x, y, w, h, fmt, typ] = args;
          if (w <= 0 || h <= 0) return { ret: 0, data: new Uint8Array(0) };
          const out = new Uint8Array(w * h * 4);
          gl.readPixels(x, y, w, h, fmt >>> 0, typ >>> 0, out);
          return { ret: out.length, data: out };
        }
        case 11: { // SyncGetCaps
          const bytes = TE.encode(JSON.stringify(this._caps));
          return { ret: bytes.length, data: bytes };
        }
        default:
          return { ret: 0, data: null };
      }
    }

    _runCommands(memBytes, baseOff, byteLength) {
      const gl = this.gl;
      const dv = new DataView(memBytes.buffer, baseOff, byteLength);
      let off = 0;

      const u8 = () => dv.getUint8(off++);
      const u16 = () => { const v = dv.getUint16(off, true); off += 2; return v; };
      const u32 = () => { const v = dv.getUint32(off, true); off += 4; return v; };
      const i32 = () => { const v = dv.getInt32(off, true); off += 4; return v; };
      const f32 = () => { const v = dv.getFloat32(off, true); off += 4; return v; };
      const bytesView = () => {
        const len = u32();
        const view = new Uint8Array(memBytes.buffer, baseOff + off, len);
        off += len;
        return view;
      };
      const f32View = () => {
        const len = u32();
        // Float32Array requires 4-byte alignment; copy only if unaligned
        const abs = baseOff + off;
        off += len;
        if ((abs & 3) === 0) return new Float32Array(memBytes.buffer, abs, len >> 2);
        const copy = new Uint8Array(len);
        copy.set(new Uint8Array(memBytes.buffer, abs, len));
        return new Float32Array(copy.buffer);
      };
      const i32View = () => {
        const len = u32();
        const abs = baseOff + off;
        off += len;
        if ((abs & 3) === 0) return new Int32Array(memBytes.buffer, abs, len >> 2);
        const copy = new Uint8Array(len);
        copy.set(new Uint8Array(memBytes.buffer, abs, len));
        return new Int32Array(copy.buffer);
      };
      const u32View = () => {
        const len = u32();
        const abs = baseOff + off;
        off += len;
        if ((abs & 3) === 0) return new Uint32Array(memBytes.buffer, abs, len >> 2);
        const copy = new Uint8Array(len);
        copy.set(new Uint8Array(memBytes.buffer, abs, len));
        return new Uint32Array(copy.buffer);
      };
      const str = () => TD.decode(bytesView());

      while (off + 2 <= byteLength) {
        const op = u16();
        switch (op) {
          case 0: break; // OpNop
          case 1: gl.viewport(i32(), i32(), i32(), i32()); break;
          case 2: gl.scissor(i32(), i32(), i32(), i32()); break;
          case 3: gl.clearColor(f32(), f32(), f32(), f32()); break;
          case 4: gl.clearDepth(f32()); break;
          case 5: gl.clearStencil(i32()); break;
          case 6: gl.clear(u32()); break;
          case 7: gl.enable(u32()); break;
          case 8: gl.disable(u32()); break;
          case 9: gl.blendFunc(u32(), u32()); break;
          case 10: gl.blendFuncSeparate(u32(), u32(), u32(), u32()); break;
          case 11: gl.blendEquation(u32()); break;
          case 12: gl.blendEquationSeparate(u32(), u32()); break;
          case 13: gl.blendColor(f32(), f32(), f32(), f32()); break;
          case 14: gl.depthFunc(u32()); break;
          case 15: gl.depthMask(u8() !== 0); break;
          case 16: gl.depthRange(f32(), f32()); break;
          case 17: gl.colorMask(u8() !== 0, u8() !== 0, u8() !== 0, u8() !== 0); break;
          case 18: gl.cullFace(u32()); break;
          case 19: gl.frontFace(u32()); break;
          case 20: gl.lineWidth(f32()); break;
          case 21: gl.polygonOffset(f32(), f32()); break;
          case 22: gl.stencilFunc(u32(), i32(), u32()); break;
          case 23: gl.stencilFuncSeparate(u32(), u32(), i32(), u32()); break;
          case 24: gl.stencilOp(u32(), u32(), u32()); break;
          case 25: gl.stencilOpSeparate(u32(), u32(), u32(), u32()); break;
          case 26: gl.stencilMask(u32()); break;
          case 27: gl.stencilMaskSeparate(u32(), u32()); break;
          case 28: gl.pixelStorei(u32(), i32()); break;
          case 29: gl.hint(u32(), u32()); break;
          case 30: gl.sampleCoverage(f32(), u8() !== 0); break;

          // Buffers
          case 40: this.buffers.set(u32(), gl.createBuffer()); break;
          case 41: { const id = u32(); gl.deleteBuffer(this.buffers.get(id) || null); this.buffers.delete(id); break; }
          case 42: { const t = u32(), id = u32(); gl.bindBuffer(t, id ? (this.buffers.get(id) || null) : null); break; }
          case 43: {
            const t = u32(), sz = u32(), usage = u32(), has = u8();
            if (has) gl.bufferData(t, bytesView(), usage);
            else gl.bufferData(t, sz, usage);
            break;
          }
          case 44: { const t = u32(), bo = u32(); gl.bufferSubData(t, bo, bytesView()); break; }
          case 45: { const t = u32(), idx = u32(), id = u32(); if (this.isWebGL2) gl.bindBufferBase(t, idx, id ? (this.buffers.get(id) || null) : null); break; }
          case 46: { const t = u32(), idx = u32(), id = u32(), bo = u32(), sz = u32(); if (this.isWebGL2) gl.bindBufferRange(t, idx, id ? (this.buffers.get(id) || null) : null, bo, sz); break; }
          case 47: { const rt = u32(), wt = u32(), ro = u32(), wo = u32(), sz = u32(); if (this.isWebGL2) gl.copyBufferSubData(rt, wt, ro, wo, sz); break; }

          // Shaders & Programs
          case 60: { const id = u32(), typ = u32(); this.shaders.set(id, gl.createShader(typ)); break; }
          case 61: { const id = u32(); gl.deleteShader(this.shaders.get(id) || null); this.shaders.delete(id); break; }
          case 62: { const id = u32(), s = str(); const sh = this.shaders.get(id); if (sh) gl.shaderSource(sh, s); break; }
          case 63: { const sh = this.shaders.get(u32()); if (sh) gl.compileShader(sh); break; }
          case 64: this.programs.set(u32(), gl.createProgram()); break;
          case 65: { const id = u32(); gl.deleteProgram(this.programs.get(id) || null); this.programs.delete(id); break; }
          case 66: { const p = this.programs.get(u32()), s = this.shaders.get(u32()); if (p && s) gl.attachShader(p, s); break; }
          case 67: { const p = this.programs.get(u32()), s = this.shaders.get(u32()); if (p && s) gl.detachShader(p, s); break; }
          case 68: { const p = this.programs.get(u32()); if (p) gl.linkProgram(p); break; }
          case 69: { const id = u32(); gl.useProgram(id ? (this.programs.get(id) || null) : null); break; }
          case 70: { const p = this.programs.get(u32()), idx = u32(), nm = str(); if (p) gl.bindAttribLocation(p, idx, nm); break; }
          case 71: { const p = this.programs.get(u32()), bi = u32(), bd = u32(); if (p && this.isWebGL2) gl.uniformBlockBinding(p, bi, bd); break; }

          // Uniforms
          case 80: { const loc = this.uniformLocs[i32()]; const v0 = i32(); if (loc) gl.uniform1i(loc, v0); break; }
          case 81: { const loc = this.uniformLocs[i32()]; const v0 = i32(), v1 = i32(); if (loc) gl.uniform2i(loc, v0, v1); break; }
          case 82: { const loc = this.uniformLocs[i32()]; const v0 = i32(), v1 = i32(), v2 = i32(); if (loc) gl.uniform3i(loc, v0, v1, v2); break; }
          case 83: { const loc = this.uniformLocs[i32()]; const v0 = i32(), v1 = i32(), v2 = i32(), v3 = i32(); if (loc) gl.uniform4i(loc, v0, v1, v2, v3); break; }
          case 84: { const loc = this.uniformLocs[i32()]; const v0 = f32(); if (loc) gl.uniform1f(loc, v0); break; }
          case 85: { const loc = this.uniformLocs[i32()]; const v0 = f32(), v1 = f32(); if (loc) gl.uniform2f(loc, v0, v1); break; }
          case 86: { const loc = this.uniformLocs[i32()]; const v0 = f32(), v1 = f32(), v2 = f32(); if (loc) gl.uniform3f(loc, v0, v1, v2); break; }
          case 87: { const loc = this.uniformLocs[i32()]; const v0 = f32(), v1 = f32(), v2 = f32(), v3 = f32(); if (loc) gl.uniform4f(loc, v0, v1, v2, v3); break; }
          case 88: { const loc = this.uniformLocs[i32()]; const v = i32View(); if (loc) gl.uniform1iv(loc, v); break; }
          case 89: { const loc = this.uniformLocs[i32()]; const v = i32View(); if (loc) gl.uniform2iv(loc, v); break; }
          case 90: { const loc = this.uniformLocs[i32()]; const v = i32View(); if (loc) gl.uniform3iv(loc, v); break; }
          case 91: { const loc = this.uniformLocs[i32()]; const v = i32View(); if (loc) gl.uniform4iv(loc, v); break; }
          case 92: { const loc = this.uniformLocs[i32()]; const v = f32View(); if (loc) gl.uniform1fv(loc, v); break; }
          case 93: { const loc = this.uniformLocs[i32()]; const v = f32View(); if (loc) gl.uniform2fv(loc, v); break; }
          case 94: { const loc = this.uniformLocs[i32()]; const v = f32View(); if (loc) gl.uniform3fv(loc, v); break; }
          case 95: { const loc = this.uniformLocs[i32()]; const v = f32View(); if (loc) gl.uniform4fv(loc, v); break; }
          case 96: { const loc = this.uniformLocs[i32()]; const tr = u8() !== 0; const v = f32View(); if (loc) gl.uniformMatrix2fv(loc, tr, v); break; }
          case 97: { const loc = this.uniformLocs[i32()]; const tr = u8() !== 0; const v = f32View(); if (loc) gl.uniformMatrix3fv(loc, tr, v); break; }
          case 98: { const loc = this.uniformLocs[i32()]; const tr = u8() !== 0; const v = f32View(); if (loc) gl.uniformMatrix4fv(loc, tr, v); break; }
          case 99: { const loc = this.uniformLocs[i32()]; const v0 = u32(); if (loc && this.isWebGL2) gl.uniform1ui(loc, v0); break; }
          case 100: { const loc = this.uniformLocs[i32()]; const v = u32View(); if (loc && this.isWebGL2) gl.uniform1uiv(loc, v); break; }

          // VAOs & Vertex Attributes
          case 110: { const id = u32(); if (this.isWebGL2) this.vaos.set(id, gl.createVertexArray()); break; }
          case 111: { const id = u32(); if (this.isWebGL2) { gl.deleteVertexArray(this.vaos.get(id) || null); this.vaos.delete(id); } break; }
          case 112: { const id = u32(); if (this.isWebGL2) gl.bindVertexArray(id ? (this.vaos.get(id) || null) : null); break; }
          case 113: gl.enableVertexAttribArray(u32()); break;
          case 114: gl.disableVertexAttribArray(u32()); break;
          case 115: gl.vertexAttribPointer(u32(), i32(), u32(), u8() !== 0, i32(), u32()); break;
          case 116: { const idx = u32(), sz = i32(), ty = u32(), st = i32(), po = u32(); if (this.isWebGL2) gl.vertexAttribIPointer(idx, sz, ty, st, po); break; }
          case 117: { const idx = u32(), div = u32(); if (this.isWebGL2) gl.vertexAttribDivisor(idx, div); break; }
          case 118: gl.vertexAttrib1f(u32(), f32()); break;
          case 119: gl.vertexAttrib2f(u32(), f32(), f32()); break;
          case 120: gl.vertexAttrib3f(u32(), f32(), f32(), f32()); break;
          case 121: gl.vertexAttrib4f(u32(), f32(), f32(), f32(), f32()); break;

          // Draw Calls
          case 130: this._ensureActivated(); gl.drawArrays(u32(), i32(), i32()); this.frameDraws++; this.totalDraws++; break;
          case 131: this._ensureActivated(); gl.drawElements(u32(), i32(), u32(), u32()); this.frameDraws++; this.totalDraws++; break;
          case 132: {
            this._ensureActivated();
            const m = u32(), f = i32(), c = i32(), inst = i32();
            if (this.isWebGL2) gl.drawArraysInstanced(m, f, c, inst);
            else gl.drawArrays(m, f, c);
            this.frameDraws++; this.totalDraws++;
            break;
          }
          case 133: {
            this._ensureActivated();
            const m = u32(), c = i32(), t = u32(), o = u32(), inst = i32();
            if (this.isWebGL2) gl.drawElementsInstanced(m, c, t, o, inst);
            else gl.drawElements(m, c, t, o);
            this.frameDraws++; this.totalDraws++;
            break;
          }
          case 134: {
            this._ensureActivated();
            const m = u32(), st = u32(), en = u32(), c = i32(), t = u32(), o = u32();
            if (this.isWebGL2) gl.drawRangeElements(m, st, en, c, t, o);
            else gl.drawElements(m, c, t, o);
            this.frameDraws++; this.totalDraws++;
            break;
          }

          // Textures & Samplers
          case 140: this.textures.set(u32(), gl.createTexture()); break;
          case 141: { const id = u32(); gl.deleteTexture(this.textures.get(id) || null); this.textures.delete(id); break; }
          case 142: gl.activeTexture(u32()); break;
          case 143: { const t = u32(), id = u32(); gl.bindTexture(t, id ? (this.textures.get(id) || null) : null); break; }
          case 144: gl.texParameteri(u32(), u32(), i32()); break;
          case 145: gl.texParameterf(u32(), u32(), f32()); break;
          case 146: {
            const t = u32(), lvl = i32(), ifmt = u32(), w = i32(), h = i32(), b = i32(), fmt = u32(), typ = u32(), has = u8();
            if (has) {
              const raw = bytesView();
              const px = this._typedPixels(raw, typ);
              gl.texImage2D(t, lvl, ifmt, w, h, b, fmt, typ, px);
            } else {
              gl.texImage2D(t, lvl, ifmt, w, h, b, fmt, typ, null);
            }
            break;
          }
          case 147: {
            const t = u32(), lvl = i32(), xo = i32(), yo = i32(), w = i32(), h = i32(), fmt = u32(), typ = u32();
            const px = this._typedPixels(bytesView(), typ);
            gl.texSubImage2D(t, lvl, xo, yo, w, h, fmt, typ, px);
            break;
          }
          case 148: {
            const t = u32(), lvls = i32(), ifmt = u32(), w = i32(), h = i32();
            if (this.isWebGL2) gl.texStorage2D(t, lvls, ifmt, w, h);
            break;
          }
          case 149: {
            const t = u32(), lvl = i32(), ifmt = u32(), w = i32(), h = i32(), d = i32(), b = i32(), fmt = u32(), typ = u32(), has = u8();
            const px = has ? this._typedPixels(bytesView(), typ) : null;
            if (this.isWebGL2) gl.texImage3D(t, lvl, ifmt, w, h, d, b, fmt, typ, px);
            break;
          }
          case 150: {
            const t = u32(), lvl = i32(), xo = i32(), yo = i32(), zo = i32(), w = i32(), h = i32(), d = i32(), fmt = u32(), typ = u32();
            const px = this._typedPixels(bytesView(), typ);
            if (this.isWebGL2) gl.texSubImage3D(t, lvl, xo, yo, zo, w, h, d, fmt, typ, px);
            break;
          }
          case 151: {
            const t = u32(), lvls = i32(), ifmt = u32(), w = i32(), h = i32(), d = i32();
            if (this.isWebGL2) gl.texStorage3D(t, lvls, ifmt, w, h, d);
            break;
          }
          case 152: {
            const t = u32(), lvl = i32(), ifmt = u32(), w = i32(), h = i32(), b = i32();
            gl.compressedTexImage2D(t, lvl, ifmt, w, h, b, bytesView());
            break;
          }
          case 153: {
            const t = u32(), lvl = i32(), xo = i32(), yo = i32(), w = i32(), h = i32(), fmt = u32();
            gl.compressedTexSubImage2D(t, lvl, xo, yo, w, h, fmt, bytesView());
            break;
          }
          case 154: gl.copyTexImage2D(u32(), i32(), u32(), i32(), i32(), i32(), i32(), i32()); break;
          case 155: gl.copyTexSubImage2D(u32(), i32(), i32(), i32(), i32(), i32(), i32(), i32()); break;
          case 156: gl.generateMipmap(u32()); break;
          case 157: { const id = u32(); if (this.isWebGL2) this.samplers.set(id, gl.createSampler()); break; }
          case 158: { const id = u32(); if (this.isWebGL2) { gl.deleteSampler(this.samplers.get(id) || null); this.samplers.delete(id); } break; }
          case 159: { const unit = u32(), id = u32(); if (this.isWebGL2) gl.bindSampler(unit, id ? (this.samplers.get(id) || null) : null); break; }
          case 160: { const s = this.samplers.get(u32()), p = u32(), v = i32(); if (s && this.isWebGL2) gl.samplerParameteri(s, p, v); break; }
          case 161: { const s = this.samplers.get(u32()), p = u32(), v = f32(); if (s && this.isWebGL2) gl.samplerParameterf(s, p, v); break; }

          // Framebuffers & Renderbuffers
          case 170: this.fbos.set(u32(), gl.createFramebuffer()); break;
          case 171: { const id = u32(); gl.deleteFramebuffer(this.fbos.get(id) || null); this.fbos.delete(id); break; }
          case 172: { const t = u32(), id = u32(); gl.bindFramebuffer(t, id ? (this.fbos.get(id) || null) : null); break; }
          case 173: { const t = u32(), att = u32(), tt = u32(), tid = u32(), lvl = i32(); gl.framebufferTexture2D(t, att, tt, tid ? (this.textures.get(tid) || null) : null, lvl); break; }
          case 174: { const t = u32(), att = u32(), tid = u32(), lvl = i32(), lyr = i32(); if (this.isWebGL2) gl.framebufferTextureLayer(t, att, tid ? (this.textures.get(tid) || null) : null, lvl, lyr); break; }
          case 175: { const t = u32(), att = u32(), rbt = u32(), rbid = u32(); gl.framebufferRenderbuffer(t, att, rbt, rbid ? (this.rbos.get(rbid) || null) : null); break; }
          case 176: this.rbos.set(u32(), gl.createRenderbuffer()); break;
          case 177: { const id = u32(); gl.deleteRenderbuffer(this.rbos.get(id) || null); this.rbos.delete(id); break; }
          case 178: { const t = u32(), id = u32(); gl.bindRenderbuffer(t, id ? (this.rbos.get(id) || null) : null); break; }
          case 179: gl.renderbufferStorage(u32(), u32(), i32(), i32()); break;
          case 180: { const t = u32(), s = i32(), ifmt = u32(), w = i32(), h = i32(); if (this.isWebGL2) gl.renderbufferStorageMultisample(t, s, ifmt, w, h); break; }
          case 181: {
            const cnt = u32();
            const arr = [];
            for (let i = 0; i < cnt; i++) arr.push(u32());
            if (this.isWebGL2) gl.drawBuffers(arr);
            break;
          }
          case 182: { const src = u32(); if (this.isWebGL2) gl.readBuffer(src); break; }
          case 183: {
            const sx0 = i32(), sy0 = i32(), sx1 = i32(), sy1 = i32(), dx0 = i32(), dy0 = i32(), dx1 = i32(), dy1 = i32(), m = u32(), flt = u32();
            if (this.isWebGL2) gl.blitFramebuffer(sx0, sy0, sx1, sy1, dx0, dy0, dx1, dy1, m, flt);
            break;
          }
          case 184: {
            const t = u32(), cnt = u32();
            const arr = [];
            for (let i = 0; i < cnt; i++) arr.push(u32());
            if (this.isWebGL2) gl.invalidateFramebuffer(t, arr);
            break;
          }
          case 185: { const b = u32(), db = i32(), v = f32View(); if (this.isWebGL2) gl.clearBufferfv(b, db, v); break; }
          case 186: { const b = u32(), db = i32(), v = i32View(); if (this.isWebGL2) gl.clearBufferiv(b, db, v); break; }
          case 187: { const b = u32(), db = i32(), v = u32View(); if (this.isWebGL2) gl.clearBufferuiv(b, db, v); break; }
          case 188: { const b = u32(), db = i32(), d = f32(), s = i32(); if (this.isWebGL2) gl.clearBufferfi(b, db, d, s); break; }

          case 200: { // OpBlitRGBA
            this._ensureActivated();
            const w = i32(), h = i32();
            this._blitRGBA(w, h, bytesView());
            this._markFrame();
            break;
          }
          case 210: gl.flush(); break;
          case 211: gl.finish(); break;
          case 212: { // OpSwapBuffers
            this._ensureActivated();
            const w = i32(), h = i32();
            if (w > 0 && h > 0 && (this.canvas.width !== w || this.canvas.height !== h)) {
              this.canvas.width = w;
              this.canvas.height = h;
            }
            this._markFrame();
            break;
          }
          case 213: { // OpResize
            const w = i32(), h = i32();
            if (w > 0 && h > 0 && (this.canvas.width !== w || this.canvas.height !== h)) {
              this.canvas.width = w;
              this.canvas.height = h;
            }
            break;
          }
          default:
            return;
        }
      }
    }

    _typedPixels(u8View, typ) {
      if (typ === 0x1406) { // GL_FLOAT
        if ((u8View.byteOffset & 3) === 0) return new Float32Array(u8View.buffer, u8View.byteOffset, u8View.byteLength >> 2);
        const c = new Uint8Array(u8View); return new Float32Array(c.buffer);
      }
      if (typ === 0x1403 || typ === 0x8033 || typ === 0x8034 || typ === 0x8363 || typ === 0x140B) { // UNSIGNED_SHORT / 565 / 4444 / HALF_FLOAT
        if ((u8View.byteOffset & 1) === 0) return new Uint16Array(u8View.buffer, u8View.byteOffset, u8View.byteLength >> 1);
        const c = new Uint8Array(u8View); return new Uint16Array(c.buffer);
      }
      return u8View;
    }

    _markFrame() {
      this.frameCount++;
      this.lastFrameDraws = this.frameDraws;
      this.frameDraws = 0;
      this._fpsFrames++;
      const now = performance.now();
      const dt = now - this._fpsLastTs;
      if (dt >= 500) {
        this.fps = (this._fpsFrames * 1000) / dt;
        this._fpsFrames = 0;
        this._fpsLastTs = now;
      }
      if (this.onFrame) this.onFrame(this.stats());
    }
  }

  root.WasmAnyWebGL2 = WasmAnyWebGL2;
})(typeof self !== 'undefined' ? self : window);
