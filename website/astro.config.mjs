// @ts-check
import { defineConfig } from 'astro/config';
import sitemap from '@astrojs/sitemap';

// Static output only: no adapter, no SSR, no UI framework.
export default defineConfig({
  site: 'https://thundergopher.edwrdq.com',
  output: 'static',
  trailingSlash: 'ignore',
  integrations: [sitemap()],
  build: {
    // Small pages: inline the CSS so the first paint needs one request.
    inlineStylesheets: 'always',
  },
  devToolbar: { enabled: false },
});
