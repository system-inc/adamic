package lower

import "testing"

// Temporary probe (#bvrdq84): a union target's view built by the strict engine where legacyView stops
// on a field. Never lands.
func TestUnionViewReachProbe(t *testing.T) {
	const decls = "interface BuildInfo { readonly version: string }\ninterface BundleInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly errorCount: number }\ninterface ProjectInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly root: readonly number[]; readonly errorCount: number }\n"
	for _, row := range []struct{ name, source string }{
		{"scalar read", decls + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; }\nconst built: BundleInfo = { version: 'v', fileNames: ['a', 'b'], errorCount: 3 };\nconsole.log(String(f(built)));\n"},
		{"array read", decls + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; }\nconst built: BundleInfo = { version: 'v', fileNames: ['a', 'b'], errorCount: 3 };\nconsole.log(String(f(built)));\n"},
		{"lie scalar read", decls + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; }\nconst plain: BuildInfo = { version: 'v' };\nconsole.log(String(f(plain)));\n"},
		{"lie array read", decls + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; }\nconst plain = { version: 'v', fileNames: 7, errorCount: 3 } as BuildInfo;\nconsole.log(String(f(plain)));\n"},
		{"escape", decls + "function count(view: { readonly fileNames: readonly string[] }): number { return view.fileNames.length; }\nfunction f(info: BuildInfo): number { return count(info as BundleInfo | ProjectInfo); }\nconst built: BundleInfo = { version: 'v', fileNames: ['a', 'b'], errorCount: 3 };\nconsole.log(String(f(built)));\n"},
		{"differing field", "interface Base { readonly flags: number }\ninterface Anon extends Base { readonly target: Anon | undefined }\ninterface Generic extends Base { readonly params: number }\ninterface Ref extends Base { readonly target: Generic }\nfunction f(t: Base): number { return (t as Anon | Ref).flags; }\nconst ref: Ref = { flags: 4, target: { flags: 1, params: 2 } };\nconsole.log(String(f(ref)));\n"},
		{"differing field read", "interface Base { readonly flags: number }\ninterface Anon extends Base { readonly target: Anon | undefined }\ninterface Generic extends Base { readonly params: number }\ninterface Ref extends Base { readonly target: Generic }\nfunction f(t: Base): number { const v = (t as Anon | Ref).target; return v === undefined ? -1 : v.flags; }\nconst ref: Ref = { flags: 4, target: { flags: 1, params: 2 } };\nconsole.log(String(f(ref)));\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := lowerSourceAs(t, row.source, ".ts")
			t.Logf("union view probe %s lowered: err=%v", row.name, err)
			if err != nil {
				return
			}
			program := lowersAndAgreesWithNodeAs(t, row.source, ".ts")
			_ = program
			t.Logf("union view probe %s: agreed with Node natively and on JavaScript", row.name)
		})
	}
}
