'use client';

import { RootProvider } from 'fumadocs-ui/provider/next';
import { createContext, lazy, type ReactNode, useContext } from 'react';
import { site } from '@/lib/site';

// The dialog and the search engine load when a reader first opens search.
const SearchDialog = lazy(() => import('@/components/search'));

const VersionContext = createContext<string>(site.version);

export function useSiteVersion(): string {
  return useContext(VersionContext);
}

export function Provider({ version = site.version, children }: { version?: string; children: ReactNode }) {
  return (
    <VersionContext.Provider value={version}>
      <RootProvider search={{ SearchDialog }} theme={{ defaultTheme: 'dark' }}>
        {children}
      </RootProvider>
    </VersionContext.Provider>
  );
}
