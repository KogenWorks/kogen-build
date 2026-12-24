'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {AfterAll, Given, When, Then} = require('@cucumber/cucumber');

const P = 'screen-build-never-drives-the-simulator: ';
const KEY = 'screenBuildNeverDrivesTheSimulator';
const TEST = 'TestScreenBuildNeverDrivesTheSimulatorWitness';
const WITNESS = path.resolve('features/steps/screen-build-never-drives-the-simulator__driver/witness_test.go.txt');
const FEATURE = '.kogen/intents/fixture/acceptance.feature';
const BLOCK = '# Looking at the screen';

// The build package's test binary with the witness added through a go overlay: compiled once for
// all scenarios of the run, with no file written into the repository.
let compiled;

function witness() {
  if (compiled) return compiled;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'screen-witness-'));
  compiled = {dir, binary: path.join(dir, 'build.test')};
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('build/screen_build_never_drives_the_simulator_witness_test.go')]: WITNESS}}));
  const args = ['test', '-c', '-overlay', overlay, '-o', compiled.binary, './build'];
  const r = spawnSync('go', args, {encoding: 'utf8', timeout: 110000});
  compiled.failure = r.status === 0 ? '' : `go ${args.join(' ')} exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`;
  return compiled;
}

AfterAll(function () {
  if (compiled) fs.rmSync(compiled.dir, {recursive: true, force: true});
});

