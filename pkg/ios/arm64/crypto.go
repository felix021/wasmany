package arm64

import "math/bits"

func getV4S(v [2]uint64) [4]uint32 {
	return [4]uint32{
		uint32(v[0]),
		uint32(v[0] >> 32),
		uint32(v[1]),
		uint32(v[1] >> 32),
	}
}

func setV4S(w [4]uint32) [2]uint64 {
	return [2]uint64{
		uint64(w[0]) | (uint64(w[1]) << 32),
		uint64(w[2]) | (uint64(w[3]) << 32),
	}
}

func sha256Choose(x, y, z uint32) uint32   { return ((y ^ z) & x) ^ z }
func sha256Majority(x, y, z uint32) uint32 { return (x & y) | ((x | y) & z) }
func sha256CapSigma0(x uint32) uint32      { return bits.RotateLeft32(x, -2) ^ bits.RotateLeft32(x, -13) ^ bits.RotateLeft32(x, -22) }
func sha256CapSigma1(x uint32) uint32      { return bits.RotateLeft32(x, -6) ^ bits.RotateLeft32(x, -11) ^ bits.RotateLeft32(x, -25) }
func sha256Sigma0(x uint32) uint32         { return bits.RotateLeft32(x, -7) ^ bits.RotateLeft32(x, -18) ^ (x >> 3) }
func sha256Sigma1(x uint32) uint32         { return bits.RotateLeft32(x, -17) ^ bits.RotateLeft32(x, -19) ^ (x >> 10) }

func sha256Rounds(x, y, w [4]uint32) ([4]uint32, [4]uint32) {
	for i := 0; i < 4; i++ {
		t1 := y[3] + sha256Choose(y[0], y[1], y[2]) + sha256CapSigma1(y[0]) + w[i]
		t2 := sha256Majority(x[0], x[1], x[2]) + sha256CapSigma0(x[0])
		y[3] = y[2]
		y[2] = y[1]
		y[1] = y[0]
		y[0] = x[3] + t1
		x[3] = x[2]
		x[2] = x[1]
		x[1] = x[0]
		x[0] = t1 + t2
	}
	return x, y
}

