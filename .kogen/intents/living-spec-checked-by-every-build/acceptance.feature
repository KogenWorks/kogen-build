Feature: Living specification checked by every Build

  This feature pins the spec/ suite, its runner and the configured spec check.

  Scenario: The living spec script is executable, holds 21 scenarios and passes
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: this command passes
      """
      test -x spec/check.sh && test "$(cat spec/features/*.feature | grep -c '^  Scenario:')" -eq 21 && sh spec/check.sh
      """

  Scenario: The spec check runs its scenarios offline
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: the spec check passes with no traffic beyond the loopback interface
    And living-spec-checked-by-every-build: the spec check still runs its scenarios offline and fails in a copy with "a broken command-line behaviour"

  Scenario: The feature files and prose topics carry matching scenario IDs
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: these feature files and prose topics carry these scenario IDs
      | feature                                         | prose                                   | prefix | scenarios |
      | spec/features/01-build-and-custody.feature      | spec/prose/01-build-and-custody.md      | BLD    | 8         |
      | spec/features/02-resume-and-recovery.feature    | spec/prose/02-resume-and-recovery.md    | RES    | 7         |
      | spec/features/03-cli-and-reconstruction.feature | spec/prose/03-cli-and-reconstruction.md | CLI    | 6         |
    And living-spec-checked-by-every-build: this command passes
      """
      test -f spec/prose/01-build-and-custody.md && test -f spec/prose/02-resume-and-recovery.md && test -f spec/prose/03-cli-and-reconstruction.md
      """

  Scenario: The spec README maps the packages and explains the missing Quint run
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: this command passes
      """
      grep -q 'build.qnt' spec/README.md
      """
    And living-spec-checked-by-every-build: "spec/README.md" mentions each of
      | build                        |
      | cmd/kogen-build              |
      | spec/prose/                  |
      | spec/features/               |
      | sh spec/check.sh             |
      | KogenWorks/kogen/spec/quint/ |
      | build.qnt                    |
      | recovery.qnt                 |
      | run_control.qnt              |
      | stages.qnt                   |
      | .kogen/models/               |

  Scenario: The Go spec runner is build tagged, comment free, formatted and vetted
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: this command passes
      """
      test -f spec/gherkin_test.go && test -f spec/spec_test.go && test -z "$(gofmt -l spec/gherkin_test.go spec/spec_test.go)" && go vet -tags spec ./spec
      """
    And living-spec-checked-by-every-build: the only comment in each Go file under "spec" is "//go:build spec"

  Scenario: The spec check is registered directly after the go-test check
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: this command passes
      """
      grep -A1 'name: spec' .kogen/project.yaml | grep -q "run: 'sh spec/check.sh'"
      """
    And living-spec-checked-by-every-build: ".kogen/project.yaml" holds these lines indented by 4 spaces
      """
      - name: go-test
        run: 'GOFLAGS=-trimpath go test -timeout 40m ./...'
      - name: spec
        run: 'sh spec/check.sh'
      """

  Scenario: The spec check fails on every kind of defect
    Given living-spec-checked-by-every-build: the delivered checkout
    Then living-spec-checked-by-every-build: the spec check passes in an unchanged copy
    And living-spec-checked-by-every-build: the spec check fails in a copy with "a feature line that is not Gherkin"
    And living-spec-checked-by-every-build: the spec check fails in a copy with "a scenario without a Then step"
    And living-spec-checked-by-every-build: the spec check fails in a copy with "an unbound step"
    And living-spec-checked-by-every-build: the spec check fails in a copy with "an unused step binding"
    And living-spec-checked-by-every-build: the spec check fails in a copy with "a prose ID that no scenario carries"
    And living-spec-checked-by-every-build: the spec check fails in a copy with "a broken command-line behaviour"
