Feature: Give the go-test check a 40-minute timeout
  This feature checks that .kogen/project.yaml replaces only the go-test check command with GOFLAGS=-trimpath go test -timeout 40m ./... and keeps every other line byte for byte as it is.

  Scenario: The go-test check runs with a 40-minute timeout
    Given kogen-build-test-check-may-take-forty-minutes: the project check configuration exists
    Then kogen-build-test-check-may-take-forty-minutes: the configured checks in order are:
      | name    | command                                      |
      | format  | test -z "$(gofmt -l .)"                      |
      | compile | go build ./...                               |
      | vet     | go vet ./...                                 |
      | go-test | GOFLAGS=-trimpath go test -timeout 40m ./... |
      | spec    | sh spec/check.sh                             |

  Scenario: The go-test command line is the only changed line in project configuration
    Given kogen-build-test-check-may-take-forty-minutes: the project check configuration exists
    Then kogen-build-test-check-may-take-forty-minutes: ".kogen/project.yaml" contains exactly:
      """
      version: 1
      commands:
        setup:
          - 'npm ci --prefix testdata/tools/cucumber'
        fix:
          - 'gofmt -w .'
        checks:
          - name: format
            run: 'test -z "$(gofmt -l .)"'
          - name: compile
            run: 'go build ./...'
          - name: vet
            run: 'go vet ./...'
          - name: go-test
            run: 'GOFLAGS=-trimpath go test -timeout 40m ./...'
          - name: spec
            run: 'sh spec/check.sh'
        acceptance:
          run: 'NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require ''features/steps/*.js'' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"'
          steps_dir: 'features/steps'
      """
