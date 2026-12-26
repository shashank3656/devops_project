import { exactTimeTitle, formatShortTime, type StatusLevel } from '@infragate/ui';

export interface AppCheck {
  id: number; project_id: number; target_id: number; repo_id: number; kind: string; level: string; place: string; state: string; percent: number; step: string; error: string;
  checked: string[] | null; not_checked: string[] | null; commit: string; package_scan_id: number; pr_number: number; stop_asked: boolean; trigger: string;
  created_at: string; started_at: string | null; finished_at: string | null; open_problems: number; serious_problems: number; service?: string;
}

export interface ProblemAI { explanation: string; impact: string; fix: string; code_change: string; likely_false_alarm: boolean; false_alarm_reason: string }

export interface Problem {
  id: number; project_id: number; place: string; service: string; kind: string; part: string; rule: string; title: string; severity: string; state: string; status: string; file: string; line: number;
  proof: string; why: string; fix: string; cwe: string; tool: string; owner: string; due_at: string | null; first_seen_at: string; last_seen_at: string; source_url: string; used_in_attacks: boolean;
  internet: string; live: string; has_fix: string; overdue: boolean; rank: number; reasons: string[] | null; ai: ProblemAI | null; helpful: number; wrong: number; last_check_id: number; target_id: number;
  package?: string; fixed_version?: string; dev_only?: boolean; direct?: boolean; incident?: { id: number; number: string; open: boolean } | null;
}

export interface CheckTarget {
  id: number; project_id: number; service_id: number; environment: string; address: string; host: string; owner: string; token: string; proof: string; proof_repo_id: number; proof_at: string | null; proof_until: string | null;
  hosts: string[] | null; paths: string[] | null; blocked_paths: string[] | null; speed: number; window_from: number; window_to: number;
}

export interface CheckRepository {
  id: number; project_id: number; name: string; provider: string; owner_team: string; service_id: number; service: string; facts: { languages?: string[]; frameworks?: string[] } | null; pr_checks: boolean; pr_block: boolean; with_app: boolean;
  suggested_service_id: number; suggested_service: string; suggested_owner: string;
}

export interface CheckOptions {
  repositories: CheckRepository[]; targets: CheckTarget[]; projects: { id: number; name: string }[]; manager: boolean; github_app: boolean; ai_on: boolean; secrets_ready: boolean;
}

export const PARTS: Record<string, string> = { web: 'Frontend', api: 'API', code: 'Backend code', secret: 'Saved keys', config: 'Setup files', packages: 'Packages' };
export const KINDS: Record<string, string> = { web: 'Web address', code: 'Code', api: 'API', imported: 'Result from a build' };
const STATES: Record<string, string> = { queued: 'Waiting', running: 'Running', done: 'Finished', stopped: 'Stopped', failed: 'Failed' };
const PROBLEM_STATES: Record<string, string> = { proven: 'Proven', review: 'Needs a look', likely_false: 'May be a false alarm' };

export const partName = (part: string) => PARTS[part] || 'Other';
export const kindName = (kind: string) => KINDS[kind] || 'Check';
export const proofName = (state: string) => PROBLEM_STATES[state] || 'Needs a look';
export const isOpenCheck = (check?: Pick<AppCheck, 'state'> | null) => check?.state === 'queued' || check?.state === 'running';

/** A finished check that missed something is never shown as a clean result. */
export function checkState(check: Pick<AppCheck, 'state' | 'not_checked' | 'stop_asked'>): { level: StatusLevel; text: string } {
  if (isOpenCheck(check) && check.stop_asked) return { level: 'info', text: 'Stopping' };
  if (check.state === 'done') return check.not_checked?.length ? { level: 'warning', text: 'Finished, not everything was checked' } : { level: 'healthy', text: STATES.done };
  return { level: check.state === 'failed' ? 'critical' : check.state === 'stopped' ? 'unknown' : 'info', text: STATES[check.state] || 'Unknown' };
}

export function resultWords(check: Pick<AppCheck, 'state' | 'open_problems' | 'serious_problems' | 'not_checked'>): string {
  if (check.state === 'queued') return 'Not started yet';
  if (check.state === 'running') return 'Results appear when it is done';
  if (check.open_problems > 0) return `${check.open_problems} open, ${check.serious_problems} serious`;
  if (check.state === 'done') return check.not_checked?.length ? 'Nothing found in what was checked' : 'No open problems';
  return 'No result';
}

export function severityLevel(severity: string): StatusLevel {
  return severity === 'critical' || severity === 'high' ? 'critical' : severity === 'medium' ? 'warning' : severity === 'low' ? 'info' : 'unknown';
}

export const severityName = (severity: string) => ({ critical: 'Critical', high: 'High', medium: 'Medium', low: 'Low' })[severity] || 'Unknown';
export const openProblem = (problem: Pick<Problem, 'status'>) => ['open', 'acknowledged', 'in_remediation', 'pending_verification', ''].includes(problem.status);
export const whereIs = (problem: Pick<Problem, 'file' | 'line' | 'place'>) => (problem.file ? `${problem.file}${problem.line ? `:${problem.line}` : ''}` : problem.place || 'Unknown');