// AES S-box and inverse S-box
var aesSbox = [256]byte{
	0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5, 0x30, 0x01, 0x67, 0x2b, 0xfe, 0xd7, 0xab, 0x76,
	0xca, 0x82, 0xc9, 0x7d, 0xfa, 0x59, 0x47, 0xf0, 0xad, 0xd4, 0xa2, 0xaf, 0x9c, 0xa4, 0x72, 0xc0,
	0xb7, 0xfd, 0x93, 0x26, 0x36, 0x3f, 0xf7, 0xcc, 0x34, 0xa5, 0xe5, 0xf1, 0x71, 0xd8, 0x31, 0x15,
	0x04, 0xc7, 0x23, 0xc3, 0x18, 0x96, 0x05, 0x9a, 0x07, 0x12, 0x80, 0xe2, 0xeb, 0x27, 0xb2, 0x75,
	0x09, 0x83, 0x2c, 0x1a, 0x1b, 0x6e, 0x5a, 0xa0, 0x52, 0x3b, 0xd6, 0xb3, 0x29, 0xe3, 0x2f, 0x84,
	0x53, 0xd1, 0x00, 0xed, 0x20, 0xfc, 0xb1, 0x5b, 0x6a, 0xcb, 0xbe, 0x39, 0x4a, 0x4c, 0x58, 0xcf,
	0xd0, 0xef, 0xaa, 0xfb, 0x43, 0x4d, 0x33, 0x85, 0x45, 0xf9, 0x02, 0x7f, 0x50, 0x3c, 0x9f, 0xa8,
	0x51, 0xa3, 0x40, 0x8f, 0x92, 0x9d, 0x38, 0xf5, 0xbc, 0xb6, 0xda, 0x21, 0x10, 0xff, 0xf3, 0xd2,
	0xcd, 0x0c, 0x13, 0xec, 0x5f, 0x97, 0x44, 0x17, 0xc4, 0xa7, 0x7e, 0x3d, 0x64, 0x5d, 0x19, 0x73,
	0x60, 0x81, 0x4f, 0xdc, 0x22, 0x2a, 0x90, 0x88, 0x46, 0xee, 0xb8, 0x14, 0xde, 0x5e, 0x0b, 0xdb,
	0xe0, 0x32, 0x3a, 0x0a, 0x49, 0x06, 0x24, 0x5c, 0xc2, 0xd3, 0xac, 0x62, 0x91, 0x95, 0xe4, 0x79,
	0xe7, 0xc8, 0x37, 0x6d, 0x8d, 0xd5, 0x4e, 0xa9, 0x6c, 0x56, 0xf4, 0xea, 0x65, 0x7a, 0xae, 0x08,
	0xba, 0x78, 0x25, 0x2e, 0x1c, 0xa6, 0xb4, 0xc6, 0xe8, 0xdd, 0x74, 0x1f, 0x4b, 0xbd, 0x8b, 0x8a,
	0x70, 0x3e, 0xb5, 0x66, 0x48, 0x03, 0xf6, 0x0e, 0x61, 0x35, 0x57, 0xb9, 0x86, 0xc1, 0x1d, 0x9e,
	0xe1, 0xf8, 0x98, 0x11, 0x69, 0xd9, 0x8e, 0x94, 0x9b, 0x1e, 0x87, 0xe9, 0xce, 0x55, 0x28, 0xdf,
	0x8c, 0xa1, 0x89, 0x0d, 0xbf, 0xe6, 0x42, 0x68, 0x41, 0x99, 0x2d, 0x0f, 0xb0, 0x54, 0xbb, 0x16,
}

var aesInvSbox = [256]byte{
	0x52, 0x09, 0x6a, 0xd5, 0x30, 0x36, 0xa5, 0x38, 0xbf, 0x40, 0xa3, 0x9e, 0x81, 0xf3, 0xd7, 0xfb,
	0x7c, 0xe3, 0x39, 0x82, 0x9b, 0x2f, 0xff, 0x87, 0x34, 0x8e, 0x43, 0x44, 0xc4, 0xde, 0xe9, 0xcb,
	0x54, 0x7b, 0x94, 0x32, 0xa6, 0xc2, 0x23, 0x3d, 0xee, 0x4c, 0x95, 0x0b, 0x42, 0xfa, 0xc3, 0x4e,
	0x08, 0x2e, 0xa1, 0x66, 0x28, 0xd9, 0x24, 0xb2, 0x76, 0x5b, 0xa2, 0x49, 0x6d, 0x8b, 0xd1, 0x25,
	0x72, 0xf8, 0xf6, 0x64, 0x86, 0x68, 0x98, 0x16, 0xd4, 0xa4, 0x5c, 0xcc, 0x5d, 0x65, 0xb6, 0x92,
	0x6c, 0x70, 0x48, 0x50, 0xfd, 0xed, 0xb9, 0xda, 0x5e, 0x15, 0x46, 0x57, 0xa7, 0x8d, 0x9d, 0x84,
	0x90, 0xd8, 0xab, 0x00, 0x8c, 0xbc, 0xd3, 0x0a, 0xf7, 0xe4, 0x58, 0x05, 0xb8, 0xb3, 0x45, 0x06,
	0xd0, 0x2c, 0x1e, 0x8f, 0xca, 0x3f, 0x0f, 0x02, 0xc1, 0xaf, 0xbd, 0x03, 0x01, 0x13, 0x8a, 0x6b,
	0x3a, 0x91, 0x11, 0x41, 0x4f, 0x67, 0xdc, 0xea, 0x97, 0xf2, 0xcf, 0xce, 0xf0, 0xb4, 0xe6, 0x73,
	0x96, 0xac, 0x74, 0x22, 0xe7, 0xad, 0x35, 0x85, 0xe2, 0xf9, 0x37, 0xe8, 0x1c, 0x75, 0xdf, 0x6e,
	0x47, 0xf1, 0x1a, 0x71, 0x1d, 0x29, 0xc5, 0x89, 0x6f, 0xb7, 0x62, 0x0e, 0xaa, 0x18, 0xbe, 0x1b,
	0xfc, 0x56, 0x3e, 0x4b, 0xc6, 0xd2, 0x79, 0x20, 0x9a, 0xdb, 0xc0, 0xfe, 0x78, 0xcd, 0x5a, 0xf4,
	0x1f, 0xdd, 0xa8, 0x33, 0x88, 0x07, 0xc7, 0x31, 0xb1, 0x12, 0x10, 0x59, 0x27, 0x80, 0xec, 0x5f,
	0x60, 0x51, 0x7f, 0xa9, 0x19, 0xb5, 0x4a, 0x0d, 0x2d, 0xe5, 0x7a, 0x9f, 0x93, 0xc9, 0x9c, 0xef,
	0xa0, 0xe0, 0x3b, 0x4d, 0xae, 0x2a, 0xf5, 0xb0, 0xc8, 0xeb, 0xbb, 0x3c, 0x83, 0x53, 0x99, 0x61,
	0x17, 0x2b, 0x04, 0x7e, 0xba, 0x77, 0xd6, 0x26, 0xe1, 0x69, 0x14, 0x63, 0x55, 0x21, 0x0c, 0x7d,
}

