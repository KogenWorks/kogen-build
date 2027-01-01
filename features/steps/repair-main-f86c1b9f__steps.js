'use strict';
const { Given, When, Then, After } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const assert = require('node:assert');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

Given('repair-main-f86c1b9f: an empty temporary folder inside the home folder of the made-up user {string}', function (name) {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), 'kb-'));
  const folder = path.join(base, 'x=', 'home', name);
  fs.mkdirSync(folder, { recursive: true });
  this.repairMainF86c1b9f = { base, folder };
});

When('repair-main-f86c1b9f: {string} runs with TMPDIR and GOTMPDIR set to that folder', { timeout: 118000 }, async function (command) {
  const state = this.repairMainF86c1b9f;
  const child = spawn('sh', ['-c', command], {
    env: { ...process.env, TMPDIR: state.folder, GOTMPDIR: state.folder },
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  const chunks = [];
  child.stdout.on('data', (chunk) => chunks.push(chunk));
  child.stderr.on('data', (chunk) => chunks.push(chunk));
  const timer = setTimeout(() => process.kill(-child.pid, 'SIGKILL'), 115000);
  try {
    state.status = await new Promise((resolve, reject) => {
      child.on('error', reject);
      child.on('close', (code, signal) => resolve(code === null ? signal : code));
    });
  } finally {
    clearTimeout(timer);
  }
  state.output = Buffer.concat(chunks).toString('utf8');
});

Then('repair-main-f86c1b9f: the command exits with status {int}', function (status) {
  const state = this.repairMainF86c1b9f;
  assert.strictEqual(state.status, status, state.output.slice(-4000));
});

Then('repair-main-f86c1b9f: the output has the line {string}', function (line) {
  const state = this.repairMainF86c1b9f;
  assert.ok(state.output.split('\n').includes(line), state.output.slice(-4000));
});

After(function () {
  const state = this.repairMainF86c1b9f;
  if (state) fs.rmSync(state.base, { recursive: true, force: true });
});
