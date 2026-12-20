package harmony

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

func arkStringLen(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func (ctx *pandaExecCtx) stringProperty(s, key string) pandaVal {
	switch key {
	case "length":
		return pandaVal{kind: pvInt, i: int64(arkStringLen(s))}
	case "toLowerCase", "toUpperCase", "trim", "includes", "indexOf", "startsWith", "endsWith", "slice", "substring", "charAt", "charCodeAt", "toString":
		return pandaVal{kind: pvBuiltin, s: key}
	}
	if i, err := strconv.Atoi(key); err == nil && i >= 0 && strconv.Itoa(i) == key {
		return ctx.stringCall(s, "index", []pandaVal{{kind: pvInt, i: int64(i)}})
	}
	return pandaVal{}
}

func (ctx *pandaExecCtx) stringCall(s, method string, args []pandaVal) pandaVal {
	str := func(v string) pandaVal { return pandaVal{kind: pvStr, s: v} }
	switch method {
	case "toString":
		return str(s)
	case "toLowerCase":
		return str(strings.ToLower(s))
	case "toUpperCase":
		return str(strings.ToUpper(s))
	case "trim":
		return str(strings.Trim(s, "\u0009\n\v\f\r \u00a0\ufeff\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"))
	case "includes", "startsWith", "endsWith", "indexOf":
		if len(args) > 1 || len(args) > 0 && args[0].kind > pvStr {
			ctx.unsupported = "unsupported String." + method + " arguments"
			return pandaVal{}
		}
		needle := "undefined"
		if len(args) > 0 && args[0].kind != pvUndef {
			needle = args[0].asString()
		}
		switch method {
		case "includes":
			return pandaBool(strings.Contains(s, needle))
		case "startsWith":
			return pandaBool(strings.HasPrefix(s, needle))
		case "endsWith":
			return pandaBool(strings.HasSuffix(s, needle))
		default:
			i := strings.Index(s, needle)
			if i >= 0 {
				i = arkStringLen(s[:i])
			}
			return pandaVal{kind: pvInt, i: int64(i)}
		}
	}
	// ArkTS indexes UTF-16 code units. Do not silently replace a lone
	// surrogate when a requested slice cannot be represented as UTF-8.
	units := utf16.Encode([]rune(s))
	n := len(units)
	pos := func(k, def int) int {
		if len(args) <= k || args[k].kind == pvUndef {
			return def
		}
		f, _ := args[k].asNumber()
		if math.IsNaN(f) {
			return 0
		}
		return int(max(float64(-n-1), min(float64(n), f)))
	}
	a, b := pos(0, 0), pos(1, n)
	switch method {
	case "slice":
		if a < 0 {
			a = max(n+a, 0)
		}
		if b < 0 {
			b = max(n+b, 0)
		}
		b = max(a, b)
	case "substring":
		a, b = max(0, a), max(0, b)
		if a > b {
			a, b = b, a
		}
	case "charAt", "charCodeAt", "index":
		if a < 0 || a >= n {
			if method == "charCodeAt" {
				return pandaFloat(math.NaN())
			}
			if method == "index" {
				return pandaVal{}
			}
			return str("")
		}
		if method == "charCodeAt" {
			return pandaVal{kind: pvInt, i: int64(units[a])}
		}
		b = a + 1
	default:
		ctx.unsupported = "unsupported String." + method
		return pandaVal{}
	}
	if a < b && (units[a] >= 0xdc00 && units[a] <= 0xdfff || units[b-1] >= 0xd800 && units[b-1] <= 0xdbff) {
		ctx.unsupported = "unpaired UTF-16 surrogate"
		return pandaVal{}
	}
	return str(string(utf16.Decode(units[a:b])))
}
