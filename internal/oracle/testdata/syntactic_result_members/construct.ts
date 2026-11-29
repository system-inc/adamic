interface TypeNode {
    kind: number;
}

type SyntacticResult =
    | { type: TypeNode; reportFallback: true; }
    | { type: undefined; reportFallback: true; }
    | { type: undefined; reportFallback: false; };
function syntacticResult(type: TypeNode | undefined): SyntacticResult;
function syntacticResult(type: undefined, reportFallback: boolean): SyntacticResult;
function syntacticResult(type: TypeNode | undefined, reportFallback: boolean = true): SyntacticResult {
    if (type !== undefined) {
        return { type, reportFallback: true };
    }
    if (reportFallback) {
        return { type: undefined, reportFallback: true };
    }
    return { type: undefined, reportFallback: false };
}

const node: TypeNode = { kind: 7 };
const present = syntacticResult(node);
console.log(String(present.type === node) + " " + String(present.reportFallback));

const defaultMissing = syntacticResult(undefined);
console.log(String(defaultMissing.type === undefined) + " " + String(defaultMissing.reportFallback));

const shouldReport = syntacticResult(undefined, true);
console.log(String(shouldReport.type === undefined) + " " + String(shouldReport.reportFallback));

const alreadyReported = syntacticResult(undefined, false);
console.log(String(alreadyReported.type === undefined) + " " + String(alreadyReported.reportFallback));
