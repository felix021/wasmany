package rt

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestSMSRoleChecksEveryIntentFilterAction(t *testing.T) {
	node := func(tag string, attrs map[string]string, children ...*dex.XMLNode) *dex.XMLNode {
		n := &dex.XMLNode{Tag: tag, Attrs: make(map[string]dex.XMLAttr), Children: children}
		for key, value := range attrs {
			n.Attrs[key] = dex.XMLAttr{RawValue: value}
		}
		return n
	}
	action := func(name string) *dex.XMLNode { return node("action", map[string]string{"name": name}) }
	scheme := node("data", map[string]string{"scheme": "smsto"})
	send := node("activity", nil, node("intent-filter", nil,
		action("android.intent.action.SENDTO"), action("android.intent.action.VIEW"), scheme))
	respond := node("service", map[string]string{"permission": "android.permission.SEND_RESPOND_VIA_MESSAGE"},
		node("intent-filter", nil, action("android.intent.action.RESPOND_VIA_MESSAGE"), scheme))
	sms := node("receiver", map[string]string{"permission": "android.permission.BROADCAST_SMS"},
		node("intent-filter", nil, action("android.provider.Telephony.SMS_DELIVER")))
	mms := node("receiver", map[string]string{"permission": "android.permission.BROADCAST_WAP_PUSH"},
		node("intent-filter", nil, action("android.provider.Telephony.WAP_PUSH_DELIVER"),
			node("data", map[string]string{"mimeType": "application/vnd.wap.mms-message"})))
	manifest := node("manifest", nil, node("application", nil, send, respond, sms, mms))
	if !qualifiesForSMSRole(manifest) {
		t.Fatal("handler failed eligibility when SENDTO was followed by VIEW")
	}
	send.Attrs["exported"] = dex.XMLAttr{DataType: 0x12}
	if qualifiesForSMSRole(manifest) {
		t.Fatal("handler qualified with a private SENDTO Activity")
	}
}

func TestSMSRoleNeedsUserConsent(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const screen = "Ltest/RoleScreen;"
	v.RegisterHostClass(screen, "Landroid/app/Activity;")
	var results []int32
	v.RegisterNative(screen, "onActivityResult", "(IILandroid/content/Intent;)V", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() != 73 || args[2].Ref != nil {
			t.Fatal("incorrect role result payload")
		}
		results = append(results, args[1].Int())
		return vm.NullVal(), nil
	})
	e.TopAct = v.NewObject(screen)
	manager := v.NewObject(roleManagerClass)
	name := vm.RefVal(v.NewString(smsRole))
	held := func() bool {
		value, _ := v.CallVirtual(manager, "isRoleHeld", "(Ljava/lang/String;)Z", name)
		return value.Bool()
	}
	available, _ := v.CallVirtual(manager, "isRoleAvailable", "(Ljava/lang/String;)Z", name)
	if !available.Bool() || held() {
		t.Fatal("role availability must not confer ownership")
	}
	request, _ := v.CallVirtual(manager, "createRequestRoleIntent", "(Ljava/lang/String;)Landroid/content/Intent;", name)
	launch := func() {
		t.Helper()
		_, ex := v.CallVirtual(e.TopAct, "startActivityForResult", "(Landroid/content/Intent;I)V", request, vm.IntVal(73))
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		v.DrainQueues(2000)
	}
	resolver := v.NewObject("Landroid/content/ContentResolver;")
	uri := v.GetStaticField("Landroid/provider/BlockedNumberContract$BlockedNumbers;", "CONTENT_URI")
	const query = "(Landroid/net/Uri;[Ljava/lang/String;Ljava/lang/String;[Ljava/lang/String;Ljava/lang/String;)Landroid/database/Cursor;"
	projection := v.NewArray("[Ljava/lang/String;", 1)
	projection.Refs()[0] = v.NewString("original_number")
	queryBlocked := func() (vm.Val, *vm.Object) {
		return v.CallVirtual(resolver, "query", query, uri, vm.RefVal(projection), vm.NullVal(), vm.NullVal(), vm.NullVal())
	}
	if uri.Ref == nil {
		t.Fatal("blocked-numbers provider URI is missing")
	}
	if _, ex := queryBlocked(); ex == nil || ex.Class.Descriptor != "Ljava/lang/SecurityException;" {
		t.Fatal("blocked numbers were accessible before the SMS role was granted")
	}
	launch()
	if held() || e.ActiveDialog != nil || !slices.Equal(results, []int32{0}) {
		t.Fatal("ineligible package received a grant or chooser")
	}
	e.smsRoleEligible = true
	launch()
	if held() || e.ActiveDialog == nil || !slices.Equal(results, []int32{0}) {
		t.Fatal("eligible package must await explicit consent")
	}
	if !e.TapDialogAction(0, "") || held() || !slices.Equal(results, []int32{0, 0}) {
		t.Fatal("denying the role did not produce a canceled result")
	}
	launch()
	if !e.Back() || held() || !slices.Equal(results, []int32{0, 0, 0}) {
		t.Fatal("back from role confirmation did not cancel")
	}
	launch()
	if !e.TapDialogAction(1, "") || !held() || !slices.Equal(results, []int32{0, 0, 0, -1}) {
		t.Fatal("allowing the role did not change current ownership")
	}
	pkg, _ := v.CallStatic("Landroid/provider/Telephony$Sms;", "getDefaultSmsPackage", "(Landroid/content/Context;)Ljava/lang/String;", vm.RefVal(e.TopAct))
	if v.GoString(pkg.Ref) != e.PkgName {
		t.Fatal("default handler did not reflect the approved app")
	}
	cursor, ex := queryBlocked()
	if ex != nil {
		t.Fatal(v.FormatException(ex))
	}
	count, _ := v.CallVirtual(cursor.Ref, "getCount", "()I")
	columns, _ := v.CallVirtual(cursor.Ref, "getColumnNames", "()[Ljava/lang/String;")
	if count.Int() != 0 || columns.Ref == nil || columns.Ref.Len() != 1 || v.GoString(columns.Ref.Refs()[0]) != "original_number" {
		t.Fatal("authorized sandbox query must return an empty cursor with its requested column")
	}
	observer := v.NewObject("Landroid/database/ContentObserver;")
	if _, ex := v.CallVirtual(cursor.Ref, "registerContentObserver", "(Landroid/database/ContentObserver;)V", vm.RefVal(observer)); ex != nil {
		t.Fatal(v.FormatException(ex))
	}
	cs := cursor.Ref.Data.(*cursorState)
	if !slices.Equal(cs.observers, []*vm.Object{observer}) {
		t.Fatal("cursor did not retain the registered observer")
	}
	_, _ = v.CallVirtual(cursor.Ref, "close", "()V")
	if !cs.closed || len(cs.observers) != 0 {
		t.Fatal("closing cursor did not release its observer")
	}
}

