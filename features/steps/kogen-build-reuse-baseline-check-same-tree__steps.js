const assert = require('node:assert');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const prefix = 'kogen-build-reuse-baseline-check-same-tree';
const test = 'TestKBRBCSTDriver';

Given(`${prefix}: Builds with one configured check whose Intent allows editing a protected lockfile`, function () {
  const driver = path.resolve(`features/steps/${prefix}__driver/driver_test.go.txt`);
  assert.ok(fs.existsSync(driver), `missing ${driver}`);
  this[prefix] = { driver };
});

When(`${prefix}: they run with the builder leaving, refreshing and emptying the lockfile`, { timeout: 115000 }, async function () {
  const state = this[prefix];
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kbrbcst-'));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({
    Replace: { [path.resolve('build/zz_kbrbcst_driver_test.go')]: state.driver },
  }));
  const args = ['test', `-overlay=${overlay}`, '-count=1', '-timeout', '100s', '-run', `^${test}$`, '-v', './build'];
  const { error, output } = await new Promise((resolve) => {
    execFile('go', args, { maxBuffer: 16 * 1024 * 1024 }, (error, stdout, stderr) => resolve({ error, output: stdout + stderr }));
  });
  fs.rmSync(dir, { recursive: true, force: true });
  assert.ok(!error, `${test}: go ${args.join(' ')} failed:\n${output.slice(-4000)}`);
  state.builds = {};
  for (const [, line] of output.matchAll(/^KBRBCST (\{.*\})$/gm)) {
    const build = JSON.parse(line);
    state.builds[build.name.split('/')[1]] = build;
  }
  state.command = `go ${args.join(' ')}`;
});

function buildOf(world, name) {
  const { builds, command } = world[prefix];
  assert.ok(builds[name], `${test}/${name} did not run: ${command}`);
  return builds[name];
}

Then(`${prefix}: the {word} Build landed after running the check {int} time(s)`, function (name, times) {
  const build = buildOf(this, name);
  assert.deepStrictEqual(
    { landed: build.landed, executions: build.executions },
    { landed: true, executions: times },
    `${test}/${name}`,
  );
});

Then(`${prefix}: the emptied Build did not land and its builder was told the lockfile must not be empty`, function () {
  const build = buildOf(this, 'emptied');
  assert.deepStrictEqual({ landed: build.landed, told: build.told }, { landed: false, told: true }, `${test}/emptied`);
});
