// Which form the claim page opens on, and what it offers beside it.
//
// The server already says which methods a patch supports
// (claimMethodsFor in internal/handler/claims.go): everything but admin
// review needs the patch's verification domain, and email also needs a
// mail relay. The page reads that map and never the website itself, so
// a patch whose website is a shared platform page, which anchors
// nothing, is treated as having none.

// The methods for somebody who runs the patch's website. They sit
// behind one link and never open the page.
export const TECHNICAL_METHODS = ['dns', 'meta_tag', 'did'];

// claimStart answers three things from the methods map:
//   start      the form the page opens on: 'email' where a link can be
//              sent, otherwise 'admin', which every patch supports
//   forms      the forms a person may switch between, the start first
//   technical  the technical methods this patch supports, in order
export function claimStart(methods) {
  const m = methods || {};
  const technical = TECHNICAL_METHODS.filter((id) => m[id]);
  const forms = m.email ? ['email', 'admin'] : ['admin'];
  if (technical.length) forms.push('technical');
  return { start: forms[0], forms, technical };
}
