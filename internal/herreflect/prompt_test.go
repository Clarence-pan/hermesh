package herreflect

import (
	"strings"
	"testing"
)

func TestPromptAsksForMultilineMarkdownSuggestions(t *testing.T) {
	for _, want := range []string{
		"numbered Markdown item",
		"fenced code blocks",
		"Do not collapse a suggestion onto a single plain-text line",
	} {
		if !strings.Contains(Prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, Prompt)
		}
	}
}
