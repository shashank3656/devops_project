# Shared parts and menu

## Shared parts

New and rebuilt pages use the parts in `shared-ui/parts.tsx`. Import them from `@infragate/ui`. They write the class names the portal already styles, in light and dark, from the values in `shared-ui/tokens.css`. Open `/ui-parts` to see every state.

| Part | Use it for | States |
| --- | --- | --- |
| `Button`, `ButtonLink` | An action, or a link that looks like one | `look`, `small`, `disabled`, `busy` |
| `Card` | One block of a page | `loading`, `error` |
| `PageHead` | The title, one line of help and the main actions | |
| `Field` | A label with its control | `required`, `hint`, `error`, `look="check"` |
| `Tabs`, `TabLinks` | Tabs inside a page, or to other pages | Arrow keys, Home and End; `disabled` |
| `Dialog` | A question over the page | `busy`, `error`; focus stays inside and Escape closes it |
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

The Approvals and incident pages use only these parts, and a test keeps it so.

## Colours and font sizes

`npm run test:unit` fails when a change adds a hex colour or font size outside `tokens.css`, or uses an old one more often. Use a `--ig-*` value. After removing old styles, keep the lower numbers with:

```bash
node scripts/style-values.mjs --lower
```

## The menu grouped by work

`devops-frontend/lib/workMenu.ts` holds the regrouped menu: 18 entries for someone with full access, with related pages as tabs. Page addresses and access rules do not change. Entries a person may not open, and empty groups, are left out.

Today's menu is still the default. Each person can try the new one under **Settings**, **Use the menu grouped by work**, and turn it off again. To make it the default for everyone, set `DEFAULT_MENU` to `'work'` in `devops-frontend/lib/menuChoice.ts`.

`tests/work-menu.test.mjs` compares the menu with the list of pages, so a new page without a place in the menu fails the build.
