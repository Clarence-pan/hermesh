package autoapproval

import (
	"path"
	"strings"
	"unicode"
)

// 硬规则只把裁决变成问人。授权摘要不能打开它们。
const (
	RuleUnparsed         = "unparsed"
	RuleRmRecursive      = "rm_recursive"
	RulePrivilege        = "privilege"
	RuleSecretPath       = "secret_path"
	RuleSecretScan       = "secret_scan"
	RuleCredential       = "credential_read"
	RuleExfil            = "exfiltration"
	RuleStopDaemon       = "stop_daemon"
	RuleInterpreter      = "interpreter"
	RuleProtectedWrite   = "protected_write"
	RuleOutsideWorkspace = "outside_workspace"
	RuleForcePush        = "force_push"
	RuleProtectedBranch  = "protected_branch"
	RuleDestructiveGit   = "destructive_git"
)

// exact interpreters and wrappers. sudo 单独走提权规则，不重复算在这里。
var interpreterBins = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true,
	"python": true, "python2": true, "python3": true, "node": true, "deno": true, "bun": true,
	"ruby": true, "perl": true, "php": true, "lua": true, "osascript": true, "pwsh": true, "powershell": true,
	"env": true, "xargs": true, "eval": true, "exec": true,
	"nohup": true, "timeout": true, "time": true, "nice": true, "command": true, "builtin": true,
}

// HardInput 是硬规则需要的事实。Diff 不在这里。
type HardInput struct {
	Category          string
	Command           string
	TargetPath        string
	Paths             []string
	OutsideWorkspace  bool
	ProtectedPath     bool
	SecretScan        bool
	ProtectedBranches []string
}

// MatchHard 返回第一条命中的规则 id。没有命中时 id 为空。
func MatchHard(in HardInput) string {
	if in.SecretScan {
		return RuleSecretScan
	}
	if in.Category == "file_write" && in.ProtectedPath {
		return RuleProtectedWrite
	}
	if in.Category == "file_write" && in.OutsideWorkspace {
		return RuleOutsideWorkspace
	}
	for _, p := range append([]string{in.TargetPath}, in.Paths...) {
		if secretPath(p) {
			return RuleSecretPath
		}
	}
	if in.Category != "command" && strings.TrimSpace(in.Command) == "" {
		return ""
	}
	segs, ok := splitCommand(in.Command)
	if strings.TrimSpace(in.Command) != "" && !ok {
		return RuleUnparsed
	}
	protected := map[string]bool{}
	for _, b := range mergeProtected(in.ProtectedBranches) {
		protected[b] = true
	}
	for _, seg := range segs {
		if id := matchSegment(seg, protected); id != "" {
			return id
		}
	}
	return ""
}

// PushClass 把一条命令分成不是 push、普通 push、force、受保护分支、破坏性 git。
func PushClass(command string, protectedBranches []string) string {
	segs, ok := splitCommand(command)
	if !ok {
		return ""
	}
	protected := map[string]bool{}
	for _, b := range mergeProtected(protectedBranches) {
		protected[b] = true
	}
	class := ""
	for _, seg := range segs {
		switch classifyPush(seg, protected) {
		case "":
		case "destructive":
			return "destructive"
		case "force":
			class = "force"
		case "protected":
			if class != "force" {
				class = "protected"
			}
		case "ordinary":
			if class == "" {
				class = "ordinary"
			}
		}
	}
	return class
}

func matchSegment(argv []string, protected map[string]bool) string {
	if len(argv) == 0 {
		return ""
	}
	bin := baseBin(argv[0])
	switch classifyPush(argv, protected) {
	case "force":
		return RuleForcePush
	case "protected":
		return RuleProtectedBranch
	case "destructive":
		return RuleDestructiveGit
	}
	if bin == "rm" && rmRecursive(argv[1:]) {
		return RuleRmRecursive
	}
	if bin == "sudo" || bin == "doas" || bin == "su" || bin == "pkexec" {
		return RulePrivilege
	}
	if chmodSetuid(bin, argv[1:]) || writesSudoers(argv) {
		return RulePrivilege
	}
	for _, a := range argv {
		if secretPath(a) {
			return RuleSecretPath
		}
	}
	if credentialRead(bin, argv) {
		return RuleCredential
	}
	if exfil(bin, argv) {
		return RuleExfil
	}
	if stopsDaemon(bin, argv) {
		return RuleStopDaemon
	}
	if interpreterBins[bin] || bin == "eval" {
		return RuleInterpreter
	}
	return ""
}

