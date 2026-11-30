package lower

// A probe, never for main (#wavembw, wall 10 head 2): the spread-pack programs given a conditional of their two
// closures, each lowered and run on Node, native and the JavaScript backend, with each spread call's row and its whole
// row, printed as one SPREAD line.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

func TestCountTypeSpreadProbe(t *testing.T) {
	var whole map[int][]int
	handed := func(rows map[int][]int) { whole = rows }
	countTypeRowsProbeWhole.Store(&handed)
	defer countTypeRowsProbeWhole.Store(nil)
	entries, err := os.ReadDir("testdata/w10h2_spread")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		source, err := os.ReadFile(filepath.Join("testdata/w10h2_spread", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		path := writeAgreementSource(t, "main"+filepath.Ext(entry.Name()), string(source))
		whole = nil
		line := countTypeVariantsRow(t, entry.Name(), path)
		fmt.Println("SPREAD " + strings.TrimPrefix(line, "VARIANT ") + " rows=" + countTypeSpreadRows(t, path, func() map[int][]int { return whole }))
	}
}

// countTypeSpreadRows lowers path again and names, for each function-value call with a spread, its key's row and its
// whole row's length.
func countTypeSpreadRows(t *testing.T, path string, whole func() map[int][]int) string {
	program, err := lowerSourceAs(t, mustRead(t, path), filepath.Ext(path))
	if err != nil || program == nil {
		return "(stops)"
	}
	parts := []string{}
	for _, function := range append([]ir.Function{{Name: "main", Body: program.Main}}, program.Functions...) {
		walk(function.Body, func(node any) bool {
			call, isCall := node.(ir.CallClosure)
			if isCall && slices.Contains(call.Spread, true) {
				row := program.FunctionTypeTargets[call.FunctionType]
				names := []string{}
				for _, target := range row {
					names = append(names, program.Functions[target].Name)
				}
				parts = append(parts, fmt.Sprintf("key %d row %d %v whole %d", call.FunctionType, len(row), names, len(whole()[call.FunctionType])))
			}
			return true
		})
	}
	return "[" + strings.Join(parts, "; ") + "]"
}

func mustRead(t *testing.T, path string) string {
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(source)
}
