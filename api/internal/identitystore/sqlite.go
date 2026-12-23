package identitystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	_ "modernc.org/sqlite"
)

type Store struct {
	*sql.DB
	path string
}

// Path 返回服务端 SQLite 数据文件的绝对路径。
func (s *Store) Path() string { return s.path }

const auditRetentionColumns = `(
	risk TEXT PRIMARY KEY CHECK (risk IN ('低','中','高')),
	days INTEGER NOT NULL CHECK (days BETWEEN 0 AND 106751991167300)
)`

func Open(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: absolute, RawQuery: "_pragma=busy_timeout(5000)&_pragma=secure_delete(ON)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS java_executor_config (
			cluster TEXT NOT NULL, namespace TEXT NOT NULL, revision INTEGER NOT NULL,
			enabled INTEGER NOT NULL, fingerprint TEXT NOT NULL, subject TEXT NOT NULL,
			credential TEXT NOT NULL, verified_at INTEGER NOT NULL,
			PRIMARY KEY (cluster, namespace)
		);
		CREATE TABLE IF NOT EXISTS java_executor_history (
			cluster TEXT NOT NULL, namespace TEXT NOT NULL, revision INTEGER NOT NULL,
			action TEXT NOT NULL, actor TEXT NOT NULL, changed_at INTEGER NOT NULL,
			PRIMARY KEY (cluster, namespace, revision)
		);
        CREATE TABLE IF NOT EXISTS managed_admin (id INTEGER PRIMARY KEY CHECK (id = 1), password_hash TEXT NOT NULL, initial INTEGER NOT NULL);
        CREATE TABLE IF NOT EXISTS ldap_settings (id INTEGER PRIMARY KEY CHECK (id = 1), document TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS login_session_policy (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			minutes INTEGER NOT NULL CHECK (typeof(minutes) = 'integer' AND minutes BETWEEN 5 AND 480)
		);
		INSERT OR IGNORE INTO login_session_policy (id, minutes) VALUES (1, 30);
		CREATE TABLE IF NOT EXISTS local_accounts (
			username TEXT PRIMARY KEY NOT NULL,
			password_hash TEXT NOT NULL,
			groups_json TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS ldap_accounts (
			subject TEXT PRIMARY KEY NOT NULL,
			username TEXT NOT NULL,
			groups_json TEXT NOT NULL,
			last_login TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS platform_identity (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			document TEXT NOT NULL
		);
		INSERT OR IGNORE INTO platform_identity VALUES (1, '{}');
		CREATE TABLE IF NOT EXISTS operation_audit (
			id INTEGER PRIMARY KEY,
			created_at INTEGER NOT NULL,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			risk TEXT NOT NULL,
			target TEXT NOT NULL,
			result TEXT NOT NULL,
			reason TEXT NOT NULL,
			batch TEXT NOT NULL,
			reference TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS operation_audit_batch ON operation_audit(batch);
		CREATE INDEX IF NOT EXISTS operation_audit_action ON operation_audit(action, id);
		CREATE INDEX IF NOT EXISTS operation_audit_successful_logins ON operation_audit(actor, created_at)
			WHERE action='登录' AND result='成功' AND actor<>'';

		CREATE INDEX IF NOT EXISTS operation_audit_risk_time ON operation_audit(risk, created_at);
		CREATE TABLE IF NOT EXISTS operation_audit_retention ` + auditRetentionColumns + `;
		INSERT OR IGNORE INTO operation_audit_retention(risk,days) VALUES ('低',3),('中',5),('高',7);
		CREATE TABLE IF NOT EXISTS account_last_login (
			actor TEXT PRIMARY KEY,
			created_at INTEGER NOT NULL
		);
		INSERT INTO account_last_login(actor,created_at)
			SELECT actor,MAX(created_at) FROM operation_audit
			WHERE action='登录' AND result='成功' AND actor<>'' GROUP BY actor
			ON CONFLICT(actor) DO UPDATE SET created_at=MAX(account_last_login.created_at,excluded.created_at);
		CREATE TRIGGER IF NOT EXISTS operation_audit_store_last_login AFTER INSERT ON operation_audit
			WHEN NEW.action='登录' AND NEW.result='成功' AND NEW.actor<>''
			BEGIN
				INSERT INTO account_last_login(actor,created_at) VALUES (NEW.actor,NEW.created_at)
				ON CONFLICT(actor) DO UPDATE SET created_at=MAX(account_last_login.created_at,excluded.created_at);
			END;

		CREATE TABLE IF NOT EXISTS resource_catalog_initialized (
			id INTEGER PRIMARY KEY CHECK (id = 1)
		);
		CREATE TABLE IF NOT EXISTS resource_catalog (
			kind TEXT NOT NULL,
			id TEXT NOT NULL,
			name TEXT NOT NULL,
			PRIMARY KEY(kind, id)
		);
		CREATE TABLE IF NOT EXISTS resource_catalog_names (
			kind TEXT NOT NULL,
			name TEXT NOT NULL,
			id TEXT NOT NULL,
			PRIMARY KEY(kind, name)
		);
		CREATE TABLE IF NOT EXISTS resource_catalog_ids (
			kind TEXT NOT NULL,
			alias TEXT NOT NULL,
			id TEXT NOT NULL,
			stable_key TEXT NOT NULL,
			PRIMARY KEY(kind, alias)
		);
		INSERT OR IGNORE INTO resource_catalog_ids(kind,alias,id,stable_key)
		SELECT kind,id,id,id FROM resource_catalog;

		CREATE TABLE IF NOT EXISTS namespace_business (
			cluster TEXT NOT NULL,
			namespace TEXT NOT NULL,
			business TEXT NOT NULL,
			PRIMARY KEY(cluster, namespace, business)
		);

		CREATE TABLE IF NOT EXISTS managed_clusters (
			id TEXT PRIMARY KEY,
			document TEXT NOT NULL,
			token_hash TEXT NOT NULL,
			snapshot TEXT NOT NULL DEFAULT '[]',
			reported_at INTEGER NOT NULL DEFAULT 0,
			captured_at INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS retired_clusters (id TEXT PRIMARY KEY);

		CREATE TABLE IF NOT EXISTS cluster_collection (
			id TEXT PRIMARY KEY,
			first_at INTEGER NOT NULL DEFAULT 0,
			validated_at INTEGER NOT NULL DEFAULT 0,
			checked_at INTEGER NOT NULL DEFAULT 0,
			document TEXT NOT NULL DEFAULT '{}'
		);
  DROP TRIGGER IF EXISTS cluster_snapshot_collected;
  CREATE TABLE IF NOT EXISTS diagnostic_archive (
    cluster TEXT NOT NULL, id TEXT NOT NULL, review_key TEXT NOT NULL UNIQUE, document TEXT NOT NULL,
    PRIMARY KEY(cluster,id,review_key));
		CREATE TABLE IF NOT EXISTS finding_reviews (
			finding_key TEXT NOT NULL,
			revision INTEGER NOT NULL,
			conclusion TEXT NOT NULL,
			PRIMARY KEY(finding_key, revision)
		);
		CREATE TABLE IF NOT EXISTS wiki_review_drafts (
			id TEXT PRIMARY KEY,
			finding_key TEXT NOT NULL,
			owner TEXT NOT NULL,
			revision INTEGER NOT NULL,
			conclusion TEXT NOT NULL,
			expires_at INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS wiki_documents (
			id TEXT PRIMARY KEY NOT NULL,
			cluster TEXT NOT NULL,
			namespace TEXT NOT NULL,
			environment TEXT NOT NULL,
			business TEXT NOT NULL,
			document_type TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS wiki_documents_scope ON wiki_documents(cluster, namespace, environment, business, document_type);
		CREATE TABLE IF NOT EXISTS wiki_revisions (
			knowledge_id TEXT NOT NULL,
			revision INTEGER NOT NULL,
			document TEXT NOT NULL,
			PRIMARY KEY(knowledge_id, revision)
		);
		CREATE TABLE IF NOT EXISTS wiki_publications (
			knowledge_id TEXT PRIMARY KEY, withdrawn INTEGER NOT NULL DEFAULT 0, metadata TEXT NOT NULL DEFAULT '{}'
		);
		CREATE TABLE IF NOT EXISTS wiki_candidates (
			id TEXT PRIMARY KEY, knowledge_id TEXT NOT NULL, owner TEXT NOT NULL, status TEXT NOT NULL,
			version INTEGER NOT NULL, base_revision INTEGER NOT NULL, document TEXT NOT NULL,
			updated_at INTEGER NOT NULL, reason TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS wiki_candidates_knowledge ON wiki_candidates(knowledge_id, status);
		CREATE TABLE IF NOT EXISTS wiki_finding_links (
			finding_key TEXT NOT NULL, knowledge_id TEXT NOT NULL, wiki_revision INTEGER NOT NULL,
			review_revision INTEGER NOT NULL, cluster TEXT NOT NULL, namespace TEXT NOT NULL, finding_id TEXT NOT NULL,
			PRIMARY KEY(finding_key, knowledge_id)
		);
		CREATE TABLE IF NOT EXISTS wiki_disabled_sources (id TEXT PRIMARY KEY);
		CREATE TABLE IF NOT EXISTS wiki_feedback (
			knowledge_id TEXT NOT NULL, revision INTEGER NOT NULL, section TEXT NOT NULL,
			provider TEXT NOT NULL, subject TEXT NOT NULL, kind TEXT NOT NULL, note TEXT NOT NULL, updated_at INTEGER NOT NULL, resolved INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(knowledge_id,revision,section,provider,subject)
		);
		CREATE TABLE IF NOT EXISTS wiki_sources (
			id TEXT PRIMARY KEY NOT NULL,
			url TEXT NOT NULL,
			cluster TEXT NOT NULL,
			namespace TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS wiki_remote_pages (
			source_id TEXT NOT NULL,
			page_id TEXT NOT NULL,
			knowledge_id TEXT NOT NULL,
			source_url TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			missing INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(source_id, page_id)
		);
		CREATE INDEX IF NOT EXISTS wiki_remote_knowledge ON wiki_remote_pages(knowledge_id, source_id);
		CREATE TABLE IF NOT EXISTS wiki_sync_runs (
			id TEXT PRIMARY KEY, source_id TEXT NOT NULL, trigger TEXT NOT NULL, status TEXT NOT NULL,
			retry_of TEXT NOT NULL DEFAULT '', page_id TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', started_at INTEGER NOT NULL,
			finished_at INTEGER NOT NULL DEFAULT 0, lease_until INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS wiki_sync_runs_source ON wiki_sync_runs(source_id,started_at);
		CREATE UNIQUE INDEX IF NOT EXISTS wiki_sync_runs_active ON wiki_sync_runs(source_id) WHERE status='running';
		CREATE TABLE IF NOT EXISTS wiki_sync_run_items (
			id INTEGER PRIMARY KEY, run_id TEXT NOT NULL, page_id TEXT NOT NULL, status TEXT NOT NULL, reason TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS wiki_sync_run_items_run ON wiki_sync_run_items(run_id,status,id);
		CREATE TABLE IF NOT EXISTS wiki_sync_schedules (
			source_id TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			subject TEXT NOT NULL,
			minutes INTEGER NOT NULL,
			cron TEXT NOT NULL,
			time_zone TEXT NOT NULL,
			next_at INTEGER NOT NULL,
			last_result TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS wiki_source_credentials (
			source_id TEXT NOT NULL,
			provider TEXT NOT NULL,
			subject TEXT NOT NULL,
			username TEXT NOT NULL,
			password_ciphertext BLOB NOT NULL,
			PRIMARY KEY(source_id, provider, subject)
		);
		CREATE TABLE IF NOT EXISTS java_discovery_revisions (
            version INTEGER PRIMARY KEY AUTOINCREMENT,
            cluster TEXT NOT NULL,
            namespace TEXT NOT NULL,
            document TEXT NOT NULL,
            actor TEXT NOT NULL,
            created_at INTEGER NOT NULL
        );
        CREATE INDEX IF NOT EXISTS java_discovery_scope_revision ON java_discovery_revisions(cluster, namespace, version DESC);
        CREATE TABLE IF NOT EXISTS java_runtime_operations (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            at INTEGER NOT NULL,
            actor TEXT NOT NULL,
            action TEXT NOT NULL,
            cluster TEXT NOT NULL,
            namespace TEXT NOT NULL,
            businesses TEXT NOT NULL,
            pod TEXT NOT NULL,
            pod_uid TEXT NOT NULL,
            container TEXT NOT NULL,
            pid INTEGER NOT NULL,
            session_id TEXT NOT NULL,
            command TEXT NOT NULL,
            result TEXT NOT NULL
        );
        CREATE INDEX IF NOT EXISTS java_runtime_operations_scope ON java_runtime_operations(cluster,namespace,id DESC);
        CREATE TABLE IF NOT EXISTS java_runtime_image_catalog (
            image TEXT PRIMARY KEY NOT NULL,
            arthas_version TEXT NOT NULL,
            jdk TEXT NOT NULL,
            architectures TEXT NOT NULL,
            authenticated INTEGER NOT NULL DEFAULT 0,
            note TEXT NOT NULL,
            author TEXT NOT NULL,
            created_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS java_runtime_image_revisions (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            cluster TEXT NOT NULL,
            namespace TEXT NOT NULL,
            image TEXT NOT NULL,
            base_version INTEGER NOT NULL,
            author TEXT NOT NULL,
            reviewer TEXT NOT NULL DEFAULT '',
            state TEXT NOT NULL CHECK(state IN ('PENDING','PUBLISHED','REJECTED')),
            created_at INTEGER NOT NULL,
            note TEXT NOT NULL DEFAULT '',
            rollback_from INTEGER NOT NULL DEFAULT 0
        );
        CREATE INDEX IF NOT EXISTS java_runtime_image_scope ON java_runtime_image_revisions(cluster,namespace,state,id);
        CREATE TABLE IF NOT EXISTS java_runtime_approval_images (
            approval_id TEXT PRIMARY KEY NOT NULL,
            image TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS java_runtime_policies (
            cluster TEXT NOT NULL,
            namespace TEXT NOT NULL,
            revision INTEGER NOT NULL CHECK(revision > 0),
            enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
            require_approval INTEGER NOT NULL CHECK(require_approval IN (0,1)),
            ttl_minutes INTEGER NOT NULL CHECK(ttl_minutes BETWEEN 1 AND 30),
            max_active INTEGER NOT NULL CHECK(max_active BETWEEN 1 AND 16),
            PRIMARY KEY(cluster,namespace)
        );
        CREATE TABLE IF NOT EXISTS java_runtime_sessions (
			id TEXT PRIMARY KEY NOT NULL,
			actor TEXT NOT NULL,
			cluster TEXT NOT NULL,
			namespace TEXT NOT NULL,
			pod_uid TEXT NOT NULL,
			container TEXT NOT NULL,
			state TEXT NOT NULL,
			telnet_port INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			document TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS java_runtime_sessions_actor_created ON java_runtime_sessions(actor, created_at DESC);
		CREATE INDEX IF NOT EXISTS java_runtime_sessions_expiry ON java_runtime_sessions(state, expires_at);
		CREATE UNIQUE INDEX IF NOT EXISTS java_runtime_sessions_active_target ON java_runtime_sessions(cluster, namespace, pod_uid, container)
			WHERE state NOT IN ('STOPPED','FAILED','TIMED_OUT','CANCELED','STALE');

        CREATE UNIQUE INDEX IF NOT EXISTS java_runtime_sessions_approval ON java_runtime_sessions(json_extract(document, '$.approvalId'))
            WHERE json_extract(document, '$.approvalId') IS NOT NULL;
        CREATE TABLE IF NOT EXISTS java_session_ttl (
            level TEXT NOT NULL, environment TEXT NOT NULL, cluster TEXT NOT NULL, namespace TEXT NOT NULL,
            application TEXT NOT NULL, minutes INTEGER NOT NULL CHECK(minutes BETWEEN 1 AND 30), revision INTEGER NOT NULL,
            PRIMARY KEY(level,environment,cluster,namespace,application)
        );
        CREATE TABLE IF NOT EXISTS java_session_ttl_version (id INTEGER PRIMARY KEY CHECK(id=1),revision INTEGER NOT NULL);
        INSERT OR IGNORE INTO java_session_ttl_version(id,revision) VALUES(1,0);
        CREATE TABLE IF NOT EXISTS java_console_policies (
            cluster TEXT NOT NULL, namespace TEXT NOT NULL, blacklist TEXT NOT NULL, whitelist TEXT NOT NULL,
            revision INTEGER NOT NULL CHECK(revision > 0), PRIMARY KEY(cluster,namespace)
        );
        CREATE TABLE IF NOT EXISTS java_console_policy_versions (
            cluster TEXT NOT NULL, namespace TEXT NOT NULL, revision INTEGER NOT NULL,
            blacklist TEXT NOT NULL, whitelist TEXT NOT NULL, actor TEXT NOT NULL, reason TEXT NOT NULL,
            changed_at TEXT NOT NULL, source_revision INTEGER,
            PRIMARY KEY(cluster, namespace, revision)
        );
        INSERT OR IGNORE INTO java_console_policy_versions
            SELECT cluster, namespace, revision, blacklist, whitelist, '', '升级前的生效策略', '', NULL
            FROM java_console_policies;
        CREATE TABLE IF NOT EXISTS java_heap_paths (
            cluster TEXT NOT NULL, namespace TEXT NOT NULL, path TEXT NOT NULL, revision INTEGER NOT NULL,
            PRIMARY KEY(cluster,namespace)
        );
        CREATE TABLE IF NOT EXISTS java_heap_snapshots (
            id TEXT PRIMARY KEY NOT NULL, session_id TEXT NOT NULL, path TEXT NOT NULL, live INTEGER NOT NULL,
            state TEXT NOT NULL CHECK(state IN ('collecting','ready','failed')), created INTEGER NOT NULL,
            size INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL DEFAULT '', error_code TEXT NOT NULL DEFAULT '',
            FOREIGN KEY(session_id) REFERENCES java_runtime_sessions(id) ON DELETE CASCADE
        );
        CREATE INDEX IF NOT EXISTS java_heap_session_created ON java_heap_snapshots(session_id,created DESC);
        CREATE UNIQUE INDEX IF NOT EXISTS java_heap_collecting ON java_heap_snapshots(session_id) WHERE state='collecting';
        CREATE TABLE IF NOT EXISTS java_runtime_approvals (
            id TEXT PRIMARY KEY NOT NULL,
            cluster TEXT NOT NULL,
            namespace TEXT NOT NULL,
            requester TEXT NOT NULL,
            reviewer TEXT NOT NULL DEFAULT '',
            target TEXT NOT NULL,
            ticket TEXT NOT NULL,
            state TEXT NOT NULL,
            expires_at INTEGER NOT NULL
        );
        CREATE INDEX IF NOT EXISTS java_runtime_approvals_scope ON java_runtime_approvals(cluster, namespace, expires_at);
		CREATE TABLE IF NOT EXISTS java_runtime_evidence (
			id TEXT PRIMARY KEY NOT NULL,
			session_id TEXT NOT NULL,
			collected_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			document TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS java_runtime_evidence_session ON java_runtime_evidence(session_id, collected_at DESC, id DESC);
		CREATE INDEX IF NOT EXISTS java_runtime_evidence_expiry ON java_runtime_evidence(expires_at);

		CREATE TABLE IF NOT EXISTS authorization_roles (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			document TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS authorization_policy (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			document TEXT NOT NULL
		);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateAuditRetention(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateAuditReference(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateJavaRuntimeSessionPort(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateJavaImageRevisions(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateJavaImageAuthentication(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateJavaExecutorIdentityMode(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{DB: db, path: absolute}, nil
}

func migrateJavaImageAuthentication(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('java_runtime_image_catalog') WHERE name='authenticated')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE java_runtime_image_catalog ADD COLUMN authenticated INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func migrateJavaExecutorIdentityMode(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('java_executor_config') WHERE name='identity_mode')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE java_executor_config ADD COLUMN identity_mode TEXT NOT NULL DEFAULT 'custom'"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// migrateAuditReference provides stable audit links even when SQLite reuses deleted row IDs.
func migrateAuditReference(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('operation_audit') WHERE name='reference')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE operation_audit ADD COLUMN reference TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS operation_audit_reference ON operation_audit(reference) WHERE reference<>''"); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateAuditRetention 将旧版正整数约束升级为允许 0，保留已配置的各档天数。
func migrateAuditRetention(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var schema string
	if err := tx.QueryRow("SELECT sql FROM sqlite_schema WHERE type='table' AND name='operation_audit_retention'").Scan(&schema); err != nil {
		return err
	}
	if !strings.Contains(strings.Join(strings.Fields(strings.ToUpper(schema)), " "), "BETWEEN 1 AND") {
		return nil
	}
	if _, err := tx.Exec(`CREATE TABLE operation_audit_retention_upgrade ` + auditRetentionColumns + `;
		INSERT INTO operation_audit_retention_upgrade(risk,days) SELECT risk,days FROM operation_audit_retention;
		DROP TABLE operation_audit_retention;
		ALTER TABLE operation_audit_retention_upgrade RENAME TO operation_audit_retention;`); err != nil {
		return err
	}
	return tx.Commit()
}

// Import replaces the policy and, when supplied, the local accounts in one transaction.
func (s *Store) Import(ctx context.Context, accounts []identity.LocalAccount, policy []byte) error {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if accounts != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM local_accounts"); err != nil {
			return err
		}
		for _, account := range accounts {
			groups, err := json.Marshal(account.Groups)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO local_accounts VALUES (?, ?, ?)", account.Username, account.Hash, string(groups)); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO authorization_policy VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET document=excluded.document`, string(policy)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Policy(ctx context.Context) ([]byte, error) {
	var policy []byte
	err := s.QueryRowContext(ctx, "SELECT document FROM authorization_policy WHERE id=1").Scan(&policy)
	return policy, err
}

func (s *Store) Roles(ctx context.Context) ([]byte, error) {
	var roles []byte
	err := s.QueryRowContext(ctx, "SELECT document FROM authorization_roles WHERE id=1").Scan(&roles)
	return roles, err
}

func (s *Store) SaveRoles(ctx context.Context, roles []byte) error {
	_, err := s.ExecContext(ctx, `INSERT INTO authorization_roles VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET document=excluded.document`, string(roles))
	return err
}

func (s *Store) LocalAccount(ctx context.Context, username string) (identity.LocalAccount, error) {
	account := identity.LocalAccount{Username: username}
	var groups []byte
	err := s.QueryRowContext(ctx, "SELECT password_hash, groups_json FROM local_accounts WHERE username=?", username).Scan(&account.Hash, &groups)
	if err != nil {
		return account, err
	}
	return account, json.Unmarshal(groups, &account.Groups)
}

func (s *Store) RecordLDAPLogin(ctx context.Context, username string, principal identity.Principal) error {
	groups, err := json.Marshal(principal.Groups)
	if err != nil {
		return err
	}
	_, err = s.ExecContext(ctx, `INSERT INTO ldap_accounts VALUES (?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		ON CONFLICT(subject) DO UPDATE SET username=excluded.username, groups_json=excluded.groups_json, last_login=excluded.last_login`,
		principal.Subject, username, string(groups))
	return err
}

func (s *Store) Admin(ctx context.Context) (hash string, initial bool, err error) {
	err = s.QueryRowContext(ctx, "SELECT password_hash, initial FROM managed_admin WHERE id=1").Scan(&hash, &initial)
	return
}

func (s *Store) BootstrapAdmin(ctx context.Context, hash string) error {
	_, err := s.ExecContext(ctx, "INSERT OR IGNORE INTO managed_admin VALUES (1, ?, 1)", hash)
	return err
}

func (s *Store) ChangeAdmin(ctx context.Context, previous, next string) (bool, error) {
	result, err := s.ExecContext(ctx, "UPDATE managed_admin SET password_hash=?, initial=0 WHERE id=1 AND password_hash=?", next, previous)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
