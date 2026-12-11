package identitystore

import "database/sql"

func migrateJavaImageRevisions(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, column := range []struct{ table, name, statement string }{
		{"java_runtime_image_revisions", "note", "ALTER TABLE java_runtime_image_revisions ADD COLUMN note TEXT NOT NULL DEFAULT ''"},
		{"java_runtime_image_revisions", "rollback_from", "ALTER TABLE java_runtime_image_revisions ADD COLUMN rollback_from INTEGER NOT NULL DEFAULT 0"},
		{"java_runtime_image_revisions", "operation", "ALTER TABLE java_runtime_image_revisions ADD COLUMN operation TEXT NOT NULL DEFAULT ''"},
		{"java_runtime_image_revisions", "deleted_at", "ALTER TABLE java_runtime_image_revisions ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0"},
		{"java_runtime_image_revisions", "deleted_by", "ALTER TABLE java_runtime_image_revisions ADD COLUMN deleted_by TEXT NOT NULL DEFAULT ''"},
		{"java_runtime_image_catalog", "name", "ALTER TABLE java_runtime_image_catalog ADD COLUMN name TEXT NOT NULL DEFAULT ''"},
	} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)", column.table, column.name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec(column.statement); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
