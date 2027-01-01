const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { After, Given, Then, When } = require('@cucumber/cucumber');

const runFile = promisify(execFile);
const worldKey = 'build-reviews-what-it-commits';
const ownFolder = '.kogen/intents/sample-intent/';

After(async function () {
  const state = this[worldKey];
  if (state && state.tmpDir) {
    await fs.rm(state.tmpDir, { recursive: true, force: true });
  }
});

Given('build-reviews-what-it-commits: a freshly approved Intent whose reviewer approves', function () {
  this[worldKey] = { mode: 'approve' };
});

Given('build-reviews-what-it-commits: a reviewer that repairs the candidate before approving', function () {
  this[worldKey] = { mode: 'repair' };
});

Given('build-reviews-what-it-commits: a reviewer that finds an approved scenario unmet', function () {
  this[worldKey] = { mode: 'unmet' };
});

Given('build-reviews-what-it-commits: a builder that adds a file to another Intent folder', function () {
  this[worldKey] = { mode: 'other-intent' };
});

Given('build-reviews-what-it-commits: a Build that is stopped while its review runs', function () {
  this[worldKey] = { mode: 'resume' };
});

When('build-reviews-what-it-commits: the Build runs', { timeout: 180000 }, async function () {
  const state = this[worldKey];
  state.tmpDir = await fs.mkdtemp(path.join(os.tmpdir(), 'kogen-review-commits-bin-'));
  const binary = path.join(state.tmpDir, 'driver');
  await runFile('go', ['build', '-o', binary, './features/steps/build-reviews-what-it-commits__driver'], {
    timeout: 120000,
    maxBuffer: 10 * 1024 * 1024,
  });
  const { stdout } = await runFile(binary, [state.mode], { timeout: 120000, maxBuffer: 50 * 1024 * 1024 });
  state.report = JSON.parse(stdout);
});

function assertLanded(report) {
  assert.equal(report.exit, 0, `build exit got ${report.exit}, want 0; ${report.error}\n${report.output}`);
  assert.equal(report.head_changed, true, 'got no new commit, want one');
  assert.equal(report.last_verdict, 'approve', `last verdict got ${report.last_verdict}, want approve: ${report.last_findings}`);
  assert.deepEqual(report.committed_files.filter((f) => f.startsWith(ownFolder)), [], 'the commit holds the own Intent folder');
  assert.equal(report.intent_files_on_disk, true, 'the Intent files are gone from disk');
}

function assertReviewedWithoutOwnFolder(report) {
  assert.ok(report.review_requests.length > 0, 'got no review request, want at least one');
  for (const request of report.review_requests) {
    for (const shown of [`b/${ownFolder}`, `--- ${ownFolder}`]) {
      assert.ok(!request.includes(shown), `the review was given a change under the own Intent folder: ${shown}`);
    }
  }
  assert.doesNotMatch(report.last_findings, /committed intent path/);
}

Then('build-reviews-what-it-commits: it lands and the review saw no change in its own Intent folder', function () {
  const { report } = this[worldKey];
  assertLanded(report);
  assertReviewedWithoutOwnFolder(report);
});

Then('build-reviews-what-it-commits: the commit has the content the last review approved', function () {
  const { report } = this[worldKey];
  assertLanded(report);
  assertReviewedWithoutOwnFolder(report);
  assert.ok(report.review_requests.length >= 2, `review requests got ${report.review_requests.length}, want a later round`);
  assert.notEqual(report.approved_vs_commit, null, 'got no approved tree to compare');
  assert.equal(report.committed_app, 'candidate\nrepaired', `committed app got ${JSON.stringify(report.committed_app)}`);
  const outside = report.approved_vs_commit.filter((f) => !f.startsWith(ownFolder));
  assert.deepEqual(outside, [], 'the commit differs from the approved content');
});

Then('build-reviews-what-it-commits: the review received the contract and its finding stops the Build', function () {
  const { report } = this[worldKey];
  assert.ok(report.review_requests.length > 0, 'got no review request, want at least one');
  const first = report.review_requests[0];
  assert.ok(first.includes('Update sample app'), 'the review did not receive the approved Intent');
  assert.ok(first.includes('Scenario: Greets the reviewer'), 'the review did not receive the approved scenario');
  assert.match(report.last_findings, /unmet scenario: Greets the reviewer/);
  assert.notEqual(report.exit, 0, 'got a successful Build, want it stopped by the finding');
  assert.equal(report.head_changed, false, 'got a commit, want none');
  assertReviewedWithoutOwnFolder(report);
});

Then('build-reviews-what-it-commits: the Build is refused and nothing is committed', function () {
  const { report } = this[worldKey];
  assert.notEqual(report.exit, 0, `got exit 0, want a refusal\n${report.output}`);
  assert.equal(report.head_changed, false, 'got a commit, want none');
  assert.match(`${report.error}\n${report.output}`, /\.kogen\/intents\/other\/added\.md/);
});

Then('build-reviews-what-it-commits: resuming it lands and the review saw no change in its own Intent folder', function () {
  const { report } = this[worldKey];
  assert.notEqual(report.first_exit, 0, `first run got exit 0, want a stop: ${report.first_error}`);
  assert.ok(report.review_requests.length >= 2, `review requests got ${report.review_requests.length}, want the stopped one and the resumed one`);
  assertLanded(report);
  assertReviewedWithoutOwnFolder(report);
});
