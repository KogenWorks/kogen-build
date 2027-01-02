Feature: A change removes earlier Intent folders

  Scenario: The sentence lets a change delete 3 earlier Intent folders
    Given retiring-folders: an Intent that "has" the sentence that retires all earlier Intent folders
    When retiring-folders: the builder "deletes the 3 earlier Intent folders"
    Then retiring-folders: the change is committed without the earlier Intent folders
    And retiring-folders: the builder was told it may delete files in earlier Intent folders

  Scenario: The sentence does not let a change edit a file in an earlier Intent folder
    Given retiring-folders: an Intent that "has" the sentence that retires all earlier Intent folders
    When retiring-folders: the builder "edits 1 file in an earlier Intent folder"
    Then retiring-folders: the change ends with history_changed

  Scenario: The sentence does not release a step file of an earlier Intent
    Given retiring-folders: an Intent that "has" the sentence that retires all earlier Intent folders
    When retiring-folders: the builder "deletes 1 step file of an earlier Intent"
    Then retiring-folders: the change ends with history_changed

  Scenario: Without the sentence an earlier Intent folder stays protected
    Given retiring-folders: an Intent that "lacks" the sentence that retires all earlier Intent folders
    When retiring-folders: the builder "deletes 1 file in an earlier Intent folder"
    Then retiring-folders: the change ends with history_changed

  Scenario Outline: The sentence <written> permits nothing
    Given retiring-folders: an Intent that "<written>" the sentence that retires all earlier Intent folders
    When retiring-folders: the builder "deletes 1 file in an earlier Intent folder"
    Then retiring-folders: the change ends with history_changed

    Examples:
      | written   |
      | fences    |
      | backticks |

  Scenario: An old step file that no feature file uses refuses nothing after its folder is removed
    Given retiring-folders: a repository whose earlier Intent folders were removed
    When retiring-folders: the builder "ends the 1 feature file that used an old step file"
    Then retiring-folders: the change is committed

  Scenario: A step file named after a removed Intent stays protected
    Given retiring-folders: a repository whose earlier Intent folders were removed
    When retiring-folders: the builder "edits a step file named after a removed Intent"
    Then retiring-folders: the change ends with history_changed
