package dex

import "testing"

func TestAndroidAttrNameLookup(t *testing.T) {
	cases := map[uint32]string{
		0x01010000: "theme",
		0x010100d0: "id",
		0x010100f4: "layout_width",
		0x010100f5: "layout_height",
		0x0101014f: "text",
		0x010100d4: "background",
		0x010100dc: "visibility",
	}
	for id, want := range cases {
		if got := AndroidAttrName(id); got != want {
			t.Fatalf("AndroidAttrName(0x%08x) = %q, want %q", id, got, want)
		}
	}
	if got := AndroidAttrName(0x7f040123); got != "" {
		t.Fatalf("expected app-private attr 0x7f040123 to return empty framework name, got %q", got)
	}
}
