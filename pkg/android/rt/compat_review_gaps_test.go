package rt

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func findAndroidBuildToolsForTest(t *testing.T) (javacBin, d8Bin, androidJar string) {
	t.Helper()
	javacBin, err := exec.LookPath("javac")
	if err != nil {
		t.Skip("javac not installed")
	}
	sdk := os.Getenv("ANDROID_SDK_ROOT")
	if sdk == "" {
		sdk = os.Getenv("ANDROID_HOME")
	}
	if sdk == "" {
		if home, err := os.UserHomeDir(); err == nil {
			sdk = filepath.Join(home, "Android", "Sdk")
		}
	}
	jars, _ := filepath.Glob(filepath.Join(sdk, "platforms", "android-*", "android.jar"))
	if len(jars) == 0 {
		t.Skip("Android SDK android.jar not found")
	}
	androidJar = jars[len(jars)-1]
	if p, err := exec.LookPath("d8"); err == nil {
		d8Bin = p
	} else {
		d8s, _ := filepath.Glob(filepath.Join(sdk, "build-tools", "*", "d8"))
		if len(d8s) == 0 {
			t.Skip("Android SDK d8 not found")
		}
		d8Bin = d8s[len(d8s)-1]
	}
	return javacBin, d8Bin, androidJar
}

