# JSON object arm cast mutants

Each patch breaks one condition of jsonObjectArmCast or jsonObjectArmTest (json_object_arm_cast.go), and its Red test is the pin that condition alone holds. The products are settled first with `;`, so a product test another patch breaks never stops the red test from running.

| Mutant | Edit | Patch | Red | Run |
| --- | --- | --- | --- | --- |
| Drop the null test | Remove the null check from the object test | `internal/lower/mutants/json-object-arm/drop-null.patch` | `TestJSONObjectArmRejectsNull` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle; go test -count=1 ./internal/oracle -run '^TestJSONObjectArmRejectsNull$'` |
| Drop the array test | Remove the array check from the object test | `internal/lower/mutants/json-object-arm/drop-array.patch` | `TestJSONObjectArmRejectsArray` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/oracle; go test -count=1 ./internal/oracle -run '^TestJSONObjectArmRejectsArray$'` |
| Admit a second object arm | Allow another object type beside the record | `internal/lower/mutants/json-object-arm/second-object.patch` | `TestJSONObjectArmKeepsSecondObjectStop` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower; go test -count=1 ./internal/lower -run '^TestJSONObjectArmKeepsSecondObjectStop$'` |
