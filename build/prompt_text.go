package build

// The fixed passages of the builder's opening message (chapter 04).
const (
	protectedIntro = `These files are the approved acceptance baseline. Approval freezes these bytes; it is not an exception or authorization to change them. write_file refuses them, and if any of them changes the Build stops at once without a commit:`

	manifestNotice = `Dependency manifests and lockfiles that are not in this baseline remain editable inputs for approved implementation changes. Their editable portions do not authorize weakening, removing or bypassing a configured check or changing actual verification configuration. Preserve all configured checks, their commands and the behavior they verify. Protection is whole-file: if a combined check-definition manifest is listed above, it cannot be edited for dependencies either.`

	silencingNotice = `When a check reports a finding, repair the code. Never add a comment or annotation that silences a check, and never change a lint configuration to get a pass; Kogen refuses both unless the approved Intent permits that exact rule and file.`

	commentsNotice = `Write no code comments in source or tests: no inline comments, no doc comments (also not above unexported or private names, package clauses or tests) and no TODOs, unless the approved Intent asks for one. Put what a comment would say into names. Keep existing comments, updating one only where your change makes it false. Kogen refuses a candidate that adds comment lines.`

	sharedSupportNotice = `Shared test support is not edited unless the Intent names it: the files every test loads (the suite's entry or bootstrap file, shared helper and support modules, the test-environment configuration and dependency manifests) stay as they are, because an edit that makes your own tests pass can break other tests or the collection of results. When your tests need different behaviour from a shared helper, add a helper beside your own new test files (a new file, a local override, or inline code in the test) and leave the shared file byte-identical.`

	historicalFilesNotice = `Files in another Intent's folder under .kogen/intents are never edited or deleted. Step files and drivers in features/steps named after another Intent are never edited or deleted. A new step file needs its own world key rather than a shared fixture key. The Intent's own folder under .kogen/intents and newly added files remain editable.`

	changeRule = `Change the current implementation and its owning tests in place; add the tests the Intent's Tests section names and remove code the change retires. Run the acceptance scenarios and the affected tests before you finish; Kogen runs every configured check after you.`
)

// finishReminder ends the feedback of a red whole-Intent pass that goes back to the builder.
const finishReminder = `Reminder: finish means the whole approved Intent is implemented and every behavior it requires works through the real entry points that a user or an acceptance scenario reaches; helper-only or partially wired work will be red again. Behaviour, output, diagnostics and error paths that the base commit already produces and the Intent does not name as changing must still be produced: compare each rewritten path with the base version before you call finish again.`
