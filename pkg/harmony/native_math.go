package harmony

import (
	"math"

	"github.com/felix021/wasmany/internal/arm64math"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeMath = map[string]func(*arm64.CPU){}

func init() {
	put := func(name string, fn func(*arm64.CPU)) {
		nativeMath[name] = fn
		nativeLibc[name] = true
	}
	arm64math.Register(put, math.MinInt32, math.MinInt32)
	arm64math.RegisterFenv(put, arm64math.LinuxFenv)
}
