package herreflect

import (
	"strings"
	"testing"
)

func TestRedactCoversCommonSecretShapes(t *testing.T) {
	ghp := "ghp_" + "abcdefghijklmnopqrstuvwxyz1234"
	gho := "gho_" + "abcdefghijklmnopqrstuvwxyz1234"
	ghu := "ghu_" + "abcdefghijklmnopqrstuvwxyz1234"
	ghs := "ghs_" + "abcdefghijklmnopqrstuvwxyz1234"
	aws := "AKIA" + "IOSFODNN7EXAMPLE"
	jwt := "eyJ" + "hbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signaturexx"
	in := strings.Join([]string{
		"github " + ghp,
		"oauth " + gho,
		"user " + ghu,
		"server " + ghs,
		"aws " + aws,
		"jwt " + jwt,
		"legacy api_key=sk-secretvalue99",
	}, "\n")
	got := Redact(in)
	for _, leak := range []string{ghp, gho, ghu, ghs, aws, "eyJhbGciOiJIUzI1NiJ9", "sk-secretvalue99"} {
		if strings.Contains(got, leak) {
			t.Fatalf("secret %q leaked in %q", leak, got)
		}
	}
}
