package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/playstore"
)

func registerPlayStoreRoutes(mux *http.ServeMux, playMgr *playstore.Manager, authMgr *AuthManager, setAPICORS func(http.ResponseWriter, *http.Request) bool) {
	if playMgr == nil {
		return
	}

	requireRelayAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if authMgr == nil {
			return true
		}
		if _, status, msg := authMgr.AuthorizeRelay(r); status != 0 {
			if status == http.StatusUnauthorized {
				w.Header().Set("WWW-Authenticate", `Bearer realm="wasmany"`)
			}
			http.Error(w, msg, status)
			return false
		}
		return true
	}

	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("/api/play/accounts", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		accounts, activeID := playMgr.ListAccounts()
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts":        accounts,
			"active_id":       activeID,
			"device_profiles": playstore.BuiltinDeviceProfiles,
		})
	})

	mux.HandleFunc("/api/play/accounts/login", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req playstore.LoginRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON request: " + err.Error()})
			return
		}
		acc, err := playMgr.Login(r.Context(), req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		accounts, activeID := playMgr.ListAccounts()
		writeJSON(w, http.StatusOK, map[string]any{
			"account":   acc,
			"accounts":  accounts,
			"active_id": activeID,
		})
	})

	mux.HandleFunc("/api/play/accounts/switch", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			AccountID string `json:"account_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}
		acc, err := playMgr.SwitchAccount(strings.TrimSpace(body.AccountID))
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		accounts, activeID := playMgr.ListAccounts()
		writeJSON(w, http.StatusOK, map[string]any{
			"account":   acc,
			"accounts":  accounts,
			"active_id": activeID,
		})
	})

	mux.HandleFunc("/api/play/accounts/", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/play/accounts/")
		if id == "" || id == "login" || id == "switch" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodDelete {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := playMgr.RemoveAccount(id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		accounts, activeID := playMgr.ListAccounts()
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts":  accounts,
			"active_id": activeID,
		})
	})

	mux.HandleFunc("/api/play/catalog", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		q := r.URL.Query().Get("q")
		accID := r.URL.Query().Get("account_id")
		apps := playMgr.SearchCatalog(r.Context(), q, accID)
		writeJSON(w, http.StatusOK, map[string]any{"apps": apps})
	})

	mux.HandleFunc("/api/play/download-aab", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		if !requireRelayAuth(w, r) {
			return
		}
		var req playstore.DownloadRequest
		if r.Method == http.MethodGet {
			req.AccountID = r.URL.Query().Get("account_id")
			req.PackageName = r.URL.Query().Get("package_name")
			req.DirectURL = r.URL.Query().Get("direct_url")
			if vc, err := strconv.Atoi(r.URL.Query().Get("version_code")); err == nil {
				req.VersionCode = vc
			}
		} else if r.Method == http.MethodPost {
			if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
				return
			}
		} else {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		res, err := playMgr.DownloadAAB(r.Context(), req)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+res.FileName+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(res.AABBytes)))
		w.Header().Set("X-Play-Account-Id", res.Account.ID)
		w.Header().Set("X-Play-Account-Email", res.Account.Email)
		w.Header().Set("X-Play-Package", res.PackageName)
		w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, X-Play-Account-Id, X-Play-Account-Email, X-Play-Package")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.AABBytes)
	})
}
