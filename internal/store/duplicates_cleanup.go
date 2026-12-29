package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DuplicateRunRecord represents a persisted duplicate-detection run.
type DuplicateRunRecord struct {
	ID                 int64      `json:"id"`
	ScanID             int64      `json:"scanId"`
	Status             string     `json:"status"`
	StartedAt          time.Time  `json:"startedAt"`
	CompletedAt        *time.Time `json:"completedAt,omitempty"`
	GroupCount         int64      `json:"groupCount"`
	DuplicateFileCount int64      `json:"duplicateFileCount"`
	TotalDupBytes      int64      `json:"totalDupBytes"`
	ReclaimableBytes   int64      `json:"reclaimableBytes"`
	ErrorCount         int64      `json:"errorCount"`
	ErrorMessage       string     `json:"errorMessage,omitempty"`
}

// DuplicateGroupSummary describes one duplicate group without loading all members.
type DuplicateGroupSummary struct {
	ID               int64  `json:"id"`
	RunID            int64  `json:"runId"`
	FullHash         string `json:"fullHash"`
	SizeBytes        int64  `json:"sizeBytes"`
	FileCount        int64  `json:"fileCount"`
	TotalBytes       int64  `json:"totalBytes"`
	ReclaimableBytes int64  `json:"reclaimableBytes"`
}

// DuplicateGroupMember describes one file belonging to a duplicate group.
type DuplicateGroupMember struct {
	GroupID         int64     `json:"groupId"`
	EntryID         int64     `json:"entryId"`
	AbsPath         string    `json:"absPath"`
	Name            string    `json:"name"`
	ModifiedAt      time.Time `json:"modifiedAt"`
	KeepRecommended bool      `json:"keepRecommended"`
}

// DuplicateGroupDetails combines group summary and its member files.
type DuplicateGroupDetails struct {
	Group   DuplicateGroupSummary  `json:"group"`
	Members []DuplicateGroupMember `json:"members"`
}

// DuplicateGroupsPage contains paginated duplicate groups ordered by reclaimable bytes descending.
type DuplicateGroupsPage struct {
	Run   *DuplicateRunRecord     `json:"run,omitempty"`
	Items []DuplicateGroupSummary `json:"items"`
	Page  PageInfo                `json:"page"`
}

// FileHashCache holds a cached partial/full hash for reuse across runs.
type FileHashCache struct {
	EntryID     int64
	AbsPath     string
	SizeBytes   int64
	ModifiedAt  time.Time
	PartialHash string
	FullHash    string
	Algorithm   string
}

// DuplicateGroupInsert describes a group and its members to persist.
type DuplicateGroupInsert struct {
	FullHash         string
	SizeBytes        int64
	FileCount        int64
	TotalBytes       int64
	ReclaimableBytes int64
	Members          []DuplicateGroupMember
}

// CleanupPreviewRecord persists a preview snapshot for TOCTOU revalidation.
type CleanupPreviewRecord struct {
	Token          string    `json:"token"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt"`
	TotalItems     int64     `json:"totalItems"`
	EstimatedBytes int64     `json:"estimatedBytes"`
	PayloadJSON    string    `json:"payloadJson"`
}

