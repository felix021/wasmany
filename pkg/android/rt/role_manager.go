package rt

import (
	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	roleManagerClass  = "Landroid/app/role/RoleManager;"
	smsRole           = "android.app.role.SMS"
	requestRole       = "android.app.role.action.REQUEST_ROLE"
	roleNameExtra     = "android.app.role.extra.ROLE_NAME"
	blockedNumbersURI = "content://com.android.blockednumber/blocked"
)

func qualifiesForSMSRole(root *dex.XMLNode) bool {
	var sendTo, respond, sms, mms bool
	for _, application := range root.Children {
		if application.Tag != "application" {
			continue
		}
		for _, component := range application.Children {
			enabled, exported := component.Attrs["enabled"], component.Attrs["exported"]
			if enabled.DataType == 0x12 && enabled.Data == 0 || exported.DataType == 0x12 && exported.Data == 0 {
				continue
			}
			permission := component.Attrs["permission"].RawValue
			for _, filter := range component.Children {
				if filter.Tag != "intent-filter" {
					continue
				}
				var actions []string
				var smsto, mmsType bool
				for _, child := range filter.Children {
					switch child.Tag {
					case "action":
						actions = append(actions, child.Attrs["name"].RawValue)
					case "data":
						smsto = smsto || child.Attrs["scheme"].RawValue == "smsto"
						mmsType = mmsType || child.Attrs["mimeType"].RawValue == "application/vnd.wap.mms-message"
					}
				}
				for _, action := range actions {
					switch action {
					case "android.intent.action.SENDTO":
						sendTo = sendTo || (component.Tag == "activity" || component.Tag == "activity-alias") && smsto
					case "android.intent.action.RESPOND_VIA_MESSAGE":
						respond = respond || component.Tag == "service" && permission == "android.permission.SEND_RESPOND_VIA_MESSAGE" && smsto
					case "android.provider.Telephony.SMS_DELIVER":
						sms = sms || component.Tag == "receiver" && permission == "android.permission.BROADCAST_SMS"
					case "android.provider.Telephony.WAP_PUSH_DELIVER":
						mms = mms || component.Tag == "receiver" && permission == "android.permission.BROADCAST_WAP_PUSH" && mmsType
					}
				}
			}
		}
	}
	return sendTo && respond && sms && mms
}

func (e *Env) registerRoleManager() {
	v := e.VM
	v.RegisterHostClass(roleManagerClass, "Ljava/lang/Object;")
	v.RegisterStaticField(roleManagerClass, "ROLE_SMS", "Ljava/lang/String;", vm.RefVal(v.NewString(smsRole)))
	v.RegisterNative(roleManagerClass, "isRoleAvailable", "(Ljava/lang/String;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(v.GoString(args[0].Ref) == smsRole), nil
	})
	v.RegisterNative(roleManagerClass, "isRoleHeld", "(Ljava/lang/String;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(v.GoString(args[0].Ref) == smsRole && e.smsRoleHeld), nil
	})
	v.RegisterNative(roleManagerClass, "createRequestRoleIntent", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/Intent;", &intentData{
			action: requestRole, extras: map[string]vm.Val{roleNameExtra: args[0]},
		})), nil
	})
	v.RegisterNative("Landroid/provider/Telephony$Sms;", "getDefaultSmsPackage", "(Landroid/content/Context;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if e.smsRoleHeld {
			return vm.RefVal(v.NewString(e.PkgName)), nil
		}
		return vm.NullVal(), nil
	})
}

func (e *Env) requestSMSRole(activity *vm.Object, request vm.Val, role string) {
	if activity != e.TopAct || activity.GetField("_finishing").Bool() {
		return
	}
	deliver := func(result int32) {
		if e.TopAct == activity && !activity.GetField("_finishing").Bool() {
			e.activityLifecycle(activity, "onActivityResult", "(IILandroid/content/Intent;)V", request, vm.IntVal(result), vm.NullVal())
		}
	}
	if role != smsRole || !e.smsRoleEligible {
		e.VM.PostMain(0, func() { deliver(0) })
		return
	}
	if e.smsRoleHeld {
		e.VM.PostMain(0, func() { deliver(-1) })
		return
	}
	e.showDialog(&DialogState{
		Title:   "Default SMS app",
		Message: "Allow " + e.PkgName + " to handle SMS inside this WasmAny instance?",
		Actions: []DialogAction{{Label: "Don't allow", Which: 0}, {Label: "Allow", Which: -1}},
		onAction: func(which int32) {
			if e.TopAct == activity && !activity.GetField("_finishing").Bool() && which == -1 {
				e.smsRoleHeld = true
				deliver(-1)
			} else {
				deliver(0)
			}
		},
	})
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}
