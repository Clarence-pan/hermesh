package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestMain(m *testing.M) {
	if IsProbe() {
		os.Exit(ProbeMain())
	}
	os.Exit(m.Run())
}

func TestExpandHome(t *testing.T) {
	home := "/Users/me"
	got, err := ExpandHome("~/.ssh", home)
	if err != nil || got != "/Users/me/.ssh" {
		t.Fatalf("~/.ssh: %q %v", got, err)
	}
	got, err = ExpandHome("~", home)
	if err != nil || got != home {
		t.Fatalf("~: %q %v", got, err)
	}
	got, err = ExpandHome("/etc/passwd", home)
	if err != nil || got != "/etc/passwd" {
		t.Fatalf("abs: %q %v", got, err)
	}
	if _, err := ExpandHome("~other/.ssh", home); err == nil {
		t.Fatal("expected unsupported ~other")
	}
}

func TestResolveRulePathKeepsGlob(t *testing.T) {
	got, err := ResolveRulePath("~/Documents/private/*", "/Users/me")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/Users/me/Documents/private/*" {
		t.Fatalf("got %q", got)
	}
}

func TestGlobToRegex(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"/Users/me/Documents/private/*", `^/Users/me/Documents/private/[^/]*$`},
		{"/tmp/file?.txt", `^/tmp/file[^/]\.txt$`},
		{"/opt/**/secret", `^/opt/(?:.*/)?secret$`},
		{"/data/[ab].pem", `^/data/[ab]\.pem$`},
	}
	for _, c := range cases {
		got, err := globToRegex(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("%s: got %s want %s", c.in, got, c.want)
		}
	}
	if _, err := globToRegex("/tmp/[abc"); err == nil {
		t.Fatal("expected unclosed class")
	}
}

