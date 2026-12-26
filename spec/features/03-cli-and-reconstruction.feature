Feature: Standalone CLI and Problem20 reconstruction

  @CLI-1
  Scenario: Standalone CLI refuses invalid modes, missing or cross-mode flags, relative archive, bad stop-after, and malformed binding with exit 2 JSON
    Given the compiled kogen-build binary
    When invoked with missing mode, unknown mode, missing required flags, cross-mode flags, relative archive, invalid stop-after, and malformed binding JSON
    Then every invocation exits 2 and emits one JSON envelope with usage/invalid_arguments

  @CLI-2
  Scenario: Standalone prepare-continuation reports eligible and held plans without writing Git objects
    Given the compiled kogen-build binary and a stopped native Build checkpoint
    When prepare-continuation runs on the intact checkout and then after drifting the candidate
    Then intact preparation exits 0 with continuation plan and zero new Git objects, and drifted preparation exits 1 with held_reason and zero new Git objects

  @CLI-3
  Scenario: Standalone build emits JSON envelopes for both unapproved refusal and end-to-end landing
    Given the compiled kogen-build binary and a loopback provider
    When standalone build runs on an unapproved Intent and then on an approved Intent
    Then unapproved build exits 5 with intent/not_approved JSON, and approved build exits 0 with branch, tree, checks, and null error

  @CLI-4
  Scenario: Problem20 reconstruct holds on invalid identity, effects, live owners, unrevoked custody, mismatched request or HEAD, bad receipt hash, or truthy claims
    Given the compiled kogen-build binary and a Problem20 reconstruction checkout
    When reconstruct runs with each invalid evidence condition and reconstruction runs on an unrecorded item
    Then every invalid reconstruct exits 1 with state held, non-null error, and writes no archive or record, and unrecorded readback exits 1 with state absent

  @CLI-5
  Scenario: Problem20 reconstruct persists preserved, fenced, and created phases, replays idempotently, and holds duplicate differing evidence
    Given the compiled kogen-build binary and a valid Problem20 reconstruction fixture
    When reconstruct runs with --stop-after preserved, then --stop-after fenced, then to completion, then replays identical evidence, then runs with modified evidence
    Then stopped phases exit 1 as interrupted, completion exits 0 as created with archive, unique generation, one attempt and wake, pending gates, and not_observed outcomes
    And identical replay exits 0 with the exact same attempt and wake, while differing evidence exits 1 as held without altering the durable record

  @CLI-6
  Scenario: Problem20 readback reports created state read-only and interrupted resume refuses a tampered archive
    Given the compiled kogen-build binary with a created reconstruction and an interrupted reconstruction whose archive is tampered
    When reconstruction reads the created item and reconstruct resumes the tampered interrupted item
    Then readback exits 0 with the created report without modifying checkout files or reconstruction records, and tampered resume exits 1 as held without overwriting the archive
