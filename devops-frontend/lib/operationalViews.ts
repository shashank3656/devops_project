import type { SavedView } from '@infragate/ui';

export const OPERATIONS_SCOPE = 'operations';
export const OPERATIONS_STORAGE_KEY = 'opstrellis.operations.views';

/** Same short names as the top-bar ScopeBar fallback (SHA-58). */
export const FALLBACK_ENVIRONMENTS = ['dev', 'uat', 'prod'];

export type OperationalView = {
  team: string;
  environment: string;
  mine: string;
  unassigned: string;
};

/** Separate toggleable presets — not one combined sentence (SHA-52 / SHA-58). */
export const OPERATIONS_VIEW_PRESETS: SavedView<OperationalView>[] = [
  { name: 'My team', filters: { team: 'mine', environment: '', mine: '', unassigned: '' } },
  { name: 'prod', filters: { team: '', environment: 'prod', mine: '', unassigned: '' } },
  { name: 'Unassigned', filters: { team: '', environment: '', mine: '', unassigned: '1' } },
];

/** Assignee/owner quick filter used on Incidents and Changes (SHA-58). */
export const OPERATIONS_MINE_PRESET: SavedView<OperationalView> = {
  name: 'Mine',
  filters: { team: '', environment: '', mine: '1', unassigned: '' },
};

export const INCIDENT_OPERATION_PRESETS: SavedView<OperationalView>[] = [
  OPERATIONS_VIEW_PRESETS[0],
  OPERATIONS_MINE_PRESET,
  OPERATIONS_VIEW_PRESETS[1],
  OPERATIONS_VIEW_PRESETS[2],
];

export const CHANGE_OPERATION_PRESETS: SavedView<OperationalView>[] = [
  OPERATIONS_MINE_PRESET,
  OPERATIONS_VIEW_PRESETS[1],
  OPERATIONS_VIEW_PRESETS[2],
];

export function emptyOperationalView(): OperationalView {
  return { team: '', environment: '', mine: '', unassigned: '' };
}

export function asOperationalView(value: Partial<OperationalView> | null | undefined): OperationalView {
  return {
    team: String(value?.team || ''),
    environment: shortEnvironmentName(String(value?.environment || '')),
    mine: value?.mine === '1' ? '1' : '',
    unassigned: value?.unassigned === '1' ? '1' : '',
  };
}

/** Prefer short catalog names (prod / uat / dev) everywhere in filters and chips (SHA-58). */
export function shortEnvironmentName(value: string | undefined): string {
  const raw = (value || '').trim();
  if (!raw) return '';
  const key = raw.toLowerCase();
  if (key === 'production' || key === 'prod') return 'prod';
  if (key === 'development' || key === 'dev') return 'dev';
  if (key === 'uat') return 'uat';
  return raw;
}

export function environmentMatches(actual: string | undefined, wanted: string): boolean {
  if (!wanted) return true;
  const env = (actual || '').trim().toLowerCase();
  const filter = shortEnvironmentName(wanted).toLowerCase() || wanted.trim().toLowerCase();
  if (!filter) return true;
  if (!env) return true;
  if (filter === 'prod' || filter === 'production') return env.startsWith('prod');
  if (filter === 'dev' || filter === 'development') return env === 'dev' || env.startsWith('dev');
  return env === filter;
}

export function resolveEnvironmentOptions(catalog: string[] | undefined, current?: string): string[] {
  const fromCatalog = (catalog || []).map((item) => shortEnvironmentName(item) || item.trim()).filter(Boolean);
  const base = fromCatalog.length ? Array.from(new Set(fromCatalog)) : [...FALLBACK_ENVIRONMENTS];
  const active = shortEnvironmentName(current);
  if (active && !base.some((item) => item.toLowerCase() === active.toLowerCase())) {
    return [active, ...base];
  }
  return base;
}

export function operationalViewLabels(view: OperationalView): string[] {
  const labels: string[] = [];
  if (view.team === 'mine') labels.push('My team');
  else if (view.team) labels.push(view.team);
  if (view.environment) labels.push(shortEnvironmentName(view.environment) || view.environment);
  if (view.mine === '1') labels.push('Mine');
  if (view.unassigned === '1') labels.push('Unassigned');
  return labels;
}

/** Whether a single-dimension preset is currently on (SHA-52). */
export function isOperationalPresetActive(current: OperationalView, preset: OperationalView): boolean {
  if (preset.team) return current.team === preset.team;
  if (preset.environment) {
    const wanted = preset.environment.trim().toLowerCase();
    const actual = current.environment.trim().toLowerCase();
    if (wanted === 'prod' || wanted === 'production') return actual === 'prod' || actual === 'production' || actual.startsWith('prod');
    return actual === wanted;
  }
  if (preset.unassigned) return current.unassigned === preset.unassigned;
  if (preset.mine) return current.mine === preset.mine;
  return false;
}

/** Toggle one preset dimension into the current view (SHA-52). */
export function toggleOperationalPreset(current: OperationalView, preset: OperationalView): OperationalView {
  const next = { ...current };
  if (preset.team) next.team = current.team === preset.team ? '' : preset.team;
  if (preset.environment) {
    next.environment = isOperationalPresetActive(current, { ...emptyOperationalView(), environment: preset.environment })
      ? ''
      : preset.environment;
  }
  if (preset.unassigned) next.unassigned = current.unassigned === preset.unassigned ? '' : preset.unassigned;
  if (preset.mine) next.mine = current.mine === preset.mine ? '' : preset.mine;
  return next;
}
