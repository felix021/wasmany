package harmony

import (
	"bytes"
	"encoding/binary"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	nativeHiLogLibrary = "libhilog_ndk.z.so"
	hiLogDebug         = 3
	hiLogFatal         = 7
	maxHiLogFormat     = 1024
	maxHiLogMessage    = 1024
	maxHiLogTag        = 63
	hiLogBurst         = 128
)

var nativeHiLogCalls = map[string]bool{
	"OH_LOG_Print": true, "OH_LOG_VPrint": true, "OH_LOG_PrintMsg": true, "OH_LOG_PrintMsgByLen": true,
	"OH_LOG_IsLoggable": true, "OH_LOG_SetMinLogLevel": true, "OH_LOG_SetLogLevel": true,
}

var nativeHiLogLevels = [...]string{"debug", "info", "warn", "error", "fatal"}

type nativeHiLogState struct {
	minLevel int32
	until    time.Time
	count    int
}

func nativeHiLogLevelValid(level int32) bool {
	return level >= hiLogDebug && level <= hiLogFatal
}

func (s *nativeHiLogState) refresh(now time.Time) {
	if !now.Before(s.until) {
		s.until = now.Add(time.Second)
		s.count = 0
	}
}

func (s *nativeHiLogState) allow() bool {
	if s.count >= hiLogBurst {
		return false
	}
	s.count++
	return true
}

func (m *nativeModule) hiLog(name string, cpu *arm64.CPU) {
	s := &m.rt.nativeHiLog
	switch name {
	case "OH_LOG_SetMinLogLevel":
		if level := int32(cpu.X[0]); nativeHiLogLevelValid(level) {
			s.minLevel = level
		}
		return
	case "OH_LOG_SetLogLevel":
		level, prefer := int32(cpu.X[0]), int32(cpu.X[1])
		switch {
		case prefer == 0 || prefer == 2 && nativeHiLogLevelValid(level):
			// The virtual system allows DEBUG. PREFER_OPEN_LOG cannot
			// make it any more permissive, and UNSET clears the override.
			s.minLevel = 0
		case prefer == 1 && nativeHiLogLevelValid(level):
			s.minLevel = level
		}
		return
	case "OH_LOG_IsLoggable":
		level := int32(cpu.X[2])
		tag := cpu.X[1]
		cpu.X[0] = 0
		if m.rt.OnHiLog != nil && nativeHiLogLevelValid(level) && level >= s.minLevel {
			if _, ok := hiLogTag(cpu.Mem, tag); ok {
				cpu.X[0] = 1
			}
		}
		return
	}

	logType, level := int32(cpu.X[0]), int32(cpu.X[1])
	cpu.X[0] = uint64(^uint32(0))
	sink := m.rt.OnHiLog
	if sink == nil || logType != 0 || !nativeHiLogLevelValid(level) || level < s.minLevel {
		return
	}
	// One clock sample bounds work even when a guest loop continues to
	// invoke HiLog after the current burst has been exhausted.
	if !m.hiLogClockChecked {
		s.refresh(time.Now())
		m.hiLogClockChecked = true
	}
	if !s.allow() {
		return
	}

	var tag, message []byte
	var ok bool
	switch name {
	case "OH_LOG_PrintMsgByLen":
		tag, ok = hiLogBytes(cpu.Mem, cpu.X[3], min(cpu.X[4], maxHiLogTag))
		if !ok {
			return
		}
		message, ok = hiLogBytes(cpu.Mem, cpu.X[5], min(cpu.X[6], maxHiLogMessage))
	default:
		tag, ok = hiLogTag(cpu.Mem, cpu.X[3])
		if !ok {
			return
		}
		if name == "OH_LOG_PrintMsg" {
			message, ok = hiLogString(cpu.Mem, cpu.X[4], maxHiLogMessage, false)
		} else {
			var format []byte
			format, ok = hiLogString(cpu.Mem, cpu.X[4], maxHiLogFormat, true)
			if !ok {
				return
			}
			args := hiLogArgs{cpu: cpu, gp: 5, stack: cpu.SP}
			if name == "OH_LOG_VPrint" && !args.initVAList(cpu.X[5]) {
				return
			}
			message, ok = formatHiLog(format, &args)
		}
	}
	if ok {
		sink(nativeHiLogLevels[level-hiLogDebug], string(tag), string(message))
		cpu.X[0] = uint64(len(message))
	}
}

