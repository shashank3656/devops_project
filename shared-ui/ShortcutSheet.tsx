export interface ShortcutRow {
  keys: string;
  description: string;
}

const DEFAULT_ROWS: ShortcutRow[] = [
  { keys: '⌘/Ctrl K', description: 'Open command palette' },
  { keys: '?', description: 'Show this shortcut sheet' },
  { keys: 'Esc', description: 'Close dialogs and drawers' },
  { keys: 'J / K', description: 'Move down / up in focused tables' },
  { keys: 'Enter / O', description: 'Open the focused table row' },
  { keys: 'X / Space', description: 'Select the focused table row' },
  { keys: 'G then D', description: 'Go to Overview' },
  { keys: 'G then T', description: 'Go to tickets (managers)' },
  { keys: 'G then A', description: 'Go to approvals (managers)' },
];

export default function ShortcutSheet({
  open,
  onClose,
  rows = DEFAULT_ROWS,
}: {
  open: boolean;
  onClose: () => void;
  rows?: ShortcutRow[];
}) {
  if (!open) return null;
  return (
    <div className="ig-shortcut-sheet" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts" onClick={onClose}>
      <div className="ig-shortcut-sheet__panel" onClick={(event) => event.stopPropagation()}>
        <header className="ig-shortcut-sheet__head">
          <h2>Keyboard shortcuts</h2>
          <button type="button" className="btn btn-secondary btn-sm" onClick={onClose} aria-label="Close shortcuts">
            Close
          </button>
        </header>
        <ul className="ig-shortcut-sheet__list">
          {rows.map((row) => (
            <li key={row.keys}>
              <kbd>{row.keys}</kbd>
              <span>{row.description}</span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
