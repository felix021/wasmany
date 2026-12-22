package harmony

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/preferences"
)

// IsHarmonyPackage reports whether data is a HarmonyOS .hap, .hpa, or .app package
// (including outer .hpa / .app multi-HAP bundles containing nested .hap modules).
func IsHarmonyPackage(data []byte) bool {
	if len(data) < 22 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	hasPackInfo := false
	hasInnerHAP := false
	for _, f := range zr.File {
		base := path.Base(f.Name)
		if f.Name == "module.json" || f.Name == "module.json5" ||
			(f.Name == "config.json" && !hasAndroidManifest(zr)) ||
			strings.HasSuffix(strings.ToLower(f.Name), ".abc") {
			return true
		}
		if base == "pack.info" && !strings.Contains(f.Name, "/") {
			hasPackInfo = true
		}
		if isOuterInnerHAP(f.Name) {
			hasInnerHAP = true
		}
	}
	return hasPackInfo || hasInnerHAP
}

// isOuterInnerHAP reports whether a ZIP entry is a top-level nested .hap module
// inside an .hpa/.app bundle (rawfile-bundled .hap assets are not modules).
func isOuterInnerHAP(name string) bool {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	if strings.Contains(clean, "/") {
		return false
	}
	return strings.HasSuffix(strings.ToLower(clean), ".hap")
}

// shouldSkipHarmonyEntry skips large raw data blobs (e.g. bundled dictionary SQLite packs)
// that are not needed for ArkUI inspection and would otherwise bloat Go/wasm heap.
func shouldSkipHarmonyEntry(clean string, size uint64) bool {
	if size > 64<<20 {
		return true
	}
	lower := strings.ToLower(clean)
	if strings.HasPrefix(lower, "resources/rawfile/packs/") && strings.HasSuffix(lower, ".db") {
		return true
	}
	if strings.HasPrefix(lower, "resources/rawfile/") && size > 8<<20 {
		return true
	}
	return false
}

func hasAndroidManifest(zr *zip.Reader) bool {
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" || f.Name == "base/manifest/AndroidManifest.xml" {
			return true
		}
	}
	return false
}