// CleanupOperationRecord describes a persisted cleanup execution summary.
type CleanupOperationRecord struct {
	ID               int64      `json:"id"`
	PreviewToken     string     `json:"previewToken,omitempty"`
	StartedAt        time.Time  `json:"startedAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
	Status           string     `json:"status"`
	TotalItems       int64      `json:"totalItems"`
	SucceededCount   int64      `json:"succeededCount"`
	FailedCount      int64      `json:"failedCount"`
	SkippedCount     int64      `json:"skippedCount"`
	EstimatedBytes   int64      `json:"estimatedBytes"`
	RecoveredBytes   int64      `json:"recoveredBytes"`
	RecoveryMeasured bool       `json:"recoveryMeasured"`
	ErrorSummary     string     `json:"errorSummary,omitempty"`
}

// CleanupOperationItemRecord describes the outcome for a single cleanup item.
type CleanupOperationItemRecord struct {
	ID               int64     `json:"id"`
	OperationID      int64     `json:"operationId"`
	AbsPath          string    `json:"absPath"`
	EntryType        string    `json:"entryType"`
	Category         string    `json:"category"`
	ExpectedSize     int64     `json:"expectedSize"`
	ExpectedModAt    time.Time `json:"expectedModAt"`
	Status           string    `json:"status"`
	UsedTrash        bool      `json:"usedTrash"`
	RecoveredBytes   int64     `json:"recoveredBytes"`
	RecoveryMeasured bool      `json:"recoveryMeasured"`
	ErrorMessage     string    `json:"errorMessage,omitempty"`
}

// CleanupHistoryPage contains paginated cleanup operation history.
type CleanupHistoryPage struct {
	Items []CleanupOperationRecord `json:"items"`
	Page  PageInfo                 `json:"page"`
}

// GetEmptyDirectories returns paginated empty inspected directories for a scan.
func (s *Store) GetEmptyDirectories(ctx context.Context, scanID int64, limit, offset int) (FileQueryPage, error) {
	if err := s.checkOpen(); err != nil {
		return FileQueryPage{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if scanID <= 0 {
		return FileQueryPage{}, fmt.Errorf("%w: scanId must be positive", ErrInvalidQuery)
	}
	limit, offset = normalizePagination(limit, offset)

	const countSQL = `
		SELECT COUNT(*)
		FROM entries e
		WHERE e.scan_id = ?
		  AND e.entry_type = 'dir'
		  AND e.parent_id IS NOT NULL
		  AND e.inspected = 1
		  AND e.size_bytes = 0
		  AND NOT EXISTS (
		      SELECT 1 FROM entries c WHERE c.scan_id = e.scan_id AND c.parent_id = e.id
		  )`

	var total int64
	if err := s.readDB.QueryRowContext(ctx, countSQL, scanID).Scan(&total); err != nil {
		return FileQueryPage{}, fmt.Errorf("count empty directories: %w", err)
	}

	const querySQL = `
		SELECT e.id, e.scan_id, e.parent_id, e.name, e.abs_path, e.rel_path,
		       e.extension, e.entry_type, e.size_bytes, e.modified_at, e.mode, e.inspected
		FROM entries e
		WHERE e.scan_id = ?
		  AND e.entry_type = 'dir'
		  AND e.parent_id IS NOT NULL
		  AND e.inspected = 1
		  AND e.size_bytes = 0
		  AND NOT EXISTS (
		      SELECT 1 FROM entries c WHERE c.scan_id = e.scan_id AND c.parent_id = e.id
		  )
		ORDER BY e.abs_path ASC
		LIMIT ? OFFSET ?`

	rows, err := s.readDB.QueryContext(ctx, querySQL, scanID, limit, offset)
	if err != nil {
		return FileQueryPage{}, fmt.Errorf("query empty directories: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]EntryRecord, 0)
	for rows.Next() {
		entry, err := scanEntryRecord(rows)
		if err != nil {
			return FileQueryPage{}, err
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return FileQueryPage{}, fmt.Errorf("iterate empty directories: %w", err)
	}

	return FileQueryPage{
		Items: items,
		Page: PageInfo{
			Limit:   limit,
			Offset:  offset,
			Total:   total,
			HasMore: int64(offset+len(items)) < total,
		},
	}, nil
}

// ListCandidateDuplicateSizes streams distinct file sizes > 0 that occur at least twice.
func (s *Store) ListCandidateDuplicateSizes(ctx context.Context, scanID int64, minSize int64, limit, offset int) ([]int64, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	if minSize < 1 {
		minSize = 1
	}
	limit, offset = normalizePagination(limit, offset)

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT size_bytes
		FROM entries
		WHERE scan_id = ? AND entry_type = 'file' AND inspected = 1 AND size_bytes >= ?
		GROUP BY size_bytes
		HAVING COUNT(*) >= 2
		ORDER BY size_bytes DESC
		LIMIT ? OFFSET ?`, scanID, minSize, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list candidate duplicate sizes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var sizes []int64
	for rows.Next() {
		var sz int64
		if err := rows.Scan(&sz); err != nil {
			return nil, err
		}
		sizes = append(sizes, sz)
	}
	return sizes, rows.Err()
}

