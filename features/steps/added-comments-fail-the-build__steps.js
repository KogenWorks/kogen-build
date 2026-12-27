const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');

const WORLD_KEY = 'added-comments-fail-the-build';

let driverTmpDir = null;
let driverBin = null;

function execFileAsync(cmd, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const child = execFile(cmd, args, { maxBuffer: 16 * 1024 * 1024, ...opts }, (err, stdout, stderr) => {
      if (err) {
        err.stdout = stdout;
        err.stderr = stderr;
        reject(err);
        return;
      }
      resolve({ stdout, stderr });
    });
    if (opts.input !== undefined) {
      child.stdin.end(opts.input);
    }
  });
}

async function ensureDriverBuilt() {
  if (driverBin && fs.existsSync(driverBin)) {
    return driverBin;
  }
  driverTmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-added-comments-driver-'));
  driverBin = path.join(driverTmpDir, 'driver');
  await execFileAsync('go', [
    'build',
    '-o',
    driverBin,
    './features/steps/added-comments-fail-the-build__driver',
  ]);
  return driverBin;
}

async function runDriver(spec) {
  const bin = await ensureDriverBuilt();
  const { stdout } = await execFileAsync(bin, [], { input: JSON.stringify(spec) });
  return JSON.parse(stdout);
}

function getState(world) {
  if (!world[WORLD_KEY] || typeof world[WORLD_KEY] !== 'object') {
    world[WORLD_KEY] = { baseFiles: {}, intentExtra: '', result: null };
  }
  return world[WORLD_KEY];
}

function findAddedCommentsUnmet(pass) {
  if (!pass || !Array.isArray(pass.unmet)) {
    return null;
  }
  return pass.unmet.find((item) => item.includes('added-comments')) || null;
}

After(function () {
  if (this && Object.prototype.hasOwnProperty.call(this, WORLD_KEY)) {
    delete this[WORLD_KEY];
  }
});

AfterAll(function () {
  if (driverTmpDir) {
    fs.rmSync(driverTmpDir, { recursive: true, force: true });
    driverTmpDir = null;
    driverBin = null;
  }
});

Given('added-comments-fail-the-build: a temporary repository', function () {
  this[WORLD_KEY] = { baseFiles: {}, intentExtra: '', result: null };
});

Given(
  'added-comments-fail-the-build: a temporary repository with an existing commented file {string}',
  function (filePath) {
    const state = getState(this);
    state.baseFiles[filePath] = 'package a\n\n// existing baseline comment\nvar baseVal = 1\n';
  }
);

Given(
  'added-comments-fail-the-build: a temporary repository whose approved Intent permits comments in {string} with reason {string}',
  function (filePath, reason) {
    const state = getState(this);
    state.intentExtra = `This change adds comments in ${filePath}: ${reason}.`;
  }
);

When(
  'added-comments-fail-the-build: a Build runs where round 1 adds 50 comment lines in {string} and round 2 removes them',
  { timeout: 110 * 1000 },
  async function (filePath) {
    const state = getState(this);
    const commentLines = [];
    for (let i = 1; i <= 50; i += 1) {
      commentLines.push(`// line ${i}`);
    }
    const commented = `package a\n\n${commentLines.join('\n')}\nvar x = 1\n`;
    const clean = 'package a\n\nvar x = 1\n';
    state.result = await runDriver({
      base_files: state.baseFiles,
      intent_extra: state.intentExtra,
      rounds: [
        { calls: [{ name: 'write_file', args: { path: filePath, content: commented } }] },
        { calls: [{ name: 'write_file', args: { path: filePath, content: clean } }] },
      ],
      inspect: [filePath],
    });
  }
);

When(
  'added-comments-fail-the-build: a Build runs where round 1 adds comments in {string} and {string} and round 2 removes the comment from {string}',
  { timeout: 110 * 1000 },
  async function (permittedPath, otherPath, cleanedPath) {
    const state = getState(this);
    const permittedContent = 'package a\n\n// documented by request\nvar allowed = 1\n';
    const otherCommented = 'package a\n\n// unrequested comment\nvar extra = 2\n';
    const otherClean = 'package a\n\nvar extra = 2\n';
    state.result = await runDriver({
      base_files: state.baseFiles,
      intent_extra: state.intentExtra,
      rounds: [
        {
          calls: [
            { name: 'write_file', args: { path: permittedPath, content: permittedContent } },
            { name: 'write_file', args: { path: otherPath, content: otherCommented } },
          ],
        },
        {
          calls: [{ name: 'write_file', args: { path: cleanedPath, content: otherClean } }],
        },
      ],
      inspect: [permittedPath, otherPath],
    });
  }
);

