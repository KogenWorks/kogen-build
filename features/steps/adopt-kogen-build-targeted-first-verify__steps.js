const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const slug = 'adopt-kogen-build-targeted-first-verify';
const test = 'TestAdoptTargetedFirstDriver';

Given(`${slug}: a project whose check has a targeted command and a full command`, function () {
  const driver = path.resolve(`features/steps/${slug}__driver/driver_test.go.txt`);
  assert.ok(fs.existsSync(driver), `missing ${driver}`);
  this[slug] = { driver };
});

When(`${slug}: Kogen builds it in the case {string}`, { timeout: 180000 }, async function (name) {
  const state = this[slug];
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kbtfv-'));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({
    Replace: { [path.resolve('build/zz_kbtfv_driver_test.go')]: state.driver },
  }));
  const args = ['test', `-overlay=${overlay}`, '-count=1', '-timeout', '150s', '-run', `^${test}$/^${name}$`, '-v', './build'];
  const { output } = await new Promise((resolve) => {
    execFile('go', args, { maxBuffer: 16 * 1024 * 1024 }, (error, stdout, stderr) => resolve({ output: stdout + stderr }));
  });
  fs.rmSync(dir, { recursive: true, force: true });
  const line = output.match(/^KBTFV (\{.*\})$/m);
  assert.ok(line, `go ${args.join(' ')} observed no Build:\n${output.slice(-4000)}`);
  state.build = JSON.parse(line[1]);
});

Then(`${slug}: the checks ran in the order {string}`, function (order) {
  assert.deepStrictEqual(this[slug].build.executions, order.split(', '));
});

Then(`${slug}: the Build made {int} commit(s)`, function (commits) {
  assert.equal(this[slug].build.commits, String(commits));
});
