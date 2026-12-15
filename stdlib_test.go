package webpush

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRootPackageUsesStdlibOnly(t *testing.T) {
	const module = "github.com/bowerbird-si/laravel-go-webpush"
	for _, command := range [][]string{
		{"list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "."},
		{"list", "-m", "all"},
	} {
		cmd := exec.CommandContext(t.Context(), "go", command...)
		cmd.Env = append(cmd.Environ(), "GOWORK=off")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("inspect dependency graph: %v\n%s", err, output)
		}
		if strings.TrimSpace(string(output)) != module {
			t.Fatalf("core must depend only on the standard library, got %q", output)
		}
	}
}
