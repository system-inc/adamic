"use strict";
const assert = require("node:assert/strict");
const vm = require("node:vm");
const ts = require("typescript");
function collect(root, predicate) {
    const result = [];
    function visit(node) {
        if (predicate(node)) result.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return result;
}
assert.equal(ts.version, "6.0.3");

const source = ts.parseJsonText("tsconfig.json", "{}");
const canonical = ts.createGetCanonicalFileName(false);
const absolutePath = file => ts.getNormalizedAbsolutePath(file, "/home/src/workspaces/solution");
const data = ts.getOptionsNameMap().optionsNameMap;
const ownConfig = { strict: true, target: ts.ScriptTarget.ES2022 };
ts.setConfigFileInOptions(ownConfig, source);
const cases = [
    {name: "non-enumerable configFile", own: true, options: ownConfig},
    {name: "outDir null", own: true, options: {outDir: null}},
    {name: "outDir own undefined", own: true, options: {outDir: undefined}},
    {name: "paths kind list", own: true, options: {paths: {kind: ["./k"]}}},
    {name: "ordinary type arms", own: true, options: {
        outDir: "./dist", target: ts.ScriptTarget.ES2022, strict: false,
        rootDirs: ["./dir"], types: ["node"], lib: ["lib.es2022.d.ts"],
        paths: {"*": ["./src/*"]}, plugins: [{name: "plugin"}],
    }},
    {name: "references pass-through", own: false, options: {references: [{path: "./reference"}]}},
    {name: "enumerable configFile", own: false, options: {configFile: source}},
    ...["outDir", "rootDirs", "target", "strict", "lib", "paths"].map(key => ({
        name: "source at " + key, own: false, options: {[key]: source},
    })),
];

const namesBySite = {
    1: ["toIncrementalBuildInfoCompilerOptions", "toReusableCompilerOptionValue",
        "relativeToBuildInfoEnsuringAbsolutePath", "relativeToBuildInfo"],
    2: ["serializeOptionBaseObject", "getCustomTypeMapOfCommandLineOption"],
    3: ["convertToOptionsWithAbsolutePaths", "convertToOptionValueWithAbsolutePaths", "isNullOrUndefined"],
};

function functionText(text, name) {
    const file = ts.createSourceFile("input.ts", text, ts.ScriptTarget.Latest, true);
    const matches = collect(file, n => ts.isFunctionDeclaration(n) && n.body && n.name?.text === name);
    assert.equal(matches.length, 1, name);
    return matches[0].getText(file).replace(/^export /, "");
}

function format(value) {
    if (value === source) return "<source>";
    if (value === undefined) return "<undefined>";
    if (Array.isArray(value)) return Array.from(value, format);
    if (value !== null && typeof value === "object") {
        return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, format(item)]));
    }
    return value;
}
function capture(site, text, withPaths, test, withHelper) {
    const names = [...namesBySite[site], ...(withHelper ? ["readCompilerOptionsValue"] : [])];
    const code = ts.transpileModule(names.map(name => functionText(text, name)).join("\n"), {
        compilerOptions: { target: ts.ScriptTarget.ES2020 },
        reportDiagnostics: true,
    });
    assert.deepEqual(code.diagnostics, []);
    const optionsEvents = [];
    const mapEvents = [];
    const harness = [];
    const map = {
        get(key) { mapEvents.push(["get", key]); return data.get(key); },
        has(key) { mapEvents.push(["has", key]); return data.has(key); },
    };
    const options = new Proxy(test.options, {
        get(target, key, receiver) {
            optionsEvents.push(["get", String(key)]);
            return Reflect.get(target, key, receiver);
        },
        has(target, key) {
            optionsEvents.push(["has", String(key)]);
            return Reflect.has(target, key);
        },
        ownKeys(target) {
            optionsEvents.push(["ownKeys"]);
            return Reflect.ownKeys(target);
        },
        getOwnPropertyDescriptor(target, key) {
            optionsEvents.push(["getOwnPropertyDescriptor", String(key)]);
            return Reflect.getOwnPropertyDescriptor(target, key);
        },
    });
    const trace = (name, target) => (...args) => {
        harness.push([name, ...args.map(format)]);
        return target(...args);
    };
    const context = {
        ...ts, Object, Map,
        getOptionsNameMap: () => ({optionsNameMap: map}),
        getNormalizedAbsolutePath: trace("getNormalizedAbsolutePath", ts.getNormalizedAbsolutePath),
        Debug: {...ts.Debug, assert: trace("Debug.assert", ts.Debug.assert)},
        getNameOfCompilerOptionValue: trace("getNameOfCompilerOptionValue", ts.getNameOfCompilerOptionValue),
        currentDirectory: "/home/src/workspaces/solution",
        buildInfoDirectory: "/home/src/workspaces/solution/common",
        state: {program: {getCanonicalFileName: canonical}},
    };
    const run = vm.runInNewContext(code.outputText + "\n" + names[0], context);
    const pathOptions = withPaths ? {
        configFilePath: "/home/src/workspaces/solution/tsconfig.json", useCaseSensitiveFileNames: false,
    } : undefined;
    const args = site === 2 ? [options, {optionsNameMap: map}, pathOptions]
        : site === 3 ? [options, trace("toAbsolutePath", absolutePath)] : [options];
    let result;
    let error;
    try {
        const value = run(...args);
        if (value === undefined) result = "<undefined>";
        else {
            const entries = value instanceof Map ? [...value] : Object.entries(value);
            result = entries.map(([name, item]) => [name, format(item), item !== null
                && typeof item === "object" && Object.is(item, test.options[name])]);
        }
    } catch (caught) {
        if (caught.name === "ReferenceError") throw caught;
        error = [caught.name, caught.message, harness.at(-1)];
    }
    return {result, error, optionsEvents, mapEvents, harness};
}


