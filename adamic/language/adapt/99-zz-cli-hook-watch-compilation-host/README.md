# Build the CLI watch compilation hook at construction

Family 11, #qztbxgg, Nov 30 2026. Adamic's widened ruling at about 14:01Z
permits one trailing optional parameter on the two internal watch twins.
It covers the stock `afterProgramCreate` write in
`executeCommandLine.ts:1000:5` at the earlier pin. Lane a precedes this
adapter and shifts the source line. The adapter pins the owners after lane a.

Each watch twin gives its original callback to the CLI wrapper factory
during construction and installs the result in the existing hook entry. The factory only creates a closure. The closure
calls the saved original bare before statistics and the CLI callback. The
CLI performs its two setup statements directly in both callers. The
normal and thrown reporter traces execute both CLI callers and both actual
twin bodies in a VM. The wrapper AST has zero `ThisKeyword` nodes.

| Stock statement after construction                                                                                                     | Can fire either hook                                |
| -------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| `updateWatchCompilationHost(system, cb, watchCompilerHost);`                                                                           | Enters the helper immediately.                      |
| `watchCompilerHost.jsDocParsingMode = defaultJSDocParsingMode;`                                                                        | Sets an ordinary data property on the private host. |
| `updateCreateProgram(sys, watchCompilerHost, /*isBuildMode*/ false);`                                                                  | Runs the next two statements.                       |
| `const compileUsingBuilder = host.createProgram;`                                                                                      | Reads a data property.                              |
| `host.createProgram = (rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences) => { ... };`             | Installs a deferred closure.                        |
| `const watchCompilerHostView: { readonly afterProgramCreate?: (typeof watchCompilerHost)["afterProgramCreate"] } = watchCompilerHost;` | Aliases the same object.                            |
| `const emitFilesUsingBuilder = watchCompilerHostView.afterProgramCreate!;`                                                             | Reads an own data property.                         |

- **Identity** The wrapper receives the exact original callback. Its bare call retains the builder argument. The status reporter retains its identity and the original host receiver.
- **Timing of reads** The single original read moves into construction. The pinned window neither writes the original nor calls either hook.
- **Thrown errors** The original call remains ahead of statistics and the CLI callback. An error thrown by the reporter escapes as the same object with neither later event recorded.
- **Key order** Both twins keep `afterProgramCreate` in its existing literal position. The trace compares all own keys at construction and at watch-program handoff.

The internal twins have exactly these call sites in
`src/compiler/executeCommandLine.ts`. Lane c adds an argument to the two
watch compilation calls. The solution builder twins retain their existing
arguments.

| Internal twin                                             | Only caller                            |
| --------------------------------------------------------- | -------------------------------------- |
| `createDefaultSolutionBuilderHost`                        | `performBuild`, non-watch path         |
| `createDefaultSolutionBuilderWithWatchHost`               | `performBuild`, watch path             |
| `createDefaultWatchCompilerHostOfConfigFile`              | `createWatchOfConfigFile`              |
| `createDefaultWatchCompilerHostOfFilesAndCompilerOptions` | `createWatchOfFilesAndCompilerOptions` |

Run `node adamic/language/adapt/99-zz-cli-hook-watch-compilation-host/test.cjs APPLIED_TREE`.
The test reads this adapter's own refs. The negative controls are unapplied
patches against `adapt.cjs`.
