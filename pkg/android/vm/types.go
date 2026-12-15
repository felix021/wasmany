package vm

import (
	"fmt"
	"math"
	"sync"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// Val represents any Dalvik value (primitive or object reference).
// For 64-bit types (J, D), the full 64-bit payload is stored in I.
// For 32-bit float (F), the IEEE-754 float32 bits are stored in uint32(I).
type Val struct {
	I   int64
	Ref *Object
}

func IntVal(v int32) Val        { return Val{I: int64(v)} }
func LongVal(v int64) Val       { return Val{I: v} }
func BoolVal(b bool) Val        { if b { return Val{I: 1} }; return Val{I: 0} }
func FloatVal(f float32) Val    { return Val{I: int64(int32(math.Float32bits(f)))} }
func DoubleVal(d float64) Val   { return Val{I: int64(math.Float64bits(d))} }
func RefVal(o *Object) Val      { return Val{Ref: o} }
func NullVal() Val              { return Val{} }

func (v Val) Int() int32        { return int32(v.I) }
func (v Val) Long() int64       { return v.I }
func (v Val) Bool() bool        { return v.I != 0 }
func (v Val) Float() float32    { return math.Float32frombits(uint32(v.I)) }
func (v Val) Double() float64   { return math.Float64frombits(uint64(v.I)) }

type NativeFunc func(v *VM, self *Object, args []Val) (Val, *Object)

type Field struct {
	Class             *Class
	Name              string
	Type              string
	AccessFlags       uint32
	StaticVal         any
	ParsedAnnotations []dex.Annotation
}

type Method struct {
	ID                uint32
	Class             *Class
	Name              string
	Descriptor        string
	Params            []string
	ReturnType        string
	AccessFlags       uint32
	Code              *dex.CodeItem
	Dex               *dex.File
	Native            NativeFunc
	Annotations       []string
	ParsedAnnotations []dex.Annotation
	ParamAnnotations  [][]dex.Annotation
}

func (m *Method) IsStatic() bool {
	return (m.AccessFlags & dex.AccStatic) != 0
}

type Class struct {
	Descriptor        string // e.g. "Lcom/example/app/MainActivity;", "[B", "I"
	AccessFlags       uint32
	SuperName         string
	Super             *Class
	Interfaces        []string
	Annotations       []string
	ParsedAnnotations []dex.Annotation
	IsHost            bool
	IsAnnotationProxy bool
	IsArray           bool
	IsPrimitive    bool
	ElemType       string // for arrays
	InitState      int    // 0=uninit, 1=initializing, 2=initialized

	StaticFields   map[string]Val
	FieldDefs      map[string]*Field // own declared fields (static + instance)
	FieldOrder     []*Field
	Methods        map[string]*Method // key = Name + Descriptor
	MethodList     []*Method
	ClassObj       *Object // java.lang.Class singleton
}

type Object struct {
	mu      sync.RWMutex
	ID      uint64
	Class   *Class
	Fields  map[string]Val
	Data    any      // Go-native backing data (e.g., string, []byte, *ViewNode, *JSONObj)
	ArrLen  int
	ArrInt  []int64   // primitive array storage
	ArrRef  []*Object // object array storage
	ArrByte []byte    // fast path for byte[]
	UTF16   []uint16  // exact UTF-16 code units for java.lang.String containing unpaired surrogates
}

func (o *Object) GetField(name string) Val {
	if o == nil {
		return NullVal()
	}
	o.mu.RLock()
	v := o.Fields[name]
	o.mu.RUnlock()
	return v
}

func (o *Object) SetField(name string, v Val) {
	if o == nil {
		return
	}
	o.mu.Lock()
	if o.Fields == nil {
		o.Fields = make(map[string]Val)
	}
	o.Fields[name] = v
	o.mu.Unlock()
}

func (o *Object) String() string {
	if o == nil {
		return "null"
	}
	if s, ok := o.Data.(string); ok && o.Class != nil && o.Class.Descriptor == "Ljava/lang/String;" {
		return s
	}
	if o.Class != nil {
		return fmt.Sprintf("%s@%x", DescriptorToClassName(o.Class.Descriptor), o.ID)
	}
	return fmt.Sprintf("Object@%x", o.ID)
}

func DescriptorToClassName(desc string) string {
	if len(desc) >= 2 && desc[0] == 'L' && desc[len(desc)-1] == ';' {
		out := make([]byte, len(desc)-2)
		for i := 1; i < len(desc)-1; i++ {
			if desc[i] == '/' {
				out[i-1] = '.'
			} else {
				out[i-1] = desc[i]
			}
		}
		return string(out)
	}
	switch desc {
	case "Z":
		return "boolean"
	case "B":
		return "byte"
	case "S":
		return "short"
	case "C":
		return "char"
	case "I":
		return "int"
	case "J":
		return "long"
	case "F":
		return "float"
	case "D":
		return "double"
	case "V":
		return "void"
	}
	// Array descriptors like "[B" or "[Ljava/lang/String;" use dot form in Java Class.getName()
	out := make([]byte, len(desc))
	for i := 0; i < len(desc); i++ {
		if desc[i] == '/' {
			out[i] = '.'
		} else {
			out[i] = desc[i]
		}
	}
	return string(out)
}

func ClassNameToDescriptor(name string) string {
	switch name {
	case "boolean":
		return "Z"
	case "byte":
		return "B"
	case "short":
		return "S"
	case "char":
		return "C"
	case "int":
		return "I"
	case "long":
		return "J"
	case "float":
		return "F"
	case "double":
		return "D"
	case "void":
		return "V"
	}
	if len(name) > 0 && name[0] == '[' {
		out := make([]byte, len(name))
		for i := 0; i < len(name); i++ {
			if name[i] == '.' {
				out[i] = '/'
			} else {
				out[i] = name[i]
			}
		}
		return string(out)
	}
	if len(name) >= 2 && name[0] == 'L' && name[len(name)-1] == ';' {
		return name
	}
	out := make([]byte, len(name)+2)
	out[0] = 'L'
	for i := 0; i < len(name); i++ {
		if name[i] == '.' {
			out[i+1] = '/'
		} else {
			out[i+1] = name[i]
		}
	}
	out[len(out)-1] = ';'
	return string(out)
}

func ParseMethodParams(desc string) ([]string, string) {
	if len(desc) < 2 || desc[0] != '(' {
		return nil, "V"
	}
	var params []string
	i := 1
	for i < len(desc) && desc[i] != ')' {
		start := i
		for i < len(desc) && desc[i] == '[' {
			i++
		}
		if i < len(desc) && desc[i] == 'L' {
			for i < len(desc) && desc[i] != ';' {
				i++
			}
			if i < len(desc) {
				i++
			}
		} else if i < len(desc) {
			i++
		}
		params = append(params, desc[start:i])
	}
	ret := "V"
	if i+1 < len(desc) {
		ret = desc[i+1:]
	}
	return params, ret
}