func TestSMSRoleActualAPK(t *testing.T) {
	path := os.Getenv("WASMANY_SMS_APK")
	if path == "" {
		t.Skip("set WASMANY_SMS_APK to the offline SMS app APK")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var logs sync.Mutex
	var failures []string
	boot := func() *Env {
		t.Helper()
		e := NewEnv(vm.New(), NewVFS(t.TempDir()))
		e.VM.LogFunc = func(message string) {
			if strings.Contains(message, "[thread-exc]") {
				logs.Lock()
				failures = append(failures, message)
				logs.Unlock()
			}
		}
		if err := e.MountAPK(content); err != nil {
			t.Fatal(err)
		}
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		if e.ActiveDialog == nil || e.ActiveDialog.Title != "Default SMS app" || e.smsRoleHeld {
			t.Fatal("qualified SMS app did not await consent")
		}
		return e
	}
	e := boot()
	if !e.TapDialogAction(1, "") || !e.smsRoleHeld || e.ActiveDialog != nil {
		t.Fatal("allowing the request did not update role state")
	}
	var match func(*UINodeSnap, func(*UINodeSnap) bool) bool
	match = func(n *UINodeSnap, predicate func(*UINodeSnap) bool) bool {
		if n == nil || n.Visibility != 0 {
			return false
		}
		return predicate(n) || slices.ContainsFunc(n.Children, func(child *UINodeSnap) bool { return match(child, predicate) })
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		time.Sleep(20 * time.Millisecond)
		e.VM.DrainQueues(200)
		e.LayoutIfNeeded()
		e.VM.LockGIL()
		snap := e.ExportUI()
		e.VM.UnlockGIL()
		logs.Lock()
		errors := slices.Clone(failures)
		logs.Unlock()
		if len(errors) > 0 {
			t.Fatalf("SMS loader threw a background exception: %v", errors)
		}
		if !match(snap.Root, func(n *UINodeSnap) bool { return strings.HasPrefix(n.Text, "Loading messages") }) {
			if !match(snap.Root, func(n *UINodeSnap) bool { return n.Hint == "Search" }) || snap.Toast == "An unknown error occurred" {
				t.Fatal("SMS search did not remain available after approval")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("SMS loader did not leave the loading screen")
		}
	}
	e = boot()
	if !e.TapDialogAction(0, "") || e.smsRoleHeld {
		t.Fatal("denying the role granted it")
	}
}
