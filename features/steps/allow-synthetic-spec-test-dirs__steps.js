'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const slug = 'allow-synthetic-spec-test-dirs';

function runBuild(lines) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'synthetic-dirs-'));
  const overlay = path.join(dir, 'overlay.json');
  const input = path.join(dir, 'case.json');
  const output = path.join(dir, 'result.json');
  const target = path.resolve('build', 'zz_synthetic_dirs_acceptance_test.go');
  const source = path.resolve('features', 'steps', slug + '__driver', 'build_test.go.txt');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [target]: source } }));
  fs.writeFileSync(input, JSON.stringify(lines));
  const args = ['test', '-trimpath', '-count=1', '-overlay', overlay, '-run', '^TestAcceptanceSyntheticDirs$', './build'];
  const env = { ...process.env, SYNTHETIC_CASE: input, SYNTHETIC_RESULT: output };
  return new Promise((resolve, reject) => {
    execFile('go', args, { env, maxBuffer: 16 * 1024 * 1024 }, (error, stdout, stderr) => {
      try {
        if (error || !fs.existsSync(output)) {
          reject(new Error('go ' + args.join(' ') + ' failed:\n' + stdout + stderr));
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
  const lines = table.hashes().map((row) => ({
    path: row.path,
    text: row.name + ' = ' + JSON.stringify(row.value),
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
