package fresh

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/flow"
	"reflect"
	"sort"
	"strings"
)

const (
	Unknown Verdict = iota
	Proven
	Refused
)

type OwnershipEdge struct {
	From, To int
	Label    string
	Weak     bool
}
type OwnershipObject struct {
	Id, Region            int
	AllocationInstruction flow.InstructionId
	Allocation            *ir.Statement
	Unknown               bool
}
type OwnershipRoot struct {
	Name                      string
	Object                    int
	Weak, Borrowed, UsedAfter bool
	UseInstruction            flow.InstructionId
}

// Complete certifies all root, edge and dynamic region inventories. Type SCCs
// cannot supply region membership; incomplete inventories yield Unknown.
type OwnershipSnapshot struct {
	Objects  []OwnershipObject
	Edges    []OwnershipEdge
	Roots    []OwnershipRoot
	Complete bool
}
type OwnershipWitness struct {
	Root, Path                string
	Weak, Borrowed, UsedAfter bool
	UseInstruction            flow.InstructionId
}
type OwnershipAnswer struct {
	Verdict   Verdict
	Members   []int
	Witnesses []OwnershipWitness
	Evidence  []string
	Snapshot  OwnershipSnapshot
}

// QueryOwnership retains the finite may-reach graph and shortest deterministic
// witnesses. A second surviving owner refuses even without a continuation read.
func QueryOwnership(snapshot OwnershipSnapshot, owner string) OwnershipAnswer {
	out := OwnershipAnswer{Verdict: Proven, Snapshot: snapshot}
	unknown := func(why string) {
		if out.Verdict == Proven {
			out.Verdict = Unknown
		}
		out.Evidence = append(out.Evidence, why)
	}
	refuse := func(why string) { out.Verdict = Refused; out.Evidence = append(out.Evidence, why) }
	if len(snapshot.Objects)+len(snapshot.Edges)+len(snapshot.Roots) > 1000000 {
		unknown("ownership witness budget exhausted")
		return out
	}
	if !snapshot.Complete {
		unknown("incomplete root, edge or region inventory")
	}
	objects := map[int]OwnershipObject{}
	regions := map[int][]int{}
	forward := map[int][]OwnershipEdge{}
	for _, object := range snapshot.Objects {
		if _, ok := objects[object.Id]; ok {
			unknown("duplicate object identity")
		}
		objects[object.Id] = object
		if object.Region != 0 {
			regions[object.Region] = append(regions[object.Region], object.Id)
		}
	}
	for _, edge := range snapshot.Edges {
		forward[edge.From] = append(forward[edge.From], edge)
	}
	for id := range forward {
		sort.Slice(forward[id], func(left, right int) bool {
			first, second := forward[id][left], forward[id][right]
			if first.Label != second.Label {
				return first.Label < second.Label
			}
			if first.To != second.To {
				return first.To < second.To
			}
			return !first.Weak && second.Weak
		})
	}
	var selected *OwnershipRoot
	for index := range snapshot.Roots {
		if snapshot.Roots[index].Name == owner {
			if selected != nil {
				unknown("ambiguous candidate root")
			}
			selected = &snapshot.Roots[index]
		}
	}
	if selected == nil {
		unknown("candidate root missing")
		return out
	}
	members := map[int]bool{}
	expandedRegions := map[int]bool{}
	queue := []int{selected.Object}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if members[id] {
			continue
		}
		members[id] = true
		object, ok := objects[id]
		if !ok || object.Unknown {
			unknown(fmt.Sprintf("unresolved object %d", id))
		}
		for _, edge := range forward[id] {
			if !edge.Weak {
				queue = append(queue, edge.To)
			}
		}
		if object.Region != 0 && !expandedRegions[object.Region] {
			expandedRegions[object.Region] = true
			queue = append(queue, regions[object.Region]...)
		}
	}
	for id := range members {
		out.Members = append(out.Members, id)
	}
	sort.Ints(out.Members)

	// Index backwards once rather than walking the heap separately for every root.
	// Two states preserve strong ownership separately from weak observation.
	reverse := map[int][]OwnershipEdge{}
	for _, edge := range snapshot.Edges {
		reverse[edge.To] = append(reverse[edge.To], edge)
	}
	for id := range reverse {
		sort.Slice(reverse[id], func(left, right int) bool {
			first, second := reverse[id][left], reverse[id][right]
			if first.From != second.From {
				return first.From < second.From
			}
			if first.Label != second.Label {
				return first.Label < second.Label
			}
			return !first.Weak && second.Weak
		})
	}
	type stateKey struct {
		id   int
		weak bool
	}
	type predecessor struct {
		next     stateKey
		label    string
		distance int
	}
	paths := map[stateKey]predecessor{}
	pending := []stateKey{}
	for _, id := range out.Members {
		key := stateKey{id, false}
		paths[key] = predecessor{}
		pending = append(pending, key)
	}
	for len(pending) > 0 {
		at := pending[0]
		pending = pending[1:]
		for _, edge := range reverse[at.id] {
			key := stateKey{edge.From, at.weak || edge.Weak}
			if _, seen := paths[key]; seen {
				continue
			}
			paths[key] = predecessor{at, edge.Label, paths[at].distance + 1}
			pending = append(pending, key)
		}
	}
	// An opaque frontier reachable from any root independently prevents proof.
	unknownReach := map[int]bool{}
	unknownQueue := []int{}
	seedUnknown := func(id int) {
		object, ok := objects[id]
		if (!ok || object.Unknown) && !unknownReach[id] {
			unknownReach[id] = true
			unknownQueue = append(unknownQueue, id)
		}
	}
	for _, object := range snapshot.Objects {
		seedUnknown(object.Id)
	}
	for _, edge := range snapshot.Edges {
		seedUnknown(edge.From)
		seedUnknown(edge.To)
	}
	for _, root := range snapshot.Roots {
		seedUnknown(root.Object)
	}
	for len(unknownQueue) > 0 {
		id := unknownQueue[0]
		unknownQueue = unknownQueue[1:]
		for _, edge := range reverse[id] {
			if !unknownReach[edge.From] {
				unknownReach[edge.From] = true
				unknownQueue = append(unknownQueue, edge.From)
			}
		}
	}
	roots := append([]OwnershipRoot(nil), snapshot.Roots...)
	sort.Slice(roots, func(left, right int) bool { return roots[left].Name < roots[right].Name })
	for _, root := range roots {
		if unknownReach[root.Object] {
			unknown("unresolved frontier reachable from " + root.Name)
		}
		key := stateKey{root.Object, false}
		strong, strongFound := paths[key]
		weakKey := stateKey{root.Object, true}
		weak, weakFound := paths[weakKey]
		if !strongFound && !weakFound {
			continue
		}
		if weakFound && (!strongFound || weak.distance < strong.distance) {
			key = weakKey
		}
		observedWeak := root.Weak || key.weak
		var labels []string
		for paths[key].distance > 0 {
			link := paths[key]
			labels = append(labels, link.label)
			key = link.next
		}
		path := root.Name + strings.Join(labels, "")
		out.Witnesses = append(
			out.Witnesses,
			OwnershipWitness{root.Name, path, observedWeak, root.Borrowed, root.UsedAfter, root.UseInstruction},
		)
		switch {
		case observedWeak:
			refuse("weak observer via " + path)
		case root.Borrowed:
			refuse("borrowed owner via " + path)
		case root.Name != owner:
			refuse("second surviving owner via " + path)
		case root.UsedAfter:
			refuse("use after move via " + path)
		}
	}
	if out.Verdict == Proven {
		out.Evidence = append(
			out.Evidence,
			"complete private closure; one surviving strong owner; no weak observer or continuation use",
		)
	}
	return out
}

