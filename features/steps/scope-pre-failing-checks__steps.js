'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const slug = 'scope-pre-failing-checks';
const p = `${slug}: `;
const fixture = path.resolve(`features/steps/${slug}__driver/probe_test.go.txt`);
const probeTest = 'TestScopePreFailingChecksProbe';

function runProbe(world, mode) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-scope-prefailing-'));
  try {
    const overlay = path.join(dir, 'overlay.json');
    const out = path.join(dir, 'report.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: {[path.resolve('build/zz_spfc_acceptance_probe_test.go')]: fixture},
    }));
    const args = ['test', '-overlay', overlay, '-v', '-count=1', '-run', `^${probeTest}$`, './build'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      timeout: 105000,
      env: {...process.env, SCOPE_PREFAIL_MODE: mode, SCOPE_PREFAIL_OUT: out},
    });
    const combined = `${r.stdout || ''}\n${r.stderr || ''}`;
    const info = `go ${args.join(' ')} (package ./build, mode ${mode}): required ${probeTest}, exit ${r.status}\n${combined}\n${r.error || ''}`;
    assert.equal(r.status, 0, info);
    if (combined.includes('no tests to run') || combined.includes('NO TESTS RAN')) {
      assert.fail(`${probeTest} ran zero times in package ./build: ${info}`);
    }
    if (combined.includes(`--- SKIP: ${probeTest}`)) {
      assert.fail(`${probeTest} was skipped in package ./build: ${info}`);
    }
    assert.ok(
      combined.includes(`--- PASS: ${probeTest}`),
      `${probeTest} was absent or did not pass in package ./build: ${info}`,
    );
    assert.ok(fs.existsSync(out), `${probeTest} did not write its report in package ./build: ${info}`);
    world[slug] = JSON.parse(fs.readFileSync(out, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

Given(p + 'the baseline scope probe is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing baseline scope probe: ${fixture}`);
});

When(p + 'a Build runs with a pre-failing check named only under Source comparison and Tests', {timeout: 110000}, function () {
  runProbe(this, 'build');
});

When(p + 'outOfScopePreFailing evaluates check names across sections and failing files under Tests', {timeout: 110000}, function () {
  runProbe(this, 'scope');
});

Then(p + 'the Build stops at pass 1 with {string} and {int} repair rounds', function (wantErr, wantRepairs) {
  const r = this[slug];
  assert.equal(r.exit, 1, `Build exit: got ${r.exit}, want 1\n${r.output}`);
  assert.equal(r.passes, 1, `verification passes: got ${r.passes}, want 1\n${r.output}`);
  assert.equal(r.repairs, wantRepairs, `repairs: got ${r.repairs}, want ${wantRepairs}\n${r.output}`);
  assert.equal(r.builder_requests, 1, `builder requests: got ${r.builder_requests}, want 1\n${r.output}`);
  assert.equal(r.reviews, 0, `review requests: got ${r.reviews}, want 0\n${r.output}`);
  const gotErr = `${r.error_class}/${r.error_reason}`;
  assert.equal(gotErr, wantErr, `outcome error: got ${gotErr}, want ${wantErr}\n${r.output}`);
  assert.equal(r.outcome, 'repo_pre_failing', `result outcome: got ${r.outcome}, want repo_pre_failing\n${r.output}`);
  assert.ok(r.output.includes(wantErr), `Build output missing ${wantErr}:\n${r.output}`);
  assert.ok(!r.output.includes('candidate/no_progress'), `Build output unexpectedly mentions candidate/no_progress:\n${r.output}`);
});

Then(p + 'the other configured checks {string} passed in pass 1', function (names) {
  const r = this[slug];
  for (const name of names.split(', ')) {
    assert.equal(
      r.check_after[name],
      'passed',
      `check ${name} after pass 1: got ${r.check_after[name]}, want passed\n${r.output}`,
    );
  }
  assert.equal(
    r.check_after['make-ci'],
    'failed',
    `pre-failing check make-ci after pass 1: got ${r.check_after['make-ci']}, want failed\n${r.output}`,
  );
});

Then(p + 'the candidate edit is kept with HEAD unchanged and a checkpoint saved', function () {
  const r = this[slug];
  assert.equal(r.head_unchanged, true, `HEAD changed unexpectedly\n${r.output}`);
  assert.equal(r.app_content, 'updated\n', `candidate app.txt: got ${JSON.stringify(r.app_content)}, want "updated\\n"`);
  assert.equal(r.checkpoint_exists, true, `checkpoint missing for later resume\n${r.output}`);
});

Then(p + 'check names in excluded sections are out of scope', function () {
  const cases = this[slug].cases;
  for (const name of ['source_comparison', 'tests', 'trimmed_case_insensitive']) {
    assert.deepEqual(
      cases[name],
      ['make-ci'],
      `outOfScopePreFailing for ${name}: got ${JSON.stringify(cases[name])}, want ["make-ci"]`,
    );
  }
});

Then(p + 'check names in the preamble and other sections stay in scope', function () {
  const cases = this[slug].cases;
  for (const name of ['preamble', 'decisions', 'proof_size', 'feasibility', 'out_of_scope', 'other_section']) {
    assert.deepEqual(
      cases[name],
      [],
      `outOfScopePreFailing for ${name}: got ${JSON.stringify(cases[name])}, want []`,
    );
  }
});

Then(p + 'a failing file path named under Tests stays in scope', function () {
  const cases = this[slug].cases;
  assert.deepEqual(
    cases.failing_file_under_tests,
    [],
    `outOfScopePreFailing for failing_file_under_tests: got ${JSON.stringify(cases.failing_file_under_tests)}, want []`,
  );
});
