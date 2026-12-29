import { defineConfig } from 'vitepress'
import { reference } from './reference.mts'

export default defineConfig({
  title: 'noctiluca',
  description: 'A lightweight wrapper that lets your coding agent live in your chat and learn by itself.',
  // plans/ holds gitignored working notes.
  srcExclude: ['plans/**'],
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
              { text: 'Codex', link: '/models/codex' },
              { text: 'FreeHand', link: '/models/freehand' },
              { text: 'agy', link: '/models/agy' },
              { text: 'OpenCode', link: '/models/opencode' },
              { text: 'Pi', link: '/models/pi' },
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
        text: 'Concepts',
        items: [
          { text: 'Design', link: '/design' },
          { text: 'How noctiluca works', link: '/overview' },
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