// HarmonyNode is a declarative ArkUI view node rendered in WasmAny Browser OS.
type HarmonyNode struct {
	Tap         *tapOptions       `json:"tap,omitempty"`
	LongPress   *longPressOptions `json:"longPress,omitempty"`
	Pan         *panOptions       `json:"pan,omitempty"`
	Gestures    map[string]string `json:"gestures,omitempty"`
	Slider      *sliderOptions    `json:"slider,omitempty"`
	Type        string            `json:"type"` // "Column" | "Row" | "Card" | "Text" | "Button" | "TextInput" | "Slider" | "Toggle" | "Image" | "Tabs" | "Tag" | "Divider"
	ID          string            `json:"id,omitempty"`
	Text        string            `json:"text,omitempty"`
	Subtext     string            `json:"subtext,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Value       string            `json:"value,omitempty"`
	Src         string            `json:"src,omitempty"`
	Action      string            `json:"action,omitempty"`
	Color       string            `json:"color,omitempty"`
	BgColor     string            `json:"bgColor,omitempty"`
	FontSize    int               `json:"fontSize,omitempty"`
	Bold        bool              `json:"bold,omitempty"`
	Active      bool              `json:"active,omitempty"`
	Height      int               `json:"height,omitempty"`
	FirstIndex  int               `json:"firstIndex,omitempty"`
	ScrollIndex int               `json:"scrollIndex,omitempty"`
	TotalItems  int               `json:"totalItems,omitempty"`
	ItemExtent  int               `json:"itemExtent,omitempty"`
	Children    []HarmonyNode     `json:"children,omitempty"`

	nativeSurface uint64
}

type UIExport struct {
	InputSession  uint64            `json:"inputSession,omitempty"`
	RenderMode    string            `json:"renderMode"`
	Diagnostic    string            `json:"diagnostic,omitempty"`
	PackageFormat string            `json:"packageFormat"` // "hap" | "hpa"
	BundleName    string            `json:"bundleName"`
	AppName       string            `json:"appName"`
	Vendor        string            `json:"vendor,omitempty"`
	VersionName   string            `json:"versionName"`
	VersionCode   int               `json:"versionCode"`
	APITarget     int               `json:"apiTarget"`
	ArkVMVersion  string            `json:"arkVmVersion"`
	MainAbility   string            `json:"mainAbility"`
	IconDataURI   string            `json:"iconDataUri,omitempty"`
	ThemePrimary  string            `json:"themePrimary"`
	WebApp        bool              `json:"webApp,omitempty"`
	WebEntry      string            `json:"webEntry,omitempty"`
	CurrentPage   string            `json:"currentPage"`
	CanGoBack     bool              `json:"canGoBack"`
	Pages         []string          `json:"pages"`
	Permissions   []string          `json:"permissions,omitempty"`
	ABCClassCount int               `json:"abcClassCount"`
	Toast         string            `json:"toast,omitempty"`
	State         map[string]string `json:"state,omitempty"`
	Root          HarmonyNode       `json:"root"`
}

type etsInteractiveSpec struct {
	stateOrder []string
	handlers   map[string]string // actionID -> body
	template   []etsTemplateWidget
}

type etsTemplateWidget struct {
	kind        string // "Text" | "Button" | "TextInput" | "Toggle"
	expr        string
	placeholder string
	stateKey    string
	actionID    string
	fontSize    int
	bold        bool
	color       string
}

// Runtime executes a HarmonyOS .hap / .hpa application package (Stage model & FA model).
type Runtime struct {
	native        map[string]*nativeModule
	nativeBytes   uint64
	pixelBridge   nativePixelBridge
	napiBuffers   *napiBufferArena
	mu            sync.Mutex
	PackageFormat string
	BundleName    string
	AppName       string
	Vendor        string
	VersionName   string
	VersionCode   int
	APITarget     int
	ArkVMVersion  string
	MainAbility   string
	pageProfile   string
	pageStates    map[string]map[string]string
	ModuleName    string
	IconDataURI   string
	ThemePrimary  string
	WebApp        bool
	WebEntry      string
	Permissions   []string

	hasNativePackages bool

	Files       map[string][]byte
	Res         *ResourceIndex
	ABC         *PandaFile
	Pages       []string
	CurrentPage string
	Toast       string

	State            map[string]string
	etsSpecs         map[string]*etsInteractiveSpec
	renderDiagnostic string
	actionDiagnostic string
	renderMode       string
	abilitySource    string
	abcStarted       bool
	backgrounded     bool
	abcStartError    string
	ime              inputController
	abcAbility       pandaVal
	abcMainWindow    pandaVal
	appContext       pandaVal
	rawResources     pandaVal
	rawArchive       nativeRawArchive
	abcSubscribers   map[int64]bool
	nextSubscriber   int64
	abcBases         map[*PandaMethod]pandaVal
	abcMetadata      map[metadataKey]pandaVal
	// OnHiLog receives ArkTS templates or privacy-filtered native messages when the host opts in.
	OnHiLog         func(level, tag, message string)
	nativeHiLog     nativeHiLogState
	nativeHiTrace   nativeHiTraceState
	SavePreferences preferences.Save
	// OnFileChange receives owned bytes for each successful guest file mutation.
	OnFileChange     func(op, path string, data []byte)
	files            arkFiles
	savedProperties  map[string]string
	preferenceStores map[string]*arkPreferenceStore
	preferenceBytes  int
	abcStorage       map[string]map[string]pandaVal
	abcModules       map[*PandaClass]*moduleInstance
	activePage       *arkPage
	tabPages         map[string]*arkPage
	routeStack       []*arkPage
	retiredPage      *arkPage
	pendingRoute     *arkRoute
	applyingRoute    bool
	nextPage         uint64
	managedRoutes    bool
	pendingArkScroll string
	arkSnapshot      *arkSnapshot

	nativeSurfaces      map[uint64]*arkNativeSurface
	imageReceivers      map[uint64]*arkImageReceiver
	abcWatches          map[uintptr][]arkWatchEntry
	abcObjectLinks      map[uintptr][]arkObjectObserver
	nextNativeSurface   uint64
	nextNativeBufferSeq uint32
	nativeVSync         nativeVSyncState
	nativeUV            nativeUVSchedule
	nativeThreadCount   int
	lastPthreadModule   string
}

type moduleJSONDoc struct {
	App struct {
		BundleName       string `json:"bundleName"`
		Vendor           string `json:"vendor"`
		VersionCode      int    `json:"versionCode"`
		VersionName      string `json:"versionName"`
		TargetAPIVersion int    `json:"targetAPIVersion"`
		Label            string `json:"label"`
		LabelID          uint32 `json:"labelId"`
		Icon             string `json:"icon"`
		IconID           uint32 `json:"iconId"`
	} `json:"app"`
	Module struct {
		Name           string `json:"name"`
		Type           string `json:"type"`
		MainElement    string `json:"mainElement"`
		VirtualMachine string `json:"virtualMachine"`
		Pages          string `json:"pages"`
		Abilities      []struct {
			Name     string `json:"name"`
			SrcEntry string `json:"srcEntry"`
			Label    string `json:"label"`
			LabelID  uint32 `json:"labelId"`
			Icon     string `json:"icon"`
			IconID   uint32 `json:"iconId"`
		} `json:"abilities"`
		RequestPermissions []struct {
			Name string `json:"name"`
		} `json:"requestPermissions"`
	} `json:"module"`
}

type legacyConfigJSONDoc struct {
	App struct {
		BundleName string `json:"bundleName"`
		Vendor     string `json:"vendor"`
		Version    struct {
			Code int    `json:"code"`
			Name string `json:"name"`
		} `json:"version"`
	} `json:"app"`
	Module struct {
		Name        string `json:"name"`
		MainAbility string `json:"mainAbility"`
		JS          []struct {
			Pages []string `json:"pages"`
		} `json:"js"`
	} `json:"module"`
}

// Stored entries can share the package buffer. Only retain a whole archive
// when most of its bytes would otherwise be copied into the runtime.
func storedPackage(zr *zip.Reader, data []byte) []byte {
	var total uint64
	for _, f := range zr.File {
		if f.Method == zip.Store && !f.FileInfo().IsDir() && !shouldSkipHarmonyEntry(f.Name, f.UncompressedSize64) {
			total += f.UncompressedSize64
		}
	}
	if total > uint64(len(data))/2 {
		return data
	}
	return nil
}

const (
	maxHarmonyEntryBytes    = 64 << 20
	maxHarmonyInnerHAPBytes = 128 << 20
)

func readPackageEntryBounded(f *zip.File, data []byte, maxBytes int64) ([]byte, error) {
	if f.Method == zip.Store && data != nil {
		if f.UncompressedSize64 > uint64(maxBytes) {
			return nil, fmt.Errorf("harmony: zip entry %q exceeds %d byte limit", f.Name, maxBytes)
		}
		off, err := f.DataOffset()
		if err != nil || off < 0 || off > int64(len(data)) || f.CompressedSize64 != f.UncompressedSize64 || f.CompressedSize64 > uint64(len(data))-uint64(off) {
			return nil, zip.ErrFormat
		}
		end := off + int64(f.CompressedSize64)
		b := data[off:end:end]
		if crc32.ChecksumIEEE(b) != f.CRC32 {
			return nil, zip.ErrChecksum
		}
		return b, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("harmony: zip entry %q exceeds %d byte limit", f.Name, maxBytes)
	}
	return b, nil
}

func readPackageEntry(f *zip.File, data []byte) ([]byte, error) {
	return readPackageEntryBounded(f, data, maxHarmonyEntryBytes)
}

// NewRuntime can retain slices of data. Treat the package and Files as read-only.
func NewRuntime(data []byte, fileName string) (*Runtime, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("harmony: invalid ZIP container: %w", err)
	}

	pkgFmt := "hap"
	lowerName := strings.ToLower(fileName)
	if strings.HasSuffix(lowerName, ".hpa") || strings.HasSuffix(lowerName, ".app") {
		pkgFmt = "hpa"
	}

	// If outer container is an .hpa / .app bundle containing nested entry .hap(s), unpack inner .hap(s) seamlessly!
	files := make(map[string][]byte)
	var innerHAPs [][]byte
	rawArchive := newNativeRawArchive(zr, data)
	rawHasManifest := hasRawArchiveManifest(zr)
	stored := storedPackage(zr, data)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		if isOuterInnerHAP(clean) {
			b, err := readPackageEntryBounded(f, data, maxHarmonyInnerHAPBytes)
			if err != nil {
				continue
			}
			pkgFmt = "hpa"
			if strings.Contains(strings.ToLower(clean), "entry") {
				innerHAPs = append([][]byte{b}, innerHAPs...)
			} else {
				innerHAPs = append(innerHAPs, b)
			}
			continue
		}
		if shouldSkipHarmonyEntry(clean, f.UncompressedSize64) {
			continue
		}
		b, err := readPackageEntry(f, stored)
		if err != nil {
			continue
		}
		files[clean] = b
		rawArchive.setLoaded(f, b)
	}

	for _, hapBytes := range innerHAPs {
		izr, err := zip.NewReader(bytes.NewReader(hapBytes), int64(len(hapBytes)))
		if err != nil {
			continue
		}
		useRawArchive := !rawHasManifest && hasRawArchiveManifest(izr)
		if useRawArchive {
			rawArchive = newNativeRawArchive(izr, hapBytes)
			rawHasManifest = true
		}
		innerStored := storedPackage(izr, hapBytes)
		for _, f := range izr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
			if shouldSkipHarmonyEntry(clean, f.UncompressedSize64) {
				continue
			}
			if _, exists := files[clean]; exists {
				continue
			}
			b, err := readPackageEntry(f, innerStored)
			if err == nil {
				files[clean] = b
				if useRawArchive {
					rawArchive.setLoaded(f, b)
				}
			}
		}
	}
	rawArchive.finishLoading()

	rt := &Runtime{
		rawArchive:    rawArchive,
		PackageFormat: pkgFmt,
		ThemePrimary:  "#0A59F7", // HarmonyOS ArkUI brand blue
		Files:         files,
		State:         make(map[string]string),
		pageStates:    make(map[string]map[string]string),
		etsSpecs:      make(map[string]*etsInteractiveSpec),
	}
	for name := range files {
		if strings.HasPrefix(name, "libs/arm64-v8a/") && strings.HasSuffix(name, ".so") {
			rt.hasNativePackages = true
			break
		}
	}

	if idxBytes, ok := files["resources.index"]; ok {
		rt.Res = ParseResourceIndex(idxBytes)
	}

	// Parse module.json / module.json5 (Stage model) or config.json (FA model)
	if modBytes, ok := files["module.json"]; ok {
		rt.parseModuleJSON(modBytes, false)
	} else if mod5Bytes, ok := files["module.json5"]; ok {
		rt.parseModuleJSON(mod5Bytes, true)
	} else if cfgBytes, ok := files["config.json"]; ok {
		rt.parseLegacyConfig(cfgBytes)
	} else {
		for k, b := range files {
			if path.Base(k) == "module.json" {
				rt.parseModuleJSON(b, false)
				break
			} else if path.Base(k) == "module.json5" {
				rt.parseModuleJSON(b, true)
				break
			}
		}
	}

	// Prefer the profile selected by the module over unrelated page lists.
	profile := rt.pageProfile
	if profile == "" {
		profile = "main_pages"
	}
	var profiles []string
	for k := range files {
		if strings.HasSuffix(k, "/profile/"+strings.TrimSuffix(profile, ".json")+".json") {
			profiles = append(profiles, k)
		}
	}
	sort.Strings(profiles)
	for _, k := range profiles {
		var mp struct {
			Src []string `json:"src"`
		}
		if UnmarshalJSON5(files[k], &mp) == nil && len(mp.Src) > 0 {
			rt.Pages = append(rt.Pages, mp.Src...)
			break
		}
	}

	// Parse Panda .abc bytecode modules (ets/modules.abc or ets/*.abc)
	var abcKeys []string
	for k := range files {
		if strings.HasSuffix(strings.ToLower(k), ".abc") {
			abcKeys = append(abcKeys, k)
		}
	}
	sort.Strings(abcKeys)
	for _, k := range abcKeys {
		pf, err := ParsePandaABC(files[k])
		if err == nil {
			if rt.ABC == nil {
				rt.ABC = pf
			} else {
				rt.ABC.NumClasses += pf.NumClasses
				rt.ABC.Classes = append(rt.ABC.Classes, pf.Classes...)
				rt.ABC.Pages = append(rt.ABC.Pages, pf.Pages...)
			}
			if rt.ArkVMVersion == "" {
				rt.ArkVMVersion = fmt.Sprintf("ark%d.%d.%d.%d", pf.Version[0], pf.Version[1], pf.Version[2], pf.Version[3])
			}
		}
	}
	if rt.ABC != nil {
		seen := make(map[string]bool)
		for _, pg := range rt.Pages {
			seen[pg] = true
		}
		for _, pg := range rt.ABC.Pages {
			// Keep user-facing Page/Index/Shell routes clean
			if (strings.HasSuffix(pg, "Page") || strings.HasSuffix(pg, "Index") || strings.HasSuffix(pg, "Shell")) && !seen[pg] {
				seen[pg] = true
				rt.Pages = append(rt.Pages, pg)
			}
		}
	}

	// Source-only packages also need a deterministic initial page.
	var sourceKeys []string
	for k := range files {
		if strings.HasSuffix(k, ".ets") || (strings.Contains(k, "pages/") && strings.HasSuffix(k, ".js")) {
			sourceKeys = append(sourceKeys, k)
		}
	}
	sort.Strings(sourceKeys)
	for _, k := range sourceKeys {
		pg := k
		if idx := strings.Index(k, "pages/"); idx >= 0 {
			pg = strings.TrimSuffix(strings.TrimSuffix(k[idx:], ".ets"), ".js")
		}
		rt.parseETSSource(pg, string(files[k]))
		if rt.etsSpecs[pg] != nil && !slices.Contains(rt.Pages, pg) {
			rt.Pages = append(rt.Pages, pg)
		}
	}

	if len(rt.Pages) == 0 {
		rt.Pages = []string{"pages/Index"}
	}
	rt.managedRoutes = rt.hasCompiledRouter()
	rt.selectPage(rt.Pages[0])

	// Resolve primary theme color & app icon from resources.index + media/
	if rt.Res != nil {
		for _, k := range []string{"color:brand", "color:primary", "brand", "accent"} {
			if ent, ok := rt.Res.ByName[k]; ok && len(ent.Values) > 0 && strings.HasPrefix(ent.Values[0], "#") {
				rt.ThemePrimary = ent.Values[0]
				break
			}
		}
	}
	if _, ok := files["resources/rawfile/web/index.html"]; ok {
		rt.WebApp = true
		rt.WebEntry = "resources/rawfile/web/index.html"
	}
	rt.loadAppIcon()

	if rt.AppName == "" || strings.HasPrefix(rt.AppName, "$") {
		if rt.BundleName != "" {
			parts := strings.Split(rt.BundleName, ".")
			rt.AppName = parts[len(parts)-1]
		} else {
			rt.AppName = path.Base(fileName)
		}
	}
	if rt.ArkVMVersion == "" {
		rt.ArkVMVersion = "ark12.0.2.0"
	}
	return rt, nil
}

func (rt *Runtime) parseModuleJSON(raw []byte, isJSON5 bool) {
	var doc moduleJSONDoc
	var err error
	if isJSON5 {
		err = UnmarshalJSON5(raw, &doc)
	} else {
		err = json.Unmarshal(raw, &doc)
	}
	if err != nil {
		return
	}
	rt.BundleName = doc.App.BundleName
	rt.Vendor = doc.App.Vendor
	rt.VersionName = doc.App.VersionName
	rt.VersionCode = doc.App.VersionCode
	rt.APITarget = doc.App.TargetAPIVersion
	if rt.APITarget > 1000 {
		// HarmonyOS NEXT encodes 260000026 -> API 26, or 60100023 -> API 23
		rt.APITarget = rt.APITarget % 1000
	}
	rt.pageProfile = strings.TrimPrefix(doc.Module.Pages, "$profile:")
	rt.ModuleName = doc.Module.Name
	rt.MainAbility = doc.Module.MainElement
	if doc.Module.VirtualMachine != "" {
		rt.ArkVMVersion = doc.Module.VirtualMachine
	}
	rt.AppName = rt.Res.Resolve(doc.App.Label, doc.App.LabelID)
	if (rt.AppName == "" || strings.HasPrefix(rt.AppName, "$")) && len(doc.Module.Abilities) > 0 {
		ab := doc.Module.Abilities[0]
		rt.AppName = rt.Res.Resolve(ab.Label, ab.LabelID)
		if rt.MainAbility == "" {
			rt.MainAbility = ab.Name
		}
	}
	for _, ability := range doc.Module.Abilities {
		if rt.MainAbility == "" {
			rt.MainAbility = ability.Name
		}
		if ability.Name == rt.MainAbility {
			rt.abilitySource = ability.SrcEntry
			break
		}
	}
	for _, p := range doc.Module.RequestPermissions {
		if p.Name != "" {
			rt.Permissions = append(rt.Permissions, p.Name)
		}
	}
}

func (rt *Runtime) parseLegacyConfig(raw []byte) {
	var doc legacyConfigJSONDoc
	if UnmarshalJSON5(raw, &doc) != nil {
		return
	}
	rt.BundleName = doc.App.BundleName
	rt.Vendor = doc.App.Vendor
	rt.VersionName = doc.App.Version.Name
	rt.VersionCode = doc.App.Version.Code
	rt.ModuleName = doc.Module.Name
	rt.MainAbility = doc.Module.MainAbility
	for _, js := range doc.Module.JS {
		rt.Pages = append(rt.Pages, js.Pages...)
	}
}

func (rt *Runtime) loadAppIcon() {
	for _, cand := range []string{
		"resources/base/media/app_icon.png",
		"resources/base/media/icon.png",
		"resources/base/media/startIcon.png",
	} {
		if b, ok := rt.Files[cand]; ok && len(b) > 0 {
			rt.IconDataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			return
		}
	}
	for k, b := range rt.Files {
		if strings.Contains(k, "media/") && strings.HasSuffix(strings.ToLower(k), ".png") && len(b) > 0 {
			rt.IconDataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			return
		}
	}
}

var (
	reETSState = regexp.MustCompile(`@State\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?::\s*[A-Za-z0-9_<>\[\]]+)?\s*=\s*([^\n;]+)`)
	reETSText  = regexp.MustCompile("Text\\((`[^`]*`|'[^']*'|\"[^\"]*\"|[^)]+)\\)")
	reETSBtn   = regexp.MustCompile("Button\\((`[^`]*`|'[^']*'|\"[^\"]*\"|[^)]+)\\)(?:[\\s\\S]*?\\.onClick\\(\\(\\)\\s*=>\\s*\\{([^}]*)\\}\\))?")
	reETSInput = regexp.MustCompile(`TextInput\(\{\s*placeholder:\s*['"]([^'"]*)['"](?:,\s*text:\s*this\.([A-Za-z0-9_]+))?\s*\}\)`)
)

