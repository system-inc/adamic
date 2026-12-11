package lower

import "github.com/microsoft/TypeScript/tsc/shim/checker"

// A brand mint is a cast whose target differs from its source only by phantom brand members: tsc's
// `[] as SortedArray<T>`, an empty array claimed sorted. A phantom member has no run-time content,
// so the cast is an erased no-op in .ts (Adamic.md#casts.phantom-string-brands), and each one gets its own line in the
// checked report, since the claim it makes (sorted, a path, an escaped name) is one no check can
// hold. It's refused in .a for now (Compiler and Adamic, Nov 5, #yth65gz): .a mints come back to
// Adamic as their own question.
//
// "Only by phantom members" is judged by Adamic's relation, never tsc's. The target is an interface
// that extends exactly one base and declares nothing of its own but members phantomBrandMember calls
// phantom, and the source must relate to that base, instantiated as the target is, as an upcast
// would, by castAssignableAt, which judges a fresh literal as freshOrWidened does. So `readonly T[]`
// as a mutable SortedArray<T> is refused (the base is T[], which the source doesn't relate to), and
// so is an Animal[] as SortedArray<Dog>. A fresh `[]` relates to any element type, and a mutable T[] relates
// to a mutable base, because the brand carries no layout. Array brands are phantom only while every
// observation of a member's presence is refused (Adamic.md#casts.array-brand-presence), which
// lowering_phantom_array_presence.go does, so a minted value is held as its base (unbranded.go).
type brandMint struct {
	base    *checker.Type
	members []string
}
