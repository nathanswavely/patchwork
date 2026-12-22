import { describe, it, expect } from 'vitest';
import { claimStart, TECHNICAL_METHODS } from '../lib/claimStart.js';

const all = { dns: true, meta_tag: true, did: true, email: true, admin: true };

describe('the form the claim page opens on', () => {
  it('opens on email where the patch has a domain and the quilt sends mail', () => {
    expect(claimStart(all)).toEqual({
      start: 'email',
      forms: ['email', 'admin', 'technical'],
      technical: TECHNICAL_METHODS,
    });
  });

  it('opens on asking the admins where the quilt cannot send mail', () => {
    const s = claimStart({ ...all, email: false });
    expect(s.start).toBe('admin');
    expect(s.forms).toEqual(['admin', 'technical']);
  });

  it('offers only asking the admins where the patch has no domain', () => {
    const none = { dns: false, meta_tag: false, did: false, email: false, admin: true };
    expect(claimStart(none)).toEqual({ start: 'admin', forms: ['admin'], technical: [] });
  });

  it('never opens on a technical method', () => {
    for (const email of [true, false]) {
      expect(TECHNICAL_METHODS).not.toContain(claimStart({ ...all, email }).start);
    }
  });

  it('survives a payload with no methods', () => {
    expect(claimStart(undefined).start).toBe('admin');
  });
});
