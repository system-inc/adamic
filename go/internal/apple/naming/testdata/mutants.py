# Not parallel: mutates implementation files; run alone in this checkout.
from pathlib import Path
import subprocess
import json
root=Path('go/internal/apple/naming')
mutants=[
 ('omit-needless-words','swift.go','base, labels = omitNeedlessWords(base, labels, declaration)','// mutant: leave needless type words in place','TestDocumentationFixtures'),
 ('enum-one-character-too-many','swift.go','base = strings.TrimPrefix(declaration.Name, prefix)','if len(prefix) < len(declaration.Name) {prefix = declaration.Name[:len(prefix)+1]}\n\t\tbase = strings.TrimPrefix(declaration.Name, prefix)','TestDocumentationFixtures'),
 ('url-left-uppercase','words.go','w = strings.ToLower(w)','if w == "URL" {ws[index] = w; continue}\n\t\tw = strings.ToLower(w)','TestNamesAndWordBoundaries'),
 ('collision-accepted','naming.go','if other, exists := surface.Reverse[key]; exists {','if other, exists := surface.Reverse[key]; exists && false {','TestCollisionsAreRejected'),
 ('namespace-ns-retained','words.go','[]string{"NS", "UI", "CG", "CF", "CA", "AV"}','[]string{"UI", "CG", "CF", "CA", "AV"}','TestDocumentationFixtures'),
 ('rectangle-not-expanded','words.go','"rect": "Rectangle"','"rect": "Rect"','TestNamesAndWordBoundaries'),
 ('positional-moved-to-options','naming.go','layout.Positional = append(layout.Positional, arg)','layout.Options = append(layout.Options, arg)','TestArgumentLayout'),
 ('parameter-index-shifted','naming.go','Index: index, SwiftLabel: label','Index: index+1, SwiftLabel: label','TestArgumentLayout'),
 ('unspecified-nullability-dropped','naming.go','((pointer || t.Reference) && t.Nullability == Unspecified)','false','TestTypeMapping'),
 ('swift-name-ignored','swift.go','if explicitName(declaration) != "" {','if explicitName(declaration) != "" && false {','TestDocumentationFixtures'),
 ('refinement-marker-lost','swift.go','if declaration.RefinedForSwift {','if declaration.RefinedForSwift && false {','TestErrorsAndMetadata'),
 ('boolean-getter-ignored','swift.go','if omission(declaration.Result).boolean && declaration.Getter != "" {','if omission(declaration.Result).boolean && declaration.Getter != "" && false {','TestErrorsAndMetadata'),
 ('constructor-not-marked','naming.go','Constructor: strings.TrimPrefix(base, "__") == "init"','Constructor: false','TestArgumentLayout'),
 ('struct-pointer-accepted-as-object','naming.go','if pointer && !t.Object {','if pointer && !t.Object && false {','TestTypeMapping'),
 ('property-protection-dropped','swift.go','propertyMatch(strings.Join(ws[index:], ""), properties)','false','TestPortSafeguards'),
 ('back-map-not-recorded','naming.go','surface.Reverse[key] = original','// mutant: lose the reverse entry','TestFixtureBijection'),
]
results=[]
for name,file,old,new,test in mutants:
 p=root/file;original=p.read_bytes();s=original.decode()
 if s.count(old)!=1:raise RuntimeError((name,s.count(old),old))
 try:
  p.write_text(s.replace(old,new,1))
  logfile=Path('/tmp/apple-mutant-'+name+'.log')
  with logfile.open('w') as out:
   r=subprocess.run(['go','test','./go/internal/apple/naming','-count=1','-run','^'+test+'$'],stdout=out,stderr=subprocess.STDOUT)
  report=logfile.read_text()
  failed=[x.strip() for x in report.splitlines() if '--- FAIL:' in x]
  if r.returncode==0 or not failed:raise RuntimeError((name,'survived or did not fail a test',report))
  results.append(dict(mutant=name,test=test,exit=r.returncode,failures=failed[:3],log=str(logfile)))
  print(name, 'caught by',test,'exit',r.returncode)
 finally:
  p.write_bytes(original)
Path('/tmp/apple-mutants.json').write_text(json.dumps(results,indent=2)+'\n')
