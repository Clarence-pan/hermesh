// Package projectmention resolves `@` project references in a message.
// A name that several machines share is never expanded to every match:
// only a unique name, or an explicit machine/project address, attaches.
package projectmention

import (
	"regexp"
	"strings"
	"unicode"
)

// Ref is one project on one machine.
type Ref struct {
	MachineID   string
	MachineName string
	ProjectID   string
	Description string
}

var mentionRE = regexp.MustCompile(`(^|[\s])@([^\s@]+)`)

func machineToken(p Ref, projects []Ref) string {
	name := strings.TrimSpace(p.MachineName)
	taken := false
	for _, o := range projects {
		if o.MachineID != p.MachineID && strings.EqualFold(strings.TrimSpace(o.MachineName), name) {
			taken = true
			break
		}
	}
	if name != "" && !strings.ContainsAny(name, " \t/") && !taken {
		return name
	}
	return p.MachineID
}

func nameShared(projects []Ref, projectID string) bool {
	seen := map[string]struct{}{}
	for _, p := range projects {
		if p.ProjectID == projectID {
			seen[p.MachineID] = struct{}{}
		}
	}
	return len(seen) > 1
}

// Mention is the text the picker inserts for p.
func Mention(p Ref, projects []Ref) string {
	if !nameShared(projects, p.ProjectID) {
		return "@" + p.ProjectID
	}
	return "@" + machineToken(p, projects) + "/" + p.ProjectID
}

func findMachine(projects []Ref, key string) string {
	want := strings.ToLower(key)
	for _, p := range projects {
		if strings.ToLower(p.MachineID) == want {
			return p.MachineID
		}
	}
	var named []string
	seen := map[string]struct{}{}
	for _, p := range projects {
		if strings.ToLower(p.MachineName) != want {
			continue
		}
		if _, ok := seen[p.MachineID]; ok {
			continue
		}
		seen[p.MachineID] = struct{}{}
		named = append(named, p.MachineID)
	}
	if len(named) == 1 {
		return named[0]
	}
	return ""
}

func resolveToken(token string, projects []Ref) (Ref, bool) {
	if i := strings.IndexByte(token, '/'); i > 0 && i < len(token)-1 {
		machineID := findMachine(projects, token[:i])
		if machineID == "" {
			return Ref{}, false
		}
		projectID := token[i+1:]
		var hits []Ref
		for _, p := range projects {
			if p.MachineID == machineID && p.ProjectID == projectID {
				hits = append(hits, p)
			}
		}
		if len(hits) == 1 {
			return hits[0], true
		}
		return Ref{}, false
	}
	var hits []Ref
	for _, p := range projects {
		if p.ProjectID == token {
			hits = append(hits, p)
		}
	}
	// Ambiguous bare names attach nothing.
	if len(hits) == 1 {
		return hits[0], true
	}
	return Ref{}, false
}

// Resolve returns each mentioned project once. A same-named project on
// another machine is not included unless that address was written.
func Resolve(text string, projects []Ref) []Ref {
	var out []Ref
	seen := map[string]struct{}{}
	for _, m := range mentionRE.FindAllStringSubmatch(text, -1) {
		hit, ok := resolveToken(m[2], projects)
		if !ok {
			continue
		}
		key := hit.MachineID + "\x00" + hit.ProjectID
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, hit)
	}
	return out
}

// AttachBlock is the model-facing list of resolved addresses. Empty when
// the message mentions no uniquely resolved project.
func AttachBlock(text string, projects []Ref) string {
	refs := Resolve(text, projects)
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[Project references]\nUse only these machine/project addresses:\n")
	for _, p := range refs {
		b.WriteString("- ")
		b.WriteString(p.MachineID)
		b.WriteByte('/')
		b.WriteString(p.ProjectID)
		if name := strings.TrimSpace(p.MachineName); name != "" && name != p.MachineID {
			b.WriteString(" (")
			b.WriteString(name)
			b.WriteByte(')')
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// WithAttachments appends AttachBlock to text when there is one.
func WithAttachments(text string, projects []Ref) string {
	block := AttachBlock(text, projects)
	if block == "" {
		return text
	}
	trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
	if trimmed == "" {
		return block
	}
	return trimmed + "\n\n" + block
}
