package frameworks

import "encoding/binary"

// ARM64 Foundation Data stores up to 14 bytes inline. For a larger slice,
// Swift reads the two 32-bit bounds directly. Use an NSData reference as
// backing for the bridge and strip the representation tag on the way back.
func (e *Env) returnSwiftData(b []byte, object uint64) {
	x := &e.RT.CPU.X
	if len(b) <= 14 {
		var buf [16]byte
		copy(buf[:], b)
		buf[14] = byte(len(b))
		x[0], x[1] = binary.LittleEndian.Uint64(buf[:8]), binary.LittleEndian.Uint64(buf[8:])
		return
	}
	if object == 0 {
		object = e.RT.AllocHostObj("NSData", &nsDataBuf{Bytes: b})
	}
	x[0], x[1] = uint64(len(b))<<32, object|1<<62
}

func (e *Env) swiftDataBytes(lo, hi uint64) ([]byte, uint64) {
	switch hi >> 62 {
	case 0:
		n := byte(hi >> 48)
		if n <= 14 {
			var buf [16]byte
			binary.LittleEndian.PutUint64(buf[:8], lo)
			binary.LittleEndian.PutUint64(buf[8:], hi)
			return buf[:n], 0
		}
	case 1:
		obj := hi & ((1 << 62) - 1)
		b := e.ReadNSData(obj)
		start, end := uint64(uint32(lo)), lo>>32
		if start == 0 && end == uint64(len(b)) && b != nil {
			return b, obj
		}
		if start <= end && end <= uint64(len(b)) {
			return b[start:end], 0
		}
	}
	return nil, 0
}
