'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const slug = 'build-knows-the-home-folders-a-repository-holds';

function homeFolder(name) {
  return ['', 'home', name].join('/');
}

function runBuild(input) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'held-home-'));
  const overlay = path.join(dir, 'overlay.json');
  const caseFile = path.join(dir, 'case.json');
  const output = path.join(dir, 'result.json');
  const target = path.resolve('build', 'zz_held_home_folders_acceptance_test.go');
  const source = path.resolve('features', 'steps', slug + '__driver', 'home_test.go.txt');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [target]: source } }));
  fs.writeFileSync(caseFile, JSON.stringify(input));
  const args = ['test', '-trimpath', '-count=1', '-overlay', overlay, '-run', '^TestAcceptanceHeldHomeFolders$', './build'];
  const env = { ...process.env, HOME_CASE: caseFile, HOME_RESULT: output };
  return new Promise((resolve, reject) => {
    execFile('go', args, { env, maxBuffer: 16 * 1024 * 1024 }, (error, stdout, stderr) => {
      try {
        if (error || !fs.existsSync(output)) {
          reject(new Error('go ' + args.join(' ') + ' did not run TestAcceptanceHeldHomeFolders:\n' + stdout + stderr));
        } else {
          resolve(JSON.parse(fs.readFileSync(output, 'utf8')));
        }
      } finally {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    });
  });
}

Given(slug + ': committed text files hold a path into the home folder of {string}', function (name) {
  const line = 'run ' + homeFolder(name) + '/jobs daily\n';
  this[slug] = { committed: { 'job.txt': line } };
});

When(slug + ': a Build changes another word of that line', { timeout: 110000 }, async function () {
  const { committed } = this[slug];
  const written = { 'job.txt': committed['job.txt'].replace('daily', 'hourly') };
  Object.assign(this[slug], { written, result: await runBuild({ committed, written }) });
});

When(slug + ': a Build adds a new file with another path into the home folder of {string}', { timeout: 110000 }, async function (name) {
  const { committed } = this[slug];
  const written = { 'settings.txt': 'cache = ' + homeFolder(name) + '/cache\n' };
  Object.assign(this[slug], { written, result: await runBuild({ committed, written }) });
});

Then(slug + ': the Build commits the change', function () {
  const { written, result } = this[slug];
  assert.deepEqual({ exit: result.exit, committed: result.committed }, { exit: 0, committed: written }, result.output);
});
