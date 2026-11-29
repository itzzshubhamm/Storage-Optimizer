package app

import (
	"path/filepath"
	"testing"
)

func TestAppListDrives(t *testing.T) {
	svc := New(nil)
	drivesList, err := svc.ListDrives()
	if err != nil {
		t.Fatalf("ListDrives() returned error: %v", err)
	}
	if len(drivesList) == 0 {
		t.Fatal("ListDrives() returned 0 drives")
	}
}

func TestAppScanPath(t *testing.T) {
	dir := t.TempDir()
	svc := New(nil)

	res, err := svc.ScanPath(dir)
	if err != nil {
		t.Fatalf("ScanPath(%q) returned error: %v", dir, err)
	}
	if res.RootPath != filepath.Clean(dir) {
		t.Errorf("RootPath = %q, want %q", res.RootPath, filepath.Clean(dir))
	}
}
