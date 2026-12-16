const { Then } = require('@cucumber/cucumber');
const { readFileSync } = require('node:fs');
const { createHash } = require('node:crypto');
const assert = require('node:assert/strict');

Then('simplify-kogen-build: the review retry test file has SHA-256 {string}', function (expected) {
  const bytes = readFileSync('build/k_reviewretry_test.go');
  assert.equal(createHash('sha256').update(bytes).digest('hex'), expected);
});