// ListFilesBySize returns all inspected files in a scan matching an exact byte size.
func (s *Store) ListFilesBySize(ctx context.Context, scanID int64, sizeBytes int64) ([]EntryRecord, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE scan_id = ? AND entry_type = 'file' AND inspected = 1 AND size_bytes = ?
		ORDER BY abs_path ASC`, scanID, sizeBytes)
	if err != nil {
		return nil, fmt.Errorf("list files by size: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]EntryRecord, 0)
	for rows.Next() {
		e, err := scanEntryRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

// GetCachedFileHash looks up a reusable cached hash matching path, size, and modified time.
func (s *Store) GetCachedFileHash(ctx context.Context, absPath string, sizeBytes int64, modifiedAt time.Time, algorithm string) (FileHashCache, bool, error) {
	if err := s.checkOpen(); err != nil {
		return FileHashCache{}, false, err
	}
	var rec FileHashCache
	var partial, full sql.NullString
	var modStr string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT entry_id, abs_path, size_bytes, modified_at, partial_hash, full_hash, algorithm
		FROM file_hashes
		WHERE abs_path = ? AND size_bytes = ? AND modified_at = ? AND algorithm = ?
		ORDER BY hashed_at DESC
		LIMIT 1`, absPath, sizeBytes, formatTime(modifiedAt), algorithm).
		Scan(&rec.EntryID, &rec.AbsPath, &rec.SizeBytes, &modStr, &partial, &full, &rec.Algorithm)
	if errors.Is(err, sql.ErrNoRows) {
		return FileHashCache{}, false, nil
	}
	if err != nil {
		return FileHashCache{}, false, err
	}
	if t, err := parseTime(modStr); err == nil {
		rec.ModifiedAt = t
	}
	rec.PartialHash = partial.String
	rec.FullHash = full.String
	return rec, true, nil
}

