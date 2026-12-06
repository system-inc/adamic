// Asks the Prettier fork cohere embedded until c075b4a19bd, from its bundles in argv[2], for each case's Source in the
// JSON file argv[3], and prints one line a case: ok and the text, or error and the message, escaped. Only
// TestStatementUpstreamDifferences's record mode runs it, to record the fork's answers; the test holds them to Go.
import {createRequire} from 'node:module';
import {readFileSync} from 'node:fs';
const require=createRequire(process.argv[2]+'/standalone.js');
const prettier=require('./standalone.js');
if(prettier.version!=='3.9.6') throw Error('wrong embedded Prettier version');
const plugins=[require('./plugins/typescript.js'),require('./plugins/estree.js')];
const escape=text=>text.replaceAll('\\','\\\\').replaceAll('\n','\\n').replaceAll('\r','\\r').replaceAll('\t','\\t');
const cases=JSON.parse(readFileSync(process.argv[3],'utf8'));
for(const item of cases) {
 try {
  const formatted=await prettier.format(item.Source+';',{parser:'typescript',plugins,printWidth:80,tabWidth:4,singleQuote:true,semi:true});
  process.stdout.write('ok\t'+escape(formatted)+'\n');
 } catch(error) {
  process.stdout.write('error\t'+escape(String(error))+'\n');
 }
}
