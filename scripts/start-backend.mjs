import { readFileSync } from 'node:fs'
import { spawn } from 'node:child_process'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const backend = resolve(root, 'backend')
const keyPath = resolve(backend, 'data', 'api-key-encryption-key')

let key
try {
  key = readFileSync(keyPath, 'utf8').trim()
} catch {
  console.error(`Missing API key encryption key: ${keyPath}`)
  console.error('Create it once before starting the backend.')
  process.exit(1)
}

if (!key) {
  console.error(`API key encryption key is empty: ${keyPath}`)
  process.exit(1)
}

const child = spawn('go', ['run', '.'], {
  cwd: backend,
  env: {
    ...process.env,
    DEVELOPMENT: 'true',
    APP_ORIGIN: 'http://localhost:3000',
    API_KEY_ENCRYPTION_KEY: key,
  },
  stdio: 'inherit',
})

child.on('error', (error) => {
  console.error(`Failed to start Go backend: ${error.message}`)
  process.exit(1)
})

child.on('exit', (code, signal) => {
  if (signal) {
    process.kill(process.pid, signal)
    return
  }
  process.exit(code ?? 1)
})
