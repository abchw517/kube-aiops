package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestEncryptedArchive(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "portal.db")
	db, err := identitystore.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = incident.Open(t.Context(), db.DB, nil); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var saved []byte
	var path string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=test/") || r.Header.Get("X-Amz-Security-Token") != "short" {
			t.Error("missing signature or session token")
		}
		if r.Method == "PUT" {
			if r.Header.Get("If-None-Match") != "*" {
				t.Error("unconditional upload")
			}
			if saved != nil {
				w.WriteHeader(412)
				return
			}
			path = r.URL.Path
			body, e := io.ReadAll(r.Body)
			if e != nil || len(body) < 128 || bytes.Contains(body, []byte("SQLite format 3")) || fmt.Sprintf("%x", sha256.Sum256(body)) != r.Header.Get("X-Amz-Content-Sha256") {
				t.Error("invalid ciphertext")
			}
			saved = body
			return
		}
		if r.Method != "GET" || r.URL.Path != path {
			w.WriteHeader(404)
			return
		}
		w.Write(saved)
	}))
	defer srv.Close()
	conf := filepath.Join(dir, "s3.json")
	b, _ := json.Marshal(objectConfig{Endpoint: srv.URL, Region: "test", Bucket: "archive", Access: "test", Secret: "secret", Token: "short", Key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32))})
	if err = os.WriteFile(conf, b, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (report, error) {
		return objectOperation(t.Context(), args, conf, srv.Client().Transport)
	}
	r, err := run("archive", src)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	valid := path == "/archive/kube-aiops/v1/"+r.SHA+".sio"
	mu.Unlock()
	if !valid {
		t.Fatal("wrong key")
	}
	if _, err = run("archive", src); err == nil {
		t.Fatal("accepted precondition failure")
	}
	dst := filepath.Join(dir, "restored.db")
	if v, e := run("fetch", r.SHA, dst); e != nil || v.SHA != r.SHA {
		t.Fatal(v, e)
	}
	if _, err = run("fetch", r.SHA, dst); err == nil {
		t.Fatal("overwrite")
	}
	mu.Lock()
	saved[len(saved)-1] ^= 0xff
	mu.Unlock()
	if _, err = run("fetch", r.SHA, dst+"-bad"); err == nil {
		t.Fatal("corruption")
	}
	if _, err = os.Stat(dst + "-bad"); !os.IsNotExist(err) {
		t.Fatal("corrupt output")
	}
}
