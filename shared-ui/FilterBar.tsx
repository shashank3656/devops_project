import { useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Button, Dialog } from './parts';
import { filterWords, isUsed, noFilter, plural, toggleValue, valuesOf, valueWords, type FilterField, type FilterOption } from './filterFields';
import { useNewLook } from './useNewLook';

type Search = { value: string; onChange: (value: string) => void; label?: string; placeholder?: string };
type Sort = { value: string; onChange: (value: string) => void; options: readonly FilterOption[] };

export type FilterBarProps = {
  /** One record, such as "incident". `nouns` is only for a plural that does not end in s. */
  noun: string;
  nouns?: string;
  /** How many records are shown now. Leave it out while loading or when it is not known. */
  count?: number | null;
  /** How many there are without filters. */
  total?: number | null;
  search?: Search;
  fields?: FilterField[];
  sort?: Sort;
  onClear?: () => void;
  /** What Enter does, such as opening the first service. */
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
  /** Controls of the list itself at the end of the line, such as Columns. */
  actions?: ReactNode;
  /** The filters of today's look. They go away with that look (SHA-97). */
  old: ReactNode;
};

/** One line of filters above a list (SHA-91): words, the filters in use, and a button to add one. */
export default function FilterBar({ old, ...rest }: FilterBarProps) {
  return useNewLook() ? <NewFilterBar {...rest} /> : old;
}

