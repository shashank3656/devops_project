import { useRouter } from 'next/router';
import { useEffect } from 'react';

/**
 * Fallback when middleware / next.config redirects are unavailable.
 * Prefer the edge redirect in middleware.ts and next.config.js.
 */
export default function DevOpsIndex() {
  const router = useRouter();
  useEffect(() => {
    // Keep shareable ?project_id=&environment= when the edge redirect is unavailable.
    void router.replace({ pathname: '/dashboard', query: router.query });
  }, [router]);
  return <p className="loading-text" style={{ padding: 24 }}>Opening Overview…</p>;
}