function run(plan) {
  const w = witness();
  assert.equal(w.failure, '', w.failure);
  const dir = fs.mkdtempSync(path.join(w.dir, 'run-'));
  const report = path.join(dir, 'report.json');
  const r = spawnSync(w.binary, ['-test.run', `^${TEST}$`, '-test.count=1', '-test.v'], {
    encoding: 'utf8', cwd: path.resolve('build'), timeout: 60000,
    env: {...process.env, SCREEN_PLAN: JSON.stringify(plan), SCREEN_REPORT: report},
  });
  assert.ok(r.status === 0 && fs.existsSync(report), `${TEST} did not finish: exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

const seen = (world) => world[KEY].report;
const story = (r) => `\nexit ${r.exit}, commits ${r.commits}, acceptance runs ${JSON.stringify(r.runs)}\n${r.shown}`;
const lines = (r) => r.opening.split('\n');
const onStart = (r) => r.runs.filter((line) => line.startsWith('baseline'));

Given(P + 'a made-up project whose start commit holds an executable {string}', function (script) {
  assert.equal(script, 'scripts/screen');
  this[KEY] = {plan: {Script: 'executable', References: [], StepFile: false, Recorded: false, Base: 'fails Second', Rounds: [], Edit: '', ReviewEdit: ''}};
});

Given(P + 'the Intent has the design references {string}', function (names) {
  this[KEY].plan.References = names.split(', ');
});

Given(P + 'the Acceptance list names only the feature', function () {
  this[KEY].plan.StepFile = false;
});

Given(P + 'the Acceptance list names the feature and a step file', function () {
  this[KEY].plan.StepFile = true;
});

Given(P + 'the builder writes the file {string}', function (file) {
  this[KEY].plan.Edit = file;
});

Given(P + 'the review writes the file {string}', function (file) {
  this[KEY].plan.ReviewEdit = file;
});

Given(P + 'the builder fails every scenario in its first round and passes them in its second', function () {
  this[KEY].plan.Rounds = ['red', 'candidate'];
});

Given(P + 'the approval records no scenario result', function () {
  this[KEY].plan.Recorded = false;
});

Given(P + 'the approval records a failed result for every scenario', function () {
  this[KEY].plan.Recorded = true;
});

Given(P + 'on the start commit the acceptance command passes every scenario', function () {
  this[KEY].plan.Base = 'passes';
});

Given(P + 'on the start commit the acceptance command fails the scenario {string}', function (name) {
  assert.equal(name, 'Second');
  this[KEY].plan.Base = 'fails Second';
});

Given(P + 'on the start commit the acceptance command does not run', function () {
  this[KEY].plan.Base = 'does not run';
});

When(P + 'Build runs', {timeout: 118000}, function () {
  this[KEY].report = run(this[KEY].plan);
});

When(P + 'Build runs again with {string} not executable', {timeout: 118000}, function (script) {
  assert.equal(script, 'scripts/screen');
  this[KEY].report = run({...this[KEY].plan, Script: 'plain', Base: 'passes'});
});

When(P + 'Build runs again with no design reference', {timeout: 118000}, function () {
  this[KEY].report = run({...this[KEY].plan, References: [], Base: 'passes'});
});

Then(P + 'the opening message holds this block:', function (block) {
  const r = seen(this);
  assert.ok(r.opening.includes(block + '\n'), `the opening message lacks the block; it has ${JSON.stringify(lines(r).filter((l) => /^(acceptance:|# Looking|scripts)/.test(l)))}`);
  this[KEY].block = block;
});

Then(P + 'the block is followed by one script line for each of {string}', function (names) {
  const r = seen(this);
  const want = names.split(', ');
  const rest = r.opening.slice(r.opening.indexOf(this[KEY].block) + this[KEY].block.length).replace(/^\n+/, '').split('\n');
  want.forEach((name, i) => {
    const line = rest[i] || '';
    assert.ok(line.startsWith(`scripts/screen ${name} `), `line ${i + 1} after the block is ${JSON.stringify(line)}, want one starting "scripts/screen ${name}"`);
    const fields = line.split(' ');
    assert.equal(fields.length, 4, `line ${JSON.stringify(line)}: script, capture name, picture, output folder`);
    assert.equal(fields[2], r.pictures[`${name}.png`], 'the path of the cited picture');
    const folder = fields[3];
    assert.ok(path.isAbsolute(folder) && path.relative(r.root, folder).startsWith('..'), `output folder ${folder} is not outside the checkout ${r.root}`);
    assert.equal(r.folders[folder], true, `the Build did not create the output folder ${folder}`);
  });
  assert.equal(lines(r).filter((l) => l.startsWith('scripts/screen ')).length, want.length, 'script lines in the opening message');
});

Then(P + 'no line of the opening message starts with {string}', function (prefix) {
  assert.deepEqual(lines(seen(this)).filter((l) => l.startsWith(prefix)), []);
});

Then(P + 'the opening message has the acceptance command line and no screen block', function () {
  const r = seen(this);
  const today = `acceptance: ${r.acceptance} (runs ${FEATURE})\n\n# Changing existing code and tests\n`;
  assert.ok(r.opening.includes(today), `got ${JSON.stringify(lines(r).filter((l) => l.startsWith('acceptance:')))}, want today's acceptance line in its place`);
  assert.ok(!r.opening.includes(BLOCK), 'the opening message has the screen block');
});

Then(P + 'Build commits {string}', function (file) {
  const r = seen(this);
  assert.deepEqual({exit: r.exit, commits: r.commits}, {exit: 0, commits: '1'}, story(r));
  assert.ok(r.changed.includes(file), `the commit changed ${JSON.stringify(r.changed)}, want ${file}`);
});

Then(P + 'Build ends without a commit and names {string}', function (file) {
  const r = seen(this);
  assert.deepEqual({exit: r.exit, commits: r.commits}, {exit: 1, commits: '0'}, story(r));
  assert.ok(r.shown.includes(file), `the output does not name ${file}${story(r)}`);
});

Then(P + 'Build stops without a commit as {string} and names the scenarios {string}', function (reason, names) {
  const r = seen(this);
  assert.deepEqual({exit: r.exit, commits: r.commits}, {exit: 1, commits: '0'}, story(r));
  assert.ok(r.shown.includes(reason), `want the reason ${reason}${story(r)}`);
  for (const name of names.split(', ')) assert.ok(r.shown.includes(name), `the stop does not name ${name}${story(r)}`);
});

Then(P + 'the acceptance ran once on the start commit, with the Intent\'s files and none of the builder\'s', function () {
  const r = seen(this);
  assert.deepEqual(onStart(r), ['baseline feature steps'], `each run is app.txt and the files found${story(r)}`);
});

Then(P + 'the acceptance never ran on the start commit', function () {
  const r = seen(this);
  assert.deepEqual(onStart(r), [], story(r));
});

Then(P + 'the run on the start commit came after the run of the first green pass', function () {
  const r = seen(this);
  assert.deepEqual(r.runs, ['red feature steps added', 'candidate feature steps added', 'baseline feature steps'], story(r));
});

// The events that name the start commit, between the first green pass and the commit.
function baseEvents(r) {
  const names = r.events.map((e) => e.name);
  const green = names.indexOf('green pass');
  const commit = names.indexOf('commit');
  assert.ok(green >= 0 && commit > green, `events ${names.join(', ')}: want a green pass before the commit`);
  const found = r.events.slice(green + 1, commit).filter((e) => e.text.includes(r.start));
  assert.ok(found.length > 0, `no event between the first green pass and the commit names the start commit ${r.start}: ${names.join(', ')}`);
  return found;
}

Then(P + 'an event between the first green pass and the commit records the run on the start commit', function () {
  baseEvents(seen(this));
});

Then(P + 'that event names the scenario {string}', function (name) {
  const found = baseEvents(seen(this));
  assert.ok(found.some((e) => e.text.includes(name)), `no such event names ${name}: ${found.map((e) => e.text).join('\n')}`);
});
