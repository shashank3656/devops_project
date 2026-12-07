import type { SavedView } from '@infragate/ui';

export const OPERATIONS_SCOPE = 'operations';
export const OPERATIONS_STORAGE_KEY = 'opstrellis.operations.views';

export type OperationalView = {
  team: string;
  environment: string;
  mine: string;
  unassigned: string;
};

/** Separate toggleable presets — not one combined sentence (SHA-52). */
export const OPERATIONS_VIEW_PRESETS: SavedView<OperationalView>[] = [
  { name: 'My team', filters: { team: 'mine', environment: '', mine: '', unassigned: '' } },
  { name: 'Production', filters: { team: '', environment: 'prod', mine: '', unassigned: '' } },
  { name: 'Unassigned', filters: { team: '', environment: '', mine: '', unassigned: '1' } },
];

export function emptyOperationalView(): OperationalView {
  return { team: '', environment: '', mine: '', unassigned: '' };
}

export function asOperationalView(value: Partial<OperationalView> | null | undefined): OperationalView {
  return {
    team: String(value?.team || ''),
    environment: String(value?.environment || ''),
    mine: value?.mine === '1' ? '1' : '',
    unassigned: value?.unassigned === '1' ? '1' : '',
  };
}

export function environmentMatches(actual: string | undefined, wanted: string): boolean {
  if (!wanted) return true;
  const env = (actual || '').trim().toLowerCase();
  const filter = wanted.trim().toLowerCase();
  if (!filter) return true;
  if (!env) return true;
  if (filter === 'prod' || filter === 'production') return env.startsWith('prod');
  if (filter === 'dev' || filter === 'development') return env === 'dev' || env.startsWith('dev');
  return env === filter;
}

export function operationalViewLabels(view: OperationalView): string[] {
  const labels: string[] = [];
  if (view.team === 'mine') labels.push('My team');
  else if (view.team) labels.push(view.team);
  const env = view.environment.trim().toLowerCase();
  if (env === 'prod' || env === 'production') labels.push('Production');
  else if (view.environment) labels.push(view.environment);
  if (view.mine === '1') labels.push('My shifts');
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
