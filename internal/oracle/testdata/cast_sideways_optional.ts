// A sideways checked view (#b5w3ycg N4 head A, #d0p628g), in the shape of tsc's createDiagnosticMessageChainFromDiagnostic:
// Related's messageText is wider than Chain's and it holds a file Chain lacks, so neither is the other's supertype. The
// view reads next by name: a Related with no next reads undefined, and one built through Linked, which declares next at
// exactly Leaf[], hands its array back, pushed to and read again through the view, as Node does. next holds Leaf, not
// Chain, so no type here reaches itself and the program isn't a graph program: tsc's own Chain[] is a view the cycle
// finder doesn't relate yet (viewPairGuard, TestSidewaysViewRecursiveChainWaitsOnTheCycleFinder).
interface Leaf { readonly text: string }
interface Chain { readonly messageText: string; readonly code: number; next?: Leaf[] }
interface Related { readonly messageText: string | Chain; readonly code: number; readonly file: string | undefined }
interface Linked extends Related { next?: Leaf[] }
function link(diagnostic: Related, more: Leaf): string {
	const chain = diagnostic as Chain;
	if (chain.next === undefined) {
		return "none";
	}
	chain.next.push(more);
	const last = chain.next[chain.next.length - 1];
	return String(chain.next.length) + " " + (last === undefined ? "missing" : last.text);
}
const first: Leaf = { text: "first" };
const plain: Related = { messageText: "plain", code: 2, file: undefined };
const linked: Linked = { messageText: "linked", code: 3, file: undefined, next: [first] };
console.log(link(plain, first));
console.log(link(linked, { text: "second" }));
console.log(link(linked, { text: "third" }));
