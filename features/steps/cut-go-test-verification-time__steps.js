'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const WORLD = 'cutGoTestVerificationTime';
const FORTY_MINUTES = { timeout: 40 * 60 * 1000 };
const GO_TEST_CHECK = 'GOFLAGS=-trimpath go test -timeout 40m ./...';
const GOLDEN_AND_CLI_TESTS = "GOFLAGS=-trimpath go test -timeout 40m -run '^(TestStateGoldenFreshCheckpoint|TestStandaloneBuildEvidence)$' ./build";
const TESTED_PACKAGES = 9;

function run(command, cwd) {
  const env = { ...process.env };
  delete env.GOFLAGS;
  const result = spawnSync('sh', ['-c', command], { cwd, env, encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

function freshCheckout(directory) {
  const listed = spawnSync('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard'], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  assert.equal(listed.status, 0, listed.stderr);
  for (const file of listed.stdout.split('\0').filter((name) => name && fs.existsSync(name))) {
    const target = path.join(directory, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.cpSync(file, target, { verbatimSymlinks: true });
  }
}

function passes(command, cwd) {
  const result = run(command, cwd);
  assert.equal(result.status, 0, `got exit ${result.status}, want 0:\n${result.output}`);
  return result.output;
}

function assertCached(output, packages) {
  const tested = output.split('\n').filter((line) => line.startsWith('ok '));
  assert.equal(tested.length, packages, `got ${tested.length} tested packages, want ${packages}:\n${output}`);
  const rerun = tested.filter((line) => !line.includes('(cached)'));
  assert.deepEqual(rerun, [], `got packages run again, want all cached:\n${rerun.join('\n')}`);
}

Given('a checkout of the project for cached go-test passes', FORTY_MINUTES, function () {
  const parent = fs.mkdtempSync(path.join(os.tmpdir(), 'cgt-'));
  this[WORLD] = { parent, checkout: path.join(parent, 'checkout') };
  freshCheckout(this[WORLD].checkout);
});

Given('the go-test check has passed in it', FORTY_MINUTES, function () {
  passes(GO_TEST_CHECK, this[WORLD].checkout);
});

Given('the golden and CLI tests of build have passed in it', FORTY_MINUTES, function () {
  passes(GOLDEN_AND_CLI_TESTS, this[WORLD].checkout);
});

When('every file of that checkout is written again with the same content', FORTY_MINUTES, function () {
  fs.rmSync(this[WORLD].checkout, { recursive: true, force: true });
  freshCheckout(this[WORLD].checkout);
});

Then('every tested package of the next go-test check is reported as cached', FORTY_MINUTES, function () {
  assertCached(passes(GO_TEST_CHECK, this[WORLD].checkout), TESTED_PACKAGES);
});

Then('the golden and CLI tests of build are answered from the cache', FORTY_MINUTES, function () {
  assertCached(passes(GOLDEN_AND_CLI_TESTS, this[WORLD].checkout), 1);
});

When('a golden file of the checkout is changed', function () {
  const golden = path.join(this[WORLD].checkout, 'build/testdata/state/fresh/checkpoint.json');
  this[WORLD].golden = { file: golden, content: fs.readFileSync(golden) };
  fs.appendFileSync(golden, ' ');
});

When('the golden file is restored and the CLI source of the checkout is broken', function () {
  fs.writeFileSync(this[WORLD].golden.file, this[WORLD].golden.content);
  fs.appendFileSync(path.join(this[WORLD].checkout, 'cmd/kogen-build/main.go'), '\nfunc broken() { undefinedName() }\n');
});

Then('the golden and CLI tests of build fail', FORTY_MINUTES, function () {
  const result = run(GOLDEN_AND_CLI_TESTS, this[WORLD].checkout);
  assert.notEqual(result.status, 0, `got exit 0, want a failure:\n${result.output}`);
  assert.ok(result.output.includes('--- FAIL: '), `got no failed test, want one:\n${result.output}`);
});

After(function () {
  if (this[WORLD]) fs.rmSync(this[WORLD].parent, { recursive: true, force: true });
});
