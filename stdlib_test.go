package webpush

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRootPackageUsesStdlibOnly(t *testing.T) {
	const module = "github.com/bowerbird-si/laravel-go-webpush"
	// The module also contains the Laravel adapter. Inspect the root package's
	// compiled dependency graph rather than the module-wide requirements.
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "-f",
		"{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	cmd.Env = append(cmd.Environ(), "GOWORK=off")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("inspect dependency graph: %v\n%s", err, output)
	}
	for path := range strings.SplitSeq(string(output), "\n") {
		switch path {
		case "", module, module + ".test", module + " [" + module + ".test]", module + "_test [" + module + ".test]":
		default:
			t.Errorf("core must depend only on the standard library, found %q", path)
		}
	}
}
