package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestPartialRecordStorageRefusals(test *testing.T) {
	test.Parallel()
	// extension is .a unless a probe names .ts: in .a, Dog's first seen through Record<string, Animal>
	// is a declared property under a wider index signature (lowering_records_declared_keys.go).
	for _, probe := range []struct{ source, reason, extension string }{
		{`const fixed={first:1}; const cache:Partial<Record<'first'|'second',number>>=fixed;`, "seen as", ""},
		{`const cache:Partial<Record<'first'|'second',number>>={}; const fixed:{first?:number}=cache;`, "seen as", ""},
		{
			`interface Animal {name:string} interface Dog extends Animal {bark:string} const cache:Partial<Record<'first'|'second',Dog>>={}; const view:Record<string,Animal>=cache;`,
			"invariant-mutable",
			".ts",
		},
		{
			`interface Animal {name:string} interface Dog extends Animal {bark:string} const cache:Partial<Record<'first'|'second',Dog>>={}; const view:Record<string,Animal>=cache;`,
			"declared properties seen through a wider index signature",
			"",
		},
		{
			`const cache:Partial<Record<'first'|'second',number>>={}; const view:Record<string,number|undefined>=cache;`,
			"invariant-mutable",
			"",
		},
	} {
		if probe.extension == "" {
			probe.extension = ".a"
		}
		test.Run(probe.extension+" "+probe.source, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, probe.extension)
			var ny *NotYet
			var refused *Refused
			if lowerSourceAsError == nil ||
				(!errors.As(lowerSourceAsError, &ny) && !errors.As(lowerSourceAsError, &refused)) ||
				!strings.Contains(lowerSourceAsError.Error(), probe.reason) {
				test.Fatalf("got %v, want %s refusal", lowerSourceAsError, probe.reason)
			}
		})
	}
}
