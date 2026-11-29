// The build id the pair screen's disclosure shows: the first 12 characters of the hash the hosted build publishes
// next to itself (bundle-sha256.txt, written by vite-plugin-hosted-security). Fetched at runtime so the deployed
// bytes name themselves; a missing file, a proxy error page or a network failure means no build id, never a throw.

export async function fetchBuildId(fetchFn: typeof fetch = fetch, url = "bundle-sha256.txt"): Promise<string | null> {
  try {
    const res = await fetchFn(url);
    if (res.status !== 200) return null;
    const text = (await res.text()).trim();
    return /^[0-9a-f]{64}$/.test(text) ? text.slice(0, 12) : null;
  } catch {
    return null;
  }
}
