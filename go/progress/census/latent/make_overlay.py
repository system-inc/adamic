"""Build a scratch-only lower overlay. Production Lower is disabled in this binary.

Every edit of main's source finds its declaration by name across the package's files (declared.py), so a change
that moves a function or type to another file moves the edit with it.
"""
import json
import pathlib
import sys
import subprocess

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
# Importing declared beside this file must not write __pycache__ into the tree: the census overlay runs inside a
# product test, and a traced build refuses a run that writes into the tree it keys.
sys.dont_write_bytecode = True
from declared import Package, ensure_import, replace_once  # noqa: E402

repository = pathlib.Path(sys.argv[1]).resolve()
scratch = pathlib.Path(sys.argv[2]).resolve()
territory = pathlib.Path(__file__).resolve().parent
scratch.mkdir(parents=True, exist_ok=True)
replace = {}

def overlay(name, text):
    output = scratch / name.replace('/', '_')
    output.write_text(text)
    replace[str(repository / name)] = str(output)
    return output

lower = Package(repository, 'go/compiler/lower')
# The production pipeline goes: lowerTarget stops where it would start lowering the program's files, and the three
# functions only that tail reaches go with it.
lower.edit('func lowerTarget(', lambda text: text[:text.index('\tfiles := program.Files()')] +
           '\treturn nil, fmt.Errorf("latent census: measurement only; no IR output")\n}')
for pipeline in ('func lowerChecked(', 'func lowerCheckedWithCycleTypes(', 'func lowerWithElementKey('):
    lower.remove(pipeline)
lower.edit('type lowering struct {', lambda text: replace_once(text, 'type lowering struct {', 'type lowering struct {\n latentDeclarations map[int]*ast.Node\n latentReady map[int]bool\n latentAncestors map[*ast.Node]bool\n latentProgramRecordsPending bool'))
lower.replace_file(lower.declaring('type lowering struct {'),
                   ensure_import(lower.text(lower.declaring('type lowering struct {')), 'github.com/microsoft/TypeScript/tsc/shim/ast'))
# Reading a carried record fact must retain the original first-ask module-order
# effects. A separate flag travels through snapshots, so rollback restores both
# the read proofs and the need to establish them again. The record walk itself
# runs only on the disposable program probe, never on a unit.
needle = 'func (lowering *lowering) entriesProgramHasRecords() bool {'
lower.edit(needle, lambda text: replace_once(text, needle, needle + '''
 if lowering.latentProgramRecordsPending {
  lowering.latentProgramRecordsPending = false
  _, _ = lowering.moduleOrder(lowering.program.Files()[0])
 }
'''))
# The proven literal map is carried too. The original walk established module
# read proofs only for a const initializer; preserve that first-ask timing, and
# do not establish cycle proofs merely for querying an unrelated literal.
literal_needle = 'func (lowering *lowering) entriesRecordLiteral(literal *ast.Node) bool {'
lower.edit(literal_needle, lambda text: replace_once(text, literal_needle, literal_needle + '''
 if lowering.latentProgramRecordsPending {
  parent := literal.Parent
  for parent != nil && (parent.Kind == ast.KindAsExpression || parent.Kind == ast.KindParenthesizedExpression) { parent = parent.Parent }
  if parent != nil && parent.Kind == ast.KindVariableDeclaration && parent.Parent.Flags & ast.NodeFlagsConst != 0 {
   lowering.latentProgramRecordsPending = false
   _, _ = lowering.moduleOrder(lowering.program.Files()[0])
  }
 }
'''))

def rewritten(package, header, tool):
    """The file that declares header, as it stands after this script's edits, put through one of the census's Go
    rewriters, which parse it and find the declaration again; its output stands for the file from here on."""
    file = package.declaring(header)
    source = scratch / ('input_' + package.path(file).replace('/', '_'))
    source.write_text(package.text(file))
    output = scratch / ('rewritten_' + package.path(file).replace('/', '_'))
    subprocess.run(['go', 'run', *tool(source, output)], check=True, cwd=territory)
    package.replace_file(file, output.read_text())
    return file

rewritten(lower, 'func (lowering *lowering) statement(',
          lambda source, output: [str(territory / 'statement_rewrite'), str(source), str(output)])
