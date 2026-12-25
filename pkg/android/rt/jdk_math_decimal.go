package rt

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	maxTenPow        = 10000
	maxBigIntPowBits = 1 << 20
	maxPlainZeroPad  = 100000
)

type bigDecData struct {
	unscaled *big.Int
	scale    int32
}

type countDownLatchState struct {
	mu    sync.Mutex
	count int64
	done  chan struct{}
}

func cloneBigInt(x *big.Int) *big.Int {
	if x == nil {
		return big.NewInt(0)
	}
	return new(big.Int).Set(x)
}

func checkScaleInt64(sc int64) (int32, bool) {
	if sc < math.MinInt32 || sc > math.MaxInt32 {
		return 0, false
	}
	return int32(sc), true
}

func bigTenPowChecked(n int64) (*big.Int, bool) {
	if n < 0 || n > maxTenPow {
		return nil, false
	}
	if n == 0 {
		return big.NewInt(1), true
	}
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(n), nil), true
}

func parseBigDecString(s string) (*bigDecData, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty BigDecimal")
	}
	var exp int64
	if eIdx := strings.IndexAny(s, "eE"); eIdx >= 0 {
		expStr := strings.TrimPrefix(s[eIdx+1:], "+")
		pv, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil {
			return nil, err
		}
		exp = pv
		s = s[:eIdx]
	}
	neg := false
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	var fracLen int64
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		frac := s[dot+1:]
		if strings.ContainsRune(frac, '.') {
			return nil, fmt.Errorf("multiple decimal points")
		}
		fracLen = int64(len(frac))
		s = s[:dot] + frac
	}
	if s == "" {
		return nil, fmt.Errorf("missing digits")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return nil, fmt.Errorf("invalid digits")
		}
	}
	bi, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("invalid digits")
	}
	if neg && bi.Sign() != 0 {
		bi.Neg(bi)
	}
	if (exp > 0 && fracLen < math.MinInt64+exp) || (exp < 0 && fracLen > math.MaxInt64+exp) {
		return nil, fmt.Errorf("scale overflow")
	}
	sc, okSc := checkScaleInt64(fracLen - exp)
	if !okSc {
		return nil, fmt.Errorf("scale out of int32 range")
	}
	return &bigDecData{unscaled: bi, scale: sc}, nil
}

func getBigDec(o *vm.Object) *bigDecData {
	if o == nil {
		return &bigDecData{unscaled: big.NewInt(0), scale: 0}
	}
	if d, ok := o.Data.(*bigDecData); ok && d != nil && d.unscaled != nil {
		return d
	}
	return &bigDecData{unscaled: big.NewInt(0), scale: 0}
}

func requireBigDec(v *vm.VM, o *vm.Object) (*bigDecData, *vm.Object) {
	if o == nil {
		return nil, v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal operand is null")
	}
	return getBigDec(o), nil
}

func newBigDecObj(v *vm.VM, unscaled *big.Int, scale int32) *vm.Object {
	return v.NewObjectWithData("Ljava/math/BigDecimal;", &bigDecData{
		unscaled: cloneBigInt(unscaled),
		scale:    scale,
	})
}

func alignBigDecScaleChecked(v *vm.VM, a, b *bigDecData) (*big.Int, *big.Int, int32, *vm.Object) {
	if a.scale == b.scale {
		return cloneBigInt(a.unscaled), cloneBigInt(b.unscaled), a.scale, nil
	}
	if a.scale > b.scale {
		diff := int64(a.scale) - int64(b.scale)
		if b.unscaled.Sign() == 0 {
			return cloneBigInt(a.unscaled), big.NewInt(0), a.scale, nil
		}
		p, ok := bigTenPowChecked(diff)
		if !ok {
			return nil, nil, 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale difference exceeds supported precision")
		}
		bu := new(big.Int).Mul(b.unscaled, p)
		return cloneBigInt(a.unscaled), bu, a.scale, nil
	}
	diff := int64(b.scale) - int64(a.scale)
	if a.unscaled.Sign() == 0 {
		return big.NewInt(0), cloneBigInt(b.unscaled), b.scale, nil
	}
	p, ok := bigTenPowChecked(diff)
	if !ok {
		return nil, nil, 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale difference exceeds supported precision")
	}
	au := new(big.Int).Mul(a.unscaled, p)
	return au, cloneBigInt(b.unscaled), b.scale, nil
}

// compareBigDec compares two BigDecimals of arbitrary int32 scale in O(digits) without allocating 10^diff.
func compareBigDec(a, b *bigDecData) int32 {
	sa, sb := a.unscaled.Sign(), b.unscaled.Sign()
	if sa != sb {
		if sa < sb {
			return -1
		}
		return 1
	}
	if sa == 0 {
		return 0
	}
	absA := new(big.Int).Abs(a.unscaled).String()
	absB := new(big.Int).Abs(b.unscaled).String()
	// Normalized scientific representation: 0.<sig> * 10^exp where exp = len(abs) - scale.
	expA := int64(len(absA)) - int64(a.scale)
	expB := int64(len(absB)) - int64(b.scale)
	var magCmp int32
	if expA != expB {
		if expA < expB {
			magCmp = -1
		} else {
			magCmp = 1
		}
	} else {
		sigA := strings.TrimRight(absA, "0")
		sigB := strings.TrimRight(absB, "0")
		if sigA < sigB {
			magCmp = -1
		} else if sigA > sigB {
			magCmp = 1
		}
	}
	if sa < 0 {
		return -magCmp
	}
	return magCmp
}

// roundQuotient divides num by den (den > 0) applying Java BigDecimal rounding mode (0..7).
func roundQuotient(num, den *big.Int, mode int32) (*big.Int, bool) {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if r.Sign() == 0 {
		return q, true
	}
	if mode == 7 { // ROUND_UNNECESSARY
		return nil, false
	}
	sign := num.Sign()
	if sign == 0 {
		sign = 1
	}
	absR := new(big.Int).Abs(r)
	twiceR := new(big.Int).Lsh(absR, 1)
	cmpHalf := twiceR.Cmp(den)

	inc := false
	switch mode {
	case 0: // ROUND_UP (away from zero)
		inc = true
	case 1: // ROUND_DOWN (towards zero)
		inc = false
	case 2: // ROUND_CEILING (towards +infinity)
		inc = sign > 0
	case 3: // ROUND_FLOOR (towards -infinity)
		inc = sign < 0
	case 4: // ROUND_HALF_UP
		inc = cmpHalf >= 0
	case 5: // ROUND_HALF_DOWN
		inc = cmpHalf > 0
	default: // 6 = ROUND_HALF_EVEN
		if cmpHalf > 0 {
			inc = true
		} else if cmpHalf == 0 {
			inc = q.Bit(0) == 1
		}
	}
	if inc {
		if sign > 0 {
			q.Add(q, big.NewInt(1))
		} else {
			q.Sub(q, big.NewInt(1))
		}
	}
	return q, true
}