func compileTestJavaToDex(t *testing.T, javacBin, d8Bin, androidJar, extraCP string, sources map[string]string) ([]byte, string) {
	t.Helper()
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src")
	clsDir := filepath.Join(dir, "cls")
	dexDir := filepath.Join(dir, "dex")
	if err := os.MkdirAll(clsDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dexDir, 0700); err != nil {
		t.Fatal(err)
	}
	var files []string
	for rel, code := range sources {
		full := filepath.Join(srcDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, full)
	}
	args := []string{"-source", "8", "-target", "8", "-bootclasspath", androidJar, "-Xlint:-options"}
	if extraCP != "" {
		args = append(args, "-cp", extraCP)
	}
	args = append(args, "-d", clsDir)
	args = append(args, files...)
	if out, err := exec.Command(javacBin, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac failed: %v\n%s", err, out)
	}
	var classFiles []string
	_ = filepath.Walk(clsDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".class") {
			classFiles = append(classFiles, p)
		}
		return nil
	})
	d8Args := []string{"--lib", androidJar, "--output", dexDir}
	d8Args = append(d8Args, classFiles...)
	if out, err := exec.Command(d8Bin, d8Args...).CombinedOutput(); err != nil {
		t.Fatalf("d8 failed: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dexDir, "classes.dex"))
	if err != nil {
		t.Fatal(err)
	}
	return raw, clsDir
}

func TestSDKSiblingClassLoadersSameClassName(t *testing.T) {
	javacBin, d8Bin, androidJar := findAndroidBuildToolsForTest(t)

	hostDex, hostClsDir := compileTestJavaToDex(t, javacBin, d8Bin, androidJar, "", map[string]string{
		"org/example/isolated/Contract.java": `package org.example.isolated;
public interface Contract {
    String eval() throws Exception;
}`,
		"org/example/isolated/Shadowed.java": `package org.example.isolated;
public final class Shadowed {
    public static String tag() { return "app"; }
}`,
		"org/example/isolated/Driver.java": `package org.example.isolated;
import dalvik.system.DexClassLoader;
import dalvik.system.InMemoryDexClassLoader;
import java.nio.ByteBuffer;

public final class Driver {
    public static String run(byte[] raw1, byte[] raw2) throws Exception {
        ClassLoader app = Driver.class.getClassLoader();
        DexClassLoader file1 = new DexClassLoader("/plugins/v1.dex", null, null, app);
        DexClassLoader file2 = new DexClassLoader("/plugins/v2.dex", null, null, app);

        Class<?> c1 = Class.forName("org.example.isolated.Plugin", true, file1);
        Class<?> c2 = Class.forName("org.example.isolated.Plugin", true, file2);
        if (c1 == c2 || c1.getClassLoader() != file1 || c2.getClassLoader() != file2) {
            return "bad-loader";
        }
        Contract p1 = (Contract) c1.getConstructor().newInstance();
        Contract p2 = (Contract) c2.getConstructor().newInstance();
        if (c1.isInstance(p2) || c2.isInstance(p1)) {
            return "cross-instance";
        }
        try {
            c1.cast(p2);
            return "cast-succeeded";
        } catch (ClassCastException expected) {}

        String r1 = p1.eval();
        String r2 = p2.eval();
        int s1 = c1.getField("COUNTER").getInt(null);
        int s2 = c2.getField("COUNTER").getInt(null);

        // Also verify sibling InMemoryDexClassLoader instances and boot-parent shadowing.
        InMemoryDexClassLoader mem1 = new InMemoryDexClassLoader(ByteBuffer.wrap(raw1), app);
        InMemoryDexClassLoader mem2 = new InMemoryDexClassLoader(ByteBuffer.wrap(raw2), app);
        Contract m1 = (Contract) mem1.loadClass("org.example.isolated.Plugin").newInstance();
        Contract m2 = (Contract) mem2.loadClass("org.example.isolated.Plugin").newInstance();

        // Boot-parent (parent == null) must isolate Shadowed from app's Shadowed.
        DexClassLoader bootIsolated = new DexClassLoader("/plugins/v1.dex", null, null, null);
        Class<?> bootShadow = bootIsolated.loadClass("org.example.isolated.Shadowed");
        String shadowTag = (String) bootShadow.getMethod("tag").invoke(null);

        return r1 + "|" + r2 + "|" + s1 + ":" + s2 + "|" + m1.eval() + "|" + m2.eval() + "|" + Shadowed.tag() + "->" + shadowTag;
    }
}`,
	})

	makePluginVariant := func(ver string, base int) []byte {
		dexBytes, _ := compileTestJavaToDex(t, javacBin, d8Bin, androidJar, hostClsDir, map[string]string{
			"org/example/isolated/Helper.java": `package org.example.isolated;
public final class Helper {
    public static String label() { return "` + ver + `"; }
}`,
			"org/example/isolated/Shadowed.java": `package org.example.isolated;
public final class Shadowed {
    public static String tag() { return "isolated-` + ver + `"; }
}`,
			"org/example/isolated/Plugin.java": `package org.example.isolated;
public final class Plugin implements Contract {
    public static int COUNTER = ` + itoaTest(base) + `;
    @Override
    public String eval() throws Exception {
        COUNTER++;
        // Exercise 1-arg @CallerSensitive Class.forName inside isolated plugin!
        Class<?> h = Class.forName("org.example.isolated.Helper");
        if (h.getClassLoader() != Plugin.class.getClassLoader()) {
            throw new IllegalStateException("wrong caller loader");
        }
        String lbl = (String) h.getMethod("label").invoke(null);
        return lbl + ":" + COUNTER;
    }
}`,
		})
		return dexBytes
	}

	v1Dex := makePluginVariant("v1", 100)
	v2Dex := makePluginVariant("v2", 200)

	v := vm.New()
	defer v.Close()
	env := NewEnv(v, NewVFS(""))
	env.VFS.MountReadOnly("/plugins/v1.dex", v1Dex)
	env.VFS.MountReadOnly("/plugins/v2.dex", v2Dex)
	if env.LoadDynamicDexBytes("host.dex", hostDex) == 0 {
		t.Fatal("failed to load host.dex")
	}

	res, exc := v.CallStatic("Lorg/example/isolated/Driver;", "run", "([B[B)Ljava/lang/String;",
		vm.RefVal(v.NewByteArray(v1Dex)), vm.RefVal(v.NewByteArray(v2Dex)))
	if exc != nil {
		t.Fatalf("Driver.run threw: %s", v.FormatException(exc))
	}
	got := v.GoString(res.Ref)
	const want = "v1:101|v2:201|101:201|v1:101|v2:201|app->isolated-v1"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func itoaTest(n int) string {
	if n == 100 {
		return "100"
	}
	return "200"
}

func TestRelativeLayoutHorizontalRTLBaselineAndCycles(t *testing.T) {
	e := rowLayout()
	v := e.VM

	makeBox := func(id uint32, w, h int32) (*ViewNode, *vm.Object) {
		obj := v.NewObject("Landroid/view/View;")
		n := e.getViewNode(obj)
		n.ResID = id
		lp := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
		lp.SetField("width", vm.IntVal(w))
		lp.SetField("height", vm.IntVal(h))
		return n, lp
	}

	// 1. Horizontal start/end + stretch middle view in LTR vs RTL.
	root := e.getViewNode(v.NewObject("Landroid/widget/RelativeLayout;"))
	startView, startLP := makeBox(10, 60, 40)
	v.CallVirtual(startLP, "addRule", "(I)V", vm.IntVal(alignParentStart))
	setRelativeMargin(startLP, true, vm.IntVal(10))

	endView, endLP := makeBox(20, 80, 40)
	v.CallVirtual(endLP, "addRule", "(I)V", vm.IntVal(alignParentEnd))
	setRelativeMargin(endLP, false, vm.IntVal(15))

	midView, midLP := makeBox(30, -2, 40)
	v.CallVirtual(midLP, "addRule", "(II)V", vm.IntVal(endOf), vm.IntVal(10))
	v.CallVirtual(midLP, "addRule", "(II)V", vm.IntVal(startOf), vm.IntVal(20))

	// Add middle BEFORE its anchors to verify forward-reference topological resolution.
	addChildNode(e, root.Obj, midView.Obj, -1, midLP)
	addChildNode(e, root.Obj, startView.Obj, -1, startLP)
	addChildNode(e, root.Obj, endView.Obj, -1, endLP)

	e.layoutNode(root, 0, 0, 400, 100, 0)
	// LTR: start=[10, 70], end=[305, 385], mid=[70, 305]
	if got := [2]int32{startView.Obj.GetField("_l").Int(), startView.Obj.GetField("_r").Int()}; got != [2]int32{10, 70} {
		t.Fatalf("LTR start bounds = %v, want [10 70]", got)
	}
	if got := [2]int32{endView.Obj.GetField("_l").Int(), endView.Obj.GetField("_r").Int()}; got != [2]int32{305, 385} {
		t.Fatalf("LTR end bounds = %v, want [305 385]", got)
	}
	if got := [2]int32{midView.Obj.GetField("_l").Int(), midView.Obj.GetField("_r").Int()}; got != [2]int32{70, 305} {
		t.Fatalf("LTR mid bounds = %v, want [70 305]", got)
	}

	// Switch to RTL (direction = 1) -> start=[330, 390], end=[15, 95], mid=[95, 330].
	v.CallVirtual(root.Obj, "setLayoutDirection", "(I)V", vm.IntVal(1))
	e.layoutNode(root, 0, 0, 400, 100, 0)
	if got := [2]int32{startView.Obj.GetField("_l").Int(), startView.Obj.GetField("_r").Int()}; got != [2]int32{330, 390} {
		t.Fatalf("RTL start bounds = %v, want [330 390]", got)
	}
	if got := [2]int32{endView.Obj.GetField("_l").Int(), endView.Obj.GetField("_r").Int()}; got != [2]int32{15, 95} {
		t.Fatalf("RTL end bounds = %v, want [15 95]", got)
	}
	if got := [2]int32{midView.Obj.GetField("_l").Int(), midView.Obj.GetField("_r").Int()}; got != [2]int32{95, 330} {
		t.Fatalf("RTL mid bounds = %v, want [95 330]", got)
	}

	// 2. Baseline alignment & cycle resilience.
	baseRoot := e.getViewNode(v.NewObject("Landroid/widget/RelativeLayout;"))
	titleObj := v.NewObject("Landroid/widget/TextView;")
	title := e.getViewNode(titleObj)
	title.Tag, title.ResID, title.Text, title.TextSizeSp = "TextView", 1, "Heading", 28
	titleLP := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
	titleLP.SetField("width", vm.IntVal(160))
	titleLP.SetField("height", vm.IntVal(100))
	titleLP.SetField("topMargin", vm.IntVal(20))

	subObj := v.NewObject("Landroid/widget/TextView;")
	sub := e.getViewNode(subObj)
	sub.Tag, sub.ResID, sub.Text, sub.TextSizeSp = "TextView", 2, "Caption", 12
	subLP := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
	subLP.SetField("width", vm.IntVal(120))
	subLP.SetField("height", vm.IntVal(50))
	v.CallVirtual(subLP, "addRule", "(II)V", vm.IntVal(rightOf), vm.IntVal(1))
	v.CallVirtual(subLP, "addRule", "(II)V", vm.IntVal(alignBaseline), vm.IntVal(1))
	// Introduce a deliberate horizontal cycle edge on title -> sub and remove it via removeRule / keep cycle test.
	cycA, cycALP := makeBox(3, 40, 30)
	cycB, cycBLP := makeBox(4, 40, 30)
	v.CallVirtual(cycALP, "addRule", "(II)V", vm.IntVal(leftOf), vm.IntVal(4))
	v.CallVirtual(cycBLP, "addRule", "(II)V", vm.IntVal(leftOf), vm.IntVal(3))

	addChildNode(e, baseRoot.Obj, subObj, -1, subLP)
	addChildNode(e, baseRoot.Obj, titleObj, -1, titleLP)
	addChildNode(e, baseRoot.Obj, cycA.Obj, -1, cycALP)
	addChildNode(e, baseRoot.Obj, cycB.Obj, -1, cycBLP)

	e.layoutNode(baseRoot, 0, 0, 400, 200, 0)
	b1, _ := v.CallVirtual(titleObj, "getBaseline", "()I")
	b2, _ := v.CallVirtual(subObj, "getBaseline", "()I")
	y1 := titleObj.GetField("_t").Int()
	y2 := subObj.GetField("_t").Int()
	if y1+b1.Int() != y2+b2.Int() || y2 <= y1 {
		t.Fatalf("baseline mismatch: title y=%d base=%d, sub y=%d base=%d", y1, b1.Int(), y2, b2.Int())
	}

	// 3. XML attribute inflation for horizontal RelativeLayout rules.
	xmlChild, _ := makeBox(5, 50, 30)
	e.xmlLayoutParams(baseRoot, xmlChild, map[string]dex.XMLAttr{
		"layout_alignParentEnd": {Data: 0xffffffff},
		"layout_below":          {Data: 1},
	})
	inflatedLP := xmlChild.Obj.GetField("_lp").Ref
	if rEnd, _ := v.CallVirtual(inflatedLP, "getRule", "(I)I", vm.IntVal(alignParentEnd)); rEnd.Int() == 0 {
		t.Fatal("XML layout_alignParentEnd was not inflated into RelativeLayout$LayoutParams")
	}
	v.CallVirtual(inflatedLP, "removeRule", "(I)V", vm.IntVal(alignParentEnd))
	if rEnd, _ := v.CallVirtual(inflatedLP, "getRule", "(I)I", vm.IntVal(alignParentEnd)); rEnd.Int() != 0 {
		t.Fatal("removeRule did not clear layout_alignParentEnd")
	}
}

func TestWebDocumentMetaCharsetPrescan(t *testing.T) {
	// "中文" in GBK is 0xD6, 0xD0, 0xCE, 0xC4.
	gbkTitle := []byte{0xD6, 0xD0, 0xCE, 0xC4}
	htmlCharset := append([]byte("<html><head><!-- <meta charset=\"iso-8859-1\"> --><meta charset=\"gbk\"><title>"), gbkTitle...)
	htmlCharset = append(htmlCharset, []byte("</title></head></html>")...)
	if got := webDocument(htmlCharset, "text/html"); !strings.Contains(got, "<title>中文</title>") {
		t.Fatalf("meta charset=gbk failed: %q", got)
	}

	htmlPragma := append([]byte("<html><head><META content='text/html; charset=GB2312' http-equiv='Content-Type'><p>"), gbkTitle...)
	htmlPragma = append(htmlPragma, []byte("</p></head></html>")...)
	if got := webDocument(htmlPragma, ""); !strings.Contains(got, "<p>中文</p>") {
		t.Fatalf("http-equiv charset=GB2312 failed: %q", got)
	}

	// Explicit Content-Type charset overrides <meta>.
	utf8HTML := []byte("<html><head><meta charset=\"gbk\"></head><body>中文</body></html>")
	if got := webDocument(utf8HTML, "text/html; charset=utf-8"); !strings.Contains(got, "<body>中文</body>") {
		t.Fatalf("Content-Type header did not override meta: %q", got)
	}

	// Prescan limit is 1024 bytes.
	beyond := append([]byte("<html><head>"+strings.Repeat(" ", 1040)+"<meta charset=\"gbk\">"), gbkTitle...)
	if got := webDocument(beyond, "text/html"); strings.Contains(got, "中文") {
		t.Fatalf("prescan read past 1024 bytes: %q", got)
	}
}

func TestTreeSetRangeViews(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	set := v.NewObject(treeSetClass)
	if _, exc := v.CallVirtual(set, "<init>", "()V"); exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	for _, s := range []string{"a", "b", "c", "d", "e", "f"} {
		if _, exc := v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", str(s)); exc != nil {
			t.Fatal(v.FormatException(exc))
		}
	}

	// subSet("b", true, "e", false) -> ["b", "c", "d"]
	subRes, exc := v.CallVirtual(set, "subSet", "(Ljava/lang/Object;ZLjava/lang/Object;Z)Ljava/util/NavigableSet;",
		str("b"), vm.BoolVal(true), str("e"), vm.BoolVal(false))
	if exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	sub := subRes.Ref

	collect := func(target *vm.Object) []string {
		arr, exc := v.CallVirtual(target, "toArray", "()[Ljava/lang/Object;")
		if exc != nil {
			t.Fatal(v.FormatException(exc))
		}
		out := make([]string, arr.Ref.Len())
		for i, r := range arr.Ref.Refs() {
			out[i] = v.GoString(r)
		}
		return out
	}

	if got := collect(sub); !reflect.DeepEqual(got, []string{"b", "c", "d"}) {
		t.Fatalf("subSet = %v, want [b c d]", got)
	}
	if hi, _ := v.CallVirtual(sub, "higher", "(Ljava/lang/Object;)Ljava/lang/Object;", str("d")); hi.Ref != nil {
		t.Fatalf("subSet.higher(d) leaked outside upper bound: %v", v.GoString(hi.Ref))
	}
	if lo, _ := v.CallVirtual(sub, "lower", "(Ljava/lang/Object;)Ljava/lang/Object;", str("b")); lo.Ref != nil {
		t.Fatalf("subSet.lower(b) leaked outside lower bound: %v", v.GoString(lo.Ref))
	}

	// Out-of-range add must throw IllegalArgumentException.
	if _, exc := v.CallVirtual(sub, "add", "(Ljava/lang/Object;)Z", str("z")); exc == nil || exc.Class.Descriptor != "Ljava/lang/IllegalArgumentException;" {
		t.Fatalf("out-of-range add exc = %v", exc)
	}
	// Out-of-range nested subSet must throw IllegalArgumentException.
	if _, exc := v.CallVirtual(sub, "tailSet", "(Ljava/lang/Object;Z)Ljava/util/NavigableSet;", str("a"), vm.BoolVal(true)); exc == nil || exc.Class.Descriptor != "Ljava/lang/IllegalArgumentException;" {
		t.Fatalf("out-of-range nested tailSet exc = %v", exc)
	}

	// descendingSet on sub-view -> ["d", "c", "b"], and headSet("c", true) on descending view -> ["d", "c"]!
	descRes, _ := v.CallVirtual(sub, "descendingSet", "()Ljava/util/NavigableSet;")
	if got := collect(descRes.Ref); !reflect.DeepEqual(got, []string{"d", "c", "b"}) {
		t.Fatalf("descending subSet = %v, want [d c b]", got)
	}
	descHead, exc := v.CallVirtual(descRes.Ref, "headSet", "(Ljava/lang/Object;Z)Ljava/util/NavigableSet;", str("c"), vm.BoolVal(true))
	if exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	if got := collect(descHead.Ref); !reflect.DeepEqual(got, []string{"d", "c"}) {
		t.Fatalf("descending headSet = %v, want [d c]", got)
	}

	// clear() on sub-view removes ONLY ["b", "c", "d"], leaving ["a", "e", "f"] in backing set!
	if _, exc := v.CallVirtual(sub, "clear", "()V"); exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	if got := collect(set); !reflect.DeepEqual(got, []string{"a", "e", "f"}) {
		t.Fatalf("backing set after subSet.clear() = %v, want [a e f]", got)
	}
}

func TestSharedPreferencesXMLCustomSetAndListeners(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	xmlPayload := `<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
<map>
    <string name="greeting">hello &amp; welcome</string>
    <int name="count" value="42" />
    <long name="stamp" value="9000000000" />
    <float name="ratio" value="1.5" />
    <boolean name="flag" value="true" />
    <set name="tags">
        <string>alpha</string>
        <string>beta</string>
    </set>
</map>`
	e.VFS.WriteFile(e.VFS.DataDir+"/shared_prefs/migrated.xml", []byte(xmlPayload))

	spRes, exc := v.CallVirtual(e.BaseCtx, "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;",
		vm.RefVal(v.NewString("migrated")), vm.IntVal(0))
	if exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	sp := spRes.Ref

	g, _ := v.CallVirtual(sp, "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", vm.RefVal(v.NewString("greeting")), vm.NullVal())
	cnt, _ := v.CallVirtual(sp, "getInt", "(Ljava/lang/String;I)I", vm.RefVal(v.NewString("count")), vm.IntVal(0))
	st, _ := v.CallVirtual(sp, "getLong", "(Ljava/lang/String;J)J", vm.RefVal(v.NewString("stamp")), vm.LongVal(0))
	fl, _ := v.CallVirtual(sp, "getBoolean", "(Ljava/lang/String;Z)Z", vm.RefVal(v.NewString("flag")), vm.BoolVal(false))
	if v.GoString(g.Ref) != "hello & welcome" || cnt.Int() != 42 || st.Long() != 9000000000 || !fl.Bool() {
		t.Fatalf("XML import mismatch: greeting=%q count=%d stamp=%d flag=%v", v.GoString(g.Ref), cnt.Int(), st.Long(), fl.Bool())
	}

	// Register a listener and write a TreeSet (non-javaList custom Set) via putStringSet.
	const listenerCls = "Ltest/PrefListener;"
	v.RegisterHostClass(listenerCls, "Ljava/lang/Object;", "Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;")
	var events []string
	v.RegisterNative(listenerCls, "onSharedPreferenceChanged", "(Landroid/content/SharedPreferences;Ljava/lang/String;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != sp {
			t.Error("listener received different SharedPreferences instance")
		}
		if args[1].Ref == nil {
			events = append(events, "<clear>")
		} else {
			events = append(events, v.GoString(args[1].Ref))
		}
		return vm.NullVal(), nil
	})
	listener := v.NewObject(listenerCls)
	v.CallVirtual(sp, "registerOnSharedPreferenceChangeListener", "(Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;)V", vm.RefVal(listener))

	customSet := v.NewObject(treeSetClass)
	v.CallVirtual(customSet, "<init>", "()V")
	v.CallVirtual(customSet, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("z")))
	v.CallVirtual(customSet, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("a")))

	edRes, _ := v.CallVirtual(sp, "edit", "()Landroid/content/SharedPreferences$Editor;")
	ed := edRes.Ref
	// Unchanged write to "count"=42 must NOT fire listener; "custom" and remove("flag") MUST fire.
	v.CallVirtual(ed, "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", vm.RefVal(v.NewString("count")), vm.IntVal(42))
	v.CallVirtual(ed, "putStringSet", "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;", vm.RefVal(v.NewString("custom")), vm.RefVal(customSet))
	v.CallVirtual(ed, "remove", "(Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", vm.RefVal(v.NewString("flag")))
	v.CallVirtual(ed, "apply", "()V")

	if !reflect.DeepEqual(events, []string{"custom", "flag"}) {
		t.Fatalf("listener events = %v, want [custom flag]", events)
	}
	readBack, _ := v.CallVirtual(sp, "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", vm.RefVal(v.NewString("custom")), vm.NullVal())
	items := e.ReadJavaList(readBack.Ref)
	if len(items) != 2 || v.GoString(items[0]) != "a" || v.GoString(items[1]) != "z" {
		t.Fatalf("custom Set round-trip failed: %v", items)
	}

	// Unregister stops notifications.
	v.CallVirtual(sp, "unregisterOnSharedPreferenceChangeListener", "(Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;)V", vm.RefVal(listener))
	edRes2, _ := v.CallVirtual(sp, "edit", "()Landroid/content/SharedPreferences$Editor;")
	v.CallVirtual(edRes2.Ref, "clear", "()Landroid/content/SharedPreferences$Editor;")
	v.CallVirtual(edRes2.Ref, "commit", "()Z")
	if len(events) != 2 {
		t.Fatalf("unregistered listener still notified: %v", events)
	}
}
