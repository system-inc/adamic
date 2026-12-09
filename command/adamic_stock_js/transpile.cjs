'use strict';
// Emits each TypeScript source it is handed as tsc's own transpiler does, with the compiler options of the adapted
// tree's src/tsconfig-base.json, so command/adamic_stock_js can compare an adapter's JavaScript before and after it.
// Run as `node transpile.cjs <tree> <sources.json>`, the sources `[{"path", "text"}]`, with stage3/api's pinned
// typescript on NODE_PATH; it prints `{"typescript": <version>, "emitted": [{"path", "text"}]}` in the same order.
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const [tree, sourcesPath] = process.argv.slice(2);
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
process.stdout.write(JSON.stringify({ typescript: ts.version, emitted }));
