'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {AfterAll, Given, When, Then} = require('@cucumber/cucumber');

const P = 'build-compares-capture-with-picture: ';
const KEY = 'buildComparesCaptureWithPicture';
const TEST = 'TestBuildComparesCaptureWithPictureWitness';
const WITNESS = path.resolve('features/steps/build-compares-capture-with-picture__driver/witness_test.go.txt');

// The build package's test binary with the witness added through a go overlay: compiled once for
// all scenarios of the run, with no file written into the repository.
let compiled;

function witness() {
  if (compiled) return compiled;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'compare-witness-'));
  compiled = {dir, binary: path.join(dir, 'build.test')};
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('build/build_compares_capture_with_picture_witness_test.go')]: WITNESS}}));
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
    env: {...process.env, COMPARE_PLAN: JSON.stringify(plan), COMPARE_REPORT: report},
  });
  assert.ok(r.status === 0 && fs.existsSync(report), `${TEST} did not finish: exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

const seen = (world) => world[KEY].report;
const story = (r) => `\n${r.shown}\n${JSON.stringify(r, null, 1)}`;

// "failed: capture a.png by symbolic link" -> {Fault, Kind, Name, Via}
function opened(cell) {
  return cell.split(',').map((s) => s.trim()).filter(Boolean).map((s) => {
    const m = /^(?:(failed|denied|unanswered): )?(picture|capture) (\S+)(?: by (relative path|symbolic link))?$/.exec(s);
    assert.ok(m, `cannot read ${JSON.stringify(s)} in the opens column`);
    return {Fault: m[1] || '', Kind: m[2], Name: m[3], Via: m[4] || ''};
  });
}

Given(P + 'the acceptance run leaves the captures {string}', function (names) {
  this[KEY] = {plan: {Images: true, MaxRounds: 6, Drift: false, Entries: [], Captures: names.split(', '), Rounds: []}};
});

Given(P + 'the Intent has these design references:', function (table) {
  this[KEY].plan.Entries = table.hashes().map((row) => ({File: row.file, Capture: row.capture}));
});

Given(P + 'the builder works in these rounds:', function (table) {
  this[KEY].plan.Rounds = table.hashes().map((row, i) => {
    assert.equal(row.round, String(i + 1), 'the rounds are listed in order');
    return {Edit: row['writes app.txt'], Opens: opened(row.opens)};
  });
});

Given(P + 'the executor has no round limit', function () {
  this[KEY].plan.MaxRounds = 0;
});

Given(P + 'the first review leaves app.txt changed', function () {
  this[KEY].plan.Drift = true;
});

When(P + 'Build runs', {timeout: 118000}, function () {
  this[KEY].report = run(this[KEY].plan);
});

When(P + 'Build runs again with a builder that does not declare images', {timeout: 118000}, function () {
  this[KEY].report = run({...this[KEY].plan, Images: false});
});

Then(P + 'the feedback of round {int} has this text, followed by the paths of picture {string} and kept capture {string}:', function (n, picture, capture, text) {
  const r = seen(this);
  const round = r.rounds[n - 1];
  assert.ok(round, `got ${r.rounds.length} rounds, want a round ${n}${story(r)}`);
  const at = round.feedback.indexOf(text);
  assert.ok(at >= 0, `the feedback of round ${n} lacks the text; got ${JSON.stringify(round.feedback)}`);
  const rest = round.feedback.slice(at + text.length);
  assert.ok(path.isAbsolute(r.pictures[picture]) && rest.includes(r.pictures[picture]), `got ${JSON.stringify(rest)}, want the picture ${r.pictures[picture]}`);
  assert.ok(round.captures[capture], `the run folder keeps no capture ${capture}${story(r)}`);
  assert.ok(rest.includes(round.captures[capture]), `got ${JSON.stringify(rest)}, want the kept capture ${round.captures[capture]}`);
  this[KEY].text = text;
});

Then(P + 'the kept capture {string} named in round {int} is inside the run folder', function (name, n) {
  const r = seen(this);
  const rel = path.relative(r.run_dir, r.rounds[n - 1].captures[name]);
  assert.ok(rel && !rel.startsWith('..') && !path.isAbsolute(rel), `got ${r.rounds[n - 1].captures[name]}, want a file inside ${r.run_dir}`);
});

Then(P + 'no review has started before round {int}', function (n) {
  const r = seen(this);
  assert.ok(r.rounds[n - 1], `got ${r.rounds.length} rounds, want a round ${n}${story(r)}`);
  assert.equal(r.rounds[n - 1].reviews, 0, `reviews before round ${n}`);
});

function asked(r, n) {
  const round = r.rounds[n - 1];
  assert.ok(round, `got ${r.rounds.length} rounds, want a round ${n}${story(r)}`);
  return round.feedback.includes('compare what you built with the approved picture');
}

Then(P + 'the comparison is asked for in exactly the rounds {string}', function (list) {
  const r = seen(this);
  const got = r.rounds.map((_, i) => i + 1).filter((n) => asked(r, n)).join(', ');
  assert.equal(got, list, `rounds that were asked for the comparison${story(r)}`);
});

Then(P + 'round {int} names another kept capture {string} than round {int}', function (later, name, earlier) {
  const r = seen(this);
  assert.ok(asked(r, later) && asked(r, earlier), `want the comparison in rounds ${earlier} and ${later}${story(r)}`);
  const [a, b] = [r.rounds[earlier - 1].captures[name], r.rounds[later - 1].captures[name]];
  assert.notEqual(b, a, 'the kept capture of the later pass');
  assert.ok(r.rounds[later - 1].feedback.includes(b), `the feedback of round ${later} lacks ${b}`);
  assert.ok(!r.rounds[later - 1].feedback.includes(a), `the feedback of round ${later} still names ${a}`);
});

Then(P + 'the feedback of round {int} names neither {string} nor {string}', function (n, one, other) {
  const feedback = seen(this).rounds[n - 1].feedback;
  for (const name of [one, other]) assert.ok(!feedback.includes(name), `the feedback of round ${n} names ${name}: ${feedback}`);
});

Then(P + 'the Build lands after {int} round(s), {int} verification pass(es) and {int} review(s)', function (rounds, passes, reviews) {
  const r = seen(this);
  assert.deepEqual({outcome: r.outcome, commits: r.commits, rounds: r.rounds.length, passes: r.passes, reviews: r.reviews},
    {outcome: 'landed', commits: '1', rounds, passes, reviews}, story(r));
});

Then(P + 'the Build stops after {int} rounds as {string} and names the pair {string} and {string}', function (rounds, stop, picture, capture) {
  const r = seen(this);
  assert.equal(r.exit, 1, `exit${story(r)}`);
  assert.ok(r.shown.includes(stop), `got ${r.shown}, want ${stop}`);
  assert.deepEqual({rounds: r.rounds.length, reviews: r.reviews, commits: r.commits}, {rounds, reviews: 0, commits: '0'}, story(r));
  for (const file of [r.pictures[picture], r.rounds[rounds - 1].captures[capture]]) {
    assert.ok(r.shown.includes(file), `got ${r.shown}, want the file ${file}`);
  }
});

Then(P + 'app.txt holds {string}', function (text) {
  assert.equal(seen(this).app, text, 'app.txt in the checkout');
});

Then(P + 'the run log has {int} {string} event(s)', function (n, name) {
  const r = seen(this);
  assert.equal((r.events[name] || []).length, n, `${name} events${story(r)}`);
});

Then(P + 'the last {string} event has the committed tree', function (name) {
  const r = seen(this);
  assert.equal(r.events[name].at(-1).tree, r.tree, `tree of the last ${name} event`);
});

Then(P + 'the last {string} event has the pair {string} and {string} of round {int}', function (name, picture, capture, n) {
  const r = seen(this);
  const pairs = JSON.stringify(r.events[name].at(-1).pairs);
  for (const file of [r.pictures[picture], r.rounds[n - 1].captures[capture]]) {
    assert.ok(pairs && pairs.includes(file), `got pairs ${pairs}, want the file ${file}`);
  }
});
