package rt

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	mrand "math/rand"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type javaList struct {
	mu    sync.RWMutex
	items []*vm.Object
}

type javaMapEntry struct {
	key *vm.Object
	val *vm.Object
}

type javaMap struct {
	mu      sync.RWMutex
	entries []javaMapEntry
}

func (m *javaMap) keyEq(v *vm.VM, a, b *vm.Object) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if sa, ok := a.Data.(string); ok {
		if sb, ok2 := b.Data.(string); ok2 {
			return sa == sb
		}
	}
	res, exc := v.CallVirtual(a, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b))
	return exc == nil && res.Bool()
}

func (m *javaMap) get(v *vm.VM, k *vm.Object) (*vm.Object, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.entries {
		if m.keyEq(v, e.key, k) {
			return e.val, true
		}
	}
	return nil, false
}

func (m *javaMap) put(v *vm.VM, k, val *vm.Object) *vm.Object {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.entries {
		if m.keyEq(v, m.entries[i].key, k) {
			old := m.entries[i].val
			m.entries[i].val = val
			return old
		}
	}
	m.entries = append(m.entries, javaMapEntry{key: k, val: val})
	return nil
}

func (m *javaMap) remove(v *vm.VM, k *vm.Object) *vm.Object {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.entries {
		if m.keyEq(v, m.entries[i].key, k) {
			old := m.entries[i].val
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			return old
		}
	}
	return nil
}

type javaIter struct {
	items []*vm.Object
	pos   int
}

func (e *Env) NewJavaList(items []*vm.Object) *vm.Object {
	return e.VM.NewObjectWithData("Ljava/util/ArrayList;", &javaList{items: items})
}

func (e *Env) ReadJavaList(o *vm.Object) []*vm.Object {
	if o == nil {
		return nil
	}
	if l, ok := o.Data.(*javaList); ok {
		l.mu.RLock()
		cp := append([]*vm.Object(nil), l.items...)
		l.mu.RUnlock()
		return cp
	}
	return nil
}

