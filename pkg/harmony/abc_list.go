package harmony

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	arkListOverscan    = 6
	arkListWindowSize  = 28
	arkListItemExtent  = 48
	arkListScrollStep  = 4
	arkListVisibleRows = 18
	maxArkListItems    = 65536
)

type arkRenderKey struct {
	site       arkConstructSite
	item       string
	branch     string
	owner      int64
	occurrence int
}

type arkListPosition struct {
	key            arkRenderKey
	index          int
	total          int
	materializedAt int
}

type arkListBuild struct {
	position       *arkListPosition
	repeated       bool
	staticControls int
	repeatOrdinal  int
}

func (ctx *pandaExecCtx) createList(args []pandaVal) {
	ctx.pushContainer("List", "Column")
	frame := &ctx.stack[len(ctx.stack)-1]
	frame.listKey = arkRenderKey{site: ctx.callSite, branch: ctx.branchScope, owner: ctx.viewOwner}
	if ctx.repeatItem != nil {
		frame.listKey.item = ctx.repeatItem.path()
	}
	if len(args) > 0 {
		opts := args[0].props
		scroller, initial := opts["scroller"], opts["initialIndex"]
		if scroller.s == "Scroller" || initial.kind != pvUndef {
			ctx.windowList(frame, scroller, initial)
		}
	}
}

func (ctx *pandaExecCtx) windowList(frame *arkBuildFrame, scroller, initial pandaVal) {
	if ctx.rt == nil || ctx.rt.activePage == nil {
		return
	}
	page := ctx.rt.activePage
	key := frame.listKey
	if ctx.listOccurrences == nil {
		ctx.listOccurrences = make(map[arkRenderKey]int)
	}
	ctx.listOccurrences[key]++
	key.occurrence = ctx.listOccurrences[key]
	if page.lists == nil {
		page.lists = make(map[string]*arkListPosition)
		page.listKeys = make(map[arkRenderKey]string)
	}
	action := page.listKeys[key]
	pos := page.lists[action]
	if pos == nil {
		page.nextList++
		action = fmt.Sprintf("abc_list:%d:%d", page.id, page.nextList)
		index, _ := listIndex(initial)
		pos = &arkListPosition{key: key, index: index}
		page.listKeys[key], page.lists[action] = action, pos
		ctx.newListPositions = append(ctx.newListPositions, action)
	}
	if ctx.liveLists == nil {
		ctx.liveLists = make(map[string]bool)
	}
	ctx.liveLists[action] = true
	if scroller.s == "Scroller" {
		scroller.props["__action"] = pandaVal{kind: pvStr, s: action}
	}
	frame.list = &arkListBuild{position: pos}
	node := &frame.node
	node.Type, node.Action = "List", action
	node.ScrollIndex = pos.index
	window := arkWindowSize(node.Height)
	node.FirstIndex = arkListFirst(pos.index, pos.total, node.Height)
	node.ItemExtent = arkListItemExtent
	// LazyForEach can opt an ordinary List into windowing after the guest
	// built any leading static items.
	node.TotalItems = len(node.Children)
	first := min(node.TotalItems, node.FirstIndex)
	last := min(node.TotalItems, node.FirstIndex+window)
	node.Children = slices.Clone(node.Children[first:last])
}

func (page *arkPage) removeList(action string) {
	if pos := page.lists[action]; pos != nil {
		delete(page.listKeys, pos.key)
		delete(page.lists, action)
	}
}

func (ctx *pandaExecCtx) setListHeight(args []pandaVal) {
	if len(args) == 0 || len(ctx.stack) == 0 {
		return
	}
	n := args[0]
	if n.kind == pvStr {
		value, err := strconv.ParseFloat(strings.TrimSuffix(n.s, "vp"), 64)
		if err != nil {
			return
		}
		n = pandaFloat(value)
	}
	if n.kind == pvFloat {
		n = pandaFloat(math.Ceil(n.floatValue()))
	}
	height, ok := listIndex(n)
	frame := &ctx.stack[len(ctx.stack)-1]
	if !ok || height == 0 || frame.comp != "List" {
		return
	}
	frame.node.Height = height
	if frame.list != nil && frame.node.TotalItems == 0 {
		pos := frame.list.position
		frame.node.FirstIndex = arkListFirst(pos.index, pos.total, height)
	}
}

func arkVisibleRows(height int) int {
	if height == 0 {
		return arkListVisibleRows
	}
	return min(arkListWindowSize, (height+arkListItemExtent-1)/arkListItemExtent)
}

func arkWindowSize(height int) int {
	rows := arkVisibleRows(height)
	return min(arkListWindowSize, rows+2*min(arkListOverscan, rows+1))
}

func arkListFirst(index, total, height int) int {
	window := arkWindowSize(height)
	visible := arkVisibleRows(height)
	first := index - min(arkListOverscan, visible+1, window-visible)
	if total > 0 {
		first = min(first, total-window)
	}
	return max(0, first)
}

func listIndex(v pandaVal) (int, bool) {
	if v.kind != pvInt && v.kind != pvFloat {
		return 0, false
	}
	n, _ := v.asNumber()
	if n < 0 || n > maxArkListItems || n != math.Trunc(n) {
		return 0, false
	}
	return int(n), true
}

