import Router from 'next/router';

/** Client-side navigation that keeps the SPA shell (scope, loaded data) intact. */
export function navigateTo(path: string) {
  if (typeof window === 'undefined') return;
  void Router.push(path);
}
