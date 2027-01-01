'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const slug = 'build-lets-placeholder-passwords-pass';

const address = (password, user = 'admin') => 'postgres' + '://' + user + ':' + password + '@' + 'db.internal.test/app';
const assignment = (name, value) => name + ' = ' + JSON.stringify(value);

const knownKeys = () => [
  '-----BEGIN ' + 'RSA PRIVATE KEY-----',
  'AKIA' + 'Q7'.repeat(8),
  'ghp_' + 'a1B2'.repeat(9),
  'sk_live_' + 'a1'.repeat(12),
  'AIza' + 'A'.repeat(35),
  ['eyJ' + 'a1'.repeat(8), 'eyJ' + 'b2'.repeat(8), 'c3'.repeat(8)].join('.'),
];

function runBuild(files) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'placeholder-passwords-'));
  const overlay = path.join(dir, 'overlay.json');
  const input = path.join(dir, 'case.json');
  const output = path.join(dir, 'result.json');
  const target = path.resolve('build', 'zz_placeholder_passwords_acceptance_test.go');
  const source = path.resolve('features', 'steps', slug + '__driver', 'build_test.go.txt');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [target]: source } }));
  fs.writeFileSync(input, JSON.stringify(files));
  const args = ['test', '-trimpath', '-count=1', '-overlay', overlay, '-run', '^TestAcceptancePlaceholderPasswords$', './build'];
  const env = { ...process.env, PLACEHOLDER_CASE: input, PLACEHOLDER_RESULT: output };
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

function add(world, file, line, value) {
  const added = world[slug];
  added.files[file] = (added.files[file] || '') + line + '\n';
  added.lines.push({ where: file + ':' + added.files[file].split('\n').slice(0, -1).length, value });
}

Given(slug + ': a Build of a fixture project', function () {
  this[slug] = { files: {}, lines: [] };
});

Given(slug + ': the builder adds an address with password {string} and user {string} to {string}', function (password, user, file) {
  add(this, file, address(password, user), address(password, user));
});

Given(slug + ': the builder adds the assignment of {string} to {string} in {string}', function (value, name, file) {
  add(this, file, assignment(name, value), assignment(name, value));
});

Given(slug + ': the builder adds lines holding a placeholder and a real value to {string}', function (file) {
  const placeholder = address('<database-password>');
  const real = 'Tr7vQz9mLp2x';
  add(this, file, placeholder + ' ' + address(real), real);
  add(this, file, placeholder + ',' + address(real), real);
  add(this, file, assignment('password', 'password') + '; ' + assignment('secret', real), real);
  add(this, file, address('password') + ' ' + assignment('secret', real), real);
  add(this, file, address('password' + '@' + real), real);
});

Given(slug + ': the builder adds every known key format with placeholder words to {string}', function (file) {
  for (const key of knownKeys()) {
    add(this, file, assignment('password', 'fixture') + ' ' + key, key);
    add(this, file, 'fixture_' + key + '_fixture', key);
    add(this, file, address('<database-password>') + ' ' + key, key);
  }
});

When(slug + ': the Build runs', { timeout: 110000 }, async function () {
  this[slug].result = await runBuild(this[slug].files);
});

Then(slug + ': the Build commits', function () {
  const { result } = this[slug];
  assert.deepEqual({ exit: result.exit, landed: result.landed }, { exit: 0, landed: true }, result.output);
});

Then(slug + ': the Build refuses every added line by file, line and kind without its value', function () {
  const { result, lines } = this[slug];
  assert.deepEqual({ exit: result.exit, landed: result.landed }, { exit: 1, landed: false }, result.output);
  assert.deepEqual(lines.filter(({ where }) => !result.output.includes(where + ': secret')).map(({ where }) => where), [], result.output);
  for (const { value } of lines) {
    assert.ok(!result.output.includes(value), 'the output shows a refused value');
  }
});
