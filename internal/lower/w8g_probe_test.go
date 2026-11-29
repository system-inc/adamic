package lower

import (
	"strings"
	"testing"
)

func TestW8gProbe(t *testing.T) {
	selfCycle := "function make(): number {\n\tlet saved: (() => number) | undefined = undefined;\n\tfunction read(): number {\n\t\treturn saved === undefined ? 0 : 1;\n\t}\n\tconst callback = (): number => read();\n\tsaved = callback;\n\treturn callback()TAIL;\n}\n"
	cyclic := "function cyclic(): number {\n\tlet saved: (() => number) | undefined = undefined;\n\tfunction read(): number {\n\t\treturn saved === undefined ? 0 : 1;\n\t}\n\tsaved = read;\n\treturn read();\n}\n"
	forwarded := "function forwarded(): number {\n\tlet count = 0;\n\tfunction read(): number {\n\t\tcount += 1;\n\t\treturn count;\n\t}\n\tconst callback = (): number => read();\n\treturn callback()TAIL;\n}\n"
	escaped := "function make(seed: number): (n: number) => number {\n\tlet count = seed;\n\tlet saved: ((n: number) => number) | undefined = undefined;\n\tfunction read(n: number): number {\n\t\tcount += n;\n\t\treturn saved === undefined ? count : count + 1;\n\t}\n\tconst callback = (n: number): number => read(n);\n\tsaved = callback;\n\treturn callbackTAIL;\n}\n"
	trapped := "function trapped(): number {\n\treturn Math.random();\n}\n"
	replace := func(source, tail string) string { return strings.ReplaceAll(source, "TAIL", tail) }
	rows := []struct{ name, source string }{
		{"selfCycle", replace(selfCycle, "") + "console.log(`${make()}`);\n"},
		{"cyclicOnly", cyclic + "console.log(`${cyclic()}`);\n"},
		{"forwardedOnly", replace(forwarded, "") + "console.log(`${forwarded()}`);\n"},
		{"sharedType", cyclic + replace(forwarded, "") + "console.log(`${cyclic() + forwarded()}`);\n"},
		{"escaped", replace(escaped, "") + "console.log(`${make(2)(1)}`);\n"},
		{"selfCycleTrapped", replace(selfCycle, " + Math.random()") + "console.log(`${make()}`);\n"},
		{"sharedTypeTrapped", cyclic + replace(forwarded, " + Math.random()") + "console.log(`${cyclic() + forwarded()}`);\n"},
		{"escapedTrapped", replace(escaped, "") + "function user(): number {\n\treturn make(2)(1) + Math.random();\n}\nconsole.log(`${user()}`);\n"},
		{"selfCycleLive", replace(selfCycle, "") + trapped + "console.log(`${make() + trapped()}`);\n"},
		{"sharedTypeLive", cyclic + replace(forwarded, "") + trapped + "console.log(`${cyclic() + forwarded() + trapped()}`);\n"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			_, err := lowerFirstLinkTS(t, row.source, false)
			t.Logf("SOURCE\n%s", row.source)
			t.Logf("ORDINARY %v", err)
			program, err := lowerFirstLinkTS(t, row.source, true)
			if err != nil {
				t.Logf("TRAPS err %v", err)
				return
			}
			for _, trap := range firstLinkLocalSites(program) {
				t.Logf("TRAPS row %+v", trap)
			}
			t.Logf("TRAPS abandoned %+v", program.TrapJudgmentsAbandoned)
		})
	}
}
