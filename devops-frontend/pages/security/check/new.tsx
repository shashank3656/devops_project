import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, Field, LoadState, PageHead, StepFooter, Stepper, type LoadFailure } from '@infragate/ui';
import { CheckPage } from '../../../components/appCheck';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { addressProblem, answerError, type CheckOptions } from '../../../lib/appCheck';
import { queryText, vulnRequest } from '../../../lib/securityVuln';
import { useWorkspaceScope } from '../../../shared-ui/useWorkspaceScope';

const STEPS = [{ id: 'what', label: 'What to check' }, { id: 'confirm', label: 'Confirm' }];
const KIND_CHOICES = [
  { value: 'web', label: 'Web address', hint: 'Reads up to 50 public pages and their scripts, like a visitor.' },
  { value: 'code', label: 'Code', hint: 'Reads one repository: code, saved keys, setup files and packages.' },
  { value: 'api', label: 'API', hint: 'Compares your API file with what the API really answers.' },
  { value: 'cloud', label: 'Cloud', hint: 'Cloud accounts have their own page: Cloud scan.' },
];
const ENVIRONMENTS = [{ value: 'unknown', label: 'I do not know' }, { value: 'development', label: 'Development' }, { value: 'staging', label: 'Staging' }, { value: 'production', label: 'Production' }];

