# Trying the new look with five people

Five people do the same four tasks in today's look and in the new look. Write down the time and the mistakes. The owner then decides whether the new look becomes the default. (Linear: SHA-97)

## Who

Five people who use the portal at work: at least one who approves requests, one who is on call, and one who mostly raises requests. Nobody who built the new look.

## Before each session

- Use an environment with test records. Prepare one open incident, one pending approval and one service with an SLO for each person, twice, so both looks start the same.
- Switch the look at **Profile > New look**.
- People 1, 3 and 5 start with today's look. People 2 and 4 start with the new look. This way, learning the tasks does not favour one look.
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
| 1 | Today | Today | | | | | |
| 1 | Today | New | | | | | |
| 2 | New | Today | | | | | |
| 2 | New | New | | | | | |
| 3 | Today | Today | | | | | |
| 3 | Today | New | | | | | |
| 4 | New | Today | | | | | |
| 4 | New | New | | | | | |
| 5 | Today | Today | | | | | |
| 5 | Today | New | | | | | |

## Deciding

The new look is ready to be the default when:

- everybody finishes the four tasks in it
- it has no more mistakes in total than today's look
- the middle time of each task is not longer than in today's look
- nothing that stopped a person is still open

Five people show clear problems. They do not prove a small difference in time.

## Making it the default

1. The owner approves it.
2. Change `DEFAULT_LOOK` in `devops-frontend/lib/lookChoice.ts` and the same word in `devops-frontend/public/theme-boot.js`. A test checks that they match.
3. A person who already chose a look keeps it. Today's look stays on the Profile page for one release.
4. After that release, remove today's look and the switch.
