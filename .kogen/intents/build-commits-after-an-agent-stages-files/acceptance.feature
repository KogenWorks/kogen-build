Feature: A Build commits after an agent stages files
  This feature covers a builder or reviewer that runs git mv, git add or git rm, which changes the
  Git index. Before it, such a Build passed every check and review and then stopped with
  controller/internal_error: the staged index changed.

  Scenario: A builder's git mv followed by an edit lands
    Given build-commits-after-an-agent-stages-files: a Build with a protected replacement whose builder runs "git mv old-name.txt new-name.txt && echo edited >> new-name.txt"
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build lands one commit
    And build-commits-after-an-agent-stages-files: the committed file "new-name.txt" has the lines "moved, edited"
    And build-commits-after-an-agent-stages-files: the commit has no file "old-name.txt"

  Scenario: A reviewer repair that stages lands
    Given build-commits-after-an-agent-stages-files: a Build with a protected replacement whose reviewer repairs with "git mv old-name.txt new-name.txt && echo edited >> new-name.txt"
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build lands one commit
    And build-commits-after-an-agent-stages-files: the committed file "new-name.txt" has the lines "moved, edited"
    And build-commits-after-an-agent-stages-files: the commit has no file "old-name.txt"

  Scenario: A staged plan reviews and commits inside the builder's round
    Given build-commits-after-an-agent-stages-files: a staged-plan Build with a protected replacement whose builder runs "git mv old-name.txt new-name.txt && echo edited >> new-name.txt"
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build lands one commit
    And build-commits-after-an-agent-stages-files: the committed file "new-name.txt" has the lines "moved, edited"

  Scenario: A reviewer round that ends without a verdict leaves no staging behind
    Given build-commits-after-an-agent-stages-files: a Build whose reviewer runs "git add app.txt" and then ends that review without a verdict
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build lands one commit
    And build-commits-after-an-agent-stages-files: the Build ran 2 reviews

  Scenario: The user's staged change stays staged and the builder's does not
    Given build-commits-after-an-agent-stages-files: the user had staged a change, the builder runs "echo more > extra.txt && git add extra.txt" and the review rejects the candidate
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build ends without a commit
    And build-commits-after-an-agent-stages-files: while the review ran only ".kogen/intents/staged/draft.md" was staged
    And build-commits-after-an-agent-stages-files: after the Build only ".kogen/intents/staged/draft.md" is staged
    And build-commits-after-an-agent-stages-files: the working file "extra.txt" still holds "more"

  Scenario: A change staged by someone else after the last round still stops the Build
    Given build-commits-after-an-agent-stages-files: a Build with a protected replacement whose builder runs "git mv old-name.txt new-name.txt && echo edited >> new-name.txt" and where someone else stages a file after the last round
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build stops on the internal error "the staged index changed" without a commit
    And build-commits-after-an-agent-stages-files: after the Build only "stranger.txt" is staged

  Scenario: A Build without protected replacements lands on a moved destination
    Given build-commits-after-an-agent-stages-files: a Build without protected replacements whose builder runs "echo mine > extra.txt && git add extra.txt" while the destination branch gets an unrelated commit
    When build-commits-after-an-agent-stages-files: the Build runs
    Then build-commits-after-an-agent-stages-files: the Build lands one commit on top of the unrelated commit
    And build-commits-after-an-agent-stages-files: the committed file "extra.txt" has the lines "mine"
    And build-commits-after-an-agent-stages-files: the committed file "upstream.txt" has the lines "upstream"