overlay('go/compiler/lower/latent_relation_overflow.go', (territory / 'relation_overflow.go.txt').read_text())
# The relation stream's tests call the driver's own writer, so they belong to the tool package in the overlay.
overlay('go/progress/census/latent/tool/relation_overflow_test.go', (territory / 'relation_overflow_test.go.txt').read_text())
# The in-process census tests call the measurement API this overlay writes (load.LatentLoad, lower.LatentFile), which
# no build of the plain tree has, so each is kept as .go.txt and joins the package here, where that API exists.
for test in ('relation_view_cast', 'deferred_census', 'family111_census', 'family125_census', 'scoped_tail_census'):
    overlay('go/progress/census/latent/' + test + '_test.go', (territory / (test + '_test.go.txt')).read_text())
overlay('go/compiler/lower/latent_scoped_tail.go', (territory / 'scoped_tail.go.txt').read_text())
overlay('go/compiler/lower/latent_scoped_tail_test.go', (territory / 'scoped_tail_test.go.txt').read_text())
overlay('go/compiler/lower/latent_pass_ledger.go', (territory / 'pass_ledger.go.txt').read_text())
overlay('go/compiler/lower/latent_full.go', (territory / 'full.go.txt').read_text())
overlay('go/compiler/lower/latent_units.go', (territory / 'units.go.txt').read_text())
overlay('go/compiler/lower/latent_witness.go', (territory / 'witness.go.txt').read_text())
overlay('libraries/cohere/libraries/typescript_go/tsc/internal/checker/latent_witness.go', (territory / 'witness_checker.go.txt').read_text())
overlay('go/compiler/lower/latent_witness_test.go', (territory / 'witness_test.go.txt').read_text())
# Execute the deferred-probe guard against main's real preflight and state copier.
overlay('go/compiler/lower/latent_deferred_probe_test.go', (territory / 'deferred_probe_test.go.txt').read_text())
# Compile the tested recorder into the overlay, including per-ref source snapshots.
for timing in sorted((territory / 'timing').glob('*.go')):
    if not timing.name.endswith('_test.go'):
        overlay('go/compiler/lower/latent_timing_' + timing.name, timing.read_text().replace('package timing', 'package lower', 1))
overlay('go/compiler/lower/latent_replay.go', (territory / 'replay.go.txt').read_text())

# Parse the exact refusal function and its visitor scopes; fail on unsupported shapes.
refusals = rewritten(lower, 'func (lowering *lowering) refuse(',
                     lambda source, output: [str(territory / 'refusal_rewrite/cmd'), '-input', str(source), '-output', str(output)])
# Capture the exact syntax visitor node, rather than guessing from a shared token.
refusal_source = lower.text(refusals)
for binding in ('found', 'contractError'):
    old = '\t\t\tlatentRecord(' + binding + ')\n'
    new = '\t\t\tlatentRecordNode(' + binding + ', node)\n'
    assert refusal_source.count(old) == 1, ('refusal visitor identity', binding)
    refusal_source = refusal_source.replace(old, new)
for visitor, phase in [('contracts', 'contract_scan'), ('visit', 'refusal_scan')]:
    entry = visitor + ' = func(node *ast.Node) (latentStop bool) {'
    assert refusal_source.count(entry) == 1
    refusal_source = refusal_source.replace(entry, entry + '\n latentProgressScan(node, "' + phase + '")')
lower.replace_file(refusals, refusal_source)
# Keep all checker diagnostics and populated roots, but expose them only to measurement.
loader = Package(repository, 'go/compiler/load')
loader.edit('type Program struct {', lambda text: replace_once(text, 'type Program struct {', 'type Program struct {\n latentRoots []*ast.SourceFile\n latentSites []*ast.Diagnostic\n latentDiagnostics []string'))
loader.replace_file(loader.declaring('type Program struct {'),
                    ensure_import(loader.text(loader.declaring('type Program struct {')), 'github.com/microsoft/TypeScript/tsc/shim/ast'))
loader.edit('func load(', lambda text: replace_once(replace_once(text, 'return nil, &CheckError{Diagnostics: diagnostics}', 'loaded.latentDiagnostics = diagnostics'),
                                                    '\treturn loaded, nil', '\tloaded.latentRoots = append([]*ast.SourceFile{}, loaded.files...)\n\treturn loaded, nil'))
