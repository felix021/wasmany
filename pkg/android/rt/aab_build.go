package rt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// BuildAABFromAPK packages a standard Android APK (plus optional split APKs) into a
// spec-compliant Android App Bundle (.aab) archive with BundleConfig.pb,
// base/manifest/AndroidManifest.xml (aapt.pb.XmlNode), base/resources.pb (aapt.pb.ResourceTable),
// base/dex/classes*.dex, base/res/*, base/assets/*, and base/lib/*.
func BuildAABFromAPK(apkBytes []byte, splits []SplitAPK) ([]byte, error) {
	if IsAABArchive(apkBytes) {
		return apkBytes, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(apkBytes), int64(len(apkBytes)))
	if err != nil {
		return nil, fmt.Errorf("open apk zip: %w", err)
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	written := map[string]bool{}
	writeFile := func(name string, data []byte, store bool) error {
		if written[name] {
			return nil
		}
		written[name] = true
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if store {
			hdr.Method = zip.Store
		}
		w, werr := zw.CreateHeader(hdr)
		if werr != nil {
			return werr
		}
		_, werr = w.Write(data)
		return werr
	}

	// Minimal BundleConfig.pb (bundletool version tag: field 1 -> version "1.17.1")
	bundleCfg := []byte{0x0a, 0x08, 0x0a, 0x06, '1', '.', '1', '7', '.', '1'}
	if err := writeFile("BundleConfig.pb", bundleCfg, false); err != nil {
		return nil, err
	}

	var pkgName string
	var mergedRT *dex.ResourceTable

	ingestZip := func(z *zip.Reader, isSplit bool) error {
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			if strings.HasPrefix(f.Name, "META-INF/") {
				continue
			}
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
			case f.Name == "AndroidManifest.xml":
				if isSplit {
					continue
				}
				if root, perr := dex.ParseAXML(data); perr == nil && root != nil {
					pkgName = root.AttrStr("package")
					if pbXML := dex.EncodeProtoXML(root); len(pbXML) > 0 {
						data = pbXML
					}
				}
				if err := writeFile("base/manifest/AndroidManifest.xml", data, false); err != nil {
					return err
				}
			case f.Name == "resources.arsc" || f.Name == "resources.pb":
				if rt, perr := dex.ParseARSC(data); perr == nil && rt != nil {
					if mergedRT == nil {
						mergedRT = rt
					} else {
						mergedRT.MergeFrom(rt)
					}
				}
			case strings.HasPrefix(f.Name, "classes") && strings.HasSuffix(f.Name, ".dex"):
				dst := "base/dex/" + f.Name
				if isSplit {
					idx := 2
					for written[dst] {
						dst = fmt.Sprintf("base/dex/classes%d.dex", idx)
						idx++
					}
				}
				if err := writeFile(dst, data, false); err != nil {
					return err
				}
			case strings.HasPrefix(f.Name, "res/"):
				if strings.HasSuffix(strings.ToLower(f.Name), ".xml") {
					if node, perr := dex.ParseAXML(data); perr == nil && node != nil {
						if pbXML := dex.EncodeProtoXML(node); len(pbXML) > 0 {
							data = pbXML
						}
					}
				}
				if err := writeFile("base/"+f.Name, data, false); err != nil {
					return err
				}
			case strings.HasPrefix(f.Name, "assets/") || strings.HasPrefix(f.Name, "lib/"):
				store := strings.HasPrefix(f.Name, "lib/")
				if err := writeFile("base/"+f.Name, data, store); err != nil {
					return err
				}
			default:
				if err := writeFile("base/root/"+f.Name, data, false); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := ingestZip(zr, false); err != nil {
		return nil, err
	}
	for _, sp := range splits {
		if len(sp.Bytes) == 0 {
			continue
		}
		if szr, serr := zip.NewReader(bytes.NewReader(sp.Bytes), int64(len(sp.Bytes))); serr == nil {
			_ = ingestZip(szr, true)
		}
	}

	if mergedRT != nil {
		if rpb := dex.EncodeProtoARSC(mergedRT, pkgName); len(rpb) > 0 {
			if err := writeFile("base/resources.pb", rpb, false); err != nil {
				return nil, err
			}
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
