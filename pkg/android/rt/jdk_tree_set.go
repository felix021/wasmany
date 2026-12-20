package rt

import (
	"slices"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	treeSetClass               = "Ljava/util/TreeSet;"
	concurrentSkipListSetClass = "Ljava/util/concurrent/ConcurrentSkipListSet;"
	sortedSetClass             = "Ljava/util/SortedSet;"
	navigableSetClass          = "Ljava/util/NavigableSet;"
	treeSetIteratorClass       = "Lwasmany/internal/TreeSetIterator;"
	reverseTreeComparatorClass = "Lwasmany/internal/ReverseTreeComparator;"
	treeSetField               = "_wasmanyTreeSet"
	compareObjectsDesc         = "(Ljava/lang/Object;Ljava/lang/Object;)I"
	compareToObjectDesc        = "(Ljava/lang/Object;)I"
)

type treeSetStorage struct {
	mu         sync.Mutex
	items      []*vm.Object
	version    uint64
	comparator *vm.Object
	concurrent bool
}

type javaTreeSet struct {
	storage  *treeSetStorage
	reversed bool
}

type treeSetIterator struct {
	set      *javaTreeSet
	reversed bool
	version  uint64
	snapshot []*vm.Object
	next     int
	last     int
}

func treeSetOf(obj *vm.Object) *javaTreeSet {
	if obj == nil {
		return nil
	}
	if set, ok := obj.Data.(*javaTreeSet); ok {
		return set
	}
	if obj.Class == nil || obj.Class.IsHost {
		return nil
	}
	if backing := obj.GetField(treeSetField).Ref; backing != nil {
		set, _ := backing.Data.(*javaTreeSet)
		return set
	}
	return nil
}

func (s *javaTreeSet) snapshot() []*vm.Object {
	s.storage.mu.Lock()
	items := slices.Clone(s.storage.items)
	s.storage.mu.Unlock()
	if s.reversed {
		slices.Reverse(items)
	}
	return items
}

func compareTreeElements(v *vm.VM, comparator, a, b *vm.Object, args []vm.Val) (int32, *vm.Object) {
	if comparator != nil {
		method := v.LookupVirtual(comparator.Class, "compare", compareObjectsDesc)
		if method == nil {
			return 0, v.NewThrowable("Ljava/lang/ClassCastException;", "TreeSet comparator")
		}
		args[0], args[1] = vm.RefVal(a), vm.RefVal(b)
		result, exc := v.ExecMethod(method, comparator, args)
		return result.Int(), exc
	}
	if a == nil || b == nil {
		return 0, v.NewThrowable("Ljava/lang/NullPointerException;", "TreeSet element")
	}
	method := v.LookupVirtual(a.Class, "compareTo", compareToObjectDesc)
	if method == nil && a.Class.IsHost {
		method = v.LookupVirtual(a.Class, "compareTo", "("+a.Class.Descriptor+")I")
	}
	if method == nil || (a.Class.IsHost && !v.IsAssignableFrom(b.Class, a.Class)) {
		return 0, v.NewThrowable("Ljava/lang/ClassCastException;", "TreeSet elements are not comparable")
	}
	args[0] = vm.RefVal(b)
	result, exc := v.ExecMethod(method, a, args[:1])
	return result.Int(), exc
}

