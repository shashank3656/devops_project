import type { SavedView } from '@infragate/ui';
import {
  OPERATIONS_VIEW_PRESETS,
  isOperationalPresetActive,
  toggleOperationalPreset,
  type OperationalView,
} from '../lib/operationalViews';

/** Separate toggle chips for My team / prod / Unassigned (and Mine on incident/change pages) (SHA-52 / SHA-58). */
export default function OperationalViewToggles({
  current,
  onChange,
  label = 'Filters',
  presets = OPERATIONS_VIEW_PRESETS,
}: {
  current: OperationalView;
  onChange: (next: OperationalView) => void;
  label?: string;
  presets?: SavedView<OperationalView>[];
}) {
  return (
    <div className="ig-views" role="group" aria-label="Operational filters">
      <span className="ig-views__label">{label}</span>
      {presets.map((preset) => {
        const active = isOperationalPresetActive(current, preset.filters);
        return (
          <span key={preset.name} className={`ig-views__chip${active ? ' is-active' : ''}`}>
            <button
              type="button"
              className="ig-views__apply"
              aria-pressed={active}
              onClick={() => onChange(toggleOperationalPreset(current, preset.filters))}
            >
              {preset.name}
            </button>
          </span>
        );
      })}
    </div>
  );
}