func (rt *Runtime) parseETSSource(page string, src string) {
	initial := make(map[string]string)
	spec := &etsInteractiveSpec{handlers: make(map[string]string)}
	for _, m := range reETSState.FindAllStringSubmatch(src, -1) {
		k := m[1]
		val := strings.TrimSpace(m[2])
		val = strings.Trim(val, `"'`)
		initial[k] = val
		spec.stateOrder = append(spec.stateOrder, k)
	}
	type widget struct {
		pos  int
		data etsTemplateWidget
	}
	var widgets []widget
	for _, loc := range reETSInput.FindAllStringSubmatchIndex(src, -1) {
		sKey := ""
		if loc[4] >= 0 {
			sKey = src[loc[4]:loc[5]]
		}
		if sKey == "" {
			sKey = fmt.Sprintf("input_%d", len(widgets)+1)
		}
		widgets = append(widgets, widget{loc[0], etsTemplateWidget{
			kind:        "TextInput",
			placeholder: src[loc[2]:loc[3]],
			stateKey:    sKey,
		}})
	}
	for _, loc := range reETSText.FindAllStringSubmatchIndex(src, -1) {
		widgets = append(widgets, widget{loc[0], etsTemplateWidget{
			kind:     "Text",
			expr:     strings.TrimSpace(src[loc[2]:loc[3]]),
			fontSize: 16,
		}})
	}
	for idx, loc := range reETSBtn.FindAllStringSubmatchIndex(src, -1) {
		actID := fmt.Sprintf("ets_btn_%s_%d", path.Base(page), idx)
		if loc[4] >= 0 {
			spec.handlers[actID] = src[loc[4]:loc[5]]
		}
		widgets = append(widgets, widget{loc[0], etsTemplateWidget{
			kind:     "Button",
			expr:     strings.TrimSpace(src[loc[2]:loc[3]]),
			actionID: actID,
		}})
	}
	sort.Slice(widgets, func(i, j int) bool { return widgets[i].pos < widgets[j].pos })
	for _, w := range widgets {
		spec.template = append(spec.template, w.data)
	}
	if len(spec.template) > 0 {
		rt.etsSpecs[page] = spec
		rt.pageStates[page] = initial
	}
}

