Feature: Verify preserved archives before resuming reconstruction
  This feature binds preserved bytes to the durable reconstruction rather than trusting a mutable archive manifest.

  Scenario: Damaged archive
    Given verify-preserved-archives-before-resuming: the standalone reconstruction command is built
    When verify-preserved-archives-before-resuming: I resume each recorded phase with these archive changes:
      | archived file         | change                    |
      | manifest              | remove                    |
      | manifest              | append a newline          |
      | evidence              | remove                    |
      | evidence              | append a newline          |
      | first retained receipt | remove                   |
      | first retained receipt | append a newline         |
      | last retained receipt | remove                    |
      | last retained receipt | append a newline          |
      | evidence              | alter and rehash manifest |
      | last retained receipt | alter and rehash manifest |
    Then verify-preserved-archives-before-resuming: every damaged archive is held before any attempt or wake is created

  Scenario: Intact archive
    Given verify-preserved-archives-before-resuming: the standalone reconstruction command is built
    When verify-preserved-archives-before-resuming: I resume intact archives from these recorded phases:
      | preserved |
      | fenced    |
    Then verify-preserved-archives-before-resuming: each intact reconstruction advances without restarting an earlier phase

  Scenario: Existing checks
    Given verify-preserved-archives-before-resuming: the project check configuration exists
    Then verify-preserved-archives-before-resuming: the configured checks enforced by native verification are:
      | name    | command                      |
      | format  | test -z "$(gofmt -l .)"       |
      | compile | go build ./...               |
      | vet     | go vet ./...                 |
      | go-test | GOFLAGS=-trimpath go test -timeout 40m ./... |
