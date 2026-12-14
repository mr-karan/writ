'use client';

import type * as PageTree from 'fumadocs-core/page-tree';
import { DocsLayout, useDocsLayout } from 'fumadocs-ui/layouts/docs';
import type { CSSProperties, ReactNode } from 'react';
import { SiteHeader } from '@/components/site-header';

function NullNavTitle() {
  return null;
}

function DocsHeaderSlot() {
  const { slots } = useDocsLayout();
  const SidebarTrigger = slots.sidebar.trigger;

  return (
    <SiteHeader
      docsTrigger={
        <SidebarTrigger className="site-guides-btn" aria-label="Open guides navigation">
          <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            aria-hidden="true"
          >
            <rect x="1.5" y="2.5" width="13" height="11" rx="2" />
            <path d="M5.5 2.5v11" />
          </svg>
          <span>Guides</span>
        </SidebarTrigger>
      }
    />
  );
}

const docsGridStyle: CSSProperties & Record<string, string> = {
  gridTemplate: `"header header header header header"
"sidebar sidebar toc-popover toc toc"
"sidebar sidebar tabs toc toc"
"sidebar sidebar main toc toc" 1fr / minmax(0, 1fr) var(--fd-sidebar-col) minmax(0, calc(var(--fd-layout-width, 97rem) - var(--fd-sidebar-width) - var(--fd-toc-width))) var(--fd-toc-width) minmax(0, 1fr)`,
  '--fd-banner-height': '64px',
  '--fd-header-height': '0px',
};

export function DocsShell({ tree, children }: { tree: PageTree.Root; children: ReactNode }) {
  return (
    <DocsLayout
      tree={tree}
      nav={{ enabled: true }}
      searchToggle={{ enabled: false }}
      themeSwitch={{ enabled: true, mode: 'light-dark' }}
      containerProps={{ style: docsGridStyle }}
      slots={{
        header: DocsHeaderSlot,
        navTitle: NullNavTitle,
      }}
    >
      {children}
    </DocsLayout>
  );
}
