const { Given, When, Then, After } = require('@cucumber/cucumber');
const { spawnSync } = require('node:child_process');
const assert = require('node:assert');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const key = 'repairMain6c49953d';

function go(args, timeout) {
  const r = spawnSync('go', args, {
    encoding: 'utf8',
    env: { ...process.env, GOFLAGS: '-trimpath' },
    maxBuffer: 64 * 1024 * 1024,
    timeout,
  });
  assert.strictEqual(r.status, 0, `go ${args.join(' ')}: got status ${r.status}, want 0\n${r.stdout}${r.stderr}`);
  return r.stdout;
}

Given('repair-main-6c49953d: the test binary holding {string} is compiled', { timeout: 115000 }, function (name) {
  const started = Date.now();
  const left = () => Math.max(1000, 110000 - (Date.now() - started));
  const events = go(['test', '-json', '-list', `^${name}$`, './...'], left())
    .split('\n')
    .filter((line) => line.startsWith('{'))
    .map((line) => JSON.parse(line));
  const holders = events.filter((e) => e.Action === 'output' && e.Output === `${name}\n`).map((e) => e.Package);
  assert.strictEqual(holders.length, 1, `${name}: got ${holders.length} packages holding it (${holders.join(', ')}), want 1`);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rm6c-'));
  this[key] = { name, dir, binary: path.join(dir, 'holder.test') };
  this[key].cwd = go(['list', '-f', '{{.Dir}}', holders[0]], left()).trim();
  go(['test', '-c', '-o', this[key].binary, holders[0]], left());
});

When('repair-main-6c49953d: the binary runs that test', { timeout: 115000 }, function () {
  const state = this[key];
  const r = spawnSync('sh', ['-c', '"$1" -test.v -test.count=1 -test.run "^$2\\$"; code=$?; times; exit $code', 'sh', state.binary, state.name], {
    cwd: state.cwd,
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024,
    timeout: 110000,
  });
  state.status = r.status;
  state.output = `${r.stdout}${r.stderr}`;
  const last = r.stdout.trim().split('\n').pop();
  const parts = [...last.matchAll(/(\d+)m([\d.]+)s/g)];
  state.cpu = parts.reduce((sum, m) => sum + Number(m[1]) * 60 + Number(m[2]), 0);
  state.measured = parts.length === 2;
});

Then('repair-main-6c49953d: the case starting {string} passes', function (prefix) {
  const state = this[key];
  const want = `--- PASS: ${state.name}/${prefix}`;
  assert.strictEqual(state.status, 0, `${state.name}: got status ${state.status}, want 0\n${state.output.slice(-4000)}`);
  assert.ok(state.output.includes(want), `${state.name}: got no "${want}" line, want one`);
});

Then('repair-main-6c49953d: the run costs at most {float} CPU seconds', function (limit) {
  const state = this[key];
  assert.ok(state.measured && state.cpu > 0, `${state.name}: got no CPU time, want a measurement`);
  assert.ok(state.cpu <= limit, `${state.name}: got ${state.cpu.toFixed(2)} CPU seconds, want at most ${limit}`);
});

After(function () {
  if (this[key]) fs.rmSync(this[key].dir, { recursive: true, force: true });
});
