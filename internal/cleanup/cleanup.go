package cleanup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"storage-pilot/internal/platform"
	"storage-pilot/internal/store"
)

const (
	// CategoryTemp marks OS temporary files and folders.
	CategoryTemp = "temp"
	// CategoryCache marks safely identifiable application cache folders.
	CategoryCache = "cache"
	// CategoryEmptyDir marks empty directories discovered in a scan index.
	CategoryEmptyDir = "empty_dir"
	// CategoryUserSelected marks explicit user-selected non-protected items.
	CategoryUserSelected = "user_selected"

	// RiskSafe indicates low-risk temporary/cache/empty items.
	RiskSafe = "safe"
	// RiskReview indicates items the user should inspect before confirming.
	RiskReview = "review"

	// PreviewTTL defines how long a preview confirmation token remains valid.
	PreviewTTL = 15 * time.Minute
)

var (
	// ErrProtectedPath is returned when an operation targets a protected OS/sensitive path.
	ErrProtectedPath = errors.New("path is protected and cannot be deleted")
	// ErrConfirmationRequired is returned when ConfirmCleanup is called without explicit confirmation.
	ErrConfirmationRequired = errors.New("explicit user confirmation is required")
	// ErrInvalidPreview is returned when a preview token is missing, unknown, or expired.
	ErrInvalidPreview = errors.New("invalid or expired cleanup preview token")
	// ErrTargetChanged is returned when a target changed between preview and confirmation.
	ErrTargetChanged = errors.New("target changed since preview")
)

// Candidate describes a discovered cleanup opportunity (never deleted automatically).
type Candidate struct {
	Path           string    `json:"path"`
	Name           string    `json:"name"`
	EntryType      string    `json:"entryType"`
	Category       string    `json:"category"`
	RiskLevel      string    `json:"riskLevel"`
	EstimatedBytes int64     `json:"estimatedBytes"`
	ItemCount      int64     `json:"itemCount"`
	ModifiedAt     time.Time `json:"modifiedAt"`
	Reason         string    `json:"reason"`
}

// PreviewItem snapshots a validated target at preview time for TOCTOU revalidation.
type PreviewItem struct {
	AbsPath        string    `json:"absPath"`
	EntryType      string    `json:"entryType"`
	Category       string    `json:"category"`
	EstimatedBytes int64     `json:"estimatedBytes"`
	ExpectedSize   int64     `json:"expectedSize"`
	ExpectedModAt  time.Time `json:"expectedModAt"`
}

// Preview describes a validated, time-limited cleanup plan awaiting explicit confirmation.
type Preview struct {
	Token          string        `json:"token"`
	CreatedAt      time.Time     `json:"createdAt"`
	ExpiresAt      time.Time     `json:"expiresAt"`
	Items          []PreviewItem `json:"items"`
	TotalItems     int64         `json:"totalItems"`
	EstimatedBytes int64         `json:"estimatedBytes"`
	Rejected       []Rejected    `json:"rejected,omitempty"`
}

// Rejected explains why a requested path was refused during preview.
type Rejected struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ConfirmRequest executes a previously previewed cleanup after explicit user approval.
type ConfirmRequest struct {
	PreviewToken string `json:"previewToken"`
	Confirmed    bool   `json:"confirmed"`
	// Permanent is ignored for protected paths and defaults to false (Trash/Recycle Bin).
	Permanent bool `json:"permanent,omitempty"`
}

// ItemOutcome reports the real result for one cleanup target.
type ItemOutcome struct {
	AbsPath          string `json:"absPath"`
	Status           string `json:"status"`
	UsedTrash        bool   `json:"usedTrash"`
	EstimatedBytes   int64  `json:"estimatedBytes"`
	RecoveredBytes   int64  `json:"recoveredBytes"`
	RecoveryMeasured bool   `json:"recoveryMeasured"`
	ErrorMessage     string `json:"errorMessage,omitempty"`
}

