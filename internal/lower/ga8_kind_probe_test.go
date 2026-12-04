package lower

import (
	"context"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// Scaffold, never for main: whether a class's own kind beside a tagged narrowing is judged by its name.
func TestGa8KindProbe(t *testing.T) {
	for _, name := range []string{"v1", "v2", "v3", "v4"} {
		loaded, err := load.Load([]string{"testdata/ga8kindprobe/" + name + ".ts"})
		if err != nil {
			t.Logf("KIND %s: load: %v", name, err)
			continue
		}
		if _, err := Lower(context.Background(), loaded); err != nil {
			t.Logf("KIND %s: stops: %v", name, err)
			continue
		}
		t.Logf("KIND %s: lowers", name)
	}
}
