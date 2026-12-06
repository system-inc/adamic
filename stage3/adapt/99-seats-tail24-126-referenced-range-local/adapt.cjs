'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
assert.equal(ts.version, '6.0.3');
const plans = {
    'src/compiler/program.ts': [
        {
            owner: 'getReferencedFileLocation',
            edits: [
                {
                    kind: 'CaseClause',
                    before: 'case FileIncludeKind.ReferenceFile:\n            ({ pos, end } = file.referencedFiles[index]!);\n            break;',
                    after: 'case FileIncludeKind.ReferenceFile: {\n            const referencedRange = file.referencedFiles[index]!;\n            ({ pos, end } = referencedRange);\n            break;\n        }',
                    sequence: false,
                },
                {
                    kind: 'CaseClause',
                    before: 'case FileIncludeKind.TypeReferenceDirective:\n            ({ pos, end } = file.typeReferenceDirectives[index]!);\n            packageId = program.getResolvedTypeReferenceDirectiveFromTypeReferenceDirective(file.typeReferenceDirectives[index]!, file)?.resolvedTypeReferenceDirective?.packageId;\n            break;',
                    after: 'case FileIncludeKind.TypeReferenceDirective: {\n            const referencedRange = file.typeReferenceDirectives[index]!;\n            ({ pos, end } = referencedRange);\n            packageId = program.getResolvedTypeReferenceDirectiveFromTypeReferenceDirective(file.typeReferenceDirectives[index]!, file)?.resolvedTypeReferenceDirective?.packageId;\n            break;\n        }',
                    sequence: false,
                },
                {
                    kind: 'CaseClause',
                    before: 'case FileIncludeKind.LibReferenceDirective:\n            ({ pos, end } = file.libReferenceDirectives[index]!);\n            break;',
                    after: 'case FileIncludeKind.LibReferenceDirective: {\n            const referencedRange = file.libReferenceDirectives[index]!;\n            ({ pos, end } = referencedRange);\n            break;\n        }',
                    sequence: false,
                },
            ],
        },
    ],
};

function planFile(root, relative, groups) {
    const file = path.join(root, relative);
    const text = fs.readFileSync(file, 'utf8');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, relative);
    const newline = text.includes('\r\n') ? '\r\n' : '\n';
    const edits = [];
    const snapshots = [];
    for(const group of groups) {
        const owners = [];
        function find(node) {
            if((ts.isFunctionDeclaration(node) || ts.isInterfaceDeclaration(node)) && node.name?.text === group.owner)
                owners.push(node);
            ts.forEachChild(node, find);
        }
        find(source);
        assert.equal(owners.length, 1, group.owner);
        const owner = owners[0];
        if(group.names) {
            let count = 0;
            function countNames(node) {
                if(ts.isIdentifier(node) && node.text === group.names[0]) count++;
                ts.forEachChild(node, countNames);
            }
            countNames(owner);
            assert.equal(count, group.names[1], 'unreviewed table reference');
        }
        const switches = (owner.body?.statements ?? []).filter(
            (node) => ts.isSwitchStatement(node) && node.expression.getText(source) === 'kind',
        );
        assert.equal(switches.length, 1, `${group.owner}: expected one direct switch on kind`);
        const caseBlock = switches[0].caseBlock;
        for(const edit of group.edits) {
            const candidates = [];
            function scan(node) {
                if(node.kind === ts.SyntaxKind[edit.kind] || node.kind === ts.SyntaxKind[edit.afterKind])
                    candidates.push(node);
                ts.forEachChild(node, scan);
            }
            scan(owner);
            const before = edit.before.replaceAll('\n', newline);
            const after = edit.after.replaceAll('\n', newline);
            const positions = [];
            for(const [spelling, applied] of [
                [before, false],
                [after, true],
            ]) {
                for(const node of candidates) {
                    const start = node.getStart(source);
                    if(!text.startsWith(spelling, start)) continue;
                    const end = start + spelling.length;
                    if(node.end > end) continue;
                    if(node.end !== end && !edit.sequence) continue;
                    if(edit.sequence) {
                        const siblings = Array.from(node.parent.statements ?? []);
                        const boundary = siblings.findIndex((sibling) => sibling.end === end);
                        if(boundary < siblings.indexOf(node)) continue;
                    }
                    positions.push({ start, end, applied, node });
                }
            }
            assert.equal(positions.length, 1, `drifted or duplicate edit in ${group.owner}: ${edit.before}`);
            const match = positions[0];
            assert.equal(
                match.node.parent === caseBlock,
                true,
                `${group.owner}: matched clauses must belong to its switch on kind`,
            );
            snapshots.push(text.slice(match.start, match.end));
            if(!match.applied) edits.push({ ...match, after });
        }
    }
    let result = text;
    for(const edit of edits.sort((a, b) => b.start - a.start)) {
        result = result.slice(0, edit.start) + edit.after + result.slice(edit.end);
    }
    return { file, text, result, snapshots };
}

function prepare(root) {
    return Object.entries(plans).map(([file, groups]) => planFile(root, file, groups));
}

if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs ADAPTED_TREE');
    const changes = prepare(process.argv[2]);
    let files = 0;
    for(const { file, text, result } of changes) {
        if(text !== result) {
            fs.writeFileSync(file, result);
            files++;
        }
    }
    console.log(JSON.stringify({ files }));
}
module.exports = { prepare, files: Object.keys(plans) };
