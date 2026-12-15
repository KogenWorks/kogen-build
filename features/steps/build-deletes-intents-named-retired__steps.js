const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const {execFileSync} = require('node:child_process');
const assert = require('node:assert/strict');

function observe(cases) {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), 'retirement-'));
  try {
    const f = name => path.join(d, name);
    const source = fs.readFileSync(path.join(__dirname, 'build-deletes-intents-named-retired__driver/observe.txt'), 'utf8');
    fs.writeFileSync(f('input'), JSON.stringify(cases));
    fs.writeFileSync(f('fixture.go'), source.replace('INPUTFILE', f('input')).replace('OUTPUTFILE', f('output')));
    fs.writeFileSync(f('overlay'), JSON.stringify({Replace:{[path.resolve('build/observed_retirement_test.go')]:f('fixture.go')}}));
    execFileSync('go', ['test','-overlay',f('overlay'),'-count=1','-run','^TestObservedRetirement$','./build'], {stdio:'inherit'});
    return JSON.parse(fs.readFileSync(f('output')));
  } finally { fs.rmSync(d, {recursive:true, force:true}); }
}

function verify(cases, rows) {
  const problems = [];
  assert.equal(rows?.length,cases.length,'go test ./build TestObservedRetirement missing observations: '+JSON.stringify(rows));
  cases.forEach(({approved,deleted,path},i) => {
    const {exit,out,commits,changes} = rows[i];
    try {
      if (deleted) {
        assert.equal(exit,0);
        assert.equal(commits,'1');
        assert.match(out,/landed fixture /);
        assert.match(out,/acceptance 2\/2/);
        assert.match(out,/review: approved/);
        const files = deleted.split(' ');
        assert.equal(changes, files.map(p=>'D\t'+p).join('\n'));
        assert.match(out,/retir/i);
        assert.match(out,/\bother\b/);
        assert.deepEqual(out.match(/(?:\.kogen\/intents|features\/steps)\/[\w./-]+/g)?.sort(),files);
      } else {
        assert.equal(exit,1);
        assert.equal(commits,'0');
        assert.match(out,/candidate\/history_changed/);
        const message = out.split('\n').find(l=>l.includes('candidate/history_changed'));
        assert.ok(message.includes(path));
        assert.ok(message.replaceAll(path,'').includes(path.includes('other-more')?'other-more':'other'));
        assert.match(message,/request/i);
        assert.match(message,/retir/i);
      }
    } catch(e) { problems.push(`${approved} ${path||deleted}: ${e.message}\n${out.split('\n').slice(0,4).join('\n')}`); }
  });
  if (problems.length) assert.fail('go test ./build TestObservedRetirement ran: '+problems.join('\n'));
}

if (require.main === module) {
  const deleted = 'features/steps/other__steps.js';
  const rows = [{exit:0,commits:'1',changes:'D\t'+deleted,out:'landed fixture abc\nacceptance 2/2\nreview: approved\n  retired other: '+deleted},
    {exit:1,commits:'0',out:'candidate/history_changed: '+deleted+'; name Intent other for retirement in the request'}];
  if (process.argv[2]==='bad') {
    rows[0].out+=' features/steps/other__driver/main.go';
    rows[1].out='candidate/history_changed: '+deleted;
  }
  try { verify([{deleted},{path:deleted}], rows); } catch(e) { console.log('rejected'); process.exitCode=1; }
} else {
  const {Then} = require('@cucumber/cucumber');
  function run(table) { const cases=table.hashes(); verify(cases,observe(cases)); }
  Then('build-deletes-intents-named-retired: Build lands and reports exactly the retired files with current acceptance passing', run);
  Then('build-deletes-intents-named-retired: Build stops with history_changed naming the owner and path and explaining retirement in the request without committing', run);
}
