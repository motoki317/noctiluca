import { readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'

const root = resolve(import.meta.dirname, '../../prompts')
const read = (path: string) => readFileSync(resolve(root, path), 'utf8')
const files = (dir: string, suffix = '') => readdirSync(resolve(root, dir)).filter(name => name.endsWith(suffix)).sort()
const source = (path: string) => `[${basename(path)}](https://github.com/motoki317/noctiluca/blob/main/prompts/${path})`
const block = (text: string, lang = 'text') => `~~~~${lang}\n${text.trimEnd()}\n~~~~`

function prompts(markdown: string) {
  const dirs = readdirSync(root, { withFileTypes: true }).filter(entry => entry.isDirectory() && entry.name !== 'tools').map(entry => entry.name)
  const remaining = new Set(dirs.flatMap(dir => files(dir, '.md').map(file => `${dir}/${file}`)))
  const result = markdown.replace(/<!-- prompts: (.+?) -->/g, (_, names: string) =>
    names.split(' ').map(name => {
      const path = `${name}.md`
      if (!remaining.delete(path)) throw new Error(`Unknown or repeated prompt: ${path}`)
      const id = basename(name)
      return `### ${id} {#${id}}\n\n${source(path)}\n\n${block(read(path))}`
    }).join('\n\n'))
  if (remaining.size) throw new Error(`Unlisted prompts: ${[...remaining].join(', ')}`)
  return result
}

function tools() {
  const labels: Record<string, string> = { core: 'Core', slack: 'Slack', discord: 'Discord', traq: 'traQ' }
  return files('tools').map(provider => {
    const dir = `tools/${provider}`
    const entries = files(dir, '.json').map(file => {
      const path = `${dir}/${file}`
      const name = basename(file, '.json')
      const tool = JSON.parse(read(path))
      const flags = [source(path)]
      if (tool.mainSessionOnly) flags.push('Main session')
      if (tool.readOnly) flags.push('Read-only')
      return [
        `### ${name} {#${provider}-${name.replaceAll('_', '-')}}`,
        flags.join(' · '),
        block(tool.description),
        '::: details Input schema',
        block(JSON.stringify(tool.inputSchema, null, 2), 'json'),
        ':::',
      ].join('\n\n')
    })
    return [`## ${labels[provider] ?? provider}`, ...entries].join('\n\n')
  }).join('\n\n')
}

export function reference(markdown: string) {
  if (markdown.includes('<!-- prompts:')) return prompts(markdown)
  return markdown.replace('<!-- tools -->', tools)
}
