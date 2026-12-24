package rt

import (
	"bytes"
	"io/fs"
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Class-relative names use the declaring package, including for arrays.
// ClassLoader starts at the archive root. Only mounted APK entries are visible.
func (e *Env) classResourceName(c *vm.Class, name string) string {
	if strings.HasPrefix(name, "/") {
		name = name[1:]
	} else if c != nil {
		desc := strings.TrimLeft(c.Descriptor, "[")
		if slash := strings.LastIndexByte(desc, '/'); slash > 0 && strings.HasPrefix(desc, "L") {
			name = desc[1:slash+1] + name
		}
	}
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		return ""
	}
	if e.HasAPKEntry(name) {
		return name
	}
	return ""
}

func (e *Env) classResourceRoot() string {
	return "jar:file:/data/app/" + url.PathEscape(e.PkgName) + "/base.apk!/"
}

func (e *Env) classResourceData(name string) ([]byte, bool) {
	if data, ok := e.APKFiles[name]; ok {
		return data, true
	}
	if data, ok := e.readWebAsset(name); ok {
		return data, true
	}
	return e.ReadAPKEntry(name)
}

func (e *Env) registerClassResources() {
	v := e.VM
	for _, owner := range []string{"Ljava/lang/Class;", "Ljava/lang/ClassLoader;"} {
		for _, prefix := range []string{"get", "getSystem"} {
			if owner == "Ljava/lang/Class;" && prefix == "getSystem" {
				continue
			}
			for _, suffix := range []string{"Resource", "ResourceAsStream", "Resources"} {
				if owner == "Ljava/lang/Class;" && suffix == "Resources" {
					continue
				}
				ret := "Ljava/net/URL;"
				if suffix == "ResourceAsStream" {
					ret = "Ljava/io/InputStream;"
				}
				if suffix == "Resources" {
					ret = "Ljava/util/Enumeration;"
				}
				v.RegisterNative(owner, prefix+suffix, "(Ljava/lang/String;)"+ret, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
					if args[0].Ref == nil {
						return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "resource name")
					}
					var c *vm.Class
					if owner == "Ljava/lang/Class;" {
						c, _ = self.Data.(*vm.Class)
					}
					name := e.classResourceName(c, v.GoString(args[0].Ref))
					var resource *vm.Object
					if name != "" {
						if suffix == "ResourceAsStream" {
							if data, ok := e.classResourceData(name); ok {
								resource = v.NewObjectWithData(ret, &ioInStream{r: bytes.NewReader(data)})
							}
						} else {
							path := (&url.URL{Path: name}).EscapedPath()
							resource = v.NewObjectWithData("Ljava/net/URL;", e.classResourceRoot()+path)
						}
					}
					if suffix == "Resources" {
						it := &javaIter{}
						if resource != nil {
							it.items = []*vm.Object{resource}
						}
						return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", it)), nil
					}
					return vm.RefVal(resource), nil
				})
			}
		}
	}
}
