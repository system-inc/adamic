'use strict';
const fs = require('fs'),
    path = require('path'),
    os = require('os'),
    assert = require('assert/strict'),
    a = require('./adapt.cjs');
const source = fs.readFileSync(path.join(process.argv[2], 'src/compiler/sys.ts'), 'utf8').replace(/\r\n/g, '\n');
assert(!a.locate(source).adapted);
const root = fs.mkdtempSync(path.join(os.tmpdir(), 'writer-removal-contract-')),
    file = path.join(root, 'src/compiler/sys.ts');
fs.mkdirSync(path.dirname(file), { recursive: true });
const p = a.owners[0],
    results = [];
function seed(t) {
    fs.writeFileSync(file, t);
}
function snap() {
    return [fs.readFileSync(file), String(fs.statSync(file, { bigint: true }).mtimeNs)];
}
function refused(name, t) {
    seed(t);
    const b = snap();
    assert.throws(() => a.adapt(root));
    assert.deepEqual(snap(), b);
    results.push(name);
}
try {
    for(const eol of ['\n', '\r\n']) {
        seed(source.replace(/\n/g, eol));
        assert.equal(a.adapt(root).files, 1);
        const b = snap();
        assert.equal(a.adapt(root).files, 0);
        assert.deepEqual(snap(), b);
        assert.equal(a.rewrite(root, true).files, 1);
        assert(fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n').includes(p.captured));
        const c = snap();
        assert.equal(a.rewrite(root, true).files, 0);
        assert.deepEqual(snap(), c);
        assert.equal(a.adapt(root).files, 1);
    }
    refused('owner drift', source.replace(p.before, p.before.replace('{', '{/* drift */')));
    refused('duplicate', source + '\n' + p.before);
    refused('moved', source.replace(p.before, 'namespace moved {\n' + p.before + '\n}'));
    refused(
        'half capture',
        source.replace(
            'const originalWriteFile = sys.writeFile;',
            'const originalWriteFile = writeFileView.writeFile;',
        ),
    );
    refused('doc drift', source.replace(p.doc, p.doc.replace('@internal', '@internal changed')));
    refused('orphaned doc', source.replace(p.before, ''));
    refused('mixed endings', source.replace('\n', '\r\n'));
    seed(source + '\nfunction foreignWriterMarker(){return 1;}\n');
    a.adapt(root);
    assert(fs.readFileSync(file, 'utf8').includes('foreignWriterMarker'));
    console.log(
        JSON.stringify({
            LF: true,
            CRLF: true,
            zeroWriteReplay: true,
            restoresLandedCaptureOnly: true,
            refusals: results,
            foreignEditPreserved: true,
        }),
    );
}
finally {
    fs.rmSync(root, { recursive: true, force: true });
}
