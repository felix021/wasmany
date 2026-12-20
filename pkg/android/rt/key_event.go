package rt

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	keyEventClass            = "Landroid/view/KeyEvent;"
	keyDown                  = 0
	keyUp                    = 1
	keyMultiple              = 2
	metaShift                = 0x1
	metaAlt                  = 0x2
	metaSym                  = 0x4
	metaFunction             = 0x8
	metaAltSides             = 0x30
	metaShiftSides           = 0xc0
	metaLegacyCapsLock       = 0x100
	metaLegacyAltLock        = 0x200
	metaLegacySymLock        = 0x400
	metaSelecting            = 0x800
	metaCtrl                 = 0x1000
	metaCtrlSides            = 0x6000
	metaMeta                 = 0x10000
	metaMetaSides            = 0x60000
	metaCapsLock             = 0x100000
	metaNumLock              = 0x200000
	metaScrollLock           = 0x400000
	metaModifiers            = metaShift | metaAlt | metaSym | metaFunction | metaAltSides | metaShiftSides | metaCtrl | metaCtrlSides | metaMeta | metaMetaSides
	metaLocks                = metaCapsLock | metaNumLock | metaScrollLock
	metaInvalidModifiers     = metaLocks | metaLegacyCapsLock | metaLegacyAltLock | metaLegacySymLock | metaSelecting
	keyFlagCanceled          = 0x20
	keyFlagLongPress         = 0x80
	keyFlagTracking          = 0x200
	keyFlagStartTracking     = 0x40000000
	keyFlagCanceledLongPress = 0x100
	keySourceKeyboard        = 0x101
)

var directionalModifiers = [...]struct{ both, sides int32 }{
	{metaShift, metaShiftSides}, {metaAlt, metaAltSides}, {metaCtrl, metaCtrlSides}, {metaMeta, metaMetaSides},
}

type keyEventData struct {
	Action, KeyCode                           int32
	repeat, meta, device, scan, flags, source int32
	downTime, eventTime                       int64
	characters                                *vm.Object
}

func getKeyEvent(obj *vm.Object) *keyEventData {
	if obj != nil {
		event, _ := obj.Data.(*keyEventData)
		return event
	}
	return nil
}

func normalizedMeta(state int32) int32 {
	for _, modifier := range directionalModifiers {
		if state&modifier.sides != 0 {
			state |= modifier.both
		}
	}
	if state&metaLegacyCapsLock != 0 {
		state |= metaCapsLock
	}
	if state&metaLegacyAltLock != 0 {
		state |= metaAlt
	}
	if state&metaLegacySymLock != 0 {
		state |= metaSym
	}
	return state & (metaModifiers | metaLocks)
}

func hasKeyModifiers(v *vm.VM, state, requested int32) (vm.Val, *vm.Object) {
	badModifiers := func() (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid key modifier combination")
	}
	if requested&metaInvalidModifiers != 0 {
		return badModifiers()
	}
	state = normalizedMeta(state) & metaModifiers
	for _, modifier := range directionalModifiers {
		anySide := requested&modifier.both != 0
		specificSide := requested&modifier.sides != 0
		if anySide && specificSide {
			return badModifiers()
		}
		if anySide {
			state &^= modifier.sides
		} else if specificSide {
			state &^= modifier.both
		}
	}
	return vm.BoolVal(state == requested), nil
}

var keyCodesByName = func() map[string]int32 {
	names := make(map[string]int32, len(keyCodeNames))
	for code, name := range keyCodeNames {
		if name != "" {
			names[strings.TrimPrefix(name, "KEYCODE_")] = int32(code)
		}
	}
	return names
}()

func keyCodeByName(name string) int32 {
	if name != "" {
		first := name[0]
		if first >= '0' && first <= '9' || first == '+' || first == '-' {
			if code, err := strconv.ParseInt(name, 10, 32); err == nil {
				if code >= 0 && code < int64(len(keyCodeNames)) {
					return int32(code)
				}
				return 0
			}
		}
	}
	return keyCodesByName[strings.TrimPrefix(name, "KEYCODE_")]
}

func keyCodeName(code int32) string {
	if code >= 0 && code < int32(len(keyCodeNames)) && keyCodeNames[code] != "" {
		return keyCodeNames[code]
	}
	return strconv.FormatInt(int64(code), 10)
}