export interface ProblemFilters { words: string; part: string; state: string }

export function problemMatches(problem: Problem, filters: ProblemFilters): boolean {
  const oneOf = (list: string, value: string) => !list || list.split(',').includes(value);
  const words = filters.words.trim().toLowerCase();
  return oneOf(filters.part, problem.part) && oneOf(filters.state, problem.state || 'review')
    && (!words || [problem.title, problem.file, problem.place, problem.owner, problem.service, problem.rule].some((text) => (text || '').toLowerCase().includes(words)));
}

/** What a person must do before a check of this site may start, or an empty text. */
export function addressProblem(address: string): string {
  const text = address.trim();
  if (!text) return 'Enter the address of your site.';
  const full = /^https?:\/\//i.test(text) ? text : `https://${text}`;
  if (!URL.canParse(full) || !new URL(full).hostname.includes('.')) return 'Enter an address like https://shop.example.com.';
  return '';
}

export const lines = (value: string) => value.split('\n').map((line) => line.trim()).filter(Boolean);
export const shortTime = (value?: string | null, empty = 'Unknown') => (value ? { text: formatShortTime(value), title: exactTimeTitle(value) } : { text: empty, title: undefined });
export const answerError = (body: Record<string, unknown>, fallback: string) => (typeof body.error === 'string' && body.error ? body.error : fallback);

// ---- one app, one fix ----

/** One thing to do. It can solve many problems: one update of a package, or one key that is saved in three files. */
export interface Fix {
  key: string; title: string; detail: string; severity: string; problems: Problem[]; open: boolean;
  incident: Problem['incident']; /** Somebody can use it from outside now, so people should be called together. */ suggested: boolean;
}

export type FixView = 'now' | 'later' | 'incidents' | 'closed';

const RANK = ['critical', 'high', 'medium', 'low'];
const rankOf = (severity: string) => (RANK.includes(severity) ? RANK.indexOf(severity) : RANK.length);
// The parts of a version. The text after "-" belongs to an early version, which comes before the final one.
const numbersOf = (version: string) => {
  const [, numbers, early] = /^v?(\d+(?:\.\d+)*)(?:-([\w.-]+))?(?:\+.*)?$/.exec(version) || [];
  return numbers ? { numbers: numbers.split('.').map(Number), early: early || '' } : null;
};

/** The highest version, or nothing when one is unknown or can't be compared. */
export function highestVersion(versions: string[]): string {
  if (!versions.length || versions.some((one) => !numbersOf(one))) return '';
  return versions.reduce((best, one) => {
    const [a, b] = [numbersOf(best), numbersOf(one)];
    if (!a || !b) return best;
    for (let i = 0; i < Math.max(a.numbers.length, b.numbers.length); i += 1) {
      const [left, right] = [a.numbers[i] || 0, b.numbers[i] || 0];
      if (left !== right) return left > right ? best : one;
    }
    if (!a.early || !b.early) return a.early ? one : best;
    return a.early >= b.early ? best : one;
  });
}

const usableNow = (problem: Problem) => openProblem(problem) && !problem.dev_only && problem.severity === 'critical' && problem.state === 'proven' && (problem.used_in_attacks || problem.internet === 'yes');

function detailOf(problems: Problem[]): string {
  const first = problems[0];
  if (!first.package) return problems.length === 1 ? whereIs(first) : `In ${problems.length} places`;
  const version = highestVersion(problems.map((one) => one.fixed_version || ''));
  const many = problems.length === 1 ? '1 known weakness' : `${problems.length} known weaknesses`;
  return `${many} in ${first.file || first.place}. ${version ? `Version ${version} or later solves ${problems.length === 1 ? 'it' : 'all of them'}.` : 'Not every weakness has a known fixed version.'}`;
}

/** Puts problems together that one action solves. The order of the list stays: the first to fix is on top. */
export function fixesOf(problems: Problem[]): Fix[] {
  const groups = new Map<string, Problem[]>();
  for (const problem of problems) {
    const same = problem.package ? ['package', problem.package, problem.file] : [problem.rule, problem.title];
    const key = [openProblem(problem) ? 'open' : 'closed', problem.project_id, problem.place, ...same].join('|');
    groups.set(key, [...(groups.get(key) || []), problem]);
  }
  return [...groups].map(([key, list]) => {
    const incidents = list.flatMap((one) => (one.incident ? [one.incident] : []));
    const incident = incidents.find((one) => one.open) || incidents[0] || null;
    return {
      key, problems: list, open: openProblem(list[0]), incident, detail: detailOf(list),
      title: list[0].package ? `Update ${list[0].package}` : list[0].title,
      severity: list.reduce((worst, one) => (rankOf(one.severity) < rankOf(worst) ? one.severity : worst), list[0].severity),
      suggested: !incident?.open && list.some(usableNow),
    };
  });
}

