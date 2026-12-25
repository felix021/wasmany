package frameworks

import (
	"encoding/binary"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// nibObj is an object to encode. Field values are *nibObj, string (an NSString) or []byte.
type nibObj struct {
	class  string
	fields []any // key, value, key, value, ...
}

func nibArray(items ...any) *nibObj {
	a := &nibObj{class: "NSArray"}
	for _, item := range items {
		a.fields = append(a.fields, "UINibEncoderEmptyKey", item)
	}
	return a
}

// encodeNib writes the NIBArchive format that ibtool produces.
func encodeNib(root *nibObj) []byte {
	varint := func(b []byte, v int) []byte {
		for ; v > 127; v >>= 7 {
			b = append(b, byte(v&127))
		}
		return append(b, byte(v)|128)
	}
	var tables [4][]byte // objects, keys, values, classes
	var counts [4]int
	names := [4]map[string]int{1: {}, 3: {}}
	name := func(table int, s string) int {
		if i, ok := names[table][s]; ok {
			return i
		}
		i := counts[table]
		names[table][s] = i
		counts[table]++
		tables[table] = varint(tables[table], len(s))
		if table == 3 {
			tables[table] = varint(tables[table], 0)
		}
		tables[table] = append(tables[table], s...)
		return i
	}
	index, queue := map[*nibObj]int{root: 0}, []*nibObj{root}
	for i := 0; i < len(queue); i++ {
		o := queue[i]
		tables[0] = varint(varint(varint(tables[0], name(3, o.class)), counts[2]), len(o.fields)/2)
		counts[0]++
		for f := 0; f < len(o.fields); f += 2 {
			tables[2] = varint(tables[2], name(1, o.fields[f].(string)))
			counts[2]++
			value := o.fields[f+1]
			if s, ok := value.(string); ok {
				value = &nibObj{"NSString", []any{"NS.bytes", []byte(s)}}
			}
			if data, ok := value.([]byte); ok {
				tables[2] = append(varint(append(tables[2], 8), len(data)), data...)
				continue
			}
			ref := value.(*nibObj)
			if _, ok := index[ref]; !ok {
				index[ref] = len(queue)
				queue = append(queue, ref)
			}
			tables[2] = binary.LittleEndian.AppendUint32(append(tables[2], 10), uint32(index[ref]))
		}
	}
	out := binary.LittleEndian.AppendUint32([]byte("NIBArchive"), 1)
	out = binary.LittleEndian.AppendUint32(out, 9)
	start := 50
	for i := range tables {
		out = binary.LittleEndian.AppendUint32(out, uint32(counts[i]))
		out = binary.LittleEndian.AppendUint32(out, uint32(start))
		start += len(tables[i])
	}
	for _, t := range tables {
		out = append(out, t...)
	}
	return out
}

func nibRoot(top *nibObj, connections ...any) []byte {
	return encodeNib(&nibObj{"NSObject", []any{"UINibTopLevelObjectsKey", top, "UINibObjectsKey", top, "UINibConnectionsKey", nibArray(connections...)}})
}

func nibProxy(name string) *nibObj {
	return &nibObj{"UIProxyObject", []any{"UIProxiedObjectIdentifier", name}}
}

// Main.storyboard: a navigation controller showing Home, whose button is wired to
// a "show" segue that opens Detail.
func writeStoryboard(e *Env) {
	dir := e.VFS.BundleDir + "/Base.lproj/Main.storyboardc/"
	file := func(name string, data []byte) { e.VFS.WriteFile(dir+name, data) }
	file("Info.plist", []byte(`<?xml version="1.0"?><plist version="1.0"><dict>
		<key>UIStoryboardDesignatedEntryPointIdentifier</key><string>root</string>
		<key>UIViewControllerIdentifiersToNibNames</key><dict>
			<key>root</key><string>root</string><key>detail</key><string>detail</string></dict>
		<key>UIStoryboardVersion</key><integer>1</integer></dict></plist>`))
	view := func(controller string, label string) {
		owner := nibProxy("IBFilesOwner")
		v := &nibObj{class: "UILabel", fields: []any{"UIText", label}}
		conns := []any{&nibObj{"UIRuntimeOutletConnection", []any{"UILabel", "view", "UISource", owner, "UIDestination", v}}}
		if controller == "home" { // the button and the segue template live in the scene's nib
			conns = append(conns, &nibObj{"UIRuntimeEventConnection", []any{"UILabel", "perform:",
				"UISource", nibProxy("segueSource"), "UIDestination", nibProxy("segueTemplate")}})
		}
		file(controller+"-view.nib", nibRoot(nibArray(owner, v), conns...))
	}
	view("home", "Home screen")
	view("detail", "Detail screen")

	segue := &nibObj{"UIStoryboardShowSegueTemplate", []any{"UIIdentifier", "open", "UIDestinationViewControllerIdentifier", "detail"}}
	button := &nibObj{class: "UIButton"}
	externals := &nibObj{"NSDictionary", nibArray("segueSource", button, "segueTemplate", segue).fields}
	home := &nibObj{"UIClassSwapper", []any{"UIClassName", "HomeController", "UIOriginalClassName", "UIViewController", "UINibName", "home-view",
		"UIStoryboardSegueTemplates", nibArray(segue), "UIExternalObjectsTableForViewLoading", externals}}
	nav := &nibObj{"UIClassSwapper", []any{"UIClassName", "UINavigationController", "UIOriginalClassName", "UINavigationController",
		"UIViewControllers", nibArray(home)}}
	file("root.nib", nibRoot(nibArray(nibProxy("UIStoryboardPlaceholder"), home, nav),
		&nibObj{"UIRuntimeOutletConnection", []any{"UILabel", "viewController", "UISource", segue, "UIDestination", home}}))
	detail := &nibObj{"UIClassSwapper", []any{"UIClassName", "UIViewController", "UIOriginalClassName", "UIViewController",
		"UINibName", "detail-view", "UITitle", "Detail"}}
	file("detail.nib", nibRoot(nibArray(detail)))
}

func TestStoryboardScenesAndSegues(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	writeStoryboard(e)
	rt.RegisterHostClass("HomeController", "UIViewController")
	var prepared []uint64
	rt.AddMethod("HomeController", "prepareForSegue:sender:", func(rt *objc.Runtime, self uint64, _ string) {
		segue, sender := rt.CPU.X[2], rt.CPU.X[3]
		if id := rt.GoString(rt.CallObjC(segue, "identifier")); id != "open" || rt.CallObjC(segue, "sourceViewController") != self {
			t.Errorf("segue %q from the wrong source", id)
		}
		prepared = append(prepared, rt.CallObjC(segue, "destinationViewController"), sender)
	})
	text := func(vc uint64) string { return e.getView(rt.CallObjC(vc, "view")).Text }

	sb := rt.CallObjC(rt.Classes["UIStoryboard"].Addr, "storyboardWithName:bundle:", rt.MakeNSString("Main"), 0)
	nav := rt.CallObjC(sb, "instantiateInitialViewController")
	if !e.isNavigationController(nav) || len(e.getVC(nav).Children) != 1 {
		t.Fatalf("initial controller = %v", rt.GetObjectClass(nav))
	}
	home := e.getVC(nav).Children[0]
	if rt.GetObjectClass(home).Name != "HomeController" || rt.CallObjC(home, "storyboard") != sb || rt.CallObjC(home, "isViewLoaded") != 0 {
		t.Fatal("home controller has the wrong class, no storyboard, or loaded its view early")
	}
	if name := rt.GoString(rt.CallObjC(home, "nibName")); name != "home-view" {
		t.Errorf("nibName = %q", name)
	}
	rt.CallObjC(window, "setRootViewController:", nav)
	if got := text(home); got != "Home screen" {
		t.Errorf("home shows %q", got)
	}

	rt.CallObjC(home, "performSegueWithIdentifier:sender:", rt.MakeNSString("open"), 77)
	stack := e.getVC(nav).Children
	if len(stack) != 2 || len(prepared) != 2 || prepared[0] != stack[1] || prepared[1] != 77 {
		t.Fatalf("show segue: stack %#x, prepared %#x", stack, prepared)
	}
	if got := text(stack[1]); got != "Detail screen" {
		t.Errorf("detail shows %q", got)
	}
	rt.CallObjC(nav, "popViewControllerAnimated:", 0)

	// The control in the scene sends perform: to the segue template.
	rt.CallObjC(e.getVC(home).segues[0], "perform:", 88)
	if len(prepared) != 4 || prepared[3] != 88 || prepared[2] == prepared[0] {
		t.Errorf("a control's segue must open a new controller: %#x", prepared)
	}

	detail := rt.CallObjC(sb, "instantiateViewControllerWithIdentifier:", rt.MakeNSString("detail"))
	if rt.GoString(rt.CallObjC(detail, "title")) != "Detail" {
		t.Error("controller lost its title")
	}
	if rt.CallObjC(sb, "instantiateViewControllerWithIdentifier:", rt.MakeNSString("missing")) != 0 ||
		rt.CallObjC(rt.Classes["UIStoryboard"].Addr, "storyboardWithName:bundle:", rt.MakeNSString("../Main"), 0) != 0 {
		t.Error("a missing controller or storyboard returned an object")
	}
}

func TestMainStoryboardOpensBeforeTheSceneDelegate(t *testing.T) {
	info := map[string]any{"UIApplicationSceneManifest": map[string]any{"UISceneConfigurations": map[string]any{
		"UIWindowSceneSessionRoleApplication": []any{map[string]any{"UISceneStoryboardFile": "Main"}}}}}
	if got := sceneStoryboard(info); got != "Main" {
		t.Fatalf("scene storyboard = %q", got)
	}
	if got := sceneStoryboard(map[string]any{"UIApplicationSceneManifest": "bad"}); got != "" {
		t.Fatalf("malformed manifest gave %q", got)
	}
	e, _, _, _ := layoutScene()
	writeStoryboard(e)
	rt := e.RT
	rt.RegisterHostClass("SceneDelegate", "NSObject")
	delegate := rt.AllocHostObj("SceneDelegate", nil)
	var given uint64
	rt.AddMethod("SceneDelegate", "setWindow:", func(rt *objc.Runtime, _ uint64, _ string) { given = rt.CPU.X[2] })
	if window := e.openMainStoryboard("Main", delegate); window == 0 || given != window || !e.isNavigationController(e.RootVC) {
		t.Fatalf("window %#x, delegate got %#x", window, given)
	}
	if e.openMainStoryboard("Missing", delegate) != 0 {
		t.Fatal("a missing storyboard opened a window")
	}
}
