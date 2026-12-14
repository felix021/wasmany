package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func makeUnsignedTestJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func TestAuthDisabledAllowsRelay(t *testing.T) {
	am, err := newAuthManager(AuthConfig{Enabled: false})
	if err != nil {
		t.Fatalf("newAuthManager: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	if _, status, msg := am.AuthorizeRelay(req); status != 0 {
		t.Fatalf("expected auth disabled to allow relay, got %d %s", status, msg)
	}
}

func TestAuthBearerTokenAndWhitelistEnforcement(t *testing.T) {
	am, err := newAuthManager(AuthConfig{
		Enabled:     true,
		TokenSecret: "test-secret-key-32-bytes-minimum!!",
		Providers: []OAuthProviderCfg{
			{ID: "dingtalk", Type: "dingtalk", ClientID: "dt-id", ClientSecret: "dt-sec"},
			{ID: "github", Type: "github", ClientID: "gh-id", ClientSecret: "gh-sec"},
		},
		Whitelist: RelayWhitelistConfig{
			Emails:    []string{"alice@example.com", "*@corp.example.org"},
			Subjects:  []string{"dingtalk:union-allowed-1"},
			Usernames: []string{"github:octocat"},
		},
		StaticTokens: []StaticTokenConfig{
			{Token: "ci-static-token-xyz", Subject: "ci-bot"},
		},
	})
	if err != nil {
		t.Fatalf("newAuthManager: %v", err)
	}

	// 1. Missing token -> 401
	reqNoTok := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	if _, st, _ := am.AuthorizeRelay(reqNoTok); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", st)
	}

	// 2. Tampered token -> 401
	reqBadTok := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	reqBadTok.Header.Set("Authorization", "Bearer a.b.c")
	if _, st, _ := am.AuthorizeRelay(reqBadTok); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered token, got %d", st)
	}

	// 3. Authenticated user NOT in whitelist -> 403
	tokDenied, _, err := am.IssueToken(AuthUser{Provider: "dingtalk", Sub: "union-stranger", UnionID: "union-stranger", Email: "stranger@other.net"})
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	reqDenied := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	reqDenied.Header.Set("Authorization", "Bearer "+tokDenied)
	if _, st, _ := am.AuthorizeRelay(reqDenied); st != http.StatusForbidden {
		t.Fatalf("expected 403 for non-whitelisted user, got %d", st)
	}

	// 4. Whitelisted by provider:unionId via Sec-WebSocket-Protocol -> allowed
	tokDT, _, _ := am.IssueToken(AuthUser{Provider: "dingtalk", Sub: "union-allowed-1", UnionID: "union-allowed-1", Name: "Alice"})
	reqWS := httptest.NewRequest(http.MethodGet, "/api/net?proto=tcp&host=example.com&port=22", nil)
	reqWS.Header.Set("Sec-WebSocket-Protocol", "wasmany-v1, bearer."+tokDT)
	if u, st, msg := am.AuthorizeRelay(reqWS); st != 0 || u == nil || u.UnionID != "union-allowed-1" {
		t.Fatalf("expected DingTalk whitelisted WS user allowed, got st=%d msg=%q u=%+v", st, msg, u)
	}

	// 5. Whitelisted by wildcard email domain -> allowed
	tokCorp, _, _ := am.IssueToken(AuthUser{Provider: "oidc", Sub: "u2", Email: "bob@corp.example.org"})
	reqCorp := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	reqCorp.Header.Set("Authorization", "Bearer "+tokCorp)
	if _, st, msg := am.AuthorizeRelay(reqCorp); st != 0 {
		t.Fatalf("expected wildcard domain user allowed, got %d %s", st, msg)
	}

	// 6. Whitelisted by provider:username -> allowed
	tokGH, _, _ := am.IssueToken(AuthUser{Provider: "github", Sub: "42", Username: "OctoCat"})
	reqGH := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	reqGH.Header.Set("Authorization", "Bearer "+tokGH)
	if _, st, msg := am.AuthorizeRelay(reqGH); st != 0 {
		t.Fatalf("expected github username allowed, got %d %s", st, msg)
	}

	// 7. Static token -> allowed
	reqStatic := httptest.NewRequest(http.MethodGet, "/api/net?proto=udp", nil)
	reqStatic.Header.Set("Authorization", "Bearer ci-static-token-xyz")
	if _, st, msg := am.AuthorizeRelay(reqStatic); st != 0 {
		t.Fatalf("expected static token allowed, got %d %s", st, msg)
	}

	// 8. Fail-closed when whitelist is empty
	amEmpty, err := newAuthManager(AuthConfig{
		Enabled:     true,
		TokenSecret: "secret-empty-wl",
		Providers:   []OAuthProviderCfg{{ID: "oidc", Type: "oidc", ClientID: "cid", AuthURL: "https://a", TokenURL: "https://t"}},
	})
	if err != nil {
		t.Fatalf("newAuthManager empty wl: %v", err)
	}
	tokAny, _, _ := amEmpty.IssueToken(AuthUser{Provider: "oidc", Sub: "u1", Email: "anyone@example.com"})
	reqEmpty := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
	reqEmpty.Header.Set("Authorization", "Bearer "+tokAny)
	if _, st, _ := amEmpty.AuthorizeRelay(reqEmpty); st != http.StatusForbidden {
		t.Fatalf("expected empty whitelist to fail-closed with 403, got %d", st)
	}
}

