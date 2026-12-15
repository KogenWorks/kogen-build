Feature: Build releases only expressly retired historical files
  This feature reproduces the quoted module declaration conflict of simplify-kogen-doctor (30df25e5)
  and the pinned acceptance and drivers of simplify-kogen-canon (35877ffe and cefbb243) in local Git projects.
  Deleted paths specify sets, not summary order.

  Scenario: Retire the old Intent without disabling current verification
    Then build-deletes-intents-named-retired: Build lands and reports exactly the retired files with current acceptance passing
      | approved | deleted |
      | This change retires Intent other. | .kogen/intents/other/acceptance.feature .kogen/intents/other/intent.md features/steps/other__driver/main.go features/steps/other__steps.js |
      | This change retires the acceptance scenarios of Intent other. | .kogen/intents/other/acceptance.feature |
      | This change retires features/steps/other__steps.js. | features/steps/other__steps.js |
      | This change retires features/steps/other__driver/main.go. | features/steps/other__driver/main.go |

  Scenario: Refuse unrelated deletions and even named edits
    Then build-deletes-intents-named-retired: Build stops with history_changed naming the owner and path and explaining retirement in the request without committing
      | approved | action | path |
      | Keep current checks. | delete | features/steps/other__steps.js |
      | This change does not retire Intent other. | delete | .kogen/intents/other/intent.md |
      | This change retires Intent other. | edit | .kogen/intents/other/acceptance.feature |
      | This change retires Intent other. | delete | .kogen/intents/other-more/intent.md |
      | This change retires features/steps/other__steps.js. | delete | features/steps/other__driver/main.go |
      | This change retires the acceptance scenarios of Intent other. | delete | features/steps/other__steps.js |
