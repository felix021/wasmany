package harmony

import "fmt"

type arkDataSubscription struct {
	source   pandaVal
	listener pandaVal
}

func (ctx *pandaExecCtx) lazyEach(args []pandaVal, depth int) {
	// Partial-update ArkUI emits create(id, parent, source, builder, key).
	if len(args) < 4 || args[2].kind != pvObj || args[3].kind != pvFunc ||
		len(ctx.stack) == 0 || ctx.stack[len(ctx.stack)-1].comp != "List" {
		ctx.unsupported = "LazyForEach requires an IDataSource and a direct List item builder"
		return
	}
	source := args[2]
	total, get := source.props["totalCount"], source.props["getData"]
	if total.kind != pvFunc || get.kind != pvFunc || total.fn == nil || get.fn == nil {
		ctx.unsupported = "LazyForEach requires IDataSource.totalCount and getData"
		return
	}
	stackDepth := len(ctx.stack)
	frame := &ctx.stack[stackDepth-1]
	if frame.list == nil {
		ctx.windowList(frame, pandaVal{}, pandaVal{})
	}
	list := frame.list
	group := ctx.repeatGroup()
	ctx.watchListSource(group, source, depth)
	if ctx.unsupported != "" {
		return
	}
	count := ctx.invoke(total, depth)
	length, ok := listIndex(count)
	if ctx.unsupported != "" {
		ctx.unsupported = "IDataSource.totalCount: " + ctx.unsupported
		return
	}
	if !ok {
		ctx.unsupported = "invalid IDataSource total count"
		return
	}
	// Data source methods can run guest code but must leave the List open.
	if len(ctx.stack) != stackDepth || ctx.stack[stackDepth-1].list != list {
		ctx.unsupported = "IDataSource changed the List build scope"
		return
	}
	frame = &ctx.stack[stackDepth-1]
	if list == nil || frame.node.TotalItems > maxArkListItems-length {
		ctx.unsupported = "LazyForEach list size limit"
		return
	}
	var key pandaVal
	if len(args) > 4 {
		key = args[4]
	}
	ctx.renderItems(group, length, args[3], key, true, func(i int) pandaVal {
		value := ctx.invoke(get, depth, pandaVal{kind: pvInt, i: int64(i)})
		if ctx.unsupported != "" {
			ctx.unsupported = fmt.Sprintf("IDataSource.getData(%d): %s", i, ctx.unsupported)
		}
		return value
	}, depth)
}

func (ctx *pandaExecCtx) watchListSource(group string, source pandaVal, depth int) {
	if ctx.rt == nil || ctx.rt.activePage == nil {
		return
	}
	page := ctx.rt.activePage
	register, unregister := source.props["registerDataChangeListener"], source.props["unregisterDataChangeListener"]
	if register.fn == nil && unregister.fn == nil {
		return
	}
	if register.kind != pvFunc || register.fn == nil || unregister.kind != pvFunc || unregister.fn == nil {
		ctx.unsupported = "IDataSource must pair registerDataChangeListener with unregisterDataChangeListener"
		return
	}
	if ctx.liveDataSources == nil {
		ctx.liveDataSources = make(map[string]bool)
	}
	ctx.liveDataSources[group] = true
	if old, exists := page.dataSources[group]; exists {
		if old.source.identity() == source.identity() {
			return
		}
		ctx.removeListSource(page, group, depth)
		if ctx.unsupported != "" {
			return
		}
	}
	listener := pandaVal{kind: pvObj, s: "DataChangeListener", props: make(map[string]pandaVal)}
	for _, method := range []string{"onDataReloaded", "onDataAdd", "onDataAdded", "onDataDelete", "onDataDeleted",
		"onDataChange", "onDataChanged", "onDataMove", "onDataMoved", "onDatasetChange"} {
		listener.props[method] = pandaVal{kind: pvBuiltin, s: method}
	}
	if page.dataSources == nil {
		page.dataSources = make(map[string]arkDataSubscription)
	}
	page.dataSources[group] = arkDataSubscription{source, listener}
	ctx.newDataSources = append(ctx.newDataSources, group)
	ctx.invoke(register, depth, listener)
	if ctx.unsupported != "" {
		ctx.unsupported = "IDataSource.registerDataChangeListener: " + ctx.unsupported
	}
}

func (ctx *pandaExecCtx) removeListSource(page *arkPage, group string, depth int) {
	old := page.dataSources[group]
	delete(page.dataSources, group)
	ctx.invoke(old.source.props["unregisterDataChangeListener"], depth, old.listener)
	if ctx.unsupported != "" {
		ctx.unsupported = "IDataSource.unregisterDataChangeListener: " + ctx.unsupported
	}
}

// Unpublished views must not leave a data source holding a stale listener.
func (ctx *pandaExecCtx) discardFailedLists(page *arkPage) {
	prior := ctx.unsupported
	for _, group := range ctx.newDataSources {
		ctx.unsupported = ""
		ctx.removeListSource(page, group, 0)
	}
	for _, action := range ctx.newListPositions {
		page.removeList(action)
	}
	ctx.unsupported = prior
}
