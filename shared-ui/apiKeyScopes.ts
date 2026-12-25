/** What an API key may do. The API accepts these two scopes only, so a person picks and never types them. */
export const API_KEY_CHOICES = [
  { value: 'request:create,history:read', label: 'Create requests and read history', hint: 'For a pipeline that raises requests and follows them.' },
  { value: 'request:create', label: 'Create requests', hint: 'For a job that only raises requests. It cannot read the history list.' },
  { value: 'history:read', label: 'Read request history', hint: 'For a report or dashboard. It cannot raise a new request.' },
] as const;

const names = (scopes: string) => scopes.split(',').map((scope) => scope.trim()).filter(Boolean).sort().join(',');

/** A saved key in words. An older key may hold typed text, which is shown as it is. */
export function apiKeyAccess(scopes: string): string {
  return API_KEY_CHOICES.find((choice) => names(choice.value) === names(scopes || ''))?.label || (scopes ? `Not recognised: ${scopes}` : 'Unknown');
}
