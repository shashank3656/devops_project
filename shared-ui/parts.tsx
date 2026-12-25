import Link from 'next/link';
import { useEffect, useId, useRef, type ComponentProps, type ReactNode } from 'react';
import { nextTab } from './tabKeys';

// The parts new and rebuilt pages are made of (SHA-78). They write the class names the portal already
// styles, so a page looks the same after it moves to them. Examples of every state: /ui-parts.

const join = (...names: (string | false | undefined)[]) => names.filter(Boolean).join(' ');

export type ButtonLook = 'primary' | 'secondary' | 'ghost' | 'danger' | 'plain';

/** The class of a button. Use it only where the element cannot be a Button, such as a <summary>. */
export function buttonClass(look: ButtonLook = 'secondary', small = false, className?: string) {
  return join(look !== 'plain' && `btn btn-${look}`, small && 'btn-sm', className);
}

type ButtonProps = ComponentProps<'button'> & { look?: ButtonLook; small?: boolean; busy?: boolean };

/** A button. `plain` keeps only its own class. `busy` stops a second press while the first one runs. */
export function Button({ look = 'secondary', small, busy, className, type = 'button', disabled, ...rest }: ButtonProps) {
  return <button {...rest} type={type} className={buttonClass(look, small, className) || undefined} disabled={disabled || busy} aria-busy={busy || undefined} />;
}

type ButtonLinkProps = ComponentProps<typeof Link> & { look?: ButtonLook; small?: boolean };

/** A link that looks like a button. It opens a page, so it is never disabled. */
export function ButtonLink({ look = 'secondary', small, className, ...rest }: ButtonLinkProps) {
  return <Link {...rest} className={buttonClass(look, small, className)} />;
}

type CardProps = ComponentProps<'section'> & { as?: 'section' | 'div' | 'article' | 'form'; tight?: boolean; loading?: boolean; error?: ReactNode };

/** One block of a page. `loading` and `error` replace the content, so a card is never blank. */
export function Card({ as = 'section', tight, loading, error, className, children, ...rest }: CardProps) {
  const Tag = as as 'section';
  return (
    <Tag {...rest} className={join('portal-surface', tight && 'portal-surface--tight', className)} aria-busy={loading || rest['aria-busy']}>
      {error ? (
        <p className="alert alert-error" role="alert">
          {error}
        </p>
      ) : loading ? (
        <p role="status">Loading…</p>
      ) : (
        children
      )}
    </Tag>
  );
}

/** The top of a page: what it is, one line on what to do, and its main actions. */
export function PageHead({ eyebrow, title, subtitle, actions }: { eyebrow?: ReactNode; title: ReactNode; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="portal-page__header">
      <div className="portal-page__header-main">
        {eyebrow ? <span className="portal-page__eyebrow">{eyebrow}</span> : null}
        <h1 className="portal-page__title">{title}</h1>
        {subtitle ? <p className="portal-page__subtitle">{subtitle}</p> : null}
      </div>
      {actions ? <div className="portal-page__actions">{actions}</div> : null}
    </header>
  );
}

type FieldProps = Omit<ComponentProps<'label'>, 'title'> & {
  label: ReactNode;
  required?: boolean;
  hint?: ReactNode;
  error?: ReactNode;
  /** `check` puts the box before the words. `chip` is the small label of a filter. `bare` keeps only its own class. */
  look?: 'stacked' | 'check' | 'chip' | 'bare';
};

/** A label with its control. Without children it is only the label, tied to its control by `htmlFor`. */
export function Field({ label, required, hint, error, look = 'stacked', className, style, children, ...rest }: FieldProps) {
  const words = (
    <>
      {label}
      {required ? (
        <span className="form-req" aria-hidden="true">
          {' '}
          *
        </span>
      ) : null}
    </>
  );
  if (look === 'check') {
    return (
      <label {...rest} className={className || 'label'} style={{ display: 'flex', alignItems: 'center', gap: 8, ...style }}>
        {children}
        {words}
      </label>
    );
  }
  return (
    <label {...rest} style={style} className={join(look === 'stacked' && 'label', look === 'chip' && 'devops-incident-filter-chip', className)}>
      {look === 'chip' ? <span className="devops-incident-filter-chip__label">{words}</span> : words}
      {children}
      {hint ? <small>{hint}</small> : null}
      {error ? (
        <span className="incident-field__error" role="alert">
          {error}
        </span>
      ) : null}
    </label>
  );
}

