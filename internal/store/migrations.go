package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	name    string
	stmts   []string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_storage_index",
		stmts: []string{
			`CREATE TABLE scans (
				id              INTEGER PRIMARY KEY AUTOINCREMENT,
				runtime_scan_id INTEGER NOT NULL,
				root_path       TEXT    NOT NULL,
				status          TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'cancelled', 'failed')),
				started_at      TEXT    NOT NULL,
				completed_at    TEXT,
				total_files     INTEGER NOT NULL DEFAULT 0,
				total_dirs      INTEGER NOT NULL DEFAULT 0,
				total_bytes     INTEGER NOT NULL DEFAULT 0,
				error_count     INTEGER NOT NULL DEFAULT 0,
				duration_ms     INTEGER,
				error_message   TEXT
			)`,
			`CREATE INDEX idx_scans_started_at ON scans(started_at DESC, id DESC)`,
			`CREATE INDEX idx_scans_status ON scans(status)`,
			`CREATE INDEX idx_scans_root_path ON scans(root_path)`,

			`CREATE TABLE entries (
				id          INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id     INTEGER NOT NULL,
				parent_id   INTEGER,
				name        TEXT    NOT NULL,
				abs_path    TEXT    NOT NULL,
				rel_path    TEXT    NOT NULL,
				extension   TEXT    NOT NULL DEFAULT '',
				entry_type  TEXT    NOT NULL CHECK (entry_type IN ('file', 'dir')),
				size_bytes  INTEGER NOT NULL DEFAULT 0,
				modified_at TEXT    NOT NULL,
				mode        INTEGER NOT NULL DEFAULT 0,
				inspected   INTEGER NOT NULL DEFAULT 1 CHECK (inspected IN (0, 1)),
				UNIQUE(scan_id, abs_path),
				FOREIGN KEY(scan_id) REFERENCES scans(id) ON DELETE CASCADE,
				FOREIGN KEY(parent_id) REFERENCES entries(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_entries_scan_parent_type_size ON entries(scan_id, parent_id, entry_type, size_bytes DESC)`,
			`CREATE INDEX idx_entries_scan_parent_name ON entries(scan_id, parent_id, name COLLATE NOCASE)`,
			`CREATE INDEX idx_entries_scan_rel_path ON entries(scan_id, rel_path)`,
			`CREATE INDEX idx_entries_scan_type_size ON entries(scan_id, entry_type, size_bytes DESC)`,
			`CREATE INDEX idx_entries_scan_type_ext_size ON entries(scan_id, entry_type, extension, size_bytes DESC)`,
			`CREATE INDEX idx_entries_scan_type_mod ON entries(scan_id, entry_type, modified_at DESC)`,

			`CREATE TABLE extension_stats (
				scan_id     INTEGER NOT NULL,
				extension   TEXT    NOT NULL,
				file_count  INTEGER NOT NULL DEFAULT 0,
				total_bytes INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY(scan_id, extension),
				FOREIGN KEY(scan_id) REFERENCES scans(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_extension_stats_scan_bytes ON extension_stats(scan_id, total_bytes DESC)`,

			`CREATE TABLE category_stats (
				scan_id     INTEGER NOT NULL,
				category    TEXT    NOT NULL,
				file_count  INTEGER NOT NULL DEFAULT 0,
				total_bytes INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY(scan_id, category),
				FOREIGN KEY(scan_id) REFERENCES scans(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_category_stats_scan_bytes ON category_stats(scan_id, total_bytes DESC)`,
		},
	},
	{
		version: 2,
		name:    "extended_meta_duplicates_and_cleanup",
		stmts: []string{
			// Preserve v1 rows; NULL explicitly indicates unavailable allocated size / file ID.
			`ALTER TABLE entries ADD COLUMN allocated_bytes INTEGER`,
			`ALTER TABLE entries ADD COLUMN file_id TEXT`,
			`CREATE INDEX idx_entries_scan_type_empty ON entries(scan_id, entry_type, size_bytes, inspected)`,

			`CREATE TABLE file_hashes (
				id           INTEGER PRIMARY KEY AUTOINCREMENT,
				entry_id     INTEGER NOT NULL UNIQUE,
				abs_path     TEXT    NOT NULL,
				size_bytes   INTEGER NOT NULL,
				modified_at  TEXT    NOT NULL,
				partial_hash TEXT,
				full_hash    TEXT,
				algorithm    TEXT    NOT NULL DEFAULT 'sha256',
				hashed_at    TEXT    NOT NULL,
				FOREIGN KEY(entry_id) REFERENCES entries(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_file_hashes_path_size_mod ON file_hashes(abs_path, size_bytes, modified_at)`,
			`CREATE INDEX idx_file_hashes_full_hash ON file_hashes(full_hash, size_bytes)`,

			`CREATE TABLE duplicate_runs (
				id                   INTEGER PRIMARY KEY AUTOINCREMENT,
				scan_id              INTEGER NOT NULL,
				status               TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'cancelled', 'failed')),
				started_at           TEXT    NOT NULL,
				completed_at         TEXT,
				group_count          INTEGER NOT NULL DEFAULT 0,
				duplicate_file_count INTEGER NOT NULL DEFAULT 0,
				total_dup_bytes      INTEGER NOT NULL DEFAULT 0,
				reclaimable_bytes    INTEGER NOT NULL DEFAULT 0,
				error_count          INTEGER NOT NULL DEFAULT 0,
				error_message        TEXT,
				FOREIGN KEY(scan_id) REFERENCES scans(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_duplicate_runs_scan ON duplicate_runs(scan_id, started_at DESC, id DESC)`,

			`CREATE TABLE duplicate_groups (
				id                INTEGER PRIMARY KEY AUTOINCREMENT,
				run_id            INTEGER NOT NULL,
				full_hash         TEXT    NOT NULL,
				size_bytes        INTEGER NOT NULL,
				file_count        INTEGER NOT NULL,
				total_bytes       INTEGER NOT NULL,
				reclaimable_bytes INTEGER NOT NULL,
				UNIQUE(run_id, full_hash, size_bytes),
				FOREIGN KEY(run_id) REFERENCES duplicate_runs(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_duplicate_groups_reclaim ON duplicate_groups(run_id, reclaimable_bytes DESC, id ASC)`,

			`CREATE TABLE duplicate_group_members (
				group_id         INTEGER NOT NULL,
				entry_id         INTEGER NOT NULL,
				abs_path         TEXT    NOT NULL,
				name             TEXT    NOT NULL,
				modified_at      TEXT    NOT NULL,
				keep_recommended INTEGER NOT NULL DEFAULT 0 CHECK (keep_recommended IN (0, 1)),
				PRIMARY KEY(group_id, entry_id),
				FOREIGN KEY(group_id) REFERENCES duplicate_groups(id) ON DELETE CASCADE,
				FOREIGN KEY(entry_id) REFERENCES entries(id) ON DELETE CASCADE
			)`,

			`CREATE TABLE cleanup_previews (
				token           TEXT    PRIMARY KEY,
				created_at      TEXT    NOT NULL,
				expires_at      TEXT    NOT NULL,
				total_items     INTEGER NOT NULL DEFAULT 0,
				estimated_bytes INTEGER NOT NULL DEFAULT 0,
				payload_json    TEXT    NOT NULL
			)`,
			`CREATE INDEX idx_cleanup_previews_expires ON cleanup_previews(expires_at)`,

			`CREATE TABLE cleanup_operations (
				id                INTEGER PRIMARY KEY AUTOINCREMENT,
				preview_token     TEXT,
				started_at        TEXT    NOT NULL,
				completed_at      TEXT,
				status            TEXT    NOT NULL CHECK (status IN ('completed', 'partial', 'failed')),
				total_items       INTEGER NOT NULL DEFAULT 0,
				succeeded_count   INTEGER NOT NULL DEFAULT 0,
				failed_count      INTEGER NOT NULL DEFAULT 0,
				skipped_count     INTEGER NOT NULL DEFAULT 0,
				estimated_bytes   INTEGER NOT NULL DEFAULT 0,
				recovered_bytes   INTEGER NOT NULL DEFAULT 0,
				recovery_measured INTEGER NOT NULL DEFAULT 0 CHECK (recovery_measured IN (0, 1)),
				error_summary     TEXT
			)`,
			`CREATE INDEX idx_cleanup_ops_started ON cleanup_operations(started_at DESC, id DESC)`,

			`CREATE TABLE cleanup_operation_items (
				id                INTEGER PRIMARY KEY AUTOINCREMENT,
				operation_id      INTEGER NOT NULL,
				abs_path          TEXT    NOT NULL,
				entry_type        TEXT    NOT NULL CHECK (entry_type IN ('file', 'dir')),
				category          TEXT    NOT NULL,
				expected_size     INTEGER NOT NULL DEFAULT 0,
				expected_mod_at   TEXT    NOT NULL,
				status            TEXT    NOT NULL CHECK (status IN ('succeeded', 'failed', 'skipped')),
				used_trash        INTEGER NOT NULL DEFAULT 0 CHECK (used_trash IN (0, 1)),
				recovered_bytes   INTEGER NOT NULL DEFAULT 0,
				recovery_measured INTEGER NOT NULL DEFAULT 0 CHECK (recovery_measured IN (0, 1)),
				error_message     TEXT,
				FOREIGN KEY(operation_id) REFERENCES cleanup_operations(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX idx_cleanup_op_items_op ON cleanup_operation_items(operation_id, id ASC)`,
		},
	},
}

func runMigrations(ctx context.Context, db *sql.DB) error {
	const createTable = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT    NOT NULL,
			applied_at TEXT    NOT NULL
		)`
	if _, err := db.ExecContext(ctx, createTable); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	applied := make(map[int]bool)
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("query applied migrations: %w", err)
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan migration version: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate applied migrations: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close applied migrations rows: %w", err)
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := applyMigration(ctx, db, m); err != nil {
			return fmt.Errorf("apply migration %d (%s): %w", m.version, m.name, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, m migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	for i, stmt := range m.stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("statement %d: %w", i+1, err)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		m.version,
		m.name,
		formatTime(time.Now()),
	); err != nil {
		return fmt.Errorf("record migration version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}
