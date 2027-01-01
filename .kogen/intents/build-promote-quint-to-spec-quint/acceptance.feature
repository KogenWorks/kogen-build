Feature: Promote Quint models into spec/quint/
  This feature verifies that kogen-build promotes Quint models directly into spec/quint/, discovers and verifies spec/quint/*.qnt in maintainedModels(), reads the living spec/quint/*.qnt model in brief(), and creates no .kogen/models/ files.

  Scenario: Stateful build updates an existing living model in place
    Given build-promote-quint-to-spec-quint: a repository with living model "spec/quint/billing.qnt" and approved Intent "update-billing" declaring module "billing"
    When build-promote-quint-to-spec-quint: promoteModel runs for "update-billing"
    Then build-promote-quint-to-spec-quint: "spec/quint/billing.qnt" contains the approved model bytes and no ".kogen/models/" or "spec/quint/model.json" exists

  Scenario: Stateful build promotes a new model into spec/quint/ without creating .kogen/models/
    Given build-promote-quint-to-spec-quint: a repository with no "spec/quint/" directory and approved Intent "new-model" declaring module "new_model"
    When build-promote-quint-to-spec-quint: promoteModel runs for "new-model"
    Then build-promote-quint-to-spec-quint: exactly one ".qnt" file exists under "spec/quint/" with the approved model bytes and no ".kogen/models/" or "model.json" exists

  Scenario: maintainedModels discovers and verifies spec/quint/*.qnt
    Given build-promote-quint-to-spec-quint: a repository with living models "spec/quint/alpha.qnt" and "spec/quint/beta.qnt", a non-qnt file "spec/quint/README.md", and a legacy ".kogen/models/old/model.json"
    When build-promote-quint-to-spec-quint: maintainedModels runs on the repository
    Then build-promote-quint-to-spec-quint: it returns only "spec/quint/alpha.qnt" and "spec/quint/beta.qnt" and refuses a non-regular "spec/quint/bad.qnt" directory

  Scenario: builder brief reads the living spec/quint/*.qnt model
    Given build-promote-quint-to-spec-quint: a repository with living model "spec/quint/billing.qnt" and draft model ".kogen/intents/update-billing/model.qnt"
    When build-promote-quint-to-spec-quint: brief runs for "update-billing"
    Then build-promote-quint-to-spec-quint: the brief contains the living model content and not the draft model content
