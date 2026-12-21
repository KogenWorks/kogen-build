'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const p = 'build-writes-run-record: ';
const fixture = path.resolve('features/steps/build-writes-run-record__driver/witness_test.go.txt');

function expectRecordLines(report, label) {
  assert.equal(
    report.record_exists,
    true,
    `${label}: expected run record at ${report.record_path} to exist`,
  );
  assert.ok(
    Array.isArray(report.lines) && report.lines.length >= 2,
    `${label}: expected at least 2 NDJSON lines in ${report.record_path}, got ${JSON.stringify(report.lines)}`,
  );
  return report.lines;
}

Given(p + 'the witness driver is available', function () {
  assert.ok(fs.statSync(fixture).isFile(), `missing witness driver: ${fixture}`);
});

When(p + 'Build runs the {string} witness', {timeout: 110000}, function (caseName) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-runrec-witness-'));
  try {
    const overlay = path.join(dir, 'overlay.json');
    const report = path.join(dir, 'report.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: {[path.resolve('build/run_record_witness_test.go')]: fixture},
    }));
    const args = ['test', '-overlay', overlay, '-count=1', '-run', '^TestBuildRunRecordWitness$', './build'];
    const r = spawnSync('go', args, {
      encoding: 'utf8',
      timeout: 105000,
      env: {...process.env, RUN_RECORD_WITNESS_CASE: caseName, RUN_RECORD_WITNESS_OUT: report},
    });
    const info = `go ${args.join(' ')} (case=${caseName}): required TestBuildRunRecordWitness in ./build, exit ${r.status}\n${r.stdout}\n${r.stderr}\n${r.error || ''}`;
    assert.equal(r.status, 0, info);
    assert.ok(fs.existsSync(report), `TestBuildRunRecordWitness in ./build did not produce its report (case=${caseName}); ${info}`);
    this.buildWritesRunRecord = JSON.parse(fs.readFileSync(report, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
});

Then(
  p + 'the run record exists with run_start for command {string} and slug {string} and run_end with outcome {string} and rounds {int}',
  function (command, slug, outcome, rounds) {
    const r = this.buildWritesRunRecord;
    assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.error}; stdout=${r.stdout}`);
    assert.ok(r.result && typeof r.result.build === 'string', `expected result.json build id, got ${JSON.stringify(r.result)}`);
    assert.equal(r.build_id, r.result.build, 'record filename id must match result.json build field');
    const lines = expectRecordLines(r, 'landed-one-round');
    const first = lines[0];
    const last = lines[lines.length - 1];
    assert.equal(first.event, 'run_start', `expected first line event run_start, got ${JSON.stringify(first)}`);
    assert.equal(first.command, command, `expected run_start command ${command}, got ${JSON.stringify(first)}`);
    assert.equal(first.intent, slug, `expected run_start intent ${slug}, got ${JSON.stringify(first)}`);
    assert.equal(last.event, 'run_end', `expected last line event run_end, got ${JSON.stringify(last)}`);
    assert.equal(last.outcome, outcome, `expected run_end outcome ${outcome}, got ${JSON.stringify(last)}`);
    assert.equal(last.rounds, rounds, `expected run_end rounds ${rounds}, got ${JSON.stringify(last)}`);
  },
);

Then(
  p + 'run_end usage for build and review adds up to result.json usage in input, cached, output and reasoning',
  function () {
    const r = this.buildWritesRunRecord;
    const lines = expectRecordLines(r, 'landed-one-round usage');
    const last = lines[lines.length - 1];
    assert.equal(last.event, 'run_end', `expected last line event run_end, got ${JSON.stringify(last)}`);
    const recUsage = last.usage || {};
    const resUsage = (r.result && r.result.usage) || {};
    for (const key of ['input', 'cached', 'output', 'reasoning']) {
      const buildVal = (recUsage.build && typeof recUsage.build[key] === 'number') ? recUsage.build[key] : 0;
      const reviewVal = (recUsage.review && typeof recUsage.review[key] === 'number') ? recUsage.review[key] : 0;
      assert.equal(
        buildVal + reviewVal,
        resUsage[key],
        `run_end usage ${key} (build=${buildVal} + review=${reviewVal}) != result.json usage ${key} (${resUsage[key]}); rec=${JSON.stringify(recUsage)} res=${JSON.stringify(resUsage)}`,
      );
    }
  },
);

Then(
  p + 'tool_use records failed read_file and ok write_file with integer elapsed_ms and run_end counts {int} failed read_file',
  function (failedReads) {
    const r = this.buildWritesRunRecord;
    assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.error}; stdout=${r.stdout}`);
    const lines = expectRecordLines(r, 'tool-use-status');
    const toolEvents = lines.filter((ev) => ev.event === 'tool_use');
    const readEv = toolEvents.find((ev) => ev.name === 'read_file' && ev.status === 'failed');
    const writeEv = toolEvents.find((ev) => ev.name === 'write_file' && ev.status === 'ok');
    assert.ok(readEv, `expected failed read_file tool_use event, got ${JSON.stringify(toolEvents)}`);
    assert.ok(writeEv, `expected ok write_file tool_use event, got ${JSON.stringify(toolEvents)}`);
    assert.ok(
      Number.isInteger(readEv.elapsed_ms) && readEv.elapsed_ms >= 0,
      `expected non-negative integer elapsed_ms on read_file, got ${JSON.stringify(readEv)}`,
    );
    assert.ok(
      Number.isInteger(writeEv.elapsed_ms) && writeEv.elapsed_ms >= 0,
      `expected non-negative integer elapsed_ms on write_file, got ${JSON.stringify(writeEv)}`,
    );
    const last = lines[lines.length - 1];
    assert.equal(last.event, 'run_end', `expected last line event run_end, got ${JSON.stringify(last)}`);
    const readSummary = last.tool_calls && last.tool_calls.build && last.tool_calls.build.read_file;
    assert.ok(readSummary, `expected run_end.tool_calls.build.read_file, got ${JSON.stringify(last.tool_calls)}`);
    assert.equal(
      readSummary.failed,
      failedReads,
      `expected ${failedReads} failed read_file in run_end, got ${JSON.stringify(readSummary)}`,
    );
  },
);

