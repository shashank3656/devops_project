import Link from 'next/link';
import type { AssistantReply } from './assistantChat';
import { AssistantFeedback, AssistantStatements } from './AssistantParts';

interface AssistantAnswerProps {
  reply: AssistantReply;
  onOpen: () => void;
  onRate: (rating: 'useful' | 'not_right', reason?: string) => Promise<boolean>;
}

/** One answer: what the records say, where each statement comes from, and what is not known. */
export default function AssistantAnswer({ reply, onOpen, onRate }: AssistantAnswerProps) {
  return (
    <div className="assistant-answer">
      {reply.notice ? <p className="assistant-answer__notice">{reply.notice}</p> : null}
      {reply.statements.length > 0 ? <AssistantStatements statements={reply.statements} onOpen={onOpen} /> : null}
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
      {reply.answerId > 0 && reply.mode !== 'refused' ? <AssistantFeedback onRate={onRate} /> : null}
    </div>
  );
}
