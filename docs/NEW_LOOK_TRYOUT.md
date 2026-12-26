# Trying the new look with five people

> This try-out was not held. The owner made the new look the default on 25 December 2026, and the old look was removed after one release. The tasks below still help to test the portal with people, without the comparison.

Five people do the same four tasks in the old look and in the new look. Write down the time and the mistakes. The owner made the new look the default on 25 December 2026, before the try-out. The results now decide what to fix, and when to remove the old look. (Linear: SHA-97)

## Who

Five people who use the portal at work: at least one who approves requests, one who is on call, and one who mostly raises requests. Nobody who built the new look.

## Before each session

- Use an environment with test records. Prepare one open incident, one pending approval and one service with an SLO for each person, twice, so both looks start the same.
- Switch the look at **Settings > Use the new look**.
- People 1, 3 and 5 start with the old look. People 2 and 4 start with the new look. This way, learning the tasks does not favour one look.
- Say: "I am testing the portal, not you. Please say what you are looking for." Do not help for the first two minutes.

## The four tasks

| Task | Read this aloud | It is done when |
|---|---|---|
| 1. Find what needs you | "You just started work. What needs you first, and why?" | They name the first item and its reason |
| 2. Handle an incident | "The checkout service is slow. Take the incident and say what is known so far." | The incident has their name and they state the facts |
| 3. Decide a request | "A request is waiting for you. Check what it changes, then approve it." | The right request is approved |
| 4. Find a service | "Find who owns checkout in production and whether it meets its target." | They name the owner and the SLO state |

Start the clock after reading the task. Stop at "done", or at five minutes.

A mistake is a wrong page opened, a wrong button pressed, or help asked for.

## Results

| Person | Look used first | Look | Task 1 (time / mistakes) | Task 2 | Task 3 | Task 4 | What they said |
|---|---|---|---|---|---|---|---|
| 1 | Old | Old | | | | | |
| 1 | Old | New | | | | | |
| 2 | New | Old | | | | | |
| 2 | New | New | | | | | |
| 3 | Old | Old | | | | | |
| 3 | Old | New | | | | | |
| 4 | New | Old | | | | | |
| 4 | New | New | | | | | |
| 5 | Old | Old | | | | | |
| 5 | Old | New | | | | | |

## Deciding

The old look can be removed when:

- everybody finishes the four tasks in the new look
- it has no more mistakes in total than the old look
- the middle time of each task is not longer than in the old look
- nothing that stopped a person is still open

Five people show clear problems. They do not prove a small difference in time.

The old look and the switch are gone.
