const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')
const assert = require('node:assert/strict')
const {spawnSync} = require('node:child_process')
function run(names) {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'history-'))
  try {
    const overlay = path.join(tmp, 'overlay.json')
    fs.writeFileSync(overlay, JSON.stringify({Replace:{[path.resolve('build/listed_history_test.go')]:path.join(__dirname,'build-exact-approved-history-replacements__driver/_history_test.go')}}))
    const args = ['test','-overlay',overlay,'-count=1','-v','-run',`^TestListedHistory$/^(${names.join('|')})$`,'./build']
    const r = spawnSync('go',args,{encoding:'utf8'})
    const output = r.stdout + r.stderr
    const missing = names.filter(n=>!output.includes('--- PASS: TestListedHistory/'+n+' ('))
    assert.ok(r.status === 0 && !missing.length, `go ${args.join(' ')} exit ${r.status}; failed, absent or skipped: ${missing}\n${r.error || ''}\n${output}`)
  } finally { fs.rmSync(tmp,{recursive:true,force:true}) }
}
if (require.main === module) {
  try { run([process.argv[2]]) } catch (e) {
    if (!e.message.includes('approved blob = "Feature: edited\\n", want "# Fixture project\\n"')) throw e
    console.log('rejected wrong blob')
    process.exitCode = 1
  }
} else {
  require('@cucumber/cucumber').Then('build-exact-approved-history-replacements: only exact authorized history lands', {timeout:120000}, function(table) { run(table.raw().slice(1).map(row=>row[0])) })
}
