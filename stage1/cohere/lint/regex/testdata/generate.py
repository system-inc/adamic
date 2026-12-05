"""Translate pinned fixed expressions once, retaining all dynamic sites as contracts."""
import json,re,pathlib,collections,hashlib,sys
root=pathlib.Path(__file__).resolve().parents[1]
rows=json.loads((root/'sites.json').read_text())
def translate(p):
 p=re.sub(r'\\x\{([0-9A-Fa-f]+)\}',lambda m:'\\u{'+m[1]+'}',p)
 flags='gu'; insensitive=p.startswith('(?i)'); multi=p.startswith('(?m)'); dotall=p.startswith('(?s)')
 if insensitive:flags+='i';p=p[4:]
 if multi or dotall:p=p[4:]
 out='';inside=False;i=0
 while i<len(p):
  c=p[i]
  if c=='\\':
   i+=1;c=p[i]
   if c=='s':out+=' \\t\\n\\f\\r' if inside else '[ \\t\\n\\f\\r]'
   elif c=='S' and not inside:out+='[^ \\t\\n\\f\\r]'
   elif c=='b' and insensitive and not inside:out+='(?-i:\\b)'
   elif c=='z':out+='(?![\\s\\S])'
   elif c=='-' and not inside:out+='-'
   else:out+='\\'+c
  elif c=='[':inside=True;out+=c
  elif c==']':inside=False;out+=c
  elif c=='.' and not inside:out+='[\\s\\S]' if dotall else '[^\\n]'
  elif c=='$' and not inside:out+='(?=\\n|(?![\\s\\S]))' if multi else '(?![\\s\\S])'
  elif c=='^' and multi and not inside:out+='(?<=\\n|^)'
  else:out+=c
  i+=1
 return out,flags
fixed=[]
for row in rows:
 row['id']=f"{row['file']}:{row['line']}"
 if row['go_pattern'] is not None:
  p,flags=translate(row['go_pattern']);row.update(js_pattern=p,js_flags=flags,status='candidate, differential gate required');fixed.append(row)
 else:row.update(js_constructor="new RegExp(pattern, 'u')", js_pattern=None,js_flags='u',status='dynamic source expression, not a finite pattern; option source uses new RegExp(pattern, u) but Go-only syntax is a gap')
# The table and patterns.a are written as cohere formats and lints them, so a regeneration reads clean.
(root/'table.json').write_text(json.dumps(rows,ensure_ascii=False,indent=4)+'\n')
def literal(p):
 """The body of a /.../ literal for JS source p, scanning which characters sit inside a class.

 A literal ends at an unescaped / outside a class, so only that / needs \\/. Inside a class, under the u flag,
 [ and / are plain characters, and cohere's no-useless-escape reads \\[ and \\/ there as noise, so they lose
 the backslash. Every other escape, \\] included, is kept. JS has no literal leading ]: [] is the empty class
 and [^] any character, so the first unescaped ] always closes a class.
 Go's \\x0B, the vertical tab, is written \\v: the same character, and cohere's no-control-regex refuses the hex
 spelling of a control character but not its named escape.
 """
 out='';inside=False;i=0
 while i<len(p):
  c=p[i]
  if c=='\\' and p[i+1]=='x' and p[i+2:i+4].upper()=='0B':
   out+='\\v';i+=4;continue
  if c=='\\':
   escaped=p[i+1];out+=escaped if inside and escaped in '[/' else c+escaped;i+=2;continue
  if c=='[':inside=True
  elif c==']':inside=False
  elif c=='/' and not inside:c='\\/'
  out+=c;i+=1
 return out.replace('\n','\\n').replace('\r','\\r').replace('\u2028','\\u2028').replace('\u2029','\\u2029')
def sorted_flags(js_flags):
 """Flags in alphabetical order, the order cohere's formatter writes a literal's flags in."""
 return ''.join(sorted(js_flags))
lines=['// Generated fixed Go expressions. Translate only at port time.','export function fixedPatterns(): RegExp[] {','    return [']
for r in fixed:
 lines.append(f"        /{literal(r['js_pattern']) or '(?:)'}/{sorted_flags(r['js_flags'])}, // {r['id']}")
lines+=['    ];','}']
for export_name, source_file, source_pattern in [('inlineCommentDirective','core/no_inline_comments.go',r'^(?:eslint[- ]|(?:globals?|exported) )'),('warningSelfDirective','core/no_warning_comments.go',r'\bno-warning-comments\b')]:
 r=next(r for r in fixed if r['file']==source_file and r['go_pattern']==source_pattern)
 lines+=[f"export function {export_name}(): RegExp {{",f"    return /{literal(r['js_pattern'])}/{sorted_flags(r['js_flags'].replace('g',''))};",'}']
(root/'patterns.a').write_text('\n'.join(lines)+'\n')
if '--table-only' in sys.argv:
 print('table sites',len(rows),'fixed',len(fixed),'dynamic',len(rows)-len(fixed))
 raise SystemExit(0)

