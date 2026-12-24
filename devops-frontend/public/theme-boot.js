try {
  var stored = localStorage.getItem('opstrellis-theme') || localStorage.getItem('setuops-theme');
  var theme = stored === 'dark' ? 'dark' : 'light';
  document.documentElement.setAttribute('data-theme', theme);
  document.documentElement.style.colorScheme = theme;
  // The same default as lib/lookChoice.ts.
  if ((localStorage.getItem('opstrellis-look') || 'today') === 'new') document.documentElement.setAttribute('data-look', 'new');
} catch (e) {}

// Seed shareable workspace scope from the URL before React hydrates so
// /dashboard?project_id=12&environment=prod never flashes "All projects".
try {
  var params = new URLSearchParams(window.location.search);
  var hasProject = params.has('project_id');
  var hasEnvironment = params.has('environment');
  if (hasProject || hasEnvironment) {
    var previous = {};
    try {
      previous = JSON.parse(localStorage.getItem('opstrellis-workspace-scope') || '{}') || {};
    } catch (ignore) {}
    var next = {
      projectId: hasProject ? String(params.get('project_id') || '').trim() : String(previous.projectId || ''),
      environment: hasEnvironment ? String(params.get('environment') || '').trim() : String(previous.environment || ''),
    };
    localStorage.setItem('opstrellis-workspace-scope', JSON.stringify(next));
    if (next.projectId) document.documentElement.dataset.scopeProject = next.projectId;
    if (next.environment) document.documentElement.dataset.scopeEnv = next.environment;
  }
} catch (e) {}
