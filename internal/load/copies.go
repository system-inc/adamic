package load

// CopyRoot says that each file under Root is a copy of the file at the same path under Original, or, when Root names a
// file, that it is a copy of the file Original names.
type CopyRoot struct {
	Root, Original string
}

// CopiedFrom is how a test says, before the program is lowered, that the files under root are copies of the files at
// the same paths under original, or, when root names a file, that it is a copy of the file original names, which may
// sit at another path (#w3h2sx6, Adamic's ruling). A harness that builds a copy of a listed `.a` file, a
// mutant of a lint rule or a copy whose imports are respelled as absolute paths, has new bytes, and the grandfather
// list matches a file by its bytes. The lowering gives such a copy its original's exemption from the claim's first
// rule only when the original is on the list, the original's own text still matches its line, and every import the
// copy makes is one the original makes (lower's copyOfListed). It is for tests: no code outside a `_test.go` file
// calls it (internal/extensionclaimguard holds that), and it goes with the list, since a copy of a file that has left
// the list is judged as any `.a` is. It is never an environment read or a flag.
func (p *Program) CopiedFrom(root, original string) {
	p.copies = append(p.copies, CopyRoot{Root: root, Original: original})
}

// Copies are the directories CopiedFrom named, in the order it was given them.
func (p *Program) Copies() []CopyRoot {
	return p.copies
}