loader.edit('func (program *Program) diagnostics(', lambda text: replace_once(text, 'formatted := make([]string, 0, len(all))', 'program.latentSites = all\n formatted := make([]string, 0, len(all))'))
# Rename the permissive API; ordinary Load and LoadOverlay cannot expose rejected programs.
loader.edit('func Load(paths []string)', lambda text: replace_once(text, 'func Load(paths []string)', 'func LatentLoad(paths []string)'))
loader.edit('func LoadOverlay(paths []string, overlay map[string]string)', lambda text: replace_once(text, 'func LoadOverlay(paths []string, overlay map[string]string)', 'func latentLoadOverlay(paths []string, overlay map[string]string)'))
loader_file = loader.append('func LatentLoad(paths []string)', '\nfunc Load(paths []string) (*Program, error) { return nil, fmt.Errorf("latent census: measurement loader only; no output path") }\nfunc LoadOverlay(paths []string, overlay map[string]string) (*Program, error) { return Load(paths) }\n')
loader.replace_file(loader_file, ensure_import(loader.text(loader_file), 'fmt'))
for file in sorted(loader.edited):
    overlay(loader.path(file), loader.text(file))
overlay('go/compiler/load/latent_hook.go', (territory / 'load.go.txt').read_text())
# Direct sibling calls need signatures, not sibling bodies. Prepare signatures lazily.
needle = 'func (lowering *lowering) callFunction(call *ast.CallExpression, function int) (ir.Expression, error) {'
lower.edit(needle, lambda text: replace_once(text, needle, needle + '\n if err := lowering.latentSignature(function); err != nil { return nil, err }'))
value_needle = 'func (lowering *lowering) functionValue(node *ast.Node, target int) (ir.Expression, error) {'
lower.edit(value_needle, lambda text: replace_once(text, value_needle, value_needle + '\n if err := lowering.latentSignature(target); err != nil { return nil, err }'))

# A named sort comparator reads the same lazily prepared record as a call or value.
sort_header = 'func (lowering *lowering) arraySort(node *ast.Node, array ir.Expression, element ir.Type) (ir.Expression, bool, error) {'
sort_read = '\n\tdeclared := lowering.result.Functions[function]\n'
lower.edit(sort_header, lambda body: replace_once(body, sort_read, '\n if err := lowering.latentSignature(function); err != nil { return nil, true, err }' + sort_read, 'arraySort named comparator signature read'))
signed_needle = 'lowering.signed[index] = signed{this: this, defaults: defaults, patterns: patterns}'
lower.edit('func (lowering *lowering) implementationSignature(', lambda text: replace_once(text, signed_needle, signed_needle + '\n if lowering.latentReady == nil { lowering.latentReady = map[int]bool{} }; lowering.latentReady[index] = true'))
# Generic dependency instantiations must also obey body skip policy.
function_needle = 'func (lowering *lowering) lowerFunction(index int, declaration *ast.Node, this int) error {'
lower.edit(function_needle, lambda text: replace_once(text, function_needle, function_needle + '\n if !latentSpeculativeEnabled() && len(lowering.latentBodyDiagnostics(declaration.Body())) > 0 { return &LatentDependencySkipped{Where:lowering.program.Where(declaration)} }'))
# Record actual body entry within a fully mapped concrete generic call. The
# ledger is run-owned, so per-statement state rollback cannot erase a witness.
lower.edit(function_needle, lambda text: replace_once(text, function_needle, function_needle + '\n if latentConcreteCallDepth > 0 && latentInstantiated != nil { latentInstantiated[lowering.program.Where(declaration)] = true; latentRecordInstantiation(lowering.program.Where(declaration)) }'))
request_entry = 'func (lowering *lowering) instantiateFunctionSignature(\n\tcall *ast.Node,\n\tdeclaration *ast.Node,\n\tresolved *checker.Signature,\n) (int, error) {'
def instantiate(generic):
    """instantiateFunctionSignature split in two: the request, then its body taking an override of the types."""
    generic = replace_once(generic, request_entry, request_entry + '''
 return lowering.instantiateFunctionWithArguments(call, declaration, resolved, nil)
}
func (lowering *lowering) instantiateFunctionWithArguments(call *ast.Node, declaration *ast.Node, resolved *checker.Signature, override map[*checker.Type]*checker.Type) (int, error) {
 lowering.latentInstantiationRequest(call, declaration)''')
    instance_types = '\tconcreteTypes := lowering.instanceTypes(declaration, target, resolved)'
    generic = replace_once(generic, instance_types, ''' concreteTypes := override
 if concreteTypes == nil {
  concreteTypes = lowering.instanceTypes(declaration, target, resolved)
 }''')
    entry = 'if lowerFunctionError := lowering.lowerFunction(index, declaration, -1); lowerFunctionError != nil {'
    return replace_once(generic, entry, '''concreteWitness := len(concreteTypes) == len(declaration.TypeParameters())
for _, concrete := range concreteTypes { if concrete.Flags() & checker.TypeFlagsTypeParameter != 0 { concreteWitness = false } }
outerConcreteDepth := latentConcreteCallDepth
outerInstantiation := latentConcreteInstantiation
latentConcreteInstantiation = nil
if concreteWitness {
 arguments := []*checker.Type{}
 for _, parameter := range declaration.TypeParameters() { arguments = append(arguments, concreteTypes[lowering.checker.GetTypeAtLocation(parameter.Name())]) }
 latentConcreteInstantiation = &latentRawInstantiation{unit:latentFindingOwner,callSite:lowering.program.Where(call),checker:lowering.checker,arguments:arguments}
}
defer func() { latentConcreteInstantiation = outerInstantiation }()
if concreteWitness { latentConcreteCallDepth++ } else { latentConcreteCallDepth = 0 }
defer func() { latentConcreteCallDepth = outerConcreteDepth }()
''' + entry, 'generic body entry hook')

