import ScopedLink from './ScopedLink';
import { useMenuChoice } from '../lib/menuChoice';

type DeliveryHubTab = 'repos' | 'pulls' | 'pipelines';

export default function DeliveryHubNav({ active }: { active: DeliveryHubTab }) {
  const menu = useMenuChoice();
  if (menu === 'work') return null; // The menu's own tabs hold these pages.
  const tabs: { id: DeliveryHubTab; href: string; label: string }[] = [
    { id: 'repos', href: '/deploy-intelligence', label: 'Repositories' },
    { id: 'pulls', href: '/pull-requests', label: 'Pull requests' },
    { id: 'pipelines', href: '/pipelines', label: 'Pipelines' },
  ];
  return (
    <nav className="delivery-hub" aria-label="Delivery">
      <div className="delivery-hub__tabs" role="tablist" aria-label="Delivery views">
        {tabs.map((tab) => (
          <ScopedLink
            key={tab.id}
            href={tab.href}
            className={`delivery-hub__tab${active === tab.id ? ' is-active' : ''}`}
            role="tab"
            aria-selected={active === tab.id}
          >
            {tab.label}
          </ScopedLink>
        ))}
      </div>
    </nav>
  );
}