export default function StartCheckPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [options, setOptions] = useState<CheckOptions | null>(null);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [step, setStep] = useState('what');
  const [kind, setKind] = useState('web');
  const [project, setProject] = useState('');
  const [address, setAddress] = useState('');
  const [environment, setEnvironment] = useState('unknown');
  const [repo, setRepo] = useState('');
  const [newRepo, setNewRepo] = useState('');
  const [target, setTarget] = useState('');
  const [active, setActive] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setFailure(null);
    const answer = await vulnRequest(apiUrl, '/api/devops/checks/options').catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    if (answer.status !== 200) {
      setFailure({ label: 'the places you can check', status: answer.status || undefined, message: answerError(answer.body, 'request failed') });
      return;
    }
    setOptions(answer.body as unknown as CheckOptions);
  }, [apiUrl]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!options || !router.isReady) return;
    const wanted = queryText(router.query.kind);
    if (KIND_CHOICES.some((choice) => choice.value === wanted)) setKind(wanted);
    setTarget((now) => now || queryText(router.query.target_id));
    setRepo((now) => now || queryText(router.query.repo_id));
    setProject((now) => now || (options.projects.some((one) => String(one.id) === scope.projectId) ? scope.projectId : options.projects.length === 1 ? String(options.projects[0].id) : ''));
  }, [options, router.isReady, router.query, scope.projectId]);

  const repositories = options?.repositories.filter((one) => !project || String(one.project_id) === project) || [];
  const targets = options?.targets.filter((one) => !project || String(one.project_id) === project) || [];
  const chosenTarget = options?.targets.find((one) => String(one.id) === target);
  const chosenRepo = options?.repositories.find((one) => String(one.id) === repo);
  const place = kind === 'web' ? address.trim() : kind === 'api' ? chosenTarget?.address : chosenRepo?.name || newRepo.trim();

  const missing = () => {
    if (!project && !(kind === 'code' && chosenRepo) && !(kind === 'api' && chosenTarget)) return 'Choose a project.';
    if (kind === 'web') return addressProblem(address);
    if (kind === 'code' && !place) return 'Choose a repository.';
    if (kind === 'api' && !chosenTarget) return 'Choose the site of your API.';
    return '';
  };

  const next = () => {
    const problem = missing();
    setError(problem);
    if (!problem) setStep('confirm');
  };

  const start = async () => {
    setBusy(true);
    setError('');
    const answer = await vulnRequest(apiUrl, '/api/devops/checks', 'POST', {
      kind, project_id: Number(project), address, environment, repo_id: Number(repo) || 0, repository: repo ? '' : newRepo, target_id: kind === 'api' ? Number(target) : 0, active: kind === 'api' && active, confirmed,
    }).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    setBusy(false);
    if (answer.status !== 201) {
      setError(answerError(answer.body, 'The check could not be started. Try again.'));
      return;
    }
    void router.push(`/security/check/run?id=${answer.body.id}`);
  };

  return (
    <CheckPage title="Start a check">
      <PageHead eyebrow="Security" title="Start a check" subtitle="Check only what you own or may check." actions={<ButtonLink href="/security/check">Cancel</ButtonLink>} />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!options && !failure ? <Card aria-label="Start a check" loading /> : null}
      {options ? (
        <section className="portal-surface onboard-wizard">
          <Stepper steps={STEPS} current={step} onSelect={busy ? undefined : setStep} />
          <form
            className="app-check__form"
            noValidate
            onSubmit={(event) => {
              event.preventDefault();
              if (step === 'what') next();
              else void start();
            }}
          >
            {step === 'what' ? (
              <>
                <fieldset className="app-check__kinds">
                  <legend>What do you want to check?</legend>
                  {KIND_CHOICES.map((choice) => (
                    <label key={choice.value} className={kind === choice.value ? 'is-on' : undefined}>
                      <input type="radio" name="kind" value={choice.value} checked={kind === choice.value} onChange={() => { setKind(choice.value); setError(''); }} />
                      <span><strong>{choice.label}</strong><small>{choice.hint}</small></span>
                    </label>
                  ))}
                </fieldset>
                {kind === 'cloud' ? <p>Open <Link href="/security/cloud-scan">Cloud scan</Link> to check a cloud account.</p> : (
                  <div className="portal-form-grid">
                    <Field label="Project" required>
                      <select className="input" value={project} onChange={(event) => { setProject(event.target.value); setRepo(''); setTarget(''); }}>
                        <option value="">Choose a project</option>
                        {options.projects.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
                      </select>
                    </Field>
                    {kind === 'web' ? (
                      <>
                        <Field label="Web address" required hint="The public address of your site.">
                          <input className="input" type="url" inputMode="url" value={address} placeholder="https://shop.example.com" onChange={(event) => setAddress(event.target.value)} />
                        </Field>
                        <Field label="Environment" hint="Production is checked in the same careful way.">
                          <select className="input" value={environment} onChange={(event) => setEnvironment(event.target.value)}>
                            {ENVIRONMENTS.map((one) => <option key={one.value} value={one.value}>{one.label}</option>)}
                          </select>
                        </Field>
                      </>
                    ) : null}
                    {kind === 'code' ? (
                      <>
                        <Field label="Repository" required={!options.manager} hint={repositories.length ? undefined : 'No repository is connected to this project yet.'}>
                          <select className="input" value={repo} onChange={(event) => setRepo(event.target.value)}>
                            <option value="">Choose a repository</option>
                            {repositories.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
                          </select>
                        </Field>
                        {options.manager && !repo ? (
                          <Field label="Or add one" hint="The server must already be able to read it. To choose which ones it may read, connect GitHub in Places and settings.">
                            <input className="input" value={newRepo} placeholder="my-team/shop" onChange={(event) => setNewRepo(event.target.value)} />
                          </Field>
                        ) : null}
                      </>
                    ) : null}
                    {kind === 'api' ? (
                      <Field label="Site of the API" required hint={targets.length ? 'Add the API file of a site in Places and settings.' : 'Add the site in Places and settings first.'}>
                        <select className="input" value={target} onChange={(event) => setTarget(event.target.value)}>
                          <option value="">Choose a site</option>
                          {targets.map((one) => <option key={one.id} value={one.id}>{one.address}</option>)}
                        </select>
                      </Field>
                    ) : null}
                  </div>
                )}
              </>
            ) : (
              <>
                <h2>{place}</h2>
                <ul className="app-check__plan">
                  {kind === 'web' ? <><li>Up to 50 pages are read, two each second.</li><li>Nothing is filled in, sent or changed.</li></> : null}
                  {kind === 'code' ? <><li>The code is read on our server and deleted right after the check.</li><li>Nothing from the repository is run.</li></> : null}
                  {kind === 'api' ? <><li>The API file is read and its rules are checked.</li><li>Only when you choose the active test below, requests are sent. They only read.</li></> : null}
                  <li>{options.ai_on ? 'AI explains the five most serious problems. Keys and personal data are taken out before.' : 'AI is off, so you see the written advice of each rule.'}</li>
                  <li>You can stop the check at any time.</li>
                </ul>
                {kind === 'api' ? (
                  <Field look="check" label="Also test the running API (needs proof that the site is yours)">
                    <input type="checkbox" checked={active} onChange={(event) => setActive(event.target.checked)} />
                  </Field>
                ) : null}
                <Field look="check" label="I own this or may check it">
                  <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
                </Field>
              </>
            )}
            {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
            {kind === 'cloud' ? null : (
              <StepFooter steps={STEPS} current={step} onBack={() => setStep('what')} busy={busy}>
                <Button type="submit" look="primary" busy={busy} disabled={step === 'confirm' && !confirmed}>{step === 'what' ? 'Continue' : busy ? 'Starting…' : 'Start the check'}</Button>
              </StepFooter>
            )}
          </form>
        </section>
      ) : null}
    </CheckPage>
  );
}
