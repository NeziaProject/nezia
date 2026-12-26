// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func deriveSigV4Key(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func encodeURIPath(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = awsPercentEncode(seg)
	}
	out := strings.Join(parts, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	return out
}

func encodeCanonicalQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var pairs []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		ek := awsPercentEncode(k)
		for _, v := range vals {
			pairs = append(pairs, ek+"="+awsPercentEncode(v))
		}
	}
	return strings.Join(pairs, "&")
}

func awsPercentEncode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			_, _ = fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func readS3Error(op string, resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 220 {
		msg = msg[:220] + "..."
	}
	if msg != "" {
		return fmt.Errorf("S3 %s failed (HTTP %d): %s", op, resp.StatusCode, msg)
	}
	return fmt.Errorf("S3 %s failed (HTTP %d)", op, resp.StatusCode)
}

func (c *S3Client) buildURL(key string, query url.Values) (fullURL, canonicalURI, host string) {
	u := *c.baseURL
	basePath := strings.TrimRight(u.Path, "/")
	cleanKey := strings.TrimLeft(key, "/")
	if c.cfg.PathStyle {
		host = u.Host
		if cleanKey == "" {
			canonicalURI = encodeURIPath(basePath + "/" + c.cfg.Bucket)
		} else {
			canonicalURI = encodeURIPath(basePath + "/" + c.cfg.Bucket + "/" + cleanKey)
		}
	} else {
		host = c.cfg.Bucket + "." + u.Host
		u.Host = host
		if cleanKey == "" {
			canonicalURI = encodeURIPath(basePath + "/")
		} else {
			canonicalURI = encodeURIPath(basePath + "/" + cleanKey)
		}
	}
	u.Path = ""
	u.RawPath = ""
	u.RawQuery = ""
	fullURL = u.Scheme + "://" + host + canonicalURI
	if len(query) > 0 {
		fullURL += "?" + encodeCanonicalQuery(query)
	}
	return fullURL, canonicalURI, host
}

func (c *S3Client) doSigned(ctx context.Context, method, key string, query url.Values, body []byte, contentType string) (*http.Response, error) {
	reqURL, canonicalURI, hostHeader := c.buildURL(key, query)
	payloadHash := sha256Hex(body)
	now := c.nowFn().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	var bodyReader io.Reader = http.NoBody
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Host = hostHeader
	req.ContentLength = int64(len(body))
	req.Header.Set("Host", hostHeader)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("X-Amz-Date", amzDate)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	canonicalQuery := encodeCanonicalQuery(query)
	canonicalHeaders := "host:" + hostHeader + "\nx-amz-content-sha256:" + payloadHash + "\nx-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalReq := strings.Join([]string{
		method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")

	scope := dateStamp + "/" + c.region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalReq))
	sigKey := deriveSigV4Key(c.cfg.SecretAccessKey, dateStamp, c.region, "s3")
	sig := hex.EncodeToString(hmacSHA256(sigKey, stringToSign))
	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.cfg.AccessKeyID, scope, signedHeaders, sig)
	req.Header.Set("Authorization", authHeader)
	return c.client.Do(req)
}
