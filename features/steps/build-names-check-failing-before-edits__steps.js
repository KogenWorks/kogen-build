'use strict';
const {When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const driver = require('./build-names-check-failing-before-edits__driver/run.js');

When('build-names-check-failing-before-edits: a Build runs in the {string} fixture', function (mode) {
  this.preFailResult = driver.run(mode);
});

Then('build-names-check-failing-before-edits: the pre-failing check is announced at Build start without naming the passing check', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the machine-readable result marks only the pre-failing check as failing before any edit', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the Build ends with a distinct non-candidate outcome and keeps edits for resume', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the builder receives zero repair rounds and edits no unrelated file', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the regression ends as a candidate failure with repair rounds', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the all-green Build carries no pre-failing notice or field and lands', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});

Then('build-names-check-failing-before-edits: the builder repairs the in-scope pre-failing check and the Build lands', function () {
  assert.ok(this.preFailResult.ok, this.preFailResult.text);
});
