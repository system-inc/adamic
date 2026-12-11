package ir

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// RestArguments names a collected tail separately from fixed parameter slots.
// A fixed-arity function and a rest function can inhabit the same function type.
type RestArguments struct {
	Start   int
	Element Type
}

func FunctionRestArguments(function Function) RestArguments {
	start := len(function.Parameters) - 1
	if function.Receiver {
		start--
	}
	return RestArguments{Start: start, Element: function.RestElement}
}

// PrepareArgumentSlots assigns stable offsets. Merely preparing a layout emits
// no instructions; the caller selects only its function type's needed slots.
func (program *Program) PrepareArgumentSlots() {
	fixed := 0
	for _, function := range program.Functions {
		positional := len(function.Parameters)
		if function.RestElement != 0 {
			positional--
		}
		if function.Receiver {
			positional--
		}
		fixed = max(fixed, positional)
	}
	program.RestArgumentSlots = map[RestArguments]int{}
	for _, function := range program.Functions {
		if function.RestElement != 0 {
			key := FunctionRestArguments(function)
			if _, exists := program.RestArgumentSlots[key]; !exists {
				program.RestArgumentSlots[key] = fixed + len(program.RestArgumentSlots)
			}
		}
	}
	program.FixedArgumentSlots = fixed
}

type ArgumentLayout struct {
	Fixed []Type
	Rest  []RestArguments
	Count bool
}

// ClosureArgumentLayout pads optional slots and collects rest tails at the
// caller. A hidden count is selected only by an actual reader candidate.
func (program *Program) ClosureArgumentLayout(call CallClosure) ArgumentLayout {
	targets, _ := program.closureLayoutTargets(call)
	layout := program.closureArgumentSlots(call, targets)
	for _, target := range targets {
		layout.Count = layout.Count || program.PackedCountNeeded(target)
	}
	return layout
}

// ClosureArgumentSlots is ClosureArgumentLayout's fixed slots and rest tails without its count, read
// from the same target set, and whether that set is every function because the call's targets aren't
// bounded. It derives no program-wide facts (argumentFactsOf), so lowering can ask it before the
// program is finished: checkClosureSpreadLayouts judges a spread's pack against it (#wzr4atz).
func (program *Program) ClosureArgumentSlots(call CallClosure) (ArgumentLayout, bool) {
	targets, unknown := program.closureLayoutTargets(call)
	return program.closureArgumentSlots(call, targets), unknown
}

// closureLayoutTargets is the functions a closure call's layout packs for: a direct call's one, its
// function type's targets (FunctionTypeTargets), or what ClosureTargets bounds, every function when
// that's Unknown, which the second answer says.
func (program *Program) closureLayoutTargets(call CallClosure) ([]int, bool) {
	if call.Direct > 0 {
		return []int{call.Direct - 1}, false
	}
	if targets, resolved := program.FunctionTypeTargets[call.FunctionType]; resolved {
		return targets, false
	}
	bounded := program.ClosureTargets(call)
	targets := bounded.Functions
	if bounded.Unknown {
		for index := range program.Functions {
			targets = append(targets, index)
		}
	}
	return targets, bounded.Unknown
}

// closureArgumentSlots is the fixed slots and rest tails targets read, as ClosureArgumentLayout lays them.
func (program *Program) closureArgumentSlots(call CallClosure, targets []int) ArgumentLayout {
	layout := ArgumentLayout{}
	for _, target := range targets {
		function := program.Functions[target]
		// Ordinary named functions bind their direct arguments elsewhere. Their
		// value adapters, when the program makes one, are separate closure records.
		if !function.Closure && !function.Receiver {
			continue
		}
		if !function.Closure && function.Receiver {
			property, _, method := MethodCallee(call.Closure)
			if !method || property.Name != function.MethodName {
				continue
			}
		}
		parameters := function.Parameters
		if function.Receiver {
			parameters = parameters[1:]
		}
		if function.RestElement != 0 {
			key := FunctionRestArguments(function)
			found := false
			for _, rest := range layout.Rest {
				found = found || rest == key
			}
			if !found {
				layout.Rest = append(layout.Rest, key)
			}
			parameters = parameters[:len(parameters)-1]
		}
		for index, parameter := range parameters {
			of := program.Locals[parameter].Type
			if index == len(layout.Fixed) {
				layout.Fixed = append(layout.Fixed, of)
			} else if of.IsMaybe() {
				layout.Fixed[index] = of
			}
		}
	}
	return layout
}

