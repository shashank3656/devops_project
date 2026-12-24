import { evidenceStateLabel, evidenceStateTone, riskLabel, riskTone, type ApprovalEvidenceData } from '../lib/approvalEvidence';

/** Risk level with the rules behind it, then one card for each kind of evidence. */
export default function ApprovalEvidence({ evidence }: { evidence: ApprovalEvidenceData }) {
  const { risk, cards } = evidence;
  const reasons = [...risk.reasons, ...risk.missing];
  return (
    <section className="approval-evidence" aria-label="Evidence">
      <div className="approval-evidence__risk">
        <span className={`ig-chip ig-chip--${riskTone(risk.level)}`}>{riskLabel(risk.level)}</span>
        {reasons.length ? (
          <ul>
            {reasons.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        ) : (
          <p>The plan and policy checks are in, and no rule raised the risk.</p>
        )}
      </div>
      <div className="approval-evidence__cards">
        {cards.map((card) => (
          <article key={card.key} id={`evidence-${card.key}`} tabIndex={-1} className="approval-evidence__card">
            <header>
              <h3>{card.title}</h3>
              <span className={`ig-chip ig-chip--${evidenceStateTone(card.state)}`}>{evidenceStateLabel(card.state)}</span>
            </header>
            <p>{card.summary}</p>
            {card.details.length ? (
              <ul>
                {card.details.map((detail, index) => (
                  <li key={`${index}-${detail}`}>{detail}</li>
                ))}
              </ul>
            ) : null}
          </article>
        ))}
      </div>
    </section>
  );
}
