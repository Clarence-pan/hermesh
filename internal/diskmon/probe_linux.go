//go:build linux

package diskmon

import (
	"bufio"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func statSpace(dir string) (free, total uint64, mount string, ok bool) {
	var fs unix.Statfs_t
	if unix.Statfs(dir, &fs) != nil {
		return 0, 0, "", false
	}
	// Linux 的 Frsize 才是片段大小；为 0 时退回 Bsize。Bavail 是非 root 可用块数。
	bsize := uint64(fs.Frsize)
	if bsize == 0 {
		bsize = uint64(fs.Bsize)
	}
	return fs.Bavail * bsize, fs.Blocks * bsize, linuxMount(dir), true
}

func linuxMount(dir string) string {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return dir
	}
	defer f.Close()
	best := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// mountinfo: … mountpoint … ；字段 5 是挂载点，路径里的空格写成 \040。
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		mp := unescapeMount(fields[4])
		if dir == mp || strings.HasPrefix(dir, strings.TrimRight(mp, "/")+"/") || mp == "/" {
			if len(mp) >= len(best) {
				best = mp
			}
		}
	}
	if best == "" {
		return dir
	}
	return best
}

func unescapeMount(s string) string {
	s = strings.ReplaceAll(s, `\040`, " ")
	s = strings.ReplaceAll(s, `\011`, "\t")
	s = strings.ReplaceAll(s, `\012`, "\n")
	s = strings.ReplaceAll(s, `\134`, `\`)
	return s
}
