// WasmAny Web Audio API PCM Bridge
// Streams interleaved Int16 PCM packets from guest AudioTrack / OpenSL ES / AAudio / CoreAudio
// into the browser's hardware audio output with seamless drift clamping and mute control.

(function (root) {
  'use strict';

  class WasmAnyAudio {
    constructor() {
      this.ctx = null;
      this.gain = null;
      this.muted = false;
      this.nextPlayTime = 0;
    }

    ensureContext() {
      if (this.ctx) {
        if (this.ctx.state === 'suspended') {
          this.ctx.resume().catch(() => {});
        }
        return this.ctx;
      }
      const AC = root.AudioContext || root.webkitAudioContext;
      if (!AC) return null;
      try {
        this.ctx = new AC();
        this.gain = this.ctx.createGain();
        this.gain.gain.value = this.muted ? 0 : 1;
        this.gain.connect(this.ctx.destination);
        this.nextPlayTime = this.ctx.currentTime;
      } catch (_) {
        return null;
      }
      return this.ctx;
    }

    setMuted(m) {
      this.muted = Boolean(m);
      if (this.gain) this.gain.gain.value = this.muted ? 0 : 1;
    }

    enqueuePCM16(sampleRate, channels, int16Buffer) {
      if (this.muted || !sampleRate || !channels) return;
      const ctx = this.ensureContext();
      if (!ctx || ctx.state !== 'running') return;
      const pcm = int16Buffer instanceof Int16Array ? int16Buffer : new Int16Array(int16Buffer);
      const frames = Math.floor(pcm.length / channels);
      if (frames <= 0) return;

      const buf = ctx.createBuffer(channels, frames, sampleRate);
      for (let ch = 0; ch < channels; ch++) {
        const dst = buf.getChannelData(ch);
        for (let i = 0; i < frames; i++) {
          dst[i] = pcm[i * channels + ch] / 32768.0;
        }
      }

      const now = ctx.currentTime;
      if (this.nextPlayTime < now || this.nextPlayTime > now + 0.35) {
        this.nextPlayTime = now + 0.015;
      }
      const src = ctx.createBufferSource();
      src.buffer = buf;
      src.connect(this.gain);
      src.start(this.nextPlayTime);
      this.nextPlayTime += buf.duration;
    }

    close() {
      if (this.ctx) {
        try { this.ctx.close(); } catch (_) {}
        this.ctx = null;
        this.gain = null;
      }
    }
  }

  root.WasmAnyAudio = WasmAnyAudio;
})(typeof self !== 'undefined' ? self : window);