func combineDeadKey(accent, base rune) rune {
	if base == accent || base == ' ' {
		return accent
	}
	pairs := deadKeyCompositions[deadKeyMarks[accent]]
	for len(pairs) > 0 {
		pairBase, n := utf8.DecodeRuneInString(pairs)
		char, size := utf8.DecodeRuneInString(pairs[n:])
		if pairBase == base {
			return char
		}
		pairs = pairs[n+size:]
	}
	return 0
}

// Interpret printing keys using the standard US keyboard layout.
func keyUnicode(code, state int32) rune {
	meta := normalizedMeta(state)
	shift := meta&metaShift != 0
	if meta&(metaCtrl|metaAlt|metaMeta) != 0 {
		return 0
	}
	switch {
	case code >= 29 && code <= 54:
		if shift != (meta&metaCapsLock != 0) {
			return 'A' + code - 29
		}
		return 'a' + code - 29
	case code >= 7 && code <= 16:
		if shift {
			return rune(")!@#$%^&*("[code-7])
		}
		return '0' + code - 7
	case code >= 144 && code <= 153 && meta&metaNumLock != 0:
		return '0' + code - 144
	}
	switch code {
	case 17:
		return '*'
	case 18:
		return '#'
	case 61:
		return '\t'
	case 62:
		return ' '
	case 66, 160:
		return '\n'
	case 77:
		return '@'
	case 81:
		return '+'
	case 154:
		return '/'
	case 155:
		return '*'
	case 156:
		return '-'
	case 157:
		return '+'
	case 158:
		return '.'
	case 159:
		return ','
	case 161:
		return '='
	case 162:
		return '('
	case 163:
		return ')'
	}
	if pair := usKeyPunctuation[code]; pair != "" {
		if shift {
			return rune(pair[1])
		}
		return rune(pair[0])
	}
	return 0
}

var usKeyPunctuation = map[int32]string{
	55: ",<", 56: ".>", 68: "`~", 69: "-_", 70: "=+", 71: "[{", 72: "]}",
	73: "\\|", 74: ";:", 75: "'\"", 76: "/?",
}

func keyEventFields(args []vm.Val) keyEventData {
	event := keyEventData{
		downTime: args[0].Long(), eventTime: args[1].Long(), Action: args[2].Int(),
		KeyCode: args[3].Int(), repeat: args[4].Int(), device: -1,
	}
	if len(args) >= 6 {
		event.meta = args[5].Int()
	}
	if len(args) >= 8 {
		event.device, event.scan = args[6].Int(), args[7].Int()
	}
	if len(args) >= 9 {
		event.flags = args[8].Int()
	}
	if len(args) >= 10 {
		event.source = args[9].Int()
	}
	if len(args) == 11 {
		event.characters = args[10].Ref
	}
	return event
}

