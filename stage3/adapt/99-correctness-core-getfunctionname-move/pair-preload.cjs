'use strict';
const fs = require('fs'),
    path = require('path'),
    vm = require('vm');
const source = fs.readFileSync('/workspace/scratch/core-finish/candidate.js', 'utf8'),
    factory = new Function('hasProperty', source + '; return getFunctionName;');
const records = [];
let castFailureCalls = 0;
function pair(func, original, hasProperty, bundle) {
    const candidate = factory(hasProperty)(func),
        descriptor = typeof func === 'function' ? Object.getOwnPropertyDescriptor(func, 'name') : null;
    const row = {
        bundle,
        type: typeof func,
        nameDescriptor: descriptor
            ? {
                  value: descriptor.value,
                  getter: !!descriptor.get,
                  writable: descriptor.writable,
                  configurable: descriptor.configurable,
              }
            : null,
        functionText: typeof func === 'function' ? Function.prototype.toString.call(func) : null,
        original,
        candidate,
        equal: Object.is(original, candidate),
    };
    records.push(row);
    if(!row.equal) throw new Error('getFunctionName real-call counterexample');
}
Object.assign(globalThis, {
    __castFailure: () => {
        castFailureCalls++;
    },
    __castFailureSnapshot: () => castFailureCalls,
    __gfnPair: pair,
    __gfnPairSnapshot: () => JSON.parse(JSON.stringify(records)),
});
function inject(c) {
    if(c && typeof c === 'object') {
        Object.defineProperty(c, '__gfnPair', { value: pair, configurable: true });
        Object.defineProperty(c, '__castFailure', { value: globalThis.__castFailure, configurable: true });
    }
    return c;
}
const create = vm.createContext;
vm.createContext = function(c = {}, ...rest) {
    return Reflect.apply(create, this, [inject(c), ...rest]);
};
const run = vm.runInNewContext;
vm.runInNewContext = function(code, c = {}, ...rest) {
    return Reflect.apply(run, this, [code, inject(c), ...rest]);
};
const script = vm.Script.prototype.runInNewContext;
vm.Script.prototype.runInNewContext = function(c = {}, ...rest) {
    return Reflect.apply(script, this, [inject(c), ...rest]);
};
process.on('exit', () => {
    const directory = process.env.GFN_PAIR_DIR;
    if(directory) {
        fs.mkdirSync(directory, { recursive: true });
        const thread = require('worker_threads').threadId;
        fs.writeFileSync(
            path.join(directory, process.pid + '-' + thread + '.json'),
            JSON.stringify({
                pid: process.pid,
                thread,
                argv: process.argv,
                calls: records.length,
                castFailureCalls,
                counterexamples: records.filter((r) => !r.equal).length,
                records,
            }) + '\n',
        );
    }
});
