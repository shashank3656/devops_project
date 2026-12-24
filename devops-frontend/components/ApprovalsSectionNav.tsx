import Link from 'next/link';
import { useRouter } from 'next/router';

const TABS = [
  { href: '/approval-center', label: 'Approvals' },
  { href: '/gate-approvals', label: 'Promotion history' },
  { href: '/gate-policies', label: 'Promotion rules' },
  { href: '/approval-sla', label: 'Approval timing' },
  { href: '/tickets', label: 'Requests' },
];

function isActive(pathname: string, href: string) {
  return pathname === href || pathname.startsWith(`${href}/`);
}

export default function ApprovalsSectionNav() {
  const router = useRouter();

  return (
    <nav className="ig-k8s-tabs approvals-section-nav" aria-label="Approvals sections">
      {TABS.map((tab) => (
        <Link
          key={tab.href}
          href={tab.href}
          className={isActive(router.pathname, tab.href) ? 'is-active' : ''}
          aria-current={isActive(router.pathname, tab.href) ? 'page' : undefined}
        >
          {tab.label}
        </Link>
      ))}
    </nav>
  );
}
