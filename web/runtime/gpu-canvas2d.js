// WasmAny Zero-Copy Binary 2D Canvas Executor
// Renders batched Android Canvas / SurfaceView and iOS CoreGraphics (CGContext) draw calls
// on an OffscreenCanvas 2D context in the Web Worker (or main-thread <canvas> fallback).

(function (root) {
  'use strict';

  const TD = new TextDecoder('utf-8');

  function argbToCSS(argb) {
    const a = ((argb >>> 24) & 0xFF) / 255;
    const r = (argb >>> 16) & 0xFF;
    const g = (argb >>> 8) & 0xFF;
    const b = argb & 0xFF;
    return `rgba(${r},${g},${b},${a.toFixed(3)})`;
  }

  class WasmAnyCanvas2D {
    constructor(canvas, opts = {}) {
      this.canvas = canvas;
      this.isOffscreen = Boolean(opts.offscreen);
      this.onActivated = opts.onActivated || null;
      this.onFrame = opts.onFrame || null;
      this.activated = false;
      this.ctx = canvas.getContext('2d', { alpha: false });
      if (!this.ctx) {
        throw new Error('Canvas 2D context creation failed');
      }
      this.bitmaps = new Map();
      this.frameCount = 0;
      this.fps = 0;
      this._fpsFrames = 0;
      this._fpsLastTs = performance.now();
    }

    _ensureActivated() {
      if (!this.activated) {
        this.activated = true;
        if (this.onActivated) this.onActivated('canvas2d');
      }
    }

    stats() {
      return {
        backend: this.isOffscreen ? 'canvas2d-offscreen' : 'canvas2d-main',
        width: this.canvas.width,
        height: this.canvas.height,
        frames: this.frameCount,
        fps: Math.round(this.fps * 10) / 10,
      };
    }

    executeBatch(memBytes, baseOff, byteLength) {
      if (byteLength <= 0) return;
      const ctx = this.ctx;
      const dv = new DataView(memBytes.buffer, baseOff, byteLength);
      let off = 0;

      const u8 = () => dv.getUint8(off++);
      const u16 = () => { const v = dv.getUint16(off, true); off += 2; return v; };
      const u32 = () => { const v = dv.getUint32(off, true); off += 4; return v; };
      const i32 = () => { const v = dv.getInt32(off, true); off += 4; return v; };
      const f32 = () => { const v = dv.getFloat32(off, true); off += 4; return v; };
      const bytesView = () => {
        const len = u32();
        const v = new Uint8Array(memBytes.buffer, baseOff + off, len);
        off += len;
        return v;
      };
      const str = () => TD.decode(bytesView());
      const tracePath = (cnt) => {
        ctx.beginPath();
        for (let i = 0; i < cnt; i++) {
          const v = u8();
          if (v === 0) ctx.moveTo(f32(), f32());
          else if (v === 1) ctx.lineTo(f32(), f32());
          else if (v === 2) ctx.quadraticCurveTo(f32(), f32(), f32(), f32());
          else if (v === 3) ctx.bezierCurveTo(f32(), f32(), f32(), f32(), f32(), f32());
          else if (v === 4) ctx.closePath();
        }
      };

      while (off + 2 <= byteLength) {
        const op = u16();
        switch (op) {
          case 1: { // C2DResize
            const w = i32(), h = i32();
            if (w > 0 && h > 0 && (this.canvas.width !== w || this.canvas.height !== h)) {
              this.canvas.width = w;
              this.canvas.height = h;
            }
            break;
          }
          case 2: { // C2DClear
            const col = argbToCSS(u32());
            ctx.save();
            ctx.setTransform(1, 0, 0, 1, 0, 0);
            ctx.fillStyle = col;
            ctx.fillRect(0, 0, this.canvas.width, this.canvas.height);
            ctx.restore();
            break;
          }
          case 3: ctx.save(); break;
          case 4: ctx.restore(); break;
          case 5: ctx.translate(f32(), f32()); break;
          case 6: ctx.scale(f32(), f32()); break;
          case 7: ctx.rotate(f32()); break;
          case 8: { // C2DClipRect
            const x = f32(), y = f32(), w = f32(), h = f32();
            ctx.beginPath();
            ctx.rect(x, y, w, h);
            ctx.clip();
            break;
          }
          case 9: { // C2DDrawRect
            const x = f32(), y = f32(), w = f32(), h = f32(), col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32();
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.strokeRect(x, y, w, h); }
            else { ctx.fillStyle = col; ctx.fillRect(x, y, w, h); }
            break;
          }
          case 10: { // C2DDrawRoundRect
            const x = f32(), y = f32(), w = f32(), h = f32(), rx = f32(), ry = f32(), col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32();
            const r = Math.min(rx, ry, w / 2, h / 2);
            ctx.beginPath();
            if (ctx.roundRect) ctx.roundRect(x, y, w, h, r);
            else {
              ctx.moveTo(x + r, y);
              ctx.arcTo(x + w, y, x + w, y + h, r);
              ctx.arcTo(x + w, y + h, x, y + h, r);
              ctx.arcTo(x, y + h, x, y, r);
              ctx.arcTo(x, y, x + w, y, r);
              ctx.closePath();
            }
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.stroke(); }
            else { ctx.fillStyle = col; ctx.fill(); }
            break;
          }
          case 11: { // C2DDrawCircle
            const cx = f32(), cy = f32(), r = f32(), col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32();
            ctx.beginPath();
            ctx.arc(cx, cy, Math.max(0, r), 0, Math.PI * 2);
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.stroke(); }
            else { ctx.fillStyle = col; ctx.fill(); }
            break;
          }
          case 12: { // C2DDrawOval
            const x = f32(), y = f32(), w = f32(), h = f32(), col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32();
            ctx.beginPath();
            ctx.ellipse(x + w / 2, y + h / 2, Math.abs(w / 2), Math.abs(h / 2), 0, 0, Math.PI * 2);
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.stroke(); }
            else { ctx.fillStyle = col; ctx.fill(); }
            break;
          }
          case 13: { // C2DDrawLine
            const x0 = f32(), y0 = f32(), x1 = f32(), y1 = f32(), col = argbToCSS(u32()), sw = f32();
            ctx.beginPath();
            ctx.moveTo(x0, y0);
            ctx.lineTo(x1, y1);
            ctx.strokeStyle = col;
            ctx.lineWidth = sw || 1;
            ctx.stroke();
            break;
          }
          case 14: { // C2DDrawArc
            const x = f32(), y = f32(), w = f32(), h = f32(), startDeg = f32(), sweepDeg = f32(), useCenter = u8() !== 0, col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32();
            const cx = x + w / 2, cy = y + h / 2;
            const sRad = (startDeg * Math.PI) / 180;
            const eRad = ((startDeg + sweepDeg) * Math.PI) / 180;
            ctx.beginPath();
            if (useCenter) ctx.moveTo(cx, cy);
            ctx.ellipse(cx, cy, Math.abs(w / 2), Math.abs(h / 2), 0, sRad, eRad, sweepDeg < 0);
            if (useCenter) ctx.closePath();
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.stroke(); }
            else { ctx.fillStyle = col; ctx.fill(); }
            break;
          }
          case 15: { // C2DDrawText
            const x = f32(), y = f32(), sz = f32(), col = argbToCSS(u32()), align = u8(), bold = u8() !== 0, text = str();
            ctx.fillStyle = col;
            ctx.font = `${bold ? '700 ' : ''}${Math.max(8, sz)}px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`;
            ctx.textAlign = align === 1 ? 'center' : (align === 2 ? 'right' : 'left');
            ctx.fillText(text, x, y);
            break;
          }
          case 16: { // C2DUploadBitmap
            const id = u32(), w = i32(), h = i32(), rgba = bytesView();
            if (w > 0 && h > 0 && rgba.length >= w * h * 4) {
              const oc = typeof OffscreenCanvas !== 'undefined'
                ? new OffscreenCanvas(w, h)
                : Object.assign(document.createElement('canvas'), { width: w, height: h });
              const octx = oc.getContext('2d');
              const imgData = octx.createImageData(w, h);
              imgData.data.set(rgba.subarray(0, w * h * 4));
              octx.putImageData(imgData, 0, 0);
              this.bitmaps.set(id, oc);
            }
            break;
          }
          case 17: { // C2DDrawBitmap
            const id = u32(), sx = f32(), sy = f32(), sw = f32(), sh = f32(), dx = f32(), dy = f32(), dw = f32(), dh = f32(), alpha = f32();
            const bmp = this.bitmaps.get(id);
            if (bmp) {
              ctx.save();
              ctx.globalAlpha = Math.max(0, Math.min(1, alpha));
              ctx.drawImage(bmp, sx, sy, sw || bmp.width, sh || bmp.height, dx, dy, dw || bmp.width, dh || bmp.height);
              ctx.restore();
            }
            break;
          }
          case 18: { // C2DDrawPath
            const col = argbToCSS(u32()), stroke = u8() !== 0, sw = f32(), cnt = u32();
            tracePath(cnt);
            if (stroke) { ctx.strokeStyle = col; ctx.lineWidth = sw || 1; ctx.stroke(); }
            else { ctx.fillStyle = col; ctx.fill(); }
            break;
          }
          case 19: { // C2DPresent
            this._ensureActivated();
            this.frameCount++;
            this._fpsFrames++;
            const now = performance.now();
            const dt = now - this._fpsLastTs;
            if (dt >= 500) {
              this.fps = (this._fpsFrames * 1000) / dt;
              this._fpsFrames = 0;
              this._fpsLastTs = now;
            }
            if (this.onFrame) this.onFrame(this.stats());
            break;
          }
          case 20: ctx.transform(f32(), f32(), f32(), f32(), f32(), f32()); break;
          case 21: { // C2DClipPath
            const rule = u8() ? "evenodd" : "nonzero";
            tracePath(u32());
            ctx.clip(rule);
            break;
          }
          case 22: { // C2DStroke
            ctx.lineCap = ["butt", "round", "square"][u8()] || "butt";
            ctx.lineJoin = ["miter", "round", "bevel"][u8()] || "miter";
            ctx.miterLimit = f32();
            break;
          }
          default:
            return;
        }
      }
    }
  }

  root.WasmAnyCanvas2D = WasmAnyCanvas2D;
})(typeof self !== 'undefined' ? self : window);
