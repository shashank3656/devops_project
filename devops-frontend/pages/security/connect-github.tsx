import { useRouter } from 'next/router';
import { useEffect, useRef, useState } from 'react';
import { ButtonLink, Card, PageHead } from '@infragate/ui';
import { CheckPage } from '../../components/appCheck';
import { useApiUrl } from '../../context/ApiUrlContext';
import { answerError } from '../../lib/appCheck';
import { queryText, vulnRequest } from '../../lib/securityVuln';

/** GitHub sends the person back here after they chose their repositories. */
export default function ConnectGitHubPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const sent = useRef(false);
  const [names, setNames] = useState<string[] | null>(null);
  const [others, setOthers] = useState<string[]>([]);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!router.isReady || sent.current) return;
    sent.current = true;
    const [installation, state, code] = [queryText(router.query.installation_id), queryText(router.query.state), queryText(router.query.code)];
    if (!installation || !state) {
      setError('This page opens after you choose repositories on GitHub. Start in Places and settings.');
      return;
    }
    // The one-time values are taken out of the address, so they do not stay in the history.
    window.history.replaceState(window.history.state, '', '/security/connect-github');
    void vulnRequest(apiUrl, '/api/devops/github-app/finish', 'POST', { installation_id: Number(installation), state, code }).then((answer) => {
      if (answer.status !== 200) setError(answerError(answer.body, 'GitHub could not be connected. Start again.'));
      else {
        setNames((answer.body.repositories as string[] | null) || []);
        setOthers((answer.body.in_other_projects as string[] | null) || []);
      }
    }).catch(() => setError('GitHub could not be connected. Start again.'));
  }, [apiUrl, router.isReady, router.query]);

  return (
    <CheckPage title="Connect GitHub">
      <PageHead eyebrow="Security" title="Connect GitHub" subtitle="Only the repositories that you chose can be read." />
      {error ? <Card aria-label="Connection"><p className="alert alert-error" role="alert">{error}</p><ButtonLink look="primary" href="/security/check/setup">Places and settings</ButtonLink></Card> : null}
      {!error && !names ? <Card aria-label="Connection"><p role="status">Connecting…</p></Card> : null}
      {names ? (
        <Card aria-labelledby="connected">
          <h2 className="portal-surface__title" id="connected">{names.length === 1 ? '1 repository is connected' : `${names.length} repositories are connected`}</h2>
          <ul>{names.map((name) => <li key={name}>{name}</li>)}</ul>
          {others.length ? <p>These belong to another project and were not changed: {others.join(', ')}.</p> : null}
          <div className="portal-form-actions"><ButtonLink look="primary" href="/security/check/new?kind=code">Check a repository</ButtonLink><ButtonLink href="/security/check/setup">Places and settings</ButtonLink></div>
        </Card>
      ) : null}
    </CheckPage>
  );
}
