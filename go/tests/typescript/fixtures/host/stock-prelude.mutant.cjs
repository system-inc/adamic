// Evidence harness: old|new real|spaces|removed|duplicate|process-added hash|full logs
const fs = require('node:fs'),
    vm = require('node:vm'),
    path = require('node:path');
const root = path.resolve(__dirname, '../../../../..'),
    filename = __dirname + '/stock-check.cjs';
const [version, mutation, mode] = process.argv.slice(2);
let text = fs.readFileSync(root + '/go/compiler/load/prelude.d.ts', 'utf8');
if(mutation !== 'real')
    text = require(
        root +
            '/go/tests/typescript/fixtures/host/' +
            (mutation === 'process-added' ? 'process-added' : 'console-' + mutation) +
            '.mutant.cjs',
    )(text);
const fakeFS = {
    ...fs,
    readFileSync(file, ...args) {
        return file === root + '/go/compiler/load/prelude.d.ts' ? text : fs.readFileSync(file, ...args);
    },
};
const req = require('node:module').createRequire(filename);
let code = fs.readFileSync(version === 'old' ? process.env.STOCK_CHECK_BEFORE : filename, 'utf8');
if(mode === 'hash') {
    // The old copy (STOCK_CHECK_BEFORE) predates the house format and the new one follows it, so the cut finds the
    // declaration in either spelling and refuses when neither is there, rather than cutting at -1.
    const cut = ['const mutant =', 'const mutant='].map((spelling) => code.indexOf(spelling)).find((at) => at >= 0);
    if(cut === undefined) throw new Error('stock-check holds no "const mutant" declaration to cut at');
    code =
        code.slice(0, cut) +
        "\nconsole.log(require('node:crypto').createHash('sha256').update(prelude).digest('hex'));";
}
vm.runInNewContext(
    code,
    {
        require: (name) => (name === 'fs' ? fakeFS : req(name)),
        process: { ...process, argv: ['node', filename, root, path.resolve(process.argv[5])] },
        __dirname: path.dirname(filename),
        __filename: filename,
        console,
        Buffer,
    },
    { filename },
);