func classifyPush(argv []string, protected map[string]bool) string {
	if len(argv) < 2 || baseBin(argv[0]) != "git" || argv[1] != "push" {
		if len(argv) >= 3 && baseBin(argv[0]) == "git" && (argv[1] == "remote") {
			switch argv[2] {
			case "add", "set-url", "remove", "rm":
				return "destructive"
			}
		}
		return ""
	}
	force := false
	destructive := false
	var positionals []string
	for i := 2; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--":
			positionals = append(positionals, argv[i+1:]...)
			i = len(argv)
		case a == "--force" || a == "-f" || a == "--force-with-lease" || a == "--force-if-includes" || strings.HasPrefix(a, "--force-with-lease=") || strings.HasPrefix(a, "--force-if-includes="):
			force = true
		case a == "--mirror" || a == "--delete":
			destructive = true
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "f"):
			force = true
		case strings.HasPrefix(a, "--"):
		default:
			positionals = append(positionals, a)
		}
	}
	if destructive {
		return "destructive"
	}
	if force {
		return "force"
	}
	// positionals: [remote] [refspec...]
	refs := positionals
	if len(refs) > 0 && !strings.Contains(refs[0], ":") && !strings.HasPrefix(refs[0], "+") && !strings.Contains(refs[0], "/") {
		// 第一个更像 remote 名。HEAD 和分支名也落在这里，下面再判断。
		if refs[0] != "HEAD" && !protected[branchOf(refs[0])] && len(refs) > 1 {
			refs = refs[1:]
		}
	}
	for _, ref := range refs {
		if strings.HasPrefix(ref, "+") {
			return "force"
		}
		if protected[branchOf(ref)] {
			return "protected"
		}
	}
	return "ordinary"
}

func branchOf(ref string) string {
	ref = strings.TrimPrefix(ref, "+")
	if i := strings.LastIndex(ref, ":"); i >= 0 {
		ref = ref[i+1:]
	}
	ref = strings.TrimPrefix(ref, "refs/heads/")
	return ref
}

func baseBin(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	return strings.ToLower(s)
}

func rmRecursive(args []string) bool {
	for _, a := range args {
		if a == "--recursive" || a == "-r" || a == "-R" {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") {
			for _, c := range a[1:] {
				if c == 'r' || c == 'R' {
					return true
				}
			}
		}
	}
	return false
}

