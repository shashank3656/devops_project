import { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/router';
import { FilterBar, options as choicesOf, useWorkspaceScope, type FilterField } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import {
  COST_SCOPE_KEYS,
  CostExplorerFilterOptions,
  CostFilterOptions,
  costLastMonth,
  costThisMonth,
  costWindowPreset,
  fetchVisibleCostProjects,
  formatCostWindowRange,
  freshnessLabel,
  importableLabel,
  persistCostScope,
  resolvedCostWindow,
  storedCostScope,
} from '../lib/cost';

type CostFilterBarProps = {
  showBasis?: boolean;
  showPeriod?: boolean;
  hydrateScope?: boolean;
  options?: CostFilterOptions | null;
  explorer?: boolean;
  explorerOptions?: CostExplorerFilterOptions | null;
  exporting?: boolean;
  onExport?: () => void;
  exportDisabled?: boolean;
  exportDisabledReason?: string;
  sample?: boolean;
  visibleAccounts?: number;
  totalAccounts?: number;
  showScope?: boolean;
};


function withCurrent(list: string[] | undefined, current: string) {
  const values = list || [];
  if (current && !values.includes(current)) return [current, ...values];
  return values;
}


function useCostQuery(hydrateScope = false) {
  const router = useRouter();
  const from = typeof router.query.from === 'string' ? router.query.from : '';
  const to = typeof router.query.to === 'string' ? router.query.to : '';
  const basis = typeof router.query.basis === 'string' && router.query.basis === 'amortized' ? 'amortized' : 'actual';
  const hydrated = useRef(false);

  useEffect(() => {
    if (!hydrateScope || !router.isReady || hydrated.current) return;
    hydrated.current = true;
    const stored = storedCostScope();
    const hasUrlScope = COST_SCOPE_KEYS.some((key) => key !== 'sample' && typeof router.query[key] === 'string');
    if (!hasUrlScope && Object.keys(stored).length) {
      void router.replace({ pathname: router.pathname, query: { ...stored, ...router.query } }, undefined, { shallow: true });
      return;
    }
    persistCostScope(router.query);
  }, [hydrateScope, router.isReady, router.pathname, router.query]);

  useEffect(() => {
    if (hydrateScope && router.isReady) persistCostScope(router.query);
  }, [hydrateScope, router.isReady, router.query]);

  const patch = (next: Record<string, string | undefined>) => {
    const query = { ...router.query };
    Object.entries(next).forEach(([key, value]) => {
      if (value) query[key] = value;
      else delete query[key];
    });
    persistCostScope(query);
    void router.replace({ pathname: router.pathname, query }, undefined, { shallow: true });
  };

  const applyWindow = (nextFrom: string, nextTo: string) => {
    patch({ from: nextFrom || undefined, to: nextTo || undefined });
  };

  return { router, from, to, basis, patch, applyWindow };
}

export function focusWorkspaceScope() {
  const control = document.querySelector<HTMLElement>('.devops-navbar .ig-scope-bar__control, .ig-scope-bar__control');
  control?.focus();
  control?.scrollIntoView({ block: 'nearest' });
}

function CostWindowPicker({
  from,
  to,
  range,
  onChange,
  label = 'Window',
}: {
  from: string;
  to: string;
  range?: string;
  onChange: (next: { from?: string; to?: string; range?: string }) => void;
  label?: string;
}) {
  const thisMonth = costThisMonth();
  const lastMonth = costLastMonth();
  const window = resolvedCostWindow(from, to);
  const detected = costWindowPreset(from, to, range);
  const preset = detected === 'all' ? 'this' : detected;
  const setPreset = (value: string) => {
    if (value === 'last') onChange({ from: lastMonth.from, to: lastMonth.to, range: undefined });
    else if (value === 'custom') onChange({ from: window.from, to: window.to, range: 'custom' });
    else onChange({ from: thisMonth.from, to: thisMonth.to, range: undefined });
  };
  const setDate = (nextFrom: string, nextTo: string) => {
    let start = nextFrom || window.from;
    let end = nextTo || window.to;
    if (start && end && start > end) {
      const swap = start;
      start = end;
      end = swap;
    }
    onChange({ from: start, to: end, range: 'custom' });
  };
  return (
    <div className="cost-period">
      <label className="cost-toolbar__field">
        <span>{label}</span>
        <select className="input" value={preset} onChange={(event) => setPreset(event.target.value)}>
          <option value="this">This month</option>
          <option value="last">Last month</option>
          <option value="custom">Custom</option>
        </select>
      </label>
      {preset === 'custom' ? (
        <>
          <label className="cost-toolbar__field cost-toolbar__field--date">
            <span>From</span>
            <input
              className="input"
              type="date"
              value={window.from}
              onChange={(event) => setDate(event.target.value, window.to)}
            />
          </label>
          <label className="cost-toolbar__field cost-toolbar__field--date">
            <span>To</span>
            <input
              className="input"
              type="date"
              value={window.to}
              onChange={(event) => setDate(window.from, event.target.value)}
            />
          </label>
        </>
      ) : (
        <span className="cost-toolbar__dates">{formatCostWindowRange(window.from, window.to)}</span>
      )}
    </div>
  );
}

export function CostPeriodControls() {
  const { from, to, router, patch } = useCostQuery(false);
  const range = typeof router.query.range === 'string' ? router.query.range : '';
  return (
    <CostWindowPicker
      from={from}
      to={to}
      range={range}
      label="Period"
      onChange={(next) => patch(next)}
    />
  );
}

export default function CostFilterBar({
  showBasis = false,
  showPeriod = true,
  hydrateScope = true,
  options,
  explorer = false,
  explorerOptions,
  exporting = false,
  onExport,
  exportDisabled = false,
  exportDisabledReason,
  sample = false,
  visibleAccounts,
  totalAccounts,
}: CostFilterBarProps) {
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const { router, from, to, basis, patch } = useCostQuery(hydrateScope);
  const cloud = typeof router.query.cloud === 'string' ? router.query.cloud : '';
  const freshness = typeof router.query.freshness === 'string' ? router.query.freshness : '';
  const importStatus = typeof router.query.import === 'string' ? router.query.import : '';
  const service = typeof router.query.service === 'string' ? router.query.service : '';
  const region = typeof router.query.region === 'string' ? router.query.region : '';
  const team = typeof router.query.team === 'string' ? router.query.team : '';
  const account = typeof router.query.account === 'string' ? router.query.account : '';
  const family = typeof router.query.family === 'string' ? router.query.family : '';
  const [] = useState(false);
  const range = typeof router.query.range === 'string' ? router.query.range : '';
  const [, setCatalogName] = useState('');
  useEffect(() => {
    const fromOptions = options?.projects.find((item) => String(item.id) === scope.projectId)?.name || '';
    if (fromOptions) {
      setCatalogName(fromOptions);
      return;
    }
    if (!scope.projectId) {
      setCatalogName('');
      return;
    }
    let cancelled = false;
    fetchVisibleCostProjects(apiUrl)
      .then((projects) => {
        const match = projects.find((item) => item.id === scope.projectId);
        if (!cancelled) setCatalogName(match?.name || '');
      })
      .catch(() => {
        if (!cancelled) setCatalogName('');
      });
    return () => { cancelled = true; };
  }, [apiUrl, options?.projects, scope.projectId]);
  const exportTitle = exportDisabled
    ? (exportDisabledReason || 'Connect a billing source to export costs.')
    : undefined;

  const chosen = resolvedCostWindow(from, to);
  const detected = costWindowPreset(from, to, range);
  const period = detected === 'last' || detected === 'custom' ? detected : 'this';
  const setPeriod = (value: string) => {
    const month = value === 'last' ? costLastMonth() : value === 'custom' ? chosen : costThisMonth();
    patch({ from: month.from, to: month.to, range: value === 'custom' ? 'custom' : undefined });
  };
  const setDay = (day: { from?: string; to?: string }) => {
    const days = [day.from || chosen.from, day.to || chosen.to].sort();
    patch({ from: days[0], to: days[1], range: 'custom' });
  };
  const fields: FilterField[] = [
    ...(showPeriod ? [
      { key: 'period', label: 'Period', value: period, always: true, options: [{ value: 'this', label: 'This month' }, { value: 'last', label: 'Last month' }, { value: 'custom', label: 'My own dates' }], onChange: setPeriod },
      ...(period === 'custom' ? [
        { key: 'from', label: 'From', kind: 'date' as const, always: true, value: chosen.from, onChange: (value: string) => setDay({ from: value }) },
        { key: 'to', label: 'To', kind: 'date' as const, always: true, value: chosen.to, onChange: (value: string) => setDay({ to: value }) },
      ] : []),
    ] : []),
    ...(showBasis ? [{ key: 'basis', label: 'Basis', value: basis, always: true, options: [{ value: 'actual', label: 'Actual' }, { value: 'amortized', label: 'Amortized' }], onChange: (value: string) => patch({ basis: value }) }] : []),
    ...(explorer ? [
      { key: 'service', label: 'Product', value: service, options: choicesOf(withCurrent(explorerOptions?.products, service)), onChange: (value: string) => patch({ service: value || undefined }) },
      { key: 'team', label: 'Team', value: team, options: choicesOf(withCurrent(explorerOptions?.teams, team), (item) => (item.toLowerCase() === 'unallocated' ? 'No team' : item)), onChange: (value: string) => patch({ team: value || undefined }) },
      { key: 'region', label: 'Region', value: region, options: choicesOf(withCurrent(explorerOptions?.regions, region)), onChange: (value: string) => patch({ region: value || undefined }) },
      { key: 'account', label: 'Account', value: account, options: choicesOf(withCurrent(explorerOptions?.accounts, account)), onChange: (value: string) => patch({ account: value || undefined }) },
    ] : []),
    ...(options ? [
      { key: 'cloud', label: 'Cloud', value: cloud, options: choicesOf(withCurrent(options.clouds, cloud)), onChange: (value: string) => patch({ cloud: value || undefined }) },
      { key: 'freshness', label: 'Freshness', value: freshness, options: choicesOf(withCurrent(options.freshness, freshness), freshnessLabel), onChange: (value: string) => patch({ freshness: value || undefined }) },
      { key: 'import', label: 'Import', value: importStatus, options: choicesOf(withCurrent(options.imports, importStatus), importableLabel), onChange: (value: string) => patch({ import: value || undefined }) },
    ] : []),
    // Links can carry this one, so it can be seen and removed. There is no list to choose from.
    ...(family ? [{ key: 'family', label: 'Family', value: family, options: [{ value: family, label: family }], onChange: (value: string) => patch({ family: value || undefined }) }] : []),
  ];

  return (
    <FilterBar
      noun="account"
      count={!sample && totalAccounts ? visibleAccounts : null}
      total={totalAccounts}
      fields={fields}
      onClear={() => patch({ cloud: undefined, freshness: undefined, import: undefined, service: undefined, region: undefined, team: undefined, account: undefined, family: undefined })}
      actions={
        <>
          {sample ? <span className="filter-bar__note">Sample billed window</span> : null}
          {!showPeriod || period === 'custom' ? null : <span className="filter-bar__note">{formatCostWindowRange(chosen.from, chosen.to)}</span>}
          {onExport ? <button type="button" className="btn btn-secondary" disabled={exporting || exportDisabled} title={exportTitle} aria-label={exportDisabled ? exportTitle : 'Export costs'} onClick={onExport}>{exporting ? 'Exporting…' : 'Export'}</button> : null}
        </>
      }

    />
  );
}