// locateLocked returns the insertion index with the lock held. Guest comparison
// may call back into the set. Release the lock during each call and restart
// if another operation changes the sequence.
func (t *treeSetStorage) locateLocked(v *vm.VM, key *vm.Object, adding bool) (int, bool, *vm.Object) {
	var compareArgs [2]vm.Val
retry:
	for {
		version := t.version
		if len(t.items) == 0 {
			if !adding && (t.concurrent || t.comparator != nil) {
				return 0, false, nil
			}
			t.mu.Unlock()
			_, exc := compareTreeElements(v, t.comparator, key, key, compareArgs[:])
			t.mu.Lock()
			if exc != nil || version == t.version {
				return 0, false, exc
			}
			continue
		}
		lo, hi := 0, len(t.items)
		for lo < hi {
			mid := lo + (hi-lo)/2
			item := t.items[mid]
			t.mu.Unlock()
			cmp, exc := compareTreeElements(v, t.comparator, key, item, compareArgs[:])
			t.mu.Lock()
			if exc != nil {
				return 0, false, exc
			}
			if version != t.version {
				continue retry
			}
			switch {
			case cmp < 0:
				hi = mid
			case cmp > 0:
				lo = mid + 1
			default:
				return mid, true, nil
			}
		}
		return lo, false, nil
	}
}

func (t *treeSetStorage) deleteLocked(i int) {
	switch i {
	case 0:
		t.items[0] = nil
		t.items = t.items[1:]
	default:
		t.items = slices.Delete(t.items, i, i+1)
	}
	t.version++
}

func treeSetCollectionItems(v *vm.VM, collection *vm.Object) ([]*vm.Object, *vm.Object) {
	it, exc := v.CallVirtual(collection, "iterator", "()Ljava/util/Iterator;")
	if exc != nil {
		return nil, exc
	}
	var items []*vm.Object
	for {
		hasNext, exc := v.CallVirtual(it.Ref, "hasNext", "()Z")
		if exc != nil || !hasNext.Bool() {
			return items, exc
		}
		item, exc := v.CallVirtual(it.Ref, "next", "()Ljava/lang/Object;")
		if exc != nil {
			return nil, exc
		}
		items = append(items, item.Ref)
	}
}

