# Product order mutants

Each mutant leaves a product out of product-order.json, so the tree would no longer build it ahead by its row.

| Mutant             | Edit                                                  | Patch                                                               | Red                                               | Run                                                                                                                                        |
| ------------------ | ----------------------------------------------------- | ------------------------------------------------------------------- | ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| watch-row-missing  | The order has no row for an fs.watch harness product. | `go/tests/product_orders/testdata/mutants/watch-row-missing.patch`  | `TestFileSystemWatchHarnessProductOrderIsCurrent` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestFileSystemWatchHarnessProductOrderIsCurrent$' ./go/tests/product_orders/` |
| source-row-missing | The order has no row for a readiness-source product.  | `go/tests/product_orders/testdata/mutants/source-row-missing.patch` | `TestSourceProductOrderIsCurrent`                 | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestSourceProductOrderIsCurrent$' ./go/tests/product_orders/`                 |
