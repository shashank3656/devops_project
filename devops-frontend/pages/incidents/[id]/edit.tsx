import { useRouter } from 'next/router';
import { useEffect } from 'react';
import { incidentAddress } from '../../../lib/incidentEdit';

/** The old edit page. Every field is now edited on the incident itself. */
export default function OldIncidentEditAddress() {
  const router = useRouter();
  useEffect(() => {
    if (router.isReady) void router.replace(incidentAddress(router.query.id, 'details', window.location.hash));
  }, [router]);
  return <p className="work-empty">Opening the incident…</p>;
}
