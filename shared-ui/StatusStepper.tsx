export interface StatusStepperStep {
  id: string;
  label: string;
  detail?: string;
}

export default function StatusStepper({
  steps,
  current,
  nextHint,
  label = 'Lifecycle',
}: {
  steps: StatusStepperStep[];
  current: string;
  nextHint?: string;
  label?: string;
}) {
  const currentIndex = Math.max(
    0,
    steps.findIndex((step) => step.id === current || normalize(step.id) === normalize(current)),
  );

  return (
    <div className="ig-status-stepper">
      <ol className="ig-status-stepper__list" aria-label={label}>
        {steps.map((step, index) => {
          const state = index < currentIndex ? 'done' : index === currentIndex ? 'current' : 'todo';
          return (
            <li
              key={step.id}
              className={`ig-status-stepper__step ig-status-stepper__step--${state}`}
              aria-current={state === 'current' ? 'step' : undefined}
            >
              <span className="ig-status-stepper__marker" aria-hidden>
                {state === 'done' ? '✓' : index + 1}
              </span>
              <span className="ig-status-stepper__label">{step.label}</span>
              {state === 'current' && step.detail ? (
                <span className="ig-status-stepper__detail">{step.detail}</span>
              ) : null}
            </li>
          );
        })}
      </ol>
      {nextHint ? <p className="ig-status-stepper__next">{nextHint}</p> : null}
    </div>
  );
}

function normalize(value: string): string {
  return value.trim().toLowerCase();
}
