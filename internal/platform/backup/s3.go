// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	defaultS3Region  = "us-east-1"
	s3RequestTimeout = 60 * time.Second
	maxS3RespBytes   = 4 << 20 // 4 MiB cap for XML responses
)

// S3Config configures an S3-compatible object storage destination (AWS S3, R2, MinIO, B2, Yandex).
type S3Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	Prefix          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
	HTTPClient      *http.Client
	Now             func() time.Time
}

// S3Object describes one object returned by ListObjectsV2.
type S3Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// S3Client is a zero-dependency pure-Go AWS Signature Version 4 S3 client.
type S3Client struct {
	cfg      S3Config
	baseURL  *url.URL
	client   *http.Client
	nowFn    func() time.Time
	region   string
	prefix   string
	endpoint string
}

// NewS3Client validates cfg and returns a ready S3Client.
func NewS3Client(cfg *S3Config) (*S3Client, error) {
	if cfg == nil {
		return nil, errors.New("s3 config is required")
	}
	ep := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if ep == "" {
		return nil, errors.New("s3 endpoint is required")
	}
	if !strings.Contains(ep, "://") {
		ep = "https://" + ep
	}
	u, err := url.Parse(ep)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("s3 endpoint must be a valid http(s) URL")
	}
	if err := validateS3Host(u.Hostname()); err != nil {
		return nil, err
	}
	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" || strings.ContainsAny(bucket, "/\\?#@ ") {
		return nil, errors.New("valid s3 bucket name is required")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, errors.New("s3 access_key_id and secret_access_key are required")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = defaultS3Region
	}
	prefix := strings.Trim(strings.TrimSpace(cfg.Prefix), "/")
	if prefix != "" {
		prefix += "/"
	}
	httpCli := cfg.HTTPClient
	if httpCli == nil {
		httpCli = &http.Client{Timeout: s3RequestTimeout}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	c := *cfg
	c.Bucket = bucket
	c.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	c.SecretAccessKey = strings.TrimSpace(cfg.SecretAccessKey)
	return &S3Client{
		cfg:      c,
		baseURL:  u,
		client:   httpCli,
		nowFn:    nowFn,
		region:   region,
		prefix:   prefix,
		endpoint: ep,
	}, nil
}

// TestConnection verifies bucket reachability and credentials via ListObjectsV2.
func (c *S3Client) TestConnection(ctx context.Context) error {
	_, err := c.ListObjects(ctx, c.prefix)
	return err
}

// PutObject uploads payload under the given object key (without duplicating prefix).
func (c *S3Client) PutObject(ctx context.Context, key string, payload []byte, contentType string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	resp, err := c.doSigned(ctx, http.MethodPut, key, nil, payload, contentType)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return readS3Error("PutObject", resp)
	}
	return nil
}

// ListObjects lists objects under prefix via S3 ListObjectsV2.
func (c *S3Client) ListObjects(ctx context.Context, prefix string) ([]S3Object, error) {
	q := url.Values{}
	q.Set("list-type", "2")
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	resp, err := c.doSigned(ctx, http.MethodGet, "", q, nil, "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, readS3Error("ListObjectsV2", resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxS3RespBytes))
	if err != nil {
		return nil, fmt.Errorf("read S3 list response: %w", err)
	}
	var parsed struct {
		Contents []struct {
			Key          string `xml:"Key"`
			Size         int64  `xml:"Size"`
			LastModified string `xml:"LastModified"`
		} `xml:"Contents"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse S3 list XML: %w", err)
	}
	out := make([]S3Object, 0, len(parsed.Contents))
	for _, item := range parsed.Contents {
		lm, _ := time.Parse(time.RFC3339, item.LastModified)
		out = append(out, S3Object{Key: item.Key, Size: item.Size, LastModified: lm})
	}
	return out, nil
}

// DeleteObject removes a single object key from the bucket.
func (c *S3Client) DeleteObject(ctx context.Context, key string) error {
	resp, err := c.doSigned(ctx, http.MethodDelete, key, nil, nil, "")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return readS3Error("DeleteObject", resp)
	}
	return nil
}

// UploadAndPrune uploads a backup bundle and optionally deletes older backups beyond keep.
func (c *S3Client) UploadAndPrune(ctx context.Context, filename string, data []byte, keep int) (key string, pruned int, err error) {
	key = c.prefix + strings.TrimLeft(filename, "/")
	if putErr := c.PutObject(ctx, key, data, "application/octet-stream"); putErr != nil {
		return "", 0, putErr
	}
	if keep <= 0 {
		return key, 0, nil
	}
	objs, listErr := c.ListObjects(ctx, c.prefix+"nezia-backup-")
	if listErr != nil || len(objs) <= keep {
		return key, 0, nil
	}
	sort.Slice(objs, func(i, j int) bool {
		if !objs[i].LastModified.Equal(objs[j].LastModified) {
			return objs[i].LastModified.After(objs[j].LastModified)
		}
		return objs[i].Key > objs[j].Key
	})
	for _, old := range objs[keep:] {
		if old.Key == key {
			continue
		}
		if dErr := c.DeleteObject(ctx, old.Key); dErr == nil {
			pruned++
		}
	}
	return key, pruned, nil
}

func validateS3Host(host string) error {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "metadata.google.internal" || h == "metadata" {
		return errors.New("s3 endpoint must not target cloud metadata service")
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		a := addr.Unmap()
		if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.String() == "fd00:ec2::254" {
			return errors.New("s3 endpoint must not target link-local or cloud metadata IP")
		}
	}
	return nil
}
