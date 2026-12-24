/** The rules behind the shared filter bar (SHA-91). No React here, so they can be tested on their own. */

export type FilterOption = { value: string; label: string; count?: number };

export type FilterField = {
  key: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  /** choice: pick from `options`. yes: on or off, and on is '1'. The rest are typed. */
  kind?: 'choice' | 'text' | 'date' | 'yes';
  options?: readonly FilterOption[];
  /** The value that means "no filter". Some pages use 'all'. */
  none?: string;
  /** More than one value, kept as a comma list, such as "new,in_progress". */
  multiple?: boolean;
  /** What to type, for text. */
  placeholder?: string;
  /** Always has a value, such as a period, so it can be changed but not removed. */
  always?: boolean;
};

export const noFilter = (field: FilterField) => field.none ?? '';

export function isUsed(field: FilterField): boolean {
  return field.always || (field.value !== noFilter(field) && field.value.trim() !== '');
}

export function valuesOf(value: string): string[] {
  return value.split(',').map((item) => item.trim()).filter(Boolean);
}

/** The comma list with one value added, or taken out when it is already there. */
export function toggleValue(value: string, item: string): string {
  const list = valuesOf(value);
  return (list.includes(item) ? list.filter((one) => one !== item) : [...list, item]).join(',');
}

/** What the filter is set to, in the words of its own choices. */
export function valueWords(field: FilterField): string {
  const name = (value: string) => field.options?.find((option) => option.value === value)?.label || value;
  if (!field.multiple) return name(field.value);
  const names = valuesOf(field.value).map(name);
  return names.length > 2 ? `${names.slice(0, 2).join(', ')} and ${names.length - 2} more` : names.join(', ');
}

/** The whole filter in words, such as "Status is New". */
export function filterWords(field: FilterField): string {
  return field.kind === 'yes' ? field.label : `${field.label} is ${valueWords(field)}`;
}

/** Choices for a list of plain values, with how many records have each. */
export function countedOptions<T>(rows: readonly T[], valueOf: (row: T) => string, choices: readonly FilterOption[]): FilterOption[] {
  const counts = new Map<string, number>();
  for (const row of rows) counts.set(valueOf(row), (counts.get(valueOf(row)) || 0) + 1);
  return choices.map((choice) => ({ ...choice, count: counts.get(choice.value) || 0 }));
}

/** Plain values as choices. */
export function options(values: readonly (string | undefined | null)[], label: (value: string) => string = (value) => value): FilterOption[] {
  return Array.from(new Set(values.map((value) => (value || '').trim()).filter(Boolean))).map((value) => ({ value, label: label(value) }));
}

export function plural(count: number, noun: string, nouns = `${noun}s`): string {
  return `${count} ${count === 1 ? noun : nouns}`;
}