type CheckListProps<T extends string> = {
  label: ReactNode;
  hint?: ReactNode;
  choices: ReadonlyArray<{ value: T; label: string; hint?: string }>;
  value: readonly T[];
  onChange: (value: T[]) => void;
};

/** Several answers to one question. At least one has to stay ticked, and it says so when none is. */
export function CheckList<T extends string>({ label, hint, choices, value, onChange }: CheckListProps<T>) {
  const toggle = (id: T) => onChange(choices.map((choice) => choice.value).filter((item) => (item === id ? !value.includes(id) : value.includes(item))));
  return (
    <fieldset className="ig-checks">
      <legend>{label}</legend>
      {hint ? <p className="ig-checks__hint">{hint}</p> : null}
      <div className="ig-checks__list">
        {choices.map((choice) => (
          <label key={choice.value} className="ig-checks__item">
            <input type="checkbox" checked={value.includes(choice.value)} onChange={() => toggle(choice.value)} />
            <span>
              <strong>{choice.label}</strong>
              {choice.hint ? <small>{choice.hint}</small> : null}
            </span>
          </label>
        ))}
      </div>
      {value.length === 0 ? (
        <p className="incident-field__error" role="alert">
          Tick at least one.
        </p>
      ) : null}
    </fieldset>
  );
}

type MoreDetailsProps = { title?: string; note?: ReactNode; filled?: boolean; children: ReactNode };

/**
 * Fields few people need, closed at first. It opens by itself when one of them is filled in (`filled`) or not
 * accepted. A field the form cannot be sent without stays outside.
 */
export function MoreDetails({ title = 'More details', note, filled = false, children }: MoreDetailsProps) {
  const box = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (filled && box.current) box.current.open = true;
  }, [filled]);
  return (
    <details ref={box} className="onboard-advanced" onInvalidCapture={(event) => { event.currentTarget.open = true; }}>
      <summary>
        {title}
        {note ? <span className="onboard-optional">{note}</span> : null}
      </summary>
      {children}
    </details>
  );
}

export type Count = { label: string; value: ReactNode; /** Coloured when it is above zero: somebody has to act. */ act?: boolean };

