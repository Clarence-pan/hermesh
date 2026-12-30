package diskmon

import "testing"

func TestNormalizeVolumeRoot(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`c:`, `C:\`},
		{`C:\`, `C:\`},
		{`d:/`, `D:\`},
		{`\\nas\share`, `\\nas\share\`},
		{`\\nas\share\`, `\\nas\share\`},
		{``, ``},
	}
	for _, c := range cases {
		if got := NormalizeVolumeRoot(c.in); got != c.want {
			t.Errorf("NormalizeVolumeRoot(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
