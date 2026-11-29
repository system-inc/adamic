# Library option copies

For #w743639, apply Adamic's Nov 29 road C and add-truth rulings at the
three family 16 call sites. The copies snapshot the fields that the
callees read. Their eager, once-only reads are recorded in the ledger.
Getter-backed options are outside the data-property contract.

The three optional property unions allow the copies to pass present
undefined under exactOptionalPropertyTypes. The adapter runs after
99-method-value-views because that adapter matches complete owner bodies
in emitter.ts and tsbuildPublic.ts. The two later adapters touch other
owners.
