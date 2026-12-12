// What a new proposal may start from (ProposalForm). Each read answers
// {title, body} or null, and only the id ever travels in the address: the
// form reads the source once, through that source's own read gate, prefills
// an untouched form, and keeps no link to it afterwards. Nothing about the
// source is sent with the proposal.
import { api } from './api.js';

// "Propose this" on a notice (?from_notice=<id>). The notice is members-only,
// so its words never ride in the address; it is read through the room-gated
// notice route.
export async function noticePrefill(asked, slug) {
  try {
    const data = await api(`notices/${encodeURIComponent(asked)}`);
    // A notice from another patch is not this form's to quote, and one
    // hidden by a block has no text to quote.
    if (!data || data.node_slug !== slug || !data.notice || data.notice.hidden_by_block) return null;
    // Only the viewer's own notice (the server's `may_edit` is the
    // author's): somebody else's members-only words are not theirs to
    // carry into a proposal that may be public.
    if (data.may_edit !== true) return null;
    return { title: data.notice.title || '', body: data.notice.body || '' };
  } catch {
    return null;
  }
}

// "Raise as a proposal" on a sense check (?from_proposal=<id>). The new
// proposal is born voting on today's terms like any other
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
export async function senseCheckPrefill(asked, nodeId) {
  try {
    const data = await api(`proposals/${encodeURIComponent(asked)}`);
    // Only a sense check, and only this patch's own.
    if (!data || data.sense_check == null || data.node_id !== nodeId) return null;
    return { title: data.title || '', body: data.body || '' };
  } catch {
    return null;
  }
}