// argumentFacts is what PackedCountNeeded and ClosureConventionNeeded derive from the whole program,
// computed once: the emitter asks for every function, and for every closure call, so deriving it per
// question walked every function-type target set each time (quadratic in a program the size of a port).
// It's keyed to the sizes of what it reads, so a program that changes after the first question gets
// fresh facts rather than stale ones.
type argumentFacts struct {
	functions, sets int
	packed          []bool
	convention      bool
}

func (program *Program) argumentFactsOf() *argumentFacts {
	if facts := program.argumentFacts; facts != nil &&
		facts.functions == len(program.Functions) &&
		facts.sets == len(program.FunctionTypeTargets) {
		return facts
	}
	facts, _ := program.deriveArgumentFacts()
	program.argumentFacts = facts
	return facts
}

// deriveArgumentFacts is argumentFactsOf's derivation, and how many peer visits it made, which the visit
// count's test reads. Each distinct target set is read once: a program holds one set under many function
// types (every type whose call sites see the same declarations), and asking each member of each copy about
// every other member made m copies of a set of k cost m·k² (#67w3g0x: 83 to 97% of C emission on a program
// shaped like tsc's imports, growing about cubically). Once per set, every member reads its peers' absent
// representations from one table of them (packedPeers), so a set costs its members' parameters.
func (program *Program) deriveArgumentFacts() (*argumentFacts, int) {
	facts := &argumentFacts{
		functions: len(program.Functions),
		sets:      len(program.FunctionTypeTargets),
		packed:    make([]bool, len(program.Functions)),
	}
	for index, function := range program.Functions {
		facts.packed[index] = function.ReadsArguments ||
			function.RestElement != 0 && (function.Closure || function.Receiver)
	}
	visits := 0
	read := map[string]bool{}
	var words []uint64
	var key []byte
	for _, targets := range program.FunctionTypeTargets {
		words, key = targetSetKey(targets, words, key)
		if read[string(key)] {
			continue
		}
		read[string(key)] = true
		visits += program.packedPeers(setMembers(words), facts.packed)
	}
	for _, packed := range facts.packed {
		facts.convention = facts.convention || packed
	}
	return facts, visits
}

// PackedCountNeeded is a callee observation, not a property of all function values.
func (program *Program) PackedCountNeeded(function int) bool {
	return program.argumentFactsOf().packed[function]
}

// targetSetKey writes a target set's functions into words as a bitset, one bit per function index, and into key as
// the bitset's bytes. Two sets of the same functions give one key in any order and with any repeats, so a set held
// under many function types costs one pass over each copy, never a copy sorted or formatted for its key (#bqwjdep:
// at a tsc-shaped program of 22,861 lines, 3,178 lists of about 2,350 members held 5 distinct sets). words and key
// are reused from the last call.
func targetSetKey(targets []int, words []uint64, key []byte) ([]uint64, []byte) {
	highest := -1
	for _, target := range targets {
		highest = max(highest, target)
	}
	count := highest/64 + 1
	set := slices.Grow(words[:0], count)[:count]
	clear(set)
	for _, target := range targets {
		set[target/64] |= uint64(1) << (target % 64)
	}
	encoded := key[:0]
	for _, word := range set {
		encoded = binary.LittleEndian.AppendUint64(encoded, word)
	}
	return set, encoded
}

