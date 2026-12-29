package cleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"storage-pilot/internal/platform"
	"storage-pilot/internal/store"
)

func newTestCleanup(t *testing.T) (*Service, *store.Store, string) {
	t.Helper()
	st, err := store.Open(context.Background(), store.Options{
		Path: filepath.Join(t.TempDir(), "cleanup.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	work := t.TempDir()
	svc := New(st)
	svc.tempDirs = []string{work}
	svc.cacheDirs = nil
	svc.protectedPaths = append(svc.protectedPaths, filepath.Join(work, "protected"))
	return svc, st, work
}

func TestCleanupProtectedPathsAndConfirmationRules(t *testing.T) {
	svc, _, work := newTestCleanup(t)
	ctx := context.Background()

	protDir := filepath.Join(work, "protected")
	protFile := filepath.Join(protDir, "important.sys")
	if err := os.MkdirAll(protDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(protFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	preview, err := svc.CreatePreview(ctx, []string{protFile, filepath.Join(work, "..", "escape")}, CategoryTemp)
	if err != nil {
		t.Fatalf("CreatePreview: %v", err)
	}
	if len(preview.Items) != 0 || len(preview.Rejected) != 2 {
		t.Fatalf("expected all protected/traversal paths rejected, got %+v", preview)
	}

	// Explicit confirmation is mandatory.
	if _, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: "any", Confirmed: false}); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("expected ErrConfirmationRequired, got %v", err)
	}
	if _, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: "nonexistent", Confirmed: true}); !errors.Is(err, ErrInvalidPreview) {
		t.Fatalf("expected ErrInvalidPreview, got %v", err)
	}
}

func TestCleanupPreviewConfirmTOCTOUTrashAndHistory(t *testing.T) {
	svc, _, work := newTestCleanup(t)
	ctx := context.Background()

	fOK := filepath.Join(work, "ok.tmp")
	fChanged := filepath.Join(work, "changed.tmp")
	fFail := filepath.Join(work, "fail.tmp")
	for _, f := range []string{fOK, fChanged, fFail} {
		if err := os.WriteFile(f, []byte("1234567890"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Discovery must never delete anything.
	cands, err := svc.DiscoverCandidates(ctx, 0, 50)
	if err != nil || len(cands) != 3 {
		t.Fatalf("DiscoverCandidates: %+v err=%v", cands, err)
	}

	var trashed []string
	svc.trashFn = func(p string) (platform.TrashResult, error) {
		if filepath.Base(p) == "fail.tmp" {
			return platform.TrashResult{}, errors.New("file locked")
		}
		trashed = append(trashed, p)
		return platform.TrashResult{MovedToTrash: true, RecoveredBytes: 0, RecoveredBytesKnown: false}, nil
	}

	preview, err := svc.CreatePreview(ctx, []string{fOK, fChanged, fFail}, CategoryTemp)
	if err != nil {
		t.Fatalf("CreatePreview: %v", err)
	}
	if preview.TotalItems != 3 || preview.EstimatedBytes != 30 {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	// Mutate changed.tmp between preview and confirmation (TOCTOU test).
	if err := os.WriteFile(fChanged, []byte("modified-content-longer"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: preview.Token, Confirmed: true})
	if err != nil {
		t.Fatalf("ConfirmCleanup: %v", err)
	}
	if res.Status != "partial" || res.SucceededCount != 1 || res.SkippedCount != 1 || res.FailedCount != 1 {
		t.Fatalf("unexpected cleanup result: %+v", res)
	}
	// Trash moves must NEVER report estimated bytes as confirmed recovered bytes.
	if res.RecoveryMeasured || res.RecoveredBytes != 0 {
		t.Fatalf("expected unmeasured 0 recovered bytes for Trash move, got %+v", res)
	}
	if len(trashed) != 1 || trashed[0] != fOK {
		t.Fatalf("unexpected trashed list: %v", trashed)
	}

	// Replaying the consumed preview token must fail.
	if _, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: preview.Token, Confirmed: true}); !errors.Is(err, ErrInvalidPreview) {
		t.Fatalf("expected replay token rejection, got %v", err)
	}

	// History persisted.
	hist, err := svc.GetHistory(ctx, 10, 0)
	if err != nil || hist.Page.Total != 1 || hist.Items[0].Status != "partial" {
		t.Fatalf("GetHistory: %+v err=%v", hist, err)
	}
}

func TestCleanupPermanentDeleteMeasuresRecoveryAndExpiry(t *testing.T) {
	svc, _, work := newTestCleanup(t)
	ctx := context.Background()
	now := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	svc.nowFn = func() time.Time { return now }

	f := filepath.Join(work, "perm.tmp")
	if err := os.WriteFile(f, []byte("abcdefgh"), 0o644); err != nil {
		t.Fatal(err)
	}

	preview, err := svc.CreatePreview(ctx, []string{f}, CategoryTemp)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: preview.Token, Confirmed: true, Permanent: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" || !res.RecoveryMeasured || res.RecoveredBytes != 8 {
		t.Fatalf("unexpected permanent cleanup result: %+v", res)
	}
	if _, err := os.Lstat(f); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file deleted, stat err=%v", err)
	}

	// Expired preview rejected.
	f2 := filepath.Join(work, "exp.tmp")
	_ = os.WriteFile(f2, []byte("123"), 0o644)
	expPreview, err := svc.CreatePreview(ctx, []string{f2}, CategoryTemp)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(PreviewTTL + time.Minute)
	if _, err := svc.ConfirmCleanup(ctx, ConfirmRequest{PreviewToken: expPreview.Token, Confirmed: true}); !errors.Is(err, ErrInvalidPreview) {
		t.Fatalf("expected expired preview error, got %v", err)
	}
}