When(
  'added-comments-fail-the-build: a Build runs where round 1 adds a comment in {string} and round 2 reports a blocker naming {string} with reason {string}',
  { timeout: 110 * 1000 },
  async function (filePath, intentPath, reason) {
    const state = getState(this);
    const commented = 'package a\n\n// requested doc\nvar two = 2\n';
    state.result = await runDriver({
      base_files: state.baseFiles,
      intent_extra: state.intentExtra,
      rounds: [
        { calls: [{ name: 'write_file', args: { path: filePath, content: commented } }] },
        {
          calls: [
            {
              name: 'report_blocker',
              args: {
                paths: [intentPath],
                reason,
                evidence: `added-comments refused ${filePath}:3: // requested doc`,
              },
            },
          ],
        },
      ],
      inspect: [filePath],
    });
  }
);

When(
  'added-comments-fail-the-build: a Build runs where rounds 1 and 2 add {string} comments in {string} and round 3 removes them',
  { timeout: 110 * 1000 },
  async function (phrase, filePath) {
    const state = getState(this);
    const first = `package a\n\n// retry after ${phrase}\nvar x = 1\n`;
    const second = `package a\n\n// still ${phrase}\nvar x = 2\n`;
    const clean = 'package a\n\nvar x = 2\n';
    state.result = await runDriver({
      base_files: state.baseFiles,
      intent_extra: state.intentExtra,
      rounds: [
        { calls: [{ name: 'write_file', args: { path: filePath, content: first } }] },
        { calls: [{ name: 'write_file', args: { path: filePath, content: second } }] },
        { calls: [{ name: 'write_file', args: { path: filePath, content: clean } }] },
      ],
      inspect: [filePath],
    });
  }
);

Then('added-comments-fail-the-build: the opening message states the no-comments rule', function () {
  const { result } = getState(this);
  assert.ok(result && Array.isArray(result.requests) && result.requests.length > 0, 'expected at least one provider request');
  const opening = result.requests[0];
  assert.match(opening, /Write no code comments in source or tests/, 'opening message missing no-comments rule');
  assert.match(opening, /unless the approved Intent asks for one/, 'opening message missing approved Intent exception');
  assert.match(opening, /Keep existing comments/, 'opening message missing instruction to keep existing comments');
  assert.match(opening, /Kogen refuses a candidate that adds comment lines/, 'opening message missing refusal notice');
});

Then(
  'added-comments-fail-the-build: pass 1 fails {string} with 40 lines for {string}, {string}, no mention of {string}, delete guidance, and blocker guidance for {string}',
  function (checkName, addedPath, moreText, basePath, intentPath) {
    const { result } = getState(this);
    assert.ok(result.goal_passes.length >= 1, `expected at least 1 goal pass, got ${result.goal_passes.length}`);
    const item = findAddedCommentsUnmet(result.goal_passes[0]);
    assert.ok(item, `expected pass 1 to fail ${checkName}, got unmet: ${JSON.stringify(result.goal_passes[0].unmet)}`);
    for (let i = 1; i <= 40; i += 1) {
      const expected = `${addedPath}:${i + 2}: // line ${i}`;
      assert.ok(item.includes(expected), `expected ${expected} in feedback:\n${item}`);
    }
    assert.ok(!item.includes(`${addedPath}:43: // line 41`), `did not expect 41st comment line in feedback:\n${item}`);
    assert.ok(item.includes(moreText), `expected ${moreText} in feedback:\n${item}`);
    assert.ok(!item.includes(basePath), `did not expect start-commit file ${basePath} in feedback:\n${item}`);
    assert.ok(item.includes('Delete every one of these comment lines'), `expected delete guidance in feedback:\n${item}`);
    assert.ok(item.includes(`report a blocker naming ${intentPath}`), `expected blocker path ${intentPath} in feedback:\n${item}`);
    assert.ok(
      item.includes('This change adds comments in <path>: <reason>.'),
      `expected permission line template in feedback:\n${item}`
    );
  }
);

Then(
  'added-comments-fail-the-build: pass 1 fails {string} naming {string} and not {string}',
  function (checkName, flaggedPath, permittedPath) {
    const { result } = getState(this);
    assert.ok(result.goal_passes.length >= 1, `expected at least 1 goal pass, got ${result.goal_passes.length}`);
    const item = findAddedCommentsUnmet(result.goal_passes[0]);
    assert.ok(item, `expected pass 1 to fail ${checkName}, got unmet: ${JSON.stringify(result.goal_passes[0].unmet)}`);
    assert.ok(item.includes(`${flaggedPath}:3:`), `expected flagged file ${flaggedPath} in feedback:\n${item}`);
    assert.ok(!item.includes(`${permittedPath}:`), `did not expect permitted file ${permittedPath} in feedback:\n${item}`);
  }
);

