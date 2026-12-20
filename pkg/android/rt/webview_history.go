package rt

import "github.com/felix021/wasmany/pkg/android/vm"

// URL entries are read afresh when revisited. Only loadDataWithBaseURL
// requires retaining a document body.
type webPage struct {
	url, data, historyURL string
	inline                bool
}

type webHistory struct {
	pages []webPage
	index int
}

func (h *webHistory) valid(index int) bool {
	return h != nil && index >= 0 && index < len(h.pages)
}

func (h *webHistory) push(page webPage) {
	if h.valid(h.index) {
		if !page.inline && !h.pages[h.index].inline && page.url == h.pages[h.index].url {
			return
		}
		clear(h.pages[h.index+1:])
		h.pages = h.pages[:h.index+1]
	}
	h.pages = append(h.pages, page)
	// Bound both the number of entries and the bytes pinned by inline pages.
	// The currently visible page always survives.
	bytes := 0
	for i := len(h.pages) - 1; i >= 0; i-- {
		bytes += len(h.pages[i].data) + len(h.pages[i].url) + len(h.pages[i].historyURL)
		if len(h.pages)-i > 50 || (i < len(h.pages)-1 && bytes > maxWebAssetBytes) {
			n := copy(h.pages, h.pages[i+1:])
			clear(h.pages[n:])
			h.pages = h.pages[:n]
			break
		}
	}
	h.index = len(h.pages) - 1
}

func (e *Env) registerWebHistory() {
	const listClass = "Landroid/webkit/WebBackForwardList;"
	const itemClass = "Landroid/webkit/WebHistoryItem;"
	v := e.VM
	v.RegisterHostClass(listClass, "Ljava/lang/Object;")
	v.RegisterHostClass(itemClass, "Ljava/lang/Object;")
	for _, method := range []struct {
		name  string
		delta int
	}{{"Back", -1}, {"Forward", 1}, {"BackOrForward", 0}} {
		arg := ""
		if method.delta == 0 {
			arg = "I"
		}
		for _, check := range []bool{false, true} {
			name, result := "go"+method.name, "V"
			if check {
				name, result = "canGo"+method.name, "Z"
			}
			v.RegisterNative(webViewClass, name, "("+arg+")"+result, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				node := e.getViewNode(self)
				h := node.webHistory
				delta := method.delta
				if delta == 0 {
					delta = int(args[0].Int())
				}
				ok := h != nil && h.valid(h.index+delta)
				if check {
					return vm.BoolVal(ok), nil
				}
				if ok {
					e.navigateWebPage(node, h.pages[h.index+delta], h.index+delta)
				}
				return vm.NullVal(), nil
			})
		}
	}
	v.RegisterNative(webViewClass, "reload", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		node := e.getViewNode(self)
		if h := node.webHistory; h != nil {
			e.navigateWebPage(node, h.pages[h.index], h.index)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(webViewClass, "clearHistory", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := e.getViewNode(self).webHistory; h != nil {
			*h = webHistory{pages: []webPage{h.pages[h.index]}}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(webViewClass, "copyBackForwardList", "()"+listClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		snapshot := &webHistory{index: -1}
		if h := e.getViewNode(self).webHistory; h != nil {
			snapshot.index = h.index
			snapshot.pages = make([]webPage, 0, len(h.pages))
			for _, entry := range h.pages {
				entry.data = ""
				snapshot.pages = append(snapshot.pages, entry)
			}
		}
		return vm.RefVal(v.NewObjectWithData(listClass, snapshot)), nil
	})
	for _, name := range []string{"getSize", "getCurrentIndex"} {
		v.RegisterNative(listClass, name, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			h, _ := self.Data.(*webHistory)
			if name == "getSize" {
				if h == nil {
					return vm.IntVal(0), nil
				}
				return vm.IntVal(int32(len(h.pages))), nil
			}
			if h == nil {
				return vm.IntVal(-1), nil
			}
			return vm.IntVal(int32(h.index)), nil
		})
	}
	for name, arg := range map[string]string{"getCurrentItem": "", "getItemAtIndex": "I"} {
		v.RegisterNative(listClass, name, "("+arg+")"+itemClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			h, _ := self.Data.(*webHistory)
			if h == nil {
				return vm.NullVal(), nil
			}
			index := h.index
			if len(args) > 0 {
				index = int(args[0].Int())
			}
			if !h.valid(index) {
				return vm.NullVal(), nil
			}
			item := h.pages[index]
			url := item.url
			if item.historyURL != "" {
				url = item.historyURL
			}
			return vm.RefVal(v.NewObjectWithData(itemClass, url)), nil
		})
	}
	for _, name := range []string{"getUrl", "getOriginalUrl"} {
		v.RegisterNative(itemClass, name, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			url, _ := self.Data.(string)
			return vm.RefVal(v.NewString(url)), nil
		})
	}
}
