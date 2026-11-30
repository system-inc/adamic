package lower

// A probe, never for main (#wavembw, wall 10 head 2's step 3): candidate programs for the tests whose cases the reach
// cut moved, each lowered and printed as one VARIANT line: its stop, or that it lowers, whether its C packs a rest
// slot by slot, the runtime features it turns on, and whether Node, native and the JavaScript backend agree.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// countTypeVariantsSlotBySlot is internal/oracle's packedSlotBySlot.
var countTypeVariantsSlotBySlot = regexp.MustCompile(`\}\[[0-9]+\]\.(reference|number|boolean|maybe_boolean)\b`)

func TestCountTypeVariantsProbe(t *testing.T) {
	const show = "const show = (first?: A, ...rest: A[]): void => { console.log(typeof first + \":\" + String(rest.length)); };\nshow(\"a\", \"b\");\nconst lead = (...rest: number[]): void => { console.log(String(rest.length)); };\n"
	const weak = "import type { Weak } from 'adamic';\ninterface Item {\n\treadonly name: string;\n}\nconst item: Item = { name: \"a\" };\nconst weaks: Weak<Item>[] = [item];\nconst show = (...rest: unknown[]): void => { console.log(String(rest.length)); };\nshow(\"a\");\nconst keep = (...rest: Weak<Item>[]): void => { console.log(String(rest.length)); };\n"
	const o17 = "type A = number | string;\n" + show
	rows := []struct{ name, file, source string }{
		{"spread union parameter, conditional", "main.a", countTypeRowsProbeSpreadHeader + show + "const flag = nums.length > 1;\nconst pick = flag ? show : lead;\npick(...[], 7);\n"},
		{"spread union parameter, box", "main.a", countTypeRowsProbeSpreadHeader + show + "const box = { lead };\nbox.lead(...[], 7);\n"},
		{"spread weak, conditional", "main.a", countTypeRowsProbeSpreadHeader + weak + "const pick = weaks.length > 0 ? keep : show;\npick(...weaks);\n"},
		{"spread weak, box", "main.a", countTypeRowsProbeSpreadHeader + weak + "const box = { keep };\nbox.keep(...weaks);\n"},
		{"o17, conditional", "main.ts", o17 + "const pick = Math.max(1, 2) > 1 ? show : lead;\npick(...[], 7);\n"},
		{"o17, box", "main.ts", o17 + "const box = { lead };\nbox.lead(...[], 7);\n"},
		{"q1, real reach", "main.a", "type Each = (item: string) => string;\nconst pass: Each = (item) => item;\nconst collect = (...items: string[]): string => items.map(items.length > 5 ? collect : pass).join(';');\nconsole.log(collect('a', 'b'));\n"},
	}
	entries, err := os.ReadDir("testdata/w10h2_variants")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		source, err := os.ReadFile(filepath.Join("testdata/w10h2_variants", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, struct{ name, file, source string }{entry.Name(), "main.a", string(source)})
	}
	for _, row := range rows {
		path := writeAgreementSource(t, row.file, row.source)
		fmt.Println(countTypeVariantsRow(t, row.name, path))
	}
}

func countTypeVariantsRow(t *testing.T, name, path string) string {
	node := countTypeRowsProbeRun(countTypeRowsProbeNode(t, path))
	checked, err := load.Load([]string{path})
	if err != nil {
		return fmt.Sprintf("VARIANT %q LOAD %q node=%s", name, countTypeRowsProbeLine(err.Error()), node.line)
	}
	program, err := Lower(context.Background(), checked)
	if err != nil {
		return fmt.Sprintf("VARIANT %q STOP %q node=%s", name, countTypeRowsProbeLine(strings.ReplaceAll(err.Error(), filepath.Dir(path)+"/", "")), node.line)
	}
	c := native.C(program)
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	js := countTypeRowsProbeRun(countTypeRowsProbeNode(t, generated))
	binary := filepath.Join(t.TempDir(), "native")
	nativeRun := countTypeRowsProbeObservation{code: -1}
	if err := native.Build(c, binary, native_runtime.Options{Sanitize: true}); err != nil {
		nativeRun.line = fmt.Sprintf("BUILD %q", countTypeRowsProbeLine(err.Error()))
	} else {
		command := exec.Command(binary)
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
		nativeRun = countTypeRowsProbeRun(command)
	}
	verdict := "AGREE"
	if nativeRun.stdout != node.stdout || nativeRun.code != node.code || js.stdout != node.stdout || js.code != node.code {
		verdict = "DISAGREE"
	}
	return fmt.Sprintf("VARIANT %q LOWERS %s slotBySlot=%t features=%v node=%s native=%s js=%s", name, verdict, countTypeVariantsSlotBySlot.MatchString(c), native_runtime.Features(c), node.line, nativeRun.line, js.line)
}
