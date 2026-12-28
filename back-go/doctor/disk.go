package doctor

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func available(path string) (uint64, bool) {
	path, err := filepath.Abs(path)
	if err != nil {
		return 0, false
	}
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if path == filepath.Dir(path) {
			return 0, false
		}
		path = filepath.Dir(path)
	}
	var found unix.Statfs_t
	if err := unix.Statfs(path, &found); err != nil {
		return 0, false
	}
	return found.Bavail * uint64(found.Bsize), true
}
