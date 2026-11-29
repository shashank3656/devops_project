import { useRouter } from 'next/router';
import { useEffect } from 'react';

/**
 * Fallback when middleware / next.config redirects are unavailable.
 * Prefer the edge redirect in middleware.ts and next.config.js.
 */
export default function DevOpsIndex() {
  const router = useRouter();
  useEffect(() => {
    void router.replace('/dashboard');
  }, [router]);
  return <p className="loading-text" style={{ padding: 24 }}>Opening Overview…</p>;
}
