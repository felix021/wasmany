package harmony

import (
	"bytes"
	"slices"
	"testing"
)

func TestInspectNativeImports(t *testing.T) {
	so := nativeTestLibrary(t)
	missing := bytes.ReplaceAll(so, []byte("napi_get_cb_info"), []byte("napi_no_such_fn_"))
	missing = bytes.ReplaceAll(missing, []byte("napi_create_int32"), []byte("napi_absent_int32"))
	const lib = "libs/arm64-v8a/libcounter.so"
	pack := packageFiles(t, map[string][]byte{
		"z.hap":                         packageFiles(t, map[string][]byte{lib: so}),
		"entry.hap":                     packageFiles(t, map[string][]byte{lib: missing}),
		"resources/rawfile/ignored.hap": []byte("not a module"),
		"libs/x86_64/ignored.so":        so,
		"libs/arm64-v8a/libpointer.so":  []byte("version https://git-lfs.github.com/spec/v1\n"),
		"libs/arm64-v8a/libbroken.so":   []byte("broken"),
	})
	reports, err := InspectNativeImports(pack)
	if err != nil || len(reports) != 4 {
		t.Fatalf("inspection: %+v, %v", reports, err)
	}
	bad, good := reports[0], reports[3]
	if bad.Path != "entry.hap!"+lib || good.Path != "z.hap!"+lib || good.Required == 0 || good.Matched != good.Required || good.Error != "" || len(good.MissingLibraries) != 0 {
		t.Fatalf("unexpected module reports: %+v", reports)
	}
	if bad.Required != good.Required || bad.Matched+2 != bad.Required || !slices.Equal(bad.Missing, []string{"napi_absent_int32", "napi_no_such_fn_"}) {
		t.Fatalf("unresolved: %+v", bad)
	}
	if reports[1].Error == "" || reports[2].Error != "missing native binary (Git LFS pointer)" {
		t.Fatalf("missing diagnostics: %+v", reports)
	}
	if _, err := InspectNativeImports([]byte("invalid")); err == nil {
		t.Fatal("accepted invalid archive")
	}
}
