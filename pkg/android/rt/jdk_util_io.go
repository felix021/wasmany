package rt

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"io"
	"math"
	mrand "math/rand"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type javaList struct {
	mu       sync.RWMutex
	items    []*vm.Object
	waiters  []*vm.Object
	ownerObj *vm.Object
	cmp      *vm.Object
	isPrio   bool
}

type javaMapEntry struct {
	key  *vm.Object
	val  *vm.Object
	hash int32
}

type javaMap struct {
	mu      sync.RWMutex
	entries []javaMapEntry
	buckets map[int32][]int
}

type vfsFileReader struct {
	vfs  *VFS
	path string
	pos  int
}

func (r *vfsFileReader) Read(p []byte) (int, error) {
	b, ok := r.vfs.ReadFileView(r.path)
	if !ok || r.pos >= len(b) {
		return 0, io.EOF
	}
	n := copy(p, b[r.pos:])
	r.pos += n
	return n, nil
}

func (r *vfsFileReader) Len() int {
	b, ok := r.vfs.ReadFileView(r.path)
	if !ok || r.pos >= len(b) {
		return 0
	}
	return len(b) - r.pos
}

type dexISReader struct {
	vm  *vm.VM
	obj *vm.Object
}

func (d *dexISReader) Read(p []byte) (int, error) {
	if d == nil || d.vm == nil || d.obj == nil || len(p) == 0 {
		return 0, io.EOF
	}
	arr := d.vm.NewByteArray(make([]byte, len(p)))
	res, exc := d.vm.CallVirtual(d.obj, "read", "([BII)I", vm.RefVal(arr), vm.IntVal(0), vm.IntVal(int32(len(p))))
	if exc != nil {
		return 0, fmt.Errorf("%s", d.vm.FormatException(exc))
	}
	n := int(res.Int())
	if n < 0 {
		return 0, io.EOF
	}
	if n == 0 {
		return 0, nil
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p[:n], arr.Bytes()[:n])
	return n, nil
}

func javaStringHash(s string) int32 {
	var h int32
	for _, r := range s {
		if r <= 0xFFFF {
			h = 31*h + int32(r)
		} else {
			r2 := r - 0x10000
			h = 31*h + int32(0xD800+(r2>>10))
			h = 31*h + int32(0xDC00+(r2&0x3FF))
		}
	}
	return h
}

func (m *javaMap) keyHash(v *vm.VM, k *vm.Object) int32 {
	if k == nil {
		return 0
	}
	if s, ok := k.Data.(string); ok {
		return javaStringHash(s)
	}
	if k.Class != nil && k.Class.Descriptor == "Ljava/lang/Class;" {
		return int32(k.ID)
	}
	res, exc := v.CallVirtual(k, "hashCode", "()I")
	if exc != nil {
		return int32(k.ID)
	}
	return res.Int()
}

func (m *javaMap) ensureBucketsLocked() {
	if m.buckets != nil {
		return
	}
	m.buckets = make(map[int32][]int, len(m.entries))
	for i, e := range m.entries {
		m.buckets[e.hash] = append(m.buckets[e.hash], i)
	}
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
	h := m.keyHash(v, k)
	m.mu.Lock()
	if len(m.entries) == 0 {
		m.mu.Unlock()
		return nil, false
	}
	m.ensureBucketsLocked()
	idxs := append([]int(nil), m.buckets[h]...)
	cand := make([]javaMapEntry, 0, len(idxs))
	for _, idx := range idxs {
		if idx < len(m.entries) {
			cand = append(cand, m.entries[idx])
		}
	}
	m.mu.Unlock()
	for _, e := range cand {
		if m.keyEq(v, e.key, k) {
			return e.val, true
		}
	}
	return nil, false
}

