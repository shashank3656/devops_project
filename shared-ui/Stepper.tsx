import { useEffect, useRef, type ReactNode } from 'react';

export interface StepperStep {
  id: string;
  label: string;
}

/**
 * The step bar of a form with several steps. Give `onSelect` to let people go back to a finished step.
 * `finished` marks every step done. After a step changes, the bar is in view and Tab goes to the new fields.
 */
export default function Stepper({
  steps,
  current,
  finished = false,
  onSelect,
}: {
  steps: readonly StepperStep[];
  current: string;
  finished?: boolean;
  onSelect?: (id: string) => void;
}) {
  const currentIndex = finished ? steps.length : Math.max(0, steps.findIndex((step) => step.id === current));
  const list = useRef<HTMLOListElement>(null);
  const shown = useRef(current);

  useEffect(() => {
    if (shown.current === current) return;
    shown.current = current;
    list.current?.focus({ preventScroll: true });
    if ((list.current?.getBoundingClientRect().top || 0) < 80) list.current?.scrollIntoView({ block: 'center' });
  }, [current]);

  return (
    <ol ref={list} tabIndex={-1} className="ig-stepper" aria-label="Progress">
      {steps.map((step, index) => {
        const state = index < currentIndex ? 'done' : index === currentIndex ? 'current' : 'todo';
        const marker = state === 'done' ? '✓' : String(index + 1);
        const content = (
          <>
            <span className="ig-stepper__marker" aria-hidden>
              {marker}
            </span>
            <span className="ig-stepper__label">{step.label}</span>
          </>
        );
        return (
          <li
            key={step.id}
            className={`ig-stepper__step ig-stepper__step--${state}`}
            aria-current={state === 'current' ? 'step' : undefined}
          >
            {state === 'done' && onSelect ? (
              <button type="button" className="ig-stepper__button" onClick={() => onSelect(step.id)}>
                {content}
              </button>
            ) : (
              <span className="ig-stepper__button">{content}</span>
            )}
          </li>
        );
      })}
    </ol>
  );
}

/**
 * The end of every step: Back on the left, then "Step 2 of 4" and the buttons, the main one last.
 * Leave `onBack` out where there is nothing to go back to. Cancel belongs in the page header.
 */
export function StepFooter({ steps, current, onBack, busy, children }: { steps: readonly StepperStep[]; current: string; onBack?: () => void; busy?: boolean; children: ReactNode }) {
  const index = Math.max(0, steps.findIndex((step) => step.id === current));
  return (
    <div className="onboard-footer">
      {onBack && index > 0 ? (
        <button type="button" className="btn btn-secondary" onClick={onBack} disabled={busy}>
          Back
        </button>
      ) : null}
      <span className="onboard-progress">
        Step {index + 1} of {steps.length}
      </span>
      {children}
    </div>
  );
}
