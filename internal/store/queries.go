package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// GetScanHistory returns paginated scan records ordered newest first.
func (s *Store) GetScanHistory(ctx context.Context, limit, offset int) (ScanHistoryPage, error) {
	if err := s.checkOpen(); err != nil {
		return ScanHistoryPage{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	limit, offset = normalizePagination(limit, offset)

	var total int64
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM scans`).Scan(&total); err != nil {
		return ScanHistoryPage{}, fmt.Errorf("count scans: %w", err)
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, runtime_scan_id, root_path, status, started_at, completed_at,
		       total_files, total_dirs, total_bytes, error_count, duration_ms, error_message
		FROM scans
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return ScanHistoryPage{}, fmt.Errorf("query scan history: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]ScanRecord, 0)
	for rows.Next() {
		rec, err := scanScanRecord(rows)
		if err != nil {
			return ScanHistoryPage{}, err
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return ScanHistoryPage{}, fmt.Errorf("iterate scan history: %w", err)
	}

	return ScanHistoryPage{
		Items: items,
		Page: PageInfo{
			Limit:   limit,
			Offset:  offset,
			Total:   total,
			HasMore: int64(offset+len(items)) < total,
		},
	}, nil
}

// GetScanSummary returns a scan record along with its category and extension stats.
func (s *Store) GetScanSummary(ctx context.Context, scanID int64) (ScanSummary, error) {
	if err := s.checkOpen(); err != nil {
		return ScanSummary{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rec, err := s.getScanByID(ctx, scanID)
	if err != nil {
		return ScanSummary{}, err
	}
	catStats, err := s.GetCategoryStats(ctx, scanID)
	if err != nil {
		return ScanSummary{}, err
	}
	extStats, err := s.GetExtensionStats(ctx, scanID)
	if err != nil {
		return ScanSummary{}, err
	}

	return ScanSummary{
		Scan:           rec,
		CategoryStats:  catStats,
		ExtensionStats: extStats,
	}, nil
}

// GetCategoryStats returns per-category aggregates for a scan ordered by total bytes descending.
func (s *Store) GetCategoryStats(ctx context.Context, scanID int64) ([]CategoryStat, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT category, file_count, total_bytes
		FROM category_stats
		WHERE scan_id = ?
		ORDER BY total_bytes DESC, category ASC`, scanID)
	if err != nil {
		return nil, fmt.Errorf("query category stats: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	stats := make([]CategoryStat, 0)
	for rows.Next() {
		var cs CategoryStat
		if err := rows.Scan(&cs.Category, &cs.FileCount, &cs.TotalBytes); err != nil {
			return nil, fmt.Errorf("scan category stat: %w", err)
		}
		stats = append(stats, cs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate category stats: %w", err)
	}
	return stats, nil
}

// GetExtensionStats returns per-extension aggregates for a scan ordered by total bytes descending.
func (s *Store) GetExtensionStats(ctx context.Context, scanID int64) ([]ExtensionStat, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT extension, file_count, total_bytes
		FROM extension_stats
		WHERE scan_id = ?
		ORDER BY total_bytes DESC, extension ASC`, scanID)
	if err != nil {
		return nil, fmt.Errorf("query extension stats: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	stats := make([]ExtensionStat, 0)
	for rows.Next() {
		var es ExtensionStat
		if err := rows.Scan(&es.Extension, &es.FileCount, &es.TotalBytes); err != nil {
			return nil, fmt.Errorf("scan extension stat: %w", err)
		}
		stats = append(stats, es)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate extension stats: %w", err)
	}
	return stats, nil
}

// GetDirectoryChildren returns paginated direct children of a directory within a scan.
// If req.ParentID is nil, the scan's root directory is resolved automatically.
func (s *Store) GetDirectoryChildren(ctx context.Context, req DirectoryChildrenRequest) (DirectoryChildrenPage, error) {
	if err := s.checkOpen(); err != nil {
		return DirectoryChildrenPage{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if req.ScanID <= 0 {
		return DirectoryChildrenPage{}, fmt.Errorf("%w: scanId must be positive", ErrInvalidQuery)
	}

	orderBy, err := resolveOrderBy(req.SortBy, req.SortOrder)
	if err != nil {
		return DirectoryChildrenPage{}, err
	}
	limit, offset := normalizePagination(req.Limit, req.Offset)

	var parent EntryRecord
	if req.ParentID == nil {
		parent, err = s.getRootEntry(ctx, req.ScanID)
	} else {
		parent, err = s.getEntryByID(ctx, req.ScanID, *req.ParentID)
	}
	if err != nil {
		return DirectoryChildrenPage{}, err
	}

	var total int64
	if err := s.readDB.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM entries WHERE scan_id = ? AND parent_id = ?`,
		req.ScanID,
		parent.ID,
	).Scan(&total); err != nil {
		return DirectoryChildrenPage{}, fmt.Errorf("count directory children: %w", err)
	}

	query := fmt.Sprintf(`
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE scan_id = ? AND parent_id = ?
		ORDER BY entry_type ASC, %s, id ASC
		LIMIT ? OFFSET ?`, orderBy)

	rows, err := s.readDB.QueryContext(ctx, query, req.ScanID, parent.ID, limit, offset)
	if err != nil {
		return DirectoryChildrenPage{}, fmt.Errorf("query directory children: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	dirs := make([]EntryRecord, 0)
	files := make([]EntryRecord, 0)
	count := 0
	for rows.Next() {
		entry, err := scanEntryRecord(rows)
		if err != nil {
			return DirectoryChildrenPage{}, err
		}
		if entry.EntryType == EntryTypeDir {
			dirs = append(dirs, entry)
		} else {
			files = append(files, entry)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return DirectoryChildrenPage{}, fmt.Errorf("iterate directory children: %w", err)
	}

	return DirectoryChildrenPage{
		Parent:      &parent,
		Directories: dirs,
		Files:       files,
		Page: PageInfo{
			Limit:   limit,
			Offset:  offset,
			Total:   total,
			HasMore: int64(offset+count) < total,
		},
	}, nil
}

// QueryFiles returns paginated files matching parameterized filters and whitelisted sorting.
func (s *Store) QueryFiles(ctx context.Context, req FileQueryRequest) (FileQueryPage, error) {
	if err := s.checkOpen(); err != nil {
		return FileQueryPage{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if req.ScanID <= 0 {
		return FileQueryPage{}, fmt.Errorf("%w: scanId must be positive", ErrInvalidQuery)
	}
	if req.MinSize != nil && *req.MinSize < 0 {
		return FileQueryPage{}, fmt.Errorf("%w: minSize cannot be negative", ErrInvalidQuery)
	}
	if req.MaxSize != nil && *req.MaxSize < 0 {
		return FileQueryPage{}, fmt.Errorf("%w: maxSize cannot be negative", ErrInvalidQuery)
	}
	if req.MinSize != nil && req.MaxSize != nil && *req.MinSize > *req.MaxSize {
		return FileQueryPage{}, fmt.Errorf("%w: minSize cannot exceed maxSize", ErrInvalidQuery)
	}
	if req.ModifiedAfter != nil && req.ModifiedBefore != nil && req.ModifiedAfter.After(*req.ModifiedBefore) {
		return FileQueryPage{}, fmt.Errorf("%w: modifiedAfter cannot be after modifiedBefore", ErrInvalidQuery)
	}

	orderBy, err := resolveOrderBy(req.SortBy, req.SortOrder)
	if err != nil {
		return FileQueryPage{}, err
	}
	limit, offset := normalizePagination(req.Limit, req.Offset)

	clauses := []string{"scan_id = ?", "entry_type = ?"}
	args := []any{req.ScanID, EntryTypeFile}

	if req.MinSize != nil {
		clauses = append(clauses, "size_bytes >= ?")
		args = append(args, *req.MinSize)
	}
	if req.MaxSize != nil {
		clauses = append(clauses, "size_bytes <= ?")
		args = append(args, *req.MaxSize)
	}
	if ext := normalizeExtension(req.Extension); ext != "" {
		clauses = append(clauses, "extension = ?")
		args = append(args, ext)
	}
	if cat := strings.TrimSpace(req.Category); cat != "" {
		if cat == CategoryOther {
			known := AllKnownExtensions()
			if len(known) > 0 {
				placeholders := makePlaceholders(len(known))
				clauses = append(clauses, fmt.Sprintf("(extension = '' OR extension NOT IN (%s))", placeholders))
				for _, e := range known {
					args = append(args, e)
				}
			}
		} else {
			exts := ExtensionsForCategory(cat)
			if len(exts) == 0 {
				return FileQueryPage{}, fmt.Errorf("%w: unknown category %q", ErrInvalidQuery, cat)
			}
			placeholders := makePlaceholders(len(exts))
			clauses = append(clauses, fmt.Sprintf("extension IN (%s)", placeholders))
			for _, e := range exts {
				args = append(args, e)
			}
		}
	}
	if substr := strings.TrimSpace(req.NameContains); substr != "" {
		clauses = append(clauses, `name LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(substr)+"%")
	}
	if prefix := strings.TrimSpace(req.PathPrefix); prefix != "" {
		if filepath.IsAbs(prefix) {
			clean := filepath.Clean(prefix)
			sep := string(filepath.Separator)
			withSep := clean
			if !strings.HasSuffix(withSep, sep) {
				withSep += sep
			}
			clauses = append(clauses, `(abs_path = ? OR abs_path LIKE ? ESCAPE '\')`)
			args = append(args, clean, escapeLike(withSep)+"%")
		} else {
			clean := filepath.ToSlash(filepath.Clean(prefix))
			clean = strings.TrimPrefix(clean, "./")
			if clean != "" && clean != "." {
				clauses = append(clauses, `(rel_path = ? OR rel_path LIKE ? ESCAPE '\')`)
				args = append(args, clean, escapeLike(clean+"/")+"%")
			}
		}
	}
	if req.ModifiedAfter != nil {
		clauses = append(clauses, "modified_at >= ?")
		args = append(args, formatTime(*req.ModifiedAfter))
	}
	if req.ModifiedBefore != nil {
		clauses = append(clauses, "modified_at <= ?")
		args = append(args, formatTime(*req.ModifiedBefore))
	}

	whereSQL := strings.Join(clauses, " AND ")

	var total int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM entries WHERE %s", whereSQL)
	if err := s.readDB.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return FileQueryPage{}, fmt.Errorf("count filtered files: %w", err)
	}

	querySQL := fmt.Sprintf(`
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE %s
		ORDER BY %s, id ASC
		LIMIT ? OFFSET ?`, whereSQL, orderBy)

	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := s.readDB.QueryContext(ctx, querySQL, queryArgs...)
	if err != nil {
		return FileQueryPage{}, fmt.Errorf("query filtered files: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]EntryRecord, 0)
	for rows.Next() {
		entry, err := scanEntryRecord(rows)
		if err != nil {
			return FileQueryPage{}, err
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return FileQueryPage{}, fmt.Errorf("iterate filtered files: %w", err)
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

// GetLargestFiles returns the top-N largest files for a scan directly from SQLite.
func (s *Store) GetLargestFiles(ctx context.Context, scanID int64, limit int) ([]EntryRecord, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if scanID <= 0 {
		return nil, fmt.Errorf("%w: scanId must be positive", ErrInvalidQuery)
	}
	limit, _ = normalizePagination(limit, 0)

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE scan_id = ? AND entry_type = ?
		ORDER BY size_bytes DESC, abs_path ASC
		LIMIT ?`, scanID, EntryTypeFile, limit)
	if err != nil {
		return nil, fmt.Errorf("query largest files: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]EntryRecord, 0)
	for rows.Next() {
		entry, err := scanEntryRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate largest files: %w", err)
	}
	return items, nil
}

func (s *Store) getScanByID(ctx context.Context, scanID int64) (ScanRecord, error) {
	row := s.readDB.QueryRowContext(ctx, `
		SELECT id, runtime_scan_id, root_path, status, started_at, completed_at,
		       total_files, total_dirs, total_bytes, error_count, duration_ms, error_message
		FROM scans
		WHERE id = ?`, scanID)
	rec, err := scanScanRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanRecord{}, fmt.Errorf("%w: scan %d", ErrNotFound, scanID)
	}
	return rec, err
}

func (s *Store) getRootEntry(ctx context.Context, scanID int64) (EntryRecord, error) {
	row := s.readDB.QueryRowContext(ctx, `
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE scan_id = ? AND parent_id IS NULL
		LIMIT 1`, scanID)
	entry, err := scanEntryRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return EntryRecord{}, fmt.Errorf("%w: root entry for scan %d", ErrNotFound, scanID)
	}
	return entry, err
}

func (s *Store) getEntryByID(ctx context.Context, scanID, entryID int64) (EntryRecord, error) {
	row := s.readDB.QueryRowContext(ctx, `
		SELECT id, scan_id, parent_id, name, abs_path, rel_path,
		       extension, entry_type, size_bytes, modified_at, mode, inspected
		FROM entries
		WHERE scan_id = ? AND id = ?`, scanID, entryID)
	entry, err := scanEntryRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return EntryRecord{}, fmt.Errorf("%w: entry %d in scan %d", ErrNotFound, entryID, scanID)
	}
	return entry, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanScanRecord(r rowScanner) (ScanRecord, error) {
	var rec ScanRecord
	var startedStr string
	var completedStr sql.NullString
	var durationMs sql.NullInt64
	var errMsg sql.NullString

	if err := r.Scan(
		&rec.ID,
		&rec.RuntimeScanID,
		&rec.RootPath,
		&rec.Status,
		&startedStr,
		&completedStr,
		&rec.TotalFiles,
		&rec.TotalDirs,
		&rec.TotalBytes,
		&rec.ErrorCount,
		&durationMs,
		&errMsg,
	); err != nil {
		return ScanRecord{}, err
	}

	started, err := parseTime(startedStr)
	if err != nil {
		return ScanRecord{}, fmt.Errorf("parse started_at %q: %w", startedStr, err)
	}
	rec.StartedAt = started

	if completedStr.Valid && completedStr.String != "" {
		completed, err := parseTime(completedStr.String)
		if err != nil {
			return ScanRecord{}, fmt.Errorf("parse completed_at %q: %w", completedStr.String, err)
		}
		rec.CompletedAt = &completed
	}
	if durationMs.Valid {
		v := durationMs.Int64
		rec.DurationMs = &v
	}
	if errMsg.Valid {
		rec.ErrorMessage = errMsg.String
	}
	return rec, nil
}

func scanEntryRecord(r rowScanner) (EntryRecord, error) {
	var entry EntryRecord
	var parentID sql.NullInt64
	var modStr string
	var mode int64
	var inspected int

	if err := r.Scan(
		&entry.ID,
		&entry.ScanID,
		&parentID,
		&entry.Name,
		&entry.AbsPath,
		&entry.RelPath,
		&entry.Extension,
		&entry.EntryType,
		&entry.SizeBytes,
		&modStr,
		&mode,
		&inspected,
	); err != nil {
		return EntryRecord{}, err
	}

	if parentID.Valid {
		v := parentID.Int64
		entry.ParentID = &v
	}
	modTime, err := parseTime(modStr)
	if err != nil {
		return EntryRecord{}, fmt.Errorf("parse modified_at %q: %w", modStr, err)
	}
	entry.ModifiedAt = modTime
	entry.Mode = uint32(mode)
	entry.Inspected = inspected != 0
	return entry, nil
}

func resolveOrderBy(sortBy, sortOrder string) (string, error) {
	field := strings.ToLower(strings.TrimSpace(sortBy))
	order := strings.ToLower(strings.TrimSpace(sortOrder))

	var col string
	var defaultOrder string
	switch field {
	case "", SortBySize:
		col = "size_bytes"
		defaultOrder = "DESC"
	case SortByName:
		col = "name COLLATE NOCASE"
		defaultOrder = "ASC"
	case SortByModified:
		col = "modified_at"
		defaultOrder = "DESC"
	default:
		return "", fmt.Errorf("%w: unsupported sort field %q", ErrInvalidQuery, sortBy)
	}

	var dir string
	switch order {
	case "":
		dir = defaultOrder
	case SortAsc:
		dir = "ASC"
	case SortDesc:
		dir = "DESC"
	default:
		return "", fmt.Errorf("%w: unsupported sort order %q", ErrInvalidQuery, sortOrder)
	}

	return col + " " + dir, nil
}

func makePlaceholders(n int) string {
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
