package lower

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// Not parallel: it sets boundReachObserved, a package-wide hook every lowering in the package reads.
// checkBoundArguments counts only the functions the allocation flow says can be a bound value
// (boundValueReach, #04f5s0s). This hears the reach where each bind asks it. Language's b01, whose
// narrow holds only seen, which declares an index its bound type doesn't name, reaches seen's
// functions alone, known. known_reach's unary, holding only one, reaches one's functions alone, known,
// so two, a two-parameter function also held as Unary, never counts and the bind lowers.
// absent_property still has unknown allocation reach. The independent name scan now proves that
// no function is stored under f and admits the bind; it must not turn this unknown into a known
// allocation-flow answer. The setter probe also stays unknown: its write must keep the
// two-parameter function in the conservative bind count.
// Ruling: Adamic.md#functions.bind-parameter-count.
func TestBoundValueReach(test *testing.T) {
	var mutex sync.Mutex
	heard := []string{}
	observe := func(where string, functions []string, known bool) {
		mutex.Lock()
		defer mutex.Unlock()
		heard = append(heard, fmt.Sprintf("%s known %t functions %v", where, known, functions))
	}
	boundReachObserved.Store(&observe)
	defer boundReachObserved.Store(nil)
	for _, probe := range []struct {
		fixture, bind, reached string
		known                  bool
	}{
		{"../../tests/oracle/testdata/bind_extra_parameters/narrow_type.a", "narrow.bind(undefined)", "seen", true},
		{"../../tests/oracle/testdata/bind_extra_parameters/known_reach.a", "unary.bind(undefined)", "one", true},
		{
			"../../tests/oracle/testdata/bind_extra_parameters/absent_property.a",
			"absentProperty.f?.bind(otherReceiver)",
			"",
			false,
		},
		{"testdata/bind_name_accessors/setter.ts", "host.f.bind(host)", "", false},
	} {
		source, readError := os.ReadFile(probe.fixture)
		if readError != nil {
			test.Fatal(readError)
		}
		path := writeAgreementSource(test, "main.ts", string(source))
		site := ""
		for number, line := range strings.Split(string(source), "\n") {
			if column := strings.Index(line, probe.bind); column >= 0 && !strings.HasPrefix(line, "//") {
				site = fmt.Sprintf("main.ts:%d:%d", number+1, column+1)
			}
		}
		program, loadError := load.Load([]string{path})
		if loadError != nil {
			test.Fatalf("Load: %v", loadError)
		}
		_, lowerError := Lower(context.Background(), program)
		test.Logf("%s lowered: %v", filepath.Base(probe.fixture), lowerError)
		mutex.Lock()
		found := []string{}
		for _, line := range heard {
			if strings.HasPrefix(line, filepath.Dir(path)) && strings.Contains(line, site+" ") {
				found = append(found, line)
			}
		}
		mutex.Unlock()
		for _, line := range found {
			test.Logf("%s heard %s", filepath.Base(probe.fixture), strings.TrimPrefix(line, filepath.Dir(path)+"/"))
		}
		if len(found) == 0 {
			test.Fatalf("%s: no reach heard at %s", filepath.Base(probe.fixture), site)
		}
		for _, line := range found {
			if !strings.Contains(line, fmt.Sprintf(" known %t ", probe.known)) {
				test.Fatalf("%s: want known %t, heard %s", filepath.Base(probe.fixture), probe.known, line)
			}
			_, list, _ := strings.Cut(line, " functions [")
			functions := strings.Fields(strings.TrimSuffix(list, "]"))
			if probe.known && (len(functions) == 0 || slices.ContainsFunc(
				functions,
				func(name string) bool { return !strings.HasPrefix(name, probe.reached) },
			)) {
				test.Fatalf(
					"%s: want only %s's functions reached, heard %s",
					filepath.Base(probe.fixture),
					probe.reached,
					line,
				)
			}
		}
	}
}
