package frameworks

import (
	"math"
	"unicode"
)

// UIKit's text shaper is unavailable in a headless guest. Estimate advances
// in em units, wrapping words before splitting long runs or CJK characters.
func (v *UIViewNode) preferredHeight(width float64) float64 {
	h := v.preferredSize(1)
	if h <= 0 || v.preferred[1] > 0 || v.ClassName != "UILabel" || v.NumLines == 1 || width <= 0 {
		return h
	}
	return v.wrappedTextHeight(h, width)
}

func (v *UIViewNode) wrappedTextHeight(h, width float64) float64 {
	if width <= 0 {
		return h
	}
	return math.Ceil(float64(v.wrappedTextLines(h/1.25, width)) * h)
}

func (v *UIViewNode) wrappedTextLines(font, width float64) int64 {
	limit := width / font
	lines := int64(1)
	var used, space, word float64
	flush := func() {
		if word == 0 {
			return
		}
		if used > 0 && used+space+word > limit {
			lines++
			used = 0
		}
		if used > 0 {
			used += space
		}
		used += word
		space, word = 0, 0
	}
	for _, r := range v.Text {
		if v.NumLines > 0 && lines >= v.NumLines {
			break
		}
		switch {
		case r == '\n':
			flush()
			lines++
			used, space = 0, 0
		case unicode.IsSpace(r):
			flush()
			space += 0.33
		case unicode.Is(unicode.Mn, r) || r == 0x200d:
			continue
		case r >= 0x2e80:
			flush()
			word = 1
			flush()
		default:
			advance := 0.6
			if unicode.IsUpper(r) {
				advance = 0.73
			}
			if word > 0 && word+advance > limit {
				flush()
			}
			word += advance
		}
	}
	flush()
	if v.NumLines > 0 {
		lines = min(lines, v.NumLines)
	}
	return lines
}
