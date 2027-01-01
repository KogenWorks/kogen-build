'use strict';
const {Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const {spawn} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const testName = 'TestSetupStopAcceptance';

async function runFixture(mode) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'setup-stop-'));
  try {
    const target = path.resolve('build/setup_stop_acceptance_test.go');
    assert.ok(!fs.existsSync(target), 'acceptance overlay target already exists: ' + target);
    const fixture = path.join(dir, 'fixture_test.go');
    fs.copyFileSync(path.join(__dirname, 'build-stops-early-when-setup-fails__driver/fixture.go.txt'), fixture);
    const overlay = path.join(dir, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: fixture}}));
    const args = ['test', '-json', '-overlay', overlay, './build', '-run', '^' + testName + '$', '-count=1'];
    const child = spawn('go', args, {env: {...process.env, PWD: process.cwd(), SETUP_STOP_MODE: mode}});
    let output = '';
    child.stdout.on('data', (chunk) => { output += chunk; });
    child.stderr.on('data', (chunk) => { output += chunk; });
    const status = await new Promise((resolve, reject) => {
      child.on('error', reject);
      child.on('close', resolve);
    });
    const passed = output.split('\n').filter((line) => line.startsWith('{')).map((line) => JSON.parse(line))
      .filter((row) => row.Test === testName && row.Action === 'pass').length;
    assert.ok(status === 0 && passed === 1, `${testName} (${mode}) exit ${status}, passed ${passed}\n${output}`);
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

Then('build-stops-early-when-setup-fails: the Build in the {string} fixture ends as specified', {timeout: 240000}, async function (mode) {
  await runFixture(mode);
});
