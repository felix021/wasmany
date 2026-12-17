package rt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// IsAABArchive reports whether archiveBytes is an Android App Bundle (.aab) ZIP archive.
func IsAABArchive(archiveBytes []byte) bool {
	if len(archiveBytes) < 22 {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return false
	}
	return isAABZipReader(zr)
}

func isAABZipReader(zr *zip.Reader) bool {
	for _, f := range zr.File {
		if f.Name == "BundleConfig.pb" || f.Name == "base/manifest/AndroidManifest.xml" || f.Name == "base/resources.pb" {
			return true
		}
		if strings.HasSuffix(f.Name, "/manifest/AndroidManifest.xml") {
			return true
		}
	}
	return false
}

// ConvertAABToAPK converts an Android App Bundle (.aab) into a standard installable base .apk
// byte slice plus optional feature-module SplitAPKs, completely in pure Go without external
// Java or bundletool dependencies:
//   - Protobuf base/manifest/AndroidManifest.xml and res/**/*.xml are converted to binary AXML
//     so both WasmAny's runtime and browser-side APK inspectors work natively.
//   - base/resources.pb is preserved as resources.pb (and parsed directly via dex.ParseProtoARSC).
//   - base/dex/classes*.dex -> classes*.dex
//   - base/{res,assets,lib}/... -> {res,assets,lib}/...
//   - base/root/... -> <root-relative-path>
//   - Non-base feature modules (<feature>/...) are emitted as SplitAPKs and merged at mount time.
func ConvertAABToAPK(aabBytes []byte) (baseAPK []byte, featureSplits []SplitAPK, err error) {
	zr, err := zip.NewReader(bytes.NewReader(aabBytes), int64(len(aabBytes)))
	if err != nil {
		return nil, nil, fmt.Errorf("open aab zip: %w", err)
	}
	if !isAABZipReader(zr) {
		return nil, nil, fmt.Errorf("archive is not an Android App Bundle (.aab)")
	}

	moduleFiles := map[string][]*zip.File{}
	var moduleNames []string
	seenMod := map[string]bool{}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Name == "BundleConfig.pb" || strings.HasPrefix(f.Name, "BUNDLE-METADATA/") || strings.HasPrefix(f.Name, "META-INF/") {
			continue
		}
		slash := strings.IndexByte(f.Name, '/')
		if slash <= 0 {
			continue
		}
		mod := f.Name[:slash]
		if !seenMod[mod] {
			seenMod[mod] = true
			moduleNames = append(moduleNames, mod)
		}
		moduleFiles[mod] = append(moduleFiles[mod], f)
	}

	if len(moduleNames) == 0 {
		return nil, nil, fmt.Errorf("aab contains no module directories")
	}

	sort.Slice(moduleNames, func(i, j int) bool {
		if moduleNames[i] == "base" {
			return true
		}
		if moduleNames[j] == "base" {
			return false
		}
		return moduleNames[i] < moduleNames[j]
	})

	packModuleToAPK := func(mod string, files []*zip.File) ([]byte, error) {
		var outBuf bytes.Buffer
		zw := zip.NewWriter(&outBuf)
		written := map[string]bool{}
		prefix := mod + "/"

		writeEntry := func(dstName string, raw []byte, storeOnly bool) error {
			if dstName == "" || written[dstName] {
				return nil
			}
			written[dstName] = true
			hdr := &zip.FileHeader{
				Name:   dstName,
				Method: zip.Deflate,
			}
			if storeOnly {
				hdr.Method = zip.Store
			}
			w, werr := zw.CreateHeader(hdr)
			if werr != nil {
				return werr
			}
			_, werr = w.Write(raw)
			return werr
		}

		for _, f := range files {
			rel := strings.TrimPrefix(f.Name, prefix)
			rc, oerr := f.Open()
			if oerr != nil {
				continue
			}
			data, rerr := io.ReadAll(rc)
			rc.Close()
			if rerr != nil {
				continue
			}

			switch {
			case rel == "manifest/AndroidManifest.xml":
				if dex.IsLikelyProtoXML(data) {
					if node, perr := dex.ParseProtoXML(data); perr == nil && node != nil {
						if binAXML := dex.EncodeAXML(node); len(binAXML) > 0 {
							data = binAXML
						}
					}
				}
				if err := writeEntry("AndroidManifest.xml", data, false); err != nil {
					return nil, err
				}
			case rel == "resources.pb":
				if err := writeEntry("resources.pb", data, true); err != nil {
					return nil, err
				}
			case strings.HasPrefix(rel, "dex/"):
				dexName := strings.TrimPrefix(rel, "dex/")
				if err := writeEntry(dexName, data, false); err != nil {
					return nil, err
				}
			case strings.HasPrefix(rel, "res/"):
				if strings.HasSuffix(strings.ToLower(rel), ".xml") && dex.IsLikelyProtoXML(data) {
					if node, perr := dex.ParseProtoXML(data); perr == nil && node != nil {
						if binAXML := dex.EncodeAXML(node); len(binAXML) > 0 {
							data = binAXML
						}
					}
				}
				store := strings.HasSuffix(strings.ToLower(rel), ".png") ||
					strings.HasSuffix(strings.ToLower(rel), ".webp") ||
					strings.HasSuffix(strings.ToLower(rel), ".jpg") ||
					strings.HasSuffix(strings.ToLower(rel), ".ogg") ||
					strings.HasSuffix(strings.ToLower(rel), ".mp3") ||
					strings.HasSuffix(strings.ToLower(rel), ".mp4")
				if err := writeEntry(rel, data, store); err != nil {
					return nil, err
				}
			case strings.HasPrefix(rel, "assets/"):
				if err := writeEntry(rel, data, false); err != nil {
					return nil, err
				}
			case strings.HasPrefix(rel, "lib/"):
				if err := writeEntry(rel, data, true); err != nil {
					return nil, err
				}
			case strings.HasPrefix(rel, "root/"):
				rootRel := strings.TrimPrefix(rel, "root/")
				if rootRel != "" {
					if err := writeEntry(rootRel, data, false); err != nil {
						return nil, err
					}
				}
			}
		}

		if err := zw.Close(); err != nil {
			return nil, err
		}
		return outBuf.Bytes(), nil
	}

	for idx, mod := range moduleNames {
		apkData, perr := packModuleToAPK(mod, moduleFiles[mod])
		if perr != nil {
			return nil, nil, fmt.Errorf("convert aab module %s: %w", mod, perr)
		}
		if idx == 0 {
			baseAPK = apkData
		} else {
			featureSplits = append(featureSplits, SplitAPK{
				Name:  "split_" + mod + ".apk",
				Bytes: apkData,
			})
		}
	}
	return baseAPK, featureSplits, nil
}
