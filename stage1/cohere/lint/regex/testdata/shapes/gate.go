// Command gate holds testdata string patterns to Go, source Node and both compiler paths.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

type Match struct {
	Start, End int
	Text       string
}
type Sample struct {
	Input string
	Go    []Match `json:"go_matches"`
	Node  []Match `json:"node_matches"`
}
type Fixture struct {
	ID, Shape, Pattern, Flags, Outside, File string
	Go                                       string `json:"go_pattern"`
	Runtime                                  string `json:"runtime_file"`
	Samples                                  []Sample
}

func fail(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...); os.Exit(1) }
func run(command string, args ...string) []byte {
	c := exec.Command(command, args...)
	if !strings.ContainsRune(command, filepath.Separator) { // node, through internal/toolchain; a built binary runs as named
		c = toolchain.Command(command, args...)
	}
	var out, errors bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errors
	if err := c.Run(); err != nil || errors.Len() != 0 {
		fail("%s: %v: %s", command, err, errors.String())
	}
	return out.Bytes()
}
func expected(f Fixture) []byte {
	var b bytes.Buffer
	for input, s := range f.Samples {
		pattern := regexp.MustCompile(f.Go)
		matches := []Match{}
		for _, span := range pattern.FindAllStringIndex(s.Input, -1) {
			matches = append(matches, Match{len(utf16.Encode([]rune(s.Input[:span[0]]))), len(utf16.Encode([]rune(s.Input[:span[1]]))), s.Input[span[0]:span[1]]})
		}
		fresh, _ := json.Marshal(matches)
		recorded, _ := json.Marshal(s.Go)
		if !bytes.Equal(fresh, recorded) {
			fail("%s: Go oracle drift", f.ID)
		}

		a, _ := json.Marshal(s.Go)
		n, _ := json.Marshal(s.Node)
		if !bytes.Equal(a, n) {
			fail("%s: stored Go/Node spans differ", f.ID)
		}
		for _, m := range s.Go {
			fmt.Fprintf(&b, "%d:%d:%d:", input, m.Start, m.End)
			for _, u := range utf16.Encode([]rune(m.Text)) {
				fmt.Fprintf(&b, "%d,", u)
			}
			fmt.Fprintln(&b)
		}
	}
	return b.Bytes()
}
func equal(f Fixture, backend string, want, actual []byte) {
	if !bytes.Equal(want, actual) {
		fail("%s: %s fixture mismatch: expected %q got %q", f.ID, backend, want, actual)
	}
}

// owner is the shard of count that compares a row: its ID hashed, never its place in the table.
func owner(id string, count int) int {
	hash := fnv.New64a()
	hash.Write([]byte(id))
	return int(hash.Sum64() % uint64(count))
}

