# Build the performBuild watch-status hook at construction

Adamic #qztbxgg, Nov 30 2026 05:43:40Z, permits the CLI to build the hook in if no hook can run in the stock replacement window. This adaptation covers only family 11 at `executeCommandLine.ts:867:9`. The saved reporter still runs first, as it does in the pinned TypeScript body.

The internal whole-host constructor takes the wrapper as its existing reporter argument. The CLI creates the builder-status reporter and original watch-status reporter in their previous order. The watch-status factory always returns a function. The private holder lets the CLI read the original once at the old point, after the host update, without reading the wrapper in the host slot. The wrapper calls the saved binding with the original four arguments and no receiver. Its body has no `this` node. Construction retains the host's identity and own-key layout because the existing constructor installs the supplied reporter in the existing field. The public factories and signatures are untouched.

| Stock statement after construction | Can fire the hook |
| --- | --- |
| `buildHost.jsDocParsingMode = defaultJSDocParsingMode;` | No. Writes an ordinary property on the fresh, local host. |
| `const solutionPerformance = enableSolutionPerformance(sys, buildOptions);` | No. It may enable performance or create an accumulator. The new host is not passed to it or to its system predicate. |
| `updateSolutionBuilderHost(sys, cb, buildHost, solutionPerformance);` | No. Reads and wraps `createProgram` and installs `afterProgramEmitAndDiagnostics`. The wrapper bodies and `cb` are deferred. |
| `const buildHostView: { readonly onWatchStatusChange?: (typeof buildHost)["onWatchStatusChange"] } = buildHost;` | No. A local alias with a type annotation. |
| `const onWatchStatusChange = buildHostView.onWatchStatusChange;` | No. A read of an own data property. |
| `let reportBuildStatistics = false;` | No. A local boolean initializer. |

The existing whole-host constructor creates its watch host, reads its own plain fields and returns a literal. It never invokes the supplied reporter. No intermediate statement can run the wrapper before the saved reporter and statistics flag are initialized. The callback's four captured bindings are declared before construction so Adamic can lower their reads. The original read, performance setup, flag initialization and builder creation still assign their values at the stock points. Calling the builder still occurs after the original read and flag initialization. The final build and watch siblings are outside this change.

- **Identity** The stored reporter is the exact function returned by the caller's watch-status factory. The wrapper invokes that function directly with the original four arguments and no receiver.
- **Timing of reads** The host update precedes the one saved-reporter read in both versions. The read precedes creation of the solution builder. The private holder is an own data property.
- **Thrown errors** Factory calls keep their order. A reporter error propagates from the same unbound call and prevents the following hook statistics work in both versions.
- **Key order** The same host constructor puts the wrapper in the existing watch-status slot. The window adds the same fields in the same order, and there is no delete or reinsertion of the slot.

Run `NODE_PATH="$PWD/stage3/api/node_modules" node stage3/adapt/99-zz-cli-hook-perform-build/test.cjs APPLIED_TREE`. It reads this adapter's before and after refs. The negative controls are unapplied patches against the adapter.

The trace tests transpile each snapshot's `performBuild` declaration and execute it with a stub host, builder and reporter. Test-only instrumentation observes each actual saved-reporter property read and returns the same function. It records the second read in the double-read plant even though that value goes unused. The call traces cover both statistics flag values, both watched diagnostic codes and a third code, plus a thrown reporter error.
