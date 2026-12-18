package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/minio/minio-go/v7/pkg/signer"
	"github.com/minio/sio"
)

// Path-style S3 objects hold only authenticated ciphertext. Keep key material
// outside both the database and the object store.
type objectConfig struct {
	Endpoint string `json:"endpoint"`
	Region   string `json:"region"`
	Bucket   string `json:"bucket"`
	Access   string `json:"accessKey"`
	Secret   string `json:"secretKey"`
	Token    string `json:"sessionToken,omitempty"`
	Key      string `json:"encryptionKey"`
}

var invalidStore = errors.New("对象存储配置无效")
var invalidObject = errors.New("对象校验失败")
var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
var bucketRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

const maxObject int64 = 5_000_000_000

func objectOperation(ctx context.Context, args []string, file string, transport http.RoundTripper) (report, error) {
	var r report
	var c objectConfig
	b, err := os.ReadFile(file)
	if err != nil || len(b) > 16384 || json.Unmarshal(b, &c) != nil {
		return r, invalidStore
	}
	key, err := base64.StdEncoding.DecodeString(c.Key)
	if err != nil || len(key) != 32 || c.Access == "" || c.Secret == "" || c.Region == "" || !bucketRE.MatchString(c.Bucket) || strings.Contains(c.Bucket, "..") {
		return r, invalidStore
	}
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Hostname() == "" || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "" && endpoint.Path != "/" {
		return r, invalidStore
	}
	dir, err := os.MkdirTemp("", "kube-aiops-archive-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	plain := filepath.Join(dir, "snapshot.db")
	cfg := sio.Config{Key: key, MinVersion: sio.Version20, MaxVersion: sio.Version20}
	client := &http.Client{Transport: transport, Timeout: 12 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request := func(method, digest, bodyHash string, input io.Reader, length int64) (*http.Response, error) {
		if !digestRE.MatchString(digest) {
			return nil, invalidObject
		}
		u := endpoint.JoinPath(c.Bucket, "kube-aiops", "v1", digest+".sio")
		req, err := http.NewRequestWithContext(ctx, method, u.String(), input)
		if err != nil {
			return nil, invalidStore
		}
		req.ContentLength = length
		if method == "PUT" {
			req.Header.Set("If-None-Match", "*")
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		req.Header.Set("X-Amz-Content-Sha256", bodyHash)
		return client.Do(signer.SignV4(*req, c.Access, c.Secret, c.Token, c.Region))
	}
	if args[0] == "archive" && len(args) == 2 {
		r, err = execute(ctx, []string{"backup", args[1], plain})
		if err != nil {
			return report{}, err
		}
		src, err := os.Open(plain)
		if err != nil {
			return report{}, err
		}
		defer src.Close()
		encrypted, err := os.CreateTemp(dir, "cipher-")
		if err != nil {
			return report{}, err
		}
		defer encrypted.Close()
		sum := sha256.New()
		n, err := sio.Encrypt(io.MultiWriter(encrypted, sum), io.LimitReader(src, maxObject+1), cfg)
		if err != nil || n > maxObject || n == 0 {
			return report{}, invalidObject
		}
		if _, err = encrypted.Seek(0, io.SeekStart); err != nil {
			return report{}, err
		}
		resp, err := request("PUT", r.SHA, fmt.Sprintf("%x", sum.Sum(nil)), encrypted, n)
		if err != nil {
			return report{}, errors.New("对象上传失败")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return report{}, fmt.Errorf("对象未写入，HTTP %d", resp.StatusCode)
		}
		return r, nil
	}
	if args[0] != "fetch" || len(args) != 3 || !digestRE.MatchString(args[1]) {
		return r, errors.New(usage)
	}
	resp, err := request("GET", args[1], fmt.Sprintf("%x", sha256.Sum256(nil)), nil, 0)
	if err != nil {
		return r, errors.New("对象读取失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength > maxObject {
		return r, invalidObject
	}
	dst, err := os.OpenFile(plain, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return r, err
	}
	lr := &io.LimitedReader{R: resp.Body, N: maxObject + 1}
	_, err = sio.Decrypt(dst, lr, cfg)
	if closeErr := dst.Close(); err != nil || closeErr != nil || lr.N <= 0 {
		return r, invalidObject
	}
	return execute(ctx, []string{"restore", plain, args[1], args[2]})
}