// runtimeLowering loads and lowers a row's runtime entry. A refusal is returned only when it is the named gap the
// runtime compiler closes; any other fails the gate.
func runtimeLowering(f Fixture, entry string) (*ir.Program, error) {
	p, e := load.Load([]string{entry})
	if e != nil {
		fail("%s: %v", f.ID, e)
	}
	program, e := lower.Lower(context.Background(), p)
	if e != nil && !strings.Contains(e.Error(), "RegExp with a nonconstant pattern") {
		fail("%s: unexpected native refusal: %v", f.ID, e)
	}
	return program, e
}
func main() {
	external := flag.String("runtime-js-compiler", "", "optional approved library compiler binary for runtime-string JS")
	force := flag.Bool("force-native", false, "require the first runtime fixture to pass native even before compiler landing")
	mutant := flag.Bool("mutant", false, "change one translation character in the first fixture and require comparison failure")
	shard := flag.String("shard", "0/1", "i/n: compare only the rows whose ID hashes (FNV-1a, 64 bits) to i mod n; every row is still checked for coverage")
	dry := flag.Bool("dry", false, "run only the Go side of the owned rows, the Go oracle and the stored spans, and name each row")
	plant := flag.String("plant", "", "add one Go span to the named row's first sample, so its Go oracle check must fail")
	pendingOnly := flag.Bool("pending", false, "only load and lower each owned row's runtime entry, no Node, and count the rows awaiting the runtime compiler")
	flag.Parse()
	var index, count int
	if n, e := fmt.Sscanf(*shard, "%d/%d", &index, &count); e != nil || n != 2 || count < 1 || index < 0 || index >= count || fmt.Sprintf("%d/%d", index, count) != *shard {
		fail("bad -shard %q", *shard)
	}
	if (*dry || *pendingOnly) && (*force || *mutant || *external != "") || *pendingOnly && (*dry || *plant != "") {
		fail("-dry and -pending run no backend: no -force-native, -mutant or -runtime-js-compiler, and -pending plants nothing")
	}
	root, e := filepath.Abs("stage1/cohere/lint/regex/testdata/shapes")
	if e != nil {
		fail("%v", e)
	}
	repo, e := filepath.Abs(".")
	if e != nil {
		fail("%v", e)
	}
	data, e := os.ReadFile(filepath.Join(root, "fixtures.json"))
	if e != nil {
		fail("%v", e)
	}
	var fixtures []Fixture
	if e = json.Unmarshal(data, &fixtures); e != nil {
		fail("%v", e)
	}
	// Census 74 to 81 at cohere aba50ec7a: 4 removed, 11 added, four of the added the removed sites at moved lines.
	// Keep this guard handwritten.
	if len(fixtures) != 81 {
		fail("lost table rows: %d", len(fixtures))
	}
	table, e := os.ReadFile(filepath.Join(root, "../../table.json"))
	if e != nil {
		fail("%v", e)
	}
	var ids []struct{ ID string }
	if e = json.Unmarshal(table, &ids); e != nil {
		fail("%v", e)
	}
	if len(ids) != len(fixtures) {
		fail("table coverage drift")
	}
	temp, e := os.MkdirTemp("", "regex-shapes-gate-")
	if e != nil {
		fail("%v", e)
	}
	defer os.RemoveAll(temp)
	nodeRunner := filepath.Join(repo, "oracle/node.mjs")
	counts := map[string]int{}
	pending, nativePass, externalPass := 0, 0, 0
	ran, outside, planted := 0, 0, false
	for i, f := range fixtures {
		if f.ID != ids[i].ID {
			fail("table row %d coverage drift", i)
		}
		counts[f.Shape]++
		if f.ID == *plant {
			if len(f.Samples) == 0 {
				fail("%s: no sample to plant in", f.ID)
			}
			f.Samples[0].Go = append(f.Samples[0].Go, Match{0, 0, "planted"})
			planted = true
		}
		if owner(f.ID, count) != index {
			continue
		}
		ran++
		if f.Outside != "" {
			fmt.Printf("outside the port's shapes: %s: %s\n", f.ID, f.Outside)
			outside++
			continue
		}
		if *pendingOnly {
			if _, e := runtimeLowering(f, filepath.Join(root, f.Runtime)); e != nil {
				pending++
			}
			continue
		}
		want := expected(f)
		if *dry {
			fmt.Printf("owns %s\n", f.ID)
			continue
		}
		entry := filepath.Join(root, f.File)
		if *mutant && i == 0 {
			content, e := os.ReadFile(entry)
			if e != nil {
				fail("%v", e)
			}
			changed := bytes.Replace(content, []byte(`"PaginationInput(`), []byte(`"PaginationInpuX(`), 1)
			if bytes.Equal(changed, content) {
				fail("mutant anchor drift")
			}
			changed = bytes.ReplaceAll(changed, []byte("'../observe.a'"), []byte("'"+filepath.Join(root, "observe.a")+"'"))
			entry = filepath.Join(temp, "mutant.a")
			if e = os.WriteFile(entry, changed, 0644); e != nil {
				fail("%v", e)
			}
		}
		actual := run("node", "--disable-warning=ExperimentalWarning", nodeRunner, entry)
		equal(f, "source Node", want, actual)
		p, e := load.Load([]string{entry})
		if e != nil {
			fail("%s: %v", f.ID, e)
		}
		ir, e := lower.Lower(context.Background(), p)
		if e != nil {
			fail("%s: constant-string emitted JS: %v", f.ID, e)
		}
		js := filepath.Join(temp, "static.js")
		if e = os.WriteFile(js, []byte(javascript.JavaScript(ir)), 0644); e != nil {
			fail("%v", e)
		}
		equal(f, "area emitted JavaScript", want, run("node", "--disable-warning=ExperimentalWarning", nodeRunner, js))
		runtimeEntry := filepath.Join(root, f.Runtime)
		equal(f, "runtime source Node", want, run("node", "--disable-warning=ExperimentalWarning", nodeRunner, runtimeEntry, f.Pattern, f.Flags))
		ir, e = runtimeLowering(f, runtimeEntry)
		if e != nil {
			pending++
			if *force && i == 0 {
				fail("%s: awaits codex/regex-runtime-compiler: forced native requirement caught refusal: %v", f.ID, e)
			}
		} else { // No skip or grandfathering: native is required immediately after lowering accepts strings.
			binary := filepath.Join(temp, "native")
			if e = native.Build(native.C(ir), binary, native_runtime.Options{Sanitize: true}); e != nil {
				fail("%s: %v", f.ID, e)
			}
			equal(f, "sanitized runtime native", want, run(binary, f.Pattern, f.Flags))
			if e = os.WriteFile(js, []byte(javascript.JavaScript(ir)), 0644); e != nil {
				fail("%v", e)
			}
			equal(f, "area runtime emitted JS", want, run("node", "--disable-warning=ExperimentalWarning", nodeRunner, js, f.Pattern, f.Flags))
			nativePass++
		}
		if *external != "" {
			output := run(*external, "js", runtimeEntry)
			if e = os.WriteFile(js, output, 0644); e != nil {
				fail("%v", e)
			}
			equal(f, "library runtime emitted JS", want, run("node", "--disable-warning=ExperimentalWarning", nodeRunner, js, f.Pattern, f.Flags))
			externalPass++
		}
	}
	if *plant != "" && !planted {
		fail("plant %s is not a table row", *plant)
	}
	switch {
	case *dry:
		fmt.Printf("DRY fixtures=%d shard=%s ran=%d Go oracle and stored spans only\n", len(fixtures), *shard, ran)
	case *pendingOnly:
		fmt.Printf("PENDING fixtures=%d shard=%s ran=%d awaits codex/regex-runtime-compiler=%d\n", len(fixtures), *shard, ran, pending)
	default:
		fmt.Printf("PASS fixtures=%d shard=%s ran=%d shapes=%v source Node and area constant-string JS; runtime Node=%d library runtime JS=%d native=%d awaits codex/regex-runtime-compiler=%d\n", len(fixtures), *shard, ran, counts, ran-outside, externalPass, nativePass, pending)
	}
}
