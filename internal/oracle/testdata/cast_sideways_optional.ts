// A sideways checked view (#b5w3ycg N4 head A, #d0p628g), in the shape of tsc's createDiagnosticMessageChainFromDiagnostic:
// Related's messageText is wider than Chain's and it holds a file Chain lacks, so neither is the other's supertype. The
// view reads next by name: a Related with no next reads undefined, and one built through Linked, which declares next at
// exactly Chain[], hands its array back, pushed to and read again through the view, as Node does.
interface Chain { readonly messageText: string; readonly code: number; next?: Chain[] }
interface Related { readonly messageText: string | Chain; readonly code: number; readonly file: string | undefined }
interface Linked extends Related { next?: Chain[] }
function link(diagnostic: Related, more: Chain): string {
	const chain = diagnostic as Chain;
	if (chain.next === undefined) {
		return "none";
	}
	chain.next.push(more);
	const last = chain.next[chain.next.length - 1];
	return String(chain.next.length) + " " + (last === undefined ? "missing" : last.messageText);
}
const first: Chain = { messageText: "first", code: 1 };
const plain: Related = { messageText: "plain", code: 2, file: undefined };
const linked: Linked = { messageText: "linked", code: 3, file: undefined, next: [first] };
console.log(link(plain, first));
console.log(link(linked, { messageText: "second", code: 4 }));
console.log(link(linked, { messageText: "third", code: 5 }));
