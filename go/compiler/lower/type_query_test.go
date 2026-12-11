package lower

import "testing"

// A host member named in a type query, typeof <member> written as a type, is no use of its value: the
// checker counts the name as an expression, but nothing runs it (#7yz6rtp). Adaptation 93 writes tsc's
// getNodeSystem forwarder this way (sys.ts:1500, Parameters<typeof clearTimeout>[0]). Each row lowers,
// one for each rule that judges a host member's use: library_node.go's use rules (the timers' value
// read, directly and through a namespace, realpath, stdout, environment, platform, stackTraceLimit),
// all behind nodeLibraryRefusal's gate, and a host binding's read (hostBindingRefusal).
// process.stdout's setBlocking isn't on its declared type, so it has no row. Mutants: the gate's
// inTypeQuery dropped, and every row but process and onProfilerEvent goes red; the host binding's
// dropped, and onProfilerEvent goes red.
func TestTypeQueryOfHostMemberIsNoUse(test *testing.T) {
	test.Parallel()
	// The alias is exported and nothing holds a value of it, so a row stops only where its name is judged.
	const use = "\nconsole.log('typed');\n"
	for _, row := range []struct{ name, source string }{
		{"clearTimeout", "import 'node:timers';\nexport type Held = typeof clearTimeout;"},
		{"setTimeout", "import 'node:timers';\nexport type Held = typeof setTimeout;"},
		{
			"clearTimeout through a namespace",
			"import * as timers from 'node:timers';\nexport type Held = typeof timers.clearTimeout;",
		},
		{"clearTimeout parameter", "import 'node:timers';\nexport type Held = Parameters<typeof clearTimeout>[0];"},
		{"realpathSync", "import * as fs from 'node:fs';\nexport type Held = typeof fs.realpathSync;"},
		{"realpathSync.native", "import * as fs from 'node:fs';\nexport type Held = typeof fs.realpathSync.native;"},
		{"stdout", "import 'node:process';\nexport type Held = typeof process.stdout;"},
		{"env", "import 'node:process';\nexport type Held = typeof process.env;"},
		{"platform", "import 'node:process';\nexport type Held = typeof process.platform;"},
		{"process", "import 'node:process';\nexport type Held = typeof process;"},
		{"stackTraceLimit", "import 'node:process';\nexport type Held = typeof Error.stackTraceLimit;"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, row.source+use); lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
		})
	}
	// A host binding is declared ambiently in its own module, tsc's performance.ts (profilerModules).
	test.Run("onProfilerEvent", func(test *testing.T) {
		test.Parallel()
		if _, lowerModulesError := lowerModules(
			test,
			profilerModules("\ttype Held = typeof onProfilerEvent;\n\tconsole.log(name);\n"),
		); lowerModulesError != nil {
			test.Fatal(lowerModulesError)
		}
	})
}