// UpsertFileHash caches a partial or full hash for an entry.
func (s *Store) UpsertFileHash(ctx context.Context, rec FileHashCache) error {
	if err := s.checkOpen(); err != nil {
		return err
	}
	var partialPtr, fullPtr any
	if rec.PartialHash != "" {
		partialPtr = rec.PartialHash
	}
	if rec.FullHash != "" {
		fullPtr = rec.FullHash
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO file_hashes (entry_id, abs_path, size_bytes, modified_at, partial_hash, full_hash, algorithm, hashed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(entry_id) DO UPDATE SET
			size_bytes = excluded.size_bytes,
			modified_at = excluded.modified_at,
			partial_hash = COALESCE(excluded.partial_hash, file_hashes.partial_hash),
			full_hash = COALESCE(excluded.full_hash, file_hashes.full_hash),
			algorithm = excluded.algorithm,
			hashed_at = excluded.hashed_at`,
		rec.EntryID, rec.AbsPath, rec.SizeBytes, formatTime(rec.ModifiedAt), partialPtr, fullPtr, rec.Algorithm, formatTime(time.Now()),
	)
	return err
}

// CreateDuplicateRun creates a new running duplicate-detection run for scanID.
func (s *Store) CreateDuplicateRun(ctx context.Context, scanID int64, startedAt time.Time) (int64, error) {
	if err := s.checkOpen(); err != nil {
		return 0, err
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	res, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO duplicate_runs (scan_id, status, started_at) VALUES (?, 'running', ?)`,
		scanID, formatTime(startedAt),
	)
	if err != nil {
		return 0, fmt.Errorf("create duplicate run: %w", err)
	}
	return res.LastInsertId()
}

// InsertDuplicateGroup inserts a single duplicate group and its members atomically.
func (s *Store) InsertDuplicateGroup(ctx context.Context, runID int64, g DuplicateGroupInsert) (int64, error) {
	var groupID int64
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO duplicate_groups (run_id, full_hash, size_bytes, file_count, total_bytes, reclaimable_bytes)
			VALUES (?, ?, ?, ?, ?, ?)`,
			runID, g.FullHash, g.SizeBytes, g.FileCount, g.TotalBytes, g.ReclaimableBytes,
		)
		if err != nil {
			return fmt.Errorf("insert duplicate group: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		groupID = id

		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO duplicate_group_members (group_id, entry_id, abs_path, name, modified_at, keep_recommended)
			VALUES (?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()

		for _, m := range g.Members {
			if _, err := stmt.ExecContext(ctx, groupID, m.EntryID, m.AbsPath, m.Name, formatTime(m.ModifiedAt), boolToInt(m.KeepRecommended)); err != nil {
				return fmt.Errorf("insert duplicate member %q: %w", m.AbsPath, err)
			}
		}
		return nil
	})
	return groupID, err
}

// FinishDuplicateRun updates final status and totals for a duplicate run.
func (s *Store) FinishDuplicateRun(ctx context.Context, rec DuplicateRunRecord) error {
	if err := s.checkOpen(); err != nil {
		return err
	}
	completed := time.Now()
	if rec.CompletedAt != nil && !rec.CompletedAt.IsZero() {
		completed = *rec.CompletedAt
	}
	var errMsg any
	if rec.ErrorMessage != "" {
		errMsg = rec.ErrorMessage
	}
	_, err := s.writeDB.ExecContext(context.Background(), `
		UPDATE duplicate_runs
		SET status = ?, completed_at = ?, group_count = ?, duplicate_file_count = ?,
		    total_dup_bytes = ?, reclaimable_bytes = ?, error_count = ?, error_message = ?
		WHERE id = ?`,
		rec.Status, formatTime(completed), rec.GroupCount, rec.DuplicateFileCount,
		rec.TotalDupBytes, rec.ReclaimableBytes, rec.ErrorCount, errMsg, rec.ID,
	)
	return err
}

// GetDuplicateGroups returns paginated duplicate groups for a scan's latest run (or specific runID if > 0).
func (s *Store) GetDuplicateGroups(ctx context.Context, scanID int64, runID int64, limit, offset int) (DuplicateGroupsPage, error) {
	if err := s.checkOpen(); err != nil {
		return DuplicateGroupsPage{}, err
	}
	limit, offset = normalizePagination(limit, offset)

	var run DuplicateRunRecord
	var startedStr string
	var completedStr, errMsg sql.NullString
	var err error
	if runID > 0 {
		err = s.readDB.QueryRowContext(ctx, `
			SELECT id, scan_id, status, started_at, completed_at, group_count, duplicate_file_count,
			       total_dup_bytes, reclaimable_bytes, error_count, error_message
			FROM duplicate_runs WHERE id = ?`, runID).
			Scan(&run.ID, &run.ScanID, &run.Status, &startedStr, &completedStr, &run.GroupCount,
				&run.DuplicateFileCount, &run.TotalDupBytes, &run.ReclaimableBytes, &run.ErrorCount, &errMsg)
	} else {
		err = s.readDB.QueryRowContext(ctx, `
			SELECT id, scan_id, status, started_at, completed_at, group_count, duplicate_file_count,
			       total_dup_bytes, reclaimable_bytes, error_count, error_message
			FROM duplicate_runs WHERE scan_id = ?
			ORDER BY started_at DESC, id DESC LIMIT 1`, scanID).
			Scan(&run.ID, &run.ScanID, &run.Status, &startedStr, &completedStr, &run.GroupCount,
				&run.DuplicateFileCount, &run.TotalDupBytes, &run.ReclaimableBytes, &run.ErrorCount, &errMsg)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return DuplicateGroupsPage{
			Items: make([]DuplicateGroupSummary, 0),
			Page:  PageInfo{Limit: limit, Offset: offset, Total: 0, HasMore: false},
		}, nil
	}
	if err != nil {
		return DuplicateGroupsPage{}, err
	}
	if t, err := parseTime(startedStr); err == nil {
		run.StartedAt = t
	}
	if completedStr.Valid && completedStr.String != "" {
		if t, err := parseTime(completedStr.String); err == nil {
			run.CompletedAt = &t
		}
	}
	run.ErrorMessage = errMsg.String

	var total int64
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM duplicate_groups WHERE run_id = ?`, run.ID).Scan(&total); err != nil {
		return DuplicateGroupsPage{}, err
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, run_id, full_hash, size_bytes, file_count, total_bytes, reclaimable_bytes
		FROM duplicate_groups
		WHERE run_id = ?
		ORDER BY reclaimable_bytes DESC, id ASC
		LIMIT ? OFFSET ?`, run.ID, limit, offset)
	if err != nil {
		return DuplicateGroupsPage{}, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]DuplicateGroupSummary, 0)
	for rows.Next() {
		var g DuplicateGroupSummary
		if err := rows.Scan(&g.ID, &g.RunID, &g.FullHash, &g.SizeBytes, &g.FileCount, &g.TotalBytes, &g.ReclaimableBytes); err != nil {
			return DuplicateGroupsPage{}, err
		}
		items = append(items, g)
	}
	if err := rows.Err(); err != nil {
		return DuplicateGroupsPage{}, err
	}

	return DuplicateGroupsPage{
		Run:   &run,
		Items: items,
		Page: PageInfo{
			Limit:   limit,
			Offset:  offset,
			Total:   total,
			HasMore: int64(offset+len(items)) < total,
		},
	}, nil
}

// GetDuplicateGroupDetails returns one duplicate group and all of its member files.
func (s *Store) GetDuplicateGroupDetails(ctx context.Context, groupID int64) (DuplicateGroupDetails, error) {
	if err := s.checkOpen(); err != nil {
		return DuplicateGroupDetails{}, err
	}
	var g DuplicateGroupSummary
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, run_id, full_hash, size_bytes, file_count, total_bytes, reclaimable_bytes
		FROM duplicate_groups WHERE id = ?`, groupID).
		Scan(&g.ID, &g.RunID, &g.FullHash, &g.SizeBytes, &g.FileCount, &g.TotalBytes, &g.ReclaimableBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return DuplicateGroupDetails{}, fmt.Errorf("%w: duplicate group %d", ErrNotFound, groupID)
	}
	if err != nil {
		return DuplicateGroupDetails{}, err
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT group_id, entry_id, abs_path, name, modified_at, keep_recommended
		FROM duplicate_group_members
		WHERE group_id = ?
		ORDER BY keep_recommended DESC, modified_at ASC, abs_path ASC`, groupID)
	if err != nil {
		return DuplicateGroupDetails{}, err
	}
	defer func() { _ = rows.Close() }()

	members := make([]DuplicateGroupMember, 0)
	for rows.Next() {
		var m DuplicateGroupMember
		var modStr string
		var keep int
		if err := rows.Scan(&m.GroupID, &m.EntryID, &m.AbsPath, &m.Name, &modStr, &keep); err != nil {
			return DuplicateGroupDetails{}, err
		}
		if t, err := parseTime(modStr); err == nil {
			m.ModifiedAt = t
		}
		m.KeepRecommended = keep != 0
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return DuplicateGroupDetails{}, err
	}

	return DuplicateGroupDetails{Group: g, Members: members}, nil
}

// SaveCleanupPreview persists a short-lived cleanup preview snapshot.
func (s *Store) SaveCleanupPreview(ctx context.Context, p CleanupPreviewRecord) error {
	if err := s.checkOpen(); err != nil {
		return err
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO cleanup_previews (token, created_at, expires_at, total_items, estimated_bytes, payload_json)
		VALUES (?, ?, ?, ?, ?, ?)`,
		p.Token, formatTime(p.CreatedAt), formatTime(p.ExpiresAt), p.TotalItems, p.EstimatedBytes, p.PayloadJSON,
	)
	return err
}

