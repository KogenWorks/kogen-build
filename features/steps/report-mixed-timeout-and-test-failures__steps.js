const {When, Then} = require('@cucumber/cucumber')
const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')
const {execFileSync} = require('node:child_process')
const assert = require('node:assert/strict')

When('report-mixed-timeout-and-test-failures: go-test repeats {word} output', function (kind) {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'timeout-report-'))
  try {
    const overlay = path.join(tmp, 'overlay.json')
    const fixture = path.join(__dirname, 'report-mixed-timeout-and-test-failures__driver/report_test.go.txt')
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('build/timeout_report_witness_test.go')]: fixture}}))
    const text = execFileSync('go', ['test','-overlay',overlay,'-count=1','-v','-run','^TestTimeoutReportWitness$','./build'], {encoding:'utf8'})
    const prefix = `REPORT ${kind} `
    this.reports = text.split('\n').filter(line => line.startsWith(prefix)).map(line => JSON.parse(line.slice(prefix.length)))
  } finally {
    fs.rmSync(tmp, {recursive:true, force:true})
  }
})

Then('report-mixed-timeout-and-test-failures: the neutral stop reports these facts', function (table) {
  const errors = require('./report-mixed-timeout-and-test-failures__driver/check.cjs')(this.reports, table.rowsHash())
  assert.deepEqual(errors, [], `go test ./build TestTimeoutReportWitness got ${JSON.stringify(this.reports)}, want ${errors.join('; ')}`)
})
