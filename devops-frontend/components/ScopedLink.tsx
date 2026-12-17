import Link from 'next/link';
import type { ComponentProps } from 'react';
import { useWorkspaceScope } from '@infragate/ui';
import { withScope } from '../lib/scopeHref';

type ScopedLinkProps = ComponentProps<typeof Link>;

/** next/link that carries the active project_id/environment scope on internal hrefs. */
export default function ScopedLink({ href, ...rest }: ScopedLinkProps) {
  const { scope } = useWorkspaceScope();
  return <Link href={typeof href === 'string' ? withScope(href, scope) : href} {...rest} />;
}
