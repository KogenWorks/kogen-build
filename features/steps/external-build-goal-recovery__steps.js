'use strict';
const {Then, When} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const driver = require('./external-build-goal-recovery__driver/run.js');

When('external-build-goal-recovery: the external build runs with:', function (doc) {
  this.extGoalResult = driver.run(JSON.parse(doc));
});

Then('external-build-goal-recovery: the external build satisfies the expected outcome', function () {
  assert.ok(this.extGoalResult.ok, this.extGoalResult.text);
});
