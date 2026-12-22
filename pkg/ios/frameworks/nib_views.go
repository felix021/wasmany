package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/nib"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (e *Env) registerNibViews() {
	rt := e.RT
	for _, name := range []string{
		"UITableViewCellContentView", "UICollectionViewCellContentView",
		"_UITableViewCellSeparatorView", "_UISystemBackgroundView",
		"_UITableViewHeaderFooterContentView",
	} {
		e.checkNibClass(name, "UIView")
	}
	e.checkNibClass("UITableViewLabel", "UILabel")
	rt.AddMethod("UIView", "initWithCoder:", func(rt *objc.Runtime, self uint64, _ string) {
		if n := nibDecoder(rt, rt.CPU.X[2]); n != nil {
			n.decodeView(self, n.archive.Objects[n.current])
		}
		rt.CPU.X[0] = self
	})
}

func (n *nibInstance) decodeView(ptr uint64, obj nib.Object) {
	e, rt := n.env, n.env.RT
	v := e.getView(ptr)
	var bounds [4]float64
	obj.Value("UIBounds").Geometry(bounds[:])
	center := [2]float64{bounds[2] / 2, bounds[3] / 2}
	obj.Value("UICenter").Geometry(center[:])
	v.Bounds = bounds
	v.Frame = [4]float64{center[0] - bounds[2]/2, center[1] - bounds[3]/2, bounds[2], bounds[3]}
	v.preferred = [2]float64{bounds[2], bounds[3]}
	v.Hidden = obj.Value("UIHidden").Int() != 0
	v.Alpha = nibNumber(obj, "UIAlpha", 1)
	v.disableMask = obj.Value("UIViewDoesNotTranslateAutoresizingMaskIntoConstraints").Int() != 0
	v.Tag = obj.Value("UITag").Int()
	if obj.Value("UIUserInteractionDisabled").Int() != 0 {
		v.UserInteraction = false
	}
	if obj.Value("UIDisabled").Int() != 0 {
		v.Enabled = false
	}
	v.BgColor = e.getColor(n.field(obj, "UIBackgroundColor"))
	v.TintColor = e.getColor(n.field(obj, "UITintColor"))
	for _, child := range e.ReadNSArray(n.field(obj, "UISubviews")) {
		if rt.IsKindOfClass(child, rt.Classes["UIView"]) {
			rt.CallObjC(ptr, "addSubview:", child)
		}
	}
	if rt.IsKindOfClass(ptr, rt.Classes["UILabel"]) || rt.IsKindOfClass(ptr, rt.Classes["UITextView"]) ||
		rt.IsKindOfClass(ptr, rt.Classes["UITextField"]) {
		v.Text = n.text(obj, "UIText")
		v.TextAlign = obj.Value("UITextAlignment").Int()
		v.NumLines = int64(nibNumber(obj, "UINumberOfLines", 1))
		v.TextColor = e.getColor(n.field(obj, "UITextColor"))
		if font := rt.GetHostObj(n.field(obj, "UIFont")); font != nil {
			v.Font, _ = font.Data.(*UIFontVal)
		}
	}
	if tf := v.textField; tf != nil {
		v.Placeholder = n.text(obj, "UIPlaceholder")
		tf.secure = obj.Value("UISecureTextEntry").Int() != 0
	}
	if rt.IsKindOfClass(ptr, rt.Classes["UIStackView"]) {
		s := v.stackData()
		s.axis = uint64(obj.Value("UIStackViewAxis").Int())
		s.alignment = uint64(obj.Value("UIStackViewAlignment").Int())
		s.distribution = uint64(obj.Value("UIStackViewDistribution").Int())
		s.spacing = obj.Value("UIStackViewSpacing").Number()
		for _, child := range e.ReadNSArray(n.field(obj, "UIStackViewArrangedSubviews")) {
			if rt.IsKindOfClass(child, rt.Classes["UIView"]) {
				if !slices.Contains(v.Subviews, child) {
					rt.CallObjC(ptr, "addSubview:", child)
				}
				if e.getView(child).Superview == ptr {
					s.arranged = append(s.arranged, child)
				}
			}
		}
	}
	if rt.IsKindOfClass(ptr, rt.Classes["UITableViewCell"]) ||
		rt.IsKindOfClass(ptr, rt.Classes["UICollectionReusableView"]) ||
		rt.IsKindOfClass(ptr, rt.Classes["UITableViewHeaderFooterView"]) {
		c := v.cellData()
		if content := n.field(obj, "UIContentView"); rt.IsKindOfClass(content, rt.Classes["UIView"]) {
			c.content = content
			if !slices.Contains(v.Subviews, content) {
				rt.CallObjC(ptr, "addSubview:", content)
			}
		}
		c.reuseID = n.field(obj, "UIReuseIdentifier")
		c.label = n.field(obj, "UITextLabel")
		c.detail = n.field(obj, "UIDetailTextLabel")
		c.style = uint64(obj.Value("UITableViewCellStyle").Int())
		if rt.IsKindOfClass(ptr, rt.Classes["UITableViewHeaderFooterView"]) {
			c.supplementary = true
		}
	}
	n.constraintsOn(obj, "UIViewAutolayoutConstraints")
}
