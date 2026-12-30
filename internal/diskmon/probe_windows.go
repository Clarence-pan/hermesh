//go:build windows

package diskmon

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func statSpace(dir string) (free, total uint64, mount string, ok bool) {
	vol, err := VolumeRoot(dir)
	if err != nil {
		vol = dir
	}
	p, err := windows.UTF16PtrFromString(vol)
	if err != nil {
		return 0, 0, "", false
	}
	var totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) != nil {
		return 0, 0, "", false
	}
	return free, total, vol, true
}

// VolumeRoot 把路径归一成卷根（如 C:\），便于按盘符去重。
func VolumeRoot(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
		return "", err
	}
	root := windows.UTF16ToString(buf)
	if root == "" {
		return NormalizeVolumeRoot(abs), nil
	}
	return NormalizeVolumeRoot(root), nil
}
