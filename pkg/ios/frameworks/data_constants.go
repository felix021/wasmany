package frameworks

import "math"

// Constants that apps import as data. An import without an entry in the
// runtime's data symbols is bound to a function trampoline, an address like
// 0x700000200 that only a call can use. Nothing is mapped there: unless a fault
// mode is set, reading it gives 0 and the constant is nil without a word.

var stringDataConstants = [][2]string{
	{"NSGenericException", "NSGenericException"},
	{"NSRangeException", "NSRangeException"},
	{"NSRegistrationDomain", "NSRegistrationDomain"},
	{"NSKeyValueChangeOldKey", "old"},
	{"NSURLTotalFileSizeKey", "NSURLTotalFileSizeKey"},
	{"NSCharacterEncodingDocumentAttribute", "CharacterEncoding"},
	{"NSDocumentTypeDocumentAttribute", "DocumentType"},
	{"NSHTMLTextDocumentType", "NSHTML"},
	{"NSPlainTextDocumentType", "NSPlainText"},

	{"UIApplicationOpenURLOptionsOpenInPlaceKey", "UIApplicationOpenURLOptionsOpenInPlaceKey"},
	{"UIWindowSceneSessionRoleApplication", "UIWindowSceneSessionRoleApplication"},
	{"UIAccessibilityVoiceOverStatusDidChangeNotification", "UIAccessibilityVoiceOverStatusDidChangeNotification"},
	{"UIWindowDidBecomeHiddenNotification", "UIWindowDidBecomeHiddenNotification"},
	{"UIWindowDidBecomeKeyNotification", "UIWindowDidBecomeKeyNotification"},
	{"UIWindowDidBecomeVisibleNotification", "UIWindowDidBecomeVisibleNotification"},
	{"UIWindowDidResignKeyNotification", "UIWindowDidResignKeyNotification"},

	{"UIKeyboardWillShowNotification", "UIKeyboardWillShowNotification"},
	{"UIKeyboardDidShowNotification", "UIKeyboardDidShowNotification"},
	{"UIKeyboardWillHideNotification", "UIKeyboardWillHideNotification"},
	{"UIKeyboardDidHideNotification", "UIKeyboardDidHideNotification"},
	{"UIKeyboardWillChangeFrameNotification", "UIKeyboardWillChangeFrameNotification"},
	{"UIKeyboardDidChangeFrameNotification", "UIKeyboardDidChangeFrameNotification"},
	{"UIKeyboardAnimationCurveUserInfoKey", "UIKeyboardAnimationCurveUserInfoKey"},
	{"UIKeyboardAnimationDurationUserInfoKey", "UIKeyboardAnimationDurationUserInfoKey"},
	{"UIKeyboardFrameBeginUserInfoKey", "UIKeyboardFrameBeginUserInfoKey"},
	{"UIKeyboardFrameEndUserInfoKey", "UIKeyboardFrameEndUserInfoKey"},
	{"UIKeyInputUpArrow", "UIKeyInputUpArrow"},
	{"UIKeyInputDownArrow", "UIKeyInputDownArrow"},
	{"UIKeyInputLeftArrow", "UIKeyInputLeftArrow"},
	{"UIKeyInputRightArrow", "UIKeyInputRightArrow"},
	{"UIKeyInputEscape", "UIKeyInputEscape"},

	{"UIFontDescriptorFamilyAttribute", "NSFontFamilyAttribute"},
	{"UIFontDescriptorNameAttribute", "NSFontNameAttribute"},
	{"UIFontDescriptorSizeAttribute", "NSFontSizeAttribute"},
	{"UIFontTextStyleLargeTitle", "UICTFontTextStyleTitle0"},
	{"UIFontTextStyleTitle1", "UICTFontTextStyleTitle1"},
	{"UIFontTextStyleTitle2", "UICTFontTextStyleTitle2"},
	{"UIFontTextStyleTitle3", "UICTFontTextStyleTitle3"},
	{"UIFontTextStyleHeadline", "UICTFontTextStyleHeadline"},
	{"UIFontTextStyleSubheadline", "UICTFontTextStyleSubhead"},
	{"UIFontTextStyleBody", "UICTFontTextStyleBody"},
	{"UIFontTextStyleCallout", "UICTFontTextStyleCallout"},
	{"UIFontTextStyleFootnote", "UICTFontTextStyleFootnote"},
	{"UIFontTextStyleCaption1", "UICTFontTextStyleCaption1"},
	{"UIFontTextStyleCaption2", "UICTFontTextStyleCaption2"},

	{"kCAAlignmentNatural", "natural"},
	{"kCAAlignmentLeft", "left"},
	{"kCAAlignmentRight", "right"},
	{"kCAAlignmentCenter", "center"},
	{"kCAAlignmentJustified", "justified"},
	{"kCAFilterLinear", "linear"},
	{"kCAFilterNearest", "nearest"},
	{"kCAFilterTrilinear", "trilinear"},
}

var float64DataConstants = []struct {
	name  string
	value float64
}{
	{"UIFontWeightUltraLight", -0.8},
	{"UIFontWeightThin", -0.6},
	{"UIFontWeightLight", -0.4},
	{"UIFontWeightRegular", 0},
	{"UIFontWeightMedium", 0.23},
	{"UIFontWeightSemibold", 0.3},
	{"UIFontWeightBold", 0.4},
	{"UIFontWeightHeavy", 0.56},
	{"UIFontWeightBlack", 0.62},
}

var uint64DataConstants = []struct {
	name  string
	value uint64
}{
	// NDR_record_t, copied into every MIG message: int_rep is 1 (little endian).
	{"NDR_record", 1 << 32},

	{"UIAccessibilityTraitNone", 0},
	{"UIAccessibilityTraitButton", 1 << 0},
	{"UIAccessibilityTraitLink", 1 << 1},
	{"UIAccessibilityTraitImage", 1 << 2},
	{"UIAccessibilityTraitSelected", 1 << 3},
	{"UIAccessibilityTraitPlaysSound", 1 << 4},
	{"UIAccessibilityTraitKeyboardKey", 1 << 5},
	{"UIAccessibilityTraitStaticText", 1 << 6},
	{"UIAccessibilityTraitSummaryElement", 1 << 7},
	{"UIAccessibilityTraitNotEnabled", 1 << 8},
	{"UIAccessibilityTraitUpdatesFrequently", 1 << 9},
	{"UIAccessibilityTraitSearchField", 1 << 10},
	{"UIAccessibilityTraitStartsMediaSession", 1 << 11},
	{"UIAccessibilityTraitAdjustable", 1 << 12},
	{"UIAccessibilityTraitAllowsDirectInteraction", 1 << 13},
	{"UIAccessibilityTraitCausesPageTurn", 1 << 14},
	{"UIAccessibilityTraitHeader", 1 << 16},
}

// registerDataConstants defines the constants above that nothing else defined.
func (e *Env) registerDataConstants() {
	rt := e.RT
	set := func(name string, value func() uint64) {
		if _, ok := rt.DataSymbols["_"+name]; !ok {
			rt.Mem.Write64(rt.AllocDataSymbol("_"+name, 8), value())
		}
	}
	for _, c := range stringDataConstants {
		set(c[0], func() uint64 { return rt.MakeNSString(c[1]) })
	}
	for _, c := range float64DataConstants {
		set(c.name, func() uint64 { return math.Float64bits(c.value) })
	}
	for _, c := range uint64DataConstants {
		set(c.name, func() uint64 { return c.value })
	}
}
