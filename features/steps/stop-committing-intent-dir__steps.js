const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { After, Given, Then, When } = require('@cucumber/cucumber');

const runFile = promisify(execFile);
const worldKey = 'stop-committing-intent-dir';

function ensureState(world) {
  if (!world[worldKey] || typeof world[worldKey] !== 'object' || Array.isArray(world[worldKey])) {
    world[worldKey] = {};
  }
  return world[worldKey];
}

async function ensureBinary(state) {
  if (state.binary) {
    return state.binary;
  }
  const tmpDir = await fs.mkdtemp(path.join(os.tmpdir(), 'kogen-stop-intent-bin-'));
  state.tmpDir = tmpDir;
  const binPath = path.join(tmpDir, 'driver');
  await runFile('go', ['build', '-o', binPath, './features/steps/stop-committing-intent-dir__driver'], {
    cwd: process.cwd(),
    timeout: 90000,
    maxBuffer: 10 * 1024 * 1024,
  });
  state.binary = binPath;
  return binPath;
}

After(async function () {
  const state = this[worldKey];
  if (state && typeof state === 'object' && !Array.isArray(state) && typeof state.tmpDir === 'string') {
    await fs.rm(state.tmpDir, { recursive: true, force: true });
    delete state.tmpDir;
  }
});

Given('stop-committing-intent-dir: a product repository with an approved intent and a product change', function () {
  const state = ensureState(this);
  state.mode = 'product';
});

Given('stop-committing-intent-dir: a product repository whose only uncommitted files are in the intent directory', function () {
  const state = ensureState(this);
  state.mode = 'intent-only';
});

When('stop-committing-intent-dir: the build runs with review enabled', { timeout: 110000 }, async function () {
  const state = ensureState(this);
  const bin = await ensureBinary(state);
  const { stdout } = await runFile(bin, [state.mode], {
    cwd: process.cwd(),
    timeout: 90000,
    maxBuffer: 10 * 1024 * 1024,
  });
  state.report = JSON.parse(stdout);
});

Then('stop-committing-intent-dir: the committed tree excludes the intent directory and keeps its files on disk', function () {
  const rep = ensureState(this).report;
  assert.ok(rep, 'missing driver report');
  assert.equal(rep.exit_code, 0, `build exit_code got ${rep.exit_code}, want 0; err=${rep.error || ''}\n${rep.build_output || ''}\n${rep.build_stderr || ''}`);
  assert.equal(rep.head_changed, true, 'expected a new commit on HEAD');
  assert.equal(rep.outcome, 'landed', `outcome got ${rep.outcome}, want landed`);
  assert.equal(rep.app_content, 'candidate\n', `app_content got ${JSON.stringify(rep.app_content)}`);
  assert.ok(rep.passes >= 1, `expected at least 1 verification pass, got ${rep.passes}`);
  assert.ok(rep.reviews >= 1, `expected at least 1 review, got ${rep.reviews}`);
  assert.equal(rep.review_verdict, 'approve', `review_verdict got ${rep.review_verdict}, want approve`);
  const files = Array.isArray(rep.head_files) ? rep.head_files : [];
  assert.ok(files.includes('app.txt'), `HEAD files missing app.txt: ${JSON.stringify(files)}`);
  const ownCommitted = files.filter((f) => f.startsWith('.kogen/intents/sample-intent/'));
  assert.deepEqual(ownCommitted, [], `HEAD unexpectedly committed intent files: ${JSON.stringify(ownCommitted)}`);
  const otherCommitted = files.filter((f) => f.startsWith('.kogen/intents/other/'));
  assert.deepEqual(otherCommitted, [], `HEAD unexpectedly committed other intent files: ${JSON.stringify(otherCommitted)}`);
  assert.equal(rep.own_on_disk, true, 'expected .kogen/intents/sample-intent/ files to remain on disk');
  assert.equal(rep.other_on_disk, true, 'expected .kogen/intents/other/draft.md to remain on disk');
});

Then('stop-committing-intent-dir: resuming the landed build reports it is already landed', function () {
  const rep = ensureState(this).report;
  assert.ok(rep, 'missing driver report');
  assert.equal(rep.resume_exit, 0, `resume_exit got ${rep.resume_exit}, want 0; err=${rep.resume_error || ''}\n${rep.resume_output || ''}`);
  assert.match(rep.resume_output || '', /already landed/, `resume output did not report already landed: ${rep.resume_output || ''}`);
});

Then('stop-committing-intent-dir: HEAD is unchanged and the outcome is already_present', function () {
  const rep = ensureState(this).report;
  assert.ok(rep, 'missing driver report');
  assert.equal(rep.exit_code, 0, `build exit_code got ${rep.exit_code}, want 0; err=${rep.error || ''}\n${rep.build_output || ''}\n${rep.build_stderr || ''}`);
  assert.equal(rep.head_changed, false, `expected HEAD unchanged, start=${rep.start_head}, end=${rep.end_head}`);
  assert.equal(rep.outcome, 'already_present', `outcome got ${rep.outcome}, want already_present`);
  const files = Array.isArray(rep.head_files) ? rep.head_files : [];
  const ownCommitted = files.filter((f) => f.startsWith('.kogen/intents/sample-intent/'));
  assert.deepEqual(ownCommitted, [], `HEAD unexpectedly committed intent files: ${JSON.stringify(ownCommitted)}`);
  assert.equal(rep.own_on_disk, true, 'expected .kogen/intents/sample-intent/ files to remain on disk');
});
