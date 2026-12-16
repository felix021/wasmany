package playstore

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	androidrt "github.com/felix021/wasmany/pkg/android/rt"
)

func buildMinimalAPK(t *testing.T, pkg string) []byte {
	t.Helper()
	root := &dex.XMLNode{
		Tag: "manifest",
		Attrs: map[string]dex.XMLAttr{
			"package": {Name: "package", RawValue: pkg, DataType: 0x03},
		},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(dex.EncodeAXML(root))
	aw, _ := zw.Create("assets/account.txt")
	_, _ = aw.Write([]byte("bundled-for-" + pkg))
	_ = zw.Close()
	return buf.Bytes()
}

func TestMultiAccountLoginSwitchVaultAndAABDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repo/demo.apk":
			_, _ = w.Write(buildMinimalAPK(t, "org.example.multiaccount"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	vaultFile := filepath.Join(t.TempDir(), "play-accounts.enc")
	mgr := NewManager(func() *http.Client { return srv.Client() }, vaultFile, "unit-test-key")

	ctx := context.Background()
	acc1, err := mgr.Login(ctx, LoginRequest{
		Email:           "dev.us@example.org",
		DisplayName:     "US Dev Account",
		AuthMode:        ModeOpenStore,
		DeviceProfileID: "pixel8_arm64",
		Locale:          "en_US",
	})
	if err != nil {
		t.Fatalf("login acc1: %v", err)
	}
	acc2, err := mgr.Login(ctx, LoginRequest{
		Email:           "qa.sg@example.org",
		DisplayName:     "SG QA Account",
		AuthMode:        ModeGoogleAAS,
		AASToken:        "aas_et/test_token_sg",
		GSFID:           "3a1b2c3d4e5f6071",
		DeviceProfileID: "chromebook_x86_64",
		Locale:          "zh_CN",
	})
	if err != nil {
		t.Fatalf("login acc2: %v", err)
	}

	list, active := mgr.ListAccounts()
	if len(list) != 2 {
		t.Fatalf("expected 2 logged-in accounts, got %d", len(list))
	}
	if active != acc2.ID {
		t.Fatalf("expected active account %s, got %s", acc2.ID, active)
	}

	// Switch back to account #1
	switched, err := mgr.SwitchAccount(acc1.ID)
	if err != nil || !switched.Active {
		t.Fatalf("SwitchAccount failed: %v", err)
	}

	// Download AAB under account #1
	res, err := mgr.DownloadAAB(ctx, DownloadRequest{
		PackageName: "org.example.multiaccount",
		DirectURL:   srv.URL + "/repo/demo.apk",
	})
	if err != nil {
		t.Fatalf("DownloadAAB failed: %v", err)
	}
	if !androidrt.IsAABArchive(res.AABBytes) {
		t.Fatalf("expected downloaded bytes to be a valid .aab archive")
	}
	if res.Account.Email != "dev.us@example.org" || res.Account.DownloadCount != 1 {
		t.Fatalf("unexpected account attribution: %+v", res.Account)
	}

	// Reload from encrypted vault and verify both accounts persisted with secrets intact
	mgr2 := NewManager(func() *http.Client { return srv.Client() }, vaultFile, "unit-test-key")
	list2, active2 := mgr2.ListAccounts()
	if len(list2) != 2 || active2 != acc1.ID {
		t.Fatalf("vault reload mismatch: count=%d active=%s", len(list2), active2)
	}
	reloadedAcc2, err := mgr2.GetAccount(acc2.ID)
	if err != nil || reloadedAcc2.AASToken != "aas_et/test_token_sg" {
		t.Fatalf("expected encrypted AAS token preserved in vault, got %+v (err=%v)", reloadedAcc2, err)
	}
}