func gfMul(a, b byte) byte {
	var p byte
	for i := 0; i < 8; i++ {
		if (b & 1) != 0 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1b
		}
		b >>= 1
	}
	return p
}

func getV16B(v [2]uint64) [16]byte {
	var b [16]byte
	for i := 0; i < 8; i++ {
		b[i] = byte(v[0] >> (i * 8))
		b[8+i] = byte(v[1] >> (i * 8))
	}
	return b
}

func setV16B(b [16]byte) [2]uint64 {
	var lo, hi uint64
	for i := 0; i < 8; i++ {
		lo |= uint64(b[i]) << (i * 8)
		hi |= uint64(b[8+i]) << (i * 8)
	}
	return [2]uint64{lo, hi}
}

func (c *CPU) execCrypto(ins uint32) bool {
	rd := ins & 0x1f
	rn := (ins >> 5) & 0x1f

	// Crypto 3-register SHA1/SHA256: 0101 1110 000 Rm[4:0] 0 op[2:0] 00 Rn Rd
	if (ins & 0xffe08c00) == 0x5e000000 {
		rm := (ins >> 16) & 0x1f
		op := (ins >> 12) & 0x7
		switch op {
		case 0, 1, 2: // SHA1C / SHA1P / SHA1M: Qd, Sn, Vm.4S
			x := getV4S(c.V[rd])
			y := uint32(c.V[rn][0])
			w := getV4S(c.V[rm])
			for i := 0; i < 4; i++ {
				var f uint32
				switch op {
				case 0: // SHA1C (choose)
					f = sha256Choose(x[1], x[2], x[3])
				case 1: // SHA1P (parity)
					f = x[1] ^ x[2] ^ x[3]
				case 2: // SHA1M (majority)
					f = sha256Majority(x[1], x[2], x[3])
				}
				t := bits.RotateLeft32(x[0], 5) + f + y + w[i]
				y = x[3]
				x[3] = x[2]
				x[2] = bits.RotateLeft32(x[1], 30)
				x[1] = x[0]
				x[0] = t
			}
			c.V[rd] = setV4S(x)
			return true
		case 3: // SHA1SU0 Vd.4S, Vn.4S, Vm.4S
			d := getV4S(c.V[rd])
			n := getV4S(c.V[rn])
			m := getV4S(c.V[rm])
			var out [4]uint32
			out[0] = d[0] ^ d[2] ^ m[0]
			out[1] = d[1] ^ d[3] ^ m[1]
			out[2] = d[2] ^ n[0] ^ m[2]
			out[3] = d[3] ^ n[1] ^ m[3]
			c.V[rd] = setV4S(out)
			return true
		case 4: // SHA256H Qd, Qn, Vm.4S
			x, _ := sha256Rounds(getV4S(c.V[rd]), getV4S(c.V[rn]), getV4S(c.V[rm]))
			c.V[rd] = setV4S(x)
			return true
		case 5: // SHA256H2 Qd, Qn, Vm.4S
			_, y := sha256Rounds(getV4S(c.V[rn]), getV4S(c.V[rd]), getV4S(c.V[rm]))
			c.V[rd] = setV4S(y)
			return true
		case 6: // SHA256SU1 Vd.4S, Vn.4S, Vm.4S
			d := getV4S(c.V[rd])
			n := getV4S(c.V[rn])
			m := getV4S(c.V[rm])
			var out [4]uint32
			out[0] = d[0] + n[1] + sha256Sigma1(m[2])
			out[1] = d[1] + n[2] + sha256Sigma1(m[3])
			out[2] = d[2] + n[3] + sha256Sigma1(out[0])
			out[3] = d[3] + m[0] + sha256Sigma1(out[1])
			c.V[rd] = setV4S(out)
			return true
		}
	}

	// Crypto 2-register SHA1/SHA256: 0101 1110 0010 1000 0 op[4:0] 10 Rn Rd
	if (ins & 0xff3e0c00) == 0x5e280800 {
		op := (ins >> 12) & 0x1f
		switch op {
		case 0: // SHA1H Sd, Sn
			v := bits.RotateLeft32(uint32(c.V[rn][0]), 30)
			c.V[rd] = [2]uint64{uint64(v), 0}
			return true
		case 1: // SHA1SU1 Vd.4S, Vn.4S
			d := getV4S(c.V[rd])
			n := getV4S(c.V[rn])
			var out [4]uint32
			out[0] = bits.RotateLeft32(d[0]^n[1], 1)
			out[1] = bits.RotateLeft32(d[1]^n[2], 1)
			out[2] = bits.RotateLeft32(d[2]^n[3], 1)
			out[3] = bits.RotateLeft32(d[3]^out[0], 1)
			c.V[rd] = setV4S(out)
			return true
		case 2: // SHA256SU0 Vd.4S, Vn.4S
			d := getV4S(c.V[rd])
			n := getV4S(c.V[rn])
			t := [4]uint32{d[1], d[2], d[3], n[0]}
			var out [4]uint32
			for i := 0; i < 4; i++ {
				out[i] = d[i] + sha256Sigma0(t[i])
			}
			c.V[rd] = setV4S(out)
			return true
		}
	}

	// Crypto AES: 0100 1110 0010 1000 0 op[4:0] 10 Rn Rd
	if (ins & 0xff3e0c00) == 0x4e280800 {
		op := (ins >> 12) & 0x1f
		switch op {
		case 4: // AESE Vd.16B, Vn.16B (XOR + ShiftRows + SubBytes)
			d := getV16B(c.V[rd])
			n := getV16B(c.V[rn])
			var s [16]byte
			for i := 0; i < 16; i++ {
				s[i] = d[i] ^ n[i]
			}
			shift := [16]int{0, 5, 10, 15, 4, 9, 14, 3, 8, 13, 2, 7, 12, 1, 6, 11}
			var out [16]byte
			for i := 0; i < 16; i++ {
				out[i] = aesSbox[s[shift[i]]]
			}
			c.V[rd] = setV16B(out)
			return true
		case 5: // AESD Vd.16B, Vn.16B (XOR + InvShiftRows + InvSubBytes)
			d := getV16B(c.V[rd])
			n := getV16B(c.V[rn])
			var s [16]byte
			for i := 0; i < 16; i++ {
				s[i] = d[i] ^ n[i]
			}
			invShift := [16]int{0, 13, 10, 7, 4, 1, 14, 11, 8, 5, 2, 15, 12, 9, 6, 3}
			var out [16]byte
			for i := 0; i < 16; i++ {
				out[i] = aesInvSbox[s[invShift[i]]]
			}
			c.V[rd] = setV16B(out)
			return true
		case 6: // AESMC Vd.16B, Vn.16B (MixColumns)
			n := getV16B(c.V[rn])
			var out [16]byte
			for col := 0; col < 4; col++ {
				a0, a1, a2, a3 := n[col*4], n[col*4+1], n[col*4+2], n[col*4+3]
				out[col*4+0] = gfMul(a0, 2) ^ gfMul(a1, 3) ^ a2 ^ a3
				out[col*4+1] = a0 ^ gfMul(a1, 2) ^ gfMul(a2, 3) ^ a3
				out[col*4+2] = a0 ^ a1 ^ gfMul(a2, 2) ^ gfMul(a3, 3)
				out[col*4+3] = gfMul(a0, 3) ^ a1 ^ a2 ^ gfMul(a3, 2)
			}
			c.V[rd] = setV16B(out)
			return true
		case 7: // AESIMC Vd.16B, Vn.16B (InvMixColumns)
			n := getV16B(c.V[rn])
			var out [16]byte
			for col := 0; col < 4; col++ {
				a0, a1, a2, a3 := n[col*4], n[col*4+1], n[col*4+2], n[col*4+3]
				out[col*4+0] = gfMul(a0, 0x0e) ^ gfMul(a1, 0x0b) ^ gfMul(a2, 0x0d) ^ gfMul(a3, 0x09)
				out[col*4+1] = gfMul(a0, 0x09) ^ gfMul(a1, 0x0e) ^ gfMul(a2, 0x0b) ^ gfMul(a3, 0x0d)
				out[col*4+2] = gfMul(a0, 0x0d) ^ gfMul(a1, 0x09) ^ gfMul(a2, 0x0e) ^ gfMul(a3, 0x0b)
				out[col*4+3] = gfMul(a0, 0x0b) ^ gfMul(a1, 0x0d) ^ gfMul(a2, 0x09) ^ gfMul(a3, 0x0e)
			}
			c.V[rd] = setV16B(out)
			return true
		}
	}

	// PMULL / PMULL2 (8x8->16 carryless polynomial multiply): 0 Q 0 01110 00 1 Rm 111000 Rn Rd
	if (ins & 0xbfe0fc00) == 0x0e20e000 {
		q := (ins >> 30) & 1
		rm := (ins >> 16) & 0x1f
		aw := c.V[rn][q]
		bw := c.V[rm][q]
		var lo, hi uint64
		for lane := uint(0); lane < 8; lane++ {
			a := (aw >> (lane * 8)) & 0xff
			b := (bw >> (lane * 8)) & 0xff
			var p uint64
			for bit := uint(0); bit < 8; bit++ {
				if ((b >> bit) & 1) != 0 {
					p ^= a << bit
				}
			}
			bp := lane * 16
			if bp < 64 {
				lo |= (p & 0xffff) << bp
			} else {
				hi |= (p & 0xffff) << (bp - 64)
			}
		}
		c.V[rd] = [2]uint64{lo, hi}
		return true
	}

	// PMULL / PMULL2 (64x64->128 carryless polynomial multiply): 0 Q 0 01110 11 1 Rm 111000 Rn Rd
	if (ins & 0xbfe0fc00) == 0x0ee0e000 {
		q := (ins >> 30) & 1
		rm := (ins >> 16) & 0x1f
		a := c.V[rn][q]
		b := c.V[rm][q]
		var lo, hi uint64
		for i := uint(0); i < 64; i++ {
			if ((b >> i) & 1) != 0 {
				lo ^= a << i
				if i > 0 {
					hi ^= a >> (64 - i)
				}
			}
		}
		c.V[rd] = [2]uint64{lo, hi}
		return true
	}

	// ARMv8.2 SHA3 & SHA512: EOR3, BCAX, XAR, RAX1, SHA512H, SHA512H2, SHA512SU0, SHA512SU1
	if (ins & 0xffe08000) == 0xce000000 { // EOR3 Vd.16B, Vn.16B, Vm.16B, Va.16B
		rm := (ins >> 16) & 31
		ra := (ins >> 10) & 31
		c.V[rd] = [2]uint64{
			c.V[rn][0] ^ c.V[rm][0] ^ c.V[ra][0],
			c.V[rn][1] ^ c.V[rm][1] ^ c.V[ra][1],
		}
		return true
	}
	if (ins & 0xffe08000) == 0xce200000 { // BCAX Vd.16B, Vn.16B, Vm.16B, Va.16B
		rm := (ins >> 16) & 31
		ra := (ins >> 10) & 31
		c.V[rd] = [2]uint64{
			c.V[rn][0] ^ (c.V[rm][0] & ^c.V[ra][0]),
			c.V[rn][1] ^ (c.V[rm][1] & ^c.V[ra][1]),
		}
		return true
	}
	if (ins & 0xffe00000) == 0xce800000 { // XAR Vd.2D, Vn.2D, Vm.2D, #imm6
		rm := (ins >> 16) & 31
		imm6 := int((ins >> 10) & 0x3f)
		c.V[rd] = [2]uint64{
			bits.RotateLeft64(c.V[rn][0]^c.V[rm][0], -imm6),
			bits.RotateLeft64(c.V[rn][1]^c.V[rm][1], -imm6),
		}
		return true
	}
	if (ins & 0xffe0f000) == 0xce608000 { // SHA512H (0), SHA512H2 (1), SHA512SU1 (2), RAX1 (3)
		rm := (ins >> 16) & 31
		op := (ins >> 10) & 3
		w0, w1 := c.V[rd][0], c.V[rd][1]
		x0, x1 := c.V[rn][0], c.V[rn][1]
		y0, y1 := c.V[rm][0], c.V[rm][1]
		switch op {
		case 0: // SHA512H
			hi := ((y1 & x0) ^ (^y1 & x1)) + sha512CapSigma1(y1) + w1
			t := hi + y0
			lo := ((t & y1) ^ (^t & x0)) + sha512CapSigma1(t) + w0
			c.V[rd] = [2]uint64{lo, hi}
		case 1: // SHA512H2
			hi := ((x0 & y1) ^ (x0 & y0) ^ (y1 & y0)) + sha512CapSigma0(y0) + w1
			lo := ((hi & y0) ^ (hi & y1) ^ (y1 & y0)) + sha512CapSigma0(hi) + w0
			c.V[rd] = [2]uint64{lo, hi}
		case 2: // SHA512SU1
			c.V[rd] = [2]uint64{w0 + sha512Sigma1(x0) + y0, w1 + sha512Sigma1(x1) + y1}
		case 3: // RAX1
			c.V[rd] = [2]uint64{x0 ^ bits.RotateLeft64(y0, 1), x1 ^ bits.RotateLeft64(y1, 1)}
		}
		return true
	}
	if (ins & 0xfffffc00) == 0xcec08000 { // SHA512SU0 Vd.2D, Vn.2D
		w0, w1, x0 := c.V[rd][0], c.V[rd][1], c.V[rn][0]
		c.V[rd] = [2]uint64{w0 + sha512Sigma0(w1), w1 + sha512Sigma0(x0)}
		return true
	}

	return false
}
