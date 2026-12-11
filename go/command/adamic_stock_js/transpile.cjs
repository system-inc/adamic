'use strict';
// tsc's own transpiler and parser for go/command/adamic_stock_js, with adamic/language/api's pinned typescript on NODE_PATH. Two
// modes, each reading its input from a JSON file and printing JSON:
//
//   node transpile.cjs emit <tree> <sources.json>   each source `{"path", "text"}` emitted as tsc's transpiler does
//       with the compiler options of the tree's src/tsconfig-base.json, printed as
//       `{"typescript": <version>, "emitted": [{"path", "text"}]}` in the same order;
//   node transpile.cjs compare <pairs.json>         each pair `{"path", "before", "after"}` of emitted JavaScript
//       compared by meaning: both parsed by tsc's parser and their trees compared node by node, so what only the
//       printer's choices tell apart (an arrow's parameter in parentheses or not, spacing, comments) is the same,
//       printed as `{"compared": [{"path", "differences"}]}`, each difference one place the trees differ with the
//       emitted lines on each side, none for a pair that means the same.
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

// linesKept bounds the lines a difference shows of each side, and lineWidth each line.
const linesKept = 40;
const lineWidth = 160;

function emit(tree, sourcesPath) {
    const configPath = path.join(tree, 'src', 'tsconfig-base.json');
    const read = ts.readConfigFile(configPath, ts.sys.readFile);
    if(read.error) {
        throw new Error(`${configPath} doesn't read: ${ts.flattenDiagnosticMessageText(read.error.messageText, '\n')}`);
    }
    const converted = ts.convertCompilerOptionsFromJson(read.config.compilerOptions || {}, path.dirname(configPath));
    if(converted.errors.length > 0) {
        const messages = converted.errors.map((error) => ts.flattenDiagnosticMessageText(error.messageText, '\n'));
        throw new Error(`${configPath}'s compiler options don't read: ${messages.join('; ')}`);
    }
    const sources = JSON.parse(fs.readFileSync(sourcesPath, 'utf8'));
    const emitted = sources.map((source) => {
        const options = { compilerOptions: converted.options, fileName: source.path, reportDiagnostics: false };
        return { path: source.path, text: ts.transpileModule(source.text, options).outputText };
    });
    return { typescript: ts.version, emitted };
}

// treeOf parses emitted JavaScript and answers it with a digest of each node's meaning: its kind, its text where the
// node is a name or a literal, and its children's digests, each child a node of the tree, so the punctuation the
// printer chooses is in none of them.
function treeOf(name, text) {
    const file = ts.createSourceFile(name.replace(/\.[cm]?tsx?$/, '.js'), text, ts.ScriptTarget.Latest, true);
    const digests = new Map();
    function digestOf(node) {
        const children = [];
        ts.forEachChild(node, (child) => {
            children.push(digestOf(child));
        });
        const own = node.kind === ts.SyntaxKind.SourceFile || typeof node.text !== 'string' ? '' : node.text;
        const digest = crypto
            .createHash('sha256')
            .update(`${node.kind}\u0000${own}\u0000${children.join(',')}`)
            .digest('hex');
        digests.set(node, digest);
        return digest;
    }
    digestOf(file);
    return { file, digests };
}

function childrenOf(node) {
    const children = [];
    ts.forEachChild(node, (child) => {
        children.push(child);
    });
    return children;
}

// lineSpan is the lines a run of nodes covers in its file, from 1, and the lines' text.
function lineSpan(side, nodes) {
    const first = side.file.getLineAndCharacterOfPosition(nodes[0].getStart(side.file)).line;
    const last = side.file.getLineAndCharacterOfPosition(nodes[nodes.length - 1].getEnd()).line;
    const lines = side.file.text.split('\n').slice(first, last + 1);
    const shown = lines
        .slice(0, linesKept)
        .map((line) => (line.length > lineWidth ? `${line.slice(0, lineWidth)}...` : line));
    if(lines.length > linesKept) {
        shown.push(`... and ${lines.length - linesKept} more lines`);
    }
    return { from: first + 1, to: last + 1, shown };
}

function said(side, nodes) {
    if(nodes.length === 0) {
        return 'nothing';
    }
    const span = lineSpan(side, nodes);
    return `lines ${span.from}-${span.to}:\n${span.shown.map((line) => `    ${line}`).join('\n')}`;
}

