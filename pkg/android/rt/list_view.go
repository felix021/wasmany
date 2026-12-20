package rt

import (
	"slices"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	adapterViewClass    = "Landroid/widget/AdapterView;"
	listViewClass       = "Landroid/widget/ListView;"
	baseAdapterClass    = "Landroid/widget/BaseAdapter;"
	dataObserverClass   = "Landroid/database/DataSetObserver;"
	listObserverClass   = "Landroid/widget/AdapterView$AdapterDataSetObserver;"
	listItemClick       = "Landroid/widget/AdapterView$OnItemClickListener;"
	listScrollListener  = "Landroid/widget/AbsListView$OnScrollListener;"
	adapterGetView      = "(ILandroid/view/View;Landroid/view/ViewGroup;)Landroid/view/View;"
	adapterItemClick    = "(Landroid/widget/AdapterView;Landroid/view/View;IJ)V"
	adapterDataObserver = "(Landroid/database/DataSetObserver;)V"
	invalidItemID       = -1 << 63
	listIDSearchLimit   = 64
	listIDSearchTime    = 8 * time.Millisecond
	maxRowToken         = 1<<53 - 1 // Largest integer exactly representable by JavaScript.
)

type listViewState struct {
	adapter, observer     *vm.Object
	rows                  []*listRow
	scrap                 []*listRow
	scrapLimit            int
	count, viewTypes      int32
	lastWidth, lastHeight int32
	first, top            int32 // First row and its offset from the top padding.
	selected              int32
	delta                 int64
	scrollDistance        int64
	dirty, invalid        bool
	stableIDs             bool
	inLayout, jump        bool
	updatePending         bool
}

type listRow struct {
	node          *ViewNode
	typ, position int32
	width, height int32
	enabled       bool
	token         uint64
	itemID        int64
}

