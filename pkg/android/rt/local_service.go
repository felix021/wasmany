package rt

import (
	"slices"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	serviceType           = "Landroid/app/Service;"
	serviceConnectionType = "Landroid/content/ServiceConnection;"
	serviceIntentType     = "Landroid/content/Intent;"
	serviceNameType       = "Landroid/content/ComponentName;"
	serviceBinderType     = "Landroid/os/IBinder;"
)

type serviceBindingKey struct{ action, data, mime, categories string }
type localBinding struct {
	intent, binder           *vm.Object
	bound, rebind, unbinding bool
	clients                  []*localClient
}
type localClient struct{ owner, connection *vm.Object }
type localService struct {
	instance, component *vm.Object
	descriptor          string
	started             bool
	lastStart           int32
	bindings            map[serviceBindingKey]*localBinding
}

func (e *Env) resolveLocalService(intent *vm.Object, create bool) *localService {
	if intent == nil {
		return nil
	}
	data, _ := intent.Data.(*intentData)
	if data == nil || data.comp == "" || data.componentPkg != "" && data.componentPkg != e.PkgName {
		return nil
	}
	v := e.VM
	if pkg := v.GoString(intent.GetField("_pkg").Ref); pkg != "" && pkg != e.PkgName {
		return nil
	}
	if s := e.localServices[data.comp]; s != nil || !create {
		return s
	}
	name := vm.DescriptorToClassName(data.comp)
	if !slices.ContainsFunc(e.Services, func(decl ManifestProvider) bool { return !decl.Disabled && decl.Name == name }) {
		return nil
	}
	if !v.IsAssignableFrom(v.ResolveClass(data.comp), v.ResolveClass(serviceType)) {
		return nil
	}
	component := v.NewObject(serviceNameType)
	component.SetField("pkg", vm.RefVal(v.NewString(e.PkgName)))
	component.SetField("cls", vm.RefVal(v.NewString(name)))
	s := &localService{descriptor: data.comp, component: component, bindings: make(map[serviceBindingKey]*localBinding)}
	if e.localServices == nil {
		e.localServices = make(map[string]*localService)
	}
	e.localServices[data.comp] = s
	return s
}

// Construct once on the main queue. Calls made during onCreate must see
// the same instance, including reentrant stopSelf and binding requests.
func (e *Env) createService(s *localService) bool {
	if e.localServices[s.descriptor] != s {
		return false
	}
	if s.instance != nil {
		return true
	}
	v := e.VM
	obj := v.NewObject(s.descriptor)
	s.instance = obj
	if init := v.LookupDirectOrStatic(s.descriptor, "<init>", "()V"); init != nil {
		if _, ex := v.ExecMethod(init, obj, nil); ex != nil {
			v.Log("[service] constructor: %s", v.FormatException(ex))
			delete(e.localServices, s.descriptor)
			return false
		}
	}
	base := e.BaseCtx
	if base == nil {
		base = e.AppObj
	}
	if base != nil {
		obj.SetField("mBase", vm.RefVal(base))
		v.CallVirtual(obj, "attachBaseContext", "(Landroid/content/Context;)V", vm.RefVal(base))
	}
	if _, ex := v.CallVirtual(obj, "onCreate", "()V"); ex != nil {
		v.Log("[service] onCreate: %s", v.FormatException(ex))
		delete(e.localServices, s.descriptor)
		return false
	}
	return true
}

func (e *Env) destroyUnusedService(s *localService) {
	if s.started || len(s.bindings) > 0 || e.localServices[s.descriptor] != s {
		return
	}
	delete(e.localServices, s.descriptor)
	if s.instance != nil {
		e.VM.CallVirtual(s.instance, "onDestroy", "()V")
		e.releaseServiceConnections(s.instance, nil)
	}
}

func (e *Env) bindLocalService(s *localService, owner, intent, connection *vm.Object) {
	data := intent.Data.(*intentData)
	categories := slices.Clone(data.categories)
	slices.Sort(categories)
	key := serviceBindingKey{data.action, data.data, data.mimeType, strings.Join(categories, "\x00")}
	b := s.bindings[key]
	if b == nil {
		b = &localBinding{intent: intent}
		s.bindings[key] = b
	}
	for _, c := range b.clients {
		if c.owner == owner && c.connection == connection {
			return
		}
	}
	c := &localClient{owner, connection}
	b.clients = append(b.clients, c)
	e.VM.PostMain(0, func() {
		if c.connection == nil || !e.createService(s) {
			return
		}
		v := e.VM
		if !b.bound {
			b.bound = true
			binder, ex := v.CallVirtual(s.instance, "onBind", "("+serviceIntentType+")"+serviceBinderType, vm.RefVal(b.intent))
			if ex != nil {
				v.Log("[service] onBind: %s", v.FormatException(ex))
				return
			}
			b.binder = binder.Ref
		} else if b.rebind {
			b.rebind = false
			v.CallVirtual(s.instance, "onRebind", "("+serviceIntentType+")V", vm.RefVal(b.intent))
		}
		if c.connection == nil {
			return
		}
		if b.binder == nil {
			if m := v.LookupVirtual(connection.Class, "onNullBinding", "("+serviceNameType+")V"); m != nil {
				v.ExecMethod(m, connection, []vm.Val{vm.RefVal(s.component)})
			}
		} else if _, ex := v.CallVirtual(connection, "onServiceConnected", "("+serviceNameType+serviceBinderType+")V", vm.RefVal(s.component), vm.RefVal(b.binder)); ex != nil {
			v.Log("[service] connection: %s", v.FormatException(ex))
		}
	})
}

