import { useState, type FormEvent } from 'react';
import Link from 'next/link';
import { Button, ButtonLink, Card, Field } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { sessionAuthHeaders } from '../lib/portalAccess';

export type DescribedField = { id: string; label: string; value: string; shown: string; from: 'text' | 'template' | 'policy'; why: string };
type Described = {
  matched: boolean;
  title: string;
  fields: DescribedField[];
  questions: { id: string; text: string }[];
  existing: { title: string; meta: string; href: string }[];
  notice: string;
};

const SOURCE = { text: 'Your words', template: 'Template', policy: 'Policy' };

/** Fills the request form from a description (SHA-83). Nothing is saved or raised here. */
export default function DescribeRequest({ projectId, onFill }: { projectId: string; onFill: (fields: DescribedField[]) => void }) {
  const apiUrl = useApiUrl();
  const [text, setText] = useState('');
  const [reading, setReading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<Described | null>(null);

  async function describe(event: FormEvent) {
    event.preventDefault();
    if (reading || !text.trim()) return;
    setReading(true);
    setError('');
    setResult(null);
    try {
      const response = await fetch(`${apiUrl}/api/requests/describe`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...sessionAuthHeaders() },
        body: JSON.stringify({ text, project_id: Number(projectId) || 0 }),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok || !body?.described) {
        setError(typeof body?.error === 'string' && body.error ? body.error : 'Your description could not be read. Fill in the form below.');
        return;
      }
      setResult(body.described);
      if (body.described.matched) onFill(body.described.fields);
    } catch {
      setError('No answer came back. Fill in the form below.');
    } finally {
      setReading(false);
    }
  }

  return (
    <Card className="describe-request" aria-label="Describe what you need">
      <form onSubmit={describe}>
        <Field htmlFor="describe-text" label="Describe what you need in your own words" />
        <textarea
          id="describe-text"
          className="input"
          rows={3}
          maxLength={1500}
          value={text}
          onChange={(event) => setText(event.target.value)}
          placeholder="For example: a Postgres database for customer invoices, in production"
          aria-describedby="describe-hint"
        />
        <p className="access-hint" id="describe-hint">This fills in the form below. Nothing is raised until you press Raise request. Leave out passwords and keys.</p>
        <Button type="submit" disabled={reading || !text.trim()}>{reading ? 'Reading…' : 'Fill in the form'}</Button>
        <ButtonLink href="#request-form" look="ghost">Use the normal form</ButtonLink>
      </form>
      {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
      <div role="status">
        {result && !result.matched ? (
          <p>{result.questions[0]?.text || 'No approved template matches this.'} <Link href="#request-form">Choose from the templates</Link></p>
        ) : null}
        {result?.matched ? (
          <>
            <h2>{result.title}</h2>
            <p className="access-hint">{result.notice}</p>
            <dl className="describe-request__fields">
              {result.fields.map((field) => (
                <div key={field.id}>
                  <dt>{field.label}</dt>
                  <dd>
                    <strong>{field.shown}</strong>
                    <span><span className="describe-request__source">{SOURCE[field.from]}</span> {field.why}</span>
                  </dd>
                </div>
              ))}
            </dl>
            {result.questions.length ? (
              <>
                <h3>Still needed from you</h3>
                <ul>{result.questions.map((question) => <li key={question.id}>{question.text}</li>)}</ul>
              </>
            ) : null}
            {result.existing.length ? (
              <>
                <h3>You may already have this</h3>
                <ul>{result.existing.map((item) => <li key={item.href}><Link href={item.href}>{item.title}</Link> {item.meta}</li>)}</ul>
              </>
            ) : null}
          </>
        ) : null}
      </div>
    </Card>
  );
}
