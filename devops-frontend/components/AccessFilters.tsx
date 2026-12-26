import { FilterBar, type FilterOption } from '@infragate/ui';

type AccessFiltersProps = {
  query: string;
  onQuery: (value: string) => void;
  placeholder: string;
  kind: string;
  onKind: (value: string) => void;
  kindLabel: string;
  kindOptions: FilterOption[];
  extra: string;
  onExtra: (value: string) => void;
  extraLabel: string;
  extraOptions: FilterOption[];
  /** One record in the list, such as "person". */
  noun: string;
  nouns?: string;
  count?: number | null;
};

export default function AccessFilters({
  query,
  onQuery,
  placeholder,
  kind,
  onKind,
  kindLabel,
  kindOptions,
  extra,
  onExtra,
  extraLabel,
  extraOptions,
  noun,
  nouns,
  count,
}: AccessFiltersProps) {
  return (
    <FilterBar
      noun={noun}
      nouns={nouns}
      count={count}
      search={{ value: query, onChange: onQuery, placeholder }}
      fields={[
        { key: 'kind', label: kindLabel, value: kind, none: 'all', options: kindOptions, onChange: onKind },
        { key: 'extra', label: extraLabel, value: extra, none: 'all', options: extraOptions, onChange: onExtra },
      ]}

    />
  );
}
