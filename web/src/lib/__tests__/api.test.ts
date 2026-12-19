import { describe, expect, it } from 'vitest';
import { ApiError, request, setCsrfToken } from '../api';

describe('API client CSRF & error contract', () => {
  it('attaches X-CSRF-Token on mutating requests and omits it on GET', async () => {
    setCsrfToken('csrf-test-token-123');
    const seen: Array<{ method: string; csrf: string | undefined; credentials: RequestCredentials | undefined }> = [];

    const fakeFetch: typeof fetch = async (_input, init) => {
      const headers = (init?.headers ?? {}) as Record<string, string>;
      seen.push({
        method: init?.method ?? 'GET',
        csrf: headers['X-CSRF-Token'],
        credentials: init?.credentials,
      });
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    };

    await request('/api/v1/nodes', { fetchImpl: fakeFetch });
    await request('/api/v1/peers', { method: 'POST', body: { name: 'test' }, fetchImpl: fakeFetch });

    expect(seen[0]).toEqual({ method: 'GET', csrf: undefined, credentials: 'same-origin' });
    expect(seen[1]).toEqual({ method: 'POST', csrf: 'csrf-test-token-123', credentials: 'same-origin' });
  });

  it('surfaces backend error message in ApiError', async () => {
    const fakeFetch: typeof fetch = async () =>
      new Response(JSON.stringify({ error: 'csrf token mismatch' }), { status: 403 });

    await expect(request('/api/v1/settings', { method: 'PUT', body: {}, fetchImpl: fakeFetch })).rejects.toMatchObject(
      new ApiError(403, 'csrf token mismatch')
    );
  });
});
