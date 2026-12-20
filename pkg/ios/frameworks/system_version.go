package frameworks

import (
	"slices"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/hwsim"
)

type iosVersion [3]int64

func parseIOSVersion(raw string) (iosVersion, bool) {
	var v iosVersion
	i := 0
	for field := range strings.SplitSeq(raw, ".") {
		if i == len(v) {
			return iosVersion{}, false
		}
		n, err := strconv.ParseUint(field, 10, 32)
		if err != nil {
			return iosVersion{}, false
		}
		v[i] = int64(n)
		i++
	}
	return v, true
}

func (e *Env) systemVersion() (string, iosVersion) {
	raw := e.HW.GetConfig().Device.IOSVersion
	v, ok := parseIOSVersion(raw)
	if !ok {
		raw = hwsim.DefaultConfig().Device.IOSVersion
		v, _ = parseIOSVersion(raw)
	}
	return raw, v
}

func (e *Env) iosAtLeast(required iosVersion) bool {
	_, current := e.systemVersion()
	return slices.Compare(current[:], required[:]) >= 0
}