func registerTreeSet(v *vm.VM) {
	v.RegisterHostInterface(sortedSetClass, "Ljava/util/Set;")
	v.RegisterHostInterface(navigableSetClass, sortedSetClass)
	v.RegisterHostInterface("Ljava/util/Comparator;")
	treeClass := v.RegisterHostClass(treeSetClass, "Ljava/util/AbstractSet;", navigableSetClass, "Ljava/lang/Cloneable;", "Ljava/io/Serializable;")
	concurrentClass := v.RegisterHostClass(concurrentSkipListSetClass, "Ljava/util/AbstractSet;", navigableSetClass, "Ljava/lang/Cloneable;", "Ljava/io/Serializable;")
	v.RegisterHostClass(treeSetIteratorClass, "Ljava/lang/Object;", "Ljava/util/Iterator;")
	v.RegisterHostClass(reverseTreeComparatorClass, "Ljava/lang/Object;", "Ljava/util/Comparator;")
	register := func(name, desc string, fn vm.NativeFunc) {
		v.RegisterNative(treeSetClass, name, desc, fn)
		v.RegisterNative(concurrentSkipListSetClass, name, desc, fn)
	}

	for _, desc := range []string{"()V", "(Ljava/util/Comparator;)V", "(Ljava/util/Collection;)V", "(Ljava/util/SortedSet;)V"} {
		register("<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			storage := &treeSetStorage{concurrent: v.IsAssignableFrom(self.Class, concurrentClass)}
			if desc == "(Ljava/util/Comparator;)V" {
				storage.comparator = args[0].Ref
			}
			if desc == "(Ljava/util/SortedSet;)V" {
				cmp, exc := v.CallVirtual(args[0].Ref, "comparator", "()Ljava/util/Comparator;")
				if exc != nil {
					return vm.NullVal(), exc
				}
				storage.comparator = cmp.Ref
			}
			set := &javaTreeSet{storage: storage}
			if self.Class.IsHost {
				self.Data = set
			} else {
				self.SetField(treeSetField, vm.RefVal(v.NewObjectWithData(treeSetClass, set)))
			}
			if desc == "(Ljava/util/Collection;)V" || desc == "(Ljava/util/SortedSet;)V" {
				baseClass := treeClass
				if storage.concurrent {
					baseClass = concurrentClass
				}
				_, exc := v.ExecMethod(v.LookupVirtual(baseClass, "addAll", "(Ljava/util/Collection;)Z"), self, args)
				return vm.NullVal(), exc
			}
			return vm.NullVal(), nil
		})
	}

	for _, name := range []string{"add", "contains", "remove"} {
		register(name, "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			t := treeSetOf(self).storage
			if t.concurrent && args[0].Ref == nil {
				return vm.BoolVal(false), v.NewThrowable("Ljava/lang/NullPointerException;", "ConcurrentSkipListSet element")
			}
			t.mu.Lock()
			defer t.mu.Unlock()
			i, found, exc := t.locateLocked(v, args[0].Ref, name == "add")
			if exc != nil {
				return vm.BoolVal(false), exc
			}
			switch name {
			case "add":
				if found {
					return vm.BoolVal(false), nil
				}
				t.items = slices.Insert(t.items, i, args[0].Ref)
				t.version++
				return vm.BoolVal(true), nil
			case "remove":
				if found {
					t.deleteLocked(i)
				}
			}
			return vm.BoolVal(found), nil
		})
	}

	for name, op := range map[string]string{"addAll": "add", "containsAll": "contains", "removeAll": "remove"} {
		register(name, "(Ljava/util/Collection;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items, exc := treeSetCollectionItems(v, args[0].Ref)
			if exc != nil {
				return vm.BoolVal(false), exc
			}
			changed := false
			for _, item := range items {
				res, exc := v.CallVirtual(self, op, "(Ljava/lang/Object;)Z", vm.RefVal(item))
				if exc != nil {
					return vm.BoolVal(false), exc
				}
				if op == "contains" && !res.Bool() {
					return vm.BoolVal(false), nil
				}
				changed = changed || res.Bool()
			}
			return vm.BoolVal(op == "contains" || changed), nil
		})
	}

	register("size", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		t := treeSetOf(self).storage
		t.mu.Lock()
		n := len(t.items)
		t.mu.Unlock()
		return vm.IntVal(int32(n)), nil
	})
	register("clear", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		t := treeSetOf(self).storage
		t.mu.Lock()
		t.items = nil
		t.version++
		t.mu.Unlock()
		return vm.NullVal(), nil
	})
	register("isEmpty", "()Z", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		size, exc := v.CallVirtual(self, "size", "()I")
		return vm.BoolVal(size.Int() == 0), exc
	})
	for _, name := range []string{"first", "last", "pollFirst", "pollLast"} {
		register(name, "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			set := treeSetOf(self)
			t := set.storage
			t.mu.Lock()
			defer t.mu.Unlock()
			poll := name == "pollFirst" || name == "pollLast"
			if len(t.items) == 0 {
				if poll {
					return vm.NullVal(), nil
				}
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "empty TreeSet")
			}
			i := 0
			if (name == "last" || name == "pollLast") != set.reversed {
				i = len(t.items) - 1
			}
			item := t.items[i]
			if poll {
				t.deleteLocked(i)
			}
			return vm.RefVal(item), nil
		})
	}

	for _, name := range []string{"lower", "floor", "ceiling", "higher"} {
		register(name, "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			set := treeSetOf(self)
			t := set.storage
			if t.concurrent && args[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ConcurrentSkipListSet element")
			}
			t.mu.Lock()
			defer t.mu.Unlock()
			if len(t.items) == 0 {
				return vm.NullVal(), nil
			}
			i, found, exc := t.locateLocked(v, args[0].Ref, false)
			if exc != nil {
				return vm.NullVal(), exc
			}
			before := (name == "lower" || name == "floor") != set.reversed
			inclusive := name == "floor" || name == "ceiling"
			switch {
			case before && (!found || !inclusive):
				i--
			case !before && found && !inclusive:
				i++
			}
			if i < 0 || i >= len(t.items) {
				return vm.NullVal(), nil
			}
			return vm.RefVal(t.items[i]), nil
		})
	}

	register("descendingSet", "()Ljava/util/NavigableSet;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		set := treeSetOf(self)
		class := treeSetClass
		if set.storage.concurrent {
			class = concurrentSkipListSetClass
		}
		return vm.RefVal(v.NewObjectWithData(class, &javaTreeSet{storage: set.storage, reversed: !set.reversed})), nil
	})
	register("comparator", "()Ljava/util/Comparator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		set := treeSetOf(self)
		cmp := set.storage.comparator
		if set.reversed {
			cmp = v.NewObjectWithData(reverseTreeComparatorClass, cmp)
		}
		return vm.RefVal(cmp), nil
	})
	v.RegisterNative(reverseTreeComparatorClass, "compare", compareObjectsDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var compareArgs [2]vm.Val
		n, exc := compareTreeElements(v, self.Data.(*vm.Object), args[1].Ref, args[0].Ref, compareArgs[:])
		return vm.IntVal(n), exc
	})

	for _, name := range []string{"iterator", "descendingIterator"} {
		register(name, "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			set := treeSetOf(self)
			t := set.storage
			t.mu.Lock()
			it := &treeSetIterator{set: set, reversed: set.reversed != (name == "descendingIterator"), version: t.version, last: -1}
			if it.reversed {
				it.next = len(t.items) - 1
			}
			if t.concurrent {
				// A snapshot can be traversed safely even if another thread
				// changes the backing set. Iterator removal still updates it.
				it.snapshot = slices.Clone(t.items)
			}
			t.mu.Unlock()
			return vm.RefVal(v.NewObjectWithData(treeSetIteratorClass, it)), nil
		})
	}
	for _, name := range []string{"hasNext", "next", "remove"} {
		descs := map[string]string{"hasNext": "()Z", "next": "()Ljava/lang/Object;", "remove": "()V"}
		v.RegisterNative(treeSetIteratorClass, name, descs[name], func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			it := self.Data.(*treeSetIterator)
			t := it.set.storage
			t.mu.Lock()
			defer t.mu.Unlock()
			items := t.items
			if t.concurrent {
				items = it.snapshot
			}
			hasNext := it.next >= 0 && it.next < len(items)
			if name == "hasNext" {
				return vm.BoolVal(hasNext), nil
			}
			if !t.concurrent && it.version != t.version {
				return vm.NullVal(), v.NewThrowable("Ljava/util/ConcurrentModificationException;", "TreeSet changed")
			}
			if name == "remove" {
				if it.last < 0 {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "no TreeSet element to remove")
				}
				if t.concurrent {
					item := items[it.last]
					it.last = -1
					i, found, exc := t.locateLocked(v, item, false)
					if found {
						t.deleteLocked(i)
					}
					return vm.NullVal(), exc
				}
				t.deleteLocked(it.last)
				it.version = t.version
				it.last = -1
				if !it.reversed {
					it.next--
				}
				return vm.NullVal(), nil
			}
			if !hasNext {
				return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "TreeSet iterator exhausted")
			}
			it.last = it.next
			if it.reversed {
				it.next--
			} else {
				it.next++
			}
			return vm.RefVal(items[it.last]), nil
		})
	}

	for _, desc := range []string{"()[Ljava/lang/Object;", "([Ljava/lang/Object;)[Ljava/lang/Object;"} {
		register("toArray", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items := treeSetOf(self).snapshot()
			arr := (*vm.Object)(nil)
			if len(args) != 0 {
				arr = args[0].Ref
				if arr == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "TreeSet array")
				}
			}
			if arr == nil {
				arr = v.NewArray("[Ljava/lang/Object;", len(items))
			} else if arr.Len() < len(items) {
				arr = v.NewArray(arr.Class.Descriptor, len(items))
			}
			copy(arr.Refs(), items)
			if arr.Len() > len(items) {
				arr.Refs()[len(items)] = nil
			}
			return vm.RefVal(arr), nil
		})
	}
}