func (e *Env) registerKeyEvents() {
	v := e.VM
	v.RegisterHostClass("Landroid/view/InputEvent;", "Ljava/lang/Object;")
	v.RegisterHostClass(keyEventClass, "Landroid/view/InputEvent;")
	v.RegisterNative(keyEventClass, "<init>", "(II)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &keyEventData{Action: a[0].Int(), KeyCode: a[1].Int(), device: -1}
		return vm.NullVal(), nil
	})
	v.RegisterNative(keyEventClass, "<init>", "(JLjava/lang/String;II)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &keyEventData{Action: keyMultiple, downTime: a[0].Long(), eventTime: a[0].Long(),
			characters: a[1].Ref, device: a[2].Int(), flags: a[3].Int(), source: keySourceKeyboard}
		return vm.NullVal(), nil
	})
	for _, desc := range []string{"(JJIII)V", "(JJIIII)V", "(JJIIIIII)V", "(JJIIIIIII)V", "(JJIIIIIIII)V"} {
		v.RegisterNative(keyEventClass, "<init>", desc, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			event := keyEventFields(a)
			self.Data = &event
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(keyEventClass, "<init>", "("+keyEventClass+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		orig := getKeyEvent(a[0].Ref)
		if orig == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "original KeyEvent")
		}
		copy := *orig
		self.Data = &copy
		return vm.NullVal(), nil
	})
	for _, method := range []struct {
		name, desc string
		value      func(*keyEventData) vm.Val
	}{
		{"getAction", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.Action) }},
		{"getKeyCode", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.KeyCode) }},
		{"getRepeatCount", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.repeat) }},
		{"getMetaState", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.meta) }},
		{"getModifiers", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(normalizedMeta(ev.meta) & metaModifiers) }},
		{"getDeviceId", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.device) }},
		{"getScanCode", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.scan) }},
		{"getSource", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.source) }},
		{"getFlags", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(ev.flags) }},
		{"getDownTime", "()J", func(ev *keyEventData) vm.Val { return vm.LongVal(ev.downTime) }},
		{"getEventTime", "()J", func(ev *keyEventData) vm.Val { return vm.LongVal(ev.eventTime) }},
		{"getEventTimeNano", "()J", func(ev *keyEventData) vm.Val { return vm.LongVal(ev.eventTime * int64(time.Millisecond)) }},
		{"getCharacters", "()Ljava/lang/String;", func(ev *keyEventData) vm.Val { return vm.RefVal(ev.characters) }},
		{"getUnicodeChar", "()I", func(ev *keyEventData) vm.Val { return vm.IntVal(keyUnicode(ev.KeyCode, ev.meta)) }},
		{"getDisplayLabel", "()C", func(ev *keyEventData) vm.Val { return vm.IntVal(unicode.ToUpper(keyUnicode(ev.KeyCode, 0))) }},
		{"isPrintingKey", "()Z", func(ev *keyEventData) vm.Val {
			c := keyUnicode(ev.KeyCode, 0)
			return vm.BoolVal(unicode.IsGraphic(c) && !unicode.IsSpace(c))
		}},
		{"isDown", "()Z", func(ev *keyEventData) vm.Val { return vm.BoolVal(ev.Action == keyDown) }},
		{"isCanceled", "()Z", func(ev *keyEventData) vm.Val { return vm.BoolVal(ev.flags&keyFlagCanceled != 0) }},
		{"isLongPress", "()Z", func(ev *keyEventData) vm.Val { return vm.BoolVal(ev.flags&keyFlagLongPress != 0) }},
		{"isTracking", "()Z", func(ev *keyEventData) vm.Val { return vm.BoolVal(ev.flags&keyFlagTracking != 0) }},
		{"hasNoModifiers", "()Z", func(ev *keyEventData) vm.Val { return vm.BoolVal(normalizedMeta(ev.meta)&metaModifiers == 0) }},
	} {
		v.RegisterNative(keyEventClass, method.name, method.desc, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			event := getKeyEvent(self)
			if event == nil {
				return vm.NullVal(), nil
			}
			return method.value(event), nil
		})
	}
	for _, modifier := range []struct {
		name string
		bit  int32
	}{
		{"isShiftPressed", metaShift}, {"isAltPressed", metaAlt}, {"isCtrlPressed", metaCtrl}, {"isMetaPressed", metaMeta},
		{"isSymPressed", metaSym}, {"isFunctionPressed", metaFunction}, {"isCapsLockOn", metaCapsLock}, {"isNumLockOn", metaNumLock}, {"isScrollLockOn", metaScrollLock},
	} {
		v.RegisterNative(keyEventClass, modifier.name, "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			event := getKeyEvent(self)
			return vm.BoolVal(event != nil && event.meta&modifier.bit != 0), nil
		})
	}
	v.RegisterNative(keyEventClass, "getUnicodeChar", "(I)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ev := getKeyEvent(self)
		if ev == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(keyUnicode(ev.KeyCode, a[0].Int())), nil
	})
	v.RegisterNative(keyEventClass, "hasModifiers", "(I)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ev := getKeyEvent(self)
		if ev == nil {
			return vm.BoolVal(false), nil
		}
		return hasKeyModifiers(v, ev.meta, a[0].Int())
	})
	v.RegisterNative(keyEventClass, "getModifierMetaStateMask", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(metaModifiers), nil
	})
	v.RegisterNative(keyEventClass, "normalizeMetaState", "(I)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(normalizedMeta(a[0].Int())), nil
	})
	v.RegisterNative(keyEventClass, "metaStateHasNoModifiers", "(I)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(normalizedMeta(a[0].Int())&metaModifiers == 0), nil
	})
	v.RegisterNative(keyEventClass, "metaStateHasModifiers", "(II)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return hasKeyModifiers(v, a[0].Int(), a[1].Int())
	})
	v.RegisterNative(keyEventClass, "keyCodeFromString", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "key code name is null")
		}
		return vm.IntVal(keyCodeByName(v.GoString(a[0].Ref))), nil
	})
	v.RegisterNative(keyEventClass, "keyCodeToString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(keyCodeName(a[0].Int()))), nil
	})
	v.RegisterNative(keyEventClass, "actionToString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		action := a[0].Int()
		if action >= keyDown && action <= keyMultiple {
			return vm.RefVal(v.NewString([...]string{"ACTION_DOWN", "ACTION_UP", "ACTION_MULTIPLE"}[action])), nil
		}
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(action), 10))), nil
	})
	v.RegisterNative(keyEventClass, "getMaxKeyCode", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(keyCodeNames) - 1)), nil
	})
	v.RegisterNative(keyEventClass, "isModifierKey", "(I)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		switch a[0].Int() {
		case 57, 58, 59, 60, 63, 113, 114, 117, 118, 119:
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterHostClass("Landroid/view/KeyCharacterMap;", "Ljava/lang/Object;")
	for _, desc := range []string{keyEventClass, "Landroid/view/KeyCharacterMap;"} {
		v.RegisterNative(desc, "getDeadChar", "(II)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(combineDeadKey(a[0].Int(), a[1].Int())), nil
		})
	}
	e.registerKeyDispatchState()
}

