import { useCallback, useEffect, useState } from 'react';
import { Button, Card, Field } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { answerError } from '../lib/appCheck';
import { asRows, vulnRequest } from '../lib/securityVuln';

interface Area { id: string; label: string; hint: string; uses_code: boolean; enabled: boolean; allow_source_code: boolean; monthly_limit: number; used_this_month: number; tokens_this_month: number; cost_this_month: number | null }

/** Where AI may be used, with a limit for each area. */
export default function AIAreas() {
  const apiUrl = useApiUrl();
  const [areas, setAreas] = useState<Area[] | null>(null);
  const [model, setModel] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState('');

  const call = useCallback(async (body?: unknown) => {
    const answer = await vulnRequest(apiUrl, '/api/devops/ai/settings', body ? 'PUT' : 'GET', body).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    if (answer.status !== 200) {
      setError(answerError(answer.body, 'The AI settings could not be loaded. Try again.'));
      return false;
    }
    setError('');
    setAreas(asRows<Area>(answer.body.areas));
    setModel(answer.body.connected ? `${answer.body.model} (${answer.body.provider})` : '');
    return true;
  }, [apiUrl]);

  useEffect(() => {
    void call();
  }, [call]);

  const change = (id: string, part: Partial<Area>) => setAreas((now) => now?.map((area) => (area.id === id ? { ...area, ...part } : area)) || null);
  const save = async (area: Area) => {
    setBusy(area.id);
    setNotice('');
    if (await call({ area: area.id, enabled: area.enabled, allow_source_code: area.allow_source_code, monthly_limit: area.monthly_limit })) setNotice(`${area.label}: saved.`);
    setBusy('');
  };

  return (
    <Card aria-labelledby="ai-areas" loading={!areas && !error} error={!areas && error ? error : undefined}>
      <h2 id="ai-areas" className="portal-surface__title">Where AI may be used</h2>
      <p className="alert-hint">{model ? `Model: ${model}. ` : 'No model key is set on the server, so nothing is sent. '}Keys, passwords and email addresses are taken out before anything is sent. AI only advises. It never closes, approves or changes anything.</p>
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice}</p> : null}
      <ul className="ai-areas">
        {areas?.map((area) => (
          <li key={area.id}>
            <div>
              <h3>{area.label}</h3>
              <p>{area.hint}</p>
              <small>{area.used_this_month} of {area.monthly_limit} uses this month. Cost: {area.cost_this_month === null ? 'unknown' : `$${area.cost_this_month.toFixed(2)}`}.</small>
            </div>
            <div className="ai-areas__form">
              <Field look="check" label="On"><input type="checkbox" checked={area.enabled} onChange={(event) => change(area.id, { enabled: event.target.checked })} /></Field>
              {area.uses_code ? <Field look="check" label="May see lines of code"><input type="checkbox" checked={area.allow_source_code} disabled={!area.enabled} onChange={(event) => change(area.id, { allow_source_code: event.target.checked })} /></Field> : null}
              <Field label="Uses a month"><input className="input" type="number" min={1} max={1000000} value={area.monthly_limit} onChange={(event) => change(area.id, { monthly_limit: Number(event.target.value) })} /></Field>
              <Button small busy={busy === area.id} disabled={busy !== ''} aria-label={`Save ${area.label}`} onClick={() => void save(area)}>Save</Button>
            </div>
          </li>
        ))}
      </ul>
    </Card>
  );
}