// setMembers is a bitset's functions, each once and in order, so two sets of the same functions are read as one.
func setMembers(words []uint64) []int {
	var members []int
	for index, word := range words {
		for word != 0 {
			members = append(members, index*64+bits.TrailingZeros64(word))
			word &= word - 1
		}
	}
	return members
}

// absentMasks are, for each parameter index, the absent representations (absentRepresentation, one bit
// each) the peers of one class hold at that index.
type absentMasks []uint8

// packedPeers marks in packed each member of one target set that a peer makes need the count, and returns
// how many member visits it made. A zero-argument view can reach optional parameters held differently: one
// padding word cannot be absent in both representations, so those callees distinguish presence with the
// count instead of interpreting that word.
//
// A member is compared with the set's peers of its class: a closure with every closure of the set, any
// other function with the set's methods (receivers that aren't closures) of its own name. At each of its
// parameter indexes that is neither its own rest slot nor a peer's, a member whose parameter may be missing
// (a Maybe pair or a reference) needs the count when a peer holds absence another way there. So the peers'
// representations at each index are gathered once into a class's absentMasks, and each member reads them:
// the answer a walk of every pair of members gives, in a pass over the members twice.
//
// Mutates: packed the facts' table being derived, shared by every set, so a member one set marks is skipped by the
// next rather than compared again.
func (program *Program) packedPeers(members []int, packed []bool) int {
	visits := 0
	var closures absentMasks
	methods := map[string]absentMasks{}
	for _, target := range members {
		visits++
		peer := program.Functions[target]
		if !peer.Closure && !peer.Receiver {
			continue
		}
		masks := methods[peer.MethodName]
		if peer.Closure {
			masks = closures
		}
		compared := peer.Parameters
		if peer.Receiver {
			compared = compared[1:]
		}
		for index, parameter := range compared {
			if peer.RestElement != 0 && index == len(compared)-1 {
				continue
			}
			for len(masks) <= index {
				masks = append(masks, 0)
			}
			masks[index] |= 1 << absentRepresentation(program.Locals[parameter].Type)
		}
		if peer.Closure {
			closures = masks
		} else {
			methods[peer.MethodName] = masks
		}
	}
	for _, target := range members {
		visits++
		if packed[target] {
			continue
		}
		function := program.Functions[target]
		masks := methods[function.MethodName]
		if function.Closure {
			masks = closures
		}
		parameters := function.Parameters
		if function.Receiver {
			parameters = parameters[1:]
		}
		for index, parameter := range parameters {
			if index >= len(masks) {
				break
			}
			if function.RestElement != 0 && index == len(parameters)-1 {
				continue
			}
			of := program.Locals[parameter].Type
			if (of.IsMaybe() || of.IsReference()) && masks[index]&^(1<<absentRepresentation(of)) != 0 {
				packed[target] = true
				break
			}
		}
	}
	return visits
}

// absentRepresentation is how a parameter of the type holds absence: 0 for a reference's null, 1 for a
// MaybeNumber's pair, 2 for a MaybeBoolean's. packedPeers keeps one bit of a uint8 for each, so an answer past 7
// would fall off its mask: widen absentMasks before adding one.
func absentRepresentation(of Type) int {
	if of == MaybeNumber {
		return 1
	}
	if of == MaybeBoolean {
		return 2
	}
	return 0
}

func (program *Program) ClosureConventionNeeded() bool {
	return program.argumentFactsOf().convention
}

func (program *Program) PackedCountNeededFromCall(call CallClosure) bool {
	return program.ClosureArgumentLayout(call).Count
}

func (program *Program) CanonicalClosuresNeeded() bool {
	for _, function := range program.Functions {
		if function.FrameIdentity != 0 || function.NestedFrame {
			return true
		}
	}
	return false
}

func (program *Program) ClosureReceiversNeeded() bool {
	for _, function := range program.Functions {
		if function.Closure && function.Receiver {
			return true
		}
	}
	return false
}
