package fuzz

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Shrink makes a failing program as small as it can while it still fails the same way (the same
// Key), by delta debugging: whole runs of statements removed, a compound statement replaced by what
// its blocks hold, and an expression replaced by a literal of its type or by one of its own children
// of the same type. It repeats until nothing more goes, or its budget of tries is spent.
//
// Every candidate is a whole program run three ways, so a candidate the checker refuses, or one
// that now fails some other way, is simply not kept. try runs one candidate at a time.
func Shrink(program *Program, key string, try func(*Program) Outcome) *Program {
	reduced := reduce(&programTree{program: program.Clone()}, func(candidate Reducible) bool {
		// A move refusal's comments alone would make any accepted empty program
		// look like the same compiler regression. Keep the actual task boundary.
		if program.RefusalFix != "" && !strings.Contains(candidate.Source(), "parallelMap(") {
			return false
		}
		tree, isProgramTree := candidate.(*programTree)
		if !isProgramTree {
			// Invariant: reduce hands keep only candidates of the tree it was given, and a programTree's are
			// programTrees.
			panic(fmt.Sprintf("shrinking a program reached a %T", candidate))
		}
		outcome := try(tree.program)
		return outcome.Verdict == Finding && outcome.Key == key
	}, 1, 3000)
	reducedTree, isProgramTree := reduced.(*programTree)
	if !isProgramTree {
		// Invariant: reduce gives back the tree it was given or one of its candidates, and a programTree's are
		// programTrees.
		panic(fmt.Sprintf("shrinking a program gave back a %T", reduced))
	}
	return reducedTree.program
}

// Reducible is a program the shrinker can make smaller: lists whose items can go, compounds that can
// be replaced by what one of their parts holds, and expressions that can be replaced by simpler ones.
// Each is named by its index, which holds only for the value it was asked of; a candidate is always a
// new value, never a change to this one, so several can be tried at once.
type Reducible interface {
	Source() string
	// Lists counts the lists of removable items, outermost first, so taking items from one list
	// leaves the lists before it, and its own index, where they were.
	Lists() int
	// Items counts a list's items.
	Items(list int) int
	// Without is a copy with a list's items from start up to end taken out.
	Without(list, start, end int) Reducible
	// Compounds counts the items that hold lists of their own.
	Compounds() int
	// Inlined is every copy with one compound replaced by what one of its parts holds.
	Inlined(compound int) []Reducible
	// Expressions counts the expressions, parents before children.
	Expressions() int
	// Simpler is every copy with one expression replaced by a simpler one of the same type.
	Simpler(expression int) []Reducible
}

// reduce makes start as small as it can while keep holds, trying up to workers candidates at once,
// until a whole round changes nothing or budget candidates have been tried. When several candidates
// at once are kept, the first in order wins, so the result is the same at any number of workers.
func reduce(start Reducible, keep func(Reducible) bool, workers int, budget int) Reducible {
	shrinker := &shrinker{
		current: start,
		keep:    keep,
		workers: max(workers, 1),
		budget:  budget,
		seen:    map[string]bool{start.Source(): true},
	}
	for shrinker.budget > 0 {
		before := shrinker.current.Source()
		for list := 0; list < shrinker.current.Lists(); list++ {
			shrinker.items(list)
		}
		shrinker.each(
			func() int { return shrinker.current.Compounds() },
			func(index int) []Reducible { return shrinker.current.Inlined(index) },
		)
		shrinker.each(
			func() int { return shrinker.current.Expressions() },
			func(index int) []Reducible { return shrinker.current.Simpler(index) },
		)
		if shrinker.current.Source() == before {
			break
		}
	}
	return shrinker.current
}

// compound is a statement that holds blocks, by where it is.
type compound struct {
	block     int
	statement int
}

func compoundsOf(program *Program) []compound {
	var found []compound
	for blockIndex, block := range blocksOf(program) {
		for statementIndex, statement := range block.Statements {
			for _, part := range statement.Parts {
				if part.Block != nil {
					found = append(found, compound{block: blockIndex, statement: statementIndex})
					break
				}
			}
		}
	}
	return found
}

// blocksOf is every block in the program, outermost first.
func blocksOf(program *Program) []*Block {
	blocks := []*Block{&program.Block}
	for index := 0; index < len(blocks); index++ {
		for _, statement := range blocks[index].Statements {
			for _, part := range statement.Parts {
				if part.Block != nil {
					blocks = append(blocks, part.Block)
				}
			}
		}
	}
	return blocks
}

// slotsOf is a pointer to every expression in the program, parents before children, so replacing a
// parent first spares trying each of its children.
func slotsOf(program *Program) []**Expression {
	var slots []**Expression
	var visit func(slot **Expression)
	visit = func(slot **Expression) {
		slots = append(slots, slot)
		for index := range (*slot).Parts {
			if (*slot).Parts[index].Expression != nil {
				visit(&(*slot).Parts[index].Expression)
			}
		}
	}
	for _, block := range blocksOf(program) {
		for _, statement := range block.Statements {
			for index := range statement.Parts {
				if statement.Parts[index].Expression != nil {
					visit(&statement.Parts[index].Expression)
				}
			}
		}
	}
	return slots
}

// simplest is the plainest literal of a type, or nil where there's none worth writing.
func simplest(valueType Type) *Expression {
	switch valueType {
	case Number:
		return text(Number, "0")
	case String:
		return text(String, "''")
	case Boolean:
		return text(Boolean, "true")
	case NumberArray:
		return text(NumberArray, "[0]")
	case StringArray:
		return text(StringArray, "['']")
	}
	return nil
}

// WriteFinding writes a shrunk finding as a program with a header that says where it came from and
// how to make it again.
func WriteFinding(path string, program *Program, seed uint64, without []string, with []string, key string) error {
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	command := fmt.Sprintf("go run ./go/command/adamic_fuzz -seed %d -count 1", seed)
	if program.Feature == "moves" {
		command += " -only-moves"
	}
	if len(without) > 0 {
		command += " -without " + strings.Join(without, ",")
	}
	if len(with) > 0 {
		command += " -with " + strings.Join(with, ",")
	}
	header := fmt.Sprintf(
		"// Found by adamic-fuzz from seed %d (%s), shrunk: %s.\n",
		seed,
		command,
		strings.ReplaceAll(key, "\n", " "),
	)
	return os.WriteFile(path, []byte(header+program.Source()), 0o644)
}