func (ctx *pandaExecCtx) scrollerCall(method string, receiver pandaVal, args []pandaVal) pandaVal {
	if method != "scrollToIndex" || ctx.rt == nil || ctx.rt.activePage == nil || len(args) == 0 {
		ctx.unsupported = "unsupported Scroller." + method
		return pandaVal{}
	}
	pos := ctx.rt.activePage.lists[receiver.props["__action"].s]
	if index, ok := listIndex(args[0]); ok && pos != nil && index < pos.total {
		pos.index = index
	}
	return pandaVal{}
}

func (rt *Runtime) scrollList(action, value string) {
	if rt.activePage == nil {
		return
	}
	pos := rt.activePage.lists[action]
	if index, err := strconv.Atoi(value); err == nil && pos != nil && index >= 0 && index < pos.total {
		if rt.pendingArkScroll != "" && rt.pendingArkScroll != action {
			rt.invalidateArkSnapshot()
		}
		pos.index = index
		rt.pendingArkScroll = action
	}
}

// This walks the runtime-owned tree under mu. Published Go snapshots are
// detached and the JSON encoder consumes the tree before releasing mu.
func updateArkScroll(node *HarmonyNode, action string, index int) bool {
	if node.Type == "List" && node.Action == action {
		end := node.FirstIndex + len(node.Children)
		if index < node.FirstIndex || min(index+arkVisibleRows(node.Height), node.TotalItems) > end {
			return false
		}
		node.ScrollIndex = index
		return true
	}
	for i := range node.Children {
		if updateArkScroll(&node.Children[i], action, index) {
			return true
		}
	}
	return false
}

func (ctx *pandaExecCtx) listWindow(length int) (int, int, *arkListBuild) {
	if len(ctx.stack) == 0 {
		return 0, length, nil
	}
	frame := &ctx.stack[len(ctx.stack)-1]
	if frame.list == nil || frame.list.repeated {
		return 0, length, nil
	}
	node := &frame.node
	start := node.TotalItems
	node.TotalItems += length
	first := max(0, node.FirstIndex-start)
	last := min(length, node.FirstIndex+arkWindowSize(node.Height)-start)
	frame.list.repeated = true
	return first, last, frame.list
}

func (ctx *pandaExecCtx) actionSuffix(index int) string {
	if ctx.rt == nil || ctx.rt.activePage == nil {
		return strconv.Itoa(index)
	}
	page := ctx.rt.activePage
	if ctx.enclosingWindow() != nil {
		if item := ctx.repeatItem; item != nil && item.stable {
			return ctx.retainArkAction(page, arkRenderKey{site: ctx.callSite, item: item.path(), branch: ctx.branchScope, owner: ctx.viewOwner})
		}
		return fmt.Sprintf("list_%d_%d_%d", page.id, page.renderID, index)
	}
	if ctx.viewOwner != 0 {
		ctx.viewAction++
		return fmt.Sprintf("view_%d_%d", ctx.viewOwner, ctx.viewAction)
	}
	if ctx.repeatItem != nil {
		return fmt.Sprintf("list_%d_%d_%d", page.id, page.renderID, index)
	}
	if ctx.rt.managedRoutes {
		return fmt.Sprintf("%d_%d", page.id, index)
	}
	return strconv.Itoa(index)
}

// Only actions emitted by the current build are carried into the next one.
func (ctx *pandaExecCtx) retainArkAction(page *arkPage, key arkRenderKey) string {
	if ctx.itemActions == nil {
		ctx.itemActions = make(map[arkRenderKey]string)
		ctx.actionOccurrences = make(map[arkRenderKey]int)
	}
	ctx.actionOccurrences[key]++
	key.occurrence = ctx.actionOccurrences[key]
	action := page.itemActions[key]
	if action == "" {
		page.nextItemAction++
		action = fmt.Sprintf("list_%d_item_%d", page.id, page.nextItemAction)
	}
	ctx.itemActions[key] = action
	return action
}

func (ctx *pandaExecCtx) enclosingWindow() *arkBuildFrame {
	for i := len(ctx.stack) - 1; i >= 0; i-- {
		if ctx.stack[i].list != nil {
			return &ctx.stack[i]
		}
	}
	return nil
}

// The browser action includes the snapshot generation. Keep an independent
// item key for an input or toggle that survives overlapping windows.
func (ctx *pandaExecCtx) controlValue(action, fallback string) string {
	rt := ctx.rt
	if rt == nil {
		return fallback
	}
	frame := ctx.enclosingWindow()
	if (frame == nil && ctx.repeatItem == nil && ctx.viewOwner == 0) || rt.activePage == nil {
		if value, ok := rt.State[strings.TrimPrefix(action, "input:")]; ok {
			return value
		}
		return fallback
	}
	var key string
	if item := ctx.repeatItem; item != nil {
		item.nextControl++
		key = item.path() + "/control:" + strconv.Itoa(item.nextControl)
	} else if ctx.viewOwner != 0 && frame == nil {
		key = action
	} else {
		frame.list.staticControls++
		key = frame.node.Action + "/control:" + strconv.Itoa(frame.list.staticControls)
	}
	if ctx.viewControlActions == nil {
		ctx.viewControlActions = make(map[string]string)
		ctx.viewControlValues = make(map[string]string)
	}
	ctx.viewControlActions[action] = key
	if previous, ok := rt.activePage.viewControlValues[key]; ok {
		fallback = previous
	}
	ctx.viewControlValues[key] = fallback
	return fallback
}
