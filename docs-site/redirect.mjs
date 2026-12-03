// The legacy docs Custom Domain is bound only to this redirect Worker.
// Build the destination from a fixed origin and append the pathname literally:
// a leading // in a legacy path must never become a different redirect host.
export default {
  fetch(request) {
    const incoming = new URL(request.url)
    return Response.redirect(`https://spacingmind.com/docs${incoming.pathname}${incoming.search}`, 301)
  },
}
