// Run specified whole-file tasks through upstream's unchanged worker protocol.
const fs = require('node:fs');
const path = require('node:path');
const { fork } = require('node:child_process');
const [tree, tasksFile, output, workerCount = '1'] = process.argv.slice(2);
if(!output) throw new Error('usage: run-tasks.cjs TREE TASKS.json NEW-OUTPUT');
fs.mkdirSync(output, { recursive: false });
const started = process.hrtime.bigint();
const tasks = JSON.parse(fs.readFileSync(tasksFile));
const config = path.resolve(output, 'worker.json');
// Upstream's worker gives every runnable mocha's 40 s unless the config names a timeout, and fails one that ran past it
// once it returns, so a compile that finished honestly on a loaded box fails (J-pyzem2m: relationComplexityError's
// before hook, 6.5 s alone, 71.3 s beside 8 busy loops a CPU). 2^31 - 1 is the most mocha takes, and it clamps that to
// 0, no timeout; upstream reads a timeout of 0 as none named. The unit's bound is shard.py's, the CPU it spends.
fs.writeFileSync(config, JSON.stringify({ listenForWork: true, runUnitTests: true, timeout: 2147483647 }));
function startWorker() {
    const child = fork(path.resolve(tree, 'built/local/run.js'), [`--config=${config}`], {
        cwd: path.resolve(tree),
        env: { ...process.env, NODE_ENV: 'development' },
        stdio: ['ignore', 'inherit', 'inherit', 'ipc'],
    });
    let current;
    child.on('message', (message) => {
        if(['result', 'progress'].includes(message.type)) {
            fs.appendFileSync(path.join(output, 'tasks.jsonl'), JSON.stringify(message.payload) + '\n');
            failed ||= message.payload.errors.length > 0;
            passing += message.payload.passing;
            failing += message.payload.errors.length;
            completed++;
            dispatch();
        }
        else if(message.type === 'error') {
            failed = true;
            fs.appendFileSync(path.join(output, 'errors.jsonl'), JSON.stringify(message) + '\n');
            child.kill('SIGKILL');
        }
    });
    child.on('exit', (code, signal) => {
        exited++;
        failed ||= code !== 0;
        if(exited !== Number(workerCount)) return;
        const report = {
            seconds: Number(process.hrtime.bigint() - started) / 1e9,
            counts: { passing: passing, failing: failing, pending: 0 },
            completed,
            requested: tasks.length,
            exit: code,
            signal,
            failed,
        };
        const records = fs.existsSync(path.join(output, 'tasks.jsonl'))
            ? fs
                  .readFileSync(path.join(output, 'tasks.jsonl'), 'utf8')
                  .trim()
                  .split('\n')
                  .filter(Boolean)
                  .map(JSON.parse)
            : [];
        const failures = records.flatMap((row) => row.errors);
        fs.writeFileSync(
            path.join(output, 'mocha-errors.txt'),
            failures
                .map((error) => error.name.filter(Boolean).join(' ') + '\n' + error.error + '\n' + error.stack)
                .join('\n\n'),
        );
        fs.writeFileSync(path.join(output, 'report.json'), JSON.stringify(report, null, 2) + '\n');
        process.exitCode = failed || code !== 0 || completed !== tasks.length ? 1 : 0;
    });
    function dispatch() {
        current = tasks[next++];
        child.send(current ? { type: 'test', payload: current } : { type: 'close' });
    }
    dispatch();
}
let completed = 0,
    next = 0,
    exited = 0,
    passing = 0,
    failing = 0,
    failed = false;
if(!Number.isInteger(Number(workerCount)) || Number(workerCount) < 1) throw new Error('invalid workers');
for(let i = 0; i < Number(workerCount); i++) startWorker();
