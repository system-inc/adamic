#!/usr/bin/env python3
"""Each isTTY boundary has a focused red test; overlays never change the tree."""
import json
import pathlib
import subprocess
import tempfile

root = pathlib.Path(__file__).resolve().parents[4]
cases = [
    ('false-off-tty', 'go/compiler/native/emitter_library_node_fs_file.go',
     'code = "adamic_host_stdout_is_tty()"',
     'code = "(adamic_maybe_boolean){true, false}"',
     './go/tests/oracle', 'TestStdoutIsTtyMatchesNodeOnPipe', 'backend 1, pipe: stdout differs'),
    ('admit-stderr', 'go/compiler/lower/lowering_library_node_host.go',
     'l.nodeLibraryMember(node.AsPropertyAccessExpression().Expression) == "node:process.Process.stdout"\n}',
     '(l.nodeLibraryMember(node.AsPropertyAccessExpression().Expression) == "node:process.Process.stdout" || l.nodeLibraryMember(node.AsPropertyAccessExpression().Expression) == "node:process.Process.stderr")\n}',
     './go/compiler/lower', 'TestNodeStdoutIsTtyRefusesOtherStreams', 'got <nil>'),
    ('admit-write', 'go/compiler/lower/lowering_library_node_host.go',
     'if ast.IsAssignmentTarget(outer) {\n\t\treturn lowering.notYet(\n\t\t\tnode,\n\t\t\tname+" written',
     'if false && ast.IsAssignmentTarget(outer) {\n\t\treturn lowering.notYet(\n\t\t\tnode,\n\t\t\tname+" written',
     './go/compiler/lower', 'TestNodeStdoutIsTtyRefusesMutation', 'got <nil>'),
]
for name, file, before, after, package, test, reason in cases:
    source = root / file
    text = source.read_text()
    # The receiver spelling also occurs in write's recognizer. Restrict this
    # mutant to the isTTY function, leaving stdout.write's admission unchanged.
    if name == 'admit-stderr':
        start = text.index('func (l *lowering) nodeStdoutIsTTYMember(')
        end = text.index('\nfunc ', start + 1)
    else:
        start, end = 0, len(text)
    part = text[start:end]
    if part.count(before) != 1:
        raise SystemExit(f'{name}: mutation must match exactly once')
    mutated = text[:start] + part.replace(before, after, 1) + text[end:]
    with tempfile.TemporaryDirectory(prefix='stdout-istty-mutant-') as tmp:
        replacement = pathlib.Path(tmp) / source.name
        replacement.write_text(mutated)
        overlay = pathlib.Path(tmp) / 'overlay.json'
        replacements = {str(source): str(replacement)}
        if name == 'admit-write':
            # Give the unsafe compiler a setter, so its generic process-object
            # refusal cannot mask removal of the read-only boundary. With the
            # guard intact this setter is unreachable; prove that control too.
            assignment = root / 'go/compiler/lower/lowering_assignments.go'
            setter = assignment.read_text()
            anchor = 'target := ast.SkipParentheses(binary.Left)'
            if setter.count(anchor) != 1:
                raise SystemExit('write admission anchor drifted')
            setter = setter.replace(anchor, anchor + '''\n if lowering.nodeStdoutIsTTYMember(target) && binary.OperatorToken.Kind == ast.KindEqualsToken {
  value, err := lowering.expression(binary.Right)
  return []ir.Statement{ir.Evaluate{Value:value}}, err
 }''')
            setter_file = pathlib.Path(tmp) / 'lowering_assignments.go'
            setter_file.write_text(setter)
            overlay.write_text(json.dumps({'Replace': {str(assignment): str(setter_file)}}))
            control = subprocess.run(['go', 'test', '-json', '-overlay', str(overlay), package,
                '-count=1', '-p', '1', '-parallel', '1', '-timeout', '2m', '-run', '^' + test + '$'],
                cwd=root, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=180, text=True)
            print(control.stdout, end='', flush=True)
            if control.returncode != 0:
                raise SystemExit('read-only guard did not block the unsafe setter control')
            print('control: unsafe setter stays unreachable with the guard intact', flush=True)
            replacements[str(assignment)] = str(setter_file)
        overlay.write_text(json.dumps({'Replace': replacements}))
        command = ['go', 'test', '-json', '-overlay', str(overlay), package,
                   '-count=1', '-p', '1', '-parallel', '1', '-timeout', '2m', '-run', '^' + test + '$']
        result = subprocess.run(command, cwd=root, stdout=subprocess.PIPE,
                                stderr=subprocess.STDOUT, timeout=180, text=True)
        print(result.stdout, end='', flush=True)
        events = []
        for line in result.stdout.splitlines():
            try:
                events.append(json.loads(line))
            except ValueError:
                pass
        output = ''.join(row.get('Output', '') for row in events)
        red = any(row.get('Test') == test and row.get('Action') == 'fail' for row in events)
        if result.returncode != 1 or reason not in output or not red:
            raise SystemExit(f'{name}: {test} did not catch its boundary mutant')
        print(f'caught: {name}: {test}', flush=True)
