package gpu

import "sync"

// AudioSink consumes interleaved 16-bit signed PCM frames from guest audio APIs
// (Android AudioTrack / OpenSL ES / AAudio, iOS AudioQueue / AVAudioEngine).
type AudioSink func(sampleRate, channels int, pcm []int16)

// AudioBridge decouples guest PCM producers from the host Web Audio API output.
type AudioBridge struct {
	mu      sync.RWMutex
	sink    AudioSink
	Packets uint64
	Samples uint64
}

func NewAudioBridge(sink AudioSink) *AudioBridge {
	return &AudioBridge{sink: sink}
}

func (a *AudioBridge) SetSink(sink AudioSink) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sink = sink
}

func (a *AudioBridge) WritePCM16(sampleRate, channels int, pcm []int16) {
	if len(pcm) == 0 || sampleRate <= 0 || channels <= 0 {
		return
	}
	a.mu.RLock()
	s := a.sink
	a.mu.RUnlock()
	a.mu.Lock()
	a.Packets++
	a.Samples += uint64(len(pcm))
	a.mu.Unlock()
	if s != nil {
		s(sampleRate, channels, pcm)
	}
}
