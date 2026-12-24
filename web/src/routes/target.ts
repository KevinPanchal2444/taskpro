/** Where somebody wanted to go before they had to sign in. Anything but a page of this server is the start instead. */
export function safeTarget(wanted: unknown) {
  // Browsers read \ as / and leave out line breaks and tabs, so `/\evil.example` would be another server.
  if (typeof wanted !== 'string' || !wanted.startsWith('/') || /[\\\p{Cc}]/u.test(wanted)) return '/'
  const url = URL.parse(wanted, location.origin)
  // `/.//evil.example` is a path here, and becomes `//evil.example`.
  if (url?.origin !== location.origin || url.pathname.startsWith('//')) return '/'
  return url.pathname + url.search + url.hash
}