// Result reports the persisted outcome of a cleanup execution.
type Result struct {
	OperationID      int64         `json:"operationId"`
	Status           string        `json:"status"`
	TotalItems       int64         `json:"totalItems"`
	SucceededCount   int64         `json:"succeededCount"`
	FailedCount      int64         `json:"failedCount"`
	SkippedCount     int64         `json:"skippedCount"`
	EstimatedBytes   int64         `json:"estimatedBytes"`
	RecoveredBytes   int64         `json:"recoveredBytes"`
	RecoveryMeasured bool          `json:"recoveryMeasured"`
	Items            []ItemOutcome `json:"items"`
}

// TrashFunc allows injecting a custom Trash implementation in tests.
type TrashFunc func(path string) (platform.TrashResult, error)

// Service provides safe cleanup discovery, preview, explicit confirmation, and history.
type Service struct {
	store          *store.Store
	protectedPaths []string
	tempDirs       []string
	cacheDirs      []string
	trashFn        TrashFunc
	nowFn          func() time.Time
}

// New creates a Cleanup Service configured with OS-specific protected, temp, and cache paths.
func New(st *store.Store) *Service {
	return &Service{
		store:          st,
		protectedPaths: platform.ProtectedPaths(),
		tempDirs:       platform.TempDirs(),
		cacheDirs:      platform.CacheCandidateDirs(),
		trashFn:        platform.MoveToTrash,
		nowFn:          time.Now,
	}
}

// DiscoverCandidates scans OS temp dirs, safe cache dirs, and optional empty directories
// from scanID. It strictly performs read-only discovery and never deletes anything.
func (s *Service) DiscoverCandidates(ctx context.Context, scanID int64, maxCandidates int) ([]Candidate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if maxCandidates <= 0 {
		maxCandidates = 200
	}

	out := make([]Candidate, 0)
	seen := make(map[string]bool)

	addIfValid := func(c Candidate) {
		if len(out) >= maxCandidates {
			return
		}
		key := pathKey(c.Path)
		if seen[key] {
			return
		}
		if _, err := s.validatePath(c.Path); err != nil {
			return
		}
		seen[key] = true
		out = append(out, c)
	}

	// 1. Direct children of safe temp directories.
	for _, dir := range s.tempDirs {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if len(out) >= maxCandidates || ctx.Err() != nil {
				break
			}
			full := filepath.Join(dir, entry.Name())
			if entry.Type()&fs.ModeSymlink != 0 || entry.Type()&fs.ModeIrregular != 0 {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			size := info.Size()
			count := int64(1)
			eType := store.EntryTypeFile
			if info.IsDir() {
				eType = store.EntryTypeDir
				size, count = boundedDirSize(ctx, full, 2000)
			}
			addIfValid(Candidate{
				Path:           full,
				Name:           entry.Name(),
				EntryType:      eType,
				Category:       CategoryTemp,
				RiskLevel:      RiskSafe,
				EstimatedBytes: size,
				ItemCount:      count,
				ModifiedAt:     info.ModTime(),
				Reason:         "Temporary file or directory",
			})
		}
	}

	// 2. Safely identifiable application cache directories.
	for _, dir := range s.cacheDirs {
		if len(out) >= maxCandidates || ctx.Err() != nil {
			break
		}
		info, err := os.Lstat(dir)
		if err != nil || info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		size, count := boundedDirSize(ctx, dir, 5000)
		addIfValid(Candidate{
			Path:           dir,
			Name:           filepath.Base(dir),
			EntryType:      store.EntryTypeDir,
			Category:       CategoryCache,
			RiskLevel:      RiskReview,
			EstimatedBytes: size,
			ItemCount:      count,
			ModifiedAt:     info.ModTime(),
			Reason:         "Application cache directory",
		})
	}

	// 3. Empty directories from the persisted scan index (if scanID provided).
	if scanID > 0 && s.store != nil && len(out) < maxCandidates {
		remaining := maxCandidates - len(out)
		page, err := s.store.GetEmptyDirectories(ctx, scanID, remaining, 0)
		if err == nil {
			for _, d := range page.Items {
				addIfValid(Candidate{
					Path:           d.AbsPath,
					Name:           d.Name,
					EntryType:      store.EntryTypeDir,
					Category:       CategoryEmptyDir,
					RiskLevel:      RiskSafe,
					EstimatedBytes: 0,
					ItemCount:      1,
					ModifiedAt:     d.ModifiedAt,
					Reason:         "Empty directory",
				})
			}
		}
	}

	return out, nil
}

