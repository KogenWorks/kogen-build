'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawn} = require('node:child_process');
const {Given, Then, After} = require('@cucumber/cucumber');

const slug = 'living-spec-checked-by-every-build';
const p = `${slug}: `;
const stepTimeout = {timeout: 118000};

function tempDir(world) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'ls-'));
  world[slug] ||= [];
  world[slug].push(dir);
  return dir;
}

After(function () {
  for (const dir of (this && this[slug]) || []) fs.rmSync(dir, {recursive: true, force: true});
});

function run(command, args, options = {}) {
  return new Promise((resolve) => {
    const child = spawn(command, args, {cwd: options.cwd, env: options.env || process.env, detached: true});
    let output = '';
    child.stdout.on('data', (d) => { output += d; });
    child.stderr.on('data', (d) => { output += d; });
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      try { process.kill(-child.pid, 'SIGKILL'); } catch {}
    }, 110000);
    child.on('error', (err) => { clearTimeout(timer); resolve({status: null, output: String(err), timedOut}); });
    child.on('close', (status) => { clearTimeout(timer); resolve({status, output, timedOut}); });
    child.stdin.on('error', () => {});
    child.stdin.end(options.input || '');
  });
}

function tail(text) {
  return text.slice(-6000);
}

function read(file) {
  assert.ok(fs.existsSync(file), `${file} does not exist`);
  return fs.readFileSync(file, 'utf8');
}

Given(p + 'the delivered checkout', function () {
  assert.ok(fs.existsSync('go.mod'), 'go.mod is missing: not at the repository root');
});

Then(p + 'this command passes', stepTimeout, async function (command) {
  const r = await run('sh', ['-c', command]);
  assert.equal(r.timedOut, false, `timed out: ${command}\n${tail(r.output)}`);
  assert.equal(r.status, 0, `got exit ${r.status}, want 0: ${command}\n${tail(r.output)}`);
});

Then(p + 'these feature files and prose topics carry these scenario IDs', function (table) {
  const idPattern = /@[A-Z]+-[0-9]+/g;
  const unique = (list) => [...new Set(list)].sort();
  const featureIds = [];
  const proseIds = [];
  for (const row of table.hashes()) {
    const want = Array.from({length: Number(row.scenarios)}, (_, i) => `@${row.prefix}-${i + 1}`).sort();
    const lines = read(row.feature).split('\n');
    const titles = lines.filter((l) => l.startsWith('  Scenario:'));
    const tags = lines.filter((l) => l.trim().startsWith('@')).flatMap((l) => l.match(idPattern) || []);
    assert.equal(titles.length, want.length, `${row.feature}: got ${titles.length} scenarios, want ${want.length}`);
    assert.deepEqual([...tags].sort(), want, `${row.feature}: scenario IDs`);
    const named = unique(read(row.prose).match(idPattern) || []);
    for (const id of want) assert.ok(named.includes(id), `${row.prose} does not name ${id}`);
    featureIds.push(...tags);
    proseIds.push(...named);
  }
  assert.deepEqual(unique(proseIds), unique(featureIds), 'every ID in spec/prose names a scenario');
});

Then(p + '{string} mentions each of', function (file, table) {
  const text = read(file);
  for (const [want] of table.raw()) assert.ok(text.includes(want), `${file} does not mention ${want}`);
});

const commentLister = `package main

import (
	"bufio"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
)

func main() {
	out := map[string][]string{}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		file, err := parser.ParseFile(token.NewFileSet(), in.Text(), nil, parser.ParseComments)
		if err != nil {
			panic(err)
		}
		list := []string{}
		for _, group := range file.Comments {
			for _, c := range group.List {
				list = append(list, c.Text)
			}
		}
		out[in.Text()] = list
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
`;

