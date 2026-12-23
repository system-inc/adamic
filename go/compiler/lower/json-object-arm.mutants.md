# JSON object arm cast mutants

Each patch breaks one condition of jsonObjectArmCast or jsonObjectArmTest (json_object_arm_cast.go), and its Red test is the pin that condition alone holds.

| Mutant                    | Edit                                        | Patch                                                           | Red                                      | Run                                                                                                                        |
| ------------------------- | ------------------------------------------- | --------------------------------------------------------------- | ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Drop the null test        | Remove the null check from the object test  | `go/compiler/lower/mutants/json-object-arm/drop-null.patch`     | `TestJsonObjectArmRejectsNull`           | `source go/setup/sandboxed-job.sh && go test -count=1 ./go/tests/oracle -run '^TestJsonObjectArmRejectsNull$'`             |
| Drop the array test       | Remove the array check from the object test | `go/compiler/lower/mutants/json-object-arm/drop-array.patch`    | `TestJsonObjectArmRejectsArray`          | `source go/setup/sandboxed-job.sh && go test -count=1 ./go/tests/oracle -run '^TestJsonObjectArmRejectsArray$'`            |
| Admit a second object arm | Allow another object type beside the record | `go/compiler/lower/mutants/json-object-arm/second-object.patch` | `TestJsonObjectArmKeepsSecondObjectStop` | `source go/setup/sandboxed-job.sh && go test -count=1 ./go/compiler/lower -run '^TestJsonObjectArmKeepsSecondObjectStop$'` |