func setBigDecScaleChecked(v *vm.VM, d *bigDecData, newScale, mode int32) (*bigDecData, *vm.Object) {
	if mode < 0 || mode > 7 {
		return nil, v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid rounding mode")
	}
	if newScale == d.scale {
		return &bigDecData{unscaled: cloneBigInt(d.unscaled), scale: d.scale}, nil
	}
	if newScale > d.scale {
		diff := int64(newScale) - int64(d.scale)
		p, ok := bigTenPowChecked(diff)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale shift exceeds supported range")
		}
		u := new(big.Int).Mul(d.unscaled, p)
		return &bigDecData{unscaled: u, scale: newScale}, nil
	}
	diff := int64(d.scale) - int64(newScale)
	if d.unscaled.Sign() == 0 && diff <= maxTenPow {
		return &bigDecData{unscaled: big.NewInt(0), scale: newScale}, nil
	}
	p, ok := bigTenPowChecked(diff)
	if !ok {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale shift exceeds supported range")
	}
	q, rok := roundQuotient(d.unscaled, p, mode)
	if !rok {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
	}
	return &bigDecData{unscaled: q, scale: newScale}, nil
}

func extractMathContext(v *vm.VM, mcObj *vm.Object) (int32, int32, *vm.Object) {
	if mcObj == nil {
		return 0, 0, v.NewThrowable("Ljava/lang/NullPointerException;", "MathContext is null")
	}
	prec := mcObj.GetField("precision").Int()
	if prec < 0 {
		return 0, 0, v.NewThrowable("Ljava/lang/IllegalArgumentException;", "MathContext precision < 0")
	}
	rmObj := mcObj.GetField("roundingMode").Ref
	if rmObj == nil {
		return 0, 0, v.NewThrowable("Ljava/lang/NullPointerException;", "RoundingMode is null")
	}
	mode := rmObj.GetField("ordinal").Int()
	if mode < 0 || mode > 7 {
		return 0, 0, v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid RoundingMode")
	}
	return prec, mode, nil
}

// applyMathContext rounds d to prec significant digits using mode (prec == 0 means UNLIMITED).
func applyMathContext(v *vm.VM, d *bigDecData, prec, mode int32) (*bigDecData, *vm.Object) {
	if prec == 0 || d.unscaled.Sign() == 0 {
		return &bigDecData{unscaled: cloneBigInt(d.unscaled), scale: d.scale}, nil
	}
	absStr := new(big.Int).Abs(d.unscaled).String()
	curPrec := int32(len(absStr))
	if curPrec <= prec {
		return &bigDecData{unscaled: cloneBigInt(d.unscaled), scale: d.scale}, nil
	}
	drop := int64(curPrec) - int64(prec)
	newSc, okSc := checkScaleInt64(int64(d.scale) - drop)
	if !okSc {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
	}
	tenDrop, okP := bigTenPowChecked(drop)
	if !okP {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Precision drop exceeds supported range")
	}
	q, rok := roundQuotient(d.unscaled, tenDrop, mode)
	if !rok {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
	}
	if int32(len(new(big.Int).Abs(q).String())) > prec {
		q.Quo(q, big.NewInt(10))
		sc2, okSc2 := checkScaleInt64(int64(newSc) - 1)
		if !okSc2 {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		newSc = sc2
	}
	return &bigDecData{unscaled: q, scale: newSc}, nil
}

func divideExactBigDec(v *vm.VM, a, b *bigDecData) (*bigDecData, *vm.Object) {
	if b.unscaled.Sign() == 0 {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division by zero")
	}
	pref64 := int64(a.scale) - int64(b.scale)
	prefSc, okSc := checkScaleInt64(pref64)
	if !okSc {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
	}
	if a.unscaled.Sign() == 0 {
		return &bigDecData{unscaled: big.NewInt(0), scale: prefSc}, nil
	}
	num := cloneBigInt(a.unscaled)
	den := cloneBigInt(b.unscaled)
	if den.Sign() < 0 {
		num.Neg(num)
		den.Neg(den)
	}
	ten := big.NewInt(10)
	for extra := int64(0); extra <= 64; extra++ {
		sc, okE := checkScaleInt64(pref64 + extra)
		if !okE {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		q, r := new(big.Int).QuoRem(num, den, new(big.Int))
		if r.Sign() == 0 {
			return &bigDecData{unscaled: q, scale: sc}, nil
		}
		num.Mul(num, ten)
	}
	return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Non-terminating decimal expansion; no exact representable decimal result")
}

func divideWithMathContext(v *vm.VM, a, b *bigDecData, prec, mode int32) (*bigDecData, *vm.Object) {
	if b.unscaled.Sign() == 0 {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division by zero")
	}
	if prec == 0 {
		return divideExactBigDec(v, a, b)
	}
	prefScale := int64(a.scale) - int64(b.scale)
	if a.unscaled.Sign() == 0 {
		sc, okSc := checkScaleInt64(prefScale)
		if !okSc {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		return &bigDecData{unscaled: big.NewInt(0), scale: sc}, nil
	}
	num := cloneBigInt(a.unscaled)
	den := cloneBigInt(b.unscaled)
	if den.Sign() < 0 {
		num.Neg(num)
		den.Neg(den)
	}
	absNum := new(big.Int).Abs(num)
	pa := int64(len(absNum.String()))
	pb := int64(len(den.String()))
	var cmpNorm int
	if pb >= pa {
		p, ok := bigTenPowChecked(pb - pa)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division precision shift overflow")
		}
		cmpNorm = new(big.Int).Mul(absNum, p).Cmp(den)
	} else {
		p, ok := bigTenPowChecked(pa - pb)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division precision shift overflow")
		}
		cmpNorm = absNum.Cmp(new(big.Int).Mul(den, p))
	}
	var k int64
	if cmpNorm >= 0 {
		k = int64(prec-1) + pb - pa
	} else {
		k = int64(prec) + pb - pa
	}
	targetSc, okSc := checkScaleInt64(prefScale + k)
	if !okSc {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
	}
	if k > 0 {
		p, ok := bigTenPowChecked(k)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division scale shift overflow")
		}
		num.Mul(num, p)
	} else if k < 0 {
		p, ok := bigTenPowChecked(-k)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division scale shift overflow")
		}
		den.Mul(den, p)
	}
	_, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	isExact := rem.Sign() == 0
	q, rok := roundQuotient(num, den, mode)
	if !rok {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
	}
	if int32(len(new(big.Int).Abs(q).String())) > prec {
		q.Quo(q, big.NewInt(10))
		sc2, okSc2 := checkScaleInt64(int64(targetSc) - 1)
		if !okSc2 {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		targetSc = sc2
	}
	if isExact && q.Sign() != 0 {
		ten := big.NewInt(10)
		q10, r10 := new(big.Int), new(big.Int)
		for int64(targetSc) > prefScale && targetSc > math.MinInt32 {
			q10.QuoRem(q, ten, r10)
			if r10.Sign() != 0 {
				break
			}
			q.Set(q10)
			targetSc--
		}
	}
	return &bigDecData{unscaled: q, scale: targetSc}, nil
}

