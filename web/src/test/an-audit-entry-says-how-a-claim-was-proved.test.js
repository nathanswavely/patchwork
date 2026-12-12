import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { auditSummary, groupAuditActions } from '../lib/auditSummary.js';

const entry = (action, meta) => ({ action, metadata: JSON.stringify(meta) });

describe('an audit entry says how a claim was proved', () => {
  it('names the proof and who approved it', () => {
    expect(auditSummary(entry('node.claim_approved', { method: 'email', email_domain: 'improv.example', approval: 'self_verified' })))
      .toBe('Email at @improv.example · verified by the claimant, no review');
    expect(auditSummary(entry('node.claim_approved', { method: 'admin', approval: 'admin_review' })))
      .toBe('Admin review · approved by an admin');
    expect(auditSummary(entry('node.claim_requested', { method: 'intro', email_domain: 'improv.example' })))
      .toBe('Intro link to @improv.example');
    expect(auditSummary(entry('node.claim_requested', { method: 'dns', verification_domain: 'venue.example' })))
      .toBe('DNS record on venue.example');
  });

  it('says nothing for other actions, old entries or unreadable metadata', () => {
    expect(auditSummary(entry('node.update', { method: 'dns' }))).toBe('');
    // Entries written before claims carried a method held only an IP.
    expect(auditSummary({ action: 'node.claim_approved', metadata: '203.0.113.9:4000' })).toBe('');
    expect(auditSummary({ action: 'node.claim_approved', metadata: '{}' })).toBe('');
  });

  it('filters on what the log holds, by area or action, and by username', () => {
    const page = readFileSync(resolve(process.cwd(), 'src/pages/AdminAuditLog.svelte'), 'utf8');
    expect(page).toContain("api('admin/audit-log/actions')");
    expect(page).toContain("params.set('action_prefix'");
    expect(page).toContain("params.set('username'");
    // The hand-written list offered an action nothing writes.
    expect(page).not.toContain('auth.login');
    expect(groupAuditActions([
      { action: 'node.claimed', count: 2 },
      { action: 'membership.join', count: 5 },
      { action: 'node.create', count: 1 },
    ])).toEqual([
      { area: 'membership', total: 5, actions: [{ action: 'membership.join', count: 5 }] },
      { area: 'node', total: 3, actions: [{ action: 'node.claimed', count: 2 }, { action: 'node.create', count: 1 }] },
    ]);
  });
});