// CreatePreview validates target paths, snapshots current metadata for TOCTOU defense,
// and stores a time-limited confirmation token in SQLite.
func (s *Service) CreatePreview(ctx context.Context, paths []string, category string) (Preview, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(paths) == 0 {
		return Preview{}, fmt.Errorf("%w: no target paths provided", store.ErrInvalidQuery)
	}
	if category == "" {
		category = CategoryUserSelected
	}

	now := s.nowFn().UTC()
	preview := Preview{
		Token:     newToken(),
		CreatedAt: now,
		ExpiresAt: now.Add(PreviewTTL),
		Items:     make([]PreviewItem, 0, len(paths)),
	}

	seen := make(map[string]bool)
	for _, raw := range paths {
		if ctx.Err() != nil {
			return Preview{}, ctx.Err()
		}
		clean, err := s.validatePath(raw)
		if err != nil {
			preview.Rejected = append(preview.Rejected, Rejected{Path: raw, Reason: err.Error()})
			continue
		}
		key := pathKey(clean)
		if seen[key] {
			continue
		}
		seen[key] = true

		info, err := os.Lstat(clean)
		if err != nil {
			preview.Rejected = append(preview.Rejected, Rejected{Path: clean, Reason: err.Error()})
			continue
		}

		eType := store.EntryTypeFile
		estBytes := info.Size()
		if info.IsDir() {
			eType = store.EntryTypeDir
			estBytes, _ = boundedDirSize(ctx, clean, 10000)
		}

		preview.Items = append(preview.Items, PreviewItem{
			AbsPath:        clean,
			EntryType:      eType,
			Category:       category,
			EstimatedBytes: estBytes,
			ExpectedSize:   info.Size(),
			ExpectedModAt:  info.ModTime().UTC(),
		})
		preview.TotalItems++
		preview.EstimatedBytes += estBytes
	}

	if s.store != nil && len(preview.Items) > 0 {
		payload, err := json.Marshal(preview.Items)
		if err != nil {
			return Preview{}, fmt.Errorf("marshal cleanup preview: %w", err)
		}
		if err := s.store.SaveCleanupPreview(ctx, store.CleanupPreviewRecord{
			Token:          preview.Token,
			CreatedAt:      preview.CreatedAt,
			ExpiresAt:      preview.ExpiresAt,
			TotalItems:     preview.TotalItems,
			EstimatedBytes: preview.EstimatedBytes,
			PayloadJSON:    string(payload),
		}); err != nil {
			return Preview{}, fmt.Errorf("persist cleanup preview: %w", err)
		}
	}

	return preview, nil
}

