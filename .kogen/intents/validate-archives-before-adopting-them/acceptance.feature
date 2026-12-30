Feature: Validate archives before adopting them
  This feature validates the actual archived bytes, not only the manifest's evidence digest.
  Each disposable Problem20 fixture uses the existing reconstruct command to preserve a complete
  archive, then removes only its durable record to reproduce adoption after archive publication.
  The Existing checks scenario keeps the exact native gates registered; Kogen runs those checks
  as configured verification, not as a duplicate full-suite invocation inside a bounded step.

  Scenario: Altered archive
    Given validate-archives-before-adopting-them: the standalone reconstruction command is built
    When validate-archives-before-adopting-them: I adopt matching-manifest archives with these archived-byte changes:
      | archived file          | change           |
      | evidence               | append a newline |
      | first retained receipt | append a newline |
      | last retained receipt  | append a newline |
    Then validate-archives-before-adopting-them: every candidate is held before reconstruction advances with no attempt or wake

  Scenario: Missing archive bytes
    Given validate-archives-before-adopting-them: the standalone reconstruction command is built
    When validate-archives-before-adopting-them: I adopt matching-manifest archives with these archived-byte changes:
      | archived file          | change |
      | evidence               | remove |
      | first retained receipt | remove |
      | last retained receipt  | remove |
    Then validate-archives-before-adopting-them: every candidate is held before reconstruction advances with no attempt or wake

  Scenario: Complete archive
    Given validate-archives-before-adopting-them: the standalone reconstruction command is built
    When validate-archives-before-adopting-them: I adopt an archive with all expected evidence and receipt bytes
    Then validate-archives-before-adopting-them: reconstruction proceeds to a durable created attempt and wake without changing the archive

  Scenario: Existing checks
    Given validate-archives-before-adopting-them: the project check configuration exists
    Then validate-archives-before-adopting-them: the mandatory native verification checks remain configured as:
      | name    | command                            |
      | format  | test -z "$(gofmt -l .)"             |
      | compile | go build ./...                     |
      | vet     | go vet ./...                       |
      | go-test | GOFLAGS=-trimpath go test -timeout 40m ./... |
