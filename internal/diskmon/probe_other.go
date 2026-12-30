//go:build !linux && !darwin && !windows && !ios

package diskmon

func statSpace(string) (free, total uint64, mount string, ok bool) {
	return 0, 0, "", false
}
