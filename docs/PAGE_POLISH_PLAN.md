# Page and form polish plan

Every page was opened in the new look, dark, 1440 px wide, with sample records, and measured for the same faults. External Status is left out: it keeps its approved design. Pages without sample records were seen only empty or in error.

## Rules every page follows

1. One main (violet) button per page. When a list is empty, the main button is in the empty message, not also in the header.
2. A list with nothing in it shows `EmptyState`, centred: what will be here, then what to do first. No row of zeros and no filters before the first record.
3. A form is one card. Sections have a title and a line, not a box inside a box.
4. The star is next to the field name. Help is under the field, in muted text.
5. Section titles are one size. Nothing is in capitals. Text never touches the control below it.
6. Colours come from `tokens.css`. Amber and red only mean something needs attention.

## Steps

| Step | What | Where | State |
| --- | --- | --- | --- |
| 1 | Top bar: one project and environment control, wider search, quiet icons | Every page | Done |
| 2 | Kubernetes: first-cluster guide, tabs, count tiles, calmer labels | `/k8s` | Done |
| 3 | Shared form styles: stars, sections, text boxes, tick boxes, button row | All forms | Done |
| 4 | Shared empty message style, title size, spacing, cost page colours | All pages | Done |
| 5 | Turn the plain empty messages into `EmptyState` with a first action | The pages that still use `empty-state`, `portal-empty` or `work-empty` | Done |
| 6 | One main button per page | See the note below | Done |
| 7 | Shorter forms: rare fields under "More details", less help text, name and purpose first | `/changes/new`, `/incidents/new`, `/requests/new`, `/services/new`, `/cloud-accounts/new`, `/k8s/onboard/new` | Done |
| 8 | Long multi-step forms use the same step bar and footer | `/projects/new`, `/connectivity/new`, `/k8s-failures/connect`, `/cleanup/runs/new` | Done |
| 9 | Record pages: fewer boxes, facts in one block | `/changes/[id]`, `/my-work`, `/pipelines`, `/reports-automation` | Done |

### How the main button is chosen (step 6)

- It is the one thing most people open the page to do. Other forms, buttons in every row and links to other tabs are plain buttons.
- A tab or a switch that is on is shaded, not violet.
- A dialog, a side panel and the bar for selected rows may have one of their own.
- `npm run check:pages` reports a page that shows more than one. `/ui-parts` shows several on purpose.

### How a form is kept short (step 7)

- First what it is or what is needed, then where, then who.
- `MoreDetails` holds the fields few people need. Its title line says what is inside. It opens by itself when one is filled in or not accepted.
- A field the form cannot be sent without is never in it.
- Setup steps are folded next to the fields they explain. A value the person cannot change is not drawn as a field.

### Forms with several steps (step 8)

- One card holds the step bar, the step and the footer. Cancel is in the page header.
- The footer has Back on the left, then "Step 2 of 4" and the buttons, the main one last. There is no Back on the first step, or after something was saved.
- A finished step in the bar can be opened again. Nothing entered is lost.
- Continue is never greyed out for a missing answer: pressing it says what is missing.

### Record pages (step 9)

- Facts are one block of names and values, not a box each. A list inside a card has lines, not boxes.
- A state, a count or a button is shown once. The next action is in the page header, the others under "Other actions".
- What the record is comes first, then what blocks it, then what was done.
- Something the person cannot change is a sentence, not a greyed field.

### On-call and list pages (step 10)

- On-call answers "who do I call now" first: one card for each team, then the calendar. A shift is one bar, not a box for each day. A day without a person is always shown.
- Totals use `Counts`, a split uses `RankBars`. Never a row of pills.
- A date in a list is short. The full date and timezone show on hover.
- A chip such as Stale is not shown on finished work.
- Links to related pages are links under the header, not a row of buttons.

### Vulnerabilities and Releases (step 11)

- A page about work opens on the work, sorted by what to do first. Vulnerabilities opens on what to patch: used in attacks, overdue, urgent, severe. The sort is `patchFirst` in `lib/securityVuln.ts`.
- Ten tabs became six. Views about one job share a tab, and every old address still opens its view.
- Releases shows what can move, what went out and what merged. No cards that only explain a stage.
- An approval is asked for in one `Dialog` with its reasons, not in browser prompts.
- A list that did not load says so and offers Try again. Its totals are Unknown, never zero.

## Check after each step

`npm run test:unit`, `npm run check:pages`, and pictures in light, dark and phone width.
