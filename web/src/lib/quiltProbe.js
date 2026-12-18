// Asking whether an address is a Patchwork quilt, from the browser
// (docs/adr/024).
//
// The instance document is the first question, but a quilt with
// `multi_quilt: false` sends no CORS header, so another quilt's page can
// never read it: the fetch rejects exactly as it does for a host that does
// not exist. Such a quilt can still be connected (it is a doorway), so a
// rejected fetch is not an answer. The quilt icon is: every quilt serves
// one at /api/v1/instance/icon, and an image loads without CORS. This is
// the same plain <img> the switcher already draws, so nothing is read that
// the quilt did not already hand to any page.
//
// Answers:
//   ok            the instance document was read; `info` is it
//   doorway       a quilt that does not share its data with other quilts
//   not_patchwork something answers at the address and it is not a quilt
//   unreachable   nothing answers
//   invalid       not an http(s) address

import { normalizeOrigin } from '../stores/multiQuilt.svelte.js';

function loadImage(src) {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => resolve(true);
    img.onerror = () => resolve(false);
    img.src = src;
  });
}

export async function probeQuilt(url, deps = {}) {
  const doFetch = deps.fetch || globalThis.fetch;
  const doLoadImage = deps.loadImage || loadImage;

  const origin = normalizeOrigin(url || '');
  if (!/^https?:\/\/[^/]+$/i.test(origin)) return { status: 'invalid', origin };

  let res;
  try {
    res = await doFetch(`${origin}/api/v1/instance`);
  } catch {
    // Unreadable: no such host, or a quilt that sends no CORS header.
    if (await doLoadImage(`${origin}/api/v1/instance/icon`)) {
      return { status: 'doorway', origin };
    }
    try {
      await doFetch(origin, { mode: 'no-cors' });
      return { status: 'not_patchwork', origin };
    } catch {
      return { status: 'unreachable', origin };
    }
  }

  if (!res.ok) return { status: 'not_patchwork', origin };
  let info;
  try {
    info = await res.json();
  } catch {
    return { status: 'not_patchwork', origin };
  }
  if (!info || typeof info.name !== 'string' || !info.name) {
    return { status: 'not_patchwork', origin };
  }
  return { status: 'ok', origin, info };
}

/** One sentence for each answer that is not a quilt. */
export function probeProblem(status) {
  if (status === 'invalid') return 'Enter a web address that starts with https://.';
  if (status === 'not_patchwork') return "That address isn't a Patchwork quilt.";
  if (status === 'unreachable') return "Couldn't reach that address.";
  return '';
}
