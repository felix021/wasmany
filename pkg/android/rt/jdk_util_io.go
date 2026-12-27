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
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"math"
	mrand "math/rand"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// canonicalCharset returns the JDK name shared by String and NIO operations.
func canonicalCharset(name string) string {
	switch name {
	case "UTF-8", "ISO-8859-1", "US-ASCII", "UTF-16", "UTF-16LE", "UTF-16BE", "GB2312", "GBK",
		"Shift_JIS", "EUC-JP", "Big5", "EUC-KR", "windows-1252":
		return name
	}
	switch strings.ToLower(name) {
	case "utf-8", "utf8", "unicode-1-1-utf-8":
		return "UTF-8"
	case "iso-8859-1", "iso8859-1", "iso_8859_1", "iso8859_1", "iso_8859-1", "iso_8859-1:1987",
		"iso-ir-100", "latin1", "l1", "csisolatin1", "ibm819", "ibm-819", "cp819", "819", "8859_1":
		return "ISO-8859-1"
	case "us-ascii", "ascii", "ascii7", "iso646-us", "iso-ir-6", "iso_646.irv:1983", "iso_646.irv:1991",
		"ansi_x3.4-1968", "ansi_x3.4-1986", "csascii", "ibm367", "cp367", "646", "us":
		return "US-ASCII"
	case "utf-16", "utf16", "utf_16", "unicode", "unicodebig":
		return "UTF-16"
	case "utf-16le", "utf_16le", "x-utf-16le", "unicodelittleunmarked":
		return "UTF-16LE"
	case "utf-16be", "utf_16be", "x-utf-16be", "unicodebigunmarked", "iso-10646-ucs-2":
		return "UTF-16BE"
	case "gb2312", "gb2312-80", "gb2312-1980", "euc_cn", "euc-cn", "x-euc-cn", "euccn",
		"csgb2312", "ibm-1383", "cp1383", "1383", "ibm-euccn", "hp15cn":
		return "GB2312"
	case "gbk", "cp936", "ms936", "windows-936", "windows-936-2000":
		return "GBK"
	case "shift_jis", "shift-jis", "sjis", "ms_kanji", "csshiftjis", "windows-31j", "ms932", "cp932", "x-sjis":
		return "Shift_JIS"
	case "euc-jp", "euc_jp", "eucjp", "cseucpkdfmtjapanese", "x-euc-jp":
		return "EUC-JP"
	case "big5", "csbig5", "cp950", "ms950", "windows-950", "x-mswin-950":
		return "Big5"
	case "euc-kr", "euc_kr", "euckr", "cseuckr", "cp949", "ms949", "windows-949":
		return "EUC-KR"
	case "windows-1252", "cp1252", "ibm1252", "ms1252":
		return "windows-1252"
	default:
		return ""
	}
}

const javaCharsetClass = "Ljava/nio/charset/Charset;"

func lookupCharsetName(v *vm.VM, object *vm.Object) (string, *vm.Object) {
	if object == nil {
		return "", v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null charset name")
	}
	name := v.GoString(object)
	if canonical := canonicalCharset(name); canonical != "" {
		return canonical, nil
	}
	for i := range len(name) {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			i > 0 && strings.IndexByte("-+._:", c) >= 0 {
			continue
		}
		return "", v.NewThrowable("Ljava/nio/charset/IllegalCharsetNameException;", name)
	}
	if name == "" {
		return "", v.NewThrowable("Ljava/nio/charset/IllegalCharsetNameException;", name)
	}
	return "", nil
}

func charsetName(object *vm.Object) string {
	if object != nil {
		if name, ok := object.Data.(string); ok && name != "" {
			return name
		}
	}
	return "UTF-8"
}

type javaList struct {
	mu       sync.RWMutex
	items    []*vm.Object
	waiters  []*vm.Object
	ownerObj *vm.Object
	cmp      *vm.Object
	isPrio   bool
}

func (l *javaList) snapshotItems() []*vm.Object {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.items)
}

// lockUnchangedItems lets a caller commit changes planned against a snapshot.
// Guest equality and ordering methods can re-enter Java or yield the VM lock,
// so the caller must run those methods before taking the write lock.
func (l *javaList) lockUnchangedItems(before []*vm.Object) bool {
	l.mu.Lock()
	if slices.Equal(l.items, before) {
		return true
	}
	l.mu.Unlock()
	return false
}

func (l *javaList) addUnique(item *vm.Object, equal func(*vm.Object) bool) bool {
	for {
		before := l.snapshotItems()
		if slices.ContainsFunc(before, equal) {
			return false
		}
		if l.lockUnchangedItems(before) {
			l.items = append(l.items, item)
			l.mu.Unlock()
			return true
		}
	}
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
	old, _ := m.removeMatching(v, k, nil, false)
	return old
}

// Guest equals may re-enter the map. Compare a snapshot outside the lock,
// then check object identity under the lock before deleting the entry.
func (m *javaMap) removeMatching(v *vm.VM, k, want *vm.Object, conditional bool) (*vm.Object, bool) {
	h := m.keyHash(v, k)
	var small [4]javaMapEntry
	var slots [4]int
retry:
	for {
		m.mu.Lock()
		if len(m.entries) == 0 {
			m.mu.Unlock()
			return nil, false
		}
		m.ensureBucketsLocked()
		indexes := append(slots[:0], m.buckets[h]...)
		entries := small[:0]
		for _, idx := range indexes {
			entries = append(entries, m.entries[idx])
		}
		m.mu.Unlock()
		for i, entry := range entries {
			if !m.keyEq(v, entry.key, k) {
				continue
			}
			if conditional && !m.keyEq(v, want, entry.val) {
				return nil, false
			}
			idx := indexes[i]
			m.mu.Lock()
			if idx >= len(m.entries) || m.entries[idx].key != entry.key || conditional && m.entries[idx].val != entry.val {
				m.mu.Unlock()
				continue retry
			}
			old := m.entries[idx].val
			copy(m.entries[idx:], m.entries[idx+1:])
			m.entries[len(m.entries)-1] = javaMapEntry{}
			m.entries = m.entries[:len(m.entries)-1]
			m.buckets = nil
			m.mu.Unlock()
			return old, true
		}
		return nil, false
	}
}

type javaIter struct {
	items []*vm.Object
	pos   int
}

