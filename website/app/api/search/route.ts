import { createFromSource } from 'fumadocs-core/search/server';
import { source } from '@/lib/source';

// The search index is one static file, built with the site. Queries run in
// the browser, so the export needs no server.
export const revalidate = false;
// No query sorts by a field, so the index leaves out its sort tables, which are
// about a quarter of the file. The browser loads it into an engine of its own.
export const { staticGET: GET } = createFromSource(source, { sort: { enabled: false } });
