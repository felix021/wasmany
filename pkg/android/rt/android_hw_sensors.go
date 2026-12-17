package rt

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/hwsim"
)

type sensorReg struct {
	listener   *vm.Object
	sensorObj  *vm.Object
	sensorType int32
}

type locationReg struct {
	listener *vm.Object
	provider string
}

// RefreshBuildProfile synchronizes android.os.Build / Build$VERSION static fields with e.HW.
func (e *Env) RefreshBuildProfile() {
	if e == nil || e.VM == nil || e.HW == nil {
		return
	}
	v := e.VM
	d := e.HW.GetConfig().Device
	setStr := func(cls, field, val string) {
		v.RegisterStaticField(cls, field, "Ljava/lang/String;", vm.RefVal(v.NewString(val)))
	}
	setStr("Landroid/os/Build;", "MODEL", d.Model)
	setStr("Landroid/os/Build;", "BRAND", d.Brand)
	setStr("Landroid/os/Build;", "MANUFACTURER", d.Manufacturer)
	setStr("Landroid/os/Build;", "DEVICE", d.Device)
	setStr("Landroid/os/Build;", "PRODUCT", d.Product)
	setStr("Landroid/os/Build;", "HARDWARE", d.Hardware)
	setStr("Landroid/os/Build;", "BOARD", d.Board)
	setStr("Landroid/os/Build;", "FINGERPRINT", d.Fingerprint)
	setStr("Landroid/os/Build;", "TAGS", d.BuildTags)
	setStr("Landroid/os/Build;", "TYPE", d.BuildType)
	setStr("Landroid/os/Build;", "ID", d.BuildID)
	setStr("Landroid/os/Build;", "DISPLAY", d.BuildID)
	setStr("Landroid/os/Build;", "BOOTLOADER", d.Bootloader)
	setStr("Landroid/os/Build;", "USER", "android-build")
	setStr("Landroid/os/Build;", "HOST", "abfarm-release-2004-0092")
	setStr("Landroid/os/Build;", "SERIAL", "unknown")
	setStr("Landroid/os/Build;", "CPU_ABI", "arm64-v8a")
	setStr("Landroid/os/Build;", "CPU_ABI2", "armeabi-v7a")
	v.RegisterStaticField("Landroid/os/Build;", "TIME", "J", vm.LongVal(1722816000000))

	abis := v.NewArray("[Ljava/lang/String;", 2)
	abis.Refs()[0] = v.NewString("arm64-v8a")
	abis.Refs()[1] = v.NewString("armeabi-v7a")
	v.RegisterStaticField("Landroid/os/Build;", "SUPPORTED_ABIS", "[Ljava/lang/String;", vm.RefVal(abis))
	abis64 := v.NewArray("[Ljava/lang/String;", 1)
	abis64.Refs()[0] = v.NewString("arm64-v8a")
	v.RegisterStaticField("Landroid/os/Build;", "SUPPORTED_64_BIT_ABIS", "[Ljava/lang/String;", vm.RefVal(abis64))
	abis32 := v.NewArray("[Ljava/lang/String;", 1)
	abis32.Refs()[0] = v.NewString("armeabi-v7a")
	v.RegisterStaticField("Landroid/os/Build;", "SUPPORTED_32_BIT_ABIS", "[Ljava/lang/String;", vm.RefVal(abis32))

	setStr("Landroid/os/Build$VERSION;", "RELEASE", d.AndroidVersion)
	setStr("Landroid/os/Build$VERSION;", "RELEASE_OR_CODENAME", d.AndroidVersion)
	setStr("Landroid/os/Build$VERSION;", "CODENAME", "REL")
	setStr("Landroid/os/Build$VERSION;", "INCREMENTAL", "12025142")
	setStr("Landroid/os/Build$VERSION;", "SECURITY_PATCH", d.SecurityPatch)
	setStr("Landroid/os/Build$VERSION;", "BASE_OS", "")
	setStr("Landroid/os/Build$VERSION;", "SDK", intToString(d.SDKInt))
	v.RegisterStaticField("Landroid/os/Build$VERSION;", "SDK_INT", "I", vm.IntVal(int32(d.SDKInt)))
	v.RegisterStaticField("Landroid/os/Build$VERSION;", "PREVIEW_SDK_INT", "I", vm.IntVal(0))
}