type descendingDequeIter struct {
	list   *javaList
	next   int
	last   int
	length int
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
	if tree := treeSetOf(o); tree != nil {
		items, _ := tree.snapshot(e.VM)
		return items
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

	// Shared cycle/depth guards live at package level (enterActiveEq / enterActiveHash)
	// so HashMap/ArrayList/HashSet and Android ArrayMap share one per-goroutine stack.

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
	// Attach *javaList in self.Data whenever absent (DEX instance fields live in
	// Object.prims/refs, not self.Data, so DEX subclasses of concrete collections
	// like ArrayList/HashSet must store their backing *javaList in self.Data).
	getList := func(self *vm.Object) *javaList {
		if self == nil {
			return &javaList{}
		}
		if l, ok := self.Data.(*javaList); ok {
			if l.ownerObj == nil {
				l.ownerObj = self
			}
			return l
		}
		l := &javaList{ownerObj: self}
		if self.Data == nil {
			self.Data = l
		}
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
				iterator := v.LookupVirtual(obj.Class, "iterator", "()Ljava/util/Iterator;")
				usesIterator := iterator != nil && (!iterator.Class.IsHost ||
					iterator.Class.Descriptor == "Ljava/util/AbstractSequentialList;" ||
					iterator.Class.Descriptor == treeSetClass ||
					iterator.Class.Descriptor == concurrentSkipListSetClass)
				if !usesIterator && v.IsAssignableFrom(obj.Class, v.ResolveClass("Ljava/util/List;")) &&
					v.LookupVirtual(obj.Class, "get", "(I)Ljava/lang/Object;") != nil {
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
				if usesIterator {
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
		if obj.Class != nil && obj.Class.Descriptor == "Ljava/util/concurrent/ConcurrentHashMap$KeySetView;" {
			if mObj := obj.GetField("_map").Ref; mObj != nil {
				if jm, ok := mObj.Data.(*javaMap); ok && jm != nil {
					jm.mu.RLock()
					out := make([]*vm.Object, 0, len(jm.entries))
					for _, e := range jm.entries {
						out = append(out, e.key)
					}
					jm.mu.RUnlock()
					return out
				}
			}
			return nil
		}
		if l, ok := obj.Data.(*javaList); ok {
			l.mu.RLock()
			cp := append([]*vm.Object(nil), l.items...)
			l.mu.RUnlock()
			return cp
		}
		if tree := treeSetOf(obj); tree != nil {
			return func() []*vm.Object { items, _ := tree.snapshot(v); return items }()
		}
		return nil
	}
	elemHash := func(v *vm.VM, self, x *vm.Object) int32 {
		if x == nil || x == self {
			return 0
		}
		h, exc := v.CallVirtual(x, "hashCode", "()I")
		if exc != nil {
			return 0
		}
		return h.Int()
	}
	snapshotCollectionItems := func(v *vm.VM, obj *vm.Object) ([]*vm.Object, bool) {
		if obj == nil {
			return nil, false
		}
		if obj.Class == nil || obj.Class.IsHost {
			return readListItems(v, obj), true
		}
		itVal, exc := v.CallVirtual(obj, "iterator", "()Ljava/util/Iterator;")
		if exc != nil || itVal.Ref == nil {
			return readListItems(v, obj), true
		}
		var out []*vm.Object
		for len(out) < 1_000_000 {
			hn, ex1 := v.CallVirtual(itVal.Ref, "hasNext", "()Z")
			if ex1 != nil || !hn.Bool() {
				break
			}
			nx, ex2 := v.CallVirtual(itVal.Ref, "next", "()Ljava/lang/Object;")
			if ex2 != nil {
				return nil, false
			}
			out = append(out, nx.Ref)
		}
		return out, true
	}
	const descendingIter = "Ljava/util/DescendingDequeIterator;"
	v.RegisterHostClass(descendingIter, "Ljava/lang/Object;", "Ljava/util/Iterator;")
	v.RegisterNative(descendingIter, "hasNext", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		it := self.Data.(*descendingDequeIter)
		return vm.BoolVal(it.next >= 0), nil
	})
	v.RegisterNative(descendingIter, "next", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		it := self.Data.(*descendingDequeIter)
		if it.next < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "end of deque")
		}
		it.list.mu.RLock()
		defer it.list.mu.RUnlock()
		if len(it.list.items) != it.length {
			return vm.NullVal(), v.NewThrowable("Ljava/util/ConcurrentModificationException;", "deque size changed")
		}
		it.last = it.next
		it.next--
		return vm.RefVal(it.list.items[it.last]), nil
	})
	v.RegisterNative(descendingIter, "remove", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		it := self.Data.(*descendingDequeIter)
		if it.last < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "no deque element to remove")
		}
		it.list.mu.Lock()
		defer it.list.mu.Unlock()
		if len(it.list.items) != it.length {
			return vm.NullVal(), v.NewThrowable("Ljava/util/ConcurrentModificationException;", "deque size changed")
		}
		it.list.items = slices.Delete(it.list.items, it.last, it.last+1)
		it.last = -1
		it.length--
		return vm.NullVal(), nil
	})
	for _, class := range []string{"Ljava/util/ArrayDeque;", "Ljava/util/LinkedList;"} {
		v.RegisterNative(class, "descendingIterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			list := getList(self)
			list.mu.RLock()
			length := len(list.items)
			list.mu.RUnlock()
			return vm.RefVal(v.NewObjectWithData(descendingIter, &descendingDequeIter{
				list: list, next: length - 1, last: -1, length: length,
			})), nil
		})
	}

	listClasses := []string{
		"Ljava/util/AbstractCollection;", "Ljava/util/AbstractList;", "Ljava/util/AbstractQueue;",
		"Ljava/util/Set;", "Ljava/util/AbstractSet;",
		"Ljava/util/ArrayList;", "Ljava/util/LinkedList;", "Ljava/util/Vector;",
		"Ljava/util/Stack;", "Ljava/util/concurrent/CopyOnWriteArrayList;",
		"Ljava/util/HashSet;", "Ljava/util/LinkedHashSet;",
		"Ljava/util/EnumSet;",
		"Ljava/util/concurrent/CopyOnWriteArraySet;",
		"Landroid/util/ArraySet;",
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
				e.setActiveThread(th)
				defer func() { e.setActiveThread(prev) }()
				_, exc := v.CallVirtual(th, "run", "()V")
				if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
					v.Log("[thread-exc] %s: %s", th.Class.Descriptor, v.FormatException(exc))
				}
			})
		}
	}
	insertQueueItem := func(l *javaList, item *vm.Object) {
		if !l.isPrio || item == nil {
			l.mu.Lock()
			l.items = append(l.items, item)
			l.mu.Unlock()
		} else {
			for {
				before := l.snapshotItems()
				i := slices.IndexFunc(before, func(existing *vm.Object) bool {
					var cmp vm.Val
					var exc *vm.Object
					if l.cmp != nil {
						cmp, exc = v.CallVirtual(l.cmp, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", vm.RefVal(item), vm.RefVal(existing))
					} else {
						cmp, exc = v.CallVirtual(item, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(existing))
					}
					return exc == nil && cmp.Int() < 0
				})
				if l.lockUnchangedItems(before) {
					if i < 0 {
						i = len(l.items)
					}
					l.items = slices.Insert(l.items, i, item)
					l.mu.Unlock()
					break
				}
			}
		}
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
	registerTreeSet(v)
	const abstractCollection = "Ljava/util/AbstractCollection;"
	const abstractList = "Ljava/util/AbstractList;"
	const abstractSequentialList = "Ljava/util/AbstractSequentialList;"
	const abstractSet = "Ljava/util/AbstractSet;"
	const abstractQueue = "Ljava/util/AbstractQueue;"
	v.RegisterHostClass(abstractSequentialList, abstractList)
	v.RegisterNative(abstractSequentialList, "listIterator", "(I)Ljava/util/ListIterator;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/AbstractMethodError;", "AbstractSequentialList.listIterator")
	})
	v.RegisterNative(abstractSequentialList, "iterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "listIterator", "(I)Ljava/util/ListIterator;", vm.IntVal(0))
	})
	for _, cls := range listClasses {
		isSet := strings.Contains(cls, "Set")
		isPrio := strings.Contains(cls, "Priority")
		ifaces := []string{"Ljava/util/List;", "Ljava/util/Collection;", "Ljava/lang/Iterable;", "Ljava/util/Queue;", "Ljava/util/Deque;", "Ljava/util/concurrent/BlockingQueue;", "Ljava/io/Serializable;"}
		if isSet {
			ifaces = []string{"Ljava/util/Set;", "Ljava/util/Collection;", "Ljava/lang/Iterable;"}
		}
		super := "Ljava/lang/Object;"
		switch cls {
		case abstractCollection:
			ifaces = []string{"Ljava/util/Collection;"}
		case abstractList:
			super, ifaces = abstractCollection, []string{"Ljava/util/List;"}
		case abstractSet:
			super, ifaces = abstractCollection, []string{"Ljava/util/Set;"}
		case abstractQueue:
			super, ifaces = abstractCollection, []string{"Ljava/util/Queue;"}
		case "Ljava/util/ArrayList;", "Ljava/util/Vector;":
			super = abstractList
		case "Ljava/util/Stack;":
			super = "Ljava/util/Vector;"
		case "Ljava/util/HashSet;", "Ljava/util/EnumSet;", "Ljava/util/concurrent/CopyOnWriteArraySet;":
			super = abstractSet
		case "Ljava/util/LinkedHashSet;":
			super = "Ljava/util/HashSet;"
		case "Ljava/util/LinkedList;":
			super = abstractSequentialList
		case "Ljava/util/ArrayDeque;":
			super = abstractCollection
		case "Ljava/util/PriorityQueue;",
			"Ljava/util/concurrent/LinkedBlockingQueue;",
			"Ljava/util/concurrent/ArrayBlockingQueue;",
			"Ljava/util/concurrent/PriorityBlockingQueue;",
			"Ljava/util/concurrent/SynchronousQueue;",
			"Ljava/util/concurrent/LinkedBlockingDeque;",
			"Ljava/util/concurrent/DelayQueue;",
			"Ljava/util/concurrent/ConcurrentLinkedQueue;",
			"Ljava/util/concurrent/ConcurrentLinkedDeque;":
			super = abstractQueue
		}
		v.RegisterHostClass(cls, super, ifaces...)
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
			if self != nil {
				l.ownerObj = self
				self.Data = l
			}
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
		v.RegisterNative(cls, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			sz, exc := v.CallVirtual(self, "size", "()I")
			return vm.BoolVal(sz.Int() == 0), exc
		})
		v.RegisterNative(cls, "add", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			if isSet {
				item := args[0].Ref
				return vm.BoolVal(l.addUnique(item, func(existing *vm.Object) bool {
					return objEq(v, item, existing)
				})), nil
			}
			insertQueueItem(l, args[0].Ref)
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "addIfAbsent", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			item := args[0].Ref
			added := l.addUnique(item, func(existing *vm.Object) bool {
				return objEq(v, existing, item)
			})
			if added {
				wakeOneWaiter(l)
			}
			return vm.BoolVal(added), nil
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
		v.RegisterNative(cls, "insertElementAt", "(Ljava/lang/Object;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			obj := args[0].Ref
			idx := int(args[1].Int())
			l.mu.Lock()
			if idx < 0 {
				idx = 0
			}
			if idx > len(l.items) {
				idx = len(l.items)
			}
			l.items = append(l.items, nil)
			copy(l.items[idx+1:], l.items[idx:])
			l.items[idx] = obj
			l.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "elementAt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := getList(self)
			idx := int(args[0].Int())
			l.mu.RLock()
			defer l.mu.RUnlock()
			if idx < 0 || idx >= len(l.items) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "elementAt")
			}
			return vm.RefVal(l.items[idx]), nil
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
			for {
				before := l.snapshotItems()
				i := slices.IndexFunc(before, func(item *vm.Object) bool {
					return objEq(v, item, args[0].Ref)
				})
				if i < 0 {
					return vm.BoolVal(false), nil
				}
				if l.lockUnchangedItems(before) {
					l.items = slices.Delete(l.items, i, i+1)
					l.mu.Unlock()
					return vm.BoolVal(true), nil
				}
			}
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
			if len(rm) == 0 {
				return vm.BoolVal(false), nil
			}
			l := getList(self)
			for {
				before := l.snapshotItems()
				kept := make([]*vm.Object, 0, len(before))
				for _, item := range before {
					if !slices.ContainsFunc(rm, func(r *vm.Object) bool { return objEq(v, item, r) }) {
						kept = append(kept, item)
					}
				}
				if len(kept) == len(before) {
					return vm.BoolVal(false), nil
				}
				if l.lockUnchangedItems(before) {
					l.items = kept
					l.mu.Unlock()
					return vm.BoolVal(true), nil
				}
			}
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
		isTrueList := cls == abstractList || cls == "Ljava/util/ArrayList;" || cls == "Ljava/util/LinkedList;" ||
			cls == "Ljava/util/Vector;" || cls == "Ljava/util/Stack;" || cls == "Ljava/util/concurrent/CopyOnWriteArrayList;"
		if isTrueList {
			v.RegisterNative(cls, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				other := args[0].Ref
				if other == self {
					return vm.BoolVal(true), nil
				}
				if other == nil || (other.Class == nil || !v.IsAssignableFrom(other.Class, v.ResolveClass("Ljava/util/List;"))) {
					return vm.BoolVal(false), nil
				}
				seen, tooDeep, leave := enterActiveEq(self, other)
				if seen {
					return vm.BoolVal(true), nil
				}
				if tooDeep {
					return vm.BoolVal(false), nil
				}
				defer leave()
				a, okA := snapshotCollectionItems(v, self)
				b, okB := snapshotCollectionItems(v, other)
				if !okA || !okB || len(a) != len(b) {
					return vm.BoolVal(false), nil
				}
				for i := range a {
					if !objEq(v, a[i], b[i]) {
						return vm.BoolVal(false), nil
					}
				}
				return vm.BoolVal(true), nil
			})
			v.RegisterNative(cls, "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				seen, leave := enterActiveHash(self)
				if seen {
					return vm.IntVal(0), nil
				}
				defer leave()
				a, _ := snapshotCollectionItems(v, self)
				h := int32(1)
				for _, it := range a {
					h = 31*h + elemHash(v, self, it)
				}
				return vm.IntVal(h), nil
			})
		} else if isSet {
			v.RegisterNative(cls, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				other := args[0].Ref
				if other == self {
					return vm.BoolVal(true), nil
				}
				if other == nil || (other.Class == nil || !v.IsAssignableFrom(other.Class, v.ResolveClass("Ljava/util/Set;"))) {
					return vm.BoolVal(false), nil
				}
				seen, tooDeep, leave := enterActiveEq(self, other)
				if seen {
					return vm.BoolVal(true), nil
				}
				if tooDeep {
					return vm.BoolVal(false), nil
				}
				defer leave()
				sz1, ex1 := v.CallVirtual(self, "size", "()I")
				sz2, ex2 := v.CallVirtual(other, "size", "()I")
				if ex1 != nil || ex2 != nil || sz1.Int() != sz2.Int() {
					return vm.BoolVal(false), nil
				}
				ca, ex3 := v.CallVirtual(self, "containsAll", "(Ljava/util/Collection;)Z", args[0])
				return vm.BoolVal(ex3 == nil && ca.Bool()), nil
			})
			v.RegisterNative(cls, "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				seen, leave := enterActiveHash(self)
				if seen {
					return vm.IntVal(0), nil
				}
				defer leave()
				a, _ := snapshotCollectionItems(v, self)
				var h int32
				for _, it := range a {
					h += elemHash(v, self, it)
				}
				return vm.IntVal(h), nil
			})
		}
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
		v.RegisterNative(entryCls, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			other := args[0].Ref
			if other == self {
				return vm.BoolVal(true), nil
			}
			if other == nil || (other.Class == nil || !v.IsAssignableFrom(other.Class, v.ResolveClass("Ljava/util/Map$Entry;"))) {
				return vm.BoolVal(false), nil
			}
			seen, tooDeep, leave := enterActiveEq(self, other)
			if seen {
				return vm.BoolVal(true), nil
			}
			if tooDeep {
				return vm.BoolVal(false), nil
			}
			defer leave()
			okVal, ex1 := v.CallVirtual(other, "getKey", "()Ljava/lang/Object;")
			ovVal, ex2 := v.CallVirtual(other, "getValue", "()Ljava/lang/Object;")
			if ex1 != nil || ex2 != nil {
				return vm.BoolVal(false), nil
			}
			return vm.BoolVal(objEq(v, self.GetField("key").Ref, okVal.Ref) && objEq(v, self.GetField("value").Ref, ovVal.Ref)), nil
		})
		v.RegisterNative(entryCls, "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			seen, leave := enterActiveHash(self)
			if seen {
				return vm.IntVal(0), nil
			}
			defer leave()
			return vm.IntVal(elemHash(v, self, self.GetField("key").Ref) ^ elemHash(v, self, self.GetField("value").Ref)), nil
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
	isBuiltinJavaMapClass := func(desc string) bool {
		for _, mc := range mapClasses {
			if mc == desc {
				return true
			}
		}
		return false
	}
	hasConcreteHostMapSuper := func(c *vm.Class) bool {
		for p := c; p != nil; p = p.Super {
			if p.Descriptor == "Ljava/util/AbstractMap;" {
				return false
			}
			if isBuiltinJavaMapClass(p.Descriptor) {
				return true
			}
		}
		return false
	}
	hasCustomEntrySet := func(v *vm.VM, obj *vm.Object) bool {
		if obj == nil || obj.Class == nil {
			return false
		}
		esM := v.LookupVirtual(obj.Class, "entrySet", "()Ljava/util/Set;")
		return esM != nil && esM.Class != nil && !isBuiltinJavaMapClass(esM.Class.Descriptor)
	}
	// Only pure AbstractMap subclasses (without a concrete host Map backing like
	// HashMap / LinkedHashMap / TreeMap / ConcurrentHashMap) delegate core
	// size/isEmpty/get/containsKey queries to entrySet(). Subclasses of concrete
	// maps (whose overridden entrySet() may call isEmpty() / super.entrySet())
	// read their *javaMap backing directly without infinite recursion.
	usesAbstractMapEntrySet := func(v *vm.VM, obj *vm.Object) bool {
		return obj != nil && !hasConcreteHostMapSuper(obj.Class) && hasCustomEntrySet(v, obj)
	}
	snapshotCustomEntrySet := func(v *vm.VM, obj *vm.Object) ([]javaMapEntry, bool, *vm.Object) {
		seenES, overflow, leaveES := enterActiveEntrySet(obj)
		if overflow {
			return nil, false, v.NewThrowable("Ljava/lang/StackOverflowError;", "AbstractMap.entrySet recursion limit")
		}
		if seenES {
			if m, ok := obj.Data.(*javaMap); ok && m != nil {
				m.mu.RLock()
				cp := append([]javaMapEntry(nil), m.entries...)
				m.mu.RUnlock()
				return cp, true, nil
			}
			return nil, false, nil
		}
		defer leaveES()
		esVal, exc := v.CallVirtual(obj, "entrySet", "()Ljava/util/Set;")
		if exc != nil || esVal.Ref == nil {
			return nil, false, exc
		}
		set := esVal.Ref
		var items []*vm.Object
		_, hostList := set.Data.(*javaList)
		if hostList && set.Class != nil && (set.Class.Descriptor == "Ljava/util/HashSet;" || set.Class.Descriptor == "Ljava/util/LinkedHashSet;" || set.Class.Descriptor == "Ljava/util/TreeSet;") {
			var ok bool
			items, ok = snapshotCollectionItems(v, set)
			if !ok {
				return nil, false, nil
			}
		} else {
			it, exc := v.CallVirtual(set, "iterator", "()Ljava/util/Iterator;")
			if exc != nil || it.Ref == nil {
				return nil, false, exc
			}
			for {
				more, exc := v.CallVirtual(it.Ref, "hasNext", "()Z")
				if exc != nil {
					return nil, false, exc
				}
				if !more.Bool() {
					break
				}
				item, exc := v.CallVirtual(it.Ref, "next", "()Ljava/lang/Object;")
				if exc != nil {
					return nil, false, exc
				}
				items = append(items, item.Ref)
			}
		}
		out := make([]javaMapEntry, 0, len(items))
		for _, entObj := range items {
			if entObj == nil {
				continue
			}
			kv, exc := v.CallVirtual(entObj, "getKey", "()Ljava/lang/Object;")
			if exc != nil {
				return nil, false, exc
			}
			vv, exc := v.CallVirtual(entObj, "getValue", "()Ljava/lang/Object;")
			if exc != nil {
				return nil, false, exc
			}
			out = append(out, javaMapEntry{key: kv.Ref, val: vv.Ref})
		}
		return out, true, nil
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
		ifaces := []string{"Ljava/util/Map;", "Ljava/util/concurrent/ConcurrentMap;", "Ljava/io/Serializable;"}
		if cls == "Ljava/util/TreeMap;" {
			ifaces = append(ifaces, "Ljava/util/SortedMap;", "Ljava/util/NavigableMap;")
		}
		v.RegisterHostClass(cls, super, ifaces...)
		copySourceMapEntries := func(v *vm.VM, srcObj *vm.Object) ([]javaMapEntry, *vm.Object) {
			if srcObj == nil {
				return nil, nil
			}
			if usesAbstractMapEntrySet(v, srcObj) {
				cp, _, exc := snapshotCustomEntrySet(v, srcObj)
				return cp, exc
			}
			if src, ok := srcObj.Data.(*javaMap); ok && src != nil {
				src.mu.RLock()
				cp := append([]javaMapEntry(nil), src.entries...)
				src.mu.RUnlock()
				return cp, nil
			}
			if hasCustomEntrySet(v, srcObj) {
				cp, _, exc := snapshotCustomEntrySet(v, srcObj)
				return cp, exc
			}
			return nil, nil
		}
		v.RegisterNative(cls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := &javaMap{}
			self.Data = m
			if len(args) == 1 && args[0].Ref != nil && v.IsAssignableFrom(args[0].Ref.Class, v.ResolveClass("Ljava/util/Map;")) {
				entries, exc := copySourceMapEntries(v, args[0].Ref)
				if exc != nil {
					return vm.NullVal(), exc
				}
				for _, ent := range entries {
					m.put(v, ent.key, ent.val)
				}
			}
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
				entries, exc := copySourceMapEntries(v, args[0].Ref)
				if exc != nil {
					return vm.NullVal(), exc
				}
				m := getMap(self)
				for _, ent := range entries {
					m.put(v, ent.key, ent.val)
				}
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if usesAbstractMapEntrySet(v, self) {
				entries, ok, exc := snapshotCustomEntrySet(v, self)
				if exc != nil {
					return vm.NullVal(), exc
				}
				if ok {
					for _, ent := range entries {
						if objEq(v, args[0].Ref, ent.key) {
							return vm.RefVal(ent.val), nil
						}
					}
				}
				return vm.NullVal(), nil
			}
			val, _ := getMap(self).get(v, args[0].Ref)
			return vm.RefVal(val), nil
		})
		v.RegisterNative(cls, "containsKey", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if usesAbstractMapEntrySet(v, self) {
				entries, ok, exc := snapshotCustomEntrySet(v, self)
				if exc != nil {
					return vm.BoolVal(false), exc
				}
				if ok {
					for _, ent := range entries {
						if objEq(v, args[0].Ref, ent.key) {
							return vm.BoolVal(true), nil
						}
					}
				}
				return vm.BoolVal(false), nil
			}
			_, ok := getMap(self).get(v, args[0].Ref)
			return vm.BoolVal(ok), nil
		})
		v.RegisterNative(cls, "remove", "(Ljava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if cls == "Ljava/util/concurrent/ConcurrentHashMap;" {
				if args[0].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null key")
				}
				if args[1].Ref == nil {
					return vm.BoolVal(false), nil
				}
			}
			_, removed := getMap(self).removeMatching(v, args[0].Ref, args[1].Ref, true)
			return vm.BoolVal(removed), nil
		})
		v.RegisterNative(cls, "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getMap(self).remove(v, args[0].Ref)), nil
		})
		v.RegisterNative(cls, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if usesAbstractMapEntrySet(v, self) {
				seenES, overflow, leaveES := enterActiveEntrySet(self)
				if overflow {
					return vm.IntVal(0), v.NewThrowable("Ljava/lang/StackOverflowError;", "AbstractMap.entrySet recursion limit")
				}
				if !seenES {
					defer leaveES()
					esVal, exc := v.CallVirtual(self, "entrySet", "()Ljava/util/Set;")
					if exc != nil || esVal.Ref == nil {
						return vm.IntVal(0), exc
					}
					return v.CallVirtual(esVal.Ref, "size", "()I")
				}
			}
			m := getMap(self)
			m.mu.RLock()
			n := len(m.entries)
			m.mu.RUnlock()
			return vm.IntVal(int32(n)), nil
		})
		v.RegisterNative(cls, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if usesAbstractMapEntrySet(v, self) {
				sz, exc := v.CallVirtual(self, "size", "()I")
				return vm.BoolVal(sz.Int() == 0), exc
			}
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
		snapshotMapEntries := func(v *vm.VM, obj *vm.Object) ([]javaMapEntry, bool, *vm.Object) {
			if obj == nil {
				return nil, false, nil
			}
			if hasCustomEntrySet(v, obj) {
				return snapshotCustomEntrySet(v, obj)
			}
			if m, ok := obj.Data.(*javaMap); ok && m != nil {
				m.mu.RLock()
				cp := append([]javaMapEntry(nil), m.entries...)
				m.mu.RUnlock()
				return cp, true, nil
			}
			return nil, true, nil
		}
		isIdentityMap := cls == "Ljava/util/IdentityHashMap;"
		v.RegisterNative(cls, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			other := args[0].Ref
			if other == self {
				return vm.BoolVal(true), nil
			}
			if other == nil || (other.Class == nil || !v.IsAssignableFrom(other.Class, v.ResolveClass("Ljava/util/Map;"))) {
				return vm.BoolVal(false), nil
			}
			seen, tooDeep, leave := enterActiveEq(self, other)
			if seen {
				return vm.BoolVal(true), nil
			}
			if tooDeep {
				return vm.BoolVal(false), nil
			}
			defer leave()
			cp, okMap, exc := snapshotMapEntries(v, self)
			if exc != nil {
				return vm.BoolVal(false), exc
			}
			if !okMap {
				return vm.BoolVal(false), nil
			}
			szVal, ex := v.CallVirtual(other, "size", "()I")
			if ex != nil || int(szVal.Int()) != len(cp) {
				return vm.BoolVal(false), nil
			}
			for _, ent := range cp {
				ov, ex1 := v.CallVirtual(other, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(ent.key))
				if ex1 != nil {
					return vm.BoolVal(false), nil
				}
				if ent.val == nil {
					if ov.Ref != nil {
						return vm.BoolVal(false), nil
					}
					ck, ex2 := v.CallVirtual(other, "containsKey", "(Ljava/lang/Object;)Z", vm.RefVal(ent.key))
					if ex2 != nil || !ck.Bool() {
						return vm.BoolVal(false), nil
					}
				} else if isIdentityMap {
					if ent.val != ov.Ref {
						return vm.BoolVal(false), nil
					}
				} else if !objEq(v, ent.val, ov.Ref) {
					return vm.BoolVal(false), nil
				}
			}
			return vm.BoolVal(true), nil
		})
		v.RegisterNative(cls, "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			seen, leave := enterActiveHash(self)
			if seen {
				return vm.IntVal(0), nil
			}
			defer leave()
			cp, okMap, exc := snapshotMapEntries(v, self)
			if exc != nil {
				return vm.IntVal(0), exc
			}
			if !okMap {
				return vm.IntVal(0), nil
			}
			var h int32
			for _, ent := range cp {
				if isIdentityMap {
					var kh, vh int32
					if ent.key != nil {
						kh = int32(ent.key.ID)
					}
					if ent.val != nil {
						vh = int32(ent.val.ID)
					}
					h += kh ^ vh
				} else {
					h += elemHash(v, self, ent.key) ^ elemHash(v, self, ent.val)
				}
			}
			return vm.IntVal(h), nil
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
	v.RegisterNative("Ljava/util/Properties;", "stringPropertyNames", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := getMap(self)
		m.mu.RLock()
		ks := make([]*vm.Object, 0, len(m.entries))
		for _, ent := range m.entries {
			if ent.key != nil {
				if _, ok := ent.key.Data.(string); ok {
					ks = append(ks, ent.key)
				}
			}
		}
		m.mu.RUnlock()
		return vm.RefVal(v.NewObjectWithData("Ljava/util/LinkedHashSet;", &javaList{items: ks})), nil
	})
	for _, cls := range mapClasses {
		v.RegisterNative(cls, "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if usesAbstractMapEntrySet(v, self) {
				entries, ok, exc := snapshotCustomEntrySet(v, self)
				if exc != nil {
					return vm.NullVal(), exc
				}
				if ok {
					ks := make([]*vm.Object, len(entries))
					for i, ent := range entries {
						ks[i] = ent.key
					}
					return vm.RefVal(v.NewObjectWithData("Ljava/util/LinkedHashSet;", &javaList{items: ks})), nil
				}
			}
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
			if usesAbstractMapEntrySet(v, self) {
				entries, ok, exc := snapshotCustomEntrySet(v, self)
				if exc != nil {
					return vm.NullVal(), exc
				}
				if ok {
					vs := make([]*vm.Object, len(entries))
					for i, ent := range entries {
						vs[i] = ent.val
					}
					return vm.RefVal(e.NewJavaList(vs)), nil
				}
			}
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

	// Common interface fallbacks for JDK collections (Map/List) when receiver is a DEX subclass or proxy.
	for _, ifaceCls := range []string{"Ljava/util/Map;", "Ljava/util/concurrent/ConcurrentMap;"} {
		v.RegisterNative(ifaceCls, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getMap(self).put(v, args[0].Ref, args[1].Ref)), nil
		})
		v.RegisterNative(ifaceCls, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			val, _ := getMap(self).get(v, args[0].Ref)
			return vm.RefVal(val), nil
		})
		v.RegisterNative(ifaceCls, "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getMap(self).remove(v, args[0].Ref)), nil
		})
		v.RegisterNative(ifaceCls, "containsKey", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			_, ok := getMap(self).get(v, args[0].Ref)
			return vm.BoolVal(ok), nil
		})
		v.RegisterNative(ifaceCls, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			n := len(m.entries)
			m.mu.RUnlock()
			return vm.IntVal(int32(n)), nil
		})
		v.RegisterNative(ifaceCls, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			empty := len(m.entries) == 0
			m.mu.RUnlock()
			return vm.BoolVal(empty), nil
		})
		v.RegisterNative(ifaceCls, "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.Lock()
			m.entries = nil
			m.buckets = nil
			m.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(ifaceCls, "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			ks := make([]*vm.Object, len(m.entries))
			for i, ent := range m.entries {
				ks[i] = ent.key
			}
			m.mu.RUnlock()
			return vm.RefVal(v.NewObjectWithData("Ljava/util/LinkedHashSet;", &javaList{items: ks})), nil
		})
		v.RegisterNative(ifaceCls, "values", "()Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m := getMap(self)
			m.mu.RLock()
			vs := make([]*vm.Object, len(m.entries))
			for i, ent := range m.entries {
				vs[i] = ent.val
			}
			m.mu.RUnlock()
			return vm.RefVal(e.NewJavaList(vs)), nil
		})
		v.RegisterNative(ifaceCls, "entrySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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

	// android.util.ArraySet indexed extensions & LongSparseArray / SparseLongArray
	v.RegisterNative("Landroid/util/ArraySet;", "valueAt", "(I)Ljava/lang/Object;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items := getList(self).snapshotItems()
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(items) {
			return vm.RefVal(items[idx]), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "valueAtUnchecked", "(I)Ljava/lang/Object;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items := getList(self).snapshotItems()
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(items) {
			return vm.RefVal(items[idx]), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "indexOf", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items := getList(self).snapshotItems()
		for i, it := range items {
			if objEq(v, it, args[0].Ref) {
				return vm.IntVal(int32(i)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "removeAt", "(I)Ljava/lang/Object;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := getList(self)
		l.mu.Lock()
		defer l.mu.Unlock()
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(l.items) {
			return vm.NullVal(), nil
		}
		old := l.items[idx]
		l.items = append(l.items[:idx], l.items[idx+1:]...)
		return vm.RefVal(old), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "append", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, _ = v.CallVirtual(self, "add", "(Ljava/lang/Object;)Z", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "ensureCapacity", "(I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "addAll", "(Landroid/util/ArraySet;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			_, _ = v.CallVirtual(self, "addAll", "(Ljava/util/Collection;)Z", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArraySet;", "removeAll", "(Landroid/util/ArraySet;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			return v.CallVirtual(self, "removeAll", "(Ljava/util/Collection;)Z", args[0])
		}
		return vm.BoolVal(false), nil
	})

	type longSparseEntry struct {
		k int64
		v vm.Val
	}
	type longSparseState struct {
		mu      sync.RWMutex
		entries []longSparseEntry
	}
	ensureLongSparse := func(self *vm.Object) *longSparseState {
		if st, ok := self.Data.(*longSparseState); ok && st != nil {
			return st
		}
		st := &longSparseState{}
		self.Data = st
		return st
	}
	findLongSparse := func(entries []longSparseEntry, k int64) (int, bool) {
		lo, hi := 0, len(entries)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if entries[mid].k < k {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return lo, lo < len(entries) && entries[lo].k == k
	}
	for _, lsa := range []struct {
		cls   string
		vType string
	}{
		{"Landroid/util/LongSparseArray;", "Ljava/lang/Object;"},
		{"Landroid/util/SparseLongArray;", "J"},
	} {
		lCls, vType := lsa.cls, lsa.vType
		v.RegisterHostClass(lCls, "Ljava/lang/Object;", "Ljava/lang/Cloneable;")
		v.RegisterNative(lCls, "<init>", "", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			ensureLongSparse(self)
			return vm.NullVal(), nil
		})
		for _, pm := range []string{"put", "append"} {
			v.RegisterNative(lCls, pm, "(J"+vType+")V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				st := ensureLongSparse(self)
				k := args[0].Long()
				st.mu.Lock()
				defer st.mu.Unlock()
				if idx, ok := findLongSparse(st.entries, k); ok {
					st.entries[idx].v = args[1]
				} else {
					st.entries = append(st.entries, longSparseEntry{})
					copy(st.entries[idx+1:], st.entries[idx:])
					st.entries[idx] = longSparseEntry{k: k, v: args[1]}
				}
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(lCls, "get", "(J)"+vType, func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			if idx, ok := findLongSparse(st.entries, args[0].Long()); ok {
				return st.entries[idx].v, nil
			}
			if vType == "J" {
				return vm.LongVal(0), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(lCls, "get", "(J"+vType+")"+vType, func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			if idx, ok := findLongSparse(st.entries, args[0].Long()); ok {
				return st.entries[idx].v, nil
			}
			return args[1], nil
		})
		for _, dm := range []string{"delete", "remove"} {
			v.RegisterNative(lCls, dm, "(J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				st := ensureLongSparse(self)
				st.mu.Lock()
				defer st.mu.Unlock()
				if idx, ok := findLongSparse(st.entries, args[0].Long()); ok {
					st.entries = append(st.entries[:idx], st.entries[idx+1:]...)
				}
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(lCls, "removeAt", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.Lock()
			defer st.mu.Unlock()
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(st.entries) {
				st.entries = append(st.entries[:idx], st.entries[idx+1:]...)
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(lCls, "clear", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.Lock()
			st.entries = nil
			st.mu.Unlock()
			return vm.NullVal(), nil
		})
		v.RegisterNative(lCls, "size", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			n := len(st.entries)
			st.mu.RUnlock()
			return vm.IntVal(int32(n)), nil
		})
		v.RegisterNative(lCls, "keyAt", "(I)J", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(st.entries) {
				return vm.LongVal(st.entries[idx].k), nil
			}
			return vm.LongVal(0), nil
		})
		v.RegisterNative(lCls, "valueAt", "(I)"+vType, func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(st.entries) {
				return st.entries[idx].v, nil
			}
			if vType == "J" {
				return vm.LongVal(0), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(lCls, "setValueAt", "(I"+vType+")V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.Lock()
			defer st.mu.Unlock()
			idx := int(args[0].Int())
			if idx >= 0 && idx < len(st.entries) {
				st.entries[idx].v = args[1]
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(lCls, "indexOfKey", "(J)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			idx, ok := findLongSparse(st.entries, args[0].Long())
			if ok {
				return vm.IntVal(int32(idx)), nil
			}
			return vm.IntVal(int32(^idx)), nil
		})
		v.RegisterNative(lCls, "containsKey", "(J)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := ensureLongSparse(self)
			st.mu.RLock()
			defer st.mu.RUnlock()
			_, ok := findLongSparse(st.entries, args[0].Long())
			return vm.BoolVal(ok), nil
		})
	}

	// android.util.LruCache & androidx.collection.LruCache
	for _, lruCls := range []string{"Landroid/util/LruCache;", "Landroidx/collection/LruCache;"} {
		v.RegisterHostClass(lruCls, "Ljava/lang/Object;")
		v.RegisterNative(lruCls, "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.Data = make(map[uint64]*vm.Object)
			return vm.NullVal(), nil
		})
		v.RegisterNative(lruCls, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m, _ := self.Data.(map[uint64]*vm.Object)
			if args[0].Ref == nil || m == nil {
				return vm.NullVal(), nil
			}
			return vm.RefVal(m[uint64(args[0].Ref.ID)]), nil
		})
		v.RegisterNative(lruCls, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m, _ := self.Data.(map[uint64]*vm.Object)
			if m == nil {
				m = make(map[uint64]*vm.Object)
				self.Data = m
			}
			if args[0].Ref == nil {
				return vm.NullVal(), nil
			}
			old := m[uint64(args[0].Ref.ID)]
			m[uint64(args[0].Ref.ID)] = args[1].Ref
			return vm.RefVal(old), nil
		})
		v.RegisterNative(lruCls, "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m, _ := self.Data.(map[uint64]*vm.Object)
			if m == nil || args[0].Ref == nil {
				return vm.NullVal(), nil
			}
			old := m[uint64(args[0].Ref.ID)]
			delete(m, uint64(args[0].Ref.ID))
			return vm.RefVal(old), nil
		})
		v.RegisterNative(lruCls, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			m, _ := self.Data.(map[uint64]*vm.Object)
			return vm.IntVal(int32(len(m))), nil
		})
		v.RegisterNative(lruCls, "evictAll", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.Data = make(map[uint64]*vm.Object)
			return vm.NullVal(), nil
		})
		v.RegisterNative(lruCls, "create", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[0], nil })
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
		val := byte(0)
		if args[1].Bool() {
			val = 1
		}
		if arr != nil {
			for i := range arr.Bytes() {
				arr.Bytes()[i] = val
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([ZIIZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		from, to := int(args[1].Int()), int(args[2].Int())
		val := byte(0)
		if args[3].Bool() {
			val = 1
		}
		if arr != nil {
			for i := from; i < to && i < len(arr.Bytes()); i++ {
				if i >= 0 {
					arr.Bytes()[i] = val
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
		return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{})), nil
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
	nonNullListArg := func(v *vm.VM, arg vm.Val) vm.Val {
		if arg.Ref != nil {
			return arg
		}
		return vm.RefVal(e.NewJavaList(nil))
	}
	nonNullSetArg := func(v *vm.VM, arg vm.Val) vm.Val {
		if arg.Ref != nil {
			return arg
		}
		hs := v.NewObject("Ljava/util/HashSet;")
		_, _ = v.CallVirtual(hs, "<init>", "()V")
		return vm.RefVal(hs)
	}
	nonNullMapArg := func(v *vm.VM, arg vm.Val) vm.Val {
		if arg.Ref != nil {
			return arg
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", &javaMap{}))
	}
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableList", "(Ljava/util/List;)Ljava/util/List;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullListArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableSet", "(Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullSetArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableSortedSet", "(Ljava/util/SortedSet;)Ljava/util/SortedSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			return args[0], nil
		}
		ts := v.NewObject("Ljava/util/TreeSet;")
		_, _ = v.CallVirtual(ts, "<init>", "()V")
		return vm.RefVal(ts), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableCollection", "(Ljava/util/Collection;)Ljava/util/Collection;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullListArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "unmodifiableMap", "(Ljava/util/Map;)Ljava/util/Map;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullMapArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedCollection", "(Ljava/util/Collection;)Ljava/util/Collection;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullListArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedList", "(Ljava/util/List;)Ljava/util/List;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullListArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedSet", "(Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullSetArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "synchronizedMap", "(Ljava/util/Map;)Ljava/util/Map;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return nonNullMapArg(v, args[0]), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "addAll", "(Ljava/util/Collection;[Ljava/lang/Object;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		col, arr := args[0].Ref, args[1].Ref
		if col == nil || arr == nil {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/NullPointerException;", "Collections.addAll")
		}
		changed := false
		for _, item := range arr.Refs() {
			added, exc := v.CallVirtual(col, "add", "(Ljava/lang/Object;)Z", vm.RefVal(item))
			if exc != nil {
				return vm.BoolVal(false), exc
			}
			changed = changed || added.Bool()
		}
		return vm.BoolVal(changed), nil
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
		l, _ := listObj.Data.(*javaList)
		var before, items []*vm.Object
		if l != nil {
			before = l.snapshotItems()
		}
		if l != nil && listObj.Class.IsHost {
			items = slices.Clone(before)
		} else {
			items = readListItems(v, listObj)
		}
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
		if l != nil {
			if !l.lockUnchangedItems(before) {
				return vm.NullVal(), v.NewThrowable("Ljava/util/ConcurrentModificationException;", "list changed during sort")
			}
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
	v.RegisterNative("Ljava/util/UUID;", "nameUUIDFromBytes", "([B)Ljava/util/UUID;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var src []byte
		if args[0].Ref != nil {
			src = args[0].Ref.Bytes()
		}
		sum := md5.Sum(src)
		b := sum[:]
		b[6] = (b[6] & 0x0f) | 0x30
		b[8] = (b[8] & 0x3f) | 0x80
		s := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
		return vm.RefVal(v.NewObjectWithData("Ljava/util/UUID;", s)), nil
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

	registerLocale(v)

	v.RegisterHostClass("Ljava/util/TimeZone;", "Ljava/lang/Object;")
	defTZ := v.NewObject("Ljava/util/TimeZone;")
	v.RegisterNative("Ljava/util/Calendar;", "getTimeZone", "()Ljava/util/TimeZone;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if zone := self.GetField("_zone"); zone.Ref != nil {
			return zone, nil
		}
		return vm.RefVal(defTZ), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "setTimeZone", "(Ljava/util/TimeZone;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_zone", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "getFirstDayOfWeek", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if day := self.GetField("_firstDay"); day.Int() != 0 {
			return day, nil
		}
		return vm.IntVal(1), nil // US default locale
	})
	v.RegisterNative("Ljava/util/Calendar;", "setFirstDayOfWeek", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_firstDay", args[0])
		return vm.NullVal(), nil
	})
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

	registerDateFormats(v)
	registerWeekFields(v)

	// java.util.regex.{Pattern, Matcher}
	type matcherData struct {
		re            *regexp.Regexp
		input         string
		locs          [][]int
		idx           int
		matched       bool
		lastAppendEnd int
	}
	v.RegisterHostClass("Ljava/util/regex/Pattern;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/regex/Matcher;", "Ljava/lang/Object;", "Ljava/util/regex/MatchResult;")
	v.RegisterHostClass("Ljava/util/regex/MatchResult;", "Ljava/lang/Object;")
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
		obj := v.NewObjectWithData("Ljava/util/regex/Pattern;", compileRegex(v.GoString(args[0].Ref), 0))
		obj.SetField("_rawPattern", args[0])
		return vm.RefVal(obj), nil
	})
	v.RegisterNative("Ljava/util/regex/Pattern;", "compile", "(Ljava/lang/String;I)Ljava/util/regex/Pattern;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		obj := v.NewObjectWithData("Ljava/util/regex/Pattern;", compileRegex(v.GoString(args[0].Ref), args[1].Int()))
		obj.SetField("_rawPattern", args[0])
		obj.SetField("_flags", args[1])
		return vm.RefVal(obj), nil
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
		return vm.RefVal(v.NewObjectWithData("Ljava/util/regex/Matcher;", &matcherData{re: re, input: inp, locs: locs, idx: -1, lastAppendEnd: 0})), nil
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
	v.RegisterNative("Ljava/util/regex/Matcher;", "find", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md == nil {
			return vm.BoolVal(false), nil
		}
		start := int(args[0].Int())
		// Convert UTF-16 code unit index to UTF-8 byte offset.
		u16Len := 0
		byteOff := -1
		if start < 0 {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "Illegal start index")
		}
		for i, r := range md.input {
			if u16Len == start {
				byteOff = i
				break
			}
			if r > 0xffff {
				u16Len += 2
			} else {
				u16Len++
			}
		}
		if byteOff < 0 {
			if start == u16Len {
				byteOff = len(md.input)
			} else {
				return vm.BoolVal(false), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "Illegal start index")
			}
		}
		md.lastAppendEnd = 0
		md.matched = false
		md.idx = -1
		if md.re == nil {
			return vm.BoolVal(false), nil
		}
		subLocs := md.re.FindAllStringSubmatchIndex(md.input[byteOff:], -1)
		if len(subLocs) == 0 {
			md.locs = nil
			return vm.BoolVal(false), nil
		}
		shifted := make([][]int, len(subLocs))
		for i, loc := range subLocs {
			cp := make([]int, len(loc))
			for j, off := range loc {
				if off >= 0 {
					cp[j] = off + byteOff
				} else {
					cp[j] = -1
				}
			}
			shifted[i] = cp
		}
		md.locs = shifted
		md.idx = 0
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
	byteToUTF16Off := func(str string, byteOff int) int32 {
		if byteOff < 0 {
			return -1
		}
		if byteOff > len(str) {
			byteOff = len(str)
		}
		u16 := int32(0)
		for _, r := range str[:byteOff] {
			if r > 0xffff {
				u16 += 2
			} else {
				u16++
			}
		}
		return u16
	}
	v.RegisterNative("Ljava/util/regex/Matcher;", "start", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			return vm.IntVal(byteToUTF16Off(md.input, md.locs[md.idx][0])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "start", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		g := int(args[0].Int())
		if md == nil || !md.matched || md.idx < 0 || md.idx >= len(md.locs) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IllegalStateException;", "No match available")
		}
		loc := md.locs[md.idx]
		if g < 0 || g*2 >= len(loc) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "No group")
		}
		return vm.IntVal(byteToUTF16Off(md.input, loc[g*2])), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "end", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md != nil && md.matched && md.idx >= 0 && md.idx < len(md.locs) {
			return vm.IntVal(byteToUTF16Off(md.input, md.locs[md.idx][1])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "end", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		g := int(args[0].Int())
		if md == nil || !md.matched || md.idx < 0 || md.idx >= len(md.locs) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IllegalStateException;", "No match available")
		}
		loc := md.locs[md.idx]
		if g < 0 || g*2+1 >= len(loc) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "No group")
		}
		return vm.IntVal(byteToUTF16Off(md.input, loc[g*2+1])), nil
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
	v.RegisterNative("Ljava/util/regex/Matcher;", "appendReplacement", "(Ljava/lang/StringBuffer;Ljava/lang/String;)Ljava/util/regex/Matcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		if md == nil || !md.matched || md.idx < 0 || md.idx >= len(md.locs) {
			return vm.RefVal(self), nil
		}
		loc := md.locs[md.idx]
		sbRef := args[0].Ref
		existing := ""
		if sbRef != nil {
			existing = v.GoString(sbRef)
		}
		var sb strings.Builder
		sb.WriteString(existing)
		lastEnd := 0
		if md.lastAppendEnd >= 0 && md.lastAppendEnd <= len(md.input) {
			lastEnd = md.lastAppendEnd
		}
		if loc[0] > lastEnd {
			sb.WriteString(md.input[lastEnd:loc[0]])
		}
		repl := v.GoString(args[1].Ref)
		for i := 0; i < len(repl); i++ {
			if repl[i] == '$' && i+1 < len(repl) {
				if repl[i+1] == '$' {
					sb.WriteByte('$')
					i++
					continue
				}
				j := i + 1
				if j < len(repl) && repl[j] == '{' {
					j++
				}
				gStart := j
				for j < len(repl) && repl[j] >= '0' && repl[j] <= '9' {
					j++
				}
				if j > gStart {
					g := 0
					for k := gStart; k < j; k++ {
						g = g*10 + int(repl[k]-'0')
					}
					if j < len(repl) && repl[j] == '}' {
						j++
					}
					if g*2+1 < len(loc) && loc[g*2] >= 0 {
						sb.WriteString(md.input[loc[g*2]:loc[g*2+1]])
					}
					i = j - 1
					continue
				}
			}
			sb.WriteByte(repl[i])
		}
		if sbRef != nil {
			if b, ok := sbRef.Data.(*strings.Builder); ok && b != nil {
				b.Reset()
				b.WriteString(sb.String())
			}
		}
		md.lastAppendEnd = loc[1]
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/util/regex/Matcher;", "appendTail", "(Ljava/lang/StringBuffer;)Ljava/lang/StringBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md, _ := self.Data.(*matcherData)
		sbRef := args[0].Ref
		if md == nil || sbRef == nil {
			return vm.RefVal(sbRef), nil
		}
		existing := v.GoString(sbRef)
		lastEnd := 0
		if md.lastAppendEnd >= 0 && md.lastAppendEnd <= len(md.input) {
			lastEnd = md.lastAppendEnd
		}
		if lastEnd <= len(md.input) {
			if b, ok := sbRef.Data.(*strings.Builder); ok && b != nil {
				b.Reset()
				b.WriteString(existing + md.input[lastEnd:])
			}
		}
		return vm.RefVal(sbRef), nil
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
		v.DrainBackgroundQueue()
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/util/concurrent/RejectedExecutionException;", "Ljava/lang/RuntimeException;")
	execObjWithSize := func(core, mx int32) *vm.Object {
		p := v.NewObject("Ljava/util/concurrent/ThreadPoolExecutor;")
		p.SetField("_corePoolSize", vm.IntVal(core))
		p.SetField("_maxPoolSize", vm.IntVal(mx))
		return p
	}
	schedObj := func() *vm.Object { return v.NewObject("Ljava/util/concurrent/ScheduledThreadPoolExecutor;") }
	schedObjWithSize := func(core, mx int32) *vm.Object {
		p := schedObj()
		p.SetField("_corePoolSize", vm.IntVal(core))
		p.SetField("_maxPoolSize", vm.IntVal(mx))
		return p
	}
	v.RegisterNative("Ljava/util/concurrent/Executors;", "newSingleThreadExecutor", "", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(execObjWithSize(1, 1)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Executors;", "newFixedThreadPool", "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int32(1)
		if len(args) > 0 {
			if args[0].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "nThreads <= 0")
			}
			n = args[0].Int()
		}
		return vm.RefVal(execObjWithSize(n, n)), nil
	})
	for _, fn := range []string{"newCachedThreadPool", "newWorkStealingPool"} {
		v.RegisterNative("Ljava/util/concurrent/Executors;", fn, "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := int32(4)
			if len(args) > 0 && args[0].Ref == nil && args[0].Int() > 0 {
				n = args[0].Int()
			}
			return vm.RefVal(execObjWithSize(2, n)), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/Executors;", "newSingleThreadScheduledExecutor", "", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(schedObjWithSize(1, 1)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Executors;", "newScheduledThreadPool", "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int32(1)
		if len(args) > 0 {
			if args[0].Int() < 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "corePoolSize < 0")
			}
			if args[0].Int() > 0 {
				n = args[0].Int()
			}
		}
		return vm.RefVal(schedObjWithSize(n, n)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ScheduledThreadPoolExecutor;", "<init>", "", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 {
			c := args[0].Int()
			if c <= 0 {
				c = 1
			}
			self.SetField("_corePoolSize", vm.IntVal(c))
			self.SetField("_maxPoolSize", vm.IntVal(c))
		}
		return vm.NullVal(), nil
	})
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
	var poolWorkerSeq atomic.Int64
	newPoolThread := func() *vm.Object {
		id := poolWorkerSeq.Add(1)
		th := v.NewObject("Ljava/lang/Thread;")
		th.SetField("name", vm.RefVal(v.NewString(fmt.Sprintf("pool-worker-%d", id))))
		return th
	}
	type poolExecState struct {
		mu       sync.Mutex
		queue    []*vm.Object
		workers  int
		shutdown bool
		stopNow  bool
		notifyCh chan struct{}
	}
	type futureTaskState struct {
		mu        sync.Mutex
		submitted bool
		started   bool
		done      bool
		cancelled bool
		res       vm.Val
		exc       *vm.Object
		doneCh    chan struct{}
	}
	var execStateInitMu sync.Mutex
	getPoolState := func(pool *vm.Object) *poolExecState {
		if pool == nil {
			return &poolExecState{notifyCh: make(chan struct{})}
		}
		execStateInitMu.Lock()
		st, ok := pool.Data.(*poolExecState)
		if !ok || st == nil {
			st = &poolExecState{notifyCh: make(chan struct{})}
			pool.Data = st
		}
		execStateInitMu.Unlock()
		return st
	}
	poolBroadcastLocked := func(st *poolExecState) {
		if st.notifyCh != nil {
			close(st.notifyCh)
		}
		st.notifyCh = make(chan struct{})
	}
	getFTState := func(ft *vm.Object) *futureTaskState {
		if ft == nil {
			return &futureTaskState{doneCh: make(chan struct{})}
		}
		execStateInitMu.Lock()
		st, ok := ft.Data.(*futureTaskState)
		if !ok || st == nil {
			st = &futureTaskState{doneCh: make(chan struct{})}
			ft.Data = st
		}
		execStateInitMu.Unlock()
		return st
	}
	poolMaxWorkers := func(pool *vm.Object) int {
		core := int(pool.GetField("_corePoolSize").Int())
		mx := int(pool.GetField("_maxPoolSize").Int())
		if core == 1 && (mx == 1 || mx == 0) {
			return 1
		}
		w := mx
		if w <= 0 {
			w = core
		}
		if w <= 0 {
			w = 2
		}
		if w > 8 {
			w = 8
		}
		return w
	}
	futureTaskCls := v.RegisterHostClass("Ljava/util/concurrent/FutureTask;", "Ljava/lang/Object;", "Ljava/lang/Runnable;", "Ljava/util/concurrent/Future;", "Ljava/util/concurrent/RunnableFuture;")
	enqueuePoolTask := func(pool, r *vm.Object) *vm.Object {
		if r == nil {
			return v.NewThrowable("Ljava/lang/NullPointerException;", "Runnable is null")
		}
		if pool == nil {
			return nil
		}
		st := getPoolState(pool)
		maxW := poolMaxWorkers(pool)
		st.mu.Lock()
		if st.shutdown || pool.GetField("_shutdown").Bool() {
			st.shutdown = true
			st.mu.Unlock()
			return v.NewThrowable("Ljava/util/concurrent/RejectedExecutionException;", "Task rejected from shut down executor")
		}
		if r.Class != nil && v.IsAssignableFrom(r.Class, futureTaskCls) {
			ftSt := getFTState(r)
			ftSt.mu.Lock()
			ftSt.submitted = true
			ftSt.mu.Unlock()
		}
		st.queue = append(st.queue, r)
		needSpawn := st.workers < maxW
		if needSpawn {
			st.workers++
		}
		st.mu.Unlock()
		pool.SetField("_tasks", vm.LongVal(pool.GetField("_tasks").Long()+1))
		if !needSpawn {
			return nil
		}
		workerThread := newPoolThread()
		workerLoop := func() {
			prev := e.ActiveThread
			e.setActiveThread(workerThread)
			defer func() { e.setActiveThread(prev) }()
			for {
				closedNow := v.IsClosed()
				if !closedNow && v.Done != nil {
					select {
					case <-v.Done:
						closedNow = true
					default:
					}
				}
				st.mu.Lock()
				if closedNow || st.stopNow || len(st.queue) == 0 {
					st.workers--
					if st.workers <= 0 {
						st.workers = 0
						poolBroadcastLocked(st)
					}
					st.mu.Unlock()
					return
				}
				task := st.queue[0]
				st.queue[0] = nil
				st.queue = st.queue[1:]
				st.mu.Unlock()

				pool.SetField("_active", vm.IntVal(pool.GetField("_active").Int()+1))
				if task != nil && task.Class != nil {
					_, exc := v.CallVirtual(task, "run", "()V")
					if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
						v.Log("[pool-exc] %s: %s", task.Class.Descriptor, v.FormatException(exc))
					}
				}
				cur := pool.GetField("_active").Int() - 1
				if cur < 0 {
					cur = 0
				}
				pool.SetField("_active", vm.IntVal(cur))
				pool.SetField("_completed", vm.LongVal(pool.GetField("_completed").Long()+1))
			}
		}
		if !v.SpawnThread(workerLoop) {
			st.mu.Lock()
			if st.workers > 1 {
				// Existing worker(s) on this pool will drain st.queue cleanly.
				st.workers--
				st.mu.Unlock()
				return nil
			}
			st.mu.Unlock()
			v.PostBg(0, workerLoop)
		}
		return nil
	}
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "execute", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if exc := enqueuePoolTask(self, args[0].Ref); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "<init>", "(Ljava/lang/Runnable;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Runnable is null")
		}
		self.SetField("_runnable", args[0])
		self.SetField("_res", args[1])
		st := getFTState(self)
		st.mu.Lock()
		st.res = args[1]
		st.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "<init>", "(Ljava/util/concurrent/Callable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Callable is null")
		}
		self.SetField("_callable", args[0])
		_ = getFTState(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "run", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getFTState(self)
		st.mu.Lock()
		if st.started || st.done || st.cancelled {
			st.mu.Unlock()
			return vm.NullVal(), nil
		}
		st.started = true
		st.mu.Unlock()

		var res vm.Val = self.GetField("_res")
		var exc *vm.Object
		if r := self.GetField("_runnable").Ref; r != nil {
			_, exc = v.CallVirtual(r, "run", "()V")
		} else if c := self.GetField("_callable").Ref; c != nil {
			res, exc = v.CallVirtual(c, "call", "()Ljava/lang/Object;")
			if exc == nil {
				self.SetField("_res", res)
			}
		}
		self.SetField("_done", vm.BoolVal(true))
		st.mu.Lock()
		st.res = res
		st.exc = exc
		if !st.done {
			st.done = true
			close(st.doneCh)
		}
		st.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "get", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getFTState(self)
		hasTimeout := len(args) >= 2
		st.mu.Lock()
		done := st.done
		started := st.started
		submitted := st.submitted
		cancelled := st.cancelled
		doneCh := st.doneCh
		st.mu.Unlock()
		if cancelled {
			return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/CancellationException;", "FutureTask cancelled")
		}
		if !done && !v.IsBackgroundGoroutine() {
			v.DrainBackgroundQueue()
			st.mu.Lock()
			done = st.done
			started = st.started
			submitted = st.submitted
			cancelled = st.cancelled
			st.mu.Unlock()
			if cancelled {
				return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/CancellationException;", "FutureTask cancelled")
			}
		}
		if !done && !started && !submitted && !hasTimeout && v.ActiveBackgroundThreads() == 0 {
			// Fallback only for unsubmitted FutureTask on single-threaded queues with no active workers.
			prev := e.ActiveThread
			e.setActiveThread(newPoolThread())
			_, _ = v.CallVirtual(self, "run", "()V")
			e.setActiveThread(prev)
		} else if !done {
			waitDur := 30 * time.Second
			if hasTimeout {
				ms := args[0].Long()
				if args[1].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "TimeUnit is null")
				}
				if mv, ex := v.CallVirtual(args[1].Ref, "toMillis", "(J)J", args[0]); ex == nil {
					ms = mv.Long()
				}
				if ms < 0 {
					ms = 0
				}
				if ms > 60_000 {
					ms = 60_000
				}
				waitDur = time.Duration(ms) * time.Millisecond
			}
			deadline := time.Now().Add(waitDur)
			timedOut := false
			for {
				st.mu.Lock()
				nowDone := st.done
				st.mu.Unlock()
				if nowDone || v.IsClosed() {
					break
				}
				rem := time.Until(deadline)
				if rem <= 0 {
					timedOut = true
					break
				}
				slice := rem
				if !v.IsBackgroundGoroutine() && slice > 20*time.Millisecond {
					slice = 20 * time.Millisecond
				}
				aborted := false
				v.YieldGIL(func() {
					t := time.NewTimer(slice)
					defer t.Stop()
					select {
					case <-doneCh:
					case <-v.Done:
						aborted = true
					case <-t.C:
					}
				})
				if aborted || v.IsClosed() {
					break
				}
				if !v.IsBackgroundGoroutine() {
					v.DrainBackgroundQueue()
				}
			}
			if timedOut && hasTimeout {
				st.mu.Lock()
				nowDone := st.done
				st.mu.Unlock()
				if !nowDone {
					return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/TimeoutException;", "FutureTask.get timed out")
				}
			}
		}
		st.mu.Lock()
		res, exc, isCanc := st.res, st.exc, st.cancelled
		st.mu.Unlock()
		if isCanc {
			return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/CancellationException;", "FutureTask cancelled")
		}
		if exc != nil {
			wrap := v.NewThrowable("Ljava/util/concurrent/ExecutionException;", v.FormatException(exc))
			wrap.SetField("cause", vm.RefVal(exc))
			return vm.NullVal(), wrap
		}
		if res.Ref != nil {
			return res, nil
		}
		return self.GetField("_res"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "cancel", "(Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getFTState(self)
		st.mu.Lock()
		if st.done || st.cancelled {
			st.mu.Unlock()
			return vm.BoolVal(false), nil
		}
		st.cancelled = true
		st.done = true
		close(st.doneCh)
		st.mu.Unlock()
		self.SetField("_cancelled", vm.BoolVal(true))
		self.SetField("_done", vm.BoolVal(true))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "isCancelled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getFTState(self)
		st.mu.Lock()
		c := st.cancelled
		st.mu.Unlock()
		return vm.BoolVal(c || self.GetField("_cancelled").Bool()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/FutureTask;", "isDone", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getFTState(self)
		st.mu.Lock()
		d := st.done
		st.mu.Unlock()
		return vm.BoolVal(d || self.GetField("_done").Bool()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Runnable is null")
		}
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		st := getFTState(ft)
		st.mu.Lock()
		st.submitted = true
		st.mu.Unlock()
		if _, exc := v.CallVirtual(self, "execute", "(Ljava/lang/Runnable;)V", vm.RefVal(ft)); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/lang/Runnable;Ljava/lang/Object;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Runnable is null")
		}
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_runnable", vm.RefVal(r))
		ft.SetField("_res", args[1])
		st := getFTState(ft)
		st.mu.Lock()
		st.res = args[1]
		st.submitted = true
		st.mu.Unlock()
		if _, exc := v.CallVirtual(self, "execute", "(Ljava/lang/Runnable;)V", vm.RefVal(ft)); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Ref
		if c == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Callable is null")
		}
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
		ft.SetField("_callable", vm.RefVal(c))
		st := getFTState(ft)
		st.mu.Lock()
		st.submitted = true
		st.mu.Unlock()
		if _, exc := v.CallVirtual(self, "execute", "(Ljava/lang/Runnable;)V", vm.RefVal(ft)); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(ft), nil
	})
	invokeAllImpl := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if st, ok := self.Data.(*poolExecState); ok && st != nil {
				st.mu.Lock()
				isShut := st.shutdown
				st.mu.Unlock()
				if isShut {
					return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/RejectedExecutionException;", "ExecutorService has been shut down")
				}
			}
		}
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "tasks collection is null")
		}
		items, ok := snapshotCollectionItems(v, args[0].Ref)
		if !ok {
			items = readListItems(v, args[0].Ref)
		}
		for _, c := range items {
			if c == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null Callable in invokeAll")
			}
		}
		var futures []*vm.Object
		prev := e.ActiveThread
		e.setActiveThread(newPoolThread())
		defer func() { e.setActiveThread(prev) }()
		for _, c := range items {
			ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
			ft.SetField("_callable", vm.RefVal(c))
			st := getFTState(ft)
			res, exc := v.CallVirtual(c, "call", "()Ljava/lang/Object;")
			if exc == nil {
				ft.SetField("_res", res)
			}
			ft.SetField("_done", vm.BoolVal(true))
			st.mu.Lock()
			st.submitted = true
			st.started = true
			st.done = true
			st.res = res
			st.exc = exc
			close(st.doneCh)
			st.mu.Unlock()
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
				e.setActiveThread(newPoolThread())
				defer func() { e.setActiveThread(prev) }()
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
				e.setActiveThread(newPoolThread())
				defer func() { e.setActiveThread(prev) }()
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
		if len(args) < 2 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Scheduled task is null")
		}
		pst := getPoolState(self)
		pst.mu.Lock()
		isSD := pst.shutdown || self.GetField("_shutdown").Bool()
		pst.mu.Unlock()
		if isSD {
			return vm.NullVal(), v.NewThrowable("Ljava/util/concurrent/RejectedExecutionException;", "Task rejected from shut down executor")
		}
		ft := v.NewObject("Ljava/util/concurrent/FutureTask;")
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
		ftSt := getFTState(ft)
		ftSt.mu.Lock()
		ftSt.submitted = true
		ftSt.mu.Unlock()
		if delay <= 0 {
			if exc := enqueuePoolTask(self, ft); exc != nil {
				return vm.NullVal(), exc
			}
		} else {
			v.PostBg(delay, func() { _ = enqueuePoolTask(self, ft) })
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
		st := getPoolState(self)
		st.mu.Lock()
		st.shutdown = true
		if st.workers == 0 && len(st.queue) == 0 {
			poolBroadcastLocked(st)
		}
		st.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "shutdownNow", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_shutdown", vm.BoolVal(true))
		st := getPoolState(self)
		st.mu.Lock()
		st.shutdown = true
		st.stopNow = true
		drained := st.queue
		st.queue = nil
		if st.workers == 0 {
			poolBroadcastLocked(st)
		}
		st.mu.Unlock()
		return vm.RefVal(e.NewJavaList(drained)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "isShutdown", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getPoolState(self)
		st.mu.Lock()
		sd := st.shutdown
		st.mu.Unlock()
		return vm.BoolVal(sd || self.GetField("_shutdown").Bool()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "isTerminated", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getPoolState(self)
		st.mu.Lock()
		term := (st.shutdown || self.GetField("_shutdown").Bool()) && st.workers == 0 && len(st.queue) == 0
		st.mu.Unlock()
		return vm.BoolVal(term), nil
	})
	v.RegisterNative("Ljava/util/concurrent/ThreadPoolExecutor;", "awaitTermination", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getPoolState(self)
		waitDur := 5 * time.Second
		if len(args) >= 2 {
			ms := args[0].Long()
			if args[1].Ref != nil {
				if mv, ex := v.CallVirtual(args[1].Ref, "toMillis", "(J)J", args[0]); ex == nil {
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
		}
		deadline := time.Now().Add(waitDur)
		for {
			if !v.IsBackgroundGoroutine() {
				v.DrainBackgroundQueue()
			}
			st.mu.Lock()
			term := (st.shutdown || self.GetField("_shutdown").Bool()) && st.workers == 0 && len(st.queue) == 0
			ch := st.notifyCh
			st.mu.Unlock()
			if term {
				return vm.BoolVal(true), nil
			}
			rem := time.Until(deadline)
			if rem <= 0 || v.IsClosed() {
				return vm.BoolVal(false), nil
			}
			slice := rem
			if slice > 20*time.Millisecond {
				slice = 20 * time.Millisecond
			}
			aborted := false
			v.YieldGIL(func() {
				t := time.NewTimer(slice)
				defer t.Stop()
				select {
				case <-ch:
				case <-v.Done:
					aborted = true
				case <-t.C:
				}
			})
			if aborted || v.IsClosed() {
				st.mu.Lock()
				termNow := (st.shutdown || self.GetField("_shutdown").Bool()) && st.workers == 0 && len(st.queue) == 0
				st.mu.Unlock()
				return vm.BoolVal(termNow), nil
			}
		}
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
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("v").Int()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicInteger;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(self.GetField("v").Int())), nil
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
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLong;", "lazySet", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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

	v.RegisterHostInterface("Ljava/util/concurrent/locks/Lock;")
	v.RegisterHostInterface("Ljava/util/concurrent/locks/ReadWriteLock;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/Condition;", "Ljava/lang/Object;")

	var lockInitMu sync.Mutex
	ensureReentrantLock := func(o *vm.Object) *javaReentrantLock {
		if o == nil {
			return newJavaReentrantLock()
		}
		lockInitMu.Lock()
		lk, ok := o.Data.(*javaReentrantLock)
		if !ok || lk == nil {
			lk = newJavaReentrantLock()
			o.Data = lk
		}
		lockInitMu.Unlock()
		return lk
	}
	ensureCondition := func(o *vm.Object) *javaCondition {
		if o == nil {
			return &javaCondition{}
		}
		lockInitMu.Lock()
		c, ok := o.Data.(*javaCondition)
		if !ok || c == nil {
			c = &javaCondition{}
			o.Data = c
		}
		lockInitMu.Unlock()
		return c
	}
	timeUnitToDuration := func(v *vm.VM, amount int64, unitObj *vm.Object) time.Duration {
		if amount <= 0 {
			return 0
		}
		if unitObj != nil {
			if nv, exc := v.CallVirtual(unitObj, "toNanos", "(J)J", vm.LongVal(amount)); exc == nil {
				return time.Duration(nv.Long())
			}
			switch v.GoString(unitObj.GetField("name").Ref) {
			case "NANOSECONDS":
				return time.Duration(amount)
			case "MICROSECONDS":
				return time.Duration(amount) * time.Microsecond
			case "MILLISECONDS":
				return time.Duration(amount) * time.Millisecond
			case "SECONDS":
				return time.Duration(amount) * time.Second
			case "MINUTES":
				return time.Duration(amount) * time.Minute
			case "HOURS":
				return time.Duration(amount) * time.Hour
			case "DAYS":
				return time.Duration(amount) * 24 * time.Hour
			}
		}
		return time.Duration(amount) * time.Millisecond
	}

	for _, cm := range []string{"await", "awaitUninterruptibly"} {
		v.RegisterNative("Ljava/util/concurrent/locks/Condition;", cm, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			cond := ensureCondition(self)
			_, _ = cond.awaitDuration(v, -1)
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/locks/Condition;", "signal", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		ensureCondition(self).signalOne()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/Condition;", "signalAll", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		ensureCondition(self).signalAll()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/Condition;", "awaitNanos", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		nanos := args[0].Long()
		if nanos <= 0 {
			return vm.LongVal(nanos), nil
		}
		_, rem := ensureCondition(self).awaitDuration(v, time.Duration(nanos))
		return vm.LongVal(rem.Nanoseconds()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/Condition;", "await", "(JLjava/util/concurrent/TimeUnit;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
		signaled, _ := ensureCondition(self).awaitDuration(v, dur)
		return vm.BoolVal(signaled), nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantLock;", "Ljava/lang/Object;", "Ljava/util/concurrent/locks/Lock;", "Ljava/io/Serializable;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "Ljava/lang/Object;", "Ljava/util/concurrent/locks/ReadWriteLock;", "Ljava/io/Serializable;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;", "Ljava/lang/Object;", "Ljava/util/concurrent/locks/Lock;", "Ljava/io/Serializable;")
	v.RegisterHostClass("Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;", "Ljava/lang/Object;", "Ljava/util/concurrent/locks/Lock;", "Ljava/io/Serializable;")

	{
		const lockCls = "Ljava/util/concurrent/locks/ReentrantLock;"
		v.RegisterNative(lockCls, "<init>", "", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			ensureReentrantLock(self)
			return vm.NullVal(), nil
		})
		for _, lm := range []string{"lock", "lockInterruptibly"} {
			v.RegisterNative(lockCls, lm, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				ensureReentrantLock(self).lock(v, vm.CurrentGoroutineID())
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(lockCls, "unlock", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			ensureReentrantLock(self).unlock(vm.CurrentGoroutineID())
			return vm.NullVal(), nil
		})
		v.RegisterNative(lockCls, "tryLock", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureReentrantLock(self).tryLock(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(lockCls, "tryLock", "(JLjava/util/concurrent/TimeUnit;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
			return vm.BoolVal(ensureReentrantLock(self).tryLockTimeout(v, vm.CurrentGoroutineID(), dur)), nil
		})
		v.RegisterNative(lockCls, "isHeldByCurrentThread", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureReentrantLock(self).isHeldBy(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(lockCls, "isLocked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureReentrantLock(self).isLocked()), nil
		})
		v.RegisterNative(lockCls, "getHoldCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(ensureReentrantLock(self).holdCount(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(lockCls, "newCondition", "()Ljava/util/concurrent/locks/Condition;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			cond := v.NewObjectWithData("Ljava/util/concurrent/locks/Condition;", &javaCondition{lock: ensureReentrantLock(self)})
			return vm.RefVal(cond), nil
		})
	}

	ensureRWLock := func(self *vm.Object) *javaRWLock {
		if self == nil {
			return newJavaRWLock()
		}
		if rw, ok := self.Data.(*javaRWLock); ok && rw != nil {
			return rw
		}
		lockInitMu.Lock()
		defer lockInitMu.Unlock()
		if rw, ok := self.Data.(*javaRWLock); ok && rw != nil {
			return rw
		}
		rw := newJavaRWLock()
		self.Data = rw
		return rw
	}
	ensureRWReadLockObj := func(self *vm.Object) *javaRWLock {
		if self != nil {
			if rw, ok := self.Data.(*javaRWLock); ok && rw != nil {
				return rw
			}
		}
		return ensureRWLock(self)
	}
	ensureRWWriteLockObj := func(self *vm.Object) *javaRWLock {
		if self != nil {
			if rw, ok := self.Data.(*javaRWLock); ok && rw != nil {
				return rw
			}
		}
		return ensureRWLock(self)
	}

	{
		const rCls = "Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;"
		v.RegisterNative(rCls, "<init>", "", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) > 0 && args[0].Ref != nil {
				self.Data = ensureRWLock(args[0].Ref)
			} else {
				ensureRWLock(self)
			}
			return vm.NullVal(), nil
		})
		for _, lm := range []string{"lock", "lockInterruptibly"} {
			v.RegisterNative(rCls, lm, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				ensureRWReadLockObj(self).lockRead(v, vm.CurrentGoroutineID())
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(rCls, "unlock", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			ensureRWReadLockObj(self).unlockRead(vm.CurrentGoroutineID())
			return vm.NullVal(), nil
		})
		v.RegisterNative(rCls, "tryLock", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureRWReadLockObj(self).tryLockRead(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(rCls, "tryLock", "(JLjava/util/concurrent/TimeUnit;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
			return vm.BoolVal(ensureRWReadLockObj(self).tryLockReadTimeout(v, vm.CurrentGoroutineID(), dur)), nil
		})
		v.RegisterNative(rCls, "newCondition", "()Ljava/util/concurrent/locks/Condition;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "ReadLock does not support conditions")
		})
	}
	{
		const wCls = "Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;"
		v.RegisterNative(wCls, "<init>", "", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) > 0 && args[0].Ref != nil {
				self.Data = ensureRWLock(args[0].Ref)
			} else {
				ensureRWLock(self)
			}
			return vm.NullVal(), nil
		})
		for _, lm := range []string{"lock", "lockInterruptibly"} {
			v.RegisterNative(wCls, lm, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				ensureRWWriteLockObj(self).lockWrite(v, vm.CurrentGoroutineID())
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(wCls, "unlock", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			ensureRWWriteLockObj(self).unlockWrite(vm.CurrentGoroutineID())
			return vm.NullVal(), nil
		})
		v.RegisterNative(wCls, "tryLock", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureRWWriteLockObj(self).tryLockWrite(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(wCls, "tryLock", "(JLjava/util/concurrent/TimeUnit;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
			return vm.BoolVal(ensureRWWriteLockObj(self).tryLockWriteTimeout(v, vm.CurrentGoroutineID(), dur)), nil
		})
		v.RegisterNative(wCls, "isHeldByCurrentThread", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureRWWriteLockObj(self).isWriteHeldBy(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(wCls, "isLocked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(ensureRWWriteLockObj(self).isWriteLocked()), nil
		})
		v.RegisterNative(wCls, "getHoldCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(ensureRWWriteLockObj(self).writeHoldCount(vm.CurrentGoroutineID())), nil
		})
		v.RegisterNative(wCls, "newCondition", "()Ljava/util/concurrent/locks/Condition;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			cond := v.NewObjectWithData("Ljava/util/concurrent/locks/Condition;", &javaCondition{lock: &javaRWWriteReleaser{rw: ensureRWWriteLockObj(self)}})
			return vm.RefVal(cond), nil
		})
	}

	ensureRWLockPair := func(v *vm.VM, self *vm.Object) (*vm.Object, *vm.Object) {
		rw := ensureRWLock(self)
		if self == nil {
			rl := v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;", rw)
			wl := v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;", rw)
			return rl, wl
		}
		lockInitMu.Lock()
		rl := self.GetField("_readLock").Ref
		wl := self.GetField("_writeLock").Ref
		if rl == nil || wl == nil {
			rl = v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;", rw)
			wl = v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;", rw)
			self.SetField("_readLock", vm.RefVal(rl))
			self.SetField("_writeLock", vm.RefVal(wl))
		}
		lockInitMu.Unlock()
		return rl, wl
	}
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ensureRWLockPair(v, self)
		if len(args) > 0 {
			self.SetField("_fair", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "readLock", "", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		rl, _ := ensureRWLockPair(v, self)
		return vm.RefVal(rl), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "writeLock", "", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		_, wl := ensureRWLockPair(v, self)
		return vm.RefVal(wl), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "isFair", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self != nil && self.GetField("_fair").Bool()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "isWriteLocked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(ensureRWLock(self).isWriteLocked()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "isWriteLockedByCurrentThread", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(ensureRWLock(self).isWriteHeldBy(vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "hasQueuedThreads", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "getReadLockCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(ensureRWLock(self).totalReadCount()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "getReadHoldCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(ensureRWLock(self).readHoldCount(vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "getWriteHoldCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(ensureRWLock(self).writeHoldCount(vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/ReentrantReadWriteLock;", "getQueueLength", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})

	ensureStampedLock := func(self *vm.Object) *javaStampedLock {
		if self == nil {
			return newJavaStampedLock()
		}
		if sl, ok := self.Data.(*javaStampedLock); ok && sl != nil {
			return sl
		}
		lockInitMu.Lock()
		defer lockInitMu.Unlock()
		if sl, ok := self.Data.(*javaStampedLock); ok && sl != nil {
			return sl
		}
		sl := newJavaStampedLock()
		self.Data = sl
		return sl
	}
	v.RegisterHostClass("Ljava/util/concurrent/locks/StampedLock;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "<init>", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		ensureStampedLock(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "writeLock", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).writeLock(v, vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "writeLockInterruptibly", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).writeLock(v, vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "tryWriteLock", "()J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).tryWriteLock(vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "tryWriteLock", "(JLjava/util/concurrent/TimeUnit;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
		return vm.LongVal(ensureStampedLock(self).tryWriteLockTimeout(v, vm.CurrentGoroutineID(), dur)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "readLock", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).readLock(v, vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "readLockInterruptibly", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).readLock(v, vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "tryReadLock", "()J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).tryReadLock(vm.CurrentGoroutineID())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "tryReadLock", "(JLjava/util/concurrent/TimeUnit;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dur := timeUnitToDuration(v, args[0].Long(), args[1].Ref)
		return vm.LongVal(ensureStampedLock(self).tryReadLockTimeout(v, vm.CurrentGoroutineID(), dur)), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "tryOptimisticRead", "()J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(ensureStampedLock(self).tryOptimisticRead()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "validate", "(J)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(ensureStampedLock(self).validate(args[0].Long())), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "unlockWrite", "(J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ensureStampedLock(self).unlockWrite(vm.CurrentGoroutineID(), args[0].Long())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "unlockRead", "(J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ensureStampedLock(self).unlockRead(vm.CurrentGoroutineID(), args[0].Long())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "unlock", "(J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ensureStampedLock(self).unlock(vm.CurrentGoroutineID(), args[0].Long())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "isWriteLocked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(ensureStampedLock(self).rw.isWriteLocked()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "isReadLocked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(ensureStampedLock(self).rw.totalReadCount() > 0), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "getReadLockCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(ensureStampedLock(self).rw.totalReadCount()), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "asReadLock", "()Ljava/util/concurrent/locks/Lock;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		sl := ensureStampedLock(self)
		lockInitMu.Lock()
		rl := self.GetField("_slReadLock").Ref
		if rl == nil {
			rl = v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;", sl.rw)
			self.SetField("_slReadLock", vm.RefVal(rl))
		}
		lockInitMu.Unlock()
		return vm.RefVal(rl), nil
	})
	v.RegisterNative("Ljava/util/concurrent/locks/StampedLock;", "asWriteLock", "()Ljava/util/concurrent/locks/Lock;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		sl := ensureStampedLock(self)
		lockInitMu.Lock()
		wl := self.GetField("_slWriteLock").Ref
		if wl == nil {
			wl = v.NewObjectWithData("Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;", sl.rw)
			self.SetField("_slWriteLock", vm.RefVal(wl))
		}
		lockInitMu.Unlock()
		return vm.RefVal(wl), nil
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
			v.DrainBackgroundQueue()
		}
		// Release the Dalvik GIL so Thread.start() / ThreadPoolExecutor goroutines can run and countDown().
		for i := 0; i < 200 && self.GetField("_count").Long() > 0 && e.ActiveDialog == nil; i++ {
			v.YieldGIL(func() { time.Sleep(2 * time.Millisecond) })
			v.DrainBackgroundQueue()
		}
		if self.GetField("_count").Long() > 0 && e.ActiveDialog != nil && e.OnAwaitDialog != nil {
			var shown *DialogState
			for waitIter := 0; waitIter < 1200 && self.GetField("_count").Long() > 0 && e.ActiveDialog != nil; waitIter++ {
				if shown != e.ActiveDialog && e.OnUIUpdate != nil {
					shown = e.ActiveDialog
					e.OnUIUpdate()
				}
				e.OnAwaitDialog()
				v.DrainQueues(0)
			}
		}
		return vm.BoolVal(self.GetField("_count").Long() <= 0), nil
	})

	// java.io.* backed by VFS
	e.registerJavaIO()
	e.registerCryptoZip()
	e.registerNIOZipAndSyncExtras()
	registerJavaRandom(v)
}

type ioInStream struct {
	r       io.Reader
	markPos int64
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
	writableLocation := func(p string) bool {
		p = e.VFS.Norm(p)
		for _, root := range []string{e.VFS.DataDir, "/data/data/" + e.PkgName, "/sdcard", "/storage/emulated/0", "/tmp"} {
			if p == root || strings.HasPrefix(p, root+"/") {
				return true
			}
		}
		return false
	}
	v.RegisterNative("Ljava/io/File;", "canWrite", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(self)
		exists, _ := e.VFS.Exists(p)
		return vm.BoolVal(exists && writableLocation(p) && !e.VFS.IsReadOnly(p)), nil
	})
	v.RegisterNative("Ljava/io/File;", "setReadOnly", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(self)
		return vm.BoolVal(writableLocation(p) && e.VFS.SetWritable(p, false)), nil
	})
	for _, desc := range []string{"(Z)Z", "(ZZ)Z"} {
		v.RegisterNative("Ljava/io/File;", "setWritable", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			p := filePath(self)
			return vm.BoolVal(writableLocation(p) && e.VFS.SetWritable(p, args[0].Bool())), nil
		})
	}
	v.RegisterNative("Ljava/io/File;", "length", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := e.VFS.ReadFileView(filePath(self)); ok {
			return vm.LongVal(int64(len(b))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/File;", "lastModified", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(e.VFS.ModTimeMilli(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "setLastModified", "(J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Long() < 0 {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Negative time")
		}
		return vm.BoolVal(e.VFS.SetModTimeMilli(filePath(self), args[0].Long())), nil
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
			if src == dst {
				return vm.BoolVal(true), nil
			}
			if !writableLocation(src) || e.VFS.WriteFile(dst, b) != nil {
				return vm.BoolVal(false), nil
			}
			if e.VFS.IsReadOnly(src) {
				e.VFS.SetWritable(dst, false)
			}
			return vm.BoolVal(e.VFS.Remove(src)), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/io/File;", "list", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		names := e.VFS.ListDir(filePath(self))
		arr := v.NewArray("[Ljava/lang/String;", len(names))
		for i, n := range names {
			arr.Refs()[i] = v.NewString(n)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "()[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		arr := v.NewArray("[Ljava/io/File;", len(names))
		for i, n := range names {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/io/File;", path.Join(base, n))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "(Ljava/io/FileFilter;)[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			fo := v.NewObjectWithData("Ljava/io/File;", path.Join(base, n))
			if filter == nil {
				kept = append(kept, fo)
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;)Z", vm.RefVal(fo)); exc == nil && okVal.Bool() {
				kept = append(kept, fo)
			}
		}
		arr := v.NewArray("[Ljava/io/File;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "(Ljava/io/FilenameFilter;)[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			if filter == nil {
				kept = append(kept, v.NewObjectWithData("Ljava/io/File;", path.Join(base, n)))
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;Ljava/lang/String;)Z", vm.RefVal(self), vm.RefVal(v.NewString(n))); exc == nil && okVal.Bool() {
				kept = append(kept, v.NewObjectWithData("Ljava/io/File;", path.Join(base, n)))
			}
		}
		arr := v.NewArray("[Ljava/io/File;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "list", "(Ljava/io/FilenameFilter;)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			if filter == nil {
				kept = append(kept, v.NewString(n))
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;Ljava/lang/String;)Z", vm.RefVal(self), vm.RefVal(v.NewString(n))); exc == nil && okVal.Bool() {
				kept = append(kept, v.NewString(n))
			}
		}
		arr := v.NewArray("[Ljava/lang/String;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "getAbsoluteFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getCanonicalFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "setLastModified", "(J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "isAbsolute", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasPrefix(filePath(self), "/")), nil
	})
	v.RegisterNative("Ljava/io/File;", "isHidden", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasPrefix(path.Base(filePath(self)), ".")), nil
	})
	v.RegisterNative("Ljava/io/File;", "canExecute", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "deleteOnExit", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "toURI", "()Ljava/net/URI;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URI;", "file://"+filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "toURL", "()Ljava/net/URL;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URL;", "file://"+filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getTotalSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(4 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "createTempFile", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prefix := "tmp"
		suffix := ".tmp"
		dir := e.VFS.DataDir + "/cache"
		if len(args) >= 1 && args[0].Ref != nil {
			prefix = v.GoString(args[0].Ref)
		}
		if len(args) >= 2 && args[1].Ref != nil {
			suffix = v.GoString(args[1].Ref)
		}
		if len(args) >= 3 && args[2].Ref != nil {
			if d := filePath(args[2].Ref); d != "" {
				dir = d
			}
		}
		p := path.Join(dir, fmt.Sprintf("%s%d%s", prefix, time.Now().UnixNano(), suffix))
		_ = e.VFS.WriteFile(p, nil)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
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
	getISOrDex := func(o *vm.Object) io.Reader {
		if r := getIS(o); r != nil {
			return r
		}
		if o != nil && o.Class != nil && !o.Class.IsHost {
			return &dexISReader{vm: v, obj: o}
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
		if n == 0 {
			if err != nil && err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/NullPointerException;", "read into null byte[]")
		}
		r := getIS(self)
		if r == nil {
			// DEX subclass of InputStream (e.g. Okio RealBufferedSource$1) overrides read([BII)I
			if m := v.LookupVirtual(self.Class, "read", "([BII)I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				return v.ExecMethod(m, self, []vm.Val{args[0], vm.IntVal(0), vm.IntVal(int32(len(arr.Bytes())))})
			}
			if m := v.LookupVirtual(self.Class, "read", "()I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				if len(arr.Bytes()) == 0 {
					return vm.IntVal(0), nil
				}
				val, exc := v.ExecMethod(m, self, nil)
				if exc != nil {
					return vm.IntVal(-1), exc
				}
				c := val.Int()
				if c == -1 {
					return vm.IntVal(-1), nil
				}
				arr.Bytes()[0] = byte(c)
				return vm.IntVal(1), nil
			}
			return vm.IntVal(-1), nil
		}
		if len(arr.Bytes()) == 0 {
			return vm.IntVal(0), nil
		}
		n, err := r.Read(arr.Bytes())
		if n == 0 && err != nil {
			if err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil || ln < 0 || off < 0 || off+ln > len(arr.Bytes()) {
			return vm.IntVal(-1), nil
		}
		if ln == 0 {
			return vm.IntVal(0), nil
		}
		r := getIS(self)
		if r == nil {
			if m := v.LookupVirtual(self.Class, "read", "()I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				val, exc := v.ExecMethod(m, self, nil)
				if exc != nil {
					return vm.IntVal(-1), exc
				}
				c := val.Int()
				if c == -1 {
					return vm.IntVal(-1), nil
				}
				arr.Bytes()[off] = byte(c)
				i := 1
				for ; i < ln; i++ {
					val2, exc2 := v.ExecMethod(m, self, nil)
					if exc2 != nil {
						break
					}
					c2 := val2.Int()
					if c2 == -1 {
						break
					}
					arr.Bytes()[off+i] = byte(c2)
				}
				return vm.IntVal(int32(i)), nil
			}
			return vm.IntVal(-1), nil
		}
		n, err := r.Read(arr.Bytes()[off : off+ln])
		if n == 0 && err != nil {
			if err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "skip", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		want := args[0].Long()
		if r == nil || want <= 0 {
			return vm.LongVal(0), nil
		}
		n, _ := io.CopyN(io.Discard, r, want)
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c, ok := self.Data.(io.Closer); ok {
			_ = c.Close()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "available", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		for depth := 0; r != nil && depth < 8; depth++ {
			if lr, ok := r.(interface{ Len() int }); ok {
				return vm.IntVal(int32(lr.Len())), nil
			}
			if is, ok := r.(*ioInStream); ok {
				r = is.r
				continue
			}
			if js, ok := r.(*javaSocket); ok && js.virtConn != nil {
				js.virtConn.mu.Lock()
				n := js.virtConn.respBuf.Len()
				js.virtConn.mu.Unlock()
				return vm.IntVal(int32(n)), nil
			}
			break
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b []byte
		if args[0].Ref != nil {
			b = args[0].Ref.Bytes()
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "<init>", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b []byte
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				b = args[0].Ref.Bytes()[off : off+ln]
			}
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "markSupported", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if is, ok := self.Data.(*ioInStream); ok && is != nil {
			_, seekable := is.r.(io.Seeker)
			return vm.BoolVal(seekable), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "mark", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if is, ok := self.Data.(*ioInStream); ok && is != nil {
			if sk, ok2 := is.r.(io.Seeker); ok2 {
				pos, _ := sk.Seek(0, io.SeekCurrent)
				is.markPos = pos
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if is, ok := self.Data.(*ioInStream); ok && is != nil {
			if sk, ok2 := is.r.(io.Seeker); ok2 {
				_, _ = sk.Seek(is.markPos, io.SeekStart)
				return vm.NullVal(), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "mark/reset not supported")
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "markSupported", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "mark", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if is, ok := self.Data.(*ioInStream); ok && is != nil {
			if sk, ok2 := is.r.(io.Seeker); ok2 {
				pos, _ := sk.Seek(0, io.SeekCurrent)
				is.markPos = pos
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if is, ok := self.Data.(*ioInStream); ok && is != nil {
			if sk, ok2 := is.r.(io.Seeker); ok2 {
				_, _ = sk.Seek(is.markPos, io.SeekStart)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		if _, ok := e.VFS.ReadFileView(p); !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		if _, ok := e.VFS.ReadFileView(p); !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/io/FileDescriptor;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(self.GetField("_path").Ref)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/FileDescriptor;", p)), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(self.GetField("_path").Ref)
		b, _ := e.VFS.ReadFileView(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", &rafState{path: p, buf: b, readOnly: true})), nil
	})
	for _, desc := range []string{"(Ljava/io/InputStream;)V", "(Ljava/io/InputStream;I)V"} {
		v.RegisterNative("Ljava/io/BufferedInputStream;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 2 && args[1].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
			return vm.NullVal(), nil
		})
	}

	// FilterInputStream & DataInputStream (big-endian Java DataInput over any host or DEX InputStream)
	v.RegisterHostClass("Ljava/io/PushbackInputStream;", "Ljava/io/FilterInputStream;")
	v.RegisterNative("Ljava/io/PushbackInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PushbackInputStream;", "<init>", "(Ljava/io/InputStream;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PushbackInputStream;", "unread", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/io/FilterInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/DataInputStream;", "Ljava/io/FilterInputStream;")
	v.RegisterHostClass("Ljava/io/EOFException;", "Ljava/io/IOException;")
	v.RegisterNative("Ljava/io/FilterInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	disReadFull := func(v *vm.VM, self *vm.Object, dst []byte) *vm.Object {
		r := getIS(self)
		if r == nil {
			return v.NewThrowable("Ljava/io/EOFException;", "null input stream")
		}
		got := 0
		for got < len(dst) {
			n, err := r.Read(dst[got:])
			got += n
			if got >= len(dst) {
				break
			}
			if err != nil {
				if err == io.EOF {
					return v.NewThrowable("Ljava/io/EOFException;", "unexpected EOF")
				}
				return v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			if n == 0 {
				return v.NewThrowable("Ljava/io/EOFException;", "unexpected EOF")
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/io/DataInputStream;", "readFully", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null buffer")
		}
		return vm.NullVal(), disReadFull(v, self, args[0].Ref.Bytes())
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readFully", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null buffer")
		}
		if off < 0 || ln < 0 || off+ln > len(arr.Bytes()) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "readFully bounds")
		}
		return vm.NullVal(), disReadFull(v, self, arr.Bytes()[off:off+ln])
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readBoolean", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.BoolVal(false), exc
		}
		return vm.BoolVal(b[0] != 0), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readByte", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(int8(b[0]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUnsignedByte", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readShort", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(int16(uint16(b[0])<<8 | uint16(b[1])))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUnsignedShort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint16(b[0])<<8 | uint16(b[1]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readChar", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint16(b[0])<<8 | uint16(b[1]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [4]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [8]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.LongVal(0), exc
		}
		val := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
			uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
		return vm.LongVal(int64(val)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readFloat", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [4]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.FloatVal(0), exc
		}
		bits := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		return vm.FloatVal(math.Float32frombits(bits)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readDouble", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [8]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.DoubleVal(0), exc
		}
		bits := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
			uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
		return vm.DoubleVal(math.Float64frombits(bits)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUTF", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var lb [2]byte
		if exc := disReadFull(v, self, lb[:]); exc != nil {
			return vm.NullVal(), exc
		}
		n := int(uint16(lb[0])<<8 | uint16(lb[1]))
		buf := make([]byte, n)
		if exc := disReadFull(v, self, buf); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewString(string(buf))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "skipBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n <= 0 {
			return vm.IntVal(0), nil
		}
		buf := make([]byte, n)
		r := getIS(self)
		if r == nil {
			return vm.IntVal(0), nil
		}
		got := 0
		for got < n {
			k, err := r.Read(buf[got:])
			got += k
			if err != nil || k == 0 {
				break
			}
		}
		return vm.IntVal(int32(got)), nil
	})

	// OutputStream, ByteArrayOutputStream, FileOutputStream, BufferedOutputStream, PrintStream
	type outStream struct {
		path       string
		append     bool
		buf        bytes.Buffer
		flushedLen int
		closed     bool
	}
	v.RegisterHostClass("Ljava/io/OutputStream;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;", "Ljava/io/Flushable;")
	v.RegisterHostClass("Ljava/io/ByteArrayOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/FileOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/BufferedOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/FilterOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/ObjectOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/ObjectInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/io/Closeable;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "writeObject", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			out := self.GetField("out").Ref
			if out != nil {
				// Write minimal Java serialization stream magic + string/tag bytes so output is non-empty
				payload := []byte{0xac, 0xed, 0x00, 0x05, 0x74}
				s := v.GoString(args[0].Ref)
				if s == "" && args[0].Ref.Class != nil {
					s = args[0].Ref.Class.Descriptor
				}
				if len(s) > 65535 {
					s = s[:65535]
				}
				payload = append(payload, byte(len(s)>>8), byte(len(s)))
				payload = append(payload, []byte(s)...)
				arr := v.NewByteArray(payload)
				_, _ = v.CallVirtual(out, "write", "([B)V", vm.RefVal(arr))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			_, _ = v.CallVirtual(out, "flush", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			_, _ = v.CallVirtual(out, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "defaultWriteObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("in", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "readObject", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "defaultReadObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if in := self.GetField("in").Ref; in != nil {
			_, _ = v.CallVirtual(in, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/io/DataOutputStream;", "Ljava/io/FilterOutputStream;")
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
	// Keep the Java-visible `buf` field in sync for ByteArrayOutputStream subclasses
	// (e.g. Flutter's StandardMessageCodec$ExposedByteArrayOutputStream.buffer()).
	syncBAOSBuf := func(self *vm.Object, os *outStream) {
		if self != nil && os != nil && isSubclassDesc(self.Class, "Ljava/io/ByteArrayOutputStream;") {
			self.SetField("buf", vm.RefVal(v.NewByteArray(os.buf.Bytes())))
		}
	}
	flushOS := func(os *outStream) {
		if os == nil || os.path == "" {
			return
		}
		if os.append {
			if os.buf.Len() > 0 {
				_ = e.VFS.AppendFile(os.path, os.buf.Bytes())
				os.buf.Reset()
			}
		} else {
			cur := os.buf.Bytes()
			if os.flushedLen == 0 {
				_ = e.VFS.WriteFile(os.path, cur)
				os.flushedLen = len(cur)
			} else if len(cur) > os.flushedLen {
				_ = e.VFS.AppendFile(os.path, cur[os.flushedLen:])
				os.flushedLen = len(cur)
			}
		}
	}
	v.RegisterNative("Ljava/io/OutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if _, err := w.Write([]byte{byte(args[0].Int())}); err != nil {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.NullVal(), nil
		}
		os := getOS(self)
		os.buf.WriteByte(byte(args[0].Int()))
		syncBAOSBuf(self, os)
		if os.buf.Len() <= 4096 {
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if args[0].Ref != nil {
				if _, err := w.Write(args[0].Ref.Bytes()); err != nil {
					return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
				}
			}
			return vm.NullVal(), nil
		}
		if self.Data == nil && args[0].Ref != nil {
			if m := v.LookupVirtual(self.Class, "write", "([BII)V"); m != nil && m.Class.Descriptor != "Ljava/io/OutputStream;" {
				return v.ExecMethod(m, self, []vm.Val{args[0], vm.IntVal(0), vm.IntVal(int32(len(args[0].Ref.Bytes())))})
			}
		}
		os := getOS(self)
		if args[0].Ref != nil {
			os.buf.Write(args[0].Ref.Bytes())
			syncBAOSBuf(self, os)
			if os.buf.Len() <= 4096 {
				flushOS(os)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if args[0].Ref != nil {
				off, ln := int(args[1].Int()), int(args[2].Int())
				b := args[0].Ref.Bytes()
				if off >= 0 && ln >= 0 && off+ln <= len(b) {
					if _, err := w.Write(b[off : off+ln]); err != nil {
						return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
					}
				}
			}
			return vm.NullVal(), nil
		}
		if self.Data == nil && args[0].Ref != nil {
			if m := v.LookupVirtual(self.Class, "write", "(I)V"); m != nil && m.Class.Descriptor != "Ljava/io/OutputStream;" {
				off, ln := int(args[1].Int()), int(args[2].Int())
				b := args[0].Ref.Bytes()
				for i := 0; i < ln && off+i < len(b); i++ {
					if _, exc := v.ExecMethod(m, self, []vm.Val{vm.IntVal(int32(b[off+i]))}); exc != nil {
						return vm.NullVal(), exc
					}
				}
				return vm.NullVal(), nil
			}
		}
		os := getOS(self)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && ln >= 0 && off+ln <= len(b) {
				os.buf.Write(b[off : off+ln])
				syncBAOSBuf(self, os)
				if os.buf.Len() <= 4096 {
					flushOS(os)
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fl, ok := self.Data.(interface{ Flush() error }); ok {
			_ = fl.Flush()
			return vm.NullVal(), nil
		}
		if _, ok := self.Data.(io.Writer); ok {
			return vm.NullVal(), nil
		}
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cl, ok := self.Data.(io.Closer); ok {
			_ = cl.Close()
			return vm.NullVal(), nil
		}
		if _, ok := self.Data.(io.Writer); ok {
			return vm.NullVal(), nil
		}
		os := getOS(self)
		flushOS(os)
		if os != nil && os.path != "" {
			e.VFS.UnregisterSyncer(os.path)
		}
		os.closed = true
		return vm.NullVal(), nil
	})
	// Keep the Java-visible `buf` field in sync for ByteArrayOutputStream subclasses
	// (e.g. Flutter's StandardMessageCodec$ExposedByteArrayOutputStream.buffer()).
	for _, desc := range []string{"()V", "(I)V"} {
		v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 1 && args[0].Int() < 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			self.Data = &outStream{}
			syncBAOSBuf(self, getOS(self))
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toByteArray", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(getOS(self).buf.Bytes())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getOS(self).buf.Len())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getOS(self).buf.Reset()
		syncBAOSBuf(self, getOS(self))
		return vm.NullVal(), nil
	})
	// FilterOutputStream & DataOutputStream (big-endian DataOutput over any OutputStream)
	dosWrite := func(v *vm.VM, self *vm.Object, data []byte) *vm.Object {
		out := self.GetField("out").Ref
		if out == nil {
			return nil
		}
		if w, ok := out.Data.(io.Writer); ok {
			if _, err := w.Write(data); err != nil {
				return v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			self.SetField("written", vm.IntVal(self.GetField("written").Int()+int32(len(data))))
			return nil
		}
		arr := v.NewByteArray(data)
		_, exc := v.CallVirtual(out, "write", "([B)V", vm.RefVal(arr))
		if exc == nil {
			self.SetField("written", vm.IntVal(self.GetField("written").Int()+int32(len(data))))
		}
		return exc
	}
	v.RegisterNative("Ljava/io/FilterOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte{byte(args[0].Int())})
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return vm.NullVal(), dosWrite(v, self, args[0].Ref.Bytes())
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		b := args[0].Ref.Bytes()
		if off < 0 || ln < 0 || off+ln > len(b) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "write bounds")
		}
		return vm.NullVal(), dosWrite(v, self, b[off:off+ln])
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			return v.CallVirtual(out, "flush", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			return v.CallVirtual(out, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeBoolean", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b byte
		if args[0].Bool() {
			b = 1
		}
		return vm.NullVal(), dosWrite(v, self, []byte{b})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeByte", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte{byte(args[0].Int())})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeShort", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint16(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeChar", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint16(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeInt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint32(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeLong", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint64(args[0].Long())
		return vm.NullVal(), dosWrite(v, self, []byte{
			byte(val >> 56), byte(val >> 48), byte(val >> 40), byte(val >> 32),
			byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val),
		})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeFloat", "(F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := math.Float32bits(args[0].Float())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeDouble", "(D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := math.Float64bits(args[0].Double())
		return vm.NullVal(), dosWrite(v, self, []byte{
			byte(val >> 56), byte(val >> 48), byte(val >> 40), byte(val >> 32),
			byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val),
		})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeBytes", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte(v.GoString(args[0].Ref)))
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeUTF", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := []byte(v.GoString(args[0].Ref))
		buf := make([]byte, 2+len(s))
		buf[0] = byte(len(s) >> 8)
		buf[1] = byte(len(s))
		copy(buf[2:], s)
		return vm.NullVal(), dosWrite(v, self, buf)
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("written"), nil
	})
	for _, desc := range []string{"(Ljava/io/File;)V", "(Ljava/io/File;Z)V", "(Ljava/lang/String;)V", "(Ljava/lang/String;Z)V"} {
		v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			p := e.VFS.Norm(filePath(args[0].Ref))
			appendMode := len(args) > 1 && args[1].Bool()
			if e.VFS.IsReadOnly(p) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p+" (Permission denied)")
			}
			if exists, dir := e.VFS.Exists(p); dir || ((!appendMode || !exists) && e.VFS.WriteFile(p, nil) != nil) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
			}
			os := &outStream{path: p, append: appendMode}
			self.Data = os
			e.VFS.RegisterSyncer(p, func() { flushOS(os) })
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/FileDescriptor;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fd := args[0].Ref
		if fd == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "FileDescriptor is null")
		}
		if rafObj := fd.GetField("_rafOwner").Ref; rafObj != nil {
			if r, ok := rafObj.Data.(*rafState); ok && r != nil {
				self.Data = &rafOutWriter{r: r, e: e}
				self.SetField("_rafOwner", vm.RefVal(rafObj))
				return vm.NullVal(), nil
			}
		}
		if outObj := fd.GetField("_outStream").Ref; outObj != nil {
			if w, ok := outObj.Data.(io.Writer); ok && w != nil {
				self.Data = w
				return vm.NullVal(), nil
			}
			if os, ok := outObj.Data.(*outStream); ok && os != nil {
				self.Data = os
				return vm.NullVal(), nil
			}
		}
		if p, ok := fd.Data.(string); ok && p != "" {
			os := &outStream{path: p}
			self.Data = os
			e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		fd := v.NewObjectWithData("Ljava/io/FileDescriptor;", p)
		if w, ok := self.Data.(*rafOutWriter); ok && w != nil && w.r != nil {
			fd.Data = w.r.path
			if rafObj := self.GetField("_rafOwner").Ref; rafObj != nil {
				fd.SetField("_rafOwner", vm.RefVal(rafObj))
			}
			fd.SetField("_outStream", vm.RefVal(self))
		} else if os, ok := self.Data.(*outStream); ok && os != nil {
			fd.Data = os.path
			fd.SetField("_outStream", vm.RefVal(self))
		}
		return vm.RefVal(fd), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(*rafOutWriter); ok && w != nil && w.r != nil {
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", w.r)), nil
		}
		p := ""
		var b []byte
		if os, ok := self.Data.(*outStream); ok && os != nil {
			p = os.path
			b, _ = e.VFS.ReadFile(p)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", &rafState{path: p, buf: b})), nil
	})
	v.RegisterHostClass("Ljava/io/FileDescriptor;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/io/FileDescriptor;", "sync", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ref := self.GetField("_rafOwner").Ref; ref != nil {
			if r, ok := ref.Data.(*rafState); ok && r != nil {
				r.syncToVFS(e)
			}
		}
		if ref := self.GetField("_outStream").Ref; ref != nil {
			if fl, ok := ref.Data.(interface{ Flush() error }); ok {
				_ = fl.Flush()
			} else if os, ok := ref.Data.(*outStream); ok && os != nil {
				flushOS(os)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileDescriptor;", "valid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.BoolVal(s != ""), nil
	})
	for _, desc := range []string{"(Ljava/io/OutputStream;)V", "(Ljava/io/OutputStream;I)V"} {
		v.RegisterNative("Ljava/io/BufferedOutputStream;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 2 && args[1].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			if len(args) > 0 && args[0].Ref != nil {
				if w, ok := args[0].Ref.Data.(io.Writer); ok {
					self.Data = w
				} else {
					self.Data = getOS(args[0].Ref)
				}
			}
			return vm.NullVal(), nil
		})
	}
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
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, ok := e.VFS.ReadFileView(filePath(args[0].Ref))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", filePath(args[0].Ref))
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		b, ok := e.VFS.ReadFileView(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	for _, desc := range []string{"(Ljava/io/Reader;)V", "(Ljava/io/Reader;I)V"} {
		v.RegisterNative("Ljava/io/BufferedReader;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 2 && args[1].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			if len(args) > 0 {
				r := getISOrDex(args[0].Ref)
				if r != nil {
					self.Data = bufio.NewReader(r)
				}
			}
			return vm.NullVal(), nil
		})
	}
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
	v.RegisterNative("Ljava/io/BufferedReader;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		br, ok := self.Data.(*bufio.Reader)
		if !ok || br == nil {
			return vm.IntVal(-1), nil
		}
		r, _, err := br.ReadRune()
		if err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(r)), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if br, ok := self.Data.(*bufio.Reader); ok && br != nil {
			r, _, err := br.ReadRune()
			if err != nil {
				return vm.IntVal(-1), nil
			}
			return vm.IntVal(int32(r)), nil
		}
		r := getIS(self)
		if r == nil {
			return vm.IntVal(-1), nil
		}
		var b [1]byte
		n, err := r.Read(b[:])
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([CII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var r io.Reader
		if br, ok := self.Data.(*bufio.Reader); ok && br != nil {
			r = br
		} else {
			r = getIS(self)
		}
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if r == nil || arr == nil || ln <= 0 {
			return vm.IntVal(-1), nil
		}
		if off+ln > len(arr.Ints()) {
			ln = len(arr.Ints()) - off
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
			arr.Ints()[off+i] = int64(ch)
		}
		return vm.IntVal(int32(len(runes))), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([C)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(-1), nil
		}
		return v.CallVirtual(self, "read", "([CII)I", args[0], vm.IntVal(0), vm.IntVal(int32(len(arr.Ints()))))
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
	for _, desc := range []string{"(Ljava/io/Writer;)V", "(Ljava/io/Writer;I)V"} {
		v.RegisterNative("Ljava/io/BufferedWriter;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 2 && args[1].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			if len(args) > 0 {
				self.Data = getOS(args[0].Ref)
			}
			return vm.NullVal(), nil
		})
	}
	for _, desc := range []string{"()V", "(I)V"} {
		v.RegisterNative("Ljava/io/StringWriter;", "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 1 && args[0].Int() < 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid buffer size")
			}
			self.Data = &outStream{}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/io/StringWriter;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "print", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "print", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			res, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;")
			if exc == nil {
				os.buf.WriteString(v.GoString(res.Ref))
			}
		} else {
			os.buf.WriteString("null")
		}
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			res, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;")
			if exc == nil {
				os.buf.WriteString(v.GoString(res.Ref))
			}
		} else {
			os.buf.WriteString("null")
		}
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteRune(rune(args[0].Int()))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			for i := off; i < off+ln && i < len(args[0].Ref.Ints()); i++ {
				os.buf.WriteRune(rune(args[0].Ref.Ints()[i]))
			}
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([C)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			for _, c := range args[0].Ref.Ints() {
				os.buf.WriteRune(rune(c))
			}
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(Ljava/lang/String;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		s := v.GoString(args[0].Ref)
		off, ln := int(args[1].Int()), int(args[2].Int())
		if off >= 0 && off+ln <= len(s) {
			os.buf.WriteString(s[off : off+ln])
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "append", "(Ljava/lang/CharSequence;)Ljava/io/Writer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "append", "(C)Ljava/io/Writer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteRune(rune(args[0].Int()))
		flushOS(os)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr != nil && ln > 0 && off >= 0 && off < len(arr.Ints()) {
			end := off + ln
			if end > len(arr.Ints()) {
				end = len(arr.Ints())
			}
			runes := make([]rune, end-off)
			for i := off; i < end; i++ {
				runes[i-off] = rune(arr.Ints()[i])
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

	// java.io.RandomAccessFile (backed by shared *rafState for FileChannel & FileDescriptor)
	v.RegisterHostClass("Ljava/io/RandomAccessFile;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/io/AutoCloseable;", "Ljava/io/DataInput;", "Ljava/io/DataOutput;")
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/io/File;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		mode := ""
		if len(args) > 1 {
			mode = v.GoString(args[1].Ref)
		}
		var b []byte
		if strings.Contains(mode, "w") {
			if e.VFS.IsReadOnly(p) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p+" (Permission denied)")
			}
			b, _ = e.VFS.ReadFile(p)
		} else {
			b, _ = e.VFS.ReadFileView(p)
		}
		e.NoteOpenedMediaFile(p, b)
		r := &rafState{path: p, buf: b, readOnly: !strings.Contains(mode, "w")}
		self.Data = r
		if strings.Contains(mode, "w") {
			e.VFS.RegisterSyncer(p, func() { r.syncToVFS(e) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		mode := ""
		if len(args) > 1 {
			mode = v.GoString(args[1].Ref)
		}
		var b []byte
		if strings.Contains(mode, "w") {
			if e.VFS.IsReadOnly(p) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p+" (Permission denied)")
			}
			b, _ = e.VFS.ReadFile(p)
		} else {
			b, _ = e.VFS.ReadFileView(p)
		}
		e.NoteOpenedMediaFile(p, b)
		r := &rafState{path: p, buf: b, readOnly: !strings.Contains(mode, "w")}
		self.Data = r
		if strings.Contains(mode, "w") {
			e.VFS.RegisterSyncer(p, func() { r.syncToVFS(e) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "seek", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			r.pos = args[0].Long()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getFilePointer", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			return vm.LongVal(r.pos), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if r, ok := self.Data.(*rafState); ok && r != nil {
			p = r.path
		}
		fd := v.NewObjectWithData("Ljava/io/FileDescriptor;", p)
		fd.SetField("_rafOwner", vm.RefVal(self))
		return vm.RefVal(fd), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", r)), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := r.buf[r.pos]
			r.pos++
			return vm.IntVal(int32(b)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.pos >= int64(len(r.buf)) {
				return vm.IntVal(-1), nil
			}
			n := copy(args[0].Ref.Bytes(), r.buf[r.pos:])
			r.pos += int64(n)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.pos >= int64(len(r.buf)) {
				return vm.IntVal(-1), nil
			}
			off, ln := int(args[1].Int()), int(args[2].Int())
			n := copy(args[0].Ref.Bytes()[off:off+ln], r.buf[r.pos:])
			r.pos += int64(n)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readFully", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			dst := args[0].Ref.Bytes()
			if int(r.pos)+len(dst) > len(r.buf) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/EOFException;", "readFully EOF")
			}
			n := copy(dst, r.buf[r.pos:])
			r.pos += int64(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readFully", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off < 0 || ln < 0 || off+ln > len(args[0].Ref.Bytes()) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "readFully bounds")
			}
			if int(r.pos)+ln > len(r.buf) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/EOFException;", "readFully EOF")
			}
			n := copy(args[0].Ref.Bytes()[off:off+ln], r.buf[r.pos:int(r.pos)+ln])
			r.pos += int64(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readByte", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := int8(r.buf[r.pos])
			r.pos++
			return vm.IntVal(int32(b)), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readByte EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readUnsignedByte", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := int32(r.buf[r.pos])
			r.pos++
			return vm.IntVal(b), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readUnsignedByte EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readShort", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+2 <= int64(len(r.buf)) {
			val := int16(uint16(r.buf[r.pos])<<8 | uint16(r.buf[r.pos+1]))
			r.pos += 2
			return vm.IntVal(int32(val)), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readShort EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readUnsignedShort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+2 <= int64(len(r.buf)) {
			val := int32(uint16(r.buf[r.pos])<<8 | uint16(r.buf[r.pos+1]))
			r.pos += 2
			return vm.IntVal(val), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readUnsignedShort EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+4 <= int64(len(r.buf)) {
			val := int32(uint32(r.buf[r.pos])<<24 | uint32(r.buf[r.pos+1])<<16 | uint32(r.buf[r.pos+2])<<8 | uint32(r.buf[r.pos+3]))
			r.pos += 4
			return vm.IntVal(val), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readInt EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+8 <= int64(len(r.buf)) {
			var u uint64
			for i := int64(0); i < 8; i++ {
				u = (u << 8) | uint64(r.buf[r.pos+i])
			}
			r.pos += 8
			return vm.LongVal(int64(u)), nil
		}
		return vm.LongVal(0), v.NewThrowable("Ljava/io/EOFException;", "readLong EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "writeInt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			x := uint32(args[0].Int())
			b := [4]byte{byte(x >> 24), byte(x >> 16), byte(x >> 8), byte(x)}
			r.writeAt(e, r.pos, b[:])
			r.pos += 4
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "writeLong", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			x := uint64(args[0].Long())
			b := [8]byte{byte(x >> 56), byte(x >> 48), byte(x >> 40), byte(x >> 32), byte(x >> 24), byte(x >> 16), byte(x >> 8), byte(x)}
			r.writeAt(e, r.pos, b[:])
			r.pos += 8
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "skipBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			n := int64(args[0].Int())
			if n <= 0 {
				return vm.IntVal(0), nil
			}
			rem := int64(len(r.buf)) - r.pos
			if n > rem {
				n = rem
			}
			if n < 0 {
				n = 0
			}
			r.pos += n
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "reverse", "(Ljava/util/List;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if l, ok := args[0].Ref.Data.(*javaList); ok && l != nil {
				l.mu.Lock()
				for i, j := 0, len(l.items)-1; i < j; i, j = i+1, j-1 {
					l.items[i], l.items[j] = l.items[j], l.items[i]
				}
				l.mu.Unlock()
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Collection;", "removeIf", "(Ljava/util/function/Predicate;)Z", removeCollectionIf)
	// java.util.Stack
	stackList := func(self *vm.Object) *javaList {
		l, ok := self.Data.(*javaList)
		if !ok || l == nil {
			l = &javaList{}
			self.Data = l
		}
		return l
	}
	v.RegisterNative("Ljava/util/Stack;", "push", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.Lock()
		l.items = append(l.items, args[0].Ref)
		l.mu.Unlock()
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Stack;", "pop", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.items) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/util/EmptyStackException;", "empty stack")
		}
		top := l.items[len(l.items)-1]
		l.items = l.items[:len(l.items)-1]
		return vm.RefVal(top), nil
	})
	v.RegisterNative("Ljava/util/Stack;", "peek", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.RLock()
		defer l.mu.RUnlock()
		if len(l.items) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/util/EmptyStackException;", "empty stack")
		}
		return vm.RefVal(l.items[len(l.items)-1]), nil
	})
	v.RegisterNative("Ljava/util/Stack;", "empty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.RLock()
		empty := len(l.items) == 0
		l.mu.RUnlock()
		return vm.BoolVal(empty), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			b := [1]byte{byte(args[0].Int())}
			r.writeAt(e, r.pos, b[:])
			r.pos++
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			src := args[0].Ref.Bytes()
			r.writeAt(e, r.pos, src)
			r.pos += int64(len(src))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			off, ln := int(args[1].Int()), int(args[2].Int())
			src := args[0].Ref.Bytes()[off : off+ln]
			r.writeAt(e, r.pos, src)
			r.pos += int64(ln)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "setLength", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			if r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "file opened for reading")
			}
			ln := int(args[0].Long())
			if ln < 0 {
				ln = 0
			}
			if ln < len(r.buf) {
				r.buf = r.buf[:ln]
			} else if ln > len(r.buf) {
				r.buf = append(r.buf, make([]byte, ln-len(r.buf))...)
			}
			r.dirty = true
			r.syncToVFS(e)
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
			r.syncToVFS(e)
			e.VFS.UnregisterSyncer(r.path)
		}
		return vm.NullVal(), nil
	})

	// java.nio.charset.* & java.nio.file.*
	v.RegisterHostClass(javaCharsetClass, "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/charset/IllegalCharsetNameException;", "Ljava/lang/IllegalArgumentException;")
	v.RegisterHostClass("Ljava/nio/charset/UnsupportedCharsetException;", "Ljava/lang/IllegalArgumentException;")
	const standardCharsets = "Ljava/nio/charset/StandardCharsets;"
	v.RegisterHostClass(standardCharsets, "Ljava/lang/Object;")
	charsets := map[string]*vm.Object{
		"GB2312":       v.NewObjectWithData(javaCharsetClass, "GB2312"),
		"GBK":          v.NewObjectWithData(javaCharsetClass, "GBK"),
		"Shift_JIS":    v.NewObjectWithData(javaCharsetClass, "Shift_JIS"),
		"EUC-JP":       v.NewObjectWithData(javaCharsetClass, "EUC-JP"),
		"Big5":         v.NewObjectWithData(javaCharsetClass, "Big5"),
		"EUC-KR":       v.NewObjectWithData(javaCharsetClass, "EUC-KR"),
		"windows-1252": v.NewObjectWithData(javaCharsetClass, "windows-1252"),
	}
	for _, pair := range [][2]string{
		{"UTF_8", "UTF-8"}, {"ISO_8859_1", "ISO-8859-1"}, {"US_ASCII", "US-ASCII"},
		{"UTF_16", "UTF-16"}, {"UTF_16LE", "UTF-16LE"}, {"UTF_16BE", "UTF-16BE"},
	} {
		object := v.NewObjectWithData(javaCharsetClass, pair[1])
		charsets[pair[1]] = object
		v.RegisterStaticField(standardCharsets, pair[0], javaCharsetClass, vm.RefVal(object))
	}
	v.RegisterNative(javaCharsetClass, "forName", "(Ljava/lang/String;)Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, err := lookupCharsetName(v, args[0].Ref)
		if err != nil {
			return vm.NullVal(), err
		}
		if charset := charsets[name]; charset != nil {
			return vm.RefVal(charset), nil
		}
		return vm.NullVal(), v.NewThrowable("Ljava/nio/charset/UnsupportedCharsetException;", v.GoString(args[0].Ref))
	})
	v.RegisterNative(javaCharsetClass, "defaultCharset", "()Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(charsets["UTF-8"]), nil
	})
	for _, name := range []string{"name", "displayName", "toString"} {
		v.RegisterNative(javaCharsetClass, name, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewString(charsetName(self))), nil
		})
	}

	v.RegisterHostClass("Ljava/nio/file/Paths;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Path;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Files;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/FileSystemException;", "Ljava/io/IOException;")
	v.RegisterHostClass("Ljava/nio/file/NoSuchFileException;", "Ljava/nio/file/FileSystemException;")
	v.RegisterHostClass("Ljava/nio/file/LinkOption;", "Ljava/lang/Enum;")
	noFollow := v.NewObject("Ljava/nio/file/LinkOption;")
	noFollow.SetField("name", vm.RefVal(v.NewString("NOFOLLOW_LINKS")))
	noFollow.SetField("ordinal", vm.IntVal(0))
	v.RegisterStaticField("Ljava/nio/file/LinkOption;", "NOFOLLOW_LINKS", "Ljava/nio/file/LinkOption;", vm.RefVal(noFollow))
	v.RegisterHostClass("Ljava/nio/file/attribute/UserPrincipal;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/GroupPrincipal;", "Ljava/nio/file/attribute/UserPrincipal;")
	v.RegisterHostClass("Ljava/nio/file/attribute/FileTime;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/BasicFileAttributes;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/PosixFileAttributes;", "Ljava/nio/file/attribute/BasicFileAttributes;")
	nioStatMeta := func(p string) (devMaj, devMin, uid, gid uint32, ino uint64, ownerName string) {
		cp := path.Clean(p)
		switch {
		case cp == "/sys" || strings.HasPrefix(cp, "/sys/"):
			devMaj, devMin, uid, gid, ownerName = 0, 20, 0, 0, "root"
		case cp == "/proc" || strings.HasPrefix(cp, "/proc/"):
			devMaj, devMin, uid, gid, ownerName = 0, 4, 0, 0, "root"
		case cp == "/dev" || strings.HasPrefix(cp, "/dev/"):
			devMaj, devMin, uid, gid, ownerName = 0, 5, 0, 0, "root"
		case cp == "/system" || strings.HasPrefix(cp, "/system/") || cp == "/etc" || strings.HasPrefix(cp, "/etc/") || cp == "/system_ext" || strings.HasPrefix(cp, "/system_ext/") || cp == "/product" || strings.HasPrefix(cp, "/product/") || cp == "/apex" || strings.HasPrefix(cp, "/apex/") || cp == "/bin" || cp == "/sbin" || cp == "/":
			devMaj, devMin, uid, gid, ownerName = 253, 0, 0, 0, "root"
		case cp == "/vendor" || strings.HasPrefix(cp, "/vendor/") || cp == "/odm" || strings.HasPrefix(cp, "/odm/"):
			devMaj, devMin, uid, gid, ownerName = 253, 1, 0, 0, "root"
		case cp == "/storage" || strings.HasPrefix(cp, "/storage/") || cp == "/sdcard" || strings.HasPrefix(cp, "/sdcard/"):
			devMaj, devMin, uid, gid, ownerName = 0, 65, 0, 1028, "root"
		case cp == "/data" || cp == "/data/data" || cp == "/data/user" || cp == "/data/user/0" || cp == "/data/app" || strings.HasPrefix(cp, "/data/app/") || cp == "/data/local" || cp == "/data/local/tmp":
			devMaj, devMin, uid, gid, ownerName = 253, 2, 1000, 1000, "system"
		default:
			devMaj, devMin, uid, gid, ownerName = 253, 2, 10214, 10214, "u0_a214"
		}
		switch cp {
		case "/sys", "/proc":
			ino = 1 // Linux KERNFS_ROOT_INO / PROC_ROOT_INO
		case "/":
			ino = 2 // Linux EXT4_ROOT_INO
		default:
			var h uint64 = 14695981039346656037
			for i := 0; i < len(cp); i++ {
				h ^= uint64(cp[i])
				h *= 1099511628211
			}
			ino = (h & 0x7fffffff) | 4
		}
		return
	}
	v.RegisterNative("Ljava/nio/file/Paths;", "get", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/nio/file/Path;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := v.GoString(args[0].Ref)
		if len(args) > 1 && args[1].Ref != nil {
			for _, seg := range args[1].Ref.Refs() {
				if seg != nil {
					base = path.Join(base, v.GoString(seg))
				}
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/Path;", base)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewString(p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/UserPrincipal;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		return vm.RefVal(v.NewString(name)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/FileTime;", "toMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/FileTime;", "to", "(Ljava/util/concurrent/TimeUnit;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		if args[0].Ref != nil {
			if u, ok := args[0].Ref.Data.(string); ok {
				switch u {
				case "NANOSECONDS":
					return vm.LongVal(ms * 1_000_000), nil
				case "MICROSECONDS":
					return vm.LongVal(ms * 1_000), nil
				case "SECONDS":
					return vm.LongVal(ms / 1_000), nil
				case "MINUTES":
					return vm.LongVal(ms / 60_000), nil
				case "HOURS":
					return vm.LongVal(ms / 3_600_000), nil
				case "DAYS":
					return vm.LongVal(ms / 86_400_000), nil
				}
			}
		}
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "exists", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, _ := e.VFS.Exists(p)
		return vm.BoolVal(ex), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isDirectory", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isRegularFile", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && !isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isSymbolicLink", "(Ljava/nio/file/Path;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "getOwner", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Ljava/nio/file/attribute/UserPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "getAttribute", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		attr := v.GoString(args[1].Ref)
		devMaj, devMin, uid, gid, ino, owner := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		switch attr {
		case "fileKey", "basic:fileKey", "unix:fileKey":
			return vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))), nil
		case "unix:ino", "ino":
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(ino)))
			return vm.RefVal(o), nil
		case "unix:uid", "uid":
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(int32(uid)))
			return vm.RefVal(o), nil
		case "unix:gid", "gid":
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(int32(gid)))
			return vm.RefVal(o), nil
		case "unix:dev", "dev":
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(stDev)))
			return vm.RefVal(o), nil
		case "unix:owner", "owner", "posix:owner":
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
		default:
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(ino)))
			return vm.RefVal(o), nil
		}
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAttributes", "(Ljava/nio/file/Path;Ljava/lang/Class;[Ljava/nio/file/LinkOption;)Ljava/nio/file/attribute/BasicFileAttributes;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/PosixFileAttributes;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAttributes", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		devMaj, devMin, uid, gid, ino, owner := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		m := v.NewObject("Ljava/util/HashMap;")
		_, _ = v.CallVirtual(m, "<init>", "()V")
		putLong := func(k string, val int64) {
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(val))
			_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(o))
		}
		putInt := func(k string, val int32) {
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(val))
			_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(o))
		}
		putLong("ino", int64(ino))
		putLong("dev", int64(stDev))
		putInt("uid", int32(uid))
		putInt("gid", int32(gid))
		putInt("mode", 0040755)
		putLong("size", 4096)
		_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("fileKey")), vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))))
		_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("owner")), vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)))
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "fileKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		devMaj, devMin, _, _, ino, _ := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		return vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isDirectory", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isRegularFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && !isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isSymbolicLink", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "size", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		if b, ok := e.VFS.ReadFileView(p); ok {
			return vm.LongVal(int64(len(b))), nil
		}
		return vm.LongVal(4096), nil
	})
	for _, tm := range []string{"creationTime", "lastModifiedTime", "lastAccessTime"} {
		v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", tm, "()Ljava/nio/file/attribute/FileTime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			p, _ := self.Data.(string)
			ms := e.VFS.ModTimeMilli(p)
			if ms <= 0 {
				ms = 1735689600_000
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/FileTime;", ms)), nil
		})
	}
	v.RegisterNative("Ljava/nio/file/attribute/PosixFileAttributes;", "owner", "()Ljava/nio/file/attribute/UserPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/PosixFileAttributes;", "group", "()Ljava/nio/file/attribute/GroupPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/GroupPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAllBytes", "(Ljava/nio/file/Path;)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := args[0].Ref.Data.(string)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "not found: "+p)
		}
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostInterface("Ljava/nio/file/DirectoryStream;", "Ljava/io/Closeable;", "Ljava/lang/Iterable;")
	const dirStreamImpl = "Ljava/nio/file/DirectoryStream$HostImpl;"
	v.RegisterHostClass(dirStreamImpl, "Ljava/lang/Object;", "Ljava/nio/file/DirectoryStream;")
	v.RegisterNative(dirStreamImpl, "close", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(dirStreamImpl, "iterator", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		lst, _ := self.Data.(*vm.Object)
		if lst == nil {
			lst = v.NewObject("Ljava/util/ArrayList;")
			_, _ = v.CallVirtual(lst, "<init>", "()V")
		}
		return v.CallVirtual(lst, "iterator", "()Ljava/util/Iterator;")
	})
	v.RegisterNative("Ljava/nio/file/Files;", "newDirectoryStream", "(Ljava/nio/file/Path;)Ljava/nio/file/DirectoryStream;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "dir == null")
		}
		p, _ := args[0].Ref.Data.(string)
		np := e.VFS.Norm(p)
		ex, isDir := e.VFS.Exists(np)
		if !ex || !isDir {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NotDirectoryException;", np)
		}
		lst := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(lst, "<init>", "()V")
		for _, name := range e.VFS.ListDir(np) {
			child := path.Join(np, name)
			po := v.NewObjectWithData("Ljava/nio/file/Path;", child)
			_, _ = v.CallVirtual(lst, "add", "(Ljava/lang/Object;)Z", vm.RefVal(po))
		}
		return vm.RefVal(v.NewObjectWithData(dirStreamImpl, lst)), nil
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
		case "SHA384":
			return sha512.New384()
		case "SHA512":
			return sha512.New()
		default:
			return md5.New()
		}
	}
	v.RegisterNative("Ljava/security/MessageDigest;", "getInstance", "(Ljava/lang/String;)Ljava/security/MessageDigest;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/security/MessageDigest;", newHash(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			_, _ = h.Write(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			_, _ = h.Write(args[0].Ref.Bytes()[off : off+ln])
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
				_, _ = h.Write(args[0].Ref.Bytes())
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
			self.Data = append([]byte(nil), args[1].Ref.Bytes()...)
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
			self.Data = append([]byte(nil), args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/SecretKeySpec;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostClass("Ljavax/crypto/SecretKeyFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/SecretKeyFactory;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/SecretKeyFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		skf := v.NewObject("Ljavax/crypto/SecretKeyFactory;")
		skf.SetField("_alg", args[0])
		return vm.RefVal(skf), nil
	})
	v.RegisterNative("Ljavax/crypto/SecretKeyFactory;", "generateSecret", "(Ljava/security/spec/KeySpec;)Ljavax/crypto/SecretKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var raw []byte
		if len(args) > 0 && args[0].Ref != nil {
			if b, ok := args[0].Ref.Data.([]byte); ok && len(b) > 0 {
				raw = append([]byte(nil), b...)
			}
		}
		if len(raw) == 0 {
			raw = make([]byte, 24)
			for i := range raw {
				raw[i] = byte(i*13 + 0x37)
			}
		}
		k := v.NewObjectWithData("Ljavax/crypto/spec/SecretKeySpec;", raw)
		k.SetField("algorithm", vm.RefVal(v.NewString("DESede")))
		return vm.RefVal(k), nil
	})
	v.RegisterHostClass("Ljava/security/spec/AlgorithmParameterSpec;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/spec/IvParameterSpec;", "Ljava/lang/Object;", "Ljava/security/spec/AlgorithmParameterSpec;")
	v.RegisterNative("Ljavax/crypto/spec/IvParameterSpec;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = append([]byte(nil), args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/IvParameterSpec;", "<init>", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				self.Data = append([]byte(nil), args[0].Ref.Bytes()[off:off+ln]...)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/IvParameterSpec;", "getIV", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostClass("Ljavax/crypto/spec/GCMParameterSpec;", "Ljava/lang/Object;", "Ljava/security/spec/AlgorithmParameterSpec;")
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tLen", args[0])
		if args[1].Ref != nil {
			self.Data = append([]byte(nil), args[1].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tLen", args[0])
		if args[1].Ref != nil {
			off, ln := int(args[2].Int()), int(args[3].Int())
			if off >= 0 && off+ln <= len(args[1].Ref.Bytes()) {
				self.Data = append([]byte(nil), args[1].Ref.Bytes()[off:off+ln]...)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "getIV", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "getTLen", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t := self.GetField("_tLen").Int()
		if t <= 0 {
			t = 128
		}
		return vm.IntVal(t), nil
	})
	v.RegisterHostClass("Ljava/security/InvalidAlgorithmParameterException;", "Ljava/security/GeneralSecurityException;")
	v.RegisterHostClass("Ljavax/crypto/AEADBadTagException;", "Ljavax/crypto/BadPaddingException;")
	var (
		errCipherBadPadding       = errors.New("bad PKCS#7 padding")
		errCipherIllegalBlockSize = errors.New("data not block size aligned")
		errCipherAEADTag          = errors.New("GCM authentication tag mismatch")
	)
	type cipherState struct {
		xform         string
		mode          int32 // 1=encrypt, 2=decrypt
		key           []byte
		rsaKey        *rsaKeyObj
		iv            []byte
		hasExplicitIV bool
		tagBits       int32
		aad           []byte
		buf           []byte
	}
	v.RegisterHostClass("Ljavax/crypto/Cipher;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/Cipher;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/NoSuchAlgorithmException;", "null transformation")
		}
		return vm.RefVal(v.NewObjectWithData("Ljavax/crypto/Cipher;", &cipherState{xform: v.GoString(args[0].Ref), tagBits: 128})), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || len(args) < 2 {
			return vm.NullVal(), nil
		}
		if args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidKeyException;", "Key is null")
		}
		cs.mode = args[0].Int()
		cs.aad = nil
		cs.buf = nil
		cs.rsaKey = nil
		cs.key = nil
		cs.iv = nil
		cs.hasExplicitIV = false
		cs.tagBits = 128

		if rk, ok := args[1].Ref.Data.(*rsaKeyObj); ok && rk != nil {
			cs.rsaKey = rk
		} else if b, ok := args[1].Ref.Data.([]byte); ok {
			cs.key = append([]byte(nil), b...)
		} else if encVal, exc := v.CallVirtual(args[1].Ref, "getEncoded", "()[B"); exc == nil && encVal.Ref != nil {
			cs.key = append([]byte(nil), encVal.Ref.Bytes()...)
		}

		up := strings.ToUpper(cs.xform)
		isRSA := cs.rsaKey != nil || strings.HasPrefix(up, "RSA")
		if !isRSA {
			if len(cs.key) != 16 && len(cs.key) != 24 && len(cs.key) != 32 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidKeyException;", fmt.Sprintf("Invalid AES key length: %d bytes", len(cs.key)))
			}
		}

		for idx := 2; idx < len(args); idx++ {
			spec := args[idx].Ref
			if spec == nil || spec.Class == nil {
				continue
			}
			if spec.Class.Descriptor == "Ljavax/crypto/spec/GCMParameterSpec;" {
				tLen := spec.GetField("_tLen").Int()
				if tLen < 96 || tLen > 128 || tLen%8 != 0 {
					return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", fmt.Sprintf("Unsupported GCM tag length: %d bits", tLen))
				}
				ivBytes, _ := spec.Data.([]byte)
				if len(ivBytes) == 0 {
					return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", "GCM IV must not be empty")
				}
				cs.tagBits = tLen
				cs.iv = append([]byte(nil), ivBytes...)
				cs.hasExplicitIV = true
				break
			}
			if b, ok := spec.Data.([]byte); ok && spec.Class.Descriptor == "Ljavax/crypto/spec/IvParameterSpec;" {
				cs.iv = append([]byte(nil), b...)
				cs.hasExplicitIV = true
				break
			}
		}

		if !isRSA {
			isECB := strings.Contains(up, "ECB") || !strings.Contains(up, "/")
			isGCM := strings.Contains(up, "GCM")
			needs16IV := strings.Contains(up, "OFB") || strings.Contains(up, "CFB") || strings.Contains(up, "CBC") || strings.Contains(up, "CTR")
			if isECB {
				if cs.hasExplicitIV {
					return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", "ECB mode does not use an IV")
				}
			} else if isGCM {
				if !cs.hasExplicitIV {
					if cs.mode == 2 {
						return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", "GCMParameterSpec required for decryption")
					}
					cs.iv = make([]byte, 12)
					_, _ = rand.Read(cs.iv)
				}
			} else if needs16IV {
				if cs.hasExplicitIV {
					if len(cs.iv) != aes.BlockSize {
						return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", fmt.Sprintf("Wrong IV length: expected %d bytes, got %d", aes.BlockSize, len(cs.iv)))
					}
				} else {
					if cs.mode == 2 {
						return vm.NullVal(), v.NewThrowable("Ljava/security/InvalidAlgorithmParameterException;", "IV required for decryption")
					}
					cs.iv = make([]byte, aes.BlockSize)
					_, _ = rand.Read(cs.iv)
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "update", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			cs.buf = append(cs.buf, args[0].Ref.Bytes()...)
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "update", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				cs.buf = append(cs.buf, args[0].Ref.Bytes()[off:off+ln]...)
			}
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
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
			cs.aad = append(cs.aad, args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	pkcs7Pad := func(in []byte, blockSize int) []byte {
		pad := blockSize - (len(in) % blockSize)
		out := make([]byte, len(in)+pad)
		copy(out, in)
		for i := len(in); i < len(out); i++ {
			out[i] = byte(pad)
		}
		return out
	}
	pkcs7Unpad := func(in []byte, blockSize int) ([]byte, error) {
		if len(in) == 0 || len(in)%blockSize != 0 {
			return nil, errCipherBadPadding
		}
		pad := int(in[len(in)-1])
		if pad <= 0 || pad > blockSize || pad > len(in) {
			return nil, errCipherBadPadding
		}
		var diff byte
		for i := 0; i < pad; i++ {
			diff |= in[len(in)-1-i] ^ byte(pad)
		}
		if diff != 0 {
			return nil, errCipherBadPadding
		}
		return in[:len(in)-pad], nil
	}
	aesCFB8 := func(blk cipher.Block, iv []byte, in []byte, decrypt bool) []byte {
		reg := append([]byte(nil), iv...)
		var enc [aes.BlockSize]byte
		out := make([]byte, len(in))
		for i, b := range in {
			blk.Encrypt(enc[:], reg)
			out[i] = b ^ enc[0]
			nextB := out[i]
			if decrypt {
				nextB = b
			}
			copy(reg[:15], reg[1:16])
			reg[15] = nextB
		}
		return out
	}
	cipherErrToThrowable := func(v *vm.VM, err error) *vm.Object {
		if errors.Is(err, errCipherIllegalBlockSize) {
			return v.NewThrowable("Ljavax/crypto/IllegalBlockSizeException;", err.Error())
		}
		if errors.Is(err, errCipherAEADTag) {
			return v.NewThrowable("Ljavax/crypto/AEADBadTagException;", err.Error())
		}
		if errors.Is(err, errCipherBadPadding) {
			return v.NewThrowable("Ljavax/crypto/BadPaddingException;", err.Error())
		}
		return v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
	}
	runCipher := func(cs *cipherState, in []byte) ([]byte, error) {
		defer func() {
			cs.aad = nil
			cs.buf = nil
		}()
		if len(cs.buf) > 0 {
			in = append(append([]byte(nil), cs.buf...), in...)
		}
		up := strings.ToUpper(cs.xform)
		if cs.rsaKey != nil || strings.HasPrefix(up, "RSA") {
			return rsaCipherTransform(cs.rsaKey, cs.xform, cs.mode, in)
		}
		blk, err := aes.NewCipher(cs.key)
		if err != nil {
			return nil, err
		}
		if strings.Contains(up, "GCM") {
			iv := cs.iv
			if len(iv) == 0 {
				return nil, fmt.Errorf("missing GCM IV")
			}
			tagBytes := int(cs.tagBits / 8)
			if tagBytes < 12 || tagBytes > 16 {
				tagBytes = 16
			}
			var gcm cipher.AEAD
			if len(iv) == 12 {
				gcm, err = cipher.NewGCMWithTagSize(blk, tagBytes)
			} else {
				gcm, err = cipher.NewGCMWithNonceSize(blk, len(iv))
			}
			if err != nil {
				return nil, err
			}
			if len(iv) != 12 && tagBytes < 16 {
				return nil, fmt.Errorf("custom GCM tag size requires 12-byte IV")
			}
			if cs.mode == 2 {
				pt, oerr := gcm.Open(nil, iv, in, cs.aad)
				if oerr != nil {
					return nil, errCipherAEADTag
				}
				return pt, nil
			}
			return gcm.Seal(nil, iv, in, cs.aad), nil
		}
		if strings.Contains(up, "CTR") {
			if len(cs.iv) != aes.BlockSize {
				return nil, fmt.Errorf("CTR requires %d-byte IV", aes.BlockSize)
			}
			out := make([]byte, len(in))
			cipher.NewCTR(blk, cs.iv).XORKeyStream(out, in)
			return out, nil
		}
		if strings.Contains(up, "OFB") {
			if len(cs.iv) != aes.BlockSize {
				return nil, fmt.Errorf("OFB requires %d-byte IV", aes.BlockSize)
			}
			out := make([]byte, len(in))
			cipher.NewOFB(blk, cs.iv).XORKeyStream(out, in)
			return out, nil
		}
		if strings.Contains(up, "CFB") {
			if len(cs.iv) != aes.BlockSize {
				return nil, fmt.Errorf("CFB requires %d-byte IV", aes.BlockSize)
			}
			if strings.Contains(up, "CFB8") {
				return aesCFB8(blk, cs.iv, in, cs.mode == 2), nil
			}
			out := make([]byte, len(in))
			if cs.mode == 2 {
				cipher.NewCFBDecrypter(blk, cs.iv).XORKeyStream(out, in)
			} else {
				cipher.NewCFBEncrypter(blk, cs.iv).XORKeyStream(out, in)
			}
			return out, nil
		}
		noPad := strings.Contains(up, "NOPADDING")
		if strings.Contains(up, "ECB") || !strings.Contains(up, "/") {
			if cs.mode == 2 {
				if len(in)%aes.BlockSize != 0 {
					return nil, errCipherIllegalBlockSize
				}
				if len(in) == 0 {
					if noPad {
						return []byte{}, nil
					}
					return nil, errCipherBadPadding
				}
				out := make([]byte, len(in))
				for off := 0; off < len(in); off += aes.BlockSize {
					blk.Decrypt(out[off:off+aes.BlockSize], in[off:off+aes.BlockSize])
				}
				if !noPad {
					return pkcs7Unpad(out, aes.BlockSize)
				}
				return out, nil
			}
			src := in
			if !noPad {
				src = pkcs7Pad(in, aes.BlockSize)
			} else if len(src)%aes.BlockSize != 0 {
				return nil, errCipherIllegalBlockSize
			}
			out := make([]byte, len(src))
			for off := 0; off < len(src); off += aes.BlockSize {
				blk.Encrypt(out[off:off+aes.BlockSize], src[off:off+aes.BlockSize])
			}
			return out, nil
		}
		if len(cs.iv) != aes.BlockSize {
			return nil, fmt.Errorf("CBC requires %d-byte IV", aes.BlockSize)
		}
		if cs.mode == 2 {
			if len(in)%aes.BlockSize != 0 {
				return nil, errCipherIllegalBlockSize
			}
			if len(in) == 0 {
				if noPad {
					return []byte{}, nil
				}
				return nil, errCipherBadPadding
			}
			out := make([]byte, len(in))
			cipher.NewCBCDecrypter(blk, cs.iv).CryptBlocks(out, in)
			if !noPad {
				return pkcs7Unpad(out, aes.BlockSize)
			}
			return out, nil
		}
		src := in
		if !noPad {
			src = pkcs7Pad(in, aes.BlockSize)
		} else if len(src)%aes.BlockSize != 0 {
			return nil, errCipherIllegalBlockSize
		}
		if len(src) == 0 {
			return []byte{}, nil
		}
		out := make([]byte, len(src))
		cipher.NewCBCEncrypter(blk, cs.iv).CryptBlocks(out, src)
		return out, nil
	}
	ensureCipherReady := func(v *vm.VM, cs *cipherState) *vm.Object {
		if cs == nil || (len(cs.key) == 0 && cs.rsaKey == nil) {
			return v.NewThrowable("Ljava/lang/IllegalStateException;", "Cipher not initialized")
		}
		return nil
	}
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if exc := ensureCipherReady(v, cs); exc != nil {
			return vm.NullVal(), exc
		}
		out, err := runCipher(cs, nil)
		if err != nil {
			return vm.NullVal(), cipherErrToThrowable(v, err)
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if exc := ensureCipherReady(v, cs); exc != nil {
			return vm.NullVal(), exc
		}
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null input buffer")
		}
		out, err := runCipher(cs, args[0].Ref.Bytes())
		if err != nil {
			return vm.NullVal(), cipherErrToThrowable(v, err)
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if exc := ensureCipherReady(v, cs); exc != nil {
			return vm.NullVal(), exc
		}
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null input buffer")
		}
		raw := args[0].Ref.Bytes()
		off, ln := int(args[1].Int()), int(args[2].Int())
		if off < 0 || ln < 0 || off+ln > len(raw) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Bad input offset or length")
		}
		out, err := runCipher(cs, raw[off:off+ln])
		if err != nil {
			return vm.NullVal(), cipherErrToThrowable(v, err)
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII[B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if exc := ensureCipherReady(v, cs); exc != nil {
			return vm.IntVal(0), exc
		}
		if args[0].Ref == nil || args[3].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null buffer")
		}
		raw := args[0].Ref.Bytes()
		off, ln := int(args[1].Int()), int(args[2].Int())
		if off < 0 || ln < 0 || off+ln > len(raw) {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Bad input offset or length")
		}
		out, err := runCipher(cs, raw[off:off+ln])
		if err != nil {
			return vm.IntVal(0), cipherErrToThrowable(v, err)
		}
		n := copy(args[3].Ref.Bytes(), out)
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII[BI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if exc := ensureCipherReady(v, cs); exc != nil {
			return vm.IntVal(0), exc
		}
		if args[0].Ref == nil || args[3].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null buffer")
		}
		raw := args[0].Ref.Bytes()
		dst := args[3].Ref.Bytes()
		off, ln, outOff := int(args[1].Int()), int(args[2].Int()), int(args[4].Int())
		if off < 0 || ln < 0 || off+ln > len(raw) || outOff < 0 || outOff > len(dst) {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Bad buffer offset or length")
		}
		out, err := runCipher(cs, raw[off:off+ln])
		if err != nil {
			return vm.IntVal(0), cipherErrToThrowable(v, err)
		}
		n := copy(dst[outOff:], out)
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
			cur = crc32.Update(cur, crc32.IEEETable, args[0].Ref.Bytes())
			self.Data = cur
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				cur = crc32.Update(cur, crc32.IEEETable, b[off:off+ln])
				self.Data = cur
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		cur = crc32.Update(cur, crc32.IEEETable, []byte{byte(args[0].Int())})
		self.Data = cur
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = uint32(0)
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

	getBB := func(o *vm.Object) *byteBuf {
		if o == nil {
			return &byteBuf{order: boBig}
		}
		if b, ok := o.Data.(*byteBuf); ok && b != nil {
			return b
		}
		// Do not overwrite nioTypedBuf / JNI direct-buffer backing data here.
		return &byteBuf{order: boBig}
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
			n = arr.Len()
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, lim: n, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "wrap", "([BII)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		n := 0
		if arr != nil {
			n = arr.Len()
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
	v.RegisterNative("Ljava/nio/Buffer;", "position", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBB(self).pos)), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "limit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBB(self).lim)), nil
	})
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
			n := copy(b.arr.Bytes()[b.pos:b.lim], src.Bytes())
			b.pos += n
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "(B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos < b.lim {
			b.arr.Bytes()[b.pos] = byte(args[0].Int())
			b.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putInt", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos+4 <= b.lim {
			u := uint32(args[0].Int())
			if b.order == boLittle {
				b.arr.Bytes()[b.pos] = byte(u)
				b.arr.Bytes()[b.pos+1] = byte(u >> 8)
				b.arr.Bytes()[b.pos+2] = byte(u >> 16)
				b.arr.Bytes()[b.pos+3] = byte(u >> 24)
			} else {
				b.arr.Bytes()[b.pos] = byte(u >> 24)
				b.arr.Bytes()[b.pos+1] = byte(u >> 16)
				b.arr.Bytes()[b.pos+2] = byte(u >> 8)
				b.arr.Bytes()[b.pos+3] = byte(u)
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
			u = uint32(b.arr.Bytes()[b.pos]) | uint32(b.arr.Bytes()[b.pos+1])<<8 | uint32(b.arr.Bytes()[b.pos+2])<<16 | uint32(b.arr.Bytes()[b.pos+3])<<24
		} else {
			u = uint32(b.arr.Bytes()[b.pos])<<24 | uint32(b.arr.Bytes()[b.pos+1])<<16 | uint32(b.arr.Bytes()[b.pos+2])<<8 | uint32(b.arr.Bytes()[b.pos+3])
		}
		b.pos += 4
		return vm.IntVal(int32(u)), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		dst := args[0].Ref
		if b.arr != nil && dst != nil {
			n := copy(dst.Bytes(), b.arr.Bytes()[b.pos:b.lim])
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
	var (
		unsafeMu         sync.RWMutex
		nextFieldOff     int64 = 128
		fieldOffMap            = map[int64]string{}
		fieldNameOff           = map[string]int64{}
		staticFieldNames       = map[int64]string{}
	)
	lookupUnsafeField := func(off int64) (string, bool) {
		unsafeMu.RLock()
		fn, ok := fieldOffMap[off]
		unsafeMu.RUnlock()
		return fn, ok
	}
	lookupStaticUnsafeField := func(off int64) (string, bool) {
		unsafeMu.RLock()
		fn, ok := staticFieldNames[off]
		unsafeMu.RUnlock()
		return fn, ok
	}
	unsafeReadSlot := func(v *vm.VM, o *vm.Object, off int64) (vm.Val, bool) {
		if o == nil {
			return vm.NullVal(), false
		}
		if o.Class != nil && o.Class.Descriptor == "Ljava/lang/Class;" {
			if c, ok := o.Data.(*vm.Class); ok && c != nil {
				if sfn, ok2 := lookupStaticUnsafeField(off); ok2 {
					return v.GetStaticField(c.Descriptor, sfn), true
				}
			}
		}
		if fn, ok := lookupUnsafeField(off); ok {
			return o.GetField(fn), true
		}
		return vm.NullVal(), false
	}
	unsafeWriteSlot := func(v *vm.VM, o *vm.Object, off int64, val vm.Val) bool {
		if o == nil {
			return false
		}
		if o.Class != nil && o.Class.Descriptor == "Ljava/lang/Class;" {
			if c, ok := o.Data.(*vm.Class); ok && c != nil {
				if sfn, ok2 := lookupStaticUnsafeField(off); ok2 {
					v.SetStaticField(c.Descriptor, sfn, val)
					return true
				}
			}
		}
		if fn, ok := lookupUnsafeField(off); ok {
			o.SetField(fn, val)
			return true
		}
		return false
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "objectFieldOffset", "(Ljava/lang/reflect/Field;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		f, _ := args[0].Ref.Data.(*vm.Field)
		if f == nil {
			return vm.LongVal(0), nil
		}
		key := f.Name
		if f.Class != nil {
			key = v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name)
		}
		unsafeMu.RLock()
		if off, ok := fieldNameOff[key]; ok {
			unsafeMu.RUnlock()
			return vm.LongVal(off), nil
		}
		unsafeMu.RUnlock()
		unsafeMu.Lock()
		defer unsafeMu.Unlock()
		if off, ok := fieldNameOff[key]; ok {
			return vm.LongVal(off), nil
		}
		off := nextFieldOff
		nextFieldOff += 8
		fieldNameOff[key] = off
		fieldOffMap[off] = key
		return vm.LongVal(off), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "staticFieldOffset", "(Ljava/lang/reflect/Field;)J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		f, _ := args[0].Ref.Data.(*vm.Field)
		if f == nil {
			return vm.LongVal(0), nil
		}
		clsDesc := ""
		if f.Class != nil {
			clsDesc = f.Class.Descriptor
		}
		key := "static:" + clsDesc + "." + f.Name
		unsafeMu.Lock()
		defer unsafeMu.Unlock()
		if off, ok := fieldNameOff[key]; ok {
			return vm.LongVal(off), nil
		}
		off := nextFieldOff
		nextFieldOff += 8
		fieldNameOff[key] = off
		staticFieldNames[off] = f.Name
		return vm.LongVal(off), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "staticFieldBase", "(Ljava/lang/reflect/Field;)Ljava/lang/Object;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		f, _ := args[0].Ref.Data.(*vm.Field)
		if f == nil || f.Class == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(f.Class)), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "pageSize", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(4096), nil })
	v.RegisterNative("Lsun/misc/Unsafe;", "addressSize", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(8), nil })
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
	isArrayObj := func(o *vm.Object) bool {
		return o != nil && o.Class != nil && o.Class.IsArray
	}
	unsafeGetObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Refs() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Refs()) {
					return vm.RefVal(o.Refs()[idx]), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return val, nil
			}
		}
		return vm.NullVal(), nil
	}
	unsafePutObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Refs() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Refs()) {
					o.Refs()[idx] = args[2].Ref
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(o.Ints()[idx])), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.IntVal(val.Int()), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(args[2].Int())
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.LongVal(o.Ints()[idx]), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.LongVal(val.Long()), nil
			}
		}
		return vm.LongVal(0), nil
	}
	unsafePutLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = args[2].Long()
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetFloat := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(o.Ints()[idx])), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.FloatVal(val.Float()), nil
			}
		}
		return vm.FloatVal(0), nil
	}
	unsafePutFloat := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(args[2].Int())
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetDouble := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.LongVal(o.Ints()[idx]), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.DoubleVal(val.Double()), nil
			}
		}
		return vm.DoubleVal(0), nil
	}
	unsafePutDouble := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = args[2].Long()
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetBool := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Class != nil && o.Class.Descriptor == "[Z" {
				idx := int(off - 16)
				if bs := o.Bytes(); bs != nil {
					if idx >= 0 && idx < len(bs) {
						return vm.BoolVal(bs[idx] != 0), nil
					}
				} else if is := o.Ints(); is != nil && idx >= 0 && idx < len(is) {
					return vm.BoolVal(is[idx] != 0), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.BoolVal(val.Bool()), nil
			}
		}
		return vm.BoolVal(false), nil
	}
	unsafePutBool := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Class != nil && o.Class.Descriptor == "[Z" {
				idx := int(off - 16)
				if bs := o.Bytes(); bs != nil {
					if idx >= 0 && idx < len(bs) {
						if args[2].Bool() {
							bs[idx] = 1
						} else {
							bs[idx] = 0
						}
					}
				} else if is := o.Ints(); is != nil && idx >= 0 && idx < len(is) {
					if args[2].Bool() {
						is[idx] = 1
					} else {
						is[idx] = 0
					}
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetByte := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.Bytes()) {
					return vm.IntVal(int32(int8(o.Bytes()[idx]))), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.IntVal(int32(int8(val.Int()))), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutByte := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.Bytes()) {
					o.Bytes()[idx] = byte(args[2].Int())
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetShort := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 2)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(int16(o.Ints()[idx]))), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.IntVal(int32(int16(val.Int()))), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutShort := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 2)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(int16(args[2].Int()))
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetChar := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 2)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(uint16(o.Ints()[idx]))), nil
				}
			} else if val, ok := unsafeReadSlot(v, o, off); ok {
				return vm.IntVal(int32(uint16(val.Int()))), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutChar := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if isArrayObj(o) && o.Ints() != nil {
				idx := int((off - 16) / 2)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(uint16(args[2].Int()))
				}
			} else {
				unsafeWriteSlot(v, o, off, args[2])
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
	v.RegisterNative("Lsun/misc/Unsafe;", "getFloat", "(Ljava/lang/Object;J)F", unsafeGetFloat)
	v.RegisterNative("Lsun/misc/Unsafe;", "getFloatVolatile", "(Ljava/lang/Object;J)F", unsafeGetFloat)
	v.RegisterNative("Lsun/misc/Unsafe;", "putFloat", "(Ljava/lang/Object;JF)V", unsafePutFloat)
	v.RegisterNative("Lsun/misc/Unsafe;", "putFloatVolatile", "(Ljava/lang/Object;JF)V", unsafePutFloat)
	v.RegisterNative("Lsun/misc/Unsafe;", "getDouble", "(Ljava/lang/Object;J)D", unsafeGetDouble)
	v.RegisterNative("Lsun/misc/Unsafe;", "getDoubleVolatile", "(Ljava/lang/Object;J)D", unsafeGetDouble)
	v.RegisterNative("Lsun/misc/Unsafe;", "putDouble", "(Ljava/lang/Object;JD)V", unsafePutDouble)
	v.RegisterNative("Lsun/misc/Unsafe;", "putDoubleVolatile", "(Ljava/lang/Object;JD)V", unsafePutDouble)
	v.RegisterNative("Lsun/misc/Unsafe;", "getBoolean", "(Ljava/lang/Object;J)Z", unsafeGetBool)
	v.RegisterNative("Lsun/misc/Unsafe;", "getBooleanVolatile", "(Ljava/lang/Object;J)Z", unsafeGetBool)
	v.RegisterNative("Lsun/misc/Unsafe;", "putBoolean", "(Ljava/lang/Object;JZ)V", unsafePutBool)
	v.RegisterNative("Lsun/misc/Unsafe;", "putBooleanVolatile", "(Ljava/lang/Object;JZ)V", unsafePutBool)
	v.RegisterNative("Lsun/misc/Unsafe;", "getByte", "(Ljava/lang/Object;J)B", unsafeGetByte)
	v.RegisterNative("Lsun/misc/Unsafe;", "getByteVolatile", "(Ljava/lang/Object;J)B", unsafeGetByte)
	v.RegisterNative("Lsun/misc/Unsafe;", "putByte", "(Ljava/lang/Object;JB)V", unsafePutByte)
	v.RegisterNative("Lsun/misc/Unsafe;", "putByteVolatile", "(Ljava/lang/Object;JB)V", unsafePutByte)
	v.RegisterNative("Lsun/misc/Unsafe;", "getShort", "(Ljava/lang/Object;J)S", unsafeGetShort)
	v.RegisterNative("Lsun/misc/Unsafe;", "getShortVolatile", "(Ljava/lang/Object;J)S", unsafeGetShort)
	v.RegisterNative("Lsun/misc/Unsafe;", "putShort", "(Ljava/lang/Object;JS)V", unsafePutShort)
	v.RegisterNative("Lsun/misc/Unsafe;", "putShortVolatile", "(Ljava/lang/Object;JS)V", unsafePutShort)
	v.RegisterNative("Lsun/misc/Unsafe;", "getChar", "(Ljava/lang/Object;J)C", unsafeGetChar)
	v.RegisterNative("Lsun/misc/Unsafe;", "getCharVolatile", "(Ljava/lang/Object;J)C", unsafeGetChar)
	v.RegisterNative("Lsun/misc/Unsafe;", "putChar", "(Ljava/lang/Object;JC)V", unsafePutChar)
	v.RegisterNative("Lsun/misc/Unsafe;", "putCharVolatile", "(Ljava/lang/Object;JC)V", unsafePutChar)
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
	v.RegisterHostClass("Ljava/util/logging/Formatter;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/logging/Handler;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/util/logging/FileHandler;", "Ljava/util/logging/Handler;")
	v.RegisterNative("Ljava/util/logging/FileHandler;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, fm := range []string{"setFormatter", "setEncoding", "setFilter", "setLevel", "close", "flush", "publish"} {
		v.RegisterNative("Ljava/util/logging/FileHandler;", fm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
}


type javaReentrantLock struct {
	mu       sync.Mutex
	ownerGID int64
	holds    int32
	waitCh   chan struct{}
}

func newJavaReentrantLock() *javaReentrantLock {
	return &javaReentrantLock{waitCh: make(chan struct{})}
}

func (l *javaReentrantLock) tryLock(gid int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holds == 0 {
		l.ownerGID = gid
		l.holds = 1
		return true
	}
	if l.ownerGID == gid {
		l.holds++
		return true
	}
	return false
}

func (l *javaReentrantLock) lock(v *vm.VM, gid int64) {
	for {
		l.mu.Lock()
		if l.holds == 0 {
			l.ownerGID = gid
			l.holds = 1
			l.mu.Unlock()
			return
		}
		if l.ownerGID == gid {
			l.holds++
			l.mu.Unlock()
			return
		}
		wch := l.waitCh
		l.mu.Unlock()

		waitFn := func() {
			select {
			case <-wch:
			case <-v.Done:
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if v != nil {
			select {
			case <-v.Done:
				return
			default:
			}
		}
	}
}

func (l *javaReentrantLock) tryLockTimeout(v *vm.VM, gid int64, dur time.Duration) bool {
	if l.tryLock(gid) {
		return true
	}
	if dur <= 0 {
		return false
	}
	deadline := time.Now().Add(dur)
	for {
		l.mu.Lock()
		if l.holds == 0 {
			l.ownerGID = gid
			l.holds = 1
			l.mu.Unlock()
			return true
		}
		if l.ownerGID == gid {
			l.holds++
			l.mu.Unlock()
			return true
		}
		wch := l.waitCh
		l.mu.Unlock()

		rem := time.Until(deadline)
		if rem <= 0 {
			return false
		}
		timedOut := false
		waitFn := func() {
			tm := time.NewTimer(rem)
			defer tm.Stop()
			select {
			case <-wch:
			case <-tm.C:
				timedOut = true
			case <-v.Done:
				timedOut = true
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if timedOut {
			return l.tryLock(gid)
		}
	}
}

func (l *javaReentrantLock) unlock(gid int64) {
	l.mu.Lock()
	if l.holds > 0 && l.ownerGID == gid {
		l.holds--
		if l.holds == 0 {
			l.ownerGID = 0
			close(l.waitCh)
			l.waitCh = make(chan struct{})
		}
	}
	l.mu.Unlock()
}

func (l *javaReentrantLock) releaseAll(gid int64) int32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holds > 0 && l.ownerGID == gid {
		saved := l.holds
		l.holds = 0
		l.ownerGID = 0
		close(l.waitCh)
		l.waitCh = make(chan struct{})
		return saved
	}
	return 0
}

func (l *javaReentrantLock) reacquire(v *vm.VM, gid int64, holds int32) {
	if holds <= 0 {
		return
	}
	l.lock(v, gid)
	if holds > 1 {
		l.mu.Lock()
		if l.ownerGID == gid && l.holds > 0 {
			l.holds += holds - 1
		}
		l.mu.Unlock()
	}
}

func (l *javaReentrantLock) isHeldBy(gid int64) bool {
	l.mu.Lock()
	ok := l.holds > 0 && l.ownerGID == gid
	l.mu.Unlock()
	return ok
}

func (l *javaReentrantLock) isLocked() bool {
	l.mu.Lock()
	ok := l.holds > 0
	l.mu.Unlock()
	return ok
}

func (l *javaReentrantLock) holdCount(gid int64) int32 {
	l.mu.Lock()
	var c int32
	if l.holds > 0 && l.ownerGID == gid {
		c = l.holds
	}
	l.mu.Unlock()
	return c
}

type javaLockReleaser interface {
	releaseAll(gid int64) int32
	reacquire(v *vm.VM, gid int64, holds int32)
}

type javaRWLock struct {
	mu           sync.Mutex
	writerGID    int64
	writeHolds   int32
	readers      map[int64]int32
	totalReaders int32
	waitCh       chan struct{}
}

func newJavaRWLock() *javaRWLock {
	return &javaRWLock{
		readers: make(map[int64]int32),
		waitCh:  make(chan struct{}),
	}
}

func (rw *javaRWLock) notifyLocked() {
	close(rw.waitCh)
	rw.waitCh = make(chan struct{})
}

func (rw *javaRWLock) tryLockRead(gid int64) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if rw.writeHolds > 0 && rw.writerGID != gid {
		return false
	}
	rw.readers[gid]++
	rw.totalReaders++
	return true
}

func (rw *javaRWLock) lockRead(v *vm.VM, gid int64) {
	for {
		rw.mu.Lock()
		if rw.writeHolds == 0 || rw.writerGID == gid {
			rw.readers[gid]++
			rw.totalReaders++
			rw.mu.Unlock()
			return
		}
		wch := rw.waitCh
		rw.mu.Unlock()
		waitFn := func() {
			select {
			case <-wch:
			case <-v.Done:
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if v != nil {
			select {
			case <-v.Done:
				return
			default:
			}
		}
	}
}

func (rw *javaRWLock) tryLockReadTimeout(v *vm.VM, gid int64, dur time.Duration) bool {
	if rw.tryLockRead(gid) {
		return true
	}
	if dur <= 0 {
		return false
	}
	deadline := time.Now().Add(dur)
	for {
		rw.mu.Lock()
		if rw.writeHolds == 0 || rw.writerGID == gid {
			rw.readers[gid]++
			rw.totalReaders++
			rw.mu.Unlock()
			return true
		}
		wch := rw.waitCh
		rw.mu.Unlock()
		rem := time.Until(deadline)
		if rem <= 0 {
			return false
		}
		timedOut := false
		waitFn := func() {
			tm := time.NewTimer(rem)
			defer tm.Stop()
			select {
			case <-wch:
			case <-tm.C:
				timedOut = true
			case <-v.Done:
				timedOut = true
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if timedOut {
			return rw.tryLockRead(gid)
		}
	}
}

func (rw *javaRWLock) unlockRead(gid int64) {
	rw.mu.Lock()
	if c := rw.readers[gid]; c > 0 {
		if c == 1 {
			delete(rw.readers, gid)
		} else {
			rw.readers[gid] = c - 1
		}
		rw.totalReaders--
		if rw.totalReaders == 0 {
			rw.notifyLocked()
		}
	}
	rw.mu.Unlock()
}

func (rw *javaRWLock) canWriteLocked(gid int64) bool {
	if rw.writeHolds > 0 {
		return rw.writerGID == gid
	}
	return rw.totalReaders == 0
}

func (rw *javaRWLock) tryLockWrite(gid int64) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if !rw.canWriteLocked(gid) {
		return false
	}
	rw.writerGID = gid
	rw.writeHolds++
	return true
}

func (rw *javaRWLock) lockWrite(v *vm.VM, gid int64) {
	for {
		rw.mu.Lock()
		if rw.canWriteLocked(gid) {
			rw.writerGID = gid
			rw.writeHolds++
			rw.mu.Unlock()
			return
		}
		wch := rw.waitCh
		rw.mu.Unlock()
		waitFn := func() {
			select {
			case <-wch:
			case <-v.Done:
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if v != nil {
			select {
			case <-v.Done:
				return
			default:
			}
		}
	}
}

func (rw *javaRWLock) tryLockWriteTimeout(v *vm.VM, gid int64, dur time.Duration) bool {
	if rw.tryLockWrite(gid) {
		return true
	}
	if dur <= 0 {
		return false
	}
	deadline := time.Now().Add(dur)
	for {
		rw.mu.Lock()
		if rw.canWriteLocked(gid) {
			rw.writerGID = gid
			rw.writeHolds++
			rw.mu.Unlock()
			return true
		}
		wch := rw.waitCh
		rw.mu.Unlock()
		rem := time.Until(deadline)
		if rem <= 0 {
			return false
		}
		timedOut := false
		waitFn := func() {
			tm := time.NewTimer(rem)
			defer tm.Stop()
			select {
			case <-wch:
			case <-tm.C:
				timedOut = true
			case <-v.Done:
				timedOut = true
			}
		}
		if v != nil && v.HasGIL() {
			v.DrainBackgroundQueue()
			v.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if timedOut {
			return rw.tryLockWrite(gid)
		}
	}
}

func (rw *javaRWLock) unlockWrite(gid int64) {
	rw.mu.Lock()
	if rw.writeHolds > 0 && rw.writerGID == gid {
		rw.writeHolds--
		if rw.writeHolds == 0 {
			rw.writerGID = 0
			rw.notifyLocked()
		}
	}
	rw.mu.Unlock()
}

func (rw *javaRWLock) isWriteLocked() bool {
	rw.mu.Lock()
	ok := rw.writeHolds > 0
	rw.mu.Unlock()
	return ok
}

func (rw *javaRWLock) isWriteHeldBy(gid int64) bool {
	rw.mu.Lock()
	ok := rw.writeHolds > 0 && rw.writerGID == gid
	rw.mu.Unlock()
	return ok
}

func (rw *javaRWLock) writeHoldCount(gid int64) int32 {
	rw.mu.Lock()
	var c int32
	if rw.writeHolds > 0 && rw.writerGID == gid {
		c = rw.writeHolds
	}
	rw.mu.Unlock()
	return c
}

func (rw *javaRWLock) totalReadCount() int32 {
	rw.mu.Lock()
	c := rw.totalReaders
	rw.mu.Unlock()
	return c
}

func (rw *javaRWLock) readHoldCount(gid int64) int32 {
	rw.mu.Lock()
	c := rw.readers[gid]
	rw.mu.Unlock()
	return c
}

type javaRWWriteReleaser struct {
	rw *javaRWLock
}

func (r *javaRWWriteReleaser) releaseAll(gid int64) int32 {
	r.rw.mu.Lock()
	defer r.rw.mu.Unlock()
	if r.rw.writeHolds > 0 && r.rw.writerGID == gid {
		saved := r.rw.writeHolds
		r.rw.writeHolds = 0
		r.rw.writerGID = 0
		r.rw.notifyLocked()
		return saved
	}
	return 0
}

func (r *javaRWWriteReleaser) reacquire(v *vm.VM, gid int64, holds int32) {
	if holds <= 0 {
		return
	}
	r.rw.lockWrite(v, gid)
	if holds > 1 {
		r.rw.mu.Lock()
		if r.rw.writerGID == gid && r.rw.writeHolds > 0 {
			r.rw.writeHolds += holds - 1
		}
		r.rw.mu.Unlock()
	}
}

type javaStampedLock struct {
	rw       *javaRWLock
	mu       sync.Mutex
	version  int64 // bumped by 0x100 on each write acquisition/release
	writeSt  int64 // active write stamp (non-zero while write-locked)
	readStMu map[int64]int64
}

func newJavaStampedLock() *javaStampedLock {
	return &javaStampedLock{
		rw:       newJavaRWLock(),
		version:  256,
		readStMu: make(map[int64]int64),
	}
}

func (sl *javaStampedLock) writeLock(v *vm.VM, gid int64) int64 {
	sl.rw.lockWrite(v, gid)
	sl.mu.Lock()
	sl.version += 256
	st := sl.version | 128 // write bit
	sl.writeSt = st
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) tryWriteLock(gid int64) int64 {
	if !sl.rw.tryLockWrite(gid) {
		return 0
	}
	sl.mu.Lock()
	sl.version += 256
	st := sl.version | 128
	sl.writeSt = st
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) tryWriteLockTimeout(v *vm.VM, gid int64, dur time.Duration) int64 {
	if !sl.rw.tryLockWriteTimeout(v, gid, dur) {
		return 0
	}
	sl.mu.Lock()
	sl.version += 256
	st := sl.version | 128
	sl.writeSt = st
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) readLock(v *vm.VM, gid int64) int64 {
	sl.rw.lockRead(v, gid)
	sl.mu.Lock()
	st := sl.version | 1
	sl.readStMu[st] = gid
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) tryReadLock(gid int64) int64 {
	if !sl.rw.tryLockRead(gid) {
		return 0
	}
	sl.mu.Lock()
	st := sl.version | 1
	sl.readStMu[st] = gid
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) tryReadLockTimeout(v *vm.VM, gid int64, dur time.Duration) int64 {
	if !sl.rw.tryLockReadTimeout(v, gid, dur) {
		return 0
	}
	sl.mu.Lock()
	st := sl.version | 1
	sl.readStMu[st] = gid
	sl.mu.Unlock()
	return st
}

func (sl *javaStampedLock) tryOptimisticRead() int64 {
	if sl.rw.isWriteLocked() {
		return 0
	}
	sl.mu.Lock()
	ver := sl.version
	if sl.writeSt != 0 {
		sl.mu.Unlock()
		return 0
	}
	sl.mu.Unlock()
	return ver
}

func (sl *javaStampedLock) validate(stamp int64) bool {
	if stamp == 0 {
		return false
	}
	sl.mu.Lock()
	ok := sl.writeSt == 0 && (stamp&^int64(255)) == sl.version
	sl.mu.Unlock()
	return ok && !sl.rw.isWriteLocked()
}

func (sl *javaStampedLock) unlockWrite(gid int64, stamp int64) {
	sl.mu.Lock()
	if sl.writeSt != 0 && (stamp == 0 || stamp == sl.writeSt) {
		sl.writeSt = 0
		sl.version += 256
	}
	sl.mu.Unlock()
	sl.rw.unlockWrite(gid)
}

func (sl *javaStampedLock) unlockRead(gid int64, stamp int64) {
	sl.mu.Lock()
	delete(sl.readStMu, stamp)
	sl.mu.Unlock()
	sl.rw.unlockRead(gid)
}

func (sl *javaStampedLock) unlock(gid int64, stamp int64) {
	if (stamp & 128) != 0 {
		sl.unlockWrite(gid, stamp)
	} else {
		sl.unlockRead(gid, stamp)
	}
}

type javaCondition struct {
	mu      sync.Mutex
	lock    javaLockReleaser
	waiters []chan struct{}
}

func (c *javaCondition) signalOne() {
	c.mu.Lock()
	var w chan struct{}
	if len(c.waiters) > 0 {
		w = c.waiters[0]
		c.waiters = c.waiters[1:]
	}
	c.mu.Unlock()
	if w != nil {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

func (c *javaCondition) signalAll() {
	c.mu.Lock()
	ws := c.waiters
	c.waiters = nil
	c.mu.Unlock()
	for _, w := range ws {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

// awaitDuration blocks until signaled or dur elapses (dur < 0 waits indefinitely up to VM shutdown,
// or yields briefly on single-threaded cooperative queues if no background threads exist).
func (c *javaCondition) awaitDuration(v *vm.VM, dur time.Duration) (bool, time.Duration) {
	start := time.Now()
	wch := make(chan struct{}, 1)
	c.mu.Lock()
	c.waiters = append(c.waiters, wch)
	c.mu.Unlock()

	gid := vm.CurrentGoroutineID()
	var savedHolds int32
	if c.lock != nil {
		savedHolds = c.lock.releaseAll(gid)
	}
	defer func() {
		if c.lock != nil && savedHolds > 0 {
			c.lock.reacquire(v, gid, savedHolds)
		}
	}()

	if dur == 0 {
		c.removeWaiter(wch)
		select {
		case <-wch:
			return true, 0
		default:
			return false, 0
		}
	}

	signaled := false
	waitFn := func() {
		if dur > 0 {
			tm := time.NewTimer(dur)
			defer tm.Stop()
			select {
			case <-wch:
				signaled = true
			case <-tm.C:
			case <-v.Done:
			}
		} else {
			select {
			case <-wch:
				signaled = true
			case <-v.Done:
			}
		}
	}
	if v != nil && v.HasGIL() {
		v.DrainBackgroundQueue()
		v.YieldGIL(waitFn)
	} else {
		waitFn()
	}
	if !signaled {
		c.removeWaiter(wch)
		select {
		case <-wch:
			signaled = true
		default:
		}
	}
	if dur > 0 {
		return signaled, dur - time.Since(start)
	}
	return signaled, 0
}

func (c *javaCondition) removeWaiter(target chan struct{}) {
	c.mu.Lock()
	for i, w := range c.waiters {
		if w == target {
			c.waiters = append(c.waiters[:i], c.waiters[i+1:]...)
			break
		}
	}
	c.mu.Unlock()
}

const maxRecCollectionDepth = 64

type activeObjPair struct {
	a, b *vm.Object
}

var (
	recGuardMu           sync.Mutex
	activeEqStacks       = make(map[int64][]activeObjPair)
	activeHashStacks     = make(map[int64][]*vm.Object)
	activeEntrySetStacks = make(map[int64][]*vm.Object)
)

func enterActiveEq(a, b *vm.Object) (seen bool, tooDeep bool, leave func()) {
	gid := vm.CurrentGoroutineID()
	recGuardMu.Lock()
	st := activeEqStacks[gid]
	for _, p := range st {
		if (p.a == a && p.b == b) || (p.a == b && p.b == a) {
			recGuardMu.Unlock()
			return true, false, nil
		}
	}
	if len(st) >= maxRecCollectionDepth {
		recGuardMu.Unlock()
		return false, true, nil
	}
	activeEqStacks[gid] = append(st, activeObjPair{a: a, b: b})
	recGuardMu.Unlock()
	return false, false, func() {
		recGuardMu.Lock()
		cur := activeEqStacks[gid]
		if len(cur) <= 1 {
			delete(activeEqStacks, gid)
		} else {
			activeEqStacks[gid] = cur[:len(cur)-1]
		}
		recGuardMu.Unlock()
	}
}

func enterActiveHash(x *vm.Object) (seen bool, leave func()) {
	gid := vm.CurrentGoroutineID()
	recGuardMu.Lock()
	st := activeHashStacks[gid]
	for _, o := range st {
		if o == x {
			recGuardMu.Unlock()
			return true, nil
		}
	}
	if len(st) >= maxRecCollectionDepth {
		recGuardMu.Unlock()
		return true, nil
	}
	activeHashStacks[gid] = append(st, x)
	recGuardMu.Unlock()
	return false, func() {
		recGuardMu.Lock()
		cur := activeHashStacks[gid]
		if len(cur) <= 1 {
			delete(activeHashStacks, gid)
		} else {
			activeHashStacks[gid] = cur[:len(cur)-1]
		}
		recGuardMu.Unlock()
	}
}

func enterActiveEntrySet(x *vm.Object) (seen bool, overflow bool, leave func()) {
	gid := vm.CurrentGoroutineID()
	recGuardMu.Lock()
	st := activeEntrySetStacks[gid]
	for _, o := range st {
		if o == x {
			recGuardMu.Unlock()
			return true, false, nil
		}
	}
	if len(st) >= maxRecCollectionDepth {
		recGuardMu.Unlock()
		return false, true, nil
	}
	activeEntrySetStacks[gid] = append(st, x)
	recGuardMu.Unlock()
	return false, false, func() {
		recGuardMu.Lock()
		cur := activeEntrySetStacks[gid]
		if len(cur) <= 1 {
			delete(activeEntrySetStacks, gid)
		} else {
			activeEntrySetStacks[gid] = cur[:len(cur)-1]
		}
		recGuardMu.Unlock()
	}
}