func (m *javaMap) put(v *vm.VM, k, val *vm.Object) *vm.Object {
	h := m.keyHash(v, k)
	m.mu.Lock()
	m.ensureBucketsLocked()
	idxs := append([]int(nil), m.buckets[h]...)
	candKeys := make([]*vm.Object, len(idxs))
	for j, idx := range idxs {
		if idx < len(m.entries) {
			candKeys[j] = m.entries[idx].key
		}
	}
	m.mu.Unlock()
	for j, ck := range candKeys {
		if m.keyEq(v, ck, k) {
			m.mu.Lock()
			idx := idxs[j]
			if idx < len(m.entries) && m.entries[idx].key == ck {
				old := m.entries[idx].val
				m.entries[idx].val = val
				m.mu.Unlock()
				return old
			}
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	m.ensureBucketsLocked()
	idx := len(m.entries)
	m.entries = append(m.entries, javaMapEntry{key: k, val: val, hash: h})
	m.buckets[h] = append(m.buckets[h], idx)
	m.mu.Unlock()
	return nil
}

func (m *javaMap) remove(v *vm.VM, k *vm.Object) *vm.Object {
	h := m.keyHash(v, k)
	m.mu.Lock()
	if len(m.entries) == 0 {
		m.mu.Unlock()
		return nil
	}
	m.ensureBucketsLocked()
	idxs := append([]int(nil), m.buckets[h]...)
	candKeys := make([]*vm.Object, len(idxs))
	for j, idx := range idxs {
		if idx < len(m.entries) {
			candKeys[j] = m.entries[idx].key
		}
	}
	m.mu.Unlock()
	for j, ck := range candKeys {
		if m.keyEq(v, ck, k) {
			m.mu.Lock()
			idx := idxs[j]
			if idx < len(m.entries) && m.entries[idx].key == ck {
				old := m.entries[idx].val
				m.entries = append(m.entries[:idx], m.entries[idx+1:]...)
				m.buckets = nil
				m.mu.Unlock()
				return old
			}
			m.mu.Unlock()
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
		v.RegisterHostInterface(ic)
	}

	v.RegisterHostClass("Ljava/util/ListIterator;", "Ljava/lang/Object;", "Ljava/util/Iterator;")
	// Iterator & Enumeration & ListIterator
	v.RegisterHostClass("Ljava/util/SimpleIterator;", "Ljava/lang/Object;", "Ljava/util/ListIterator;", "Ljava/util/Iterator;", "Ljava/util/Enumeration;")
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
	v.RegisterNative("Ljava/util/SimpleIterator;", "hasPrevious", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		return vm.BoolVal(it != nil && it.pos > 0), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "previous", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		if it == nil || it.pos <= 0 || it.pos > len(it.items) {
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "bof")
		}
		it.pos--
		return vm.RefVal(it.items[it.pos]), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "nextIndex", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		if it == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(it.pos)), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "previousIndex", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		it, _ := self.Data.(*javaIter)
		if it == nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(it.pos - 1)), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "set", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/SimpleIterator;", "add", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
			if l.ownerObj == nil {
				l.ownerObj = self
			}
			return l
		}
		l := &javaList{ownerObj: self}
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
				if v.LookupVirtual(obj.Class, "iterator", "()Ljava/util/Iterator;") != nil {
					itVal, ex2 := v.CallVirtual(obj, "iterator", "()Ljava/util/Iterator;")
					if ex2 == nil && itVal.Ref != nil {
						out := make([]*vm.Object, 0, n)
						for len(out) < n+64 {
							hn, ex3 := v.CallVirtual(itVal.Ref, "hasNext", "()Z")
							if ex3 != nil || !hn.Bool() {
								break
							}
							nx, ex4 := v.CallVirtual(itVal.Ref, "next", "()Ljava/lang/Object;")
							if ex4 != nil {
								break
							}
							out = append(out, nx.Ref)
						}
						return out
					}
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
		"Ljava/util/AbstractCollection;", "Ljava/util/AbstractList;", "Ljava/util/AbstractQueue;",
		"Ljava/util/Set;", "Ljava/util/AbstractSet;",
		"Ljava/util/ArrayList;", "Ljava/util/LinkedList;", "Ljava/util/Vector;",
		"Ljava/util/Stack;", "Ljava/util/concurrent/CopyOnWriteArrayList;",
		"Ljava/util/HashSet;", "Ljava/util/LinkedHashSet;", "Ljava/util/TreeSet;",
		"Ljava/util/EnumSet;",
		"Ljava/util/concurrent/CopyOnWriteArraySet;",
		"Ljava/util/PriorityQueue;",
		"Ljava/util/concurrent/LinkedBlockingQueue;", "Ljava/util/concurrent/ArrayBlockingQueue;",
		"Ljava/util/concurrent/PriorityBlockingQueue;", "Ljava/util/concurrent/SynchronousQueue;",
		"Ljava/util/concurrent/LinkedBlockingDeque;", "Ljava/util/concurrent/DelayQueue;",
		"Ljava/util/concurrent/ConcurrentLinkedQueue;", "Ljava/util/concurrent/ConcurrentLinkedDeque;",
		"Ljava/util/ArrayDeque;",
	}
	wakeOneWaiter := func(l *javaList) {
		if l.ownerObj != nil {
			v.NotifyMonitor(l.ownerObj, false)
		}
		l.mu.Lock()
		var th *vm.Object
		if len(l.waiters) > 0 {
			th = l.waiters[0]
			l.waiters = l.waiters[1:]
		}
		l.mu.Unlock()
		if th != nil {
			v.PostBg(0, func() {
				prev := e.ActiveThread
				e.ActiveThread = th
				defer func() { e.ActiveThread = prev }()
				_, exc := v.CallVirtual(th, "run", "()V")
				if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
					v.Log("[thread-exc] %s: %s", th.Class.Descriptor, v.FormatException(exc))
				}
			})
		}
	}
	insertQueueItem := func(l *javaList, item *vm.Object) {
		l.mu.Lock()
		if l.isPrio && len(l.items) > 0 && item != nil {
			idx := len(l.items)
			for i, existing := range l.items {
				var cmpRes vm.Val
				var exc *vm.Object
				if l.cmp != nil {
					cmpRes, exc = v.CallVirtual(l.cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(item), vm.RefVal(existing))
				} else {
					cmpRes, exc = v.CallVirtual(item, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(existing))
				}
				if exc == nil && cmpRes.Int() < 0 {
					idx = i
					break
				}
			}
			l.items = append(l.items, nil)
			copy(l.items[idx+1:], l.items[idx:])
			l.items[idx] = item
		} else {
			l.items = append(l.items, item)
		}
		l.mu.Unlock()
		wakeOneWaiter(l)
	}
	v.RegisterHostInterface("Ljava/lang/Iterable;")
	v.RegisterHostInterface("Ljava/util/Collection;", "Ljava/lang/Iterable;")
	v.RegisterHostInterface("Ljava/util/List;", "Ljava/util/Collection;")
	v.RegisterHostInterface("Ljava/util/Set;", "Ljava/util/Collection;")
	v.RegisterHostInterface("Ljava/util/Queue;", "Ljava/util/Collection;")
	v.RegisterHostInterface("Ljava/util/Deque;", "Ljava/util/Queue;")
	v.RegisterHostInterface("Ljava/util/Map;")
	v.RegisterHostInterface("Ljava/util/SortedMap;", "Ljava/util/Map;")
	v.RegisterHostInterface("Ljava/util/NavigableMap;", "Ljava/util/SortedMap;")
	v.RegisterHostInterface("Ljava/util/concurrent/ConcurrentMap;", "Ljava/util/Map;")
	v.RegisterHostInterface("Ljava/util/concurrent/locks/Lock;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantLock;", "Ljava/lang/Object;", "Ljava/util/concurrent/locks/Lock;", "Ljava/io/Serializable;")
	for _, cls := range listClasses {
		isSet := strings.Contains(cls, "Set")
		isPrio := strings.Contains(cls, "Priority")
		ifaces := []string{"Ljava/util/List;", "Ljava/util/Collection;", "Ljava/lang/Iterable;", "Ljava/util/Queue;", "Ljava/util/Deque;", "Ljava/util/concurrent/BlockingQueue;"}
		if isSet {
			ifaces = []string{"Ljava/util/Set;", "Ljava/util/Collection;", "Ljava/lang/Iterable;", "Ljava/util/SortedSet;", "Ljava/util/NavigableSet;"}
		}
		v.RegisterHostClass(cls, "Ljava/lang/Object;", ifaces...)
		v.RegisterNative(cls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := &javaList{isPrio: isPrio}
			if len(args) == 1 && args[0].Ref != nil {
				if isPrio && args[0].Ref.Class != nil && !strings.Contains(args[0].Ref.Class.Descriptor, "List") && !strings.Contains(args[0].Ref.Class.Descriptor, "Set") && !strings.Contains(args[0].Ref.Class.Descriptor, "Queue") && v.LookupVirtual(args[0].Ref.Class, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I") != nil {
					l.cmp = args[0].Ref
				} else {
					l.items = readListItems(v, args[0].Ref)
				}
			} else if len(args) >= 2 && args[1].Ref != nil && isPrio {
				l.cmp = args[1].Ref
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
		v.RegisterNative(cls, "listIterator", "()Ljava/util/ListIterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items := readListItems(v, self)
			return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: items, pos: 0})), nil
		})
		v.RegisterNative(cls, "listIterator", "(I)Ljava/util/ListIterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items := readListItems(v, self)
			pos := int(args[0].Int())
			if pos < 0 {
				pos = 0
			}
			if pos > len(items) {
				pos = len(items)
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: items, pos: pos})), nil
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
			if isSet {
				l.mu.Lock()
				for _, it := range l.items {
					if it == args[0].Ref || (it != nil && args[0].Ref != nil && v.GoString(it) == v.GoString(args[0].Ref)) {
						l.mu.Unlock()
						return vm.BoolVal(false), nil
					}
				}
				l.items = append(l.items, args[0].Ref)
				l.mu.Unlock()
				return vm.BoolVal(true), nil
			}
			insertQueueItem(l, args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "addIfAbsent", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			for _, it := range l.items {
				if objEq(v, it, args[0].Ref) {
					l.mu.Unlock()
					return vm.BoolVal(false), nil
				}
			}
			l.items = append(l.items, args[0].Ref)
			l.mu.Unlock()
			wakeOneWaiter(l)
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
		v.RegisterNative(cls, "containsAll", "(Ljava/util/Collection;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.BoolVal(false), nil
			}
			mine := readListItems(v, self)
			for _, want := range readListItems(v, args[0].Ref) {
				found := false
				for _, it := range mine {
					if objEq(v, it, want) {
						found = true
						break
					}
				}
				if !found {
					return vm.BoolVal(false), nil
				}
			}
			return vm.BoolVal(true), nil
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
			copy(arr.Refs(), cp)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(cls, "toArray", "([Ljava/lang/Object;)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			arr := args[0].Ref
			if arr == nil || arr.Len() < len(l.items) {
				desc := "[Ljava/lang/Object;"
				if arr != nil && arr.Class != nil {
					desc = arr.Class.Descriptor
				}
				arr = v.NewArray(desc, len(l.items))
			}
			copy(arr.Refs(), l.items)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(cls, "offer", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			insertQueueItem(getList(self), args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "offer", "(Ljava/lang/Object;JLjava/util/concurrent/TimeUnit;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			insertQueueItem(getList(self), args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "put", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			insertQueueItem(getList(self), args[0].Ref)
			return vm.NullVal(), nil
		})
		popFirst := func(l *javaList) (*vm.Object, bool) {
			l.mu.Lock()
			defer l.mu.Unlock()
			if len(l.items) == 0 {
				return nil, false
			}
			first := l.items[0]
			l.items = l.items[1:]
			return first, true
		}
		v.RegisterNative(cls, "poll", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if first, ok := popFirst(getList(self)); ok {
				return vm.RefVal(first), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "poll", "(JLjava/util/concurrent/TimeUnit;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			if first, ok := popFirst(l); ok {
				return vm.RefVal(first), nil
			}
			if v.HasGIL() && len(args) >= 2 && args[0].Long() > 0 {
				ms := args[0].Long()
				if args[1].Ref != nil {
					if mv, exc := v.CallVirtual(args[1].Ref, "toMillis", "(J)J", args[0]); exc == nil {
						ms = mv.Long()
					}
				}
				if ms > 0 {
					deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
					for {
						if first, ok := popFirst(l); ok {
							return vm.RefVal(first), nil
						}
						rem := time.Until(deadline).Milliseconds()
						if rem <= 0 {
							break
						}
						if v.WaitMonitor(self, rem) {
							return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
						}
					}
				}
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "take", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			if first, ok := popFirst(l); ok {
				return vm.RefVal(first), nil
			}
			if v.HasGIL() && e.ActiveThread != nil && e.ActiveThread != e.MainThread {
				for {
					if first, ok := popFirst(l); ok {
						return vm.RefVal(first), nil
					}
					if v.WaitMonitor(self, 0) {
						return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
					}
				}
			}
			if e.ActiveThread != nil && e.ActiveThread != e.MainThread {
				l.mu.Lock()
				dup := false
				for _, w := range l.waiters {
					if w == e.ActiveThread {
						dup = true
						break
					}
				}
				if !dup && len(l.waiters) < 32 {
					l.waiters = append(l.waiters, e.ActiveThread)
				}
				l.mu.Unlock()
			}
			return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "cooperative blocking queue yield")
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
		v.RegisterNative(cls, "element", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
			}
			return vm.RefVal(l.items[0]), nil
		})
		v.RegisterNative(cls, "remove", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if first, ok := popFirst(getList(self)); ok {
				return vm.RefVal(first), nil
			}
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
		})
		v.RegisterNative(cls, "addFirst", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			l.items = append([]*vm.Object{args[0].Ref}, l.items...)
			l.mu.Unlock()
			wakeOneWaiter(l)
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "offerFirst", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			l.items = append([]*vm.Object{args[0].Ref}, l.items...)
			l.mu.Unlock()
			wakeOneWaiter(l)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "addLast", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			insertQueueItem(getList(self), args[0].Ref)
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "offerLast", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			insertQueueItem(getList(self), args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "pollFirst", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if first, ok := popFirst(getList(self)); ok {
				return vm.RefVal(first), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "pollLast", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			if len(l.items) == 0 {
				return vm.NullVal(), nil
			}
			last := l.items[len(l.items)-1]
			l.items = l.items[:len(l.items)-1]
			return vm.RefVal(last), nil
		})
		v.RegisterNative(cls, "removeFirst", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if first, ok := popFirst(getList(self)); ok {
				return vm.RefVal(first), nil
			}
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
		})
		v.RegisterNative(cls, "removeLast", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			if len(l.items) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
			}
			last := l.items[len(l.items)-1]
			l.items = l.items[:len(l.items)-1]
			return vm.RefVal(last), nil
		})
		v.RegisterNative(cls, "peekFirst", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), nil
			}
			return vm.RefVal(l.items[0]), nil
		})
		v.RegisterNative(cls, "peekLast", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), nil
			}
			return vm.RefVal(l.items[len(l.items)-1]), nil
		})
		v.RegisterNative(cls, "getFirst", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
			}
			return vm.RefVal(l.items[0]), nil
		})
		v.RegisterNative(cls, "getLast", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.RLock()
			defer l.mu.RUnlock()
			if len(l.items) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
			}
			return vm.RefVal(l.items[len(l.items)-1]), nil
		})
		v.RegisterNative(cls, "push", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			l.mu.Lock()
			l.items = append([]*vm.Object{args[0].Ref}, l.items...)
			l.mu.Unlock()
			wakeOneWaiter(l)
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "pop", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if first, ok := popFirst(getList(self)); ok {
				return vm.RefVal(first), nil
			}
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty")
		})
		v.RegisterNative(cls, "drainTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			maxN := -1
			if len(args) >= 2 {
				maxN = int(args[1].Int())
			}
			l.mu.Lock()
			n := len(l.items)
			if maxN >= 0 && maxN < n {
				n = maxN
			}
			drained := append([]*vm.Object(nil), l.items[:n]...)
			l.items = l.items[n:]
			l.mu.Unlock()
			if len(args) > 0 && args[0].Ref != nil {
				for _, it := range drained {
					_, _ = v.CallVirtual(args[0].Ref, "add", "(Ljava/lang/Object;)Z", vm.RefVal(it))
				}
			}
			return vm.IntVal(int32(len(drained))), nil
		})
		v.RegisterNative(cls, "remainingCapacity", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(0x7fffffff), nil
		})
		v.RegisterNative(cls, "removeAll", "(Ljava/util/Collection;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.BoolVal(false), nil
			}
			rm := readListItems(v, args[0].Ref)
			l := getList(self)
			l.mu.Lock()
			defer l.mu.Unlock()
			changed := false
			out := l.items[:0]
			for _, it := range l.items {
				hit := false
				for _, r := range rm {
					if objEq(v, it, r) {
						hit = true
						break
					}
				}
				if hit {
					changed = true
				} else {
					out = append(out, it)
				}
			}
			l.items = out
			return vm.BoolVal(changed), nil
		})
		v.RegisterNative(cls, "lastIndexOf", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items := readListItems(v, self)
			for i := len(items) - 1; i >= 0; i-- {
				if objEq(v, items[i], args[0].Ref) {
					return vm.IntVal(int32(i)), nil
				}
			}
			return vm.IntVal(-1), nil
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

	// Map$Entry implementations
	for _, entryCls := range []string{"Ljava/util/SimpleEntry;", "Ljava/util/AbstractMap$SimpleEntry;", "Ljava/util/AbstractMap$SimpleImmutableEntry;"} {
		v.RegisterHostClass(entryCls, "Ljava/lang/Object;", "Ljava/util/Map$Entry;")
		v.RegisterNative(entryCls, "<init>", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("key", args[0])
			self.SetField("value", args[1])
			return vm.NullVal(), nil
		})
		v.RegisterNative(entryCls, "getKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("key"), nil
		})
		v.RegisterNative(entryCls, "getValue", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("value"), nil
		})
		v.RegisterNative(entryCls, "setValue", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			old := self.GetField("value")
			self.SetField("value", args[0])
			return old, nil
		})
	}

	// Map classes backed by *javaMap
	getMap := func(self *vm.Object) *javaMap {
		if m, ok := self.Data.(*javaMap); ok {
			return m
		}
		m := &javaMap{}
		self.Data = m
		return m
	}
	v.RegisterHostClass("Ljava/util/Dictionary;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Dictionary;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, ok := self.Data.(*javaMap); !ok {
			self.Data = &javaMap{}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getMap(self).put(v, args[0].Ref, args[1].Ref)), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val, _ := getMap(self).get(v, args[0].Ref)
		return vm.RefVal(val), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getMap(self).remove(v, args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := getMap(self)
		m.mu.RLock()
		n := len(m.entries)
		m.mu.RUnlock()
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := getMap(self)
		m.mu.RLock()
		empty := len(m.entries) == 0
		m.mu.RUnlock()
		return vm.BoolVal(empty), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "keys", "()Ljava/util/Enumeration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := getMap(self)
		m.mu.RLock()
		items := make([]*vm.Object, len(m.entries))
		for i, ent := range m.entries {
			items[i] = ent.key
		}
		m.mu.RUnlock()
		return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: items})), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "elements", "()Ljava/util/Enumeration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := getMap(self)
		m.mu.RLock()
		items := make([]*vm.Object, len(m.entries))
		for i, ent := range m.entries {
			items[i] = ent.val
		}
		m.mu.RUnlock()
		return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: items})), nil
	})
	mapClasses := []string{
		"Ljava/util/AbstractMap;", "Ljava/util/HashMap;", "Ljava/util/LinkedHashMap;",
		"Ljava/util/Hashtable;", "Ljava/util/Properties;", "Ljava/util/TreeMap;", "Ljava/util/concurrent/ConcurrentHashMap;",
		"Ljava/util/WeakHashMap;", "Ljava/util/IdentityHashMap;", "Ljava/util/EnumMap;",
	}
	for _, cls := range mapClasses {
		super := "Ljava/util/AbstractMap;"
		if cls == "Ljava/util/AbstractMap;" {
			super = "Ljava/lang/Object;"
		} else if cls == "Ljava/util/Hashtable;" {
			super = "Ljava/util/Dictionary;"
		} else if cls == "Ljava/util/Properties;" {
			super = "Ljava/util/Hashtable;"
		} else if cls == "Ljava/util/LinkedHashMap;" {
			super = "Ljava/util/HashMap;"
		}
		ifaces := []string{"Ljava/util/Map;", "Ljava/util/concurrent/ConcurrentMap;"}
		if cls == "Ljava/util/TreeMap;" {
			ifaces = append(ifaces, "Ljava/util/SortedMap;", "Ljava/util/NavigableMap;")
		}
		v.RegisterHostClass(cls, super, ifaces...)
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
			m.buckets = nil
			m.mu.Unlock()
			return vm.NullVal(), nil
		})
	}
	// TreeMap NavigableMap / SortedMap primitives
	sortedTreeEntries := func(v *vm.VM, self *vm.Object) []javaMapEntry {
		m := getMap(self)
		m.mu.RLock()
		cp := append([]javaMapEntry(nil), m.entries...)
		m.mu.RUnlock()
		sort.SliceStable(cp, func(i, j int) bool {
			a, b := cp[i].key, cp[j].key
			if a == nil {
				return b != nil
			}
			r, exc := v.CallVirtual(a, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(b))
			if exc == nil {
				return r.Int() < 0
			}
			return v.GoString(a) < v.GoString(b)
		})
		return cp
	}
	makeTreeEntry := func(v *vm.VM, ent javaMapEntry) *vm.Object {
		eo := v.NewObjectWithData("Ljava/util/SimpleEntry;", ent)
		eo.SetField("key", vm.RefVal(ent.key))
		eo.SetField("value", vm.RefVal(ent.val))
		return eo
	}
	cmpTreeKey := func(v *vm.VM, a, b *vm.Object) int32 {
		if a == b {
			return 0
		}
		if a == nil {
			return -1
		}
		if b == nil {
			return 1
		}
		if r, exc := v.CallVirtual(a, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(b)); exc == nil {
			return r.Int()
		}
		return int32(strings.Compare(v.GoString(a), v.GoString(b)))
	}
	v.RegisterNative("Ljava/util/TreeMap;", "descendingMap", "()Ljava/util/NavigableMap;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		rev := make([]javaMapEntry, len(ents))
		for i, ent := range ents {
			rev[len(ents)-1-i] = ent
		}
		dm := v.NewObjectWithData("Ljava/util/TreeMap;", &javaMap{entries: rev})
		return vm.RefVal(dm), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "firstEntry", "()Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		if len(ents) == 0 {
			return vm.NullVal(), nil
		}
		return vm.RefVal(makeTreeEntry(v, ents[0])), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "lastEntry", "()Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		if len(ents) == 0 {
			return vm.NullVal(), nil
		}
		return vm.RefVal(makeTreeEntry(v, ents[len(ents)-1])), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "firstKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		if len(ents) == 0 {
			return vm.NullVal(), nil
		}
		return vm.RefVal(ents[0].key), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "lastKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		if len(ents) == 0 {
			return vm.NullVal(), nil
		}
		return vm.RefVal(ents[len(ents)-1].key), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "ceilingEntry", "(Ljava/lang/Object;)Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		for _, ent := range sortedTreeEntries(v, self) {
			if cmpTreeKey(v, ent.key, args[0].Ref) >= 0 {
				return vm.RefVal(makeTreeEntry(v, ent)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "floorEntry", "(Ljava/lang/Object;)Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		for i := len(ents) - 1; i >= 0; i-- {
			if cmpTreeKey(v, ents[i].key, args[0].Ref) <= 0 {
				return vm.RefVal(makeTreeEntry(v, ents[i])), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "higherEntry", "(Ljava/lang/Object;)Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		for _, ent := range sortedTreeEntries(v, self) {
			if cmpTreeKey(v, ent.key, args[0].Ref) > 0 {
				return vm.RefVal(makeTreeEntry(v, ent)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "lowerEntry", "(Ljava/lang/Object;)Ljava/util/Map$Entry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ents := sortedTreeEntries(v, self)
		for i := len(ents) - 1; i >= 0; i-- {
			if cmpTreeKey(v, ents[i].key, args[0].Ref) < 0 {
				return vm.RefVal(makeTreeEntry(v, ents[i])), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "tailMap", "(Ljava/lang/Object;)Ljava/util/SortedMap;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var sub []javaMapEntry
		for _, ent := range sortedTreeEntries(v, self) {
			if cmpTreeKey(v, ent.key, args[0].Ref) >= 0 {
				sub = append(sub, ent)
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/TreeMap;", &javaMap{entries: sub})), nil
	})
	v.RegisterNative("Ljava/util/TreeMap;", "headMap", "(Ljava/lang/Object;)Ljava/util/SortedMap;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var sub []javaMapEntry
		for _, ent := range sortedTreeEntries(v, self) {
			if cmpTreeKey(v, ent.key, args[0].Ref) < 0 {
				sub = append(sub, ent)
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/TreeMap;", &javaMap{entries: sub})), nil
	})
	loadProperties := func(v *vm.VM, self *vm.Object, data string) {
		m := getMap(self)
		for _, rawLine := range strings.Split(data, "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			sep := strings.IndexAny(line, "=:")
			if sep < 0 {
				m.put(v, v.NewString(line), v.NewString(""))
			} else {
				k := strings.TrimSpace(line[:sep])
				val := strings.TrimSpace(line[sep+1:])
				m.put(v, v.NewString(k), v.NewString(val))
			}
		}
	}
	v.RegisterNative("Ljava/util/Properties;", "load", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if st, ok := args[0].Ref.Data.(*ioInStream); ok && st != nil && st.r != nil {
				b, _ := io.ReadAll(st.r)
				loadProperties(v, self, string(b))
			} else if data, ok := args[0].Ref.Data.([]byte); ok {
				loadProperties(v, self, string(data))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Properties;", "load", "(Ljava/io/Reader;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if st, ok := args[0].Ref.Data.(*ioInStream); ok && st != nil && st.r != nil {
				b, _ := io.ReadAll(st.r)
				loadProperties(v, self, string(b))
			} else if s, ok := args[0].Ref.Data.(string); ok {
				loadProperties(v, self, s)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Properties;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getMap(self).get(v, args[0].Ref); ok && val != nil {
			return vm.RefVal(val), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Properties;", "getProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getMap(self).get(v, args[0].Ref); ok && val != nil {
			return vm.RefVal(val), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Ljava/util/Properties;", "setProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getMap(self).put(v, args[0].Ref, args[1].Ref)), nil
	})
	for _, cls := range mapClasses {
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
			items = append([]*vm.Object(nil), args[0].Ref.Refs()...)
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([BI)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[1].Int())
		out := v.NewArray("[B", n)
		if args[0].Ref != nil {
			copy(out.Bytes(), args[0].Ref.Bytes())
		}
		return vm.RefVal(out), nil
	})
	for _, p := range []string{"Z", "C", "S", "I", "J", "F", "D"} {
		arrDesc := "[" + p
		v.RegisterNative("Ljava/util/Arrays;", "copyOf", "("+arrDesc+"I)"+arrDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := int(args[1].Int())
			out := v.NewArray(arrDesc, n)
			if args[0].Ref != nil {
				copy(out.Ints(), args[0].Ref.Ints())
				copy(out.Bytes(), args[0].Ref.Bytes())
			}
			return vm.RefVal(out), nil
		})
		v.RegisterNative("Ljava/util/Arrays;", "copyOfRange", "("+arrDesc+"II)"+arrDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			from, to := int(args[1].Int()), int(args[2].Int())
			if to < from {
				to = from
			}
			out := v.NewArray(arrDesc, to-from)
			if args[0].Ref != nil {
				if len(args[0].Ref.Ints()) > 0 && from < len(args[0].Ref.Ints()) {
					end := to
					if end > len(args[0].Ref.Ints()) {
						end = len(args[0].Ref.Ints())
					}
					copy(out.Ints(), args[0].Ref.Ints()[from:end])
				} else if len(args[0].Ref.Bytes()) > 0 && from < len(args[0].Ref.Bytes()) {
					end := to
					if end > len(args[0].Ref.Bytes()) {
						end = len(args[0].Ref.Bytes())
					}
					copy(out.Bytes(), args[0].Ref.Bytes()[from:end])
				}
			}
			return vm.RefVal(out), nil
		})
		v.RegisterNative("Ljava/util/Arrays;", "equals", "("+arrDesc+arrDesc+")Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			a, b := args[0].Ref, args[1].Ref
			if a == b {
				return vm.BoolVal(true), nil
			}
			if a == nil || b == nil {
				return vm.BoolVal(false), nil
			}
			if len(a.Ints()) != len(b.Ints()) || len(a.Bytes()) != len(b.Bytes()) {
				return vm.BoolVal(false), nil
			}
			for i := range a.Ints() {
				if a.Ints()[i] != b.Ints()[i] {
					return vm.BoolVal(false), nil
				}
			}
			return vm.BoolVal(bytes.Equal(a.Bytes(), b.Bytes())), nil
		})
	}
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([Ljava/lang/Object;ILjava/lang/Class;)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[1].Int())
		desc := "[Ljava/lang/Object;"
		if args[2].Ref != nil {
			if c, ok := args[2].Ref.Data.(*vm.Class); ok && c != nil {
				desc = c.Descriptor
			}
		}
		out := v.NewArray(desc, n)
		if args[0].Ref != nil {
			copy(out.Refs(), args[0].Ref.Refs())
		}
		return vm.RefVal(out), nil
	})
	binSearchIntSlice := func(arr []int64, from, to int, key int64) int32 {
		lo, hi := from, to-1
		for lo <= hi {
			mid := (lo + hi) >> 1
			mv := arr[mid]
			if mv < key {
				lo = mid + 1
			} else if mv > key {
				hi = mid - 1
			} else {
				return int32(mid)
			}
		}
		return int32(-(lo + 1))
	}
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(binSearchIntSlice(args[0].Ref.Ints(), 0, len(args[0].Ref.Ints()), int64(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([IIII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(-1), nil
		}
		from, to := int(args[1].Int()), int(args[2].Int())
		if from < 0 {
			from = 0
		}
		if to > len(args[0].Ref.Ints()) {
			to = len(args[0].Ref.Ints())
		}
		return vm.IntVal(binSearchIntSlice(args[0].Ref.Ints(), from, to, int64(args[3].Int()))), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([JJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(binSearchIntSlice(args[0].Ref.Ints(), 0, len(args[0].Ref.Ints()), args[1].Long())), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([JIIJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(-1), nil
		}
		from, to := int(args[1].Int()), int(args[2].Int())
		if from < 0 {
			from = 0
		}
		if to > len(args[0].Ref.Ints()) {
			to = len(args[0].Ref.Ints())
		}
		return vm.IntVal(binSearchIntSlice(args[0].Ref.Ints(), from, to, args[3].Long())), nil
	})
	for _, p := range []struct{ arr, elem string }{{"[S", "S"}, {"[C", "C"}} {
		ad, ed := p.arr, p.elem
		v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "("+ad+ed+")I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.IntVal(-1), nil
			}
			return vm.IntVal(binSearchIntSlice(args[0].Ref.Ints(), 0, len(args[0].Ref.Ints()), int64(args[1].Int()))), nil
		})
	}
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([BB)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(-1), nil
		}
		key := int8(args[1].Int())
		lo, hi := 0, len(args[0].Ref.Bytes())-1
		for lo <= hi {
			mid := (lo + hi) >> 1
			mv := int8(args[0].Ref.Bytes()[mid])
			if mv < key {
				lo = mid + 1
			} else if mv > key {
				hi = mid - 1
			} else {
				return vm.IntVal(int32(mid)), nil
			}
		}
		return vm.IntVal(int32(-(lo + 1))), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "binarySearch", "([Ljava/lang/Object;Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, key := args[0].Ref, args[1].Ref
		if arr == nil {
			return vm.IntVal(-1), nil
		}
		lo, hi := 0, len(arr.Refs())-1
		for lo <= hi {
			mid := (lo + hi) >> 1
			a := arr.Refs()[mid]
			var cmp int32
			if a != nil {
				if r, exc := v.CallVirtual(a, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(key)); exc == nil {
					cmp = r.Int()
				}
			}
			if cmp < 0 {
				lo = mid + 1
			} else if cmp > 0 {
				hi = mid - 1
			} else {
				return vm.IntVal(int32(mid)), nil
			}
		}
		return vm.IntVal(int32(-(lo + 1))), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([Ljava/lang/Object;I)[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[1].Int())
		desc := "[Ljava/lang/Object;"
		if args[0].Ref != nil && args[0].Ref.Class != nil {
			desc = args[0].Ref.Class.Descriptor
		}
		out := v.NewArray(desc, n)
		if args[0].Ref != nil {
			copy(out.Refs(), args[0].Ref.Refs())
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
		if args[0].Ref != nil && from < len(args[0].Ref.Refs()) {
			end := to
			if end > len(args[0].Ref.Refs()) {
				end = len(args[0].Ref.Refs())
			}
			copy(out.Refs(), args[0].Ref.Refs()[from:end])
		}
		return vm.RefVal(out), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOfRange", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		from, to := int(args[1].Int()), int(args[2].Int())
		if to < from {
			to = from
		}
		out := v.NewArray("[B", to-from)
		if args[0].Ref != nil && from < len(args[0].Ref.Bytes()) {
			end := to
			if end > len(args[0].Ref.Bytes()) {
				end = len(args[0].Ref.Bytes())
			}
			copy(out.Bytes(), args[0].Ref.Bytes()[from:end])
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
		return vm.BoolVal(bytes.Equal(a.Bytes(), b.Bytes())), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "equals", "([Ljava/lang/Object;[Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Ref, args[1].Ref
		if a == b {
			return vm.BoolVal(true), nil
		}
		if a == nil || b == nil || a.Len() != b.Len() {
			return vm.BoolVal(false), nil
		}
		for i := 0; i < a.Len(); i++ {
			if a.Refs()[i] == b.Refs()[i] {
				continue
			}
			if a.Refs()[i] == nil || b.Refs()[i] == nil {
				return vm.BoolVal(false), nil
			}
			eq, _ := v.CallVirtual(a.Refs()[i], "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b.Refs()[i]))
			if !eq.Bool() {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "hashCode", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		var res int32 = 1
		for _, b := range args[0].Ref.Bytes() {
			res = 31*res + int32(int8(b))
		}
		return vm.IntVal(res), nil
	})
	for _, desc := range []string{"[I", "[J", "[C", "[S", "[Z", "[F", "[D"} {
		v.RegisterNative("Ljava/util/Arrays;", "hashCode", "("+desc+")I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.IntVal(0), nil
			}
			var res int32 = 1
			for _, x := range args[0].Ref.Ints() {
				res = 31*res + int32(x^(x>>32))
			}
			return vm.IntVal(res), nil
		})
	}
	v.RegisterNative("Ljava/util/Arrays;", "hashCode", "([Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		var res int32 = 1
		for _, it := range args[0].Ref.Refs() {
			var h int32
			if it != nil {
				if hv, exc := v.CallVirtual(it, "hashCode", "()I"); exc == nil {
					h = hv.Int()
				} else {
					h = int32(it.ID)
				}
			}
			res = 31*res + h
		}
		return vm.IntVal(res), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "toString", "([C)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		var sb strings.Builder
		sb.WriteByte('[')
		for i, c := range args[0].Ref.Ints() {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteRune(rune(c))
		}
		sb.WriteByte(']')
		return vm.RefVal(v.NewString(sb.String())), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			sort.SliceStable(arr.Refs(), func(i, j int) bool {
				a, b := arr.Refs()[i], arr.Refs()[j]
				if a != nil {
					if r, exc := v.CallVirtual(a, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(b)); exc == nil {
						return r.Int() < 0
					}
				}
				return v.GoString(a) < v.GoString(b)
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([Ljava/lang/Object;Ljava/util/Comparator;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, cmp := args[0].Ref, args[1].Ref
		if arr != nil {
			sort.SliceStable(arr.Refs(), func(i, j int) bool {
				if cmp != nil {
					if r, exc := v.CallVirtual(cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(arr.Refs()[i]), vm.RefVal(arr.Refs()[j])); exc == nil {
						return r.Int() < 0
					}
				}
				return v.GoString(arr.Refs()[i]) < v.GoString(arr.Refs()[j])
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([Ljava/lang/Object;IILjava/util/Comparator;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr, from, to, cmp := args[0].Ref, int(args[1].Int()), int(args[2].Int()), args[3].Ref
		if arr != nil && from >= 0 && to <= len(arr.Refs()) && from < to {
			sl := arr.Refs()[from:to]
			sort.SliceStable(sl, func(i, j int) bool {
				if cmp != nil {
					if r, exc := v.CallVirtual(cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(sl[i]), vm.RefVal(sl[j])); exc == nil {
						return r.Int() < 0
					}
				}
				return v.GoString(sl[i]) < v.GoString(sl[j])
			})
		}
		return vm.NullVal(), nil
	})
	for _, pDesc := range []string{"[I", "[J", "[S", "[C"} {
		desc := pDesc
		v.RegisterNative("Ljava/util/Arrays;", "sort", "("+desc+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if arr := args[0].Ref; arr != nil && len(arr.Ints()) > 1 {
				sort.Slice(arr.Ints(), func(i, j int) bool { return arr.Ints()[i] < arr.Ints()[j] })
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative("Ljava/util/Arrays;", "sort", "("+desc+"II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if arr := args[0].Ref; arr != nil {
				from, to := int(args[1].Int()), int(args[2].Int())
				if from >= 0 && to <= len(arr.Ints()) && from < to {
					sl := arr.Ints()[from:to]
					sort.Slice(sl, func(i, j int) bool { return sl[i] < sl[j] })
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil && len(arr.Bytes()) > 1 {
			sort.Slice(arr.Bytes(), func(i, j int) bool { return int8(arr.Bytes()[i]) < int8(arr.Bytes()[j]) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to := int(args[1].Int()), int(args[2].Int())
			if from >= 0 && to <= len(arr.Bytes()) && from < to {
				sl := arr.Bytes()[from:to]
				sort.Slice(sl, func(i, j int) bool { return int8(sl[i]) < int8(sl[j]) })
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil && len(arr.Ints()) > 1 {
			sort.Slice(arr.Ints(), func(i, j int) bool {
				return math.Float32frombits(uint32(arr.Ints()[i])) < math.Float32frombits(uint32(arr.Ints()[j]))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "sort", "([D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil && len(arr.Ints()) > 1 {
			sort.Slice(arr.Ints(), func(i, j int) bool {
				return math.Float64frombits(uint64(arr.Ints()[i])) < math.Float64frombits(uint64(arr.Ints()[j]))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			val := int64(args[1].Int())
			for i := range arr.Ints() {
				arr.Ints()[i] = val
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
			if to > len(arr.Ints()) {
				to = len(arr.Ints())
			}
			for i := from; i < to; i++ {
				arr.Ints()[i] = val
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
		for _, el := range arr.Refs() {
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
			for i := range arr.Bytes() {
				arr.Bytes()[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([BIIB)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to, val := int(args[1].Int()), int(args[2].Int()), byte(args[3].Int())
			for i := from; i < to && i < len(arr.Bytes()); i++ {
				if i >= 0 {
					arr.Bytes()[i] = val
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([JJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			val := args[1].Long()
			for i := range arr.Ints() {
				arr.Ints()[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([JIIJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to, val := int(args[1].Int()), int(args[2].Int()), args[3].Long()
			for i := from; i < to && i < len(arr.Ints()); i++ {
				if i >= 0 {
					arr.Ints()[i] = val
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			for i := range arr.Refs() {
				arr.Refs()[i] = args[1].Ref
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([Ljava/lang/Object;IILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil {
			from, to := int(args[1].Int()), int(args[2].Int())
			for i := from; i < to && i < len(arr.Refs()); i++ {
				if i >= 0 {
					arr.Refs()[i] = args[3].Ref
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([ZZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		val := int64(0)
		if args[1].Bool() {
			val = 1
		}
		if arr != nil && arr.Ints() != nil {
			for i := range arr.Ints() {
				arr.Ints()[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([ZIIZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		from, to := int(args[1].Int()), int(args[2].Int())
		val := int64(0)
		if args[3].Bool() {
			val = 1
		}
		if arr != nil && arr.Ints() != nil {
			for i := from; i < to && i < len(arr.Ints()); i++ {
				if i >= 0 {
					arr.Ints()[i] = val
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/EnumMap;", "put", "(Ljava/lang/Enum;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getMap(self).put(v, args[0].Ref, args[1].Ref)), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "toString", "([Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		parts := make([]string, args[0].Ref.Len())
		for i, o := range args[0].Ref.Refs() {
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
		for i := 0; i < arr.Len(); i++ {
			_, _ = v.CallVirtual(col, "add", "(Ljava/lang/Object;)Z", vm.RefVal(arr.Refs()[i]))
		}
		return vm.BoolVal(arr.Len() > 0), nil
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
	v.RegisterNative("Ljava/util/Collections;", "synchronizedSet", "(Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedCollection", "(Ljava/util/Collection;)Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Collections;", "binarySearch", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items := readListItems(v, args[0].Ref)
		key := args[1].Ref
		var cmp *vm.Object
		if len(args) >= 3 {
			cmp = args[2].Ref
		}
		lo, hi := 0, len(items)-1
		for lo <= hi {
			mid := int(uint(lo+hi) >> 1)
			var c int32
			if cmp != nil {
				r, exc := v.CallVirtual(cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(items[mid]), vm.RefVal(key))
				if exc == nil {
					c = r.Int()
				}
			} else if items[mid] != nil {
				r, exc := v.CallVirtual(items[mid], "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(key))
				if exc == nil {
					c = r.Int()
				}
			}
			if c < 0 {
				lo = mid + 1
			} else if c > 0 {
				hi = mid - 1
			} else {
				return vm.IntVal(int32(mid)), nil
			}
		}
		return vm.IntVal(int32(-(lo + 1))), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "sort", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		listObj := args[0].Ref
		var cmp *vm.Object
		if len(args) >= 2 {
			cmp = args[1].Ref
		}
		items := readListItems(v, listObj)
		if len(items) <= 1 {
			return vm.NullVal(), nil
		}
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if cmp != nil {
				r, exc := v.CallVirtual(cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(a), vm.RefVal(b))
				if exc == nil {
					return r.Int() < 0
				}
			} else if a != nil {
				r, exc := v.CallVirtual(a, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(b))
				if exc == nil {
					return r.Int() < 0
				}
			}
			return false
		})
		if l, ok := listObj.Data.(*javaList); ok && l != nil {
			l.mu.Lock()
			l.items = items
			l.mu.Unlock()
		} else {
			for i, it := range items {
				_, _ = v.CallVirtual(listObj, "set", "(ILjava/lang/Object;)Ljava/lang/Object;", vm.IntVal(int32(i)), vm.RefVal(it))
			}
		}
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
			for i := range arr.Bytes() {
				arr.Bytes()[i] = byte(mrand.Intn(256))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/security/SecureRandom;", "Ljava/util/Random;")
	v.RegisterNative("Ljava/security/SecureRandom;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/security/SecureRandom;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/security/SecureRandom;")), nil
	})
	v.RegisterNative("Ljava/security/SecureRandom;", "getInstanceStrong", "()Ljava/security/SecureRandom;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/security/SecureRandom;")), nil
	})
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
	v.RegisterNative("Ljava/util/Date;", "setTime", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Date;", "before", "(Ljava/util/Date;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := self.Data.(int64)
		var b int64
		if args[0].Ref != nil {
			b, _ = args[0].Ref.Data.(int64)
		}
		return vm.BoolVal(a < b), nil
	})
	v.RegisterNative("Ljava/util/Date;", "after", "(Ljava/util/Date;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := self.Data.(int64)
		var b int64
		if args[0].Ref != nil {
			b, _ = args[0].Ref.Data.(int64)
		}
		return vm.BoolVal(a > b), nil
	})
	v.RegisterNative("Ljava/util/Date;", "compareTo", "(Ljava/util/Date;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := self.Data.(int64)
		var b int64
		if args[0].Ref != nil {
			b, _ = args[0].Ref.Data.(int64)
		}
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})

	v.RegisterHostClass("Ljava/util/Locale;", "Ljava/lang/Object;")
	defLocale := v.NewObject("Ljava/util/Locale;")
	defLocale.SetField("_lang", vm.RefVal(v.NewString("en")))
	defLocale.SetField("_country", vm.RefVal(v.NewString("US")))
	v.RegisterStaticField("Ljava/util/Locale;", "US", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterStaticField("Ljava/util/Locale;", "ENGLISH", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterStaticField("Ljava/util/Locale;", "ROOT", "Ljava/util/Locale;", vm.RefVal(defLocale))
	v.RegisterNative("Ljava/util/Locale;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 && args[0].Ref != nil {
			self.SetField("_lang", args[0])
		}
		if len(args) >= 2 && args[1].Ref != nil {
			self.SetField("_country", args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getDefault", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defLocale), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "setDefault", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			loc := args[len(args)-1].Ref
			if loc != nil {
				defLocale = loc
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "forLanguageTag", "(Ljava/lang/String;)Ljava/util/Locale;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tag := v.GoString(args[0].Ref)
		loc := v.NewObject("Ljava/util/Locale;")
		parts := strings.Split(strings.ReplaceAll(tag, "_", "-"), "-")
		if len(parts) >= 1 && parts[0] != "" {
			loc.SetField("_lang", vm.RefVal(v.NewString(parts[0])))
		} else {
			loc.SetField("_lang", vm.RefVal(v.NewString("en")))
		}
		if len(parts) >= 2 && parts[1] != "" {
			loc.SetField("_country", vm.RefVal(v.NewString(parts[1])))
		}
		return vm.RefVal(loc), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "toLanguageTag", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lang := v.GoString(self.GetField("_lang").Ref)
		if lang == "" {
			lang = "en"
		}
		country := v.GoString(self.GetField("_country").Ref)
		if country == "" {
			return vm.RefVal(v.NewString(lang)), nil
		}
		return vm.RefVal(v.NewString(lang + "-" + country)), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getLanguage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lang := v.GoString(self.GetField("_lang").Ref)
		if lang == "" {
			lang = "en"
		}
		return vm.RefVal(v.NewString(lang)), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getCountry", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		country := v.GoString(self.GetField("_country").Ref)
		if country == "" {
			country = "US"
		}
		return vm.RefVal(v.NewString(country)), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lang := v.GoString(self.GetField("_lang").Ref)
		if lang == "" {
			lang = "en"
		}
		country := v.GoString(self.GetField("_country").Ref)
		if country == "" {
			return vm.RefVal(v.NewString(lang)), nil
		}
		return vm.RefVal(v.NewString(lang + "_" + country)), nil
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
	v.RegisterNative("Ljava/util/TimeZone;", "getOffset", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(8 * 3600 * 1000), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getRawOffset", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(8 * 3600 * 1000), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getDSTSavings", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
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
	v.RegisterNative("Ljava/util/regex/Pattern;", "matches", "(Ljava/lang/String;Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re := compileRegex(v.GoString(args[0].Ref), 0)
		if re == nil {
			return vm.BoolVal(false), nil
		}
		s := v.GoString(args[1].Ref)
		loc := re.FindStringIndex(s)
		return vm.BoolVal(loc != nil && loc[0] == 0 && loc[1] == len(s)), nil
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "matcher", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		re, _ := self.Data.(*regexp.Regexp)
		inp := v.GoString(args[0].Ref)
		var locs [][]int
		if re != nil {
			locs = re.FindAllStringSubmatchIndex(inp, -1)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/regex/Matcher;", &matcherData{re: re, input: inp, locs: locs, idx: -1})), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "useTransparentBounds", "(Z)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "useAnchoringBounds", "(Z)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "region", "(II)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "reset", "()Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if md, ok := self.Data.(*matcherData); ok && md != nil {
			md.idx = -1
			md.matched = false
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "reset", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if md, ok := self.Data.(*matcherData); ok && md != nil {
			md.input = v.GoString(args[0].Ref)
			if md.re != nil {
				md.locs = md.re.FindAllStringSubmatchIndex(md.input, -1)
			}
			md.idx = -1
			md.matched = false
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "lookingAt", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && len(md.locs) > 0 && md.locs[0][0] == 0 {
			md.idx = 0
			md.matched = true
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "groupCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.re != nil {
			return vm.IntVal(int32(md.re.NumSubexp())), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "hitEnd", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "requireEnd", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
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
			arr.Refs()[i] = v.NewString(p)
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
	v.RegisterHostClass("Ljava/util/concurrent/TimeUnit;", "Ljava/lang/Enum;")
	timeUnitNames := []string{"NANOSECONDS", "MICROSECONDS", "MILLISECONDS", "SECONDS", "MINUTES", "HOURS", "DAYS"}
	timeUnitObjs := make([]*vm.Object, len(timeUnitNames))
	for i, u := range timeUnitNames {
		tu := v.NewObjectWithData("Ljava/util/concurrent/TimeUnit;", u)
		tu.SetField("name", vm.RefVal(v.NewString(u)))
		tu.SetField("ordinal", vm.IntVal(int32(i)))
		timeUnitObjs[i] = tu
		v.RegisterStaticField("Ljava/util/concurrent/TimeUnit;", u, "Ljava/util/concurrent/TimeUnit;", vm.RefVal(tu))
	}
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "values", "()[Ljava/util/concurrent/TimeUnit;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/util/concurrent/TimeUnit;", len(timeUnitObjs))
		copy(arr.Refs(), timeUnitObjs)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "valueOf", "(Ljava/lang/String;)Ljava/util/concurrent/TimeUnit;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := v.GoString(args[0].Ref)
		for i, u := range timeUnitNames {
			if u == want {
				return vm.RefVal(timeUnitObjs[i]), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "No TimeUnit "+want)
	})
	timeUnitNanos := func(u string) int64 {
		switch u {
		case "NANOSECONDS":
			return 1
		case "MICROSECONDS":
			return 1_000
		case "MILLISECONDS":
			return 1_000_000
		case "SECONDS":
			return 1_000_000_000
		case "MINUTES":
			return 60_000_000_000
		case "HOURS":
			return 3_600_000_000_000
		case "DAYS":
			return 86_400_000_000_000
		default:
			return 1_000_000
		}
	}
	convertTimeUnit := func(val int64, fromUnit, toUnit string) int64 {
		f := timeUnitNanos(fromUnit)
		t := timeUnitNanos(toUnit)
		if f == t {
			return val
		}
		if f > t {
			return val * (f / t)
		}
		return val / (t / f)
	}
	for _, target := range [][2]string{
		{"toNanos", "NANOSECONDS"},
		{"toMicros", "MICROSECONDS"},
		{"toMillis", "MILLISECONDS"},
		{"toSeconds", "SECONDS"},
		{"toMinutes", "MINUTES"},
		{"toHours", "HOURS"},
		{"toDays", "DAYS"},
	} {
		dstUnit := target[1]
		v.RegisterNative("Ljava/util/concurrent/TimeUnit;", target[0], "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u, _ := self.Data.(string)
			return vm.LongVal(convertTimeUnit(args[0].Long(), u, dstUnit)), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "convert", "(JLjava/util/concurrent/TimeUnit;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dstUnit, _ := self.Data.(string)
		srcUnit := "MILLISECONDS"
		if args[1].Ref != nil {
			if s, ok := args[1].Ref.Data.(string); ok {
				srcUnit = s
			}
		}
		return vm.LongVal(convertTimeUnit(args[0].Long(), srcUnit, dstUnit)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/TimeUnit;", "sleep", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		v.DrainQueues(0)
		return vm.NullVal(), nil
	})
	execObj := func() *vm.Object { return v.NewObject("Ljava/util/concurrent/ThreadPoolExecutor;") }
	schedObj := func() *vm.Object { return v.NewObject("Ljava/util/concurrent/ScheduledThreadPoolExecutor;") }
	for _, fn := range []string{"newSingleThreadExecutor", "newFixedThreadPool", "newCachedThreadPool", "newWorkStealingPool"} {
		v.RegisterNative("Ljava/util/concurrent/Executors;", fn, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(execObj()), nil
		})
	}
	for _, fn := range []string{"newScheduledThreadPool", "newSingleThreadScheduledExecutor"} {
		v.RegisterNative("Ljava/util/concurrent/Executors;", fn, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(schedObj()), nil
		})
	}
	for _, fn := range []string{"unconfigurableExecutorService", "unconfigurableScheduledExecutorService"} {
		v.RegisterNative("Ljava/util/concurrent/Executors;", fn, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) > 0 && args[0].Ref != nil {
				return args[0], nil
			}
			return vm.RefVal(schedObj()), nil
		})
	}
	v.RegisterHostClass("Ljava/util/concurrent/ThreadFactory;", "Ljava/lang/Object;")
	defaultTF := v.NewObject("Ljava/util/concurrent/ThreadFactory;")
	v.RegisterNative("Ljava/util/concurrent/ThreadFactory;", "newThread", "(Ljava/lang/Runnable;)Ljava/lang/Thread;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		th := v.NewObject("Ljava/lang/Thread;")
		th.SetField("target", args[0])
		return vm.RefVal(th), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Executors;", "defaultThreadFactory", "()Ljava/util/concurrent/ThreadFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultTF), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			self.SetField("_corePoolSize", args[0])
			self.SetField("_maxPoolSize", args[1])
		}
		for _, a := range args {
			if a.Ref != nil && a.Ref.Class != nil && (strings.Contains(a.Ref.Class.Descriptor, "Queue") || strings.Contains(a.Ref.Class.Descriptor, "Deque")) {
				self.SetField("_queue", a)
				break
			}
		}
		return vm.NullVal(), nil
	})
	var poolWorkerSeq int64
	newPoolThread := func() *vm.Object {
		poolWorkerSeq++
		th := v.NewObject("Ljava/lang/Thread;")
		th.SetField("name", vm.RefVal(v.NewString(fmt.Sprintf("pool-worker-%d", poolWorkerSeq))))
		return th
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "execute", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			pool := self
			pool.SetField("_active", vm.IntVal(pool.GetField("_active").Int()+1))
			pool.SetField("_tasks", vm.LongVal(pool.GetField("_tasks").Long()+1))
			workerThread := newPoolThread()
			runTask := func() {
				prev := e.ActiveThread
				e.ActiveThread = workerThread
				defer func() {
					e.ActiveThread = prev
					cur := pool.GetField("_active").Int() - 1
					if cur < 0 {
						cur = 0
					}
					pool.SetField("_active", vm.IntVal(cur))
					pool.SetField("_completed", vm.LongVal(pool.GetField("_completed").Long()+1))
				}()
				_, exc := v.CallVirtual(r, "run", "()V")
				if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
					v.Log("[pool-exc] %s: %s", r.Class.Descriptor, v.FormatException(exc))
				}
			}
			if !v.SpawnThread(runTask) {
				v.PostBg(0, runTask)
			}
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
		if !self.GetField("_done").Bool() {
			prev := e.ActiveThread
			e.ActiveThread = newPoolThread()
			_, _ = v.CallVirtual(self, "run", "()V")
			e.ActiveThread = prev
		}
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
	runOnBg := func(fn func()) {
		workerThread := newPoolThread()
		v.PostBg(0, func() {
			prev := e.ActiveThread
			e.ActiveThread = workerThread
			defer func() { e.ActiveThread = prev }()
			fn()
		})
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		if r != nil {
			runOnBg(func() {
				if !ft.GetField("_done").Bool() {
					_, _ = v.CallVirtual(ft, "run", "()V")
				}
			})
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;Ljava/lang/Object;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		ft.SetField("_res", args[1])
		if r != nil {
			runOnBg(func() {
				if !ft.GetField("_done").Bool() {
					_, _ = v.CallVirtual(ft, "run", "()V")
				}
			})
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Ref
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_callable", vm.RefVal(c))
		if c != nil {
			runOnBg(func() {
				if !ft.GetField("_done").Bool() {
					_, _ = v.CallVirtual(ft, "run", "()V")
				}
			})
		}
		return vm.RefVal(ft), nil
	})
	invokeAllImpl := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var futures []*vm.Object
		prev := e.ActiveThread
		e.ActiveThread = newPoolThread()
		defer func() { e.ActiveThread = prev }()
		for _, c := range readListItems(v, args[0].Ref) {
			ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
			ft.SetField("_callable", vm.RefVal(c))
			if c != nil {
				res, _ := v.CallVirtual(c, "call", "()Ljava/lang/Object;")
				ft.SetField("_res", res)
			}
			ft.SetField("_done", vm.BoolVal(true))
			futures = append(futures, ft)
		}
		return vm.RefVal(e.NewJavaList(futures)), nil
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "invokeAll", "(Ljava/util/Collection;)Ljava/util/List;", invokeAllImpl)
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "invokeAll", "(Ljava/util/Collection;JLjava/util/concurrent/TimeUnit;)Ljava/util/List;", invokeAllImpl)
	v.RegisterNative("Ljava/util/concurrent/ExecutorService;", "invokeAll", "(Ljava/util/Collection;)Ljava/util/List;", invokeAllImpl)
	v.RegisterNative("Ljava/util/concurrent/ExecutorService;", "invokeAll", "(Ljava/util/Collection;JLjava/util/concurrent/TimeUnit;)Ljava/util/List;", invokeAllImpl)
	// java.util.Timer & TimerTask
	v.RegisterHostClass("Ljava/util/Timer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/TimerTask;", "Ljava/lang/Object;", "Ljava/lang/Runnable;")
	v.RegisterNative("Ljava/util/Timer;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/util/Timer;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_cancelled", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Timer;", "purge", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Ljava/util/Timer;", "schedule", "(Ljava/util/TimerTask;J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		task := args[0].Ref
		delay := args[1].Long()
		timerObj := self
		if task != nil {
			v.PostBg(delay, func() {
				if timerObj.GetField("_cancelled").Bool() || task.GetField("_cancelled").Bool() {
					return
				}
				prev := e.ActiveThread
				e.ActiveThread = newPoolThread()
				defer func() { e.ActiveThread = prev }()
				_, _ = v.CallVirtual(task, "run", "()V")
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Timer;", "schedule", "(Ljava/util/TimerTask;JJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		task := args[0].Ref
		delay := args[1].Long()
		timerObj := self
		if task != nil {
			v.PostBg(delay, func() {
				if timerObj.GetField("_cancelled").Bool() || task.GetField("_cancelled").Bool() {
					return
				}
				prev := e.ActiveThread
				e.ActiveThread = newPoolThread()
				defer func() { e.ActiveThread = prev }()
				_, _ = v.CallVirtual(task, "run", "()V")
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/TimerTask;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/util/TimerTask;", "cancel", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_cancelled", vm.BoolVal(true))
		return vm.BoolVal(true), nil
	})
	// java.util.Scanner
	v.RegisterHostClass("Ljava/util/Scanner;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/Scanner;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if r, ok := args[0].Ref.Data.(io.Reader); ok && r != nil {
				b, _ := io.ReadAll(r)
				self.Data = string(b)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Scanner;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Scanner;", "useDelimiter", "(Ljava/lang/String;)Ljava/util/Scanner;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_delim", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/Scanner;", "hasNext", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.BoolVal(len(s) > 0), nil
	})
	v.RegisterNative("Ljava/util/Scanner;", "next", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		delim := v.GoString(self.GetField("_delim").Ref)
		if delim == "\\A" {
			self.Data = ""
			return vm.RefVal(v.NewString(s)), nil
		}
		fields := strings.Fields(s)
		if len(fields) == 0 {
			self.Data = ""
			return vm.RefVal(v.NewString("")), nil
		}
		idx := strings.Index(s, fields[0])
		self.Data = strings.TrimSpace(s[idx+len(fields[0]):])
		return vm.RefVal(v.NewString(fields[0])), nil
	})
	v.RegisterNative("Ljava/util/Scanner;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "schedule", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		if len(args) >= 2 && args[0].Ref != nil {
			r := args[0].Ref
			delay := args[1].Long()
			if len(args) >= 3 && args[2].Ref != nil {
				if u, ok := args[2].Ref.Data.(string); ok {
					delay = convertTimeUnit(delay, u, "MILLISECONDS")
				}
			}
			if r.Class != nil && v.LookupVirtual(r.Class, "call", "()Ljava/lang/Object;") != nil && v.LookupVirtual(r.Class, "run", "()V") == nil {
				ft.SetField("_callable", vm.RefVal(r))
			} else {
				ft.SetField("_runnable", vm.RefVal(r))
			}
			v.PostBg(delay, func() { _, _ = v.CallVirtual(ft, "run", "()V") })
		}
		return vm.RefVal(ft), nil
	})
	for _, sm := range []string{"scheduleAtFixedRate", "scheduleWithFixedDelay"} {
		v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", sm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) >= 2 && args[0].Ref != nil {
				r := args[0].Ref
				delay := args[1].Long()
				v.PostBg(delay, func() { _, _ = v.CallVirtual(r, "run", "()V") })
			}
			return vm.RefVal(v.NewObject("Ljava/util/concurrent/FutureTask;")), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getActiveCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_active"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getPoolSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := self.GetField("_corePoolSize").Int(); c > 0 {
			return vm.IntVal(c), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getCorePoolSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_corePoolSize"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "setCorePoolSize", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_corePoolSize", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getMaximumPoolSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m := self.GetField("_maxPoolSize").Int(); m > 0 {
			return vm.IntVal(m), nil
		}
		return vm.IntVal(16), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "setMaximumPoolSize", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_maxPoolSize", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getQueue", "()Ljava/util/concurrent/BlockingQueue;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		q := self.GetField("_queue").Ref
		if q == nil {
			q = v.NewObjectWithData("Ljava/util/concurrent/LinkedBlockingQueue;", &javaList{})
			self.SetField("_queue", vm.RefVal(q))
		}
		return vm.RefVal(q), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getTaskCount", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_tasks"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "getCompletedTaskCount", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_completed"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "shutdown", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_shutdown", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "shutdownNow", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_shutdown", vm.BoolVal(true))
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "isShutdown", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_shutdown"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "isTerminated", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_shutdown"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "awaitTermination", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		v.DrainQueues(0)
		return vm.BoolVal(true), nil
	})
	for _, m := range []string{"allowCoreThreadTimeOut", "prestartCoreThread", "prestartAllCoreThreads", "setKeepAliveTime", "setRejectedExecutionHandler", "remove", "purge"} {
		v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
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
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "getAndIncrement", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v").Long()
		self.SetField("v", vm.LongVal(old+1))
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "decrementAndGet", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Long() - 1
		self.SetField("v", vm.LongVal(n))
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "addAndGet", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := self.GetField("v").Long() + args[0].Long()
		self.SetField("v", vm.LongVal(n))
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "getAndAdd", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v").Long()
		self.SetField("v", vm.LongVal(old+args[0].Long()))
		return vm.LongVal(old), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "compareAndSet", "(JJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("v").Long() == args[0].Long() {
			self.SetField("v", args[1])
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "getAndSet", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		old := self.GetField("v").Long()
		self.SetField("v", args[0])
		return vm.LongVal(old), nil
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
	for _, m := range []string{"<init>", "lock", "lockInterruptibly", "unlock", "tryLock", "isHeldByCurrentThread", "isLocked"} {
		v.RegisterNative("Ljava/util/concurrent/locks/ReentrantLock;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantLock;", "newCondition", "()Ljava/util/concurrent/locks/Condition;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/util/concurrent/locks/Condition;")), nil
	})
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
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_count", vm.LongVal(int64(args[0].Int())))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "countDown", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := self.GetField("_count").Long()
		if c > 0 {
			self.SetField("_count", vm.LongVal(c-1))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "getCount", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_count"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/CountDownLatch;", "await", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		for i := 0; i < 8 && self.GetField("_count").Long() > 0; i++ {
			v.DrainQueues(0)
		}
		return vm.BoolVal(self.GetField("_count").Long() <= 0), nil
	})

	// java.io.* backed by VFS
	e.registerJavaIO()
	e.registerCryptoZip()
	e.registerNIOZipAndSyncExtras()
}
