package gpu

import "encoding/binary"

// Clean-room ETC1 / ETC2 RGB8 software decoder fallback.
// Used only when the host WebGL2 GPU does not advertise WEBGL_compressed_texture_etc,
// so Android APKs shipping ETC1/ETC2 assets still render faithfully everywhere.

var etc1ModifierTable = [8][4]int{
	{2, 8, -2, -8},
	{5, 17, -5, -17},
	{9, 29, -9, -29},
	{13, 42, -13, -42},
	{18, 60, -18, -60},
	{24, 80, -24, -80},
	{33, 106, -33, -106},
	{47, 183, -47, -183},
}

func clampByte(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

func extend4to8(v int) int { return (v << 4) | v }
func extend5to8(v int) int { return (v << 3) | (v >> 2) }

func signExtend3(v int) int {
	if v&4 != 0 {
		return v - 8
	}
	return v
}

// DecodeETC1ToRGBA decodes ETC1 / ETC2-compatible RGB8 blocks (8 bytes per 4x4 block)
// into a tightly packed RGBA8888 pixel buffer of size width*height*4.
func DecodeETC1ToRGBA(src []byte, width, height int) []byte {
	if width <= 0 || height <= 0 {
		return nil
	}
	dst := make([]byte, width*height*4)
	blocksX := (width + 3) / 4
	blocksY := (height + 3) / 4
	off := 0

	for by := 0; by < blocksY; by++ {
		for bx := 0; bx < blocksX; bx++ {
			if off+8 > len(src) {
				return dst
			}
			hi := binary.BigEndian.Uint32(src[off : off+4])
			lo := binary.BigEndian.Uint32(src[off+4 : off+8])
			off += 8

			diff := (hi & 0x02) != 0
			flip := (hi & 0x01) != 0
			tbl0 := (hi >> 5) & 7
			tbl1 := (hi >> 2) & 7

			var r0, g0, b0, r1, g1, b1 int
			if diff {
				r := int((hi >> 27) & 0x1F)
				g := int((hi >> 19) & 0x1F)
				b := int((hi >> 11) & 0x1F)
				dr := signExtend3(int((hi >> 24) & 7))
				dg := signExtend3(int((hi >> 16) & 7))
				db := signExtend3(int((hi >> 8) & 7))
				r0, g0, b0 = extend5to8(r), extend5to8(g), extend5to8(b)
				r1 = extend5to8((r + dr) & 0x1F)
				g1 = extend5to8((g + dg) & 0x1F)
				b1 = extend5to8((b + db) & 0x1F)
			} else {
				r0 = extend4to8(int((hi >> 28) & 0xF))
				r1 = extend4to8(int((hi >> 24) & 0xF))
				g0 = extend4to8(int((hi >> 20) & 0xF))
				g1 = extend4to8(int((hi >> 16) & 0xF))
				b0 = extend4to8(int((hi >> 12) & 0xF))
				b1 = extend4to8(int((hi >> 8) & 0xF))
			}

			for py := 0; py < 4; py++ {
				y := by*4 + py
				if y >= height {
					continue
				}
				for px := 0; px < 4; px++ {
					x := bx*4 + px
					if x >= width {
						continue
					}
					bitIdx := px*4 + py
					lsb := (lo >> bitIdx) & 1
					msb := (lo >> (bitIdx + 16)) & 1
					idx := (msb << 1) | lsb

					var br, bg, bb, mod int
					inSecond := (flip && py >= 2) || (!flip && px >= 2)
					if inSecond {
						br, bg, bb = r1, g1, b1
						mod = etc1ModifierTable[tbl1][idx]
					} else {
						br, bg, bb = r0, g0, b0
						mod = etc1ModifierTable[tbl0][idx]
					}

					p := (y*width + x) * 4
					dst[p+0] = clampByte(br + mod)
					dst[p+1] = clampByte(bg + mod)
					dst[p+2] = clampByte(bb + mod)
					dst[p+3] = 255
				}
			}
		}
	}
	return dst
}
