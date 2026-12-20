package harmony

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"
)

// NativeImports reports the ARM64 imports referenced by a module's relocations.
// It does not execute the module or assert that its application can boot.
type NativeImports struct {
	Path             string   `json:"path"`
	Libraries        []string `json:"libraries,omitempty"`
	MissingLibraries []string `json:"missingLibraries,omitempty"`
	Required         int      `json:"required"`
	Matched          int      `json:"matched"`
	Missing          []string `json:"missing,omitempty"`
	Weak             int      `json:"weak,omitempty"`
	Error            string   `json:"error,omitempty"`
}

// InspectNativeImports reads only module files and top-level HAPs. Inspect
// each inner package separately so duplicate library names remain distinct.
func InspectNativeImports(data []byte) ([]NativeImports, error) {
	reports := []NativeImports{}
	remaining := uint64(512 << 20)
	var scan func([]byte, string) error
	scan = func(blob []byte, prefix string) error {
		z, err := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
		if err != nil {
			return err
		}
		for _, f := range z.File {
			name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
			inner := prefix == "" && isOuterInnerHAP(name)
			if !inner && (path.Dir(name) != "libs/arm64-v8a" || !strings.HasSuffix(name, ".so")) {
				continue
			}
			if len(reports) >= 1024 || f.UncompressedSize64 > remaining {
				return fmt.Errorf("native inspection exceeds package budget")
			}
			remaining -= f.UncompressedSize64
			report := NativeImports{Path: prefix + name}
			if !inner && f.UncompressedSize64 > maxNativeBytes {
				report.Error = "module exceeds memory budget"
			} else if b, err := readPackageEntry(f, blob); err != nil {
				report.Error = err.Error()
			} else if inner {
				if err := scan(b, name+"!"); err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				continue
			} else if bytes.HasPrefix(b, []byte("version https://git-lfs.github.com/spec/v1")) {
				report.Error = "missing native binary (Git LFS pointer)"
			} else if _, err := parseNative(b, maxNativeBytes, &report); err != nil {
				report.Error = err.Error()
			}
			slices.Sort(report.Missing)
			reports = append(reports, report)
		}
		return nil
	}
	if err := scan(data, ""); err != nil {
		return nil, err
	}
	slices.SortFunc(reports, func(a, b NativeImports) int { return strings.Compare(a.Path, b.Path) })
	return reports, nil
}
