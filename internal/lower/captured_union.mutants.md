# Mutants for a captured Union local held in a cell (#n7sx9gz)

Each is one edit, run on a house box, then put back.

| Mutant                                     | Edit                                                                                                                                                                                                                                                                                                                             | Red                                                                                                                                                                                                                                                                     |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The guard restored                         | locals.go, `localOf`: `declared.Captured && !boxedSlot(declared.Type) && lowering.unlowerable == nil` made main's `declared.Captured && slotless(declared.Type) && !(declared.Placeholder != "" && declared.Type == ir.Union) && lowering.unlowerable == nil`, so only a placeholder Union is admitted                           | every pin, both dialects, stops with main's words (54397e8f's proof)                                                                                                                                                                                                    |
| The cell held as a plain reference         | locals.go, `localOf`: directly above the guard, a captured Union that isn't a placeholder is retyped Object (the block below), so the cell and every read after the capture take it for an object                                                                                                                                | every pin stops at its first `=== "stopping"`, a BinaryExpression with a value and a string (54397e8f's proof)                                                                                                                                                          |
| The overwritten value kept                 | native/emit_locals.go, `store`: a plain cell's old reference outside an async frame is no longer released, `nativeEmitter.line("adamic_release(%s);", old)` inside `} else {` made `nativeEmitter.line("(void)%s;", old)`, so an overwritten member leaks (Memory's mutant: the counted build reds it, where ASan alone may not) | by_value, released and alternating leak, on the sanitized leak check and the counted build alike (54397e8f's proof). class, object, graph, cycle and nested hold graph cells, whose store drops the old value through `dropIn` instead, so this edit doesn't reach them |
| The overwritten value kept in a graph cell | native/emit_locals.go, `store`: a graph cell's old reference is no longer dropped, `nativeEmitter.dropIn(nativeEmitter.cellReference(local), old)` made `nativeEmitter.line("(void)%s;", old)`                                                                                                                                   | class, object, nested and graph leak, on the sanitized leak check and the counted build alike (9d31ad14's proof). cycle stays balanced under it                                                                                                                         |

The plain reference, inserted directly above the line `		if declared := lowering.result.Locals[local]; declared.Captured && !boxedSlot(declared.Type) && lowering.unlowerable == nil {`:

```go
		if declared := lowering.result.Locals[local]; declared.Captured && declared.Type == ir.Union && declared.Placeholder == "" {
			lowering.result.Locals[local].Type = ir.Object
		}
```

The overwritten value kept, the three lines in `store` that are unique in the file:

```go
		} else {
			nativeEmitter.line("adamic_release(%s);", old)
		}
```

made

```go
		} else {
			nativeEmitter.line("(void)%s;", old)
		}
```
