import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const source = join(webDir, 'src')
const islands = join(webDir, 'islands')
const baselineFile = join(webDir, 'scripts/architecture-baseline.json')
const kernelModule = 'kernel'
const platformModules = [kernelModule, 'wasm_runtime']
const shellRoots = ['app', 'features', 'kernel', 'components', 'lib', 'pwa']
const rawControls = ['button', 'input', 'select', 'textarea', 'table']
const interfacePackages = ['@dnd-kit/', 'recharts', '@tiptap/', 'radix-ui', '@radix-ui/']
const confirmDialog = '@/components/ui/confirm-dialog'
const domainWords = new Set(
  'contact people company organizations deal deals lead leads quote quotes proposal proposals crm renewal workflow'.split(' '),
)

const descriptions = {
  module_cross_imports: 'imports of another module',
  module_feature_imports: 'module imports of @/features',
  shell_domain_words: 'domain words in the web shell',
  conflict_usages: 'conflicts_with in modules',
  raw_controls: 'raw button, input, select, textarea and table elements outside components/ui',
  hand_spinners: 'animate-spin outside components/ui instead of Spinner',
  raw_labels: 'raw label elements outside components/ui instead of Field, ToggleField or a list component',
  direct_ui_packages: 'imports of dnd-kit, recharts, tiptap or Radix outside components/ui',
  confirm_dialog_bypass: 'ConfirmDialog imported from components/ui instead of components/feedback',
  radix_components: 'components/ui files that import Radix',
  island_raw_controls: 'raw controls in islands outside _shared',
}
const findings = Object.fromEntries(Object.keys(descriptions).map((key) => [key, []]))

function filesIn(root) {
  return readdirSync(root, { withFileTypes: true, recursive: true })
    .filter((entry) => entry.isFile() && /\.tsx?$/.test(entry.name) && !entry.name.endsWith('.d.ts'))
    .map((entry) => join(entry.parentPath, entry.name))
    .sort()
    .map((file) => ({ file, text: readFileSync(file, 'utf8') }))
}

function add(metric, path, amount = 1) {
  for (let index = 0; index < amount; index += 1) findings[metric].push(path)
}

const count = (text, pattern) => [...text.matchAll(pattern)].length
const tags = (text, tag) => count(text, new RegExp(`<${tag}(?=[\\s>/])`, 'g'))

function importsOf(text) {
  const own = []
  const packages = []
  for (const written of text.split('\n')) {
    const line = written.trim()
    if (/^(import |export |\} from |from )/.test(line) || line.includes('import(')) {
      for (const quote of ["'", '"']) {
        own.push(...line.split(quote).filter((piece, index) => index % 2 === 1 && /^(@\/|\.)/.test(piece)))
      }
    }
    const from = /^(?:import |\} from |export )/.test(line) && /from (['"])(.*?)\1/.exec(line)
    if (from && !/^(\.|@\/)/.test(from[2])) packages.push(from[2])
  }
  return { own, packages }
}

function wordsOf(text) {
  return text
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .toLowerCase()
    .split(/[^a-z0-9]+/)
}

for (const { file, text } of filesIn(source)) {
  const path = relative(source, file).split('\\').join('/')
  const [root, module] = path.split('/')
  const { own, packages } = importsOf(text)

  if (root === 'modules' && path.split('/').length > 2) {
    for (const specifier of own) {
      const target = /^@\/modules\/([^/]+)/.exec(specifier)?.[1]
      if (target && target !== module && target !== kernelModule) add('module_cross_imports', `${path}: ${specifier}`)
      if (specifier.startsWith('@/features') && !platformModules.includes(module)) add('module_feature_imports', `${path}: ${specifier}`)
    }
    add('conflict_usages', path, count(text, /conflicts_with/g))
  }
  if (shellRoots.includes(root)) add('shell_domain_words', path, wordsOf(text).filter((word) => domainWords.has(word)).length)

  if (path.startsWith('components/ui/')) {
    if (packages.some((name) => name === 'radix-ui' || name.startsWith('@radix-ui/'))) add('radix_components', path)
    continue
  }
  for (const tag of rawControls) add('raw_controls', `${path}: <${tag}>`, tags(text, tag))
  add('hand_spinners', path, count(text, /animate-spin/g))
  add('raw_labels', path, tags(text, 'label'))
  for (const name of packages) {
    if (interfacePackages.some((prefix) => name.startsWith(prefix))) add('direct_ui_packages', `${path}: ${name}`)
  }
  if (!path.startsWith('components/feedback/') && path !== 'sdk/ui.ts' && own.includes(confirmDialog)) add('confirm_dialog_bypass', path)
}

for (const { file, text } of filesIn(islands)) {
  const path = relative(islands, file).split('\\').join('/')
  if (path.startsWith('_shared/')) continue
  for (const tag of [...rawControls, 'label']) add('island_raw_controls', `${path}: <${tag}>`, tags(text, tag))
}

const counts = Object.fromEntries(Object.entries(findings).map(([key, found]) => [key, found.length]))
if (process.argv.includes('--write')) {
  writeFileSync(baselineFile, `${JSON.stringify(counts, null, 2)}\n`)
  process.exit(0)
}

const baseline = JSON.parse(readFileSync(baselineFile, 'utf8'))
let failed = false
for (const [key, found] of Object.entries(findings)) {
  const allowed = baseline[key] ?? 0
  if (process.argv.includes('--details') || found.length > allowed) for (const line of found) console.error(`  ${key}: ${line}`)
  if (found.length === allowed) continue
  failed = true
  const next = found.length > allowed ? 'fix the new ones listed above' : 'run `node scripts/check-architecture.mjs --write` and commit the file'
  console.error(`${descriptions[key]}: ${found.length}, the baseline is ${allowed}; ${next}`)
}
if (failed) process.exit(1)
console.log(`web architecture: ${Object.keys(findings).length} checks`)
