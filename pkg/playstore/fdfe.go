package playstore

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	androidrt "github.com/felix021/wasmany/pkg/android/rt"
)

// Google Play Android Checkin, AuthSub/AAS token exchange, FDFE protobuf delivery,
// and F-Droid open-source AAB mirror client (zero external dependencies).

const (
	googleCheckinURL = "https://android.clients.google.com/checkin"
	googleAuthURL    = "https://android.clients.google.com/auth"
	googleFDFEBase   = "https://dfe.googleapis.com/fdfe"
)

func pbVarint(buf *bytes.Buffer, v uint64) {
	for v >= 0x80 {
		buf.WriteByte(byte(v) | 0x80)
		v >>= 7
	}
	buf.WriteByte(byte(v))
}

func pbTag(buf *bytes.Buffer, fn, wt int) {
	pbVarint(buf, uint64(fn<<3|wt))
}

func pbStr(buf *bytes.Buffer, fn int, s string) {
	if s == "" {
		return
	}
	pbTag(buf, fn, 2)
	pbVarint(buf, uint64(len(s)))
	buf.WriteString(s)
}

func pbInt(buf *bytes.Buffer, fn int, v uint64) {
	pbTag(buf, fn, 0)
	pbVarint(buf, v)
}

func pbBytes(buf *bytes.Buffer, fn int, b []byte) {
	pbTag(buf, fn, 2)
	pbVarint(buf, uint64(len(b)))
	buf.Write(b)
}

func pbNext(b []byte, pos *int) (fn int, wt int, v uint64, sub []byte, ok bool) {
	var tag uint64
	var s uint
	for *pos < len(b) {
		c := b[*pos]
		*pos++
		if c < 0x80 {
			tag |= uint64(c) << s
			goto haveTag
		}
		tag |= uint64(c&0x7f) << s
		s += 7
		if s >= 64 {
			return 0, 0, 0, nil, false
		}
	}
	return 0, 0, 0, nil, false

haveTag:
	fn = int(tag >> 3)
	wt = int(tag & 7)
	switch wt {
	case 0:
		var val uint64
		var sh uint
		for *pos < len(b) {
			c := b[*pos]
			*pos++
			if c < 0x80 {
				val |= uint64(c) << sh
				return fn, wt, val, nil, true
			}
			val |= uint64(c&0x7f) << sh
			sh += 7
			if sh >= 64 {
				return 0, 0, 0, nil, false
			}
		}
		return 0, 0, 0, nil, false
	case 1:
		if *pos+8 > len(b) {
			return 0, 0, 0, nil, false
		}
		val := binary.LittleEndian.Uint64(b[*pos : *pos+8])
		*pos += 8
		return fn, wt, val, nil, true
	case 2:
		var l uint64
		var sh uint
		for *pos < len(b) {
			c := b[*pos]
			*pos++
			if c < 0x80 {
				l |= uint64(c) << sh
				goto haveLen
			}
			l |= uint64(c&0x7f) << sh
			sh += 7
			if sh >= 64 {
				return 0, 0, 0, nil, false
			}
		}
		return 0, 0, 0, nil, false
	haveLen:
		if l > uint64(len(b)-*pos) {
			return 0, 0, 0, nil, false
		}
		n := int(l)
		sub = b[*pos : *pos+n]
		*pos += n
		return fn, wt, 0, sub, true
	case 5:
		if *pos+4 > len(b) {
			return 0, 0, 0, nil, false
		}
		val := uint64(binary.LittleEndian.Uint32(b[*pos : *pos+4]))
		*pos += 4
		return fn, wt, val, nil, true
	default:
		return 0, 0, 0, nil, false
	}
}