// GetCleanupPreview retrieves a stored preview snapshot by token.
func (s *Store) GetCleanupPreview(ctx context.Context, token string) (CleanupPreviewRecord, error) {
	if err := s.checkOpen(); err != nil {
		return CleanupPreviewRecord{}, err
	}
	var p CleanupPreviewRecord
	var createdStr, expiresStr string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT token, created_at, expires_at, total_items, estimated_bytes, payload_json
		FROM cleanup_previews WHERE token = ?`, token).
		Scan(&p.Token, &createdStr, &expiresStr, &p.TotalItems, &p.EstimatedBytes, &p.PayloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return CleanupPreviewRecord{}, fmt.Errorf("%w: cleanup preview %q", ErrNotFound, token)
	}
	if err != nil {
		return CleanupPreviewRecord{}, err
	}
	if t, err := parseTime(createdStr); err == nil {
		p.CreatedAt = t
	}
	if t, err := parseTime(expiresStr); err == nil {
		p.ExpiresAt = t
	}
	return p, nil
}

// DeleteCleanupPreview removes a consumed or expired preview snapshot.
func (s *Store) DeleteCleanupPreview(ctx context.Context, token string) error {
	if err := s.checkOpen(); err != nil {
		return err
	}
	_, err := s.writeDB.ExecContext(ctx, `DELETE FROM cleanup_previews WHERE token = ?`, token)
	return err
}

// RecordCleanupOperation persists a cleanup operation and all per-item results atomically.
func (s *Store) RecordCleanupOperation(ctx context.Context, op CleanupOperationRecord, items []CleanupOperationItemRecord) (int64, error) {
	var opID int64
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var completedPtr, tokenPtr, errPtr any
		if op.CompletedAt != nil && !op.CompletedAt.IsZero() {
			completedPtr = formatTime(*op.CompletedAt)
		}
		if op.PreviewToken != "" {
			tokenPtr = op.PreviewToken
		}
		if op.ErrorSummary != "" {
			errPtr = op.ErrorSummary
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO cleanup_operations (
				preview_token, started_at, completed_at, status, total_items,
				succeeded_count, failed_count, skipped_count, estimated_bytes,
				recovered_bytes, recovery_measured, error_summary
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tokenPtr, formatTime(op.StartedAt), completedPtr, op.Status, op.TotalItems,
			op.SucceededCount, op.FailedCount, op.SkippedCount, op.EstimatedBytes,
			op.RecoveredBytes, boolToInt(op.RecoveryMeasured), errPtr,
		)
		if err != nil {
			return fmt.Errorf("insert cleanup operation: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		opID = id

		if len(items) > 0 {
			stmt, err := tx.PrepareContext(ctx, `
				INSERT INTO cleanup_operation_items (
					operation_id, abs_path, entry_type, category, expected_size, expected_mod_at,
					status, used_trash, recovered_bytes, recovery_measured, error_message
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
			if err != nil {
				return err
			}
			defer func() { _ = stmt.Close() }()
			for _, it := range items {
				var msg any
				if it.ErrorMessage != "" {
					msg = it.ErrorMessage
				}
				if _, err := stmt.ExecContext(ctx,
					opID, it.AbsPath, it.EntryType, it.Category, it.ExpectedSize, formatTime(it.ExpectedModAt),
					it.Status, boolToInt(it.UsedTrash), it.RecoveredBytes, boolToInt(it.RecoveryMeasured), msg,
				); err != nil {
					return fmt.Errorf("insert cleanup item %q: %w", it.AbsPath, err)
				}
			}
		}
		return nil
	})
	return opID, err
}

