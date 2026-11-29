# Mutants of the uniform read's shape guard (#8nj5pn4, Emit's head)

The mutant replaces exactly one line, checked to match once, runs `go test -run '^TestNarrowedArmReadStopsOrAgrees$'
./internal/oracle/`, and is put back from a copy of the head file, checked byte for byte.

| Mutant | Line replaced | Result |
|---|---|---|
| M1 | `readFieldSlot` (internal/native/emit_objects.go): `return e.uniformFieldGuard(object, name, slot, ...)` made `return slot`, so the uniform read is bare | Survives every row since road 1 (4ae0bcb3), measured at main bb92848e (J-9fstwg8): all seven pins green under it, as at head. Each narrowed arm is now read through a checked view of its declared type (narrowedArmView), whose read is `adamic_object_view` and never the uniform road, so the view stops each lie before the guard is reached. The mutant that holds the view is narrowed_arm_property.mutants.md's mutant 6 (the view not registered), which turns every row here red. |

So the guard is a backstop no pin here reaches: the uniform read with a slot that a shape other than the narrowed
arm's can hold. Before road 1, M1 was red on out_of_bounds.ts (ASan's heap-buffer-overflow past B's allocation) and
printed 1 for string_tags.ts, string_tags_handed_on.ts and enum_tags.ts where Node prints NaN. Whether any read
still needs the guard, or whether it can narrow or go, is #eaxcctj's to measure.
