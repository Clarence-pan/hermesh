package owner

import (
	"context"

	"github.com/hermeshai/hermesh/internal/projectmention"
)

// projectMentionRefs lists every reachable project with its machine name,
// so `@` references resolve by machine and project, not by name alone.
func (o *Owner) projectMentionRefs(ctx context.Context) []projectmention.Ref {
	machines, err := o.ListMachines(ctx)
	names := map[string]string{}
	if err == nil {
		for _, m := range machines {
			names[m.MachineId] = m.MachineName
		}
	}
	listed, err := o.ListProjects(ctx, "")
	if err != nil || listed == nil {
		return nil
	}
	out := make([]projectmention.Ref, 0, len(listed.Projects))
	for _, p := range listed.Projects {
		if p.MachineId == "" || p.ProjectId == "" {
			continue
		}
		name := names[p.MachineId]
		if name == "" {
			name = p.MachineId
		}
		out = append(out, projectmention.Ref{
			MachineID:   p.MachineId,
			MachineName: name,
			ProjectID:   p.ProjectId,
			Description: p.Description,
		})
	}
	return out
}

// withProjectMentions appends the uniquely resolved project addresses.
// A bare name shared by several machines attaches nothing.
func (o *Owner) withProjectMentions(ctx context.Context, text string) string {
	return projectmention.WithAttachments(text, o.projectMentionRefs(ctx))
}
