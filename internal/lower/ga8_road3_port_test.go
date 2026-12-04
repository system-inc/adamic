package lower

import (
	"context"
	"testing"

	"github.com/system-inc/adamic/internal/load"
)

// Scaffold, never for main: the graphql port as it stood at 4d73ed84 under road 3, as it lowers, then with every
// checkViewArrays stop let through, where it stops after, and each read judgeCheckedViewReads demands, traced.
func TestGa8Road3Port(t *testing.T) {
	for _, skip := range []bool{false, true} {
		ga8Road3 = &ga8Road3Record{skipArrays: skip}
		loaded, err := load.Load([]string{"testdata/ga8port/main.ts"})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		_, err = Lower(context.Background(), loaded)
		for index, line := range ga8Road3.lines {
			t.Logf("R3 skip=%t %d: %s", skip, index+1, line)
		}
		if err != nil {
			t.Logf("R3 skip=%t port: stops: %v", skip, err)
		} else {
			t.Logf("R3 skip=%t port: lowers", skip)
		}
		ga8Road3 = nil
	}
}