func TestGenerateProfileDenyKinds(t *testing.T) {
	home := t.TempDir()
	cfg := Config{Rules: []Rule{
		{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW},
		{Path: "~/notes.txt", Match: MatchFile, Deny: DenyWrite},
		{Path: "~/Documents/private/*", Match: MatchGlob, Deny: DenyRW},
	}}
	profile, err := GenerateProfile(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(profile, "(version 1)") || !strings.Contains(profile, "(allow default)") {
		t.Fatalf("header: %s", profile)
	}
	ssh := filepath.Join(home, ".ssh")
	if !strings.Contains(profile, `(deny file-read* file-write* (subpath "`+ssh+`")`) {
		t.Fatalf("deny rw tree missing:\n%s", profile)
	}
	notes := filepath.Join(home, "notes.txt")
	if !strings.Contains(profile, `(deny file-write* (literal "`+notes+`")`) {
		t.Fatalf("deny write file missing:\n%s", profile)
	}
	if !strings.Contains(profile, `(deny file-read* file-write* (regex #"^`+regexpEscapePath(filepath.Join(home, "Documents/private"))+`/[^/]*$"))`) {
		t.Fatalf("glob deny missing:\n%s", profile)
	}
	if strings.Contains(profile, "~") {
		t.Fatalf("profile still has ~:\n%s", profile)
	}
}

func regexpEscapePath(p string) string {
	return strings.ReplaceAll(p, `\`, `\\`)
}

func TestGenerateProfileEscapesQuotes(t *testing.T) {
	home := t.TempDir()
	weird := filepath.Join(home, `a"b`)
	cfg := Config{Rules: []Rule{{Path: weird, Match: MatchFile, Deny: DenyWrite}}}
	profile, err := GenerateProfile(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(profile, `a\"b`) {
		t.Fatalf("quote not escaped:\n%s", profile)
	}
}

func TestPathFormsIncludeSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	forms := pathForms(link)
	foundReal, foundLink := false, false
	for _, f := range forms {
		if f == real {
			foundReal = true
		}
		if f == link {
			foundLink = true
		}
	}
	if !foundReal || !foundLink {
		t.Fatalf("forms %v", forms)
	}
}

func TestDarwinAliases(t *testing.T) {
	got := darwinAliases("/tmp/secret")
	if len(got) != 1 || got[0] != "/private/tmp/secret" {
		t.Fatalf("%v", got)
	}
	got = darwinAliases("/private/var/folders/x")
	if len(got) != 1 || got[0] != "/var/folders/x" {
		t.Fatalf("%v", got)
	}
}

func TestCommandLine(t *testing.T) {
	bin, args := CommandLine("/usr/bin/true", []string{"--flag"}, "/tmp/agents.sb")
	if bin != sandboxExec {
		t.Fatalf("bin %s", bin)
	}
	want := []string{"-f", "/tmp/agents.sb", "--", "/usr/bin/true", "--flag"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args %v", args)
	}
}

func TestWrapDisabledIsNoop(t *testing.T) {
	t.Setenv("HERMESH_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
	Invalidate()
	bin, args, err := Wrap("/bin/echo", []string{"hi"})
	if err != nil {
		t.Fatal(err)
	}
	if bin != "/bin/echo" || len(args) != 1 || args[0] != "hi" {
		t.Fatalf("%s %v", bin, args)
	}
}

func TestConfigRoundTripKeepsTildeAndAutoApproval(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	initial := `
[auto_approval]
mode = "shadow"
threshold = 0.91
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Enabled: true, Rules: []Rule{{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW}}}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[auto_approval]") || !strings.Contains(string(raw), `path = "~/.ssh"`) && !strings.Contains(string(raw), `path = '~/.ssh'`) {
		// BurntSushi may quote with double quotes.
		if !strings.Contains(string(raw), "~/.ssh") || !strings.Contains(string(raw), "auto_approval") {
			t.Fatalf("saved file:\n%s", raw)
		}
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.AllowUnsandboxedExec || len(got.Rules) != 1 || got.Rules[0].Path != "~/.ssh" {
		t.Fatalf("%+v", got)
	}
}

func TestSaveKeepsWorkspaceSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	initial := `
[workspace]
scratch_prefix = "~/.her/workspace"
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Config{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[workspace]") || !strings.Contains(string(raw), "scratch_prefix") {
		t.Fatalf("sandbox save dropped [workspace]:\n%s", raw)
	}
}

func TestLoadMissingIsOff(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.AllowUnsandboxedExec || len(cfg.Rules) != 0 {
		t.Fatalf("%+v", cfg)
	}
}

func TestCheckPathUnsupportedOffDarwin(t *testing.T) {
	if Supported() {
		t.Skip("darwin has sandbox-exec")
	}
	got, err := CheckPath(t.Context(), Config{Rules: []Rule{{Path: "/etc/passwd", Match: MatchFile, Deny: DenyRW}}}, "/etc/passwd", "read")
	if err != nil {
		t.Fatal(err)
	}
	if got.Supported || got.Allowed || got.Denied {
		t.Fatalf("%+v", got)
	}
}

func TestProbeReadWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := RunProbe("read", file); code != ProbeOK {
		t.Fatalf("read %d", code)
	}
	if code := RunProbe("write", file); code != ProbeOK {
		t.Fatalf("write existing %d", code)
	}
	raw, _ := os.ReadFile(file)
	if string(raw) != "hello" {
		t.Fatalf("write probe mutated file: %q", raw)
	}
	if code := RunProbe("write", dir); code != ProbeOK {
		t.Fatalf("write dir %d", code)
	}
	missing := filepath.Join(dir, "new.txt")
	if code := RunProbe("write", missing); code != ProbeOK {
		t.Fatalf("write missing %d", code)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("missing-path write probe left a file behind")
	}
}

func TestCheckPathLiveDarwin(t *testing.T) {
	if !Supported() {
		t.Skip("sandbox-exec is macOS only")
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("classified"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(dir, "open.txt")
	if err := os.WriteFile(open, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Enabled: true, Rules: []Rule{{Path: secret, Match: MatchFile, Deny: DenyRW}}}
	denied, err := CheckPath(t.Context(), cfg, secret, "read")
	if err != nil {
		t.Fatal(err)
	}
	if !denied.Denied || denied.Allowed {
		t.Fatalf("secret should be denied: %+v", denied)
	}
	allowed, err := CheckPath(t.Context(), cfg, open, "read")
	if err != nil {
		t.Fatal(err)
	}
	if !allowed.Allowed {
		t.Fatalf("open file should be allowed: %+v", allowed)
	}
}

func TestGenerateProfileAllowsBridgeSocketWithoutWeakeningBlacklist(t *testing.T) {
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HERMESH_DATA_DIR", data)
	secret := filepath.Join(home, ".ssh")
	cfg := Config{Rules: []Rule{
		{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW},
		{Path: data, Match: MatchTree, Deny: DenyRW},
	}}
	profile, err := GenerateProfile(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	denySSH := `(deny file-read* file-write* (subpath "` + secret + `")`
	if !strings.Contains(profile, denySSH) {
		t.Fatalf("blacklist deny missing:\n%s", profile)
	}
	sock := filepath.Join(data, "unsandboxed.sock")
	allowSock := `(allow file-read* file-write* (literal "` + sock + `"))`
	if !strings.Contains(profile, allowSock) {
		t.Fatalf("bridge socket allow missing:\n%s", profile)
	}
	if !strings.Contains(profile, `(allow network-outbound (remote unix-socket (path-literal "`+sock+`")))`) {
		t.Fatalf("bridge unix-socket allow missing:\n%s", profile)
	}
	// 放行写在 deny 之后，且不得删掉用户黑名单。
	if strings.Index(profile, denySSH) > strings.Index(profile, allowSock) {
		t.Fatalf("bridge allow should follow blacklist denies:\n%s", profile)
	}
	if strings.Contains(profile, `(allow default)`+"\n(allow file-read*") {
		t.Fatalf("profile must keep default-allow plus blacklist, not a new allow-all:\n%s", profile)
	}
	if !strings.Contains(profile, `hermesh-u-[A-Za-z0-9_]{1,12}\.sock`) {
		t.Fatalf("short-path unsandboxed socket allow missing:\n%s", profile)
	}
}

func TestWriteProfileConcurrent(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HERMESH_DATA_DIR", data)
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg := Config{Enabled: true, Rules: []Rule{{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW}}}
	const n = 64
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if _, err := writeProfile(cfg); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent writeProfile: %v", err)
	}

	path := ProfilePath()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("profile mode %o, want 0600", st.Mode().Perm())
	}
	want, err := GenerateProfile(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("profile content mismatch")
	}
	leftover, err := filepath.Glob(filepath.Join(filepath.Dir(path), "agents.sb*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftover) != 0 {
		t.Fatalf("leftover temp files: %v", leftover)
	}

	// 内容未变时跳过重写：目录不可写仍应成功。
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := writeProfile(cfg); err != nil {
		t.Fatalf("unchanged skip: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	changed := Config{Enabled: true, Rules: []Rule{
		{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW},
		{Path: "~/notes.txt", Match: MatchFile, Deny: DenyWrite},
	}}
	if _, err := writeProfile(changed); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(updated) == string(got) {
		t.Fatal("changed config should rewrite profile")
	}
	st, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("rewritten profile mode %o, want 0600", st.Mode().Perm())
	}
}

func TestWriteCurrentProfileStaleConfigCannotOverwrite(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HERMESH_DATA_DIR", data)
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(t.TempDir(), "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", cfgPath)

	loose := Config{Enabled: true, Rules: []Rule{{Path: "~/.ssh", Match: MatchTree, Deny: DenyWrite}}}
	if err := Save(cfgPath, loose); err != nil {
		t.Fatal(err)
	}
	Invalidate()

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_ = Current() // 锁外拿到较松的旧快照
		close(started)
		<-release
		_, err := writeCurrentProfile()
		done <- err
	}()
	<-started

	strict := Config{Enabled: true, Rules: []Rule{
		{Path: "~/.ssh", Match: MatchTree, Deny: DenyRW},
		{Path: "~/notes.txt", Match: MatchFile, Deny: DenyWrite},
	}}
	if err := Save(cfgPath, strict); err != nil {
		t.Fatal(err)
	}
	Invalidate()
	if _, err := writeCurrentProfile(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(ProfilePath())
	if err != nil {
		t.Fatal(err)
	}
	want, err := GenerateProfile(strict, home)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("stale profile overwrote newer rules:\n%s", got)
	}
	stale, err := GenerateProfile(loose, home)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) == stale {
		t.Fatal("profile still matches the older looser config")
	}
}

func TestWrapConcurrentWhenSupported(t *testing.T) {
	if !Supported() {
		t.Skip("sandbox-exec is macOS only")
	}
	data := t.TempDir()
	t.Setenv("HERMESH_DATA_DIR", data)
	cfgPath := filepath.Join(t.TempDir(), "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", cfgPath)
	if err := Save(cfgPath, Config{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	Invalidate()

	const n = 32
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			bin, args, err := Wrap("/usr/bin/true", nil)
			if err != nil {
				errCh <- err
				return
			}
			if bin != sandboxExec || len(args) < 3 {
				errCh <- fmt.Errorf("wrap shape %s %v", bin, args)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent Wrap: %v", err)
	}
}
