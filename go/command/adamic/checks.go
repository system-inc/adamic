package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

func renderWithChecks(backend, path string, format lower.ModuleFormat) int {
	program, code := compileLibrary(path, false, false, format)
	if program == nil {
		return code
	}
	if native.UsesTsGo(program) {
		if backend == "js" {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: tsgo is an external native checker library; JavaScript is not supported")
		} else {
			// Ignored: exit 1 already reports the refusal, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic: tsgo requires a native build with --tsgo <archive>")
		}
		return 1
	}
	if explainError := explainPredicateChecks(os.Stderr, program); explainError != nil {
		return writeFailed("the check explanation", explainError)
	}
	if backend == "js" {
		if _, writeError := fmt.Print(javascript.JavaScript(program)); writeError != nil {
			return writeFailed("the JavaScript program", writeError)
		}
	} else if _, writeError := fmt.Print(native.C(program)); writeError != nil {
		return writeFailed("the C program", writeError)
	}
	return 0
}

func explainPredicateChecks(output io.Writer, program *ir.Program) error {
	var report strings.Builder
	// A program lowered in first-link trap mode is measurement, never a product, and no road of adamic's
	// lowers one (lower's Options.FirstLinkTraps), so this line is defense: a report of such a program says
	// so first.
	if len(program.Traps) > 0 {
		fmt.Fprintf(&report, "adamic: first-link traps: %d\n", len(program.Traps))
	}
	sites := append([]ir.PredicateCallCheck(nil), program.PredicateChecks.Sites...)
	sort.SliceStable(sites, func(left, right int) bool { return sites[left].Where < sites[right].Where })
	for _, site := range sites {
		if site.Overload > 0 {
			fmt.Fprintf(
				&report,
				"%s: predicate overload %d of %s\n",
				relative(site.Where),
				site.Overload,
				site.Function,
			)
		} else {
			fmt.Fprintf(&report, "%s: predicate %s\n", relative(site.Where), site.Function)
		}
		for _, direction := range site.Directions {
			status := direction.Status

			fmt.Fprintf(&report, "  %s: %s; %s\n", direction.Direction, status, direction.Reason)
		}
	}
	if len(program.PlaceholderChecks) > 0 {
		checked, proven, testOnly := 0, 0, 0
		for _, site := range program.PlaceholderChecks {
			fmt.Fprintf(
				&report,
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
		fmt.Fprintf(&report, "adamic: placeholder checks: proven %d checked %d", proven, checked)
		if testOnly != 0 {
			fmt.Fprintf(&report, " test-only %d", testOnly)
		}
		fmt.Fprintln(&report)
	}
	// A brand mint is erased, so no check holds its claim: each gets its own line (Adamic.md#casts.brand-mint).
	if len(program.BrandMints) > 0 {
		mints := append([]ir.BrandMint(nil), program.BrandMints...)
		sort.SliceStable(mints, func(left, right int) bool { return mints[left].Where < mints[right].Where })
		for _, mint := range mints {
			if mint.Overload != "" {
				fmt.Fprintf(
					&report,
					"%s: brand mint %s adds %s as the result of %s: erased, unchecked\n",
					relative(mint.Where),
					mint.Target,
					strings.Join(mint.Members, ", "),
					mint.Overload,
				)
				continue
			}
			fmt.Fprintf(
				&report,
				"%s: brand mint %s adds %s: erased, unchecked\n",
				relative(mint.Where),
				mint.Target,
				strings.Join(mint.Members, ", "),
			)
		}
		fmt.Fprintf(&report, "adamic: brand mints: %d\n", len(mints))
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
				&report,
				"%s: dispatch %s: checked, x's tag against the key its call takes, of %d\n",
				relative(dispatch.Where),
				dispatch.Lookup,
				dispatch.Keys,
			)
		}
		fmt.Fprintf(&report, "adamic: dispatch checks: %d\n", len(dispatches))
	}
	counts := program.PredicateChecks
	fmt.Fprintf(
		&report,
		"adamic: predicate checks: proven %d checked %d unobservable %d\n",
		counts.Proven,
		counts.Checked,
		counts.Unobservable,
	)
	explainNonNullChecks(&report, program)
	if len(program.NonNullChecks.Sites) != 0 {
		fmt.Fprintf(
			&report,
			"adamic: checks: proven %d checked %d unobservable %d\n",
			program.PredicateChecks.Proven+program.NonNullChecks.Proven,
			program.PredicateChecks.Checked+program.NonNullChecks.Checked,
			program.PredicateChecks.Unobservable,
		)
	}
	_, writeError := io.WriteString(output, report.String())
	return writeError
}

func explainNonNullChecks(report *strings.Builder, program *ir.Program) {
	if len(program.NonNullChecks.Sites) != 0 {
		sites := append([]ir.NonNullCheck(nil), program.NonNullChecks.Sites...)
		sort.SliceStable(sites, func(left, right int) bool { return sites[left].Where < sites[right].Where })
		for _, site := range sites {
			status := "checked"
			if site.Proven {
				status = "proven"
			}
			fmt.Fprintf(report, "%s: non-null assertion %s: %s\n", relative(site.Where), site.Expression, status)
		}
		fmt.Fprintf(
			report,
			"adamic: non-null checks: proven %d checked %d\n",
			program.NonNullChecks.Proven,
			program.NonNullChecks.Checked,
		)
	}
}
