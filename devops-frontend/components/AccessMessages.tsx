import { Button, Card, Field } from '@infragate/ui';
import { useState } from 'react';
import { When } from './appCheck';
import { usePlatform } from '../lib/usePlatform';

export interface AccessMessage { id: string; at: string; action: string; detail: string }
const WHO: Record<string, string> = { question: 'The DevOps team asks', answer: 'You answered', reply: 'Reply to your request' };

/** Questions and replies about one request, shown to the person who asked for the access. */
export default function AccessMessages({ id, title, waiting, messages, onSent }: { id: string; title: string; waiting: boolean; messages: AccessMessage[]; onSent: () => void }) {
  const { send, busy, error } = usePlatform<null>('', '');
  const [text, setText] = useState('');
  return (
    <Card aria-label={`Messages about ${title}`}>
      <h2 className="portal-surface__title">Messages about {title}</h2>
      <ul className="sre-monitor-list">{messages.map((one) => <li key={one.id}><strong>{WHO[one.action]}</strong><span>{one.detail} <When value={one.at} /></span></li>)}</ul>
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {waiting && messages[messages.length - 1]?.action === 'question' ? (
        <form onSubmit={(event) => { event.preventDefault(); void send('answer', `/api/devops/iam/access-requests/${id}/answer`, { text }).then((ok) => { if (ok) { setText(''); onSent(); } }); }}>
          <Field label="Your answer" required><textarea className="input" required rows={3} maxLength={1000} value={text} onChange={(event) => setText(event.target.value)} /></Field>
          <Button type="submit" busy={busy === 'answer'} disabled={busy !== ''}>Send the answer</Button>
        </form>
      ) : null}
    </Card>
  );
}
export const messagesOf = (timeline?: AccessMessage[]) => (timeline || []).filter((one) => one.action in WHO && one.detail);
