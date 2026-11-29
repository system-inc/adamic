"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const ts = require(process.env.CENSUS_TYPESCRIPT || "typescript");

const helperName = "readCompilerOptionsValue";
const helper = [
    "function readCompilerOptionsValue(value: CompilerOptions[string]): CompilerOptionsValue {",
    '    function hasNumericKind(input: CompilerOptions[string]): input is NonNullable<CompilerOptions["configFile"]> {',
    '        return typeof input === "object" && input !== null && !isArray(input) && typeof input.kind === "number";',
    "    }",
    "    return hasNumericKind(value) ? undefined : value;",
    "}",
].join("\r\n");
const specs = [
    {
        "id": 1,
        "file": "src/compiler/builder.ts",
        "owner": "toIncrementalBuildInfoCompilerOptions",
        "parent": "getBuildInfo",
        "loopType": "of",
        "loopHeader": "for (const name of getOwnKeys(options).sort(compareStringsCaseSensitive)) ",
        "ifHeader": "if (optionInfo?.affectsBuildInfo) ",
        "callee": "toReusableCompilerOptionValue",
        "before": "(result ||= {})[name] = toReusableCompilerOptionValue(\r\n                    optionInfo,\r\n                    options[name] as CompilerOptionsValue,\r\n                );",
        "after": "(result ||= {})[name] = toReusableCompilerOptionValue(\r\n                    optionInfo,\r\n                    readCompilerOptionsValue(options[name]),\r\n                );"
    },
    {
        "id": 2,
        "file": "src/compiler/commandLineParser.ts",
        "owner": "serializeOptionBaseObject",
        "loopType": "in",
        "loopHeader": "for (const name in options) ",
        "ifHeader": "if (hasProperty(options, name)) ",
        "variable": "value",
        "before": "const value = options[name] as CompilerOptionsValue;",
        "after": "const value = readCompilerOptionsValue(options[name]);"
    },
    {
        "id": 3,
        "file": "src/compiler/commandLineParser.ts",
        "owner": "convertToOptionsWithAbsolutePaths",
        "loopType": "in",
        "loopHeader": "for (const name in options) ",
        "ifHeader": "if (hasProperty(options, name)) ",
        "callee": "convertToOptionValueWithAbsolutePaths",
        "before": "result[name] = convertToOptionValueWithAbsolutePaths(\r\n                optionsNameMap.get(name.toLowerCase()),\r\n                options[name] as CompilerOptionsValue,\r\n                toAbsolutePath,\r\n            );",
        "after": "result[name] = convertToOptionValueWithAbsolutePaths(\r\n                optionsNameMap.get(name.toLowerCase()),\r\n                readCompilerOptionsValue(options[name]),\r\n                toAbsolutePath,\r\n            );"
    }
];
const relativePaths = [...new Set(specs.map(spec => spec.file))];

function one(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}

function functionIn(statements, name, label = name) {
    return one(statements.filter(node => ts.isFunctionDeclaration(node)
        && node.body && node.name?.text === name), label);
}

function declarationNames(source) {
    const names = [];
    function binding(name) {
        if (ts.isIdentifier(name)) names.push(name.text);
        else for (const element of name.elements) {
            if (!ts.isOmittedExpression(element)) binding(element.name);
        }
    }
    for (const node of source.statements) {
        if (ts.isVariableStatement(node)) {
            for (const declaration of node.declarationList.declarations) binding(declaration.name);
        } else if (ts.isImportDeclaration(node)) {
            const clause = node.importClause;
            if (clause?.name) binding(clause.name);
            const named = clause?.namedBindings;
            if (named && ts.isNamespaceImport(named)) binding(named.name);
            if (named && ts.isNamedImports(named)) {
                for (const element of named.elements) binding(element.name);
            }
        } else if (node.name && ts.isIdentifier(node.name)) {
            binding(node.name);
        }
    }
    return names;
}

