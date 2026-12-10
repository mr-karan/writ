'use client';

import Link from 'next/link';
import { useState } from 'react';
import landing from '@/content/landing.json';
import { tryIt } from '@/lib/landing';
import { CopyButton } from './copy-button';
import { Reveal } from './reveal';

type TabId = 'server' | 'docker' | 'agent';

const imageVersion = landing.version.replace(/^v/, '');

const tabs: { id: TabId; label: string; promptPrefix?: string; text: string; note: string }[] = [
  {
    id: 'server',
    label: 'Server',
    promptPrefix: '$ ',
    text: `curl -fsSL https://writ.mrkaran.dev/install.sh | sh\nwrit serve --dev`,
    note: 'Checks the minisign signature and SHA-256, installs ~/.local/bin/writ without sudo, and starts a local control plane on SQLite.',
  },
  {
    id: 'docker',
    label: 'Docker',
    promptPrefix: '$ ',
    text: `docker run --rm --network host ghcr.io/mr-karan/writ:${imageVersion} serve --dev`,
    note: `Multi-arch container image (amd64, arm64) bundling writ ${landing.version} and OpenTofu 1.13.9.`,
  },
  {
    id: 'agent',
    label: 'Your agent',
    text: tryIt.agentPrompt,
    note: 'Paste into Claude Code, Codex, or Cursor. Every docs page is served as plain Markdown at /raw/... and indexed at /llms.txt.',
  },
];

export function TryIt() {
  const [active, setActive] = useState<TabId>('server');
  const current = tabs.find((t) => t.id === active) ?? tabs[0];

  return (
    <section id="try" className="sec sec-try" aria-labelledby="h-try">
      <Reveal className="wrap">
        <div className="try-band">
          <div className="try-copy">
            <h2 id="h-try">{tryIt.title}</h2>
            <p>{tryIt.text}</p>
            <div className="try-actions">
              <Link className="btn btn-primary" href={tryIt.primaryCta.href}>
                {tryIt.primaryCta.text}
              </Link>
              <Link className="link-under" href={tryIt.secondaryLink.href}>
                {tryIt.secondaryLink.text}
              </Link>
            </div>
          </div>

          <div className="try-term">
            <div className="term">
              <div className="term-bar try-bar">
                <div className="try-tabs" role="tablist" aria-label="Setup method">
                  {tabs.map((tab) => (
                    <button
                      key={tab.id}
                      type="button"
                      role="tab"
                      aria-selected={tab.id === active}
                      className={tab.id === active ? 'try-tab is-active' : 'try-tab'}
                      onClick={() => setActive(tab.id)}
                    >
                      {tab.label}
                    </button>
                  ))}
                </div>
                <CopyButton text={current.text} />
              </div>
              <pre className={current.id === 'agent' ? 'try-pre try-pre-wrap' : 'try-pre'}>
                <code>
                  {current.text.split('\n').map((line, i) => (
                    <span key={i} className="tl">
                      {current.promptPrefix && <span className="who">{current.promptPrefix}</span>}
                      {line}
                    </span>
                  ))}
                </code>
              </pre>
            </div>
            <p className="try-note">{current.note}</p>
          </div>
        </div>
      </Reveal>
    </section>
  );
}