func (rt *Runtime) evalETSExpr(expr string) string {
	e := strings.TrimSpace(expr)
	// Template literal `Count: ${this.count}`
	if strings.HasPrefix(e, "`") && strings.HasSuffix(e, "`") {
		inner := e[1 : len(e)-1]
		for k, v := range rt.State {
			inner = strings.ReplaceAll(inner, "${this."+k+"}", v)
		}
		return inner
	}
	if (strings.HasPrefix(e, "'") && strings.HasSuffix(e, "'")) || (strings.HasPrefix(e, `"`) && strings.HasSuffix(e, `"`)) {
		return e[1 : len(e)-1]
	}
	if strings.HasPrefix(e, "this.") {
		k := strings.TrimPrefix(e, "this.")
		return rt.State[k]
	}
	// Concatenation "Count: " + this.count
	if strings.Contains(e, "+") {
		parts := strings.Split(e, "+")
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(rt.evalETSExpr(p))
		}
		return b.String()
	}
	return e
}

func (rt *Runtime) execETSHandler(body string) {
	stmts := strings.Split(body, ";")
	for _, raw := range stmts {
		st := strings.TrimSpace(raw)
		if st == "" {
			continue
		}
		// promptAction.showToast({ message: '...' })
		if idx := strings.Index(st, "message:"); idx >= 0 {
			rest := strings.TrimSpace(st[idx+len("message:"):])
			if end := strings.IndexAny(rest, "})"); end >= 0 {
				rest = rest[:end]
			}
			rt.Toast = rt.evalETSExpr(rest)
			continue
		}
		if strings.HasPrefix(st, "this.") && strings.HasSuffix(st, "++") {
			k := strings.TrimSuffix(strings.TrimPrefix(st, "this."), "++")
			n, _ := strconv.Atoi(rt.State[k])
			rt.State[k] = strconv.Itoa(n + 1)
			continue
		}
		if strings.HasPrefix(st, "this.") && strings.HasSuffix(st, "--") {
			k := strings.TrimSuffix(strings.TrimPrefix(st, "this."), "--")
			n, _ := strconv.Atoi(rt.State[k])
			rt.State[k] = strconv.Itoa(n - 1)
			continue
		}
		if strings.HasPrefix(st, "this.") && strings.Contains(st, "+=") {
			kv := strings.SplitN(strings.TrimPrefix(st, "this."), "+=", 2)
			k := strings.TrimSpace(kv[0])
			rhs := strings.TrimSpace(kv[1])
			if n1, err1 := strconv.Atoi(rt.State[k]); err1 == nil {
				if n2, err2 := strconv.Atoi(rhs); err2 == nil {
					rt.State[k] = strconv.Itoa(n1 + n2)
					continue
				}
			}
			rt.State[k] += rt.evalETSExpr(rhs)
			continue
		}
		if strings.HasPrefix(st, "this.") && strings.Contains(st, "=") {
			kv := strings.SplitN(strings.TrimPrefix(st, "this."), "=", 2)
			k := strings.TrimSpace(kv[0])
			rhs := strings.TrimSpace(kv[1])
			rt.State[k] = rt.evalETSExpr(rhs)
		}
	}
}

