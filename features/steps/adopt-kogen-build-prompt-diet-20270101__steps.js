const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const {spawnSync} = require('node:child_process');
const {When, Then} = require('@cucumber/cucumber');

const slug = 'adopt-kogen-build-prompt-diet-20270101';

function sha256(text) {
  return crypto.createHash('sha256').update(text, 'utf8').digest('hex');
}

function runGoTest(pattern) {
  const args = ['test', '-count=1', '-v', './build', '-run', pattern];
  const res = spawnSync('go', args, {encoding: 'utf8', timeout: 120000});
  return {
    status: res.status,
    stdout: res.stdout || '',
    stderr: res.stderr || '',
    error: res.error || null,
  };
}

When(`${slug}: I inspect the default Build system prompts and golden file`, function () {
  const builder = fs.readFileSync('build/prompts/builder.md', 'utf8');
  const goalBuilder = fs.readFileSync('build/prompts/goal-builder.md', 'utf8');
  const golden = JSON.parse(fs.readFileSync('build/testdata/prompts_golden.json', 'utf8'));
  this.adoptBuildPromptDiet20270101 = {builder, goalBuilder, golden};
});

Then(`${slug}: both Build prompts are trimmed below their previous sizes and keep required rules`, function () {
  const {builder, goalBuilder, golden} = this.adoptBuildPromptDiet20270101;
  assert.ok(Buffer.byteLength(builder, 'utf8') < 5696, `builder.md must be smaller than 5696 bytes, got ${Buffer.byteLength(builder, 'utf8')}`);
  assert.ok(Buffer.byteLength(goalBuilder, 'utf8') < 6156, `goal-builder.md must be smaller than 6156 bytes, got ${Buffer.byteLength(goalBuilder, 'utf8')}`);
  assert.equal(golden.builder.bytes, Buffer.byteLength(builder, 'utf8'));
  assert.equal(golden.builder.sha256, sha256(builder));
  for (const part of ['shell', 'read_file', 'write_file', 'replace_text', 'finish', 'report_blocker', 'protected baseline', 'shared test support', 'Do not commit']) {
    assert.ok(builder.includes(part), `builder.md missing ${part}`);
  }
  for (const part of ['shell', 'read_file', 'write_file', 'replace_text', 'report_blocker', 'earlier Intents', 'cannot be changed', 'protected baseline', 'shared test support', 'Do not commit']) {
    assert.ok(goalBuilder.includes(part), `goal-builder.md missing ${part}`);
  }
});

When(`${slug}: I run the clearlate context verification`, {timeout: 125000}, function () {
  this.adoptBuildPromptDiet20270101 = runGoTest('^TestPrepareContextAppliesClearLateDuringRepairs$');
});

Then(`${slug}: stale earlier exchanges are reset during late repairs while keeping early requests untrimmed`, function () {
  const res = this.adoptBuildPromptDiet20270101;
  assert.equal(res.status, 0, `${res.error || ''}\n${res.stdout}\n${res.stderr}`);
  assert.ok(res.stdout.includes('--- PASS: TestPrepareContextAppliesClearLateDuringRepairs'), res.stdout);
});

When(`${slug}: I run the build package prompt and context tests`, {timeout: 125000}, function () {
  this.adoptBuildPromptDiet20270101 = runGoTest('^(TestBuildPromptsAreTrimmedAndKeepCoreRules|TestPrepareContextAppliesClearLateDuringRepairs|TestPromptsAreByteEqualToTheElixirFunctions|TestBuilderInstructionsWarnAboutEarlierIntents|TestTheLocalResetEqualsTheElixirReference)$');
});

Then(`${slug}: the verification command succeeds with passing tests`, function () {
  const res = this.adoptBuildPromptDiet20270101;
  assert.equal(res.status, 0, `${res.error || ''}\n${res.stdout}\n${res.stderr}`);
  assert.ok(res.stdout.includes('PASS'), res.stdout);
});
