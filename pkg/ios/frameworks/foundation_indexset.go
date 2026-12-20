package frameworks

import (
	"math"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Store sorted disjoint ranges as [start, end) to enumerate sets without
// allocating one entry for each index in a contiguous range.
type indexSetData [][2]uint64

func indexSetRange(first, count uint64) indexSetData {
	const limit = uint64(math.MaxInt64)
	if count == 0 || first >= limit {
		return nil
	}
	return indexSetData{{first, first + min(count, limit-first)}}
}

func readIndexSet(rt *objc.Runtime, ptr uint64) indexSetData {
	if obj := rt.GetHostObj(ptr); obj != nil {
		if indexes, ok := obj.Data.(indexSetData); ok {
			return indexes
		}
	}
	return nil
}

func (e *Env) registerNSIndexSet() {
	rt := e.RT
	rt.RegisterHostClass("NSMutableIndexSet", "NSIndexSet")
	for _, sel := range []string{"indexSet", "indexSetWithIndex:", "indexSetWithIndexesInRange:"} {
		rt.AddClassMethod("NSIndexSet", sel, func(rt *objc.Runtime, self uint64, sel string) {
			var indexes indexSetData
			if sel == "indexSetWithIndex:" {
				indexes = indexSetRange(rt.CPU.X[2], 1)
			} else if sel == "indexSetWithIndexesInRange:" {
				indexes = indexSetRange(rt.CPU.X[2], rt.CPU.X[3])
			}
			rt.CPU.X[0] = rt.AllocHostObj(rt.ClassByAddr[self].Name, indexes)
		})
	}
	for _, sel := range []string{"initWithIndex:", "initWithIndexesInRange:", "initWithIndexSet:"} {
		rt.AddMethod("NSIndexSet", sel, func(rt *objc.Runtime, self uint64, sel string) {
			var indexes indexSetData
			switch sel {
			case "initWithIndex:":
				indexes = indexSetRange(rt.CPU.X[2], 1)
			case "initWithIndexesInRange:":
				indexes = indexSetRange(rt.CPU.X[2], rt.CPU.X[3])
			case "initWithIndexSet:":
				indexes = slices.Clone(readIndexSet(rt, rt.CPU.X[2]))
			}
			rt.EnsureHostObj(self).Data = indexes
			rt.CPU.X[0] = self
		})
	}
	rt.AddMethod("NSIndexSet", "count", func(rt *objc.Runtime, self uint64, _ string) {
		var count uint64
		for _, span := range readIndexSet(rt, self) {
			count += span[1] - span[0]
		}
		rt.CPU.X[0] = count
	})
	rt.AddMethod("NSIndexSet", "containsIndex:", func(rt *objc.Runtime, self uint64, _ string) {
		index := rt.CPU.X[2]
		rt.CPU.X[0] = 0
		for _, span := range readIndexSet(rt, self) {
			if index < span[0] {
				break
			}
			if index < span[1] {
				rt.CPU.X[0] = 1
				break
			}
		}
	})
	for _, sel := range []string{"addIndex:", "addIndexesInRange:", "addIndexes:", "removeAllIndexes"} {
		rt.AddMethod("NSMutableIndexSet", sel, func(rt *objc.Runtime, self uint64, sel string) {
			obj := rt.EnsureHostObj(self)
			var add indexSetData
			switch sel {
			case "addIndex:":
				add = indexSetRange(rt.CPU.X[2], 1)
			case "addIndexesInRange:":
				add = indexSetRange(rt.CPU.X[2], rt.CPU.X[3])
			case "addIndexes:":
				add = readIndexSet(rt, rt.CPU.X[2])
			default:
				obj.Data = indexSetData(nil)
				return
			}
			if len(add) == 0 {
				return
			}
			indexes := append(readIndexSet(rt, self), add...)
			slices.SortFunc(indexes, func(a, b [2]uint64) int {
				if a[0] < b[0] {
					return -1
				}
				if a[0] > b[0] {
					return 1
				}
				return 0
			})
			merged := indexes[:1]
			for _, span := range indexes[1:] {
				last := &merged[len(merged)-1]
				if span[0] <= last[1] {
					last[1] = max(last[1], span[1])
				} else {
					merged = append(merged, span)
				}
			}
			obj.Data = merged
		})
	}
}
