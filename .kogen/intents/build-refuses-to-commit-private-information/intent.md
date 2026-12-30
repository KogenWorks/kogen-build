# Refuse to commit secrets and private words

Slug: build-refuses-to-commit-private-information
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Refuse to commit secrets and private words

Slug: build-refuses-to-commit-private-information

### Problem
Kogen commits whatever a Build wrote, together with the Intent's text. A password or key, a path into someone's home folder, an address on a private network, or a name the person keeps private can reach the repository this way. Removing it afterwards means rewriting history, and in a public repository it has already been seen.

### Need
Before Kogen commits, in every repository, public or private, it looks at what the commit adds: code, tests, Intent texts, file names and the commit message. It refuses the commit when any of it holds:

- a secret: a private key, or an access token or password of a recognisable form;
- a personal path: a path inside a named user's home folder on macOS, Linux or Windows;
- an address on a private network;
- a word on the person's private list.

The private list is one file in the person's home, `~/.kogen/private-words.txt`, one word or phrase per line, matched as whole words in any case. Without that file the first three still apply; a file that exists and cannot be read refuses the commit. Neither the list, nor any part of it, nor a hash of it, is ever written into the repository or sent anywhere.

The refusal gives the file and line (or says it is the file name or the commit message) and which of the four kinds, and never shows the matched text. The Build's work is kept, so it can be corrected. Only added text counts: what the repository already holds does not block. The made-up user names example and user are not personal paths. There are no settings or switches.

### Acceptance
1. A Build that adds a private key to a source file commits nothing and names that file and line.
2. The same for a path into a named user's home folder in a test, and for a private network address in the Intent text.
3. With a word in the private list, a Build whose added code, test or Intent text holds it commits nothing; the output says where and does not show the word.
4. The same happens in a public and in a private repository.
5. A Build that adds none of these commits as today, including in a repository that already holds one of them on an untouched line.
