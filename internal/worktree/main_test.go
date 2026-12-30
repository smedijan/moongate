package worktree

import (
	"os"
	"strings"
	"testing"
)

// Git hooks export repository-local variables. Fixture repositories must not
// inherit the committing repository's metadata, index, or hook configuration.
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
