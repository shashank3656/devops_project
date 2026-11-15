import { useEffect } from 'react';
import { useRouter } from 'next/router';
import DevOpsLayout from '../../../components/DevOpsLayout';

export default function ExternalStatusProvidersIndexPage() {
  const router = useRouter();

  useEffect(() => {
    void router.replace('/external-status?tab=providers');
  }, [router]);

  return (
    <DevOpsLayout>
      <div className="portal-page">
        <div className="empty-state">Opening providers…</div>
      </div>
    </DevOpsLayout>
  );
}