Then(
  p + 'check_run records {string} with exit {int} and source {string} in the first Build and source {string} in the second Build',
  function (checkName, exitCode, firstSource, secondSource) {
    const r = this.buildWritesRunRecord;
    assert.equal(r.first.exit, 0, `expected first Build exit 0, got ${r.first.exit}; err=${r.first.error}; stdout=${r.first.stdout}`);
    assert.equal(r.second.exit, 0, `expected second Build exit 0, got ${r.second.exit}; err=${r.second.error}; stdout=${r.second.stdout}`);
    const firstLines = expectRecordLines(r.first, 'check-run first Build');
    const secondLines = expectRecordLines(r.second, 'check-run second Build');
    const firstChecks = firstLines.filter((ev) => ev.event === 'check_run' && ev.name === checkName);
    const secondChecks = secondLines.filter((ev) => ev.event === 'check_run' && ev.name === checkName);
    const redRun = firstChecks.find((ev) => ev.exit === exitCode && ev.source === firstSource);
    const reusedRun = secondChecks.find((ev) => ev.source === secondSource);
    assert.ok(
      redRun,
      `expected check_run ${checkName} with exit=${exitCode} and source=${firstSource} in first Build, got ${JSON.stringify(firstChecks)}`,
    );
    assert.ok(
      reusedRun,
      `expected check_run ${checkName} with source=${secondSource} in second Build, got ${JSON.stringify(secondChecks)}`,
    );
  },
);