Then(p + 'the only comment in each Go file under {string} is {string}', stepTimeout, async function (folder, comment) {
  const root = path.resolve(folder);
  assert.ok(fs.existsSync(root), `${folder} does not exist`);
  const files = fs.readdirSync(root, {recursive: true})
    .filter((f) => f.endsWith('.go'))
    .map((f) => path.join(root, f));
  assert.ok(files.length > 0, `no Go files under ${folder}`);
  const dir = tempDir(this);
  fs.writeFileSync(path.join(dir, 'main.go'), commentLister);
  const r = await run('go', ['run', 'main.go'], {cwd: dir, input: files.join('\n') + '\n'});
  assert.equal(r.status, 0, `listing comments failed:\n${tail(r.output)}`);
  const got = JSON.parse(r.output.slice(r.output.indexOf('{')));
  for (const file of files) {
    assert.deepEqual(got[file], [comment], `comments of ${path.relative(root, file)}`);
  }
});

Then(p + '{string} holds these lines indented by {int} spaces', function (file, indent, block) {
  const want = block.split('\n').map((l) => ' '.repeat(indent) + l).join('\n') + '\n';
  assert.ok(read(file).includes(want), `${file} does not hold, as consecutive lines:\n${want}`);
});

function copyCheckout(world) {
  const root = process.cwd();
  const copy = path.join(tempDir(world), 'c');
  fs.cpSync(root, copy, {
    recursive: true,
    verbatimSymlinks: true,
    filter: (source) => {
      const rel = path.relative(root, source).split(path.sep).join('/');
      return rel !== '.git' && rel !== '.kogen/local' && path.basename(source) !== 'node_modules';
    },
  });
  return copy;
}

async function specCheck(world, copy) {
  const tmp = tempDir(world);
  return run('sh', ['spec/check.sh'], {cwd: copy, env: {...process.env, TMPDIR: tmp}});
}

function edit(file, change) {
  const before = read(file);
  const after = change(before);
  assert.notEqual(after, before, `the defect did not change ${file}`);
  fs.writeFileSync(file, after);
}

function featureFiles(copy) {
  const dir = path.join(copy, 'spec/features');
  return fs.readdirSync(dir).filter((f) => f.endsWith('.feature')).sort().map((f) => path.join(dir, f));
}

function scenarioBlocks(text) {
  const lines = text.trimEnd().split('\n');
  const starts = lines.flatMap((l, i) => (l.startsWith('  Scenario:') ? [i] : []));
  const blocks = starts.map((start) => {
    let end = start + 1;
    while (end < lines.length && lines[end].startsWith('    ')) end++;
    return {start, end};
  });
  return {lines, blocks};
}

const defects = {
  'a feature line that is not Gherkin': (copy) => {
    edit(featureFiles(copy)[0], (text) => text.trimEnd() + '\n    this line is not Gherkin\n');
  },
  'a scenario without a Then step': (copy) => {
    edit(featureFiles(copy)[0], (text) => {
      const {lines, blocks} = scenarioBlocks(text);
      for (let i = blocks[0].start; i < blocks[0].end; i++) lines[i] = lines[i].replace(/^(\s*)Then /, '$1And ');
      return lines.join('\n') + '\n';
    });
  },
  'an unbound step': (copy) => {
    edit(featureFiles(copy).at(-1), (text) => text.trimEnd() + '\n    And a living spec probe step that nothing binds\n');
  },
  'an unused step binding': (copy) => {
    edit(featureFiles(copy).at(-1), (text) => {
      const {lines, blocks} = scenarioBlocks(text);
      const first = blocks[0];
      const last = blocks.at(-1);
      lines.splice(last.start + 1, last.end - last.start - 1, ...lines.slice(first.start + 1, first.end));
      return lines.join('\n') + '\n';
    });
  },
  'a prose ID that no scenario carries': (copy) => {
    edit(path.join(copy, 'spec/prose/01-build-and-custody.md'), (text) => text + '\nAn extra promise (`@BLD-99`).\n');
  },
  'a broken command-line behaviour': (copy) => {
    fs.writeFileSync(path.join(copy, 'cmd/kogen-build/zz_living_spec_defect.go'),
      'package main\n\nimport "os"\n\nfunc init() { os.Exit(0) }\n');
  },
};

