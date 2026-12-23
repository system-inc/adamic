# Mutant for Node's JSON types tool (#0t7w29t)

Node needs the tool for a program that decodes or encodes, in its own text or in a file it imports
(`decodesJson`, program_runner.go). The mutant reads the program's own text alone, so a program that decodes
through an import runs on Node without the tool and disagrees with both backends.

| Mutant                              | Patch                                                                     | Red                                      | Run                                                                                                                                                                                                                       |
| ----------------------------------- | ------------------------------------------------------------------------- | ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Only the program's own text is read | `go/command/adamic_admission_delta/mutants/agreement-own-text-only.patch` | `TestAgreementGivesNodeTheJsonTypesTool` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/command/adamic_admission_delta/ -count=1 -run '^TestAgreementGivesNodeTheJsonTypesTool$'` |
