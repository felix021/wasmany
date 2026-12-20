package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestNativeRegistrationPreservesFrameworkBehavior(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	call := func(o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		result, exc := v.CallVirtual(o, name, desc, args...)
		if exc != nil {
			t.Fatalf("%s: %s", name, v.FormatException(exc))
		}
		return result
	}
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	t.Run("dialog resources and text", func(t *testing.T) {
		const builder = "Landroid/app/AlertDialog$Builder;"
		const resourceButton = "(ILandroid/content/DialogInterface$OnClickListener;)" + builder
		b := v.NewObject(builder)
		call(b, "<init>", "(Landroid/content/Context;)V", vm.RefVal(v.NewObject("Landroid/app/Activity;")))
		call(b, "setTitle", "(I)"+builder, vm.IntVal(0x0104000a))
		call(b, "setMessage", "(I)"+builder, vm.IntVal(0x01040000))
		call(b, "setPositiveButton", resourceButton, vm.IntVal(0x0104000a), vm.NullVal())
		call(b, "setNegativeButton", resourceButton, vm.IntVal(0x01040000), vm.NullVal())
		call(b, "setNeutralButton", resourceButton, vm.IntVal(0x0104000a), vm.NullVal())
		call(b, "setNeutralButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)"+builder, str("Later"), vm.NullVal())
		call(b, "show", "()Landroid/app/AlertDialog;")
		dialog := e.ActiveDialog
		if dialog == nil || dialog.Title != "OK" || dialog.Message != "Cancel" || len(dialog.Actions) != 4 {
			t.Fatalf("wrong dialog metadata: %+v", dialog)
		}
		for i, label := range []string{"OK", "Cancel", "OK", "Later"} {
			if dialog.Actions[i].Label != label {
				t.Fatalf("button %d label=%q want=%q", i, dialog.Actions[i].Label, label)
			}
		}
	})
	t.Run("URI builder keeps its base", func(t *testing.T) {
		const uri = "Landroid/net/Uri;"
		const builder = "Landroid/net/Uri$Builder;"
		base, exc := v.CallStatic(uri, "parse", "(Ljava/lang/String;)"+uri, str("content://example.provider/items/a%2Fb?mode=recent#top"))
		if exc != nil {
			t.Fatal(v.FormatException(exc))
		}
		b := call(base.Ref, "buildUpon", "()"+builder).Ref
		call(b, "appendPath", "(Ljava/lang/String;)"+builder, str("chapter/2"))
		call(b, "appendEncodedPath", "(Ljava/lang/String;)"+builder, str("last%20page"))
		call(b, "appendQueryParameter", "(Ljava/lang/String;Ljava/lang/String;)"+builder, str("page"), str("2"))
		u := call(b, "build", "()"+uri).Ref
		if got := v.GoString(call(u, "toString", "()Ljava/lang/String;").Ref); got != "content://example.provider/items/a%2Fb/chapter%2F2/last%20page?mode=recent&page=2#top" {
			t.Fatalf("rebuilt URI: %q", got)
		}
	})
	t.Run("system class loader", func(t *testing.T) {
		const loader = "Ljava/lang/ClassLoader;"
		value, exc := v.CallStatic(loader, "getSystemClassLoader", "()"+loader)
		if exc != nil || value.Ref == nil || value.Ref.Class.Descriptor != "Ldalvik/system/PathClassLoader;" {
			t.Fatalf("unexpected system loader: %v %v", value, exc)
		}
		paths := value.Ref.GetField("pathList").Ref
		if paths == nil || paths.GetField("dexElements").Ref == nil || paths.GetField("dexElements").Ref.Len() == 0 {
			t.Fatal("system loader lost its DEX path")
		}
	})
	t.Run("role system service", func(t *testing.T) {
		ctx := v.NewObject("Landroid/app/Activity;")
		service := call(ctx, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", str("role")).Ref
		if service == nil || service.Class.Descriptor != roleManagerClass {
			t.Fatalf("unexpected role service: %v", service)
		}
		if !call(service, "isRoleAvailable", "(Ljava/lang/String;)Z", str("android.app.role.SMS")).Bool() {
			t.Fatal("role service did not expose a supported role")
		}
	})
}