// performAndroidCheckin executes an Android Checkin request to obtain a fresh GSF Device ID.
func (m *Manager) performAndroidCheckin(ctx context.Context, prof DeviceProfile, locale string) (gsfHex string, consistencyTok string, err error) {
	var buildProto bytes.Buffer
	pbStr(&buildProto, 1, fmt.Sprintf("google/%s/%s:14/UQ1A.240205.004/11269751:user/release-keys", prof.Device, prof.Device))
	pbStr(&buildProto, 2, prof.Device)
	pbStr(&buildProto, 4, prof.Model)
	pbStr(&buildProto, 5, "Google")
	pbInt(&buildProto, 10, uint64(prof.SDKInt))

	var checkinMsg bytes.Buffer
	pbBytes(&checkinMsg, 1, buildProto.Bytes())
	pbInt(&checkinMsg, 2, 0)

	var devCfg bytes.Buffer
	pbInt(&devCfg, 1, 3) // touchScreen = FINGER
	pbInt(&devCfg, 2, 1) // keyboard = NOKEYS
	pbInt(&devCfg, 3, 1) // navigation = NONAV
	pbInt(&devCfg, 4, 3) // screenLayout = NORMAL
	pbInt(&devCfg, 7, uint64(prof.ScreenDPI))
	pbInt(&devCfg, 8, 0x30002) // GL ES 3.2
	for _, abi := range prof.ABIs {
		pbStr(&devCfg, 11, abi)
	}

	var reqProto bytes.Buffer
	pbInt(&reqProto, 2, 0) // id = 0
	pbBytes(&reqProto, 4, checkinMsg.Bytes())
	pbStr(&reqProto, 6, locale)
	pbInt(&reqProto, 11, 3) // version = 3
	pbStr(&reqProto, 14, "America/Los_Angeles")
	pbBytes(&reqProto, 18, devCfg.Bytes())
	pbInt(&reqProto, 20, 0) // fragment = 0

	callCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, googleCheckinURL, bytes.NewReader(reqProto.Bytes()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-protobuffer")
	req.Header.Set("User-Agent", "Android-Checkin/2.0 ("+prof.Device+" UQ1A.240205.004)")

	resp, err := m.client().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("checkin HTTP %d", resp.StatusCode)
	}

	pos := 0
	var androidID uint64
	for pos < len(body) {
		fn, wt, val, sub, ok := pbNext(body, &pos)
		if !ok {
			break
		}
		if fn == 7 && (wt == 1 || wt == 0) { // androidId (fixed64)
			androidID = val
		} else if fn == 12 && wt == 2 { // deviceDataVersionInfo / consistency token
			consistencyTok = string(sub)
		}
	}
	if androidID == 0 {
		return "", "", errors.New("checkin response missing androidId")
	}
	return strconv.FormatUint(androidID, 16), consistencyTok, nil
}

func parseGoogleAuthKV(raw string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if eq := strings.IndexByte(line, '='); eq > 0 {
			out[line[:eq]] = line[eq+1:]
		}
	}
	return out
}

// exchangeOAuthForAAS exchanges an embedded OAuth2 token (oauth2_4/...) for a reusable AAS master token.
func (m *Manager) exchangeOAuthForAAS(ctx context.Context, email, oauthToken, gsfHex, locale string) (string, error) {
	lang := "en"
	country := "us"
	if parts := strings.Split(locale, "_"); len(parts) == 2 {
		lang = strings.ToLower(parts[0])
		country = strings.ToLower(parts[1])
	}
	form := url.Values{
		"lang":                   {lang},
		"google_play_services_version": {"240913000"},
		"sdk_version":            {"34"},
		"device_country":         {country},
		"Email":                  {email},
		"service":                {"ac2dm"},
		"get_accountid":          {"1"},
		"ACCESS_TOKEN":           {"1"},
		"callerPkg":              {"com.google.android.gms"},
		"add_account":            {"1"},
		"Token":                  {oauthToken},
		"callerSig":              {"38918a453d07199354f8b19af05ec6562ced5788"},
	}
	if gsfHex != "" {
		form.Set("androidId", gsfHex)
	}
	kv, err := m.postGoogleAuth(ctx, form)
	if err != nil {
		return "", err
	}
	if tok := kv["Token"]; tok != "" {
		return tok, nil
	}
	return "", fmt.Errorf("missing AAS Token in response (%v)", kv["Error"])
}

