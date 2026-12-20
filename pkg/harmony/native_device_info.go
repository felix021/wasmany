package harmony

import (
	"bytes"
	"fmt"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	nativeDeviceLibrary = "libdeviceinfo_ndk.z.so"
	// This is the virtual phone profile's API level, independent of the
	// application's targetAPIVersion and the host OS.
	virtualDeviceAPI  = 12
	deviceInfoBase    = mem.TLSBase + mem.TLSSize
	virtualDeviceName = "WasmAny Virtual Phone"
)

type nativeDeviceInfoValue struct {
	address    uint64
	apiVersion bool
}

var nativeDeviceInfoValues, nativeDeviceInfoData = buildNativeDeviceInfo()

func buildNativeDeviceInfo() (map[string]nativeDeviceInfoValue, []byte) {
	values := make(map[string]nativeDeviceInfoValue)
	var data []byte
	add := func(text string, names ...string) {
		value := nativeDeviceInfoValue{address: deviceInfoBase + uint64(len(data))}
		data = append(append(data, text...), 0)
		for _, name := range names {
			values[name] = value
		}
	}
	add("phone", "OH_GetDeviceType")
	add("arm64-v8a", "OH_GetAbiList")
	add("WasmAny", "OH_GetManufacture", "OH_GetBrand", "OH_GetSoftwareModel")
	add("Virtual Phone", "OH_GetProductSeries", "OH_GetProductModel")
	add(virtualDeviceName, "OH_GetMarketName")
	add(fmt.Sprintf("WasmAny ArkTS API %d", virtualDeviceAPI), "OH_GetOSFullName",
		"OH_GetDisplayVersion", "OH_GetDistributionOSVersion")
	add("Release", "OH_GetOsReleaseType", "OH_GetDistributionOSReleaseType")
	add("", "OH_GetDistributionOSName") // No separate distribution provider.
	for _, name := range []string{"OH_GetSdkApiVersion", "OH_GetFirstApiVersion", "OH_GetDistributionOSApiVersion"} {
		values[name] = nativeDeviceInfoValue{apiVersion: true}
	}
	return values, data
}

func isNativeDeviceInfoSymbol(name string) bool {
	if _, ok := nativeDeviceInfoValues[name]; ok {
		return true
	}
	// There is no underlying handset, boot chain or OS build to describe.
	switch name {
	case "OH_GetHardwareModel", "OH_GetBootloaderVersion", "OH_GetSecurityPatchTag",
		"OH_GetIncrementalVersion", "OH_GetVersionId", "OH_GetBuildType", "OH_GetBuildUser",
		"OH_GetBuildHost", "OH_GetBuildTime", "OH_GetBuildRootHash":
		return true
	}
	return false
}

func (m *nativeModule) deviceInfo(value nativeDeviceInfoValue, cpu *arm64.CPU) error {
	if value.apiVersion {
		cpu.X[0] = virtualDeviceAPI
		return nil
	}
	if m.deviceInfoBytes == 0 {
		size := uint64(len(nativeDeviceInfoData))
		if size > maxNativeBytes-m.rt.nativeBytes {
			return fmt.Errorf("native device info exceeds memory limit")
		}
		// Keep a separate constant mapping in each module's guest address space.
		region := cpu.Mem.Map(deviceInfoBase, bytes.Clone(nativeDeviceInfoData), "virtual device info")
		cpu.Mem.SetReadOnlyPrefix(region, size)
		m.deviceInfoBytes = size
		m.rt.nativeBytes += size
	}
	cpu.X[0] = value.address
	return nil
}
