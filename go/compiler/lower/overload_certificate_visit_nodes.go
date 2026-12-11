package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// The guarded-array certificate (Lower's design (b) on #ytagqs5, with Language's two musts and Adamic's
// rulings there): an overload promising a NodeArray of its predicate's type, from an implementation typed
// NodeArray<Node>, served per call because the body checks every element of what it returns with the
// overload's own predicate in the statement right before the return. tsc's visitNodes overload 1 is the
// shape, its body as 99-apple-visit-nodes-guard adapts it (adamic/language/adapt):
//
//	function visitNodes<TIn extends Node, TInArray extends NodeArray<TIn> | undefined, TOut extends Node>(
//	    nodes: TInArray,
//	    visitor: Visitor | undefined,
//	    test: (node: Node) => node is TOut,
//	    start?: number,
//	    count?: number,
//	): NodeArray<TOut> | (TInArray & undefined);
//	function visitNodes(
//	    nodes: NodeArray<Node> | undefined,
//	    visitor: Visitor | undefined,
//	    test?: (node: Node) => boolean,
//	    start?: number,
//	    count?: number,
//	): NodeArray<Node> | undefined {
//	    if (nodes === undefined) {
//	        return nodes;
//	    }
//	    ...
//	        const updatedArray = factory.createNodeArray(updated, hasTrailingComma);
//	        setTextRangePosEnd(updatedArray, pos, end);
//	        if (test !== undefined) {
//	            for (const testedNode of updatedArray) {
//	                if (!test(testedNode)) Debug.fail("False expression: ...");
//	            }
//	        }
//	        return updatedArray;
//	    ...
//	    if (test !== undefined) {
//	        for (const testedNode of nodes) {
//	            if (!test(testedNode)) Debug.fail("False expression: ...");
//	        }
//	    }
//	    return nodes;
//	}
//
// Every return is one of two arms (overloadGuardedArrayProof):
//
//  1. the array parameter itself, narrowed to undefined by the checker, as the first statement of the
//     branch `P === undefined` takes, which is the promise's `P & undefined` and nothing else (Lower's
//     condition 6);
//  2. R, a const or a parameter nothing writes, right after a for-of over R whose one statement is
//     `if (!test(x)) F(...)`, F a namespace member that never returns, so R reaches the return only when
//     the overload's own predicate said yes to each of its elements (condition 3).
//
// Each yes is the claim of the value the caller passed as the test, which predicateArguments makes prove
// itself or check itself: a named predicate proven by its body, a checked one's forwarder, or a predicate
// parameter forwarded as #jqf1drp's checked closure, so a lie stops at its own check (condition 2). That
// reading takes the test as exactly what the caller passed and present, so like the node-test proof
// (lowering_overload_parse_tree_node.go) the certificate is judged per call, at a direct entry only.
//
// A call is served by its reads (road B of #y533kt6, overload_certificate_visit_nodes_reads.go): its claim
// has a membership-only contract, and every read that uses an element as TOut, or as anything narrower than
// Node, checks that type's membership where it hands the element out, never calling test. So nothing need
// hold between a check and a read: a write through any view of the array or of an element, after its check
// or during a later one, is seen at the next keyed read. The program-wide conditions that held the checks'
// yes until the return are retired with it (Adamic's ruling on #y533kt6): no writable view of a NodeArray
// (condition 1), #3cee4gb's delayed-mutator refusal as this certificate's support (condition 7), and the
// claim's fields readonly in every view (condition 8). A claim the certificate names whose contract isn't
// membership-only, of which tsc holds none (the `MEMB` census on #y533kt6), stops at its call. What stays is
// that no getter of a field the membership reads is in the program (condition 4), since the read's check
// reads that field, and storage: the implementation's NodeArray<Node> is held as the call's NodeArray<TOut>
// is, read through nodeArrayLayoutOf (overloadCertificateSameHeld, condition 5). Any other entry is NotYet at
// certificate A's gate (overloadCertificateCall), which this certificate shares.

// overloadGuardedArrayWords opens every stop this certificate says at a call.
const overloadGuardedArrayWords = "a call to an overload whose NodeArray result is certified by its own element checks, "

// overloadGuardedArray is what the certificate reads from an overload: its predicate parameter, as
// predicateOverloadCallback names one, and the NodeArray member of the result it promises.
type overloadGuardedArray struct {
	test  predicateOverloadCallback
	array *checker.Type
}

// overloadGuardedOnly is statement itself, or the one statement of a block, or nil for a block of any other
// count.
func overloadGuardedOnly(statement *ast.Node) *ast.Node {
	if statement == nil || statement.Kind != ast.KindBlock {
		return statement
	}
	if statements := statement.AsBlock().Statements.Nodes; len(statements) == 1 {
		return statements[0]
	}
	return nil
}

// overloadGuardedViews is what the certificate reads of the whole program, once: the first getter of each
// name, "" for one whose name isn't known (condition 4).
type overloadGuardedViews struct {
	getters map[string]*ast.Node
}