controls=['PaginationInput','Pagination','','TODO','todo','ſ','K','K','S','ß','é','🌍TODO','TODO🌍','TODO\u00a0x','\u00a0TODO','\vTODO','TODO\n','foo\r','foo\u2028','a\nb','eslint-disable no-warning-comments','var a = 1; // TODO: later','className="flex-grow-2"','inset-shadow','onClick','handleEvent','useEffect(','// XXX','NO DEFAULT']
if '--inputs-only' in sys.argv:
 # The corpus files are written from the committed corpus.json, so a box without the compiler checkout below can
 # check that they are what this script writes.
 corpus=json.loads((root/'testdata/corpus.json').read_text())
else:
 # The fleet's named quiet-hundred manifest is not present on main. Keep an explicit,
 # reproducible alternate corpus rather than presenting it as that manifest.
 compiler=pathlib.Path('/workspace/scratch/wave1-06-typescript-6.0.3/src/compiler')
 files=sorted(compiler.rglob('*.ts'))[:77]+sorted((root.parents[3]/'stage1').rglob('*.ts'))[:23]
 values=[];meta=[]
 for f in files:
  text=f.read_text();meta.append({'path':str(f),'sha256':hashlib.sha256(f.read_bytes()).hexdigest()})
  values+=list(dict.fromkeys(re.findall(r'[A-Za-z_$][A-Za-z0-9_$]*',text)))[:25]
  values+=re.findall(r'//[^\n\r]*|/\*[\s\S]*?\*/',text)[:25]
 # Bound deduplicated identifier/comment payloads while retaining every file's contribution.
 corpus=list(dict.fromkeys(controls+values))[:5000]
 (root/'testdata/corpus-files.json').write_text(json.dumps(meta,indent=2)+'\n')
def corpus_part(text):
 """The part of the corpus text belongs to: a control, else an identifier or a comment from the sources."""
 if text in controls:return 'controls'
 if re.fullmatch(r'[A-Za-z_$][A-Za-z0-9_$]*',text):return 'identifiers'
 if text.startswith(('//','/*')):return 'comments'
 raise SystemExit(f'corpus input {text!r} is no control, identifier or comment, so no part would keep it')
def js_string(text):
 """text as cohere's formatter writes it as a string literal, from the JSON spelling of it.

 The formatter quotes with ' unless the text holds more ' than ", escapes the quote it encloses with and no other,
 and drops a backslash before a character that needs none.
 """
 raw=json.dumps(text,ensure_ascii=False)[1:-1].replace('\u2028','\\u2028').replace('\u2029','\\u2029')
 quote="'" if raw.count("'")<=raw.count('"') else '"'
 def piece(match):
  escaped,bare=match[1],match[2]
  if escaped is None:return '\\'+bare if bare==quote else bare
  if escaped in '\'"':return '\\'+escaped if escaped==quote else escaped
  return escaped if re.fullmatch(r'[^\n\r"\'0-7\\bfnrt-vx\u2028\u2029]',escaped) else '\\'+escaped
 return quote+re.sub(r'\\(.)|(["\'])',piece,raw,flags=re.S)+quote
# Each part keeps corpus.json's order, and corpus.json is the parts in order, so the runner's input numbers are
# corpus.json's indices, the numbers the Go oracle prints.
parts={'controls':[],'identifiers':[],'comments':[]}
for text in corpus:parts[corpus_part(text)].append(text)
corpus=[text for part in parts.values() for text in part]
# corpus.json is written as cohere formats it: one input a line, four spaces in.
(root/'testdata/corpus.json').write_text(json.dumps(corpus,ensure_ascii=False,indent=4)+'\n')
headers={
 'controls':"// Generated by generate.py: the regex corpus's controls, Unicode, anchor and directive cases and audit witnesses.",
 'identifiers':"// Generated by generate.py: the regex corpus's identifiers, up to 25 distinct ones from each recorded source.",
 'comments':"// Generated by generate.py: the regex corpus's comments, up to 25 from each recorded source.",
}
for name,part in parts.items():
 (root/f'testdata/corpus_{name}.a').write_text(headers[name]+f"\nexport function {name}(): string[] {{\n    return [\n"+''.join(f'        {js_string(text)},\n' for text in part)+'    ];\n}\n')
(root/'testdata/corpus.a').write_text("""import { comments } from './corpus_comments.a';
import { controls } from './corpus_controls.a';
import { identifiers } from './corpus_identifiers.a';

// Generated by generate.py. The regex runner's inputs in corpus.json's order: the controls, then the identifiers,
// then the comments.
export function inputs(): string[] {
    return controls().concat(identifiers(), comments());
}
""")
print('sites',len(rows),'fixed',len(fixed),'dynamic',len(rows)-len(fixed),'inputs',len(corpus),'parts',{name:len(part) for name,part in parts.items()},'features',dict(collections.Counter(r['feature']for r in rows)))