func (e *Env) registerListView() {
	v := e.VM
	v.RegisterHostInterface("Landroid/widget/Adapter;")
	v.RegisterHostInterface("Landroid/widget/ListAdapter;", "Landroid/widget/Adapter;")
	v.RegisterHostInterface("Landroid/widget/SpinnerAdapter;", "Landroid/widget/Adapter;")
	v.RegisterHostInterface(listItemClick)
	v.RegisterHostInterface(listScrollListener)
	v.RegisterHostClass("Landroid/widget/AbsListView;", adapterViewClass)
	v.RegisterHostClass(baseAdapterClass, "Ljava/lang/Object;", "Landroid/widget/ListAdapter;", "Landroid/widget/SpinnerAdapter;")
	v.RegisterHostClass(dataObserverClass, "Ljava/lang/Object;")
	v.RegisterHostClass(listObserverClass, dataObserverClass)

	for _, method := range []string{"onChanged", "onInvalidated"} {
		v.RegisterNative(dataObserverClass, method, "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
		v.RegisterNative(listObserverClass, method, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			n, _ := self.Data.(*ViewNode)
			if n != nil && n.list != nil && n.list.observer == self {
				l := n.list
				l.dirty, l.invalid = true, method == "onInvalidated"
				e.requestViewLayout(n)
				if e.OnUIUpdate != nil && n.attached && !l.updatePending {
					l.updatePending = true
					v.PostMain(0, func() {
						l.updatePending = false
						if n.list == l && n.attached && e.OnUIUpdate != nil {
							e.LayoutIfNeeded()
							e.OnUIUpdate()
						}
					})
				}
			}
			return vm.NullVal(), nil
		})
	}

	for _, method := range []string{"registerDataSetObserver", "unregisterDataSetObserver"} {
		v.RegisterNative(baseAdapterClass, method, adapterDataObserver, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			observable := self.GetField("_observable").Ref
			if observable == nil {
				observable = v.NewObject("Landroid/database/DataSetObservable;")
				self.SetField("_observable", vm.RefVal(observable))
			}
			operation := "registerObserver"
			if method == "unregisterDataSetObserver" {
				operation = "unregisterObserver"
			}
			return v.CallVirtual(observable, operation, "(Ljava/lang/Object;)V", args[0])
		})
	}
	for _, method := range []string{"notifyDataSetChanged", "notifyDataSetInvalidated"} {
		v.RegisterNative(baseAdapterClass, method, "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			if observable := self.GetField("_observable").Ref; observable != nil {
				operation := "notifyChanged"
				if method == "notifyDataSetInvalidated" {
					operation = "notifyInvalidated"
				}
				return v.CallVirtual(observable, operation, "()V")
			}
			return vm.NullVal(), nil
		})
	}
	for _, method := range []struct {
		name, desc string
		result     int32
	}{
		{"getItemViewType", "(I)I", 0}, {"getViewTypeCount", "()I", 1},
		{"areAllItemsEnabled", "()Z", 1}, {"isEnabled", "(I)Z", 1}, {"hasStableIds", "()Z", 0},
	} {
		v.RegisterNative(baseAdapterClass, method.name, method.desc, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(method.result), nil
		})
	}
	v.RegisterNative(baseAdapterClass, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		count, ex := v.CallVirtual(self, "getCount", "()I")
		return vm.BoolVal(count.Int() == 0), ex
	})

	for _, descriptor := range []string{"Landroid/widget/ListAdapter;", "Landroid/widget/Adapter;"} {
		v.RegisterNative(listViewClass, "setAdapter", "("+descriptor+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), e.setListAdapter(e.getViewNode(self), args[0].Ref)
		})
		v.RegisterNative(listViewClass, "getAdapter", "()"+descriptor, func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			if l := e.getViewNode(self).list; l != nil {
				return vm.RefVal(l.adapter), nil
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(adapterViewClass, "setOnItemClickListener", "("+listItemClick+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_itemClick", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(adapterViewClass, "getOnItemClickListener", "()"+listItemClick, func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_itemClick"), nil
	})
	v.RegisterNative(adapterViewClass, "performItemClick", "(Landroid/view/View;IJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if listener := self.GetField("_itemClick").Ref; listener != nil {
			_, ex := v.CallVirtual(listener, "onItemClick", adapterItemClick, vm.RefVal(self), args[0], args[1], args[2])
			return vm.BoolVal(true), ex
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(listViewClass, "onLayout", "(ZIIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		if n.list != nil {
			e.layoutList(n, args[3].Int()-args[1].Int(), args[4].Int()-args[2].Int())
		}
		return vm.NullVal(), nil
	})
	scroll := func(self *vm.Object, dy int32) {
		n := e.getViewNode(self)
		if l := n.list; l != nil && dy != 0 {
			l.delta += int64(dy)
			e.requestViewLayout(n)
		}
	}
	v.RegisterNative(listViewClass, "scrollBy", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		scroll(self, args[1].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative(listViewClass, "canScrollVertically", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).canScrollList(args[0].Int())), nil
	})
	v.RegisterNative(listViewClass, "scrollListBy", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		scroll(self, args[0].Int())
		return vm.NullVal(), nil
	})
	for _, method := range []string{"setSelection", "setSelectionFromTop"} {
		desc := "(I)V"
		if method == "setSelectionFromTop" {
			desc = "(II)V"
		}
		v.RegisterNative(listViewClass, method, desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := e.getViewNode(self)
			if l := n.list; l != nil && args[0].Int() >= 0 {
				l.first, l.selected = args[0].Int(), args[0].Int()
				l.top, l.delta, l.jump = 0, 0, true
				if len(args) == 2 {
					l.top = args[1].Int()
				}
				e.requestViewLayout(n)
			}
			return vm.NullVal(), nil
		})
	}
	for _, method := range []string{"getCount", "getFirstVisiblePosition", "getLastVisiblePosition", "getSelectedItemPosition"} {
		v.RegisterNative(adapterViewClass, method, "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			l := e.getViewNode(self).list
			switch method {
			case "getCount":
				if l != nil && l.invalid {
					return vm.IntVal(0), nil
				}
				if l != nil && l.adapter != nil && l.dirty {
					return v.CallVirtual(l.adapter, "getCount", "()I")
				}
				if l != nil {
					return vm.IntVal(l.count), nil
				}
				return vm.IntVal(0), nil
			case "getFirstVisiblePosition":
				if l != nil && len(l.rows) > 0 {
					return vm.IntVal(l.rows[0].position), nil
				}
				return vm.IntVal(0), nil
			case "getLastVisiblePosition":
				if l != nil && len(l.rows) > 0 {
					return vm.IntVal(l.rows[len(l.rows)-1].position), nil
				}
			case "getSelectedItemPosition":
				if l != nil {
					return vm.IntVal(l.selected), nil
				}
			}
			return vm.IntVal(-1), nil
		})
	}
	for _, method := range []struct{ name, adapterMethod, result string }{
		{"getItemAtPosition", "getItem", "Ljava/lang/Object;"},
		{"getItemIdAtPosition", "getItemId", "J"},
		{"getSelectedItem", "getItem", "Ljava/lang/Object;"},
		{"getSelectedItemId", "getItemId", "J"},
	} {
		desc := "(I)" + method.result
		if method.name == "getSelectedItem" || method.name == "getSelectedItemId" {
			desc = "()" + method.result
		}
		v.RegisterNative(adapterViewClass, method.name, desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			l := e.getViewNode(self).list
			if l != nil && l.adapter != nil && !l.invalid {
				pos := l.selected
				if len(args) != 0 {
					pos = args[0].Int()
				}
				count := l.count
				if l.dirty {
					result, ex := v.CallVirtual(l.adapter, "getCount", "()I")
					if ex != nil {
						return vm.NullVal(), ex
					}
					count = result.Int()
				}
				if pos >= 0 && pos < count {
					return v.CallVirtual(l.adapter, method.adapterMethod, "(I)"+method.result, vm.IntVal(pos))
				}
			}
			if method.result == "J" {
				return vm.LongVal(invalidItemID), nil
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(adapterViewClass, "getPositionForView", "(Landroid/view/View;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		for n := e.getViewNode(args[0].Ref); n != nil && n.Parent != nil; n = n.Parent {
			if n.Parent.Obj == self && n.listRow != nil {
				return vm.IntVal(n.listRow.position), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative(listViewClass, "setOnScrollListener", "("+listScrollListener+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_listScrollListener", args[0])
		e.requestViewLayout(e.getViewNode(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative(listViewClass, "setDividerHeight", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_dividerHeight", vm.IntVal(max(0, args[0].Int())))
		e.requestViewLayout(e.getViewNode(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative(listViewClass, "getDividerHeight", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_dividerHeight"), nil
	})
}

func (e *Env) setListAdapter(n *ViewNode, adapter *vm.Object) *vm.Object {
	if old := n.list; old != nil && old.adapter == adapter {
		// Android treats assigning the same adapter as a fresh layout.
		old.first, old.top, old.delta = 0, 0, 0
		old.dirty, old.invalid, old.jump = true, false, true
		e.requestViewLayout(n)
		return nil
	}
	old := n.list
	l := &listViewState{adapter: adapter, selected: -1, dirty: true}
	n.list = l
	e.requestViewLayout(n)
	if old != nil && old.adapter != nil {
		if _, ex := e.VM.CallVirtual(old.adapter, "unregisterDataSetObserver", adapterDataObserver, vm.RefVal(old.observer)); ex != nil {
			return ex
		}
	}
	for len(n.Children) > 0 && n.list == l {
		child := n.Children[len(n.Children)-1]
		child.listRow = nil
		n.detach(len(n.Children)-1, 1)
		e.setViewWindow(child, false)
	}
	if adapter == nil || n.list != l {
		return nil
	}
	l.observer = e.VM.NewObjectWithData(listObserverClass, n)
	_, ex := e.VM.CallVirtual(adapter, "registerDataSetObserver", adapterDataObserver, vm.RefVal(l.observer))
	return ex
}

func (e *Env) listAdapterCall(l *listViewState, method, desc string, args ...vm.Val) (vm.Val, bool) {
	result, ex := e.VM.CallVirtual(l.adapter, method, desc, args...)
	if ex != nil {
		e.VM.Log("[list] %s: %s", method, e.VM.FormatException(ex))
		return vm.NullVal(), false
	}
	return result, true
}

func (e *Env) recycleListRow(n *ViewNode, l *listViewState, row *listRow) {
	if row.node.Parent == n {
		n.detachChild(row.node)
		e.setViewWindow(row.node, false)
	}
	if row.node.listRow == row {
		row.node.listRow = nil
	}
	if row.typ >= 0 && row.typ < l.viewTypes && len(l.scrap) < l.scrapLimit {
		l.scrap = append(l.scrap, row)
	}
}

func (e *Env) takeListRow(n *ViewNode, l *listViewState, previous map[int32]*listRow, pos, width, height int32) *listRow {
	row := previous[pos]
	delete(previous, pos)
	if row != nil && !row.node.layoutRequested && width == l.lastWidth && height == l.lastHeight {
		return row
	}
	if row == nil {
		position := vm.IntVal(pos)
		kind, ok := e.listAdapterCall(l, "getItemViewType", "(I)I", position)
		if !ok || n.list != l {
			return nil
		}
		typ := kind.Int()
		itemID := int64(invalidItemID)
		if l.stableIDs {
			id, ok := e.listAdapterCall(l, "getItemId", "(I)J", position)
			if !ok || n.list != l {
				return nil
			}
			itemID = id.Long()
		}
		var convert *vm.Object
		if typ >= 0 && typ < l.viewTypes {
			candidate := -1
			for i := len(l.scrap) - 1; i >= 0; i-- {
				if l.scrap[i].typ != typ {
					continue
				}
				if candidate < 0 {
					candidate = i
				}
				if itemID != invalidItemID && l.scrap[i].itemID == itemID {
					candidate = i
					break
				}
			}
			if candidate >= 0 {
				convert = l.scrap[candidate].node.Obj
				l.scrap = slices.Delete(l.scrap, candidate, candidate+1)
			}
		}
		result, ok := e.listAdapterCall(l, "getView", adapterGetView, position, vm.RefVal(convert), vm.RefVal(n.Obj))
		if !ok || n.list != l {
			return nil
		}
		if result.Ref == nil || !e.VM.IsAssignableFrom(result.Ref.Class, e.VM.ResolveClass("Landroid/view/View;")) {
			e.VM.Log("[list] getView(%d) did not return a View", pos)
			return nil
		}
		child := e.getViewNode(result.Ref)
		for ancestor := n; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor == child {
				return nil
			}
		}
		if child.Parent != nil || child.listRow != nil {
			e.VM.Log("[list] getView(%d) returned a View already used by a parent or row", pos)
			return nil
		}
		enabled, ok := e.listAdapterCall(l, "isEnabled", "(I)Z", position)
		if !ok || n.list != l {
			return nil
		}
		row = &listRow{node: child, typ: typ, position: pos, enabled: enabled.Bool(), token: e.newListRowToken(), itemID: itemID}
		child.listRow = row
	}
	e.measureListRow(row, width, height)
	return row
}

func (e *Env) measureListRow(row *listRow, width, height int32) {
	child := row.node
	lp := child.Obj.GetField("_lp").Ref
	if lp == nil {
		lp = e.VM.NewObject("Landroid/widget/AbsListView$LayoutParams;")
		lp.SetField("width", vm.IntVal(-1))
		lp.SetField("height", vm.IntVal(-2))
		child.Obj.SetField("_lp", vm.RefVal(lp))
	}
	w, h := lp.GetField("width").Int(), lp.GetField("height").Int()
	ws := width | 0x40000000
	if w >= 0 {
		ws = (w & 0x3fffffff) | 0x40000000
	} else if w == -2 {
		ws = width | -0x80000000
	}
	if h == -1 {
		h = height
	}
	var hs int32
	if h >= 0 {
		hs = (h & 0x3fffffff) | 0x40000000
	}
	_, _ = e.VM.CallVirtual(child.Obj, "measure", "(II)V", vm.IntVal(ws), vm.IntVal(hs))
	row.width, row.height = child.Obj.GetField("_mw").Int()&0xffffff, child.Obj.GetField("_mh").Int()&0xffffff
	// Native ViewGroup's fallback measurement has no intrinsic height.
	if h < 0 && row.height == 0 {
		row.height = e.intrinsicViewHeight(child, max(1, row.width), 0)
		child.Obj.SetField("_mh", vm.IntVal(row.height))
	}
	row.width = max(1, row.width)
	row.height = max(1, row.height)
}

func (e *Env) newListRowToken() uint64 {
	e.nextListRowToken = e.nextListRowToken%maxRowToken + 1
	return e.nextListRowToken
}

// Follow the first surviving visible item around its old position. The search
// visits nearby positions first, then falls back to the positional anchor when
// an item moves too far to find without scanning the adapter.
func (e *Env) stableListAnchor(n *ViewNode, l *listViewState, first int32) int32 {
	rank := make(map[int64]int, len(l.rows))
	for i, row := range l.rows {
		if row.itemID != invalidItemID {
			rank[row.itemID] = i
		}
	}
	if len(rank) == 0 {
		return first
	}
	center, count := int64(min(first, l.count-1)), int64(l.count)
	pos, best, probes := first, len(l.rows), 0
	deadline := time.Now().Add(listIDSearchTime)
	for distance := int64(0); probes < listIDSearchLimit && (center-distance >= 0 || center+distance < count); distance++ {
		for i, index := range [2]int64{center + distance, center - distance} {
			if index < 0 || index >= count || distance == 0 && i == 1 {
				continue
			}
			id, ok := e.listAdapterCall(l, "getItemId", "(I)J", vm.IntVal(int32(index)))
			if !ok || n.list != l {
				return first
			}
			if r, exists := rank[id.Long()]; exists && r < best {
				pos, best = int32(index), r
				if r == 0 {
					return pos
				}
			}
			probes++
			if probes == listIDSearchLimit || time.Now().After(deadline) {
				return pos
			}
		}
	}
	return pos
}

func (e *Env) layoutList(n *ViewNode, width, height int32) {
	l := n.list
	if l == nil || l.inLayout {
		return
	}
	l.inLayout = true
	defer func() { l.inLayout = false }()

	pad := insets(n.Obj, paddingKeys)
	w, h := max(0, width-pad[0]-pad[2]), max(0, height-pad[1]-pad[3])
	dirty := l.dirty
	l.dirty = false
	delta := l.delta
	l.delta = 0
	// Like AbsListView's incremental scroll, consume at most one viewport
	// per input. Absolute jumps use setSelection and do not bind intervening rows.
	delta = max(-int64(h), min(int64(h), delta))
	consumed := delta
	first := l.first
	top := int64(l.top) - delta
	jump := l.jump
	l.jump = false
	if dirty {
		wasStable := l.stableIDs
		l.count, l.stableIDs = 0, false
		if l.adapter != nil && !l.invalid {
			if count, ok := e.listAdapterCall(l, "getCount", "()I"); ok {
				l.count = max(0, count.Int())
			}
			if stable, ok := e.listAdapterCall(l, "hasStableIds", "()Z"); ok {
				l.stableIDs = stable.Bool()
			}
			if types, ok := e.listAdapterCall(l, "getViewTypeCount", "()I"); ok && types.Int() != l.viewTypes {
				l.viewTypes = max(1, types.Int())
				l.scrap = nil
			}
			if wasStable && l.stableIDs && !jump && l.count > 0 && n.list == l {
				first = e.stableListAnchor(n, l, first)
			}
		}
	}
	if n.list != l {
		return
	}

	l.scrapLimit = max(1, len(l.rows))
	if jump && len(l.rows) > 0 && (first < l.rows[0].position || first > l.rows[len(l.rows)-1].position) {
		dirty = true
	}
	reusable := make(map[int32]*listRow, len(l.rows))
	for _, row := range l.rows {
		if dirty || row.position >= l.count || w <= 0 || h <= 0 {
			e.recycleListRow(n, l, row)
		} else {
			reusable[row.position] = row
		}
		if n.list != l {
			return
		}
	}
	clear(l.rows)
	l.rows = l.rows[:0]
	if l.count == 0 || w <= 0 || h <= 0 {
		if l.count == 0 {
			l.first, l.top, l.selected = 0, 0, -1
		}
		e.finishListLayout(n, l, w, h, pad[0], pad[1], 0)
		return
	}

	first = min(first, l.count-1)
	top = min(top, int64(h)-1)
	if l.selected >= l.count {
		l.selected = l.count - 1
	}
	divider := int64(n.Obj.GetField("_dividerHeight").Int())
	span := func(row *listRow) int64 {
		if row.position == l.count-1 {
			return int64(row.height)
		}
		return int64(row.height) + divider
	}
	get := func(pos int32) *listRow {
		return e.takeListRow(n, l, reusable, pos, w, h)
	}

	// Existing rows beyond the bottom can supply convertView when scrolling
	// back up. Keep nearby rows so small movements only bind newly visible items.
	if !dirty && delta < 0 && w == l.lastWidth && h == l.lastHeight {
		for pos, row := range reusable {
			if int64(row.node.Obj.GetField("_t").Int())-int64(pad[1])-delta >= int64(h) && pos > first {
				delete(reusable, pos)
				e.recycleListRow(n, l, row)
				if n.list != l {
					return
				}
			}
		}
	}

	var row *listRow
	for top > 0 && first > 0 {
		row = get(first - 1)
		if row == nil {
			break
		}
		first--
		top -= span(row)
		// Keep rows traversed while finding the top, for the forward fill.
		reusable[first] = row
	}
	if first == 0 && top > 0 {
		consumed += top
		top = 0
	}
	y := top
	start := first
	next := first
	for next < l.count && y < int64(h) && n.list == l {
		row = get(next)
		if row == nil {
			break
		}
		if next == start {
			// Keep the anchor within its own span before applying the bounded
			// scroll delta. Large offsets and shrinking rows must not scan the
			// adapter for enough intervening content to reach the viewport.
			y = max(y, 1-span(row)-max(0, delta))
			top = y
		}
		end := y + span(row)
		if end > 0 || next == l.count-1 {
			l.rows = append(l.rows, row)
		} else {
			e.recycleListRow(n, l, row)
			first, top = next+1, end
		}
		y = end
		next++
	}

	// Keep the content bottom at the viewport bottom when there are more
	// rows above it. A short list aligns at the top.
	if next == l.count && y < int64(h) && len(l.rows) > 0 {
		shift := int64(h) - y
		var prepend []*listRow
		for top+shift > 0 && first > 0 && n.list == l {
			row = get(first - 1)
			if row == nil {
				break
			}
			first--
			top -= span(row)
			prepend = append(prepend, row)
		}
		if first == 0 {
			shift = min(shift, -top)
		}
		top += shift
		consumed -= shift
		if len(prepend) > 0 {
			slices.Reverse(prepend)
			l.rows = append(prepend, l.rows...)
		}
	}
	for _, row := range reusable {
		e.recycleListRow(n, l, row)
	}
	// A large scroll at the end can leave rows beyond the viewport after the
	// correction. Release them before constructing the snapshot.
	end := top
	visible := len(l.rows)
	for i, row := range l.rows {
		if end >= int64(h) {
			visible = i
			break
		}
		end += span(row)
	}
	for _, row := range l.rows[visible:] {
		e.recycleListRow(n, l, row)
	}
	clear(l.rows[visible:])
	l.rows = l.rows[:visible]
	if n.list == l {
		l.scrollDistance += max(min(0, delta), min(max(0, delta), consumed))
		if !l.jump {
			l.first, l.top = first, int32(top)
		}
		e.finishListLayout(n, l, w, h, pad[0], pad[1], int32(top))
	}
}

func (e *Env) finishListLayout(n *ViewNode, l *listViewState, width, height, left, paddingTop, top int32) {
	l.lastWidth, l.lastHeight = width, height
	l.scrapLimit = max(1, len(l.rows))
	if unused := len(l.scrap) - l.scrapLimit; unused > 0 {
		l.scrap = slices.Delete(l.scrap, 0, unused)
	}
	clear(n.Children)
	n.Children = n.Children[:0]
	for _, row := range l.rows {
		row.node.Parent = n
		n.Children = append(n.Children, row.node)
	}
	divider := n.Obj.GetField("_dividerHeight").Int()
	y := top + paddingTop
	for _, row := range l.rows {
		e.setViewWindow(row.node, n.attached)
		if n.list != l {
			return
		}
		_, _ = e.VM.CallVirtual(row.node.Obj, "layout", "(IIII)V",
			vm.IntVal(left), vm.IntVal(y), vm.IntVal(left+row.width), vm.IntVal(y+row.height))
		if n.list != l {
			return
		}
		y += row.height + divider
	}
	if listener := n.Obj.GetField("_listScrollListener").Ref; listener != nil {
		first := int32(0)
		if len(l.rows) > 0 {
			first = l.rows[0].position
		}
		_, ex := e.VM.CallVirtual(listener, "onScroll", "(Landroid/widget/AbsListView;III)V",
			vm.RefVal(n.Obj), vm.IntVal(first), vm.IntVal(int32(len(l.rows))), vm.IntVal(l.count))
		if ex != nil {
			e.VM.Log("[list] onScroll: %s", e.VM.FormatException(ex))
		}
	}
}

func (n *ViewNode) listItemClickable() bool {
	return n.listRow != nil && n.listRow.enabled && n.Parent != nil && n.Parent.list != nil &&
		n.Parent.Enabled && n.Parent.Visibility == 0 && n.Parent.Obj.GetField("_itemClick").Ref != nil
}

func (e *Env) tapListItem(n *ViewNode) (bool, *vm.Object) {
	if !n.listItemClickable() || n.Visibility != 0 {
		return false, nil
	}
	parent, row := n.Parent, n.listRow
	l := parent.list
	if l.dirty || l.inLayout {
		return false, nil
	}
	position := vm.IntVal(row.position)
	id := vm.LongVal(row.itemID)
	if !l.stableIDs {
		var ex *vm.Object
		id, ex = e.VM.CallVirtual(l.adapter, "getItemId", "(I)J", position)
		if ex != nil {
			return false, ex
		}
	}
	if n.listRow != row || parent.list != l || l.dirty {
		return false, nil
	}
	result, ex := e.VM.CallVirtual(parent.Obj, "performItemClick", "(Landroid/view/View;IJ)Z", vm.RefVal(n.Obj), position, id)
	return result.Bool(), ex
}

func (n *ViewNode) containingListRow() *ViewNode {
	for ; n != nil; n = n.Parent {
		if n.listRow != nil {
			return n
		}
	}
	return nil
}

func (n *ViewNode) inputRowToken() uint64 {
	if n.listRow != nil {
		return n.listRow.token
	}
	return n.recycledRowToken
}

func (n *ViewNode) containingInputRow() *ViewNode {
	for ; n != nil && n.inputRowToken() == 0; n = n.Parent {
	}
	return n
}

func validRowToken(row *ViewNode, token uint64) bool {
	if row == nil {
		return token == 0
	}
	if row.Parent == nil || row.inputRowToken() != token {
		return false
	}
	if row.listRow != nil {
		return row.Parent.list != nil && !row.Parent.list.dirty && !row.Parent.list.inLayout
	}
	return row.attached && row.Parent.guestScroll
}

// Guest scroll containers own their adapters. Track the lifetime of each
// presented row at the ViewGroup boundary, including temporary scrap views
// that can be rebound without leaving their window.
func (e *Env) assignGuestRowToken(child *ViewNode) {
	if child.recycledRowToken == 0 && child.Parent != nil && child.Parent.guestScroll {
		child.recycledRowToken = e.newListRowToken()
	}
}

func (n *ViewNode) canScrollList(direction int32) bool {
	l := n.list
	if l == nil || len(l.rows) == 0 {
		return false
	}
	if direction < 0 {
		first := l.rows[0]
		return first.position > 0 || first.node.Obj.GetField("_t").Int() < n.Obj.GetField("_padT").Int()
	}
	last := l.rows[len(l.rows)-1]
	height := n.Obj.GetField("_b").Int() - n.Obj.GetField("_t").Int()
	return last.position < l.count-1 || last.node.Obj.GetField("_b").Int() > height-n.Obj.GetField("_padB").Int()
}
