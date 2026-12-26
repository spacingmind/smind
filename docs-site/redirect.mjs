// Legacy docs origins are bound to this redirect Worker:
// - docs.spacingmind.com/* -> https://www.spacingmind.com/docs/*
// - spacingmind.com/docs*  -> https://www.spacingmind.com/docs*
// Build the destination from a fixed origin and append the pathname literally:
// a leading // in a legacy path must never become a different redirect host.
export default {
  fetch(request) {
    const incoming = new URL(request.url)
    const prefix = incoming.hostname === 'spacingmind.com' ? '' : '/docs'
    return Response.redirect(`https://www.spacingmind.com${prefix}${incoming.pathname}${incoming.search}`, 301)
  },
}
