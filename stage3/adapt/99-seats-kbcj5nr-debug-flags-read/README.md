# Debug flags read in serializePropertySymbol

Family 187, site 10, refused at src/compiler/checker.ts:10963:72 on
Adamic 6929ed40. The census says "a cast the runtime can't check: a cast
from Symbol to any, where any has no type to check".

Adamic placed item 5 in the Nov 29 2026 14:38:57Z batch on #bbssdcy.
Compiler placed it at 14:39:37Z the same day on #kbcj5nr for Correctness
to read and Compiler to accept. This extends the debugger-display
amendment in 99-correctness-axolotl-t, applying Adamic's Nov 10 04:23:16Z
ruling on #b5w3ycg. The tracked adaptation row is documentation/rulings.md:313
at this pin.

The stock AST finds one occurrence of __debugFlags under the full
applied src tree, the read at checker.ts:10963:82, and zero installers.
enableDebugInfo at debug.ts:588:5 keeps its early guard and installs
nothing. The recorded property operations do not install on symbols.

The edit removes one property read and one || from the Debug.fail
template. Only p.flags remains in the substitution. Under a JavaScript
debugger Node's tsc installs a getter, and this message would print
formatted flags. The adapted tree already prints the flags number on
every run because the amendment installs nothing. The output tests
record the one fewer property read and the formatted debugger fixture
as an explicit difference. Ordinary flags, including zero, give the
same strings, and a throwing flags getter gives the same error.

The stock AST pins the functions, parameters, return, call, template
and substitution. It rejects a drifted head, fallback, duplicate
return or cast target, and a file with mixed line endings, and accepts
exactly the edited statement on replay. The edited function is local to createTypeChecker.

99-method-value-views and 99-correctness-core-or-predicate pin
enclosing owners before this adapter. The sorted apply reads those
pins before the edit and the lane builds from the upstream pin. The
later checker edit in 99-seats-scout24-variable-like-declaration pins
a different owner. No table tsc declares supports this change, so
adapter-table-mentions does not apply.

The restoring and formatted wrong versions fail the site 10 statement
row's exact -after check. The formatted version would also fail the
ordinary-flags same-message assertion. The drift version fails refusal
(a), which requires the altered template head to be rejected.

The site census goes from 946 sites at base (J-pkxe6yr) to 945 at
head (J-8yfdqt3), and the only site gone is checker.ts:10963:72. Both
unit census passes, entry J-qce2xd5 and directory J-d4jttq1, read 0
units newly stopping. Stock tsc gate 2, J-9ebxgp6, reads 0 new over
every src project. The other runs are recorded on #kbcj5nr.
