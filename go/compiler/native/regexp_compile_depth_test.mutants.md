# Mutants for #vt5112a

Each is a wrong version of the runtime regex compiler planted on top of the head, with the row it must turn red. Every
pass of the compiler keeps its depth in heap frames: the walks and the V8 check since wave 1, the parser's group and
class descents and the bytecode compiler since wave 2. So a pattern's nesting costs heap, not C stack, and each mutant
below restores one pass to a C frame per level, with every step's work unchanged, so its answers are the same and only
its stack shows it. `TestRegExpRuntimeCompilerStack` parses, checks and compiles each shape 10,000 levels deep on a
256 KiB thread, which no pass recursing once per level can fit, so a mutant is red there on either build where the
constructor's 8 MiB main thread might still hold it. `TestRegExpRuntimeCompilerDepth`'s wasm32 leg runs the constructor
on wasm32's 128 KiB stack, linked first by `WasiLinkFlags`, so a recursion past it traps out of bounds.

**M1, regex_v8_visit recursive again.** The check's walk calls itself once per disjunction, quantifier and group
(regexp_compile_v8.c), and the optional shape's 10,000 levels overflow the thread. Before wave 2, with the check alone on
the thread, J-v8banv2 saw it red on the optional and named rows of both builds, and green on class, which adds no
groups.

**M2, adamic_regex_compile_class recursive again.** The set compiler's class walk calls itself once per nested v-mode
class (regexp_compile_sets.c). The check compiles a class's expected set with it, so the class shape's 10,000 levels
overflow the thread.

**M3, regex_v8_class recursive again.** The check's walk of a v-mode class as V8 compiles it calls itself once per
nested class (regexp_compile_v8.c), and overflows the thread at the class shape's 10,000 levels.

**M4, the parser's group descent recursive again.** regex_parse_disjunction parses a group's body by calling itself, one
C frame per group, over the same helpers the stack's frames use (regexp_compile_parser.c). The optional shape's 10,000
groups overflow the thread before the check runs.

**M5, the parser's class descent recursive again.** regex_parse_class parses a nested v-mode class by calling itself, one
C frame per class, placing each operand as the stack's frames do (regexp_compile_parser.c). The class shape's 10,000
classes overflow the thread.

**M6, regex_compile_node recursive again.** The bytecode compiler as it was before wave 2: regex_compile_node and
regex_compile_disjunction call each other once per disjunction, group, lookaround and quantifier
(regexp_compile_bytecode.c). The patch is wave 1's file whole, since wave 2 changed nothing else in it. The optional
shape's 10,000 levels overflow the thread.

**M7, M6 on wasm32.** The same patch, red on wasm32's own stack: the optional shape through the constructor, linked as an
emitted program is, traps where the recursion runs past 128 KiB. Before wave 2 the recursions held only near 50 levels
there.

| Mutant                                            | Patch                                                                           | Red                                                 | Run                                                                                                                                                                                                                                                                                  |
| ------------------------------------------------- | ------------------------------------------------------------------------------- | --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| M1, regex_v8_visit recursive again                | `go/compiler/native/mutants/regexp-compile-depth/v8-visit-recursive.patch`      | `TestRegExpRuntimeCompilerStack/optional/sanitized` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^optional$/^sanitized$'`                 |
| M2, adamic_regex_compile_class recursive again    | `go/compiler/native/mutants/regexp-compile-depth/class-compile-recursive.patch` | `TestRegExpRuntimeCompilerStack/class/sanitized`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^class$/^sanitized$'`                    |
| M3, regex_v8_class recursive again                | `go/compiler/native/mutants/regexp-compile-depth/v8-class-recursive.patch`      | `TestRegExpRuntimeCompilerStack/class/sanitized`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^class$/^sanitized$'`                    |
| M4, the parser's group descent recursive again    | `go/compiler/native/mutants/regexp-compile-depth/parse-groups-recursive.patch`  | `TestRegExpRuntimeCompilerStack/optional/sanitized` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^optional$/^sanitized$'`                 |
| M5, the parser's class descent recursive again    | `go/compiler/native/mutants/regexp-compile-depth/parse-classes-recursive.patch` | `TestRegExpRuntimeCompilerStack/class/sanitized`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^class$/^sanitized$'`                    |
| M6, regex_compile_node recursive again            | `go/compiler/native/mutants/regexp-compile-depth/compile-node-recursive.patch`  | `TestRegExpRuntimeCompilerStack/optional/sanitized` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerStack$/^optional$/^sanitized$'`                 |
| M7, regex_compile_node recursive again, on wasm32 | `go/compiler/native/mutants/regexp-compile-depth/compile-node-recursive.patch`  | `TestRegExpRuntimeCompilerDepth/optional/wasm32`    | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/compiler/native; ADAMIC_TEST_WASI=1 go test ./go/compiler/native/ -count=1 -run '^TestRegExpRuntimeCompilerDepth$/^optional$/^wasm32$'` |

## What no mutant here plants

The parser's class_strings, find_name, references, name_pair and duplicates walks and the bytecode compiler's
regex_compile_captures run on the thread too, at the named and class shapes' 10,000 levels, so a recursive version of
any of them would overflow it as M1 to M6 do. They have no patch of their own here: their visit order and state are
pinned by the byte-identical rows, which hold their bytecode, SyntaxErrors and duplicate-name refusals to Go's.

regex_v8_word and regex_v8_unicode_class run on the heap stack too, but only on u-mode classes, which don't nest: a
u-mode class is one union of operands, so their depth is at most 2 and no depth can turn a mutant of them red.
