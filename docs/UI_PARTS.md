# Shared parts, look and menu

## Shared parts

New and rebuilt pages use the parts in `shared-ui/parts.tsx`. Import them from `@infragate/ui`. They write the class names the portal already styles, in light and dark, from the values in `shared-ui/tokens.css`. Open `/ui-parts` to see every state.

| Part | Use it for | States |
| --- | --- | --- |
| `Button`, `ButtonLink` | An action, or a link that looks like one | `look`, `small`, `disabled`, `busy` |
| `Status` | The state of a record. Each level has its own shape, so it can be read without colour | `critical`, `warning`, `healthy`, `info`, `unknown` |
| `FilterBar` | The filters above a list | See below |
| `Card` | One block of a page | `loading`, `error` |
| `PageHead` | The title, one line of help and the main actions | |
| `Field` | A label with its control | `required`, `hint`, `error`, `look="check"` |
| `MoreDetails` | Fields few people need, closed at first. A field the form cannot be sent without stays outside | `note` says what is inside, `filled` opens it |
| `Stepper`, `StepFooter` | The step bar and the end of every step in a form with several steps, inside one `portal-surface onboard-wizard` card | `onSelect`, `finished`, `onBack` |
| `Tabs`, `TabLinks` | Tabs inside a page, or to other pages | Arrow keys, Home and End; `disabled` |
| `Dialog` | A question over the page | `busy`, `error`; focus stays inside and Escape closes it |
| `Counts` | The few totals a page starts with, in one strip. `act: true` marks the ones that ask for work | `label`, `items` |
| `RankBars` | How a total is split, one line for each part with a bar | `items`, `empty` |
| `EmptyState` | A list with nothing in it: what will be here, and what to do first | `steps`, `blockedHint` |
| `EvidenceCard` | One kind of evidence with its state | `loading`, `error` |

`DataTable`, `StatusBadge`, `RecordActionHeader` and `LoadState` are used as before.

```tsx
<Card aria-labelledby="owner">
  <h2 className="portal-surface__title" id="owner">Owner</h2>
  <Field label="Team" required error={error}>
    <select className="input" value={team} onChange={change}>{teams}</select>
  </Field>
  <Button look="primary" busy={saving} onClick={save}>Save</Button>
</Card>
```

### Which button

| Look | Use it for |
| --- | --- |
| `primary` | The one thing most people came to do. One on a page |
| `secondary` | Everything else a person may do here |
| `ghost` | A small extra, such as Refresh or Cancel |
| `danger` | The last step of something that cannot be undone, inside a `Dialog` |

### Filter bar

Every list uses `FilterBar` for its filters (SHA-91, SHA-93). Give it the search words, a `FilterField` for each filter and a way to clear them. It shows the filters in use, the count, **Add filter**, and one sheet on a phone. When nothing is found, show `NothingFound` with the same fields: it says which filter to remove.

- The page keeps the filters in its address, under the same names as before, so old links and saved views still work.
- `old` holds today's filters. They show while the new look is off, and go away with it (SHA-97).
- A form is not a filter. Use `Field`.
- `tests/filter-bars.test.mjs` fails when a page brings in the old filter styles without a `FilterBar`.

[FILTERS.md](FILTERS.md) lists the filters of each page.

The Approvals and incident pages use only these parts, and a test keeps it so.

## Colours and font sizes

`npm run test:unit` fails when a change adds a hex colour or font size outside `tokens.css`, or uses an old one more often. Use a `--ig-*` value. `node scripts/unused-styles.mjs` lists styles that no page uses, and `--remove` deletes them. A test fails when there are any. `npm run check:pages` opens every page in the new look and reports accessibility problems, script errors and sideways scrolling on a phone. The try-out before the new look becomes the default is in [NEW_LOOK_TRYOUT.md](NEW_LOOK_TRYOUT.md). After removing old styles, keep the lower numbers with:

```bash
node scripts/style-values.mjs --lower
```

## The new look

The new colours, fonts and spacing (SHA-88) are at the end of `shared-ui/tokens.css`. They apply only when `<html>` has `data-look="new"`. Everybody gets them by default. Each person can go back to the old look under **Settings**, **Use the new look**. The choice stays in that browser.

- Red, orange, green and blue mean status only. Use `--ig-accent` for actions.
- Text is Geist and record numbers are Geist Mono. Both are in `shared-ui/fonts` with their licence, and are not downloaded by people who chose the old look.
- `tests/new-look.test.mjs` checks that every text colour can be read on every background.
- In `theme.css`, use a `--ig-*` value and not a fixed colour, so a page follows both looks.

The default is `DEFAULT_LOOK` in `devops-frontend/lib/lookChoice.ts`. The same choice is in `devops-frontend/public/theme-boot.js` and `shared-ui/useNewLook.ts`. A test checks that all three match. To undo it, change all three.

## The menu grouped by work

`devops-frontend/lib/workMenu.ts` holds the regrouped menu: 18 entries for someone with full access, with related pages as tabs. Page addresses and access rules do not change. Entries a person may not open, and empty groups, are left out.

Today's menu is still the default. Each person can try the new one under **Settings**, **Use the menu grouped by work**, and turn it off again. To make it the default for everyone, set `DEFAULT_MENU` to `'work'` in `devops-frontend/lib/menuChoice.ts`.

`tests/work-menu.test.mjs` compares the menu with the list of pages, so a new page without a place in the menu fails the build.
