import type { AppContext, AppProps } from 'next/app';
import App from 'next/app';
import Head from 'next/head';
import { useEffect } from 'react';
import {
  applyTheme,
  ConfirmProvider,
  installApiUrlRewrite,
  PortalErrorBoundary,
  queryToScope,
  WorkspaceScopeProvider,
  type WorkspaceScope,
} from '@infragate/ui';
import { ApiUrlProvider } from '../context/ApiUrlContext';
import { followLook } from '../lib/lookChoice';
import { purgeUnsignedDevopsSession } from '../lib/session';
import { DEVOPS_SITE_NAME } from '../lib/site';
import '../styles/globals.css';
import '../../shared-ui/tokens.css';
import '../../shared-ui/workspace.css';
import '../../shared-ui/theme.css';
import '../../shared-ui/new-look.css';

// Must run before any page fetches (child effects run before this component's effects).
installApiUrlRewrite(process.env.NEXT_PUBLIC_API_URL);
purgeUnsignedDevopsSession();

type PortalAppProps = AppProps & {
  ssrScope?: Partial<WorkspaceScope>;
};

export default function PortalApp({ Component, pageProps, ssrScope }: PortalAppProps) {
  useEffect(() => {
    applyTheme();
    return followLook();
  }, []);
  return (
    <ApiUrlProvider>
      <WorkspaceScopeProvider ssrScope={ssrScope || null}>
        <Head>
          <link rel="icon" type="image/svg+xml" href="/logo.svg" />
          <link rel="manifest" href="/manifest.json" />
          <title>{DEVOPS_SITE_NAME}</title>
          <meta name="application-name" content={DEVOPS_SITE_NAME} />
          <meta name="theme-color" content="#121A31" />
          <meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=5, user-scalable=yes" />
        </Head>
        <ConfirmProvider>
          <PortalErrorBoundary>
            <div className="ot-fonts">
              <Component {...pageProps} />
            </div>
          </PortalErrorBoundary>
        </ConfirmProvider>
      </WorkspaceScopeProvider>
    </ApiUrlProvider>
  );
}

PortalApp.getInitialProps = async (appContext: AppContext) => {
  const appProps = await App.getInitialProps(appContext);
  const ssrScope = queryToScope(appContext.ctx.query || {});
  return { ...appProps, ssrScope };
};
