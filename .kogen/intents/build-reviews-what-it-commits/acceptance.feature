# model: none — the change picks which content one review call is given; it adds no state, ordering or concurrency
# "What stays: the review blocks an Intent folder that would really be committed, a Build that changes another Intent's folder is still refused, and the Intent files stay on disk after the Build as today."
# The block on an Intent folder that would really be committed is observed by the other-Intent scenario; a real Build never commits its own folder.

Feature: The review judges exactly what the Build will commit

  Scenario: A freshly approved Intent is reviewed without its own folder and lands
    Given build-reviews-what-it-commits: a freshly approved Intent whose reviewer approves
    When build-reviews-what-it-commits: the Build runs
    Then build-reviews-what-it-commits: it lands and the review saw no change in its own Intent folder

  Scenario: The commit has the content of the last approved review round
    Given build-reviews-what-it-commits: a reviewer that repairs the candidate before approving
    When build-reviews-what-it-commits: the Build runs
    Then build-reviews-what-it-commits: the commit has the content the last review approved

  Scenario: The review still judges against the approved Intent and its scenarios
    Given build-reviews-what-it-commits: a reviewer that finds an approved scenario unmet
    When build-reviews-what-it-commits: the Build runs
    Then build-reviews-what-it-commits: the review received the contract and its finding stops the Build

  Scenario: A file added to another Intent folder is still refused
    Given build-reviews-what-it-commits: a builder that adds a file to another Intent folder
    When build-reviews-what-it-commits: the Build runs
    Then build-reviews-what-it-commits: the Build is refused and nothing is committed

  Scenario: A Build stopped during the review behaves the same when resumed
    Given build-reviews-what-it-commits: a Build that is stopped while its review runs
    When build-reviews-what-it-commits: the Build runs
    Then build-reviews-what-it-commits: resuming it lands and the review saw no change in its own Intent folder
