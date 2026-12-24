import Link from 'next/link';
import { useState, type MouseEvent, type ReactNode } from 'react';
import type { AssistantCitation, AssistantStatement } from './assistantChat';

/** Statements with a link to the record behind each one. */
export function AssistantStatements({
  statements,
  onOpen,
  after,
}: {
  statements: AssistantStatement[];
  onOpen?: (event: MouseEvent, citation: AssistantCitation) => void;
  after?: (statement: AssistantStatement) => ReactNode;
}) {
  return (
    <ul className="assistant-answer__statements">
      {statements.map((statement) => (
        <li key={statement.text}>
          {statement.text}{' '}
          {statement.citations.map((citation) =>
            citation.href ? (
              <Link key={citation.number} href={citation.href} className="assistant-answer__cite" title={citation.title || undefined} onClick={(event) => onOpen?.(event, citation)}>
                {citation.number}
              </Link>
            ) : (
              <span key={citation.number} className="assistant-answer__cite">
                {citation.number}
              </span>
            ),
          )}
          {after?.(statement)}
        </li>
      ))}
    </ul>
  );
}

type Rate = (rating: 'useful' | 'not_right', reason?: string) => Promise<boolean>;

/** The same two buttons under everything the assistant writes. */
export function AssistantFeedback({ onRate }: { onRate: Rate }) {
  const [rating, setRating] = useState<'' | 'useful' | 'not_right'>('');
  const [reason, setReason] = useState('');
  const [note, setNote] = useState('');

  const rate = async (next: 'useful' | 'not_right', why?: string) => {
    const before = rating;
    setRating(next);
    setNote('');
    const saved = await onRate(next, why);
    if (!saved) setRating(before);
    setNote(!saved ? 'Your feedback was not saved. Try again.' : next === 'useful' || why ? 'Thanks. Your feedback is saved.' : '');
  };

  return (
    <div className="assistant-answer__feedback">
      <button type="button" aria-pressed={rating === 'useful'} onClick={() => void rate('useful')}>
        Useful
      </button>
      <button type="button" aria-pressed={rating === 'not_right'} onClick={() => void rate('not_right')}>
        Not right
      </button>
      {rating === 'not_right' && !note ? (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (reason.trim()) void rate('not_right', reason.trim());
          }}
        >
          <input aria-label="What was wrong? (optional)" placeholder="What was wrong? (optional)" maxLength={300} value={reason} onChange={(event) => setReason(event.target.value)} />
          <button type="submit" disabled={!reason.trim()}>
            Send reason
          </button>
        </form>
      ) : null}
      <span role="status">{note}</span>
    </div>
  );
}