export function inView(fix: Fix, view: FixView): boolean {
  if (view === 'closed') return !fix.open;
  if (view === 'incidents') return fix.open && Boolean(fix.incident?.open);
  return fix.open && (view === 'now') === (rankOf(fix.severity) < 2);
}

export interface CheckedApp { key: string; name: string; places: string[]; now: number; later: number; incidents: number; /** The newest check of each place and kind, the newest first. */ last: AppCheck[] }

/** Finds the app of a place. A site and a repository of the same service are one app. */
export function appFinder(checks: AppCheck[], problems: Problem[]): (row: { project_id: number; place: string }) => { key: string; name: string } {
  const services = new Map<string, string>();
  for (const row of [...checks, ...problems]) if (row.service) services.set(`${row.project_id}|${row.place}`, row.service);
  return (row) => {
    const service = services.get(`${row.project_id}|${row.place}`);
    return { key: `${row.project_id}|${service ? `service ${service}` : row.place}`, name: service || row.place || 'Unknown' };
  };
}

/** Every app that was checked or has a problem, the one that needs help most first. */
export function appsOf(checks: AppCheck[], problems: Problem[]): CheckedApp[] {
  const find = appFinder(checks, problems);
  const apps = new Map<string, CheckedApp>();
  const at = (row: { project_id: number; place: string }) => {
    const { key, name } = find(row);
    const app = apps.get(key) || { key, name, places: [], now: 0, later: 0, incidents: 0, last: [] };
    if (row.place && !app.places.includes(row.place)) app.places.push(row.place);
    apps.set(key, app);
    return app;
  };
  for (const check of [...checks].sort((a, b) => b.id - a.id)) {
    const app = at(check);
    if (!app.last.some((one) => one.place === check.place && one.kind === check.kind)) app.last.push(check);
  }
  for (const problem of problems) at(problem);
  for (const fix of fixesOf(problems)) {
    const app = at(fix.problems[0]);
    if (inView(fix, 'now')) app.now += 1;
    if (inView(fix, 'later')) app.later += 1;
    if (inView(fix, 'incidents')) app.incidents += 1;
  }
  return [...apps.values()].sort((a, b) => b.now - a.now || b.later - a.later || a.name.localeCompare(b.name));
}

/** An app without a finished check is never called clean. */
export function appState(app: Pick<CheckedApp, 'now' | 'later' | 'last'>): { level: StatusLevel; text: string } {
  if (app.last.some(isOpenCheck)) return { level: 'info', text: 'Checking now' };
  if (app.now) return { level: 'critical', text: `${app.now} to fix now` };
  if (app.later) return { level: 'warning', text: `${app.later} to fix later` };
  if (!app.last.length) return { level: 'unknown', text: 'Not checked yet' };
  if (app.last.some((one) => one.state !== 'done')) return { level: 'unknown', text: 'The last check did not finish' };
  return app.last.some((one) => one.not_checked?.length) ? { level: 'unknown', text: 'Nothing found in what was checked' } : { level: 'healthy', text: 'No open problems' };
}

/** The incident form with the facts filled in. What was found is not copied, because it can show a part of a key. */
export function incidentHref(fix: Pick<Fix, 'title' | 'problems'>, back: string): string {
  const [first] = fix.problems;
  const places = [...new Set(fix.problems.map(whereIs))];
  const notes = [`App: ${first.service || first.place}`, `Where: ${places.slice(0, 5).join(', ')}${places.length > 5 ? ` and ${places.length - 5} more` : ''}`, first.fix ? `What to do: ${first.fix.slice(0, 400)}` : ''].filter(Boolean).join('\n');
  const query = new URLSearchParams({ summary: `${fix.title} (${first.service || first.place})`.slice(0, 200), notes, problem_ids: fix.problems.slice(0, 100).map((one) => one.id).join(','), return: back });
  if (first.project_id) query.set('project_id', String(first.project_id));
  if (first.service) query.set('service', first.service);
  return `/incidents/new?${query}`;
}

export interface AttackRoute { app: string; steps: { id: number; title: string; place: string; why: string }[]; words: string }

/** The command that updates a package, or '' when we don't know one that surely works. */
export function updateCommand(problem: Problem) {
  const { package: name = '', fixed_version: version = '', file = '' } = problem;
  if (!/^[\w@./~+-]+$/.test(name) || !/^v?\d[\w.+-]*$/.test(version)) return '';
  const base = file.split('/').pop() || '';
  const folder = file.includes('/') ? file.slice(0, file.lastIndexOf('/')) : '';
  const go = folder && /^[\w./-]+$/.test(folder) ? `cd ${folder} && ` : '';
  if (folder && !go) return '';
  if (base === 'go.mod' || base === 'go.sum') return `${go}go get ${name}@v${version.replace(/^v/, '')} && go mod tidy`;
  if (base === 'package-lock.json' || base === 'package.json') return `${go}${problem.direct ? `npm install ${problem.dev_only ? '--save-dev ' : ''}${name}@${version}` : `npm update ${name}`}`;
  return '';
}
