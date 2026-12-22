Feature: Build compares the capture with the approved picture
  This feature runs real Builds with a scripted external builder and a scripted reviewer. The
  builder declares images unless a scenario says otherwise, and works at most six rounds.
  A round without an entry in the column "writes app.txt" edits nothing.

  Scenario: A green candidate goes back with the picture and the capture
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     |                | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the feedback of round 2 has this text, followed by the paths of picture "a.png" and kept capture "a.png":
      """
      All checks pass. Before Review, compare what you built with the approved picture. For each pair below open both files now, one directly after the other, and compare them part by part within the entry's governs: every element, its place, size, spacing, colour, text weight and icon. Within governs, everything the picture shows is required, and an element the picture does not show is a difference. Sample data (names, counts, dates), the device's own status bar and content that neither picture shows are not differences. Name each difference. Repair every difference that the entry's accepted_differences does not name, all of them in this round. A picture opened in an earlier round does not count. If nothing is left to repair, finish without an edit and list the parts you compared.
      """
    And build-compares-capture-with-picture: the kept capture "a.png" named in round 2 is inside the run folder
    And build-compares-capture-with-picture: no review has started before round 2

  Scenario: A comparison without an edit leads to Review on the same pass
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     |                | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build lands after 2 rounds, 1 verification pass and 1 review
    And build-compares-capture-with-picture: the run log has 1 "design_comparison" event
    And build-compares-capture-with-picture: the last "design_comparison" event has the committed tree
    And build-compares-capture-with-picture: the last "design_comparison" event has the pair "a.png" and "a.png" of round 2

  Scenario: An edit in the comparison round is verified and compared again
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     | second         | picture a.png, capture a.png |
      | 3     |                | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: round 3 names another kept capture "a.png" than round 2
    And build-compares-capture-with-picture: the Build lands after 3 rounds, 2 verification passes and 1 review
    And build-compares-capture-with-picture: the run log has 2 "design_comparison" events
    And build-compares-capture-with-picture: the last "design_comparison" event has the committed tree

  Scenario: A picture that stays closed stops the Build
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens         |
      | 1     | first          |               |
      | 2     |                | capture a.png |
      | 3     |                | capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build stops after 3 rounds as "candidate/design_comparison_missing" and names the pair "a.png" and "a.png"
    And build-compares-capture-with-picture: the comparison is asked for in exactly the rounds "2, 3"
    And build-compares-capture-with-picture: app.txt holds "first"
    And build-compares-capture-with-picture: the run log has 0 "design_comparison" events

  Scenario: Files opened in an earlier round do not count
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          | picture a.png, capture a.png |
      | 2     |                | picture a.png                |
      | 3     |                | capture a.png                |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build stops after 3 rounds as "candidate/design_comparison_missing" and names the pair "a.png" and "a.png"
    And build-compares-capture-with-picture: the run log has 0 "design_comparison" events

  Scenario: A failed, denied or unanswered Read does not count
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                                                           |
      | 1     | first          |                                                                 |
      | 2     |                | picture a.png, failed: capture a.png                            |
      | 3     |                | picture a.png, denied: capture a.png, unanswered: capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build stops after 3 rounds as "candidate/design_comparison_missing" and names the pair "a.png" and "a.png"
    And build-compares-capture-with-picture: the run log has 0 "design_comparison" events

  Scenario: Relative paths and symbolic links count as the file they lead to
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                                                          |
      | 1     | first          |                                                                |
      | 2     |                | picture a.png by relative path, capture a.png by symbolic link |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build lands after 2 rounds, 1 verification pass and 1 review
    And build-compares-capture-with-picture: the run log has 1 "design_comparison" event

  Scenario: Every pair with a kept capture must be opened in one round
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png, b.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file         | capture |
      | a.png        | a.png   |
      | settings.png | b.png   |
      | profile.png  | c.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                                                             |
      | 1     | first          |                                                                   |
      | 2     |                | picture a.png, capture a.png                                      |
      | 3     |                | picture a.png, capture a.png, picture settings.png, capture b.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the comparison is asked for in exactly the rounds "2, 3"
    And build-compares-capture-with-picture: the feedback of round 2 names neither "profile.png" nor "c.png"
    And build-compares-capture-with-picture: the Build lands after 3 rounds, 1 verification pass and 1 review
    And build-compares-capture-with-picture: the run log has 1 "design_comparison" event
    And build-compares-capture-with-picture: the last "design_comparison" event has the pair "settings.png" and "b.png" of round 3

  Scenario: At most three green trees are sent back
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the executor has no round limit
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     | second         | picture a.png, capture a.png |
      | 3     | third          | picture a.png, capture a.png |
      | 4     | fourth         | picture a.png, capture a.png |
      | 5     | fifth          | picture a.png, capture a.png |
      | 6     | sixth          | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the comparison is asked for in exactly the rounds "2, 3, 4"
    And build-compares-capture-with-picture: the Build lands after 4 rounds, 4 verification passes and 1 review
    And build-compares-capture-with-picture: the run log has 1 "design_comparison_limit" event
    And build-compares-capture-with-picture: the last "design_comparison_limit" event has the committed tree

  Scenario: Only a builder that declares images gets a comparison round
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     |                | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build lands after 2 rounds, 1 verification pass and 1 review
    When build-compares-capture-with-picture: Build runs again with a builder that does not declare images
    Then build-compares-capture-with-picture: the Build lands after 1 round, 1 verification pass and 1 review
    And build-compares-capture-with-picture: the run log has 0 "design_comparison" events

  Scenario: A pass after a drifted review gets no comparison round
    Given build-compares-capture-with-picture: the acceptance run leaves the captures "a.png"
    And build-compares-capture-with-picture: the Intent has these design references:
      | file  | capture |
      | a.png | a.png   |
    And build-compares-capture-with-picture: the first review leaves app.txt changed
    And build-compares-capture-with-picture: the builder works in these rounds:
      | round | writes app.txt | opens                        |
      | 1     | first          |                              |
      | 2     |                | picture a.png, capture a.png |
    When build-compares-capture-with-picture: Build runs
    Then build-compares-capture-with-picture: the Build lands after 2 rounds, 2 verification passes and 2 reviews