function NewFilterBar({ noun, nouns, count, total, search, fields = [], sort, onClear, onSubmit, actions }: Omit<FilterBarProps, 'old'>) {
  const [open, setOpen] = useState('');
  const [adding, setAdding] = useState('');
  const [sheet, setSheet] = useState(false);
  const bar = useRef<HTMLDivElement>(null);
  const used = fields.filter(isUsed);
  const unused = fields.filter((field) => !isUsed(field));
  const removable = used.filter((field) => !field.always).length;
  const shown = typeof count === 'number' ? (typeof total === 'number' && total !== count ? `${count} of ${plural(total, noun, nouns)}` : plural(count, noun, nouns)) : '';
  const addField = fields.find((field) => field.key === adding);

  const clear = () => {
    if (onClear) onClear();
    else for (const field of used) if (!field.always) field.onChange(noFilter(field));
  };
  const focus = (selector: string) => window.requestAnimationFrame(() => bar.current?.querySelector<HTMLElement>(selector)?.focus());
  const close = (selector: string) => {
    setOpen('');
    setAdding('');
    focus(selector);
  };
  const chip = (key: string) => `[data-filter="${CSS.escape(key)}"]`;

  const line = (
    <>
      <div className="filter-bar__line">
        {search ? (
          <input className="input filter-bar__search" type="search" aria-label={search.label || `Search ${nouns || `${noun}s`}`} placeholder={search.placeholder || 'Search'} value={search.value} onChange={(event) => search.onChange(event.target.value)} />
        ) : null}
        <ul className="filter-bar__used" aria-label="Filters in use">
          {used.map((field) => (
            <li key={field.key} className="filter-bar__chip">
              {field.kind === 'yes' ? (
                <span className="filter-bar__word">{field.label}</span>
              ) : (
                <button type="button" data-filter={field.key} aria-haspopup="dialog" aria-expanded={open === field.key} onClick={() => setOpen(open === field.key ? '' : field.key)}>
                  <span>{field.label} is</span> {valueWords(field)}
                </button>
              )}
              {field.always ? null : (
                <button type="button" className="filter-bar__remove" data-filter={field.kind === 'yes' ? field.key : undefined} aria-label={`Remove ${filterWords(field)}`} onClick={() => { field.onChange(noFilter(field)); close('[data-filter-add]'); }}>
                  <span aria-hidden>×</span>
                </button>
              )}
              {open === field.key ? (
                <Popover label={field.label} onClose={() => close(chip(field.key))}>
                  <FieldEditor field={field} onDone={() => close(chip(field.key))} />
                </Popover>
              ) : null}
            </li>
          ))}
          {unused.length ? (
            <li className="filter-bar__add">
              <button type="button" data-filter-add aria-haspopup="dialog" aria-expanded={open === '+'} onClick={() => { setAdding(''); setOpen(open === '+' ? '' : '+'); }}>
                <span aria-hidden>+</span> Add filter
              </button>
              {open === '+' ? (
                <Popover key={adding} label={addField?.label || 'Add filter'} onClose={() => close('[data-filter-add]')}>
                  {addField ? (
                    <FieldEditor field={addField} onDone={() => close(chip(addField.key))} />
                  ) : (
                    <ul className="filter-list">
                      {unused.map((field) => (
                        <li key={field.key}>
                          <button type="button" onClick={() => { if (field.kind === 'yes') { field.onChange('1'); close(chip(field.key)); } else setAdding(field.key); }}>
                            {field.label}
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </Popover>
              ) : null}
            </li>
          ) : null}
          {removable > 1 || (removable && search?.value) ? (
            <li>
              <button type="button" className="filter-bar__clear" onClick={() => { clear(); focus('[data-filter-add], .filter-bar__search'); }}>Clear all</button>
            </li>
          ) : null}
        </ul>
        {fields.length || sort ? (
          <Button className="filter-bar__phone" aria-haspopup="dialog" onClick={() => setSheet(true)}>
            Filters{removable ? <><span className="filter-bar__number" aria-hidden>{removable}</span><span className="ig-sr-only">, {removable} in use</span></> : null}
          </Button>
        ) : null}
        {sort ? (
          <label className="filter-bar__sort">
            Sort by
            <select className="input" value={sort.value} onChange={(event) => sort.onChange(event.target.value)}>
              {sort.options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
            </select>
          </label>
        ) : null}
        {actions}
      </div>
      <p className="filter-bar__count" role="status">{shown}</p>
      {sheet ? (
        <Dialog
          title="Filters"
          sheet
          onClose={() => setSheet(false)}
          actions={
            <>
              {removable ? <Button look="ghost" onClick={clear}>Clear all</Button> : null}
              <Button look="primary" onClick={() => setSheet(false)}>{typeof count === 'number' ? `Show ${plural(count, noun, nouns)}` : 'Show the list'}</Button>
            </>
          }
        >
          <div className="filter-sheet">
            {fields.map((field) => <SheetField key={field.key} field={field} />)}
            {sort ? <SheetField field={{ key: 'sort', label: 'Sort by', value: sort.value, onChange: sort.onChange, options: sort.options, always: true }} /> : null}
          </div>
        </Dialog>
      ) : null}
    </>
  );
  return (
    <div ref={bar} className="filter-bar" role="search" aria-label={`Filter ${nouns || `${noun}s`}`}>
      {onSubmit ? <form onSubmit={onSubmit}>{line}</form> : line}
    </div>
  );
}

/** A small panel under its button. Escape or a press outside closes it, and focus goes back. */
export function Popover({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const root = useRef<HTMLDivElement>(null);
  const [shift, setShift] = useState(0);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useLayoutEffect(() => {
    const box = root.current?.getBoundingClientRect();
    if (box) setShift(Math.min(0, document.documentElement.clientWidth - 12 - box.right));
    root.current?.querySelector<HTMLElement>('input, select, button')?.focus();
  }, []);

  useEffect(() => {
    const onPress = (event: PointerEvent) => {
      if (!root.current?.parentElement?.contains(event.target as Node)) closeRef.current();
    };
    document.addEventListener('pointerdown', onPress);
    return () => document.removeEventListener('pointerdown', onPress);
  }, []);

  return (
    <div
      ref={root}
      className="look-popover"
      role="dialog"
      aria-label={label}
      style={shift ? { transform: `translateX(${shift}px)` } : undefined}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.stopPropagation();
          closeRef.current();
          return;
        }
        const step = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0;
        if (!step || (event.target as HTMLElement).matches('select, [type="date"]')) return;
        const stops = Array.from(root.current?.querySelectorAll<HTMLElement>('input, button') || []);
        event.preventDefault();
        stops[stops.indexOf(event.target as HTMLElement) + step]?.focus();
      }}
      onBlur={(event) => {
        if (event.relatedTarget && !root.current?.parentElement?.contains(event.relatedTarget as Node)) closeRef.current();
      }}
    >
      {children}
    </div>
  );
}

function FieldEditor({ field, onDone }: { field: FilterField; onDone: () => void }) {
  const [words, setWords] = useState('');
  const { options = [] } = field;
  if (!field.options) {
    return (
      <div className="filter-type">
        <label>
          {field.label}
          <input className="input" type={field.kind === 'date' ? 'date' : 'text'} value={field.value} placeholder={field.placeholder} onChange={(event) => field.onChange(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); onDone(); } }} />
        </label>
        <Button small onClick={onDone}>Done</Button>
      </div>
    );
  }
  const found = options.filter((option) => option.value !== noFilter(field) && option.label.toLowerCase().includes(words.trim().toLowerCase()));
  const chosen = field.multiple ? valuesOf(field.value) : [field.value];
  return (
    <>
      {options.length > 8 ? <input className="input" type="search" aria-label={`Find a ${field.label.toLowerCase()}`} placeholder={`Find a ${field.label.toLowerCase()}`} value={words} onChange={(event) => setWords(event.target.value)} /> : null}
      <ul className="filter-list">
        {found.map((option) => (
          <li key={option.value}>
            <button type="button" aria-pressed={chosen.includes(option.value)} onClick={() => { field.onChange(field.multiple ? toggleValue(field.value, option.value) : option.value); if (!field.multiple) onDone(); }}>
              <span className="filter-list__mark" aria-hidden>{chosen.includes(option.value) ? '✓' : ''}</span>
              <span className="filter-list__label">{option.label}</span>
              {typeof option.count === 'number' ? <span className="filter-list__count">{option.count}<span className="ig-sr-only"> records</span></span> : null}
            </button>
          </li>
        ))}
      </ul>
      {found.length === 0 ? <p className="filter-list__none">{options.length ? 'Nothing matches those words.' : 'There is nothing to choose yet.'}</p> : null}
      {field.multiple ? <Button small onClick={onDone}>Done</Button> : null}
    </>
  );
}

function SheetField({ field }: { field: FilterField }) {
  const id = useId();
  const { options: all = [] } = field;
  const choices = all.filter((option) => option.value !== noFilter(field) || field.always);
  if (field.kind === 'yes') {
    return <button type="button" className="filter-sheet__choice" aria-pressed={isUsed(field)} onClick={() => field.onChange(isUsed(field) ? noFilter(field) : '1')}>{field.label}</button>;
  }
  if (field.options && choices.length <= 8) {
    const chosen = field.multiple ? valuesOf(field.value) : [field.value];
    return (
      <div role="group" aria-labelledby={id}>
        <span id={id} className="filter-sheet__label">{field.label}</span>
        <div className="filter-sheet__choices">
          {choices.map((option) => {
            const on = chosen.includes(option.value);
            return (
              <button key={option.value} type="button" className="filter-sheet__choice" aria-pressed={on} onClick={() => field.onChange(field.multiple ? toggleValue(field.value, option.value) : on && !field.always ? noFilter(field) : option.value)}>
                {option.label}
              </button>
            );
          })}
        </div>
      </div>
    );
  }
  return (
    <label className="filter-sheet__label">
      {field.label}
      {field.options ? (
        <select className="input" value={field.value} onChange={(event) => field.onChange(event.target.value)}>
          {field.always ? null : <option value={noFilter(field)}>Any</option>}
          {choices.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
      ) : (
        <input className="input" type={field.kind === 'date' ? 'date' : 'text'} value={field.value} placeholder={field.placeholder} onChange={(event) => field.onChange(event.target.value)} />
      )}
    </label>
  );
}

/** What to say when filters hide every record: each filter that can go, and how many would come back when that is known. */
export function NothingFound({ nouns, search, fields = [], back, onClear }: { nouns: string; search?: Search; fields?: FilterField[]; back?: (key: string) => number; onClear?: () => void }) {
  const used = fields.filter((field) => isUsed(field) && !field.always);
  return (
    <div className="nothing-found">
      <strong>No {nouns} match</strong>
      <p>Remove a filter to see more.</p>
      <div className="nothing-found__actions">
        {search?.value ? <Button small onClick={() => search.onChange('')}>Remove the search for “{search.value}”</Button> : null}
        {used.map((field) => {
          const more = back?.(field.key);
          return <Button key={field.key} small onClick={() => field.onChange(noFilter(field))}>Remove {filterWords(field)}{typeof more === 'number' ? ` (shows ${more})` : ''}</Button>;
        })}
        {onClear && used.length + (search?.value ? 1 : 0) > 1 ? <Button small look="ghost" onClick={onClear}>Clear all</Button> : null}
        {onClear && !used.length && !search?.value ? <Button small onClick={onClear}>Clear filters</Button> : null}
      </div>
    </div>
  );
}
