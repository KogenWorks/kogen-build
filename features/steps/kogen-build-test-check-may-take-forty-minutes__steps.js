'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, Then} = require('@cucumber/cucumber');

const P = 'kogen-build-test-check-may-take-forty-minutes: ';

Given(P + 'the project check configuration exists', function () {
  assert.ok(fs.existsSync('.kogen/project.yaml'), 'got missing .kogen/project.yaml, want existing file');
});

Then(P + 'the configured checks in order are:', function (table) {
  const text = fs.readFileSync('.kogen/project.yaml', 'utf8');
  const checks = [...text.matchAll(/- name: ([^\n]+)\n\s+run: '((?:[^']|'')*)'/g)].map(m => ({
    name: m[1].trim(),
    command: m[2].replace(/''/g, "'"),
  }));
  assert.deepEqual(checks, table.hashes(), 'got configured checks that differ from want');
});

Then(P + '{string} contains exactly:', function (filePath, expected) {
  const got = fs.readFileSync(filePath, 'utf8');
  const want = expected + '\n';
  assert.equal(got, want, `got different bytes in ${filePath}, want exact match`);
});
