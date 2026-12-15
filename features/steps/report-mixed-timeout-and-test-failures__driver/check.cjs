function check(rows, want) {
  if (rows.length !== 2 || rows[0] !== null || !rows[1]) return ['stop only on second pass']
  const e = rows[1], text = [e.Detail,...e.Lines].join('\n'), issues = []
  if (`${e.Class}/${e.Reason}` !== want.code || e.Exit !== Number(want.exit)) issues.push('unchanged stop code')
  for (const fact of ['go-test',want.passes,want.timeout,'edits are left in place','no further builder round']) {
    if (!e.Detail.toLowerCase().includes(fact)) issues.push(fact)
  }
  for (const fact of [want.resume,'go test ./...',`evidence: go-test output of verification passes ${want.passes} in `,'log.jsonl','candidate tree: candidate-tree']) {
    if (!text.includes(fact)) issues.push(fact)
  }
  if (/host or the base|not (?:in |caused by )?the candidate|candidate (?:is )?(?:innocent|not responsible|ruled out)|timeout (?:was )?(?:caused by|due to)|TestRunning/i.test(text)) issues.push('neutral evidence only')
  const diagnostic = text.replace(/^(evidence: .*? in ).*log\.jsonl/gm, '$1[log]')
  if (want.failed) {
    if (!e.Detail.includes(want.failed) || !/failed test|test failure|--- FAIL:|test .* failed/i.test(e.Detail)) issues.push('failed subtest')
  } else if (/\bTest[A-Z]\w*|--- FAIL:/.test(diagnostic) || /(?:failed tests?|test failures?)\s*:/i.test(text)) issues.push('timeout alone')
  return issues
}
module.exports = check

if (require.main === module) {
  const want = {code:'environment/host_or_base_failure', exit:'3', passes:'5 and 6', timeout:'panic: test timed out after 10m0s', resume:'kogen intent resume 4e9de41c', failed:'TestX/sub'}
  const stop = {Class:'environment',Reason:'host_or_base_failure',Exit:3,Detail:'go-test passes 5 and 6: panic: test timed out after 10m0s; no further builder round; edits are left in place',Lines:['go test ./...', 'evidence: go-test output of verification passes 5 and 6 in /dir/TestTimeoutReportWitnessonly123/001/log.jsonl','candidate tree: candidate-tree',want.resume]}
  const mixed = {...stop, Detail:stop.Detail+'; failed test TestX/sub'}
  const only = {...want, failed:''}
  const problems = process.argv[2] === 'good' ? [...check([null,mixed],want),...check([null,stop],only)] : [...check([null,stop],want),...check([null,mixed],only)]
  console.log(JSON.stringify(problems))
  if (problems.length) process.exitCode = 1
}
