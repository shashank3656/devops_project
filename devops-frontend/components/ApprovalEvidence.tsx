import { EvidenceCard } from '@infragate/ui';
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
          <EvidenceCard key={card.key} id={`evidence-${card.key}`} title={card.title} state={evidenceStateLabel(card.state)} tone={evidenceStateTone(card.state)} summary={card.summary} details={card.details} />
        ))}
      </div>
    </section>
  );
}
