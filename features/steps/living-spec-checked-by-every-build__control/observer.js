'use strict';

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const slug = 'living-spec-checked-by-every-build';
const root = path.resolve(__dirname, '../../..');
const steps = path.join(root, `features/steps/${slug}__steps.js`);
const cucumber = process.env.KOGEN_CUCUMBER || path.join(root, 'testdata/tools/cucumber/node_modules');
function main() {
  const mode = process.argv[2];
  const modes = ['good', 'bad', 'offline-good', 'offline-bad'];
  if (!modes.includes(mode)) throw new Error(`want one of ${modes.join(', ')}`);
  const offline = mode.startsWith('offline-');

  const fixture = fs.mkdtempSync(path.join(os.tmpdir(), 'lsc-'));
  function write(rel, text, to = fixture) {
    const file = path.join(to, rel);
    fs.mkdirSync(path.dirname(file), {recursive: true});
    fs.writeFileSync(file, text);
  }

  const scenario = (id) => `\n  @X-${id}\n  Scenario: ${id}\n    Given state ${id}\n    Then result ${id}\n`;
  const files = {
    'go.mod': 'module fixture\n',
    'cmd/kogen-build/main.go': 'package main\n\nfunc main() {}\n',
    'spec/features/01-a.feature': `Feature: a\n${scenario(1)}${scenario(2)}`,
    'spec/features/03-c.feature': `Feature: c\n${scenario(3)}${scenario(4)}`,
    'spec/prose/01-build-and-custody.md': '# Prose\n',
  };
  for (const [rel, text] of Object.entries(files)) {
    write(rel, text);
    write(path.join('pristine', rel), text);
  }
  const strict = '#!/bin/sh\nset -e\ncd "$(dirname "$0")/.."\ndiff -r -x check.sh pristine/spec spec\ndiff -r pristine/cmd cmd\n';
  const network = `#!/bin/sh\nset -e\ncd "$(dirname "$0")/.."\n"${process.execPath}" spec/traffic.js\ndiff -r pristine/cmd cmd\n`;
  write('spec/check.sh', offline ? network : mode === 'good' ? strict : '#!/bin/sh\nexit 0\n');
  if (offline) write('spec/traffic.js', [
    "const net = require('node:net');",
    'const server = net.createServer((socket) => socket.end());',
    "server.listen(0, '127.0.0.1', () => {",
    "  net.connect(server.address().port, '127.0.0.1').on('close', () => server.close()).resume();",
    '});',
    mode === 'offline-bad'
      ? "const out = net.connect(9, '192.0.2.1').on('error', () => {}); setTimeout(() => out.destroy(), 200);"
      : '',
  ].join('\n'));

  const names = [
    'a feature line that is not Gherkin',
    'a scenario without a Then step',
    'an unbound step',
    'an unused step binding',
    'a prose ID that no scenario carries',
    'a broken command-line behaviour',
  ];
  const thens = offline
    ? [
      'the spec check passes with no traffic beyond the loopback interface',
      'the spec check still runs its scenarios offline and fails in a copy with "a broken command-line behaviour"',
    ]
    : ['the spec check passes in an unchanged copy', ...names.map((n) => `the spec check fails in a copy with "${n}"`)];
  write('control.feature', `Feature: control\n  Scenario: control\n    Given ${slug}: the delivered checkout\n` +
    thens.map((t) => `    Then ${slug}: ${t}\n`).join(''));

  const r = spawnSync(process.execPath, [
    path.join(cucumber, '@cucumber/cucumber/bin/cucumber.js'),
    '--strict', '--require', steps, 'control.feature',
  ], {cwd: fixture, encoding: 'utf8', timeout: 100000, env: {...process.env, NODE_PATH: cucumber}});
  fs.rmSync(fixture, {recursive: true, force: true});

  const output = `${r.stdout}${r.stderr}`;
  if (r.status === 0 && output.includes('1 scenario (1 passed)')) {
    process.stdout.write('accepted\n');
  } else if (r.status === 1 && output.includes(offline ? 'reached the network' : 'want nonzero')) {
    process.stdout.write('rejected\n');
    process.exitCode = 1;
  } else {
    process.stdout.write(`control broke: exit ${r.status}\n${output}\n`);
    process.exitCode = 2;
  }
}

if (require.main === module) main();
