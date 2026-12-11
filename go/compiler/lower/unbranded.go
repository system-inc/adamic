package lower

// A phantom brand has no run-time content, so a value of a phantom extension (phantomExtension: tsc's
// `interface SortedArray<T> extends Array<T> { " __sortedArrayBrand": undefined; }`) is held as its base
// (#gb0fqaa). Lowering asks whether a type is an array, and what its elements are, through isArrayType
// and elementTypeOfArray, which see a phantom extension as its base; nothing in lowering asks the checker
// directly (TestArrayQuestionsGoThroughUnbranded). The checker's own rules keep seeing the brand: a cast
// is judged on it (castProof, brandMintOf), and so is every observation of a brand member's presence,
// which is refused before any of this runs (lowering_phantom_array_presence.go, Adamic.md#casts.array-brand-presence).
