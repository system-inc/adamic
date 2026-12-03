package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

func renderWithChecks(backend, path string, format lower.ModuleFormat) int {
	program, code := compileLibrary(path, false, false, format)
	if program == nil {
		return code
	}
	if native.UsesTSGo(program) {
		if backend == "js" {
			fmt.Fprintln(os.Stderr, "adamic: tsgo is an external native checker library; JavaScript is not supported")
		} else {
			fmt.Fprintln(os.Stderr, "adamic: tsgo requires a native build with --tsgo <archive>")
		}
		return 1
	}
	explainPredicateChecks(os.Stderr, program)
	if backend == "js" {
		fmt.Print(javascript.JavaScript(program))
	} else {
		fmt.Print(native.C(program))
	}
	return 0
}

func explainPredicateChecks(output io.Writer, program *ir.Program) {
	// A program lowered in first-link trap mode is measurement, never a product, and no road of adamic's
	// lowers one (lower's Options.FirstLinkTraps), so this line is defense: a report of such a program says
	// so first.
	if len(program.Traps) > 0 {
		fmt.Fprintf(output, "adamic: first-link traps: %d\n", len(program.Traps))
	}
	sites := append([]ir.PredicateCallCheck(nil), program.PredicateChecks.Sites...)
	sort.SliceStable(sites, func(left, right int) bool { return sites[left].Where < sites[right].Where })
	for _, site := range sites {
		if site.Overload > 0 {
			fmt.Fprintf(output, "%s: predicate overload %d of %s\n", relative(site.Where), site.Overload, site.Function)
		} else {
			fmt.Fprintf(output, "%s: predicate %s\n", relative(site.Where), site.Function)
		}
		for _, direction := range site.Directions {
			status := direction.Status

			fmt.Fprintf(output, "  %s: %s; %s\n", direction.Direction, status, direction.Reason)
		}
	}
	if len(program.PlaceholderChecks) > 0 {
		checked, proven, testOnly := 0, 0, 0
		for _, site := range program.PlaceholderChecks {
			fmt.Fprintf(
				output,
				"%s: placeholder %s: %s at %s via %s\n",
				relative(site.Where),
				site.Origin,
				site.Status,
				site.Use,
				site.Path,
			)
			switch site.Status {
			case "checked":
				checked++
			case "test-only":
				testOnly++
			default:
				proven++
			}
		}
		fmt.Fprintf(output, "adamic: placeholder checks: proven %d checked %d", proven, checked)
		if testOnly != 0 {
			fmt.Fprintf(output, " test-only %d", testOnly)
		}
		fmt.Fprintln(output)
	}
	// A brand mint is erased, so no check holds its claim: each gets its own line (rulings.md:29).
	if len(program.BrandMints) > 0 {
		mints := append([]ir.BrandMint(nil), program.BrandMints...)
		sort.SliceStable(mints, func(left, right int) bool { return mints[left].Where < mints[right].Where })
		for _, mint := range mints {
			if mint.Overload != "" {
				fmt.Fprintf(
					output,
					"%s: brand mint %s adds %s as the result of %s: erased, unchecked\n",
					relative(mint.Where),
					mint.Target,
					strings.Join(mint.Members, ", "),
					mint.Overload,
				)
				continue
			}
			fmt.Fprintf(
				output,
				"%s: brand mint %s adds %s: erased, unchecked\n",
				relative(mint.Where),
				mint.Target,
				strings.Join(mint.Members, ", "),
			)
		}
		fmt.Fprintf(output, "adamic: brand mints: %d\n", len(mints))
	}
	// A dispatch under ruling 17 checks x's tag in the arm its call takes, on the kind its lookup read once: one line
	// and one count per admitted lookup, however many calls it has (lower's dispatch_lower.go, #d1chbm7).
	if len(program.DispatchChecks) > 0 {
		dispatches := append([]ir.DispatchCheck(nil), program.DispatchChecks...)
		sort.SliceStable(
			dispatches,
			func(left, right int) bool { return dispatches[left].Where < dispatches[right].Where },
		)
		for _, dispatch := range dispatches {
			fmt.Fprintf(
				output,
				"%s: dispatch %s: checked, x's tag against the key its call takes, of %d\n",
				relative(dispatch.Where),
				dispatch.Lookup,
				dispatch.Keys,
			)
		}
		fmt.Fprintf(output, "adamic: dispatch checks: %d\n", len(dispatches))
	}
	counts := program.PredicateChecks
	fmt.Fprintf(
		output,
		"adamic: predicate checks: proven %d checked %d unobservable %d\n",
		counts.Proven,
		counts.Checked,
		counts.Unobservable,
	)
	explainNonNullChecks(output, program)
	if len(program.NonNullChecks.Sites) != 0 {
		fmt.Fprintf(
			output,
			"adamic: checks: proven %d checked %d unobservable %d\n",
			program.PredicateChecks.Proven+program.NonNullChecks.Proven,
			program.PredicateChecks.Checked+program.NonNullChecks.Checked,
			program.PredicateChecks.Unobservable,
		)
	}
}

func explainNonNullChecks(output io.Writer, program *ir.Program) {
	if len(program.NonNullChecks.Sites) != 0 {
		sites := append([]ir.NonNullCheck(nil), program.NonNullChecks.Sites...)
		sort.SliceStable(sites, func(left, right int) bool { return sites[left].Where < sites[right].Where })
		for _, site := range sites {
			status := "checked"
			if site.Proven {
				status = "proven"
			}
			fmt.Fprintf(output, "%s: non-null assertion %s: %s\n", relative(site.Where), site.Expression, status)
		}
		fmt.Fprintf(
			output,
			"adamic: non-null checks: proven %d checked %d\n",
			program.NonNullChecks.Proven,
			program.NonNullChecks.Checked,
		)
	}
}
