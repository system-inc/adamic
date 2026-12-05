'use strict';
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const rule = require('./arrow-function-name.json');

const digest = (text) => crypto.createHash('sha256').update(text).digest('hex');

function plan(text) {
    assert.equal(ts.version, '6.0.3');
    const source = ts.createSourceFile(rule.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, rule.file);
    const owners = source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === rule.owner);
    assert.equal(owners.length, 1, 'exactly one top-level ArrowFunction interface');
    const members = owners[0].members.filter((node) => ts.isPropertySignature(node) && node.name.text === rule.key);
    assert.equal(members.length, 1, 'exactly one ArrowFunction.name property signature');
    const member = members[0];
    const spelling = member.getText(source);
    const state = ['before', 'after'].find(
        (key) => spelling === rule[key] && digest(spelling) === rule[key + 'Sha256'],
    );
    assert(state, 'ArrowFunction.name member text drift');
    assert.equal(digest(rule.after), rule.afterSha256, 'ArrowFunction.name replacement hash');
    const result = text.slice(0, member.getStart(source)) + rule.after + text.slice(member.end);
    return { text: result, files: Number(result !== text), state };
}

function apply(tree) {
    const file = path.join(tree, rule.file);
    const before = fs.readFileSync(file, 'utf8');
    const result = plan(before);
    assert.equal(fs.readFileSync(file, 'utf8'), before, 'concurrent source change');
    if(result.files) fs.writeFileSync(file, result.text);
    console.log(JSON.stringify({ owner: rule.owner, member: rule.key, files: result.files }));
    return result;
}

module.exports = { plan, apply, rule };
