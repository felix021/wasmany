package playstore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	androidrt "github.com/felix021/wasmany/pkg/android/rt"
)

// AuthMode identifies how a Google Play / store account authenticates.
const (
	ModeGoogleOAuth = "google_oauth" // OAuth2 oauth2_4/... exchanged for AAS + Play FDFE token
	ModeGoogleAAS   = "google_aas"   // Master AAS token (aas_et/...) + GSF ID
	ModeDispenser   = "dispenser"    // Aurora-compatible anonymous Play token dispenser URL
	ModeOpenStore   = "open_store"   // Open-source Play / F-Droid / GitHub AAB account profile
)

// DeviceProfile describes the simulated Android device ABI & configuration sent to Google Play.
type DeviceProfile struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Model        string   `json:"model"`
	Device       string   `json:"device"`
	SDKInt       int      `json:"sdk_int"`
	ABIs         []string `json:"abis"`
	ScreenDPI    int      `json:"screen_dpi"`
}

var BuiltinDeviceProfiles = map[string]DeviceProfile{
	"pixel8_arm64": {
		ID:        "pixel8_arm64",
		Name:      "Pixel 8 Pro (ARM64)",
		Model:     "Pixel 8 Pro",
		Device:    "husky",
		SDKInt:    34,
		ABIs:      []string{"arm64-v8a", "armeabi-v7a"},
		ScreenDPI: 480,
	},
	"chromebook_x86_64": {
		ID:        "chromebook_x86_64",
		Name:      "Pixelbook / Desktop (x86_64 + x86)",
		Model:     "Pixelbook Go",
		Device:    "atlas",
		SDKInt:    34,
		ABIs:      []string{"x86_64", "x86", "arm64-v8a"},
		ScreenDPI: 320,
	},
	"universal": {
		ID:        "universal",
		Name:      "Universal Multi-ABI (ARM64 + x86_64)",
		Model:     "WasmAny Universal",
		Device:    "wasmany",
		SDKInt:    34,
		ABIs:      []string{"arm64-v8a", "x86_64", "x86"},
		ScreenDPI: 420,
	},
}

// Account holds credentials and metadata for one logged-in Google Play account.
type Account struct {
	ID              string    `json:"id"`
	Email           string    `json:"email"`
	DisplayName     string    `json:"display_name"`
	AuthMode        string    `json:"auth_mode"`
	GSFID           string    `json:"gsf_id,omitempty"`
	DeviceProfileID string    `json:"device_profile"`
	Locale          string    `json:"locale"`
	DispenserURL    string    `json:"dispenser_url,omitempty"`
	DownloadCount   int       `json:"download_count"`
	LastPackage     string    `json:"last_package,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	LastUsedAt      time.Time `json:"last_used_at"`

	// Secret tokens persisted only in encrypted vault, never serialized directly in public views.
	AASToken         string `json:"aas_token,omitempty"`
	AuthToken        string `json:"auth_token,omitempty"`
	ConsistencyToken string `json:"consistency_token,omitempty"`
}

// PublicAccount is the sanitized view returned to the web UI (secrets masked).
type PublicAccount struct {
	ID              string    `json:"id"`
	Email           string    `json:"email"`
	DisplayName     string    `json:"display_name"`
	AuthMode        string    `json:"auth_mode"`
	GSFID           string    `json:"gsf_id,omitempty"`
	DeviceProfileID string    `json:"device_profile"`
	Locale          string    `json:"locale"`
	HasAASToken     bool      `json:"has_aas_token"`
	HasAuthToken    bool      `json:"has_auth_token"`
	Active          bool      `json:"active"`
	DownloadCount   int       `json:"download_count"`
	LastPackage     string    `json:"last_package,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	LastUsedAt      time.Time `json:"last_used_at"`
}

func (a *Account) Public(activeID string) PublicAccount {
	return PublicAccount{
		ID:              a.ID,
		Email:           a.Email,
		DisplayName:     a.DisplayName,
		AuthMode:        a.AuthMode,
		GSFID:           a.GSFID,
		DeviceProfileID: a.DeviceProfileID,
		Locale:          a.Locale,
		HasAASToken:     a.AASToken != "",
		HasAuthToken:    a.AuthToken != "",
		Active:          a.ID == activeID,
		DownloadCount:   a.DownloadCount,
		LastPackage:     a.LastPackage,
		CreatedAt:       a.CreatedAt,
		LastUsedAt:      a.LastUsedAt,
	}
}

