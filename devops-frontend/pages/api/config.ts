import type { NextApiRequest, NextApiResponse } from 'next';

const PRODUCTION_API = 'https://backend-api-production-ed.up.railway.app';

/**
 * Returns the backend API URL from the server environment at request time.
 * Keys are read dynamically so Next.js does not inline the build-time value.
 * Production never falls back to localhost (SHA-34).
 */
export default function handler(_req: NextApiRequest, res: NextApiResponse) {
  const env = process.env as Record<string, string | undefined>;
  const keys = ['BACKEND_API_URL', 'API_URL', 'NEXT_PUBLIC_API_URL'];
  const runtimeUrl = keys.map((key) => (env[key] || '').trim()).find(Boolean);
  let apiUrl = (runtimeUrl || '').replace(/\/+$/, '');
  const isProd = process.env.NODE_ENV === 'production' || process.env.APP_ENV === 'production';
  if (!apiUrl || (isProd && /localhost|127\.0\.0\.1/i.test(apiUrl))) {
    apiUrl = PRODUCTION_API;
  }
  res.status(200).json({ apiUrl });
}
