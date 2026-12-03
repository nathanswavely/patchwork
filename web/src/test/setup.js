// localStorage is happy-dom's own Storage. Under vitest 5 the window's
// localStorage is a getter, so assigning a stand-in throws before any test runs.

// Mock matchMedia
global.matchMedia = (query) => ({
  matches: false,
  media: query,
  onchange: null,
  addListener: () => {},
  removeListener: () => {},
  addEventListener: () => {},
  removeEventListener: () => {},
  dispatchEvent: () => {},
});
