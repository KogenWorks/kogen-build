'use strict';
const { Then } = require('@cucumber/cucumber');
const fs = require('node:fs');
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');

Then('remove-unused-baseline-cache: no current cache artifacts remain', function () {
  const historical = new Map([
    ['k-build-baseline-umask__steps.js', '7a3581285003efe2562e3c264c311c6f4598817e7dd88594d788e84dcf4dcb97'],
    ['build-use-ordinary-baseline-fixtures__steps.js', '181935fff5161607302cc5249b0f3a47f7b56ccb98db120626730be05bafc7ad'],
    ['relink-baseline-identity-test-fixture__steps.js', '59fac40605fe7b7fb4908bea38e012206a2e3ab95484192f12a19cd2c1ca9f89'],
    ['k_review_seam/good.json', 'b2f571c6653b563b3c1fdd3221075947890c82e88dbe2b9ed22f2b1460374d6d'],
    ['k_review_seam/existing-tests.txt', '37d1215c00781dd247085e048f6c3bf8984ce73e674dadfcc101eb204bc66eed'],
    ['k_state_goldens/existing-tests.txt', '07704958276b52d3a9593bbcbbe157c542f41b1616d844d46498751dec941991']
  ]);
  const retired = /baselineIdentity|baselineEvidence|baselineCachePath|baseline_cache\.go|kogen-baseline(?:s|-v1)|TestBaselineCacheTreeAndCustody|TestBaselinePerBaseIdentity|BASELINE_ID_CHILD|KOGEN_BASELINE_IDENTITY_TEST|baseline-identity-relinked|baseline[ _-]cache\b|relink-baseline-identity-test-fixture|k-build-baseline-umask|build-use-ordinary-baseline-fixtures/i;
  const hits = [];
  function scan(dir) {
    for (const entry of fs.readdirSync(dir || '.', {withFileTypes:true})) {
      const p = dir ? `${dir}/${entry.name}` : entry.name;
      if (['.git','.kogen','node_modules'].includes(entry.name) || p === 'features/steps/remove-unused-baseline-cache__steps.js') continue;
      if (entry.isDirectory()) { scan(p); continue; }
      if (!entry.isFile()) continue;
      const bytes = fs.readFileSync(p);
      if (p.startsWith('features/steps/')) {
        const name = p.slice('features/steps/'.length);
        if (historical.get(name) === createHash('sha256').update(bytes).digest('hex')) {
          const slug = name.split('__')[0];
          if (!name.endsWith('.js') || fs.readFileSync(`.kogen/intents/${slug}/acceptance.feature`, 'utf8').includes(slug + ': ')) continue;
        }
      }
      if (retired.test(p) || retired.test(bytes.toString())) hits.push(p);
    }
  }
  scan('');
  assert.deepEqual(hits, [], `got retired cache references in ${hits.join(', ')}, want none`);
});
