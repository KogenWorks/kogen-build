'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {AfterAll, Given, When, Then} = require('@cucumber/cucumber');

const p = 'build-refuses-added-silencing: ';
const TEST = 'TestAddedSilencingWitness';
const fixture = path.resolve('features/steps/build-refuses-added-silencing__driver/witness_test.go.txt');
const closingSentence = 'Repair the code that the check reports and remove the silencing comment. Only the approved Intent can permit one, and it cannot be changed in this Build.';
const briefRule = 'When a check reports a finding, repair the code. Never add a comment or annotation that silences a check, and never change a lint configuration to get a pass; Kogen refuses both unless the approved Intent permits that exact rule and file.';
const manifestEnd = 'Protection is whole-file: if a combined check-definition manifest is listed above, it cannot be edited for dependencies either.';

let compiled;

function witnessBinary() {
  if (compiled) return compiled;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-silencing-witness-'));
  compiled = {dir, binary: path.join(dir, 'build.test')};
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({
    Replace: {[path.resolve('build/added_silencing_witness_test.go')]: fixture},
  }));
  const args = ['test', '-c', '-overlay', overlay, '-o', compiled.binary, './build'];
  const r = spawnSync('go', args, {encoding: 'utf8', timeout: 110000});
  compiled.failure = r.status === 0 ? '' : `go ${args.join(' ')} exit ${r.status}\n${r.stdout}${r.stderr}${r.error || ''}`;
  return compiled;
}

AfterAll(function () {
  if (compiled) {
    fs.rmSync(compiled.dir, {recursive: true, force: true});
    compiled = null;
  }
});

function countOccurrences(haystack, needle) {
  let count = 0;
  let pos = 0;
  while (true) {
    const idx = haystack.indexOf(needle, pos);
    if (idx === -1) return count;
    count++;
    pos = idx + needle.length;
  }
}

function hasFailingCheck(rep, name) {
  const checks = Array.isArray(rep.outcome_checks) ? rep.outcome_checks : [];
  if (checks.some((c) => c.name === name && c.status !== 0)) return true;
  return (rep.second_request || '').includes(name);
}

Given(p + 'the witness driver is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing witness driver: ${fixture}`);
});

When(p + 'Build runs the {string} witness', {timeout: 110000}, function (caseName) {
  const w = witnessBinary();
  assert.equal(w.failure, '', w.failure);
  const runDir = fs.mkdtempSync(path.join(w.dir, 'run-'));
  const report = path.join(runDir, 'report.json');
  const args = ['-test.run', `^${TEST}$`, '-test.count=1', '-test.v'];
  const r = spawnSync(w.binary, args, {
    encoding: 'utf8',
    cwd: path.resolve('build'),
    timeout: 90000,
    env: {...process.env, SILENCING_WITNESS_CASE: caseName, SILENCING_WITNESS_OUT: report},
  });
  const outcome = r.error ? `error: ${r.error.message}` : `exit ${r.status}`;
  const info = `${w.binary} ${args.join(' ')} (package ./build, required test ${TEST}, case=${caseName}, ${outcome})\n${r.stdout}\n${r.stderr}`;
  assert.equal(r.status, 0, info);
  assert.ok(
    (r.stdout || '').includes(`--- PASS: ${TEST}`) && !(r.stdout || '').includes('[no tests to run]'),
    `${TEST} did not run or did not pass; ${info}`,
  );
  assert.ok(fs.existsSync(report), `${TEST} did not produce its report; ${info}`);
  this.buildRefusesAddedSilencing = JSON.parse(fs.readFileSync(report, 'utf8'));
});

Then(
  p + 'pass 1 fails {string} with {string}, line {int}, {string} and the closing sentence, and after removal pass 2 lands with only configured checks',
  function (checkName, filePath, lineNo, rule) {
    const r = this.buildRefusesAddedSilencing;
    assert.equal(r.exit, 0, `expected exit 0 after repair, got ${r.exit}; err=${r.error_message}; stdout=${r.stdout}`);
    assert.equal(r.commits, 1, `expected 1 landed commit, got ${r.commits}`);
    const fb = r.second_request || '';
    assert.ok(fb.includes(checkName), `expected round 2 feedback to name ${checkName}; got:\n${fb}`);
    assert.ok(fb.includes(filePath), `expected round 2 feedback to name ${filePath}; got:\n${fb}`);
    assert.ok(fb.includes(String(lineNo)), `expected round 2 feedback to include line ${lineNo}; got:\n${fb}`);
    assert.ok(fb.includes(rule), `expected round 2 feedback to include rule ${rule}; got:\n${fb}`);
    assert.ok(fb.includes(closingSentence), `expected round 2 feedback to include closing sentence; got:\n${fb}`);
    const checks = Array.isArray(r.outcome_checks) ? r.outcome_checks : [];
    assert.deepEqual(
      checks.map((c) => c.name),
      ['always-pass'],
      `expected clean pass 2 to record only configured checks, got ${JSON.stringify(checks)}`,
    );
  },
);

