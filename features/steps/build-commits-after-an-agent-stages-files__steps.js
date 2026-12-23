'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {AfterAll, Given, When, Then} = require('@cucumber/cucumber');

const P = 'build-commits-after-an-agent-stages-files: ';
const KEY = 'buildCommitsAfterAnAgentStagesFiles';
const TEST = 'TestBuildCommitsAfterAnAgentStagesFilesWitness';
const WITNESS = path.resolve('features/steps/build-commits-after-an-agent-stages-files__driver/witness_test.go.txt');

// The build package's test binary with the witness added through a go overlay: compiled once for
// all scenarios of the run, with no file written into the repository.
let compiled;

function witness() {
  if (compiled) return compiled;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'staging-witness-'));
  compiled = {dir, binary: path.join(dir, 'build.test')};
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('build/build_commits_after_staging_witness_test.go')]: WITNESS}}));
  const args = ['test', '-c', '-overlay', overlay, '-o', compiled.binary, './build'];
  const r = spawnSync('go', args, {encoding: 'utf8', timeout: 100000});
  compiled.failure = r.status === 0 ? '' : `${TEST}: go ${args.join(' ')} exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`;
  return compiled;
}

AfterAll(function () {
  if (compiled) fs.rmSync(compiled.dir, {recursive: true, force: true});
});

function run(plan) {
  const w = witness();
  assert.equal(w.failure, '', w.failure);
  const report = path.join(fs.mkdtempSync(path.join(w.dir, 'run-')), 'report.json');
  const r = spawnSync(w.binary, ['-test.run', `^${TEST}$`, '-test.count=1', '-test.v'], {
    encoding: 'utf8', cwd: path.resolve('build'), timeout: 15000,
    env: {...process.env, STAGING_PLAN: JSON.stringify(plan), STAGING_REPORT: report},
  });
  assert.ok(r.status === 0 && fs.existsSync(report), `${TEST} did not finish: exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

const seen = (world) => world[KEY].report;
const story = (r) => `\n${r.shown}\n${JSON.stringify({...r, shown: undefined, files: undefined}, null, 1)}`;
const plan = (world, kind, command) => {
  world[KEY] = {plan: {Case: kind, Command: command}};
};

Given(P + 'a Build with a protected replacement whose builder runs {string}', function (command) {
  plan(this, 'builder', command);
});

Given(P + 'a Build with a protected replacement whose reviewer repairs with {string}', function (command) {
  plan(this, 'reviewer', command);
});

Given(P + 'a staged-plan Build with a protected replacement whose builder runs {string}', function (command) {
  plan(this, 'staged plan', command);
});

Given(P + 'a Build whose reviewer runs {string} and then ends that review without a verdict', function (command) {
  plan(this, 'no verdict', command);
});

Given(P + 'the user had staged a change, the builder runs {string} and the review rejects the candidate', function (command) {
  plan(this, 'user', command);
});

Given(P + 'a Build with a protected replacement whose builder runs {string} and where someone else stages a file after the last round', function (command) {
  plan(this, 'foreign', command);
});

Given(P + 'a Build without protected replacements whose builder runs {string} while the destination branch gets an unrelated commit', function (command) {
  plan(this, 'moved destination', command);
});

When(P + 'the Build runs', {timeout: 118000}, function () {
  this[KEY].report = run(this[KEY].plan);
});

Then(P + 'the Build lands one commit', function () {
  const r = seen(this);
  assert.deepEqual({exit: r.exit, error: r.error, commits: r.commits}, {exit: 0, error: '', commits: '1'}, story(r));
});

Then(P + 'the Build lands one commit on top of the unrelated commit', function () {
  const r = seen(this);
  assert.ok(r.destination && r.destination !== r.start, `the destination did not move${story(r)}`);
  assert.deepEqual({exit: r.exit, error: r.error, parent: r.parent}, {exit: 0, error: '', parent: r.destination}, story(r));
});

Then(P + 'the committed file {string} has the lines {string}', function (file, lines) {
  const r = seen(this);
  assert.equal(r.files[file], lines.split(', ').map((l) => l + '\n').join(''), `HEAD:${file}${story(r)}`);
});

Then(P + 'the commit has no file {string}', function (file) {
  const r = seen(this);
  assert.equal(r.files[file], undefined, `HEAD:${file}${story(r)}`);
});

Then(P + 'the Build ran {int} reviews', function (count) {
  const r = seen(this);
  assert.equal(r.reviews, count, `reviews${story(r)}`);
});

Then(P + 'the Build ends without a commit', function () {
  const r = seen(this);
  assert.notEqual(r.exit, 0, `exit${story(r)}`);
  assert.equal(r.commits, '0', `commits${story(r)}`);
});

Then(P + 'the Build stops on the internal error {string} without a commit', function (message) {
  const r = seen(this);
  assert.deepEqual({exit: r.exit, error: r.error, commits: r.commits}, {exit: 70, error: message, commits: '0'}, story(r));
});

Then(P + 'while the review ran only {string} was staged', function (file) {
  const r = seen(this);
  assert.deepEqual(r.review_staged, [file], `staged during the review${story(r)}`);
});

Then(P + 'after the Build only {string} is staged', function (file) {
  const r = seen(this);
  assert.deepEqual(r.staged, [file], `staged after the Build${story(r)}`);
});

Then(P + 'the working file {string} still holds {string}', function (file, line) {
  const r = seen(this);
  assert.equal(file, 'extra.txt', 'the witness reports extra.txt');
  assert.equal(r.extra, line + '\n', `${file}${story(r)}`);
});