Then(p + 'the spec check passes in an unchanged copy', stepTimeout, async function () {
  const r = await specCheck(this, copyCheckout(this));
  assert.equal(r.timedOut, false, `sh spec/check.sh timed out\n${tail(r.output)}`);
  assert.equal(r.status, 0, `sh spec/check.sh in an unchanged copy: got exit ${r.status}, want 0\n${tail(r.output)}`);
});

Then(p + 'the spec check fails in a copy with {string}', stepTimeout, async function (name) {
  assert.ok(Object.hasOwn(defects, name), `unknown defect ${name}`);
  const copy = copyCheckout(this);
  defects[name](copy);
  const r = await specCheck(this, copy);
  assert.equal(r.timedOut, false, `sh spec/check.sh with ${name} timed out\n${tail(r.output)}`);
  assert.ok(Number.isInteger(r.status) && r.status !== 0,
    `sh spec/check.sh with ${name}: got exit ${r.status}, want nonzero\n${tail(r.output)}`);
});

const loopback = /^(127\.|::1$|::$|0\.0\.0\.0$|::ffff:127\.)/;

function remoteTraffic(trace) {
  const remote = [];
  for (const line of trace.split('\n')) {
    const call = line.match(/\b(connect|sendto|sendmsg|sendmmsg)\(\d+<(TCP|UDP)(?:v6)?:/);
    if (!call) continue;
    const [, name, protocol] = call;
    if (protocol === 'UDP' && name === 'connect') continue;
    const addresses = [...line.matchAll(/inet_addr\("([^"]+)"\)|inet_pton\(AF_INET6, "([^"]+)"|->\[?([0-9a-f.:]+?)\]?:\d+\]>/g)]
      .map((m) => m[1] || m[2] || m[3]);
    for (const address of addresses) {
      if (!loopback.test(address)) remote.push(`${name} ${protocol} ${address}`);
    }
  }
  return [...new Set(remote)];
}

async function tracedSpecCheck(world, defect) {
  const copy = copyCheckout(world);
  const script = path.join(copy, 'spec/check.sh');
  if (!fs.existsSync(script)) {
    fs.mkdirSync(path.dirname(script), {recursive: true});
    fs.writeFileSync(script, '#!/bin/sh\nexit 0\n');
  }
  if (defect) defects[defect](copy);
  const tmp = tempDir(world);
  const trace = path.join(tmp, 'trace');
  const env = {...process.env, TMPDIR: tmp};
  for (const name of Object.keys(env)) {
    if (/^(https?|all|no)_proxy$/i.test(name)) delete env[name];
  }
  const r = await run('strace', ['-f', '-qq', '-yy', '--seccomp-bpf', '-e', 'trace=connect,sendto,sendmsg,sendmmsg',
    '-e', 'signal=none', '-o', trace, 'sh', 'spec/check.sh'], {cwd: copy, env});
  assert.equal(r.timedOut, false, `sh spec/check.sh under strace timed out\n${tail(r.output)}`);
  assert.deepEqual(remoteTraffic(read(trace)), [], 'sh spec/check.sh reached the network: want loopback traffic only');
  return r;
}

Then(p + 'the spec check passes with no traffic beyond the loopback interface', stepTimeout, async function () {
  const r = await tracedSpecCheck(this);
  assert.equal(r.status, 0, `sh spec/check.sh under strace: got exit ${r.status}, want 0\n${tail(r.output)}`);
});

Then(p + 'the spec check still runs its scenarios offline and fails in a copy with {string}', stepTimeout, async function (name) {
  assert.ok(Object.hasOwn(defects, name), `unknown defect ${name}`);
  const r = await tracedSpecCheck(this, name);
  assert.ok(Number.isInteger(r.status) && r.status !== 0,
    `sh spec/check.sh did not run its scenarios offline: with ${name} got exit ${r.status}, want nonzero\n${tail(r.output)}`);
});
