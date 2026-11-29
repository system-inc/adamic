# Filter narrowing copy evidence

Pinned main is 4ae0bcb3feb98f128baef7474c1348dc10c7f803. The previous reports at b43f88d7647a3da572951b4a5a990125f1f38648 were read before preparing this run. Git advertises that revision under refs/archive/typescript/filter-narrowing-copy-evidence.

The unchanged prior null-containing fixture completed against the pinned lowerer. The full-mode stream reports no checker diagnostics, no lowering findings, and concrete instantiation witnesses for both helpers. The tool uses a fixed measurement label even when checker_rejected is false. The three paired file runs are still separate obligations.

The stock checker census visited 714 roots and found 157 original filter calls.
The scratch candidate moved 5 calls from overload 1 and 11 from overload 5.
The other 141 retained their exact declaration text. The two stock builds
produced matching bundled declarations. The alias-restoring mutation failed
freshResultWhenEveryElementPasses. The gate selector and startup failures are
in gates-attempt. The standalone compilercensus and parallelcensus suites passed.
