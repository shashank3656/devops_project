export type OverviewGap = {
  key: string;
  label: string;
  /** null means it could not be checked. It is shown as Unknown, never as 0. */
  count: number | null;
  detail: string;
  /** Out of how many, when the server says so. */
  total?: number;
  href: string;
};

const GAPS = [
  { key: 'owner', label: 'Services without an owner', href: '/services?gap=owner' },
  { key: 'slo', label: 'Services without an SLO', href: '/services?gap=slo' },
  { key: 'certificates', label: 'Certificates expiring', href: '/certificates' },
  { key: 'cost', label: 'Projects without cost data', href: '/cost/configuration' },
];

export function readOverviewGaps(body: unknown): OverviewGap[] {
  const source = body && typeof body === 'object' ? (body as { gaps?: unknown }).gaps : null;
  const rows = Array.isArray(source) ? source : [];
  return GAPS.map((gap) => {
    const row = rows.find((item) => item && typeof item === 'object' && item.key === gap.key);
    const of = typeof row?.detail === 'string' ? /^Of (\d+) /.exec(row.detail) : null;
    return {
      ...gap,
      ...(of ? { total: Number(of[1]) } : {}),
      count: typeof row?.count === 'number' ? row.count : null,
      detail: typeof row?.detail === 'string' && row.detail ? row.detail : 'Could not be checked',
    };
  });
}