Then(
  p + 'round 2 feedback names a sidecar file whose sha256 matches and whose bytes equal the feedback in the second request input',
  function () {
    const r = this.buildWritesRunRecord;
    assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.error}; stdout=${r.stdout}`);
    const lines = expectRecordLines(r, 'round-two-feedback');
    const prefix = `.kogen/local/records/${r.build_id}/`;
    assert.ok(
      typeof r.feedback_path === 'string' && r.feedback_path.startsWith(prefix),
      `expected round 2 feedback path under ${prefix}, got ${JSON.stringify(r.feedback_path)} (rounds=${JSON.stringify(lines.filter((ev) => ev.event === 'round'))})`,
    );
    assert.equal(
      r.feedback_file_exists,
      true,
      `expected sidecar feedback file ${r.feedback_path} to exist`,
    );
    assert.ok(
      typeof r.feedback_text === 'string' && r.feedback_text.length > 0,
      'expected non-empty sidecar feedback file',
    );
    assert.ok(
      typeof r.recorded_sha256 === 'string' && r.recorded_sha256.length === 64,
      `expected 64-hex sha256 on round 2 feedback, got ${JSON.stringify(r.recorded_sha256)}`,
    );
    assert.equal(
      r.actual_sha256,
      r.recorded_sha256,
      `sidecar feedback sha256 mismatch: actual=${r.actual_sha256} recorded=${r.recorded_sha256}`,
    );
    const inputs = Array.isArray(r.second_request_inputs) ? r.second_request_inputs : [];
    assert.ok(
      inputs.includes(r.feedback_text),
      `expected second request input to contain exact sidecar feedback bytes;\nfeedback=${JSON.stringify(r.feedback_text)}\ninputs=${JSON.stringify(inputs)}`,
    );
  },
);

Then(
  p + 'run_end outcome and error_class match result.json and first_error is one line without the checkout path',
  function () {
    const r = this.buildWritesRunRecord;
    assert.notEqual(r.exit, 0, 'expected stopped Build to exit nonzero');
    const lines = expectRecordLines(r, 'stopped-build');
    const last = lines[lines.length - 1];
    assert.equal(last.event, 'run_end', `expected last line event run_end, got ${JSON.stringify(last)}`);
    const res = r.result || {};
    assert.equal(last.outcome, res.outcome, `run_end outcome ${JSON.stringify(last.outcome)} != result.json outcome ${JSON.stringify(res.outcome)}`);
    const reason = res.terminal_stop && res.terminal_stop.reason;
    assert.ok(reason && reason.category && reason.kind, `expected terminal_stop.reason in result.json, got ${JSON.stringify(res.terminal_stop)}`);
    const expectedClass = `${reason.category}/${reason.kind}`;
    assert.equal(last.error_class, expectedClass, `run_end error_class ${JSON.stringify(last.error_class)} != ${expectedClass}`);
    assert.ok(
      typeof last.first_error === 'string' && last.first_error.length > 0,
      `expected non-empty run_end first_error, got ${JSON.stringify(last.first_error)}`,
    );
    assert.ok(
      !last.first_error.includes('\n') && !last.first_error.includes('\r'),
      `expected single-line first_error, got ${JSON.stringify(last.first_error)}`,
    );
    assert.ok(
      !last.first_error.includes(r.root),
      `expected first_error not to contain checkout path ${r.root}, got ${JSON.stringify(last.first_error)}`,
    );
  },
);

Then(
  p + 'the resumed run record starts with parent set to the stopped Build id and includes a wait event of kind {string}',
  function (waitKind) {
    const r = this.buildWritesRunRecord;
    assert.equal(r.resume_exit, 0, `expected resumed Build exit 0, got ${r.resume_exit}; err=${r.resume_error}; stdout=${r.resume_stdout}`);
    assert.ok(r.stopped_id && r.resumed_id && r.stopped_id !== r.resumed_id, `expected distinct stopped/resumed ids, got ${r.stopped_id} / ${r.resumed_id}`);
    const lines = expectRecordLines(r, 'resume-parked');
    const first = lines[0];
    assert.equal(first.event, 'run_start', `expected first line event run_start, got ${JSON.stringify(first)}`);
    assert.equal(first.command, 'resume', `expected run_start command resume, got ${JSON.stringify(first)}`);
    assert.equal(first.parent, r.stopped_id, `expected run_start parent ${r.stopped_id}, got ${JSON.stringify(first)}`);
    const waits = lines.filter((ev) => ev.event === 'wait');
    const parked = waits.find((ev) => ev.kind === waitKind && Number.isInteger(ev.wall_ms) && ev.wall_ms >= 0);
    assert.ok(
      parked,
      `expected wait event of kind ${waitKind} with non-negative integer wall_ms, got ${JSON.stringify(waits)}`,
    );
  },
);
