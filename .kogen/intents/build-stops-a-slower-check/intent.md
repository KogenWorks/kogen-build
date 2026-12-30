# Stop a Build that makes a check clearly slower

Slug: build-stops-a-slower-check
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop a Build that makes a check clearly slower

Slug: build-stops-a-slower-check

### Problem

A Build lands a change that makes the project's own check much slower, and nobody is told. In one project the full check went from 23 seconds to 54 seconds on the same machine within five days, one landed change after another. One change added a test that runs alone for 30 seconds after the others have finished. Another made the cleanup after the tests wait, one folder after another, for 9 to 13 seconds. Every change passed, because a Build only asks whether a check passes. It has the declared checks' results from before and after its change, run or reused from an earlier run, but never compares how long they take.

### Need

Every Build, for every project, compares how long each declared check takes before and after its change, and does not land a clear slowdown.

**Clearly slower.** The check on the finished change takes more than 10 percent and more than 3 seconds longer than on the unchanged project.

**Fair on a busy machine.** The times a Build already has only decide whether to look closer: they may have run beside other checks and never stop anything. When the finished change looks clearly slower, or a side has only a reused result with no measured time, the check is timed properly: two runs of each side, alternating, on the same machine, each run alone with no other check of this Build beside it. It counts as slower only when the faster of the finished change's two runs is clearly slower than the faster of the unchanged project's two runs. Otherwise the Build goes on as if nothing happened. When both sides have a time and nothing looks slower, no extra run happens. "Unchanged project" means the project the change is about to land on: if that moved during the Build, the new one. A run that fails during the comparison is handled as a failing check is today and never counts as a time.

**Repair, then stop.** A counted slowdown is handed back to the agent once as a failing result, with the check's name, the times of all runs of both sides and the machine's load, and the advice to let new slow tests run beside the others and to remove new waiting. This one repair does not use up the Build's ordinary repair rounds. The agent may not remove, skip or weaken a test to get faster. After the repair the same comparison is made again. If the check is still clearly slower, the Build stops without landing and shows the same numbers. Resuming it compares again and stops again while the check is still clearly slower; it gives no second slowdown repair.

**A person can allow it.** The approved Intent may hold, on a line of its own, `May add N seconds to check NAME.` with a whole number and the declared name of one check; one line per check. The person sees it when approving. For that check the change may then be N seconds slower than the margin allows; the numbers are recorded. Only the approved Intent counts, so nothing the Build writes can add or raise it.

**What is recorded.** The Build's result names each compared check, the times used, and whether it passed, was allowed, was repaired or stopped the Build.

**What stays.** Checks that were already failing before the change are not compared. New tests that add little time land as today. A small slowdown below the margin is not stopped here.

### Acceptance

1. A change that adds 8 seconds of waiting to a 20 second check is handed back once with the times of both sides; if the repair removes the waiting, it lands.
2. The same change without a repair stops the Build, lands nothing and shows the times.
3. A change that adds a test running beside the others, adding under 3 seconds, lands with no extra check run.
4. A change whose first finished run is slow only because the machine was busy, and whose later runs are normal, lands.
5. A check of 40 seconds that becomes 43 seconds is not stopped.
6. An approved request that allows 10 more seconds lets an 8 second slowdown land and records it; the same allowance does not let 20 more seconds land.
7. A project whose stored result is reused for the unchanged side still gets a measured time before any change is judged slower.
8. All existing checks pass in every repository this changes; the behavior is part of the Build and reaches the released Kogen.
