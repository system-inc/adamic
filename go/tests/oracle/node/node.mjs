// node.mjs: run an Adamic program on Node, the oracle every native binary is compared against.
//
//	node --disable-warning=ExperimentalWarning go/tests/oracle/node/node.mjs main.a [arguments...]
//
// It runs the source itself, with its types stripped, and never anything Adamic lowered: an oracle
// built from Adamic's own output would agree with Adamic's bugs. Both .ts and .a load the same way,
// and every adamic: module resolves to the runtime beside this file, as 'adamic' does, which is what the
// JavaScript backend's output imports.
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { registerHooks, stripTypeScriptTypes } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

const runtimeUrl = new URL('./adamic.mjs', import.meta.url).href;

registerHooks({
    resolve(specifier, context, nextResolve) {
        if(specifier === 'adamic' || specifier.startsWith('adamic:')) {
            return { url: runtimeUrl, shortCircuit: true };
        }
        return nextResolve(specifier, context);
    },
    load(url, context, nextLoad) {
        if(url.endsWith('.a') || url.endsWith('.ts')) {
            let source = readFileSync(fileURLToPath(url), 'utf8');
            // Decode and encode use the identical source trigger and descriptor insertion path.
            if(source.includes('decodeJson') || source.includes('encodeJson')) {
                const root = fileURLToPath(new URL('../../../../', import.meta.url));
                // Go tests build this once per package run; direct invocations retain go run.
                const binary = process.env.ADAMIC_JSON_TYPES;
                const arguments_ = binary
                    ? [fileURLToPath(url)]
                    : ['run', './go/tests/oracle/node/json_types.go', fileURLToPath(url)];
                const sources = JSON.parse(execFileSync(binary || 'go', arguments_, { cwd: root, encoding: 'utf8' }));
                source = sources[fileURLToPath(url)];
            }
            return {
                format: 'module',
                source: stripTypeScriptTypes(source, { mode: 'transform', sourceMap: true, sourceUrl: url }),
                shortCircuit: true,
            };
        }
        return nextLoad(url, context);
    },
});

// The program sees argv as if Node ran it directly, [node, program, ...arguments]: this file takes its
// own place out, so programArguments() is process.argv.slice(2) here too.
const program = process.argv[2];
process.argv.splice(1, 1);

// Enable map consumption before loading either runtime or program.
process.setSourceMapsEnabled(true);
await import(runtimeUrl);
await import(pathToFileURL(program).href);
