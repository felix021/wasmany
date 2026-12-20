package harmony

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
)

// Cached roots are owned by the runtime. Public snapshots are detached even
// when scrolling reuses a subtree of a previously published root.
type arkSnapshot struct {
	root        HarmonyNode
	page        *arkPage
	name        string
	theme       string
	pages       []string
	state       map[string]string
	descendants int
	pans        int
}

// AppendUIJSON appends one current snapshot to dst. Encoding finishes under
// the runtime lock, so the caller receives only its own bytes and the node
// tree does not need to be copied.
func (rt *Runtime) AppendUIJSON(dst []byte) ([]byte, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	buf := bytes.NewBuffer(dst)
	ui := rt.snapshotLocked()
	if err := json.NewEncoder(buf).Encode(&ui); err != nil {
		return dst, err
	}
	return buf.Bytes()[:buf.Len()-1], nil // remove Encoder's terminating newline
}

func (rt *Runtime) invalidateArkSnapshot() {
	rt.pendingArkScroll, rt.arkSnapshot = "", nil
}

func (rt *Runtime) cachedArkRoot() (HarmonyNode, bool) {
	action := rt.pendingArkScroll
	rt.pendingArkScroll = ""
	snap := rt.arkSnapshot
	if snap == nil || rt.activePage == nil || rt.pendingRoute != nil || rt.retiredPage != nil ||
		rt.WebApp || rt.renderMode != "abc" || rt.renderDiagnostic != "" || rt.actionDiagnostic != "" ||
		snap.page != rt.activePage || snap.name != rt.CurrentPage || snap.theme != rt.ThemePrimary ||
		!slices.Equal(snap.pages, rt.Pages) || !maps.Equal(snap.state, rt.State) {
		return HarmonyNode{}, false
	}
	if action == "" {
		return snap.root, true
	}
	pos := rt.visibleSurface().lists[action]
	if pos == nil || pos.index < pos.materializedAt-arkListScrollStep ||
		pos.index > pos.materializedAt+arkListScrollStep {
		return HarmonyNode{}, false
	}
	if !updateArkScroll(&snap.root, action, pos.index) {
		return HarmonyNode{}, false
	}
	return snap.root, true
}

func (rt *Runtime) ownArkSnapshot(root HarmonyNode) {
	children, pans := snapshotSize(&root)
	rt.arkSnapshot = &arkSnapshot{
		root: root, page: rt.activePage, name: rt.CurrentPage, theme: rt.ThemePrimary,
		pages: slices.Clone(rt.Pages), state: maps.Clone(rt.State), descendants: children, pans: pans,
	}
}

func snapshotSize(node *HarmonyNode) (children, pans int) {
	children = len(node.Children)
	if node.Pan != nil {
		pans++
	}
	for i := range node.Children {
		n, p := snapshotSize(&node.Children[i])
		children += n
		pans += p
	}
	return
}

// One backing allocation for descendants and another for pan options are
// sufficient. Each child slice has its own capacity so append is isolated.
func (snap *arkSnapshot) publicRoot() HarmonyNode {
	nodes, pans := make([]HarmonyNode, snap.descendants), make([]panOptions, snap.pans)
	root := snap.root
	copySnapshotNode(&root, &nodes, &pans)
	return root
}

func copySnapshotNode(node *HarmonyNode, nodes *[]HarmonyNode, pans *[]panOptions) {
	if node.Slider != nil {
		options := *node.Slider
		node.Slider = &options
	}
	if node.Tap != nil {
		options := *node.Tap
		node.Tap = &options
	}
	if node.LongPress != nil {
		options := *node.LongPress
		node.LongPress = &options
	}
	if node.Pan != nil {
		(*pans)[0] = *node.Pan
		node.Pan, *pans = &(*pans)[0], (*pans)[1:]
	}
	node.Gestures = maps.Clone(node.Gestures)
	n := len(node.Children)
	if n == 0 {
		node.Children = node.Children[:0:0]
		return
	}
	children := (*nodes)[:n:n]
	*nodes = (*nodes)[n:]
	copy(children, node.Children)
	node.Children = children
	for i := range children {
		copySnapshotNode(&children[i], nodes, pans)
	}
}
