//go:build darwin || linux

package platform

import (
	"fmt"
	"os"
	"syscall"
)

// StatMeta collects Unix file identity, hard-link count, and allocated disk size
// without following symbolic links.
func StatMeta(path string) (FileMeta, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return FileMeta{}, err
	}

	meta := FileMeta{
		LogicalSize: info.Size(),
		IsSymlink:   info.Mode()&os.ModeSymlink != 0,
		ModifiedAt:  info.ModTime(),
	}

	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		meta.AllocatedBytes = int64(st.Blocks) * 512
		meta.AllocatedKnown = true
		meta.FileID = fmt.Sprintf("%d-%d", st.Dev, st.Ino)
		meta.FileIDKnown = true
		meta.LinkCount = uint64(st.Nlink)
		meta.IsHardLink = st.Nlink > 1
	}

	return meta, nil
}
