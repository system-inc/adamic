package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// Family 65's typed half (#2hzryxh, Adamic's road (b) on #bbssdcy): a spread copies presence per slot, so `in`
// with a fixed key on a receiver the checker proves one object type answers from what the copy holds, then from
// the prototype's names, as Node does. Each of Language's three conditions has its program: a class getter seen
// through a { readonly y: number } view isn't copied (65-getter-view.ts, false), prototype names still answer
// (65-prototype.ts), and present-but-undefined is present while an absent spread adds nothing (65-undefined.ts,
// 65-typed-presence.ts's first line). The rest are shapes tsc's own code doesn't write: a copy made in another
// module, a copy of a copy, an in in a while condition, a source chosen by a ternary, an optional source given
// {}, a write that publishes a field the absent spread left out, printed by JSON too, a receiver typed by a type
// parameter, as builder.ts's isFullChain is, and a field the literal writes after an absent spread, present
// where the type's other fields aren't. 65-fresh-spread.ts is the row go/compiler/lower's unknown_test.go pinned at
// the family's stop until #2hzryxh. Before this change each stopped with the family's words, or agreed already
// where no spread may be absent.
func TestTypedPresenceAgrees(test *testing.T) {
	test.Parallel()
	for file, node := range map[string]string{
		"65-typed-presence.ts":  "false\ntrue\n",
		"65-getter-view.ts":     "false\n",
		"65-prototype.ts":       "true\ntrue\nfalse\n",
		"65-undefined.ts":       "true\n",
		"65-across-modules.ts":  "false false undefined\ntrue true 3\n",
		"65-copy-of-copy.ts":    "false\ntrue\nundefined 4\n",
		"65-while.ts":           "0\n10\n20\n3\n",
		"65-ternary-source.ts":  "true\nfalse\ntrue\n",
		"65-optional-source.ts": "false\ntrue\nfalse\n",
		"65-later-write.ts":     "false\ntrue\n8\n{} {\"code\":8}\n",
		"65-generic.ts":         "true\nfalse\nfalse\ntrue\n",
		"65-own-field.ts":       "true false 5\ntrue true 5\n",
		"65-fresh-spread.ts":    "false\ntrue\n",
	} {
		test.Run(file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/typed_presence", file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte(node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			native, _ := natively(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if problem := disagreement(truth, got); problem != "" {
					test.Errorf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						problem,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
}

// What the typed half leaves stopped, each where and in the words it stopped at main. Both forms of the overwrite {
// ...source, k: undefined }, and the copied {} reaching an optional source, build their own shape now and agree
// (spread_with_test.go's TestSpreadWithAgrees, #k7g6f9h; typed_presence/README.md). The unknown half is held, so an
// in on a receiver narrowed to object keeps the family's stop though every copy now carries its bits. Lowering
// stops before either backend, so one check covers both. If a stop goes missing, the program is run natively under
// the sanitizers and its run is part of the failure.
func TestTypedPresenceStops(test *testing.T) {
	test.Parallel()
	const family = "stage 0 can't lower in when a possibly absent spread has no property presence descriptors yet"
	for _, pin := range []struct{ file, node, at, words string }{
		{"typed_presence/65-unknown-presence.ts", "false\ntrue\n", `'code' in value`, family},
	} {
		test.Run(pin.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", pin.file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte(pin.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			want, spreadOverwriteLocationError := spreadOverwriteLocation(path, pin.at)
			if spreadOverwriteLocationError != nil {
				test.Fatal(spreadOverwriteLocationError)
			}
			program, loweredError := lowered(test, path)
			if loweredError == nil {
				native, _ := natively(test, program)
				test.Fatalf(
					"lowered; want a stop at %s saying %q. Sanitized native: exit %d, stdout %q, stderr %q",
					want,
					pin.words,
					native.exitCode,
					native.stdout,
					native.stderr,
				)
			}
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) {
				test.Fatalf("want a NotYet, got %v", loweredError)
			}
			if notYet.Where != want || !strings.Contains(loweredError.Error(), pin.words) {
				test.Fatalf("got %q at %s; want %q at %s", loweredError.Error(), notYet.Where, pin.words, want)
			}
		})
	}
}

// Adamic's two 05:57Z refusals, each with its words: the overwrite written as a literal before a spread is
// refused by stock tsc (TS2783 at 1:16), and through a view by adamic/single-spread at 2:26, so neither reaches
// the bits.
func TestTypedPresenceOverwriteRefusals(test *testing.T) {
	test.Parallel()
	test.Run("65-overwrite.ts", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/typed_presence/65-overwrite.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loadError := load.Load([]string{path})
		var checked *load.CheckError
		const diagnostic = ":1:16: error TS2783: 'k' is specified more than once, so this usage will be overwritten."
		if !errors.As(loadError, &checked) || !strings.Contains(loadError.Error(), filepath.ToSlash(path)+diagnostic) {
			test.Fatalf("want tsc's %q, got %v", diagnostic, loadError)
		}
	})
	test.Run("65-overwrite-view.ts", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/typed_presence/65-overwrite-view.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		want, spreadOverwriteLocationError := spreadOverwriteLocation(path, "...source")
		if spreadOverwriteLocationError != nil {
			test.Fatal(spreadOverwriteLocationError)
		}
		_, loweredError := lowered(test, path)
		var refused *lower.Refused
		const words = "Adamic 0.1 refuses a spread after the first field; spread once, first: { ...source, field: value } (adamic/single-spread)"
		if !errors.As(loweredError, &refused) ||
			refused.Where != want ||
			!strings.Contains(loweredError.Error(), words) {
			test.Fatalf("want %q at %s, got %v", words, want, loweredError)
		}
	})
}
