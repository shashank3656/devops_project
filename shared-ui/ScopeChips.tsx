import { useWorkspaceScope, writeWorkspaceScope } from './useWorkspaceScope';
import StatusBadge from './StatusBadge';

export default function ScopeChips({
  className = '',
  projectName,
  onClearProject,
  onClearEnvironment,
}: {
  className?: string;
  projectName?: string;
  /** Prefer these so clearing chips also updates the shareable URL. */
  onClearProject?: () => void;
  onClearEnvironment?: () => void;
}) {
  const { scope } = useWorkspaceScope();
  const projectId = scope.projectId.trim();
  const environment = scope.environment.trim();
  if (!projectId && !environment) return null;

  const projectLabel = projectName?.trim() || (projectId ? `Project ${projectId}` : '');

  return (
    <div className={`ig-scope-chips ${className}`.trim()} aria-label="Active workspace scope">
      {projectId ? (
        <button
          type="button"
          className="ig-scope-chips__chip"
          onClick={() => (onClearProject ? onClearProject() : writeWorkspaceScope({ ...scope, projectId: '' }))}
          title="Clear project scope"
        >
          <span>Project: {projectLabel}</span>
          <span aria-hidden>×</span>
        </button>
      ) : null}
      {environment ? (
        <button
          type="button"
          className={`ig-scope-chips__chip${/^prod/i.test(environment) ? ' ig-scope-chips__chip--prod' : ''}`}
          onClick={() => (onClearEnvironment ? onClearEnvironment() : writeWorkspaceScope({ ...scope, environment: '' }))}
          title="Clear environment scope"
        >
          <StatusBadge kind="environment" value={environment} label={`Env: ${environment}`} />
          <span aria-hidden>×</span>
        </button>
      ) : null}
    </div>
  );
}
