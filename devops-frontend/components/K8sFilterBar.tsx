import { FilterBar, options, type FilterField } from '@infragate/ui';

/** The filters every Kubernetes list has: words, cluster, namespace and environment. */
export default function K8sFilterBar({
  noun,
  nouns,
  placeholder,
  count,
  loading = false,
  search,
  setSearch,
  clusterName,
  setClusterName,
  namespace,
  setNamespace,
  environment,
  setEnvironment,
  source,
  clusterClearsNamespace = false,
  level,
}: {
  noun: string;
  nouns?: string;
  placeholder: string;
  count: number;
  loading?: boolean;
  search: string;
  setSearch: (value: string) => void;
  clusterName: string;
  setClusterName: (value: string) => void;
  namespace: string;
  setNamespace: (value: string) => void;
  environment: string;
  setEnvironment: (value: string) => void;
  source?: { clusters?: string[]; namespaces?: string[]; environments?: string[] } | null;
  /** Some pages ask the cluster for its own namespaces, so an old choice would hide everything. */
  clusterClearsNamespace?: boolean;
  /** Only the logs have one. */
  level?: { value: string; onChange: (value: string) => void; choices: string[] };
}) {
  const changeCluster = (value: string) => {
    setClusterName(value);
    if (clusterClearsNamespace) setNamespace('');
  };
  const clear = () => {
    setSearch('');
    setClusterName('');
    setNamespace('');
    setEnvironment('');
    level?.onChange('');
  };
  const inUse = search || clusterName || namespace || environment || level?.value;
  const fields: FilterField[] = [
    { key: 'cluster', label: 'Cluster', value: clusterName, options: options(source?.clusters || []), onChange: changeCluster },
    { key: 'namespace', label: 'Namespace', value: namespace, options: options(source?.namespaces || []), onChange: setNamespace },
    { key: 'environment', label: 'Environment', value: environment, options: options(source?.environments || [], (item) => item.toLowerCase()), onChange: setEnvironment },
    ...(level ? [{ key: 'level', label: 'Level', value: level.value, options: options(level.choices, (item) => item[0].toUpperCase() + item.slice(1)), onChange: level.onChange }] : []),
  ];
  const choice = (label: string, all: string, value: string, onChange: (value: string) => void, items: string[], name = (item: string) => item) => (
    <label className="k8s-filterbar__field">
      <span className="k8s-filterbar__label">{label}</span>
      <select className="input k8s-filterbar__input" value={value} onChange={(event) => onChange(event.target.value)}>
        <option value="">{all}</option>
        {items.map((item) => <option key={item} value={item}>{name(item)}</option>)}
      </select>
    </label>
  );
  return (
    <FilterBar
      noun={noun}
      nouns={nouns}
      count={loading ? null : count}
      search={{ value: search, onChange: setSearch, placeholder }}
      fields={fields}
      onClear={clear}
      old={
        <div className="k8s-filterbar k8s-filterbar--resources">
          <label className="k8s-filterbar__field k8s-filterbar__field--search">
            <span className="k8s-filterbar__label">Search</span>
            <input className="input k8s-filterbar__input" value={search} onChange={(event) => setSearch(event.target.value)} placeholder={placeholder} />
          </label>
          {choice('K8s cluster', 'All clusters', clusterName, changeCluster, source?.clusters || [])}
          {choice('Namespace', 'All namespaces', namespace, setNamespace, source?.namespaces || [])}
          {choice('Environment', 'All envs', environment, setEnvironment, source?.environments || [], (item) => item.toLowerCase())}
          {level ? choice('Level', 'All levels', level.value, level.onChange, level.choices, (item) => item[0].toUpperCase() + item.slice(1)) : null}
          <div className="k8s-filterbar__actions">
            <span className="portal-pill">{count} visible</span>
            {inUse ? <button type="button" className="btn btn-secondary btn-sm" onClick={clear}>Clear</button> : null}
          </div>
        </div>
      }
    />
  );
}