func divideToScaleBigDec(v *vm.VM, a, b *bigDecData, targetScale, mode int32) (*bigDecData, *vm.Object) {
	if b.unscaled.Sign() == 0 {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division by zero")
	}
	if mode < 0 || mode > 7 {
		return nil, v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid rounding mode")
	}
	num := cloneBigInt(a.unscaled)
	den := cloneBigInt(b.unscaled)
	if den.Sign() < 0 {
		num.Neg(num)
		den.Neg(den)
	}
	shift := int64(targetScale) - (int64(a.scale) - int64(b.scale))
	if shift > 0 {
		p, ok := bigTenPowChecked(shift)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division scale shift overflow")
		}
		num.Mul(num, p)
	} else if shift < 0 {
		p, ok := bigTenPowChecked(-shift)
		if !ok {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division scale shift overflow")
		}
		den.Mul(den, p)
	}
	q, rok := roundQuotient(num, den, mode)
	if !rok {
		return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
	}
	return &bigDecData{unscaled: q, scale: targetScale}, nil
}

func formatBigDecPlainChecked(d *bigDecData) (string, bool) {
	neg := d.unscaled.Sign() < 0
	absStr := new(big.Int).Abs(d.unscaled).String()
	if d.scale == 0 {
		if neg {
			return "-" + absStr, true
		}
		return absStr, true
	}
	if d.scale < 0 {
		if absStr == "0" {
			return "0", true
		}
		negScale := -int64(d.scale)
		if negScale > maxPlainZeroPad {
			return "", false
		}
		zeros := strings.Repeat("0", int(negScale))
		if neg {
			return "-" + absStr + zeros, true
		}
		return absStr + zeros, true
	}
	sc := int64(d.scale)
	var body string
	if int64(len(absStr)) > sc {
		cut := len(absStr) - int(sc)
		body = absStr[:cut] + "." + absStr[cut:]
	} else {
		pad := sc - int64(len(absStr))
		if pad > maxPlainZeroPad {
			return "", false
		}
		body = "0." + strings.Repeat("0", int(pad)) + absStr
	}
	if neg {
		return "-" + body, true
	}
	return body, true
}

func formatBigDecCanonical(d *bigDecData) string {
	neg := d.unscaled.Sign() < 0
	absStr := new(big.Int).Abs(d.unscaled).String()
	adjExp := -int64(d.scale) + int64(len(absStr)-1)
	if d.scale >= 0 && adjExp >= -6 {
		if plain, ok := formatBigDecPlainChecked(d); ok {
			return plain
		}
	}
	var sb strings.Builder
	if neg {
		sb.WriteByte('-')
	}
	sb.WriteByte(absStr[0])
	if len(absStr) > 1 {
		sb.WriteByte('.')
		sb.WriteString(absStr[1:])
	}
	sb.WriteByte('E')
	if adjExp >= 0 {
		sb.WriteByte('+')
	}
	sb.WriteString(strconv.FormatInt(adjExp, 10))
	return sb.String()
}

