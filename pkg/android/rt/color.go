package rt

// Default Android API 35 system_neutral1/2 and system_accent1/2/3 tones,
// in resource ID order. No wallpaper-derived palette is available in the VM.
var systemTones = [...]uint32{
	0xffffffff, 0xfffefbff, 0xfff1f0f7, 0xffe2e2e9, 0xffc6c6cd, 0xffababb1, 0xff909097, 0xff76777d, 0xff5d5e64, 0xff45464c, 0xff2f3036, 0xff1a1b20, 0xff000000,
	0xffffffff, 0xfffefbff, 0xfff0f0fa, 0xffe1e2ec, 0xffc5c6d0, 0xffa9abb4, 0xff8f9099, 0xff757780, 0xff5c5e67, 0xff44464f, 0xff2e3038, 0xff191b23, 0xff000000,
	0xffffffff, 0xfffefbff, 0xffeef0ff, 0xffd9e2ff, 0xffb0c6ff, 0xff94aae4, 0xff7a90c8, 0xff6076ac, 0xff475d92, 0xff2f4578, 0xff152e60, 0xff001945, 0xff000000,
	0xffffffff, 0xfffefbff, 0xffeef0ff, 0xffdce2f9, 0xffc0c6dc, 0xffa4abc1, 0xff8a90a5, 0xff70778b, 0xff575e71, 0xff404659, 0xff2a3042, 0xff151b2c, 0xff000000,
	0xffffffff, 0xfffffbff, 0xffffebfa, 0xfffdd7fa, 0xffe0bbdd, 0xffc3a0c1, 0xffa886a6, 0xff8c6d8c, 0xff725572, 0xff593d59, 0xff412742, 0xff2a122c, 0xff000000,
}

func (e *Env) resourceColor(id uint32) (uint32, bool) {
	return e.resourceColorForMode(id, e.displayDark())
}

func (e *Env) resourceColorForMode(id uint32, night bool) (uint32, bool) {
	for range 32 {
		switch id {
		case 0x0106000b:
			return 0xffffffff, true
		case 0x0106000c:
			return 0xff000000, true
		case 0x0106000d:
			return 0, true
		}
		if idx := id - 0x0106001d; idx < uint32(len(systemTones)) {
			return systemTones[idx], true
		}
		if e.ResTable == nil {
			break
		}
		ent, ok := e.ResTable.Lookup(id, night)
		if !ok {
			break
		}
		if ent.DataType >= 28 && ent.DataType <= 31 {
			return ent.Data, true
		}
		if ent.DataType != 1 {
			break
		}
		id = ent.Data
	}
	return 0, false
}