// exchangeAASForPlayToken mints a Google Play FDFE Bearer/Auth token from an AAS master token.
func (m *Manager) exchangeAASForPlayToken(ctx context.Context, email, aasToken, gsfHex, locale string) (string, error) {
	lang := "en"
	country := "us"
	if parts := strings.Split(locale, "_"); len(parts) == 2 {
		lang = strings.ToLower(parts[0])
		country = strings.ToLower(parts[1])
	}
	form := url.Values{
		"sdk_version":                  {"34"},
		"Email":                        {email},
		"google_play_services_version": {"240913000"},
		"device_country":               {country},
		"lang":                         {lang},
		"callerSig":                    {"38918a453d07199354f8b19af05ec6562ced5788"},
		"client_sig":                   {"38918a453d07199354f8b19af05ec6562ced5788"},
		"token_request_options":        {"CAA4AVAB"},
		"service":                      {"oauth2:https://www.googleapis.com/auth/googleplay"},
		"app":                          {"com.android.vending"},
		"Token":                        {aasToken},
	}
	if gsfHex != "" {
		form.Set("androidId", gsfHex)
	}
	kv, err := m.postGoogleAuth(ctx, form)
	if err != nil {
		return "", err
	}
	if auth := kv["Auth"]; auth != "" {
		return auth, nil
	}
	return "", fmt.Errorf("missing Play Auth token (%v)", kv["Error"])
}

func (m *Manager) postGoogleAuth(ctx context.Context, form url.Values) (map[string]string, error) {
	callCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, googleAuthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "GoogleAuth/1.4 (husky UQ1A.240205.004)")
	resp, err := m.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	kv := parseGoogleAuthKV(string(raw))
	if resp.StatusCode != http.StatusOK && kv["Token"] == "" && kv["Auth"] == "" {
		return nil, fmt.Errorf("GoogleAuth HTTP %d: %s", resp.StatusCode, kv["Error"])
	}
	return kv, nil
}

func (m *Manager) fetchDispenserSession(ctx context.Context, dispURL string) (email, authTok, gsfID string, err error) {
	raw, err := m.httpGetBytes(ctx, dispURL, map[string]string{"Accept": "application/json"}, 256*1024)
	if err != nil {
		return "", "", "", err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		// Some dispensers return raw token text
		tok := strings.TrimSpace(string(raw))
		if tok == "" {
			return "", "", "", err
		}
		return "dispenser@play.session", tok, "3" + randomHex(7), nil
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := payload[k]; ok && v != nil {
				if s := strings.TrimSpace(fmt.Sprintf("%v", v)); s != "" {
					return s
				}
			}
		}
		return ""
	}
	email = str("email", "Email")
	authTok = str("auth", "authToken", "Auth", "token")
	gsfID = str("gsfId", "androidId", "gsf_id")
	if email == "" {
		email = "dispenser@play.session"
	}
	if gsfID == "" {
		gsfID = "3" + randomHex(7)
	}
	if authTok == "" {
		return "", "", "", errors.New("dispenser JSON missing auth token")
	}
	return email, authTok, gsfID, nil
}

func (m *Manager) fdfeHeaders(acc *Account) map[string]string {
	prof, ok := BuiltinDeviceProfiles[acc.DeviceProfileID]
	if !ok {
		prof = BuiltinDeviceProfiles["pixel8_arm64"]
	}
	authHdr := "Bearer " + acc.AuthToken
	if !strings.HasPrefix(acc.AuthToken, "ya29.") && !strings.Contains(acc.AuthToken, ".") {
		authHdr = "GoogleLogin auth=" + acc.AuthToken
	}
	loc := strings.ReplaceAll(acc.Locale, "_", "-")
	if loc == "" {
		loc = "en-US"
	}
	return map[string]string{
		"Authorization":       authHdr,
		"X-DFE-Device-Id":     acc.GSFID,
		"Accept-Language":     loc,
		"X-DFE-Encoded-Targets": "CAESN/qigQYC2AMBFfU7A6gBA4gCAg==",
		"User-Agent": fmt.Sprintf(
			"Android-Finsky/41.2.29-31 (api=3,versionCode=84122930,sdk=%d,device=%s,hardware=%s,product=%s,model=%s,supportedAbis=%s)",
			prof.SDKInt, prof.Device, prof.Device, prof.Device, prof.Model, strings.Join(prof.ABIs, ";"),
		),
	}
}

