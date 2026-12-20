'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const p = 'inspect-agrees-with-resume: ';
const fixture = path.resolve('features/steps/inspect-agrees-with-resume__driver/witness_test.go.txt');

Given(p + 'the witness driver is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing witness driver: ${fixture}`);
});

When(p + 'the witness runs {string}', {timeout: 110000}, function (caseName) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-inspect-resume-'));
  try {
    const overlay = path.join(dir, 'overlay.json');
    const report = path.join(dir, 'report.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: {[path.resolve('build/inspect_agrees_with_resume_witness_test.go')]: fixture},
    }));
    const args = ['test', '-overlay', overlay, '-count=1', '-run', '^TestInspectAgreesWithResumeWitness$', './build'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      timeout: 105000,
      env: {...process.env, INSPECT_RESUME_WITNESS_CASE: caseName, INSPECT_RESUME_WITNESS_OUT: report},
    });
    const info = `go ${args.join(' ')} (case=${caseName}): required TestInspectAgreesWithResumeWitness, exit ${r.status}\n${r.stdout}\n${r.stderr}\n${r.error || ''}`;
    assert.equal(r.status, 0, info);
    assert.ok(fs.existsSync(report), `TestInspectAgreesWithResumeWitness did not produce its report; ${info}`);
    this.report = JSON.parse(fs.readFileSync(report, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
});

Then(
  p + 'facts report resume_status {string}, completion excludes the Build from resume, and the checkpoint refusal matches resume',
  function (wantStatus) {
    const r = this.report;
    assert.equal(r.facts_resume_status, wantStatus, `facts resume_status = ${JSON.stringify(r.facts_resume_status)}, want ${JSON.stringify(wantStatus)}`);
    assert.equal(r.catalog_resume_status, wantStatus, `catalog resume_status = ${JSON.stringify(r.catalog_resume_status)}, want ${JSON.stringify(wantStatus)}`);
    assert.equal(r.in_completion_resume, false, 'expected Build to be excluded from completion.json resume list');
    assert.equal(r.in_completion_inspect, true, 'expected Build to remain in completion.json inspect list');
    assert.equal(r.checkpoint_err, '', `CheckpointBuilderRefusal error: ${r.checkpoint_err}`);
    assert.ok(r.checkpoint_refusal && r.checkpoint_refusal.length > 0, 'expected non-empty checkpoint refusal reason');
    assert.ok(
      r.checkpoint_refusal.includes('ended with a blocking finding that only that reviewer\'s own new decision can clear'),
      `unexpected checkpoint refusal: ${r.checkpoint_refusal}`,
    );
    assert.equal(r.resume_class, 'candidate', `resume class = ${r.resume_class}, want candidate`);
    assert.equal(r.resume_reason, 'resume_refused', `resume reason = ${r.resume_reason}, want resume_refused`);
    assert.ok(
      (r.resume_detail || '').includes(r.checkpoint_refusal),
      `resume detail ${JSON.stringify(r.resume_detail)} does not contain checkpoint refusal ${JSON.stringify(r.checkpoint_refusal)}`,
    );
  },
);

Then(
  p + 'the checkpoint refusal for each case matches the resume refusal detail',
  function () {
    const cases = [
      {key: 'missing_base', phrase: 'records no complete green pass that review started from'},
      {key: 'unreadable_state', phrase: 'its saved state cannot be read'},
    ];
    for (const c of cases) {
      const r = this.report[c.key];
      assert.ok(r, `missing subcase ${c.key}`);
      assert.equal(r.checkpoint_err, '', `${c.key}: CheckpointBuilderRefusal error: ${r.checkpoint_err}`);
      assert.ok(r.checkpoint_refusal && r.checkpoint_refusal.includes(c.phrase), `${c.key}: checkpoint refusal ${JSON.stringify(r.checkpoint_refusal)} missing ${JSON.stringify(c.phrase)}`);
      assert.equal(r.resume_class, 'candidate', `${c.key}: resume class = ${r.resume_class}`);
      assert.equal(r.resume_reason, 'resume_refused', `${c.key}: resume reason = ${r.resume_reason}`);
      assert.ok(
        (r.resume_detail || '').includes(r.checkpoint_refusal),
        `${c.key}: resume detail ${JSON.stringify(r.resume_detail)} does not contain checkpoint refusal ${JSON.stringify(r.checkpoint_refusal)}`,
      );
    }
  },
);

Then(
  p + 'facts report resume_status {string}, completion includes the Build in resume, checkpoint refusal is empty, and resume lands',
  function (wantStatus) {
    const r = this.report;
    assert.equal(r.facts_resume_status, wantStatus, `facts resume_status = ${JSON.stringify(r.facts_resume_status)}, want ${JSON.stringify(wantStatus)}`);
    assert.equal(r.catalog_resume_status, wantStatus, `catalog resume_status = ${JSON.stringify(r.catalog_resume_status)}, want ${JSON.stringify(wantStatus)}`);
    assert.equal(r.in_completion_resume, true, 'expected resumable Build to be included in completion.json resume list');
    assert.equal(r.in_completion_inspect, true, 'expected Build to be included in completion.json inspect list');
    assert.equal(r.checkpoint_err, '', `CheckpointBuilderRefusal error: ${r.checkpoint_err}`);
    assert.equal(r.checkpoint_refusal, '', `expected empty checkpoint refusal, got ${JSON.stringify(r.checkpoint_refusal)}`);
    assert.equal(r.resume_exit, 0, `expected resume exit 0, got ${r.resume_exit}; detail=${r.resume_detail}`);
    assert.equal(r.commits, '1', `expected 1 landed commit, got ${r.commits}`);
  },
);
