import ScopedLink from './ScopedLink';
import type { ServiceSetupOptional, ServiceSetupStep } from '../lib/serviceSetup';

export default function ServiceSetupChecklist({
  serviceName,
  steps,
  optional = [],
}: {
  serviceName: string;
  steps: ServiceSetupStep[];
  optional?: ServiceSetupOptional[];
  /** @deprecated Duplicate of the next incomplete step action — ignored. */
  resumeHref?: string;
}) {
  const mandatory = steps.filter((step) => step.mandatory);
  const done = mandatory.filter((step) => step.done).length;
  const total = mandatory.length;
  const next = mandatory.find((step) => !step.done);
  const complete = Boolean(total) && done === total;
  const percent = total ? Math.round((done / total) * 100) : 0;
  const nextStepCopy = (() => {
    if (!next) return 'continue setup';
    if (next.key === 'owner') return 'assign an owner team';
    if (next.key === 'oncall' && next.actionLabel.toLowerCase().includes('owner')) return 'assign an owner team';
    const action = next.actionLabel.trim();
    return action ? `${action.charAt(0).toLowerCase()}${action.slice(1)}` : next.label.toLowerCase();
  })();
  return (
    <article className="ops-card ops-card--ready ops-ready" aria-label="Complete service setup">
      <h2>Complete service setup</h2>
      <p>
        {complete
          ? <><strong>{serviceName}</strong> has the required setup. Optional integrations stay separate.</>
          : <>Next step for <strong>{serviceName}</strong>: {nextStepCopy}.</>}
      </p>
      <div className="ops-ready__meter" role="status">
        <div className="ops-ready__meter-copy">
          <strong>{`${done} / ${total}`}</strong>
          <span>Required setup checks completed</span>
        </div>
        <div className="ops-ready__track" aria-hidden="true">
          <span style={{ width: `${percent}%` }} />
        </div>
      </div>
      <ol className="ops-ready__steps">
        {mandatory.map((step) => (
          <li key={step.key} className={step.done ? 'is-done' : undefined}>
            <span className="ops-ready__mark" aria-hidden="true">{step.done ? '●' : '○'}</span>
            <span>
              <strong>{step.label}</strong>
              <small>{step.done ? 'Done' : step.detail}</small>
            </span>
            {step.done ? null : (
              <ScopedLink href={step.href} className="ops-ready__action">{step.actionLabel}</ScopedLink>
            )}
          </li>
        ))}
      </ol>
      {optional.length ? (
        <details className="onboard-advanced ops-ready__optional">
          <summary>Optional integrations</summary>
          <ul>
            {optional.map((item) => (
              <li key={item.key}>
                <ScopedLink href={item.href}>{item.done ? item.label : `Add ${item.label}`}</ScopedLink>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </article>
  );
}
