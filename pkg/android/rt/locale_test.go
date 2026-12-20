package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestLocaleConstantsDisplayLanguageAndTags(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	text := func(obj *vm.Object, getter, sig string, args ...vm.Val) string {
		t.Helper()
		got, exc := v.CallVirtual(obj, getter, sig, args...)
		if exc != nil {
			t.Fatalf("%s failed: %v", getter, exc)
		}
		return v.GoString(got.Ref)
	}
	const stringGetter = "()Ljava/lang/String;"
	for name, want := range map[string][3]string{
		"ROOT": {"und", "", ""}, "ENGLISH": {"en", "en", ""}, "US": {"en-US", "en", "US"},
		"FRANCE": {"fr-FR", "fr", "FR"}, "UK": {"en-GB", "en", "GB"},
		"CANADA_FRENCH": {"fr-CA", "fr", "CA"}, "TRADITIONAL_CHINESE": {"zh-TW", "zh", "TW"},
	} {
		obj := v.GetStaticField(localeClass, name).Ref
		got := [3]string{text(obj, "toLanguageTag", stringGetter), text(obj, "getLanguage", stringGetter), text(obj, "getCountry", stringGetter)}
		if got != want {
			t.Fatalf("Locale.%s = %v, want %v", name, got, want)
		}
	}
	if v.GetStaticField(localeClass, "PRC") != v.GetStaticField(localeClass, "CHINA") {
		t.Fatal("Chinese region aliases do not share the standard constant")
	}
	fr := v.GetStaticField(localeClass, "FRENCH")
	if got := text(fr.Ref, "getDisplayLanguage", stringGetter); got != "French" {
		t.Fatalf("default English name = %q", got)
	}
	if got := text(fr.Ref, "getDisplayLanguage", "("+localeClass+")Ljava/lang/String;", fr); got != "français" {
		t.Fatalf("French autonym = %q", got)
	}
	chinese := v.GetStaticField(localeClass, "TRADITIONAL_CHINESE")
	if got := text(fr.Ref, "getDisplayLanguage", "("+localeClass+")Ljava/lang/String;", chinese); got != "法文" {
		t.Fatalf("traditional Chinese display name = %q", got)
	}
	for input, want := range map[string][4]string{
		"ZH-hANT-tw":         {"zh-Hant-TW", "Hant", "TW", "zh_TW_#Hant"},
		"sr-latn-rs":         {"sr-Latn-RS", "Latn", "RS", "sr_RS_#Latn"},
		"es-419":             {"es-419", "", "419", "es_419"},
		"en-latn-u-nu-latn":  {"en-Latn-u-nu-latn", "Latn", "", "en__#Latn_u-nu-latn"},
		"iw-IL":              {"he-IL", "", "IL", "he_IL"},
		"x-internal":         {"x-internal", "", "", ""},
		"":                   {"und", "", "", ""},
		"en-US-invalid_long": {"en-US", "", "US", "en_US"},
	} {
		obj, exc := v.CallStatic(localeClass, "forLanguageTag", "(Ljava/lang/String;)"+localeClass, vm.RefVal(v.NewString(input)))
		if exc != nil {
			t.Fatal(exc)
		}
		got := [4]string{text(obj.Ref, "toLanguageTag", stringGetter), text(obj.Ref, "getScript", stringGetter), text(obj.Ref, "getCountry", stringGetter), text(obj.Ref, "toString", stringGetter)}
		if got != want {
			t.Fatalf("%q = %v, want %v", input, got, want)
		}
	}
	locale := v.NewObject(localeClass)
	if _, exc := v.CallVirtual(locale, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V",
		vm.RefVal(v.NewString("JA")), vm.RefVal(v.NewString("jp"))); exc != nil {
		t.Fatal(exc)
	}
	if got := text(locale, "toLanguageTag", stringGetter); got != "ja-JP" {
		t.Fatalf("constructor tag = %q", got)
	}
}

func TestLocaleListOrderAndVMDefaults(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	makeList := func(tags string) *vm.Object {
		t.Helper()
		list, exc := v.CallStatic(localeListClass, "forLanguageTags", "(Ljava/lang/String;)"+localeListClass, vm.RefVal(v.NewString(tags)))
		if exc != nil {
			t.Fatal(exc)
		}
		return list.Ref
	}
	size := func(list *vm.Object) int32 {
		got, _ := v.CallVirtual(list, "size", "()I")
		return got.Int()
	}
	tags := func(list *vm.Object) string {
		got, _ := v.CallVirtual(list, "toLanguageTags", "()Ljava/lang/String;")
		return v.GoString(got.Ref)
	}
	item := func(list *vm.Object, index int32) *vm.Object {
		got, exc := v.CallVirtual(list, "get", "(I)"+localeClass, vm.IntVal(index))
		if exc != nil {
			t.Fatal(exc)
		}
		return got.Ref
	}
	empty := makeList("")
	emptyVal, _ := v.CallVirtual(empty, "isEmpty", "()Z")
	if !emptyVal.Bool() || size(empty) != 0 || tags(empty) != "" || item(empty, 0) != nil {
		t.Fatal("empty LocaleList should contain no locale")
	}
	list := makeList("FR-ca,zh-hant-TW,fr-CA,en-US,")
	if got := tags(list); got != "fr-CA,zh-Hant-TW,en-US,und" || size(list) != 4 {
		t.Fatalf("ordered unique tags = %q size = %v", got, size(list))
	}
	if first, second := localeOf(item(list, 0)), localeOf(item(list, 1)); first.region != "CA" || second.script != "Hant" || item(list, -1) != nil || item(list, 4) != nil {
		t.Fatal("indexed access did not follow the canonical list")
	}
	before, _ := v.CallStatic(localeListClass, "getDefault", "()"+localeListClass)
	if tags(before.Ref) != "en-US" {
		t.Fatalf("initial default = %q", tags(before.Ref))
	}
	fr := v.GetStaticField(localeClass, "FRANCE")
	if _, exc := v.CallStatic(localeClass, "setDefault", "("+localeClass+")V", fr); exc != nil {
		t.Fatal(exc)
	}
	after, _ := v.CallStatic(localeListClass, "getDefault", "()"+localeListClass)
	cached, _ := v.CallStatic(localeListClass, "getDefault", "()"+localeListClass)
	if tags(after.Ref) != "fr-FR" || after.Ref != cached.Ref || item(after.Ref, 0) != fr.Ref {
		t.Fatal("LocaleList default did not follow this VM's default Locale")
	}
	display := v.GetStaticField(localeCategory, "DISPLAY")
	de := v.GetStaticField(localeClass, "GERMANY")
	if _, exc := v.CallStatic(localeClass, "setDefault", "("+localeCategory+localeClass+")V", display, de); exc != nil {
		t.Fatal(exc)
	}
	result, _ := v.CallVirtual(fr.Ref, "getDisplayLanguage", "()Ljava/lang/String;")
	if v.GoString(result.Ref) != "Französisch" {
		t.Fatal("no-argument display language should use the DISPLAY default")
	}
	isolated, _ := newTestAndroidEnv(t)
	other, _ := isolated.CallStatic(localeClass, "getDefault", "()"+localeClass)
	if localeOf(other.Ref).languageTag() != "en-US" {
		t.Fatal("changing the default affected another VM")
	}
}
