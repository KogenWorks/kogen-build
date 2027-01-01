const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then, After} = require('@cucumber/cucumber');

const slug = 'enable-check-reuse-for-baseline';
const fixture = path.resolve(`features/steps/${slug}__driver/reuse_test.go.txt`);
const test = 'TestEnableCheckReuseForBaseline';

After(function () {
  if (this.enableCheckReuse?.dir) fs.rmSync(this.enableCheckReuse.dir, {recursive: true, force: true});
});

Given(`${slug}: a disposable Git repository with one configured check`, function () {
  this.enableCheckReuse = {dir: fs.mkdtempSync(path.join(os.tmpdir(), 'enable-reuse-'))};
});

When(`${slug}: I run the Builds of case {string}`, {timeout: 180000}, function (name) {
  const {dir} = this.enableCheckReuse;
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('build/zz_enable_check_reuse_test.go')]: fixture}}));
  const child = spawnSync('go', ['test', '-overlay', overlay, '-run', `^${test}$/^${name}$`, '-count=1', '-v', './build'], {encoding: 'utf8', timeout: 170000});
  Object.assign(this.enableCheckReuse, {name, status: child.status, output: `${child.stdout}${child.stderr}`});
});

for (const sentence of [
  'the repeat Build does not run the check and reuse_shadow reports would_reuse true and agrees true',
  'the next Build on the landed tree does not run the check and reuse_shadow reports would_reuse true and agrees true',
  'the unchanged tree has a shorter baseline and a changed tracked file runs the check again with would_reuse false',
]) {
  Then(`${slug}: ${sentence}`, function () {
    const {name, status, output} = this.enableCheckReuse;
    assert.equal(status, 0, output);
    assert.match(output, new RegExp(`--- PASS: ${test}/${name} \\(`));
  });
}