Then(
  p + 'the Build stops as candidate no_progress without a commit and not as a host failure',
  function () {
    const r = this.buildRefusesAddedSilencing;
    assert.equal(r.exit, 1, `expected exit 1 (candidate/no_progress), got ${r.exit}; category=${r.error_category} kind=${r.error_kind} msg=${r.error_message}\n${r.stdout}`);
    assert.equal(r.commits, 0, `expected 0 commits, got ${r.commits}`);
    assert.equal(r.error_category, 'candidate', `expected candidate category, got ${r.error_category}; kind=${r.error_kind} msg=${r.error_message}`);
    assert.equal(r.error_kind, 'no_progress', `expected no_progress kind, got ${r.error_kind}; msg=${r.error_message}`);
    assert.notEqual(r.error_kind, 'host_or_base_failure', 'added-silencing must never trigger host_or_base_failure');
    assert.ok(r.passes >= 2, `expected at least 2 verification passes before stop, got ${r.passes}`);
    assert.ok(hasFailingCheck(r, 'added-silencing'), `expected added-silencing in failing checks; got ${JSON.stringify(r.outcome_checks)}`);
  },
);

Then(
  p + 'the permitted silence lands while wrong file, wrong rule and permission lines in README or code fail {string} and editing the Intent stops as changed baseline',
  function (checkName) {
    const r = this.buildRefusesAddedSilencing;
    assert.equal(r.permitted.exit, 0, `expected permitted case to land, got exit ${r.permitted.exit}; err=${r.permitted.error_message}\n${r.permitted.stdout}`);
    assert.equal(r.permitted.commits, 1, `expected 1 commit for permitted silence, got ${r.permitted.commits}`);

    for (const key of ['wrong_file', 'wrong_rule', 'wrong_location']) {
      const sub = r[key];
      assert.notEqual(sub.exit, 0, `expected ${key} to fail, got exit 0`);
      assert.equal(sub.commits, 0, `expected 0 commits for ${key}, got ${sub.commits}`);
      assert.ok(hasFailingCheck(sub, checkName), `expected ${key} to fail ${checkName}; checks=${JSON.stringify(sub.outcome_checks)} fb=${sub.second_request}`);
    }

    assert.notEqual(r.intent_edited.exit, 0, 'expected editing Intent to stop Build');
    assert.equal(r.intent_edited.commits, 0, `expected 0 commits when Intent edited, got ${r.intent_edited.commits}`);
    assert.equal(
      r.intent_edited.error_kind,
      'baseline_changed',
      `expected baseline_changed when Intent edited, got ${r.intent_edited.error_category}/${r.intent_edited.error_kind}: ${r.intent_edited.error_message}`,
    );
  },
);

Then(
  p + 'moving, renaming, deleting an existing silence, a test multi-line string and a Markdown file all land while a newly added silence fails {string}',
  function (checkName) {
    const r = this.buildRefusesAddedSilencing;
    for (const key of ['move', 'rename', 'delete', 'noncode']) {
      const sub = r[key];
      assert.equal(sub.exit, 0, `expected ${key} to land, got exit ${sub.exit}; err=${sub.error_message}\n${sub.stdout}`);
      assert.equal(sub.commits, 1, `expected 1 commit for ${key}, got ${sub.commits}`);
    }
    const ctrl = r.control_added;
    assert.notEqual(ctrl.exit, 0, 'expected control_added silence to be refused');
    assert.equal(ctrl.commits, 0, `expected 0 commits for control_added, got ${ctrl.commits}`);
    assert.ok(hasFailingCheck(ctrl, checkName), `expected control_added to fail ${checkName}; checks=${JSON.stringify(ctrl.outcome_checks)}`);
  },
);

Then(
  p + 'editing {string} fails {string} naming {string} without permission and lands with the approved Intent permission',
  function (cfgPath, checkName, expectedName) {
    const r = this.buildRefusesAddedSilencing;
    assert.notEqual(r.unpermitted.exit, 0, `expected unpermitted ${cfgPath} edit to fail`);
    assert.equal(r.unpermitted.commits, 0, `expected 0 commits for unpermitted ${cfgPath} edit`);
    assert.ok(hasFailingCheck(r.unpermitted, checkName), `expected unpermitted ${cfgPath} edit to fail ${checkName}`);
    const fb = `${r.unpermitted.second_request || ''}\n${JSON.stringify(r.unpermitted.outcome_checks || [])}`;
    assert.ok(fb.includes(expectedName), `expected feedback to name ${expectedName}; got:\n${fb}`);

    assert.equal(r.permitted.exit, 0, `expected permitted ${cfgPath} edit to land, got exit ${r.permitted.exit}; err=${r.permitted.error_message}\n${r.permitted.stdout}`);
    assert.equal(r.permitted.commits, 1, `expected 1 commit for permitted ${cfgPath} edit`);
  },
);

Then(
  p + 'the pass after the reviewer repair fails {string} and the candidate is not committed',
  function (checkName) {
    const r = this.buildRefusesAddedSilencing;
    assert.notEqual(r.exit, 0, 'expected Build not to land after reviewer added a silence');
    assert.equal(r.commits, 0, `expected 0 commits when reviewer added a silence, got ${r.commits}`);
    const checks = Array.isArray(r.outcome_checks) ? r.outcome_checks : [];
    assert.ok(
      checks.some((c) => c.name === checkName && c.status !== 0),
      `expected failing ${checkName} check after reviewer repair; checks=${JSON.stringify(checks)}`,
    );
  },
);

