package rt

import (
	"encoding/binary"
	"math"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	trackStopped            = 1
	trackPaused             = 2
	trackPlaying            = 3
	defaultTrackBufferBytes = 4096
	maxTrackBufferSamples   = 1 << 20
)

type audioTrackCfg struct {
	mu                             sync.Mutex
	bufferBytes                    int
	state                          int
	released                       bool
	pending                        []int16
	sampleRate, channels, encoding int
	speed                          float32
	written                        int
	gain                           [2]float32
}

func newTrack(sr, ch, encoding int) *audioTrackCfg {
	return &audioTrackCfg{sampleRate: sr, channels: ch, encoding: encoding, speed: 1, state: trackStopped, bufferBytes: defaultTrackBufferBytes, gain: [2]float32{1, 1}}
}

func audioFloat(f float32) int16 {
	if f != f {
		return 0
	}
	if f <= -1 {
		return -32768
	}
	if f >= 1 {
		return 32767
	}
	return int16(f * 32768)
}

func (cfg *audioTrackCfg) queueCapacity() int {
	bytesPerSample := 2
	switch cfg.encoding {
	case 3:
		bytesPerSample = 1
	case 4:
		bytesPerSample = 4
	}
	return min(cfg.bufferBytes/bytesPerSample, maxTrackBufferSamples)
}

func (e *Env) emitTrackPCM(cfg *audioTrackCfg, pcm []int16) {
	for len(pcm) > 0 {
		packet := pcm[:min(len(pcm), 8192)]
		if cfg.gain != [2]float32{1, 1} {
			for i, sample := range packet {
				packet[i] = int16(float32(sample) * cfg.gain[i&1])
			}
		}
		cfg.written += len(packet) / cfg.channels
		e.Audio.WritePCM16(cfg.sampleRate, cfg.channels, packet)
		pcm = pcm[len(packet):]
	}
}

func (e *Env) trackSamples(cfg *audioTrackCfg, n int, sample func(int) int16) int {
	queued := cfg.state != trackPlaying
	if queued {
		n = min(n, max(0, cfg.queueCapacity()-len(cfg.pending)))
	}
	n -= n % cfg.channels
	if queued {
		start := len(cfg.pending)
		cfg.pending = append(cfg.pending, make([]int16, n)...)
		for i := 0; i < n; i++ {
			cfg.pending[start+i] = sample(i)
		}
		return n
	}
	for start := 0; start < n; start += 8192 {
		pcm := make([]int16, min(n-start, 8192))
		for i := range pcm {
			pcm[i] = sample(start + i)
		}
		e.emitTrackPCM(cfg, pcm)
	}
	return n
}

func (e *Env) trackBytes(cfg *audioTrackCfg, data []byte) int {
	// Android ARM64 uses little-endian PCM, irrespective of ByteBuffer.order.
	switch cfg.encoding {
	case 3:
		return e.trackSamples(cfg, len(data), func(i int) int16 { return (int16(data[i]) - 128) << 8 })
	case 1, 2:
		return 2 * e.trackSamples(cfg, len(data)/2, func(i int) int16 { return int16(binary.LittleEndian.Uint16(data[2*i:])) })
	case 4:
		return 4 * e.trackSamples(cfg, len(data)/4, func(i int) int16 { return audioFloat(math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))) })
	}
	return -3 // ERROR_INVALID_OPERATION
}

