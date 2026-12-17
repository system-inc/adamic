// Give the upstream tests go/progress/lane/test-budgets.json names their own mocha timeout, by full title, before each
// runs, the same for the stock tree and the adapted one. Every other test, and every hook, keeps the timeout upstream
// gives it. Upstream's worker runs a unit test declared at a file's top level, outside any describe, in a fresh suite
// of its own, which hands it mocha's default 2000 ms whatever timeout the worker's config names; a budget here bounds
// one such test on a loaded box, and a test past its budget still fails as a timeout.
const fs = require('node:fs');
const path = require('node:path');
const { createRequire } = require('node:module');
if(process.env.STAGE3_TEST_BUDGETS && ['run.js', '_mocha', 'mocha.js'].includes(path.basename(process.argv[1] || ''))) {
    const budgets = new Map(
        JSON.parse(fs.readFileSync(process.env.STAGE3_TEST_BUDGETS, 'utf8')).budgets.map((budget) => [
            budget.title,
            budget.timeout_ms,
        ]),
    );
    const Mocha = createRequire(path.join(process.cwd(), 'package.json'))('mocha');
    const originalRun = Mocha.Runnable.prototype.run;
    Mocha.Runnable.prototype.run = function(...args) {
        if(this.type === 'test') {
            const budget = budgets.get(this.titlePath().filter(Boolean).join(' '));
            if(budget !== undefined) {
                this.timeout(budget);
            }
        }
        return Reflect.apply(originalRun, this, args);
    };
}
