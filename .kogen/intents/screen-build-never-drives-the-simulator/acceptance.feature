Feature: A screen Build looks at the screen through scripts/screen only
  This feature runs the real Build over a made-up project with a stand-in builder, review and
  acceptance command. No model and no simulator runs.

  Scenario: A screen Build opens with the screen block and no acceptance command
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: the opening message holds this block:
      """
      # Looking at the screen
      The lines below build the app, show the screen and write the capture and a side-by-side with the approved picture. That is the only way you run the app: run no acceptance scenario, no UI test, no simulator command and no full test suite yourself. The acceptance, the checks and the review run after you finish, and their failures come back to you.
      """
    And screen-build-never-drives-the-simulator: the block is followed by one script line for each of "taskDetail"
    And screen-build-never-drives-the-simulator: no line of the opening message starts with "acceptance:"

  Scenario: Each design reference has its own script line
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png, settings.png"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: the opening message holds this block:
      """
      # Looking at the screen
      The lines below build the app, show the screen and write the capture and a side-by-side with the approved picture. That is the only way you run the app: run no acceptance scenario, no UI test, no simulator command and no full test suite yourself. The acceptance, the checks and the review run after you finish, and their failures come back to you.
      """
    And screen-build-never-drives-the-simulator: the block is followed by one script line for each of "taskDetail, settings"

  Scenario: A screen Build needs both the design reference and the executable script
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: no line of the opening message starts with "acceptance:"
    When screen-build-never-drives-the-simulator: Build runs again with "scripts/screen" not executable
    Then screen-build-never-drives-the-simulator: the opening message has the acceptance command line and no screen block
    And screen-build-never-drives-the-simulator: the acceptance never ran on the start commit
    And screen-build-never-drives-the-simulator: Build commits "app.txt"
    When screen-build-never-drives-the-simulator: Build runs again with no design reference
    Then screen-build-never-drives-the-simulator: the opening message has the acceptance command line and no screen block
    And screen-build-never-drives-the-simulator: the acceptance never ran on the start commit
    And screen-build-never-drives-the-simulator: Build commits "app.txt"

  Scenario: A screen Build stops when the builder edits an existing file under features/
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names only the feature
    And screen-build-never-drives-the-simulator: the builder writes the file "features/support/world.js"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build ends without a commit and names "features/support/world.js"

  Scenario: A screen Build stops when the builder edits scripts/screen
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names only the feature
    And screen-build-never-drives-the-simulator: the builder writes the file "scripts/screen"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build ends without a commit and names "scripts/screen"

  Scenario: A screen Build stops when a review repair edits an existing file under features/
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names only the feature
    And screen-build-never-drives-the-simulator: the review writes the file "features/support/world.js"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build ends without a commit and names "features/support/world.js"

  Scenario: A screen Build accepts a new file under features/
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names only the feature
    And screen-build-never-drives-the-simulator: the builder writes the file "features/steps/added_steps.js"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: no line of the opening message starts with "acceptance:"
    And screen-build-never-drives-the-simulator: Build commits "features/steps/added_steps.js"

  Scenario: A screen Build whose Acceptance list names a step file accepts an edit under features/
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names the feature and a step file
    And screen-build-never-drives-the-simulator: the builder writes the file "features/support/world.js"
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: no line of the opening message starts with "acceptance:"
    And screen-build-never-drives-the-simulator: Build commits "features/support/world.js"

  Scenario: A screen Build stops when every scenario already passes on the start commit
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names the feature and a step file
    And screen-build-never-drives-the-simulator: the approval records no scenario result
    And screen-build-never-drives-the-simulator: on the start commit the acceptance command passes every scenario
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build stops without a commit as "acceptance_passes_on_base" and names the scenarios "First, Second"
    And screen-build-never-drives-the-simulator: the acceptance ran once on the start commit, with the Intent's files and none of the builder's

  Scenario: A screen Build commits when a scenario fails on the start commit
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names the feature and a step file
    And screen-build-never-drives-the-simulator: the approval records no scenario result
    And screen-build-never-drives-the-simulator: on the start commit the acceptance command fails the scenario "Second"
    And screen-build-never-drives-the-simulator: the builder fails every scenario in its first round and passes them in its second
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build commits "app.txt"
    And screen-build-never-drives-the-simulator: the acceptance ran once on the start commit, with the Intent's files and none of the builder's
    And screen-build-never-drives-the-simulator: the run on the start commit came after the run of the first green pass
    And screen-build-never-drives-the-simulator: an event between the first green pass and the commit records the run on the start commit
    And screen-build-never-drives-the-simulator: that event names the scenario "Second"

  Scenario: A screen Build commits when the acceptance does not run on the start commit
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names the feature and a step file
    And screen-build-never-drives-the-simulator: the approval records no scenario result
    And screen-build-never-drives-the-simulator: on the start commit the acceptance command does not run
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: Build commits "app.txt"
    And screen-build-never-drives-the-simulator: the acceptance ran once on the start commit, with the Intent's files and none of the builder's
    And screen-build-never-drives-the-simulator: an event between the first green pass and the commit records the run on the start commit

  Scenario: An approval that records scenario results needs no run on the start commit
    Given screen-build-never-drives-the-simulator: a made-up project whose start commit holds an executable "scripts/screen"
    And screen-build-never-drives-the-simulator: the Intent has the design references "taskDetail.png"
    And screen-build-never-drives-the-simulator: the Acceptance list names the feature and a step file
    And screen-build-never-drives-the-simulator: the approval records a failed result for every scenario
    And screen-build-never-drives-the-simulator: on the start commit the acceptance command passes every scenario
    When screen-build-never-drives-the-simulator: Build runs
    Then screen-build-never-drives-the-simulator: no line of the opening message starts with "acceptance:"
    And screen-build-never-drives-the-simulator: Build commits "app.txt"
    And screen-build-never-drives-the-simulator: the acceptance never ran on the start commit