func (e *Env) releaseServiceConnections(owner, conn *vm.Object) bool {
	removed := false
	for _, s := range e.localServices {
		for key, b := range s.bindings {
			before := len(b.clients)
			b.clients = slices.DeleteFunc(b.clients, func(c *localClient) bool {
				if c.owner != owner || conn != nil && c.connection != conn {
					return false
				}
				c.owner, c.connection = nil, nil
				removed = true
				return true
			})
			if before == 0 || len(b.clients) != 0 || b.unbinding {
				continue
			}
			b.unbinding = true
			e.VM.PostMain(0, func() {
				b.unbinding = false
				if e.localServices[s.descriptor] != s || len(b.clients) > 0 || s.bindings[key] != b {
					return
				}
				if b.bound {
					result, _ := e.VM.CallVirtual(s.instance, "onUnbind", "("+serviceIntentType+")Z", vm.RefVal(b.intent))
					b.rebind = result.Bool()
				}
				if !s.started && len(b.clients) == 0 {
					delete(s.bindings, key)
				}
				e.destroyUnusedService(s)
			})
		}
	}
	return removed
}

func (e *Env) stopService(s *localService) bool {
	if s == nil || !s.started {
		return false
	}
	s.started = false
	e.VM.PostMain(0, func() {
		if s.started {
			return
		}
		for key, b := range s.bindings {
			if len(b.clients) == 0 && !b.unbinding {
				delete(s.bindings, key)
			}
		}
		e.destroyUnusedService(s)
	})
	return true
}

func (e *Env) registerLocalServices() {
	v := e.VM
	const context = "Landroid/content/Context;"
	v.RegisterHostClass(serviceType, "Landroid/content/ContextWrapper;")
	v.RegisterHostInterface(serviceConnectionType)
	for name, sig := range map[string]string{"<init>": "()V", "onCreate": "()V", "onDestroy": "()V", "onRebind": "(" + serviceIntentType + ")V", "onStart": "(" + serviceIntentType + "I)V"} {
		v.RegisterNative(serviceType, name, sig, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative(serviceType, "onUnbind", "("+serviceIntentType+")Z", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative(serviceType, "getApplication", "()Landroid/app/Application;", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(e.AppObj), nil })
	v.RegisterNative(serviceType, "onStartCommand", "("+serviceIntentType+"II)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		_, ex := v.CallVirtual(self, "onStart", "("+serviceIntentType+"I)V", a[0], a[2])
		return vm.IntVal(1), ex
	})
	v.RegisterNative("Landroid/os/Binder;", "queryLocalInterface", "(Ljava/lang/String;)Landroid/os/IInterface;", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if desc := self.GetField("_descriptor").Ref; desc != nil && v.GoString(desc) == v.GoString(a[0].Ref) {
			return self.GetField("_owner"), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(context, "bindService", "("+serviceIntentType+serviceConnectionType+"I)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil || a[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "null intent or connection")
		}
		service := e.resolveLocalService(a[0].Ref, a[2].Int()&1 != 0)
		if service == nil {
			// A failed bind still permits the caller to release the registration.
			a[1].Ref.SetField("_failedBindOwner", vm.LongVal(int64(self.ID)))
			return vm.BoolVal(false), nil
		}
		e.bindLocalService(service, self, a[0].Ref, a[1].Ref)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative(context, "unbindService", "("+serviceConnectionType+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := a[0].Ref
		if c == nil || !e.releaseServiceConnections(self, c) && c.GetField("_failedBindOwner").Long() != int64(self.ID) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "service not registered")
		}
		c.SetField("_failedBindOwner", vm.LongVal(0))
		return vm.NullVal(), nil
	})
	v.RegisterNative(context, "startService", "("+serviceIntentType+")"+serviceNameType, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		intent := a[0].Ref
		s := e.resolveLocalService(intent, true)
		if s == nil {
			return vm.NullVal(), nil
		}
		s.started = true
		s.lastStart++
		id := s.lastStart
		v.PostMain(0, func() {
			if !e.createService(s) {
				return
			}
			if _, ex := v.CallVirtual(s.instance, "onStartCommand", "("+serviceIntentType+"II)I", vm.RefVal(intent), vm.IntVal(0), vm.IntVal(id)); ex != nil {
				v.Log("[service] start: %s", v.FormatException(ex))
			}
		})
		return vm.RefVal(s.component), nil
	})
	v.RegisterNative(context, "stopService", "("+serviceIntentType+")Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.stopService(e.resolveLocalService(a[0].Ref, false))), nil
	})
	for _, method := range []struct{ name, desc string }{{"stopSelf", "()V"}, {"stopSelf", "(I)V"}, {"stopSelfResult", "(I)Z"}} {
		v.RegisterNative(serviceType, method.name, method.desc, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			s := e.localServices[self.Class.Descriptor]
			stopped := s != nil && s.instance == self && (len(a) == 0 || a[0].Int() == s.lastStart) && e.stopService(s)
			if method.name == "stopSelfResult" {
				return vm.BoolVal(stopped), nil
			}
			return vm.NullVal(), nil
		})
	}
}
