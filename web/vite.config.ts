/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { tanstackRouter } from '@tanstack/router-plugin/vite'
import { playwright } from '@vitest/browser-playwright'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { parse } from 'yaml'

function readConfig(path: string) {
  return readFileSync(new URL('../config/' + path, import.meta.url), 'utf8')
}

const lock = JSON.parse(readConfig('images.lock.json'))
const example = parse(readConfig('examples/environment-class.yaml'))
const halter = JSON.parse(readConfig('halter/release.json'))
const { spec } = example
if (
  spec.version !== lock.version ||
  spec.source.revision !== lock.sourceRevision ||
  spec.executor.image !== lock.images.runner ||
  spec.runnerProfile.image !== lock.images.runner ||
  spec.runnerProfile.imageDigest !== lock.images.runner.split('@')[1] ||
  spec.executor.terraformVersion !== lock.runnerTerraformVersion ||
  spec.runnerProfile.terraformVersion !== lock.runnerTerraformVersion ||
  spec.runtimeProfile.operatorImage !== lock.images.halter ||
  spec.runtimeProfile.operatorImageDigest !==
    lock.images.halter.split('@')[1] ||
  spec.runtimeProfile.operatorManifestRef !==
    'halter/valkey-cluster-operator@' + halter.revision ||
  spec.runtimeProfile.valkeyImage !== halter.operandImage ||
  spec.approvalPolicy !== 'Manual' ||
  spec.dataRetentionPolicy !== 'Retain'
) {
  throw new Error(
    'The recommended Console template does not match the deployment image lock.'
  )
}

const target = process.env.KPCP_API_ORIGIN ?? 'http://127.0.0.1:8090'
const localApi = new URL(target)
if (
  localApi.protocol !== 'http:' ||
  !['127.0.0.1', 'localhost', '[::1]'].includes(localApi.hostname) ||
  localApi.href !== localApi.origin + '/'
) {
  throw new Error('KPCP_API_ORIGIN must be an HTTP loopback origin.')
}

export default defineConfig({
  plugins: [
    tanstackRouter({ target: 'react', autoCodeSplitting: true }),
    react(),
    tailwindcss(),
  ],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  define: {
    __KPCP_RELEASE__: JSON.stringify({ ...lock, example }),
    __KPCP_FIXTURE__: JSON.stringify(process.env.KPCP_CONSOLE_FIXTURE === '1'),
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: { '/api': { target } },
  },
  preview: {
    host: '127.0.0.1',
    strictPort: true,
    proxy: { '/api': { target } },
  },
  test: {
    unstubEnvs: true,
    browser: {
      enabled: true,
      provider: playwright(),
      instances: [{ browser: 'chromium' }],
    },
    coverage: {
      exclude: [
        'src/components/ui/**',
        'src/routes/**',
        'src/routeTree.gen.ts',
      ],
    },
  },
})
