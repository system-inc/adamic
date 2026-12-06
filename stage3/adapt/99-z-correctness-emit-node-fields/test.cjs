'use strict';
const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { adapt } = require('./adapt.cjs');
const pins = require('./owners.json');

const [treeArg, evidenceArg, option] = process.argv.slice(2);
assert(
    treeArg && evidenceArg && (!option || option === '--mutant') && process.argv.length <= 5,
    'usage: node test.cjs APPLIED_TREE NEW_EVIDENCE_DIR [--mutant]',
);
const tree = path.resolve(treeArg);
const evidence = path.resolve(evidenceArg);
const install = fs.realpathSync(path.resolve(__dirname, '../../typescript/node_modules'));
const fixtures = path.join(__dirname, 'fixtures');
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'emit-node-fields-'));
const ref = 'refs/stage3/99-z-correctness-emit-node-fields';
const read = (side, file) => execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`]);
const sha = (bytes) => createHash('sha256').update(bytes).digest('hex');

function put(root, file, bytes) {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, bytes);
}

function run(args, cwd) {
    const result = spawnSync(process.execPath, args, { cwd, maxBuffer: 16 * 1024 * 1024 });
    if(result.error) throw result.error;
    return result;
}

function control(snapshots) {
    const guard = path.join(scratch, 'guard');
    for(const { pin, before } of snapshots) put(guard, pin.file, before);
    assert.deepEqual(adapt(guard), { files: 2, writes: 2, owners: 2, javascriptChanging: true });
    for(const { pin, after } of snapshots) assert(fs.readFileSync(path.join(guard, pin.file)).equals(after));
    assert.equal(adapt(guard).writes, 0);
    console.log('PASS exact snapshot application and replay');

    const [{ pin, before }, second] = snapshots;
    const original = before.toString('utf8');
    const cases = [
        [
            'owner drift',
            original.replace(pin.before, pin.before.replace('export function', 'export  function')),
            /drift/,
        ],
        [
            'duplicate allocation',
            original.replace(
                'node.emitNode = {} as EmitNode;',
                'node.emitNode = {} as EmitNode; node.emitNode = {} as EmitNode;',
            ),
            /allocation sites moved or duplicated/,
        ],
        ['duplicate owner', original + '\r\n' + pin.before + '\r\n', /duplicate owner/],
        ['bare carriage return', original + '\r', /bare CR/],
        ['mixed line endings', original + (original.includes('\r\n') ? '\n' : '\r\n'), /mixed line endings/],
        ['additional LF beyond the known nodeFactory import', original, /mixed line endings/],
        ['partially applied files', original, /partially adapted files/],
    ];
    for(const [label, source, expected] of cases) {
        let secondInput = label === 'partially applied files' ? second.after : second.before;
        if(label === 'additional LF beyond the known nodeFactory import') {
            secondInput = Buffer.concat([second.before, Buffer.from('\n')]);
        }
        put(guard, pin.file, source);
        put(guard, second.pin.file, secondInput);
        assert.throws(() => adapt(guard), expected);
        assert.equal(fs.readFileSync(path.join(guard, pin.file), 'utf8'), source);
        assert(fs.readFileSync(path.join(guard, second.pin.file)).equals(secondInput));
        console.log('PASS refusal ' + label);
    }
    for(const { pin, before, after } of snapshots) {
        const declaration = (bytes) =>
            ts.transpileDeclaration(bytes.toString('utf8'), {
                fileName: pin.file,
                compilerOptions: { stripInternal: true },
            }).outputText;
        const originalDeclaration = declaration(before);
        assert(originalDeclaration.length > 0);
        assert.equal(declaration(after), originalDeclaration, pin.file + ' stripInternal declaration differs');
        console.log('PASS stripInternal ' + pin.file + ' ' + sha(originalDeclaration));
    }
}

function build(snapshots, side) {
    const root = path.join(scratch, 'compiler');
    const skipped = new Set(['.git', 'built', 'node_modules', 'tests']);
    fs.cpSync(tree, root, { recursive: true, filter: (source) => !skipped.has(path.relative(tree, source)) });
    fs.symlinkSync(install, path.join(root, 'node_modules'), 'dir');
    for(const { pin, [side]: bytes } of snapshots) {
        const finalSource = fs.readFileSync(path.join(tree, pin.file), 'utf8');
        assert.equal(finalSource.split(pin.after).length, 2, 'final owner drifted after this adapter');
        const snapshot = bytes.toString('utf8');
        const owner = pin[side];
        assert.equal(snapshot.split(owner).length, 2, 'owner missing or duplicate in snapshot');
        // The later adapters' edits outside these owners belong to both builds.
        let source = finalSource.replace(pin.after, () => owner);
        if(side === 'after' && option === '--mutant' && pin.owner === 'getOrCreateEmitNode') {
            const literal = 'node.emitNode = { flags: 0, internalFlags: 0, autoGenerate: undefined };';
            const mutant = source.replace(literal, literal.replace('flags: 0', 'flags: EmitFlags.NoComments'));
            assert.notEqual(mutant, source, 'mutant did not change source');
            source = mutant;
        }
        put(root, pin.file, source);
    }
    const result = run([path.join(install, 'hereby/bin/hereby.js'), 'local'], root);
    put(evidence, side + '-build.stdout', result.stdout);
    put(evidence, side + '-build.stderr', result.stderr);
    assert.equal(result.status, 0, side + ' Hereby build failed');
    return path.join(root, 'built/local');
}

function observe(local, side) {
    const root = path.join(evidence, side);
    const tsc = path.join(local, 'tsc.js');
    const cases = [
        ['standard', 0, '--target', 'es2022', 'main.ts'],
        ['legacy', 0, '--target', 'es2017', '--experimentalDecorators', 'main.ts'],
        ['diagnostic', 2, '--target', 'es2022', '--noEmitOnError', 'false', 'error.ts'],
    ];
    for(const [name, status, ...args] of cases) {
        const output = path.join(root, name);
        const result = run(
            [
                tsc,
                '--ignoreConfig',
                '--sourceMap',
                '--declaration',
                '--declarationMap',
                '--module',
                'commonjs',
                '--pretty',
                'false',
                '--newLine',
                'lf',
                ...args,
                '--outDir',
                output,
            ],
            fixtures,
        );
        put(output, 'stdout.txt', result.stdout);
        put(output, 'stderr.txt', result.stderr);
        assert.equal(result.status, status, side + '/' + name + ' exit status');
        const stem = name === 'diagnostic' ? 'error' : 'main';
        for(const suffix of ['.js', '.js.map', '.d.ts', '.d.ts.map']) {
            assert(fs.statSync(path.join(output, stem + suffix)).size > 0);
        }
        if(name === 'diagnostic') assert.match(result.stdout.toString(), /error TS2322:/);
        else
            assert(
                fs
                    .readFileSync(path.join(output, stem + '.js'), 'utf8')
                    .includes(name === 'standard' ? '__esDecorate' : '__decorate'),
            );
    }
    const comments = run([path.join(fixtures, 'comments.cjs'), path.join(local, 'typescript.js')], fixtures);
    put(root, 'comments/printed.js', comments.stdout);
    put(root, 'comments/stderr.txt', comments.stderr);
    assert.equal(comments.status, 0, side + ' comments fixture');
    if(side === 'before') assert.match(comments.stdout.toString(), /keep this comment/);

    const paths = fs
        .readdirSync(root, { recursive: true, withFileTypes: true })
        .filter((entry) => entry.isFile())
        .map((entry) => path.relative(root, path.join(entry.parentPath, entry.name)))
        .sort();
    const files = new Map(paths.map((file) => [file, fs.readFileSync(path.join(root, file))]));
    const manifest = paths.map((file) => sha(files.get(file)) + '  ./' + file + '\n').join('');
    put(evidence, side + '.sha256', manifest);
    return files;
}

try {
    fs.mkdirSync(evidence);
    const snapshots = pins.map((pin) => ({ pin, before: read('before', pin.file), after: read('after', pin.file) }));
    control(snapshots);
    const results = {};
    for(const side of ['before', 'after']) {
        const local = build(snapshots, side);
        results[side] = {
            files: observe(local, side),
            declaration: fs.readFileSync(path.join(local, 'typescript.d.ts')),
            bundle: sha(fs.readFileSync(path.join(local, '_tsc.js'))),
        };
        fs.rmSync(path.dirname(path.dirname(local)), { recursive: true, force: true });
    }
    const { before, after } = results;
    assert.notEqual(before.bundle, after.bundle, 'actual _tsc.js bundle did not change');
    assert(before.declaration.equals(after.declaration), 'public typescript.d.ts differs');
    console.log('PASS public typescript.d.ts ' + sha(before.declaration));
    console.log('before _tsc.js ' + before.bundle + '\nafter  _tsc.js ' + after.bundle);
    assert.deepEqual([...before.files.keys()], [...after.files.keys()], 'artifact names differ');
    const differences = [...before.files]
        .filter(([file, bytes]) => !bytes.equals(after.files.get(file)))
        .map(([file]) => file);
    assert.deepEqual(differences, [], 'paired bytes differ: ' + differences.join(', '));
    console.log('PASS ' + before.files.size + ' byte-identical artifact pairs');
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
