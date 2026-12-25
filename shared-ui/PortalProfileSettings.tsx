import { useEffect, useState } from 'react';
import { API_KEY_CHOICES, apiKeyAccess, type ApiKeyScope } from './apiKeyScopes';
import { buildPortalApiUrl, portalFetch } from './apiRuntime';
import EmptyState from './EmptyState';
import { exactTimeTitle, formatShortTime } from './time';
import { Button, CheckList } from './parts';

export type PortalProfileAccount = {
  id: number;
  username: string;
  email: string;
  verified?: boolean;
  role?: string;
  totp_enabled?: boolean;
  created_at?: string;
};

type APIKeyRecord = {
  id: number;
  name: string;
  scopes: string;
  last_used_at: string | null;
  created_at: string;
};

type NotifPrefs = {
  email_approved: boolean;
  email_rejected: boolean;
  email_pr_created: boolean;
  email_assigned: boolean;
  email_sla_breach: boolean;
};

export type PortalProfileNotify = (message: string, kind: 'success' | 'error') => void;

function defaultNotify(message: string, kind: 'success' | 'error') {
  if (typeof window !== 'undefined') {
    window.alert(message);
  }
  void kind;
}

const MIN_PASSWORD_LENGTH = 12;

export default function PortalProfileSettings({
  apiUrl,
  token,
  user,
  onUserPatch,
  onNotify = defaultNotify,
  onNewToken,
  focus,
}: {
  apiUrl: string;
  token: string;
  user: PortalProfileAccount;
  onUserPatch?: (patch: Partial<PortalProfileAccount>) => void;
  onNotify?: PortalProfileNotify;
  /** A password or two-step change signs out every other session. This one gets a new token. */
  onNewToken?: (token: string) => void;
  focus?: 'password' | 'notifications' | 'api' | 'account';
}) {
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [changing, setChanging] = useState(false);
  const [resending, setResending] = useState(false);
  const [apiKeys, setApiKeys] = useState<APIKeyRecord[]>([]);
  const [apiKeysLoading, setApiKeysLoading] = useState(false);
  const [newKeyName, setNewKeyName] = useState('');
  const [newKeyScopes, setNewKeyScopes] = useState<ApiKeyScope[]>(API_KEY_CHOICES.map((choice) => choice.value));
  const [apiKeysFailed, setApiKeysFailed] = useState(false);
  const [apiKeysTry, setApiKeysTry] = useState(0);
  const [creatingKey, setCreatingKey] = useState(false);
  const [createdKeyValue, setCreatedKeyValue] = useState<string | null>(null);
  const [revokingId, setRevokingId] = useState<number | null>(null);
  const [totpEnabled, setTotpEnabled] = useState(Boolean(user.totp_enabled));
  const [totpToggling, setTotpToggling] = useState(false);
  const [askTotpPassword, setAskTotpPassword] = useState(false);
  const [totpPassword, setTotpPassword] = useState('');
  const [notifPrefs, setNotifPrefs] = useState<NotifPrefs | null>(null);
  const [notifLoaded, setNotifLoaded] = useState(false);
  const [notifPrefsSaving, setNotifPrefsSaving] = useState(false);

  useEffect(() => {
    setTotpEnabled(Boolean(user.totp_enabled));
  }, [user.totp_enabled]);

  useEffect(() => {
    if (!token) return;
    setApiKeysLoading(true);
    setApiKeysFailed(false);
    portalFetch(buildPortalApiUrl(apiUrl, '/api/me/api-keys'), { token })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        // No keys comes back as null, so only the answer itself says if the list was read.
        if (res.ok) setApiKeys(Array.isArray(data.api_keys) ? data.api_keys : []);
        else setApiKeysFailed(true);
      })
      .catch(() => setApiKeysFailed(true))
      .finally(() => setApiKeysLoading(false));
  }, [apiUrl, token, apiKeysTry]);

  useEffect(() => {
    if (!token) return;
    portalFetch(buildPortalApiUrl(apiUrl, '/api/me/notification-preferences'), { token })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (res.ok && data.preferences) setNotifPrefs(data.preferences as NotifPrefs);
      })
      .catch(() => {})
      .finally(() => setNotifLoaded(true));
  }, [apiUrl, token]);

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (newPassword.length < MIN_PASSWORD_LENGTH) {
      onNotify(`New password must be at least ${MIN_PASSWORD_LENGTH} characters`, 'error');
      return;
    }
    if (newPassword !== confirmPassword) {
      onNotify('New passwords do not match', 'error');
      return;
    }
    setChanging(true);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, '/api/change-password'), {
        method: 'POST',
        token,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok && data.status === 'ok') {
        if (typeof data.token === 'string' && data.token) onNewToken?.(data.token);
        onNotify('Password updated. Your other sessions were signed out.', 'success');
        setCurrentPassword('');
        setNewPassword('');
        setConfirmPassword('');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to change password', 'error');
      }
    } catch {
      onNotify('Failed to change password', 'error');
    } finally {
      setChanging(false);
    }
  };

  const handleCreateAPIKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newKeyName.trim()) {
      onNotify('Name is required', 'error');
      return;
    }
    setCreatingKey(true);
    setCreatedKeyValue(null);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, '/api/me/api-keys'), {
        method: 'POST',
        token,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: newKeyName.trim(),
          scopes: newKeyScopes.join(','),
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok && data.key) {
        setCreatedKeyValue(data.key);
        setNewKeyName('');
        if (data.api_key) setApiKeys((prev) => [data.api_key as APIKeyRecord, ...prev]);
        onNotify('API key created. Copy it now; it will not be shown again.', 'success');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to create API key', 'error');
      }
    } catch {
      onNotify('Failed to create API key', 'error');
    } finally {
      setCreatingKey(false);
    }
  };

  const handleRevokeAPIKey = async (id: number) => {
    if (!confirm('Revoke this API key? It will stop working immediately.')) return;
    setRevokingId(id);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, `/api/me/api-keys/${id}`), {
        method: 'DELETE',
        token,
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setApiKeys((prev) => prev.filter((k) => k.id !== id));
        onNotify('API key revoked', 'success');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to revoke', 'error');
      }
    } catch {
      onNotify('Failed to revoke API key', 'error');
    } finally {
      setRevokingId(null);
    }
  };

  const copyKey = async (key: string) => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(key);
        onNotify('Copied to clipboard', 'success');
        return;
      }
    } catch {
      /* fallback below */
    }
    const input = document.createElement('input');
    input.value = key;
    input.setAttribute('readonly', '');
    input.style.position = 'absolute';
    input.style.left = '-9999px';
    document.body.appendChild(input);
    input.select();
    try {
      document.execCommand('copy');
      onNotify('Copied to clipboard', 'success');
    } catch {
      onNotify('Copy failed. Select and copy the key manually.', 'error');
    }
    document.body.removeChild(input);
  };

  const handleToggle2FA = async (enable: boolean) => {
    if (enable && !confirm('Turn on two-step sign-in? You will get a code by email at each sign-in.')) return;
    setTotpToggling(true);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, '/api/me/2fa'), {
        method: enable ? 'POST' : 'DELETE',
        token,
        ...(enable ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password: totpPassword }) }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        if (typeof data.token === 'string' && data.token) onNewToken?.(data.token);
        setAskTotpPassword(false);
        setTotpPassword('');
        setTotpEnabled(enable);
        onUserPatch?.({ totp_enabled: enable });
        onNotify(enable ? 'Two-step sign-in is on. Your other sessions were signed out.' : 'Two-step sign-in is off. Your other sessions were signed out.', 'success');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to update 2FA', 'error');
      }
    } catch {
      onNotify('Failed to update 2FA', 'error');
    } finally {
      setTotpToggling(false);
    }
  };

  const handleSaveNotifPrefs = async () => {
    if (!notifPrefs) return;
    setNotifPrefsSaving(true);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, '/api/me/notification-preferences'), {
        method: 'PATCH',
        token,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(notifPrefs),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        onNotify('Notification preferences saved', 'success');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to save', 'error');
      }
    } catch {
      onNotify('Failed to save preferences', 'error');
    } finally {
      setNotifPrefsSaving(false);
    }
  };

  const handleResendVerification = async () => {
    setResending(true);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, '/api/resend-verification'), {
        method: 'POST',
        token,
        headers: { 'Content-Type': 'application/json' },
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok && data.status === 'ok') {
        onNotify(typeof data.message === 'string' ? data.message : 'Verification link sent. Check your email.', 'success');
      } else {
        onNotify(typeof data.error === 'string' ? data.error : 'Failed to resend', 'error');
      }
    } catch {
      onNotify('Failed to resend verification', 'error');
    } finally {
      setResending(false);
    }
  };

  const show = (part: 'password' | 'notifications' | 'api' | 'twofa') => {
    if (focus === 'account') return part === 'twofa';
    if (!focus) return true;
    return focus === part;
  };

  return (
    <>
      {(!focus || focus === 'account') && !user.verified ? (
        <section className="portal-surface">
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Email</span>
              <h2 className="portal-surface__title">Verify your account</h2>
              <p className="portal-surface__subtitle">Some actions require a verified email address.</p>
            </div>
            <span className="portal-badge portal-badge--warning">Not verified</span>
          </div>
          <div className="portal-form-actions profile-page__verify-actions">
            <button type="button" onClick={handleResendVerification} disabled={resending} className="btn btn-secondary">
              {resending ? 'Sending...' : 'Resend verification email'}
            </button>
          </div>
        </section>
      ) : null}

      {show('password') ? <section className="portal-surface" id="profile-password">
        <div className="portal-surface__header">
          <div>
            <span className="portal-surface__eyebrow">Credentials</span>
            <h2 className="portal-surface__title">Change password</h2>
          </div>
        </div>
        <form onSubmit={handleChangePassword}>
          <div className="portal-field-grid portal-field-grid--two">
            <div>
              <label className="label" htmlFor="profile-current-password">Current password</label>
              <input id="profile-current-password"
                type="password"
                className="input"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                required
                autoComplete="current-password"
              />
            </div>
            <div>
              <label className="label" htmlFor="profile-new-password">New password</label>
              <input id="profile-new-password"
                type="password"
                className="input"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                required
                minLength={MIN_PASSWORD_LENGTH}
                autoComplete="new-password"
              />
            </div>
            <div>
              <label className="label" htmlFor="profile-confirm-new-password">Confirm new password</label>
              <input id="profile-confirm-new-password"
                type="password"
                className="input"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                required
                minLength={MIN_PASSWORD_LENGTH}
                autoComplete="new-password"
              />
            </div>
          </div>
          <div className="portal-form-actions">
            <button type="submit" className="btn btn-primary" disabled={changing}>
              {changing ? 'Updating...' : 'Update password'}
            </button>
          </div>
        </form>
      </section> : null}

      {show('notifications') && !notifPrefs ? (
        <section className="portal-surface" id="profile-notifications">
          <div className="empty-state profile-page__api-state">
            {notifLoaded ? (
              <>
                Notification preferences are not available for this account.{' '}
                <a href="/notification-settings">Open notification settings</a>
              </>
            ) : 'Loading notification preferences...'}
          </div>
        </section>
      ) : null}

      {show('notifications') && notifPrefs ? (
        <section className="portal-surface" id="profile-notifications">
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Signal routing</span>
              <h2 className="portal-surface__title">Notification preferences</h2>
              <p className="portal-surface__subtitle">Choose which request events should reach your inbox.</p>
            </div>
          </div>
          <div className="portal-stack">
            {(
              [
                { key: 'email_approved' as const, label: 'Request approved' },
                { key: 'email_rejected' as const, label: 'Request rejected' },
                { key: 'email_pr_created' as const, label: 'PR created' },
                { key: 'email_assigned' as const, label: 'Ticket assigned to me' },
                { key: 'email_sla_breach' as const, label: 'SLA breach or overdue' },
              ] as const
            ).map(({ key, label }) => (
              <label key={key} className="portal-list__item profile-page__pref-row">
                <span>{label}</span>
                <input
                  type="checkbox"
                  checked={notifPrefs[key]}
                  onChange={(e) => setNotifPrefs((prev) => (prev ? { ...prev, [key]: e.target.checked } : null))}
                />
              </label>
            ))}
          </div>
          <div className="portal-form-actions">
            <button type="button" className="btn btn-primary" disabled={notifPrefsSaving} onClick={handleSaveNotifPrefs}>
              {notifPrefsSaving ? 'Saving...' : 'Save preferences'}
            </button>
          </div>
        </section>
      ) : null}

      {show('twofa') ? <section className="portal-surface" id="profile-2fa">
        <div className="portal-surface__header">
          <div>
            <span className="portal-surface__eyebrow">Access control</span>
            <h2 className="portal-surface__title">Two-factor authentication</h2>
            <p className="portal-surface__subtitle">Email-based OTP is used during login when this control is enabled.</p>
          </div>
          <span className={`portal-badge ${totpEnabled ? 'portal-badge--success' : 'portal-badge--neutral'}`}>
            {totpEnabled ? 'Enabled' : 'Disabled'}
          </span>
        </div>
        {totpEnabled && askTotpPassword ? (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void handleToggle2FA(false);
            }}
          >
            <label className="label" htmlFor="profile-2fa-password">Your password</label>
            <input
              id="profile-2fa-password"
              type="password"
              className="input"
              value={totpPassword}
              onChange={(e) => setTotpPassword(e.target.value)}
              autoComplete="current-password"
              required
            />
            <div className="portal-form-actions">
              <button type="submit" className="btn btn-danger" disabled={totpToggling || !totpPassword}>
                {totpToggling ? 'Updating...' : 'Turn off'}
              </button>
              <button type="button" className="btn btn-secondary" onClick={() => { setAskTotpPassword(false); setTotpPassword(''); }}>
                Cancel
              </button>
            </div>
          </form>
        ) : (
          <div className="portal-form-actions">
            <button
              type="button"
              onClick={() => (totpEnabled ? setAskTotpPassword(true) : void handleToggle2FA(true))}
              disabled={totpToggling}
              className="btn btn-secondary"
            >
              {totpToggling ? 'Updating...' : totpEnabled ? 'Disable 2FA' : 'Enable 2FA'}
            </button>
          </div>
        )}
      </section> : null}

      {show('api') ? <section className="portal-surface" id="profile-api-keys">
        <div className="portal-surface__header">
          <div>
            <span className="portal-surface__eyebrow">API keys</span>
            <h2 className="portal-surface__title">New key</h2>
            <p className="portal-surface__subtitle">
              Send the key in the <code>Authorization: Bearer ip_xxx</code>{' '}
              header.
            </p>
          </div>
        </div>

        {createdKeyValue ? (
          <div className="portal-selection-bar">
            <span className="portal-selection-bar__count">New key created. Copy it now because it will not be shown again.</span>
            <input
              type="text"
              className="input profile-page__key-value"
              readOnly
              value={createdKeyValue}
              onClick={(e) => (e.target as HTMLInputElement).select()}
              aria-label="New API key"
            />
            <button type="button" className="btn btn-secondary" onClick={() => copyKey(createdKeyValue)}>
              Copy
            </button>
          </div>
        ) : null}

        <form onSubmit={handleCreateAPIKey}>
          <div className="portal-field-grid portal-field-grid--two">
            <div>
              <label className="label" htmlFor="profile-key-name">Key name</label>
              <input id="profile-key-name"
                type="text"
                className="input"
                value={newKeyName}
                onChange={(e) => setNewKeyName(e.target.value)}
                placeholder="CI job"
              />
            </div>
            <CheckList label="What the key can do" hint="Tick only what this key needs." choices={API_KEY_CHOICES} value={newKeyScopes} onChange={setNewKeyScopes} />
          </div>
          <div className="portal-form-actions">
            <button type="submit" className="btn btn-primary" disabled={creatingKey || !newKeyName.trim() || newKeyScopes.length === 0}>
              {creatingKey ? 'Creating...' : 'Create API key'}
            </button>
          </div>
        </form>

        {apiKeysLoading ? (
          <div className="empty-state profile-page__api-state">Loading keys...</div>
        ) : apiKeysFailed && apiKeys.length === 0 ? (
          <EmptyState title="Your keys did not load" body="Keys you already have still work." action={<Button onClick={() => setApiKeysTry((count) => count + 1)}>Try again</Button>} />
        ) : apiKeys.length === 0 ? (
          <EmptyState title="No API keys yet" body="Name a key, choose what it can do, then create it. The key is shown once." />
        ) : (
          <div className="table-wrap profile-page__table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Name</th>
                  <th>What it can do</th>
                  <th>Last used</th>
                  <th><span className="ig-sr-only">Revoke</span></th>
                </tr>
              </thead>
              <tbody>
                {apiKeys.map((key) => (
                  <tr key={key.id}>
                    <td>{key.name}</td>
                    <td>{apiKeyAccess(key.scopes)}</td>
                    <td title={key.last_used_at ? exactTimeTitle(key.last_used_at) : undefined}>{key.last_used_at ? formatShortTime(key.last_used_at) : 'Never'}</td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-danger btn-sm"
                        disabled={revokingId === key.id}
                        onClick={() => handleRevokeAPIKey(key.id)}
                      >
                        {revokingId === key.id ? 'Revoking...' : 'Revoke'}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section> : null}
    </>
  );
}
