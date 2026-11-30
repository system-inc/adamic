# closureLinksTo's identity classes mutants (#wavembw, wall 11)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/closure-link-classes.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The class key reduced to TypeToString | `internal/lower/mutants/closure-link-classes-type-string-key.patch` | `TestClosureClassesKeepMethodApartFromFunction` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestClosureClassesKeepMethodApartFromFunction$'` | In countTypeShape, return the type's TypeToString where it returned the key it built, so an object, union or intersection type is keyed by how it prints. | A method's type and a function type of one shape print alike and the checker holds them identical, so they share one class, and the second related takes the first's answer: the rest arrow links from the function type, or not from the method's. |
