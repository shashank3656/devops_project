import { useEffect, useState } from 'react';

export interface ColumnChooserOption {
  id: string;
  label: string;
}

export default function ColumnChooser({
  storageKey,
  options,
  hidden,
  onChange,
  label = 'Columns',
}: {
  storageKey: string;
  options: ColumnChooserOption[];
  hidden?: string[];
  onChange?: (hidden: string[]) => void;
  label?: string;
}) {
  const [hiddenColumns, setHiddenColumns] = useState<string[]>(hidden || []);

  useEffect(() => {
    if (hidden) {
      setHiddenColumns(hidden);
      return;
    }
    try {
      const stored = window.localStorage.getItem(storageKey);
      if (stored) setHiddenColumns(stored.split(',').map((id) => id.trim()).filter(Boolean));
    } catch {
      /* ignore */
    }
  }, [hidden, storageKey]);

  const toggle = (id: string) => {
    setHiddenColumns((current) => {
      const next = current.includes(id) ? current.filter((item) => item !== id) : [...current, id];
      try {
        window.localStorage.setItem(storageKey, next.join(','));
      } catch {
        /* ignore */
      }
      onChange?.(next);
      return next;
    });
  };

  return (
    <fieldset className="ig-column-chooser">
      <legend className="ig-sr-only">{label}</legend>
      {options.map((option) => (
        <label key={option.id} className="ig-column-chooser__option">
          <input
            type="checkbox"
            checked={!hiddenColumns.includes(option.id)}
            onChange={() => toggle(option.id)}
          />
          <span>{option.label}</span>
        </label>
      ))}
    </fieldset>
  );
}