func (e *Env) registerTrackWrites() {
	v := e.VM
	const track = "Landroid/media/AudioTrack;"
	for name, volume := range map[string]float32{"getMinVolume": 0, "getMaxVolume": 1} {
		v.RegisterNative(track, name, "()F", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.FloatVal(volume), nil })
	}
	for name, desc := range map[string]string{"setVolume": "(F)I", "setStereoVolume": "(FF)I"} {
		v.RegisterNative(track, name, desc, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			cfg, _ := s.Data.(*audioTrackCfg)
			if cfg == nil {
				return vm.IntVal(-3), nil
			}
			cfg.mu.Lock()
			defer cfg.mu.Unlock()
			if cfg.released {
				return vm.IntVal(-3), nil
			}
			l, r := a[0].Float(), a[len(a)-1].Float()
			if l != l || r != r {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "NaN gain")
			}
			if cfg.channels == 1 {
				r = l
			}
			cfg.gain = [2]float32{min(1, max(0, l)), min(1, max(0, r))}
			return vm.IntVal(0), nil
		})
	}
	for _, desc := range []string{"([BII)I", "([BIII)I", "([SII)I", "([SIII)I", "([FIII)I", "(Ljava/nio/ByteBuffer;II)I", "(Ljava/nio/ByteBuffer;IIJ)I"} {
		v.RegisterNative(track, "write", desc, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			cfg, _ := s.Data.(*audioTrackCfg)
			if cfg == nil {
				return vm.IntVal(-3), nil
			}
			cfg.mu.Lock()
			defer cfg.mu.Unlock()
			if cfg.released || cfg.channels < 1 || cfg.channels > 2 {
				return vm.IntVal(-3), nil
			}
			src := a[0].Ref
			bad := vm.IntVal(-2)
			if src == nil {
				return bad, nil
			}
			modeIndex := 3
			if desc[1] == 'L' {
				modeIndex = 2
			}
			if modeIndex < len(a) && uint32(a[modeIndex].Int()) > 1 {
				return bad, nil
			}
			if desc[1] == 'L' {
				if b := bindDirectArray(src); b != nil && b.elemSz != 1 {
					return bad, nil
				}
				raw, pos, lim, ok := nioByteBuffer(src)
				n := int(a[1].Int())
				if !ok || n < 0 || n > *lim-*pos {
					return bad, nil
				}
				raw = raw[*pos:*lim]
				count := e.trackBytes(cfg, raw[:n])
				if count > 0 {
					*pos += count
				}
				return vm.IntVal(int32(count)), nil
			}
			off, n := int(a[1].Int()), int(a[2].Int())
			if off < 0 || n < 0 {
				return bad, nil
			}
			if desc[2] == 'B' {
				raw := src.Bytes()
				if off > len(raw)-n {
					return bad, nil
				}
				return vm.IntVal(int32(e.trackBytes(cfg, raw[off:off+n]))), nil
			}
			values := src.Ints()
			if off > len(values)-n {
				return bad, nil
			}
			values = values[off : off+n]
			count := e.trackSamples(cfg, n, func(i int) int16 {
				if desc[2] == 'F' {
					return audioFloat(math.Float32frombits(uint32(values[i])))
				}
				return int16(values[i])
			})
			return vm.IntVal(int32(count)), nil
		})
	}
}

func (cfg *audioTrackCfg) applyFormat(format *vm.Object) {
	if format == nil {
		return
	}
	if sr := int(format.GetField("_sr").Int()); sr > 0 {
		cfg.sampleRate = sr
	}
	if ch := int(format.GetField("_ch").Int()); ch > 0 {
		cfg.channels = ch
	}
	if enc := int(format.GetField("_enc").Int()); enc > 0 {
		cfg.encoding = enc
	}
}

func (e *Env) registerTrackState() {
	const track = "Landroid/media/AudioTrack;"
	for _, name := range []string{"play", "pause", "stop", "flush", "release"} {
		e.VM.RegisterNative(track, name, "()V", func(v *vm.VM, s *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			cfg, _ := s.Data.(*audioTrackCfg)
			if cfg == nil {
				return vm.NullVal(), nil
			}
			cfg.mu.Lock()
			defer cfg.mu.Unlock()
			if cfg.released {
				return vm.NullVal(), nil
			}
			switch name {
			case "play":
				cfg.state = trackPlaying
				e.emitTrackPCM(cfg, cfg.pending)
				cfg.pending = nil
			case "pause":
				if cfg.state == trackPlaying {
					cfg.state = trackPaused
				}
			case "stop":
				cfg.state = trackStopped
				cfg.pending = nil
				cfg.written = 0
			case "flush":
				if cfg.state != trackPlaying {
					cfg.pending = nil
					cfg.written = 0
				}
			case "release":
				cfg.state = trackStopped
				cfg.released = true
				cfg.pending = nil
				cfg.written = 0
			}
			return vm.NullVal(), nil
		})
	}
	for _, name := range []string{"getState", "getPlayState", "getPlaybackHeadPosition"} {
		e.VM.RegisterNative(track, name, "()I", func(v *vm.VM, s *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			cfg, _ := s.Data.(*audioTrackCfg)
			if cfg == nil {
				if name == "getPlayState" {
					return vm.IntVal(trackStopped), nil
				}
				return vm.IntVal(0), nil
			}
			cfg.mu.Lock()
			defer cfg.mu.Unlock()
			switch name {
			case "getState":
				if cfg.released {
					return vm.IntVal(0), nil
				}
				return vm.IntVal(1), nil
			case "getPlayState":
				return vm.IntVal(int32(cfg.state)), nil
			default:
				return vm.IntVal(int32(cfg.written)), nil
			}
		})
	}
}
