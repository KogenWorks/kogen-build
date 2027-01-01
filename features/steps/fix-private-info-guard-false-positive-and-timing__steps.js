'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const slug = 'fix-private-info-guard-false-positive-and-timing';

function assignment(name, value) {
  return name + ' = ' + JSON.stringify(value);
}

function runBuild(lines) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'guard-'));
  const overlay = path.join(dir, 'overlay.json');
  const input = path.join(dir, 'case.json');
  const output = path.join(dir, 'result.json');
  const target = path.resolve('build', 'zz_private_info_guard_acceptance_test.go');
  const source = path.resolve('features', 'steps', slug + '__driver', 'guard_test.go.txt');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [target]: source } }));
  fs.writeFileSync(input, JSON.stringify(lines));
  const args = ['test', '-trimpath', '-count=1', '-overlay', overlay, '-run', '^TestAcceptancePrivateInfoGuard$', './build'];
  const env = { ...process.env, GUARD_CASE: input, GUARD_RESULT: output };
  return new Promise((resolve, reject) => {
    execFile('go', args, { env, maxBuffer: 16 * 1024 * 1024 }, (error, stdout, stderr) => {
      try {
        if (error || !fs.existsSync(output)) {
          reject(new Error('go ' + args.join(' ') + ' did not run TestAcceptancePrivateInfoGuard:\n' + stdout + stderr));
        } else {
          resolve(JSON.parse(fs.readFileSync(output, 'utf8')));
        }
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });
  });
}

Given(slug + ': a Build of a fixture project', function () {
  this[slug] = {};
});

When(slug + ': the builder adds these credential assignments', { timeout: 110000 }, async function (table) {
  const lines = table.hashes().map((row) => {
    const values = row.value.split(', ');
    const text = row.name.split(', ').map((name, i) => assignment(name, values[i])).join('; ');
    return { path: row.path, text };
  });
  this[slug] = { lines, result: await runBuild(lines) };
});

When(slug + ': the builder adds these tokens', { timeout: 110000 }, async function (table) {
  const lines = table.hashes().map((row) => ({
    path: row.path,
    text: assignment('tok', row.prefix + 'synthetic' + 'a1B2'.repeat(9)),
  }));
  this[slug] = { lines, result: await runBuild(lines) };
});

Then(slug + ': the Build lands after one review without asking for a repair', function () {
  const { result } = this[slug];
  assert.deepEqual(
    { exit: result.exit, landed: result.landed, reviews: result.reviews, repairAsked: result.reviewsAtRepair >= 0 },
    { exit: 0, landed: true, reviews: 1, repairAsked: false },
    result.output,
  );
});

Then(slug + ': every added line is reported to the builder as a secret before any review', function () {
  const { lines, result } = this[slug];
  assert.deepEqual(
    { reported: result.reported, reviewsAtRepair: result.reviewsAtRepair },
    { reported: lines.map((line) => line.path), reviewsAtRepair: 0 },
    result.output,
  );
});

Then(slug + ': the repaired Build lands after one review', function () {
  const { result } = this[slug];
  assert.deepEqual(
    { exit: result.exit, landed: result.landed, reviews: result.reviews },
    { exit: 0, landed: true, reviews: 1 },
    result.output,
  );
});
