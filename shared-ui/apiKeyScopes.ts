/** What an API key may do. The API accepts these scopes only, so a person ticks and never types them. */
export const API_KEY_CHOICES = [
  { value: 'request:create', label: 'Create requests', hint: 'For a pipeline or job that raises requests.' },
  { value: 'history:read', label: 'Read request history', hint: 'For a report, a dashboard, or a job that follows its requests.' },
] as const;

export type ApiKeyScope = (typeof API_KEY_CHOICES)[number]['value'];

/** A saved key in words. An older key may hold typed text, which is shown as it is. */
export function apiKeyAccess(scopes: string): string {
  const held = (scopes || '').split(',').map((scope) => scope.trim()).filter(Boolean);
  if (held.length === 0) return 'Unknown';
  if (held.some((scope) => !API_KEY_CHOICES.some((choice) => choice.value === scope))) return `Not recognised: ${scopes}`;
  const words = API_KEY_CHOICES.filter((choice) => held.includes(choice.value)).map((choice, at) => (at ? choice.label.toLowerCase() : choice.label));
  return words.join(' and ');
}
