import { afterEach, describe, expect, it, vi } from 'vitest'
import { request } from './api'

afterEach(() => vi.unstubAllGlobals())

describe('Console HTTP client', () => {
  it('preserves the backend stale binding status and diagnostic', async () => {
    vi.stubGlobal(
      'fetch',
      async () =>
        new Response(
          JSON.stringify({
            code: 'StaleEnvironment',
            message: 'changed during review',
          }),
          {
            status: 409,
            headers: { 'Content-Type': 'application/json' },
          }
        )
    )
    await expect(
      request('/api/environments/test/example')
    ).rejects.toMatchObject({
      code: 'StaleEnvironment',
      status: 409,
      message: 'changed during review',
    })
  })

  it('retains cancellation so navigation cannot show a false outage', async () => {
    const signal = AbortSignal.abort(
      new DOMException('Superseded', 'AbortError')
    )
    vi.stubGlobal('fetch', async (_url: string, init: RequestInit) => {
      throw init.signal?.reason
    })
    await expect(
      request('/api/environments', { signal })
    ).rejects.toMatchObject({ name: 'AbortError' })
  })

  it('rejects an HTML fallback returned by a misconfigured API proxy', async () => {
    vi.stubGlobal(
      'fetch',
      async () =>
        new Response('<html></html>', {
          headers: { 'Content-Type': 'text/html' },
        })
    )
    await expect(request('/api/environments')).rejects.toMatchObject({
      code: 'InvalidResponse',
    })
  })
})
