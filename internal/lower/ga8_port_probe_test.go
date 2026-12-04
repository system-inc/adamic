package lower

import (
	"context"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// Scaffold, never for main: whether the graphql port as it stood at 4d73ed84, where #ga8cxre's stop was measured,
// lowers here.
func TestGa8ProbePort(t *testing.T) {
	loaded, err := load.Load([]string{"testdata/ga8port/main.ts"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := Lower(context.Background(), loaded); err != nil {
		t.Logf("GA8 port: stops: %v", err)
		return
	}
	t.Logf("GA8 port: lowers")
}
