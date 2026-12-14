import { execFileSync } from 'node:child_process'
import { rm } from 'node:fs/promises'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const packageDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const webDir = resolve(packageDir, '../../../web')
const compiler = join(webDir, 'node_modules/typescript/bin/tsc')

async function main() {
  await rm(join(packageDir, 'dist'), { recursive: true, force: true })
  execFileSync(process.execPath, [compiler, '-p', join(packageDir, 'tsconfig.generate.json')], {
    cwd: packageDir,
    stdio: 'inherit',
  })
  console.log('aphel portal ui types generated')
}

main().catch((error) => {
  console.error(error instanceof Error ? error.message : error)
  process.exit(1)
})