// DispatchAction handles interactive user clicks, page switches, and text input edits from the browser UI.
func (rt *Runtime) DispatchAction(action string, value string) UIExport {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.applyAction(action, value)
	return rt.exportLocked()
}

// ApplyAction lets the Worker build the unified snapshot once after dispatch.
func (rt *Runtime) ApplyAction(action, value string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.applyAction(action, value)
	rt.requestVSync()
}

func (rt *Runtime) applyAction(action, value string) {
	if rt.backgrounded {
		return
	}
	if page := rt.activePage; action != "router:back" {
		if surface := rt.visibleSurface(); surface != page {
			rt.activatePage(surface)
			defer rt.activatePage(page)
		}
	}
	if strings.HasPrefix(action, "abc_xcomponent:") {
		rt.dispatchXComponentTouch(action, value)
		return
	}
	if strings.HasPrefix(action, arkSliderAction) {
		rt.dispatchSlider(action, value)
		return
	}
	if strings.HasPrefix(action, "abc_gesture_") {
		rt.dispatchGesture(action, value)
		return
	}
	rt.actionDiagnostic = ""
	rt.Toast = ""
	if !strings.HasPrefix(action, "abc_list:") {
		rt.invalidateArkSnapshot()
	}

	switch {
	case strings.HasPrefix(action, "ime:"):
		rt.inputEvent(action, value)
		return
	case action == "router:back":
		if rt.backNavigation(rt.activePage) {
			return
		}
		if rt.activePage != nil && !rt.runPageHook(rt.activePage, "onBackPress").truthy() && rt.actionDiagnostic == "" && rt.pendingRoute == nil {
			rt.pendingRoute = &arkRoute{op: "back"}
		}
		return
	case strings.HasPrefix(action, "abc_list:"):
		rt.scrollList(action, value)
		return
	case strings.HasPrefix(action, "page:"):
		if rt.renderMode == "abc" && rt.managedRoutes {
			return
		}
		target := strings.TrimPrefix(action, "page:")
		if !slices.Contains(rt.Pages, target) {
			return
		}
		rt.selectPage(target)
		rt.Toast = "Switched to ArkUI page: " + target

	case strings.HasPrefix(action, "input:"):
		if !rt.acceptsCompiledInput(action) {
			return
		}
		rt.writeArkControl(action, value)

	case strings.HasPrefix(action, "abc_toggle_"):
		if !rt.acceptsCompiledInput(action) {
			return
		}
		rt.writeArkControl(action, strconv.FormatBool(rt.readArkControl(action) != "true"))
	default:
		if spec := rt.etsSpecs[rt.CurrentPage]; spec != nil {
			if body, ok := spec.handlers[action]; ok {
				rt.execETSHandler(body)
			}
		}
	}
	if rt.activePage == nil {
		return
	}
	if closure := rt.activePage.closures[action]; closure.fn != nil {
		fn := closure.fn
		c := &pandaExecCtx{env: closure.env, rt: rt, pf: fn.module, thisProps: closure.props, closures: rt.activePage.closures}
		if strings.HasPrefix(action, "input:") {
			c.execPandaMethod(fn, 0, pandaVal{kind: pvStr, s: value})
		} else if strings.HasPrefix(action, "abc_toggle_") {
			c.execPandaMethod(fn, 0, pandaBool(rt.readArkControl(action) == "true"))
		} else {
			c.execPandaMethod(fn, 0)
		}
		rt.actionDiagnostic = c.unsupported
	}
}

