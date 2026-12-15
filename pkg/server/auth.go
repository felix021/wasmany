package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// AuthConfig configures optional OAuth2 / OIDC authentication and relay whitelist enforcement.
// When Enabled is false (the default when -auth-config is not passed), all relay endpoints
// remain open subject only to NetPolicy.
type AuthConfig struct {
	Enabled       bool                 `json:"enabled"`
	PublicBaseURL string               `json:"public_base_url,omitempty"` // e.g. "https://wasmany.example.com"
	TokenSecret   string               `json:"token_secret,omitempty"`    // HMAC-SHA256 signing key (or env WASMANY_AUTH_SECRET)
	TokenTTLHours int                  `json:"token_ttl_hours,omitempty"` // Default: 24h
	Providers     []OAuthProviderCfg   `json:"providers"`
	Whitelist     RelayWhitelistConfig `json:"relay_whitelist"`
	StaticTokens  []StaticTokenConfig  `json:"static_tokens,omitempty"` // Optional pre-shared Bearer tokens
}

// OAuthProviderCfg describes an OIDC or OAuth2 identity provider.
// Supported Type values:
//   - "oidc"     : Standard OpenID Connect (uses Issuer/.well-known/openid-configuration or explicit URLs)
//   - "google"   : Google OIDC preset (issuer https://accounts.google.com)
//   - "github"   : GitHub OAuth2 preset
//   - "feishu"   : Feishu (open.feishu.cn) OAuth2 preset (also accepts "lark" for open.larksuite.com)
//   - "dingtalk" : DingTalk v2 OAuth2 preset (login.dingtalk.com + api.dingtalk.com)
//   - "oauth2"   : Generic OAuth2 provider with explicit auth_url / token_url / userinfo_url
type OAuthProviderCfg struct {
	ID           string   `json:"id"`                       // Unique slug, e.g. "dingtalk", "feishu", "google", "github", "corp-oidc"
	Type         string   `json:"type"`                     // "oidc" | "google" | "github" | "feishu" | "lark" | "dingtalk" | "oauth2"
	Name         string   `json:"name,omitempty"`           // Display label shown in login UI
	ClientID     string   `json:"client_id"`                // Supports "env:VAR_NAME"
	ClientSecret string   `json:"client_secret"`            // Supports "env:VAR_NAME"
	Issuer       string   `json:"issuer,omitempty"`         // OIDC issuer URL (for discovery)
	BaseURL      string   `json:"base_url,omitempty"`       // Optional override for Feishu/Lark/GitHub/DingTalk API base
	AuthURL      string   `json:"auth_url,omitempty"`       // Explicit authorization endpoint
	TokenURL     string   `json:"token_url,omitempty"`      // Explicit token endpoint
	UserInfoURL  string   `json:"userinfo_url,omitempty"`   // Explicit userinfo endpoint
	RedirectURI  string   `json:"redirect_uri,omitempty"`   // Optional explicit callback URL override
	Scopes       []string `json:"scopes,omitempty"`         // Custom OAuth scopes
	CorpID       string   `json:"corp_id,omitempty"`        // Optional DingTalk corpId hint
	DisablePKCE  bool     `json:"disable_pkce,omitempty"`   // Opt-out PKCE for legacy OAuth2 servers
}

// RelayWhitelistConfig controls which authenticated identities are allowed to use
// backend network forwarding (/api/fetch, /api/proxy-fetch, /api/net).
// Fail-closed: when AuthConfig.Enabled is true, a user MUST match at least one
// whitelist rule (or AllowAllAuthenticated must be explicitly set to true).
type RelayWhitelistConfig struct {
	AllowAllAuthenticated bool     `json:"allow_all_authenticated,omitempty"`
	Emails                []string `json:"emails,omitempty"`    // Exact email or wildcard "*@example.com"
	Subjects              []string `json:"subjects,omitempty"`  // sub / union_id / open_id / user_id (optionally "provider:id")
	Usernames             []string `json:"usernames,omitempty"` // login / preferred_username / nick (optionally "provider:name")
	Providers             []string `json:"providers,omitempty"` // Optional restrict to specific provider IDs
}

// StaticTokenConfig allows optional pre-shared Bearer tokens for automation / CI.
type StaticTokenConfig struct {
	Token    string `json:"token"`              // Supports "env:VAR_NAME"
	Subject  string `json:"subject,omitempty"`  // Identity label
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
}

