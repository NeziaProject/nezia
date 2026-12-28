// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/platform/backup"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestS3OffSiteBackupSettingsTestUploadAndSchedule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tmpDir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(tmpDir, "nezia.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, err := auth.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	sealer, err := auth.NewSealer(key)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}

	var mu sync.Mutex
	stored := map[string][]byte{}
	fakeS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIA_TEST/") {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		objKey := strings.TrimPrefix(r.URL.Path, "/dr-bucket/")
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			stored[objKey] = raw
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			type item struct {
				Key          string `xml:"Key"`
				Size         int64  `xml:"Size"`
				LastModified string `xml:"LastModified"`
			}
			type resp struct {
				XMLName  xml.Name `xml:"ListBucketResult"`
				Contents []item   `xml:"Contents"`
			}
			out := resp{}
			for k, v := range stored {
				out.Contents = append(out.Contents, item{Key: k, Size: int64(len(v)), LastModified: time.Now().UTC().Format(time.RFC3339)})
			}
			raw, _ := xml.Marshal(out)
			_, _ = w.Write(raw)
		case http.MethodDelete:
			delete(stored, objKey)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(fakeS3.Close)

	srv := New(&Config{DataDir: tmpDir, BackupDir: filepath.Join(tmpDir, "backups")}, db, sealer, nil, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	rawSetup := "setup-tok-s3-test"
	if err = db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: auth.HashToken(rawSetup),
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateSetupToken: %v", err)
	}
	setupRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/setup/complete", map[string]string{
		"token": rawSetup, "username": "admin", "password": "strong-password-123",
	}, nil, nil)
	var setupBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(setupRes.Body).Decode(&setupBody)
	cookies := setupRes.Cookies()
	_ = setupRes.Body.Close()
	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}

	// 1. Save S3 settings with sealed secret_access_key and passphrase.
	putRes := doJSON(t, http.MethodPut, ts.URL+"/api/v1/maintenance/s3", map[string]any{
		"enabled":           true,
		"endpoint":          fakeS3.URL,
		"region":            "eu-central-1",
		"bucket":            "dr-bucket",
		"prefix":            "nezia-prod",
		"access_key_id":     "AKIA_TEST",
		"secret_access_key": "super-secret-value",
		"path_style":        true,
		"schedule":          "daily",
		"keep_last":         5,
		"passphrase":        "backup-pass-123",
	}, hdr, cookies)
	var view s3SettingsView
	_ = json.NewDecoder(putRes.Body).Decode(&view)
	_ = putRes.Body.Close()
	if putRes.StatusCode != http.StatusOK || !view.Enabled || !view.HasSecretKey || !view.HasPassphrase {
		t.Fatalf("PUT /maintenance/s3 failed: status=%d view=%+v", putRes.StatusCode, view)
	}

	// Secrets must NEVER leak via GET /api/v1/settings.
	allSettingsRes := doJSON(t, http.MethodGet, ts.URL+"/api/v1/settings", nil, hdr, cookies)
	var allSettings struct {
		Settings map[string]string `json:"settings"`
	}
	_ = json.NewDecoder(allSettingsRes.Body).Decode(&allSettings)
	_ = allSettingsRes.Body.Close()
	if _, leakSecret := allSettings.Settings[keyS3SecretKey]; leakSecret {
		t.Fatalf("s3 secret key must never appear in /settings (C-01), got %+v", allSettings.Settings)
	}
	if _, leakPass := allSettings.Settings[keyS3Passphrase]; leakPass {
		t.Fatalf("s3 passphrase must never appear in /settings (C-01), got %+v", allSettings.Settings)
	}

	// 2. Test connection succeeds against mock S3.
	testRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/maintenance/s3/test", map[string]any{}, hdr, cookies)
	_ = testRes.Body.Close()
	if testRes.StatusCode != http.StatusOK {
		t.Fatalf("POST /maintenance/s3/test status=%d", testRes.StatusCode)
	}

	// 3. Upload now produces encrypted .nezia-backup.enc verifiable with passphrase.
	upRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/maintenance/s3/upload", map[string]any{}, hdr, cookies)
	var upBody s3UploadResult
	_ = json.NewDecoder(upRes.Body).Decode(&upBody)
	_ = upRes.Body.Close()
	if upRes.StatusCode != http.StatusOK || !upBody.Encrypted || !strings.HasPrefix(upBody.Key, "nezia-prod/nezia-backup-") {
		t.Fatalf("POST /maintenance/s3/upload failed: status=%d body=%+v", upRes.StatusCode, upBody)
	}

	mu.Lock()
	uploadedRaw := stored[upBody.Key]
	mu.Unlock()
	man, err := backup.Verify(ctx, uploadedRaw, "backup-pass-123")
	if err != nil || !man.Encrypted {
		t.Fatalf("uploaded S3 bundle failed backup.Verify: err=%v man=%+v", err, man)
	}

	// 4. Scheduled run skips when recent, executes after 25h.
	if srv.checkScheduledS3Backup(ctx, time.Now().UTC()) {
		t.Fatal("expected scheduled S3 backup to skip right after manual upload")
	}
	if !srv.checkScheduledS3Backup(ctx, time.Now().UTC().Add(25*time.Hour)) {
		t.Fatal("expected scheduled S3 backup to execute after 25h")
	}
}
