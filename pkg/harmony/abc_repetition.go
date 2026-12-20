package harmony

import (
	"fmt"
	"slices"
	"strconv"
)

type arkRepeatItem struct {
	group       string
	key         string
	value       pandaVal
	index       int
	lazy        bool
	explicitKey bool
	stable      bool
	cachedPath  string
	nextChild   int
	nextControl int
	nextRepeat  int
}

func (item *arkRepeatItem) path() string {
	if item.cachedPath == "" {
		key := item.key
		if !item.explicitKey {
			key = strconv.Itoa(item.index)
			if !item.lazy {
				// Keep object identity for a live child, and distinguish a
				// replacement primitive even at the same array position.
				switch item.value.kind {
				case pvObj, pvClass, pvFunc:
					key += ":" + strconv.FormatUint(uint64(item.value.identity()), 16)
				default:
					key += fmt.Sprintf(":%d:%s", item.value.kind, item.value.asString())
				}
			}
		}
		item.cachedPath = item.group + "[" + strconv.Quote(key) + "]"
	}
	return item.cachedPath
}

func (ctx *pandaExecCtx) repeatGroup() string {
	if len(ctx.stack) > 0 {
		frame := &ctx.stack[len(ctx.stack)-1]
		if frame.list != nil && !frame.list.repeated {
			frame.list.repeatOrdinal++
			return frame.node.Action + "/" + strconv.Itoa(frame.list.repeatOrdinal)
		}
	}
	if ctx.repeatItem != nil {
		ctx.repeatItem.nextRepeat++
		return ctx.repeatItem.path() + "/" + strconv.Itoa(ctx.repeatItem.nextRepeat)
	}
	ctx.nextRepeat++
	return strconv.Itoa(ctx.nextRepeat)
}

func (ctx *pandaExecCtx) renderItems(group string, length int, builder, keyFunc pandaVal, lazy bool, itemAt func(int) pandaVal, depth int) {
	first, last, list := ctx.listWindow(length)
	if list != nil {
		defer func() { list.repeated = false }()
	}
	// Most builders produce one direct child. Limit the initial allocation
	// even for programs that repeat outside a scrolling container.
	if last-first >= 8 {
		if ctx.loopSymbols == nil {
			ctx.loopSymbols = make(map[*PandaMethod]map[int]string)
		}
		kids := &ctx.rootKids
		if len(ctx.stack) > 0 {
			kids = &ctx.stack[len(ctx.stack)-1].node.Children
		}
		*kids = slices.Grow(*kids, min(last-first, 512))
	}
	var unique map[string]struct{}
	if keyFunc.kind == pvFunc {
		unique = make(map[string]struct{}, max(0, last-first))
	}
	parent := ctx.repeatItem
	defer func() { ctx.repeatItem = parent }()
	for i := first; i < last && ctx.unsupported == ""; i++ {
		item := itemAt(i)
		index := pandaVal{kind: pvInt, i: int64(i)}
		var key string
		if unique != nil {
			value := ctx.invoke(keyFunc, depth, item, index)
			if ctx.unsupported != "" {
				break
			}
			if value.kind != pvStr && value.kind != pvInt && value.kind != pvFloat {
				ctx.unsupported = "list item key must be a string or number"
				break
			}
			key = value.asString()
			if len(key) > 4096 {
				ctx.unsupported = "list item key exceeds limit"
				break
			}
			if _, exists := unique[key]; exists {
				ctx.unsupported = "duplicate list item key"
				break
			}
			unique[key] = struct{}{}
		}
		if ctx.unsupported == "" {
			ctx.repeatItem = &arkRepeatItem{
				group: group, key: key, value: item, index: i, lazy: lazy, explicitKey: unique != nil,
				stable: unique != nil && (parent == nil || parent.stable),
			}
			ctx.invoke(builder, depth, item, index)
		}
		ctx.repeatItem = parent
	}
}
