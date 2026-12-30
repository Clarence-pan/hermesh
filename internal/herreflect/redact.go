package herreflect

import "regexp"

// 与 internal/runtime.Redact 对齐，并补上反思语料里常见、原先漏掉的形态。
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|auth[_-]?token|token|secret|password|passwd|authorization)\s*[:=]\s*['"]?[^\s'"]+`),
	regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._\-+=/]+`),
	regexp.MustCompile(`sk-[a-zA-Z0-9_\-]{8,}`),
	regexp.MustCompile(`tvly-(?:dev|prod)-[a-zA-Z0-9_\-]{8,}`),
	regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	regexp.MustCompile(`\b(sk|pk|rk|sess|ghp|gho|ghu|ghs|github_pat|xox[abpr]|glpat|AKIA)[-_][A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`),
}

// Redact 去掉摘录里常见的密钥和口令，避免反思报告带出凭据。
func Redact(s string) string {
	out := s
	for _, re := range secretPatterns {
		out = re.ReplaceAllString(out, "[redacted]")
	}
	return out
}