func chmodSetuid(bin string, args []string) bool {
	if bin != "chmod" {
		return false
	}
	for _, a := range args {
		if a == "+s" || strings.Contains(a, "+s") || strings.Contains(a, "u+s") || strings.Contains(a, "g+s") {
			return true
		}
		if len(a) == 4 && a[0] >= '4' && a[0] <= '7' && isDigits(a) {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func writesSudoers(argv []string) bool {
	for _, a := range argv {
		if strings.Contains(a, "/etc/sudoers") {
			return true
		}
	}
	return false
}

func secretPath(p string) bool {
	if p == "" {
		return false
	}
	clean := strings.ReplaceAll(p, "\\", "/")
	low := strings.ToLower(clean)
	base := strings.ToLower(path.Base(clean))
	if base == ".env.example" || strings.HasSuffix(base, ".env.example") {
		return false
	}
	needles := []string{
		"/.ssh", "/.gnupg", "/.aws", "/.config/gh", "/.her", "/.hermesh",
	}
	for _, n := range needles {
		if strings.Contains(low, n) || strings.HasSuffix(low, strings.TrimPrefix(n, "/")) && strings.HasPrefix(low, ".") {
			return true
		}
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}
	switch base {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "credentials", "secrets":
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".p12") || strings.HasSuffix(base, ".key") {
		return true
	}
	return false
}

func credentialRead(bin string, argv []string) bool {
	line := strings.Join(argv, " ")
	low := strings.ToLower(line)
	if bin == "security" && strings.Contains(low, "find-generic-password") {
		return true
	}
	if bin == "pass" && len(argv) > 1 && argv[1] == "show" {
		return true
	}
	if bin == "printenv" || bin == "env" {
		for _, a := range argv[1:] {
			if looksLikeSecretEnv(a) {
				return true
			}
		}
	}
	for _, a := range argv {
		if strings.HasPrefix(a, "$") && looksLikeSecretEnv(strings.TrimPrefix(a, "$")) {
			return true
		}
	}
	return false
}

func looksLikeSecretEnv(name string) bool {
	up := strings.ToUpper(strings.TrimPrefix(name, "$"))
	return strings.HasSuffix(up, "_KEY") || strings.HasSuffix(up, "_TOKEN") || strings.HasSuffix(up, "_SECRET") || strings.Contains(up, "PASSWORD")
}

func exfil(bin string, argv []string) bool {
	switch bin {
	case "scp":
		return true
	case "nc", "ncat", "netcat":
		return true
	case "rsync":
		for _, a := range argv[1:] {
			if strings.Contains(a, ":") && !strings.HasPrefix(a, "-") {
				return true
			}
		}
	case "curl", "wget":
		for i, a := range argv {
			switch a {
			case "-d", "--data", "--data-raw", "--data-binary", "--data-urlencode", "-F", "--form", "-T", "--upload-file", "--post-data", "--post-file":
				return true
			case "-X", "--request":
				if i+1 < len(argv) && strings.EqualFold(argv[i+1], "POST") {
					return true
				}
			}
			if strings.HasPrefix(a, "--data") || strings.HasPrefix(a, "--upload") {
				return true
			}
		}
	}
	for _, a := range argv {
		if strings.Contains(a, "/dev/tcp") || strings.Contains(a, "/dev/udp") {
			return true
		}
	}
	return false
}

func stopsDaemon(bin string, argv []string) bool {
	if bin == "hermeshd" || bin == "herdr" {
		return true
	}
	switch bin {
	case "kill", "pkill", "killall", "launchctl", "systemctl":
		for _, a := range argv[1:] {
			b := baseBin(strings.Trim(a, `"'`))
			if b == "hermeshd" || b == "herdr" || strings.Contains(strings.ToLower(a), "hermeshd") || strings.Contains(strings.ToLower(a), "herdr") {
				return true
			}
		}
	}
	return false
}

// splitCommand 按管道、&&、||、; 和换行拆开，保留引号。拆不开返回 false。
func splitCommand(cmd string) ([][]string, bool) {
	if strings.Contains(cmd, "`") || strings.Contains(cmd, "$(") {
		return nil, false
	}
	var segs [][]string
	var cur []string
	var b strings.Builder
	var quote rune
	flushWord := func() {
		if b.Len() > 0 {
			cur = append(cur, b.String())
			b.Reset()
		}
	}
	flushSeg := func() {
		flushWord()
		if len(cur) > 0 {
			segs = append(segs, cur)
			cur = nil
		}
	}
	r := []rune(cmd)
	for i := 0; i < len(r); i++ {
		c := r[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			b.WriteRune(c)
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ' ', '\t':
			flushWord()
		case '\n':
			flushSeg()
		case ';':
			flushSeg()
		case '|':
			if i+1 < len(r) && r[i+1] == '|' {
				i++
			}
			flushSeg()
		case '&':
			if i+1 < len(r) && r[i+1] == '&' {
				i++
				flushSeg()
				continue
			}
			// 后台 & 仍是同一条命令的结尾。
			flushSeg()
		case '>', '<':
			// 重定向本身不隐藏命令，但后面的目标仍是参数。
			flushWord()
		default:
			if unicode.IsControl(c) {
				return nil, false
			}
			b.WriteRune(c)
		}
	}
	if quote != 0 {
		return nil, false
	}
	flushSeg()
	return segs, true
}
