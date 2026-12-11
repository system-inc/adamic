# Draft 90: internal undefined returns

Some records this page links were removed Dec 3 as dead evidence; they are in git history at adamic/language/adapt/90-void-widening/proofs/.

Records this page linked were removed from the tree on Dec 7 and are kept in git history before that date.

The separate compiler-owned source scan finds 116 sites. This draft removes 111,
leaving four open-hook findings and the unclassified noop timer fallback. It
changes 69 return annotations in seven compiler files. The requested complete
full latent comparison is **blocked**, so this is not a completed landing proof.
See [the census report](../../../../go/progress/census/void-widening/README.md) for the limits and
the per-site table.

Run `node adapt.cjs <tree>`. Stock TypeScript 6.0.3 resolves every target signature.
Owner function hashes, owner-relative declaration positions, lines and return
types reject changed targets. All guards and full-file transpile comparisons run before any write.
A second run writes zero files. targets.json records every original declaration
and exact replacement. Explicit void becomes undefined; inferred void gains an
undefined return annotation. Existing local parser callback assertions are
refined to the same checked type. Single-parameter forwarding arrows keep their
runtime parameter spelling and infer undefined from the refined callees.

Every edited implementation and required returned-call dependency is checked by
stock TypeScript. The compiler-project comparison stays 140 to 140 diagnostics,
with none introduced. A new number/string assignment mutant adds exactly TS2322,
140 to 141. The complete upstream compiler, harness and test build exits 0.

Every edited file emits byte-identical transpileModule JavaScript with comments
retained and removed. A runtime-statement mutant in each of the seven files is
caught by that byte comparison. All ten built JavaScript artifacts and both
public declaration artifacts also match the unchanged control byte for byte.
Public typescript.d.ts remains 11,449 lines and the existing 223 sanctioned API
declarations are unchanged. No public signature, harness source, sanctioned API
manifest, internal/ file or other adaptation is edited.

The full numbered apply exits 0. Its generated patch-set row is
`90-void-widening | 7 | 66 | 66`; 69 annotations share 66 source lines. Its 746
source files are byte-identical to the isolated checked/built tree, and a rerun
writes zero files. apply discovers the directory automatically, so the checked-in
patch-set table does not need a dispatch change.

The instrumented full Node corpus reports 106,366 passing, one existing API
baseline failure and zero pending, exactly like the uninstrumented control.
Both actual baseline.diff files are identical, SHA-256
`5333568a661aea24fc8af3149e9f4d2dfca70731842461c677f385b092adc4f0`.
Counters only wrap the two excluded open-hook calls, preserve their values, and
have a caught increment-removal mutant. The uninstrumented runtime artifacts
are separately byte-identical to the control.

The source-scan comparison is 116 to 5 Refused sites; its 26 structural-depth
NotYet findings are unchanged. There is no new finding from that check. Restoring
bindFunctionOrConstructorType to void returns exactly binder.ts:2995:24, five to
six in the whole-source scan. A separate full-mode binder-root control also
changes zero to one. The planted new-site mutant changes the whole-source scan
116 to 117 at core.ts:2601:50, with the full-mode core-root control zero to one.
These do not replace the missing complete full latent before/after comparison
or prove no new refusal from every other compiler check.

The moved-declaration mutant is caught before writing. Seven erasure mutants,
the moved-declaration mutant and the TS2322 mutant pass their intended controls.
All mutations are confined to scratch and restored in finally blocks.

The excluded noop declaration has an empty body, but globally retyping it breaks
four harness/test type checks. No permitted checked repair preserving the full
tree has been established. The two patcher registries accept external callbacks;
Node witnesses return 42 and 17 and stop forEach early. Those remain findings.
The full latent measurement blocker, not a public API ruling, prevents an exact
full-census clearance claim for this draft.

Commands used /workspace/adamic-tools/env.sh and stock TypeScript from
adamic/language/api/node_modules. All test output went to logs:

```sh
NODE_PATH=/workspace/adamic/adamic/language/api/node_modules VOID_WIDENING_COMPILER_HELPER=/workspace/adamic/adamic/language/adapt/47-host-errors/adapt.cjs timeout 180 node /workspace/wks9251-scratch/adapt.cjs /workspace/wks9251-scratch/adapter-proof > /tmp/wks9251-adapter-first.log 2>&1
NODE_PATH=/workspace/adamic/adamic/language/api/node_modules VOID_WIDENING_COMPILER_HELPER=/workspace/adamic/adamic/language/adapt/47-host-errors/adapt.cjs timeout 180 node /workspace/wks9251-scratch/adapt.cjs /tmp/wks9251-after > /tmp/wks9251-adapter-idempotence.log 2>&1
# In /tmp/wks9251-after:
timeout 300 npm run build > /tmp/wks9251-after-build-final.log 2>&1
# In /workspace/adamic, with TMPDIR=/workspace/wks9251-scratch/tmp:
ADAMIC_TYPESCRIPT_SOURCE=/tmp/adamic-gate/stage3-meter.0XrKU8/upstream timeout 840 bash adamic/language/apply.sh /workspace/wks9251-scratch/applied90 > /tmp/wks9251-apply90.log 2>&1
NODE_PATH=/workspace/adamic/adamic/language/api/node_modules timeout 180 node adamic/language/adapt/90-void-widening/adapt.cjs /workspace/wks9251-scratch/applied90 > /tmp/wks9251-apply90-rerun.log 2>&1
```

The implementation was exercised at its scratch path before being copied into
this directory. The copied implementation is byte-identical. Compressed logs and
structured proof results are retained under proofs/. No complete Adamic Go gate
or native tsc execution is claimed for these external-source type annotations.

The pins are owner-scoped so an adaptation can edit an unrelated function in the
same file without invalidating this contract. `proofs/owner-contract.cjs` tests
foreign edits and changed owners in every formerly pinned file, before and after
application, including zero-write reruns with unchanged bytes and timestamps.
Run it with `NODE_PATH=adamic/language/api/node_modules node proofs/owner-contract.cjs
BEFORE AFTER SCRATCH`, using this adaptation's official apply snapshots.

The earlier bounded evidence under proofs/owner-scoped
was recorded on main `e4c3a1632aa33563574178f359dec4e44c78374f`; its oracle
evidence is retained unchanged. The current change is based on
`9295787a403578ffd8762fb0e29cee61035285f6` from
`typescript/adapt32-directory-exists`. Adaptation 91 is inherited unchanged
from that branch. Fresh rebase validation is recorded under
proofs/owner-scoped/rebased, using that branch's
own adapted product as the control, including its utilities.ts declaration edit.

`proofs/owner-proof.py MAIN_PRODUCT NEW_SCRATCH VOID_SCANNER` replays the
checker, source scan, mutants and two fresh builds from the official before
snapshot. Build VOID_SCANNER with 91's existing overlay commands.
owner-proof-results.json records 140/140/141
diagnostics, 116/5 source-scan findings, both scan mutants, seven erasure
mutants and 12 byte-identical built artifacts. This remains a void-only source
scan, with no claim about a complete full latent census.

The inventory on this base has nine whole-file adaptation/file pairs: seven in
90, one in 92 and one in 93. This commit changes only those three directories;
91's owner-scoped implementation belongs to the base branch. No whole-file
adapter hash assertions remain after this change.

The rebased run passes the contract fixtures before and after application,
including foreign edits that shift lines, changed-owner refusals and zero-write
reruns. All 81,504 product files (746 under src) match the pending branch's own
adapted tree, excluding Git metadata. Shard generation and the serial lane Go
checks pass. The oracle shards are not repeated because the product bytes match.
