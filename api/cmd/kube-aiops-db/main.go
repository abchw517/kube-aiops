// Command kube-aiops-db makes single-writer SQLite snapshots and verifies an isolated restore.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const usage = "kube-aiops-db status DB | backup DB NEW_FILE | verify SNAPSHOT SHA256 | restore SNAPSHOT SHA256 NEW_FILE | archive DB | fetch SHA256 NEW_FILE"

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" {
		fmt.Println(usage)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	report, err := execute(ctx, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(report); err != nil {
		os.Exit(1)
	}
}

type report struct {
	SHA    string           `json:"sha256,omitempty"`
	Counts map[string]int64 `json:"counts"`
}

func open(file string) (*sql.DB, error) {
	path, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("数据库文件不可读")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", u.String())
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}
func inspect(ctx context.Context, file string, validate bool) (report, error) {
	var r report
	db, err := open(file)
	if err != nil {
		return r, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if validate {
		var check string
		if err = tx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
			return r, errors.New("SQLite 完整性检查失败")
		}
		if err = tx.QueryRowContext(ctx, "SELECT 1 FROM pragma_foreign_key_check LIMIT 1").Scan(&check); err != sql.ErrNoRows {
			return r, errors.New("外键检查失败")
		}
	}
	r.Counts = map[string]int64{}
	for key, query := range map[string]string{
		"incidents":            "SELECT count(*) FROM diagnostic_incident",
		"rcaRuns":              "SELECT count(*) FROM diagnostic_rca_run",
		"rcaInFlight":          "SELECT count(*) FROM diagnostic_rca_run WHERE state IN ('queued','running')",
		"investigations":       "SELECT count(*) FROM diagnostic_investigation",
		"collecting":           "SELECT count(*) FROM diagnostic_investigation WHERE state IN ('pending','collecting')",
		"deliveriesPending":    "SELECT count(*) FROM diagnostic_delivery WHERE state IN ('pending','delegated','sending')",
		"deliveriesFailed":     "SELECT count(*) FROM diagnostic_delivery WHERE state IN ('failed','blocked')",
		"orphanInvestigations": `SELECT count(*) FROM diagnostic_investigation v LEFT JOIN diagnostic_incident i ON i.id=v.incident_id LEFT JOIN diagnostic_rca_run j ON j.id=v.run_id AND j.incident_id=i.id WHERE i.id IS NULL OR (v.run_id<>'' AND j.id IS NULL)`,
	} {
		var count int64
		if err = tx.QueryRowContext(ctx, query).Scan(&count); err != nil {
			return r, fmt.Errorf("检查 %s 失败，请核对 V3 表结构: %w", key, err)
		}
		r.Counts[key] = count
	}
	if r.Counts["orphanInvestigations"] != 0 {
		return r, errors.New("发现失去事件或 RCA 关联的调查任务")
	}
	return r, tx.Commit()
}
func standalone(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			return errors.New("发现关联日志或锁文件，请使用独立快照")
		}
	}
	return nil
}
func execute(ctx context.Context, args []string) (report, error) {
	var r report
	if len(args) < 2 {
		return r, errors.New(usage)
	}
	if args[0] == "archive" || args[0] == "fetch" {
		return objectOperation(ctx, args, os.Getenv("KUBE_AIOPS_S3_FILE"), nil)
	}
	src := args[1]
	if args[0] == "status" && len(args) == 2 {
		return inspect(ctx, src, false)
	}
	backup := args[0] == "backup" && len(args) == 3
	verify := args[0] == "verify" && len(args) == 3
	restore := args[0] == "restore" && len(args) == 4
	if !backup && !verify && !restore {
		return r, errors.New(usage)
	}
	dest := args[len(args)-1]
	dir := filepath.Dir(dest)
	if verify {
		dir = os.TempDir()
	} else if err := standalone(dest); err != nil {
		return r, err
	}
	f, err := os.CreateTemp(dir, ".kube-aiops-*")
	if err != nil {
		return r, err
	}
	file := f.Name()
	defer func() {
		f.Close()
		for _, suffix := range []string{"", "-journal", "-shm", "-wal"} {
			os.Remove(file + suffix)
		}
	}()
	if backup {
		db, err := open(src)
		if err != nil {
			return r, err
		}
		_, err = db.ExecContext(ctx, "VACUUM INTO ?", file)
		db.Close()
		if err != nil {
			return r, err
		}
	} else {
		if err = standalone(src); err != nil {
			return r, err
		}
		input, err := os.Open(src)
		if err != nil {
			return r, err
		}
		stat, err := input.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			input.Close()
			return r, errors.New("需要普通快照文件")
		}
		_, err = io.Copy(f, input)
		input.Close()
		if err != nil {
			return r, err
		}
	}
	if err = f.Sync(); err != nil {
		return r, err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return r, err
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return r, err
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	if !backup && args[2] != digest {
		return r, errors.New("SHA-256 校验失败")
	}
	if err = f.Close(); err != nil {
		return r, err
	}
	r, err = inspect(ctx, file, true)
	if err != nil {
		return r, err
	}
	r.SHA = digest
	if !verify {
		// A hard link publishes the verified file atomically without overwriting a live database.
		if err = os.Link(file, dest); err != nil {
			return r, err
		}
		directory, err := os.Open(dir)
		if err != nil {
			return r, err
		}
		defer directory.Close()
		if err = directory.Sync(); err != nil {
			return r, err
		}
	}
	return r, nil
}
