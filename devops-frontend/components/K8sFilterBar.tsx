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
  const fields: FilterField[] = [
    { key: 'cluster', label: 'Cluster', value: clusterName, options: options(source?.clusters || []), onChange: changeCluster },
    { key: 'namespace', label: 'Namespace', value: namespace, options: options(source?.namespaces || []), onChange: setNamespace },
    { key: 'environment', label: 'Environment', value: environment, options: options(source?.environments || [], (item) => item.toLowerCase()), onChange: setEnvironment },
    ...(level ? [{ key: 'level', label: 'Level', value: level.value, options: options(level.choices, (item) => item[0].toUpperCase() + item.slice(1)), onChange: level.onChange }] : []),
  ];
  return (
    <FilterBar
      noun={noun}
      nouns={nouns}
      count={loading ? null : count}
      search={{ value: search, onChange: setSearch, placeholder }}
      fields={fields}
      onClear={clear}

    />
  );
}