func TestOAuthFlowsAllProviders(t *testing.T) {
	// Mock Identity Provider serving OIDC discovery, DingTalk v2, Feishu, and GitHub endpoints
	var idp *httptest.Server
	idp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		// Standard OIDC
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": idp.URL + "/oidc/authorize",
				"token_endpoint":         idp.URL + "/oidc/token",
				"userinfo_endpoint":      idp.URL + "/oidc/userinfo",
			})
		case "/oidc/token":
			_ = r.ParseForm()
			if r.Form.Get("code_verifier") == "" {
				http.Error(w, "missing PKCE code_verifier", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": "oidc-at-123",
				"id_token": makeUnsignedTestJWT(map[string]any{
					"sub":   "oidc-sub-001",
					"email": "alice@example.com",
					"name":  "Alice OIDC",
				}),
			})
		case "/oidc/userinfo":
			if r.Header.Get("Authorization") != "Bearer oidc-at-123" {
				http.Error(w, "bad token", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"sub":                "oidc-sub-001",
				"email":              "alice@example.com",
				"preferred_username": "alice",
				"name":               "Alice OIDC",
			})

		// DingTalk v2
		case "/v1.0/oauth2/userAccessToken":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["clientId"] != "dt-client" || req["grantType"] != "authorization_code" {
				http.Error(w, "bad dingtalk token req", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accessToken": "dt-at-999",
				"expireIn":    7200,
			})
		case "/v1.0/contact/users/me":
			if r.Header.Get("x-acs-dingtalk-access-token") != "dt-at-999" {
				http.Error(w, "missing dingtalk header", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"nick":    "DingUser",
				"unionId": "dt-union-777",
				"openId":  "dt-open-777",
				"email":   "ding@example.com",
			})

		// Feishu
		case "/open-apis/authen/v2/oauth/token":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["client_id"] != "fs-client" || req["grant_type"] != "authorization_code" {
				http.Error(w, "bad feishu token req", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":         0,
				"access_token": "fs-at-888",
			})
		case "/open-apis/authen/v1/user_info":
			if r.Header.Get("Authorization") != "Bearer fs-at-888" {
				http.Error(w, "bad feishu token", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]string{
					"name":             "FeishuUser",
					"en_name":          "feishu_user",
					"enterprise_email": "feishu@example.com",
					"union_id":         "on_feishu_555",
					"open_id":          "ou_feishu_555",
				},
			})

		// GitHub
		case "/github/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "gh-at-444"})
		case "/github/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 12345, "login": "octocat", "name": "The Octocat"})
		case "/github/user/emails":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"email": "octocat@github.example", "primary": true, "verified": true},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()

	am, err := newAuthManager(AuthConfig{
		Enabled:       true,
		PublicBaseURL: "https://wasmany.test",
		TokenSecret:   "integration-test-secret",
		Providers: []OAuthProviderCfg{
			{ID: "corp-oidc", Type: "oidc", Issuer: idp.URL, ClientID: "oidc-client", ClientSecret: "oidc-sec"},
			{ID: "dingtalk", Type: "dingtalk", BaseURL: idp.URL, AuthURL: idp.URL + "/dt/auth", ClientID: "dt-client", ClientSecret: "dt-sec"},
			{ID: "feishu", Type: "feishu", BaseURL: idp.URL, ClientID: "fs-client", ClientSecret: "fs-sec"},
			{ID: "github", Type: "github", AuthURL: idp.URL + "/github/auth", TokenURL: idp.URL + "/github/token", UserInfoURL: idp.URL + "/github/user", ClientID: "gh-client", ClientSecret: "gh-sec"},
		},
		Whitelist: RelayWhitelistConfig{
			Emails:    []string{"alice@example.com", "feishu@example.com"},
			Subjects:  []string{"dingtalk:dt-union-777"},
			Usernames: []string{"github:octocat"},
		},
	})
	if err != nil {
		t.Fatalf("newAuthManager: %v", err)
	}

	mux := http.NewServeMux()
	am.RegisterRoutes(mux)

	runFlow := func(providerID, codeParam string) {
		t.Helper()
		// Step 1: GET /api/auth/login/{provider}
		loginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login/"+providerID, nil)
		loginRec := httptest.NewRecorder()
		mux.ServeHTTP(loginRec, loginReq)
		if loginRec.Code != http.StatusFound {
			t.Fatalf("[%s] login expected 302, got %d: %s", providerID, loginRec.Code, loginRec.Body.String())
		}
		loc, err := url.Parse(loginRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("[%s] bad redirect Location: %v", providerID, err)
		}
		state := loc.Query().Get("state")
		if state == "" {
			t.Fatalf("[%s] missing state in redirect URL: %s", providerID, loc)
		}
		if providerID == "corp-oidc" && loc.Query().Get("code_challenge_method") != "S256" {
			t.Fatalf("[%s] expected PKCE S256 in OIDC redirect URL", providerID)
		}

		// Step 2: GET /api/auth/callback/{provider}?code=...&state=...
		cbURL := "/api/auth/callback/" + providerID + "?" + codeParam + "=mock-code-123&state=" + url.QueryEscape(state)
		cbReq := httptest.NewRequest(http.MethodGet, cbURL, nil)
		cbReq.Header.Set("Accept", "application/json")
		cbRec := httptest.NewRecorder()
		mux.ServeHTTP(cbRec, cbReq)
		if cbRec.Code != http.StatusOK {
			t.Fatalf("[%s] callback expected 200, got %d: %s", providerID, cbRec.Code, cbRec.Body.String())
		}
		var cbResp struct {
			OK           bool     `json:"ok"`
			Token        string   `json:"token"`
			RelayAllowed bool     `json:"relayAllowed"`
			User         AuthUser `json:"user"`
		}
		if err := json.Unmarshal(cbRec.Body.Bytes(), &cbResp); err != nil {
			t.Fatalf("[%s] decode callback json: %v", providerID, err)
		}
		if !cbResp.OK || cbResp.Token == "" || !cbResp.RelayAllowed {
			t.Fatalf("[%s] expected ok+token+relayAllowed, got %+v", providerID, cbResp)
		}

		// Step 3: Verify Bearer token works on AuthorizeRelay and /api/auth/me
		relayReq := httptest.NewRequest(http.MethodGet, "/api/fetch?url=https://example.com", nil)
		relayReq.Header.Set("Authorization", "Bearer "+cbResp.Token)
		if _, st, msg := am.AuthorizeRelay(relayReq); st != 0 {
			t.Fatalf("[%s] AuthorizeRelay failed: %d %s", providerID, st, msg)
		}

		meReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		meReq.Header.Set("Authorization", "Bearer "+cbResp.Token)
		meRec := httptest.NewRecorder()
		mux.ServeHTTP(meRec, meReq)
		if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"relayAllowed":true`) {
			t.Fatalf("[%s] /api/auth/me failed: %d %s", providerID, meRec.Code, meRec.Body.String())
		}
	}

	runFlow("corp-oidc", "code")
	runFlow("dingtalk", "authCode") // DingTalk returns authCode
	runFlow("feishu", "code")
	runFlow("github", "code")
}
