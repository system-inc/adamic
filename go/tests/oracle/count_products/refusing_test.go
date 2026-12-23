package count_products

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A refusing is a test whose Fatalf says why and ends the call that made it, as a test's own does.
type refusing struct {
	testing.TB
	said string
}

func (refused *refusing) Fatalf(format string, arguments ...any) {
	refused.said = fmt.Sprintf(format, arguments...)
	runtime.Goexit()
}

// Product takes the inputs of the rows file and of each archive, and refuses to go on with any other number of them, so
// a caller that leaves one out can't key a shard that misses it. With the right number it's refused for its rows file,
// which is no product's here. Mutant: the number not asked, and each row is refused for its rows file alone.
func TestProductRefusesAReadProductLeftOut(test *testing.T) {
	test.Parallel()
	for handed, want := range map[int]string{
		0: "handed the inputs of 0 products, want 3",
		2: "handed the inputs of 2 products, want 3",
		3: "isn't a product's",
		4: "handed the inputs of 4 products, want 3",
	} {
		refused := &refusing{TB: test}
		done := make(chan struct{})
		go func() {
			defer close(done)
			Product(refused, "rows.json", "/", []string{"one", "two"}, make([]build_cache.Inputs, handed)...)
		}()
		<-done
		if !strings.Contains(refused.said, want) {
			test.Errorf("handed %d: refused with %q, want %q in it", handed, refused.said, want)
		}
	}
}
