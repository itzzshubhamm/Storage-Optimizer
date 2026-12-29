//go:build linux

package platform

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type linuxMount struct {
	mountPoint string
	fsType     string
	source     string
	readOnly   bool
}

// ListDrives enumerates real mounted Linux filesystems from /proc/self/mountinfo
// with per-mount timeouts so offline NFS/CIFS mounts cannot block discovery.
func ListDrives() ([]DriveInfo, error) {
	mounts, err := readLinuxMounts("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}

	results := make([]DriveInfo, len(mounts))
	var wg sync.WaitGroup
	for i, m := range mounts {
		wg.Add(1)
		go func(idx int, mt linuxMount) {
			defer wg.Done()
			results[idx] = probeLinuxMountWithTimeout(mt, DriveProbeTimeout)
		}(i, m)
	}
	wg.Wait()

	return results, nil
}

func probeLinuxMountWithTimeout(m linuxMount, timeout time.Duration) DriveInfo {
	ch := make(chan DriveInfo, 1)
	go func() {
		ch <- probeLinuxMount(m)
	}()
	select {
	case info := <-ch:
		return info
	case <-time.After(timeout):
		return DriveInfo{
			Name:       formatLinuxDriveName(m.mountPoint, m.fsType),
			MountPoint: m.mountPoint,
			FileSystem: m.fsType,
			DriveType:  classifyLinuxDriveType(m.mountPoint, m.fsType, m.source),
			Accessible: false,
			ReadOnly:   m.readOnly,
		}
	}
}

func probeLinuxMount(m linuxMount) DriveInfo {
	driveType := classifyLinuxDriveType(m.mountPoint, m.fsType, m.source)
	var st unix.Statfs_t
	if err := unix.Statfs(m.mountPoint, &st); err != nil {
		return DriveInfo{
			Name:       formatLinuxDriveName(m.mountPoint, m.fsType),
			MountPoint: m.mountPoint,
			FileSystem: m.fsType,
			DriveType:  driveType,
			Accessible: false,
			ReadOnly:   m.readOnly,
		}
	}

	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bfree * bsize
	avail := st.Bavail * bsize

	return DriveInfo{
		Name:               formatLinuxDriveName(m.mountPoint, m.fsType),
		VolumeName:         filepath.Base(m.mountPoint),
		MountPoint:         m.mountPoint,
		FileSystem:         m.fsType,
		DriveType:          driveType,
		TotalBytes:         total,
		FreeBytes:          free,
		FreeBytesAvailable: avail,
		UsedBytes:          ComputeUsedBytes(total, free),
		Accessible:         true,
		ReadOnly:           m.readOnly || st.Flags&unix.ST_RDONLY != 0,
	}
}

func readLinuxMounts(path string) ([]linuxMount, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	seen := make(map[string]bool)
	var mounts []linuxMount

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		parts := strings.SplitN(line, " - ", 2)
		if len(parts) != 2 {
			continue
		}
		left := strings.Fields(parts[0])
		right := strings.Fields(parts[1])
		if len(left) < 6 || len(right) < 2 {
			continue
		}
		mountPoint := unescapeMountInfo(left[4])
		mountOpts := left[5]
		fsType := right[0]
		source := right[1]

		if skipLinuxMount(mountPoint, fsType) || seen[mountPoint] {
			continue
		}
		seen[mountPoint] = true

		ro := false
		for _, opt := range strings.Split(mountOpts, ",") {
			if opt == "ro" {
				ro = true
				break
			}
		}

		mounts = append(mounts, linuxMount{
			mountPoint: mountPoint,
			fsType:     fsType,
			source:     source,
			readOnly:   ro,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", path, err)
	}
	return mounts, nil
}

func skipLinuxMount(mountPoint, fsType string) bool {
	switch fsType {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "cgroup", "cgroup2",
		"overlay", "squashfs", "tracefs", "debugfs", "securityfs", "pstore",
		"bpf", "hugetlbfs", "mqueue", "fusectl", "configfs", "efivarfs",
		"nsfs", "rpc_pipefs", "autofs", "ramfs", "binfmt_misc", "selinuxfs":
		return true
	}
	if strings.HasPrefix(mountPoint, "/proc") ||
		strings.HasPrefix(mountPoint, "/sys") ||
		strings.HasPrefix(mountPoint, "/dev") ||
		strings.HasPrefix(mountPoint, "/run/") ||
		strings.HasPrefix(mountPoint, "/snap/") {
		return true
	}
	return false
}

func classifyLinuxDriveType(mountPoint, fsType, source string) DriveType {
	switch fsType {
	case "nfs", "nfs4", "cifs", "smb3", "smbfs", "fuse.sshfs", "davfs", "ceph", "glusterfs":
		return DriveRemote
	case "iso9660", "udf":
		return DriveOptical
	}
	if strings.HasPrefix(mountPoint, "/media/") || strings.HasPrefix(mountPoint, "/run/media/") {
		return DriveRemovable
	}
	if strings.HasPrefix(source, "/dev/ram") {
		return DriveRAMDisk
	}
	return DriveFixed
}

func formatLinuxDriveName(mountPoint, fsType string) string {
	if mountPoint == "/" {
		return "Root (/)"
	}
	base := filepath.Base(mountPoint)
	if base != "" && base != "." {
		return fmt.Sprintf("%s (%s)", base, mountPoint)
	}
	if fsType != "" {
		return fmt.Sprintf("%s (%s)", strings.ToUpper(fsType), mountPoint)
	}
	return mountPoint
}

func unescapeMountInfo(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}