function reviewedSite(source, spec) {
    const top = functionIn(source.statements, spec.parent || spec.owner);
    const owner = spec.parent ? functionIn(top.body.statements, spec.owner,
        spec.owner + " must be nested in " + spec.parent) : top;
    const label = spec.owner;
    const { text } = source;
    const loop = one(owner.body.statements.filter(spec.loopType === "of"
        ? ts.isForOfStatement : ts.isForInStatement), label + " loop count");
    assert.equal(text.slice(loop.getStart(source), loop.statement.getStart(source)),
        spec.loopHeader, label + " loop header drift");
    assert(ts.isBlock(loop.statement), label + " loop body");
    const branch = one(loop.statement.statements.filter(ts.isIfStatement), label + " if count");
    assert.equal(text.slice(branch.getStart(source), branch.thenStatement.getStart(source)),
        spec.ifHeader, label + " if header drift");
    assert(ts.isBlock(branch.thenStatement), label + " if body");
    const statement = one(branch.thenStatement.statements.filter(node => {
        if (spec.variable) {
            return ts.isVariableStatement(node) && node.declarationList.declarations.some(declaration =>
                declaration.name.getText(source) === spec.variable);
        }
        return ts.isExpressionStatement(node) && ts.isBinaryExpression(node.expression)
            && ts.isCallExpression(node.expression.right)
            && node.expression.right.expression.getText(source) === spec.callee;
    }), label + " statement count");
    const actual = statement.getText(source);
    const adapted = actual === spec.after;
    if (!adapted) assert.equal(actual, spec.before, label + " statement drift");
    return { top, statement, adapted, spec };
}

function inspect(file, text) {
    assert.equal(ts.version, "6.0.3");
    assert(text.includes("\r\n") && !text.replaceAll("\r\n", "").includes("\n"), file + " line endings");
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file + " parse");
    const sites = specs.filter(spec => spec.file === file).map(spec => reviewedSite(source, spec));
    const adapted = sites[0].adapted;
    assert(sites.every(site => site.adapted === adapted), file + " mixed read states");
    const bindings = declarationNames(source).filter(name => name === helperName);
    const anchor = sites[0].top;
    if (adapted) {
        assert.equal(bindings.length, 1, file + " helper collision");
        const declared = source.statements[source.statements.indexOf(anchor) + 1];
        assert(declared && ts.isFunctionDeclaration(declared)
            && declared.getText(source) === helper, file + " helper text or position drift");
    } else {
        assert.equal(bindings.length, 0, file + " helper name already declared");
    }
    return { source, sites, anchor, adapted };
}

function plan(files) {
    return Object.fromEntries(relativePaths.map(file => {
        const text = files[file];
        const { source, sites, anchor, adapted } = inspect(file, text);
        if (adapted) return [file, text];
        const edits = sites.map(({ statement, spec }) => [statement.getStart(source), statement.end, spec.after]);
        edits.push([anchor.end, anchor.end, "\r\n\r\n" + helper]);
        let next = text;
        for (const [start, end, replacement] of edits.sort((left, right) => right[0] - left[0])) {
            next = next.slice(0, start) + replacement + next.slice(end);
        }
        assert(inspect(file, next).adapted, file + " planned after shape");
        return [file, next];
    }));
}

function adapt(tree) {
    const input = Object.fromEntries(relativePaths.map(file => [file, fs.readFileSync(path.join(tree, file), "utf8")]));
    const output = plan(input);
    for (const file of relativePaths) {
        assert.equal(fs.readFileSync(path.join(tree, file), "utf8"), input[file], file + " changed during planning");
    }
    const changed = relativePaths.filter(file => input[file] !== output[file]);
    for (const file of changed) fs.writeFileSync(path.join(tree, file), output[file]);
    return { files: changed.length, edits: specs.filter(spec => changed.includes(spec.file)).length };
}

module.exports = { plan, relativePaths };
if (require.main === module) {
    assert.equal(process.argv.length, 3, "usage: node adapt.cjs <tree>");
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
