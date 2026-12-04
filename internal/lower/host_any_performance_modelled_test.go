package lower

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
)

// This form-scoped row describes the binding's members, not a declaration-wide
// exemption for any. The typeof lines are forms but introduce no extra member.
func TestHostAnyModelledPerformanceForms(test *testing.T) {
	test.Parallel()
	var performance map[string]string
	rows := 0
	for _, row := range hostAnyModelledRows(test) {
		if strings.HasPrefix(row["Declaration"], "`performance`") {
			rows++
			performance = row
		}
	}
	if rows != 1 {
		test.Fatalf("want exactly one Modelled performance row, got %d", rows)
	}
	forms, scoped := performance["Forms"]
	if !scoped {
		test.Fatal("performance's Modelled row must have a Forms column")
	}
	memberForm := regexp.MustCompile(`\bperformance\.([A-Za-z_$][A-Za-z0-9_$]*)`)
	documented := map[string]bool{}
	typeofBinding, typeofMembers := false, false
	for _, form := range strings.Split(forms, "<br>") {
		form = strings.TrimSpace(form)
		switch form {
		case "`typeof performance`":
			typeofBinding = true
		case "`typeof` of each of the six":
			typeofMembers = true
		}
		for _, match := range memberForm.FindAllStringSubmatch(form, -1) {
			documented[match[1]] = true
		}
	}
	if !typeofBinding || !typeofMembers {
		test.Fatal("performance's Forms must retain typeof of the binding and of each of the six members")
	}
	registered := []string{}
	const prefix = "node:perf_hooks.Performance."
	for name, implemented := range implementedNodeMembers {
		if implemented && strings.HasPrefix(name, prefix) {
			registered = append(registered, strings.TrimPrefix(name, prefix))
		}
	}
	named := []string{}
	for name := range documented {
		named = append(named, name)
	}
	slices.Sort(named)
	slices.Sort(registered)
	if len(named) == 0 || !slices.Equal(named, registered) {
		test.Fatalf("performance Forms do not match registered members: documented=%v registered=%v", named, registered)
	}
	if !implementedNodeMembers["node:perf_hooks.performance"] {
		test.Fatal("node:perf_hooks.performance must be registered")
	}
	for location := range hostAnyModelled(test) {
		if strings.Contains(location, "perf_hooks.d.ts:") {
			test.Fatalf("form-scoped performance must not allow-list %s", location)
		}
	}
	root, absolutePathError := filepath.Abs("../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	paths := regexp.MustCompile(`(?:[A-Za-z0-9_.-]+/)+[A-Za-z0-9_.-]+`).FindAllString(
		performance["Fixtures and divergences"],
		-1,
	)
	if len(paths) == 0 {
		test.Fatal("performance's Modelled row names no repository evidence paths")
	}
	for _, path := range paths {
		if info, statError := os.Stat(filepath.Join(root, filepath.FromSlash(path))); statError != nil || info.IsDir() {
			test.Fatalf("performance's Modelled evidence %s does not name a repository file: %v", path, statError)
		}
	}
}

func hostAnyPerformanceToJsonMutant(test *testing.T) string {
	test.Helper()
	return build_cache.GoTestMutated(
		test,
		"",
		"host-any-performance-tojson.test",
		"./internal/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "internal/lower/library_node_process.go",
			Before: `[]string{"timeOrigin", "now", "mark", "measure", "clearMarks", "clearMeasures"}`,
			After:  `[]string{"timeOrigin", "now", "mark", "measure", "clearMarks", "clearMeasures", "toJSON"}`,
		}},
	)
}

func TestProduct_HostAnyPerformanceToJsonMutant(test *testing.T) {
	test.Parallel()
	hostAnyPerformanceToJsonMutant(test)
}

func TestHostAnyPerformanceToJsonMutantIsCaught(test *testing.T) {
	test.Parallel()
	binary := hostAnyPerformanceToJsonMutant(test)
	for _, pin := range []struct{ name, line, location string }{
		{
			"TestHostAnyModelledPerformanceForms",
			"performance Forms do not match registered members: documented=[clearMarks clearMeasures mark measure now timeOrigin] registered=[clearMarks clearMeasures mark measure now timeOrigin toJSON]",
			"",
		},
		{
			"TestHostAnyAudit",
			"node:perf_hooks.Performance.toJSON: value-carrying any at node:perf_hooks.Performance.toJSON.signature[0:0].return",
			"perf_hooks.d.ts:116:",
		},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			timeoutContext, cancel := context.WithTimeout(test.Context(), 30*time.Second)
			defer cancel()
			command := exec.CommandContext(
				timeoutContext,
				binary,
				"-test.run",
				"^"+pin.name+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(timeoutContext, command)
			var exited *exec.ExitError
			if !errors.As(captureError, &exited) ||
				exited.ExitCode() != 1 ||
				!strings.Contains(string(stdout), pin.line) ||
				!strings.Contains(string(stdout), pin.location) {
				test.Fatalf("performance toJSON mutant: err=%v stdout=%s stderr=%s", captureError, stdout, stderr)
			}
			for _, line := range strings.Split(string(stdout), "\n") {
				if strings.Contains(line, pin.line) {
					test.Logf("%s goes red: %s", pin.name, strings.TrimSpace(line))
					break
				}
			}
		})
	}
}
