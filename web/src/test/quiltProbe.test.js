import { describe, it, expect } from 'vitest';
import { probeQuilt, probeProblem } from '../lib/quiltProbe.js';

const json = (body, ok = true) => ({ ok, json: async () => body });
const reject = async () => { throw new TypeError('Load failed'); };

describe('probeQuilt', () => {
  it('reads a quilt that shares its instance document', async () => {
    const got = await probeQuilt('https://a.example/patches/x', {
      fetch: async () => json({ name: 'A', multi_quilt: true }),
      loadImage: async () => false,
    });
    expect(got.status).toBe('ok');
    expect(got.origin).toBe('https://a.example');
    expect(got.info.name).toBe('A');
  });

  it('accepts a quilt whose document cannot be read but whose icon loads', async () => {
    const asked = [];
    const got = await probeQuilt('https://closed.example', {
      fetch: reject,
      loadImage: async (src) => { asked.push(src); return true; },
    });
    expect(got.status).toBe('doorway');
    expect(asked).toEqual(['https://closed.example/api/v1/instance/icon']);
  });

  it('says nothing answers when the plain request fails too', async () => {
    const got = await probeQuilt('https://example.quilt.host', {
      fetch: reject,
      loadImage: async () => false,
    });
    expect(got.status).toBe('unreachable');
  });

  it('says a site that answers without a quilt icon is not a quilt', async () => {
    const got = await probeQuilt('https://blog.example', {
      fetch: async (url, opts) => {
        if (opts?.mode === 'no-cors') return { ok: false, type: 'opaque' };
        throw new TypeError('Load failed');
      },
      loadImage: async () => false,
    });
    expect(got.status).toBe('not_patchwork');
  });

  it('says a readable answer that is not an instance document is not a quilt', async () => {
    const deps = { loadImage: async () => true };
    expect((await probeQuilt('https://x.example', { ...deps, fetch: async () => json({}, false) })).status).toBe('not_patchwork');
    expect((await probeQuilt('https://x.example', { ...deps, fetch: async () => json({ title: 'x' }) })).status).toBe('not_patchwork');
    expect((await probeQuilt('https://x.example', {
      ...deps,
      fetch: async () => ({ ok: true, json: async () => { throw new SyntaxError('<'); } }),
    })).status).toBe('not_patchwork');
  });

  it('refuses an address that is not http(s) without asking anything', async () => {
    let asked = 0;
    const deps = { fetch: async () => { asked++; return json({ name: 'A' }); }, loadImage: async () => { asked++; return true; } };
    expect((await probeQuilt('quilt', deps)).status).toBe('invalid');
    expect((await probeQuilt('javascript:alert(1)', deps)).status).toBe('invalid');
    expect(asked).toBe(0);
  });
});

describe('probeProblem', () => {
  it('never carries the browser\'s own error text', () => {
    for (const s of ['invalid', 'not_patchwork', 'unreachable']) {
      expect(probeProblem(s)).toBeTruthy();
      expect(probeProblem(s)).not.toMatch(/Load failed|Failed to fetch|HTTP \d/);
    }
    expect(probeProblem('ok')).toBe('');
    expect(probeProblem('doorway')).toBe('');
  });
});
