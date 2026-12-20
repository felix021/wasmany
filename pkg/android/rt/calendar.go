package rt

import (
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Common SimpleDateFormat fields, expanded separately to preserve quoted literals.
var dateLayouts = map[string]string{
	"yyyy": "2006", "y": "2006", "yy": "06", "M": "1", "MM": "01", "MMM": "Jan", "MMMM": "January",
	"d": "2", "dd": "02", "EEE": "Mon", "EEEE": "Monday", "H": "15", "HH": "15", "h": "3", "hh": "03",
	"m": "4", "mm": "04", "s": "5", "ss": "05", "a": "PM", "Z": "-0700", "z": "MST",
}

func formatDate(t time.Time, pattern string) string {
	var out strings.Builder
	quoted := false
	for i := 0; i < len(pattern); {
		c := pattern[i]
		if c == '\'' {
			i++
			if i < len(pattern) && pattern[i] == '\'' {
				out.WriteByte(c)
				i++
			} else {
				quoted = !quoted
			}
			continue
		}
		if quoted {
			out.WriteByte(c)
			i++
			continue
		}
		j := i + 1
		for j < len(pattern) && pattern[j] == c {
			j++
		}
		key := pattern[i:j]
		if layout, ok := dateLayouts[key]; ok {
			s := t.Format(layout)
			if key == "H" && s[0] == '0' {
				s = s[1:]
			}
			out.WriteString(s)
		} else if key == "SSS" {
			out.WriteString(t.Format(".000")[1:])
		} else {
			out.WriteString(key)
		}
		i = j
	}
	return out.String()
}

func registerDateFormats(v *vm.VM) {
	const simple = "Ljava/text/SimpleDateFormat;"
	v.RegisterHostClass("Ljava/text/DateFormat;", "Ljava/lang/Object;")
	v.RegisterHostClass(simple, "Ljava/text/DateFormat;")
	for name, pattern := range map[string]string{"getDateFormat": "M/d/yy", "getLongDateFormat": "MMMM d, yyyy", "getMediumDateFormat": "MMM d, yyyy", "getTimeFormat": "h:mm a"} {
		v.RegisterNative("Landroid/text/format/DateFormat;", name, "(Landroid/content/Context;)Ljava/text/DateFormat;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObjectWithData(simple, pattern)), nil
		})
	}
	v.RegisterNative(simple, "<init>", "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.Data = "M/d/yy, h:mm a"
		if len(a) > 0 && a[0].Ref != nil {
			s.Data = v.GoString(a[0].Ref)
		}
		return vm.NullVal(), nil
	})
	for _, name := range []string{"toPattern", "toLocalizedPattern"} {
		v.RegisterNative(simple, name, "()Ljava/lang/String;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			p, _ := s.Data.(string)
			return vm.RefVal(v.NewString(p)), nil
		})
	}
	for _, desc := range []string{"(Ljava/util/Date;)Ljava/lang/String;", "(Ljava/lang/Object;)Ljava/lang/String;"} {
		v.RegisterNative(simple, "format", desc, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "date")
			}
			ms, _ := a[0].Ref.Data.(int64)
			p, _ := s.Data.(string)
			return vm.RefVal(v.NewString(formatDate(time.UnixMilli(ms), p))), nil
		})
	}
}

func registerWeekFields(v *vm.VM) {
	const fields = "Ljava/time/temporal/WeekFields;"
	const day = "Ljava/time/DayOfWeek;"
	var days [7]*vm.Object
	v.RegisterHostClass(day, "Ljava/lang/Enum;")
	for i, name := range []string{"MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"} {
		d := v.NewObject(day)
		d.SetField("ordinal", vm.IntVal(int32(i)))
		d.SetField("name", vm.RefVal(v.NewString(name)))
		days[i] = d
		v.RegisterStaticField(day, name, day, vm.RefVal(d))
	}
	v.RegisterNative(day, "getValue", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(s.GetField("ordinal").Int() + 1), nil
	})
	v.RegisterNative(fields, "of", "(Ljava/util/Locale;)Ljava/time/temporal/WeekFields;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject(fields)
		first := days[0]
		if a[0].Ref != nil {
			switch v.GoString(a[0].Ref.GetField("_country").Ref) {
			case "US", "CA", "JP", "BR", "IN":
				first = days[6]
			}
		}
		o.SetField("_first", vm.RefVal(first))
		return vm.RefVal(o), nil
	})
	v.RegisterNative(fields, "getFirstDayOfWeek", "()Ljava/time/DayOfWeek;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return s.GetField("_first"), nil })
}
