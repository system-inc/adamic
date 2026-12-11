# The product-order generators' arguments: mutants

Each script in go/command/steward/policy that writes product-order.json parses its arguments with argparse before it reads or
writes the order, so an argument it doesn't know exits 2 and leaves the file as it was (#rqse3a8). product_order_test.py
runs every such script from a copy in a temporary tree beside a stale order, with a mistyped flag, and wants exit 2 and
the order byte for byte. Each mutant below takes one script's refusal out. The sources mutant's copy goes on to read its
products' declarations, which its temporary tree doesn't hold, and exits 1; the host-any mutant's reads only the order,
so it writes it, the failure the task found.

| Mutant                      | Edit                                                                                                                        | Patch                                                                                    | Red                                               | Run                                                                                    |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ------------------------------------------------- | -------------------------------------------------------------------------------------- |
| sources-takes-any-argument  | sources-product-order.py parses only the arguments it knows and lets the rest by, so `--chek` runs as no check at all.      | `go/command/steward/policy/mutants/product-order-args/sources-takes-any-argument.patch`  | `test_a_mistyped_flag_exits_2_and_writes_nothing` | `cd go/command/steward/policy && python3 -B -s -m unittest -v product_order_test 2>&1` |
| host-any-takes-any-argument | host-any-product-order.py does the same, and since it reads nothing but the order, it rewrites the stale order and exits 0. | `go/command/steward/policy/mutants/product-order-args/host-any-takes-any-argument.patch` | `test_a_mistyped_flag_exits_2_and_writes_nothing` | `cd go/command/steward/policy && python3 -B -s -m unittest -v product_order_test 2>&1` |
