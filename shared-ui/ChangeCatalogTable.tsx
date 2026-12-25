import type { ReactNode } from 'react';
import CopyButton from './CopyButton';
import DataTable, { type DataTableColumn, type RowKey } from './DataTable';
import StatusBadge from './StatusBadge';
import RelativeTime from './RelativeTime';
import { formatOperationalTime, formatShortWindow } from './time';

export interface ChangeCatalogRow {
  id: number;
  change_number?: string;
  title?: string;
  summary?: string;
  sha?: string;
  repo?: string;
  pr_number?: number;
  service?: string;
  environment?: string;
  assignee_username?: string;
  priority?: string;
  risk_level?: string;
  change_type?: string;
  status?: string;
  cab_status?: string;
  linked_incidents?: number;
  created_at?: string;
  cab_window_start?: string | null;
  cab_window_end?: string | null;
  project_id?: number;
  frozen?: boolean;
}

function changeNumber(row: ChangeCatalogRow): string {
  return row.change_number || `CHG${String(row.id).padStart(7, '0')}`;
}

function formatChangeWindow(start?: string | null, end?: string | null): string {
  const from = start ? formatOperationalTime(start, '') : '';
  const to = end ? formatOperationalTime(end, '') : '';
  if (from && to) return `${from} – ${to}`;
  if (from) return from;
  if (to) return to;
  return '—';
}

function serviceHref(service?: string): string | null {
  const name = (service || '').trim();
  if (!name || name.toLowerCase() === 'unknown' || name.toLowerCase() === 'unspecified') return null;
  return `/services?q=${encodeURIComponent(name)}`;
}

export function buildChangeCatalogColumns(options?: { showRisk?: boolean }): DataTableColumn<ChangeCatalogRow>[] {
  const cols: DataTableColumn<ChangeCatalogRow>[] = [
    {
      id: 'change',
      header: 'Change',
      width: '34%',
      className: 'ig-col-title',
      cell: (item) => {
        const context = [item.environment && item.environment !== 'unspecified' ? item.environment : '', item.assignee_username].filter(Boolean).join(' · ');
        return (
          <div className="ig-cell-stack">
            <span className="ig-cell-title">{item.title || changeNumber(item)}</span>
            <span className="ig-cell-meta">
              {changeNumber(item)}
              <CopyButton value={changeNumber(item)} label="change number" />
              {context ? ` · ${context}` : ''}
              {item.pr_number ? ` · PR ${item.pr_number}` : ''}
            </span>
          </div>
        );
      },
    },
    {
      id: 'service',
      header: 'Service',
      cell: (item) => {
        const name = (item.service || '').trim();
        if (!name) return '—';
        const href = serviceHref(name);
        return href ? <a className="ig-cell-link" href={href}>{name}</a> : name;
      },
    },
    {
      id: 'priority',
      header: 'Priority',
      cell: (item) => <StatusBadge kind="priority" value={item.priority || 'Unknown'} />,
    },
    {
      id: 'environment',
      header: 'Environment',
      cell: (item) => {
        const env = (item.environment || '').trim();
        return env && env.toLowerCase() !== 'unspecified' ? <StatusBadge kind="environment" value={env} /> : '—';
      },
    },
    {
      id: 'window',
      header: 'Window',
      cell: (item) => (
        <span className="ig-cell-meta" title={formatChangeWindow(item.cab_window_start, item.cab_window_end)}>
          {formatShortWindow(item.cab_window_start, item.cab_window_end)}
        </span>
      ),
    },
  ];
  if (options?.showRisk) {
    cols.push({ id: 'risk', header: 'Risk', cell: (item) => <StatusBadge kind="risk" value={item.risk_level || 'Unknown'} /> });
  }
  cols.push(
    { id: 'type', header: 'Type', cell: (item) => item.change_type || '—' },
    {
      id: 'status',
      header: 'Status',
      cell: (item) => (
        <span className="ig-cell-stack">
          <StatusBadge kind="status" value={item.status || 'Unknown'} />
          {item.frozen ? <StatusBadge kind="status" value="Frozen" tone="danger" /> : null}
        </span>
      ),
    },
    { id: 'created', header: 'Created', cell: (item) => (item.created_at ? <RelativeTime value={item.created_at} /> : 'Unknown') },
    { id: 'incidents', header: 'Incidents', align: 'right', className: 'ig-col-num', cell: (item) => (typeof item.linked_incidents === 'number' ? String(item.linked_incidents) : 'Unknown') },
  );
  return cols;
}

export default function ChangeCatalogTable({
  rows,
  loading,
  empty,
  showRisk,
  onOpen,
  selectable = false,
  selectedKeys,
  onSelectionChange,
  hiddenColumns,
  rowVersion,
}: {
  rows: ChangeCatalogRow[];
  loading?: boolean;
  empty?: ReactNode;
  showRisk?: boolean;
  onOpen: (row: ChangeCatalogRow) => void;
  selectable?: boolean;
  selectedKeys?: Set<RowKey>;
  onSelectionChange?: (next: Set<RowKey>) => void;
  /** Column ids to hide (e.g. from ColumnChooser). The primary `change` column is never hidden. */
  hiddenColumns?: string[];
  rowVersion?: (row: ChangeCatalogRow) => string;
}) {
  const columns = buildChangeCatalogColumns({ showRisk }).filter(
    (column) => column.id === 'change' || !hiddenColumns?.includes(column.id),
  );
  return (
    <DataTable
      columns={columns}
      rows={rows}
      rowKey={(row) => row.id}
      label="Change catalog"
      loading={loading}
      empty={empty}
      onRowOpen={onOpen}
      selectable={selectable}
      selectedKeys={selectedKeys}
      onSelectionChange={onSelectionChange}
      rowVersion={rowVersion}
    />
  );
}