// AuthUser is the normalized user identity carried inside issued Bearer tokens.
type AuthUser struct {
	Provider string `json:"provider"`
	Sub      string `json:"sub"`
	UnionID  string `json:"union_id,omitempty"`
	OpenID   string `json:"open_id,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
}

type bearerClaims struct {
	AuthUser
	Iat int64 `json:"iat"`
	Exp int64 `json:"exp"`
}

type oidcDiscoveryDoc struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserInfoEndpoint      string `json:"userinfo_endpoint"`
}

type oauthStateEntry struct {
	ProviderID   string
	CodeVerifier string
	RedirectURI  string
	ReturnTo     string
	CreatedAt    time.Time
}

type AuthManager struct {
	Enabled       bool
	PublicBaseURL string
	TokenTTL      time.Duration
	secret        []byte
	providers     map[string]*OAuthProviderCfg
	providerOrder []string
	whitelist     RelayWhitelistConfig
	staticTokens  map[string]AuthUser
	httpClient    *http.Client

	discMu    sync.RWMutex
	discCache map[string]oidcDiscoveryDoc

	stateMu sync.Mutex
	states  map[string]oauthStateEntry
}

func resolveEnvSecret(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimPrefix(v, "env:")))
	}
	return v
}

func loadAuthConfigFile(path string) (AuthConfig, error) {
	var cfg AuthConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func newAuthManager(cfg AuthConfig) (*AuthManager, error) {
	am := &AuthManager{
		Enabled:       cfg.Enabled,
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"),
		TokenTTL:      24 * time.Hour,
		providers:     make(map[string]*OAuthProviderCfg),
		whitelist:     cfg.Whitelist,
		staticTokens:  make(map[string]AuthUser),
		httpClient:    &http.Client{Timeout: 15 * time.Second},
		discCache:     make(map[string]oidcDiscoveryDoc),
		states:        make(map[string]oauthStateEntry),
	}
	if cfg.TokenTTLHours > 0 {
		am.TokenTTL = time.Duration(cfg.TokenTTLHours) * time.Hour
	}

	sec := resolveEnvSecret(cfg.TokenSecret)
	if sec == "" {
		sec = strings.TrimSpace(os.Getenv("WASMANY_AUTH_SECRET"))
	}
	if sec == "" {
		var rnd [32]byte
		_, _ = rand.Read(rnd[:])
		am.secret = rnd[:]
	} else {
		am.secret = []byte(sec)
	}

	for _, raw := range cfg.Providers {
		p := raw // copy
		p.ID = strings.TrimSpace(p.ID)
		p.Type = strings.ToLower(strings.TrimSpace(p.Type))
		p.ClientID = resolveEnvSecret(p.ClientID)
		p.ClientSecret = resolveEnvSecret(p.ClientSecret)
		if p.Type == "" {
			p.Type = "oidc"
		}
		if p.ID == "" {
			p.ID = p.Type
		}
		if p.Name == "" {
			switch p.Type {
			case "dingtalk":
				p.Name = "DingTalk"
			case "feishu":
				p.Name = "Feishu"
			case "lark":
				p.Name = "Lark"
			case "google":
				p.Name = "Google"
			case "github":
				p.Name = "GitHub"
			default:
				p.Name = strings.ToUpper(p.ID)
			}
		}
		if p.ClientID == "" {
			return nil, fmt.Errorf("auth provider %q: missing client_id", p.ID)
		}
		switch p.Type {
		case "oidc", "google", "github", "feishu", "lark", "dingtalk", "oauth2":
		default:
			return nil, fmt.Errorf("auth provider %q: unsupported type %q", p.ID, p.Type)
		}
		if _, dup := am.providers[p.ID]; dup {
			return nil, fmt.Errorf("duplicate auth provider id %q", p.ID)
		}
		am.providers[p.ID] = &p
		am.providerOrder = append(am.providerOrder, p.ID)
	}

	for _, st := range cfg.StaticTokens {
		tok := resolveEnvSecret(st.Token)
		if tok == "" {
			continue
		}
		sub := st.Subject
		if sub == "" {
			sub = "static-token"
		}
		name := st.Name
		if name == "" {
			name = sub
		}
		am.staticTokens[tok] = AuthUser{
			Provider: "static",
			Sub:      sub,
			Email:    st.Email,
			Username: st.Username,
			Name:     name,
		}
	}

	if am.Enabled && len(am.providers) == 0 && len(am.staticTokens) == 0 {
		return nil, fmt.Errorf("auth is enabled but no providers or static_tokens are configured")
	}
	return am, nil
}

// =========================================================================
// Stateless HMAC-SHA256 Signed Bearer Token (compact JWT format)
// =========================================================================

var jwtHeaderB64 = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func (am *AuthManager) IssueToken(user AuthUser) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(am.TokenTTL)
	claims := bearerClaims{
		AuthUser: user,
		Iat:      now.Unix(),
		Exp:      exp.Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	signingInput := jwtHeaderB64 + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	mac := hmac.New(sha256.New, am.secret)
	mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig, exp, nil
}

func (am *AuthManager) VerifyToken(token string) (*AuthUser, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("missing bearer token")
	}
	// Check static tokens first (constant-time comparison).
	for k, u := range am.staticTokens {
		if len(k) == len(token) && subtle.ConstantTimeCompare([]byte(k), []byte(token)) == 1 {
			uc := u
			return &uc, nil
		}
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != jwtHeaderB64 {
		return nil, errors.New("malformed bearer token")
	}
	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, am.secret)
	mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(expectedSig, gotSig) {
		return nil, errors.New("invalid bearer token signature")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("corrupt bearer token payload")
	}
	var claims bearerClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("invalid bearer token claims")
	}
	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return nil, errors.New("bearer token expired")
	}
	if claims.Sub == "" && claims.UnionID == "" && claims.Email == "" {
		return nil, errors.New("bearer token missing user identity")
	}
	u := claims.AuthUser
	return &u, nil
}

// ExtractRequestToken pulls the Bearer token from:
//  1. Authorization: Bearer <token>
//  2. Sec-WebSocket-Protocol: wasmany-v1, bearer.<token>  (browser WebSocket cannot set Authorization header)
//  3. ?access_token=<token>                               (fallback for WebSocket / CLI clients)
func ExtractRequestToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	for _, hdr := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(hdr, ",") {
			p := strings.TrimSpace(part)
			if strings.HasPrefix(p, "bearer.") && len(p) > 7 {
				return strings.TrimSpace(p[7:])
			}
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("access_token")); q != "" {
		return q
	}
	return ""
}

// =========================================================================
// Relay Whitelist Evaluation (Fail-Closed when Auth is Enabled)
// =========================================================================

func matchIdentityPattern(pattern, value string, caseInsensitive bool) bool {
	pattern = strings.TrimSpace(pattern)
	value = strings.TrimSpace(value)
	if pattern == "" || value == "" {
		return false
	}
	if caseInsensitive {
		pattern = strings.ToLower(pattern)
		value = strings.ToLower(value)
	}
	if pattern == "*" {
		return true
	}
	if strings.HasPrefix(pattern, "*@") {
		suffix := pattern[1:] // "@example.com"
		return strings.HasSuffix(value, suffix) && len(value) > len(suffix)
	}
	if strings.HasPrefix(pattern, "*.") {
		return strings.HasSuffix(value, pattern[1:])
	}
	return pattern == value
}

func (am *AuthManager) CheckRelayWhitelist(u *AuthUser) (bool, string) {
	if !am.Enabled {
		return true, ""
	}
	if u == nil {
		return false, "authentication required"
	}
	// Static tokens configured directly by the operator are implicitly trusted unless provider filter rejects them.
	if u.Provider == "static" {
		return true, ""
	}

	wl := am.whitelist
	// Optional provider filter
	if len(wl.Providers) > 0 {
		ok := false
		for _, p := range wl.Providers {
			if strings.EqualFold(strings.TrimSpace(p), u.Provider) {
				ok = true
				break
			}
		}
		if !ok {
			return false, fmt.Sprintf("provider %q is not in relay_whitelist.providers", u.Provider)
		}
	}

	if wl.AllowAllAuthenticated {
		return true, ""
	}

	if len(wl.Emails) == 0 && len(wl.Subjects) == 0 && len(wl.Usernames) == 0 {
		return false, "relay_whitelist is empty (configure emails/subjects/usernames or set allow_all_authenticated: true)"
	}

	// 1. Match emails (exact or *@domain.com)
	if u.Email != "" {
		for _, pat := range wl.Emails {
			if matchIdentityPattern(pat, u.Email, true) {
				return true, ""
			}
		}
	}

	// 2. Match subject / union_id / open_id / user_id (exact or "provider:id")
	idCandidates := []string{}
	for _, raw := range []string{u.Sub, u.UnionID, u.OpenID, u.UserID} {
		raw = strings.TrimSpace(raw)
		if raw != "" {
			idCandidates = append(idCandidates, raw, u.Provider+":"+raw)
		}
	}
	for _, pat := range wl.Subjects {
		for _, cand := range idCandidates {
			if matchIdentityPattern(pat, cand, false) {
				return true, ""
			}
		}
	}

	// 3. Match username / name (case-insensitive, exact or "provider:username")
	nameCandidates := []string{}
	for _, raw := range []string{u.Username, u.Name} {
		raw = strings.TrimSpace(raw)
		if raw != "" {
			nameCandidates = append(nameCandidates, raw, u.Provider+":"+raw)
		}
	}
	for _, pat := range wl.Usernames {
		for _, cand := range nameCandidates {
			if matchIdentityPattern(pat, cand, true) {
				return true, ""
			}
		}
	}

	return false, fmt.Sprintf("user %s (%s) is not in relay whitelist", firstNonEmpty(u.Email, u.Username, u.Sub), u.Provider)
}

// AuthorizeRelay enforces Bearer authentication + whitelist check on /api/fetch and /api/net.
// Returns (user, httpStatus, errMsg). httpStatus == 0 means authorized.
func (am *AuthManager) AuthorizeRelay(r *http.Request) (*AuthUser, int, string) {
	if !am.Enabled {
		return nil, 0, ""
	}
	token := ExtractRequestToken(r)
	if token == "" {
		return nil, http.StatusUnauthorized, "authentication required: missing Bearer token"
	}
	user, err := am.VerifyToken(token)
	if err != nil {
		return nil, http.StatusUnauthorized, "invalid Bearer token: " + err.Error()
	}
	allowed, reason := am.CheckRelayWhitelist(user)
	if !allowed {
		log.Printf("[auth] DENY relay user=%s provider=%s reason=%s", firstNonEmpty(user.Email, user.Username, user.Sub), user.Provider, reason)
		return user, http.StatusForbidden, "relay forbidden: " + reason
	}
	return user, 0, ""
}

// =========================================================================
// OAuth2 / OIDC Provider Endpoints & Discovery
// =========================================================================

func (am *AuthManager) resolveOIDCDiscovery(ctx context.Context, issuer string) (oidcDiscoveryDoc, error) {
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	am.discMu.RLock()
	if doc, ok := am.discCache[issuer]; ok {
		am.discMu.RUnlock()
		return doc, nil
	}
	am.discMu.RUnlock()

	wellKnown := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return oidcDiscoveryDoc{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := am.httpClient.Do(req)
	if err != nil {
		return oidcDiscoveryDoc{}, fmt.Errorf("oidc discovery %s: %w", wellKnown, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return oidcDiscoveryDoc{}, fmt.Errorf("oidc discovery %s returned %d: %s", wellKnown, resp.StatusCode, string(body))
	}
	var doc oidcDiscoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return oidcDiscoveryDoc{}, fmt.Errorf("decode oidc discovery: %w", err)
	}
	am.discMu.Lock()
	am.discCache[issuer] = doc
	am.discMu.Unlock()
	return doc, nil
}

func (am *AuthManager) resolveProviderEndpoints(ctx context.Context, p *OAuthProviderCfg) (authURL, tokenURL, userInfoURL string, scopes []string, err error) {
	scopes = p.Scopes
	switch p.Type {
	case "google":
		issuer := firstNonEmpty(p.Issuer, "https://accounts.google.com")
		if len(scopes) == 0 {
			scopes = []string{"openid", "email", "profile"}
		}
		if p.AuthURL != "" && p.TokenURL != "" {
			return p.AuthURL, p.TokenURL, firstNonEmpty(p.UserInfoURL, "https://openidconnect.googleapis.com/v1/userinfo"), scopes, nil
		}
		doc, derr := am.resolveOIDCDiscovery(ctx, issuer)
		if derr != nil {
			// Fallback to well-known Google endpoints if discovery fails
			return firstNonEmpty(p.AuthURL, "https://accounts.google.com/o/oauth2/v2/auth"),
				firstNonEmpty(p.TokenURL, "https://oauth2.googleapis.com/token"),
				firstNonEmpty(p.UserInfoURL, "https://openidconnect.googleapis.com/v1/userinfo"),
				scopes, nil
		}
		return firstNonEmpty(p.AuthURL, doc.AuthorizationEndpoint),
			firstNonEmpty(p.TokenURL, doc.TokenEndpoint),
			firstNonEmpty(p.UserInfoURL, doc.UserInfoEndpoint),
			scopes, nil

	case "oidc":
		if len(scopes) == 0 {
			scopes = []string{"openid", "email", "profile"}
		}
		if p.AuthURL != "" && p.TokenURL != "" {
			return p.AuthURL, p.TokenURL, p.UserInfoURL, scopes, nil
		}
		if p.Issuer == "" {
			return "", "", "", nil, fmt.Errorf("oidc provider %q requires issuer or explicit auth_url/token_url", p.ID)
		}
		doc, derr := am.resolveOIDCDiscovery(ctx, p.Issuer)
		if derr != nil {
			return "", "", "", nil, derr
		}
		return firstNonEmpty(p.AuthURL, doc.AuthorizationEndpoint),
			firstNonEmpty(p.TokenURL, doc.TokenEndpoint),
			firstNonEmpty(p.UserInfoURL, doc.UserInfoEndpoint),
			scopes, nil

	case "github":
		if len(scopes) == 0 {
			scopes = []string{"read:user", "user:email"}
		}
		return firstNonEmpty(p.AuthURL, "https://github.com/login/oauth/authorize"),
			firstNonEmpty(p.TokenURL, "https://github.com/login/oauth/access_token"),
			firstNonEmpty(p.UserInfoURL, "https://api.github.com/user"),
			scopes, nil

	case "feishu", "lark":
		base := strings.TrimRight(p.BaseURL, "/")
		if base == "" {
			if p.Type == "lark" {
				base = "https://open.larksuite.com"
			} else {
				base = "https://open.feishu.cn"
			}
		}
		return firstNonEmpty(p.AuthURL, base+"/open-apis/authen/v1/authorize"),
			firstNonEmpty(p.TokenURL, base+"/open-apis/authen/v2/oauth/token"),
			firstNonEmpty(p.UserInfoURL, base+"/open-apis/authen/v1/user_info"),
			scopes, nil

	case "dingtalk":
		if len(scopes) == 0 {
			scopes = []string{"openid"}
		}
		apiBase := strings.TrimRight(firstNonEmpty(p.BaseURL, "https://api.dingtalk.com"), "/")
		return firstNonEmpty(p.AuthURL, "https://login.dingtalk.com/oauth2/auth"),
			firstNonEmpty(p.TokenURL, apiBase+"/v1.0/oauth2/userAccessToken"),
			firstNonEmpty(p.UserInfoURL, apiBase+"/v1.0/contact/users/me"),
			scopes, nil

	default: // generic "oauth2"
		if p.AuthURL == "" || p.TokenURL == "" {
			return "", "", "", nil, fmt.Errorf("oauth2 provider %q requires auth_url and token_url", p.ID)
		}
		return p.AuthURL, p.TokenURL, p.UserInfoURL, scopes, nil
	}
}

func (am *AuthManager) callbackURLFor(r *http.Request, p *OAuthProviderCfg) string {
	if p.RedirectURI != "" {
		return p.RedirectURI
	}
	base := am.PublicBaseURL
	if base == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		base = scheme + "://" + host
	}
	return base + "/api/auth/callback/" + url.PathEscape(p.ID)
}

func randomURLSafe(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func pkceS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (am *AuthManager) saveState(entry oauthStateEntry) string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	state := hex.EncodeToString(buf[:])
	entry.CreatedAt = time.Now()
	am.stateMu.Lock()
	// Sweep expired states (>10 minutes)
	cutoff := time.Now().Add(-10 * time.Minute)
	for k, v := range am.states {
		if v.CreatedAt.Before(cutoff) {
			delete(am.states, k)
		}
	}
	am.states[state] = entry
	am.stateMu.Unlock()
	return state
}

func (am *AuthManager) consumeState(state, providerID string) (oauthStateEntry, bool) {
	am.stateMu.Lock()
	entry, ok := am.states[state]
	if ok {
		delete(am.states, state)
	}
	am.stateMu.Unlock()
	if !ok || entry.ProviderID != providerID || time.Since(entry.CreatedAt) > 10*time.Minute {
		return oauthStateEntry{}, false
	}
	return entry, true
}

func (am *AuthManager) exchangeCodeAndFetchUser(ctx context.Context, p *OAuthProviderCfg, code, redirectURI, codeVerifier string) (*AuthUser, error) {
	_, tokenURL, userInfoURL, _, err := am.resolveProviderEndpoints(ctx, p)
	if err != nil {
		return nil, err
	}
	switch p.Type {
	case "dingtalk":
		return am.exchangeDingTalk(ctx, p, tokenURL, userInfoURL, code)
	case "feishu", "lark":
		return am.exchangeFeishu(ctx, p, tokenURL, userInfoURL, code, redirectURI)
	case "github":
		return am.exchangeGitHub(ctx, p, tokenURL, userInfoURL, code, redirectURI)
	default: // oidc, google, oauth2
		return am.exchangeStandardOIDC(ctx, p, tokenURL, userInfoURL, code, redirectURI, codeVerifier)
	}
}

func (am *AuthManager) exchangeDingTalk(ctx context.Context, p *OAuthProviderCfg, tokenURL, userInfoURL, code string) (*AuthUser, error) {
	reqBody, _ := json.Marshal(map[string]string{
		"clientId":     p.ClientID,
		"clientSecret": p.ClientSecret,
		"code":         code,
		"grantType":    "authorization_code",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := am.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("dingtalk token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dingtalk token error (%d): %s", resp.StatusCode, string(body))
	}
	var tokResp struct {
		AccessToken string `json:"accessToken"`
		Code        string `json:"code"`
		Message     string `json:"message"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil || tokResp.AccessToken == "" {
		return nil, fmt.Errorf("dingtalk token missing accessToken: %s", string(body))
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, err
	}
	uReq.Header.Set("x-acs-dingtalk-access-token", tokResp.AccessToken)
	uReq.Header.Set("Accept", "application/json")
	uResp, err := am.httpClient.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("dingtalk userinfo request: %w", err)
	}
	defer uResp.Body.Close()
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	if uResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dingtalk userinfo error (%d): %s", uResp.StatusCode, string(uBody))
	}
	var dtUser struct {
		Nick      string `json:"nick"`
		UnionID   string `json:"unionId"`
		OpenID    string `json:"openId"`
		Email     string `json:"email"`
		Mobile    string `json:"mobile"`
		AvatarURL string `json:"avatarUrl"`
	}
	if err := json.Unmarshal(uBody, &dtUser); err != nil {
		return nil, fmt.Errorf("decode dingtalk userinfo: %w", err)
	}
	sub := firstNonEmpty(dtUser.UnionID, dtUser.OpenID)
	if sub == "" {
		return nil, fmt.Errorf("dingtalk userinfo missing unionId/openId")
	}
	return &AuthUser{
		Provider: p.ID,
		Sub:      sub,
		UnionID:  dtUser.UnionID,
		OpenID:   dtUser.OpenID,
		Email:    dtUser.Email,
		Username: firstNonEmpty(dtUser.Nick, dtUser.UnionID),
		Name:     firstNonEmpty(dtUser.Nick, dtUser.Email, sub),
		Avatar:   dtUser.AvatarURL,
	}, nil
}

