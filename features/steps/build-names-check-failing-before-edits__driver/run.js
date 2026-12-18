'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const testName = 'TestPreFailingCheckAcceptance';

function run(mode) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'prefail-check-'));
  try {
    const target = path.resolve('build/prefail_check_acceptance_test.go');
    if (fs.existsSync(target)) {
      throw new Error('acceptance overlay target already exists: ' + target);
    }
    const fixture = path.join(dir, 'fixture_test.go');
    fs.copyFileSync(path.join(__dirname, 'fixture.go.txt'), fixture);
    const overlay = path.join(dir, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: fixture}}));
    const args = ['test', '-json', '-overlay', overlay, './build', '-run', '^' + testName + '$', '-count=1'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      env: {...process.env, PWD: process.cwd(), PREFAIL_MODE: mode},
      timeout: 110000,
      maxBuffer: 32 * 1024 * 1024,
    });
    const rows = (r.stdout || '')
      .split('\n')
      .filter((line) => line.startsWith('{'))
      .map((line) => {
        try {
          return JSON.parse(line);
        } catch {
          return {};
        }
      });
    const runs = rows.filter((x) => x.Test === testName && x.Action === 'run').length;
    const passes = rows.filter((x) => x.Test === testName && x.Action === 'pass').length;
    const skips = rows.filter((x) => x.Test === testName && x.Action === 'skip').length;
    const outcome = runs === 0 ? 'absent or ran zero times' : skips > 0 ? 'skipped' : passes === 1 ? 'passed' : 'failed';
    const outputs = rows
      .filter((x) => typeof x.Output === 'string')
      .map((x) => x.Output)
      .join('');
    return {
      ok: r.status === 0 && runs === 1 && passes === 1,
      text: `${testName} (${mode}): go ${args.join(' ')} exit ${r.status}; outcome ${outcome} (ran ${runs}, passed ${passes}, skipped ${skips})\n${outputs}${r.stderr || ''}${r.error || ''}`,
    };
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

module.exports = {run};
