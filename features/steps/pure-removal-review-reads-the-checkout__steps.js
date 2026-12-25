'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const slug = 'pure-removal-review-reads-the-checkout';
const p = `${slug}: `;
const fixture = path.resolve(`features/steps/${slug}__driver/probe_test.go.txt`);

function probe(world, caseName) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-removal-review-'));
  try {
    const overlay = path.join(dir, 'overlay.json');
    const out = path.join(dir, 'report.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: {[path.resolve('build/zz_prrc_acceptance_probe_test.go')]: fixture},
    }));
    const args = ['test', '-overlay', overlay, '-count=1', '-run', '^TestPureRemovalReviewProbe$', './build'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      timeout: 105000,
      env: {...process.env, PURE_REMOVAL_REVIEW_CASE: caseName, PURE_REMOVAL_REVIEW_OUT: out},
    });
    const info = `go ${args.join(' ')} (case ${caseName}): required TestPureRemovalReviewProbe, exit ${r.status}\n${r.stdout}\n${r.stderr}\n${r.error || ''}`;
    assert.equal(r.status, 0, info);
    assert.ok(fs.existsSync(out), `TestPureRemovalReviewProbe did not produce its report; ${info}`);
    world[slug] = JSON.parse(fs.readFileSync(out, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

Given(p + 'the review probe is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing review probe: ${fixture}`);
});

When(p + 'Build runs a pure removal whose reviewer repairs a file', {timeout: 110000}, function () {
  probe(this, 'review');
});

When(p + 'a pure removal stops on a blocking review finding and is resumed with a repair', {timeout: 110000}, function () {
  probe(this, 'resume');
});

Then(p + 'the first Build stopped as {string} with the finding {string}', function (stop, finding) {
  const r = this[slug];
  assert.equal(r.first_exit, 1, `first Build exit: got ${r.first_exit}, want 1\n${r.first_output}`);
  for (const want of [`candidate/${stop}:`, finding]) {
    assert.ok(r.first_output.includes(want), `first Build output: want ${JSON.stringify(want)}, got:\n${r.first_output}`);
  }
});

Then(p + 'the reviewer was given the checkout as its candidate root for {string}', function (calls) {
  const r = this[slug];
  const got = r.seen.map((s) => `${s.call}:${s.checkout_is_root}`);
  const want = calls.split(', ').map((c) => `${c}:true`);
  assert.deepEqual(got, want, `reviewer calls and whether the root is the checkout: got ${got}, want ${want}\n${r.output}`);
});

Then(p + 'review material was made from each of those inputs', function () {
  const r = this[slug];
  assert.ok(r.seen.length > 0, `reviewer calls: got none, want at least one\n${r.output}`);
  for (const s of r.seen) {
    assert.equal(s.material_error, '', `review.MaterialOf on the ${s.call} input: got ${s.material_error}, want success`);
  }
});

Then(p + 'no acceptance.feature was in the checkout during or after the review', function () {
  const r = this[slug];
  for (const s of r.seen) {
    assert.equal(s.feature_during, false, `acceptance.feature during the ${s.call}: got present, want absent`);
  }
  assert.equal(r.feature_after, false, 'acceptance.feature after the Build: got present, want absent');
});

Then(p + 'the Build lands one commit that removes {string} and holds {string} in {string}', function (removed, content, file) {
  const r = this[slug];
  assert.equal(removed, 'gone.txt', `removed file: got ${removed}, want gone.txt`);
  assert.equal(file, 'app.txt', `repaired file: got ${file}, want app.txt`);
  assert.equal(r.exit, 0, `Build exit: got ${r.exit}, want 0\n${r.output}`);
  assert.equal(r.commits, 1, `landed commits: got ${r.commits}, want 1\n${r.output}`);
  assert.equal(r.gone_after, true, `${removed}: got present, want removed`);
  assert.equal(r.committed, content, `committed ${file}: got ${JSON.stringify(r.committed)}, want ${JSON.stringify(content)}`);
});