func (rt *Runtime) acceptsCompiledInput(action string) bool {
	scoped := strings.HasPrefix(action, "input:input_list_") || strings.HasPrefix(action, "abc_toggle_list_") ||
		strings.HasPrefix(action, "input:input_view_") || strings.HasPrefix(action, "abc_toggle_view_")
	if rt.renderMode != "abc" || !rt.managedRoutes && !scoped {
		return true
	}
	_, ok := rt.activePage.closures[action]
	return ok
}

func (rt *Runtime) writeArkControl(action, value string) {
	if rt.activePage != nil {
		if key, ok := rt.activePage.viewControlActions[action]; ok {
			rt.activePage.viewControlValues[key] = value
			return
		}
	}
	rt.State[strings.TrimPrefix(action, "input:")] = value
}

func (rt *Runtime) readArkControl(action string) string {
	if rt.activePage != nil {
		if key, ok := rt.activePage.viewControlActions[action]; ok {
			return rt.activePage.viewControlValues[key]
		}
	}
	return rt.State[strings.TrimPrefix(action, "input:")]
}

func (rt *Runtime) ExportUI() UIExport {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.exportLocked()
}

func (rt *Runtime) exportLocked() UIExport {
	ui := rt.snapshotLocked()
	if rt.arkSnapshot != nil {
		ui.Root = rt.arkSnapshot.publicRoot()
	} else if ui.RenderMode == "abc" {
		// An action diagnostic can still leave ArkUI paint fragments in
		// this tree even when it is ineligible to be the cached root.
		children, pans := snapshotSize(&ui.Root)
		ui.Root = (&arkSnapshot{root: ui.Root, descendants: children, pans: pans}).publicRoot()
	}
	ui.Pages = slices.Clone(ui.Pages)
	ui.Permissions = slices.Clone(ui.Permissions)
	ui.State = make(map[string]string, len(rt.State))
	for key, value := range rt.State {
		ui.State[key] = value
	}
	return ui
}

