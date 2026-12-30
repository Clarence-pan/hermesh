//go:build darwin && !ios

package diskmon

import "golang.org/x/sys/unix"

func statSpace(dir string) (free, total uint64, mount string, ok bool) {
	var fs unix.Statfs_t
	if unix.Statfs(dir, &fs) != nil {
		return 0, 0, "", false
	}
	bsize := uint64(fs.Bsize)
	mnt := unix.ByteSliceToString(fs.Mntonname[:])
	if mnt == "" {
		mnt = dir
	}
	return fs.Bavail * bsize, fs.Blocks * bsize, mnt, true
}
