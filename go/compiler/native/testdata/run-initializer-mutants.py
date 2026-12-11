#!/usr/bin/env python3
"""Outlining regressions, each isolated with a Go source overlay."""
import json, os, subprocess, tempfile
from pathlib import Path
root = Path(__file__).resolve().parents[4]
mutants = [
 ('untyped-brace-assignment','emitter_outline.go','if local.braced {','if false && local.braced {','TestInitializerBraceLiteralsCrossChunks'),
 ('split-argument-buffer','emitter_outline.go','token.text == "[" && index > 0','token.text == "unused_array_token" && index > 0','TestInitializerAggregateBuffers'),
 ('missing-auxiliary-type','emitter_outline.go',' "adamic_view_union_value",','','TestInitializerAuxiliaryValueTypes'),
 ('missing-value-type','emitter_outline.go','"adamic_typed_array", ','','TestInitializerEveryValueType'),
 ('split-control-flow','emitter_outline.go','case "if", "for", "while", "do", "goto", "return":','case "unused_control_token":','TestInitializerFlatBoundaries'),
 ('unbounded-chunks','emitter_outline.go','const initializerChunkStatements = 128','const initializerChunkStatements = 1000000','TestInitializerUnitOwnership'),
 ('inline-helpers','emitter_outline.go','const initializerAttribute = " __attribute__((noinline))"','const initializerAttribute = ""','TestInitializerStorageSplit'),
 ('reverse-modules','emitter_outline.go','for partIndex, indexes := range modules {','for reverse := range modules {\n partIndex := len(modules)-1-reverse\n indexes := modules[partIndex]','TestInitializerStorageSplit'),
 ('unowned-global','units.go','{{"state.c", state.String()}}','{{"wrong.c", state.String()}}','TestInitializerUnitOwnership'),
 ('swap-chunks','emitter_outline.go','for _, index := range indexes {\n\t\t\tvar arguments []string','for chunkPosition := range indexes {\n index := indexes[chunkPosition]\n if chunkPosition == 0 && len(indexes)>1 { index=indexes[1] } else if chunkPosition == 1 { index=indexes[0] }\n var arguments []string','TestInitializerChunkOrder'),
 ('early-root-release','emitter_outline.go','definitions.WriteString("}\\n\\n")','for _, parameter := range parameters { if types[parameter] == "adamic_array *" { fmt.Fprintf(&definitions, "adamic_release(*%s);\\n", parameter) } }; definitions.WriteString("}\\n\\n")','TestInitializerCrossModuleRoot'),
]
# Global readiness writes are the placement proof; erase only that proof.
selected = os.environ.get('ADAMIC_INITIALIZER_MUTANTS', '').split(',')
with tempfile.TemporaryDirectory(prefix='initializer-mutants-') as d:
 for name, file, before, after, test in mutants:
  if selected != [''] and name not in selected: continue
  path=root/'go/compiler/native'/file
  source=path.read_text()
  if before not in source: raise RuntimeError('anchor '+name)
  mutation=Path(d)/(name+'.go.txt'); mutation.write_text(source.replace(before,after,1))
  overlay=Path(d)/'overlay.json'; overlay.write_text(json.dumps({'Replace':{str(path):str(mutation)}}))
  log=Path(os.environ.get('ADAMIC_INITIALIZER_MUTANT_LOG_DIR', '/tmp'))/('initializer-mutant-'+name+'.log')
  with log.open('w') as out:
   result=subprocess.run(['go','test','-overlay='+str(overlay),'./go/compiler/native','-run','^'+test+'$','-count=1','-timeout=55s','-v'],cwd=root,stdout=out,stderr=subprocess.STDOUT,timeout=58)
  text=log.read_text()
  if result.returncode==0 or '--- FAIL: '+test not in text or '[build failed]' in text: raise RuntimeError(name+' not caught: '+text)
  print(name+' caught by '+test,flush=True)