func intToString(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// PumpSensors delivers fresh realistic sensor events (with handheld jitter or hardware passthrough)
// to all active Android SensorEventListeners and LocationListeners.
func (e *Env) PumpSensors() {
	if e == nil || e.VM == nil || e.HW == nil {
		return
	}
	v := e.VM
	now := time.Now()
	if len(e.sensorRegs) > 0 {
		sample := e.HW.SampleSensors(now)
		regs := append([]sensorReg(nil), e.sensorRegs...)
		for _, r := range regs {
			if r.listener == nil {
				continue
			}
			ev := e.makeSensorEvent(r.sensorObj, r.sensorType, sample)
			_, _ = v.CallVirtual(r.listener, "onSensorChanged", "(Landroid/hardware/SensorEvent;)V", vm.RefVal(ev))
		}
	}
	if len(e.locationRegs) > 0 && now.Sub(e.lastLocDeliver) >= 900*time.Millisecond {
		e.lastLocDeliver = now
		loc := e.HW.SampleLocation(now)
		regs := append([]locationReg(nil), e.locationRegs...)
		for _, r := range regs {
			if r.listener == nil {
				continue
			}
			locObj := e.makeLocationObj(r.provider, loc)
			_, _ = v.CallVirtual(r.listener, "onLocationChanged", "(Landroid/location/Location;)V", vm.RefVal(locObj))
		}
	}
}

func (e *Env) makeSensorEvent(sensorObj *vm.Object, stype int32, sample hwsim.SensorSample) *vm.Object {
	v := e.VM
	ev := v.NewObject("Landroid/hardware/SensorEvent;")
	ev.SetField("sensor", vm.RefVal(sensorObj))
	ev.SetField("accuracy", vm.IntVal(3)) // SENSOR_STATUS_ACCURACY_HIGH
	ev.SetField("timestamp", vm.LongVal(sample.TimestampNs))
	var vals []float32
	switch stype {
	case 1: // TYPE_ACCELEROMETER
		vals = sample.Accel[:]
	case 2: // TYPE_MAGNETIC_FIELD
		vals = sample.Magnet[:]
	case 3: // TYPE_ORIENTATION
		vals = sample.Orientation[:]
	case 4: // TYPE_GYROSCOPE
		vals = sample.Gyro[:]
	case 5: // TYPE_LIGHT
		vals = []float32{sample.LightLux}
	case 6: // TYPE_PRESSURE
		vals = []float32{sample.PressureHPa}
	case 8: // TYPE_PROXIMITY
		vals = []float32{sample.ProximityCm}
	case 9: // TYPE_GRAVITY
		vals = sample.Gravity[:]
	case 10: // TYPE_LINEAR_ACCELERATION
		vals = sample.LinearAccel[:]
	case 11, 15, 20: // TYPE_ROTATION_VECTOR / GAME_ROTATION_VECTOR / GEOMAGNETIC_ROTATION_VECTOR
		vals = sample.RotationVec[:]
	default:
		vals = sample.Accel[:]
	}
	arr := v.NewArray("[F", len(vals))
	for i, f := range vals {
		arr.Ints()[i] = int64(math.Float32bits(f))
	}
	ev.SetField("values", vm.RefVal(arr))
	return ev
}

func (e *Env) makeLocationObj(provider string, loc hwsim.LocationState) *vm.Object {
	v := e.VM
	if provider == "" {
		provider = "gps"
	}
	o := v.NewObject("Landroid/location/Location;")
	o.SetField("_provider", vm.RefVal(v.NewString(provider)))
	o.SetField("_lat", vm.DoubleVal(loc.Latitude))
	o.SetField("_lng", vm.DoubleVal(loc.Longitude))
	o.SetField("_alt", vm.DoubleVal(loc.Altitude))
	o.SetField("_acc", vm.FloatVal(loc.Accuracy))
	o.SetField("_spd", vm.FloatVal(loc.Speed))
	o.SetField("_brg", vm.FloatVal(loc.Bearing))
	o.SetField("_time", vm.LongVal(time.Now().UnixMilli()))
	o.SetField("_elapsedNs", vm.LongVal(time.Since(e.StartTime).Nanoseconds()))
	return o
}

func (e *Env) registerHardwareAndDevicePrimitives() {
	v := e.VM
	e.RefreshBuildProfile()

	// Build methods
	v.RegisterNative("Landroid/os/Build;", "getRadioVersion", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.RadioVersion)), nil
	})
	v.RegisterNative("Landroid/os/Build;", "getSerial", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("unknown")), nil
	})

	// android.os.SystemProperties (realistic non-rooted properties)
	v.RegisterHostClass("Landroid/os/SystemProperties;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/SystemProperties;", "get", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := e.HW.AndroidSystemProperty(v.GoString(args[0].Ref)); ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/os/SystemProperties;", "get", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := e.HW.AndroidSystemProperty(v.GoString(args[0].Ref)); ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/SystemProperties;", "getInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := e.HW.AndroidSystemProperty(v.GoString(args[0].Ref)); ok {
			n := int32(0)
			for i := 0; i < len(val); i++ {
				if val[i] >= '0' && val[i] <= '9' {
					n = n*10 + int32(val[i]-'0')
				}
			}
			return vm.IntVal(n), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/SystemProperties;", "getLong", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := e.HW.AndroidSystemProperty(v.GoString(args[0].Ref)); ok {
			var n int64
			for i := 0; i < len(val); i++ {
				if val[i] >= '0' && val[i] <= '9' {
					n = n*10 + int64(val[i]-'0')
				}
			}
			return vm.LongVal(n), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/SystemProperties;", "getBoolean", "(Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := e.HW.AndroidSystemProperty(v.GoString(args[0].Ref)); ok {
			return vm.BoolVal(val == "1" || val == "true" || val == "y"), nil
		}
		return args[1], nil
	})

	// android.os.Debug (clean non-debugged device posture)
	v.RegisterHostClass("Landroid/os/Debug;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Debug;", "isDebuggerConnected", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Debug;", "waitingForDebugger", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Debug;", "getNativeHeapSize", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(128 * 1024 * 1024), nil
	})
	v.RegisterNative("Landroid/os/Debug;", "getNativeHeapAllocatedSize", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(24 * 1024 * 1024), nil
	})
	v.RegisterNative("Landroid/os/Debug;", "getNativeHeapFreeSize", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(104 * 1024 * 1024), nil
	})

	// android.os.UserManager
	v.RegisterHostClass("Landroid/os/UserManager;", "Ljava/lang/Object;")
	for _, bm := range []string{"isUserUnlocked", "isUserRunning", "isSystemUser", "isUserForeground"} {
		v.RegisterNative("Landroid/os/UserManager;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	for _, fm := range []string{"isManagedProfile", "isDemoUser", "isUserAGoat", "hasUserRestriction"} {
		v.RegisterNative("Landroid/os/UserManager;", fm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}
	v.RegisterNative("Landroid/os/UserManager;", "getApplicationRestrictions", "(Ljava/lang/String;)Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/os/Bundle;", map[string]any{})), nil
	})

	// android.appwidget.AppWidgetManager
	v.RegisterHostClass("Landroid/appwidget/AppWidgetManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/appwidget/AppWidgetManager;", "getInstance", "(Landroid/content/Context;)Landroid/appwidget/AppWidgetManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/appwidget/AppWidgetManager;")), nil
	})
	v.RegisterNative("Landroid/appwidget/AppWidgetManager;", "getAppWidgetIds", "(Landroid/content/ComponentName;)[I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[I", 0)), nil
	})
	v.RegisterNative("Landroid/appwidget/AppWidgetManager;", "updateAppWidget", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// android.net.wifi.WifiManager & WifiInfo & DhcpInfo
	v.RegisterHostClass("Landroid/net/wifi/WifiManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/wifi/WifiInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/DhcpInfo;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/wifi/WifiManager;", "isWifiEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiManager;", "getWifiState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(3), nil // WIFI_STATE_ENABLED
	})
	v.RegisterNative("Landroid/net/wifi/WifiManager;", "getConnectionInfo", "()Landroid/net/wifi/WifiInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/net/wifi/WifiInfo;")), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiManager;", "getScanResults", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiManager;", "getDhcpInfo", "()Landroid/net/DhcpInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/net/DhcpInfo;")), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getSSID", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ssid := e.HW.GetConfig().Device.WifiSSID
		if !strings.HasPrefix(ssid, "\"") {
			ssid = "\"" + ssid + "\""
		}
		return vm.RefVal(v.NewString(ssid)), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getBSSID", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.WifiBSSID)), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getMacAddress", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("02:00:00:00:00:00")), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getIpAddress", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ip := net.ParseIP(e.HW.GetConfig().Device.WifiIP).To4()
		if len(ip) == 4 {
			return vm.IntVal(int32(binary.LittleEndian.Uint32(ip))), nil
		}
		return vm.IntVal(0x6c01a8c0), nil // 192.168.1.108
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getLinkSpeed", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.HW.GetConfig().Device.WifiLinkSpeed)), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getRssi", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.HW.GetConfig().Device.WifiRSSI)), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getFrequency", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(5180), nil
	})
	v.RegisterNative("Landroid/net/wifi/WifiInfo;", "getNetworkId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})

	// android.telephony.TelephonyManager (realistic dynamic device profile)
	v.RegisterHostClass("Landroid/telephony/TelephonyManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getDeviceId", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.IMEI)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getImei", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.IMEI)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSubscriberId", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.IMSI)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSimOperator", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.SimOperator)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkOperator", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.SimOperator)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSimOperatorName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.CarrierName)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkOperatorName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.CarrierName)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSimCountryIso", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.CountryISO)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkCountryIso", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.HW.GetConfig().Device.CountryISO)), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSimState", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(5), nil // SIM_STATE_READY
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getPhoneType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil // PHONE_TYPE_GSM
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(13), nil // NETWORK_TYPE_LTE
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getDataNetworkType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(13), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getPhoneCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "isNetworkRoaming", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "hasIccCard", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})

	// Settings.Secure / Settings.Global / Settings.System (clean non-ADB / non-mock-location)
	settingsLookup := func(key string) (string, bool) {
		d := e.HW.GetConfig().Device
		switch key {
		case "android_id":
			return d.AndroidID, true
		case "adb_enabled", "development_settings_enabled", "mock_location", "install_non_market_apps", "airplane_mode_on":
			return "0", true
		case "auto_time", "auto_time_zone":
			return "1", true
		case "device_name", "bluetooth_name":
			return d.Model, true
		case "location_mode":
			return "3", true
		}
		return "", false
	}
	for _, sCls := range []string{"Landroid/provider/Settings$Secure;", "Landroid/provider/Settings$Global;", "Landroid/provider/Settings$System;"} {
		v.RegisterHostClass(sCls, "Ljava/lang/Object;")
		v.RegisterNative(sCls, "getString", "(Landroid/content/ContentResolver;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if val, ok := settingsLookup(v.GoString(args[1].Ref)); ok {
				return vm.RefVal(v.NewString(val)), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(sCls, "getInt", "(Landroid/content/ContentResolver;Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if val, ok := settingsLookup(v.GoString(args[1].Ref)); ok {
				n := int32(0)
				for i := 0; i < len(val); i++ {
					if val[i] >= '0' && val[i] <= '9' {
						n = n*10 + int32(val[i]-'0')
					}
				}
				return vm.IntVal(n), nil
			}
			return args[2], nil
		})
		v.RegisterNative(sCls, "getInt", "(Landroid/content/ContentResolver;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if val, ok := settingsLookup(v.GoString(args[1].Ref)); ok {
				n := int32(0)
				for i := 0; i < len(val); i++ {
					if val[i] >= '0' && val[i] <= '9' {
						n = n*10 + int32(val[i]-'0')
					}
				}
				return vm.IntVal(n), nil
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(sCls, "getFloat", "(Landroid/content/ContentResolver;Ljava/lang/String;F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return args[2], nil
		})
	}

	// BatteryManager, KeyguardManager, PowerManager, BiometricManager, NotificationManager, Vibrator, AlarmManager
	v.RegisterHostClass("Landroid/os/BatteryManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/BatteryManager;", "getIntProperty", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() == 4 { // BATTERY_PROPERTY_CAPACITY
			return vm.IntVal(int32(e.HW.GetConfig().Device.BatteryPct)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/os/BatteryManager;", "isCharging", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.HW.GetConfig().Device.Charging), nil
	})

	v.RegisterHostClass("Landroid/app/KeyguardManager;", "Ljava/lang/Object;")
	for _, m := range []string{"isDeviceSecure", "isKeyguardSecure"} {
		v.RegisterNative("Landroid/app/KeyguardManager;", m, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	for _, m := range []string{"isDeviceLocked", "isKeyguardLocked", "inKeyguardRestrictedInputMode"} {
		v.RegisterNative("Landroid/app/KeyguardManager;", m, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}

	v.RegisterHostClass("Landroid/hardware/biometrics/BiometricManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/hardware/biometrics/BiometricManager;", "canAuthenticate", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(11), nil // BIOMETRIC_ERROR_NONE_ENROLLED (graceful fallback to PIN/password)
	})

	v.RegisterHostClass("Landroid/os/PowerManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/PowerManager$WakeLock;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/PowerManager;", "isInteractive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/PowerManager;", "isScreenOn", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/PowerManager;", "isPowerSaveMode", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/PowerManager;", "isIgnoringBatteryOptimizations", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/PowerManager;", "newWakeLock", "(ILjava/lang/String;)Landroid/os/PowerManager$WakeLock;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/PowerManager$WakeLock;")), nil
	})
	for _, wm := range []string{"acquire", "release", "setReferenceCounted", "isHeld"} {
		v.RegisterNative("Landroid/os/PowerManager$WakeLock;", wm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}

	v.RegisterHostClass("Landroid/app/NotificationManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/NotificationManager;", "areNotificationsEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, nm := range []string{"notify", "cancel", "cancelAll", "createNotificationChannel", "createNotificationChannels", "createNotificationChannelGroup", "deleteNotificationChannel"} {
		v.RegisterNative("Landroid/app/NotificationManager;", nm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass("Landroid/app/AlarmManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/Vibrator;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/VibratorManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/VibratorManager;", "getDefaultVibrator", "()Landroid/os/Vibrator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/Vibrator;")), nil
	})
	v.RegisterNative("Landroid/os/Vibrator;", "hasAmplitudeControl", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/os/VibrationAttributes;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/VibrationAttributes$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/VibrationAttributes$Builder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, vm2 := range []string{"setUsage", "setFlags"} {
		v.RegisterNative("Landroid/os/VibrationAttributes$Builder;", vm2, "(I)Landroid/os/VibrationAttributes$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/os/VibrationAttributes$Builder;", "build", "()Landroid/os/VibrationAttributes;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/VibrationAttributes;")), nil
	})
	v.RegisterHostClass("Landroid/view/Display$Mode;", "Ljava/lang/Object;")
	dispMode := v.NewObject("Landroid/view/Display$Mode;")
	v.RegisterNative("Landroid/view/Display$Mode;", "getModeId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/view/Display$Mode;", "getPhysicalWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1080), nil })
	v.RegisterNative("Landroid/view/Display$Mode;", "getPhysicalHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2400), nil })
	v.RegisterNative("Landroid/view/Display$Mode;", "getRefreshRate", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.FloatVal(60.0), nil })
	v.RegisterNative("Landroid/view/Display;", "getMode", "()Landroid/view/Display$Mode;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(dispMode), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getSupportedModes", "()[Landroid/view/Display$Mode;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Landroid/view/Display$Mode;", 1)
		arr.Refs()[0] = dispMode
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getRefreshRate", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(60.0), nil
	})
	v.RegisterNative("Landroid/os/Vibrator;", "hasVibrator", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, vm2 := range []string{"vibrate", "cancel"} {
		v.RegisterNative("Landroid/os/Vibrator;", vm2, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass("Landroid/app/job/JobScheduler;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/job/JobScheduler;", "schedule", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil // RESULT_SUCCESS
	})
	v.RegisterNative("Landroid/app/job/JobScheduler;", "getAllPendingJobs", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/app/job/JobScheduler;", "enqueue", "(Landroid/app/job/JobInfo;Landroid/app/job/JobWorkItem;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/app/job/JobScheduler;", "cancelAll", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/ActivityManager;", "getAppTasks", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterHostClass("Landroid/os/storage/StorageManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/app/DownloadManager;", "Ljava/lang/Object;")

	// Context.getSystemService(String) & getSystemService(Class) unified service map
	serviceByName := func(name string) *vm.Object {
		switch name {
		case "connectivity":
			return v.NewObject("Landroid/net/ConnectivityManager;")
		case "wifi":
			return v.NewObject("Landroid/net/wifi/WifiManager;")
		case "window":
			return v.NewObject("Landroid/view/WindowManager;")
		case "audio":
			return v.NewObject("Landroid/media/AudioManager;")
		case "activity":
			return v.NewObject("Landroid/app/ActivityManager;")
		case "layout_inflater":
			return v.NewObject("Landroid/view/LayoutInflater;")
		case "display":
			return v.NewObject("Landroid/hardware/display/DisplayManager;")
		case "phone":
			return v.NewObject("Landroid/telephony/TelephonyManager;")
		case "usb":
			return v.NewObject("Landroid/hardware/usb/UsbManager;")
		case "input_method":
			return v.NewObject("Landroid/view/inputmethod/InputMethodManager;")
		case "user":
			return v.NewObject("Landroid/os/UserManager;")
		case "sensor":
			return v.NewObject("Landroid/hardware/SensorManager;")
		case "location":
			return v.NewObject("Landroid/location/LocationManager;")
		case "camera":
			return v.NewObject("Landroid/hardware/camera2/CameraManager;")
		case "power":
			return v.NewObject("Landroid/os/PowerManager;")
		case "keyguard":
			return v.NewObject("Landroid/app/KeyguardManager;")
		case "batterymanager":
			return v.NewObject("Landroid/os/BatteryManager;")
		case "biometric":
			return v.NewObject("Landroid/hardware/biometrics/BiometricManager;")
		case "fingerprint":
			return v.NewObject("Landroid/hardware/fingerprint/FingerprintManager;")
		case "notification":
			return v.NewObject("Landroid/app/NotificationManager;")
		case "alarm":
			return v.NewObject("Landroid/app/AlarmManager;")
		case "vibrator":
			return v.NewObject("Landroid/os/Vibrator;")
		case "vibrator_manager":
			return v.NewObject("Landroid/os/VibratorManager;")
		case "shortcut":
			return v.NewObject("Landroid/content/pm/ShortcutManager;")
		case "clipboard":
			return v.NewObject("Landroid/content/ClipboardManager;")
		case "jobscheduler":
			return v.NewObject("Landroid/app/job/JobScheduler;")
		case "storage":
			return v.NewObject("Landroid/os/storage/StorageManager;")
		case "download":
			return v.NewObject("Landroid/app/DownloadManager;")
		case "accessibility":
			return v.NewObject("Landroid/view/accessibility/AccessibilityManager;")
		case "uimode":
			return v.NewObject("Landroid/app/UiModeManager;")
		default:
			return v.NewObject("Ljava/lang/Object;")
		}
	}
	v.RegisterHostClass("Landroid/app/UiModeManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/UiModeManager;", "getNightMode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.HW != nil && !e.HW.IsDarkMode() {
			return vm.IntVal(1), nil // MODE_NIGHT_NO
		}
		return vm.IntVal(2), nil // MODE_NIGHT_YES
	})
	v.RegisterNative("Landroid/app/UiModeManager;", "getCurrentModeType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil // UI_MODE_TYPE_NORMAL
	})
	v.RegisterHostClass("Landroid/hardware/fingerprint/FingerprintManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/hardware/fingerprint/FingerprintManager;", "isHardwareDetected", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/hardware/fingerprint/FingerprintManager;", "hasEnrolledFingerprints", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/hardware/fingerprint/FingerprintManager;", "authenticate", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Landroid/view/accessibility/AccessibilityManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "isEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "isTouchExplorationEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "getEnabledAccessibilityServiceList", "(I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "getInstalledAccessibilityServiceList", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "addAccessibilityStateChangeListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "removeAccessibilityStateChangeListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "addTouchExplorationStateChangeListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/accessibility/AccessibilityManager;", "removeTouchExplorationStateChangeListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterHostClass("Landroid/os/ext/SdkExtensions;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/ext/SdkExtensions;", "getExtensionVersion", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(13), nil })
	v.RegisterHostClass("Landroid/view/InputDevice;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/InputDevice;", "getDeviceIds", "()[I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[I", 0)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(serviceByName(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSystemService", "(Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		clsDesc := ""
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				clsDesc = c.Descriptor
			} else if s, ok := args[0].Ref.Data.(string); ok {
				clsDesc = s
			}
		}
		if clsDesc != "" {
			return vm.RefVal(v.NewObject(clsDesc)), nil
		}
		return vm.RefVal(v.NewObject("Ljava/lang/Object;")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSystemServiceName", "(Ljava/lang/Class;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		clsDesc := ""
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				clsDesc = c.Descriptor
			}
		}
		switch clsDesc {
		case "Landroid/os/UserManager;":
			return vm.RefVal(v.NewString("user")), nil
		case "Landroid/hardware/SensorManager;":
			return vm.RefVal(v.NewString("sensor")), nil
		case "Landroid/location/LocationManager;":
			return vm.RefVal(v.NewString("location")), nil
		case "Landroid/hardware/camera2/CameraManager;":
			return vm.RefVal(v.NewString("camera")), nil
		case "Landroid/net/wifi/WifiManager;":
			return vm.RefVal(v.NewString("wifi")), nil
		case "Landroid/telephony/TelephonyManager;":
			return vm.RefVal(v.NewString("phone")), nil
		case "Landroid/net/ConnectivityManager;":
			return vm.RefVal(v.NewString("connectivity")), nil
		case "Landroid/app/NotificationManager;":
			return vm.RefVal(v.NewString("notification")), nil
		case "Landroid/os/PowerManager;":
			return vm.RefVal(v.NewString("power")), nil
		case "Landroid/app/KeyguardManager;":
			return vm.RefVal(v.NewString("keyguard")), nil
		case "Landroid/app/UiModeManager;":
			return vm.RefVal(v.NewString("uimode")), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})

	// ==================== Sensors (SensorManager / Sensor / SensorEvent) ====================
	v.RegisterHostClass("Landroid/hardware/SensorManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/Sensor;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/SensorEvent;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/SensorEventListener;", "Ljava/lang/Object;")

	makeSensor := func(stype int32) *vm.Object {
		name, vendor := "Generic Sensor", "Google"
		maxRange, res, power := float32(100), float32(0.01), float32(0.2)
		switch stype {
		case 1:
			name, vendor, maxRange, res = "LSM6DSR Accelerometer", "STMicroelectronics", 78.4532, 0.00239
		case 2:
			name, vendor, maxRange, res = "MMC56X3X Magnetometer", "MEMSIC", 3000.0, 0.0625
		case 3:
			name, vendor, maxRange, res = "Orientation Sensor", "Google", 360.0, 0.01
		case 4:
			name, vendor, maxRange, res = "LSM6DSR Gyroscope", "STMicroelectronics", 34.906586, 0.00122
		case 5:
			name, vendor, maxRange, res = "TMD3719 Ambient Light", "AMS", 65535.0, 1.0
		case 6:
			name, vendor, maxRange, res = "ICP10101 Barometer", "TDK-Invensense", 1100.0, 0.001
		case 8:
			name, vendor, maxRange, res = "TMD3719 Proximity", "AMS", 5.0, 1.0
		case 9:
			name, vendor, maxRange, res = "Gravity Sensor", "Google", 19.6133, 0.001
		case 10:
			name, vendor, maxRange, res = "Linear Acceleration Sensor", "Google", 78.4532, 0.001
		case 11, 15, 20:
			name, vendor, maxRange, res = "Rotation Vector Sensor", "Google", 1.0, 0.0001
		}
		o := v.NewObject("Landroid/hardware/Sensor;")
		o.SetField("_type", vm.IntVal(stype))
		o.SetField("_name", vm.RefVal(v.NewString(name)))
		o.SetField("_vendor", vm.RefVal(v.NewString(vendor)))
		o.SetField("_maxRange", vm.FloatVal(maxRange))
		o.SetField("_res", vm.FloatVal(res))
		o.SetField("_power", vm.FloatVal(power))
		return o
	}
	v.RegisterNative("Landroid/hardware/Sensor;", "getType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_type"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_name"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getVendor", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_vendor"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getMaximumRange", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_maxRange"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getResolution", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_res"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getPower", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_power"), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getVersion", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/hardware/Sensor;", "getMinDelay", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(5000), nil
	})

	v.RegisterNative("Landroid/hardware/SensorManager;", "getDefaultSensor", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := int32(1)
		if len(args) > 0 {
			st = args[0].Int()
		}
		return vm.RefVal(makeSensor(st)), nil
	})
	v.RegisterNative("Landroid/hardware/SensorManager;", "getSensorList", "(I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := args[0].Int()
		if st == -1 { // TYPE_ALL
			var list []*vm.Object
			for _, t := range []int32{1, 2, 3, 4, 5, 6, 8, 9, 10, 11, 15} {
				list = append(list, makeSensor(t))
			}
			return vm.RefVal(e.NewJavaList(list)), nil
		}
		return vm.RefVal(e.NewJavaList([]*vm.Object{makeSensor(st)})), nil
	})
	v.RegisterNative("Landroid/hardware/SensorManager;", "registerListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[0].Ref != nil && args[1].Ref != nil {
			st := args[1].Ref.GetField("_type").Int()
			if st == 0 {
				st = 1
			}
			reg := sensorReg{listener: args[0].Ref, sensorObj: args[1].Ref, sensorType: st}
			e.sensorRegs = append(e.sensorRegs, reg)
			// Immediately schedule an initial sensor reading so apps receive data without waiting
			v.PostMain(0, func() {
				ev := e.makeSensorEvent(reg.sensorObj, reg.sensorType, e.HW.SampleSensors(time.Now()))
				_, _ = v.CallVirtual(reg.listener, "onSensorChanged", "(Landroid/hardware/SensorEvent;)V", vm.RefVal(ev))
			})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/hardware/SensorManager;", "unregisterListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 && args[0].Ref != nil {
			target := args[0].Ref
			var kept []sensorReg
			for _, r := range e.sensorRegs {
				if r.listener != target {
					kept = append(kept, r)
				}
			}
			e.sensorRegs = kept
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/SensorManager;", "getRotationMatrix", "([F[F[F[F)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if rArr := args[0].Ref; rArr != nil && len(rArr.Ints()) >= 9 {
			// Identity or basic tilt matrix
			id := [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1}
			for i := 0; i < 9; i++ {
				rArr.Ints()[i] = int64(math.Float32bits(id[i]))
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/hardware/SensorManager;", "getOrientation", "([F[F)[F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := args[1].Ref; out != nil && len(out.Ints()) >= 3 {
			s := e.HW.SampleSensors(time.Now())
			out.Ints()[0] = int64(math.Float32bits(s.Orientation[0] * math.Pi / 180))
			out.Ints()[1] = int64(math.Float32bits(s.Orientation[1] * math.Pi / 180))
			out.Ints()[2] = int64(math.Float32bits(s.Orientation[2] * math.Pi / 180))
		}
		return args[1], nil
	})

	// ==================== Location (LocationManager / Location / Criteria / Geocoder) ====================
	v.RegisterHostClass("Landroid/location/LocationManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/location/Location;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/location/LocationListener;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/location/Criteria;", "Ljava/lang/Object;")
	for _, cm := range []string{
		"setAccuracy", "setAltitudeRequired", "setBearingAccuracy", "setBearingRequired",
		"setCostAllowed", "setHorizontalAccuracy", "setPowerRequirement",
		"setSpeedAccuracy", "setSpeedRequired", "setVerticalAccuracy",
	} {
		v.RegisterNative("Landroid/location/Criteria;", cm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass("Landroid/location/Geocoder;", "Ljava/lang/Object;")

	v.RegisterNative("Landroid/location/Location;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_provider", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getLatitude", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lat"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getLongitude", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lng"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getAltitude", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_alt"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getAccuracy", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_acc"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getSpeed", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_spd"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getBearing", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_brg"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getTime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_time"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getElapsedRealtimeNanos", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_elapsedNs"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "getProvider", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_provider"), nil
	})
	v.RegisterNative("Landroid/location/Location;", "setLatitude", "(D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lat", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/location/Location;", "setLongitude", "(D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lng", args[0])
		return vm.NullVal(), nil
	})
	for _, fm := range []string{"isFromMockProvider", "isMock"} {
		v.RegisterNative("Landroid/location/Location;", fm, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil // Clean non-mock GPS posture
		})
	}
	for _, hm := range []string{"hasAccuracy", "hasAltitude", "hasSpeed", "hasBearing"} {
		v.RegisterNative("Landroid/location/Location;", hm, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}

	v.RegisterNative("Landroid/location/LocationManager;", "isProviderEnabled", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "isLocationEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "getAllProviders", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{v.NewString("gps"), v.NewString("network"), v.NewString("fused")})), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "getProviders", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{v.NewString("gps"), v.NewString("network")})), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "getBestProvider", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("gps")), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "getLastKnownLocation", "(Ljava/lang/String;)Landroid/location/Location;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prov := v.GoString(args[0].Ref)
		return vm.RefVal(e.makeLocationObj(prov, e.HW.SampleLocation(time.Now()))), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "requestLocationUpdates", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prov := "gps"
		var listener *vm.Object
		for _, a := range args {
			if a.Ref == nil || a.Ref.Class == nil {
				continue
			}
			if a.Ref.Class.Descriptor == "Ljava/lang/String;" {
				prov = v.GoString(a.Ref)
			} else if v.LookupVirtual(a.Ref.Class, "onLocationChanged", "(Landroid/location/Location;)V") != nil {
				listener = a.Ref
			}
		}
		if listener != nil {
			e.locationRegs = append(e.locationRegs, locationReg{listener: listener, provider: prov})
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(listener, "onLocationChanged", "(Landroid/location/Location;)V", vm.RefVal(e.makeLocationObj(prov, e.HW.SampleLocation(time.Now()))))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/location/LocationManager;", "removeUpdates", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 && args[0].Ref != nil {
			target := args[0].Ref
			var kept []locationReg
			for _, r := range e.locationRegs {
				if r.listener != target {
					kept = append(kept, r)
				}
			}
			e.locationRegs = kept
		}
		return vm.NullVal(), nil
	})

	// ==================== Camera (Camera1 & Camera2) ====================
	v.RegisterHostClass("Landroid/hardware/Camera;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/Camera$Parameters;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/Camera$CameraInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/Camera$Size;", "Ljava/lang/Object;")

	v.RegisterNative("Landroid/hardware/Camera;", "getNumberOfCameras", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(2), nil
	})
	v.RegisterNative("Landroid/hardware/Camera;", "getCameraInfo", "(ILandroid/hardware/Camera$CameraInfo;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			facing := int32(0) // CAMERA_FACING_BACK
			orient := int32(90)
			if args[0].Int() == 1 {
				facing = 1 // CAMERA_FACING_FRONT
				orient = 270
			}
			args[1].Ref.SetField("facing", vm.IntVal(facing))
			args[1].Ref.SetField("orientation", vm.IntVal(orient))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/Camera;", "open", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := v.NewObject("Landroid/hardware/Camera;")
		id := int32(0)
		if len(args) > 0 {
			id = args[0].Int()
		}
		c.SetField("_id", vm.IntVal(id))
		return vm.RefVal(c), nil
	})
	v.RegisterNative("Landroid/hardware/Camera;", "getParameters", "()Landroid/hardware/Camera$Parameters;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/hardware/Camera$Parameters;")), nil
	})
	v.RegisterNative("Landroid/hardware/Camera;", "takePicture", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		jpg := e.HW.CaptureCameraJPEG()
		// Last callback argument is typically PictureCallback jpeg
		for i := len(args) - 1; i >= 0; i-- {
			if cb := args[i].Ref; cb != nil {
				if m := v.LookupVirtual(cb.Class, "onPictureTaken", "([BLandroid/hardware/Camera;)V"); m != nil {
					_, _ = v.ExecMethod(m, cb, []vm.Val{vm.RefVal(v.NewByteArray(jpg)), vm.RefVal(self)})
					break
				}
			}
		}
		return vm.NullVal(), nil
	})
	for _, cm := range []string{"setParameters", "setPreviewDisplay", "setPreviewTexture", "setPreviewCallback", "setOneShotPreviewCallback", "setDisplayOrientation", "startPreview", "stopPreview", "release", "autoFocus", "cancelAutoFocus", "lock", "unlock"} {
		v.RegisterNative("Landroid/hardware/Camera;", cm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	makeCamSize := func(w, h int32) *vm.Object {
		s := v.NewObject("Landroid/hardware/Camera$Size;")
		s.SetField("width", vm.IntVal(w))
		s.SetField("height", vm.IntVal(h))
		return s
	}
	v.RegisterNative("Landroid/hardware/Camera$Parameters;", "getPreviewSize", "()Landroid/hardware/Camera$Size;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mc := e.HW.GetConfig().Media
		return vm.RefVal(makeCamSize(int32(mc.CameraWidth), int32(mc.CameraHeight))), nil
	})
	v.RegisterNative("Landroid/hardware/Camera$Parameters;", "getSupportedPreviewSizes", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{makeCamSize(1280, 720), makeCamSize(640, 480)})), nil
	})
	v.RegisterNative("Landroid/hardware/Camera$Parameters;", "getSupportedPictureSizes", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{makeCamSize(1920, 1080), makeCamSize(1280, 720), makeCamSize(640, 480)})), nil
	})
	for _, pm := range []string{"setPreviewSize", "setPictureSize", "setFocusMode", "setFlashMode", "setPreviewFormat", "setPictureFormat", "setRotation"} {
		v.RegisterNative("Landroid/hardware/Camera$Parameters;", pm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// Camera2 API
	v.RegisterHostClass("Landroid/hardware/camera2/CameraManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CameraCharacteristics;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CameraCharacteristics$Key;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CameraDevice;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CameraCaptureSession;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CaptureRequest$Builder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/hardware/camera2/CaptureRequest;", "Ljava/lang/Object;")

	for _, ck := range []string{"LENS_FACING", "SENSOR_ORIENTATION", "SCALER_STREAM_CONFIGURATION_MAP", "INFO_SUPPORTED_HARDWARE_LEVEL", "FLASH_INFO_AVAILABLE"} {
		v.RegisterStaticField("Landroid/hardware/camera2/CameraCharacteristics;", ck, "Landroid/hardware/camera2/CameraCharacteristics$Key;", vm.RefVal(v.NewObjectWithData("Landroid/hardware/camera2/CameraCharacteristics$Key;", ck)))
	}
	v.RegisterNative("Landroid/hardware/camera2/CameraManager;", "getCameraIdList", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/String;", 2)
		arr.Refs()[0] = v.NewString("0")
		arr.Refs()[1] = v.NewString("1")
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraManager;", "getCameraCharacteristics", "(Ljava/lang/String;)Landroid/hardware/camera2/CameraCharacteristics;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cc := v.NewObjectWithData("Landroid/hardware/camera2/CameraCharacteristics;", v.GoString(args[0].Ref))
		return vm.RefVal(cc), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraCharacteristics;", "get", "(Landroid/hardware/camera2/CameraCharacteristics$Key;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil || len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		camId, _ := self.Data.(string)
		key, _ := args[0].Ref.Data.(string)
		switch key {
		case "LENS_FACING":
			if camId == "1" {
				return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(0))), nil // LENS_FACING_FRONT
			}
			return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(1))), nil // LENS_FACING_BACK
		case "SENSOR_ORIENTATION":
			if camId == "1" {
				return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(270))), nil
			}
			return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(90))), nil
		case "INFO_SUPPORTED_HARDWARE_LEVEL":
			return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(1))), nil // FULL
		case "FLASH_INFO_AVAILABLE":
			return vm.RefVal(vm.BoxValue(v, "Z", vm.BoolVal(camId == "0"))), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraManager;", "openCamera", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		camId := v.GoString(args[0].Ref)
		dev := v.NewObjectWithData("Landroid/hardware/camera2/CameraDevice;", camId)
		if len(args) >= 2 && args[1].Ref != nil {
			cb := args[1].Ref
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(cb, "onOpened", "(Landroid/hardware/camera2/CameraDevice;)V", vm.RefVal(dev))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraDevice;", "getId", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraDevice;", "createCaptureRequest", "(I)Landroid/hardware/camera2/CaptureRequest$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/hardware/camera2/CaptureRequest$Builder;")), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraDevice;", "createCaptureSession", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sess := v.NewObject("Landroid/hardware/camera2/CameraCaptureSession;")
		for _, a := range args {
			if a.Ref != nil && v.LookupVirtual(a.Ref.Class, "onConfigured", "(Landroid/hardware/camera2/CameraCaptureSession;)V") != nil {
				cb := a.Ref
				v.PostMain(0, func() {
					_, _ = v.CallVirtual(cb, "onConfigured", "(Landroid/hardware/camera2/CameraCaptureSession;)V", vm.RefVal(sess))
				})
				break
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CameraDevice;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/camera2/CaptureRequest$Builder;", "build", "()Landroid/hardware/camera2/CaptureRequest;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/hardware/camera2/CaptureRequest;")), nil
	})
	for _, m := range []string{"addTarget", "removeTarget", "set"} {
		v.RegisterNative("Landroid/hardware/camera2/CaptureRequest$Builder;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	for _, m := range []string{"setRepeatingRequest", "capture", "stopRepeating", "abortCaptures", "close"} {
		v.RegisterNative("Landroid/hardware/camera2/CameraCaptureSession;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(1), nil
		})
	}

	// ==================== Microphone (AudioRecord & MediaRecorder) ====================
	v.RegisterHostClass("Landroid/media/AudioRecord;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/AudioRecord;", "getMinBufferSize", "(III)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sr := args[0].Int()
		if sr <= 0 {
			sr = 16000
		}
		return vm.IntVal(sr / 10 * 2), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_state", vm.IntVal(1)) // STATE_INITIALIZED
		self.SetField("_recState", vm.IntVal(1))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "getState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "getRecordingState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := self.GetField("_recState").Int(); st != 0 {
			return vm.IntVal(st), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "startRecording", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_recState", vm.IntVal(3)) // RECORDSTATE_RECORDING
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "stop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_recState", vm.IntVal(1))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "release", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_recState", vm.IntVal(1))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil || off < 0 || ln <= 0 || off+ln > len(arr.Bytes()) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(e.HW.ReadMicBytes(arr.Bytes()[off : off+ln]))), nil
	})
	v.RegisterNative("Landroid/media/AudioRecord;", "read", "([SII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil || off < 0 || ln <= 0 || off+ln > len(arr.Ints()) {
			return vm.IntVal(0), nil
		}
		tmp := make([]int16, ln)
		n := e.HW.ReadMicPCM16(tmp)
		for i := 0; i < n; i++ {
			arr.Ints()[off+i] = int64(tmp[i])
		}
		return vm.IntVal(int32(n)), nil
	})

	v.RegisterHostClass("Landroid/media/MediaRecorder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaRecorder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaRecorder;", "setOutputFile", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_outFile", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaRecorder;", "stop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if outPath := v.GoString(self.GetField("_outFile").Ref); outPath != "" {
			// Write a valid 1-second 16kHz mono PCM WAV synthesized/captured from e.HW
			samples := make([]int16, 16000)
			e.HW.ReadMicPCM16(samples)
			_ = e.VFS.WriteFile(outPath, encodeWAV16(samples, 16000))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaRecorder;", "getMaxAmplitude", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var tmp [64]int16
		e.HW.ReadMicPCM16(tmp[:])
		var mx int32
		for _, s := range tmp {
			a := int32(s)
			if a < 0 {
				a = -a
			}
			if a > mx {
				mx = a
			}
		}
		return vm.IntVal(mx), nil
	})
	for _, rm := range []string{"setAudioSource", "setVideoSource", "setOutputFormat", "setAudioEncoder", "setVideoEncoder", "setAudioSamplingRate", "setAudioEncodingBitRate", "setAudioChannels", "setVideoSize", "setVideoFrameRate", "setPreviewDisplay", "prepare", "start", "reset", "release"} {
		v.RegisterNative("Landroid/media/MediaRecorder;", rm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// ==================== AndroidKeyStore & KeyPairGenerator (clean software keystore) ====================
	v.RegisterHostClass("Ljava/security/KeyStore;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/security/KeyStore$Entry;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/security/KeyStore$SecretKeyEntry;", "Ljava/lang/Object;", "Ljava/security/KeyStore$Entry;")
	v.RegisterHostClass("Ljava/security/KeyStore$PrivateKeyEntry;", "Ljava/lang/Object;", "Ljava/security/KeyStore$Entry;")
	v.RegisterHostClass("Ljava/security/Key;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/SecretKey;", "Ljava/lang/Object;", "Ljava/security/Key;")
	v.RegisterHostClass("Ljava/security/PrivateKey;", "Ljava/lang/Object;", "Ljava/security/Key;")
	v.RegisterHostClass("Ljava/security/KeyPair;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/security/KeyPairGenerator;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/KeyGenerator;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/security/keystore/KeyGenParameterSpec;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "Ljava/lang/Object;")

	keyStoreEntries := make(map[string]*vm.Object)
	v.RegisterNative("Ljava/security/KeyStore;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/security/KeyStore;", keyStoreEntries)), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "load", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "containsAlias", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := keyStoreEntries[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "isKeyEntry", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := keyStoreEntries[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "isCertificateEntry", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := keyStoreEntries[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "getKey", "(Ljava/lang/String;[C)Ljava/security/Key;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if k, ok := keyStoreEntries[v.GoString(args[0].Ref)]; ok {
			return vm.RefVal(k), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "getEntry", "(Ljava/lang/String;Ljava/security/KeyStore$ProtectionParameter;)Ljava/security/KeyStore$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k, ok := keyStoreEntries[v.GoString(args[0].Ref)]
		if !ok || k == nil {
			return vm.NullVal(), nil
		}
		if k.Class != nil && strings.Contains(k.Class.Descriptor, "PrivateKey") {
			ent := v.NewObject("Ljava/security/KeyStore$PrivateKeyEntry;")
			ent.SetField("_priv", vm.RefVal(k))
			ent.SetField("_cert", vm.RefVal(v.NewObjectWithData("Ljava/security/cert/X509Certificate;", &x509CertData{host: e.PkgName})))
			return vm.RefVal(ent), nil
		}
		ent := v.NewObject("Ljava/security/KeyStore$SecretKeyEntry;")
		ent.SetField("_key", vm.RefVal(k))
		return vm.RefVal(ent), nil
	})
	v.RegisterNative("Ljava/security/KeyStore$SecretKeyEntry;", "getSecretKey", "()Ljavax/crypto/SecretKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_key"), nil
	})
	v.RegisterNative("Ljava/security/KeyStore$PrivateKeyEntry;", "getPrivateKey", "()Ljava/security/PrivateKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_priv"), nil
	})
	v.RegisterNative("Ljava/security/KeyStore$PrivateKeyEntry;", "getCertificate", "()Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_cert"), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "setKeyEntry", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			keyStoreEntries[v.GoString(args[0].Ref)] = args[1].Ref
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "deleteEntry", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(keyStoreEntries, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "getCertificate", "(Ljava/lang/String;)Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/security/cert/X509Certificate;", &x509CertData{host: e.PkgName})), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "getCertificateChain", "(Ljava/lang/String;)[Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, ok := keyStoreEntries[v.GoString(args[0].Ref)]; !ok {
			return vm.NullVal(), nil
		}
		arr := v.NewArray("[Ljava/security/cert/Certificate;", 1)
		arr.Refs()[0] = v.NewObjectWithData("Ljava/security/cert/X509Certificate;", &x509CertData{host: e.PkgName})
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/crypto/KeyGenerator;")), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if alias, ok := args[0].Ref.Data.(string); ok && alias != "" {
				self.SetField("_alias", vm.RefVal(v.NewString(alias)))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "generateKey", "()Ljavax/crypto/SecretKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw := make([]byte, 32)
		_, _ = rand.Read(raw)
		sk := v.NewObjectWithData("Ljavax/crypto/SecretKey;", raw)
		if alias := v.GoString(self.GetField("_alias").Ref); alias != "" {
			keyStoreEntries[alias] = sk
		}
		return vm.RefVal(sk), nil
	})
	v.RegisterNative("Ljava/security/Key;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := self.Data.([]byte); ok {
			return vm.RefVal(v.NewByteArray(b)), nil
		}
		raw := make([]byte, 32)
		_, _ = rand.Read(raw)
		return vm.RefVal(v.NewByteArray(raw)), nil
	})
	v.RegisterNative("Ljava/security/Key;", "getAlgorithm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("AES")), nil
	})
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/security/KeyPairGenerator;")), nil
	})
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "initialize", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if alias, ok := args[0].Ref.Data.(string); ok && alias != "" {
				self.SetField("_alias", vm.RefVal(v.NewString(alias)))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "generateKeyPair", "()Ljava/security/KeyPair;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pub := v.NewObjectWithData("Ljava/security/PublicKey;", []byte("wasmany-pub-key-spki"))
		priv := v.NewObjectWithData("Ljava/security/PrivateKey;", []byte("wasmany-priv-key-pkcs8"))
		if alias := v.GoString(self.GetField("_alias").Ref); alias != "" {
			keyStoreEntries[alias] = priv
		}
		kp := v.NewObject("Ljava/security/KeyPair;")
		kp.SetField("_pub", vm.RefVal(pub))
		kp.SetField("_priv", vm.RefVal(priv))
		return vm.RefVal(kp), nil
	})
	v.RegisterNative("Ljava/security/KeyPair;", "getPublic", "()Ljava/security/PublicKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_pub"), nil
	})
	v.RegisterNative("Ljava/security/KeyPair;", "getPrivate", "()Ljava/security/PrivateKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_priv"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "build", "()Landroid/security/keystore/KeyGenParameterSpec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		alias, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Landroid/security/keystore/KeyGenParameterSpec;", alias)), nil
	})
	for _, bm := range []string{"setBlockModes", "setEncryptionPaddings", "setDigests", "setSignaturePaddings", "setKeySize", "setUserAuthenticationRequired", "setRandomizedEncryptionRequired", "setInvalidatedByBiometricEnrollment", "setIsStrongBoxBacked", "setCertificateSubject", "setCertificateSerialNumber", "setCertificateNotBefore", "setCertificateNotAfter", "setAttestationChallenge"} {
		v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}

	// ==================== TextToSpeech (standard Android TTS API) ====================
	v.RegisterHostClass("Landroid/speech/tts/TextToSpeech;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/speech/tts/TextToSpeech$OnInitListener;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/speech/tts/TextToSpeech;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[1].Ref != nil {
			cb := args[1].Ref
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(cb, "onInit", "(I)V", vm.IntVal(0)) // TextToSpeech.SUCCESS
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/speech/tts/TextToSpeech;", "speak", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 {
			v.Log("[tts] speak: %s", v.GoString(args[0].Ref))
		}
		return vm.IntVal(0), nil
	})
	for _, tm := range []string{"setLanguage", "isLanguageAvailable", "setSpeechRate", "setPitch", "stop", "shutdown", "setOnUtteranceProgressListener"} {
		v.RegisterNative("Landroid/speech/tts/TextToSpeech;", tm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(0), nil
		})
	}

	// ==================== Runtime.exec (realistic getprop + clean non-rooted su rejection) ====================
	v.RegisterHostClass("Ljava/lang/Process;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/Process;", "getInputStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out, _ := self.Data.([]byte)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(out)})), nil
	})
	v.RegisterNative("Ljava/lang/Process;", "getErrorStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(nil)})), nil
	})
	v.RegisterNative("Ljava/lang/Process;", "getOutputStream", "()Ljava/io/OutputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/io/ByteArrayOutputStream;")), nil
	})
	v.RegisterNative("Ljava/lang/Process;", "waitFor", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_exitCode"), nil
	})
	v.RegisterNative("Ljava/lang/Process;", "exitValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_exitCode"), nil
	})
	v.RegisterNative("Ljava/lang/Process;", "destroy", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	execCmd := func(v *vm.VM, cmdParts []string) (vm.Val, *vm.Object) {
		joined := strings.TrimSpace(strings.Join(cmdParts, " "))
		low := strings.ToLower(joined)
		if strings.Contains(low, "su") && (low == "su" || strings.HasPrefix(low, "su ") || strings.Contains(low, "which su") || strings.Contains(low, "/su")) {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "Cannot run program \"su\": error=2, No such file or directory")
		}
		var out []byte
		exitCode := int32(0)
		if strings.HasPrefix(low, "getprop") {
			fields := strings.Fields(joined)
			if len(fields) >= 2 {
				if val, ok := e.HW.AndroidSystemProperty(fields[1]); ok {
					out = []byte(val + "\n")
				}
			} else if bp, ok := e.HW.SyntheticProcFile("/system/build.prop"); ok {
				out = bp
			}
		} else if strings.HasPrefix(low, "uname") {
			out = []byte("Linux localhost 6.1.75-android14-11 #1 SMP PREEMPT aarch64\n")
		} else if strings.HasPrefix(low, "mount") {
			out, _ = e.HW.SyntheticProcFile("/proc/mounts")
		} else {
			exitCode = 1
		}
		p := v.NewObjectWithData("Ljava/lang/Process;", out)
		p.SetField("_exitCode", vm.IntVal(exitCode))
		return vm.RefVal(p), nil
	}
	v.RegisterNative("Ljava/lang/Runtime;", "exec", "(Ljava/lang/String;)Ljava/lang/Process;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return execCmd(v, []string{v.GoString(args[0].Ref)})
	})
	v.RegisterNative("Ljava/lang/Runtime;", "exec", "([Ljava/lang/String;)Ljava/lang/Process;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var parts []string
		if args[0].Ref != nil {
			for _, s := range args[0].Ref.Refs() {
				parts = append(parts, v.GoString(s))
			}
		}
		return execCmd(v, parts)
	})

	// ==================== Common Standard Primitives (DateFormat, Objects, Resources, Application, Dialog, ThreadGroup) ====================
	v.RegisterNative("Ljava/text/DateFormat;", "setTimeZone", "(Ljava/util/TimeZone;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tz", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/text/DateFormat;", "parse", "(Ljava/lang/String;)Ljava/util/Date;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := strings.TrimSpace(v.GoString(args[0].Ref))
		ms := time.Now().UnixMilli()
		for _, layout := range []string{time.RFC1123, time.RFC1123Z, time.RFC822, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				ms = t.UnixMilli()
				break
			}
		}
		d := v.NewObject("Ljava/util/Date;")
		d.Data = ms
		return vm.RefVal(d), nil
	})
	v.RegisterNative("Ljava/util/Objects;", "requireNonNull", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "requireNonNull")
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Objects;", "requireNonNull", "(Ljava/lang/Object;Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", v.GoString(args[1].Ref))
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/lang/Byte;", "parseByte", "(Ljava/lang/String;I)B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := strings.TrimSpace(v.GoString(args[0].Ref))
		radix := int(args[1].Int())
		if radix < 2 || radix > 36 {
			radix = 10
		}
		var val int64
		neg := false
		if strings.HasPrefix(s, "-") {
			neg = true
			s = s[1:]
		} else if strings.HasPrefix(s, "+") {
			s = s[1:]
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			var d int64
			switch {
			case c >= '0' && c <= '9':
				d = int64(c - '0')
			case c >= 'a' && c <= 'z':
				d = int64(c-'a') + 10
			case c >= 'A' && c <= 'Z':
				d = int64(c-'A') + 10
			default:
				return vm.IntVal(0), v.NewThrowable("Ljava/lang/NumberFormatException;", s)
			}
			val = val*int64(radix) + d
		}
		if neg {
			val = -val
		}
		return vm.IntVal(int32(int8(val))), nil
	})
	v.RegisterNative("Ljava/lang/Byte;", "parseByte", "(Ljava/lang/String;)B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Ljava/lang/Byte;", "parseByte", "(Ljava/lang/String;I)B", args[0], vm.IntVal(10))
	})
	v.RegisterNative("Ljava/text/SimpleDateFormat;", "setTimeZone", "(Ljava/util/TimeZone;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tz", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageInfo;", "getLongVersionCode", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vc := self.GetField("versionCode").Int()
		if vc <= 0 {
			vc = 1
		}
		return vm.LongVal(int64(vc)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstallerPackageName", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.android.vending")), nil
	})
	v.RegisterHostClass("Landroid/app/ActivityManager$RunningAppProcessInfo;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/ActivityManager;", "getRunningAppProcesses", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		info := v.NewObject("Landroid/app/ActivityManager$RunningAppProcessInfo;")
		info.SetField("pid", vm.IntVal(4821))
		info.SetField("uid", vm.IntVal(10214))
		info.SetField("processName", vm.RefVal(v.NewString(e.PkgName)))
		info.SetField("importance", vm.IntVal(100)) // IMPORTANCE_FOREGROUND
		return vm.RefVal(e.NewJavaList([]*vm.Object{info})), nil
	})
	v.RegisterNative("Landroid/os/Process;", "myProcessName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterHostClass("Ljava/time/Instant;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Date;", "toInstant", "()Ljava/time/Instant;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		if ms == 0 {
			ms = time.Now().UnixMilli()
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/time/Instant;", ms)), nil
	})
	v.RegisterNative("Ljava/time/Instant;", "now", "()Ljava/time/Instant;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/time/Instant;", time.Now().UnixMilli())), nil
	})
	v.RegisterNative("Ljava/time/Instant;", "toEpochMilli", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/time/Instant;", "getEpochSecond", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.LongVal(ms / 1000), nil
	})
	v.RegisterHostClass("Ljava/time/ZoneOffset;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/time/OffsetDateTime;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/time/ZoneOffset;", "UTC", "Ljava/time/ZoneOffset;", vm.RefVal(v.NewObject("Ljava/time/ZoneOffset;")))
	v.RegisterNative("Ljava/time/Instant;", "atOffset", "(Ljava/time/ZoneOffset;)Ljava/time/OffsetDateTime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.RefVal(v.NewObjectWithData("Ljava/time/OffsetDateTime;", ms)), nil
	})
	v.RegisterNative("Ljava/time/OffsetDateTime;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.RefVal(v.NewString(time.UnixMilli(ms).UTC().Format(time.RFC3339))), nil
	})
	// Context storage & file helpers
	v.RegisterNative("Landroid/content/Context;", "createDeviceProtectedStorageContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Context;", "isDeviceProtectedStorage", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/Context;", "openFileInput", "(Ljava/lang/String;)Ljava/io/FileInputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.DataDir + "/files/" + v.GoString(args[0].Ref)
		if _, ok := e.VFS.ReadFile(p); !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		fis := v.NewObjectWithData("Ljava/io/FileInputStream;", &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}})
		fis.SetField("_path", vm.RefVal(v.NewString(p)))
		return vm.RefVal(fis), nil
	})
	v.RegisterNative("Landroid/content/Context;", "openFileOutput", "(Ljava/lang/String;I)Ljava/io/FileOutputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.DataDir + "/files/" + v.GoString(args[0].Ref)
		fos := v.NewObject("Ljava/io/FileOutputStream;")
		_, exc := v.CallVirtual(fos, "<init>", "(Ljava/lang/String;Z)V", vm.RefVal(v.NewString(p)), vm.BoolVal(args[1].Int() == 32768))
		return vm.RefVal(fos), exc
	})
	// ServiceLoader (loads META-INF/services/<name> from APK for Kotlin Coroutines, OkHttp, etc.)
	v.RegisterHostClass("Ljava/util/ServiceLoader;", "Ljava/lang/Object;", "Ljava/lang/Iterable;")
	loadService := func(v *vm.VM, clsObj *vm.Object) *vm.Object {
		var items []*vm.Object
		if clsObj != nil {
			if c, ok := clsObj.Data.(*vm.Class); ok && c != nil {
				svcName := vm.DescriptorToClassName(c.Descriptor)
				if raw, ok2 := e.APKFiles["META-INF/services/"+svcName]; ok2 {
					for _, ln := range strings.Split(string(raw), "\n") {
						if idx := strings.IndexByte(ln, '#'); idx >= 0 {
							ln = ln[:idx]
						}
						ln = strings.TrimSpace(ln)
						if ln == "" {
							continue
						}
						desc := vm.ClassNameToDescriptor(ln)
						if v.LookupDirectOrStatic(desc, "<init>", "()V") != nil {
							inst := v.NewObject(desc)
							if _, exc := v.CallVirtual(inst, "<init>", "()V"); exc == nil {
								items = append(items, inst)
							}
						}
					}
				}
			}
		}
		return v.NewObjectWithData("Ljava/util/ServiceLoader;", items)
	}
	v.RegisterNative("Ljava/util/ServiceLoader;", "load", "(Ljava/lang/Class;)Ljava/util/ServiceLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(loadService(v, args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/util/ServiceLoader;", "load", "(Ljava/lang/Class;Ljava/lang/ClassLoader;)Ljava/util/ServiceLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(loadService(v, args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/util/ServiceLoader;", "iterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items, _ := self.Data.([]*vm.Object)
		return v.CallVirtual(e.NewJavaList(items), "iterator", "()Ljava/util/Iterator;")
	})
	// Binder, ParcelFileDescriptor, NotificationManager extras, Throwable.initCause, StringBuilder.append(CharSequence, int, int)
	v.RegisterHostClass("Landroid/os/Binder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Binder;", "getCallingUid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(10214), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "getCallingPid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(4821), nil
	})
	v.RegisterHostClass("Landroid/os/ParcelFileDescriptor;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	v.RegisterNative("Landroid/os/ParcelFileDescriptor;", "open", "(Ljava/io/File;I)Landroid/os/ParcelFileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		var fd int32 = 3
		if e.OpenNativeFD != nil && p != "" {
			// MODE_CREATE (0x08000000) | MODE_READ_WRITE (0x30000000) -> O_RDWR|O_CREAT
			fd = e.OpenNativeFD(p, 0x42)
		} else if p != "" {
			if _, ok := e.VFS.ReadFileView(p); !ok {
				_ = e.VFS.WriteFile(p, nil)
			}
		}
		obj := v.NewObjectWithData("Landroid/os/ParcelFileDescriptor;", fd)
		obj.SetField("path", vm.RefVal(v.NewString(p)))
		return vm.RefVal(obj), nil
	})
	v.RegisterNative("Landroid/os/ParcelFileDescriptor;", "getFd", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fd, ok := self.Data.(int32); ok {
			return vm.IntVal(fd), nil
		}
		return vm.IntVal(3), nil
	})
	v.RegisterNative("Landroid/os/ParcelFileDescriptor;", "detachFd", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fd, ok := self.Data.(int32); ok {
			return vm.IntVal(fd), nil
		}
		return vm.IntVal(3), nil
	})
	v.RegisterNative("Landroid/os/ParcelFileDescriptor;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fd, ok := self.Data.(int32); ok && e.CloseNativeFD != nil && fd >= 10 {
			e.CloseNativeFD(fd)
		}
		return vm.NullVal(), nil
	})
	// PreferenceManager.getDefaultSharedPreferences (framework + AndroidX)
	for _, pmCls := range []string{"Landroid/preference/PreferenceManager;", "Landroidx/preference/PreferenceManager;"} {
		v.RegisterHostClass(pmCls, "Ljava/lang/Object;")
		v.RegisterNative(pmCls, "getDefaultSharedPreferences", "(Landroid/content/Context;)Landroid/content/SharedPreferences;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ctx := args[0].Ref
			if ctx == nil {
				ctx = e.AppObj
			}
			prefName := e.PkgName + "_preferences"
			if ctx != nil {
				return v.CallVirtual(ctx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", vm.RefVal(v.NewString(prefName)), vm.IntVal(0))
			}
			return vm.RefVal(v.NewObjectWithData("Landroid/content/SharedPreferences;", prefName)), nil
		})
	}
	v.RegisterNative("Landroid/content/pm/PackageManager;", "isInstantApp", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "isInstantApp", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Appendable;", "append", "(Ljava/lang/CharSequence;)Ljava/lang/Appendable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		if b, ok := self.Data.(*strings.Builder); ok && b != nil {
			b.WriteString(s)
		} else if cur, ok := self.Data.(string); ok {
			self.Data = cur + s
		}
		return vm.RefVal(self), nil
	})
	v.RegisterHostClass("Ljava/text/Normalizer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/text/Normalizer$Form;", "Ljava/lang/Enum;")
	for idx, fn := range []string{"NFD", "NFC", "NFKD", "NFKC"} {
		fo := v.NewObject("Ljava/text/Normalizer$Form;")
		fo.SetField("name", vm.RefVal(v.NewString(fn)))
		fo.SetField("ordinal", vm.IntVal(int32(idx)))
		v.RegisterStaticField("Ljava/text/Normalizer$Form;", fn, "Ljava/text/Normalizer$Form;", vm.RefVal(fo))
	}
	v.RegisterNative("Ljava/text/Normalizer;", "normalize", "(Ljava/lang/CharSequence;Ljava/text/Normalizer$Form;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/text/Normalizer;", "isNormalized", "(Ljava/lang/CharSequence;Ljava/text/Normalizer$Form;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	// Calendar & GregorianCalendar
	v.RegisterHostClass("Ljava/util/Calendar;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/GregorianCalendar;", "Ljava/util/Calendar;")
	v.RegisterNative("Ljava/util/Calendar;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/GregorianCalendar;", time.Now().UnixMilli())), nil
	})
	v.RegisterNative("Ljava/util/GregorianCalendar;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = time.Now().UnixMilli()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "getTimeInMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, ok := self.Data.(int64)
		if !ok || ms == 0 {
			ms = time.Now().UnixMilli()
		}
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "setTimeInMillis", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "getTime", "()Ljava/util/Date;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, ok := self.Data.(int64)
		if !ok || ms == 0 {
			ms = time.Now().UnixMilli()
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/Date;", ms)), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "get", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, ok := self.Data.(int64)
		if !ok || ms == 0 {
			ms = time.Now().UnixMilli()
		}
		t := time.UnixMilli(ms)
		switch args[0].Int() {
		case 1: // YEAR
			return vm.IntVal(int32(t.Year())), nil
		case 2: // MONTH (0-based)
			return vm.IntVal(int32(t.Month() - 1)), nil
		case 5: // DAY_OF_MONTH
			return vm.IntVal(int32(t.Day())), nil
		case 7: // DAY_OF_WEEK (1=Sunday)
			return vm.IntVal(int32(t.Weekday() + 1)), nil
		case 10: // HOUR
			return vm.IntVal(int32(t.Hour() % 12)), nil
		case 11: // HOUR_OF_DAY
			return vm.IntVal(int32(t.Hour())), nil
		case 12: // MINUTE
			return vm.IntVal(int32(t.Minute())), nil
		case 13: // SECOND
			return vm.IntVal(int32(t.Second())), nil
		case 14: // MILLISECOND
			return vm.IntVal(int32(t.Nanosecond() / 1e6)), nil
		case 15: // ZONE_OFFSET
			_, off := t.Zone()
			return vm.IntVal(int32(off * 1000)), nil
		}
		return vm.IntVal(0), nil
	})
	// java.util.BitSet
	v.RegisterHostClass("Ljava/util/BitSet;", "Ljava/lang/Object;")
	getBits := func(o *vm.Object) map[int32]bool {
		m, ok := o.Data.(map[int32]bool)
		if !ok || m == nil {
			m = make(map[int32]bool)
			o.Data = m
		}
		return m
	}
	v.RegisterNative("Ljava/util/BitSet;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]bool)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "set", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBits(self)[args[0].Int()] = true
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "set", "(IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Bool() {
			getBits(self)[args[0].Int()] = true
		} else {
			delete(getBits(self), args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "get", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getBits(self)[args[0].Int()]), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]bool)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "clear", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getBits(self), args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		maxBit := int32(64)
		for k := range getBits(self) {
			if k+1 > maxBit {
				maxBit = ((k + 64) / 64) * 64
			}
		}
		return vm.IntVal(maxBit), nil
	})
	v.RegisterNative("Ljava/util/BitSet;", "cardinality", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getBits(self)))), nil
	})
	// PackageManager clean device package list & query helpers
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstalledPackages", "(I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pkgs := []string{e.PkgName, "com.android.vending", "com.google.android.gms", "com.google.android.gsf", "com.android.chrome"}
		var items []*vm.Object
		for _, pn := range pkgs {
			pi := v.NewObject("Landroid/content/pm/PackageInfo;")
			pi.SetField("packageName", vm.RefVal(v.NewString(pn)))
			pi.SetField("versionName", vm.RefVal(v.NewString(e.VersionName)))
			pi.SetField("versionCode", vm.IntVal(e.VersionCode))
			ai := v.NewObject("Landroid/content/pm/ApplicationInfo;")
			ai.SetField("packageName", vm.RefVal(v.NewString(pn)))
			ai.SetField("uid", vm.IntVal(10214))
			pi.SetField("applicationInfo", vm.RefVal(ai))
			items = append(items, pi)
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstalledPackages", "(Landroid/content/pm/PackageManager$PackageInfoFlags;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "getInstalledPackages", "(I)Ljava/util/List;", vm.IntVal(0))
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstalledApplications", "(I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pkgs := []string{e.PkgName, "com.android.vending", "com.google.android.gms", "com.google.android.gsf", "com.android.chrome"}
		var items []*vm.Object
		for _, pn := range pkgs {
			ai := v.NewObject("Landroid/content/pm/ApplicationInfo;")
			ai.SetField("packageName", vm.RefVal(v.NewString(pn)))
			ai.SetField("uid", vm.IntVal(10214))
			ai.SetField("sourceDir", vm.RefVal(v.NewString("/data/app/"+pn+"/base.apk")))
			ai.SetField("publicSourceDir", vm.RefVal(v.NewString("/data/app/"+pn+"/base.apk")))
			items = append(items, ai)
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstalledApplications", "(Landroid/content/pm/PackageManager$ApplicationInfoFlags;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "getInstalledApplications", "(I)Ljava/util/List;", vm.IntVal(0))
	})
	v.RegisterHostClass("Landroid/content/pm/PackageManager$ApplicationInfoFlags;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/pm/PackageManager$ApplicationInfoFlags;", "of", "(J)Landroid/content/pm/PackageManager$ApplicationInfoFlags;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/pm/PackageManager$ApplicationInfoFlags;", args[0].Long())), nil
	})
	// android.text.format.Time
	v.RegisterHostClass("Landroid/text/format/Time;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/text/format/Time;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ms", vm.LongVal(time.Now().UnixMilli()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/format/Time;", "getCurrentTimezone", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("Asia/Singapore")), nil
	})
	v.RegisterNative("Landroid/text/format/Time;", "setToNow", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ms", vm.LongVal(time.Now().UnixMilli()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/format/Time;", "toMillis", "(Z)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms := self.GetField("_ms").Long()
		if ms == 0 {
			ms = time.Now().UnixMilli()
		}
		return vm.LongVal(ms), nil
	})
	// android.app.job.JobInfo$Builder
	v.RegisterHostClass("Landroid/app/job/JobInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/app/job/JobInfo$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/job/JobInfo$Builder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, jm := range []string{"setRequiredNetworkType", "setPersisted", "setPeriodic", "setMinimumLatency", "setOverrideDeadline", "setRequiresCharging", "setRequiresDeviceIdle", "setBackoffCriteria", "setExtras"} {
		v.RegisterNative("Landroid/app/job/JobInfo$Builder;", jm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(self), nil })
	}
	v.RegisterNative("Landroid/app/job/JobInfo$Builder;", "build", "()Landroid/app/job/JobInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/app/job/JobInfo;")), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "queryIntentServices", "(Landroid/content/Intent;I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "queryIntentContentProviders", "(Landroid/content/Intent;I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterHostClass("Landroid/content/pm/PackageManager$PackageInfoFlags;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/pm/PackageManager$PackageInfoFlags;", "of", "(J)Landroid/content/pm/PackageManager$PackageInfoFlags;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/pm/PackageManager$PackageInfoFlags;", args[0].Long())), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getPackageInfo", "(Ljava/lang/String;Landroid/content/pm/PackageManager$PackageInfoFlags;)Landroid/content/pm/PackageInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var flags int32
		if args[1].Ref != nil {
			if fl, ok := args[1].Ref.Data.(int64); ok {
				flags = int32(fl)
			}
		}
		return v.CallVirtual(self, "getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", args[0], vm.IntVal(flags))
	})
	v.RegisterHostClass("Landroid/content/pm/InstallSourceInfo;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/pm/InstallSourceInfo;", "getInstallingPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.android.vending")), nil
	})
	v.RegisterNative("Landroid/content/pm/InstallSourceInfo;", "getInitiatingPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.android.vending")), nil
	})
	v.RegisterNative("Landroid/content/pm/InstallSourceInfo;", "getOriginatingPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.android.vending")), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstallSourceInfo", "(Ljava/lang/String;)Landroid/content/pm/InstallSourceInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/content/pm/InstallSourceInfo;")), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getInstallerPackageName", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.android.vending")), nil
	})
	v.RegisterNative("Landroid/content/ContextWrapper;", "getBaseContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b := self.GetField("mBase").Ref; b != nil {
			return vm.RefVal(b), nil
		}
		if e.AppObj != nil && e.AppObj != self {
			return vm.RefVal(e.AppObj), nil
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "openDatabase", "(Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)Landroid/database/sqlite/SQLiteDatabase;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Landroid/database/sqlite/SQLiteDatabase;", "openOrCreateDatabase", "(Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;", args[0], args[1])
	})
	// View$MeasureSpec, ViewConfiguration, TextUtils, SQLiteDatabase.deleteDatabase, Intent helpers
	v.RegisterHostClass("Landroid/view/View$MeasureSpec;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/View$MeasureSpec;", "getSize", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() & 0x3fffffff), nil
	})
	v.RegisterNative("Landroid/view/View$MeasureSpec;", "getMode", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() & ^int32(0x3fffffff)), nil
	})
	v.RegisterNative("Landroid/view/View$MeasureSpec;", "makeMeasureSpec", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal((args[0].Int() & 0x3fffffff) | (args[1].Int() & ^int32(0x3fffffff))), nil
	})
	v.RegisterNative("Landroid/view/View;", "resolveSize", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		size, spec := args[0].Int(), args[1].Int()
		specMode := spec & ^int32(0x3fffffff)
		specSize := spec & 0x3fffffff
		if specMode == 0x40000000 { // EXACTLY
			return vm.IntVal(specSize), nil
		}
		if specMode == -0x80000000 && specSize < size { // AT_MOST
			return vm.IntVal(specSize), nil
		}
		return vm.IntVal(size), nil
	})
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getMaximumFlingVelocity", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(24000), nil
	})
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getScrollBarFadeDuration", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(250), nil
	})
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getLongPressTimeout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(400), nil
	})
	v.RegisterNative("Landroid/view/ViewConfiguration;", "getWindowTouchSlop", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(24), nil
	})
	v.RegisterNative("Landroid/app/job/JobScheduler;", "forNamespace", "(Ljava/lang/String;)Landroid/app/job/JobScheduler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/ActivityManager;", "isLowRamDevice", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getDisplay", "()Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getRequestedOrientation", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/graphics/Typeface;", "createFromAsset", "(Landroid/content/res/AssetManager;Ljava/lang/String;)Landroid/graphics/Typeface;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", v.GoString(args[1].Ref))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getBoolean", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/ArrayList;", "ensureCapacity", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/util/Pair;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ShortcutManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getDynamicShortcuts", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getPinnedShortcuts", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getManifestShortcuts", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "getMaxShortcutCountPerActivity", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(5), nil
	})
	for _, sm := range []string{"addDynamicShortcuts", "setDynamicShortcuts", "updateShortcuts", "isRequestPinShortcutSupported"} {
		v.RegisterNative("Landroid/content/pm/ShortcutManager;", sm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "removeAllDynamicShortcuts", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/content/pm/ShortcutInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ShortcutInfo$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/pm/ShortcutInfo$Builder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, sbm := range []string{"setShortLabel", "setLongLabel", "setIcon", "setIntent", "setIntents", "setRank", "setDisabledMessage", "setExtras", "setLongLived", "setExcludedFromSurfaces"} {
		v.RegisterNative("Landroid/content/pm/ShortcutInfo$Builder;", sbm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "pushDynamicShortcut", "(Landroid/content/pm/ShortcutInfo;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/pm/ShortcutManager;", "reportShortcutUsed", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/Resources;", "getResourceName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[uint32(args[0].Int())]; ok && ent.Name != "" {
				return vm.RefVal(v.NewString(e.PkgName + ":" + ent.TypeName + "/" + ent.Name)), nil
			}
		}
		return vm.RefVal(v.NewString(e.PkgName + ":id/res")), nil
	})
	v.RegisterNative("Ljava/util/TreeSet;", "first", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if l, ok := self.Data.(*javaList); ok && l != nil {
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) > 0 {
				return vm.RefVal(l.items[0]), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty set")
	})
	v.RegisterNative("Ljava/util/TreeSet;", "last", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if l, ok := self.Data.(*javaList); ok && l != nil {
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) > 0 {
				return vm.RefVal(l.items[len(l.items)-1]), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty set")
	})
	// Standard Android ContentResolver CONTENT_URI constants (MediaStore, Contacts, Settings)
	for _, cu := range [][2]string{
		{"Landroid/provider/Settings$Secure;", "content://settings/secure"},
		{"Landroid/provider/Settings$Global;", "content://settings/global"},
		{"Landroid/provider/Settings$System;", "content://settings/system"},
		{"Landroid/provider/MediaStore$Images$Media;", "content://media/external/images/media"},
		{"Landroid/provider/MediaStore$Video$Media;", "content://media/external/video/media"},
		{"Landroid/provider/MediaStore$Audio$Media;", "content://media/external/audio/media"},
		{"Landroid/provider/ContactsContract$Contacts;", "content://com.android.contacts/contacts"},
		{"Landroid/provider/ContactsContract$CommonDataKinds$Phone;", "content://com.android.contacts/data/phones"},
		{"Landroid/provider/ContactsContract$CommonDataKinds$Email;", "content://com.android.contacts/data/emails"},
		{"Landroid/provider/ContactsContract$Data;", "content://com.android.contacts/data"},
	} {
		v.RegisterHostClass(cu[0], "Ljava/lang/Object;")
		u := v.NewObjectWithData("Landroid/net/Uri;", cu[1])
		v.RegisterStaticField(cu[0], "CONTENT_URI", "Landroid/net/Uri;", vm.RefVal(u))
		v.RegisterStaticField(cu[0], "EXTERNAL_CONTENT_URI", "Landroid/net/Uri;", vm.RefVal(u))
	}
	v.RegisterNative("Landroid/content/ContentResolver;", "query", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/database/MatrixCursor;")), nil
	})
	v.RegisterNative("Landroid/content/ContentResolver;", "insert", "(Landroid/net/Uri;Landroid/content/ContentValues;)Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", "content://local/inserted")), nil
	})
	v.RegisterHostClass("Landroid/database/MatrixCursor;", "Ljava/lang/Object;", "Landroid/database/Cursor;", "Ljava/io/Closeable;")
	for _, cm := range []string{"moveToFirst", "moveToNext", "moveToLast", "isAfterLast"} {
		isAfter := cm == "isAfterLast"
		v.RegisterNative("Landroid/database/MatrixCursor;", cm, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(isAfter), nil
		})
	}
	v.RegisterNative("Landroid/database/MatrixCursor;", "getCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/database/MatrixCursor;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/pm/ShortcutInfo$Builder;", "build", "()Landroid/content/pm/ShortcutInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/content/pm/ShortcutInfo;")), nil
	})
	v.RegisterHostClass("Landroid/graphics/drawable/Icon;", "Ljava/lang/Object;")
	for _, icm := range []string{"createWithResource", "createWithBitmap", "createWithAdaptiveBitmap", "createWithData"} {
		v.RegisterNative("Landroid/graphics/drawable/Icon;", icm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObject("Landroid/graphics/drawable/Icon;")), nil
		})
	}
	v.RegisterNative("Landroid/util/Pair;", "<init>", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("first", args[0])
		self.SetField("second", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Pair;", "create", "(Ljava/lang/Object;Ljava/lang/Object;)Landroid/util/Pair;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.NewObject("Landroid/util/Pair;")
		p.SetField("first", args[0])
		p.SetField("second", args[1])
		return vm.RefVal(p), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "getTrimmedLength", "(Ljava/lang/CharSequence;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len([]rune(strings.TrimSpace(v.GoString(args[0].Ref)))))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "indexOf", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, sub := v.GoString(args[0].Ref), v.GoString(args[1].Ref)
		st, en := int(args[2].Int()), int(args[3].Int())
		if st < 0 {
			st = 0
		}
		if en > len(s) {
			en = len(s)
		}
		if st > en {
			return vm.IntVal(-1), nil
		}
		idx := strings.Index(s[st:en], sub)
		if idx < 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(st + idx)), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "deleteDatabase", "(Ljava/io/File;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if p, ok := args[0].Ref.Data.(string); ok && p != "" {
				return vm.BoolVal(e.VFS.Remove(p)), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setRecentsScreenshotEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, nm := range []string{"setNotificationDelegate", "getNotificationDelegate"} {
		v.RegisterNative("Landroid/app/NotificationManager;", nm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/lang/Throwable;", "initCause", "(Ljava/lang/Throwable;)Ljava/lang/Throwable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("cause", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/lang/StringBuilder;", "append", "(Ljava/lang/CharSequence;II)Ljava/lang/StringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		runes := []rune(s)
		st, en := int(args[1].Int()), int(args[2].Int())
		if st < 0 {
			st = 0
		}
		if en > len(runes) {
			en = len(runes)
		}
		if st < en {
			if cur, ok := self.Data.(string); ok {
				self.Data = cur + string(runes[st:en])
			} else if b, ok := self.Data.(*strings.Builder); ok && b != nil {
				b.WriteString(string(runes[st:en]))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterHostClass("Ljava/nio/file/Path;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Files;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/io/File;", "toPath", "()Ljava/nio/file/Path;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/Path;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewString(p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "createDirectories", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if p, ok := args[0].Ref.Data.(string); ok && p != "" {
				e.VFS.MkdirAll(p)
			}
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "getAndDecrement", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Int()
		args[0].Ref.SetField(fn, vm.IntVal(old-1))
		return vm.IntVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "getAndIncrement", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		old := args[0].Ref.GetField(fn).Int()
		args[0].Ref.SetField(fn, vm.IntVal(old+1))
		return vm.IntVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "incrementAndGet", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() + 1
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "decrementAndGet", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() - 1
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;", "addAndGet", "(Ljava/lang/Object;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fn, _ := self.Data.(string)
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		nv := args[0].Ref.GetField(fn).Int() + args[1].Int()
		args[0].Ref.SetField(fn, vm.IntVal(nv))
		return vm.IntVal(nv), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "getBundle", "(Ljava/lang/String;)Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[string]vm.Val); ok {
			if val, exists := m[v.GoString(args[0].Ref)]; exists {
				return val, nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getInterfaces", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ifaces []string
		if c, ok := self.Data.(*vm.Class); ok && c != nil {
			ifaces = c.Interfaces
		}
		arr := v.NewArray("[Ljava/lang/Class;", len(ifaces))
		for i, id := range ifaces {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(id))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil && f.Class != nil {
			return vm.RefVal(v.ClassObject(f.Class)), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass("Ljava/lang/Object;"))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getParameterTypes", "()[Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var params []string
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			params = m.Params
		}
		arr := v.NewArray("[Ljava/lang/Class;", len(params))
		for i, p := range params {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(p))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getReturnType", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ret := "V"
		if m, ok := self.Data.(*vm.Method); ok && m != nil && m.ReturnType != "" {
			ret = m.ReturnType
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(ret))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil && m.Class != nil {
			return vm.RefVal(v.ClassObject(m.Class)), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass("Ljava/lang/Object;"))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.IntVal(int32(m.AccessFlags)), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "<init>", "(Ljava/lang/Object;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ref", args[0])
		self.SetField("_mark", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "getReference", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_ref"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "isMarked", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_mark"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "set", "(Ljava/lang/Object;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ref", args[0])
		self.SetField("_mark", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicMarkableReference;", "compareAndSet", "(Ljava/lang/Object;Ljava/lang/Object;ZZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_ref").Ref == args[0].Ref && self.GetField("_mark").Bool() == args[2].Bool() {
			self.SetField("_ref", args[1])
			self.SetField("_mark", args[3])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "resolveContentProvider", "(Ljava/lang/String;I)Landroid/content/pm/ProviderInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/time/LocalDateTime;", "format", "(Ljava/time/format/DateTimeFormatter;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		if ms == 0 {
			ms = time.Now().UnixMilli()
		}
		return vm.RefVal(v.NewString(time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05"))), nil
	})
	v.RegisterHostClass("Ljava/lang/ClassLoader;", "Ljava/lang/Object;")
	sysCL := v.NewObject("Ljava/lang/ClassLoader;")
	v.RegisterNative("Ljava/lang/ClassLoader;", "getSystemClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(sysCL), nil
	})
	loadClassResource := func(v *vm.VM, name string) (vm.Val, *vm.Object) {
		name = strings.TrimPrefix(name, "/")
		if b, ok := e.APKFiles[name]; ok {
			return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(b)})), nil
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative("Ljava/lang/ClassLoader;", "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return loadClassResource(v, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Ljava/lang/ClassLoader;", "getSystemResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return loadClassResource(v, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "quote", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		return vm.RefVal(v.NewString("\\Q" + strings.ReplaceAll(s, "\\E", "\\E\\\\E\\Q") + "\\E")), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "shortValue", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(int16(self.GetField("value").Int()))), nil
	})
	v.RegisterNative("Landroid/os/SystemClock;", "elapsedRealtimeNanos", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Nanoseconds() + 10_000_000_000), nil
	})
	v.RegisterNative("Landroid/os/Process;", "getStartElapsedRealtime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(10_000), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "isCurrentThread", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.ActiveThread == nil || e.ActiveThread == e.MainThread), nil
	})
	v.RegisterNative("Landroid/app/Application;", "unregisterActivityLifecycleCallbacks", "(Landroid/app/Application$ActivityLifecycleCallbacks;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Throwable;", "addSuppressed", "(Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/lang/Thread$UncaughtExceptionHandler;", "Ljava/lang/Object;")
	defaultUEH := v.NewObject("Ljava/lang/Thread$UncaughtExceptionHandler;")
	v.RegisterNative("Ljava/lang/Thread$UncaughtExceptionHandler;", "uncaughtException", "(Ljava/lang/Thread;Ljava/lang/Throwable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[1].Ref != nil {
			v.Log("[uncaught] %s", v.FormatException(args[1].Ref))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getUncaughtExceptionHandler", "()Ljava/lang/Thread$UncaughtExceptionHandler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := self.GetField("_ueh").Ref; h != nil {
			return vm.RefVal(h), nil
		}
		return vm.RefVal(defaultUEH), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "setUncaughtExceptionHandler", "(Ljava/lang/Thread$UncaughtExceptionHandler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ueh", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "move", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[0].Ref != nil && args[1].Ref != nil {
			src, _ := args[0].Ref.Data.(string)
			dst, _ := args[1].Ref.Data.(string)
			if b, ok := e.VFS.ReadFile(src); ok {
				_ = e.VFS.WriteFile(dst, b)
				e.VFS.Remove(src)
			}
			return args[1], nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/text/Format;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/text/Format;", "format", "(Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		res, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;")
		if exc == nil && res.Ref != nil {
			return res, nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterHostClass("Ljava/text/NumberFormat;", "Ljava/text/Format;")
	v.RegisterHostClass("Ljava/text/DecimalFormat;", "Ljava/text/NumberFormat;")
	v.RegisterNative("Ljava/text/NumberFormat;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/text/DecimalFormat;")), nil
	})
	v.RegisterNative("Ljava/text/NumberFormat;", "getNumberInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/text/DecimalFormat;")), nil
	})
	v.RegisterNative("Ljava/text/DecimalFormat;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/text/NumberFormat;", "format", "(D)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(formatFloat64(args[0].Double()))), nil
	})
	v.RegisterNative("Ljava/text/NumberFormat;", "format", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(args[0].Long(), 10))), nil
	})
	v.RegisterNative("Ljava/util/Objects;", "equals", "(Ljava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Ref, args[1].Ref
		if a == b {
			return vm.BoolVal(true), nil
		}
		if a == nil || b == nil {
			return vm.BoolVal(false), nil
		}
		res, _ := v.CallVirtual(a, "equals", "(Ljava/lang/Object;)Z", args[1])
		return res, nil
	})
	v.RegisterNative("Ljava/lang/StringBuilder;", "append", "([CII)Ljava/lang/StringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && ln > 0 && off+ln <= len(arr.Ints()) {
				rs := make([]rune, ln)
				for i := 0; i < ln; i++ {
					rs[i] = rune(arr.Ints()[off+i])
				}
				if cur, ok := self.Data.(string); ok {
					self.Data = cur + string(rs)
				} else if b, ok := self.Data.(*strings.Builder); ok && b != nil {
					b.WriteString(string(rs))
				}
			}
		}
		return vm.RefVal(self), nil
	})
	parseUUIDBits := func(s string) (uint64, uint64) {
		hexStr := strings.ReplaceAll(s, "-", "")
		if len(hexStr) < 32 {
			return 0x1122334455667788, 0x99aabbccddeeff00
		}
		var hi, lo uint64
		for i := 0; i < 16; i++ {
			hi = (hi << 4) | hexNibble(hexStr[i])
			lo = (lo << 4) | hexNibble(hexStr[16+i])
		}
		return hi, lo
	}
	v.RegisterNative("Ljava/util/UUID;", "getMostSignificantBits", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		hi, _ := parseUUIDBits(s)
		return vm.LongVal(int64(hi)), nil
	})
	v.RegisterNative("Ljava/util/UUID;", "getLeastSignificantBits", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		_, lo := parseUUIDBits(s)
		return vm.LongVal(int64(lo)), nil
	})
	v.RegisterNative("Ljava/util/UUID;", "fromString", "(Ljava/lang/String;)Ljava/util/UUID;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/UUID;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "attachInterface", "(Landroid/os/IInterface;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createPackageContext", "(Ljava/lang/String;I)Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setPackage", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "queryBroadcastReceivers", "(Landroid/content/Intent;I)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/view/Window;", "addOnFrameMetricsAvailableListener", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TreeSet;", "descendingSet", "()Ljava/util/NavigableSet;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterHostClass("Ljava/time/LocalDateTime;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/time/OffsetDateTime;", "toLocalDateTime", "()Ljava/time/LocalDateTime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/time/LocalDateTime;", self.Data)), nil
	})
	v.RegisterHostClass("Landroid/util/JsonWriter;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	v.RegisterNative("Landroid/util/JsonWriter;", "<init>", "(Ljava/io/Writer;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_writer", args[0])
		self.Data = &bytes.Buffer{}
		return vm.NullVal(), nil
	})
	for _, jm := range []string{"beginObject", "endObject", "beginArray", "endArray", "name", "value", "nullValue", "setIndent", "setLenient"} {
		v.RegisterNative("Landroid/util/JsonWriter;", jm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	for _, jm := range []string{"flush", "close"} {
		v.RegisterNative("Landroid/util/JsonWriter;", jm, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/content/Context;", "checkPermission", "(Ljava/lang/String;II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getAttributionTag", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Process;", "isIsolated", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/app/ActivityManager;", "getMyMemoryState", "(Landroid/app/ActivityManager$RunningAppProcessInfo;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			args[0].Ref.SetField("pid", vm.IntVal(4821))
			args[0].Ref.SetField("importance", vm.IntVal(100))
			args[0].Ref.SetField("processName", vm.RefVal(v.NewString(e.PkgName)))
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/util/SparseIntArray;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/SparseIntArray;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]int32)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "put", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, ok := self.Data.(map[int32]int32)
		if !ok || m == nil {
			m = make(map[int32]int32)
			self.Data = m
		}
		m[args[0].Int()] = args[1].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "get", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			return vm.IntVal(m[args[0].Int()]), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "get", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			if val, exists := m[args[0].Int()]; exists {
				return vm.IntVal(val), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			return vm.IntVal(int32(len(m))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]int32)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "delete", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			delete(m, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "indexOfKey", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			keys := make([]int32, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			for i, k := range keys {
				if k == args[0].Int() {
					return vm.IntVal(int32(i)), nil
				}
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "keyAt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			keys := make([]int32, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(keys) {
				return vm.IntVal(keys[idx]), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "valueAt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[int32]int32); ok {
			keys := make([]int32, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(keys) {
				return vm.IntVal(m[keys[idx]]), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterHostClass("Landroid/net/Uri$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/Uri$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = map[string]string{}
		return vm.NullVal(), nil
	})
	uriBuilderSet := func(key string) vm.NativeFunc {
		return func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m, ok := self.Data.(map[string]string)
			if !ok || m == nil {
				m = map[string]string{}
				self.Data = m
			}
			if len(args) > 0 {
				m[key] = v.GoString(args[0].Ref)
			}
			return vm.RefVal(self), nil
		}
	}
	v.RegisterNative("Landroid/net/Uri$Builder;", "scheme", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", uriBuilderSet("scheme"))
	v.RegisterNative("Landroid/net/Uri$Builder;", "authority", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", uriBuilderSet("authority"))
	v.RegisterNative("Landroid/net/Uri$Builder;", "encodedAuthority", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", uriBuilderSet("authority"))
	v.RegisterNative("Landroid/net/Uri$Builder;", "path", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", uriBuilderSet("path"))
	v.RegisterNative("Landroid/net/Uri$Builder;", "encodedPath", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", uriBuilderSet("path"))
	v.RegisterNative("Landroid/net/Uri$Builder;", "appendPath", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, ok := self.Data.(map[string]string)
		if !ok || m == nil {
			m = map[string]string{}
			self.Data = m
		}
		m["path"] = m["path"] + "/" + v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "appendEncodedPath", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, ok := self.Data.(map[string]string)
		if !ok || m == nil {
			m = map[string]string{}
			self.Data = m
		}
		m["path"] = m["path"] + "/" + v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "appendQueryParameter", "(Ljava/lang/String;Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, ok := self.Data.(map[string]string)
		if !ok || m == nil {
			m = map[string]string{}
			self.Data = m
		}
		q := v.GoString(args[0].Ref) + "=" + v.GoString(args[1].Ref)
		if m["query"] != "" {
			m["query"] += "&" + q
		} else {
			m["query"] = q
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "build", "()Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[string]string)
		s := ""
		if m["scheme"] != "" {
			s += m["scheme"] + "://"
		}
		s += m["authority"] + m["path"]
		if m["query"] != "" {
			s += "?" + m["query"]
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", s)), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "putBundle", "(Ljava/lang/String;Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, ok := self.Data.(map[string]vm.Val)
		if !ok || m == nil {
			m = make(map[string]vm.Val)
			self.Data = m
		}
		m[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Objects;", "hash", "([Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		var res int32 = 1
		for _, it := range args[0].Ref.Refs() {
			var h int32
			if it != nil {
				if hv, exc := v.CallVirtual(it, "hashCode", "()I"); exc == nil {
					h = hv.Int()
				} else {
					h = int32(it.ID)
				}
			}
			res = 31*res + h
		}
		return vm.IntVal(res), nil
	})
	v.RegisterNative("Ljava/util/Objects;", "toString", "(Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		return vm.RefVal(v.NewString(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/util/Objects;", "toString", "(Ljava/lang/Object;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return args[1], nil
		}
		return vm.RefVal(v.NewString(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getResourcePackageName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDimensionPixelOffset", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(16), nil
	})
	v.RegisterNative("Landroid/app/Application;", "registerComponentCallbacks", "(Landroid/content/ComponentCallbacks;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Application;", "unregisterComponentCallbacks", "(Landroid/content/ComponentCallbacks;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Application;", "getProcessName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("_context", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ctx := self.GetField("_context").Ref; ctx != nil {
			return vm.RefVal(ctx), nil
		}
		if e.TopAct != nil {
			return vm.RefVal(e.TopAct), nil
		}
		if e.MainAct != nil {
			return vm.RefVal(e.MainAct), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "requestWindowFeature", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "setCancelable", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "setCanceledOnTouchOutside", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "getWindow", "()Landroid/view/Window;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w := self.GetField("_window").Ref
		if w == nil {
			w = v.NewObject("Landroid/view/Window;")
			self.SetField("_window", vm.RefVal(w))
		}
		return vm.RefVal(w), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "setContentView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_contentView", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "getSecurityManager", "()Ljava/lang/SecurityManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/lang/ThreadGroup;", "Ljava/lang/Object;")
	mainTG := v.NewObjectWithData("Ljava/lang/ThreadGroup;", "main")
	v.RegisterNative("Ljava/lang/Thread;", "getThreadGroup", "()Ljava/lang/ThreadGroup;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainTG), nil
	})
	v.RegisterNative("Ljava/lang/ThreadGroup;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("main")), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "newSetFromMap", "(Ljava/util/Map;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hs := v.NewObject("Ljava/util/HashSet;")
		_, _ = v.CallVirtual(hs, "<init>", "()V")
		return vm.RefVal(hs), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setBackgroundDrawable", "(Landroid/graphics/drawable/Drawable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "isInEditMode", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/view/View;", "saveAttributeDataForStyleable", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/LinearLayout;", "setGravity", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Rect;", "set", "(IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("left", args[0])
		self.SetField("top", args[1])
		self.SetField("right", args[2])
		self.SetField("bottom", args[3])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Rect;", "width", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("right").Int() - self.GetField("left").Int()), nil
	})
	v.RegisterNative("Landroid/graphics/Rect;", "height", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("bottom").Int() - self.GetField("top").Int()), nil
	})
	v.RegisterHostClass("Landroid/util/Size;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/Size;", "<init>", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			self.SetField("mWidth", args[0])
			self.SetField("mHeight", args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Size;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("mWidth").Int()), nil
	})
	v.RegisterNative("Landroid/util/Size;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("mHeight").Int()), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "colorToHSV", "(I[F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) < 2 || args[1].Ref == nil || len(args[1].Ref.Ints()) < 3 {
			return vm.NullVal(), nil
		}
		c := uint32(args[0].Int())
		r := float64((c>>16)&0xff) / 255.0
		g := float64((c>>8)&0xff) / 255.0
		b := float64(c&0xff) / 255.0
		mx := math.Max(r, math.Max(g, b))
		mn := math.Min(r, math.Min(g, b))
		d := mx - mn
		var h, s float64
		if d > 0 {
			switch mx {
			case r:
				h = 60.0 * math.Mod((g-b)/d, 6.0)
			case g:
				h = 60.0 * ((b-r)/d + 2.0)
			default:
				h = 60.0 * ((r-g)/d + 4.0)
			}
			if h < 0 {
				h += 360.0
			}
		}
		if mx > 0 {
			s = d / mx
		}
		args[1].Ref.Ints()[0] = int64(math.Float32bits(float32(h)))
		args[1].Ref.Ints()[1] = int64(math.Float32bits(float32(s)))
		args[1].Ref.Ints()[2] = int64(math.Float32bits(float32(mx)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getState", "()[I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := self.GetField("_state").Ref; st != nil {
			return vm.RefVal(st), nil
		}
		return vm.RefVal(v.NewArray("[I", 0)), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getLevel", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_level").Int()), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setLevel", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prev := self.GetField("_level").Int()
		lvl := args[0].Int()
		self.SetField("_level", vm.IntVal(lvl))
		return vm.BoolVal(prev != lvl), nil
	})
	v.RegisterHostClass("Landroid/graphics/PointF;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/PointF;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/PointF;", "<init>", "(FF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("x", args[0])
		self.SetField("y", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/PointF;", "set", "(FF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("x", args[0])
		self.SetField("y", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/PointF;", "offset", "(FF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("x", vm.FloatVal(self.GetField("x").Float()+args[0].Float()))
		self.SetField("y", vm.FloatVal(self.GetField("y").Float()+args[1].Float()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/PointF;", "equals", "(FF)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("x").Float() == args[0].Float() && self.GetField("y").Float() == args[1].Float()), nil
	})
	v.RegisterNative("Landroid/graphics/PointF;", "length", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := float64(self.GetField("x").Float())
		y := float64(self.GetField("y").Float())
		return vm.FloatVal(float32(math.Hypot(x, y))), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setSoftInputMode", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/inputmethodservice/Keyboard;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/inputmethodservice/KeyboardView;", "Landroid/view/View;")
	v.RegisterNative("Landroid/inputmethodservice/KeyboardView;", "setPreviewEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/inputmethodservice/KeyboardView;", "setOnKeyboardActionListener", "(Landroid/inputmethodservice/KeyboardView$OnKeyboardActionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_kbListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/inputmethodservice/KeyboardView;", "getKeyboard", "()Landroid/inputmethodservice/Keyboard;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_keyboard"), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getTitle", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if t := self.GetField("_title").Ref; t != nil {
			return vm.RefVal(t), nil
		}
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/widget/ImageView;", "getDrawable", "()Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_drawable"), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "getCallback", "()Landroid/graphics/drawable/Drawable$Callback;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_callback"), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getValue", "(ILandroid/util/TypedValue;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	// android.os.StrictMode & Policies (used by Firebase & modern Android SDKs)
	v.RegisterHostClass("Landroid/os/StrictMode;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/StrictMode$ThreadPolicy;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/StrictMode$ThreadPolicy$Builder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/StrictMode$VmPolicy;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/StrictMode$VmPolicy$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/StrictMode;", "getThreadPolicy", "()Landroid/os/StrictMode$ThreadPolicy;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/StrictMode$ThreadPolicy;")), nil
	})
	v.RegisterNative("Landroid/os/StrictMode;", "allowThreadDiskReads", "()Landroid/os/StrictMode$ThreadPolicy;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/StrictMode$ThreadPolicy;")), nil
	})
	v.RegisterNative("Landroid/os/StrictMode;", "allowThreadDiskWrites", "()Landroid/os/StrictMode$ThreadPolicy;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/StrictMode$ThreadPolicy;")), nil
	})
	for _, sm := range []string{"setThreadPolicy", "setVmPolicy"} {
		v.RegisterNative("Landroid/os/StrictMode;", sm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	for _, bm := range []string{"detectAll", "detectDiskReads", "detectDiskWrites", "detectNetwork", "detectCustomSlowCalls", "detectResourceMismatches", "detectUnbufferedIo", "permitAll", "permitDiskReads", "permitDiskWrites", "permitNetwork", "penaltyLog", "penaltyDeath", "penaltyDropBox", "penaltyDialog", "penaltyFlashScreen"} {
		v.RegisterNative("Landroid/os/StrictMode$ThreadPolicy$Builder;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/os/StrictMode$ThreadPolicy$Builder;", "build", "()Landroid/os/StrictMode$ThreadPolicy;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/StrictMode$ThreadPolicy;")), nil
	})
	for _, vm2 := range []string{"detectAll", "detectActivityLeaks", "detectLeakedClosableObjects", "detectLeakedSqlLiteObjects", "detectLeakedRegistrationObjects", "detectFileUriExposure", "detectCleartextNetwork", "penaltyLog", "penaltyDeath"} {
		v.RegisterNative("Landroid/os/StrictMode$VmPolicy$Builder;", vm2, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/os/StrictMode$VmPolicy$Builder;", "build", "()Landroid/os/StrictMode$VmPolicy;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/StrictMode$VmPolicy;")), nil
	})
	// java.lang.Package
	v.RegisterHostClass("Ljava/lang/Package;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/Class;", "getPackage", "()Ljava/lang/Package;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := ""
		if c, ok := self.Data.(*vm.Class); ok && c != nil {
			cn := vm.DescriptorToClassName(c.Descriptor)
			if idx := strings.LastIndexByte(cn, '.'); idx > 0 {
				name = cn[:idx]
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/Package;", name)), nil
	})
	v.RegisterNative("Ljava/lang/Package;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "hasSystemFeature", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		feat := strings.ToLower(v.GoString(args[0].Ref))
		if strings.Contains(feat, "camera") || strings.Contains(feat, "microphone") ||
			strings.Contains(feat, "location") || strings.Contains(feat, "sensor") ||
			strings.Contains(feat, "wifi") || strings.Contains(feat, "telephony") ||
			strings.Contains(feat, "touchscreen") || strings.Contains(feat, "opengles") ||
			strings.Contains(feat, "vulkan") || strings.Contains(feat, "bluetooth") ||
			strings.Contains(feat, "nfc") || strings.Contains(feat, "fingerprint") ||
			strings.Contains(feat, "audio") || strings.Contains(feat, "keystore") {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
}

func formatFloat64(f float64) string {
	return strings.TrimRight(strings.TrimRight(fmtFloat(f), "0"), ".")
}

func fmtFloat(f float64) string {
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 1) {
		return "Infinity"
	}
	if math.IsInf(f, -1) {
		return "-Infinity"
	}
	neg := f < 0
	if neg {
		f = -f
	}
	whole := int64(f)
	frac := int64((f - float64(whole)) * 1000)
	s := intToString(int(whole))
	if frac > 0 {
		fs := intToString(int(frac))
		for len(fs) < 3 {
			fs = "0" + fs
		}
		s += "." + fs
	}
	if neg {
		return "-" + s
	}
	return s
}

func hexNibble(c byte) uint64 {
	switch {
	case c >= '0' && c <= '9':
		return uint64(c - '0')
	case c >= 'a' && c <= 'f':
		return uint64(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return uint64(c-'A') + 10
	}
	return 0
}

func encodeWAV16(samples []int16, sampleRate int) []byte {
	dataSize := len(samples) * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}
