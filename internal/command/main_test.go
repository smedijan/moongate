package command

import (
	"os"
	"strings"
	"testing"
)

// Workspace fixtures must not inherit the committing repository's metadata or
// index when hk invokes this suite from a Git hook.
func TestMain(m *testing.M) {
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if strings.HasPrefix(key, "GIT_") {
			_ = os.Unsetenv(key)
		}
	}
	_ = os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	_ = os.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	os.Exit(m.Run())
}
