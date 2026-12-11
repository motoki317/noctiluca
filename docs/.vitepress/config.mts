import { defineConfig } from 'vitepress'

export default defineConfig({
  title: 'noctiluca',
  description: 'A self-hosted agent harness that sleeps, dreams, and learns by itself.',
  // plans/ holds gitignored working notes, and brand.md is for contributors.
  srcExclude: ['plans/**', 'brand.md'],
  head: [['link', { rel: 'icon', href: '/logo.svg' }]],
  themeConfig: {
    logo: { light: '/logo.svg', dark: '/logo-dark.svg' },
    sidebar: [
      { text: 'Quickstart', link: '/quickstart' },
      { text: 'Configuration', link: '/configuration' },
      {
        text: 'Guides',
        items: [
          { text: 'Run as a service', link: '/service' },
          { text: 'Memory', link: '/memory' },
          { text: 'Model CLIs', link: '/models' },
          { text: 'Discord and traQ', link: '/discord-traq' },
          { text: 'MCP servers', link: '/mcp-servers' },
          { text: 'Events', link: '/events' },
          { text: 'Docker', link: '/docker' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'Command line', link: '/reference/cli' },
          { text: 'Service files', link: '/reference/service' },
          { text: 'Memory directory', link: '/reference/memory' },
          { text: 'Model CLIs', link: '/reference/model-clis' },
          { text: 'Chat platforms', link: '/reference/platforms' },
          { text: 'MCP servers', link: '/reference/mcp-servers' },
          { text: 'Events API', link: '/reference/events' },
          { text: 'Docker image', link: '/reference/docker' },
        ],
      },
      { text: 'Design', link: '/design' },
    ],
    outline: [2, 3],
    search: { provider: 'local' },
    socialLinks: [{ icon: 'github', link: 'https://github.com/motoki317/noctiluca' }],
    editLink: {
      pattern: 'https://github.com/motoki317/noctiluca/edit/main/docs/:path',
    },
  },
})