// ConfirmCleanup executes a previously previewed cleanup operation only after explicit
// confirmation. Every target is revalidated immediately before removal.
func (s *Service) ConfirmCleanup(ctx context.Context, req ConfirmRequest) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !req.Confirmed {
		return Result{}, ErrConfirmationRequired
	}
	if strings.TrimSpace(req.PreviewToken) == "" {
		return Result{}, ErrInvalidPreview
	}
	if s.store == nil {
		return Result{}, fmt.Errorf("%w: store unavailable", ErrInvalidPreview)
	}

	stored, err := s.store.GetCleanupPreview(ctx, req.PreviewToken)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidPreview, err)
	}
	// Always consume the preview token so it cannot be replayed.
	defer func() {
		_ = s.store.DeleteCleanupPreview(context.Background(), req.PreviewToken)
	}()

	now := s.nowFn().UTC()
	if now.After(stored.ExpiresAt) {
		return Result{}, fmt.Errorf("%w: expired at %s", ErrInvalidPreview, stored.ExpiresAt.Format(time.RFC3339))
	}

	var items []PreviewItem
	if err := json.Unmarshal([]byte(stored.PayloadJSON), &items); err != nil {
		return Result{}, fmt.Errorf("%w: corrupt preview payload", ErrInvalidPreview)
	}

	startedAt := now
	result := Result{
		TotalItems:     int64(len(items)),
		EstimatedBytes: stored.EstimatedBytes,
		Items:          make([]ItemOutcome, 0, len(items)),
	}
	dbItems := make([]store.CleanupOperationItemRecord, 0, len(items))
	var errMessages []string
	allMeasured := true

	for _, item := range items {
		if ctx.Err() != nil {
			outcome := ItemOutcome{
				AbsPath:        item.AbsPath,
				Status:         "skipped",
				EstimatedBytes: item.EstimatedBytes,
				ErrorMessage:   ctx.Err().Error(),
			}
			result.SkippedCount++
			result.Items = append(result.Items, outcome)
			dbItems = append(dbItems, toDBItem(item, outcome))
			allMeasured = false
			continue
		}

		outcome := s.executeItem(item, req.Permanent)
		result.Items = append(result.Items, outcome)
		dbItems = append(dbItems, toDBItem(item, outcome))

		switch outcome.Status {
		case "succeeded":
			result.SucceededCount++
			if outcome.RecoveryMeasured {
				result.RecoveredBytes += outcome.RecoveredBytes
			} else {
				allMeasured = false
			}
		case "skipped":
			result.SkippedCount++
			allMeasured = false
		default:
			result.FailedCount++
			allMeasured = false
			if outcome.ErrorMessage != "" {
				errMessages = append(errMessages, outcome.ErrorMessage)
			}
		}
	}

	result.RecoveryMeasured = result.SucceededCount > 0 && allMeasured

	switch {
	case result.SucceededCount == result.TotalItems && result.TotalItems > 0:
		result.Status = "completed"
	case result.SucceededCount > 0:
		result.Status = "partial"
	default:
		result.Status = "failed"
	}

	completedAt := s.nowFn().UTC()
	opID, err := s.store.RecordCleanupOperation(context.Background(), store.CleanupOperationRecord{
		PreviewToken:     req.PreviewToken,
		StartedAt:        startedAt,
		CompletedAt:      &completedAt,
		Status:           result.Status,
		TotalItems:       result.TotalItems,
		SucceededCount:   result.SucceededCount,
		FailedCount:      result.FailedCount,
		SkippedCount:     result.SkippedCount,
		EstimatedBytes:   result.EstimatedBytes,
		RecoveredBytes:   result.RecoveredBytes,
		RecoveryMeasured: result.RecoveryMeasured,
		ErrorSummary:     strings.Join(errMessages, "; "),
	}, dbItems)
	if err != nil {
		return result, fmt.Errorf("persist cleanup operation: %w", err)
	}
	result.OperationID = opID
	return result, nil
}

func (s *Service) executeItem(item PreviewItem, permanent bool) ItemOutcome {
	outcome := ItemOutcome{
		AbsPath:        item.AbsPath,
		EstimatedBytes: item.EstimatedBytes,
	}

	// TOCTOU revalidation immediately prior to deletion.
	clean, err := s.validatePath(item.AbsPath)
	if err != nil {
		outcome.Status = "skipped"
		outcome.ErrorMessage = err.Error()
		return outcome
	}

	info, err := os.Lstat(clean)
	if err != nil {
		outcome.Status = "skipped"
		outcome.ErrorMessage = fmt.Sprintf("target unavailable: %v", err)
		return outcome
	}
	if info.Mode()&fs.ModeSymlink != 0 || info.Mode()&fs.ModeIrregular != 0 {
		outcome.Status = "skipped"
		outcome.ErrorMessage = "target is a symlink or irregular entry"
		return outcome
	}
	if info.Size() != item.ExpectedSize || !info.ModTime().UTC().Equal(item.ExpectedModAt.UTC()) {
		outcome.Status = "skipped"
		outcome.ErrorMessage = ErrTargetChanged.Error()
		return outcome
	}

	if !permanent {
		res, err := s.trashFn(clean)
		if err != nil {
			outcome.Status = "failed"
			outcome.ErrorMessage = err.Error()
			return outcome
		}
		outcome.Status = "succeeded"
		outcome.UsedTrash = res.MovedToTrash
		// Never report estimated bytes as confirmed recovery for Recycle Bin/Trash moves.
		outcome.RecoveredBytes = res.RecoveredBytes
		outcome.RecoveryMeasured = res.RecoveredBytesKnown
		return outcome
	}

	// Explicit permanent removal only for non-protected targets.
	var rmErr error
	if item.EntryType == store.EntryTypeDir {
		rmErr = os.RemoveAll(clean)
	} else {
		rmErr = os.Remove(clean)
	}
	if rmErr != nil {
		outcome.Status = "failed"
		outcome.ErrorMessage = rmErr.Error()
		return outcome
	}
	if _, statErr := os.Lstat(clean); errors.Is(statErr, os.ErrNotExist) {
		outcome.Status = "succeeded"
		outcome.UsedTrash = false
		if item.EntryType == store.EntryTypeFile {
			outcome.RecoveredBytes = item.ExpectedSize
			outcome.RecoveryMeasured = true
		} else {
			outcome.RecoveredBytes = item.EstimatedBytes
			outcome.RecoveryMeasured = false
		}
		return outcome
	}
	outcome.Status = "failed"
	outcome.ErrorMessage = "target still exists after removal attempt"
	return outcome
}

