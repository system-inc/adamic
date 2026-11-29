# JSON object arm cast mutants

| Mutant | Edit | Patch | Red | Run |
| --- | --- | --- | --- | --- |
| Drop the null test | Remove the null check from the object test | `internal/lower/mutants/json-object-arm/drop-null.patch` | `TestJSONObjectArmRejectsNull` | `go test -count=1 ./internal/oracle -run '^TestJSONObjectArmRejectsNull$'` |
| Drop the array test | Remove the array check from the object test | `internal/lower/mutants/json-object-arm/drop-array.patch` | `TestJSONObjectArmRejectsArray` | `go test -count=1 ./internal/oracle -run '^TestJSONObjectArmRejectsArray$'` |
| Admit a second object arm | Allow another object type beside the record | `internal/lower/mutants/json-object-arm/second-object.patch` | `TestJSONObjectArmKeepsSecondObjectStop` | `go test -count=1 ./internal/lower -run '^TestJSONObjectArmKeepsSecondObjectStop$'` |