func (e *Env) RegisterJDKUtilIO() {
	v := e.VM

	// Collection interfaces
	for _, ic := range []string{
		"Ljava/lang/Iterable;", "Ljava/util/Collection;", "Ljava/util/List;",
		"Ljava/util/Set;", "Ljava/util/Queue;", "Ljava/util/Deque;", "Ljava/util/Map;",
		"Ljava/util/Map$Entry;", "Ljava/util/Iterator;", "Ljava/util/Enumeration;",
		"Ljava/util/concurrent/ConcurrentMap;", "Ljava/util/concurrent/BlockingQueue;",
	} {
		v.RegisterHostClass(ic, "Ljava/lang/Object;")
	}

	// Iterator & Enumeration
	v.RegisterHostClass("Ljava/util/SimpleIterator;", "Ljava/lang/Object;", "Ljava/util/Iterator;", "Ljava/util/Enumeration;")
	v.RegisterNative("Ljava/util/SimpleIterator;", "hasNext", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		return vm.BoolVal(it != nil && it.pos < len(it.items)), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "next", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		if it == nil || it.pos >= len(it.items) {
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "eof")
		}
		o := it.items[it.pos]
		it.pos++
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "remove", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "hasMoreElements", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		return vm.BoolVal(it != nil && it.pos < len(it.items)), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "nextElement", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		if it == nil || it.pos >= len(it.items) {
			return vm.NullVal(), nil
		}
		o := it.items[it.pos]
		it.pos++
		return vm.RefVal(o), nil
	})

	objEq := func(v *vm.VM, a, b *vm.Object) bool {
		if a == b {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		if a.Data != nil && b.Data != nil {
			if sa, ok := a.Data.(string); ok {
				if sb, ok2 := b.Data.(string); ok2 {
					return sa == sb
				}
			}
		}
		r, exc := v.CallVirtual(a, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b))
		return exc == nil && r.Bool()
	}
	// List / Set / Queue classes backed by *javaList
	getList := func(self *vm.Object) *javaList {
		if l, ok := self.Data.(*javaList); ok {
			return l
		}
		l := &javaList{}
		self.Data = l
		return l
	}
	// readListItems snapshots items from either a host *javaList or a DEX subclass of AbstractList/Collection.
	readListItems := func(v *vm.VM, obj *vm.Object) []*vm.Object {
		if obj == nil {
			return nil
		}
		if obj.Class != nil && !obj.Class.IsHost {
			szVal, exc := v.CallVirtual(obj, "size", "()I")
			if exc == nil {
				n := int(szVal.Int())
				if n <= 0 {
					return nil
				}
				if v.LookupVirtual(obj.Class, "get", "(I)Ljava/lang/Object;") != nil {
					out := make([]*vm.Object, 0, n)
					for i := 0; i < n; i++ {
						item, ex2 := v.CallVirtual(obj, "get", "(I)Ljava/lang/Object;", vm.IntVal(int32(i)))
						if ex2 != nil {
							break
						}
						out = append(out, item.Ref)
					}
					return out
				}
			}
		}
		if l, ok := obj.Data.(*javaList); ok {
			l.mu.RLock()
			cp := append([]*vm.Object(nil), l.items...)
			l.mu.RUnlock()
			return cp
		}
		return nil
	}
	listClasses := []string{
		"Ljava/util/AbstractCollection;", "Ljava/util/AbstractList;",
		"Ljava/util/ArrayList;", "Ljava/util/LinkedList;", "Ljava/util/Vector;",
		"Ljava/util/Stack;", "Ljava/util/concurrent/CopyOnWriteArrayList;",
		"Ljava/util/HashSet;", "Ljava/util/LinkedHashSet;", "Ljava/util/TreeSet;",
		"Ljava/util/concurrent/CopyOnWriteArraySet;",
		"Ljava/util/concurrent/LinkedBlockingQueue;", "Ljava/util/concurrent/ArrayBlockingQueue;",
		"Ljava/util/concurrent/ConcurrentLinkedQueue;", "Ljava/util/ArrayDeque;",
	}
	for _, cls := range listClasses {
		isSet := strings.Contains(cls, "Set")
		ifaces := []string{"Ljava/util/List;", "Ljava/util/Collection;", "Ljava/lang/Iterable;", "Ljava/util/Queue;", "Ljava/util/Deque;"}
		if isSet {
			ifaces = []string{"Ljava/util/Set;", "Ljava/util/Collection;", "Ljava/lang/Iterable;"}
		}
		v.RegisterHostClass(cls, "Ljava/lang/Object;", ifaces...)
		v.RegisterNative(cls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := &javaList{}
			if len(args) == 1 && args[0].Ref != nil {
				l.items = readListItems(v, args[0].Ref)
			}
			self.Data = l
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			n := len(l.items)
			l.mu.RUnlock()
			return vm.IntVal(int32(n)), nil
		})
		v.RegisterNative(cls, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if self.Class != nil && !self.Class.IsHost {
				sz, exc := v.CallVirtual(self, "size", "()I")
				if exc == nil {
					return vm.BoolVal(sz.Int() == 0), nil
				}
			}
			l := getList(self)
			l.mu.RLock()
			empty := len(l.items) == 0
			l.mu.RUnlock()
			return vm.BoolVal(empty), nil
		})
		v.RegisterNative(cls, "add", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			if isSet {
				for _, it := range l.items {
					if it == args[0].Ref || (it != nil && args[0].Ref != nil && v.GoString(it) == v.GoString(args[0].Ref)) {
						return vm.BoolVal(false), nil
					}
				}
			}
			l.items = append(l.items, args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "add", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			idx := int(args[0].Int())
			l.mu.Lock()
			if idx < 0 {
				idx = 0
			}
			if idx >= len(l.items) {
				l.items = append(l.items, args[1].Ref)
			} else {
				l.items = append(l.items[:idx], append([]*vm.Object{args[1].Ref}, l.items[idx:]...)...)
			}
			l.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "addAll", "(Ljava/util/Collection;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.BoolVal(false), nil
			}
			cp := readListItems(v, args[0].Ref)
			if len(cp) == 0 {
				return vm.BoolVal(false), nil
			}
			if self.Class != nil && !self.Class.IsHost {
				changed := false
				for _, it := range cp {
					r, exc := v.CallVirtual(self, "add", "(Ljava/lang/Object;)Z", vm.RefVal(it))
					if exc != nil {
						return vm.BoolVal(false), exc
					}
					if r.Bool() {
						changed = true
					}
				}
				return vm.BoolVal(changed), nil
			}
			l := getList(self)
			l.mu.Lock()
			l.items = append(l.items, cp...)
			l.mu.Unlock()
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "get", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			idx := int(args[0].Int())
			l.mu.RLock()
			defer l.mu.RUnlock()
			if idx < 0 || idx >= len(l.items) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", fmt.Sprintf("%d/%d", idx, len(l.items)))
			}
			return vm.RefVal(l.items[idx]), nil
		})
		v.RegisterNative(cls, "set", "(ILjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			idx := int(args[0].Int())
			l.mu.Lock()
			defer l.mu.Unlock()
			if idx < 0 || idx >= len(l.items) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "set")
			}
			old := l.items[idx]
			l.items[idx] = args[1].Ref
			return vm.RefVal(old), nil
		})
		v.RegisterNative(cls, "remove", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			idx := int(args[0].Int())
			l.mu.Lock()
			defer l.mu.Unlock()
			if idx < 0 || idx >= len(l.items) {
				return vm.NullVal(), nil
			}
			old := l.items[idx]
			l.items = append(l.items[:idx], l.items[idx+1:]...)
			return vm.RefVal(old), nil
		})
		v.RegisterNative(cls, "remove", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			for i, it := range l.items {
				if objEq(v, it, args[0].Ref) {
					l.items = append(l.items[:i], l.items[i+1:]...)
					return vm.BoolVal(true), nil
				}
			}
			return vm.BoolVal(false), nil
		})
		v.RegisterNative(cls, "contains", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			for _, it := range readListItems(v, self) {
				if objEq(v, it, args[0].Ref) {
					return vm.BoolVal(true), nil
				}
			}
			return vm.BoolVal(false), nil
		})
		v.RegisterNative(cls, "indexOf", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			for i, it := range readListItems(v, self) {
				if objEq(v, it, args[0].Ref) {
					return vm.IntVal(int32(i)), nil
				}
			}
			return vm.IntVal(-1), nil
		})
		v.RegisterNative(cls, "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			l.items = nil
			l.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "iterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			cp := readListItems(v, self)
			return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: cp})), nil
		})
		v.RegisterNative(cls, "toArray", "()[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			cp := readListItems(v, self)
			arr := v.NewArray("[Ljava/lang/Object;", len(cp))
			copy(arr.ArrRef, cp)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(cls, "toArray", "([Ljava/lang/Object;)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			arr := args[0].Ref
			if arr == nil || arr.ArrLen < len(l.items) {
				desc := "[Ljava/lang/Object;"
				if arr != nil && arr.Class != nil {
					desc = arr.Class.Descriptor
				}
				arr = v.NewArray(desc, len(l.items))
			}
			copy(arr.ArrRef, l.items)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(cls, "offer", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			l.items = append(l.items, args[0].Ref)
			l.mu.Unlock()
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "poll", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			if len(l.items) == 0 {
				return vm.NullVal(), nil
			}
			first := l.items[0]
			l.items = l.items[1:]
			return vm.RefVal(first), nil
		})
		v.RegisterNative(cls, "peek", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), nil
			}
			return vm.RefVal(l.items[0]), nil
		})
		v.RegisterNative(cls, "subList", "(II)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			st, en := int(args[0].Int()), int(args[1].Int())
			l.mu.RLock()
			defer l.mu.RUnlock()
			if st < 0 {
				st = 0
			}
			if en > len(l.items) {
				en = len(l.items)
			}
			return vm.RefVal(e.NewJavaList(append([]*vm.Object(nil), l.items[st:en]...))), nil
		})
	}

	// Map$Entry implementation
	v.RegisterHostClass("Ljava/util/SimpleEntry;", "Ljava/lang/Object;", "Ljava/util/Map$Entry;")
	v.RegisterNative("Ljava/util/SimpleEntry;", "getKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("key"), nil
	})
	v.RegisterNative("Ljava/util/SimpleEntry;", "getValue", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("value"), nil
	})

	// Map classes backed by *javaMap
	getMap := func(self *vm.Object) *javaMap {
		if m, ok := self.Data.(*javaMap); ok {
			return m
		}
		m := &javaMap{}
		self.Data = m
		return m
	}
	mapClasses := []string{
		"Ljava/util/AbstractMap;", "Ljava/util/HashMap;", "Ljava/util/LinkedHashMap;",
		"Ljava/util/Hashtable;", "Ljava/util/TreeMap;", "Ljava/util/concurrent/ConcurrentHashMap;",
		"Ljava/util/WeakHashMap;", "Ljava/util/IdentityHashMap;",
	}
	for _, cls := range mapClasses {
		v.RegisterHostClass(cls, "Ljava/lang/Object;", "Ljava/util/Map;", "Ljava/util/concurrent/ConcurrentMap;")
		v.RegisterNative(cls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := &javaMap{}
			if len(args) == 1 && args[0].Ref != nil {
				if src, ok := args[0].Ref.Data.(*javaMap); ok {
					src.mu.RLock()
					m.entries = append([]javaMapEntry(nil), src.entries...)
					src.mu.RUnlock()
				}
			}
			self.Data = m
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getMap(self).put(v, args[0].Ref, args[1].Ref)), nil
		})
		v.RegisterNative(cls, "putIfAbsent", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			if old, ok := m.get(v, args[0].Ref); ok {
				return vm.RefVal(old), nil
			}
			m.put(v, args[0].Ref, args[1].Ref)
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "putAll", "(Ljava/util/Map;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref != nil {
				if src, ok := args[0].Ref.Data.(*javaMap); ok {
					m := getMap(self)
					src.mu.RLock()
					cp := append([]javaMapEntry(nil), src.entries...)
					src.mu.RUnlock()
					for _, ent := range cp {
						m.put(v, ent.key, ent.val)
					}
				}
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			val, _ := getMap(self).get(v, args[0].Ref)
			return vm.RefVal(val), nil
		})
		v.RegisterNative(cls, "containsKey", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			_, ok := getMap(self).get(v, args[0].Ref)
			return vm.BoolVal(ok), nil
		})
		v.RegisterNative(cls, "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getMap(self).remove(v, args[0].Ref)), nil
		})
		v.RegisterNative(cls, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			n := len(m.entries)
			m.mu.RUnlock()
			return vm.IntVal(int32(n)), nil
		})
		v.RegisterNative(cls, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			empty := len(m.entries) == 0
			m.mu.RUnlock()
			return vm.BoolVal(empty), nil
		})
		v.RegisterNative(cls, "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.Lock()
			m.entries = nil
			m.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			ks := make([]*vm.Object, len(m.entries))
			for i, ent := range m.entries {
				ks[i] = ent.key
			}
			m.mu.RUnlock()
			return vm.RefVal(v.NewObjectWithData("Ljava/util/LinkedHashSet;", &javaList{items: ks})), nil
		})
		v.RegisterNative(cls, "values", "()Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			vs := make([]*vm.Object, len(m.entries))
			for i, ent := range m.entries {
				vs[i] = ent.val
			}
			m.mu.RUnlock()
			return vm.RefVal(e.NewJavaList(vs)), nil
		})
		v.RegisterNative(cls, "entrySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			es := make([]*vm.Object, len(m.entries))
			for i, ent := range m.entries {
				eo := v.NewObject("Ljava/util/SimpleEntry;")
				eo.SetField("key", vm.RefVal(ent.key))
				eo.SetField("value", vm.RefVal(ent.val))
				es[i] = eo
			}
			m.mu.RUnlock()
			return vm.RefVal(v.NewObjectWithData("Ljava/util/LinkedHashSet;", &javaList{items: es})), nil
		})
	}

	// java.util.Arrays & java.util.Collections
	v.RegisterHostClass("Ljava/util/Arrays;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Arrays;", "asList", "([Ljava/lang/Object;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var items []*vm.Object
		if args[0].Ref != nil {
			items = append([]*vm.Object(nil), args[0].Ref.ArrRef...)
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([BI)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[1].Int())
		out := v.NewArray("[B", n)
		if args[0].Ref != nil {
			copy(out.ArrByte, args[0].Ref.ArrByte)
		}
		return vm.RefVal(out), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([Ljava/lang/Object;I)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[1].Int())
		desc := "[Ljava/lang/Object;"
		if args[0].Ref != nil && args[0].Ref.Class != nil {
			desc = args[0].Ref.Class.Descriptor
		}
		out := v.NewArray(desc, n)
		if args[0].Ref != nil {
			copy(out.ArrRef, args[0].Ref.ArrRef)
		}
		return vm.RefVal(out), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOfRange", "([Ljava/lang/Object;II)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		from, to := int(args[1].Int()), int(args[2].Int())
		if to < from {
			to = from
		}
		desc := "[Ljava/lang/Object;"
		if args[0].Ref != nil && args[0].Ref.Class != nil {
			desc = args[0].Ref.Class.Descriptor
		}
		out := v.NewArray(desc, to-from)
		if args[0].Ref != nil && from < len(args[0].Ref.ArrRef) {
			end := to
			if end > len(args[0].Ref.ArrRef) {
				end = len(args[0].Ref.ArrRef)
			}
			copy(out.ArrRef, args[0].Ref.ArrRef[from:end])
		}
		return vm.RefVal(out), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOfRange", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		from, to := int(args[1].Int()), int(args[2].Int())
		if to < from {
			to = from
		}
		out := v.NewArray("[B", to-from)
		if args[0].Ref != nil && from < len(args[0].Ref.ArrByte) {
			end := to
			if end > len(args[0].Ref.ArrByte) {
				end = len(args[0].Ref.ArrByte)
			}
			copy(out.ArrByte, args[0].Ref.ArrByte[from:end])
		}
		return vm.RefVal(out), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "equals", "([B[B)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Ref, args[1].Ref
		if a == b {
			return vm.BoolVal(true), nil
		}
		if a == nil || b == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(bytes.Equal(a.ArrByte, b.ArrByte)), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "equals", "([Ljava/lang/Object;[Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Ref, args[1].Ref
		if a == b {
			return vm.BoolVal(true), nil
		}
		if a == nil || b == nil || a.ArrLen != b.ArrLen {
			return vm.BoolVal(false), nil
		}
		for i := 0; i < a.ArrLen; i++ {
			if a.ArrRef[i] == b.ArrRef[i] {
				continue
			}
			if a.ArrRef[i] == nil || b.ArrRef[i] == nil {
				return vm.BoolVal(false), nil
			}
			eq, _ := v.CallVirtual(a.ArrRef[i], "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b.ArrRef[i]))
			if !eq.Bool() {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			sort.SliceStable(arr.ArrRef, func(i, j int) bool {
				return v.GoString(arr.ArrRef[i]) < v.GoString(arr.ArrRef[j])
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			val := int64(args[1].Int())
			for i := range arr.ArrInt {
				arr.ArrInt[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to, val := int(args[1].Int()), int(args[2].Int()), int64(args[3].Int())
			if from < 0 {
				from = 0
			}
			if to > len(arr.ArrInt) {
				to = len(arr.ArrInt)
			}
			for i := from; i < to; i++ {
				arr.ArrInt[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "hashCode", "([Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(0), nil
		}
		var h int32 = 1
		for _, el := range arr.ArrRef {
			var eh int32
			if el != nil {
				eh = int32(el.ID)
			}
			h = 31*h + eh
		}
		return vm.IntVal(h), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([BB)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			val := byte(args[1].Int())
			for i := range arr.ArrByte {
				arr.ArrByte[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([BIIB)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to, val := int(args[1].Int()), int(args[2].Int()), byte(args[3].Int())
			for i := from; i < to && i < len(arr.ArrByte); i++ {
				if i >= 0 {
					arr.ArrByte[i] = val
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([JJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			val := args[1].Long()
			for i := range arr.ArrInt {
				arr.ArrInt[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([JIIJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to, val := int(args[1].Int()), int(args[2].Int()), args[3].Long()
			for i := from; i < to && i < len(arr.ArrInt); i++ {
				if i >= 0 {
					arr.ArrInt[i] = val
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			for i := range arr.ArrRef {
				arr.ArrRef[i] = args[1].Ref
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([Ljava/lang/Object;IILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to := int(args[1].Int()), int(args[2].Int())
			for i := from; i < to && i < len(arr.ArrRef); i++ {
				if i >= 0 {
					arr.ArrRef[i] = args[3].Ref
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "toString", "([Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		parts := make([]string, args[0].Ref.ArrLen)
		for i, o := range args[0].Ref.ArrRef {
			parts[i] = v.GoString(o)
		}
		return vm.RefVal(v.NewString("[" + strings.Join(parts, ", ") + "]")), nil
	})

	v.RegisterHostClass("Ljava/util/Collections;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/util/Collections;", "EMPTY_LIST", "Ljava/util/List;", vm.RefVal(e.NewJavaList(nil)))
	v.RegisterStaticField("Ljava/util/Collections;", "EMPTY_SET", "Ljava/util/Set;", vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{})))
	v.RegisterStaticField("Ljava/util/Collections;", "EMPTY_MAP", "Ljava/util/Map;", vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", &javaMap{})))
	v.RegisterNative("Ljava/util/Collections;", "emptyList", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "emptyMap", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", &javaMap{})), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "singleton", "(Ljava/lang/Object;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: []*vm.Object{args[0].Ref}})), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "emptyIterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/ArrayList$Itr;", &javaIter{})), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "emptySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{})), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "singletonList", "(Ljava/lang/Object;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{args[0].Ref})), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "singletonMap", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := &javaMap{}
		m.put(v, args[0].Ref, args[1].Ref)
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", m)), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableList", "(Ljava/util/List;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableSet", "(Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "addAll", "(Ljava/util/Collection;[Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		col, arr := args[0].Ref, args[1].Ref
		if col == nil || arr == nil {
			return vm.BoolVal(false), nil
		}
		for i := 0; i < arr.ArrLen; i++ {
			_, _ = v.CallVirtual(col, "add", "(Ljava/lang/Object;)Z", vm.RefVal(arr.ArrRef[i]))
		}
		return vm.BoolVal(arr.ArrLen > 0), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableMap", "(Ljava/util/Map;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedList", "(Ljava/util/List;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedMap", "(Ljava/util/Map;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "sort", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// UUID, Random, Date, Locale, TimeZone, SimpleDateFormat
	v.RegisterHostClass("Ljava/util/UUID;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/UUID;", "randomUUID", "()Ljava/util/UUID;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		s := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
		return vm.RefVal(v.NewObjectWithData("Ljava/util/UUID;", s)), nil
	})
	v.RegisterNative("Ljava/util/UUID;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})

	v.RegisterHostClass("Ljava/util/Random;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Random;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(mrand.Int31()), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := args[0].Int()
		if n <= 0 {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(mrand.Int31n(n)), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(mrand.Int63()), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextBoolean", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(mrand.Intn(2) == 1), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextDouble", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(mrand.Float64()), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextFloat", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(mrand.Float32()), nil
	})
	v.RegisterNative("Ljava/util/Random;", "nextBytes", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			for i := range arr.ArrByte {
				arr.ArrByte[i] = byte(mrand.Intn(256))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/security/SecureRandom;", "Ljava/util/Random;")
	v.RegisterNative("Ljava/security/SecureRandom;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Ljava/util/concurrent/ThreadLocalRandom;", "Ljava/util/Random;")
	tlrSingleton := v.NewObject("Ljava/util/concurrent/ThreadLocalRandom;")
	v.RegisterNative("Ljava/util/concurrent/ThreadLocalRandom;", "current", "()Ljava/util/concurrent/ThreadLocalRandom;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(tlrSingleton), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadLocalRandom;", "nextInt", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lo, hi := args[0].Int(), args[1].Int()
		if hi <= lo {
			return vm.IntVal(lo), nil
		}
		return vm.IntVal(lo + mrand.Int31n(hi-lo)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadLocalRandom;", "nextLong", "(JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lo, hi := args[0].Long(), args[1].Long()
		if hi <= lo {
			return vm.LongVal(lo), nil
		}
		return vm.LongVal(lo + mrand.Int63n(hi-lo)), nil
	})

	v.RegisterHostClass("Ljava/util/Date;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Date;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = time.Now().UnixMilli()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Date;", "<init>", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Date;", "getTime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.LongVal(ms), nil
	})

	v.RegisterHostClass("Ljava/util/Locale;", "Ljava/lang/Object;")
	defLocale := v.NewObject("Ljava/util/Locale;")
	v.RegisterStaticField("Ljava/util/Locale;", "US", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterStaticField("Ljava/util/Locale;", "ENGLISH", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterStaticField("Ljava/util/Locale;", "ROOT", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterNative("Ljava/util/Locale;", "getDefault", "()Ljava/util/Locale;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defLocale), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "forLanguageTag", "(Ljava/lang/String;)Ljava/util/Locale;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defLocale), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "toLanguageTag", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("en-US")), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getLanguage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("en")), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getCountry", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("US")), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("en_US")), nil
	})

	v.RegisterHostClass("Ljava/util/TimeZone;", "Ljava/lang/Object;")
	defTZ := v.NewObject("Ljava/util/TimeZone;")
	v.RegisterNative("Ljava/util/TimeZone;", "getDefault", "()Ljava/util/TimeZone;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defTZ), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getTimeZone", "(Ljava/lang/String;)Ljava/util/TimeZone;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defTZ), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getID", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("UTC")), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getDisplayName", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("GMT+08:00")), nil
	})

	v.RegisterHostClass("Ljava/text/SimpleDateFormat;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/text/SimpleDateFormat;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/text/SimpleDateFormat;", "format", "(Ljava/util/Date;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(time.Now().Format("2006-01-02 15:04:05"))), nil
	})

	// java.util.regex.{Pattern, Matcher}
	type matcherData struct {
		re      *regexp.Regexp
		input   string
		locs    [][]int
		idx     int
		matched bool
	}
	v.RegisterHostClass("Ljava/util/regex/Pattern;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/regex/Matcher;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/util/regex/Pattern;", "CASE_INSENSITIVE", "I", vm.IntVal(2))
	v.RegisterStaticField("Ljava/util/regex/Pattern;", "MULTILINE", "I", vm.IntVal(8))
	v.RegisterStaticField("Ljava/util/regex/Pattern;", "DOTALL", "I", vm.IntVal(32))
	compileRegex := func(pat string, flags int32) *regexp.Regexp {
		prefix := ""
		if (flags & 2) != 0 {
			prefix += "i"
		}
		if (flags & 8) != 0 {
			prefix += "m"
		}
		if (flags & 32) != 0 {
			prefix += "s"
		}
		if prefix != "" {
			pat = "(?" + prefix + ")" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			re = regexp.MustCompile("$^")
		}
		return re
	}
	v.RegisterNative("Ljava/util/regex/Pattern;", "compile", "(Ljava/lang/String;)Ljava/util/regex/Pattern;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/regex/Pattern;", compileRegex(v.GoString(args[0].Ref), 0))), nil
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "compile", "(Ljava/lang/String;I)Ljava/util/regex/Pattern;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/regex/Pattern;", compileRegex(v.GoString(args[0].Ref), args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "matcher", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re, _ := self.Data.(*regexp.Regexp)
		inp := v.GoString(args[0].Ref)
		locs := re.FindAllStringSubmatchIndex(inp, -1)
		return vm.RefVal(v.NewObjectWithData("Ljava/util/regex/Matcher;", &matcherData{re: re, input: inp, locs: locs, idx: -1})), nil
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "split", "(Ljava/lang/CharSequence;)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re, _ := self.Data.(*regexp.Regexp)
		inp := v.GoString(args[0].Ref)
		var parts []string
		if re != nil {
			parts = re.Split(inp, -1)
		} else {
			parts = []string{inp}
		}
		arr := v.NewArray("[Ljava/lang/String;", len(parts))
		for i, p := range parts {
			arr.ArrRef[i] = v.NewString(p)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "find", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md == nil || md.idx+1 >= len(md.locs) {
			return vm.BoolVal(false), nil
		}
		md.idx++
		md.matched = true
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "matches", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md == nil {
			return vm.BoolVal(false), nil
		}
		for i, loc := range md.locs {
			if loc[0] == 0 && loc[1] == len(md.input) {
				md.idx = i
				md.matched = true
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "start", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			return vm.IntVal(int32(md.locs[md.idx][0])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "end", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			return vm.IntVal(int32(md.locs[md.idx][1])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "group", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			loc := md.locs[md.idx]
			return vm.RefVal(v.NewString(md.input[loc[0]:loc[1]])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "group", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		g := int(args[0].Int())
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			loc := md.locs[md.idx]
			if g*2+1 < len(loc) && loc[g*2] >= 0 {
				return vm.RefVal(v.NewString(md.input[loc[g*2]:loc[g*2+1]])), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "replaceAll", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(md.re.ReplaceAllString(md.input, v.GoString(args[0].Ref)))), nil
	})

	// java.util.concurrent.*
	v.RegisterHostClass("Ljava/util/concurrent/Executor;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/concurrent/ExecutorService;", "Ljava/lang/Object;", "Ljava/util/concurrent/Executor;")
	v.RegisterHostClass("Ljava/util/concurrent/ScheduledExecutorService;", "Ljava/lang/Object;", "Ljava/util/concurrent/ExecutorService;")
	v.RegisterHostClass("Ljava/util/concurrent/ThreadPoolExecutor;", "Ljava/lang/Object;", "Ljava/util/concurrent/ExecutorService;")
	v.RegisterHostClass("Ljava/util/concurrent/ScheduledThreadPoolExecutor;", "Ljava/util/concurrent/ThreadPoolExecutor;", "Ljava/util/concurrent/ScheduledExecutorService;")
	v.RegisterHostClass("Ljava/util/concurrent/Executors;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/concurrent/Future;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/concurrent/TimeUnit;", "Ljava/lang/Object;")
	for _, u := range []string{"NANOSECONDS", "MICROSECONDS", "MILLISECONDS", "SECONDS", "MINUTES", "HOURS", "DAYS"} {
		tu := v.NewObjectWithData("Ljava/util/concurrent/TimeUnit;", u)
		v.RegisterStaticField("Ljava/util/concurrent/TimeUnit;", u, "Ljava/util/concurrent/TimeUnit;", vm.RefVal(tu))
	}
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "toMillis", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u, _ := self.Data.(string)
		n := args[0].Long()
		switch u {
		case "SECONDS":
			return vm.LongVal(n * 1000), nil
		case "MINUTES":
			return vm.LongVal(n * 60_000), nil
		case "HOURS":
			return vm.LongVal(n * 3_600_000), nil
		case "DAYS":
			return vm.LongVal(n * 86_400_000), nil
		case "MICROSECONDS":
			return vm.LongVal(n / 1000), nil
		case "NANOSECONDS":
			return vm.LongVal(n / 1_000_000), nil
		default:
			return vm.LongVal(n), nil
		}
	})
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "toNanos", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u, _ := self.Data.(string)
		n := args[0].Long()
		switch u {
		case "MICROSECONDS":
			return vm.LongVal(n * 1000), nil
		case "MILLISECONDS":
			return vm.LongVal(n * 1_000_000), nil
		case "SECONDS":
			return vm.LongVal(n * 1_000_000_000), nil
		case "MINUTES":
			return vm.LongVal(n * 60_000_000_000), nil
		case "HOURS":
			return vm.LongVal(n * 3_600_000_000_000), nil
		case "DAYS":
			return vm.LongVal(n * 86_400_000_000_000), nil
		default:
			return vm.LongVal(n), nil
		}
	})
	execObj := func() *vm.Object { return v.NewObject("Ljava/util/concurrent/ThreadPoolExecutor;") }
	for _, fn := range []string{"newSingleThreadExecutor", "newFixedThreadPool", "newCachedThreadPool", "newScheduledThreadPool", "newSingleThreadScheduledExecutor"} {
		v.RegisterNative("Ljava/util/concurrent/Executors;", fn, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(execObj()), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "execute", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostBg(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/util/concurrent/FutureTask;", "Ljava/lang/Object;", "Ljava/lang/Runnable;", "Ljava/util/concurrent/Future;")
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "<init>", "(Ljava/lang/Runnable;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_runnable", args[0])
		self.SetField("_res", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "<init>", "(Ljava/util/concurrent/Callable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_callable", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "run", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := self.GetField("_runnable").Ref; r != nil {
			_, _ = v.CallVirtual(r, "run", "()V")
		} else if c := self.GetField("_callable").Ref; c != nil {
			res, _ := v.CallVirtual(c, "call", "()Ljava/lang/Object;")
			self.SetField("_res", res)
		}
		self.SetField("_done", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "get", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_res"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "cancel", "(Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_cancelled", vm.BoolVal(true))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "isCancelled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_cancelled"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "isDone", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_done"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		if r != nil {
			v.PostBg(0, func() { _, _ = v.CallVirtual(ft, "run", "()V") })
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;Ljava/lang/Object;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		ft.SetField("_res", args[1])
		if r != nil {
			v.PostBg(0, func() { _, _ = v.CallVirtual(ft, "run", "()V") })
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_callable", vm.RefVal(c))
		if c != nil {
			v.PostBg(0, func() { _, _ = v.CallVirtual(ft, "run", "()V") })
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "schedule", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[0].Ref != nil {
			r := args[0].Ref
			delay := args[1].Long()
			v.PostBg(delay, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.RefVal(v.NewObject("Ljava/util/concurrent/Future;")), nil
	})
	for _, m := range []string{"allowCoreThreadTimeOut", "shutdown", "shutdownNow", "isShutdown", "isTerminated"} {
		v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// Atomics & Locks & CountDownLatch
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicInteger;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("v", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "get", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("v"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "set", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("v", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "getAndAdd", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v").Int()
		self.SetField("v", vm.IntVal(old+args[0].Int()))
		return vm.IntVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "addAndGet", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Int() + args[0].Int()
		self.SetField("v", vm.IntVal(n))
		return vm.IntVal(n), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "incrementAndGet", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Int() + 1
		self.SetField("v", vm.IntVal(n))
		return vm.IntVal(n), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "getAndIncrement", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v").Int()
		self.SetField("v", vm.IntVal(old+1))
		return vm.IntVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "decrementAndGet", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Int() - 1
		self.SetField("v", vm.IntVal(n))
		return vm.IntVal(n), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "compareAndSet", "(II)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("v").Int() == args[0].Int() {
			self.SetField("v", args[1])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicBoolean;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicBoolean;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("v", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicBoolean;", "get", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("v"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicBoolean;", "set", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("v", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicBoolean;", "compareAndSet", "(ZZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("v").Bool() == args[0].Bool() {
			self.SetField("v", args[1])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicBoolean;", "getAndSet", "(Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v")
		self.SetField("v", args[0])
		return old, nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicLong;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("v", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "get", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("v"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "set", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("v", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "incrementAndGet", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Long() + 1
		self.SetField("v", vm.LongVal(n))
		return vm.LongVal(n), nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicReference;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("v", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "get", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("v"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "set", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("v", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "lazySet", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("v", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "getAndSet", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v")
		self.SetField("v", args[0])
		return old, nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicReference;", "compareAndSet", "(Ljava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("v").Ref == args[0].Ref {
			self.SetField("v", args[1])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantLock;", "Ljava/lang/Object;")
	for _, m := range []string{"<init>", "lock", "unlock", "tryLock"} {
		v.RegisterNative("Ljava/util/concurrent/locks/ReentrantLock;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	rwLockObj := v.NewObject("Ljava/util/concurrent/locks/ReentrantLock;")
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "readLock", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(rwLockObj), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "writeLock", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(rwLockObj), nil
	})
	v.RegisterHostClass("Ljava/util/concurrent/CountDownLatch;", "Ljava/lang/Object;")
	for _, m := range []string{"<init>", "countDown", "await"} {
		v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}

	// java.io.* backed by VFS
	e.registerJavaIO()
	e.registerCryptoZip()
}

type ioInStream struct {
	r io.Reader
}

func (s *ioInStream) Read(p []byte) (int, error) {
	if s == nil || s.r == nil {
		return 0, io.EOF
	}
	return s.r.Read(p)
}

func (e *Env) registerJavaIO() {
	v := e.VM
	v.RegisterHostClass("Ljava/io/File;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/io/File;", "separator", "Ljava/lang/String;", vm.RefVal(v.NewString("/")))
	v.RegisterStaticField("Ljava/io/File;", "separatorChar", "C", vm.IntVal('/'))

	filePath := func(o *vm.Object) string {
		if o == nil {
			return ""
		}
		s, _ := o.Data.(string)
		return s
	}
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(path.Join(v.GoString(args[0].Ref), v.GoString(args[1].Ref)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/io/File;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(path.Join(filePath(args[0].Ref), v.GoString(args[1].Ref)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "getAbsolutePath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getCanonicalPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(path.Base(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getParent", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(path.Dir(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getParentFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", path.Dir(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "exists", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, _ := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/io/File;", "isDirectory", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, isDir := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok && isDir), nil
	})
	v.RegisterNative("Ljava/io/File;", "isFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, isDir := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok && !isDir), nil
	})
	v.RegisterNative("Ljava/io/File;", "canRead", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, _ := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/io/File;", "canWrite", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "length", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := e.VFS.ReadFile(filePath(self)); ok {
			return vm.LongVal(int64(len(b))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/File;", "lastModified", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Now().UnixMilli()), nil
	})
	v.RegisterNative("Ljava/io/File;", "mkdir", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.VFS.MkdirAll(filePath(self))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "mkdirs", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.VFS.MkdirAll(filePath(self))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "createNewFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(self)
		if ok, _ := e.VFS.Exists(p); ok {
			return vm.BoolVal(false), nil
		}
		_ = e.VFS.WriteFile(p, nil)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "delete", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.VFS.Remove(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "renameTo", "(Ljava/io/File;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src, dst := filePath(self), filePath(args[0].Ref)
		if b, ok := e.VFS.ReadFile(src); ok {
			_ = e.VFS.WriteFile(dst, b)
			e.VFS.Remove(src)
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/io/File;", "list", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		names := e.VFS.ListDir(filePath(self))
		arr := v.NewArray("[Ljava/lang/String;", len(names))
		for i, n := range names {
			arr.ArrRef[i] = v.NewString(n)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "()[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		arr := v.NewArray("[Ljava/io/File;", len(names))
		for i, n := range names {
			arr.ArrRef[i] = v.NewObjectWithData("Ljava/io/File;", path.Join(base, n))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "getUsableSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "getFreeSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})

	// Streams (InputStream, ByteArrayInputStream, FileInputStream, BufferedInputStream)
	v.RegisterHostClass("Ljava/io/InputStream;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljava/io/ByteArrayInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/FileInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/BufferedInputStream;", "Ljava/io/InputStream;")

	getIS := func(o *vm.Object) io.Reader {
		if o == nil {
			return nil
		}
		if s, ok := o.Data.(io.Reader); ok {
			return s
		}
		return nil
	}
	v.RegisterNative("Ljava/io/InputStream;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		if r == nil {
			return vm.IntVal(-1), nil
		}
		var b [1]byte
		n, err := r.Read(b[:])
		if n == 0 || (err != nil && n == 0) {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		arr := args[0].Ref
		if r == nil || arr == nil {
			return vm.IntVal(-1), nil
		}
		n, err := r.Read(arr.ArrByte)
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if r == nil || arr == nil || ln <= 0 {
			return vm.IntVal(-1), nil
		}
		n, err := r.Read(arr.ArrByte[off : off+ln])
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "available", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := getIS(self); r != nil {
			if is, ok := r.(*ioInStream); ok {
				if br, ok := is.r.(*bytes.Reader); ok {
					return vm.IntVal(int32(br.Len())), nil
				}
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b []byte
		if args[0].Ref != nil {
			b = args[0].Ref.ArrByte
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedInputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = &ioInStream{r: getIS(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})

	// OutputStream, ByteArrayOutputStream, FileOutputStream, BufferedOutputStream, PrintStream
	type outStream struct {
		path   string
		append bool
		buf    bytes.Buffer
		closed bool
	}
	v.RegisterHostClass("Ljava/io/OutputStream;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;", "Ljava/io/Flushable;")
	v.RegisterHostClass("Ljava/io/ByteArrayOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/FileOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/BufferedOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/PrintStream;", "Ljava/io/OutputStream;")

	getOS := func(o *vm.Object) *outStream {
		if o == nil {
			return nil
		}
		if s, ok := o.Data.(*outStream); ok {
			return s
		}
		s := &outStream{}
		o.Data = s
		return s
	}
	flushOS := func(os *outStream) {
		if os == nil || os.path == "" {
			return
		}
		if os.append {
			_ = e.VFS.AppendFile(os.path, os.buf.Bytes())
			os.buf.Reset()
		} else {
			_ = e.VFS.WriteFile(os.path, os.buf.Bytes())
		}
	}
	v.RegisterNative("Ljava/io/OutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteByte(byte(args[0].Int()))
		if os.buf.Len() <= 4096 {
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			os.buf.Write(args[0].Ref.ArrByte)
			if os.buf.Len() <= 4096 {
				flushOS(os)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.ArrByte
			if off >= 0 && off+ln <= len(b) {
				os.buf.Write(b[off : off+ln])
				if os.buf.Len() <= 4096 {
					flushOS(os)
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		flushOS(os)
		os.closed = true
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toByteArray", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(getOS(self).buf.Bytes())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/File;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		ap := args[1].Bool()
		if !ap {
			_ = e.VFS.WriteFile(p, nil)
		}
		self.Data = &outStream{path: p, append: ap}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		ap := args[1].Bool()
		if !ap {
			_ = e.VFS.WriteFile(p, nil)
		}
		self.Data = &outStream{path: p, append: ap}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/io/FileDescriptor;")), nil
	})
	v.RegisterHostClass("Ljava/io/FileDescriptor;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/io/FileDescriptor;", "sync", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedOutputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintStream;", "println", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			v.Log("[stdout] %s", v.GoString(args[0].Ref))
		}
		return vm.NullVal(), nil
	})

	// Readers & Writers
	v.RegisterHostClass("Ljava/io/Reader;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljava/io/StringReader;", "Ljava/io/Reader;")
	v.RegisterHostClass("Ljava/io/InputStreamReader;", "Ljava/io/Reader;")
	v.RegisterHostClass("Ljava/io/FileReader;", "Ljava/io/InputStreamReader;")
	v.RegisterHostClass("Ljava/io/BufferedReader;", "Ljava/io/Reader;")

	v.RegisterNative("Ljava/io/StringReader;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &ioInStream{r: strings.NewReader(v.GoString(args[0].Ref))}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStreamReader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = &ioInStream{r: getIS(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, ok := e.VFS.ReadFile(filePath(args[0].Ref))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", filePath(args[0].Ref))
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedReader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			r := getIS(args[0].Ref)
			if r != nil {
				self.Data = bufio.NewReader(r)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedReader;", "readLine", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		br, ok := self.Data.(*bufio.Reader)
		if !ok || br == nil {
			return vm.NullVal(), nil
		}
		line, err := br.ReadString('\n')
		if err != nil && len(line) == 0 {
			return vm.NullVal(), nil
		}
		line = strings.TrimRight(line, "\r\n")
		return vm.RefVal(v.NewString(line)), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([CII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if r == nil || arr == nil || ln <= 0 {
			return vm.IntVal(-1), nil
		}
		if off+ln > len(arr.ArrInt) {
			ln = len(arr.ArrInt) - off
		}
		if ln <= 0 {
			return vm.IntVal(0), nil
		}
		buf := make([]byte, ln)
		n, err := r.Read(buf)
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		runes := []rune(string(buf[:n]))
		if len(runes) > ln {
			runes = runes[:ln]
		}
		for i, ch := range runes {
			arr.ArrInt[off+i] = int64(ch)
		}
		return vm.IntVal(int32(len(runes))), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([C)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(-1), nil
		}
		return v.CallVirtual(self, "read", "([CII)I", args[0], vm.IntVal(0), vm.IntVal(int32(len(arr.ArrInt))))
	})
	v.RegisterNative("Ljava/io/Reader;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// java.io.Writer / FileWriter / BufferedWriter / StringWriter / PrintWriter
	v.RegisterHostClass("Ljava/io/Writer;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;", "Ljava/io/Flushable;")
	v.RegisterHostClass("Ljava/io/FileWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/OutputStreamWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/BufferedWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/StringWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/PrintWriter;", "Ljava/io/Writer;")

	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/io/File;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{path: filePath(args[0].Ref), append: args[1].Bool()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		self.Data = &outStream{path: p, append: args[1].Bool()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStreamWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/StringWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/StringWriter;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr != nil && ln > 0 && off >= 0 && off < len(arr.ArrInt) {
			end := off + ln
			if end > len(arr.ArrInt) {
				end = len(arr.ArrInt)
			}
			runes := make([]rune, end-off)
			for i := off; i < end; i++ {
				runes[i-off] = rune(arr.ArrInt[i])
			}
			os.buf.WriteString(string(runes))
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})

	// java.time.LocalDate (standard JDK 8+ date API)
	v.RegisterHostClass("Ljava/time/LocalDate;", "Ljava/lang/Object;")
	newLocalDate := func(t time.Time) *vm.Object {
		return v.NewObjectWithData("Ljava/time/LocalDate;", t)
	}
	getLD := func(o *vm.Object) time.Time {
		if o != nil {
			if t, ok := o.Data.(time.Time); ok {
				return t
			}
		}
		return time.Now()
	}
	v.RegisterNative("Ljava/time/LocalDate;", "now", "()Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(time.Now())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "of", "(III)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t := time.Date(int(args[0].Int()), time.Month(args[1].Int()), int(args[2].Int()), 0, 0, 0, 0, time.UTC)
		return vm.RefVal(newLocalDate(t)), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "parse", "(Ljava/lang/CharSequence;)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t, err := time.Parse("2006-01-02", v.GoString(args[0].Ref))
		if err != nil {
			t = time.Now()
		}
		return vm.RefVal(newLocalDate(t)), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getLD(self).Format("2006-01-02"))), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getYear", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Year())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getMonthValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Month())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getDayOfMonth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Day())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "minusDays", "(J)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(getLD(self).AddDate(0, 0, -int(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "plusDays", "(J)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(getLD(self).AddDate(0, 0, int(args[0].Long())))), nil
	})

	// java.io.RandomAccessFile
	type rafState struct {
		path string
		buf  []byte
		pos  int64
	}
	v.RegisterHostClass("Ljava/io/RandomAccessFile;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/io/File;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		b, _ := e.VFS.ReadFile(p)
		self.Data = &rafState{path: p, buf: b}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		b, _ := e.VFS.ReadFile(p)
		self.Data = &rafState{path: p, buf: b}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "seek", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			r.pos = args[0].Long()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			src := args[0].Ref.ArrByte[off : off+ln]
			need := int(r.pos) + ln
			if need > len(r.buf) {
				nb := make([]byte, need)
				copy(nb, r.buf)
				r.buf = nb
			}
			copy(r.buf[r.pos:], src)
			r.pos += int64(ln)
			_ = e.VFS.WriteFile(r.path, r.buf)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "setLength", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			ln := int(args[0].Long())
			if ln < 0 {
				ln = 0
			}
			if ln < len(r.buf) {
				r.buf = r.buf[:ln]
			} else if ln > len(r.buf) {
				r.buf = append(r.buf, make([]byte, ln-len(r.buf))...)
			}
			_ = e.VFS.WriteFile(r.path, r.buf)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "length", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			return vm.LongVal(int64(len(r.buf))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			_ = e.VFS.WriteFile(r.path, r.buf)
		}
		return vm.NullVal(), nil
	})

	// java.nio.charset.* & java.nio.file.*
	v.RegisterHostClass("Ljava/nio/charset/Charset;", "Ljava/lang/Object;")
	utf8CS := v.NewObjectWithData("Ljava/nio/charset/Charset;", "UTF-8")
	v.RegisterNative("Ljava/nio/charset/Charset;", "forName", "(Ljava/lang/String;)Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(utf8CS), nil
	})
	v.RegisterNative("Ljava/nio/charset/Charset;", "defaultCharset", "()Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(utf8CS), nil
	})
	v.RegisterHostClass("Ljava/nio/charset/StandardCharsets;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "UTF_8", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "US_ASCII", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "ISO_8859_1", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))

	v.RegisterHostClass("Ljava/nio/file/Paths;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Files;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/nio/file/Paths;", "get", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/nio/file/Path;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/Path;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAllBytes", "(Ljava/nio/file/Path;)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := args[0].Ref.Data.(string)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "not found: "+p)
		}
		return vm.RefVal(v.NewByteArray(b)), nil
	})
}

func (e *Env) registerCryptoZip() {
	v := e.VM
	// java.security.MessageDigest
	v.RegisterHostClass("Ljava/security/MessageDigest;", "Ljava/lang/Object;")
	newHash := func(alg string) hash.Hash {
		switch strings.ToUpper(strings.ReplaceAll(alg, "-", "")) {
		case "SHA1":
			return sha1.New()
		case "SHA256":
			return sha256.New()
		default:
			return md5.New()
		}
	}
	v.RegisterNative("Ljava/security/MessageDigest;", "getInstance", "(Ljava/lang/String;)Ljava/security/MessageDigest;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/security/MessageDigest;", newHash(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			_, _ = h.Write(args[0].Ref.ArrByte)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			_, _ = h.Write(args[0].Ref.ArrByte[off : off+ln])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "digest", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			sum := h.Sum(nil)
			h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "digest", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			if args[0].Ref != nil {
				_, _ = h.Write(args[0].Ref.ArrByte)
			}
			sum := h.Sum(nil)
			h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			h.Reset()
		}
		return vm.NullVal(), nil
	})

	// java.math.BigInteger (commonly used for MD5 hex in Android SDKs!)
	v.RegisterHostClass("Ljava/math/BigInteger;", "Ljava/lang/Number;")
	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			self.Data = append([]byte(nil), args[1].Ref.ArrByte...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		if args[0].Int() == 16 {
			s := strings.TrimLeft(hex.EncodeToString(b), "0")
			if s == "" {
				s = "0"
			}
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString(hex.EncodeToString(b))), nil
	})

	// javax.crypto.Cipher + SecretKeySpec + IvParameterSpec + GCMParameterSpec
	v.RegisterHostClass("Ljava/security/Key;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/SecretKey;", "Ljava/lang/Object;", "Ljava/security/Key;")
	v.RegisterHostClass("Ljavax/crypto/spec/SecretKeySpec;", "Ljava/lang/Object;", "Ljavax/crypto/SecretKey;", "Ljava/security/Key;")
	v.RegisterNative("Ljavax/crypto/spec/SecretKeySpec;", "<init>", "([BLjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = append([]byte(nil), args[0].Ref.ArrByte...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/SecretKeySpec;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostClass("Ljavax/crypto/spec/IvParameterSpec;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/spec/IvParameterSpec;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = append([]byte(nil), args[0].Ref.ArrByte...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljavax/crypto/spec/GCMParameterSpec;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			self.Data = append([]byte(nil), args[1].Ref.ArrByte...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			off, ln := int(args[2].Int()), int(args[3].Int())
			if off >= 0 && off+ln <= len(args[1].Ref.ArrByte) {
				self.Data = append([]byte(nil), args[1].Ref.ArrByte[off:off+ln]...)
			}
		}
		return vm.NullVal(), nil
	})
	type cipherState struct {
		xform string
		mode  int32 // 1=encrypt, 2=decrypt
		key   []byte
		iv    []byte
		aad   []byte
	}
	v.RegisterHostClass("Ljavax/crypto/Cipher;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/Cipher;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljavax/crypto/Cipher;", &cipherState{xform: v.GoString(args[0].Ref)})), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && len(args) >= 2 {
			cs.mode = args[0].Int()
			cs.aad = nil
			if args[1].Ref != nil {
				cs.key, _ = args[1].Ref.Data.([]byte)
			}
			if len(args) >= 3 && args[2].Ref != nil {
				cs.iv, _ = args[2].Ref.Data.([]byte)
			} else if strings.Contains(strings.ToUpper(cs.xform), "GCM") {
				cs.iv = []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "getIV", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		return vm.RefVal(v.NewByteArray(cs.iv)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "getOutputSize", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		n := args[0].Int()
		if cs != nil && strings.Contains(strings.ToUpper(cs.xform), "GCM") && cs.mode == 1 {
			return vm.IntVal(n + 16), nil
		}
		return vm.IntVal(n + 16), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "updateAAD", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			cs.aad = append(cs.aad, args[0].Ref.ArrByte...)
		}
		return vm.NullVal(), nil
	})
	runCipher := func(cs *cipherState, in []byte) ([]byte, error) {
		blk, err := aes.NewCipher(cs.key)
		if err != nil {
			return in, nil
		}
		up := strings.ToUpper(cs.xform)
		if strings.Contains(up, "GCM") {
			gcm, err := cipher.NewGCM(blk)
			if err != nil {
				return in, err
			}
			iv := cs.iv
			if len(iv) != gcm.NonceSize() {
				iv = make([]byte, gcm.NonceSize())
			}
			if cs.mode == 2 {
				return gcm.Open(nil, iv, in, cs.aad)
			}
			return gcm.Seal(nil, iv, in, cs.aad), nil
		}
		if strings.Contains(up, "CTR") {
			iv := cs.iv
			if len(iv) != aes.BlockSize {
				iv = make([]byte, aes.BlockSize)
			}
			out := make([]byte, len(in))
			cipher.NewCTR(blk, iv).XORKeyStream(out, in)
			return out, nil
		}
		if strings.Contains(up, "ECB") {
			if len(in)%aes.BlockSize != 0 {
				pad := aes.BlockSize - (len(in) % aes.BlockSize)
				in = append(append([]byte(nil), in...), bytes.Repeat([]byte{byte(pad)}, pad)...)
			}
			out := make([]byte, len(in))
			for off := 0; off < len(in); off += aes.BlockSize {
				if cs.mode == 2 {
					blk.Decrypt(out[off:off+aes.BlockSize], in[off:off+aes.BlockSize])
				} else {
					blk.Encrypt(out[off:off+aes.BlockSize], in[off:off+aes.BlockSize])
				}
			}
			return out, nil
		}
		iv := cs.iv
		if len(iv) != aes.BlockSize {
			iv = make([]byte, aes.BlockSize)
		}
		noPad := strings.Contains(up, "NOPADDING")
		if cs.mode == 2 {
			if len(in)%aes.BlockSize != 0 || len(in) == 0 {
				return in, nil
			}
			out := make([]byte, len(in))
			cipher.NewCBCDecrypter(blk, iv).CryptBlocks(out, in)
			if !noPad {
				pad := int(out[len(out)-1])
				if pad > 0 && pad <= aes.BlockSize && pad <= len(out) {
					out = out[:len(out)-pad]
				}
			}
			return out, nil
		}
		src := in
		if !noPad {
			pad := aes.BlockSize - (len(in) % aes.BlockSize)
			src = append(append([]byte(nil), in...), bytes.Repeat([]byte{byte(pad)}, pad)...)
		}
		out := make([]byte, len(src))
		cipher.NewCBCEncrypter(blk, iv).CryptBlocks(out, src)
		return out, nil
	}
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || len(cs.key) == 0 {
			return args[0], nil
		}
		out, err := runCipher(cs, args[0].Ref.ArrByte)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || len(cs.key) == 0 {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		out, err := runCipher(cs, args[0].Ref.ArrByte[off:off+ln])
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII[BI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || args[3].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln, outOff := int(args[1].Int()), int(args[2].Int()), int(args[4].Int())
		in := args[0].Ref.ArrByte[off : off+ln]
		out, err := runCipher(cs, in)
		if err != nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		n := copy(args[3].Ref.ArrByte[outOff:], out)
		return vm.IntVal(int32(n)), nil
	})

	// java.util.zip.{CRC32, GZIPInputStream, GZIPOutputStream}
	v.RegisterHostClass("Ljava/util/zip/CRC32;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/CRC32;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = uint32(0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		if args[0].Ref != nil {
			cur = crc32.Update(cur, crc32.IEEETable, args[0].Ref.ArrByte)
			self.Data = cur
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "getValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		return vm.LongVal(int64(cur)), nil
	})
	v.RegisterHostClass("Ljava/util/zip/GZIPInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/util/zip/GZIPInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if is, ok := args[0].Ref.Data.(interface{ Read([]byte) (int, error) }); ok {
				if gr, err := gzip.NewReader(is); err == nil {
					self.Data = gr
				}
			}
		}
		return vm.NullVal(), nil
	})

	// java.nio.ByteOrder & java.nio.ByteBuffer
	v.RegisterHostClass("Ljava/nio/ByteOrder;", "Ljava/lang/Object;")
	boBig := v.NewObjectWithData("Ljava/nio/ByteOrder;", "BIG_ENDIAN")
	boLittle := v.NewObjectWithData("Ljava/nio/ByteOrder;", "LITTLE_ENDIAN")
	v.RegisterStaticField("Ljava/nio/ByteOrder;", "BIG_ENDIAN", "Ljava/nio/ByteOrder;", vm.RefVal(boBig))
	v.RegisterStaticField("Ljava/nio/ByteOrder;", "LITTLE_ENDIAN", "Ljava/nio/ByteOrder;", vm.RefVal(boLittle))
	v.RegisterNative("Ljava/nio/ByteOrder;", "nativeOrder", "()Ljava/nio/ByteOrder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(boLittle), nil
	})

	type byteBuf struct {
		arr   *vm.Object
		pos   int
		lim   int
		cap   int
		order *vm.Object
	}
	getBB := func(o *vm.Object) *byteBuf {
		if o == nil {
			return &byteBuf{order: boBig}
		}
		if b, ok := o.Data.(*byteBuf); ok && b != nil {
			return b
		}
		b := &byteBuf{order: boBig}
		o.Data = b
		return b
	}
	v.RegisterHostClass("Ljava/nio/Buffer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/ByteBuffer;", "Ljava/nio/Buffer;")
	v.RegisterNative("Ljava/nio/ByteBuffer;", "allocate", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		arr := v.NewArray("[B", n)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, lim: n, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		n := 0
		if arr != nil {
			n = arr.ArrLen
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, lim: n, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "wrap", "([BII)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		n := 0
		if arr != nil {
			n = arr.ArrLen
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, pos: off, lim: off + ln, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "array", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getBB(self).arr), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "hasArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getBB(self).arr != nil), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "arrayOffset", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Ljava/nio/Buffer;", "position", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(int32(getBB(self).pos)), nil })
	v.RegisterNative("Ljava/nio/Buffer;", "limit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(int32(getBB(self).lim)), nil })
	v.RegisterNative("Ljava/nio/Buffer;", "remaining", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		return vm.IntVal(int32(b.lim - b.pos)), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "hasRemaining", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		return vm.BoolVal(b.pos < b.lim), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "flip", "()Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		b.lim = b.pos
		b.pos = 0
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "flip", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		b.lim = b.pos
		b.pos = 0
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "order", "(Ljava/nio/ByteOrder;)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBB(self).order = args[0].Ref
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		src := args[0].Ref
		if b.arr != nil && src != nil {
			n := copy(b.arr.ArrByte[b.pos:b.lim], src.ArrByte)
			b.pos += n
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "(B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos < b.lim {
			b.arr.ArrByte[b.pos] = byte(args[0].Int())
			b.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putInt", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos+4 <= b.lim {
			u := uint32(args[0].Int())
			if b.order == boLittle {
				b.arr.ArrByte[b.pos] = byte(u)
				b.arr.ArrByte[b.pos+1] = byte(u >> 8)
				b.arr.ArrByte[b.pos+2] = byte(u >> 16)
				b.arr.ArrByte[b.pos+3] = byte(u >> 24)
			} else {
				b.arr.ArrByte[b.pos] = byte(u >> 24)
				b.arr.ArrByte[b.pos+1] = byte(u >> 16)
				b.arr.ArrByte[b.pos+2] = byte(u >> 8)
				b.arr.ArrByte[b.pos+3] = byte(u)
			}
			b.pos += 4
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr == nil || b.pos+4 > b.lim {
			return vm.IntVal(0), nil
		}
		var u uint32
		if b.order == boLittle {
			u = uint32(b.arr.ArrByte[b.pos]) | uint32(b.arr.ArrByte[b.pos+1])<<8 | uint32(b.arr.ArrByte[b.pos+2])<<16 | uint32(b.arr.ArrByte[b.pos+3])<<24
		} else {
			u = uint32(b.arr.ArrByte[b.pos])<<24 | uint32(b.arr.ArrByte[b.pos+1])<<16 | uint32(b.arr.ArrByte[b.pos+2])<<8 | uint32(b.arr.ArrByte[b.pos+3])
		}
		b.pos += 4
		return vm.IntVal(int32(u)), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		dst := args[0].Ref
		if b.arr != nil && dst != nil {
			n := copy(dst.ArrByte, b.arr.ArrByte[b.pos:b.lim])
			b.pos += n
		}
		return vm.RefVal(self), nil
	})

	// java.security.AccessController & sun.misc.Unsafe (for Protobuf / Tink / EncryptedSharedPreferences)
	v.RegisterHostClass("Ljava/security/AccessController;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/AccessController;", "doPrivileged", "(Ljava/security/PrivilegedExceptionAction;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return v.CallVirtual(args[0].Ref, "run", "()Ljava/lang/Object;")
	})
	v.RegisterNative("Ljava/security/AccessController;", "doPrivileged", "(Ljava/security/PrivilegedAction;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return v.CallVirtual(args[0].Ref, "run", "()Ljava/lang/Object;")
	})

	v.RegisterHostClass("Lsun/misc/Unsafe;", "Ljava/lang/Object;")
	unsafeObj := v.NewObject("Lsun/misc/Unsafe;")
	v.RegisterStaticField("Lsun/misc/Unsafe;", "theUnsafe", "Lsun/misc/Unsafe;", vm.RefVal(unsafeObj))
	var nextFieldOff int64 = 100
	fieldOffMap := map[int64]string{}
	fieldNameOff := map[string]int64{}
	v.RegisterNative("Lsun/misc/Unsafe;", "objectFieldOffset", "(Ljava/lang/reflect/Field;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		f, _ := args[0].Ref.Data.(*vm.Field)
		if f == nil {
			return vm.LongVal(0), nil
		}
		if off, ok := fieldNameOff[f.Name]; ok {
			return vm.LongVal(off), nil
		}
		off := nextFieldOff
		nextFieldOff += 8
		fieldNameOff[f.Name] = off
		fieldOffMap[off] = f.Name
		return vm.LongVal(off), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "arrayBaseOffset", "(Ljava/lang/Class;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(16), nil })
	v.RegisterNative("Lsun/misc/Unsafe;", "arrayIndexScale", "(Ljava/lang/Class;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				switch c.Descriptor {
				case "[B", "[Z":
					return vm.IntVal(1), nil
				case "[S", "[C":
					return vm.IntVal(2), nil
				case "[I", "[F":
					return vm.IntVal(4), nil
				case "[J", "[D":
					return vm.IntVal(8), nil
				default:
					return vm.IntVal(8), nil
				}
			}
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "allocateInstance", "(Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				return vm.RefVal(v.NewObject(c.Descriptor)), nil
			}
		}
		return vm.NullVal(), nil
	})
	unsafeGetObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrRef != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrRef) {
					return vm.RefVal(o.ArrRef[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return o.GetField(fn), nil
			}
		}
		return vm.NullVal(), nil
	}
	unsafePutObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrRef != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrRef) {
					o.ArrRef[idx] = args[2].Ref
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.ArrInt) {
					return vm.IntVal(int32(o.ArrInt[idx])), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.IntVal(o.GetField(fn).Int()), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.ArrInt) {
					o.ArrInt[idx] = int64(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrInt) {
					return vm.LongVal(o.ArrInt[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.LongVal(o.GetField(fn).Long()), nil
			}
		}
		return vm.LongVal(0), nil
	}
	unsafePutLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrInt) {
					o.ArrInt[idx] = args[2].Long()
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "getObject", "(Ljava/lang/Object;J)Ljava/lang/Object;", unsafeGetObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "getObjectVolatile", "(Ljava/lang/Object;J)Ljava/lang/Object;", unsafeGetObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putObjectVolatile", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "getInt", "(Ljava/lang/Object;J)I", unsafeGetInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "getIntVolatile", "(Ljava/lang/Object;J)I", unsafeGetInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putInt", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putIntVolatile", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedInt", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "getLong", "(Ljava/lang/Object;J)J", unsafeGetLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "getLongVolatile", "(Ljava/lang/Object;J)J", unsafeGetLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putLong", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putLongVolatile", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedLong", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapObject", "(Ljava/lang/Object;JLjava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetObj(v, self, args[:2])
		if cur.Ref == args[2].Ref {
			_, _ = unsafePutObj(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapInt", "(Ljava/lang/Object;JII)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetInt(v, self, args[:2])
		if cur.Int() == args[2].Int() {
			_, _ = unsafePutInt(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapLong", "(Ljava/lang/Object;JJJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetLong(v, self, args[:2])
		if cur.Long() == args[2].Long() {
			_, _ = unsafePutLong(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndAddInt", "(Ljava/lang/Object;JI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetInt(v, self, args[:2])
		_, _ = unsafePutInt(v, self, []vm.Val{args[0], args[1], vm.IntVal(cur.Int() + args[2].Int())})
		return cur, nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndAddLong", "(Ljava/lang/Object;JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetLong(v, self, args[:2])
		_, _ = unsafePutLong(v, self, []vm.Val{args[0], args[1], vm.LongVal(cur.Long() + args[2].Long())})
		return cur, nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndSetObject", "(Ljava/lang/Object;JLjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetObj(v, self, args[:2])
		_, _ = unsafePutObj(v, self, args)
		return cur, nil
	})
	for _, fence := range []string{"loadFence", "storeFence", "fullFence"} {
		v.RegisterNative("Lsun/misc/Unsafe;", fence, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "getFloat", "(Ljava/lang/Object;J)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.ArrInt) {
					return vm.IntVal(int32(o.ArrInt[idx])), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.FloatVal(o.GetField(fn).Float()), nil
			}
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putFloat", "(Ljava/lang/Object;JF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.ArrInt) {
					o.ArrInt[idx] = int64(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getDouble", "(Ljava/lang/Object;J)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrInt) {
					return vm.LongVal(o.ArrInt[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.DoubleVal(o.GetField(fn).Double()), nil
			}
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putDouble", "(Ljava/lang/Object;JD)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.ArrInt != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.ArrInt) {
					o.ArrInt[idx] = args[2].Long()
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getBoolean", "(Ljava/lang/Object;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			if fn, ok := fieldOffMap[args[1].Long()]; ok {
				return vm.BoolVal(o.GetField(fn).Bool()), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putBoolean", "(Ljava/lang/Object;JZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			if fn, ok := fieldOffMap[args[1].Long()]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getByte", "(Ljava/lang/Object;J)B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.ArrByte) {
					return vm.IntVal(int32(int8(o.ArrByte[idx]))), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.IntVal(int32(int8(o.GetField(fn).Int()))), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putByte", "(Ljava/lang/Object;JB)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.ArrByte) {
					o.ArrByte[idx] = byte(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})

	// java.util.logging.{Logger, Level}
	v.RegisterHostClass("Ljava/util/logging/Level;", "Ljava/lang/Object;")
	for _, lv := range []string{"SEVERE", "WARNING", "INFO", "CONFIG", "FINE", "FINER", "FINEST", "ALL", "OFF"} {
		lo := v.NewObject("Ljava/util/logging/Level;")
		lo.SetField("name", vm.RefVal(v.NewString(lv)))
		v.RegisterStaticField("Ljava/util/logging/Level;", lv, "Ljava/util/logging/Level;", vm.RefVal(lo))
	}
	v.RegisterHostClass("Ljava/util/logging/Logger;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/logging/Logger;", "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lg := v.NewObject("Ljava/util/logging/Logger;")
		lg.SetField("name", args[0])
		return vm.RefVal(lg), nil
	})
	v.RegisterNative("Ljava/util/logging/Logger;", "log", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(self.GetField("name").Ref)
		msg := ""
		if len(args) >= 2 {
			msg = v.GoString(args[1].Ref)
		}
		if len(args) >= 3 && args[2].Ref != nil {
			msg += " (" + v.GoString(args[2].Ref) + ")"
		}
		v.Log("[jul/%s] %s", name, msg)
		return vm.NullVal(), nil
	})
	for _, m := range []string{"severe", "warning", "info", "fine"} {
		v.RegisterNative("Ljava/util/logging/Logger;", m, "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			v.Log("[jul/%s] %s", v.GoString(self.GetField("name").Ref), v.GoString(args[0].Ref))
			return vm.NullVal(), nil
		})
	}
}