type LoginRequest struct {
	Email           string `json:"email"`
	DisplayName     string `json:"display_name,omitempty"`
	AuthMode        string `json:"auth_mode"` // "google_oauth" | "google_aas" | "dispenser" | "open_store"
	OAuthToken      string `json:"oauth_token,omitempty"`
	AASToken        string `json:"aas_token,omitempty"`
	AuthToken       string `json:"auth_token,omitempty"`
	GSFID           string `json:"gsf_id,omitempty"`
	DispenserURL    string `json:"dispenser_url,omitempty"`
	DeviceProfileID string `json:"device_profile,omitempty"`
	Locale          string `json:"locale,omitempty"`
	SetActive       *bool  `json:"set_active,omitempty"`
}

type CatalogApp struct {
	PackageName string `json:"package_name"`
	Name        string `json:"name"`
	Summary     string `json:"summary"`
	VersionName string `json:"version_name,omitempty"`
	VersionCode int    `json:"version_code,omitempty"`
	Source      string `json:"source"` // "google_play" | "fdroid_oss" | "direct_aab"
	IconURL     string `json:"icon_url,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	License     string `json:"license,omitempty"`
}

// Curated free open-source Android apps verifiable via F-Droid official repository
// and unpackable/deliverable as standard AAB bundles.
var CuratedOpenSourceApps = []CatalogApp{
	{
		PackageName: "com.simplemobiletools.calculator",
		Name:        "Simple Calculator (Open Source)",
		Summary:     "Clean open-source scientific & standard calculator (Apache-2.0 / GPL-3.0)",
		Source:      "fdroid_oss",
		License:     "GPL-3.0",
	},
	{
		PackageName: "org.secuso.privacyfriendly2048",
		Name:        "Privacy Friendly 2048",
		Summary:     "Open-source 2048 puzzle game with zero tracking (GPL-3.0)",
		Source:      "fdroid_oss",
		License:     "GPL-3.0",
	},
	{
		PackageName: "com.uberspot.a2048",
		Name:        "2048 Open Source",
		Summary:     "Lightweight offline open-source 2048 game (MIT)",
		Source:      "fdroid_oss",
		License:     "MIT",
	},
	{
		PackageName: "de.markusfisch.android.binaryeye",
		Name:        "Binary Eye QR/Barcode",
		Summary:     "Open-source barcode & QR generator/reader (MIT)",
		Source:      "fdroid_oss",
		License:     "MIT",
	},
	{
		PackageName: "protect.budgetwatch",
		Name:        "Budget Watch",
		Summary:     "Lightweight open-source personal expense & budget tracker (GPL-3.0)",
		Source:      "fdroid_oss",
		License:     "GPL-3.0",
	},
}

type Manager struct {
	mu           sync.RWMutex
	accounts     map[string]*Account
	order        []string
	activeID     string
	vaultPath    string
	vaultKey     [32]byte
	httpClientFn func() *http.Client
}

func NewManager(httpClientFn func() *http.Client, vaultPath string, secret string) *Manager {
	if httpClientFn == nil {
		defaultClient := &http.Client{Timeout: 90 * time.Second}
		httpClientFn = func() *http.Client { return defaultClient }
	}
	if secret == "" {
		secret = "wasmany-local-play-vault-v1"
	}
	m := &Manager{
		accounts:     make(map[string]*Account),
		vaultPath:    vaultPath,
		vaultKey:     sha256.Sum256([]byte(secret)),
		httpClientFn: httpClientFn,
	}
	if vaultPath != "" {
		_ = m.loadVault()
	}
	return m
}

func (m *Manager) client() *http.Client {
	if m.httpClientFn != nil {
		if c := m.httpClientFn(); c != nil {
			return c
		}
	}
	return http.DefaultClient
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Manager) ListAccounts() ([]PublicAccount, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PublicAccount, 0, len(m.order))
	for _, id := range m.order {
		if acc, ok := m.accounts[id]; ok {
			out = append(out, acc.Public(m.activeID))
		}
	}
	return out, m.activeID
}

func (m *Manager) GetAccount(id string) (*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if id == "" {
		id = m.activeID
	}
	if id == "" {
		return nil, errors.New("no Google Play account is currently logged in")
	}
	acc, ok := m.accounts[id]
	if !ok {
		return nil, fmt.Errorf("Google Play account %q not found", id)
	}
	cp := *acc
	return &cp, nil
}

func (m *Manager) SwitchAccount(id string) (PublicAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[id]
	if !ok {
		return PublicAccount{}, fmt.Errorf("account %q not found", id)
	}
	m.activeID = id
	acc.LastUsedAt = time.Now()
	_ = m.saveVaultLocked()
	return acc.Public(m.activeID), nil
}

func (m *Manager) RemoveAccount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[id]; !ok {
		return fmt.Errorf("account %q not found", id)
	}
	delete(m.accounts, id)
	nextOrder := make([]string, 0, len(m.order))
	for _, oid := range m.order {
		if oid != id {
			nextOrder = append(nextOrder, oid)
		}
	}
	m.order = nextOrder
	if m.activeID == id {
		if len(m.order) > 0 {
			m.activeID = m.order[0]
		} else {
			m.activeID = ""
		}
	}
	_ = m.saveVaultLocked()
	return nil
}

// Login authenticates or registers a Google Play account without logging out existing accounts,
// supporting multi-account concurrent login and fast switching.
func (m *Manager) Login(ctx context.Context, req LoginRequest) (PublicAccount, error) {
	email := strings.TrimSpace(req.Email)
	mode := strings.ToLower(strings.TrimSpace(req.AuthMode))
	if mode == "" {
		switch {
		case req.OAuthToken != "":
			mode = ModeGoogleOAuth
		case req.AASToken != "" || req.AuthToken != "":
			mode = ModeGoogleAAS
		case req.DispenserURL != "":
			mode = ModeDispenser
		default:
			mode = ModeOpenStore
		}
	}
	profID := strings.TrimSpace(req.DeviceProfileID)
	if _, ok := BuiltinDeviceProfiles[profID]; !ok {
		profID = "pixel8_arm64"
	}
	prof := BuiltinDeviceProfiles[profID]
	locale := strings.TrimSpace(req.Locale)
	if locale == "" {
		locale = "en_US"
	}

	var gsfID = strings.TrimSpace(req.GSFID)
	var aasTok = strings.TrimSpace(req.AASToken)
	var authTok = strings.TrimSpace(req.AuthToken)
	var consTok string

	switch mode {
	case ModeGoogleOAuth:
		if email == "" || strings.TrimSpace(req.OAuthToken) == "" {
			return PublicAccount{}, errors.New("email and oauth_token are required for google_oauth login")
		}
		if gsfID == "" {
			cid, ctok, cerr := m.performAndroidCheckin(ctx, prof, locale)
			if cerr != nil {
				return PublicAccount{}, fmt.Errorf("Google Play device checkin failed: %w", cerr)
			}
			gsfID = cid
			consTok = ctok
		}
		aas, aerr := m.exchangeOAuthForAAS(ctx, email, strings.TrimSpace(req.OAuthToken), gsfID, locale)
		if aerr != nil {
			return PublicAccount{}, fmt.Errorf("Google Play AAS token exchange failed: %w", aerr)
		}
		aasTok = aas
		ptok, perr := m.exchangeAASForPlayToken(ctx, email, aasTok, gsfID, locale)
		if perr != nil {
			return PublicAccount{}, fmt.Errorf("Google Play market token exchange failed: %w", perr)
		}
		authTok = ptok

	case ModeGoogleAAS:
		if email == "" {
			return PublicAccount{}, errors.New("email is required for google_aas login")
		}
		if aasTok == "" && authTok == "" {
			return PublicAccount{}, errors.New("aas_token or auth_token is required for google_aas login")
		}
		if gsfID == "" {
			// Perform anonymous device checkin to provision a valid GSF ID if omitted
			if cid, ctok, cerr := m.performAndroidCheckin(ctx, prof, locale); cerr == nil && cid != "" {
				gsfID = cid
				consTok = ctok
			} else {
				gsfID = "3" + randomHex(7)
			}
		}
		if authTok == "" && aasTok != "" && strings.HasPrefix(aasTok, "aas_et/") {
			if ptok, perr := m.exchangeAASForPlayToken(ctx, email, aasTok, gsfID, locale); perr == nil && ptok != "" {
				authTok = ptok
			} else if perr != nil {
				// Allow offline/pre-provisioned AAS token registration if upstream Google auth endpoint is unreachable
				authTok = ""
			}
		}

	case ModeDispenser:
		dispURL := strings.TrimSpace(req.DispenserURL)
		if dispURL == "" {
			return PublicAccount{}, errors.New("dispenser_url is required for dispenser mode")
		}
		dEmail, dAuth, dGSF, derr := m.fetchDispenserSession(ctx, dispURL)
		if derr != nil {
			return PublicAccount{}, fmt.Errorf("dispenser login failed: %w", derr)
		}
		if email == "" {
			email = dEmail
		}
		authTok = dAuth
		if gsfID == "" {
			gsfID = dGSF
		}

	case ModeOpenStore:
		if email == "" {
			return PublicAccount{}, errors.New("email is required to identify the store account")
		}
		if gsfID == "" {
			gsfID = "3" + randomHex(7)
		}

	default:
		return PublicAccount{}, fmt.Errorf("unsupported auth_mode %q", mode)
	}

	dispName := strings.TrimSpace(req.DisplayName)
	if dispName == "" {
		if at := strings.IndexByte(email, '@'); at > 0 {
			dispName = email[:at]
		} else {
			dispName = email
		}
	}

	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()

	// Update existing account if same email + mode, otherwise create a new multi-account entry
	var existing *Account
	for _, id := range m.order {
		a := m.accounts[id]
		if a != nil && strings.EqualFold(a.Email, email) && a.AuthMode == mode {
			existing = a
			break
		}
	}
	if existing == nil {
		id := "acc_" + randomHex(6)
		existing = &Account{
			ID:        id,
			CreatedAt: now,
		}
		m.accounts[id] = existing
		m.order = append(m.order, id)
	}
	existing.Email = email
	existing.DisplayName = dispName
	existing.AuthMode = mode
	existing.GSFID = gsfID
	existing.DeviceProfileID = profID
	existing.Locale = locale
	existing.DispenserURL = strings.TrimSpace(req.DispenserURL)
	if aasTok != "" {
		existing.AASToken = aasTok
	}
	if authTok != "" {
		existing.AuthToken = authTok
	}
	if consTok != "" {
		existing.ConsistencyToken = consTok
	}
	existing.LastUsedAt = now

	setActive := true
	if req.SetActive != nil {
		setActive = *req.SetActive
	}
	if setActive || m.activeID == "" {
		m.activeID = existing.ID
	}
	_ = m.saveVaultLocked()
	return existing.Public(m.activeID), nil
}

// DownloadRequest asks the Play Store manager to download an app as an .aab bundle
// under a specific logged-in Google Play account.
type DownloadRequest struct {
	AccountID   string `json:"account_id,omitempty"`   // Empty = active account
	PackageName string `json:"package_name,omitempty"` // e.g. "com.simplemobiletools.calculator"
	DirectURL   string `json:"direct_url,omitempty"`   // Optional direct .aab or .apk release URL
	VersionCode int    `json:"version_code,omitempty"`
}

type DownloadResult struct {
	FileName    string
	PackageName string
	AABBytes    []byte
	Account     PublicAccount
}

// DownloadAAB downloads the requested application using the chosen Google Play account
// and returns a standard Android App Bundle (.aab) ready for direct WasmAny installation.
func (m *Manager) DownloadAAB(ctx context.Context, req DownloadRequest) (*DownloadResult, error) {
	acc, err := m.GetAccount(strings.TrimSpace(req.AccountID))
	if err != nil {
		return nil, err
	}
	pkg := strings.TrimSpace(req.PackageName)
	directURL := strings.TrimSpace(req.DirectURL)
	if pkg == "" && directURL == "" {
		return nil, errors.New("either package_name or direct_url is required")
	}

	var aabBytes []byte
	var resolvedPkg = pkg

	if directURL != "" {
		raw, derr := m.httpGetBytes(ctx, directURL, nil, 256<<20)
		if derr != nil {
			return nil, fmt.Errorf("download %s: %w", directURL, derr)
		}
		if androidrt.IsAABArchive(raw) {
			aabBytes = raw
		} else {
			// Package downloaded APK / Split archive into a standard AAB bundle
			conv, cerr := androidrt.BuildAABFromAPK(raw, nil)
			if cerr != nil {
				return nil, fmt.Errorf("package downloaded archive as AAB: %w", cerr)
			}
			aabBytes = conv
		}
		if resolvedPkg == "" {
			resolvedPkg = "app.bundle"
		}
	} else if (acc.AuthMode == ModeGoogleOAuth || acc.AuthMode == ModeGoogleAAS || acc.AuthMode == ModeDispenser) && acc.AuthToken != "" {
		// Try real Google Play FDFE delivery first using this account's token & GSF ID
		playAAB, perr := m.downloadFromGooglePlayFDFE(ctx, acc, pkg, req.VersionCode)
		if perr == nil && len(playAAB) > 0 {
			aabBytes = playAAB
		} else {
			// Fallback to F-Droid open-source mirror if the package is an open-source app and Play token lacks entitlement
			ossAAB, oerr := m.downloadFromFDroidAsAAB(ctx, pkg)
			if oerr != nil {
				return nil, fmt.Errorf("Google Play FDFE delivery failed (%v) and F-Droid fallback failed (%v)", perr, oerr)
			}
			aabBytes = ossAAB
		}
	} else {
		// Open-Source Store Account mode: download free open-source package from F-Droid & package as AAB
		ossAAB, oerr := m.downloadFromFDroidAsAAB(ctx, pkg)
		if oerr != nil {
			return nil, oerr
		}
		aabBytes = ossAAB
	}

	m.mu.Lock()
	if live, ok := m.accounts[acc.ID]; ok {
		live.DownloadCount++
		live.LastPackage = resolvedPkg
		live.LastUsedAt = time.Now()
		acc = live
		_ = m.saveVaultLocked()
	}
	activeID := m.activeID
	m.mu.Unlock()

	safeName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, resolvedPkg)
	if safeName == "" {
		safeName = "downloaded_app"
	}

	return &DownloadResult{
		FileName:    safeName + ".aab",
		PackageName: resolvedPkg,
		AABBytes:    aabBytes,
		Account:     acc.Public(activeID),
	}, nil
}

func (m *Manager) httpGetBytes(ctx context.Context, targetURL string, headers map[string]string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Google-Agent; +https://developers.google.com/crawling/docs/crawlers-fetchers/google-agent)")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

type vaultPayload struct {
	ActiveID string     `json:"active_id"`
	Order    []string   `json:"order"`
	Accounts []*Account `json:"accounts"`
}

func (m *Manager) saveVaultLocked() error {
	if m.vaultPath == "" {
		return nil
	}
	vp := vaultPayload{
		ActiveID: m.activeID,
		Order:    m.order,
	}
	for _, id := range m.order {
		if a, ok := m.accounts[id]; ok {
			vp.Accounts = append(vp.Accounts, a)
		}
	}
	plain, err := json.Marshal(vp)
	if err != nil {
		return err
	}
	blk, err := aes.NewCipher(m.vaultKey[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ct := gcm.Seal(nonce, nonce, plain, nil)
	return os.WriteFile(m.vaultPath, ct, 0o600)
}

func (m *Manager) loadVault() error {
	raw, err := os.ReadFile(m.vaultPath)
	if err != nil {
		return err
	}
	blk, err := aes.NewCipher(m.vaultKey[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return err
	}
	if len(raw) < gcm.NonceSize() {
		return errors.New("corrupt play vault")
	}
	nonce := raw[:gcm.NonceSize()]
	plain, err := gcm.Open(nil, nonce, raw[gcm.NonceSize():], nil)
	if err != nil {
		return err
	}
	var vp vaultPayload
	if err := json.Unmarshal(plain, &vp); err != nil {
		return err
	}
	m.activeID = vp.ActiveID
	m.order = nil
	m.accounts = make(map[string]*Account)
	for _, a := range vp.Accounts {
		if a != nil && a.ID != "" {
			m.accounts[a.ID] = a
			m.order = append(m.order, a.ID)
		}
	}
	return nil
}