func (am *AuthManager) exchangeFeishu(ctx context.Context, p *OAuthProviderCfg, tokenURL, userInfoURL, code, redirectURI string) (*AuthUser, error) {
	reqBody, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     p.ClientID,
		"client_secret": p.ClientSecret,
		"code":          code,
		"redirect_uri":  redirectURI,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	resp, err := am.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("feishu token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feishu token error (%d): %s", resp.StatusCode, string(body))
	}
	var tokResp struct {
		Code        int    `json:"code"`
		Error       string `json:"error"`
		AccessToken string `json:"access_token"`
		Data        struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return nil, fmt.Errorf("decode feishu token: %w", err)
	}
	accessToken := firstNonEmpty(tokResp.AccessToken, tokResp.Data.AccessToken)
	if accessToken == "" {
		return nil, fmt.Errorf("feishu token missing access_token: %s", string(body))
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, err
	}
	uReq.Header.Set("Authorization", "Bearer "+accessToken)
	uReq.Header.Set("Accept", "application/json")
	uResp, err := am.httpClient.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("feishu userinfo request: %w", err)
	}
	defer uResp.Body.Close()
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	if uResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feishu userinfo error (%d): %s", uResp.StatusCode, string(uBody))
	}
	var fsResp struct {
		Code int `json:"code"`
		Data struct {
			Name            string `json:"name"`
			EnName          string `json:"en_name"`
			Email           string `json:"email"`
			EnterpriseEmail string `json:"enterprise_email"`
			UnionID         string `json:"union_id"`
			OpenID          string `json:"open_id"`
			UserID          string `json:"user_id"`
			AvatarURL       string `json:"avatar_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(uBody, &fsResp); err != nil {
		return nil, fmt.Errorf("decode feishu userinfo: %w", err)
	}
	d := fsResp.Data
	sub := firstNonEmpty(d.UnionID, d.OpenID, d.UserID)
	if sub == "" {
		return nil, fmt.Errorf("feishu userinfo missing union_id/open_id")
	}
	email := firstNonEmpty(d.EnterpriseEmail, d.Email)
	return &AuthUser{
		Provider: p.ID,
		Sub:      sub,
		UnionID:  d.UnionID,
		OpenID:   d.OpenID,
		UserID:   d.UserID,
		Email:    email,
		Username: firstNonEmpty(d.EnName, d.Name, d.UserID, sub),
		Name:     firstNonEmpty(d.Name, d.EnName, email, sub),
		Avatar:   d.AvatarURL,
	}, nil
}

func (am *AuthManager) exchangeGitHub(ctx context.Context, p *OAuthProviderCfg, tokenURL, userInfoURL, code, redirectURI string) (*AuthUser, error) {
	form := url.Values{
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := am.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github token error (%d): %s", resp.StatusCode, string(body))
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil || tokResp.AccessToken == "" {
		return nil, fmt.Errorf("github token missing access_token: %s", string(body))
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, err
	}
	uReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
	uReq.Header.Set("Accept", "application/vnd.github+json")
	uReq.Header.Set("User-Agent", "wasmany-server")
	uResp, err := am.httpClient.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("github user request: %w", err)
	}
	defer uResp.Body.Close()
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	if uResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github user error (%d): %s", uResp.StatusCode, string(uBody))
	}
	var ghUser struct {
		ID        json.Number `json:"id"`
		Login     string      `json:"login"`
		Name      string      `json:"name"`
		Email     string      `json:"email"`
		AvatarURL string      `json:"avatar_url"`
	}
	dec := json.NewDecoder(bytes.NewReader(uBody))
	dec.UseNumber()
	if err := dec.Decode(&ghUser); err != nil {
		return nil, fmt.Errorf("decode github user: %w", err)
	}
	email := ghUser.Email
	// If primary email is private, query /user/emails
	if email == "" {
		emailsURL := strings.TrimRight(userInfoURL, "/") + "/emails"
		eReq, err := http.NewRequestWithContext(ctx, http.MethodGet, emailsURL, nil)
		if err == nil {
			eReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
			eReq.Header.Set("Accept", "application/vnd.github+json")
			eReq.Header.Set("User-Agent", "wasmany-server")
			if eResp, eerr := am.httpClient.Do(eReq); eerr == nil {
				defer eResp.Body.Close()
				if eResp.StatusCode == http.StatusOK {
					var list []struct {
						Email    string `json:"email"`
						Primary  bool   `json:"primary"`
						Verified bool   `json:"verified"`
					}
					if json.NewDecoder(io.LimitReader(eResp.Body, 256<<10)).Decode(&list) == nil {
						for _, item := range list {
							if item.Primary && item.Verified {
								email = item.Email
								break
							}
						}
						if email == "" {
							for _, item := range list {
								if item.Verified {
									email = item.Email
									break
								}
							}
						}
					}
				}
			}
		}
	}
	sub := firstNonEmpty(ghUser.ID.String(), ghUser.Login)
	return &AuthUser{
		Provider: p.ID,
		Sub:      sub,
		Email:    email,
		Username: ghUser.Login,
		Name:     firstNonEmpty(ghUser.Name, ghUser.Login, sub),
		Avatar:   ghUser.AvatarURL,
	}, nil
}

func (am *AuthManager) exchangeStandardOIDC(ctx context.Context, p *OAuthProviderCfg, tokenURL, userInfoURL, code, redirectURI, codeVerifier string) (*AuthUser, error) {
	form := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {redirectURI},
		"client_id":    {p.ClientID},
	}
	if p.ClientSecret != "" {
		form.Set("client_secret", p.ClientSecret)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := am.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oidc token error (%d): %s", resp.StatusCode, string(body))
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return nil, fmt.Errorf("decode oidc token: %w", err)
	}

	claims := map[string]any{}
	// 1. Parse id_token claims if returned (trusted because it arrived directly over TLS from token_endpoint)
	if tokResp.IDToken != "" {
		if parts := strings.Split(tokResp.IDToken, "."); len(parts) == 3 {
			if raw, derr := base64.RawURLEncoding.DecodeString(parts[1]); derr == nil {
				_ = json.Unmarshal(raw, &claims)
			}
		}
	}
	// 2. Supplement/override with userinfo_endpoint when available
	if userInfoURL != "" && tokResp.AccessToken != "" {
		uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
		if err == nil {
			uReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
			uReq.Header.Set("Accept", "application/json")
			if uResp, uerr := am.httpClient.Do(uReq); uerr == nil {
				defer uResp.Body.Close()
				if uResp.StatusCode == http.StatusOK {
					var ui map[string]any
					if json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&ui) == nil {
						for k, v := range ui {
							if v != nil {
								claims[k] = v
							}
						}
					}
				}
			}
		}
	}

	strClaim := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := claims[k]; ok && v != nil {
				switch s := v.(type) {
				case string:
					if strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				case float64:
					return fmt.Sprintf("%.0f", s)
				}
			}
		}
		return ""
	}
	sub := strClaim("sub", "id", "user_id", "union_id", "unionId", "open_id", "openId")
	email := strClaim("email", "mail")
	username := strClaim("preferred_username", "username", "login", "nickname", "nick")
	name := firstNonEmpty(strClaim("name", "displayName", "nick"), username, email, sub)
	if sub == "" && email == "" && username == "" {
		return nil, fmt.Errorf("oidc/oauth2 response did not contain recognizable user claims")
	}
	if sub == "" {
		sub = firstNonEmpty(email, username)
	}
	return &AuthUser{
		Provider: p.ID,
		Sub:      sub,
		UnionID:  strClaim("union_id", "unionId"),
		OpenID:   strClaim("open_id", "openId"),
		UserID:   strClaim("user_id", "userId"),
		Email:    email,
		Username: username,
		Name:     name,
		Avatar:   strClaim("picture", "avatar", "avatar_url", "avatarUrl"),
	}, nil
}

// =========================================================================
// HTTP Handlers (/api/auth/*)
// =========================================================================

func (am *AuthManager) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/auth/status", am.handleStatus)
	mux.HandleFunc("/api/auth/me", am.handleMe)
	mux.HandleFunc("/api/auth/logout", am.handleLogout)
	mux.HandleFunc("/api/auth/login/", am.handleLogin)
	mux.HandleFunc("/api/auth/callback/", am.handleCallback)
}

func (am *AuthManager) publicProviders() []map[string]string {
	out := make([]map[string]string, 0, len(am.providerOrder))
	for _, id := range am.providerOrder {
		p := am.providers[id]
		out = append(out, map[string]string{
			"id":   p.ID,
			"type": p.Type,
			"name": p.Name,
		})
	}
	return out
}

func setAuthCORS(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func (am *AuthManager) handleStatus(w http.ResponseWriter, r *http.Request) {
	if setAuthCORS(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	resp := map[string]any{
		"enabled":       am.Enabled,
		"providers":     am.publicProviders(),
		"authenticated": false,
		"relayAllowed":  !am.Enabled,
	}
	if am.Enabled {
		if tok := ExtractRequestToken(r); tok != "" {
			if user, err := am.VerifyToken(tok); err == nil {
				allowed, reason := am.CheckRelayWhitelist(user)
				resp["authenticated"] = true
				resp["user"] = user
				resp["relayAllowed"] = allowed
				if reason != "" {
					resp["relayReason"] = reason
				}
			}
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (am *AuthManager) handleMe(w http.ResponseWriter, r *http.Request) {
	if setAuthCORS(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if !am.Enabled {
		_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false, "relayAllowed": true})
		return
	}
	tok := ExtractRequestToken(r)
	user, err := am.VerifyToken(tok)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	allowed, reason := am.CheckRelayWhitelist(user)
	out := map[string]any{
		"enabled":      true,
		"user":         user,
		"relayAllowed": allowed,
	}
	if reason != "" {
		out["relayReason"] = reason
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (am *AuthManager) handleLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (am *AuthManager) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !am.Enabled {
		http.Error(w, "OAuth authentication is not enabled on this server", http.StatusNotFound)
		return
	}
	providerID := strings.TrimPrefix(r.URL.Path, "/api/auth/login/")
	providerID = strings.Trim(providerID, "/")
	p, ok := am.providers[providerID]
	if !ok {
		http.Error(w, "unknown auth provider: "+providerID, http.StatusNotFound)
		return
	}
	authURL, _, _, scopes, err := am.resolveProviderEndpoints(r.Context(), p)
	if err != nil {
		http.Error(w, "provider discovery failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	redirectURI := am.callbackURLFor(r, p)
	verifier := ""
	usePKCE := !p.DisablePKCE && (p.Type == "oidc" || p.Type == "google")
	if usePKCE {
		verifier = randomURLSafe(32)
	}
	state := am.saveState(oauthStateEntry{
		ProviderID:   p.ID,
		CodeVerifier: verifier,
		RedirectURI:  redirectURI,
		ReturnTo:     r.URL.Query().Get("return_to"),
	})

	u, err := url.Parse(authURL)
	if err != nil {
		http.Error(w, "invalid provider auth_url", http.StatusInternalServerError)
		return
	}
	q := u.Query()
	switch p.Type {
	case "dingtalk":
		q.Set("client_id", p.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("scope", strings.Join(scopes, " "))
		q.Set("prompt", "consent")
		q.Set("state", state)
		if p.CorpID != "" {
			q.Set("corpId", p.CorpID)
		}
	case "feishu", "lark":
		q.Set("client_id", p.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("state", state)
		if len(scopes) > 0 {
			q.Set("scope", strings.Join(scopes, " "))
		}
	default: // oidc, google, github, oauth2
		q.Set("client_id", p.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("state", state)
		if len(scopes) > 0 {
			q.Set("scope", strings.Join(scopes, " "))
		}
		if usePKCE {
			q.Set("code_challenge", pkceS256(verifier))
			q.Set("code_challenge_method", "S256")
		}
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (am *AuthManager) handleCallback(w http.ResponseWriter, r *http.Request) {
	if !am.Enabled {
		http.Error(w, "OAuth authentication is not enabled", http.StatusNotFound)
		return
	}
	providerID := strings.TrimPrefix(r.URL.Path, "/api/auth/callback/")
	providerID = strings.Trim(providerID, "/")
	p, ok := am.providers[providerID]
	if !ok {
		writeAuthCallbackHTML(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown provider: " + providerID})
		return
	}
	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		desc := strings.TrimSpace(r.URL.Query().Get("error_description"))
		writeAuthCallbackHTML(w, http.StatusBadRequest, map[string]any{"ok": false, "error": firstNonEmpty(desc, errParam)})
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	// DingTalk returns ?authCode=..., standard OAuth2/OIDC/Feishu/GitHub return ?code=...
	code := firstNonEmpty(strings.TrimSpace(r.URL.Query().Get("code")), strings.TrimSpace(r.URL.Query().Get("authCode")))
	if state == "" || code == "" {
		writeAuthCallbackHTML(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "missing state or authorization code"})
		return
	}
	st, ok := am.consumeState(state, p.ID)
	if !ok {
		writeAuthCallbackHTML(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid or expired OAuth state"})
		return
	}
	user, err := am.exchangeCodeAndFetchUser(r.Context(), p, code, st.RedirectURI, st.CodeVerifier)
	if err != nil {
		log.Printf("[auth] callback exchange failed provider=%s err=%v", p.ID, err)
		writeAuthCallbackHTML(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	allowed, reason := am.CheckRelayWhitelist(user)
	token, exp, err := am.IssueToken(*user)
	if err != nil {
		writeAuthCallbackHTML(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "failed to issue bearer token"})
		return
	}
	log.Printf("[auth] login ok provider=%s user=%s sub=%s relayAllowed=%v",
		p.ID, firstNonEmpty(user.Email, user.Username, user.Name), user.Sub, allowed)

	payload := map[string]any{
		"ok":           true,
		"token":        token,
		"expiresAt":    exp.UTC().Format(time.RFC3339),
		"user":         user,
		"relayAllowed": allowed,
		"relayReason":  reason,
	}
	// If client requested JSON directly (e.g. automated tests / CLI), return JSON.
	if strings.Contains(r.Header.Get("Accept"), "application/json") && !strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
	writeAuthCallbackHTML(w, http.StatusOK, payload)
}

func writeAuthCallbackHTML(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	jsonBytes, _ := json.Marshal(payload)
	// Prevent </script> breakout inside inline JS
	safeJSON := strings.ReplaceAll(string(jsonBytes), "</", `<\/`)
	title := "WasmAny Login"
	msg := "Authentication succeeded. Returning to WasmAny..."
	if ok, _ := payload["ok"].(bool); !ok {
		errStr, _ := payload["error"].(string)
		msg = "Authentication failed: " + html.EscapeString(errStr)
	}
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>%s</title>
<style>body{font-family:system-ui,-apple-system,sans-serif;background:#0b1020;color:#e2e8f0;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0}
.box{background:#111827;border:1px solid #1f2937;border-radius:14px;padding:24px 28px;max-width:440px;text-align:center}
h3{margin:0 0 8px;font-size:16px}p{margin:0;font-size:13px;color:#94a3b8;word-break:break-word}</style>
</head>
<body><div class="box"><h3>%s</h3><p>%s</p></div>
<script>
(function(){
  var data = %s;
  data.type = 'wasmany-auth';
  try {
    if (data.ok && data.token) {
      localStorage.setItem('wasmany_auth_token', data.token);
    }
  } catch (e) {}
  try {
    if (window.opener && !window.opener.closed) {
      window.opener.postMessage(data, window.location.origin);
      setTimeout(function(){ window.close(); }, 350);
      return;
    }
  } catch (e) {}
  if (data.ok) {
    setTimeout(function(){ window.location.replace('/'); }, 500);
  }
})();
</script>
</body></html>`, title, title, msg, safeJSON)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
