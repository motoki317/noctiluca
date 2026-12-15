import { defineConfig } from 'vitepress'

export default defineConfig({
  title: 'noctiluca',
  description: 'A lightweight wrapper around your coding agent that sleeps, dreams, and learns by itself.',
  // plans/ holds gitignored working notes, and brand.md is for contributors.
  srcExclude: ['plans/**', 'brand.md'],
  head: [['link', { rel: 'icon', href: '/logo.svg' }]],
  themeConfig: {
    logo: { light: '/logo.svg', dark: '/logo-dark.svg' },
    // Each parent page holds what its children share, and each child holds one variant.
    sidebar: [
      { text: 'Design', link: '/design' },
      { text: 'Quickstart', link: '/quickstart' },
      {
        text: 'Configuration',
        link: '/configuration',
        items: [
          {
            text: 'Chat platforms',
            link: '/platforms/',
            items: [
              { text: 'Slack', link: '/platforms/slack' },
              { text: 'Discord', link: '/platforms/discord' },
              { text: 'traQ', link: '/platforms/traq' },
            ],
          },
          {
            text: 'Model CLIs',
            link: '/models/',
            items: [
              { text: 'Claude Code', link: '/models/claude-code' },
              { text: 'FreeHand', link: '/models/freehand' },
              { text: 'agy', link: '/models/agy' },
            ],
          },
          { text: 'Memory', link: '/memory' },
          { text: 'Schedules', link: '/schedules' },
          { text: 'MCP servers', link: '/mcp-servers' },
          { text: 'Events', link: '/events' },
        ],
      },
      {
        text: 'Run as a service',
        link: '/service/',
        items: [
          { text: 'systemd', link: '/service/systemd' },
          { text: 'launchd', link: '/service/launchd' },
          { text: 'Docker', link: '/service/docker' },
        ],
      },
    ],
    outline: [2, 3],
    search: { provider: 'local' },
    socialLinks: [{ icon: 'github', link: 'https://github.com/motoki317/noctiluca' }],
    editLink: {
      pattern: 'https://github.com/motoki317/noctiluca/edit/main/docs/:path',
    },
  },
})
