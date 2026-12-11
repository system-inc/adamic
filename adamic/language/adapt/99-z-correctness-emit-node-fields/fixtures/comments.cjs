'use strict';
const ts = require(process.argv[2]);
const source = '// keep this comment\nconst value = 1;\n';
const file = ts.createSourceFile('comments.ts', source, ts.ScriptTarget.Latest, true);
const [statement] = file.statements;
ts.setSourceMapRange(statement, { pos: statement.pos, end: statement.end });
process.stdout.write(ts.createPrinter({ newLine: ts.NewLineKind.LineFeed }).printFile(file));
