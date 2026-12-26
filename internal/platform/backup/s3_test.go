// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestS3ClientSigV4UploadListPrune(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	objects := map[string][]byte{}
	modTimes := map[string]time.Time{}
	baseMod := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	var seq int
	var seenAuth []string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/20261226/eu-central-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=") {
			http.Error(w, "invalid signature header: "+authHdr, http.StatusForbidden)
			return
		}
		if r.Header.Get("X-Amz-Date") != "20261226T120000Z" {
			http.Error(w, "invalid date header", http.StatusForbidden)
			return
		}

		mu.Lock()
		defer mu.Unlock()
		seenAuth = append(seenAuth, authHdr)

		const bucketPrefix = "/nezia-backups"
		if !strings.HasPrefix(r.URL.Path, bucketPrefix) {
			http.NotFound(w, r)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, bucketPrefix)
		key = strings.TrimPrefix(key, "/")

		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			if r.Header.Get("X-Amz-Content-Sha256") != sha256Hex(raw) {
				http.Error(w, "payload sha256 mismatch", http.StatusBadRequest)
				return
			}
			objects[key] = raw
			seq++
			modTimes[key] = baseMod.Add(time.Duration(seq) * time.Second)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			prefix := r.URL.Query().Get("prefix")
			type xmlItem struct {
				Key          string `xml:"Key"`
				Size         int64  `xml:"Size"`
				LastModified string `xml:"LastModified"`
			}
			type xmlResp struct {
				XMLName  xml.Name  `xml:"ListBucketResult"`
				Contents []xmlItem `xml:"Contents"`
			}
			var keys []string
			for k := range objects {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			out := xmlResp{}
			for _, k := range keys {
				out.Contents = append(out.Contents, xmlItem{
					Key:          k,
					Size:         int64(len(objects[k])),
					LastModified: modTimes[k].Format(time.RFC3339),
				})
			}
			raw, _ := xml.Marshal(out)
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write(raw)
		case http.MethodDelete:
			delete(objects, key)
			delete(modTimes, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer ts.Close()

	fixedNow := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cli, err := NewS3Client(&S3Config{
		Endpoint:        ts.URL,
		Region:          "eu-central-1",
		Bucket:          "nezia-backups",
		Prefix:          "prod/cp",
		AccessKeyID:     "AKIAEXAMPLE",
		SecretAccessKey: "super-secret-key",
		PathStyle:       true,
		HTTPClient:      ts.Client(),
		Now:             func() time.Time { return fixedNow },
	})
	if err != nil {
		t.Fatalf("NewS3Client: %v", err)
	}

	ctx := context.Background()
	if err = cli.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}

	// Upload 3 backups with keep=2 -> oldest must be pruned.
	k1, p1, err := cli.UploadAndPrune(ctx, "nezia-backup-20261224-010000.nezia-backup.enc", []byte("enc-1"), 2)
	if err != nil || k1 != "prod/cp/nezia-backup-20261224-010000.nezia-backup.enc" || p1 != 0 {
		t.Fatalf("upload 1 failed: key=%q pruned=%d err=%v", k1, p1, err)
	}
	_, p2, err := cli.UploadAndPrune(ctx, "nezia-backup-20261225-010000.nezia-backup.enc", []byte("enc-2"), 2)
	if err != nil || p2 != 0 {
		t.Fatalf("upload 2 failed: pruned=%d err=%v", p2, err)
	}
	_, p3, err := cli.UploadAndPrune(ctx, "nezia-backup-20261226-010000.nezia-backup.enc", []byte("enc-3"), 2)
	if err != nil || p3 != 1 {
		t.Fatalf("upload 3 expected 1 pruned: pruned=%d err=%v", p3, err)
	}

	remaining, err := cli.ListObjects(ctx, "prod/cp/")
	if err != nil {
		t.Fatalf("ListObjects: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 backups remaining after pruning, got %d: %+v", len(remaining), remaining)
	}
	if remaining[0].Key == k1 || remaining[1].Key == k1 {
		t.Fatalf("oldest backup %q should have been pruned, remaining=%+v", k1, remaining)
	}
}

func TestS3ClientValidationAndVirtualHostURL(t *testing.T) {
	t.Parallel()
	if _, err := NewS3Client(&S3Config{}); err == nil {
		t.Fatal("expected error for empty S3Config")
	}
	cli, err := NewS3Client(&S3Config{
		Endpoint:        "s3.eu-central-1.amazonaws.com",
		Bucket:          "my-bucket",
		Prefix:          "nezia",
		AccessKeyID:     "AKIA",
		SecretAccessKey: "SECRET",
		PathStyle:       false,
	})
	if err != nil {
		t.Fatalf("NewS3Client virtual-host: %v", err)
	}
	full, canon, host := cli.buildURL("nezia/file 1.enc", nil)
	if host != "my-bucket.s3.eu-central-1.amazonaws.com" {
		t.Fatalf("unexpected virtual host: %q", host)
	}
	if canon != "/nezia/file%201.enc" || full != "https://my-bucket.s3.eu-central-1.amazonaws.com/nezia/file%201.enc" {
		t.Fatalf("unexpected virtual-host URL: full=%q canon=%q", full, canon)
	}
}