type TransferAnswer struct {
	Graph       *flow.Function
	Site        int
	At          *ir.Statement
	Function    int
	Instruction flow.InstructionId
	Owner       int
	Answer      OwnershipAnswer
}

func OwnershipTransfers(program *ir.Program) []TransferAnswer {
	if !hasMoved(reflect.ValueOf(program.Main)) {
		found := false
		for _, function := range program.Functions {
			if hasMoved(reflect.ValueOf(function.Body)) {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return QueryOwnershipTransfers(program)
}

// QueryOwnershipTransfers evaluates ownership at moved parallelMap boundaries.
// Callers that already recorded move demand during IR construction can use this
// entry directly, avoiding OwnershipTransfers' whole-IR discovery walk.
func QueryOwnershipTransfers(program *ir.Program) []TransferAnswer {
	return prepare(program, true).queries
}

// Demand preparation only for actual move boundaries; stage-1 ports without
// parallel transfers do not need a second whole-program interpretation.
func hasMoved(node reflect.Value) bool {
	switch node.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !node.IsNil() {
			return hasMoved(node.Elem())
		}
	case reflect.Struct:
		if move, ok := node.Interface().(ir.ParallelMap); ok && move.Moved {
			return true
		}
		for index := 0; index < node.NumField(); index++ {
			if hasMoved(node.Field(index)) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < node.Len(); index++ {
			if hasMoved(node.Index(index)) {
				return true
			}
		}
	}
	return false
}