// downloadFromGooglePlayFDFE queries Details -> Purchase/Delivery on Google Play FDFE,
// downloads base + split APKs for the account's device ABI profile, and packages them as an AAB.
func (m *Manager) downloadFromGooglePlayFDFE(ctx context.Context, acc *Account, pkg string, versionCode int) ([]byte, error) {
	hdrs := m.fdfeHeaders(acc)
	if versionCode <= 0 {
		detURL := googleFDFEBase + "/details?doc=" + url.QueryEscape(pkg)
		detBytes, err := m.httpGetBytes(ctx, detURL, hdrs, 4<<20)
		if err != nil {
			return nil, fmt.Errorf("fdfe details: %w", err)
		}
		versionCode = extractPlayVersionCode(detBytes)
		if versionCode <= 0 {
			versionCode = 1
		}
	}

	// Free app purchase/acquire call (POST /fdfe/purchase?doc=<pkg>&ot=1&vc=<vc>)
	purForm := url.Values{
		"doc": {pkg},
		"ot":  {"1"},
		"vc":  {strconv.Itoa(versionCode)},
	}
	purReq, err := http.NewRequestWithContext(ctx, http.MethodPost, googleFDFEBase+"/purchase", strings.NewReader(purForm.Encode()))
	if err == nil {
		for k, v := range hdrs {
			purReq.Header.Set(k, v)
		}
		purReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if resp, derr := m.client().Do(purReq); derr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2<<20))
			resp.Body.Close()
		}
	}

	delivURL := fmt.Sprintf("%s/delivery?doc=%s&ot=1&vc=%d", googleFDFEBase, url.QueryEscape(pkg), versionCode)
	delivBytes, err := m.httpGetBytes(ctx, delivURL, hdrs, 4<<20)
	if err != nil {
		return nil, fmt.Errorf("fdfe delivery: %w", err)
	}
	baseURL, splitURLs := extractPlayDeliveryURLs(delivBytes)
	if baseURL == "" {
		return nil, errors.New("fdfe delivery response contained no downloadUrl (app may be paid or unavailable in account region)")
	}

	baseAPK, err := m.httpGetBytes(ctx, baseURL, nil, 256<<20)
	if err != nil {
		return nil, fmt.Errorf("download base from Play CDN: %w", err)
	}
	var splits []androidrt.SplitAPK
	for name, surl := range splitURLs {
		sb, serr := m.httpGetBytes(ctx, surl, nil, 128<<20)
		if serr == nil && len(sb) > 0 {
			splits = append(splits, androidrt.SplitAPK{Name: "split_" + name + ".apk", Bytes: sb})
		}
	}
	return androidrt.BuildAABFromAPK(baseAPK, splits)
}

// Heuristic recursive protobuf scanners for FDFE DetailsResponse versionCode & DeliveryResponse AndroidAppDeliveryData
func extractPlayVersionCode(pb []byte) int {
	// Look for strings/ints inside AppDetails message; scan nested length-delimited messages for reasonable versionCode
	var best int
	var walk func(b []byte, depth int)
	walk = func(b []byte, depth int) {
		if depth > 7 || best > 0 {
			return
		}
		pos := 0
		hasPkgStr := false
		var candidateVC int
		for pos < len(b) {
			fn, wt, val, sub, ok := pbNext(b, &pos)
			if !ok {
				return
			}
			if wt == 2 && len(sub) > 0 {
				if fn == 1 && isJavaPkgLike(sub) {
					hasPkgStr = true
				}
				walk(sub, depth+1)
			} else if wt == 0 && fn == 3 && val > 0 && val < 2_100_000_000 {
				candidateVC = int(val)
			}
		}
		if hasPkgStr && candidateVC > 0 {
			best = candidateVC
		}
	}
	walk(pb, 0)
	return best
}

func isJavaPkgLike(b []byte) bool {
	if len(b) < 5 || len(b) > 128 || !bytes.Contains(b, []byte(".")) {
		return false
	}
	for _, c := range b {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_') {
			return false
		}
	}
	return true
}

