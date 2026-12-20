package nib

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDecodeCompiledSDCAlertViewNib(t *testing.T) {
	fixtures := "../../../mobile/tests/nib/ios/fixtures"
	tests := []struct {
		file, originalClass string
		outlets             []string
	}{
		{"TextFieldCell.nib", "UITableViewCell", []string{"borderView", "textFieldContainer"}},
		{"ActionCell.nib/runtime.nib", "UICollectionViewCell", []string{"highlightedBackgroundView", "stackView", "titleLabel"}},
		{"ActionCell.nib/objects-12.3+.nib", "UICollectionViewCell", []string{"highlightedBackgroundView", "stackView", "titleLabel"}},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(fixtures, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			a, err := Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			get := func(v Value) Object {
				t.Helper()
				i, ok := v.Object()
				if !ok {
					t.Fatalf("%s does not contain a reference", v.Key)
				}
				return a.Objects[i]
			}
			top := get(a.Objects[0].Value("UINibTopLevelObjectsKey"))
			for _, field := range top.Values {
				if field.Key != "UINibEncoderEmptyKey" || get(field).Class != "UIClassSwapper" {
					continue
				}
				cell := get(field)
				if got := string(get(cell.Value("UIOriginalClassName")).Value("NS.bytes").Data); got != tc.originalClass {
					t.Fatalf("wrong archived superclass %q", got)
				}
				var bounds [4]float64
				if !cell.Value("UIBounds").Geometry(bounds[:]) || bounds[2] <= 0 || bounds[3] <= 0 {
					t.Fatalf("invalid archived cell bounds %v", bounds)
				}
			}
			connections := get(a.Objects[0].Value("UINibConnectionsKey"))
			var outlets []string
			for _, field := range connections.Values {
				if field.Key == "UINibEncoderEmptyKey" {
					c := get(field)
					outlets = append(outlets, string(get(c.Value("UILabel")).Value("NS.bytes").Data))
				}
			}
			if !slices.Equal(outlets, tc.outlets) {
				t.Fatalf("wrong outlet labels %v", outlets)
			}
			for _, length := range []int{0, 49, len(data) / 2} {
				if _, err := Decode(data[:length]); err == nil {
					t.Fatalf("accepted incomplete archive (%d bytes)", length)
				}
			}
		})
	}
}