/** The few numbers that lead a page, on one line. Not for text, and not more than six. */
export function Counts({ items, label }: { items: Count[]; label: string }) {
  return (
    <dl className="ig-counts" aria-label={label}>
      {items.map((item) => (
        <div key={item.label} className={item.act && Number(item.value) > 0 ? 'is-act' : undefined}>
          <dt>{item.label}</dt>
          <dd>{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** How a total is split, longest first: one line for each part with a bar beside its number. */
export function RankBars({ items, empty }: { items: { key: string; label: string; count: number; note?: string }[]; empty: string }) {
  if (!items.length) return <p className="portal-surface__subtitle">{empty}</p>;
  const most = Math.max(1, ...items.map((item) => item.count));
  return (
    <ul className="ig-rank">
      {items.map((item) => (
        <li key={item.key}>
          <span>{item.label}</span>
          <i aria-hidden="true"><b style={{ width: `${(item.count / most) * 100}%` }} /></i>
          <strong>{item.count}{item.note ? <small> {item.note}</small> : null}</strong>
        </li>
      ))}
    </ul>
  );
}

export type TabItem<T extends string = string> = { id: T; label: ReactNode; disabled?: boolean };

/** Tabs that change part of a page. Arrow keys, Home and End move between them. */
export function Tabs<T extends string>({ items, current, onSelect, label, className = 'portal-tabs' }: { items: readonly TabItem<T>[]; current: T; onSelect: (id: T) => void; label: string; className?: string }) {
  const list = useRef<HTMLDivElement>(null);
  const open = items.filter((item) => !item.disabled).map((item) => item.id);
  return (
    <div
      ref={list}
      className={className}
      role="tablist"
      aria-label={label}
      onKeyDown={(event) => {
        const next = nextTab(open, current, event.key);
        if (next === null) return;
        event.preventDefault();
        onSelect(next);
        list.current?.querySelector<HTMLElement>(`[data-tab="${next}"]`)?.focus();
      }}
    >
      {items.map((item) => (
        <Button key={item.id} role="tab" data-tab={item.id} small aria-selected={current === item.id} tabIndex={current === item.id ? 0 : -1} disabled={item.disabled} onClick={() => onSelect(item.id)}>
          {item.label}
        </Button>
      ))}
    </div>
  );
}

/** Tabs that open other pages of the same section. `current` is the address of the open one. */
export function TabLinks({ items, current, label, className }: { items: readonly { href: string; label: ReactNode }[]; current: string; label: string; className?: string }) {
  const list = useRef<HTMLElement>(null);
  useEffect(() => {
    // On a narrow screen the row scrolls, so bring the open tab into view.
    const row = list.current;
    const open = row?.querySelector('[aria-current]');
    if (!row || !open || row.scrollWidth <= row.clientWidth) return;
    row.scrollLeft += open.getBoundingClientRect().left - row.getBoundingClientRect().left - 24;
  }, [current]);
  return (
    <nav ref={list} className={join('ig-k8s-tabs', className)} aria-label={label}>
      {items.map((item) => (
        <Link key={item.href} href={item.href} className={current === item.href ? 'is-active' : ''} aria-current={current === item.href ? 'page' : undefined}>
          {item.label}
        </Link>
      ))}
    </nav>
  );
}

const FOCUSABLE = 'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])';

/** A question over the page. Focus stays inside, Escape closes it, and focus returns to where it was. */
export function Dialog({ title, onClose, actions, busy, error, alert, describedBy, sheet, children }: { title: ReactNode; onClose: () => void; actions: ReactNode; busy?: boolean; error?: ReactNode; alert?: boolean; describedBy?: string; /** On a phone in the new look it comes up from the bottom. */ sheet?: boolean; children?: ReactNode }) {
  const root = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const close = useRef(onClose);
  close.current = busy ? () => undefined : onClose;

  useEffect(() => {
    const before = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const inside = () => Array.from(root.current?.querySelectorAll<HTMLElement>(FOCUSABLE) || []).filter((node) => !node.hasAttribute('disabled'));
    const frame = window.requestAnimationFrame(() => inside()[0]?.focus());
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        close.current();
        return;
      }
      if (event.key !== 'Tab') return;
      const list = inside();
      if (!list.length) return;
      const from = event.shiftKey ? list[0] : list[list.length - 1];
      if (document.activeElement !== from) return;
      event.preventDefault();
      (event.shiftKey ? list[list.length - 1] : list[0]).focus();
    };
    document.addEventListener('keydown', onKey);
    return () => {
      window.cancelAnimationFrame(frame);
      document.removeEventListener('keydown', onKey);
      before?.focus();
    };
  }, []);

  return (
    <div className={join('ig-confirm-overlay', sheet && 'ig-confirm-overlay--sheet')} role="presentation" onClick={() => close.current()}>
      <div ref={root} className="ig-confirm" role={alert ? 'alertdialog' : 'dialog'} aria-modal="true" aria-busy={busy || undefined} aria-labelledby={titleId} aria-describedby={describedBy} onClick={(event) => event.stopPropagation()}>
        <h2 id={titleId} className="ig-confirm__title">
          {title}
        </h2>
        {children}
        {error ? (
          <p className="alert alert-error" role="alert">
            {error}
          </p>
        ) : null}
        <div className="ig-confirm__actions">{actions}</div>
      </div>
    </div>
  );
}

/** One kind of evidence: what it is, its state in words and colour, and the facts behind it. */
export function EvidenceCard({ id, title, state, tone = 'neutral', summary, details = [], loading, error }: { id?: string; title: ReactNode; state?: ReactNode; tone?: string; summary?: ReactNode; details?: string[]; loading?: boolean; error?: ReactNode }) {
  return (
    <article id={id} tabIndex={id ? -1 : undefined} className="approval-evidence__card" aria-busy={loading || undefined}>
      <header>
        <h3>{title}</h3>
        <span className={`ig-chip ig-chip--${error || loading ? 'neutral' : tone}`}>{error ? 'Unknown' : loading ? 'Checking' : state}</span>
      </header>
      <p role={error ? 'alert' : undefined}>{error || (loading ? 'Loading…' : summary)}</p>
      {!error && !loading && details.length ? (
        <ul>
          {details.map((detail, index) => (
            <li key={`${index}-${detail}`}>{detail}</li>
          ))}
        </ul>
      ) : null}
    </article>
  );
}

