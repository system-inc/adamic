# Mutants for loop_body_scope (#9grybqc)

Each is one exact edit, run by hand with `go test ./go/tests/oracle -run TestLoopBodyScope -count=1` under `ADAMIC_GATE_UNCACHED=1`, then reverted. What each should make the test say is by reading the emitter; the run is what proves it.

## 1. The loop scope dropped

In `go/compiler/native/emitter_ownership.go`, `iteration` emits the body one level in and nothing else, so what the body owns joins the statement's list again:

```
-func (nativeEmitter *emitter) iteration(body func(leave func())) {
+func (nativeEmitter *emitter) iteration(body func(leave func())) {
+	nativeEmitter.indent++
+	body(func() {})
+	nativeEmitter.indent--
+	return
```

Expected: every program fails to build. The pack is declared inside the loop's block and released with the statement's temporaries past its closing brace, so clang refuses the C with "use of undeclared identifier", the q1 failure. This is a hard error, not a warning `-Werror` raises.

### 1b. The scope kept, its end-of-iteration release dropped

In `go/compiler/native/emitter_ownership.go`, `iteration`:

```
 	body(leave)
-	leave()
+	_ = leave
```

Expected: the C builds and the output agrees, and the leak check reports every iteration's rest array, and what it retained, on every program.

### 1c. No release before a break

In `go/compiler/native/emitter_arrays.go`, `arrayVisit`, the default case (some, every, findIndex):

```
 			nativeEmitter.line("\t%s = %s;", result, value)
 			nativeEmitter.indent++
-			leave()
+			_ = leave
 			nativeEmitter.line("break;")
```

Expected: search.a alone leaks, the pack of the iteration that settles `some`, `every` and `findIndex` early.

### 1d. No release before find's break

In `go/compiler/native/emitter_arrays.go`, `arrayVisit`, find's case, the `leave()` after its result is written:

```
 			nativeEmitter.indent++
-			leave()
+			_ = leave
 			nativeEmitter.line("break;")
```

Expected: search.a alone leaks.

Run: 1c and 1d each red through Loom's door, J-z0g4wq2 at d7722bee on azure-f109-20, TestLoopBodyScope/search alone with one LeakSanitizer report each. 1, 1b and 2 were red on all nine programs, J-pmpx9jt at d7722bee on azure-f109-19.

## 2. copyRest retains every slot

In `go/compiler/native/emitter_arguments_length.go`, `restHoldsAlike`:

```
-	return element.IsReference() && slot.IsReference() || element == slot
+	return true
```

Before the edit, a slot the rest's element can't hold (q1's index, a number, in collect's rest of strings) is pushed as undefined, not as its number. That is a value Node would print differently, and it's safe only because no function that reads the rest runs with that pack. In q1 the closure map calls is the arrow written in place, `(item) => item`, which reads its one fixed slot. collect is in the call's layout only because its type is assignable to the callback's, and it can't reach the callback slot: a rest function seen through a type that hides its rest is NotYet (restHiddenByView, rest_fixed_view's r3 and r19), and where a type shows the rest, strictFunctionTypes holds each argument to its element. Lowering holds any type that admits a number or a boolean as a union (unknown, object and `{}` among them), and a union's rest boxes the number. So undefined goes only into a rest whose element doesn't admit the slot, or in place of a slot that is undefined itself. The comment at restSlot's last push says the same.

Every pack then goes through copyRest's loop, which retains each slot's word as a reference: the code before #9grybqc. Expected: the index slot's number is retained as a pointer, 1.0's bits at index 1 (a Map's value, 7.0, at its first entry in map_for_each.a), so the sanitized run stops with ASan's SEGV on an unknown address (or UBSan's report first), and the run disagrees with Node on its exit code. Index 0 reads as the null pointer, which retain passes over, so each program iterates at least twice.

## 3. The iteration dropped in reuse's map in place alone: a survivor, and why

In `go/compiler/native/reuse.go`, `mapped`, the body is emitted one level in with no scope of its own, and every other site keeps its iteration:

```
-	nativeEmitter.iteration(func(func()) {
+	func(body func(func())) { nativeEmitter.indent++; body(func() {}); nativeEmitter.indent-- }(func(func()) {
```

It survives: mapped.a stays green, in two shapes (J-ckhmmrc at fa0dfa23, the callback `(word: string, index: number) => ...`; J-gxvxzke at 691f8a9c, reuse_arrays.a's own `(word) => ...`). The emitted C says why (J-vm1454c, J-gxvxzke's probe). Where the callback's type admits a rest function, so that the map packs a rest, the reuse plan doesn't take the map over: shouted's `words` is held as an array of unions, and the C has no unique test, only the ordinary map with its pack made and released inside the loop by iteration. So no program today reaches `mapped` with a pack, and this mutant has nothing to turn red. mapped's iteration is kept so every loop the emitter writes around a callback call has its body scoped alike, and a later plan that takes such a map over finds it there. mapped.a pins the ordinary map beside a take-over's shape, and its pack is checked like the others'.
