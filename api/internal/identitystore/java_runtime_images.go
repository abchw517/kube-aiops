package identitystore

import "database/sql"

func migrateJavaImageRevisions(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, column := range []struct{ name, statement string }{
		{"note", "ALTER TABLE java_runtime_image_revisions ADD COLUMN note TEXT NOT NULL DEFAULT ''"},
		{"rollback_from", "ALTER TABLE java_runtime_image_revisions ADD COLUMN rollback_from INTEGER NOT NULL DEFAULT 0"},
	} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('java_runtime_image_revisions') WHERE name=?)", column.name).Scan(&exists); err != nil {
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
