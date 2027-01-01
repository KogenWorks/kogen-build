# Let placeholder passwords pass the private check

Slug: build-lets-placeholder-passwords-pass
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Let placeholder passwords pass the private check

Slug: build-lets-placeholder-passwords-pass

### Problem

Before it commits, a Build refuses changes that contain private information. It also refuses text that only shows where a password goes. On 1 January this stopped finished, reviewed work, among it:

- Installation instructions with a database address whose password is the name "database-password" in angle brackets. The same kind of line is already in that project's published instructions.
- A command's help text with a database address whose user is the word "user" and whose password is the word "password".
- A test file that gives an API key the value "fixture".

The first two are refused in every file, also since the change that lets values with words like "example", "dummy" and "placeholder" pass in tests.

### Need

A Build commits such a line. What must be stopped is still stopped.

- In every file: an address whose password is only a name in angle brackets, a reference to a shell variable with or without braces, or exactly the word "password" passes. The same holds for a value assigned to a password, key or token.
- In test files, where made-up values already pass: a value that contains "fixture" passes too, and made-up values also pass as the password in an address.
- Known key formats (private keys, provider and cloud keys, signed tokens) are refused everywhere, also when such a word stands next to them or inside them.
- One real value on a line is enough to refuse it, also if a placeholder stands on the same line.

This change is built by the version that still refuses such lines. So its own files write no complete sample line: tests and steps put the samples together when they run, as the tests of the earlier changes to this check do.

### Acceptance

1. A Build that adds the address with the name in angle brackets to a Markdown file commits.
2. A Build that adds the address with the words "user" and "password" to a source file commits.
3. A Build that gives an API key the value "fixture" in a file under `features/steps/` commits; the same line in a normal source file is refused.
4. An address with an invented but realistic password is refused in every file, and so is a line with one placeholder address and one real one.
5. A value in a known key format is refused in every file, also in tests and also with "fixture" on the same line.
6. The refusal still names file, line and kind, never the value.