type keyDispatcherState struct {
	target              *vm.Object
	keyCode             int32
	tracking, longPress bool
}

func (e *Env) registerKeyDispatchState() {
	v := e.VM
	const dispatcher = "Landroid/view/KeyEvent$DispatcherState;"
	const callback = "Landroid/view/KeyEvent$Callback;"
	stateOf := func(obj *vm.Object) *keyDispatcherState {
		if obj == nil {
			return nil
		}
		if state, ok := obj.Data.(*keyDispatcherState); ok {
			return state
		}
		state := &keyDispatcherState{}
		obj.Data = state
		return state
	}
	v.RegisterHostClass(dispatcher, "Ljava/lang/Object;")
	for _, sig := range []string{"()V", "(Ljava/lang/Object;)V"} {
		v.RegisterNative(dispatcher, "reset", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if state := stateOf(self); state != nil && (len(a) == 0 || a[0].Ref == state.target) {
				*state = keyDispatcherState{}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(keyEventClass, "startTracking", "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if event := getKeyEvent(self); event != nil {
			event.flags |= keyFlagStartTracking
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(keyEventClass, "dispatch", "("+callback+")Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return dispatchKeyCallback(v, a[0].Ref, self)
	})
	v.RegisterNative(keyEventClass, "dispatch", "("+callback+dispatcher+"Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		event, state := getKeyEvent(self), stateOf(a[1].Ref)
		if state == nil || event == nil {
			return dispatchKeyCallback(v, a[0].Ref, self)
		}
		switch event.Action {
		case keyDown:
			event.flags &^= keyFlagStartTracking
			handled, ex := dispatchKeyCallback(v, a[0].Ref, self)
			if ex != nil {
				return handled, ex
			}
			if event.repeat == 0 && handled.Bool() && event.flags&keyFlagStartTracking != 0 {
				*state = keyDispatcherState{keyCode: event.KeyCode, target: a[2].Ref, tracking: true}
			} else if event.flags&keyFlagLongPress != 0 && state.tracking && state.keyCode == event.KeyCode {
				longHandled, ex := v.CallVirtual(a[0].Ref, "onKeyLongPress", keyCallbackSignature, vm.IntVal(event.KeyCode), vm.RefVal(self))
				if longHandled.Bool() && ex == nil {
					state.longPress = true
					return longHandled, nil
				}
				if ex != nil {
					return vm.NullVal(), ex
				}
			}
			return handled, nil
		case keyUp:
			if state.tracking && state.keyCode == event.KeyCode {
				event.flags |= keyFlagTracking
				if state.longPress {
					event.flags |= keyFlagCanceled | keyFlagCanceledLongPress
				}
				*state = keyDispatcherState{}
			}
		}
		return dispatchKeyCallback(v, a[0].Ref, self)
	})
}