// differences walks two trees from their roots and answers each place they differ: a node whose own kind or text
// differs, or a run of children with no counterpart. Children are matched by their digests, longest common run first,
// and a pair left between two matches with one child on each side of the same kind is walked into. A node whose
// digest differs where no child of it was found to is a place of its own, so nothing the digests tell apart goes
// unnamed.
function differences(before, after) {
    const found = [];
    function walk(left, right) {
        if(before.digests.get(left) === after.digests.get(right)) {
            return;
        }
        const leftOwn = left.kind === ts.SyntaxKind.SourceFile ? '' : left.text;
        const rightOwn = right.kind === ts.SyntaxKind.SourceFile ? '' : right.text;
        const leftChildren = childrenOf(left);
        const rightChildren = childrenOf(right);
        if(
            left.kind !== right.kind ||
            leftOwn !== rightOwn ||
            leftChildren.length === 0 ||
            rightChildren.length === 0
        ) {
            found.push(`${said(before, [left])}\n  became ${said(after, [right])}`);
            return;
        }
        const foundBefore = found.length;
        const leftDigests = leftChildren.map((child) => before.digests.get(child));
        const rightDigests = rightChildren.map((child) => after.digests.get(child));
        const matches = commonRun(leftDigests, rightDigests);
        let leftAt = 0;
        let rightAt = 0;
        for(const [leftMatch, rightMatch] of [...matches, [leftChildren.length, rightChildren.length]]) {
            const leftRun = leftChildren.slice(leftAt, leftMatch);
            const rightRun = rightChildren.slice(rightAt, rightMatch);
            if(leftRun.length === 1 && rightRun.length === 1 && leftRun[0].kind === rightRun[0].kind) {
                walk(leftRun[0], rightRun[0]);
            }
            else if(leftRun.length > 0 || rightRun.length > 0) {
                found.push(`${said(before, leftRun)}\n  became ${said(after, rightRun)}`);
            }
            leftAt = leftMatch + 1;
            rightAt = rightMatch + 1;
        }
        if(found.length === foundBefore) {
            found.push(`${said(before, [left])}\n  became ${said(after, [right])}`);
        }
    }
    walk(before.file, after.file);
    return found;
}

// commonRun is the longest common subsequence of two lists of digests, as the index pairs it matches, in order: the
// common head and tail matched as they stand, and the middle between them by the usual table, which stays small, since
// a change leaves most of a long list as it was.
function commonRun(left, right) {
    let head = 0;
    while(head < left.length && head < right.length && left[head] === right[head]) {
        head++;
    }
    let tail = 0;
    while(
        tail < left.length - head &&
        tail < right.length - head &&
        left[left.length - 1 - tail] === right[right.length - 1 - tail]
    ) {
        tail++;
    }
    const leftMiddle = left.slice(head, left.length - tail);
    const rightMiddle = right.slice(head, right.length - tail);
    const lengths = Array.from({ length: leftMiddle.length + 1 }, () => new Uint32Array(rightMiddle.length + 1));
    for(let leftIndex = leftMiddle.length - 1; leftIndex >= 0; leftIndex--) {
        for(let rightIndex = rightMiddle.length - 1; rightIndex >= 0; rightIndex--) {
            lengths[leftIndex][rightIndex] =
                leftMiddle[leftIndex] === rightMiddle[rightIndex]
                    ? lengths[leftIndex + 1][rightIndex + 1] + 1
                    : Math.max(lengths[leftIndex + 1][rightIndex], lengths[leftIndex][rightIndex + 1]);
        }
    }
    const matches = [];
    for(let index = 0; index < head; index++) {
        matches.push([index, index]);
    }
    let leftIndex = 0;
    let rightIndex = 0;
    while(leftIndex < leftMiddle.length && rightIndex < rightMiddle.length) {
        if(leftMiddle[leftIndex] === rightMiddle[rightIndex]) {
            matches.push([head + leftIndex, head + rightIndex]);
            leftIndex++;
            rightIndex++;
        }
        else if(lengths[leftIndex + 1][rightIndex] >= lengths[leftIndex][rightIndex + 1]) {
            leftIndex++;
        }
        else {
            rightIndex++;
        }
    }
    for(let index = 0; index < tail; index++) {
        matches.push([left.length - tail + index, right.length - tail + index]);
    }
    return matches;
}

function compare(pairsPath) {
    const pairs = JSON.parse(fs.readFileSync(pairsPath, 'utf8'));
    const compared = pairs.map((pair) => ({
        path: pair.path,
        differences: differences(treeOf(pair.path, pair.before), treeOf(pair.path, pair.after)),
    }));
    return { compared };
}

const [mode, ...rest] = process.argv.slice(2);
if(mode === 'emit') {
    process.stdout.write(JSON.stringify(emit(rest[0], rest[1])));
}
else if(mode === 'compare') {
    process.stdout.write(JSON.stringify(compare(rest[0])));
}
else {
    throw new Error(`transpile.cjs takes emit <tree> <sources.json> or compare <pairs.json>, and was given ${mode}`);
}