// snapshotLocked borrows mutable fields from the runtime. Use or detach
// the result while holding mu.
func (rt *Runtime) snapshotLocked() UIExport {
	rt.reapArkPixelMaps()
	defer rt.requestVSync()
	clsCount := 0
	if rt.ABC != nil {
		clsCount = int(rt.ABC.NumClasses)
	}
	root, cached := rt.cachedArkRoot()
	if !cached && rt.pendingRoute == nil {
		root = rt.buildArkUITree()
	}
	for transitions := 0; rt.pendingRoute != nil; transitions++ {
		if transitions == 32 {
			rt.pendingRoute = nil
			rt.renderDiagnostic = "router transition limit"
			break
		}
		req := *rt.pendingRoute
		rt.pendingRoute = req.followup
		rt.applyRoute(req)
		root = rt.buildArkUITree()
	}
	if rt.renderMode != "abc" || rt.renderDiagnostic != "" || rt.activePage == nil {
		rt.arkSnapshot = nil
	} else if !cached {
		rt.ownArkSnapshot(root)
	}

	canGoBack := len(rt.routeStack) > 1
	if page := rt.activePage; page != nil && page.navigation != nil {
		canGoBack = canGoBack || page.navigation.top().i != 0
	}
	return UIExport{
		InputSession:  rt.visibleInputSession(),
		PackageFormat: rt.PackageFormat,
		BundleName:    rt.BundleName,
		AppName:       rt.AppName,
		Vendor:        rt.Vendor,
		VersionName:   rt.VersionName,
		VersionCode:   rt.VersionCode,
		APITarget:     rt.APITarget,
		ArkVMVersion:  rt.ArkVMVersion,
		MainAbility:   rt.MainAbility,
		IconDataURI:   rt.IconDataURI,
		ThemePrimary:  rt.ThemePrimary,
		WebApp:        rt.WebApp,
		WebEntry:      rt.WebEntry,
		CurrentPage:   rt.CurrentPage,
		CanGoBack:     canGoBack,
		Pages:         rt.Pages,
		RenderMode:    rt.renderMode, Diagnostic: rt.renderDiagnostic,
		Permissions:   rt.Permissions,
		ABCClassCount: clsCount,
		Toast:         rt.Toast,
		State:         rt.State,
		Root:          root,
	}
}

