Feature: Refuse edits to earlier Intent files

  This feature verifies that tracked earlier Intent files cannot be exempted
  from immutability through AllowedProtected.

  Scenario: refuseHistoricalWrite refuses a tracked earlier Intent path even when AllowedProtected lists it
    When build-refuse-intent-history-edits: I check refuseHistoricalWrite with AllowedProtected containing an earlier Intent file
    Then build-refuse-intent-history-edits: the check passes

  Scenario: historicalChanges refuses a modified tracked earlier Intent path even when AllowedProtected lists it
    When build-refuse-intent-history-edits: I check historicalChanges with AllowedProtected containing an earlier Intent file
    Then build-refuse-intent-history-edits: the check passes

  Scenario: allowsEdit refuses earlier Intent paths and still allows non-intent protected files
    When build-refuse-intent-history-edits: I check allowsEdit for an earlier Intent file and a non-intent protected file
    Then build-refuse-intent-history-edits: the check passes
