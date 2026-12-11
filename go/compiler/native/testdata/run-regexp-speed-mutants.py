#!/usr/bin/env python3
"""Each optimization must disagree with Node when its safety condition is broken."""
import pathlib
import subprocess
root = pathlib.Path(__file__).resolve().parents[4]
command = ['go', 'test', '-v', '-count=1', '-timeout', '90s', '-run', '^TestRegExpSearchNode$', './go/compiler/native']
mutants = [
 ('ascii-fold-not-canonicalized', 'go/internal/regexp/program_native_search.go', 'instruction.set.contains(canonicalize(character, instruction.flags)) {\n\t\t\t\tranges', 'instruction.set.contains(character) {\n\t\t\t\tranges', 1),
 ('anchor-checked-before-surrogate-rewind', 'go/compiler/native_runtime/c/regexp.c', 'if (p->anchored && at != 0)', 'if (p->anchored && start != 0)', 1),
 ('workspace-heap-block-leaked', 'go/compiler/native_runtime/c/regexp.c', 'if (frame->allocation_on_heap)\n\t\t\tfree(frame);', 'if (frame->allocation_on_heap)\n\t\t\t(void)frame;', 1),
 ('anchor-ignores-multiline', 'go/internal/regexp/program_native_search.go', 'instruction.assertion == Start && !instruction.flags.Multiline', 'instruction.assertion == Start', 1),
 ('unicode-pair-truncated', 'go/compiler/native_runtime/c/regexp.c', 'if (point > 0xffff) {', 'if (point > 0xffff && false) {', 1),
 ('first-set-drops-alternative', 'go/internal/regexp/program_native_search.go', 'primary[0] | secondary[0], primary[1] | secondary[1]', 'primary[0] | (secondary[0] & 0), primary[1] | (secondary[1] & 0)', 2),
 ('prefix-changes-literal', 'go/internal/regexp/program_native_search.go', 'prefix = append(prefix, instruction.set.ranges[0].From)', 'prefix = append(prefix, instruction.set.ranges[0].From + 1)', 1),
 ('straight-line-capture-offset', 'go/internal/regexp/program_native_search.go', 'captures[%d]=at;', 'captures[%d]=at+1;', 1),
 ('saved-captures-not-copied', 'go/compiler/native_runtime/c/regexp.c', 'memcpy(result.captures, state->captures, 2 * (p->captures + 1) * sizeof *result.captures);', 'memset(result.captures, -1, 2 * (p->captures + 1) * sizeof *result.captures);', 1),
]
for name, file, old, new, count in mutants:
 target=root/file
 original=target.read_text()
 if original.count(old)!=count: raise SystemExit(f'{name}: wrong mutation site count')
 log=pathlib.Path('/tmp')/f'regex-speed-mutant-{name}.log'
 try:
  target.write_text(original.replace(old,new))
  chosen = command if name != 'ascii-fold-not-canonicalized' else [part.replace('^TestRegExpSearchNode$', '^TestRegExpLintPatternsNode$') for part in command]
  with log.open('w') as output: result=subprocess.run(chosen,cwd=root,stdout=output,stderr=subprocess.STDOUT)
  observed=log.read_text()
  witness = 'LeakSanitizer' if name == 'workspace-heap-block-leaked' else 'DISAGREEMENT case='
  if result.returncode==0 or witness not in observed:raise SystemExit(f'{name}: NOT CAUGHT by Node results; see {log}')
  print(f'{name}: caught by {witness}; {log}',flush=True)
 finally:target.write_text(original)