func (rt *Runtime) buildArkUITree() HarmonyNode {
	rt.renderMode, rt.renderDiagnostic = "inspector", ""
	if rt.WebApp {
		rt.renderMode = "web"
		return HarmonyNode{}
	}
	if rt.etsSpecs[rt.CurrentPage] == nil {
		rt.renderDiagnostic = rt.startAbility()
		if rt.renderDiagnostic == "" && rt.pendingRoute != nil && rt.pendingRoute.op == "windowContent" {
			return HarmonyNode{} // Apply Stage content before building the initial page.
		}
	}

	// 2. If page has an explicit .ets reactive template, render it directly
	if spec := rt.etsSpecs[rt.CurrentPage]; spec != nil {
		rt.renderMode = "ets"
		var cardKids []HarmonyNode
		for _, w := range spec.template {
			switch w.kind {
			case "Text":
				cardKids = append(cardKids, HarmonyNode{
					Type:     "Text",
					Text:     rt.evalETSExpr(w.expr),
					FontSize: w.fontSize,
					Bold:     true,
				})
			case "TextInput":
				cardKids = append(cardKids, HarmonyNode{
					Type:        "TextInput",
					Placeholder: w.placeholder,
					Value:       rt.State[w.stateKey],
					Action:      "input:" + w.stateKey,
				})
			case "Button":
				cardKids = append(cardKids, HarmonyNode{
					Type:    "Button",
					Text:    rt.evalETSExpr(w.expr),
					Action:  w.actionID,
					BgColor: rt.ThemePrimary,
					Color:   "#FFFFFF",
				})
			}
		}
		children := append(rt.pageTabs(), HarmonyNode{Type: "Card", Children: cardKids})
		return HarmonyNode{Type: "Column", Children: children}
	}

	// 2b. Execute compiled Panda .abc ArkUI initialRender() bytecode if present
	if rt.renderDiagnostic == "" {
		execCtx := rt.ensurePandaPageExec(rt.activePage)
		if page := rt.retiredPage; page != nil {
			rt.retiredPage = nil
			rt.hidePage(page)
			rt.discardPage(page)
		}
		if execCtx != nil && len(execCtx.rootKids) > 0 {
			var children []HarmonyNode
			if !rt.managedRoutes {
				children = rt.pageTabs()
			}
			rt.renderMode = "abc"
			rt.renderDiagnostic = rt.actionDiagnostic
			children = append(children, HarmonyNode{Type: "Card", Children: execCtx.rootKids})
			return HarmonyNode{Type: "Column", Children: children}
		}

	}
	// Package inspection must never invent app content or actions.
	if rt.renderDiagnostic == "" {
		rt.renderDiagnostic = "未找到可执行的页面入口"
	}
	children := append(rt.pageTabs(), HarmonyNode{Type: "Card", Children: []HarmonyNode{
		{Type: "Text", Text: "页面暂不支持执行", Bold: true},
		{Type: "Text", Text: rt.CurrentPage + " · " + rt.renderDiagnostic},
	}})
	return HarmonyNode{Type: "Column", Children: children}
}

func (rt *Runtime) pageTabs() []HarmonyNode {
	if len(rt.Pages) <= 1 {
		return nil
	}
	tabs := make([]HarmonyNode, len(rt.Pages))
	for i, page := range rt.Pages {
		tabs[i] = HarmonyNode{
			Type: "Tab", Text: path.Base(page), Action: "page:" + page, Active: page == rt.CurrentPage,
		}
	}
	return []HarmonyNode{{Type: "Tabs", Children: tabs}}
}
