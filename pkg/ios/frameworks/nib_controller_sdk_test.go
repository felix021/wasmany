package frameworks

import (
	"os"
	"testing"
)

func TestSDKNibControllerFirstScreen(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_NIB_CONTROLLER_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_NIB_CONTROLLER_IPA to the IPA built by mobile/tests/nib-controller/ios/build.sh")
	}
	ipa, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, ipa, nil)
	screen := e.ExportUI().Root
	if screen == nil {
		t.Fatal("nib-backed controller did not open a window")
	}
	if status, _ := findTaskNode(screen, "UILabel", "Nib controller appeared"); status == nil {
		t.Fatal("nib-backed controller did not load its outlets before appearing")
	}
	view := e.RT.CallObjC(e.RootVC, "viewIfLoaded")
	if cls := e.RT.GetObjectClass(view); cls == nil || cls.Name != "SDCActionCell" {
		t.Fatalf("controller's root view = %#x, class = %v", view, cls)
	}
	button, _ := findTaskNode(screen, "UIButton", "Check nib view")
	if button == nil || !e.TapView(button.Ptr) {
		t.Fatal("nib-backed controller did not respond to a tap")
	}
	if status, _ := findTaskNode(e.ExportUI().Root, "UILabel", "Nib view kept"); status == nil {
		t.Fatal("viewIfLoaded and loadViewIfNeeded returned different views")
	}
}

func TestNibControllerDoesNotLoadBeforeItsViewIsNeeded(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	bundle := rt.CallObjC(rt.Classes["NSBundle"].Addr, "mainBundle")
	makeController := func() uint64 {
		return rt.CallObjC(rt.AllocHostObj("UIViewController", nil), "initWithNibName:bundle:", rt.MakeNSString("Missing"), bundle)
	}
	controller := makeController()
	if rt.CallObjC(controller, "viewIfLoaded") != 0 || rt.CallObjC(controller, "isViewLoaded") != 0 {
		t.Fatal("controller loaded its view during initialization")
	}
	if got := rt.GoString(rt.CallObjC(controller, "nibName")); got != "Missing" || rt.CallObjC(controller, "nibBundle") != bundle {
		t.Fatal("controller lost the nib lookup parameters")
	}
	rt.CallObjC(controller, "loadViewIfNeeded")
	view := rt.CallObjC(controller, "viewIfLoaded")
	if !rt.IsKindOfClass(view, rt.Classes["UIView"]) || rt.CallObjC(controller, "view") != view {
		t.Fatal("missing nib did not leave a usable fallback view")
	}
}
