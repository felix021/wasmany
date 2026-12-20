package rt

import (
	"math"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const viewConfigurationClass = "Landroid/view/ViewConfiguration;"

type viewConfiguration struct {
	density     float32
	edgeDensity float32
	cacheBytes  int32
}

var defaultViewConfiguration = viewConfiguration{density: 1, edgeDensity: 1, cacheBytes: 480 * 800 * 4}

func (e *Env) registerViewConfiguration() {
	v := e.VM
	v.RegisterHostClass(viewConfigurationClass, "Ljava/lang/Object;")
	var last *vm.Object
	v.RegisterNative(viewConfigurationClass, "get", "(Landroid/content/Context;)"+viewConfigurationClass, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ctx := a[0].Ref
		if ctx == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ViewConfiguration context")
		}
		res, ex := v.CallVirtual(ctx, "getResources", "()Landroid/content/res/Resources;")
		if ex != nil {
			return vm.NullVal(), ex
		}
		cfg := defaultViewConfiguration
		if res.Ref != nil {
			metrics, ex := v.CallVirtual(res.Ref, "getDisplayMetrics", "()Landroid/util/DisplayMetrics;")
			if ex != nil {
				return vm.NullVal(), ex
			}
			if dm := metrics.Ref; dm != nil {
				d := dm.GetField("density").Float()
				if d > 0 && d <= 100 {
					cfg.density, cfg.edgeDensity = d, d
				}
				w, h := dm.GetField("widthPixels").Int(), dm.GetField("heightPixels").Int()
				if w > 0 && h > 0 {
					cfg.cacheBytes = int32(min(int64(w)*int64(h), math.MaxInt32/4) * 4)
				}
			}
			config, ex := v.CallVirtual(res.Ref, "getConfiguration", "()Landroid/content/res/Configuration;")
			if ex != nil {
				return vm.NullVal(), ex
			}
			if config.Ref.GetField("screenLayout").Int()&15 == 4 {
				cfg.edgeDensity *= 1.5
			}
		}
		if last == nil || last.Data != cfg {
			last = v.NewObjectWithData(viewConfigurationClass, cfg)
		}
		return vm.RefVal(last), nil
	})
	v.RegisterNative(viewConfigurationClass, "<init>", "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.Data = defaultViewConfiguration
		return vm.NullVal(), nil
	})

	const slop, edge, fading, window, scrollBar = 8, 12, 12, 16, 4
	const minimumFling, maximumFling, cacheBytes = 50, 8000, 480 * 800 * 4
	for name, value := range map[string]int32{
		"getScrollBarSize": scrollBar, "getScrollBarFadeDuration": 250, "getScrollDefaultDelay": 300,
		"getFadingEdgeLength": fading, "getPressedStateDuration": 64, "getLongPressTimeout": 400,
		"getMultiPressTimeout": 300, "getKeyRepeatTimeout": 400, "getKeyRepeatDelay": 50,
		"getTapTimeout": 100, "getJumpTapTimeout": 500, "getDoubleTapTimeout": 300, "getDoubleTapMinTime": 40,
		"getEdgeSlop": edge, "getTouchSlop": slop, "getWindowTouchSlop": window, "getDoubleTapSlop": 100,
		"getMinimumFlingVelocity": minimumFling, "getMaximumFlingVelocity": maximumFling,
		"getMaximumDrawingCacheSize": cacheBytes,
	} {
		v.RegisterNative(viewConfigurationClass, name, "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(value), nil
		})
	}
	for name, millis := range map[string]int64{"getZoomControlsTimeout": 3000, "getGlobalActionKeyTimeout": 500} {
		v.RegisterNative(viewConfigurationClass, name, "()J", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.LongVal(millis), nil
		})
	}
	for _, item := range []struct {
		name string
		dp   float32
		edge bool
	}{
		{"getScaledScrollBarSize", scrollBar, false}, {"getScaledFadingEdgeLength", fading, true},
		{"getScaledEdgeSlop", edge, true}, {"getScaledTouchSlop", slop, false}, {"getScaledHoverSlop", 4, false},
		{"getScaledDoubleTapTouchSlop", slop, false},
		{"getScaledDoubleTapSlop", 100, true}, {"getScaledWindowTouchSlop", window, true},
		{"getScaledMinimumFlingVelocity", minimumFling, false}, {"getScaledMaximumFlingVelocity", maximumFling, false},
		{"getScaledOverscrollDistance", 0, true}, {"getScaledOverflingDistance", 6, true},
	} {
		v.RegisterNative(viewConfigurationClass, item.name, "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			cfg := configurationOf(self)
			d := cfg.density
			if item.edge {
				d = cfg.edgeDensity
			}
			return vm.IntVal(int32(item.dp*d + 0.5)), nil
		})
	}
	v.RegisterNative(viewConfigurationClass, "getScaledPagingTouchSlop", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(2 * int32(slop*configurationOf(self).density+0.5)), nil
	})
	v.RegisterNative(viewConfigurationClass, "getScaledMaximumDrawingCacheSize", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(configurationOf(self).cacheBytes), nil
	})
	for _, name := range []string{"getScaledHorizontalScrollFactor", "getScaledVerticalScrollFactor"} {
		v.RegisterNative(viewConfigurationClass, name, "()F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.FloatVal(64 * configurationOf(self).density), nil
		})
	}
	v.RegisterNative(viewConfigurationClass, "getScrollFriction", "()F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(0.015), nil
	})
	for _, property := range []string{"hasPermanentMenuKey", "shouldShowMenuShortcutsWhenKeyboardPresent"} {
		v.RegisterNative(viewConfigurationClass, property, "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}
}

func configurationOf(obj *vm.Object) viewConfiguration {
	if obj != nil {
		if cfg, ok := obj.Data.(viewConfiguration); ok {
			return cfg
		}
	}
	return defaultViewConfiguration
}