lower.edit('func (lowering *lowering) instantiateFunctionSignature(', instantiate)
local_read = 'local, isLocal := lowering.locals[symbol]'
lower.edit('func (lowering *lowering) localOf(', lambda text: replace_once(text, local_read, 'if latentFullEnabled() { lowering.latentLexicalLocal(identifier, symbol) }\n' + local_read))

hook = (territory / 'lower.go.txt').read_text()
if lower.declares('func (lowering *lowering) enumLocal('):
    # An enum's binding is registered wherever lowering builds its object: every ordinary enum, and, where
    # the compiler builds a const enum's object where it's reached (#52zja36), a const enum too. A unit has
    # no entry to walk for reach, so enumObjectBuilt fails closed to built there, as the whole program's
    # own reach would for tsc's 19 debug.ts casts. Before that, no const enum had a binding.
    built = '!ast.HasSyntacticModifier(node, ast.ModifierFlagsConst)'
    if lower.declares('func (lowering *lowering) enumObjectBuilt(declaration *ast.Node) (bool, error)'):
        built = 'func() bool { built, err := l.enumObjectBuilt(node); return err == nil && built }()'
    hook = hook.replace('// LATENT_ENUM_REGISTRATION', """case ast.KindEnumDeclaration:
        if """ + built + """ {
            func() {
                defer func() { _ = recover() }()
                if local, err := l.enumLocal(node); err == nil { l.result.Locals[local].Global = true }
            }()
        }""")
overlay('go/compiler/lower/latent_hook.go', hook)
overlay('go/progress/census/latent/tool/main.go', (territory / 'main.go.txt').read_text())
overlay('go/progress/census/latent/tool/witness_output.go', (territory / 'witness_output.go.txt').read_text())
overlay('go/progress/census/latent/replay/worker/main.go', (territory / 'replay/main.go.txt').read_text())
# Main resolves signature returns inside signature rather than signatureReturn.
# Adapt the scratch hook while leaving production source unchanged.
if not lower.declares('func (lowering *lowering) signatureReturn('):
    signature = 'func (lowering *lowering) signature(index int, declaration *ast.Node, this int) error {'
    lower.edit(signature, lambda text: replace_once(text, signature, signature.replace(' signature(', ' latentMainSignatureRaw(')))
    lower.append('func (lowering *lowering) latentMainSignatureRaw(',
                 '\nfunc (lowering *lowering) signature(index int, declaration *ast.Node, this int) error { return lowering.signatureReturn(index, declaration, this, nil) }\n'
                 '\nfunc (lowering *lowering) signatureReturn(index int, declaration *ast.Node, this int, returns *checker.Type) error { return lowering.latentMainSignatureRaw(index, declaration, this) }\n')
    signature_file = lower.declaring('func (lowering *lowering) latentMainSignatureRaw(')
    lower.replace_file(signature_file, ensure_import(lower.text(signature_file), 'github.com/microsoft/TypeScript/tsc/shim/checker'))
