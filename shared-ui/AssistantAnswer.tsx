import Link from 'next/link';
import { useState } from 'react';
import type { AssistantReply } from './assistantChat';

interface AssistantAnswerProps {
  reply: AssistantReply;
  onOpen: () => void;
  onRate: (rating: 'useful' | 'not_right', reason?: string) => Promise<boolean>;
}

/** One answer: what the records say, where each statement comes from, and what is not known. */
export default function AssistantAnswer({ reply, onOpen, onRate }: AssistantAnswerProps) {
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
    <div className="assistant-answer">
      {reply.notice ? <p className="assistant-answer__notice">{reply.notice}</p> : null}
      {reply.statements.length > 0 ? (
        <ul className="assistant-answer__statements">
          {reply.statements.map((statement) => (
            <li key={statement.text}>
              {statement.text}{' '}
              {statement.citations.map((citation) =>
                citation.href ? (
                  <Link key={citation.number} href={citation.href} className="assistant-answer__cite" title={citation.title || undefined} onClick={onOpen}>
                    {citation.number}
                  </Link>
                ) : (
                  <span key={citation.number} className="assistant-answer__cite">
                    {citation.number}
                  </span>
                ),
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {reply.unknowns.length > 0 ? (
        <div className="assistant-answer__unknowns">
          <strong>Not known</strong>
          <ul>
            {reply.unknowns.map((text) => (
              <li key={text}>{text}</li>
            ))}
          </ul>
        </div>
      ) : null}
      {reply.links.length > 0 ? (
        <div className="portal-assistant__actions">
          {reply.links.map((link) => (
            <Link key={link.href} href={link.href} className="portal-assistant__link" onClick={onOpen}>
              {link.label}
            </Link>
          ))}
        </div>
      ) : null}
      {reply.answerId > 0 && reply.mode !== 'refused' ? (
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
      ) : null}
    </div>
  );
}
