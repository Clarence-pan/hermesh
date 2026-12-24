package projectmention

import (
	"strings"
	"testing"
)

func sameNamed() []Ref {
	return []Ref{
		{MachineID: "mac-a", MachineName: "Environment A", ProjectID: "foo"},
		{MachineID: "mac-b", MachineName: "Environment B", ProjectID: "foo"},
		{MachineID: "mac-a", MachineName: "Environment A", ProjectID: "bar"},
	}
}

func TestSelectingOneEnvironmentDoesNotAttachSameNamedProjects(t *testing.T) {
	projects := sameNamed()
	mention := Mention(projects[0], projects)
	if mention != "@mac-a/foo" {
		t.Fatalf("picker mention = %q, want @mac-a/foo", mention)
	}
	got := Resolve("please look at "+mention, projects)
	if len(got) != 1 || got[0].MachineID != "mac-a" || got[0].ProjectID != "foo" {
		t.Fatalf("resolved %+v, want only Environment A's foo", got)
	}
	block := AttachBlock("please look at "+mention, projects)
	if !strings.Contains(block, "mac-a/foo") {
		t.Fatalf("attach block missing mac-a/foo: %q", block)
	}
	if strings.Contains(block, "mac-b/foo") {
		t.Fatalf("attach block included Environment B: %q", block)
	}
}

func TestBareAmbiguousNameAttachesNothing(t *testing.T) {
	got := Resolve("please look at @foo", sameNamed())
	if len(got) != 0 {
		t.Fatalf("ambiguous @foo resolved %+v, want none", got)
	}
	if block := AttachBlock("please look at @foo", sameNamed()); block != "" {
		t.Fatalf("ambiguous @foo attached %q", block)
	}
}

func TestUniqueNameStillResolves(t *testing.T) {
	projects := sameNamed()
	if Mention(projects[2], projects) != "@bar" {
		t.Fatalf("unique mention = %q", Mention(projects[2], projects))
	}
	got := Resolve("ship @bar", projects)
	if len(got) != 1 || got[0].ProjectID != "bar" || got[0].MachineID != "mac-a" {
		t.Fatalf("unique @bar resolved %+v", got)
	}
}

func TestMachineNameAddress(t *testing.T) {
	got := Resolve("use @Environment A/foo", sameNamed())
	// Machine names with spaces are not a single token; the picker uses the id.
	if len(got) != 0 {
		t.Fatalf("spaced machine name should not parse as one token, got %+v", got)
	}
	got = Resolve("use @EnvironmentB/foo", []Ref{
		{MachineID: "mac-a", MachineName: "EnvironmentA", ProjectID: "foo"},
		{MachineID: "mac-b", MachineName: "EnvironmentB", ProjectID: "foo"},
	})
	if len(got) != 1 || got[0].MachineID != "mac-b" {
		t.Fatalf("machine name address resolved %+v", got)
	}
}