// GetHistory returns paginated cleanup operation history.
func (s *Service) GetHistory(ctx context.Context, limit, offset int) (store.CleanupHistoryPage, error) {
	if s.store == nil {
		return store.CleanupHistoryPage{}, fmt.Errorf("%w: store unavailable", store.ErrStoreClosed)
	}
	return s.store.GetCleanupHistory(ctx, limit, offset)
}

func (s *Service) validatePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty path", store.ErrInvalidQuery)
	}
	if containsTraversalSegment(trimmed) {
		return "", fmt.Errorf("%w: path traversal segment not allowed", ErrProtectedPath)
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %v", store.ErrInvalidQuery, err)
	}
	clean := filepath.Clean(abs)

	// Block filesystem roots (e.g., C:\ or /).
	if filepath.Dir(clean) == clean {
		return "", fmt.Errorf("%w: filesystem root %q", ErrProtectedPath, clean)
	}

	info, err := os.Lstat(clean)
	if err != nil {
		return "", err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: symlinks are not allowed", ErrProtectedPath)
	}
	if info.Mode()&fs.ModeIrregular != 0 {
		return "", fmt.Errorf("%w: irregular entries are not allowed", ErrProtectedPath)
	}

	// Verify parent directory does not resolve through a symlink into a protected location.
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err == nil {
		canonical := filepath.Join(resolvedParent, filepath.Base(clean))
		if s.isProtected(canonical) {
			return "", fmt.Errorf("%w: %q", ErrProtectedPath, clean)
		}
	}

	if s.isProtected(clean) {
		return "", fmt.Errorf("%w: %q", ErrProtectedPath, clean)
	}

	return clean, nil
}

func (s *Service) isProtected(clean string) bool {
	target := pathKey(clean)
	for _, p := range s.protectedPaths {
		prot := pathKey(filepath.Clean(p))
		if prot == "" {
			continue
		}
		if target == prot {
			return true
		}
		// Block descendants of OS system directories, but allow files inside user home dir.
		if isHomeDir(prot) {
			continue
		}
		sep := string(filepath.Separator)
		if !strings.HasSuffix(prot, sep) {
			prot += sep
		}
		if strings.HasPrefix(target, prot) {
			return true
		}
	}
	return false
}

func isHomeDir(protKey string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return protKey == pathKey(filepath.Clean(home))
}

func pathKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func containsTraversalSegment(p string) bool {
	normalized := strings.ReplaceAll(p, `\`, "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func boundedDirSize(ctx context.Context, root string, maxEntries int) (int64, int64) {
	var totalBytes, count int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil || count >= int64(maxEntries) {
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 || d.Type()&fs.ModeIrregular != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() > 0 {
			totalBytes += info.Size()
		}
		count++
		return nil
	})
	return totalBytes, count
}

func toDBItem(item PreviewItem, outcome ItemOutcome) store.CleanupOperationItemRecord {
	return store.CleanupOperationItemRecord{
		AbsPath:          item.AbsPath,
		EntryType:        item.EntryType,
		Category:         item.Category,
		ExpectedSize:     item.ExpectedSize,
		ExpectedModAt:    item.ExpectedModAt,
		Status:           outcome.Status,
		UsedTrash:        outcome.UsedTrash,
		RecoveredBytes:   outcome.RecoveredBytes,
		RecoveryMeasured: outcome.RecoveryMeasured,
		ErrorMessage:     outcome.ErrorMessage,
	}
}

func newToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
