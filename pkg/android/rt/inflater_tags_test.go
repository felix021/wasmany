package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

func TestInflaterResolvesTagsLikeAndroid(t *testing.T) {
	e := rowLayout()
	named := &dex.XMLNode{Tag: "view", Attrs: map[string]dex.XMLAttr{"class": {RawValue: "android.widget.ImageButton"}}}
	for _, c := range []struct {
		node *dex.XMLNode
		want string
	}{
		{named, "Landroid/widget/ImageButton;"},
		{named, "Landroid/widget/ImageButton;"}, // the shared tree must survive an inflation
		{&dex.XMLNode{Tag: "view"}, "Landroid/view/View;"},
		{&dex.XMLNode{Tag: "ImageButton"}, "Landroid/widget/ImageButton;"},
		{&dex.XMLNode{Tag: "View"}, "Landroid/view/View;"},
		{&dex.XMLNode{Tag: "NoSuchWidget"}, "Landroid/view/View;"},
	} {
		n := e.buildViewFromXML(c.node)
		if n == nil || n.Obj == nil || n.Obj.Class.Descriptor != c.want {
			t.Errorf("<%s>: got %+v, want %s", c.node.Tag, n, c.want)
		}
	}
	if named.Tag != "view" {
		t.Errorf("inflation changed the parsed layout: %q", named.Tag)
	}
}
