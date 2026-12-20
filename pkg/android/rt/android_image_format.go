package rt

import "github.com/felix021/wasmany/pkg/android/vm"

func registerImageFormat(v *vm.VM) {
	const imageFormat = "Landroid/graphics/ImageFormat;"
	v.RegisterHostClass(imageFormat, "Ljava/lang/Object;")
	v.RegisterNative(imageFormat, "getBitsPerPixel", "(I)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(imageFormatBits(a[0].Int())), nil
	})
}

func imageFormatBits(format int32) int32 {
	switch format {
	case 0x20203859: // Y8
		return 8
	case 0x25, 0x1003: // RAW10, RAW_DEPTH10
		return 10
	case 0x11, 0x23, 0x26, 0x32315659: // NV21, YUV_420_888, RAW12, YV12
		return 12
	case 0x4, 0x10, 0x14, 0x20, 0x27, 0x1002, 0x20363159, 0x44363159: // RGB_565, NV16, YUY2, RAW_SENSOR, YUV_422_888, RAW_DEPTH, Y16, DEPTH16
		return 16
	case 0x28, 0x29, 0x36: // YUV_444_888, FLEX_RGB_888, YCBCR_P010
		return 24
	case 0x2a, 0x3c: // FLEX_RGBA_8888, YCBCR_P210
		return 32
	default:
		return -1
	}
}
