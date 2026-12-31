//go:build windows

package diskmon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVolumeRootNormalizes(t *testing.T) {
	root, err := VolumeRoot(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if root == "" || !strings.HasSuffix(root, `\`) {
		t.Fatalf("volume root %q", root)
	}
	again, err := VolumeRoot(filepath.Join(os.TempDir(), "hermesh-diskmon-missing"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(root, again) {
		t.Fatalf("same volume: %q vs %q", root, again)
	}
}
