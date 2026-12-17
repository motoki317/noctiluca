import { defineConfig } from 'vitepress'
import { reference } from './reference.mts'

export default defineConfig({
  title: 'noctiluca',
  description: 'A lightweight wrapper that lets your coding agent live in your chat and learn by itself.',
  // plans/ holds gitignored working notes, and brand.md is for contributors.
  srcExclude: ['plans/**', 'brand.md'],
  head: [
    ['link', { rel: 'icon', href: '/logo.svg' }],
    // Link previews such as Slack's need an absolute image URL.
    ['meta', { property: 'og:image', content: 'https://noctiluca.toki317.dev/social-2x1.png' }],
    ['meta', { property: 'og:image:width', content: '1280' }],
    ['meta', { property: 'og:image:height', content: '640' }],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
  ],
  transformHead: ({ title, description }) => [
    ['meta', { property: 'og:title', content: title }],
    ['meta', { property: 'og:description', content: description }],
  ],
  markdown: {
    config(md) {
      md.core.ruler.before('normalize', 'noctiluca-reference', state => {
        state.src = reference(state.src)
      })
    },
  },
  themeConfig: {
    logo: { light: '/logo.svg', dark: '/logo-dark.svg' },
    // Each parent page holds what its children share, and each child holds one variant.
    sidebar: [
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
      {
        text: 'Developers',
        items: [
          { text: 'How noctiluca works', link: '/overview' },
          { text: 'Design', link: '/design' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'Prompts', link: '/reference/prompts' },
          { text: 'Tools', link: '/reference/tools' },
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
