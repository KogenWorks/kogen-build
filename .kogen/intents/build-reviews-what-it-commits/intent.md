# Review exactly what the Build will commit

Slug: build-reviews-what-it-commits
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Review exactly what the Build will commit

Slug: build-reviews-what-it-commits

### Problem
A Build no longer commits its own Intent folder: it takes the folder out just before the commit. The review before that still gets a tree with the folder in it. Newer versions of the review (kogen-review since 9397b498, 1 January) rightly block every added file under `.kogen/intents/`, so with them every Build would end with "committed intent path .kogen/intents/<slug>/intent.md must not be added or modified". Kogen therefore cannot take any kogen-review change made since 29 December, among them the cheaper review prompts.

### Need
The review judges the same content that the Build will commit, without the Build's own Intent folder. The approved Intent, its acceptance scenarios and its model are still given to the review as the contract to judge against, as today. This holds for the first review, for later rounds, for a resumed Build and for every review provider.

What stays: the review blocks an Intent folder that would really be committed, a Build that changes another Intent's folder is still refused, and the Intent files stay on disk after the Build as today.

### Acceptance
1. With kogen-review aabc5bf95b88, a Build of a freshly approved Intent is reviewed without a finding about its own Intent folder and lands.
2. The commit has the same content that the last review approved.
3. The review still receives the approved Intent and its scenarios and names an unmet scenario as a finding.
4. A Build that adds a file to another Intent's folder is still refused.
5. A Build that is stopped during the review and resumed behaves the same.
