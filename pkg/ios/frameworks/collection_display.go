package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const (
	willDisplayCollectionCell          = "collectionView:willDisplayCell:forItemAtIndexPath:"
	endDisplayCollectionCell           = "collectionView:didEndDisplayingCell:forItemAtIndexPath:"
	willDisplayCollectionSupplementary = "collectionView:willDisplaySupplementaryView:forElementKind:atIndexPath:"
	endDisplayCollectionSupplementary  = "collectionView:didEndDisplayingSupplementaryView:forElementOfKind:atIndexPath:"
)

type collectionDisplayCallbacks struct {
	willCell, endCell, willSupplementary, endSupplementary bool
}

func (t *tableView) setCollectionDisplayCallbacks(rt *objc.Runtime) {
	class := rt.GetObjectClass(t.delegate)
	t.display = collectionDisplayCallbacks{
		willCell:          rt.LookupMethod(class, willDisplayCollectionCell) != nil,
		endCell:           rt.LookupMethod(class, endDisplayCollectionCell) != nil,
		willSupplementary: rt.LookupMethod(class, willDisplayCollectionSupplementary) != nil,
		endSupplementary:  rt.LookupMethod(class, endDisplayCollectionSupplementary) != nil,
	}
}

func (e *Env) endCollectionElementDisplay(row *UIViewNode) {
	cell := row.cell
	if cell == nil || !cell.displayed {
		return
	}
	cell.displayed = false
	v := e.getView(row.Superview)
	if v == nil || v.table == nil {
		return
	}
	t := v.table
	if cell.supplementary {
		if t.display.endSupplementary {
			e.RT.CallObjC(t.delegate, endDisplayCollectionSupplementary, v.Ptr, row.Ptr, cell.kind, cell.displayPath)
		}
	} else if t.display.endCell {
		e.RT.CallObjC(t.delegate, endDisplayCollectionCell, v.Ptr, row.Ptr, cell.path)
	}
}

func (e *Env) updateCollectionDisplay(v *UIViewNode) {
	t := v.table
	g := t.grid
	if g == nil || t.dirty {
		return
	}
	rect := t.collectionViewport(v)
	for _, ptr := range v.Subviews {
		row := e.getView(ptr)
		cell := row.cell
		if cell == nil || row.Superview != v.Ptr || (cell.path == 0 && !cell.supplementary) {
			continue
		}
		visible := rect[2] > 0 && rect[3] > 0 && !row.Hidden && row.Alpha > 0 && collectionIntersects(row.Frame, rect)
		if visible == cell.displayed {
			continue
		}
		if !visible {
			e.endCollectionElementDisplay(row)
		} else if cell.supplementary {
			cell.displayed = t.display.willSupplementary || t.display.endSupplementary
			if t.display.willSupplementary {
				e.RT.CallObjC(t.delegate, willDisplayCollectionSupplementary, v.Ptr, row.Ptr, cell.kind, cell.displayPath)
			}
		} else {
			cell.displayed = t.display.willCell || t.display.endCell
			if t.display.willCell {
				e.RT.CallObjC(t.delegate, willDisplayCollectionCell, v.Ptr, row.Ptr, cell.path)
			}
		}
		if t.grid != g {
			return
		}
	}
}