# Speculative wrappers are emitted only into the existing guarded overlay.
for signature, renamed, wrapper in [
    ('func (lowering *lowering) declareLocal(name *ast.Node) (int, error) {', 'latentDeclareLocalRaw',
     '\nfunc (lowering *lowering) declareLocal(name *ast.Node) (int,error) { return lowering.latentSpecDeclareLocal(name) }\n'),
    ('func (lowering *lowering) expression(node *ast.Node) (ir.Expression, error) {', 'latentExpressionRaw',
     '\nfunc (lowering *lowering) expression(node *ast.Node) (ir.Expression,error) { return lowering.latentSpecExpression(node) }\n'),
    ('func (lowering *lowering) signatureReturn(index int, declaration *ast.Node, this int, returns *checker.Type) error {', 'latentSignatureReturnRaw',
     '\nfunc (lowering *lowering) signatureReturn(index int, declaration *ast.Node, this int, returns *checker.Type) error { return lowering.latentSpecSignatureReturn(index,declaration,this,returns) }\n'),
]:
    name = signature[len('func (lowering *lowering) '):signature.index('(', len('func (lowering *lowering) '))]
    lower.edit(signature, lambda text, signature=signature, name=name, renamed=renamed: replace_once(text, signature, signature.replace(' ' + name + '(', ' ' + renamed + '(')))
    lower.append('func (lowering *lowering) ' + renamed + '(', wrapper)
overlay('go/compiler/lower/latent_piece.go', (territory / 'piece.go.txt').read_text())
# Unassigned selected-file bodies are never lowered by generic dependency calls.
pending = '\tpending := lowering.signed[index]'
lower.edit('func (lowering *lowering) lowerImplementation(', lambda text: replace_once(text, pending, '\tif latentPieceSkipBody(declaration) { return nil }\n if latentFindingOwner != lowering.program.Where(declaration) { if stop := lowering.latentDeferredStop(declaration); stop != nil { return &latentDeferredFailure{cause: stop} } }\n' + pending))
overlay('go/compiler/lower/latent_progress.go', (territory / 'progress.go.txt').read_text())
overlay('go/compiler/lower/latent_speculative.go', (territory / 'speculative.go.txt').read_text())

for file in sorted(lower.edited):
    overlay(lower.path(file), lower.text(file))
# Generate typed snapshots of all lowering-owned state from the overlay's own lowering struct, wherever go/compiler/lower
# declares it; unknown shapes fail loudly.
state_output = scratch / 'internal_lower_latent_state.go'
subprocess.run(['go', 'run', str(territory / 'state_copy'), str(repository),
                replace[str(repository / lower.path(lower.declaring('type lowering struct {')))], str(state_output)],
               check=True, cwd=territory)
replace[str(repository / 'go/compiler/lower/latent_state.go')] = str(state_output)

# Clean imports after every rewrite, including files subsequently extended above.
subprocess.run(['go', 'run', str(territory / 'import_clean'),
                *sorted(set(replace.values()) - {''})], check=True, cwd=territory)

(scratch / 'overlay.json').write_text(json.dumps({'Replace': replace}, indent=2) + '\n')
# lower's own tests call entry points the overlay removes, so lower's test binary is built over this one, where the only
# tests of lower are the overlay's.
own_tests = {str(test): '' for test in (repository / 'go/compiler/lower').glob('*_test.go') if str(test) not in replace}
(scratch / 'overlay-tests.json').write_text(json.dumps({'Replace': {**replace, **own_tests}}, indent=2) + '\n')
print(scratch / 'overlay.json')