// GetCleanupHistory returns paginated cleanup operations ordered newest first.
func (s *Store) GetCleanupHistory(ctx context.Context, limit, offset int) (CleanupHistoryPage, error) {
	if err := s.checkOpen(); err != nil {
		return CleanupHistoryPage{}, err
	}
	limit, offset = normalizePagination(limit, offset)

	var total int64
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM cleanup_operations`).Scan(&total); err != nil {
		return CleanupHistoryPage{}, err
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, preview_token, started_at, completed_at, status, total_items,
		       succeeded_count, failed_count, skipped_count, estimated_bytes,
		       recovered_bytes, recovery_measured, error_summary
		FROM cleanup_operations
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return CleanupHistoryPage{}, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]CleanupOperationRecord, 0)
	for rows.Next() {
		var op CleanupOperationRecord
		var token, completedStr, errSum sql.NullString
		var startedStr string
		var measured int
		if err := rows.Scan(
			&op.ID, &token, &startedStr, &completedStr, &op.Status, &op.TotalItems,
			&op.SucceededCount, &op.FailedCount, &op.SkippedCount, &op.EstimatedBytes,
			&op.RecoveredBytes, &measured, &errSum,
		); err != nil {
			return CleanupHistoryPage{}, err
		}
		op.PreviewToken = token.String
		if t, err := parseTime(startedStr); err == nil {
			op.StartedAt = t
		}
		if completedStr.Valid && completedStr.String != "" {
			if t, err := parseTime(completedStr.String); err == nil {
				op.CompletedAt = &t
			}
		}
		op.RecoveryMeasured = measured != 0
		op.ErrorSummary = errSum.String
		items = append(items, op)
	}
	if err := rows.Err(); err != nil {
		return CleanupHistoryPage{}, err
	}

	return CleanupHistoryPage{
		Items: items,
		Page: PageInfo{
			Limit:   limit,
			Offset:  offset,
			Total:   total,
			HasMore: int64(offset+len(items)) < total,
		},
	}, nil
}
