/** What is sent to the server. A Terraform state can hold passwords, so the file itself never leaves the browser. */
export interface CodeResource { kind: string; id: string; address: string; type: string; size_gb: number; part?: boolean }
export interface TerraformDifference { state: 'missing' | 'changed' | 'not_in_code'; kind: string; name: string; id: string; resource: number; words: string; suggest: string }

type Values = Record<string, unknown>;
const KINDS: Record<string, { kind: string; id?: string; type?: string; size?: string }> = {
  aws_instance: { kind: 'server', type: 'instance_type' },
  aws_ebs_volume: { kind: 'disk', type: 'type', size: 'size' },
  aws_db_instance: { kind: 'database', id: 'arn', type: 'instance_class' },
  aws_lb: { kind: 'load balancer', id: 'arn' },
  aws_alb: { kind: 'load balancer', id: 'arn' },
  aws_eip: { kind: 'address', id: 'allocation_id' },
  aws_nat_gateway: { kind: 'nat' },
};
const text = (value: unknown) => (typeof value === 'string' ? value : '');
const list = (value: unknown): Values[] => (Array.isArray(value) ? value.filter((one) => one && typeof one === 'object') : []);

function pick(type: string, address: string, values: Values): CodeResource[] {
  const known = KINDS[type];
  if (!known) return [];
  const one: CodeResource = { kind: known.kind, id: text(values[known.id || 'id']) || text(values.id), address, type: known.type ? text(values[known.type]) : '', size_gb: known.size ? Number(values[known.size]) || 0 : 0 };
  // The first disk of a server has no block of its own in Terraform.
  const disks = type === 'aws_instance' ? [...list(values.root_block_device), ...list(values.ebs_block_device)].map((disk) => ({ kind: 'disk', id: text(disk.volume_id), address, type: '', size_gb: 0, part: true })) : [];
  return [one, ...disks].filter((item) => item.id);
}

/** Reads a state file, or the output of "terraform show -json". Returns null when it is neither. */
export function readTerraform(raw: string): CodeResource[] | null {
  let file: Values;
  try {
    file = JSON.parse(raw) as Values;
  } catch {
    return null;
  }
  if (!file || typeof file !== 'object') return null;
  if (Array.isArray(file.resources)) {
    return list(file.resources).filter((one) => one.mode !== 'data').flatMap((one) => list(one.instances).flatMap((made) => pick(text(one.type), [text(one.module), text(one.type), text(one.name)].filter(Boolean).join('.'), (made.attributes || {}) as Values)));
  }
  const root = ((file.values as Values)?.root_module || null) as Values | null;
  if (!root) return null;
  const walk = (module: Values): CodeResource[] => [...list(module.resources).filter((one) => one.mode !== 'data').flatMap((one) => pick(text(one.type), text(one.address), (one.values || {}) as Values)), ...list(module.child_modules).flatMap(walk)];
  return walk(root);
}
