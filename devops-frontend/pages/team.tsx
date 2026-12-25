import type { FormEvent } from 'react';
import { useEffect, useState } from 'react';
import Head from 'next/head';
import { useRouter } from 'next/router';
import { EmptyState } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { DEVOPS_SITE_NAME } from '../lib/site';
import { asRecord } from '../lib/payload';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface Team {
  id: number;
  name: string;
  slug: string;
  application_id: string;
  team_type: string;
  created_at: string;
}

interface Member {
  id: number;
  user_id: number;
  role: string;
  username: string;
  email: string;
}

const DEVOPS_ROLES = ['member', 'lead'];

export default function DevOpsTeamPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const [teams, setTeams] = useState<Team[]>([]);
  const [loading, setLoading] = useState(true);
  const [membersByTeam, setMembersByTeam] = useState<Record<number, Member[]>>({});
  const [addingTeamId, setAddingTeamId] = useState<number | null>(null);
  const [addEmail, setAddEmail] = useState('');
  const [addRole, setAddRole] = useState('member');
  const [submitting, setSubmitting] = useState(false);
  const [onCallTeamId, setOnCallTeamId] = useState<number | null>(null);
  const [rosterIds, setRosterIds] = useState<number[]>([]);
  const [rosterNote, setRosterNote] = useState('');
  const [rosterSaving, setRosterSaving] = useState(false);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      router.replace('/login');
      return;
    }
    fetch(`${apiUrl}/api/devops/my-teams`, { headers: { Authorization: `Bearer ${token}` } })
      .then((response) => {
        if (response.status === 401) {
          router.replace('/login');
          return null;
        }
        return response.json().catch(() => ({}));
      })
      .then((rawData) => {
        const data = asRecord(rawData);
        if (!Array.isArray(data.teams)) {
          setTeams([]);
          return;
        }
        const nextTeams = data.teams as Team[];
        setTeams(nextTeams);
        nextTeams.forEach((team) => {
          fetch(`${apiUrl}/api/devops/teams/${team.id}/members`, { headers: { Authorization: `Bearer ${token}` } })
            .then((response) => (response.ok ? response.json() : null))
            .then((rawMembersData) => {
              const membersData = asRecord(rawMembersData);
              if (Array.isArray(membersData.members)) {
                setMembersByTeam((previous) => ({ ...previous, [team.id]: membersData.members as Member[] }));
              }
            })
            .catch(() => {});
        });
      })
      .catch(() => {})
      .finally(() => setLoading(false));
  }, [apiUrl, router]);

  const loadMembers = (teamId: number) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/teams/${teamId}/members`, { headers: { Authorization: `Bearer ${token}` } })
      .then((response) => (response.ok ? response.json() : null))
      .then((rawData) => {
        const data = asRecord(rawData);
        if (Array.isArray(data.members)) {
          setMembersByTeam((previous) => ({ ...previous, [teamId]: data.members as Member[] }));
        } else {
          setMembersByTeam((previous) => ({ ...previous, [teamId]: [] }));
        }
      })
      .catch(() => {});
  };

  const openOnCall = (teamId: number) => {
    setAddingTeamId(null);
    setOnCallTeamId(teamId);
    setRosterNote('');
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/oncall/roster?team_id=${teamId}`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (response) => {
        const data = asRecord(await response.json().catch(() => ({})));
        if (!response.ok) {
          setRosterIds([]);
          setRosterNote('The on-call set could not be loaded.');
          return;
        }
        const users = Array.isArray(data.users) ? data.users : [];
        setRosterIds(users.map((item) => Number(asRecord(item).user_id) || 0).filter((id) => id > 0));
      })
      .catch(() => setRosterNote('The on-call set could not be loaded.'));
  };

  const saveOnCall = async (teamId: number) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    if (!rosterIds.length) {
      setRosterNote('Choose at least one person.');
      return;
    }
    setRosterSaving(true);
    setRosterNote('');
    try {
      const response = await fetch(`${apiUrl}/api/oncall/roster?team_id=${teamId}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ team_id: teamId, user_ids: rosterIds }),
      });
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        setRosterNote(typeof data.error === 'string' && data.error !== '404 page not found' ? data.error : 'The on-call set could not be saved.');
        return;
      }
      setRosterNote('Saved. These people rotate one day at a time.');
    } catch {
      setRosterNote('The on-call set could not be saved.');
    } finally {
      setRosterSaving(false);
    }
  };

  const handleAddMember = async (event: FormEvent, teamId: number) => {
    event.preventDefault();
    const email = addEmail.trim();
    if (!email) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    setSubmitting(true);
    try {
      const res = await fetch(`${apiUrl}/api/devops/teams/${teamId}/members`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ email, role: addRole }),
      });
      if (res.ok) {
        setAddEmail('');
        setAddRole('member');
        setAddingTeamId(null);
        loadMembers(teamId);
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Team - {DEVOPS_SITE_NAME}</title>
      </Head>
      <div className="portal-page">
        <header className="portal-page__header">
          <div className="portal-page__header-main">
            <span className="portal-page__eyebrow">Teams</span>
            <h1 className="portal-page__title">Team Management</h1>
            <p className="portal-page__subtitle">
              All current team-management features remain in place, now organized as clearer team surfaces with explicit member actions.
            </p>
          </div>
        </header>

        <section className="portal-surface" style={{ marginBottom: 24 }}>
          <div className="portal-pill-row">
            <span className="portal-pill">Teams {teams.length}</span>
            <span className="portal-pill">
              Members {Object.values(membersByTeam).reduce((total, members) => total + members.length, 0)}
            </span>
            <span className="portal-pill">Open forms {addingTeamId ? 1 : 0}</span>
            <span className="portal-pill">{loading ? 'Syncing' : 'Ready'}</span>
          </div>
        </section>

        {loading ? (
          <section className="portal-surface">
            <div className="portal-empty">
              <p>Loading teams...</p>
            </div>
          </section>
        ) : teams.length === 0 ? (
          <section className="portal-surface">
            <EmptyState
              title="No teams to manage"
              body="You are not in a DevOps team, or you cannot manage one."
              blockedHint="Ask an admin to add you to a DevOps group as its manager."
            />
          </section>
        ) : (
          <div className="portal-team-layout">
            {teams.map((team) => {
              const members = membersByTeam[team.id] || [];
              return (
                <section key={team.id} id={`team-${team.id}`} className="portal-surface">
                  <div className="portal-surface__header">
                    <div>
                      <span className="portal-surface__eyebrow">Squad</span>
                      <h2 className="portal-surface__title">{team.name}</h2>
                      <p className="portal-surface__subtitle">
                        {team.team_type || 'DevOps team'} | {members.length} members
                      </p>
                    </div>
                    <div className="portal-page__actions">
                      <button
                        type="button"
                        className="btn btn-secondary"
                        onClick={() => (onCallTeamId === team.id ? setOnCallTeamId(null) : openOnCall(team.id))}
                      >
                        On-call
                      </button>
                      {addingTeamId === team.id ? (
                        <button
                          type="button"
                          className="btn btn-secondary"
                          onClick={() => {
                            setAddingTeamId(null);
                            setAddEmail('');
                            setAddRole('member');
                          }}
                        >
                          Cancel
                        </button>
                      ) : (
                        <button type="button" className="btn btn-secondary" onClick={() => setAddingTeamId(team.id)}>
                          Add member
                        </button>
                      )}
                    </div>
                  </div>

                  <div className="portal-stack">
                    <div>
                      <div className="portal-pill-row" style={{ marginBottom: 14 }}>
                        <span className="portal-pill">{team.application_id || 'Pending group ID'}</span>
                        <span className="portal-pill">{team.slug}</span>
                        <span className="portal-pill">{team.team_type || 'platform'}</span>
                      </div>
                      {members.length === 0 ? (
                        <div className="portal-empty" style={{ padding: '18px 0 0', textAlign: 'left' }}>
                          <p>No members yet. Select Add member to add the first one.</p>
                        </div>
                      ) : (
                        <ul className="portal-member-list">
                          {members.map((member) => (
                            <li key={member.id} className="portal-member-list__item">
                              <div>
                                <span className="portal-member-list__name">{member.username || 'Unknown'}</span>
                              </div>
                              <span className="portal-badge portal-badge--neutral">{member.role}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </div>

                    {onCallTeamId === team.id ? (
                      <div className="portal-stack">
                        <p className="portal-surface__subtitle">Choose who rotates. Each selected person covers one day, then the next person, through the end of the month.</p>
                        {members.length === 0 ? <p>No members yet. Select Add member to add the first one.</p> : (
                          <div className="catalog-editor__choice-row">
                            {members.map((member) => (
                              <label key={member.user_id} className="catalog-editor__toggle-label">
                                <input
                                  type="checkbox"
                                  checked={rosterIds.includes(member.user_id)}
                                  onChange={() => setRosterIds((current) => (
                                    current.includes(member.user_id)
                                      ? current.filter((id) => id !== member.user_id)
                                      : [...current, member.user_id]
                                  ))}
                                />
                                <span>{member.username || 'Unknown'}</span>
                              </label>
                            ))}
                          </div>
                        )}
                        {rosterNote ? <p className="portal-surface__subtitle">{rosterNote}</p> : null}
                        <div className="portal-form-actions">
                          <button type="button" className="btn btn-primary" disabled={rosterSaving || members.length === 0} onClick={() => saveOnCall(team.id)}>
                            {rosterSaving ? 'Saving...' : 'Save on-call set'}
                          </button>
                        </div>
                      </div>
                    ) : null}

                    {addingTeamId === team.id && (
                      <form onSubmit={(event) => handleAddMember(event, team.id)} className="portal-stack">
                        <div className="portal-field-grid portal-field-grid--two">
                          <div className="form-group">
                            <label htmlFor={`add-email-${team.id}`} className="label">
                              Email
                            </label>
                            <input
                              id={`add-email-${team.id}`}
                              type="text"
                              className="input"
                              value={addEmail}
                              onChange={(event) => setAddEmail(event.target.value)}
                              placeholder="user@example.com"
                            />
                          </div>
                          <div className="form-group">
                            <label htmlFor={`add-role-${team.id}`} className="label">
                              Role
                            </label>
                            <select
                              id={`add-role-${team.id}`}
                              className="input"
                              value={addRole}
                              onChange={(event) => setAddRole(event.target.value)}
                            >
                              {DEVOPS_ROLES.map((role) => (
                                <option key={role} value={role}>
                                  {role}
                                </option>
                              ))}
                            </select>
                          </div>
                        </div>
                        <div className="portal-form-actions">
                          <button type="submit" className="btn btn-primary" disabled={submitting}>
                            {submitting ? 'Adding...' : 'Invite member'}
                          </button>
                        </div>
                      </form>
                    )}
                  </div>
                </section>
              );
            })}
          </div>
        )}
      </div>
    </DevOpsLayout>
  );
}
