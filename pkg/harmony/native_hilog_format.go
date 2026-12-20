package harmony

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const maxHiLogField = 256

type hiLogConversion struct {
	public    bool
	flags     string
	width     int
	precision int
	length    string
	verb      byte
}

func formatHiLog(format []byte, args *hiLogArgs) ([]byte, bool) {
	out := make([]byte, 0, min(len(format), maxHiLogMessage))
	for len(format) > 0 && len(out) < maxHiLogMessage {
		i := bytes.IndexByte(format, '%')
		if i < 0 {
			out = appendHiLog(out, format)
			break
		}
		out = appendHiLog(out, format[:i])
		format = format[i+1:]
		if len(format) > 0 && format[0] == '%' {
			out = appendHiLog(out, []byte{'%'})
			format = format[1:]
			continue
		}
		spec, rest, ok := parseHiLogConversion(format, args)
		if !ok {
			return nil, false
		}
		format = rest
		value, ok := args.next(strings.IndexByte("aAeEfFgG", spec.verb) >= 0)
		if !ok {
			return nil, false
		}
		if !spec.public {
			out = appendHiLog(out, []byte("<private>"))
			continue
		}
		out, ok = spec.append(out, args, value)
		if !ok {
			return nil, false
		}
	}
	return out, true
}

func appendHiLog(dst, data []byte) []byte {
	return append(dst, data[:min(len(data), maxHiLogMessage-len(dst))]...)
}

func parseHiLogConversion(format []byte, args *hiLogArgs) (hiLogConversion, []byte, bool) {
	spec := hiLogConversion{precision: -1}
	if rest, ok := bytes.CutPrefix(format, []byte("{public}")); ok {
		spec.public, format = true, rest
	} else if rest, ok := bytes.CutPrefix(format, []byte("{private}")); ok {
		format = rest
	}
	i := 0
	for i < len(format) && strings.IndexByte("-+ #0", format[i]) >= 0 {
		i++
	}
	spec.flags, format = string(format[:i]), format[i:]

	var ok bool
	spec.width, format, ok = hiLogField(format, args)
	if !ok {
		return spec, nil, false
	}
	if spec.width < 0 {
		spec.width = -spec.width
		if !strings.Contains(spec.flags, "-") {
			spec.flags += "-"
		}
	}
	if len(format) > 0 && format[0] == '.' {
		spec.precision, format, ok = hiLogField(format[1:], args)
		if !ok {
			return spec, nil, false
		}
	}
	if len(format) > 0 && strings.IndexByte("hljzt", format[0]) >= 0 {
		n := 1
		if len(format) > 1 && (format[0] == 'h' || format[0] == 'l') && format[1] == format[0] {
			n++
		}
		spec.length, format = string(format[:n]), format[n:]
	}
	if len(format) == 0 {
		return spec, nil, false
	}
	spec.verb = format[0]
	switch spec.verb {
	case 'd', 'i', 'u', 'x', 'X', 'o':
	case 'f', 'F', 'e', 'E', 'g', 'G', 'a', 'A':
		if spec.length != "" && spec.length != "l" {
			return spec, nil, false
		}
	case 's', 'c', 'p':
		if spec.length != "" {
			return spec, nil, false
		}
	default:
		// Positional arguments, %n and unknown conversions could change
		// which subsequent argument is public. Drop the entry in full.
		return spec, nil, false
	}
	return spec, format[1:], true
}

func hiLogField(format []byte, args *hiLogArgs) (int, []byte, bool) {
	if len(format) > 0 && format[0] == '*' {
		value, ok := args.next(false)
		return max(-maxHiLogField, min(int(int32(value)), maxHiLogField)), format[1:], ok
	}
	n, i := 0, 0
	for i < len(format) && format[i] >= '0' && format[i] <= '9' {
		n = min(maxHiLogField, n*10+int(format[i]-'0'))
		i++
	}
	return n, format[i:], true
}

func (s hiLogConversion) append(dst []byte, args *hiLogArgs, value uint64) ([]byte, bool) {
	verb := s.verb
	var v any
	switch verb {
	case 's', 'c':
		data := []byte{byte(value)}
		if verb == 's' {
			data = []byte("(null)")
			if value != 0 {
				limit := maxHiLogMessage - len(dst)
				if s.precision >= 0 {
					limit = min(limit, s.precision)
				}
				var ok bool
				data, ok = hiLogString(args.cpu.Mem, value, limit, false)
				if !ok {
					return dst, false
				}
			} else if s.precision >= 0 {
				data = data[:min(s.precision, len(data))]
			}
		}
		padding := max(0, s.width-len(data))
		left := strings.Contains(s.flags, "-")
		if !left {
			dst = appendHiLog(dst, []byte(strings.Repeat(" ", padding)))
		}
		dst = appendHiLog(dst, data)
		if left {
			dst = appendHiLog(dst, []byte(strings.Repeat(" ", padding)))
		}
		return dst, true
	case 'p':
		verb, v = 'x', value
		if !strings.Contains(s.flags, "#") {
			s.flags += "#"
		}
	case 'a', 'A', 'e', 'E', 'f', 'F', 'g', 'G':
		v = math.Float64frombits(value)
		if verb == 'a' {
			verb = 'x'
		} else if verb == 'A' {
			verb = 'X'
		}
		if s.precision < 0 && verb != 'x' && verb != 'X' {
			s.precision = 6
		}
	default:
		signed := verb == 'd' || verb == 'i'
		if verb == 'i' || verb == 'u' {
			verb = 'd'
		}
		v = logInteger(value, s.length, signed)
	}
	spec := append([]byte{'%'}, s.flags...)
	if s.width != 0 {
		spec = strconv.AppendInt(spec, int64(s.width), 10)
	}
	if s.precision >= 0 {
		spec = append(spec, '.')
		spec = strconv.AppendInt(spec, int64(s.precision), 10)
	}
	// Format one checked, clamped conversion at a time. fmt cannot
	// reinterpret guest input as a format string or expand unbounded fields.
	spec = append(spec, verb)
	return appendHiLog(dst, fmt.Appendf(nil, string(spec), v)), true
}

func logInteger(value uint64, length string, signed bool) any {
	switch length {
	case "hh":
		if signed {
			return int8(value)
		}
		return uint8(value)
	case "h":
		if signed {
			return int16(value)
		}
		return uint16(value)
	case "":
		if signed {
			return int32(value)
		}
		return uint32(value)
	default:
		if signed {
			return int64(value)
		}
		return value
	}
}