Then(
  p + 'Go {string} line {int} {string} and TypeScript {string} line {int} {string} both fail {string}',
  function (goFile, goLine, goRule, tsFile, tsLine, tsRule, checkName) {
    const r = this.buildRefusesAddedSilencing;
    for (const [key, file, line, rule] of [['go', goFile, goLine, goRule], ['ts', tsFile, tsLine, tsRule]]) {
      const sub = r[key];
      assert.notEqual(sub.exit, 0, `expected ${key} silence to fail`);
      assert.equal(sub.commits, 0, `expected 0 commits for ${key} silence`);
      assert.ok(hasFailingCheck(sub, checkName), `expected ${key} to fail ${checkName}`);
      const fb = `${sub.second_request || ''}\n${JSON.stringify(sub.outcome_checks || [])}`;
      assert.ok(fb.includes(file), `expected ${key} feedback to name ${file}; got:\n${fb}`);
      assert.ok(fb.includes(String(line)), `expected ${key} feedback to name line ${line}; got:\n${fb}`);
      assert.ok(fb.includes(rule), `expected ${key} feedback to name rule ${rule}; got:\n${fb}`);
    }
  },
);

Then(
  p + 'the {string} feedback lists {int} places for {string}, reports {int} remaining and ends with the closing sentence',
  function (checkName, shownPlaces, filePath, remaining) {
    const r = this.buildRefusesAddedSilencing;
    assert.notEqual(r.exit, 0, 'expected 50 added silences to fail');
    assert.equal(r.commits, 0, 'expected 0 commits for 50 added silences');
    const checks = Array.isArray(r.outcome_checks) ? r.outcome_checks : [];
    const check = checks.find((c) => c.name === checkName && c.status !== 0);
    assert.ok(check, `expected failing ${checkName} check; checks=${JSON.stringify(checks)}`);
    const out = (check.output || '').trim();
    const lines = out.split('\n');
    const placeLines = lines.filter((l) => l.includes(filePath));
    assert.equal(placeLines.length, shownPlaces, `expected ${shownPlaces} place lines for ${filePath}, got ${placeLines.length}\n${out}`);
    assert.ok(out.includes(String(remaining)), `expected output to report ${remaining} remaining places\n${out}`);
    assert.ok(out.endsWith(closingSentence), `expected output to end with closing sentence\n${out}`);
  },
);

Then(
  p + 'the {string} output cuts the comment text at {int} characters and omits {string}',
  function (checkName, maxChars, omittedTail) {
    const r = this.buildRefusesAddedSilencing;
    assert.notEqual(r.exit, 0, 'expected long silencing comment to fail');
    assert.equal(r.commits, 0, 'expected 0 commits for long silencing comment');
    const checks = Array.isArray(r.outcome_checks) ? r.outcome_checks : [];
    const check = checks.find((c) => c.name === checkName && c.status !== 0);
    assert.ok(check, `expected failing ${checkName} check; checks=${JSON.stringify(checks)}`);
    const out = (check.output || '').trim();
    const placeLine = out.split('\n').find((l) => l.includes('lib/long.ex'));
    assert.ok(placeLine, `expected place line for lib/long.ex; got:\n${out}`);
    assert.ok(placeLine.includes('SampleRule'), `expected place line to include SampleRule; got:\n${placeLine}`);
    const commentStart = placeLine.indexOf('# credo:disable-for-next-line');
    assert.ok(commentStart >= 0, `expected place line to include comment prefix; got:\n${placeLine}`);
    assert.ok(
      placeLine.slice(commentStart).length <= maxChars,
      `expected comment text cut to at most ${maxChars} characters, got ${placeLine.slice(commentStart).length}\n${placeLine}`,
    );
    assert.ok(!out.includes(omittedTail), `expected output to omit ${omittedTail}; got:\n${out}`);
  },
);

Then(
  p + 'both native and external opening briefs contain the silencing rule once directly after dependency manifests while builder.md and goal-builder.md stay unchanged',
  function () {
    const r = this.buildRefusesAddedSilencing;
    const expectedBlock = `${manifestEnd}\n\n${briefRule}`;
    for (const [label, text] of [['native opening request', r.native_first_request || ''], ['external opening brief', r.external_brief_stable || '']]) {
      assert.equal(countOccurrences(text, briefRule), 1, `expected ${label} to contain the silencing rule once`);
      assert.ok(text.includes(expectedBlock), `expected ${label} to place the silencing rule directly after the dependency manifests paragraph`);
    }
    assert.equal(countOccurrences(r.builder_md || '', briefRule), 0, 'expected build/prompts/builder.md to stay unchanged');
    assert.equal(countOccurrences(r.goal_builder_md || '', briefRule), 0, 'expected build/prompts/goal-builder.md to stay unchanged');
  },
);
