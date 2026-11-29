'use strict';

const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const output = process.env.ADAMIC_FILTER_IDENTITY_OUT;
if (!output) throw Error('ADAMIC_FILTER_IDENTITY_OUT is required');
const counts = Object.create(null);
const provenance = new WeakMap();
const distinctPairs = new WeakMap();
const arrayKeySites = new WeakMap();

function rememberKey(value, site) {
    let sites = arrayKeySites.get(value);
    if (!sites) {
        sites = Object.create(null);
        arrayKeySites.set(value, sites);
    }
    sites[site] = true;
}

function rememberPair(left, right, site) {
    let partners = distinctPairs.get(left);
    if (!partners) {
        partners = new WeakMap();
        distinctPairs.set(left, partners);
    }
    let sites = partners.get(right);
    if (!sites) {
        sites = Object.create(null);
        partners.set(right, sites);
    }
    sites[site] = true;
}
const hits = Object.create(null);
function counter(site) {
    return counts[site] ??= { calls: 0, completed: 0, identicalArrays: 0, undefinedIdentity: 0 };
}
globalThis.__adamicIdentityBegin = site => { counter(site).calls++; };
globalThis.__adamicIdentityResult = (site, argument, result) => {
    const entry = counter(site);
    entry.completed++;
    if (argument === result) {
        if (Array.isArray(argument)) {
            entry.identicalArrays++;
            let origins = provenance.get(argument);
            if (!origins) {
                origins = Object.create(null);
                provenance.set(argument, origins);
            }
            origins[site] = true;
        }
        else if (argument === undefined) entry.undefinedIdentity++;
    }
    if (Array.isArray(argument) && Array.isArray(result)) {
        rememberKey(argument, site);
        rememberKey(result, site);
        if (argument !== result) {
            rememberPair(argument, result, site);
            rememberPair(result, argument, site);
        }
    }
    return result;
};
function record(origins, operation) {
    for (const originalSite of Object.keys(origins)) {
        const row = hits[originalSite] ??= Object.create(null);
        row[operation] = (row[operation] || 0) + 1;
    }
}
globalThis.__adamicIdentityStrict = (left, right, positive, site) => {
    const equal = left === right;
    if (equal && left && typeof left === 'object') {
        const origins = provenance.get(left);
        if (origins) record(origins, site);
    }
    if (!equal && left && right && typeof left === 'object' && typeof right === 'object') {
        const origins = distinctPairs.get(left)?.get(right);
        if (origins) record(origins, site);
    }
    return positive ? equal : !equal;
};
function watch(collection, names) {
    for (const name of names) {
        const original = collection.prototype[name];
        Object.defineProperty(collection.prototype, name, {
            value: function (key, ...rest) {
                const origins = arrayKeySites.get(key);
                if (origins) record(origins, `${collection.name}.${name} ${new Error().stack.split('\n')[2].trim()}`);
                return Reflect.apply(original, this, [key, ...rest]);
            },
        });
    }
}
function watchKeys(global) {
    watch(global.Map, ['get', 'set', 'has', 'delete']);
    watch(global.Set, ['add', 'has', 'delete']);
}
watchKeys(globalThis);
const bridges = new WeakSet();
const runInContext = vm.runInContext;
for (const method of ['runInNewContext', 'runInContext']) {
    const original = vm[method];
    vm[method] = function (code, sandbox, ...rest) {
        if (typeof code === 'string' && code.includes('__adamicIdentity')) {
            sandbox ||= {};
            if (!vm.isContext(sandbox)) vm.createContext(sandbox);
            if (!bridges.has(sandbox)) {
                bridges.add(sandbox);
                for (const name of ['__adamicIdentityBegin', '__adamicIdentityResult', '__adamicIdentityStrict']) {
                    Object.defineProperty(sandbox, name, { value: globalThis[name], configurable: true });
                }
                watchKeys(runInContext('globalThis', sandbox));
            }
        }
        return Reflect.apply(original, this, [code, sandbox, ...rest]);
    };
}
function flush(exit, signal = null) {
    fs.writeFileSync(path.join(output, `${process.pid}.json`), JSON.stringify({
        pid: process.pid, argv: process.argv, exit, signal, counts, hits,
    }));
}
process.on('exit', flush);
for (const signal of ['SIGTERM', 'SIGINT']) {
    process.once(signal, () => {
        flush(null, signal);
        process.kill(process.pid, signal);
    });
}
