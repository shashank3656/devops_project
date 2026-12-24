import type { AssistantRecord } from '@infragate/ui';

const REQUEST_PAGES = ['/tickets', '/approval-center'];

/** The record the page is about, read from its address. */
export function assistantRecordFor(address: string): AssistantRecord | null {
  const [path, query = ''] = address.split('#')[0].split('?');
  const page = path.match(/^\/(incident|change)s\/(\d+)(\/|$)/);
  if (page) return { kind: page[1] as 'incident' | 'change', id: Number(page[2]) };
  const id = new URLSearchParams(query).get('id') || '';
  return REQUEST_PAGES.includes(path) && /^[1-9]\d*$/.test(id) ? { kind: 'request', id: Number(id) } : null;
}