const { execFileSync } = require("node:child_process");
const { plan, relativePaths } = require("./adapt.cjs");
const reference = "refs/stage3/99-seats-yt4k145-config-value-reads";
const edits = [
    {
        "id": 1,
        "file": "src/compiler/builder.ts",
        "owner": "toIncrementalBuildInfoCompilerOptions",
        "parent": "getBuildInfo",
        "loopHeader": "for (const name of getOwnKeys(options).sort(compareStringsCaseSensitive)) ",
        "ifHeader": "if (optionInfo?.affectsBuildInfo) ",
        "before": "(result ||= {})[name] = toReusableCompilerOptionValue(\r\n                    optionInfo,\r\n                    options[name] as CompilerOptionsValue,\r\n                );",
        "after": "(result ||= {})[name] = toReusableCompilerOptionValue(\r\n                    optionInfo,\r\n                    readCompilerOptionsValue(options[name]),\r\n                );"
    },
    {
        "id": 2,
        "file": "src/compiler/commandLineParser.ts",
        "owner": "serializeOptionBaseObject",
        "loopHeader": "for (const name in options) ",
        "ifHeader": "if (hasProperty(options, name)) ",
        "before": "const value = options[name] as CompilerOptionsValue;",
        "after": "const value = readCompilerOptionsValue(options[name]);"
    },
    {
        "id": 3,
        "file": "src/compiler/commandLineParser.ts",
        "owner": "convertToOptionsWithAbsolutePaths",
        "loopHeader": "for (const name in options) ",
        "ifHeader": "if (hasProperty(options, name)) ",
        "before": "result[name] = convertToOptionValueWithAbsolutePaths(\r\n                optionsNameMap.get(name.toLowerCase()),\r\n                options[name] as CompilerOptionsValue,\r\n                toAbsolutePath,\r\n            );",
        "after": "result[name] = convertToOptionValueWithAbsolutePaths(\r\n                optionsNameMap.get(name.toLowerCase()),\r\n                readCompilerOptionsValue(options[name]),\r\n                toAbsolutePath,\r\n            );"
    }
];
const callerDifferences = {
    "1|0|source at outDir": [
        {
            "error": [
                "TypeError",
                "path.charCodeAt is not a function",
                [
                    "getNormalizedAbsolutePath",
                    "<source>",
                    "/home/src/workspaces/solution"
                ]
            ]
        },
        {
            "result": [
                [
                    "outDir",
                    "..",
                    false
                ]
            ]
        }
    ],
    "1|0|source at target": [
        {
            "result": [
                [
                    "target",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "target",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "1|0|source at strict": [
        {
            "result": [
                [
                    "strict",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "strict",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|0|source at outDir": [
        {
            "result": [
                [
                    "outDir",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "outDir",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|0|source at rootDirs": [
        {
            "result": [
                [
                    "rootDirs",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "rootDirs",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|1|source at rootDirs": [
        {
            "error": [
                "TypeError",
                "value.map is not a function",
                [
                    "Debug.assert",
                    true
                ]
            ]
        },
        {
            "error": [
                "TypeError",
                "Cannot read properties of undefined (reading 'map')",
                [
                    "Debug.assert",
                    true
                ]
            ]
        }
    ],
    "2|0|source at strict": [
        {
            "result": [
                [
                    "strict",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "strict",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|1|source at strict": [
        {
            "result": [
                [
                    "strict",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "strict",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|0|source at lib": [
        {
            "error": [
                "TypeError",
                "value.map is not a function",
                [
                    "Debug.assert",
                    true
                ]
            ]
        },
        {
            "error": [
                "TypeError",
                "Cannot read properties of undefined (reading 'map')",
                [
                    "Debug.assert",
                    true
                ]
            ]
        }
    ],
    "2|1|source at lib": [
        {
            "error": [
                "TypeError",
                "value.map is not a function",
                [
                    "Debug.assert",
                    true
                ]
            ]
        },
        {
            "error": [
                "TypeError",
                "Cannot read properties of undefined (reading 'map')",
                [
                    "Debug.assert",
                    true
                ]
            ]
        }
    ],
    "2|0|source at paths": [
        {
            "result": [
                [
                    "paths",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "paths",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "2|1|source at paths": [
        {
            "result": [
                [
                    "paths",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "paths",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|enumerable configFile": [
        {
            "result": [
                [
                    "configFile",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "configFile",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at outDir": [
        {
            "error": [
                "Error",
                "Debug Failure. False expression.",
                [
                    "Debug.assert",
                    false
                ]
            ]
        },
        {
            "result": [
                [
                    "outDir",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at rootDirs": [
        {
            "result": [
                [
                    "rootDirs",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "rootDirs",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at target": [
        {
            "result": [
                [
                    "target",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "target",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at strict": [
        {
            "result": [
                [
                    "strict",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "strict",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at lib": [
        {
            "result": [
                [
                    "lib",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "lib",
                    "<undefined>",
                    false
                ]
            ]
        }
    ],
    "3|0|source at paths": [
        {
            "result": [
                [
                    "paths",
                    "<source>",
                    true
                ]
            ]
        },
        {
            "result": [
                [
                    "paths",
                    "<undefined>",
                    false
                ]
            ]
        }
    ]
};
const helperText = [
    "function readCompilerOptionsValue(value: CompilerOptions[string]): CompilerOptionsValue {",
    '    function hasNumericKind(input: CompilerOptions[string]): input is NonNullable<CompilerOptions["configFile"]> {',
    '        return typeof input === "object" && input !== null && !isArray(input) && typeof input.kind === "number";',
    "    }",
    "    return hasNumericKind(value) ? undefined : value;",
    "}",
].join("\r\n");

assert(process.argv[2], "usage: node test.cjs <applied tree>");
const files = [...new Set(edits.map(edit => edit.file))];
assert.deepEqual(relativePaths, files);
function snapshot(phase) {
    return Object.fromEntries(files.map(file => [file, execFileSync("git", [
        "-C", process.argv[2], "show", `${reference}-${phase}:${file}`,
    ], { encoding: "utf8" })]));
}
const before = snapshot("before");
const after = snapshot("after");
const siteIDs = edits.map(edit => edit.id);
const branchCalls = Object.fromEntries(siteIDs.map(site => [site, {
    first: { value: 0, source: 0 }, second: { value: 0, source: 0 },
}]));
function outcome(record) {
    return record.error ? {error: record.error} : {result: record.result};
}
function count(site, state, test, record) {
    for (const event of record.optionsEvents) {
        if (event[0] !== "get") continue;
        const branch = test.options[event[1]] === source ? "source" : "value";
        branchCalls[site][state][branch]++;
    }
}

for (const test of cases) {
    let calledDifference = false;
    for (const edit of edits) {
        for (const withPaths of edit.id === 2 ? [false, true] : [false]) {
            const left = capture(edit.id, before[edit.file], withPaths, test, false);
            const right = capture(edit.id, after[edit.file], withPaths, test, true);
            const row = `${test.name}, site ${edit.id}${withPaths ? " with paths" : ""}`;
            assert.deepEqual(right.optionsEvents, left.optionsEvents, row + " options reads");
            assert.deepEqual(right.mapEvents, left.mapEvents, row + " option name map reads");
            const expected = callerDifferences[`${edit.id}|${Number(withPaths)}|${test.name}`];
            if (expected) {
                assert(!test.own, row + " unexpected own-input difference allowance");
                assert.deepEqual(outcome(left), expected[0], row + " base outcome");
                assert.deepEqual(outcome(right), expected[1], row + " adapted outcome");
                calledDifference = true;
            } else {
                assert.deepEqual(outcome(right), outcome(left), row + " outcome and identity");
                if (test.own) assert.deepEqual(right.harness, left.harness, row + " worker calls");
            }
            count(edit.id, "first", test, left);
            count(edit.id, "second", test, right);
        }
    }
    console.log(`PASS ${test.name}${calledDifference ? " (differs as README says)" : ""}`);
}
for (const site of siteIDs) {
    const {first, second} = branchCalls[site];
    assert.deepEqual(second, first);
    assert(first.value > 0 && first.source > 0, "expected both inputs to reach site " + site);
    console.log(`PASS site ${site} reached reads before ${JSON.stringify(first)}, after ${JSON.stringify(second)}`);
}

function replaceOne(text, from, to) {
    assert.equal(text.split(from).length, 2, from);
    return text.replace(from, () => to);
}
function parse(file, text) {
    const parsed = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(parsed.parseDiagnostics.length, 0);
    return parsed;
}
function named(root, name) {
    const matches = collect(root, n => ts.isFunctionDeclaration(n) && n.body && n.name?.text === name);
    assert.equal(matches.length, 1, name);
    return matches[0];
}
function replaceNodes(text, edits) {
    for (const [start, end, replacement] of edits.sort((a, b) => b[0] - a[0])) {
        text = text.slice(0, start) + replacement + text.slice(end);
    }
    return text;
}

function jsOutsideOwners(file, text, ownerNames, adapted) {
    const js = ts.transpileModule(text, {
        fileName: file,
        compilerOptions: {target: ts.ScriptTarget.ES2020, module: ts.ModuleKind.NodeNext},
    }).outputText;
    const ast = parse(file.replace(/\.ts$/, ".js"), js);
    const substitutions = ownerNames.map(name => {
        const owner = named(ast, name);
        return [owner.getStart(ast), owner.end, "/* reviewed function */"];
    });
    if (adapted) {
        const helper = named(ast, "readCompilerOptionsValue");
        substitutions.push([helper.getFullStart(), helper.end, ""]);
    }
    return replaceNodes(js, substitutions);
}
for (const file of files) {
    const pinned = edits.filter(edit => edit.file === file);
    let replacement = before[file];
    for (const edit of pinned) {
        assert(pinned.every(item => item.before !== item.after));
        replacement = replaceOne(replacement, edit.before, edit.after);
        assert.equal(after[file].split(edit.after).length, 2);
        console.log(`PASS site ${edit.id} exact before and after statements`);
    }
    const anchor = named(parse(file, replacement), pinned[0].parent || pinned[0].owner);
    replacement = replaceNodes(replacement, [[anchor.end, anchor.end, "\r\n\r\n" + helperText]]);
    assert.equal(replacement, after[file], file + " after snapshot bytes");
    console.log(`PASS ${file} exact snapshot bytes`);
    const names = [...pinned.map(edit => edit.parent || edit.owner), "readCompilerOptionsValue"];
    const unrelated = text => {
        const ast = parse(file, text);
        return ast.statements.filter(node => !ts.isFunctionDeclaration(node) || !names.includes(node.name?.text))
            .map(node => node.getText(ast));
    };
    assert.deepEqual(unrelated(after[file]), unrelated(before[file]));
    console.log(`PASS ${file} outside top-level statements`);
    const changedNames = pinned.map(edit => edit.owner);
    assert.equal(jsOutsideOwners(file, after[file], changedNames, true),
        jsOutsideOwners(file, before[file], changedNames, false), file + " outside emitted JavaScript");
    console.log(`PASS ${file} outside emitted JavaScript`);
}
assert.deepEqual(plan(before), after);
console.log("PASS plan(before) matches after snapshots");
assert.deepEqual(plan(after), after);
console.log("PASS plan(after) is a byte-identical replay");

function reject(file, text, message) {
    assert.throws(() => plan({...before, [file]: text}), error => error.message.includes(message), message);
    console.log("PASS refusal " + message);
}
for (const {file, owner, parent, before: statement, loopHeader, ifHeader} of edits) {
    const text = before[file];
    reject(file, replaceOne(text, statement, statement.replace("options[name]", "options /* drift */ [name]")),
        owner + " statement drift");
    const ast = parse(file, text);
    const fn = named(ast, owner);
    const duplicateAt = parent ? named(ast, parent).body.end - 1 : text.length;
    reject(file, replaceNodes(text, [[duplicateAt, duplicateAt, "\r\n" + fn.getText(ast) + "\r\n"]]), owner);
    // Limit the planted header to this owner. The parser's two owners share a loop header.
    for (const [header, kind] of [[loopHeader, "loop"], [ifHeader, "if"]]) {
        const first = fn.getText(ast);
        const changed = replaceOne(first, header, header.replace("(", "( "));
        reject(file, replaceNodes(text, [[fn.getStart(ast), fn.end, changed]]),
            owner + " " + kind + " header drift");
    }
    if (parent) {
        reject(file, replaceNodes(text, [
            [fn.getStart(ast), fn.end, ""], [text.length, text.length, "\r\n" + fn.getText(ast) + "\r\n"],
        ]), owner + " must be nested in " + parent);
    }
}
for (const file of files) {
    reject(file, before[file] + "\r\nconst readCompilerOptionsValue = 0;\r\n", file + " helper name already declared");
}
