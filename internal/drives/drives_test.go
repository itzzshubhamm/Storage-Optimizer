//go:build windows

package drives

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestComputeUsedBytes(t *testing.T) {
	if got := computeUsedBytes(1000, 250); got != 750 {
		t.Fatalf("computeUsedBytes(1000, 250) = %d, want 750", got)
	}
	if got := computeUsedBytes(100, 200); got != 0 {
		t.Fatalf("computeUsedBytes(100, 200) = %d, want 0", got)
	}
}

func TestFormatDriveName(t *testing.T) {
	if got := formatDriveName("Windows", 'C', windows.DRIVE_FIXED); got != "Windows (C:)" {
		t.Fatalf("got %q, want %q", got, "Windows (C:)")
	}
	if got := formatDriveName("", 'D', windows.DRIVE_FIXED); got != "Local Disk (D:)" {
		t.Fatalf("got %q, want %q", got, "Local Disk (D:)")
	}
	if got := formatDriveName("", 'E', windows.DRIVE_REMOVABLE); got != "Removable Disk (E:)" {
		t.Fatalf("got %q, want %q", got, "Removable Disk (E:)")
	}
}

func TestListDrives(t *testing.T) {
	got, err := List()
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("List() returned 0 drives on Windows")
	}
	for _, d := range got {
		if d.MountPoint == "" {
			t.Errorf("drive %+v has empty MountPoint", d)
		}
		if d.Name == "" {
			t.Errorf("drive %+v has empty Name", d)
		}
		if d.TotalBytes > 0 && d.UsedBytes != d.TotalBytes-d.FreeBytes {
			t.Errorf("drive %s: UsedBytes (%d) != TotalBytes (%d) - FreeBytes (%d)",
				d.MountPoint, d.UsedBytes, d.TotalBytes, d.FreeBytes)
		}
	}
}
