'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const p = 'build-checks-one-time-proofs: ';
const fixture = path.resolve('features/steps/build-checks-one-time-proofs__driver/witness_test.go.txt');

Given(p + 'the witness driver is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing witness driver: ${fixture}`);
});

When(p + 'Build runs the {string} witness', {timeout: 110000}, function (caseName) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-onetime-witness-'));
  try {
    const overlay = path.join(dir, 'overlay.json');
    const report = path.join(dir, 'report.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: {[path.resolve('build/one_time_proof_witness_test.go')]: fixture},
    }));
    const args = ['test', '-overlay', overlay, '-count=1', '-run', '^TestOneTimeProofWitness$', './build'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      timeout: 105000,
      env: {...process.env, ONE_TIME_WITNESS_CASE: caseName, ONE_TIME_WITNESS_OUT: report},
    });
    const info = `go ${args.join(' ')} (case=${caseName}): required TestOneTimeProofWitness, exit ${r.status}\n${r.stdout}\n${r.stderr}\n${r.error || ''}`;
    assert.equal(r.status, 0, info);
    assert.ok(fs.existsSync(report), `TestOneTimeProofWitness did not produce its report; ${info}`);
    this.report = JSON.parse(fs.readFileSync(report, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
});

Then(
  p + 'the Build lands one commit with {string} removed, no extra file kept, and the proof {string} listed as passed',
  function (removedFile, proofName) {
    const r = this.report;
    assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.error_message}; stdout=${r.stdout}; stderr=${r.stderr}`);
    assert.equal(r.commits, 1, `expected 1 landed commit, got ${r.commits}`);
    assert.equal(r.gone_in_head, false, `expected ${removedFile} to be absent in HEAD`);
    assert.equal(r.feature_in_head, false, 'expected no acceptance.feature added to HEAD');
    assert.deepEqual(r.extra_files_added, [], `expected no extra files added to HEAD, got ${JSON.stringify(r.extra_files_added)}`);
    const checks = Array.isArray(r.outcome_checks) ? r.outcome_checks : [];
    const passedCheck = checks.some((c) => c.name === proofName && c.status === 0);
    const listedInStdout = (r.stdout || '').includes(`${proofName} passed`);
    assert.ok(
      passedCheck || listedInStdout,
      `expected result to list proof ${JSON.stringify(proofName)} as passed; checks=${JSON.stringify(checks)} stdout=${r.stdout}`,
    );
  },
);

Then(
  p + 'the Build ends without a commit and its output names the failing proof {string} and command {string}',
  function (proofName, command) {
    const r = this.report;
    assert.notEqual(r.exit, 0, `expected nonzero exit when proof fails, got 0; stdout=${r.stdout}`);
    assert.equal(r.commits, 0, `expected 0 commits when proof fails, got ${r.commits}`);
    assert.equal(r.gone_in_head, true, 'expected gone.txt to remain in HEAD');
    const combined = `${r.stdout || ''}\n${r.stderr || ''}\n${r.error_message || ''}\n${JSON.stringify(r.outcome_checks || [])}`;
    assert.ok(combined.includes(proofName), `expected output to name failing proof ${JSON.stringify(proofName)}; got:\n${combined}`);
    assert.ok(combined.includes(command), `expected output to name failing command ${JSON.stringify(command)}; got:\n${combined}`);
  },
);

Then(
  p + 'the Build lands one commit with {string} removed and the second round was given the failing proof {string}',
  function (removedFile, proofName) {
    const r = this.report;
    assert.equal(r.exit, 0, `expected exit 0 after repair, got ${r.exit}; err=${r.error_message}; stdout=${r.stdout}; stderr=${r.stderr}`);
    assert.equal(r.commits, 1, `expected 1 landed commit, got ${r.commits}`);
    assert.equal(r.gone_in_head, false, `expected ${removedFile} to be absent in HEAD`);
    assert.ok(
      (r.second_request || '').includes(proofName),
      `expected second round request to include failing proof ${JSON.stringify(proofName)}; got:\n${r.second_request}`,
    );
  },
);

Then(
  p + 'the Build does not land while the proof fails and lands once both the scenario and proof pass',
  function () {
    const failCase = this.report.failing;
    const passCase = this.report.passing;
    assert.notEqual(failCase.exit, 0, `expected nonzero exit while proof fails, got 0; stdout=${failCase.stdout}`);
    assert.equal(failCase.commits, 0, `expected 0 commits while proof fails, got ${failCase.commits}`);
    assert.equal(passCase.exit, 0, `expected exit 0 when scenario and proof pass, got ${passCase.exit}; err=${passCase.error_message}; stdout=${passCase.stdout}`);
    assert.equal(passCase.commits, 1, `expected 1 commit when scenario and proof pass, got ${passCase.commits}`);
    assert.equal(passCase.gone_in_head, false, 'expected gone.txt to be absent in HEAD after landing');
  },
);

Then(
  p + 'the Build ends with a non-internal refusal naming {string}',
  function (missingPath) {
    const r = this.report;
    assert.notEqual(r.exit, 0, `expected nonzero refusal exit, got 0; stdout=${r.stdout}`);
    assert.notEqual(r.exit, 70, `expected non-internal refusal (not exit 70), got exit 70; err=${r.error_message}; stdout=${r.stdout}`);
    assert.equal(r.commits, 0, `expected 0 commits on refusal, got ${r.commits}`);
    assert.notEqual(r.error_category, 'internal', `expected non-internal error category, got ${r.error_category}`);
    assert.notEqual(r.error_category, 'controller', `expected non-controller error category, got ${r.error_category}`);
    assert.notEqual(r.error_kind, 'error', `expected non-internal error kind, got ${r.error_kind}`);
    assert.notEqual(r.error_kind, 'internal_error', `expected non-internal error kind, got ${r.error_kind}`);
    const combined = `${r.error_message || ''}\n${r.stdout || ''}\n${r.stderr || ''}`;
    assert.ok(combined.includes(missingPath), `expected refusal to name ${JSON.stringify(missingPath)}; got:\n${combined}`);
  },
);
