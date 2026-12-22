// The page's title and link-preview tags, kept true as the app moves.
//
// The server writes og:title, og:description and og:url into the page it
// first serves (internal/middleware/seo.go), and the app then changes pages
// without loading another. Nothing updated those tags, so a share sheet,
// which reads them from the live page, named the first page opened: an
// event reached from another event was shared under the other's title.
// document.title had the same gap. The router clears both on every change
// of page and a page that has a name of its own says it once it has loaded.

let siteName = '';
let siteDescription = '';
let pageTitle = '';
let pageDescription = '';

function setMeta(property, content) {
  let el = document.head.querySelector(`meta[property="${property}"]`);
  if (!el) {
    el = document.createElement('meta');
    el.setAttribute('property', property);
    document.head.appendChild(el);
  }
  el.setAttribute('content', content);
}

function clip(text) {
  return text.length > 200 ? `${text.slice(0, 197)}...` : text;
}

function apply() {
  if (typeof document === 'undefined') return;
  const title = pageTitle && siteName ? `${pageTitle} | ${siteName}` : pageTitle || siteName;
  if (title) {
    document.title = title;
    setMeta('og:title', title);
  }
  setMeta('og:description', clip(pageDescription || siteDescription));
  setMeta('og:url', window.location.origin + window.location.pathname);
}

/** The quilt's own name and description, the title of a page with none. */
export function setSiteMeta({ name, description } = {}) {
  if (name) siteName = name;
  if (description !== undefined) siteDescription = description || '';
  if (name) setMeta('og:site_name', name);
  apply();
}

/** Name the page being shown, once it knows what it is. */
export function setPageMeta({ title, description } = {}) {
  pageTitle = title || '';
  pageDescription = description || '';
  apply();
}

/** A new page: back to the quilt's name until the page names itself. */
export function resetPageMeta() {
  setPageMeta();
}