Then(
  'added-comments-fail-the-build: pass 1 fails {string} naming {string}',
  function (checkName, flaggedPath) {
    const { result } = getState(this);
    assert.ok(result.goal_passes.length >= 1, `expected at least 1 goal pass, got ${result.goal_passes.length}`);
    const item = findAddedCommentsUnmet(result.goal_passes[0]);
    assert.ok(item, `expected pass 1 to fail ${checkName}, got unmet: ${JSON.stringify(result.goal_passes[0].unmet)}`);
    assert.ok(item.includes(`${flaggedPath}:3:`), `expected flagged file ${flaggedPath} in feedback:\n${item}`);
  }
);

Then('added-comments-fail-the-build: the Build lands with a new commit', function () {
  const { result } = getState(this);
  assert.equal(result.exit_code, 0, `expected exit 0, got ${result.exit_code}\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`);
  assert.notEqual(result.head_after, result.head_before, 'expected HEAD to advance with a new commit');
});

Then(
  'added-comments-fail-the-build: the Build lands with the comment in {string} committed',
  function (filePath) {
    const { result } = getState(this);
    assert.equal(result.exit_code, 0, `expected exit 0, got ${result.exit_code}\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`);
    assert.notEqual(result.head_after, result.head_before, 'expected HEAD to advance with a new commit');
    const committed = result.committed_files[filePath] || '';
    assert.ok(committed.includes('// documented by request'), `expected committed ${filePath} to retain comment, got:\n${committed}`);
  }
);

Then(
  'added-comments-fail-the-build: the Build stops as {string} marked {string} naming {string} with edits in {string} left in place',
  function (expectedError, marker, permissionLine, filePath) {
    const { result } = getState(this);
    assert.equal(result.exit_code, 1, `expected exit 1, got ${result.exit_code}\nstdout:\n${result.stdout}`);
    assert.equal(`${result.error_category}/${result.error_kind}`, expectedError, `unexpected error: ${result.error_category}/${result.error_kind}\nstdout:\n${result.stdout}`);
    assert.equal(result.outcome, 'needs_rewrite', `expected outcome needs_rewrite, got ${result.outcome}`);
    assert.ok(result.stdout.includes(marker), `expected ${marker} in stdout:\n${result.stdout}`);
    assert.ok(result.stdout.includes(permissionLine), `expected ${permissionLine} in stdout:\n${result.stdout}`);
    assert.equal(result.head_after, result.head_before, 'expected HEAD to remain unchanged');
    const worktree = result.worktree_files[filePath] || '';
    assert.ok(worktree.includes('// requested doc'), `expected edits in ${filePath} left in place, got:\n${worktree}`);
  }
);

Then(
  'added-comments-fail-the-build: the Build stops as {string} with edits in {string} left in place',
  function (expectedError, filePath) {
    const { result } = getState(this);
    assert.equal(result.exit_code, 1, `expected exit 1, got ${result.exit_code}\nstdout:\n${result.stdout}`);
    assert.equal(`${result.error_category}/${result.error_kind}`, expectedError, `unexpected error: ${result.error_category}/${result.error_kind}\nstdout:\n${result.stdout}`);
    assert.equal(result.outcome, 'build_blocked', `expected outcome build_blocked, got ${result.outcome}`);
    assert.equal(result.head_after, result.head_before, 'expected HEAD to remain unchanged');
    const worktree = result.worktree_files[filePath] || '';
    assert.ok(worktree.includes('// requested doc'), `expected edits in ${filePath} left in place, got:\n${worktree}`);
  }
);

Then(
  'added-comments-fail-the-build: passes 1 and 2 both fail {string} without stopping for the host',
  function (checkName) {
    const { result } = getState(this);
    assert.ok(result.goal_passes.length >= 3, `expected at least 3 goal passes, got ${result.goal_passes.length}\nstdout:\n${result.stdout}`);
    const first = findAddedCommentsUnmet(result.goal_passes[0]);
    const second = findAddedCommentsUnmet(result.goal_passes[1]);
    assert.ok(first, `expected pass 1 to fail ${checkName}, got unmet: ${JSON.stringify(result.goal_passes[0].unmet)}`);
    assert.ok(second, `expected pass 2 to fail ${checkName}, got unmet: ${JSON.stringify(result.goal_passes[1].unmet)}`);
    assert.notEqual(result.error_kind, 'host_or_base_failure', 'did not expect host_or_base_failure stop');
  }
);
