import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from 'react';
import type { IncidentFieldName, SaveResult } from '../../lib/incidentEdit';
import { addToDraft } from '../../lib/recordBrief';

type Option = { value: string; label: string };

/** One fact that is read by default and edited in place. */
export default function IncidentField({
  field,
  label,
  value,
  children,
  kind = 'text',
  options,
  loading = false,
  canEdit,
  hint,
  placeholder,
  onOpen,
  onSave,
  suggestion,
}: {
  field: IncidentFieldName;
  label: string;
  value: string;
  children: ReactNode;
  kind?: 'text' | 'textarea' | 'select';
  options?: readonly Option[];
  loading?: boolean;
  canEdit: boolean;
  hint?: ReactNode;
  placeholder?: string;
  onOpen?: () => void;
  onSave: (field: IncidentFieldName, from: string, to: string) => Promise<SaveResult>;
  /** Text to put in the box for a person to edit. A new `turn` adds it again. */
  suggestion?: { turn: number; text: string };
}) {
  const id = useId();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState('');
  // The value on screen when editing began. The save is refused if it is no longer the stored one.
  const [base, setBase] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const editRef = useRef<HTMLButtonElement>(null);
  const controlRef = useRef<HTMLInputElement & HTMLTextAreaElement & HTMLSelectElement>(null);
  const returnFocus = useRef(false);

  useEffect(() => {
    if (editing) controlRef.current?.focus();
    else if (returnFocus.current) {
      returnFocus.current = false;
      editRef.current?.focus();
    }
  }, [editing]);

  const used = useRef(0);
  useEffect(() => {
    if (!suggestion?.turn || used.current === suggestion.turn) return;
    used.current = suggestion.turn;
    if (!editing) setBase(value);
    setDraft((typed) => addToDraft(editing ? typed : value, suggestion.text));
    setEditing(true);
    controlRef.current?.focus();
  }, [editing, suggestion, value]);

  const close = () => {
    returnFocus.current = true;
    setEditing(false);
    setError('');
  };
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (draft === base) {
      close();
      return;
    }
    setSaving(true);
    setError('');
    const result = await onSave(field, base, draft);
    setSaving(false);
    if (result.ok) {
      close();
      return;
    }
    setError(result.error);
    if (result.conflict) setBase(result.conflict.current);
    controlRef.current?.focus();
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Escape' || saving) return;
    event.stopPropagation();
    close();
  };

  const control = {
    ref: controlRef,
    id: `${id}-control`,
    className: 'input',
    value: draft,
    disabled: saving,
    'aria-invalid': Boolean(error),
    'aria-describedby': [error ? `${id}-error` : '', hint ? `${id}-hint` : ''].filter(Boolean).join(' ') || undefined,
    onChange: (event: { target: { value: string } }) => setDraft(event.target.value),
  };

  if (!editing) {
    return (
      <div className="incident-field">
        <dt>{label}</dt>
        <dd>
          <div className="incident-field__value">{children}</div>
          {canEdit ? (
            <button
              ref={editRef}
              type="button"
              className="incident-field__edit"
              aria-label={`Edit ${label.toLowerCase()}`}
              onClick={() => {
                onOpen?.();
                setDraft(value);
                setBase(value);
                setEditing(true);
              }}
            >
              Edit
            </button>
          ) : null}
        </dd>
      </div>
    );
  }

  const known = !options || options.some((option) => option.value === draft);
  return (
    <div className="incident-field incident-field--editing">
      <dt>
        <label htmlFor={`${id}-control`}>{label}</label>
      </dt>
      <dd>
        <form onSubmit={(event) => void submit(event)} onKeyDown={onKeyDown}>
          {kind === 'select' ? (
            <select {...control}>
              {known ? null : <option value={draft}>{loading ? 'Loading choices…' : 'Current value'}</option>}
              {(options || []).map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          ) : kind === 'textarea' ? (
            <textarea {...control} rows={5} placeholder={placeholder} />
          ) : (
            <input {...control} placeholder={placeholder} />
          )}
          {hint ? (
            <small id={`${id}-hint`} className="incident-field__hint">
              {hint}
            </small>
          ) : null}
          {error ? (
            <p id={`${id}-error`} className="incident-field__error" role="alert">
              {error}
            </p>
          ) : null}
          <div className="incident-field__actions">
            <button type="submit" className="btn btn-primary btn-sm" disabled={saving}>
              {saving ? 'Saving…' : 'Save'}
            </button>
            <button type="button" className="btn btn-secondary btn-sm" disabled={saving} onClick={close}>
              Cancel
            </button>
          </div>
        </form>
      </dd>
    </div>
  );
}
