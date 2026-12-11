# Mutants for #vt5112a's wave 1

Each is a wrong version of the runtime regex compiler planted on top of the head, with the row it must turn red. Wave 1
moves the compiler's walks and its V8 check onto heap stacks, so a pattern's nesting costs heap, not C stack. Until wave
2, the parser's descent and the bytecode compiler still recurse once per level, so the constructor witness
(`TestRegExpRuntimeCompilerDepth`) can only reach the depth they hold, where a recursive walk would fit too. The V8 check
is the one pass a program can run alone: `TestRegExpRuntimeV8CheckStack` parses and compiles on the main thread and runs
the check on a 256 KiB thread, which a check recursing once per level can't fit at the held depth. Each mutant below
restores one walk the check runs to its recursion before wave 1, with every leaf's work unchanged, so its answers are the
same and only its stack shows it.

**M1, regex_v8_visit recursive again.** The check's walk calls itself once per disjunction, quantifier and group
(regexp_compile_v8.c). At the optional shape's 2,500 sanitized levels the 256 KiB thread overflows. At the held depths
before these, J-v8banv2 saw it red on the optional and named rows of both builds, and green on class, which adds no
groups.

**M2, adamic_regex_compile_class recursive again.** The set compiler's class walk calls itself once per nested v-mode
class (regexp_compile_sets.c). The check compiles a class's expected set with it, so the class shape's 10,000 levels
overflow the thread.

**M3, regex_v8_class recursive again.** The check's walk of a v-mode class as V8 compiles it calls itself once per
nested class (regexp_compile_v8.c), and overflows the thread at the class shape's 10,000 levels.

| Mutant                                         | Patch                                                                           | Red                                                | Run                                                                                                                                                                                                                                                                 |
| ---------------------------------------------- | ------------------------------------------------------------------------------- | -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| M1, regex_v8_visit recursive again             | `go/compiler/native/mutants/regexp-compile-depth/v8-visit-recursive.patch`      | `TestRegExpRuntimeV8CheckStack/optional/sanitized` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeV8CheckStack$/^optional$/^sanitized$'` |
| M2, adamic_regex_compile_class recursive again | `go/compiler/native/mutants/regexp-compile-depth/class-compile-recursive.patch` | `TestRegExpRuntimeV8CheckStack/class/sanitized`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeV8CheckStack$/^class$/^sanitized$'`    |
| M3, regex_v8_class recursive again             | `go/compiler/native/mutants/regexp-compile-depth/v8-class-recursive.patch`      | `TestRegExpRuntimeV8CheckStack/class/sanitized`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeV8CheckStack$/^class$/^sanitized$'`    |

## What no mutant here can show

The walks that run on the main thread, inside passes wave 2 leaves recursive, can't be told iterative from recursive at
today's depths: wherever the parser's descent and the bytecode compiler fit, a recursive walk fits too. They are the
parser's class_strings, find_name, references, name_pair and duplicates, and the bytecode compiler's
regex_compile_captures. Their visit order and state are pinned by the byte-identical rows, which hold their bytecode,
SyntaxErrors and duplicate-name refusals to Go's, and their constant stack waits on wave 2's 10,000-deep rows.

regex_v8_word and regex_v8_unicode_class run on the heap stack too, but only on u-mode classes, which don't nest: a
u-mode class is one union of operands, so their depth is at most 2 and no depth can turn a mutant of them red.
