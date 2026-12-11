# Construct the CLI solution-builder post-emit hook

Family 11, #qztbxgg, Adamic's November 30 2026 ruling. This moves the hook
write at `executeCommandLine.ts:980:5` after lane a (974:5 beforehand)
into the two internal solution-builder twins. It has no prior hook.
The new closure calls `reportStatistics` before `cb`, in both branches.

The two-literal form keeps the original literal on the omitted-input
path. On the supplied-input path it constructs one fresh literal with
the original fields and the two ordered tail keys. The JSDoc value is
the enum member used by the CLI's private default. A conditional tail
spread fails Adamic's spread-position rule.

- **Identity** The builder receives the twin's own host object.
- **Timing of reads** The closure reads its branch's deferred `solutionPerformance` binding when called. Each branch computes and assigns it once, immediately after the original JSDoc write.
- **Thrown errors** The reporter factories, statistics setup and hook calls execute in their stock order. A thrown operation propagates at the same point.
- **Key order** The supplied-input literal ends with `jsDocParsingMode` and `afterProgramEmitAndDiagnostics`. The original CLI write updates the JSDoc value in place. The trace checks the stock order at builder handoff and the stock construction order when the argument is omitted.

After either twin returns, the caller only initializes the local
`buildHost` binding before writing `jsDocParsingMode`. Binding
initialization performs no property read, presence test or enumeration.
After the write, performance setup receives no host. The updater
wraps the program factory without invoking it. The watch path then
reads the original reporter from its separate holder and initializes
the statistics flag. The host reaches the builder only afterwards.
The proxy in the test records observations during the return-to-write
window and the hook arrow contains no `this`.

The four twins are internal and each has one CLI call in the pinned
input. These locations are in `executeCommandLine.ts` after lane a.

| Twin                                                      | Caller                                 | Input position |
| --------------------------------------------------------- | -------------------------------------- | -------------- |
| `createDefaultSolutionBuilderWithWatchHost`               | `performBuild`, watch                  | 863:9          |
| `createDefaultSolutionBuilderHost`                        | `performBuild`, non-watch              | 891:5          |
| `createDefaultWatchCompilerHostOfConfigFile`              | `createWatchOfConfigFile`              | 1026:5         |
| `createDefaultWatchCompilerHostOfFilesAndCompilerOptions` | `createWatchOfFilesAndCompilerOptions` | 1048:5         |

Run `NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-zz-cli-hook-solution-builder-host/test.cjs APPLIED_TREE`.
The test reads this adapter's before and after refs. The two wrong
patches are unapplied negative controls.
