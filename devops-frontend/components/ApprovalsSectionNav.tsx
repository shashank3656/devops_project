import { useRouter } from 'next/router';
import { TabLinks } from '@infragate/ui';
import { useMenuChoice } from '../lib/menuChoice';

const TABS = [
  { href: '/approval-center', label: 'Approvals' },
  { href: '/gate-approvals', label: 'Promotion history' },
  { href: '/gate-policies', label: 'Promotion rules' },
  { href: '/approval-sla', label: 'Approval timing' },
  { href: '/tickets', label: 'Requests' },
];

export default function ApprovalsSectionNav() {
  const { pathname } = useRouter();
  const menu = useMenuChoice();
  if (menu === 'work') return null; // The menu's own tabs hold these pages.
  const current = TABS.find((tab) => pathname === tab.href || pathname.startsWith(`${tab.href}/`))?.href || '';
  return <TabLinks items={TABS} current={current} label="Approvals sections" className="approvals-section-nav" />;
}