func hiLogTag(memory *mem.Memory, ptr uint64) ([]byte, bool) {
	if ptr == 0 {
		return nil, true
	}
	return hiLogString(memory, ptr, maxHiLogTag, false)
}

func hiLogBytes(memory *mem.Memory, ptr, n uint64) ([]byte, bool) {
	if n == 0 {
		return nil, true
	}
	return memory.Slice(ptr, n)
}

// Read at most limit bytes, even when the caller supplies a malformed string.
// A format must end within the limit so a cut privacy marker cannot be parsed.
func hiLogString(memory *mem.Memory, addr uint64, limit int, requireNUL bool) ([]byte, bool) {
	if addr == 0 {
		return nil, false
	}
	if limit == 0 {
		return nil, true
	}
	if data, ok := memory.Slice(addr, uint64(limit)); ok {
		return hiLogStringEnd(data, limit, requireNUL)
	}
	_, regions := memory.SnapshotRegions()
	for _, region := range regions {
		if offset := addr - region.Start; offset < uint64(len(region.Data)) {
			data := region.Data[offset:min(uint64(len(region.Data)), offset+uint64(limit))]
			return hiLogStringEnd(data, limit, requireNUL)
		}
	}
	return nil, false
}

func hiLogStringEnd(data []byte, limit int, requireNUL bool) ([]byte, bool) {
	if end := bytes.IndexByte(data, 0); end >= 0 {
		return data[:end], true
	}
	return data, !requireNUL && len(data) == limit
}

type hiLogArgs struct {
	cpu            *arm64.CPU
	gp, fp         int
	stack          uint64
	vaList         bool
	grTop, vrTop   uint64
	grOffs, vrOffs int32
}

// HarmonyOS follows AAPCS64's LP64 va_list. The five fixed arguments use X0-X4
// for both entry points. OH_LOG_VPrint's aggregate is passed indirectly in X5.
func (a *hiLogArgs) initVAList(ptr uint64) bool {
	data, ok := a.cpu.Mem.Slice(ptr, 32)
	if !ok {
		return false
	}
	a.vaList = true
	a.stack = binary.LittleEndian.Uint64(data[:8])
	a.grTop = binary.LittleEndian.Uint64(data[8:16])
	a.vrTop = binary.LittleEndian.Uint64(data[16:24])
	a.grOffs = int32(binary.LittleEndian.Uint32(data[24:28]))
	a.vrOffs = int32(binary.LittleEndian.Uint32(data[28:32]))
	return a.grOffs >= -64 && a.grOffs%8 == 0 && a.vrOffs >= -128 && a.vrOffs%16 == 0
}

func (a *hiLogArgs) next(floating bool) (uint64, bool) {
	if a.vaList {
		if floating && a.vrOffs < 0 {
			ptr := a.vrTop + uint64(a.vrOffs)
			a.vrOffs += 16
			return a.load(ptr)
		}
		if !floating && a.grOffs < 0 {
			ptr := a.grTop + uint64(a.grOffs)
			a.grOffs += 8
			return a.load(ptr)
		}
	} else {
		if floating && a.fp < 8 {
			value := a.cpu.V[a.fp][0]
			a.fp++
			return value, true
		}
		if !floating && a.gp < 8 {
			value := a.cpu.X[a.gp]
			a.gp++
			return value, true
		}
	}
	ptr := a.stack
	a.stack += 8
	return a.load(ptr)
}

func (a *hiLogArgs) load(ptr uint64) (uint64, bool) {
	data, ok := a.cpu.Mem.Slice(ptr, 8)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint64(data), true
}