func extractPlayDeliveryURLs(pb []byte) (baseURL string, splits map[string]string) {
	splits = make(map[string]string)
	var walk func(b []byte, depth int)
	walk = func(b []byte, depth int) {
		if depth > 8 {
			return
		}
		pos := 0
		var localName, localURL string
		for pos < len(b) {
			fn, wt, _, sub, ok := pbNext(b, &pos)
			if !ok {
				return
			}
			if wt != 2 || len(sub) == 0 {
				continue
			}
			s := string(sub)
			if strings.HasPrefix(s, "https://") && (strings.Contains(s, "play.googleapis.com") || strings.Contains(s, "gvt1.com") || strings.Contains(s, "googleusercontent.com") || strings.Contains(s, "/download")) {
				if fn == 3 && baseURL == "" && localName == "" {
					baseURL = s
				}
				if localURL == "" {
					localURL = s
				}
			} else if fn == 1 && len(s) < 64 && isSimpleIdent(s) {
				localName = s
			} else {
				walk(sub, depth+1)
			}
		}
		if localName != "" && localURL != "" && localURL != baseURL {
			splits[localName] = localURL
		}
	}
	walk(pb, 0)
	return baseURL, splits
}

func isSimpleIdent(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return len(s) > 0
}

type fdroidPkgIndex struct {
	PackageName          string `json:"packageName"`
	SuggestedVersionCode int    `json:"suggestedVersionCode"`
	Packages             []struct {
		VersionName string `json:"versionName"`
		VersionCode int    `json:"versionCode"`
	} `json:"packages"`
}

// downloadFromFDroidAsAAB queries the official open-source F-Droid API for a free package,
// downloads the release binary, and converts it into a standard Android App Bundle (.aab).
func (m *Manager) downloadFromFDroidAsAAB(ctx context.Context, pkg string) ([]byte, error) {
	apiURL := "https://f-droid.org/api/v1/packages/" + url.PathEscape(pkg)
	idxRaw, err := m.httpGetBytes(ctx, apiURL, map[string]string{"Accept": "application/json"}, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("query F-Droid package %s: %w", pkg, err)
	}
	var idx fdroidPkgIndex
	if err := json.Unmarshal(idxRaw, &idx); err != nil {
		return nil, fmt.Errorf("parse F-Droid package index: %w", err)
	}
	vc := idx.SuggestedVersionCode
	if vc <= 0 && len(idx.Packages) > 0 {
		vc = idx.Packages[0].VersionCode
	}
	if vc <= 0 {
		return nil, fmt.Errorf("no release versionCode found on F-Droid for %s", pkg)
	}
	dlURL := fmt.Sprintf("https://f-droid.org/repo/%s_%d.apk", pkg, vc)
	apkBytes, err := m.httpGetBytes(ctx, dlURL, nil, 128<<20)
	if err != nil {
		return nil, fmt.Errorf("download open-source package %s: %w", dlURL, err)
	}
	return androidrt.BuildAABFromAPK(apkBytes, nil)
}

// SearchCatalog searches curated open-source apps (and optionally queries F-Droid by exact package ID).
func (m *Manager) SearchCatalog(ctx context.Context, query string, accountID string) []CatalogApp {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []CatalogApp
	for _, app := range CuratedOpenSourceApps {
		if q == "" || strings.Contains(strings.ToLower(app.Name), q) || strings.Contains(strings.ToLower(app.PackageName), q) || strings.Contains(strings.ToLower(app.Summary), q) {
			out = append(out, app)
		}
	}
	// If user entered a Java package identifier not in curated list, probe F-Droid live metadata!
	if q != "" && strings.Contains(q, ".") && !strings.Contains(q, " ") {
		already := false
		for _, a := range out {
			if strings.EqualFold(a.PackageName, q) {
				already = true
				break
			}
		}
		if !already {
			apiURL := "https://f-droid.org/api/v1/packages/" + url.PathEscape(strings.TrimSpace(query))
			if raw, err := m.httpGetBytes(ctx, apiURL, map[string]string{"Accept": "application/json"}, 256*1024); err == nil {
				var idx fdroidPkgIndex
				if json.Unmarshal(raw, &idx) == nil && idx.PackageName != "" {
					vn := ""
					vc := idx.SuggestedVersionCode
					if len(idx.Packages) > 0 {
						vn = idx.Packages[0].VersionName
						if vc <= 0 {
							vc = idx.Packages[0].VersionCode
						}
					}
					out = append([]CatalogApp{{
						PackageName: idx.PackageName,
						Name:        idx.PackageName,
						Summary:     "Open-Source Package (F-Droid → AAB Direct Install)",
						VersionName: vn,
						VersionCode: vc,
						Source:      "fdroid_oss",
					}}, out...)
				}
			}
		}
	}
	return out
}