func (e *Env) registerJavaMathDecimalAndExtras() {
	v := e.VM

	// Extra BigInteger constant & Number methods
	v.RegisterStaticField("Ljava/math/BigInteger;", "TWO", "Ljava/math/BigInteger;", vm.RefVal(newBigIntObj(v, big.NewInt(2))))
	v.RegisterNative("Ljava/math/BigInteger;", "doubleValue", "()D", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		f, _ := new(big.Float).SetInt(bigIntOf(self)).Float64()
		return vm.DoubleVal(f), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "floatValue", "()F", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		f, _ := new(big.Float).SetInt(bigIntOf(self)).Float32()
		return vm.FloatVal(f), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "pow", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		exp := args[0].Int()
		if exp < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Negative exponent")
		}
		if exp == 0 {
			return vm.RefVal(newBigIntObj(v, big.NewInt(1))), nil
		}
		bi := bigIntOf(self)
		if bi.Sign() == 0 {
			return vm.RefVal(newBigIntObj(v, big.NewInt(0))), nil
		}
		if bi.Cmp(big.NewInt(1)) == 0 {
			return vm.RefVal(newBigIntObj(v, big.NewInt(1))), nil
		}
		if bi.Cmp(big.NewInt(-1)) == 0 {
			if exp%2 == 0 {
				return vm.RefVal(newBigIntObj(v, big.NewInt(1))), nil
			}
			return vm.RefVal(newBigIntObj(v, big.NewInt(-1))), nil
		}
		bitLen := int64(bi.BitLen())
		if int64(exp) > maxBigIntPowBits || (bitLen-1)*int64(exp) > maxBigIntPowBits {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "BigInteger pow would overflow supported bit range")
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).Exp(bi, big.NewInt(int64(exp)), nil))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "gcd", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigInteger.gcd(null)")
		}
		a := new(big.Int).Abs(bigIntOf(self))
		b := new(big.Int).Abs(bigIntOf(args[0].Ref))
		if a.Sign() == 0 {
			return vm.RefVal(newBigIntObj(v, b)), nil
		}
		if b.Sign() == 0 {
			return vm.RefVal(newBigIntObj(v, a)), nil
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).GCD(nil, nil, a, b))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "min", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigInteger.min(null)")
		}
		if bigIntOf(self).Cmp(bigIntOf(args[0].Ref)) <= 0 {
			return vm.RefVal(self), nil
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "max", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigInteger.max(null)")
		}
		if bigIntOf(self).Cmp(bigIntOf(args[0].Ref)) >= 0 {
			return vm.RefVal(self), nil
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "hashCode", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		bi := bigIntOf(self)
		var h uint32
		for _, w := range bi.Bits() {
			h = 31*h + uint32(w)
		}
		return vm.IntVal(int32(h) * int32(bi.Sign())), nil
	})

	// java.math.RoundingMode enum
	v.RegisterHostClass("Ljava/math/RoundingMode;", "Ljava/lang/Enum;")
	rmNames := []string{"UP", "DOWN", "CEILING", "FLOOR", "HALF_UP", "HALF_DOWN", "HALF_EVEN", "UNNECESSARY"}
	rmObjs := make([]*vm.Object, len(rmNames))
	for i, nm := range rmNames {
		o := v.NewObject("Ljava/math/RoundingMode;")
		o.SetField("name", vm.RefVal(v.NewString(nm)))
		o.SetField("ordinal", vm.IntVal(int32(i)))
		rmObjs[i] = o
		v.RegisterStaticField("Ljava/math/RoundingMode;", nm, "Ljava/math/RoundingMode;", vm.RefVal(o))
	}
	v.RegisterNative("Ljava/math/RoundingMode;", "values", "()[Ljava/math/RoundingMode;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/math/RoundingMode;", len(rmObjs))
		copy(arr.Refs(), rmObjs)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/math/RoundingMode;", "valueOf", "(Ljava/lang/String;)Ljava/math/RoundingMode;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "RoundingMode.valueOf(null)")
		}
		nm := v.GoString(args[0].Ref)
		for i, cand := range rmNames {
			if cand == nm {
				return vm.RefVal(rmObjs[i]), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Unknown RoundingMode: "+nm)
	})
	v.RegisterNative("Ljava/math/RoundingMode;", "valueOf", "(I)Ljava/math/RoundingMode;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(rmObjs) {
			return vm.RefVal(rmObjs[idx]), nil
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid rounding mode")
	})

	// java.math.MathContext
	v.RegisterHostClass("Ljava/math/MathContext;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	newMC := func(prec int32, rm *vm.Object) *vm.Object {
		mc := v.NewObject("Ljava/math/MathContext;")
		mc.SetField("precision", vm.IntVal(prec))
		mc.SetField("roundingMode", vm.RefVal(rm))
		return mc
	}
	v.RegisterStaticField("Ljava/math/MathContext;", "UNLIMITED", "Ljava/math/MathContext;", vm.RefVal(newMC(0, rmObjs[4])))
	v.RegisterStaticField("Ljava/math/MathContext;", "DECIMAL32", "Ljava/math/MathContext;", vm.RefVal(newMC(7, rmObjs[6])))
	v.RegisterStaticField("Ljava/math/MathContext;", "DECIMAL64", "Ljava/math/MathContext;", vm.RefVal(newMC(16, rmObjs[6])))
	v.RegisterStaticField("Ljava/math/MathContext;", "DECIMAL128", "Ljava/math/MathContext;", vm.RefVal(newMC(34, rmObjs[6])))
	v.RegisterNative("Ljava/math/MathContext;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Digits < 0")
		}
		self.SetField("precision", args[0])
		self.SetField("roundingMode", vm.RefVal(rmObjs[4]))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/MathContext;", "<init>", "(ILjava/math/RoundingMode;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Digits < 0")
		}
		if args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null RoundingMode")
		}
		self.SetField("precision", args[0])
		self.SetField("roundingMode", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/MathContext;", "getPrecision", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("precision"), nil
	})
	v.RegisterNative("Ljava/math/MathContext;", "getRoundingMode", "()Ljava/math/RoundingMode;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if rm := self.GetField("roundingMode").Ref; rm != nil {
			return vm.RefVal(rm), nil
		}
		return vm.RefVal(rmObjs[6]), nil
	})

	// java.math.BigDecimal
	v.RegisterHostClass("Ljava/math/BigDecimal;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	bdZero := newBigDecObj(v, big.NewInt(0), 0)
	bdOne := newBigDecObj(v, big.NewInt(1), 0)
	bdTen := newBigDecObj(v, big.NewInt(10), 0)
	v.RegisterStaticField("Ljava/math/BigDecimal;", "ZERO", "Ljava/math/BigDecimal;", vm.RefVal(bdZero))
	v.RegisterStaticField("Ljava/math/BigDecimal;", "ONE", "Ljava/math/BigDecimal;", vm.RefVal(bdOne))
	v.RegisterStaticField("Ljava/math/BigDecimal;", "TEN", "Ljava/math/BigDecimal;", vm.RefVal(bdTen))
	for i, nm := range []string{"ROUND_UP", "ROUND_DOWN", "ROUND_CEILING", "ROUND_FLOOR", "ROUND_HALF_UP", "ROUND_HALF_DOWN", "ROUND_HALF_EVEN", "ROUND_UNNECESSARY"} {
		v.RegisterStaticField("Ljava/math/BigDecimal;", nm, "I", vm.IntVal(int32(i)))
	}

	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &bigDecData{unscaled: big.NewInt(int64(args[0].Int())), scale: 0}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(ILjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := applyMathContext(v, &bigDecData{unscaled: big.NewInt(int64(args[0].Int())), scale: 0}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &bigDecData{unscaled: big.NewInt(args[0].Long()), scale: 0}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(JLjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := applyMathContext(v, &bigDecData{unscaled: big.NewInt(args[0].Long()), scale: 0}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	parseDoubleExact := func(v *vm.VM, fv float64) (*bigDecData, *vm.Object) {
		if math.IsNaN(fv) || math.IsInf(fv, 0) {
			return nil, v.NewThrowable("Ljava/lang/NumberFormatException;", "Infinite or NaN")
		}
		d, err := parseBigDecString(strconv.FormatFloat(fv, 'g', 17, 64))
		if err != nil {
			d = &bigDecData{unscaled: big.NewInt(0), scale: 0}
		}
		return d, nil
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d, exc := parseDoubleExact(v, args[0].Double())
		if exc != nil {
			return vm.NullVal(), exc
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(DLjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := parseDoubleExact(v, args[0].Double())
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		d, exc3 := applyMathContext(v, d, prec, mode)
		if exc3 != nil {
			return vm.NullVal(), exc3
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(String)")
		}
		d, err := parseBigDecString(v.GoString(args[0].Ref))
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/lang/String;Ljava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(String)")
		}
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, err := parseBigDecString(v.GoString(args[0].Ref))
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		d, exc2 := applyMathContext(v, d, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/math/BigInteger;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(BigInteger)")
		}
		self.Data = &bigDecData{unscaled: cloneBigInt(bigIntOf(args[0].Ref)), scale: 0}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/math/BigInteger;Ljava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(BigInteger)")
		}
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := applyMathContext(v, &bigDecData{unscaled: cloneBigInt(bigIntOf(args[0].Ref)), scale: 0}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/math/BigInteger;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(BigInteger, int)")
		}
		self.Data = &bigDecData{unscaled: cloneBigInt(bigIntOf(args[0].Ref)), scale: args[1].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "(Ljava/math/BigInteger;ILjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(BigInteger, int, MathContext)")
		}
		prec, mode, exc := extractMathContext(v, args[2].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := applyMathContext(v, &bigDecData{unscaled: cloneBigInt(bigIntOf(args[0].Ref)), scale: args[1].Int()}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	parseCharArr := func(v *vm.VM, arrObj *vm.Object, off, ln int, hasSlice bool) (*bigDecData, *vm.Object) {
		if arrObj == nil {
			return nil, v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal(char[])")
		}
		cs := arrObj.Ints()
		if !hasSlice {
			off = 0
			ln = len(cs)
		}
		if off < 0 || ln < 0 || off+ln > len(cs) {
			return nil, v.NewThrowable("Ljava/lang/NumberFormatException;", "Bad offset or len arguments for char[] input")
		}
		runes := make([]rune, ln)
		for i := 0; i < ln; i++ {
			runes[i] = rune(uint16(cs[off+i]))
		}
		d, err := parseBigDecString(string(runes))
		if err != nil {
			return nil, v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return d, nil
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "([C)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d, exc := parseCharArr(v, args[0].Ref, 0, 0, false)
		if exc != nil {
			return vm.NullVal(), exc
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "([CLjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[1].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := parseCharArr(v, args[0].Ref, 0, 0, false)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		d, exc3 := applyMathContext(v, d, prec, mode)
		if exc3 != nil {
			return vm.NullVal(), exc3
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d, exc := parseCharArr(v, args[0].Ref, int(args[1].Int()), int(args[2].Int()), true)
		if exc != nil {
			return vm.NullVal(), exc
		}
		self.Data = d
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "<init>", "([CIILjava/math/MathContext;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[3].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d, exc2 := parseCharArr(v, args[0].Ref, int(args[1].Int()), int(args[2].Int()), true)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		d, exc3 := applyMathContext(v, d, prec, mode)
		if exc3 != nil {
			return vm.NullVal(), exc3
		}
		self.Data = d
		return vm.NullVal(), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "valueOf", "(J)Ljava/math/BigDecimal;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		switch args[0].Long() {
		case 0:
			return vm.RefVal(bdZero), nil
		case 1:
			return vm.RefVal(bdOne), nil
		case 10:
			return vm.RefVal(bdTen), nil
		}
		return vm.RefVal(newBigDecObj(v, big.NewInt(args[0].Long()), 0)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "valueOf", "(JI)Ljava/math/BigDecimal;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigDecObj(v, big.NewInt(args[0].Long()), args[1].Int())), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "valueOf", "(D)Ljava/math/BigDecimal;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fv := args[0].Double()
		if math.IsNaN(fv) || math.IsInf(fv, 0) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", "Infinite or NaN")
		}
		d, err := parseBigDecString(strconv.FormatFloat(fv, 'g', -1, 64))
		if err != nil {
			return vm.RefVal(bdZero), nil
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", d)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "add", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		au, bu, sc, exc2 := alignBigDecScaleChecked(v, getBigDec(self), b)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(newBigDecObj(v, au.Add(au, bu), sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "add", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		prec, mode, excMC := extractMathContext(v, args[1].Ref)
		if excMC != nil {
			return vm.NullVal(), excMC
		}
		au, bu, sc, exc2 := alignBigDecScaleChecked(v, getBigDec(self), b)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		res, exc3 := applyMathContext(v, &bigDecData{unscaled: au.Add(au, bu), scale: sc}, prec, mode)
		if exc3 != nil {
			return vm.NullVal(), exc3
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "subtract", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		au, bu, sc, exc2 := alignBigDecScaleChecked(v, getBigDec(self), b)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(newBigDecObj(v, au.Sub(au, bu), sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "subtract", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		prec, mode, excMC := extractMathContext(v, args[1].Ref)
		if excMC != nil {
			return vm.NullVal(), excMC
		}
		au, bu, sc, exc2 := alignBigDecScaleChecked(v, getBigDec(self), b)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		res, exc3 := applyMathContext(v, &bigDecData{unscaled: au.Sub(au, bu), scale: sc}, prec, mode)
		if exc3 != nil {
			return vm.NullVal(), exc3
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "multiply", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		a := getBigDec(self)
		sc, ok := checkScaleInt64(int64(a.scale) + int64(b.scale))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		return vm.RefVal(newBigDecObj(v, new(big.Int).Mul(a.unscaled, b.unscaled), sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "multiply", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		prec, mode, excMC := extractMathContext(v, args[1].Ref)
		if excMC != nil {
			return vm.NullVal(), excMC
		}
		a := getBigDec(self)
		sc, ok := checkScaleInt64(int64(a.scale) + int64(b.scale))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		res, exc2 := applyMathContext(v, &bigDecData{unscaled: new(big.Int).Mul(a.unscaled, b.unscaled), scale: sc}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		res, exc2 := divideExactBigDec(v, getBigDec(self), b)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		prec, mode, excMC := extractMathContext(v, args[1].Ref)
		if excMC != nil {
			return vm.NullVal(), excMC
		}
		res, exc2 := divideWithMathContext(v, getBigDec(self), b, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;Ljava/math/RoundingMode;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "RoundingMode is null")
		}
		a := getBigDec(self)
		res, exc2 := divideToScaleBigDec(v, a, b, a.scale, args[1].Ref.GetField("ordinal").Int())
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		a := getBigDec(self)
		res, exc2 := divideToScaleBigDec(v, a, b, a.scale, args[1].Int())
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;ILjava/math/RoundingMode;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if args[2].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "RoundingMode is null")
		}
		res, exc2 := divideToScaleBigDec(v, getBigDec(self), b, args[1].Int(), args[2].Ref.GetField("ordinal").Int())
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "divide", "(Ljava/math/BigDecimal;II)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		res, exc2 := divideToScaleBigDec(v, getBigDec(self), b, args[1].Int(), args[2].Int())
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	divRemHelper := func(v *vm.VM, self *vm.Object, args []vm.Val) (*bigDecData, *bigDecData, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return nil, nil, exc
		}
		var prec, mode int32
		hasMC := len(args) >= 2
		if hasMC {
			prec, mode, exc = extractMathContext(v, args[1].Ref)
			if exc != nil {
				return nil, nil, exc
			}
		}
		a := getBigDec(self)
		if b.unscaled.Sign() == 0 {
			return nil, nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Division by zero")
		}
		prefSc, okSc := checkScaleInt64(int64(a.scale) - int64(b.scale))
		if !okSc {
			return nil, nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		au, bu, sc, exc2 := alignBigDecScaleChecked(v, a, b)
		if exc2 != nil {
			return nil, nil, exc2
		}
		q, r := new(big.Int).QuoRem(au, bu, new(big.Int))
		if hasMC && prec > 0 && q.Sign() != 0 && int32(len(new(big.Int).Abs(q).String())) > prec {
			return nil, nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Overflow")
		}
		_ = mode
		_ = prefSc
		return &bigDecData{unscaled: q, scale: 0}, &bigDecData{unscaled: r, scale: sc}, nil
	}
	for _, desc := range []string{"(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;"} {
		v.RegisterNative("Ljava/math/BigDecimal;", "divideToIntegralValue", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			qd, _, exc := divRemHelper(v, self, args)
			if exc != nil {
				return vm.NullVal(), exc
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", qd)), nil
		})
		v.RegisterNative("Ljava/math/BigDecimal;", "remainder", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			_, rd, exc := divRemHelper(v, self, args)
			if exc != nil {
				return vm.NullVal(), exc
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", rd)), nil
		})
	}
	for _, desc := range []string{"(Ljava/math/BigDecimal;)[Ljava/math/BigDecimal;", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)[Ljava/math/BigDecimal;"} {
		v.RegisterNative("Ljava/math/BigDecimal;", "divideAndRemainder", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			qd, rd, exc := divRemHelper(v, self, args)
			if exc != nil {
				return vm.NullVal(), exc
			}
			arr := v.NewArray("[Ljava/math/BigDecimal;", 2)
			arr.Refs()[0] = v.NewObjectWithData("Ljava/math/BigDecimal;", qd)
			arr.Refs()[1] = v.NewObjectWithData("Ljava/math/BigDecimal;", rd)
			return vm.RefVal(arr), nil
		})
	}

	powExact := func(v *vm.VM, d *bigDecData, n int32) (*bigDecData, *vm.Object) {
		if n < 0 || n > 999999999 {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Invalid operation")
		}
		if n == 0 {
			return &bigDecData{unscaled: big.NewInt(1), scale: 0}, nil
		}
		sc, okSc := checkScaleInt64(int64(d.scale) * int64(n))
		if !okSc {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
		}
		if d.unscaled.Sign() == 0 {
			return &bigDecData{unscaled: big.NewInt(0), scale: sc}, nil
		}
		absU := new(big.Int).Abs(d.unscaled)
		if absU.Cmp(big.NewInt(1)) == 0 {
			res := big.NewInt(1)
			if d.unscaled.Sign() < 0 && n%2 != 0 {
				res.Neg(res)
			}
			return &bigDecData{unscaled: res, scale: sc}, nil
		}
		bitLen := int64(d.unscaled.BitLen())
		if (bitLen-1)*int64(n) > maxBigIntPowBits {
			return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "BigDecimal pow exceeds supported bit range")
		}
		return &bigDecData{unscaled: new(big.Int).Exp(d.unscaled, big.NewInt(int64(n)), nil), scale: sc}, nil
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "pow", "(I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := powExact(v, getBigDec(self), args[0].Int())
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "pow", "(ILjava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, excMC := extractMathContext(v, args[1].Ref)
		if excMC != nil {
			return vm.NullVal(), excMC
		}
		n := args[0].Int()
		if prec == 0 {
			res, exc := powExact(v, getBigDec(self), n)
			if exc != nil {
				return vm.NullVal(), exc
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
		}
		absN := int64(n)
		negExp := false
		if absN < 0 {
			negExp = true
			absN = -absN
		}
		if absN > 999999999 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Invalid operation")
		}
		if absN == 0 {
			return vm.RefVal(bdOne), nil
		}
		d := getBigDec(self)
		if negExp && d.unscaled.Sign() == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Division by zero")
		}
		guardPrec := int32(math.MaxInt32)
		if int64(prec)+10 < math.MaxInt32 {
			guardPrec = prec + 10
		}
		mulRounded := func(x, y *bigDecData) (*bigDecData, *vm.Object) {
			sc, ok := checkScaleInt64(int64(x.scale) + int64(y.scale))
			if !ok {
				return nil, v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale overflow")
			}
			prod := &bigDecData{unscaled: new(big.Int).Mul(x.unscaled, y.unscaled), scale: sc}
			return applyMathContext(v, prod, guardPrec, mode)
		}
		acc := &bigDecData{unscaled: big.NewInt(1), scale: 0}
		base, excB := applyMathContext(v, d, guardPrec, mode)
		if excB != nil {
			return vm.NullVal(), excB
		}
		for eExp := absN; eExp > 0; eExp >>= 1 {
			if (eExp & 1) != 0 {
				var exc *vm.Object
				acc, exc = mulRounded(acc, base)
				if exc != nil {
					return vm.NullVal(), exc
				}
			}
			if eExp > 1 {
				var exc *vm.Object
				base, exc = mulRounded(base, base)
				if exc != nil {
					return vm.NullVal(), exc
				}
			}
		}
		var res *bigDecData
		var excR *vm.Object
		if negExp {
			res, excR = divideWithMathContext(v, &bigDecData{unscaled: big.NewInt(1), scale: 0}, acc, prec, mode)
		} else {
			res, excR = applyMathContext(v, acc, prec, mode)
		}
		if excR != nil {
			return vm.NullVal(), excR
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "abs", "()Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		if d.unscaled.Sign() >= 0 {
			return vm.RefVal(self), nil
		}
		return vm.RefVal(newBigDecObj(v, new(big.Int).Abs(d.unscaled), d.scale)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "abs", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d := getBigDec(self)
		res, exc2 := applyMathContext(v, &bigDecData{unscaled: new(big.Int).Abs(d.unscaled), scale: d.scale}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "negate", "()Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		return vm.RefVal(newBigDecObj(v, new(big.Int).Neg(d.unscaled), d.scale)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "negate", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		d := getBigDec(self)
		res, exc2 := applyMathContext(v, &bigDecData{unscaled: new(big.Int).Neg(d.unscaled), scale: d.scale}, prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "plus", "()Ljava/math/BigDecimal;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "plus", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		res, exc2 := applyMathContext(v, getBigDec(self), prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "signum", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBigDec(self).unscaled.Sign())), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "scale", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getBigDec(self).scale), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "precision", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		if d.unscaled.Sign() == 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(int32(len(new(big.Int).Abs(d.unscaled).String()))), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "unscaledValue", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, getBigDec(self).unscaled)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "setScale", "(I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := setBigDecScaleChecked(v, getBigDec(self), args[0].Int(), 7)
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "setScale", "(ILjava/math/RoundingMode;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "RoundingMode is null")
		}
		res, exc := setBigDecScaleChecked(v, getBigDec(self), args[0].Int(), args[1].Ref.GetField("ordinal").Int())
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "setScale", "(II)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := setBigDecScaleChecked(v, getBigDec(self), args[0].Int(), args[1].Int())
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	v.RegisterNative("Ljava/math/BigDecimal;", "movePointLeft", "(I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		sc, ok := checkScaleInt64(int64(d.scale) + int64(args[0].Int()))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Underflow/Overflow")
		}
		return vm.RefVal(newBigDecObj(v, d.unscaled, sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "movePointRight", "(I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		sc, ok := checkScaleInt64(int64(d.scale) - int64(args[0].Int()))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Underflow/Overflow")
		}
		return vm.RefVal(newBigDecObj(v, d.unscaled, sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "scaleByPowerOfTen", "(I)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		sc, ok := checkScaleInt64(int64(d.scale) - int64(args[0].Int()))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Underflow/Overflow")
		}
		return vm.RefVal(newBigDecObj(v, d.unscaled, sc)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "stripTrailingZeros", "()Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		if d.unscaled.Sign() == 0 {
			return vm.RefVal(bdZero), nil
		}
		u := cloneBigInt(d.unscaled)
		sc := int64(d.scale)
		ten := big.NewInt(10)
		q, r := new(big.Int), new(big.Int)
		for {
			q.QuoRem(u, ten, r)
			if r.Sign() != 0 {
				break
			}
			if _, ok := checkScaleInt64(sc - 1); !ok {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Underflow")
			}
			u.Set(q)
			sc--
		}
		return vm.RefVal(newBigDecObj(v, u, int32(sc))), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "round", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prec, mode, exc := extractMathContext(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		res, exc2 := applyMathContext(v, getBigDec(self), prec, mode)
		if exc2 != nil {
			return vm.NullVal(), exc2
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/math/BigDecimal;", res)), nil
	})

	cmpBD := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "BigDecimal.compareTo(null)")
		}
		if args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/math/BigDecimal;" {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ClassCastException;", "Expected BigDecimal")
		}
		return vm.IntVal(compareBigDec(getBigDec(self), getBigDec(args[0].Ref))), nil
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "compareTo", "(Ljava/math/BigDecimal;)I", cmpBD)
	v.RegisterNative("Ljava/math/BigDecimal;", "compareTo", "(Ljava/lang/Object;)I", cmpBD)
	v.RegisterNative("Ljava/math/BigDecimal;", "min", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if compareBigDec(getBigDec(self), b) <= 0 {
			return vm.RefVal(self), nil
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "max", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, exc := requireBigDec(v, args[0].Ref)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if compareBigDec(getBigDec(self), b) >= 0 {
			return vm.RefVal(self), nil
		}
		return args[0], nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "equals", "(Ljava/lang/Object;)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/math/BigDecimal;" {
			return vm.BoolVal(false), nil
		}
		a, b := getBigDec(self), getBigDec(args[0].Ref)
		return vm.BoolVal(a.scale == b.scale && a.unscaled.Cmp(b.unscaled) == 0), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "hashCode", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		var h uint32
		for _, w := range d.unscaled.Bits() {
			h = 31*h + uint32(w)
		}
		return vm.IntVal(int32(h)*31*int32(d.unscaled.Sign()) + d.scale), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "toPlainString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		plain, ok := formatBigDecPlainChecked(getBigDec(self))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "toPlainString scale exceeds safe string size")
		}
		return vm.RefVal(v.NewString(plain)), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(formatBigDecCanonical(getBigDec(self)))), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "toEngineeringString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(formatBigDecCanonical(getBigDec(self)))), nil
	})

	toBigInt := func(exact bool) func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			d := getBigDec(self)
			if d.scale == 0 {
				return vm.RefVal(newBigIntObj(v, d.unscaled)), nil
			}
			if d.unscaled.Sign() == 0 {
				return vm.RefVal(newBigIntObj(v, big.NewInt(0))), nil
			}
			if d.scale < 0 {
				p, ok := bigTenPowChecked(-int64(d.scale))
				if !ok {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale exceeds supported BigInteger conversion range")
				}
				return vm.RefVal(newBigIntObj(v, new(big.Int).Mul(d.unscaled, p))), nil
			}
			// If |unscaled| has fewer bits than floor(scale * log2(10)), quotient is 0 and remainder is unscaled.
			if float64(d.unscaled.BitLen()) < float64(d.scale)*3.3 {
				if exact {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
				}
				return vm.RefVal(newBigIntObj(v, big.NewInt(0))), nil
			}
			p, ok := bigTenPowChecked(int64(d.scale))
			if !ok {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Scale exceeds supported BigInteger conversion range")
			}
			q, r := new(big.Int).QuoRem(d.unscaled, p, new(big.Int))
			if exact && r.Sign() != 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
			}
			return vm.RefVal(newBigIntObj(v, q)), nil
		}
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "toBigInteger", "()Ljava/math/BigInteger;", toBigInt(false))
	v.RegisterNative("Ljava/math/BigDecimal;", "toBigIntegerExact", "()Ljava/math/BigInteger;", toBigInt(true))

	// low64FromBD extracts the exact low 64-bit signed integer of trunc(d) in O(1) for extreme scales:
	// for d.scale <= -64, 10^(-scale) is divisible by 2^64 so the low 64 bits are 0.
	low64FromBD := func(d *bigDecData) int64 {
		if d.unscaled.Sign() == 0 {
			return 0
		}
		if d.scale == 0 {
			return low64OfBigInt(d.unscaled)
		}
		if d.scale < 0 {
			k := -int64(d.scale)
			if k >= 64 {
				return 0
			}
			p, _ := bigTenPowChecked(k)
			return low64OfBigInt(new(big.Int).Mul(d.unscaled, p))
		}
		if float64(d.unscaled.BitLen()) < float64(d.scale)*3.3 {
			return 0
		}
		if p, ok := bigTenPowChecked(int64(d.scale)); ok {
			return low64OfBigInt(new(big.Int).Quo(d.unscaled, p))
		}
		return 0
	}
	v.RegisterNative("Ljava/math/BigDecimal;", "intValue", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(low64FromBD(getBigDec(self)))), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "intValueExact", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		if d.unscaled.Sign() == 0 {
			return vm.IntVal(0), nil
		}
		if d.scale < -10 {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Overflow")
		}
		if d.scale > 0 && float64(d.unscaled.BitLen()) < float64(d.scale)*3.3 {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
		}
		res, exc := setBigDecScaleChecked(v, d, 0, 7)
		if exc != nil || !res.unscaled.IsInt64() || res.unscaled.Int64() < math.MinInt32 || res.unscaled.Int64() > math.MaxInt32 {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Overflow or rounding necessary")
		}
		return vm.IntVal(int32(res.unscaled.Int64())), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "longValue", "()J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(low64FromBD(getBigDec(self))), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "longValueExact", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d := getBigDec(self)
		if d.unscaled.Sign() == 0 {
			return vm.LongVal(0), nil
		}
		if d.scale < -19 {
			return vm.LongVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Overflow")
		}
		if d.scale > 0 && float64(d.unscaled.BitLen()) < float64(d.scale)*3.3 {
			return vm.LongVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Rounding necessary")
		}
		res, exc := setBigDecScaleChecked(v, d, 0, 7)
		if exc != nil || !res.unscaled.IsInt64() {
			return vm.LongVal(0), v.NewThrowable("Ljava/lang/ArithmeticException;", "Overflow or rounding necessary")
		}
		return vm.LongVal(res.unscaled.Int64()), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "doubleValue", "()D", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		fv, _ := strconv.ParseFloat(formatBigDecCanonical(getBigDec(self)), 64)
		return vm.DoubleVal(fv), nil
	})
	v.RegisterNative("Ljava/math/BigDecimal;", "floatValue", "()F", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		fv, _ := strconv.ParseFloat(formatBigDecCanonical(getBigDec(self)), 32)
		return vm.FloatVal(float32(fv)), nil
	})

	// java.lang.Thread$State + Thread.getState()
	v.RegisterHostClass("Ljava/lang/Thread$State;", "Ljava/lang/Enum;")
	thStateNames := []string{"NEW", "RUNNABLE", "BLOCKED", "WAITING", "TIMED_WAITING", "TERMINATED"}
	thStates := make([]*vm.Object, len(thStateNames))
	for i, nm := range thStateNames {
		o := v.NewObject("Ljava/lang/Thread$State;")
		o.SetField("name", vm.RefVal(v.NewString(nm)))
		o.SetField("ordinal", vm.IntVal(int32(i)))
		thStates[i] = o
		v.RegisterStaticField("Ljava/lang/Thread$State;", nm, "Ljava/lang/Thread$State;", vm.RefVal(o))
	}
	v.RegisterNative("Ljava/lang/Thread$State;", "values", "()[Ljava/lang/Thread$State;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/Thread$State;", len(thStates))
		copy(arr.Refs(), thStates)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Thread$State;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Thread$State;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		nm := v.GoString(args[0].Ref)
		for i, cand := range thStateNames {
			if cand == nm {
				return vm.RefVal(thStates[i]), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Unknown Thread.State: "+nm)
	})
	v.RegisterNative("Ljava/lang/Thread;", "getState", "()Ljava/lang/Thread$State;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_alive").Bool() {
			return vm.RefVal(thStates[1]), nil // RUNNABLE
		}
		if self.GetField("_started").Bool() {
			return vm.RefVal(thStates[5]), nil // TERMINATED
		}
		return vm.RefVal(thStates[0]), nil // NEW
	})

	// UI / Intent / Window / Animator / Drawable Polish
	v.RegisterNative("Landroid/content/Intent;", "resolveActivity", "(Landroid/content/pm/PackageManager;)Landroid/content/ComponentName;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if comp := self.GetField("mComponent").Ref; comp != nil {
			return vm.RefVal(comp), nil
		}
		clsName := v.GoString(self.GetField("_class").Ref)
		pkg := v.GoString(self.GetField("_pkg").Ref)
		if pkg == "" {
			pkg = e.PkgName
		}
		if clsName != "" {
			cn := v.NewObject("Landroid/content/ComponentName;")
			cn.SetField("mPackage", vm.RefVal(v.NewString(pkg)))
			cn.SetField("mClass", vm.RefVal(v.NewString(clsName)))
			return vm.RefVal(cn), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "requestFeature", "(I)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := args[0].Int()
		if f >= 0 && f < 31 {
			self.SetField("_features", vm.IntVal(self.GetField("_features").Int()|(1<<uint(f))))
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/Window;", "hasFeature", "(I)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := args[0].Int()
		if f >= 0 && f < 31 {
			return vm.BoolVal((self.GetField("_features").Int() & (1 << uint(f))) != 0), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onCreatePanelMenu", "(ILandroid/view/Menu;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onPreparePanel", "(ILandroid/view/View;Landroid/view/Menu;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "setRepeatMode", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_repeatMode", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "getRepeatMode", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if m := self.GetField("_repeatMode").Int(); m != 0 {
			return vm.IntVal(m), nil
		}
		return vm.IntVal(1), nil // RESTART
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "isVisible", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_invis").Bool() {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/graphics/drawable/Drawable;", "setVisible", "(ZZ)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vis := args[0].Bool()
		prev := !self.GetField("_invis").Bool()
		self.SetField("_invis", vm.BoolVal(!vis))
		return vm.BoolVal(prev != vis), nil
	})
	v.RegisterNative("Landroid/view/View;", "setBackgroundTintMode", "(Landroid/graphics/PorterDuff$Mode;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_bgTintMode", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getBackgroundTintMode", "()Landroid/graphics/PorterDuff$Mode;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_bgTintMode"), nil
	})
	v.RegisterNative("Landroid/view/View;", "setFitsSystemWindows", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_fitsSysWin", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getFitsSystemWindows", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_fitsSysWin"), nil
	})
	v.RegisterNative("Landroid/widget/ImageView;", "setImageTintMode", "(Landroid/graphics/PorterDuff$Mode;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_imgTintMode", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/ImageView;", "getImageTintMode", "()Landroid/graphics/PorterDuff$Mode;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_imgTintMode"), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setHighlightColor", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_highlightColor", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getHighlightColor", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_highlightColor"), nil
	})

	// CountDownLatch: channel-backed notification + real TimeUnit timeout handling
	var latchInitMu sync.Mutex
	ensureLatch := func(self *vm.Object) *countDownLatchState {
		latchInitMu.Lock()
		st, ok := self.Data.(*countDownLatchState)
		if !ok || st == nil {
			initC := self.GetField("_count").Long()
			if initC < 0 {
				initC = 0
			}
			ch := make(chan struct{})
			if initC == 0 {
				close(ch)
			}
			st = &countDownLatchState{count: initC, done: ch}
			self.Data = st
		}
		latchInitMu.Unlock()
		return st
	}
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := int64(args[0].Int())
		if c < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "count < 0")
		}
		self.SetField("_count", vm.LongVal(c))
		ch := make(chan struct{})
		if c == 0 {
			close(ch)
		}
		latchInitMu.Lock()
		self.Data = &countDownLatchState{count: c, done: ch}
		latchInitMu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "countDown", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := ensureLatch(self)
		st.mu.Lock()
		if st.count > 0 {
			st.count--
			self.SetField("_count", vm.LongVal(st.count))
			if st.count == 0 {
				close(st.done)
			}
		}
		st.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "getCount", "()J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := ensureLatch(self)
		st.mu.Lock()
		c := st.count
		st.mu.Unlock()
		return vm.LongVal(c), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "await", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if v.IsClosed() {
			return vm.BoolVal(false), nil
		}
		st := ensureLatch(self)
		getCount := func() int64 {
			st.mu.Lock()
			c := st.count
			st.mu.Unlock()
			return c
		}
		if !v.IsBackgroundGoroutine() {
			for i := 0; i < 8 && getCount() > 0 && !v.IsClosed(); i++ {
				v.DrainBackgroundQueue()
			}
		}
		if getCount() <= 0 {
			return vm.BoolVal(true), nil
		}

		waitDur := 400 * time.Millisecond
		hasExplicitTimeout := len(args) >= 2
		if hasExplicitTimeout {
			ms := args[0].Long()
			if args[1].Ref != nil {
				if mv, exc := v.CallVirtual(args[1].Ref, "toMillis", "(J)J", args[0]); exc == nil {
					ms = mv.Long()
				}
			}
			if ms < 0 {
				ms = 0
			}
			if ms > 60_000 {
				ms = 60_000
			}
			waitDur = time.Duration(ms) * time.Millisecond
		} else if v.ActiveBackgroundThreads() > 0 {
			waitDur = 30 * time.Second
		}

		vmAborted := false
		if waitDur > 0 && e.ActiveDialog == nil {
			deadline := time.Now().Add(waitDur)
			st.mu.Lock()
			doneCh := st.done
			st.mu.Unlock()
			for getCount() > 0 && e.ActiveDialog == nil {
				if v.IsClosed() {
					vmAborted = true
					break
				}
				rem := time.Until(deadline)
				if rem <= 0 {
					break
				}
				if !hasExplicitTimeout && v.ActiveBackgroundThreads() == 0 {
					// Keep 400ms grace when no Dalvik background goroutine is registered.
					if g := 400*time.Millisecond - (waitDur - rem); g <= 0 {
						break
					}
				}
				slice := 10 * time.Millisecond
				if rem < slice {
					slice = rem
				}
				v.YieldGIL(func() {
					select {
					case <-doneCh:
					case <-v.Done:
						vmAborted = true
					case <-time.After(slice):
					}
				})
				if vmAborted || v.IsClosed() {
					vmAborted = true
					break
				}
				if !v.IsBackgroundGoroutine() {
					v.DrainBackgroundQueue()
				}
			}
		}

		if !vmAborted && !v.IsClosed() && getCount() > 0 && e.ActiveDialog != nil && e.OnAwaitDialog != nil {
			var shown *DialogState
			for waitIter := 0; waitIter < 1200 && getCount() > 0 && e.ActiveDialog != nil && !v.IsClosed(); waitIter++ {
				if shown != e.ActiveDialog && e.OnUIUpdate != nil {
					shown = e.ActiveDialog
					e.OnUIUpdate()
				}
				e.OnAwaitDialog()
				v.DrainQueues(0)
			}
		}
		return vm.BoolVal(!vmAborted && !v.IsClosed() && getCount() <= 0), nil
	})
}

func low64OfBigInt(x *big.Int) int64 {
	if x == nil || x.Sign() == 0 {
		return 0
	}
	words := x.Bits()
	var u uint64
	if len(words) > 0 {
		u = uint64(words[0])
		if math.MaxUint == math.MaxUint32 && len(words) > 1 {
			u |= uint64(words[1]) << 32
		}
	}
	if x.Sign() < 0 {
		return int64(-u)
	}
	return int64(u)
}
